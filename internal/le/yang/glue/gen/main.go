// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: ../compiled.go -- the compiler and generator shared with le.

// Command gen compiles built-in YANG without linking the generated packages.
package main

import (
	"encoding/json"
	"io"
	"os"

	"github.com/ze-software/ze/internal/core/opererr"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

const generateCommand = "go run ./internal/le/yang/glue/gen"

var actions = map[string]func(string, io.Writer) int{
	"check":         func(root string, out io.Writer) int { return checkGenerated(root, out, false) },
	"check-report":  func(root string, out io.Writer) int { return checkGenerated(root, out, true) },
	"check-sources": checkSourceHashes,
	"ensure":        ensureGenerated,
	"update-report": func(root string, out io.Writer) int { return writeGenerated(root, out, true) },
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout))
}

func run(args []string, out io.Writer) int {
	cwd, err := os.Getwd()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "Cannot find the Ze checkout for built-in YANG",
			"The generator reads and writes files in the checkout. Enter its root before retrying.", generateCommand))
		return 1
	}
	root, found := lepath.CheckoutContaining(cwd)
	if !found {
		leaction.ReportError(opererr.Wrap(lepath.ErrNoCheckout, "Cannot find the Ze checkout for built-in YANG",
			"The generator reads and writes files in the checkout. Enter its root before retrying.", generateCommand))
		return 1
	}
	if len(args) == 0 {
		return writeGenerated(root, out, false)
	}
	if len(args) == 1 {
		if action, found := actions[args[0]]; found {
			return action(root, out)
		}
	}
	return writeReport(out, "usage: "+generateCommand+" [check|check-report|check-sources|ensure|update-report]\n", 2)
}

func writeGenerated(root string, out io.Writer, structured bool) int {
	report, err := yangglue.WriteCompiled(root)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "Cannot generate the built-in YANG schema",
			"Correct the source or file error before retrying generation.", generateCommand))
		return 1
	}
	if structured {
		return writeJSONReport(out, report)
	}
	return writeReport(out, report.Text(), 0)
}

func ensureGenerated(root string, _ io.Writer) int {
	if _, err := yangglue.EnsureCompiled(root); err != nil {
		leaction.ReportError(opererr.Wrap(err, "Cannot prepare the built-in YANG cache",
			"Correct the source or file error before building Ze.", generateCommand+" ensure"))
		return 1
	}
	return 0
}

func checkGenerated(root string, out io.Writer, structured bool) int {
	report, err := yangglue.CheckCompiled(root)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "Cannot verify the generated YANG schema",
			"Correct the source or file error before regenerating the schema.", generateCommand))
		return 1
	}
	if structured {
		// A stale file is a verdict. The receiving le action sets its exit code
		// after decoding, so a failing Go subprocess means it had no verdict.
		return writeJSONReport(out, report)
	}
	if len(report.Stale) > 0 {
		return writeReport(out, report.Text(), 1)
	}
	return writeReport(out, report.Text(), 0)
}

func checkSourceHashes(root string, _ io.Writer) int {
	if _, refusal := yangglue.CheckDaemonYANGInputs(root); refusal != nil {
		leaction.ReportError(refusal)
		return 1
	}
	return 0
}

func writeReport(out io.Writer, report string, code int) int {
	if _, err := io.WriteString(out, report); err != nil {
		return reportWriteError(err)
	}
	return code
}

func writeJSONReport(out io.Writer, report any) int {
	if err := json.NewEncoder(out).Encode(report); err != nil {
		return reportWriteError(err)
	}
	return 0
}

func reportWriteError(err error) int {
	leaction.ReportError(opererr.Wrap(err, "Cannot write the YANG generator report",
		"Restore writable standard output to read the result.", generateCommand))
	return 1
}
