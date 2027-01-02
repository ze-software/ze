//go:build integration && linux

// Design: docs/architecture/firewall/README.md -- the device of an interface, asked of Ze's real VPP
// Overview: vppfirewall_mac_match_integration_linux_test.go -- the lab that starts this program in the namespace of each host

package testdeployment

import (
	"flag"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	fwMACChecksumFlag = "vpp-fwmac-software-checksum"
	fwMACChecksumDone = "FWMAC-CHECKSUM-IN-SOFTWARE"
)

var fwMACChecksumDevice = flag.String(fwMACChecksumFlag, "", "write the checksums of what leaves this device in software")

// writeChecksumsInSoftware makes the host write whole TCP checksums. A veth leaves them to the
// other end, VPP reads the bare frame, and the far host would drop each segment as corrupt. The
// image has no ethtool.
func (l *fwMACLab) writeChecksumsInSoftware(host, device string) {
	l.t.Helper()
	text, ok := l.containerText(l.vpp, "ip", "netns", "exec", host, l.nat44ProbeBinary(),
		vppWireTestRunFlag, "^TestVPPFirewallMACMatchChecksumProbe$", vppWireTestVerboseFlag, "-"+fwMACChecksumFlag, device)
	if !ok {
		l.t.Fatalf("turn off the checksum offload of %s: %s", device, text)
	}
	if !strings.Contains(text, fwMACChecksumDone) {
		l.t.Fatalf("the program that turns off the checksum offload of %s did not run: %s", device, text)
	}
}

// TestVPPFirewallMACMatchChecksumProbe is a step of the lab, not a proof.
//
// VALIDATES: the kernel accepts ETHTOOL_STXCSUM 0 on the veth of a host.
// PREVENTS: a lab whose TCP never arrives, which would read as a rule that does not act.
func TestVPPFirewallMACMatchChecksumProbe(t *testing.T) {
	if *fwMACChecksumDevice == "" {
		t.Skip("launched by the VPP firewall mac match lab inside the namespace of a host")
	}
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd) //nolint:errcheck // the process ends here

	value := struct{ command, data uint32 }{command: unix.ETHTOOL_STXCSUM}
	var request struct {
		name [unix.IFNAMSIZ]byte
		data uintptr
		_    [16]byte
	}
	copy(request.name[:unix.IFNAMSIZ-1], *fwMACChecksumDevice)
	request.data = uintptr(unsafe.Pointer(&value))                                                                         //nolint:gosec // SIOCETHTOOL takes the address of its value
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uintptr(unix.SIOCETHTOOL), uintptr(unsafe.Pointer(&request))) //nolint:gosec // SIOCETHTOOL takes the address of its request
	runtime.KeepAlive(&value)
	runtime.KeepAlive(&request)
	if errno != 0 {
		t.Fatalf("ETHTOOL_STXCSUM on %s: %v", *fwMACChecksumDevice, errno)
	}
	t.Log(fwMACChecksumDone)
}
