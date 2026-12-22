// Design: docs/guide/audit.md -- a file of refused logins that cannot be read whole
// Related: store.go -- recordFile.load, which finds the damage, and publish, which replaces the file

package audit

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// auditReportSource names the audit log on the report bus.
	auditReportSource = "audit"
	// codeAuditRecordFailed is the code of the doctor check that reports the
	// audit log's files (internal/component/doctor/checks_audit.go).
	codeAuditRecordFailed = "doctor-audit-record-failed"
	// auditReportWindow bounds how often one file or directory raises an event.
	auditReportWindow = time.Minute
	// auditFixShort is the fix of an event whose own fix names a path too long
	// for the report bus.
	auditFixShort = "ze show audit"
	// damagedStamp is the UTC time in the second name of a damaged file: when
	// the file was last written. Every try finds the same name, also after a
	// restart.
	damagedStamp = "20060102T150405.000000000Z"
)

// linkFile gives a file a second name. A test replaces it to stand for a
// filesystem that has no hard links.
var linkFile = os.Link

// keepDamaged gives the damaged file a second name, so the rename that replaces
// it does not lose the lines Ze could not read. It answers that name, or an
// empty one when the file is gone and nothing is left to keep.
//
// The file keeps its own name throughout. A stop at any point before the rename
// that follows leaves the damage under that name, and the next Open finds it.
func (f *recordFile) keepDamaged() (string, error) {
	info, err := os.Stat(f.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("keep the damaged audit log under another name: %w", err)
	}
	aside := f.path + ".damaged-" + info.ModTime().UTC().Format(damagedStamp)

	linkErr := linkFile(f.path, aside)
	switch {
	case linkErr == nil:
	case errors.Is(linkErr, os.ErrExist):
		// An earlier try made it, unless another file took the name.
		same, err := sameContent(f.path, aside)
		if err != nil {
			return "", fmt.Errorf("compare the damaged audit log with %s: %w", aside, err)
		}
		if !same {
			return "", fmt.Errorf("keep the damaged audit log: another file is named %s", aside)
		}
	default:
		if err := copyFile(f.path, aside); err != nil {
			return "", fmt.Errorf("keep the damaged audit log under another name: %w", errors.Join(linkErr, err))
		}
	}
	syncDirectory(f.path)
	return aside, nil
}

// copyFile copies the file at path to the name aside, for a filesystem that
// refuses a hard link. The copy takes that name only once it is whole and on
// the disk, so a name that exists always holds a whole copy.
func copyFile(path, aside string) error {
	data, err := os.ReadFile(path) //nolint:gosec // the path is derived from the operator-configured audit log path
	if err != nil {
		return err
	}
	staged := aside + ".tmp"
	if err := stageFile(staged, data, true); err != nil {
		return err
	}
	if err := os.Rename(staged, aside); err != nil {
		return errors.Join(err, os.Remove(staged))
	}
	return nil
}

// sameContent reports whether two names hold the same bytes. Two names of one
// file do, and that file is not read.
func sameContent(a, b string) (bool, error) {
	infoA, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	infoB, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	if os.SameFile(infoA, infoB) {
		return true, nil
	}
	dataA, err := os.ReadFile(a) //nolint:gosec // the path is derived from the operator-configured audit log path
	if err != nil {
		return false, err
	}
	dataB, err := os.ReadFile(b) //nolint:gosec // the path is derived from the operator-configured audit log path
	if err != nil {
		return false, err
	}
	return bytes.Equal(dataA, dataB), nil
}

// reportDamage tells the operator that the file at path was replaced, and the
// name the damaged one is kept under. The caller MUST call it only once the new
// file is in place.
func reportDamage(path, aside string, damage error) {
	var message, fix textbuf.Buffer
	message.Str("the refused logins file ").Str(path).
		Str(" could not be read whole, so refused logins may be missing from ze show audit. ").
		Str("Ze kept each line it could read, and kept the damaged file as ").Str(aside).
		Str(": ").Err(damage)
	fix.Str("ls -l ").Str(aside)
	slogutil.Logger("audit").Warn("refused logins file could not be read whole",
		"code", codeAuditRecordFailed, "path", path, "kept-as", aside, "error", damage, "fix", fix.String())
	raiseAuditEvent(path, message.String(), fix.String())
}

// raiseAuditEvent raises one error event about the file or directory subject,
// and reports whether it did. The bus drops an event with a field over its
// limit, so a long path is named by its last element, and a long fix gives way
// to a short one.
func raiseAuditEvent(subject, message, fix string) bool {
	if len(subject) > report.SubjectMax {
		subject = filepath.Base(subject)
	}
	if len(fix) > report.FixMax {
		fix = auditFixShort
	}
	return report.RaiseErrorFixOnce(auditReportSource, codeAuditRecordFailed, subject,
		report.FitMessage(message), fix, auditReportWindow)
}
