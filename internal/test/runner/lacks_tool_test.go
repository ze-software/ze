// VALIDATES: option=needs-linux:lacks-tool= -- a system tool the host must not
// have. A name that is not a bare program name is refused on every host; the
// test skips, naming the file and the QEMU guest, when a system directory holds
// the tool, and runs when none does.
// PREVENTS: test/appliance/appliance-build-requires-e2fsck.ci going red on a
// host with e2fsprogs installed, where ze finds the e2fsck the test needs
// absent.

package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNeedsLinuxLacksToolRefusesAPath(t *testing.T) {
	for _, value := range []string{"", ".", "..", "/usr/sbin/e2fsck", "sbin/e2fsck"} {
		et := &EncodingTests{}
		err := et.parseLine(newRecord("lacks-tool-bad"), "test/appliance/fake.ci", "option=needs-linux:lacks-tool="+value)
		if err == nil {
			t.Errorf("lacks-tool=%q was accepted", value)
			continue
		}
		if !strings.Contains(err.Error(), "lacks-tool") {
			t.Errorf("lacks-tool=%q: error %q does not name the key", value, err)
		}
	}
}

func TestLacksToolGateBothPolarities(t *testing.T) {
	const ciFile = "../../../test/appliance/appliance-build-requires-e2fsck.ci"
	empty, holds := t.TempDir(), t.TempDir()
	installed := filepath.Join(holds, "e2fsck")
	if err := os.WriteFile(installed, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	absent := newRecord("absent")
	if err := applyLacksToolGate(absent, ciFile, "e2fsck", []string{empty, filepath.Join(empty, "missing")}); err != nil {
		t.Fatal(err)
	}
	if absent.SkipReason != "" {
		t.Errorf("a host without the tool skipped the test: %s", absent.SkipReason)
	}

	present := newRecord("present")
	if err := applyLacksToolGate(present, ciFile, "e2fsck", []string{empty, holds}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"lacks-tool=e2fsck", installed, "./le test qemu ci test test/appliance/appliance-build-requires-e2fsck.ci"} {
		if !strings.Contains(present.SkipReason, want) {
			t.Errorf("skip reason %q does not name %q", present.SkipReason, want)
		}
	}
}
