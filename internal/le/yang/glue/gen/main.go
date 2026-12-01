// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: ../compiled.go -- the compiler and generator shared with le.

// Command gen compiles built-in YANG without linking the generated packages.
package main

import (
	"io"
	"os"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

const generateCommand = "go run ./internal/le/yang/glue/gen"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout))
}

func run(args []string, out io.Writer) int {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "Cannot find the Ze checkout for built-in YANG",
			"The generator reads and writes files in the checkout. Enter its root before retrying.", generateCommand))
		return 1
	}
	if len(args) == 0 {
		report, err := yangglue.WriteCompiled(root)
		if err != nil {
			leaction.ReportError(opererr.Wrap(err, "Cannot generate the built-in YANG schema",
				"Correct the source or file error before retrying generation.", generateCommand))
			return 1
		}
		return writeReport(out, report.Text(), 0)
	}
	if len(args) == 1 && args[0] == "check-sources" {
		return checkSources(root, out)
	}
	return writeReport(out, "usage: "+generateCommand+" [check-sources]\n", 2)
}

func checkSources(root string, out io.Writer) int {
	changed, err := yangglue.CheckCompiledSources(root)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "Cannot verify the compiled YANG source hashes",
			"Regenerate the schema after correcting any source or file error.", generateCommand))
		return 1
	}
	if len(changed) == 0 {
		return 0
	}
	var report textbuf.Buffer
	for _, path := range changed {
		report.Str("stale compiled YANG source: ").Str(path).Byte('\n')
	}
	report.Str("Regenerate the compiled schema with ").Str(generateCommand).Str(".\n")
	return writeReport(out, report.String(), 1)
}

func writeReport(out io.Writer, report string, code int) int {
	if _, err := io.WriteString(out, report); err != nil {
		leaction.ReportError(opererr.Wrap(err, "Cannot write the YANG generator report",
			"Restore writable standard output to read the result.", generateCommand))
		return 1
	}
	return code
}
