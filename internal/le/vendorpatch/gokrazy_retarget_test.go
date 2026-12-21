// Design: docs/architecture/appliance/gokrazy-build-pins.md -- shared boot-code re-target vectors

package vendorpatch

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

const (
	bootcodeRetargetVectors     = "internal/core/bootcode/testdata/retarget-vectors.txt"
	gokrazyRuntimeRetargetVects = "third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/testdata/retarget-vectors.txt"
)

// VALIDATES: R-6 of spec-onie-6-relative-runtime: Ze's bootcode vector file
// and the runtime patch's vector file are byte-for-byte identical.
// PREVENTS: drift between bootcode.Retarget and the runtime's retargetMBRCode.
func TestRetargetAgreesWithTheRuntimePatch(t *testing.T) {
	root := repoRoot(t)
	zeBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(bootcodeRetargetVectors)))
	if err != nil {
		t.Fatalf("read %s: %v", bootcodeRetargetVectors, err)
	}
	rtBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(gokrazyRuntimeRetargetVects)))
	if err != nil {
		t.Fatalf("read %s: %v", gokrazyRuntimeRetargetVects, err)
	}
	if !bytes.Equal(zeBytes, rtBytes) {
		t.Fatalf("%s differs from %s; copy the Configure-verified vector file to both locations", bootcodeRetargetVectors, gokrazyRuntimeRetargetVects)
	}
}
