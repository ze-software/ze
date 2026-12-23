// Design: docs/architecture/system-architecture.md -- le perf track subcommand

package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/perf"
	"github.com/ze-software/ze/internal/perf/report"
)

func cmdTrack(args []string) int {
	fs := flag.NewFlagSet("le perf track", flag.ContinueOnError)

	md := fs.Bool("md", true, "Markdown output (default)")
	html := fs.Bool("html", false, "HTML output")
	check := fs.Bool("check", false, "Compare the newest two runs (exit non-zero on a regression, or with fewer than two runs)")
	last := fs.Int("last", 0, "Display/check last N entries (0 = all); validate every raw entry first")
	thresholdConvergence := fs.Int("threshold-convergence", 20, "Convergence regression threshold (%)")
	thresholdThroughput := fs.Int("threshold-throughput", 20, "Throughput regression threshold (%)")
	thresholdP99 := fs.Int("threshold-p99", 30, "P99 latency regression threshold (%)")

	fs.Usage = func() {
		fmt.Fprint(os.Stderr, "Usage: le perf track [flags] <history.ndjson>\n\nTrack performance history and detect regressions from an NDJSON file.\nEvery raw row must have zero routes-lost and recorded convergence-ms before\n--last or output, including --check. Explicit zero convergence is valid.\nStdout write errors fail; already-written bytes cannot be rolled back.\n\nExamples:\n  le perf track history.ndjson\n  le perf track --check history.ndjson\n  le perf track --html history.ndjson > trend.html\n  le perf track --check --threshold-convergence 15 history.ndjson\n\nFlags:\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		// A help word is a question the flag set already answered by printing
		// its usage, so it is not a failure.
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}

	files := fs.Args()
	if len(files) == 0 {
		fmt.Fprintf(os.Stderr, "error: NDJSON history file is required\n")
		return 1
	}

	if len(files) > 1 {
		fmt.Fprintf(os.Stderr, "error: only one history file is supported\n")
		return 1
	}

	f, err := cliio.OpenReader(files[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: opening %s: %v\n", files[0], err)
		return 1
	}
	defer func() {
		if err := f.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "warning: closing %s: %v\n", files[0], err)
		}
	}()

	results, err := perf.ReadNDJSON(f)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: reading %s: %v\n", files[0], err)
		return 1
	}

	if len(results) == 0 {
		fmt.Fprintf(os.Stderr, "error: no results found in %s\n", files[0])
		return 1
	}

	if err := report.ValidateResults(results); err != nil {
		fmt.Fprintf(os.Stderr, "error: comparing %s: %v\n", files[0], err)
		return 1
	}

	// Apply --last filter.
	if *last > 0 && *last < len(results) {
		results = results[len(results)-*last:]
	}

	if *check {
		// One run has nothing to be compared with. Answering "no regressions"
		// over it would report a comparison that did not happen.
		if len(results) < 2 {
			var why, line textbuf.Buffer
			why.Str("It compares the newest run with the run before it, and it has one run to read from ").Str(files[0]).
				Str(". Record another run on the machine that recorded this one, or give --last 2 or more")
			line.Str("error: ").Err(opererr.New("The performance check cannot detect a regression yet",
				why.String(), "./le perf record evidence")).Byte('\n').StdErr() //nolint:errcheck // CLI output

			return 1
		}

		thresholds := perf.Thresholds{
			ConvergencePct: *thresholdConvergence,
			ThroughputPct:  *thresholdThroughput,
			P99Pct:         *thresholdP99,
		}

		regressions := perf.CheckHistory(results, thresholds, *last)
		if len(regressions) > 0 {
			for _, r := range regressions {
				fmt.Fprintf(os.Stderr, "regression: %s\n", r.Message)
			}

			return 1
		}

		fmt.Fprintf(os.Stderr, "no regressions detected\n")

		return 0
	}

	// --html overrides --md.
	format := "md"
	if *html {
		*md = false
		format = "html"
	}

	_ = *md // Consumed via format selection above.

	if err := report.Trend(results, os.Stdout, format); err != nil {
		fmt.Fprintf(os.Stderr, "error: generating trend report: %v\n", err)
		return 1
	}

	return 0
}
