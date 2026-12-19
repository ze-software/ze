// Design: docs/functional-tests.md -- process orchestration, a config that names an absolute path of the work directory
// Related: register_expand_workdir.go -- the registration of this writer

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// workdirPlaceholder is the word of a source file that stands for the test's
// work directory.
const workdirPlaceholder = "@WORKDIR@"

// expandWorkdir implements `le test fixture runner/expand-workdir <src> <dst>`:
// it writes src to dst with each placeholder replaced by the absolute work
// directory with every symbolic link resolved, which is what `pwd -P` prints.
func expandWorkdir(_ context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: runner/expand-workdir <src> <dst>")
	}
	source, destination := args[0], args[1]
	content, err := os.ReadFile(source) //nolint:gosec // the .ci names a file of its own work directory
	if err != nil {
		return fmt.Errorf("read the source: %w", err)
	}
	if !strings.Contains(string(content), workdirPlaceholder) {
		return fmt.Errorf("%s holds no %s, so there is nothing to expand", source, workdirPlaceholder)
	}
	directory, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("read the work directory: %w", err)
	}
	directory, err = filepath.EvalSymlinks(directory)
	if err != nil {
		return fmt.Errorf("resolve the work directory: %w", err)
	}
	if err := busWriteAtomicFile(destination, strings.ReplaceAll(string(content), workdirPlaceholder, directory)); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("OK: wrote ").Str(destination).Byte('\n').StdOut()
}
