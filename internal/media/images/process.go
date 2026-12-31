//go:build !minimal

package images

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"time"

	"kimb-technologies.eu/radio-api/internal/utils/limit"
)

// A logo is converted in a process of its own. The files come from outside, and a small one can ask the image
// libraries for endless memory: an SVG of 100 bytes with a circle of a huge radius, or a PNG of 20 KB that is one
// pixel wide and millions high. Running out of memory ends a process and cannot be recovered from, so it must not be
// the server. A process can also be killed when it takes too long, which a goroutine cannot.
//
// The process is this program again, with processEnv set: init then does the conversion instead of starting the app.
// It is not a subcommand, so that it works for every program with this package, also for the test binaries, where an
// unknown argument would run all tests again.
const processEnv = "RADIO_API_CONVERT_LOGO"

const (
	// processMemory is how much memory one process may take, in bytes. A usual logo takes some 20 MB, an RGB image of
	// maxPixels up to 200 MB.
	processMemory = 256 << 20
	// processWatch is how often the process looks at its memory. A harmful file takes some 10 MB per millisecond.
	processWatch = 2 * time.Millisecond
)

// maxProcesses is how many processes run at the same time; others wait. With processMemory it bounds the memory
// that logos take, whatever number of radios asks at once.
var maxProcesses = limit.Server(2)

// Both are variables for the tests.
var (
	// processTimeout is how long a process may run. A usual logo takes far less than a second.
	processTimeout = 10 * time.Second
	// placeWait is how long a conversion waits for one of the places.
	placeWait = 5 * time.Second
)

// places holds one entry per running process.
var places = make(chan struct{}, maxProcesses)

func init() {
	if os.Getenv(processEnv) != "" {
		os.Exit(process(os.Stdin, os.Stdout, os.Stderr))
	}
}

// Convert returns raw, an image file of any supported format (sniffed, not trusted by its type), as a
// Size x Size PNG. The image is scaled to fit, keeping its aspect ratio, and centered on a white square,
// so the result is opaque. A file that is not an image, or that takes too much memory or time, is an error.
// errNotConverted means that the conversion did not run.
func Convert(raw []byte) ([]byte, error) {
	select {
	case places <- struct{}{}:
		defer func() { <-places }()
	case <-time.After(placeWait):
		return nil, fmt.Errorf("%w: too many at once", errNotConverted)
	}
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errNotConverted, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), processTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, self)
	cmd.Env = []string{processEnv + "=1"} // nothing else: the environment of the app may hold ADMIN_PW
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.Output()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return out, nil
	case ctx.Err() != nil:
		return nil, fmt.Errorf("image: takes longer than %s", processTimeout)
	case !errors.As(err, &exit): // it was not started
		return nil, fmt.Errorf("%w: %w", errNotConverted, err)
	case len(exit.Stderr) > 0:
		return nil, fmt.Errorf("image: %s", firstLine(exit.Stderr))
	}
	return nil, fmt.Errorf("image: %w", err)
}

// firstLine returns the start of the first line of text, for the log.
func firstLine(text []byte) string {
	line, _, _ := strings.Cut(string(text[:min(len(text), 200)]), "\n")
	return line
}

// process is the process of Convert: it reads the image from in and writes the PNG to out. It returns the exit code.
func process(in io.Reader, out, errOut io.Writer) int {
	debug.SetMemoryLimit(processMemory * 3 / 4) // so the garbage is collected before it counts for limitMemory
	go limitMemory(errOut)
	raw, err := io.ReadAll(io.LimitReader(in, MaxDownload))
	if err == nil {
		raw, err = convert(raw)
	}
	if err == nil {
		_, err = out.Write(raw)
	}
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	return 0
}

// limitMemory ends the process when it has more than processMemory.
func limitMemory(errOut io.Writer) {
	used := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	for {
		metrics.Read(used)
		if used[0].Value.Uint64()-used[1].Value.Uint64() > processMemory {
			fmt.Fprintf(errOut, "needs more than %d MB of memory\n", processMemory>>20)
			os.Exit(1)
		}
		time.Sleep(processWatch)
	}
}
