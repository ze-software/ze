// Design: docs/architecture/testing/ci-format.md -- option=update:value=withdraw-route
// Related: expect.go, message.go, peer.go, reject.go -- explicit route withdrawal support

package peer

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestPeerWithdrawRoute verifies option=update:value=withdraw-route parsing,
// ClaimLine contract acceptance, after-file gating with active KEEPALIVE
// handling, and RFC 4271/4760 UPDATE wire encoding for IPv4 and IPv6 prefixes.
func TestPeerWithdrawRoute(t *testing.T) {
	t.Run("parse_valid", func(t *testing.T) {
		trigger := filepath.Join(t.TempDir(), "withdraw.go")
		lines := []string{
			"option=update:value=withdraw-route:prefix=10.20.0.0/24",
			"option=update:value=withdraw-route:prefix=2001:db8:20::/48:after-file=" + trigger,
			// Non-canonical host bits are masked cleanly on parse.
			"option=update:value=withdraw-route:prefix=10.30.1.9/24:after-file=" + trigger,
		}
		for _, line := range lines {
			if _, err := ClaimLine(line); err != nil {
				t.Fatalf("ClaimLine(%q) failed: %v", line, err)
			}
		}

		expectPath := filepath.Join(t.TempDir(), "withdraw.msg")
		content := lines[0] + "\n" + lines[1] + "\n" + lines[2] + "\n"
		if err := os.WriteFile(expectPath, []byte(content), 0o600); err != nil {
			t.Fatalf("write expect file: %v", err)
		}
		_, cfg, err := LoadExpectFile(expectPath)
		if err != nil {
			t.Fatalf("LoadExpectFile failed: %v", err)
		}
		if len(cfg.WithdrawRoutes) != 3 {
			t.Fatalf("WithdrawRoutes count = %d, want 3", len(cfg.WithdrawRoutes))
		}
		if cfg.WithdrawRoutes[0].Prefix != netip.MustParsePrefix("10.20.0.0/24") || cfg.WithdrawRoutes[0].AfterFile != "" {
			t.Fatalf("WithdrawRoutes[0] = %+v", cfg.WithdrawRoutes[0])
		}
		if cfg.WithdrawRoutes[1].Prefix != netip.MustParsePrefix("2001:db8:20::/48") || cfg.WithdrawRoutes[1].AfterFile != trigger {
			t.Fatalf("WithdrawRoutes[1] = %+v", cfg.WithdrawRoutes[1])
		}
		if cfg.WithdrawRoutes[2].Prefix != netip.MustParsePrefix("10.30.1.0/24") {
			t.Fatalf("WithdrawRoutes[2] masked prefix = %v, want 10.30.1.0/24", cfg.WithdrawRoutes[2].Prefix)
		}
	})

	t.Run("parse_rejects", func(t *testing.T) {
		badLines := []struct {
			name string
			line string
		}{
			{name: "missing prefix", line: "option=update:value=withdraw-route:after-file=/tmp/x"},
			{name: "empty prefix", line: "option=update:value=withdraw-route:prefix="},
			{name: "malformed prefix", line: "option=update:value=withdraw-route:prefix=not-a-cidr"},
			{name: "ipv4-in-ipv6", line: "option=update:value=withdraw-route:prefix=::ffff:10.0.0.1/96"},
			{name: "empty after-file", line: "option=update:value=withdraw-route:prefix=10.20.0.0/24:after-file="},
			{name: "unknown key", line: "option=update:value=withdraw-route:prefix=10.20.0.0/24:bogus=1"},
		}
		for _, tc := range badLines {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := ClaimLine(tc.line); err == nil {
					t.Fatalf("ClaimLine(%q) accepted invalid line", tc.line)
				}
				expectPath := filepath.Join(t.TempDir(), "bad.msg")
				if err := os.WriteFile(expectPath, []byte(tc.line+"\n"), 0o600); err != nil {
					t.Fatalf("write expect file: %v", err)
				}
				if _, _, err := LoadExpectFile(expectPath); err == nil {
					t.Fatalf("LoadExpectFile(%q) accepted invalid line", tc.line)
				}
			})
		}
	})

	t.Run("ipv4_after_file_and_keepalive", func(t *testing.T) {
		trigger := filepath.Join(t.TempDir(), "withdraw-v4.trigger")
		runWithdrawPipeTest(t, withdrawPipeCase{
			expectLines: []string{
				"option=update:value=send-route:prefix=10.20.0.0/24:origin-as=65001:next-hop=192.0.2.1",
				"option=update:value=withdraw-route:prefix=10.20.0.0/24:after-file=" + trigger,
				"expect=bgp:conn=1:seq=1:hex=ffffffffffffffffffffffffffffffff001304",
				"option=linger",
			},
			triggerPath: trigger,
			wantAnnounce: func(t *testing.T, body []byte) {
				t.Helper()
				if len(body) < 4 {
					t.Fatalf("announce UPDATE body too short: %d", len(body))
				}
				if withLen := binary.BigEndian.Uint16(body[0:2]); withLen != 0 {
					t.Fatalf("announce WithdrawnRoutesLen = %d, want 0", withLen)
				}
			},
			wantWithdraw: func(t *testing.T, body []byte) {
				t.Helper()
				want := []byte{
					0x00, 0x04, // Withdrawn Routes Length = 4
					24, 10, 20, 0, // 10.20.0.0/24
					0x00, 0x00, // Total Path Attribute Length = 0
				}
				if !bytes.Equal(body, want) {
					t.Fatalf("IPv4 withdrawal body = %x, want %x", body, want)
				}
			},
		})
	})

	t.Run("ipv6_after_file_without_linger", func(t *testing.T) {
		trigger := filepath.Join(t.TempDir(), "withdraw-v6.trigger")
		runWithdrawPipeTest(t, withdrawPipeCase{
			expectLines: []string{
				"option=update:value=withdraw-route:prefix=2001:db8:20::/48:after-file=" + trigger,
				"expect=bgp:conn=1:seq=1:hex=ffffffffffffffffffffffffffffffff001304",
			},
			triggerPath: trigger,
			wantWithdraw: func(t *testing.T, body []byte) {
				t.Helper()
				want := []byte{
					0x00, 0x00, // Withdrawn Routes Length = 0
					0x00, 0x0d, // Total Path Attribute Length = 13
					0x80, 15, 10, // MP_UNREACH_NLRI (optional non-transitive, len 10)
					0x00, 0x02, // AFI = IPv6
					0x01, // SAFI = Unicast
					48,   // Prefix length = 48 bits
					0x20, 0x01, 0x0d, 0xb8, 0x00, 0x20,
				}
				if !bytes.Equal(body, want) {
					t.Fatalf("IPv6 withdrawal body = %x, want %x", body, want)
				}
			},
		})
	})
}

type withdrawPipeCase struct {
	expectLines  []string
	triggerPath  string
	wantAnnounce func(t *testing.T, body []byte)
	wantWithdraw func(t *testing.T, body []byte)
}

func runWithdrawPipeTest(t *testing.T, tc withdrawPipeCase) {
	t.Helper()
	expectPath := filepath.Join(t.TempDir(), "peer.msg")
	var content bytes.Buffer
	for _, line := range tc.expectLines {
		content.WriteString(line)
		content.WriteByte('\n')
	}
	if err := os.WriteFile(expectPath, content.Bytes(), 0o600); err != nil {
		t.Fatalf("write expect file: %v", err)
	}
	rules, cfg, err := LoadExpectFile(expectPath)
	if err != nil {
		t.Fatalf("LoadExpectFile: %v", err)
	}
	cfg.Mode = ModeCheck
	cfg.Output = new(bytes.Buffer)
	cfg.Expect = rules

	p, err := New(cfg)
	if err != nil {
		t.Fatalf("New peer: %v", err)
	}

	local, remote := net.Pipe()
	defer func() { _ = local.Close() }()
	defer func() { _ = remote.Close() }()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	peerDone := make(chan Result, 1)
	go func() {
		peerDone <- p.handleConnection(ctx, local)
	}()

	reader := newMessageReader(remote)
	if err := remote.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatalf("set remote deadline: %v", err)
	}

	// Send OPEN (AS 65002, router-id 192.0.2.2) to bring up session.
	remoteOpen := testPeerOpenFrame(65002, 180, [4]byte{192, 0, 2, 2})
	if _, err := remote.Write(remoteOpen); err != nil {
		t.Fatalf("write remote OPEN: %v", err)
	}

	// Read peer's OPEN, initial KEEPALIVE, and initial send-route UPDATE.
	hdr, _, err := reader.readMessage()
	if err != nil || hdr[18] != MsgOPEN {
		t.Fatalf("read peer OPEN: hdr=%x err=%v", hdr, err)
	}
	hdr, _, err = reader.readMessage()
	if err != nil || hdr[18] != MsgKEEPALIVE {
		t.Fatalf("read peer KEEPALIVE: hdr=%x err=%v", hdr, err)
	}
	if tc.wantAnnounce != nil {
		hdr, annBody, err := reader.readMessage()
		if err != nil || hdr[18] != MsgUPDATE {
			t.Fatalf("read peer announce UPDATE: hdr=%x err=%v", hdr, err)
		}
		tc.wantAnnounce(t, annBody)
	}

	// Send a KEEPALIVE matching expect=seq=1 so the peer transitions into
	// completedWithWithdrawals (either holdSessionWithWithdrawals or
	// waitPendingWithdrawals), and verify it keeps replying with KEEPALIVE
	// while NOT sending the withdrawal before triggerPath exists.
	if _, err := remote.Write(KeepaliveMsg()); err != nil {
		t.Fatalf("write seq1 KEEPALIVE: %v", err)
	}
	hdr, _, err = reader.readMessage()
	if err != nil || hdr[18] != MsgKEEPALIVE {
		t.Fatalf("expected KEEPALIVE reply before trigger, got type=%v err=%v", hdr, err)
	}

	// Send another KEEPALIVE and confirm the reply is still KEEPALIVE, not an
	// early UPDATE withdrawal.
	if _, err := remote.Write(KeepaliveMsg()); err != nil {
		t.Fatalf("write second KEEPALIVE: %v", err)
	}
	hdr, _, err = reader.readMessage()
	if err != nil || hdr[18] != MsgKEEPALIVE {
		t.Fatalf("expected KEEPALIVE before after-file exists (no early withdraw), got hdr=%x err=%v", hdr, err)
	}

	// Create after-file and wait for the explicit UPDATE withdrawal.
	if err := os.WriteFile(tc.triggerPath, []byte("go\n"), 0o600); err != nil {
		t.Fatalf("write trigger file: %v", err)
	}
	hdr, wdBody, err := reader.readMessage()
	if err != nil || hdr[18] != MsgUPDATE {
		t.Fatalf("expected UPDATE withdrawal after trigger, got hdr=%x err=%v", hdr, err)
	}
	if tc.wantWithdraw != nil {
		tc.wantWithdraw(t, wdBody)
	}

	// Cancel context / close remote so linger peers exit cleanly.
	cancel()
	_ = remote.Close()
	res := <-peerDone
	if !res.Success && !cfg.Linger {
		t.Fatalf("peer failed: %+v", res)
	}
}

func testPeerOpenFrame(asn, holdTime uint16, id [4]byte) []byte {
	// OPEN body: version(1) + myAS(2) + holdTime(2) + bgpID(4) + optLen(1) = 10 bytes.
	const openBodyLen = 10
	frame := make([]byte, HeaderLen+openBodyLen)
	copy(frame, Marker)
	binary.BigEndian.PutUint16(frame[16:18], uint16(len(frame)))
	frame[18] = MsgOPEN
	body := frame[HeaderLen:]
	body[0] = 4
	binary.BigEndian.PutUint16(body[1:3], asn)
	binary.BigEndian.PutUint16(body[3:5], holdTime)
	copy(body[5:9], id[:])
	body[9] = 0
	return frame
}
