// Design: docs/architecture/meta/role.md -- fail-closed RFC 9234 OPEN validation probe
// Related: register_role_open_probe.go -- registration of plugin/bgp-role-open-probe
// Related: role_incoming_open.go -- BGP OPEN/NOTIFICATION wire helpers
//
// bgp-role-open-probe is a standalone scripted BGP peer step used by
// role-open-refused-validator-down (.ci) in both internal and forked modes.
// It dials Ze's passive BGP listener from a configured peer IP, sends a BGP
// OPEN carrying an RFC 9234 Role capability (code 9), verifies Ze's own OPEN
// carries the expected local Role capability (RFC 9234 Section 4.1), and then
// verifies either:
//   - mode "refused": Ze rejects the OPEN with exact NOTIFICATION 2/11 (Role
//     Mismatch, RFC 9234 Section 4.2) and closes the socket (EOF);
//   - mode "establish": Ze accepts the OPEN by sending KEEPALIVE, then the
//     probe replies with KEEPALIVE and closes cleanly.
package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// The probe's two modes: outcomeRefused, and roleOpenProbeModeEstablish.
	roleOpenProbeModeEstablish = "establish"

	roleOpenProbeUsage = "usage: plugin/bgp-role-open-probe <refused|establish> <addr> <local-ip> <asn> <want-local-role> <send-remote-role>"

	bgpMsgTypeOpen         = 1
	bgpMsgTypeNotification = 3
	bgpMsgTypeKeepalive    = 4
)

var (
	errRoleOpenProbeUsage    = errors.New(roleOpenProbeUsage)
	errRoleOpenCapMissing    = errors.New("ze OPEN omitted RFC 9234 Role capability (code 9)")
	errRoleOpenCapMismatch   = errors.New("ze OPEN Role capability value mismatch")
	errRoleOpenAccepted      = errors.New("ze accepted OPEN with KEEPALIVE while policy validator was down; want NOTIFICATION 2/11")
	errRoleOpenUnexpectedMsg = errors.New("unexpected BGP response after OPEN")
)

type roleOpenProbeConfig struct {
	mode          string
	addr          string
	localIP       string
	asn           uint16
	wantLocalRole uint8
	sendRole      uint8
}

func parseRoleOpenProbeArgs(args []string) (roleOpenProbeConfig, error) {
	if len(args) != 6 {
		return roleOpenProbeConfig{}, errRoleOpenProbeUsage
	}
	mode := args[0]
	if mode != outcomeRefused {
		if mode != roleOpenProbeModeEstablish {
			return roleOpenProbeConfig{}, fmt.Errorf("%w: unknown mode %q", errRoleOpenProbeUsage, mode)
		}
	}
	asn, err := strconv.ParseUint(args[3], 10, 16)
	if err != nil {
		return roleOpenProbeConfig{}, fmt.Errorf("parse asn %q: %w", args[3], err)
	}
	wantLocal, err := strconv.ParseUint(args[4], 10, 8)
	if err != nil {
		return roleOpenProbeConfig{}, fmt.Errorf("parse want-local-role %q: %w", args[4], err)
	}
	sendRemote, err := strconv.ParseUint(args[5], 10, 8)
	if err != nil {
		return roleOpenProbeConfig{}, fmt.Errorf("parse send-remote-role %q: %w", args[5], err)
	}
	return roleOpenProbeConfig{
		mode:          mode,
		addr:          args[1],
		localIP:       args[2],
		asn:           uint16(asn),
		wantLocalRole: uint8(wantLocal),
		sendRole:      uint8(sendRemote),
	}, nil
}

func bgpRoleOpenProbeDriver(ctx context.Context, args []string) error {
	cfg, err := parseRoleOpenProbeArgs(args)
	if err != nil {
		return err
	}
	conn, err := dialRoleOpenProbe(ctx, cfg.addr, cfg.localIP)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // owned probe socket

	if err := runRoleOpenProbe(conn, cfg); err != nil {
		return err
	}

	var report textbuf.Buffer
	report.Str("OK: ze OPEN carried Role capability ").Int(int64(cfg.wantLocalRole))
	if cfg.mode == outcomeRefused {
		report.Str(" and refused peer OPEN with NOTIFICATION 2/11\n")
	} else {
		report.Str(" and session established\n")
	}
	_, err = os.Stdout.WriteString(report.String())
	return err
}

func dialRoleOpenProbe(ctx context.Context, addr, localIP string) (net.Conn, error) {
	var conn net.Conn
	var dialErr error
	if !Poll(ctx, WaitAttempts(60, 100*time.Millisecond, 30), 100*time.Millisecond, func() bool {
		conn, dialErr = roleIncomingDial(ctx, addr, localIP)
		// refuse-by-default: guards Poll -- listener readiness retries; dialErr is returned on expiry.
		return dialErr == nil
	}) {
		return nil, fmt.Errorf("listener %s did not accept %s: %w", addr, localIP, dialErr)
	}
	return conn, nil
}

// runRoleOpenProbe executes one OPEN exchange against conn and validates both
// Ze's outgoing Role capability (RFC 9234 S4.1) and Ze's accept/refuse verdict
// (RFC 9234 S4.2).
func runRoleOpenProbe(conn net.Conn, cfg roleOpenProbeConfig) error {
	if err := roleIncomingOpen(conn, cfg.asn, []byte{cfg.sendRole}); err != nil {
		return fmt.Errorf("send peer OPEN: %w", err)
	}
	localOpen, err := readBGPMessageOpen(conn)
	if err != nil {
		return fmt.Errorf("read ze OPEN: %w", err)
	}
	if err := verifyOpenRoleCapability(localOpen, cfg.wantLocalRole); err != nil {
		return err
	}
	if cfg.mode == outcomeRefused {
		return verifyOpenRefusedRoleMismatch(conn)
	}
	return verifyOpenEstablished(conn)
}

func readBGPMessageOpen(conn net.Conn) (*message.Open, error) {
	var header [message.HeaderLen]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return nil, fmt.Errorf("read OPEN header: %w", err)
	}
	hdr, err := message.ParseHeader(header[:])
	if err != nil {
		return nil, fmt.Errorf("parse OPEN header: %w", err)
	}
	if err := hdr.ValidateLengthWithMax(false); err != nil {
		return nil, fmt.Errorf("validate OPEN header length: %w", err)
	}
	if header[18] != bgpMsgTypeOpen {
		return nil, fmt.Errorf("%w: got message type %d before OPEN", errRoleOpenUnexpectedMsg, header[18])
	}
	body := make([]byte, int(hdr.Length)-message.HeaderLen)
	if _, err := io.ReadFull(conn, body); err != nil {
		return nil, fmt.Errorf("read OPEN body: %w", err)
	}
	open, err := message.UnpackOpen(body)
	if err != nil {
		return nil, fmt.Errorf("unpack ze OPEN: %w", err)
	}
	return open, nil
}

// verifyOpenRoleCapability checks that open advertises RFC 9234 Role capability
// code 9 with the exact 1-octet value wantRole.
func verifyOpenRoleCapability(open *message.Open, wantRole uint8) error {
	caps, err := capability.ParseFromOptionalParams(open.OptionalParams, open.ExtendedParams)
	if err != nil {
		return fmt.Errorf("parse ze OPEN capabilities: %w", err)
	}
	for _, c := range caps {
		if c.Code() != capability.CodeRole {
			continue
		}
		unknown, ok := c.(*capability.Unknown)
		if !ok {
			return fmt.Errorf("%w: unexpected capability representation %T", errRoleOpenCapMismatch, c)
		}
		if len(unknown.Data) != 1 {
			return fmt.Errorf("%w: got %d octets (%x), want 1 octet (%02x)", errRoleOpenCapMismatch, len(unknown.Data), unknown.Data, wantRole)
		}
		if unknown.Data[0] != wantRole {
			return fmt.Errorf("%w: got %d, want %d", errRoleOpenCapMismatch, unknown.Data[0], wantRole)
		}
		return nil
	}
	return errRoleOpenCapMissing
}

func verifyOpenRefusedRoleMismatch(conn net.Conn) error {
	var header [message.HeaderLen]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return fmt.Errorf("read response after OPEN: %w", err)
	}
	if header[18] == bgpMsgTypeKeepalive {
		return errRoleOpenAccepted
	}
	// Read up to 3 remaining octets: exact NOTIFICATION 2/11 has 2 body octets
	// followed by EOF (21 bytes total). A 3rd octet catches trailing data.
	tail, err := io.ReadAll(io.LimitReader(conn, 3))
	if err != nil {
		return fmt.Errorf("read NOTIFICATION tail: %w", err)
	}
	packet := append(header[:], tail...)
	want := roleIncomingNotification(2, 11)
	if !bytes.Equal(packet, want) {
		return fmt.Errorf("%w: got %x, want NOTIFICATION 2/11 (%x) and EOF", errRoleOpenUnexpectedMsg, packet, want)
	}
	return nil
}

func verifyOpenEstablished(conn net.Conn) error {
	var header [message.HeaderLen]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return fmt.Errorf("read KEEPALIVE after OPEN: %w", err)
	}
	hdr, err := message.ParseHeader(header[:])
	if err != nil {
		return fmt.Errorf("parse response header: %w", err)
	}
	if header[18] == bgpMsgTypeNotification {
		body := make([]byte, max(int(hdr.Length)-message.HeaderLen, 0))
		if len(body) > 0 {
			if _, readErr := io.ReadFull(conn, body); readErr != nil {
				return fmt.Errorf("%w: ze sent NOTIFICATION and closed: %w", errRoleOpenUnexpectedMsg, readErr)
			}
		}
		return fmt.Errorf("%w: ze sent NOTIFICATION %x instead of KEEPALIVE", errRoleOpenUnexpectedMsg, body)
	}
	if header[18] != bgpMsgTypeKeepalive {
		return fmt.Errorf("%w: got message type %d, want KEEPALIVE (4)", errRoleOpenUnexpectedMsg, header[18])
	}
	if hdr.Length != message.HeaderLen {
		return fmt.Errorf("%w: KEEPALIVE length %d, want %d", errRoleOpenUnexpectedMsg, hdr.Length, message.HeaderLen)
	}
	if _, err := conn.Write(message.PackTo(&message.Keepalive{}, nil)); err != nil {
		return fmt.Errorf("send KEEPALIVE: %w", err)
	}
	return nil
}
