// Design: docs/architecture/cli/plugin-modes.md -- unit tests for root-owned vppcard.sh card helper (AC-37, AC-38, A-27, A-28).

package systemd

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

type cardHelperFixture struct {
	root       string
	scriptPath string
	cardsFile  string
	stateDir   string
	sysfsDir   string
	devDir     string
	mockBin    string
	logFile    string
}

func newCardHelperFixture(t *testing.T) *cardHelperFixture {
	t.Helper()
	root := t.TempDir()
	f := &cardHelperFixture{
		root:       root,
		scriptPath: filepath.Join(root, "vpp-cards"),
		cardsFile:  filepath.Join(root, "run", "ze-vpp", "cards"),
		stateDir:   filepath.Join(root, "run", "ze-vpp-cards"),
		sysfsDir:   filepath.Join(root, "sys"),
		devDir:     filepath.Join(root, "dev"),
		mockBin:    filepath.Join(root, "mockbin"),
		logFile:    filepath.Join(root, "calls.log"),
	}
	for _, dir := range []string{
		filepath.Dir(f.cardsFile),
		filepath.Join(f.sysfsDir, "bus", "pci", "devices"),
		filepath.Join(f.sysfsDir, "bus", "pci", "drivers", "vfio-pci"),
		filepath.Join(f.devDir, "vfio"),
		f.mockBin,
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{
		filepath.Join(f.sysfsDir, "bus", "pci", "drivers", "vfio-pci", "bind"),
		filepath.Join(f.sysfsDir, "bus", "pci", "drivers", "vfio-pci", "unbind"),
		filepath.Join(f.sysfsDir, "bus", "pci", "drivers_probe"),
	} {
		if err := os.WriteFile(file, nil, 0o644); err != nil { //nolint:gosec // mock sysfs knob in temp dir
			t.Fatal(err)
		}
	}

	script := BuildVPPCardHelper()
	for _, rep := range [][2]string{
		{`CARDS_FILE="/run/ze-vpp/cards"`, `CARDS_FILE="` + f.cardsFile + `"`},
		{`STATE_DIR="/run/ze-vpp-cards"`, `STATE_DIR="` + f.stateDir + `"`},
		{`SYSFS_DIR="/sys"`, `SYSFS_DIR="` + f.sysfsDir + `"`},
		{`DEV_DIR="/dev"`, `DEV_DIR="` + f.devDir + `"`},
		{`UNBIND_TIMEOUT=10`, `UNBIND_TIMEOUT=2`},
	} {
		if !strings.Contains(script, rep[0]) {
			t.Fatalf("vppcard.sh missing expected constant %q", rep[0])
		}
		script = strings.Replace(script, rep[0], rep[1], 1)
	}
	if err := os.WriteFile(f.scriptPath, []byte(script), 0o755); err != nil { //nolint:gosec // test helper script
		t.Fatal(err)
	}

	for _, tool := range []string{"modprobe", "udevadm", "setfacl"} {
		mockBody := "#!/bin/sh\necho \"" + tool + " $*\" >> \"" + f.logFile + "\"\n"
		if err := os.WriteFile(filepath.Join(f.mockBin, tool), []byte(mockBody), 0o755); err != nil { //nolint:gosec // mock tool
			t.Fatal(err)
		}
	}
	return f
}

func (f *cardHelperFixture) addMockPCIDevice(t *testing.T, pci, classHex, driver, override, groupNum string, hasRawOverride bool) {
	t.Helper()
	devDir := filepath.Join(f.sysfsDir, "bus", "pci", "devices", pci)
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devDir, "class"), []byte(classHex+"\n"), 0o644); err != nil { //nolint:gosec // mock sysfs
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devDir, "driver_override"), []byte(override+"\n"), 0o644); err != nil { //nolint:gosec // mock sysfs
		t.Fatal(err)
	}
	if hasRawOverride {
		rawVal := override
		if override == "(null)" {
			rawVal = ""
		}
		if err := os.WriteFile(filepath.Join(devDir, "driver_override_raw"), []byte(rawVal+"\n"), 0o644); err != nil { //nolint:gosec // mock sysfs
			t.Fatal(err)
		}
	}
	if driver != "" {
		drvDir := filepath.Join(f.sysfsDir, "bus", "pci", "drivers", driver)
		if err := os.MkdirAll(drvDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(drvDir, "bind"), nil, 0o644); err != nil { //nolint:gosec // mock sysfs
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(drvDir, "unbind"), nil, 0o644); err != nil { //nolint:gosec // mock sysfs
			t.Fatal(err)
		}
		if err := os.Symlink(drvDir, filepath.Join(devDir, "driver")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(devDir, filepath.Join(drvDir, pci)); err != nil {
			t.Fatal(err)
		}
	}
	if groupNum != "" {
		grpDir := filepath.Join(f.sysfsDir, "kernel", "iommu_groups", groupNum, "devices")
		if err := os.MkdirAll(grpDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(devDir, filepath.Join(grpDir, pci)); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Dir(grpDir), filepath.Join(devDir, "iommu_group")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.devDir, "vfio", groupNum), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func (f *cardHelperFixture) run(args ...string) (int, string, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", append([]string{f.scriptPath}, args...)...) //nolint:gosec // test helper
	pathPrefix := f.mockBin + ":/bin:/usr/bin:/sbin:/usr/sbin"
	cmd.Env = []string{"PATH=" + pathPrefix, "HOME=" + f.root}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return 0, stdout.String(), stderr.String()
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode(), stdout.String(), stderr.String()
	}
	return 1, stdout.String(), stderr.String() + err.Error()
}

func (f *cardHelperFixture) readCalls(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(f.logFile)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func clearLogsAndSysfsWrites(t *testing.T, f *cardHelperFixture) {
	t.Helper()
	_ = os.Remove(f.logFile)
	_ = os.WriteFile(filepath.Join(f.sysfsDir, "bus", "pci", "drivers", "vfio-pci", "bind"), nil, 0o644) //nolint:gosec // mock reset
}

// VALIDATES: AC-37, AC-38, A-27, A-28, and the 0..256 cards boundary in
// spec-vpp-embedded-runtime: vppcard.sh parses strictly, leaks no file bytes,
// enforces Ethernet + pure IOMMU group + driver_override_raw safety before any
// sysfs mutation, grants/revokes per-group /dev/vfio ACLs, leaves pre-bound
// vfio-pci cards alone, and retains receipts when vfio-pci unbind stays busy.
// PREVENTS: privilege escalation via crafted /run/ze-vpp/cards, mixed-group DMA
// exposure, (null) override corruption, or dropping receipts on EBUSY unbind.
func TestCardScriptRefusesBadLinesAndIOMMUViolations(t *testing.T) {
	shSyntax := exec.CommandContext(t.Context(), "/bin/sh", "-n", "vppcard.sh")
	if out, err := shSyntax.CombinedOutput(); err != nil {
		t.Fatalf("/bin/sh -n vppcard.sh failed: %v\n%s", err, out)
	}

	f := newCardHelperFixture(t)

	// 1. Absent cards file is a clean no-op.
	if code, _, stderr := f.run("start"); code != 0 {
		t.Fatalf("absent cards start exit = %d (%s)", code, stderr)
	}

	// 2. Reject symlink, FIFO, oversized file, invalid lines, traversal, and 257 lines without echoing contents.
	realTarget := filepath.Join(f.root, "secret-target")
	if err := os.WriteFile(realTarget, []byte("SECRET_MARKER_0000:01:00.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realTarget, f.cardsFile); err != nil {
		t.Fatal(err)
	}
	if code, stdout, stderr := f.run("start"); code == 0 || strings.Contains(stdout+stderr, "SECRET_MARKER") {
		t.Fatalf("symlink cards must fail without leaking content: code=%d out=%q err=%q", code, stdout, stderr)
	}
	_ = os.Remove(f.cardsFile)

	if err := syscall.Mkfifo(f.cardsFile, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := f.run("start"); code == 0 {
		t.Fatal("FIFO cards file must be refused")
	}
	_ = os.Remove(f.cardsFile)

	oversized := bytes.Repeat([]byte("0000:03:00.0\n"), 1300) // > 16384 bytes
	if err := os.WriteFile(f.cardsFile, oversized, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := f.run("start"); code == 0 {
		t.Fatal("oversized >16384 byte cards file must be refused")
	}

	for _, bad := range []string{
		"CANARY_NOT_PCI\n",
		"0000:03:00.0;id\n",
		"../0000:03:00.0\n",
		"0000:03:00.8\n",
		"0000:03:00.0 extra\n",
	} {
		if err := os.WriteFile(f.cardsFile, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if code, stdout, stderr := f.run("start"); code == 0 || strings.Contains(stdout+stderr, strings.TrimSpace(bad)) {
			t.Fatalf("bad line %q must fail without echoing file content: code=%d out=%q err=%q", bad, code, stdout, stderr)
		}
	}

	// Boundary: 257 distinct valid PCI lines must fail before checking sysfs; 256 valid lines pass parsing.
	var list257, list256 strings.Builder
	for i := range 257 {
		bus := i / 8
		fn := i % 8
		var buf strings.Builder
		buf.WriteString("0000:")
		if bus < 16 {
			buf.WriteByte('0')
		}
		buf.WriteString(strconv.FormatInt(int64(bus), 16))
		buf.WriteString(":00.")
		buf.WriteString(strconv.Itoa(fn))
		buf.WriteByte('\n')
		list257.WriteString(buf.String())
		if i < 256 {
			list256.WriteString(buf.String())
		}
	}
	if err := os.WriteFile(f.cardsFile, []byte(list257.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := f.run("start"); code == 0 || !strings.Contains(stderr, "256") {
		t.Fatalf("257 cards must fail limit check: code=%d err=%q", code, stderr)
	}

	// Build a clean 256-card sysfs only for slot 0 + ensure parsing reaches sysfs validation (not line limit).
	if err := os.WriteFile(f.cardsFile, []byte(list256.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := f.run("start"); code == 0 || strings.Contains(stderr, "256") {
		t.Fatalf("256 cards must pass line-limit gate and reach sysfs validation: code=%d err=%q", code, stderr)
	}

	// 3. Refuse non-Ethernet class, mixed IOMMU group, and legacy (null) override (A-27) without mutating sysfs.
	const targetPCI = "0000:03:00.0"
	const peerPCI = "0000:03:00.1"
	const nonEthPCI = "0000:04:00.0"
	f.addMockPCIDevice(t, nonEthPCI, "0x010802", "nvme", "", "9", true)
	if err := os.WriteFile(f.cardsFile, []byte(nonEthPCI+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := f.run("start"); code == 0 {
		t.Fatal("non-Ethernet PCI class must be refused")
	}

	f.addMockPCIDevice(t, targetPCI, "0x020000", "virtio-pci", "(null)", "12", false)
	if err := os.WriteFile(f.cardsFile, []byte(targetPCI+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := f.run("start"); code == 0 || !strings.Contains(stderr, "driver_override_raw") {
		t.Fatalf("legacy (null) override without driver_override_raw must refuse: code=%d err=%q", code, stderr)
	}

	// Mixed IOMMU group: peerPCI shares group 12 and is not bound to vfio-pci.
	if err := os.WriteFile(filepath.Join(f.sysfsDir, "bus", "pci", "devices", targetPCI, "driver_override_raw"), []byte("\n"), 0o644); err != nil { //nolint:gosec // mock sysfs
		t.Fatal(err)
	}
	f.addMockPCIDevice(t, peerPCI, "0x020000", "e1000e", "", "12", true)
	if code, _, stderr := f.run("start"); code == 0 || !strings.Contains(stderr, "IOMMU group 12") {
		t.Fatalf("mixed IOMMU group must refuse: code=%d err=%q", code, stderr)
	}
	// Remove peerPCI from group 12 for isolated card lifecycle tests below.
	_ = os.Remove(filepath.Join(f.sysfsDir, "kernel", "iommu_groups", "12", "devices", peerPCI))

	// 4. Clean start -> udevadm settle -> setfacl grant -> busy unbind keeps receipt (A-28) -> clean stop restores driver.
	clearLogsAndSysfsWrites(t, f)
	if code, _, stderr := f.run("start"); code != 0 {
		t.Fatalf("isolated Ethernet card start failed: code=%d err=%q", code, stderr)
	}
	calls := f.readCalls(t)
	settleIdx := strings.Index(calls, "udevadm settle --timeout=10")
	aclIdx := strings.Index(calls, "setfacl -m u:ze:rw "+filepath.Join(f.devDir, "vfio", "12"))
	if settleIdx < 0 || aclIdx < 0 || settleIdx > aclIdx {
		t.Fatalf("expected udevadm settle before setfacl grant:\n%s", calls)
	}
	receiptPath := filepath.Join(f.stateDir, targetPCI)
	receiptBody, err := os.ReadFile(receiptPath)
	if err != nil {
		t.Fatalf("expected receipt %s: %v", receiptPath, err)
	}
	if !strings.Contains(string(receiptBody), "ORIG_DRIVER=virtio-pci\n") || !strings.Contains(string(receiptBody), "ALREADY_VFIO=0\n") {
		t.Fatalf("unexpected receipt contents:\n%s", receiptBody)
	}
	if ovr, _ := os.ReadFile(filepath.Join(f.sysfsDir, "bus", "pci", "devices", targetPCI, "driver_override")); strings.TrimSpace(string(ovr)) != "vfio-pci" {
		t.Fatalf("driver_override = %q, want vfio-pci", ovr)
	}
	if bound, _ := os.ReadFile(filepath.Join(f.sysfsDir, "bus", "pci", "drivers", "vfio-pci", "bind")); string(bound) != targetPCI {
		t.Fatalf("vfio-pci/bind = %q, want %s", bound, targetPCI)
	}

	// Simulate card now bound to vfio-pci, then make vfio-pci/unbind un-writable (EBUSY while FD held, A-28).
	vfioUnbind := filepath.Join(f.sysfsDir, "bus", "pci", "drivers", "vfio-pci", "unbind")
	_ = os.Remove(filepath.Join(f.sysfsDir, "bus", "pci", "devices", targetPCI, "driver"))
	_ = os.Symlink(filepath.Join(f.sysfsDir, "bus", "pci", "drivers", "vfio-pci"), filepath.Join(f.sysfsDir, "bus", "pci", "devices", targetPCI, "driver"))
	_ = os.Symlink(filepath.Join(f.sysfsDir, "bus", "pci", "devices", targetPCI), filepath.Join(f.sysfsDir, "bus", "pci", "drivers", "vfio-pci", targetPCI))
	if err := os.Chmod(vfioUnbind, 0o444); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := f.run("stop"); code == 0 || !strings.Contains(stderr, "keeping receipt") {
		t.Fatalf("busy vfio-pci unbind must fail and keep receipt: code=%d err=%q", code, stderr)
	}
	if _, err := os.Stat(receiptPath); err != nil {
		t.Fatalf("receipt was deleted despite busy unbind failure: %v", err)
	}

	// Release busy unbind and confirm stop restores driver_override, virtio-pci bind, revokes ACL, and removes receipt.
	if err := os.Chmod(vfioUnbind, 0o644); err != nil {
		t.Fatal(err)
	}
	clearLogsAndSysfsWrites(t, f)
	if code, _, stderr := f.run("stop"); code != 0 {
		t.Fatalf("clean stop failed: code=%d err=%q", code, stderr)
	}
	if _, err := os.Stat(receiptPath); !os.IsNotExist(err) {
		t.Fatalf("receipt still present after clean stop: %v", err)
	}
	if rebind, _ := os.ReadFile(filepath.Join(f.sysfsDir, "bus", "pci", "drivers", "virtio-pci", "bind")); string(rebind) != targetPCI {
		t.Fatalf("virtio-pci/bind = %q, want %s", rebind, targetPCI)
	}
	if ovr, _ := os.ReadFile(filepath.Join(f.sysfsDir, "bus", "pci", "devices", targetPCI, "driver_override")); strings.TrimSpace(string(ovr)) != "" {
		t.Fatalf("driver_override after restore = %q, want empty", ovr)
	}
	if !strings.Contains(f.readCalls(t), "setfacl -x u:ze "+filepath.Join(f.devDir, "vfio", "12")) {
		t.Fatalf("stop did not revoke ACL:\n%s", f.readCalls(t))
	}

	// 5. Card already bound to vfio-pci: grant ACL without unbind/rebind and leave on vfio-pci after stop (AC-38).
	const preVFIO = "0000:05:00.0"
	f.addMockPCIDevice(t, preVFIO, "0x020000", "vfio-pci", "vfio-pci", "15", true)
	if err := os.WriteFile(f.cardsFile, []byte(preVFIO+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	clearLogsAndSysfsWrites(t, f)
	if code, _, stderr := f.run("start"); code != 0 {
		t.Fatalf("pre-bound vfio-pci card start failed: code=%d err=%q", code, stderr)
	}
	if bound, _ := os.ReadFile(filepath.Join(f.sysfsDir, "bus", "pci", "drivers", "vfio-pci", "bind")); len(bound) != 0 {
		t.Fatalf("pre-bound vfio-pci card unexpectedly wrote bind %q", bound)
	}
	if rec, _ := os.ReadFile(filepath.Join(f.stateDir, preVFIO)); !strings.Contains(string(rec), "ALREADY_VFIO=1\n") {
		t.Fatalf("pre-bound receipt = %q, want ALREADY_VFIO=1", rec)
	}
	if code, _, stderr := f.run("stop"); code != 0 {
		t.Fatalf("pre-bound vfio-pci stop failed: code=%d err=%q", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(f.stateDir, preVFIO)); !os.IsNotExist(err) {
		t.Fatalf("pre-bound receipt remained after stop: %v", err)
	}
}
