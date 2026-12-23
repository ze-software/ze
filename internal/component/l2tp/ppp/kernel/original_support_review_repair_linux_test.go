//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- exact support declarations.
// Related: original_attachment_linux.go -- compiled support is not original authority.

package kernel

import (
	"errors"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

// Literal native declarations distinguish known optional capabilities, reserved
// bits and each missing role requirement through the actual production probe.
func TestOriginalSupportDeclaredCapabilities(t *testing.T) {
	if got := OriginalPPPSupportRequirements(false); got != 6464 {
		t.Fatalf("session requirements %#x, want capture8, connect6, setlink11 and alias12", got)
	}
	if got := OriginalPPPSupportRequirements(true); got != 6592 {
		t.Fatalf("bridge requirements %#x, want capture8, bridge7, connect6, setlink11 and alias12", got)
	}
	for _, test := range []struct {
		name     string
		features uint32
		required uint32
		want     originalAttachmentStatus
	}{
		{"no-control-7646", 7646, 6464, originalAttachmentSupported},
		{"no-control-or-pair-6622", 6622, 6464, originalAttachmentSupported},
		{"minimal-6464", 6464, 6464, originalAttachmentSupported},
		{"optional-exact-pair", 7488, 6464, originalAttachmentSupported},
		{"bridge-minimal-6592", 6592, 6592, originalAttachmentSupported},
		{"missing-connect", 7582, 6464, originalAttachmentUnavailable},
		{"unit-mask-lacks-capture", 7390, 6464, originalAttachmentUnavailable},
		{"missing-bridge", 7518, 6592, originalAttachmentUnavailable},
		{"exact-pair-required", 7646, 1024, originalAttachmentSupported},
		{"exact-pair-missing", 6622, 1024, originalAttachmentUnavailable},
		{"full-8158", 8158, 6464, originalAttachmentSupported},
		{"optional-control-socket", 6976, 6464, originalAttachmentSupported},
		{"control-socket-required", 8158, 512, originalAttachmentSupported},
		{"control-socket-missing", 7646, 512, originalAttachmentUnavailable},
		// The 7.3 kernel's full declaration guards link attribute 70.
		{"kernel-7.3-full-2047", 2047, 6464, originalAttachmentUnavailable},
		{"kernel-7.3-full-2047-bridge", 2047, 6592, originalAttachmentUnavailable},
		{"full-missing-setlink", 6110, 6464, originalAttachmentUnavailable},
		{"full-missing-alias", 4062, 6464, originalAttachmentUnavailable},
		{"undeclared-13", 16350, 6464, originalAttachmentUnknown},
	} {
		t.Run(test.name, func(t *testing.T) {
			file, err := os.CreateTemp(t.TempDir(), "support-capabilities-")
			if err != nil {
				t.Fatal(err)
			}
			var calls, closes int
			result := inspectOriginalAttachmentWith(test.required, originalAttachmentProbeOps{
				open: func() (*os.File, error) { return file, nil },
				inspect: func(actual *os.File, reply *pppSupportReply) error {
					calls++
					if actual != file {
						t.Fatal("queried a different original file")
					}
					if *reply != (pppSupportReply{abi: 1}) {
						t.Fatalf("query payload %#v", *reply)
					}
					reply.features = test.features
					return nil
				},
				close: func(actual *os.File) error {
					closes++
					if actual != file {
						t.Fatal("closed a different original file")
					}
					return actual.Close()
				},
			})
			if result.status != test.want {
				t.Fatalf("features=%#x required=%#x: status=%v cause=%v", test.features, test.required, result.status, result.cause)
			}
			if calls != 1 {
				t.Fatalf("queries %d", calls)
			}
			if closes != 1 {
				t.Fatalf("closes %d", closes)
			}
			if _, err := file.Stat(); !errors.Is(err, os.ErrClosed) {
				t.Fatalf("probe file remains open: %v", err)
			}
			if test.want == originalAttachmentSupported {
				if result.cause != nil {
					t.Fatalf("supported declaration retained failure: %v", result.cause)
				}
			} else {
				if result.cause == nil {
					t.Fatal("refused declaration lost its cause")
				}
			}
		})
	}
}

// Preserve the old EBADF plus EIO input: failed cleanup must remain Unknown
// and retain both causes even when the inspected entry was not a declaration.
func TestOriginalSupportProbeDispatchCleanupUnknown(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "support-dispatch-close-")
	if err != nil {
		t.Fatal(err)
	}
	var calls, closes int
	result := inspectOriginalAttachmentWith(pppSupportSession, originalAttachmentProbeOps{
		open: func() (*os.File, error) { return file, nil },
		inspect: func(actual *os.File, reply *pppSupportReply) error {
			calls++
			if actual != file {
				t.Fatal("inspected another original file")
			}
			if *reply != (pppSupportReply{abi: 1}) {
				t.Fatalf("query payload %#v", *reply)
			}
			return unix.EBADF
		},
		close: func(actual *os.File) error {
			closes++
			if actual != file {
				t.Fatal("closed another original file")
			}
			return errors.Join(actual.Close(), unix.EIO)
		},
	})
	if result.status != originalAttachmentUnknown {
		t.Fatal("failed cleanup granted support or absence")
	}
	for _, cause := range []error{unix.EBADF, unix.EIO} {
		if !errors.Is(result.cause, cause) {
			t.Fatalf("lost cause %v: %v", cause, result.cause)
		}
	}
	if calls != 1 {
		t.Fatalf("queries %d", calls)
	}
	if closes != 1 {
		t.Fatalf("closes %d", closes)
	}
	if _, err := file.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("original probe file leaked: %v", err)
	}
}
