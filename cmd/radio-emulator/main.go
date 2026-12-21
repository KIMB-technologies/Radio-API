// Command radio-emulator behaves like an internet radio and tests a Radio-API server with it.
//
// Usage:
//
//	radio-emulator api-url|dns-server [-lang en|de] [-radio xml|json] [-mac mac] [-rid rid] [-run-test] [-script file] [-allow-real]
//
// The server argument and the flags can be given in any order. An http:// or https:// URL names the server
// (http is an XML radio, https a JSON radio). A bare IP address is a DNS server, through which the radio
// names are resolved.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"kimb-technologies.eu/radio-api/internal/emulator"
	"kimb-technologies.eu/radio-api/internal/emulator/tui"
)

const usage = `usage: radio-emulator api-url|dns-server [flags]

  api-url      http://host[:port] (XML radio) or https://host[:port] (JSON radio)
  dns-server   IP address of a DNS server (XML radio unless -radio json)

flags:
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run runs the emulator with args and returns the exit code: 0 for success, 1 for failed checks, 2 for
// bad usage.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("radio-emulator", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, usage)
		fs.PrintDefaults()
	}
	lang := fs.String("lang", "en", "language of the server's texts: en or de")
	radio := fs.String("radio", "", "radio to act as with a DNS server: xml (default) or json")
	mac := fs.String("mac", "", "MAC of the XML radio (default: the stored identity)")
	rid := fs.String("rid", "", "R-ID of the JSON radio (default: the stored identity)")
	identity := fs.String("identity", "", "file that keeps the emulator's identity (default: "+defaultIdentityPath()+")")
	runTest := fs.Bool("run-test", false, "walk the server with the default script and report the failed checks")
	script := fs.String("script", "", "run the script in this file instead of the default one (implies -run-test)")
	verbose := fs.Bool("v", false, "show every request with its Host and address, and the answer's headers")
	allowReal := fs.Bool("allow-real", false, "run against the real Silicon Frontier servers without asking (needed without a terminal to ask on)")

	// the server argument and the flags may come in any order: parse, take one argument, parse the rest
	var positional []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		if fs.NArg() == 0 {
			break
		}
		positional = append(positional, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	switch {
	case len(positional) == 0:
		fmt.Fprintln(stderr, "missing argument: the server, an API URL or a DNS server IP address")
		fs.Usage()
		return 2
	case len(positional) > 1:
		fmt.Fprintf(stderr, "unexpected argument %q: only one server argument is allowed\n", positional[1])
		return 2
	}
	target := positional[0]

	t, err := emulator.ParseTarget(target, *radio)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	l, err := emulator.ParseLang(*lang)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}

	path := *identity
	if path == "" {
		if path, err = emulator.DefaultIdentityPath(); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	id, created, err := emulator.LoadIdentity(path)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if created {
		fmt.Fprintf(stderr, "created the identity of this emulator in %s\n", path)
	}
	id, err = id.Override(*mac, *rid)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}

	sess, err := emulator.NewSession(t, id, l)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// Before anything runs: the names may reach the real Silicon Frontier servers, which must be asked first.
	checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	rc, checkErr := emulator.CheckReal(checkCtx, t)
	cancel()
	if !askReal(rc, checkErr, *allowReal, isTerminal(os.Stdin), os.Stdin, stderr) {
		return 2
	}

	if *runTest || *script != "" {
		src := emulator.DefaultScript()
		if *script != "" {
			b, err := os.ReadFile(*script)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 2
			}
			src = string(b)
		}
		failed, err := emulator.RunText(ctx, sess, src, stdout, *verbose)
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", *script, err)
			return 2
		}
		if failed > 0 {
			return 1
		}
		return 0
	}
	if !isTerminal(stdout) {
		fmt.Fprintln(stderr, "not a terminal: the start page is printed once; use -run-test for the full walk")
		return emulator.PrintStart(ctx, sess, stdout, *verbose)
	}
	p := tea.NewProgram(tui.New(ctx, sess), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

// askReal decides whether the run goes on, given the real-server check. If the names reach the real
// Silicon Frontier servers, the emulator asks in a terminal, and without one it stops unless allow (-allow-real)
// is set. checkErr is reported and the run goes on, since nothing shows the server is the real one.
func askReal(rc emulator.RealCheck, checkErr error, allow, interactive bool, in io.Reader, stderr io.Writer) bool {
	if checkErr != nil {
		fmt.Fprintf(stderr, "note: could not check whether %s is the real Silicon Frontier server: %v\n", rc.Name, checkErr)
		return true
	}
	if !rc.Real {
		return true
	}
	where := fmt.Sprintf("%s resolves to %s, the address of the real Silicon Frontier server (8.8.8.8 gives the same).", rc.Name, rc.IP)
	if allow {
		fmt.Fprintln(stderr, "warning: "+where+" Running against it because -allow-real is set.")
		return true
	}
	if !interactive {
		fmt.Fprintln(stderr, where)
		fmt.Fprintln(stderr, "The emulator sends its requests to the real service. Add -allow-real to run against it.")
		return false
	}
	fmt.Fprintln(stderr, where)
	fmt.Fprint(stderr, "Do you really want to run against the real server? [y/N] ")
	line, _ := bufio.NewReader(in).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	fmt.Fprintln(stderr, "not run: no request was sent to the server.")
	return false
}

// defaultIdentityPath is the default of -identity, as shown in the help.
func defaultIdentityPath() string {
	p, err := emulator.DefaultIdentityPath()
	if err != nil {
		return "in the user config directory"
	}
	return p
}

// isTerminal reports whether w is a terminal, where the interactive view can be drawn.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
