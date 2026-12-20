package emulator

import (
	"context"
	"fmt"
	"io"
	"time"
)

// Limits of the walk, so it stays short on big lists (Radio-Browser has thousands of stations).
const (
	defaultMaxDirs  = 10 // directories of the start page that are opened
	defaultPlays    = 2  // stations or episodes played in each listing
	defaultSubPlays = 1  // stations or episodes played in the sub-directory that is played
	// defaultMaxSubDirs is how many sub-directories of a directory are tried, in order, until one has
	// something to play (a new radio has empty podcast and station lists before its own streams)
	defaultMaxSubDirs = 6
)

// reporter writes one line per step and the warnings and errors of the step.
type reporter struct {
	w        io.Writer
	verbose  bool
	failed   int
	warnings int
}

// exchanges writes each request of a view with the Host it was sent with, the address it went to, and the
// status and the headers that matter for a radio.
func (r *reporter) exchanges(exs []Exchange) {
	if !r.verbose {
		return
	}
	for _, ex := range exs {
		fmt.Fprintf(r.w, "       > %s %s  Host: %s  via %s\n", ex.Method, ex.URL, ex.Host, ex.Dialed)
		if ex.Err != nil {
			fmt.Fprintf(r.w, "       < error: %v\n", ex.Err)
			continue
		}
		fmt.Fprintf(r.w, "       < %s  Content-Length: %s  Content-Type: %s  (%s)\n", ex.StatusText,
			orDash(ex.Received.Get("Content-Length")), orDash(ex.Received.Get("Content-Type")), ex.Took.Round(time.Millisecond))
		if ex.Note != "" {
			fmt.Fprintf(r.w, "       note: %s\n", ex.Note)
		}
		for _, hop := range ex.Redirects {
			fmt.Fprintf(r.w, "       redirect to %s\n", hop)
		}
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// step writes the result of one step: ok, warn or FAIL, then its warnings and errors.
func (r *reporter) step(name string, fs []Finding) {
	status := "ok  "
	for _, f := range fs {
		switch f.Level {
		case LevelError:
			status = "FAIL"
			r.failed++
		case LevelWarn:
			if status == "ok  " {
				status = "warn"
			}
			r.warnings++
		}
	}
	fmt.Fprintf(r.w, "%s %s\n", status, name)
	for _, f := range fs {
		if f.Level >= LevelWarn {
			fmt.Fprintf(r.w, "       %s: %s\n", f.Level, f.Text)
		}
	}
}

// view reports a view: its requests (with -v), then its findings.
func (r *reporter) view(name string, v View) {
	r.exchanges(v.Exchanges)
	r.step(name, viewFindings(v))
}

// viewFindings are the findings of a view, and those of the stream and logo of a detail view.
func viewFindings(v View) []Finding {
	fs := append([]Finding{}, v.Findings...)
	if v.Kind == KindDetail && v.Detail != nil {
		if v.Detail.Stream != nil {
			fs = append(fs, v.Detail.Stream.Findings...)
		}
		if v.Detail.Logo != nil {
			fs = append(fs, v.Detail.Logo.Findings...)
		}
	}
	return fs
}

// walk does what the radio does with the server, as the walk of a script runs it: the start page, the
// directories on it (up to defaultMaxDirs), in each the first stations or episodes played, and in each
// directory the first sub-directory (of up to defaultMaxSubDirs) that has something to play, which is
// played, and back. It returns the start page. Every step is reported to r.
func walk(ctx context.Context, s *Session, r *reporter) View {
	start := s.Start(ctx)
	r.view("start page", start)

	dirs := 0
	for i, it := range start.Items {
		if it.Type != "Dir" {
			continue
		}
		if dirs == defaultMaxDirs {
			break
		}
		dirs++
		dv, err := s.Open(ctx, start, i)
		if err != nil {
			r.step(fmt.Sprintf("open %q", it.Title()), []Finding{errf("%v", err)})
			continue
		}
		r.view(fmt.Sprintf("directory %q", it.Title()), dv)
		playFirst(ctx, s, r, dv, defaultPlays)

		tried := 0
		for j, sit := range dv.Items {
			if sit.Type != "Dir" {
				continue
			}
			if tried == defaultMaxSubDirs {
				break
			}
			tried++
			sv, err := s.Open(ctx, dv, j)
			if err != nil {
				r.step(fmt.Sprintf("open sub-directory %q", sit.Title()), []Finding{errf("%v", err)})
				break
			}
			r.view(fmt.Sprintf("  sub-directory %q", sit.Title()), sv)
			played := hasType(sv, "Station", "ShowEpisode")
			if played {
				playFirst(ctx, s, r, sv, defaultSubPlays)
			}
			if sv.Previous == "" {
				break // no way back; the missing Previous item is already reported for this list
			}
			bv, err := s.Back(ctx, sv)
			if err != nil {
				r.step("back", []Finding{errf("%v", err)})
				break
			}
			r.view(fmt.Sprintf("  back to %q", dv.Title), bv) // every back is reported: its checks and request
			if played {
				break
			}
		}
	}
	return start
}

// playFirst opens the first n stations or episodes of a view.
func playFirst(ctx context.Context, s *Session, r *reporter, v View, n int) {
	done := 0
	for i, it := range v.Items {
		if done == n {
			return
		}
		if it.Type != "Station" && it.Type != "ShowEpisode" {
			continue
		}
		done++
		pv, err := s.Open(ctx, v, i)
		if err != nil {
			r.step(fmt.Sprintf("play %q", it.Title()), []Finding{errf("%v", err)})
			continue
		}
		r.view(fmt.Sprintf("  play %q", it.Title()), pv)
	}
}

// hasType reports whether the view has an item of one of the types.
func hasType(v View, types ...string) bool {
	for _, it := range v.Items {
		if contains(types, it.Type) {
			return true
		}
	}
	return false
}

// PrintStart writes the start page as a list, for a stdout that is not a terminal. It returns 1 if the
// start page has an error.
func PrintStart(ctx context.Context, s *Session, w io.Writer, verbose bool) int {
	v := s.Start(ctx)
	if verbose {
		(&reporter{w: w, verbose: true}).exchanges(v.Exchanges)
	}
	fmt.Fprintf(w, "%s radio, %s %s, identity mac %s, rid %s\n\n", s.target.Radio, s.target.Mode, s.target.Input, s.id.MAC, s.id.RID)
	for i, it := range v.Items {
		fmt.Fprintf(w, "%3d  %-13s %s\n", i+1, it.Type, it.Title())
	}
	failed := 0
	fmt.Fprintln(w)
	for _, f := range v.Findings {
		if f.Level == LevelError {
			failed++
		}
		fmt.Fprintf(w, "%s: %s\n", f.Level, f.Text)
	}
	if failed > 0 {
		return 1
	}
	return 0
}
