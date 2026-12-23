// Design: docs/architecture/provisioning/tftp-server.md -- an interface that stands for no device TFTP can bind

package tftpserver

import (
	"net"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// startIssues gives srv a queue that delivers to the publisher it answers.
func startIssues(t *testing.T, srv *tftpServer) (*tftpStubPublisher, *issuequeue.Queue) {
	t.Helper()
	pub := &tftpStubPublisher{}
	q := issuequeue.Start(pub)
	t.Cleanup(q.Stop)
	srv.issues = q
	return pub, q
}

// failBinds makes the bind of each device answer the kernel error it maps to,
// in the shape net.ListenConfig wraps it.
func failBinds(t *testing.T, failures map[string]syscall.Errno) {
	t.Helper()
	stub := tftpListen
	tftpListen = func(device string) (*net.UDPConn, error) {
		if errno, fails := failures[device]; fails {
			return nil, &net.OpError{Op: "listen", Net: "udp4", Err: os.NewSyscallError("setsockopt", errno)}
		}
		return stub(device)
	}
}

// TestAbsentInterfaceRaisesAStandingWarning boots on a present interface, one
// the host does not have, and one whose port is in use. None has a selector.
//
// VALIDATES: only the absent one raises a standing warning, with its code, the
// interface and its fix; a refused reload leaves it standing, and a clean apply
// clears it.
// PREVENTS: an absent interface that only a boot log line reports, and a port
// in use reported as an absent interface.
// MUTATION: remove the syscall.ENODEV branch of bindTFTP.
func TestAbsentInterfaceRaisesAStandingWarning(t *testing.T) {
	const code = codeDoctorTFTPInterfaceUnresolved
	tx, srv, buf := newTestTFTPConfigTx(t)
	failBinds(t, map[string]syscall.Errno{"eth7": syscall.ENODEV, "eth8": syscall.EADDRINUSE})
	pub, q := startIssues(t, srv)

	if err := srv.configureAtBoot(tx, tftpSectionsOnAll("/srv/a", "eth5", "eth7", "eth8")); err != nil {
		t.Fatalf("boot: %v", err)
	}
	q.Flush()
	if len(srv.listeners) != 1 || srv.listeners[0].iface != "eth5" {
		t.Fatalf("%+v serve, want eth5 alone", srv.listeners)
	}
	raised := pub.raisedByCode(code)
	if len(raised) != 1 {
		t.Fatalf("raised %+v, want one warning for eth7", raised)
	}
	if raised[0].Subject != "eth7" {
		t.Errorf("subject = %q, want eth7", raised[0].Subject)
	}
	if raised[0].Severity != rpc.ReportWarning {
		t.Errorf("severity = %q, want %q", raised[0].Severity, rpc.ReportWarning)
	}
	for _, want := range []string{"delete service tftp-server listen-interface eth7", "create the interface", "restart ze"} {
		if !strings.Contains(raised[0].Fix, want) {
			t.Errorf("fix %q does not say %q", raised[0].Fix, want)
		}
	}
	if !strings.Contains(buf.String(), "tftpserver: listen failed") {
		t.Errorf("the port in use is not logged as a failed listen:\n%s", buf)
	}

	if err := tx.Verify(tftpSectionsOnAll("/srv/b", "eth5", "eth7")); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := tx.Apply(); err == nil {
		t.Fatal("a reload onto an absent interface succeeded")
	}
	q.Flush()
	if got := pub.clearedByCode(code); got != 0 {
		t.Errorf("a refused reload cleared %d warnings, want 0", got)
	}

	if err := tx.Verify(tftpSectionsOnAll("/srv/c", "eth5")); err != nil {
		t.Fatalf("verify the clean config: %v", err)
	}
	if err := tx.Apply(); err != nil {
		t.Fatalf("apply the clean config: %v", err)
	}
	q.Flush()
	if got := pub.clearedByCode(code); got != 1 {
		t.Errorf("a clean apply cleared %d warnings, want 1", got)
	}
}

// TestLongDeviceNameIsNotBound names a VLAN whose device name Linux would cut
// to enp129s0f0np0.1, another VLAN.
//
// VALIDATES: the boot leaves it unbound with a standing warning that says why,
// and a reload is refused.
// PREVENTS: TFTP, which has no login, answering on a VLAN nobody named.
// MUTATION: return nil at the top of iface.LongListenDevice.
func TestLongDeviceNameIsNotBound(t *testing.T) {
	const long = "enp129s0f0np0.1000"
	tx, srv, _ := newTestTFTPConfigTx(t)
	bound := recordBinds(t)
	pub, q := startIssues(t, srv)

	if err := srv.configureAtBoot(tx, tftpSectionsOnAll("/srv/a", long, "eth5")); err != nil {
		t.Fatalf("boot: %v", err)
	}
	q.Flush()
	if !slices.Equal(*bound, []string{"eth5"}) {
		t.Fatalf("boot bound %q, want only eth5", *bound)
	}
	raised := pub.raisedByCode(codeDoctorTFTPInterfaceUnresolved)
	if len(raised) != 1 {
		t.Fatalf("raised %+v, want one warning", raised)
	}
	if want := "delete service tftp-server listen-interface " + long; !strings.Contains(raised[0].Fix, want) {
		t.Errorf("fix %q does not say %q", raised[0].Fix, want)
	}

	if err := tx.Verify(tftpSectionsOnAll("/srv/b", long, "eth5")); err != nil {
		t.Fatalf("verify: %v", err)
	}
	err := tx.Apply()
	if err == nil {
		t.Fatal("a reload onto a device name Linux would cut succeeded")
	}
	if !strings.Contains(err.Error(), "Linux allows 15") {
		t.Errorf("the refusal does not say why: %v", err)
	}
	if slices.Contains(*bound, long) {
		t.Errorf("the reload bound %q", *bound)
	}
}

// TestPlainNameWithNoBackendStaysQuiet boots as `ze provision` does, with no
// interface backend loaded.
//
// VALIDATES: a name with no selector is bound, and raises nothing.
// PREVENTS: a false warning on every provisioning run.
// MUTATION: refuse a nil backend in iface.ListenDevice before ResolveDevice.
func TestPlainNameWithNoBackendStaysQuiet(t *testing.T) {
	tx, srv, buf := newTestTFTPConfigTx(t)
	pub, q := startIssues(t, srv)
	if err := srv.configureAtBoot(tx, tftpSectionsOn("eth0", "/srv/a")); err != nil {
		t.Fatalf("boot: %v", err)
	}
	q.Flush()
	if len(srv.listeners) != 1 {
		t.Fatalf("%d listeners serve, want eth0's 1", len(srv.listeners))
	}
	if raised := pub.raisedByCode(codeDoctorTFTPInterfaceUnresolved); len(raised) != 0 {
		t.Errorf("raised %+v, want nothing", raised)
	}
	if strings.Contains(buf.String(), "level=WARN") {
		t.Errorf("the boot warns:\n%s", buf)
	}
}
