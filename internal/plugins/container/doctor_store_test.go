// Design: docs/architecture/container/image-store.md -- the doctor codes the image store owns

package container

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// TestStoreDiagnosticCodesRegisterFromThePlugin proves each code of the image
// store's doctor table resolves in the code registry once the plugin is
// linked, with a title and an explanation, and that the six codes a fetch
// raises are declared as event codes.
//
// Method: the plugin's init() ran when this package was loaded, so the test
// looks each code up in the registries the doctor reads.
//
// MUTATION: drop storeDiagnosticCodes from registerContainerDiagnosticCodes.
// Every lookup then answers nil, and the event codes refuse to register.
func TestStoreDiagnosticCodesRegisterFromThePlugin(t *testing.T) {
	owned := []string{
		codeStoreUnwritable, codeStoreFull,
		codeKernelQuotaUnavailable, codeKernelQuotaUnknown,
		codeStorageQuotaUnavailable, codeStorageQuotaUnknown,
		codeStorageFull,
		codeRegistryUnreachable, codeRegistryAuthRefused,
		codeImageNotFound, codeImageDigestMismatch, codeImageRefused, codeFetchNoSpace,
	}
	if len(storeDiagnosticCodes) != len(owned) {
		t.Fatalf("the store's code table holds %d codes, want the %d of its doctor table", len(storeDiagnosticCodes), len(owned))
	}
	for _, code := range owned {
		meta := diagnostic.Lookup(code)
		if meta == nil {
			t.Errorf("code %s is not in the code registry", code)
			continue
		}
		if meta.Title == "" {
			t.Errorf("code %s has no title", code)
		}
		if meta.Description == "" {
			t.Errorf("code %s has no explanation", code)
		}
	}
	events := diagnostic.EventCodes()
	for _, code := range []string{
		codeRegistryUnreachable, codeRegistryAuthRefused, codeImageNotFound,
		codeImageDigestMismatch, codeImageRefused, codeFetchNoSpace,
	} {
		if !slices.Contains(events, code) {
			t.Errorf("code %s is not declared as an event code", code)
		}
	}
}

// TestEveryStoreCodeIsDescribed proves every doctor code referenced by
// storeDoctorChecks and storeDiagnosticCodes resolves with non-empty Title,
// Description and Examples.
func TestEveryStoreCodeIsDescribed(t *testing.T) {
	seen := map[string]bool{}
	var codes []string
	add := func(code string) {
		if seen[code] {
			return
		}
		seen[code] = true
		codes = append(codes, code)
	}
	for i := range storeDoctorChecks {
		for _, code := range storeDoctorChecks[i].decl.Codes {
			add(code)
		}
	}
	for i := range storeDiagnosticCodes {
		add(storeDiagnosticCodes[i].Code)
	}
	if len(codes) == 0 {
		t.Fatal("no store doctor codes found")
	}
	for _, code := range codes {
		meta := diagnostic.Lookup(code)
		if meta == nil {
			t.Errorf("code %s is not registered in diagnostic registry", code)
			continue
		}
		if meta.Title == "" {
			t.Errorf("code %s has empty Title", code)
		}
		if meta.Description == "" {
			t.Errorf("code %s has empty Description", code)
		}
		if len(meta.Examples) == 0 {
			t.Errorf("code %s has no Examples", code)
		}
	}
}

// TestStoreUnwritableCheck proves container-store reports codeStoreUnwritable
// with both the appliance read-only kernel log fix and the distribution chmod
// fix passed through verbatim from the store check.
func TestStoreUnwritableCheck(t *testing.T) {
	cases := []struct {
		name    string
		refusal *opererr.Error
		wantFix string
	}{
		{
			name: "read-only filesystem",
			refusal: opererr.New(
				"the container store /perm/var/lib/ze/container is on a read-only filesystem",
				"images, layers and volumes must be written there",
				FixShowKernelLog,
			),
			wantFix: FixShowKernelLog,
		},
		{
			name: "not writable directory",
			refusal: opererr.Wrap(
				errors.New("permission denied"),
				"the container store /var/lib/ze/container is not writable",
				"images, layers and volumes are written there by the user ze runs as",
				"chmod 0700 /var/lib/ze/container",
			),
			wantFix: "chmod 0700 /var/lib/ze/container",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sup := newSupervisor(slogutil.DiscardLogger(), nil, func(StoreNotices) Store {
				return checkedStore{refusal: tc.refusal}
			}, nil)
			findings, err := sup.answerDoctorCheck("container-store")
			if err != nil {
				t.Fatalf("answerDoctorCheck: %v", err)
			}
			if len(findings) != 1 {
				t.Fatalf("got %d findings, want 1: %+v", len(findings), findings)
			}
			if findings[0].Code != codeStoreUnwritable {
				t.Errorf("code = %q, want %q", findings[0].Code, codeStoreUnwritable)
			}
			if findings[0].Fix != tc.wantFix {
				t.Errorf("fix = %q, want %q", findings[0].Fix, tc.wantFix)
			}
			if !strings.Contains(findings[0].Message, tc.refusal.Problem()) {
				t.Errorf("message %q does not contain %q", findings[0].Message, tc.refusal.Problem())
			}
		})
	}
}
