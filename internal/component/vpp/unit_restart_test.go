// Design: docs/research/vpp-deployment-reference.md -- D-5 start-record verification without /proc/<pid>/exe.

package vpp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// VALIDATES: D-5, A-15: a start record under /run/ze-vpp matching the API socket
// peer's pidfs identity and expected bundle manifest digest proves Ze's own VPP
// without ever reading /proc/<pid>/exe.
// PREVENTS: relying on /proc/<pid>/exe when capabilities differ or accepting a spoofed PID.
func TestStartRecordMatchesPeerPidfdAndManifestDigest(t *testing.T) {
	dir := t.TempDir()
	startRecordPath := filepath.Join(dir, vppStartRecordFile)
	const wantDigest = "1111111111111111111111111111111111111111111111111111111111111111"
	const peerInode uint64 = 8101

	if err := writeStartRecordAtomic(startRecordPath, StartRecord{
		PID:            4242,
		PidfdInode:     peerInode,
		Version:        PinnedVPPVersion,
		SourceCommit:   PinnedVPPSourceCommit,
		PatchDigest:    PinnedVPPPatchDigest,
		ManifestSHA256: wantDigest,
	}); err != nil {
		t.Fatal(err)
	}

	prevPeerInUnit := peerInUnitFn
	t.Cleanup(func() { peerInUnitFn = prevPeerInUnit })
	peerInUnitFn = func(pid int, expectedUnit string) (bool, error) {
		return pid == 4242 && expectedUnit == "ze-vpp@26.50.31.service", nil
	}

	peer, _ := newPeerTestWitness(t, peerInode)
	classification, err := classifyPeerIdentity(peer, startRecordPath, wantDigest, "ze-vpp@26.50.31.service")
	if err != nil {
		t.Fatalf("classifyPeerIdentity returned unexpected error: %v", err)
	}
	if classification.verdict != peerIdentityInUnit {
		t.Fatalf("verdict = %d, want peerIdentityInUnit (%d)", classification.verdict, peerIdentityInUnit)
	}

	// Verify D-5 invariant: production identity code never opens /proc/<pid>/exe.
	for _, srcFile := range []string{"process_identity.go", "process_identity_linux.go", "lifecycle.go"} {
		data, readErr := os.ReadFile(srcFile) //nolint:gosec // test checks static repository source invariant
		if readErr != nil {
			t.Fatal(readErr)
		}
		for line := range strings.SplitSeq(string(data), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "//") {
				continue
			}
			if strings.Contains(trimmed, "Readlink") || strings.Contains(trimmed, `"/exe"`) || strings.Contains(trimmed, "+ \"/exe") {
				t.Fatalf("%s references proc exe (%s); D-5 forbids reading /proc/<pid>/exe", srcFile, trimmed)
			}
		}
	}
}

// VALIDATES: D-5, AC-18, AC-34: missing start record, pidfs mismatch, or a
// differing manifest digest not proven in ze-vpp@<other>.service classifies as
// peerIdentityNotOurs without ever reading /proc/<pid>/exe.
// PREVENTS: accepting a foreign or compromised VPP process on the API socket.
func TestStartRecordMissingOrMismatchedDigestRefusesVPP(t *testing.T) {
	const wantDigest = "2222222222222222222222222222222222222222222222222222222222222222"
	const otherDigest = "3333333333333333333333333333333333333333333333333333333333333333"

	prevOther := peerOtherReleaseUnitFn
	t.Cleanup(func() { peerOtherReleaseUnitFn = prevOther })
	peerOtherReleaseUnitFn = func(*processWitness, StartRecord, string) (string, bool, error) {
		return "", false, nil
	}

	peer, _ := newPeerTestWitness(t, 9001)

	t.Run("missing start record", func(t *testing.T) {
		missingPath := filepath.Join(t.TempDir(), vppStartRecordFile)
		c, err := classifyPeerIdentity(peer, missingPath, wantDigest, "ze-vpp@26.50.31.service")
		if err == nil {
			t.Fatal("expected error when start record is missing")
		}
		if c.verdict != peerIdentityNotOurs {
			t.Fatalf("verdict = %d, want peerIdentityNotOurs", c.verdict)
		}
	})

	t.Run("pidfd inode mismatch", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), vppStartRecordFile)
		if err := writeStartRecordAtomic(path, StartRecord{
			PID:            4242,
			PidfdInode:     9999,
			ManifestSHA256: wantDigest,
		}); err != nil {
			t.Fatal(err)
		}
		c, err := classifyPeerIdentity(peer, path, wantDigest, "ze-vpp@26.50.31.service")
		if err == nil {
			t.Fatal("expected error on pidfd inode mismatch")
		}
		if c.verdict != peerIdentityNotOurs {
			t.Fatalf("verdict = %d, want peerIdentityNotOurs", c.verdict)
		}
	})

	t.Run("differing manifest digest outside other unit", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), vppStartRecordFile)
		if err := writeStartRecordAtomic(path, StartRecord{
			PID:            4242,
			PidfdInode:     9001,
			ManifestSHA256: otherDigest,
		}); err != nil {
			t.Fatal(err)
		}
		c, err := classifyPeerIdentity(peer, path, wantDigest, "ze-vpp@26.50.31.service")
		if err == nil {
			t.Fatal("expected error on mismatched manifest digest")
		}
		if c.verdict != peerIdentityNotOurs {
			t.Fatalf("verdict = %d, want peerIdentityNotOurs", c.verdict)
		}
	})
}
