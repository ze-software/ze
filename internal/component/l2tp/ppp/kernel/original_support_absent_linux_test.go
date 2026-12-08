//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- positive PPP dependency.
// Related: original_attachment_linux.go -- OriginalPPPSupportAbsent.

package kernel

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// VALIDATES: OriginalPPPSupportAbsent answers true for the Unavailable refusal,
// for both of its causes and through a caller's wrap, and the refusal still
// renders and unwraps to its cause.
// PREVENTS: a test that gates on the kernel's support reading a lacking kernel
// as anything else, or the marker changing the refusal's operator text.
func TestOriginalPPPSupportAbsentNamesTheUnavailableRefusal(t *testing.T) {
	missing := fmt.Errorf("PPP support declaration lacks required feature bits %#x (declared %#x)",
		pppSupportCapture, pppSupportConnect)
	for _, cause := range []error{unix.ENOTTY, missing} {
		refusal := originalAttachmentUnavailableRefusal(cause)
		if !OriginalPPPSupportAbsent(refusal) {
			t.Errorf("the Unavailable refusal for %v is not read as absent support", cause)
		}
		if !OriginalPPPSupportAbsent(fmt.Errorf("start client: %w", refusal)) {
			t.Errorf("a caller's wrap of the Unavailable refusal for %v hides the absence", cause)
		}
		if !errors.Is(refusal, cause) {
			t.Errorf("the Unavailable refusal no longer unwraps to its cause %v", cause)
		}
		if !strings.Contains(refusal.Error(), ": "+cause.Error()+"\n") {
			t.Errorf("the Unavailable refusal renders without its cause %q:\n%s", cause, refusal)
		}
	}
}

// VALIDATES: OriginalPPPSupportAbsent answers false for an inspection that
// could not answer, a late operation refusal, a bare ENOTTY and nil.
// PREVENTS: a failed inspection, which establishes no kernel absence, being
// read as absent support, so that a test skips where it must fail.
func TestOriginalPPPSupportAbsentRefusesEveryOtherError(t *testing.T) {
	for name, err := range map[string]error{
		"unknown": originalAttachmentUnknownRefusal(unix.EACCES),
		"unknown on ENOTTY joined with a close error": originalAttachmentUnknownRefusal(
			errors.Join(unix.ENOTTY, unix.EIO)),
		"late operation refusal": originalAttachmentRefusal(unix.ENOTTY),
		"bare ENOTTY":            unix.ENOTTY,
		"nil":                    nil,
	} {
		if OriginalPPPSupportAbsent(err) {
			t.Errorf("%s (%v) is read as absent original-resource PPP support", name, err)
		}
	}
}
