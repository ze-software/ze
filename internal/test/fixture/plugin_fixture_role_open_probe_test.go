// Design: docs/architecture/meta/role.md -- fail-closed RFC 9234 OPEN validation probe
// VALIDATES: plugin/bgp-role-open-probe enforces RFC 9234 Section 4.1 Role capability presence
// in Ze's OPEN and distinguishes NOTIFICATION 2/11 refusal from KEEPALIVE acceptance.
// PREVENTS: vacuous role-open-refused-validator-down probes that accept missing Role
// capabilities or silently pass on a KEEPALIVE.

package fixture

import (
	"errors"
	"io"
	"net"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/message"
)

func TestRoleOpenProbeArgsValidation(t *testing.T) {
	t.Parallel()

	cfg, err := parseRoleOpenProbeArgs([]string{"refused", "127.0.0.1:1790", "127.0.0.2", "65001", "0", "3"})
	if err != nil {
		t.Fatalf("valid args failed: %v", err)
	}
	if cfg.mode != roleOpenProbeModeRefused || cfg.asn != 65001 || cfg.wantLocalRole != 0 || cfg.sendRole != 3 {
		t.Fatalf("unexpected parsed config: %+v", cfg)
	}

	if _, err := parseRoleOpenProbeArgs([]string{"invalid", "127.0.0.1:1790", "127.0.0.2", "65001", "0", "3"}); !errors.Is(err, errRoleOpenProbeUsage) {
		t.Fatalf("bad mode err = %v, want %v", err, errRoleOpenProbeUsage)
	}
}

func TestRunRoleOpenProbeRefusedAndEstablished(t *testing.T) {
	t.Parallel()

	t.Run("refused passes on Role cap and NOTIFICATION 2/11", func(t *testing.T) {
		t.Parallel()
		client, server := net.Pipe()
		defer client.Close() //nolint:errcheck // test pipe

		go func() {
			defer server.Close() //nolint:errcheck // test pipe
			_, _ = readBGPMessageOpen(server)
			_ = roleIncomingOpen(server, 65000, []byte{0})
			_, _ = server.Write(roleIncomingNotification(2, 11))
		}()

		err := runRoleOpenProbe(client, roleOpenProbeConfig{
			mode: roleOpenProbeModeRefused, asn: 65001, wantLocalRole: 0, sendRole: 3,
		})
		if err != nil {
			t.Fatalf("expected refusal probe to pass, got: %v", err)
		}
	})

	t.Run("refused fails when ze omits Role capability", func(t *testing.T) {
		t.Parallel()
		client, server := net.Pipe()
		defer client.Close() //nolint:errcheck // test pipe

		go func() {
			defer server.Close() //nolint:errcheck // test pipe
			_, _ = readBGPMessageOpen(server)
			_ = roleIncomingOpen(server, 65000, nil)
			_, _ = server.Write(roleIncomingNotification(2, 11))
		}()

		err := runRoleOpenProbe(client, roleOpenProbeConfig{
			mode: roleOpenProbeModeRefused, asn: 65001, wantLocalRole: 0, sendRole: 3,
		})
		if !errors.Is(err, errRoleOpenCapMissing) {
			t.Fatalf("err = %v, want %v", err, errRoleOpenCapMissing)
		}
	})

	t.Run("refused fails when ze sends KEEPALIVE", func(t *testing.T) {
		t.Parallel()
		client, server := net.Pipe()
		defer client.Close() //nolint:errcheck // test pipe

		go func() {
			defer server.Close() //nolint:errcheck // test pipe
			_, _ = readBGPMessageOpen(server)
			_ = roleIncomingOpen(server, 65000, []byte{0})
			_, _ = server.Write(message.PackTo(&message.Keepalive{}, nil))
		}()

		err := runRoleOpenProbe(client, roleOpenProbeConfig{
			mode: roleOpenProbeModeRefused, asn: 65001, wantLocalRole: 0, sendRole: 3,
		})
		if !errors.Is(err, errRoleOpenAccepted) {
			t.Fatalf("err = %v, want %v", err, errRoleOpenAccepted)
		}
	})

	t.Run("establish passes on Role cap and KEEPALIVE exchange", func(t *testing.T) {
		t.Parallel()
		client, server := net.Pipe()
		defer client.Close() //nolint:errcheck // test pipe

		peerKA := make(chan error, 1)
		go func() {
			defer server.Close() //nolint:errcheck // test pipe
			_, _ = readBGPMessageOpen(server)
			_ = roleIncomingOpen(server, 65000, []byte{0})
			_, _ = server.Write(message.PackTo(&message.Keepalive{}, nil))
			var hdr [message.HeaderLen]byte
			_, readErr := io.ReadFull(server, hdr[:])
			peerKA <- readErr
		}()

		err := runRoleOpenProbe(client, roleOpenProbeConfig{
			mode: roleOpenProbeModeEstablish, asn: 65001, wantLocalRole: 0, sendRole: 3,
		})
		if err != nil {
			t.Fatalf("expected establish probe to pass, got: %v", err)
		}
		if err := <-peerKA; err != nil {
			t.Fatalf("server did not receive peer KEEPALIVE: %v", err)
		}
	})
}
