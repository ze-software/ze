// Design: docs/functional-tests.md -- ExaBGP compatibility populations
// Related: cmd_exabgp.go -- the runner these helpers serve

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"

	"github.com/ze-software/ze/internal/test/runner"
)

// exabgpConfigDir answers the directory a suite's `option=file:` lines name
// their configs in. A population copied from an ExaBGP release (old-4.2,
// old-5.0) carries that release's configurations and helpers in an etc of its
// own, because they share names with the ones the api population holds and
// differ from them. Every other population uses the etc they share.
func exabgpConfigDir(root, suiteName string) (string, error) {
	own := filepath.Join(root, suiteName, exabgpConfigDirName)
	info, err := os.Stat(own)
	if errors.Is(err, fs.ErrNotExist) {
		return filepath.Join(root, exabgpConfigDirName), nil
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		var tb textbuf.Buffer
		return "", errors.New(tb.Str(own).
			Str(" is not a directory: a population's etc holds the configs its cases name, so move the file away").String())
	}
	return own, nil
}

// checkExaBGPAllowedPair binds a reason to exactly one kind of proof: a
// diagnostic from migration, or wire differences checked by the mock.
func checkExaBGPAllowedPair(ciFile string, test *exabgpTestEntry) error {
	if test.wireAllowance {
		if test.allowedError != "" {
			return fmt.Errorf("%s mixes wire differences and %s: declare either wire differences or a migration refusal", ciFile, exabgpAllowedErrorOption)
		}
		if test.allowed == "" {
			return fmt.Errorf("%s declares wire differences but no %s: add the reason they differ from the release", ciFile, exabgpAllowedOption)
		}
		return nil
	}
	if test.allowed != "" && test.allowedError == "" {
		return fmt.Errorf("%s carries %s but no %s or wire declaration: name the migration diagnostic or the exact wire differences", ciFile, exabgpAllowedOption, exabgpAllowedErrorOption)
	}
	if test.allowed == "" && test.allowedError != "" {
		return fmt.Errorf("%s carries %s but no %s: add the reason this migration differs from the release", ciFile, exabgpAllowedErrorOption, exabgpAllowedOption)
	}
	return nil
}

// exabgpMigrationRefusal holds stderr from the migration process whose normal
// error exit refused a fixture. Only that diagnostic can excuse a migration.
type exabgpMigrationRefusal struct {
	failure    error
	diagnostic string
}

func (r *exabgpMigrationRefusal) Error() string { return r.failure.Error() }
func (r *exabgpMigrationRefusal) Unwrap() error { return r.failure }

// judgeExaBGPAllowed accepts a completed Ze wire comparison with a reason,
// or the stated migration refusal. Release proof always uses the raw verdict.
func judgeExaBGPAllowed(test *exabgpTestEntry, passed bool, dut exabgpDUT) bool {
	if test.allowed == "" {
		return passed
	}
	if dut != exabgpDUTZe {
		return passed
	}

	rec := test.record
	if test.wireAllowance {
		if !passed {
			return false
		}
	} else {
		if passed {
			rec.SetState(runner.StateFail)
			rec.Error = fmt.Errorf("%s passes, yet carries %s%s: the difference is gone, so delete that line", test.ciFile, exabgpAllowedOption, test.allowed)
			return false
		}
		refusal, ok := errors.AsType[*exabgpMigrationRefusal](rec.Error)
		if !ok {
			rec.Error = fmt.Errorf("%s failed, but not with the allowed text %q from a migration refusal: %w", test.ciFile, test.allowedError, rec.Error)
			return false
		}
		if !strings.Contains(refusal.diagnostic, test.allowedError) {
			rec.Error = fmt.Errorf("%s failed, but not with the allowed text %q from migration: %w", test.ciFile, test.allowedError, rec.Error)
			return false
		}
	}
	rec.SetState(runner.StateSkip)
	rec.Error = nil
	rec.SkipReason = "allowed: " + test.allowed
	return true
}
