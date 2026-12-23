// Design: docs/architecture/appliance/on-device-installer.md -- the steps after a whole image reach only the disk that was written
// Related: judge.go -- the judged disk, which the image is written through
// Related: run.go -- the steps that open the disk again by its name

package disk

import (
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/core/fetch"
	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// unfinishedInstallFix is the fix of a network install that stops after the
// whole image was written, while diskPath still names the written disk. By then
// that disk holds a finished Ze install, which the next run updates in place,
// under every answer.
//
// A network install writes the login after the image, and the update never
// writes it. The table at both ends of the disk is therefore cleared first, so
// that the next run finds no install to keep and writes the disk whole. An ISO
// image carries its login, so that update leaves only the growth undone.
func unfinishedInstallFix(diskPath string) string {
	var tb textbuf.Buffer
	return tb.Str("the image is on ").Str(diskPath).
		Str(", but unless the image carries a login of its own, the installed system has none, and another install over it does not add one. Check the disk connections, clear the first and last 34 sectors of that disk from another system, ").
		Str(acceptRoutes(sourceHTTP)).
		Str(", name the disk with ze.target, and start the installer again. The disk is then written whole, and everything on it is lost").String()
}

// writtenDiskLostFix is the fix of a *writtenDiskLostError. diskPath can name
// another system's disk by then, so the written one is told apart by what it
// is. The rest is as in unfinishedInstallFix.
func writtenDiskLostFix(source, diskPath string) string {
	var tb textbuf.Buffer
	tb.Str("the image is on the disk that had the name ").Str(diskPath).
		Str(" when the install started. Do not clear the disk that has this name now: it can be another one. Check the disk connections, and find the written disk by its model, serial number or size. ")
	if source == sourceISO {
		return tb.Str("Name it with ze.target, and start the installer again: it updates the written disk in place. On the installed system, run `").
			Str(fixStorageGrow).Str("` to give its storage the rest of the disk").String()
	}
	return tb.Str("Unless the image carries a login of its own, the system on it has none, and another install over it does not add one. Clear the first and last 34 sectors of the written disk from another system, ").
		Str(acceptRoutes(source)).
		Str(", name that disk with ze.target, and start the installer again. It is then written whole, and everything on it is lost").String()
}

// writtenDiskLostError says that a device name no longer leads to the disk the
// image was written to, or that nobody can tell. The install MUST stop on it.
type writtenDiskLostError struct {
	message string
}

func (e *writtenDiskLostError) Error() string { return e.message }

// writeWholeImageAndRelease runs write as writeAndRelease does, on a disk the
// judgment could identify. Another one is not written: the steps after the
// image could not tell it from a disk that took its name.
func (decision *diskDecision) writeWholeImageAndRelease(write func(disk gptdisk.Disk) error) error {
	if decision.sequenceErr != nil {
		return errors.Join(
			fmt.Errorf("%s could not be identified, so nothing was written to it: %w: %w", decision.diskPath, decision.sequenceErr, fetch.ErrNoRetry),
			decision.release(),
		)
	}
	return decision.writeAndRelease(write)
}

// confirmWritten answers nil when device, the written disk or a partition of
// it, still belongs to the disk the image was written to, and a
// *writtenDiskLostError otherwise. The caller MUST call it right before it
// changes anything through that name.
func (decision *diskDecision) confirmWritten(device string) error {
	var tb textbuf.Buffer
	sequence, err := deviceSequence(device)
	if err != nil {
		return &writtenDiskLostError{message: tb.Str("the image was written, and then ").Str(device).Str(" could not be checked (").
			Str(err.Error()).Str("), so this installer cannot tell whether it is still the same disk. It wrote nothing more, and the install is not finished.").String()}
	}
	if sequence != decision.sequence {
		return &writtenDiskLostError{message: tb.Str(device).
			Str(" is not the disk this installer wrote: that disk was disconnected and another one took its name. Nothing was written to the other disk, and the install is not finished.").String()}
	}
	return nil
}
