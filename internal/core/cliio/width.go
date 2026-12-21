// Design: docs/architecture/cli/output-and-pipes.md -- the width a human rendering fits
// Related: cliio.go -- the "-" token over the same standard streams

package cliio

import (
	"os"

	"golang.org/x/term"
)

// ScreenWidth answers the width, in columns, of the screen that will show what
// this process writes to stdout, and false when there is none.
//
// A stdout that is a terminal is that screen. A stdout that is a pipe is read
// by a pager or a filter whose own output normally reaches the terminal the
// command was typed at, which stderr or stdin still names, so `ze thanks |
// more` fits the screen as `ze thanks` does. A stdout that is a file has no
// screen, and neither does a pipe in a process with no terminal at all (cron, a
// CI job). Safe for concurrent use.
func ScreenWidth() (int, bool) {
	if width, ok := terminalWidth(os.Stdout); ok {
		return width, true
	}
	if !isPipe(os.Stdout) {
		return 0, false
	}
	if width, ok := terminalWidth(os.Stderr); ok {
		return width, true
	}
	// `2>/dev/null | more` leaves stdin alone naming the terminal.
	return terminalWidth(os.Stdin)
}

func isPipe(file *os.File) bool {
	info, err := file.Stat()
	// refuse-by-default: guards ScreenWidth -- a stdout that cannot be examined has no known screen, so output keeps full width.
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeNamedPipe != 0
}

func terminalWidth(file *os.File) (int, bool) {
	fd := int(file.Fd())
	if !term.IsTerminal(fd) {
		return 0, false
	}
	width, _, err := term.GetSize(fd)
	if err != nil {
		return 0, false
	}
	// A terminal that was never given a size reports 0 columns.
	if width <= 0 {
		return 0, false
	}
	return width, true
}
