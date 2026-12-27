package vrfnet

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

func addVRF(t *testing.T, name string, table uint32) netlink.Link {
	t.Helper()
	dev := vrftest.AddDevice(t, name, table, OwnedAliasPrefix+"test")
	for _, everywhere := range []string{"0.0.0.0/0", "::/0"} {
		_, destination, err := net.ParseCIDR(everywhere)
		if err != nil {
			t.Fatal(err)
		}
		if err := netlink.RouteAdd(&netlink.Route{
			Dst: destination, Type: unix.RTN_UNREACHABLE, Protocol: unix.RTPROT_STATIC, Priority: 4096, Table: int(table),
		}); err != nil {
			t.Fatalf("unreachable default route %s in %s: %v", everywhere, name, err)
		}
	}
	return dev
}

// VALIDATES: Spec vrf-4-protocols-and-services 4c Phase 1 -- ListenUDP and
// DialUDP isolate UDP traffic per VRF device on Linux when two VRFs share the
// same local address and port, and DeviceIndex reports each VRF's kernel index.
// PREVENTS: UDP sockets leaking between VRFs or falling back to default.
func TestListenAndDialUDPInInstance(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	red := addRed(t)
	blue := addVRF(t, "blue", 1001)
	vrftest.AddDummy(t, "red0", red, "192.0.2.1/24")
	vrftest.AddDummy(t, "blue0", blue, "192.0.2.1/24")

	redIdx, err := DeviceIndex("red")
	if err != nil || redIdx != red.Attrs().Index {
		t.Fatalf("DeviceIndex(red) = (%d, %v), want (%d, nil)", redIdx, err, red.Attrs().Index)
	}
	blueIdx, err := DeviceIndex("blue")
	if err != nil || blueIdx != blue.Attrs().Index {
		t.Fatalf("DeviceIndex(blue) = (%d, %v), want (%d, nil)", blueIdx, err, blue.Attrs().Index)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	redLn, err := ListenUDP(ctx, "red", "udp4", &net.UDPAddr{IP: net.ParseIP("192.0.2.1"), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP(red): %v", err)
	}
	defer func() { _ = redLn.Close() }()

	redAddr, ok := redLn.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatalf("red LocalAddr type %T, want *net.UDPAddr", redLn.LocalAddr())
	}
	blueLn, err := ListenUDP(ctx, "blue", "udp4", &net.UDPAddr{IP: net.ParseIP("192.0.2.1"), Port: redAddr.Port})
	if err != nil {
		t.Fatalf("ListenUDP(blue) on same IP/port: %v", err)
	}
	defer func() { _ = blueLn.Close() }()

	for device, pair := range map[string]struct {
		ln  *net.UDPConn
		msg string
	}{
		"red":  {ln: redLn, msg: "from-red"},
		"blue": {ln: blueLn, msg: "from-blue"},
	} {
		conn, err := DialUDP(ctx, device, "udp4", &net.UDPAddr{IP: net.ParseIP("192.0.2.1")}, redAddr)
		if err != nil {
			t.Fatalf("DialUDP(%s): %v", device, err)
		}
		if _, err := conn.Write([]byte(pair.msg)); err != nil {
			_ = conn.Close()
			t.Fatalf("Write(%s): %v", device, err)
		}
		if err := conn.Close(); err != nil {
			t.Errorf("close %s conn: %v", device, err)
		}
		if err := pair.ln.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 32)
		n, _, err := pair.ln.ReadFromUDP(buf)
		if err != nil || string(buf[:n]) != pair.msg {
			t.Errorf("%s listener read (%q, %v), want %q", device, string(buf[:n]), err, pair.msg)
		}
	}

	if conn, err := DialUDP(ctx, "ze-absent", "udp4", nil, redAddr); err == nil {
		_ = conn.Close()
		t.Fatal("DialUDP on absent VRF device succeeded")
	}
}
