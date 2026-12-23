//go:build ze_ssh

// Design: docs/architecture/doctor-and-health-checks.md -- listener readiness checks.

package doctor

import (
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/config/storage"
	_ "github.com/ze-software/ze/internal/component/iface" // The daemon's WireGuard listener schema.
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/resolve"
)

// VALIDATES: when the daemon answers for its own configuration, an occupied
// SSH or WireGuard port is not reported as a bind failure. An offline check
// of the same configuration still reports both conflicts.
// PREVENTS: issue #51, where a healthy router reports its own listeners as unavailable.
func TestDoctorRunningDaemonDoesNotReportItsOccupiedListeners(t *testing.T) {
	var lc net.ListenConfig
	ssh, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ssh.Close() })
	wireguard, err := lc.ListenPacket(t.Context(), "udp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = wireguard.Close() })
	wireguardAddr, isUDP := wireguard.LocalAddr().(*net.UDPAddr)
	if !isUDP {
		t.Fatalf("wireguard listener address %v is not UDP", wireguard.LocalAddr())
	}
	wireguardPort := wireguardAddr.Port
	sshAddr, isTCP := ssh.Addr().(*net.TCPAddr)
	if !isTCP {
		t.Fatalf("ssh listener address %v is not TCP", ssh.Addr())
	}
	configText := fmt.Sprintf(`
environment {
    ssh {
        enabled true;
        server main { ip 127.0.0.1; port %d; }
    }
}
interface {
    backend kernel;
    wireguard wgissue51 {
        private-key "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=";
        listen-port %d;
    }
}
`, sshAddr.Port, wireguardPort)
	store := storage.CreateMemory()
	t.Cleanup(func() { _ = store.Close() })
	if err := store.WriteFile(resolve.DefaultConfigName, []byte(configText), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(SetDaemonStore(store))
	candidatePath := writeTestConfig(t, configText)
	local, tree := runChecks(candidatePath)
	if tree == nil {
		t.Fatalf("doctor did not load the test config: %+v", local)
	}
	listeners, _, err := collectAllListeners(tree)
	if err != nil || len(listeners) != 2 {
		t.Fatalf("doctor did not find both configured listeners: %+v (%v)", listeners, err)
	}
	answer := Answer(commandtest.Args(), nil)
	daemon, ok := answer.Payload.(readinessAnswer)
	if !ok {
		t.Fatalf("daemon doctor response has type %T: %s", answer.Payload, answer.Diagnostic)
	}
	candidate, _ := runChecksWithDaemon(candidatePath, true)
	for _, endpoint := range []string{ssh.Addr().String(), fmt.Sprintf("0.0.0.0:%d", wireguardPort)} {
		if !reportsOccupiedEndpoint(local, endpoint) {
			t.Errorf("offline doctor did not report the occupied %s: %+v", endpoint, local)
		}
		if reportsOccupiedEndpoint(daemon.Diagnostics, endpoint) {
			t.Errorf("daemon doctor reported its own occupied %s as unavailable", endpoint)
		}
		if !reportsOccupiedEndpoint(candidate, endpoint) {
			t.Errorf("daemon doctor did not report the conflict while checking a candidate config at %s", endpoint)
		}
	}
}

func reportsOccupiedEndpoint(rows []diagnostic.Diagnostic, endpoint string) bool {
	for i := range rows {
		row := &rows[i]
		if row.Code == codeDoctorListenUnavailable && strings.Contains(row.Message, endpoint) {
			return true
		}
	}
	return false
}
