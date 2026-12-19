// Design: docs/functional-tests.md -- process orchestration, a file of a chosen size
// Related: register_fill_file.go -- the registration of this writer

package fixture

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// fillFileOctetsMax bounds one file, so a mistyped count fails by name rather
// than filling the disk.
const fillFileOctetsMax = 64 << 20

// fillFile implements `le test fixture runner/fill-file <path> <octets>`: the
// file holds exactly that many `x`, and no newline.
func fillFile(_ context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: runner/fill-file <path> <octets>")
	}
	octets, err := strconv.Atoi(args[1])
	if err != nil {
		return fmt.Errorf("parse the octet count: %w", err)
	}
	if octets < 0 {
		return fmt.Errorf("%d octets: a file cannot hold fewer than 0", octets)
	}
	if octets > fillFileOctetsMax {
		return fmt.Errorf("%d octets is over the %d this fixture writes", octets, fillFileOctetsMax)
	}
	if err := busWriteAtomicFile(args[0], strings.Repeat("x", octets)); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("OK: wrote ").Int(int64(octets)).Str(" octets\n").StdOut()
}
