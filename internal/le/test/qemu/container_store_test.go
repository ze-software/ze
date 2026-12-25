// Design: docs/architecture/testing/qemu-integration.md -- a proof that boots an image

package testqemu

import (
	"strings"
	"testing"
)

// VALIDATES: judgeContainerStoreTotals accepts caps-enforced=true with the
// expected layer size and rejects false caps, missing layers, wrong sizes, and
// invalid JSON.
func TestJudgeContainerStoreTotals(t *testing.T) {
	okDoc := `{"caps-enforced":true,"layers":[{"instance":"app","digest":"sha256:abc","size":2097152,"used":4096}]}`
	if reason := judgeContainerStoreTotals(okDoc); reason != "" {
		t.Fatalf("unexpected failure: %s", reason)
	}
	if reason := judgeContainerStoreTotals(`{"caps-enforced":false,"layers":[{"instance":"app","size":2097152}]}`); reason == "" {
		t.Fatal("expected failure when caps-enforced=false")
	}
	if reason := judgeContainerStoreTotals(`{"caps-enforced":true,"layers":[{"instance":"app","size":1048576}]}`); reason == "" {
		t.Fatal("expected failure when layer size mismatches")
	}
	if reason := judgeContainerStoreTotals(`{"caps-enforced":true,"layers":[]}`); reason == "" {
		t.Fatal("expected failure when layer entry is missing")
	}
	if reason := judgeContainerStoreTotals("not-json"); reason == "" {
		t.Fatal("expected failure on invalid JSON")
	}
}

// VALIDATES: judgeContainerVolume verifies instance, name, byte size, and
// state in `show container volume list | json`.
func TestJudgeContainerVolume(t *testing.T) {
	okDoc := `[{"instance":"app","name":"data","size":1048576,"used":4096,"state":"in-use"}]`
	if reason := judgeContainerVolume(okDoc); reason != "" {
		t.Fatalf("unexpected failure: %s", reason)
	}
	if reason := judgeContainerVolume(`[{"instance":"app","name":"data","size":2097152,"used":4096,"state":"in-use"}]`); reason == "" {
		t.Fatal("expected failure on mismatched volume size")
	}
	if reason := judgeContainerVolume(`[{"instance":"app","name":"data","size":1048576,"used":4096,"state":"orphan"}]`); reason == "" {
		t.Fatal("expected failure on mismatched volume state")
	}
	if reason := judgeContainerVolume(`[]`); reason == "" {
		t.Fatal("expected failure when volume is missing")
	}
}

// VALIDATES: judgeQuotaDoctor rejects unavailable/unknown quota codes and
// judgeQuotaDoctorHasStorageFull requires a warning storage-full finding.
func TestJudgeQuotaDoctor(t *testing.T) {
	clean := `{"diagnostics":[]}`
	if reason := judgeQuotaDoctor(clean); reason != "" {
		t.Fatalf("unexpected failure on clean doctor: %s", reason)
	}
	unavailable := `{"diagnostics":[{"code":"doctor-container-kernel-quota-unavailable","severity":"error","message":"no prjquota"}]}`
	if reason := judgeQuotaDoctor(unavailable); reason == "" {
		t.Fatal("expected failure for unavailable quota code")
	}
	unknown := `{"diagnostics":[{"code":"doctor-container-kernel-quota-unknown","severity":"warning","message":"cannot probe"}]}`
	if reason := judgeQuotaDoctor(unknown); reason == "" {
		t.Fatal("expected failure for unknown quota code")
	}
	storageUnavailable := `{"diagnostics":[{"code":"doctor-container-storage-quota-unavailable","severity":"error","message":"no prjquota"}]}`
	if reason := judgeQuotaDoctor(storageUnavailable); reason == "" {
		t.Fatal("expected failure for storage-quota unavailable code")
	}
	storageUnknown := `{"diagnostics":[{"code":"doctor-container-storage-quota-unknown","severity":"warning","message":"data dir unset"}]}`
	if reason := judgeQuotaDoctor(storageUnknown); reason == "" {
		t.Fatal("expected failure for storage-quota unknown code")
	}
	if reason := judgeQuotaDoctor(`{}`); reason == "" {
		t.Fatal("expected failure when diagnostics array is omitted")
	}

	full := `{"diagnostics":[{"code":"doctor-container-storage-full","severity":"warning","message":"full"}]}`
	if reason := judgeQuotaDoctorHasStorageFull(full); reason != "" {
		t.Fatalf("unexpected failure when storage-full warning present: %s", reason)
	}
	if reason := judgeQuotaDoctorHasStorageFull(clean); reason == "" {
		t.Fatal("expected failure when storage-full warning absent")
	}
	wrongSeverity := `{"diagnostics":[{"code":"doctor-container-storage-full","severity":"error","message":"full"}]}`
	if reason := judgeQuotaDoctorHasStorageFull(wrongSeverity); reason == "" {
		t.Fatal("expected failure when storage-full severity is not warning")
	}
}

// VALIDATES: judgeQuotaExceededOutput requires a non-zero exit status and
// either "quota exceeded" (case-insensitive) or "EDQUOT" in combined output.
func TestJudgeQuotaExceededOutput(t *testing.T) {
	if reason := judgeQuotaExceededOutput("", "fill: wrote 2097152 of 4194304 bytes to /big: write /big: disk quota exceeded", 1); reason != "" {
		t.Fatalf("unexpected failure: %s", reason)
	}
	if reason := judgeQuotaExceededOutput("EDQUOT", "", 1); reason != "" {
		t.Fatalf("unexpected failure for EDQUOT: %s", reason)
	}
	if reason := judgeQuotaExceededOutput("disk quota exceeded", "", 0); reason == "" {
		t.Fatal("expected failure when exit status is 0")
	}
	if reason := judgeQuotaExceededOutput("permission denied", "", 1); reason == "" {
		t.Fatal("expected failure when output lacks quota exceeded/EDQUOT")
	}
}

// VALIDATES: containerStoreSeed emits the YANG-valid registry mirror and
// capped container instance statements with the supplied registry port.
func TestContainerStoreSeed(t *testing.T) {
	seed := containerStoreSeed("base-line\n", 41234)
	for _, want := range []string{
		"base-line",
		"set container registry docker.io transport http",
		"set container registry docker.io source-address auto",
		"set container registry docker.io mirror address 10.0.2.2",
		"set container registry docker.io mirror port 41234",
		"set container registry docker.io mirror source-address auto",
		"set container instance app image probe",
		"set container instance app storage 2",
		"set container instance app volume data destination /data",
		"set container instance app volume data size 1",
	} {
		if !strings.Contains(seed, want) {
			t.Fatalf("seed missing %q:\n%s", want, seed)
		}
	}
}
