// Design: docs/architecture/fib/fib-depth-4-srv6.md -- VPP SRv6 service-policy and unset-locator functional fixture.
// Related: register_vpp_srv6_service_policy.go -- registers vpp/vpp-srv6-service-policy.
// Related: misc_fixture_vpp.go -- VPP stub process helpers and scratch path allocation.
// Related: srv6_bestpath_fixture.go -- RFC 9252 Prefix-SID L3 Service TLV BGP UPDATE builder.

package fixture

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppSRv6ServicePolicyDriverName = "vpp/vpp-srv6-service-policy"

	vppSRv6MsgPolicyAdd      = "sr_policy_add"
	vppSRv6MsgSteeringAddDel = "sr_steering_add_del"

	vppSRv6FieldBSID    = "bsid"
	vppSRv6FieldIsEncap = "is_encap"
	vppSRv6FieldIsDel   = "is_del"
	vppSRv6FieldSIDs    = "sids"
	vppSRv6FieldRetval  = "retval"

	vppSRv6LocatorPrefix = "2001:db8:96::/64"
	vppSRv6ExpectedBSID  = "2001:db8:96::1"
	vppSRv6ServiceSID    = "2001:db8:95::a"
	vppSRv6SIDCover      = "2001:db8:95::/64"
	vppSRv6ServicePrefix = "192.0.2.0/24"
	vppSRv6BGPNextHop    = "10.0.0.1"
	vppSRv6DummyIPv4     = "10.0.0.2/24"
	vppSRv6DummyIPv6     = "2001:db8:94::1/64"
	vppSRv6StaticNextHop = "2001:db8:94::2"
	vppSRv6PeerIP        = "127.0.0.2"

	vppSRv6LocalASN  uint16 = 65001
	vppSRv6OriginASN uint16 = 65101

	vppSRv6DoctorRefusedCode = "doctor-fib-vpp-srv6-refused"
	vppSRv6DoctorFixPrefix   = "set segment-routing srv6 locator"
	vppSRv6ShowDoctorCmd     = "show doctor | json"

	vppSRv6PollDelay    = 100 * time.Millisecond
	vppSRv6CLIPollDelay = 200 * time.Millisecond
	vppSRv6StubDeadline = 120
)

// vppSRv6PolicyRecord holds the decoded JSONL fields of one sr_policy_add entry.
type vppSRv6PolicyRecord struct {
	logIndex int
	bsid     string
	isEncap  bool
	retval   int64
	sids     []string
}

// vppSRv6SteeringRecord holds the decoded JSONL fields of one sr_steering_add_del entry.
type vppSRv6SteeringRecord struct {
	logIndex int
	bsid     string
	prefix   string
	isDel    bool
	retval   int64
}

// vppSRv6StubEvidence summarizes SRv6 policy and steering records from one VPP
// stub JSONL log in log order.
type vppSRv6StubEvidence struct {
	policies  []vppSRv6PolicyRecord
	steerings []vppSRv6SteeringRecord
}

// vppSRv6ServicePolicyDriver drives two end-to-end scenarios against the VPP
// stub on Linux:
//   - Case A: configured segment-routing srv6 locator allocates deterministic
//     BSID 2001:db8:96::1 inside 2001:db8:96::/64 and installs sr_policy_add
//     before sr_steering_add_del for 192.0.2.0/24 -> 2001:db8:95::a.
//   - Case B: unset locator fails closed with zero sr_policy_add and zero
//     sr_steering_add_del calls and surfaces doctor-fib-vpp-srv6-refused with
//     a `set segment-routing srv6 locator` fix via `show doctor | json`.
func vppSRv6ServicePolicyDriver(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("usage: " + vppSRv6ServicePolicyDriverName + " <case-a-bgp-port> <case-b-bgp-port> <case-b-ssh-port>")
	}
	caseABGPPort, err := parsePort(args, 0)
	if err != nil {
		return fmt.Errorf("case A BGP port: %w", err)
	}
	caseBBGPPort, err := parsePort(args, 1)
	if err != nil {
		return fmt.Errorf("case B BGP port: %w", err)
	}
	caseBSSHPort, err := parsePort(args, 2)
	if err != nil {
		return fmt.Errorf("case B SSH port: %w", err)
	}

	if err := runVPPSRv6ConfiguredLocatorCase(ctx, caseABGPPort); err != nil {
		return fmt.Errorf("case A (configured locator): %w", err)
	}
	if err := runVPPSRv6UnsetLocatorCase(ctx, caseBBGPPort, caseBSSHPort); err != nil {
		return fmt.Errorf("case B (unset locator): %w", err)
	}

	var ok textbuf.Buffer
	return ok.Str("OK: fib-vpp SRv6 service-policy installed deterministic BSID ").
		Str(vppSRv6ExpectedBSID).
		Str(" policy before steering and failed closed with ").
		Str(vppSRv6DoctorRefusedCode).
		Str(" when locator unset\n").
		StdErr()
}

// runVPPSRv6ConfiguredLocatorCase verifies AC-1 and AC-2: with a configured
// segment-routing srv6 locator and durable disk store, a BGP RFC 9252 service
// route installs an encapsulating sr_policy_add (bsid=2001:db8:96::1,
// sids=[2001:db8:95::a]) before sr_steering_add_del (prefix=192.0.2.0/24).
func runVPPSRv6ConfiguredLocatorCase(ctx context.Context, bgpPort int) error {
	dir, socket, logPath, err := vppWorkPaths("vpp-srv6-a-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	cfg := vppSRv6CaseConfig(socket, bgpPort, 0, true)
	configPath, diskEnv, err := vppSRv6PrepareDiskStore(ctx, dir, cfg, bgpPort)
	if err != nil {
		return err
	}

	stub, err := startVPPStub(ctx, socket, logPath, vppSRv6StubDeadline)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(stub, 2*time.Second)
	if !waitForFile(ctx, socket, WaitAttempts(15, 50*time.Millisecond, 100), 50*time.Millisecond) {
		return errors.New("VPP stub socket did not appear")
	}

	readyFile := filepath.Join(dir, "daemon.ready")
	daemonEnv := childEnvironment(diskEnv, map[string]string{
		vppEnvXDGDataHome: dir,
		envReadyFile:      readyFile,
		envLogVPP:         logLevelInfo,
		envLogFIBVPP:      logLevelDebug,
		envLogBGP:         logLevelInfo,
	})
	ze, err := startFixtureProcess(ctx, daemonEnv, "ze", "start", configPath)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppSRv6AwaitUnderlayReady(ctx, ze, readyFile, logPath); err != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return err
	}

	peerConn, err := vppSRv6DialAndAnnounce(ctx, bgpPort)
	if err != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return err
	}
	defer peerConn.Close() //nolint:errcheck // fixture teardown

	var scanErr error
	installed := Poll(ctx, WaitAttempts(30, vppSRv6PollDelay, 150), vppSRv6PollDelay, func() bool {
		ev, readErr := readVPPSRv6StubEvidence(logPath)
		if readErr != nil {
			scanErr = readErr
			return true
		}
		scanErr = nil
		if len(ev.policies) == 0 {
			return false
		}
		return vppSRv6HasSteerAdd(ev.steerings)
	})
	stopFixtureProcess(ze, 3*time.Second)
	if scanErr != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return scanErr
	}
	if !installed {
		dumpVPPFailureEvidence(ze, logPath)
		return errors.New("VPP stub did not observe both sr_policy_add and sr_steering_add_del (is_del=false)")
	}

	ev, err := readVPPSRv6StubEvidence(logPath)
	if err != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return err
	}
	if err := verifyVPPSRv6ConfiguredEvidence(&ev); err != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return err
	}
	return nil
}

// runVPPSRv6UnsetLocatorCase verifies AC-2 and AC-5 fail-closed behavior: with
// no segment-routing block configured, the same BGP RFC 9252 service route
// produces zero sr_policy_add and zero sr_steering_add_del VPP calls and
// surfaces doctor-fib-vpp-srv6-refused with a `set segment-routing srv6 locator`
// fix via `show doctor | json`.
func runVPPSRv6UnsetLocatorCase(ctx context.Context, bgpPort, sshPort int) error {
	dir, socket, logPath, err := vppWorkPaths("vpp-srv6-b-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	cfg := vppSRv6CaseConfig(socket, bgpPort, sshPort, false)
	configPath, diskEnv, err := vppSRv6PrepareDiskStore(ctx, dir, cfg, sshPort)
	if err != nil {
		return err
	}

	stub, err := startVPPStub(ctx, socket, logPath, vppSRv6StubDeadline)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(stub, 2*time.Second)
	if !waitForFile(ctx, socket, WaitAttempts(15, 50*time.Millisecond, 100), 50*time.Millisecond) {
		return errors.New("VPP stub socket did not appear")
	}

	readyFile := filepath.Join(dir, "daemon.ready")
	daemonEnv := childEnvironment(diskEnv, map[string]string{
		vppEnvXDGDataHome:    dir,
		envReadyFile:         readyFile,
		envLogVPP:            logLevelInfo,
		envLogFIBVPP:         logLevelDebug,
		envLogBGP:            logLevelInfo,
		envSSHPasswordDotted: valueTestPassword,
	})
	ze, err := startFixtureProcess(ctx, daemonEnv, "ze", "start", configPath)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppSRv6AwaitUnderlayReady(ctx, ze, readyFile, logPath); err != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return err
	}

	peerConn, err := vppSRv6DialAndAnnounce(ctx, bgpPort)
	if err != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return err
	}
	defer peerConn.Close() //nolint:errcheck // fixture teardown

	cliEnv := childEnvironment(diskEnv, map[string]string{
		vppEnvXDGDataHome:    dir,
		envSSHHost:           addrLoopback,
		envSSHPort:           strconv.Itoa(sshPort),
		envSSHUsername:       vppBatchingAdminUser,
		envSSHPasswordDotted: valueTestPassword,
	})

	finding, err := vppSRv6AwaitDoctorRefusal(ctx, cliEnv)
	stopFixtureProcess(ze, 3*time.Second)
	if err != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return err
	}
	if !strings.Contains(finding.Fix, vppSRv6DoctorFixPrefix) {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("doctor finding %s fix=%q does not contain %q", finding.Code, finding.Fix, vppSRv6DoctorFixPrefix)
	}
	if !strings.Contains(finding.Message, vppSRv6ServicePrefix) {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("doctor finding %s message=%q does not name refused prefix %s", finding.Code, finding.Message, vppSRv6ServicePrefix)
	}

	ev, err := readVPPSRv6StubEvidence(logPath)
	if err != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return err
	}
	if len(ev.policies) != 0 {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("expected zero sr_policy_add calls with unset locator, observed %d (%+v)", len(ev.policies), ev.policies)
	}
	if len(ev.steerings) != 0 {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("expected zero sr_steering_add_del calls with unset locator, observed %d (%+v)", len(ev.steerings), ev.steerings)
	}
	return nil
}

// vppSRv6CaseConfig renders the daemon configuration for Case A (withLocator
// true, no SSH listener needed) or Case B (withLocator false, SSH enabled on
// sshPort for `show doctor | json`).
func vppSRv6CaseConfig(socket string, bgpPort, sshPort int, withLocator bool) string {
	var tb textbuf.Buffer
	if sshPort > 0 {
		tb.Str("system {\n\tauthentication {\n\t\tuser ").Str(vppBatchingAdminUser).Str(" {\n\t\t\tpassword \"").
			Str(lsTestPasswordHash).Str("\";\n\t\t}\n\t}\n}\n").
			Str("environment {\n\tssh {\n\t\tenabled true;\n\t\tserver main {\n\t\t\tip ").
			Str(addrLoopback).Str(";\n\t\t\tport ").Int(int64(sshPort)).Str(";\n\t\t}\n\t}\n}\n")
	} else {
		tb.Str("environment {\n}\n")
	}
	tb.Str("bus {\n\tendpoint bgp-rib {\n\t\tinternal bgp-rib;\n\t}\n}\n").
		Str("bgp {\n\trouter-id 1.2.3.4;\n\tpeer peer1 {\n").
		Str("\t\tconnection {\n\t\t\tlocal { ip ").Str(addrLoopback).Str("; port ").Int(int64(bgpPort)).Str("; }\n").
		Str("\t\t\tremote { ip ").Str(vppSRv6PeerIP).Str("; connect false; }\n\t\t}\n").
		Str("\t\tsession {\n\t\t\tasn { local ").Int(int64(vppSRv6LocalASN)).Str("; remote ").Int(int64(vppSRv6LocalASN)).Str("; }\n").
		Str("\t\t\tfamily { ipv4/unicast { prefix { maximum 10000; } } }\n").
		Str("\t\t\tcapability { graceful-restart disable; }\n\t\t}\n").
		Str("\t\tbehavior { group-updates disable; }\n\t}\n}\n").
		Str("vpp { enabled true; external true; api-socket ").Str(socket).Str("; lcp { enabled false; } }\n").
		Str("connected {}\n").
		Str("interface {\n\tbackend vpp;\n\tdummy vpp-route0 {\n\t\tunit 0 {\n").
		Str("\t\t\tipv4 { address [ ").Str(vppSRv6DummyIPv4).Str(" ]; }\n").
		Str("\t\t\tipv6 { address [ ").Str(vppSRv6DummyIPv6).Str(" ]; }\n").
		Str("\t\t}\n\t}\n}\n").
		Str("static { table default { route ").Str(vppSRv6SIDCover).Str(" { next { hop ").Str(vppSRv6StaticNextHop).Str(" { } } } } }\n")
	if withLocator {
		tb.Str("segment-routing {\n\tsrv6 {\n\t\tlocator local {\n\t\t\tprefix ").Str(vppSRv6LocatorPrefix).Str(";\n\t\t}\n\t}\n}\n")
	}
	tb.Str("fib { vpp { } }\n")
	return tb.String()
}

// vppSRv6PrepareDiskStore initializes a persistent disk store under dir via
// daemonEnvironment(..., daemonStoreDisk), `ze init`, and `ze config import`.
func vppSRv6PrepareDiskStore(ctx context.Context, dir, cfg string, initSSHPort int) (string, []string, error) {
	configPath := filepath.Join(dir, "vpp.conf")
	if err := os.WriteFile(configPath, []byte(cfg), 0o600); err != nil {
		return "", nil, fmt.Errorf("write config %s: %w", configPath, err)
	}
	diskEnv := daemonEnvironment(os.Environ(), dir, daemonStoreDisk)
	initEnv := childEnvironment(diskEnv, map[string]string{
		vppEnvXDGDataHome: dir,
	})

	var initStdin textbuf.Buffer
	initStdin.Str(vppBatchingAdminUser).Byte('\n').
		Str(valueTestPassword).Byte('\n').
		Str(addrLoopback).Byte('\n').
		Int(int64(initSSHPort)).Byte('\n')
	code, stdout, stderr, err := runCaptured(ctx, initEnv, initStdin.String(), "ze", argInit)
	if err != nil {
		return "", nil, fmt.Errorf("ze init failed: %w (stderr=%s)", err, stderr)
	}
	if code != 0 {
		return "", nil, fmt.Errorf("ze init exited %d: stdout=%s stderr=%s", code, stdout, stderr)
	}

	code, stdout, stderr, err = runCaptured(ctx, initEnv, "", "ze", argConfig, "import", "--yes", configPath)
	if err != nil {
		return "", nil, fmt.Errorf("ze config import failed: %w (stderr=%s)", err, stderr)
	}
	if code != 0 {
		return "", nil, fmt.Errorf("ze config import exited %d: stdout=%s stderr=%s", code, stdout, stderr)
	}
	return configPath, diskEnv, nil
}

// vppSRv6AwaitUnderlayReady waits until ze writes its ready file and the VPP
// stub logs the static IPv6 SID cover route (proving VPP connected, fib-vpp
// opened and restored, and both connected and static covers are in Loc-RIB).
func vppSRv6AwaitUnderlayReady(ctx context.Context, ze *fixtureProcess, readyFile, logPath string) error {
	if !waitForFile(ctx, readyFile, WaitAttempts(25, vppSRv6PollDelay, 150), vppSRv6PollDelay) {
		return fmt.Errorf("ze did not write ready file %s", readyFile)
	}
	var scanErr error
	ready := Poll(ctx, WaitAttempts(25, vppSRv6PollDelay, 150), vppSRv6PollDelay, func() bool {
		matched, err := vppLogMatches(logPath, func(entry map[string]any) bool {
			if entry["msg"] != vppMsgIPRouteAddDelV2 {
				return false
			}
			fields, ok := entry["fields"].(map[string]any)
			if !ok {
				return false
			}
			if fields[vppStubFieldIsAdd] != true {
				return false
			}
			return fields[vppStubFieldPrefix] == vppSRv6SIDCover
		})
		if err != nil {
			scanErr = err
			return true
		}
		return matched
	})
	if scanErr != nil {
		return scanErr
	}
	if !ready {
		return fmt.Errorf("VPP stub never observed underlay SID cover %s (ze output length=%d)", vppSRv6SIDCover, len(ze.output.String()))
	}
	return nil
}

// vppSRv6DialAndAnnounce opens an iBGP TCP session from 127.0.0.2 to ze's BGP
// listener on 127.0.0.1:bgpPort, completes OPEN/KEEPALIVE, and sends one
// RFC 9252 IPv4 service UPDATE for 192.0.2.0/24 carrying Service SID
// 2001:db8:95::a. Caller MUST close the returned connection.
func vppSRv6DialAndAnnounce(ctx context.Context, bgpPort int) (net.Conn, error) {
	source := netip.MustParseAddr(vppSRv6PeerIP)
	target := net.JoinHostPort(addrLoopback, strconv.Itoa(bgpPort))
	dialer := net.Dialer{
		Timeout:   time.Second,
		LocalAddr: net.TCPAddrFromAddrPort(netip.AddrPortFrom(source, 0)),
	}
	var conn net.Conn
	var dialErr error
	if !Poll(ctx, WaitAttempts(15, vppSRv6PollDelay, 100), vppSRv6PollDelay, func() bool {
		conn, dialErr = dialer.DialContext(ctx, "tcp4", target)
		// refuse-by-default: guards Poll -- false retries while BGP listener finishes binding; dialErr is returned on failure.
		return dialErr == nil
	}) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("dial BGP listener %s from %s: %w", target, vppSRv6PeerIP, dialErr)
	}

	failed := true
	defer func() {
		if failed {
			_ = conn.Close() //nolint:errcheck // failed handshake owns socket cleanup
		}
	}()
	if err := conn.SetDeadline(time.Now().Add(15 * time.Second)); err != nil {
		return nil, err
	}
	id := source.As4()
	open := &message.Open{
		Version:       4,
		MyAS:          vppSRv6LocalASN,
		HoldTime:      0,
		BGPIdentifier: binary.BigEndian.Uint32(id[:]),
	}
	if _, err := conn.Write(message.PackTo(open, nil)); err != nil {
		return nil, fmt.Errorf("write BGP OPEN: %w", err)
	}
	if err := delayOpenFixtureRead(conn, 1); err != nil {
		return nil, fmt.Errorf("read ze BGP OPEN: %w", err)
	}
	if err := delayOpenFixtureRead(conn, 4); err != nil {
		return nil, fmt.Errorf("read ze BGP KEEPALIVE: %w", err)
	}
	if _, err := conn.Write(message.PackTo(&message.Keepalive{}, nil)); err != nil {
		return nil, fmt.Errorf("write BGP KEEPALIVE: %w", err)
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}

	sid := netip.MustParseAddr(vppSRv6ServiceSID)
	if err := srv6SendIPv4Update(conn, vppSRv6ServicePrefix, vppSRv6BGPNextHop, vppSRv6OriginASN, 200, &sid); err != nil {
		return nil, fmt.Errorf("send RFC 9252 SRv6 UPDATE: %w", err)
	}
	failed = false
	return conn, nil
}

// vppSRv6AwaitDoctorRefusal polls `ze cli -c "show doctor | json"` until a
// doctor-fib-vpp-srv6-refused finding appears.
func vppSRv6AwaitDoctorRefusal(ctx context.Context, cliEnv []string) (srv6DoctorFinding, error) {
	var matched srv6DoctorFinding
	var found bool
	var lastOut string
	var lastErr error
	ok := Poll(ctx, WaitAttempts(30, vppSRv6CLIPollDelay, 100), vppSRv6CLIPollDelay, func() bool {
		code, stdout, stderr, err := runCaptured(ctx, cliEnv, "", "ze", "cli", "-c", vppSRv6ShowDoctorCmd)
		if err != nil {
			lastErr = err
			return false
		}
		if code != 0 {
			if code != 1 {
				lastErr = fmt.Errorf("show doctor exited %d: %s", code, strings.TrimSpace(stderr))
				return false
			}
		}
		lastOut = stdout
		var answer srv6DoctorAnswer
		if err := json.Unmarshal([]byte(stdout), &answer); err != nil {
			lastErr = fmt.Errorf("decode show doctor JSON: %w", err)
			return false
		}
		lastErr = nil
		for _, diag := range answer.Diagnostics {
			if diag.Code == vppSRv6DoctorRefusedCode {
				matched = diag
				found = true
				return true
			}
		}
		return false
	})
	if ok {
		if found {
			return matched, nil
		}
	}
	if lastErr != nil {
		return srv6DoctorFinding{}, fmt.Errorf("show doctor never reported %s: %w (lastOut=%s)", vppSRv6DoctorRefusedCode, lastErr, lastOut)
	}
	return srv6DoctorFinding{}, fmt.Errorf("show doctor never reported %s (lastOut=%s)", vppSRv6DoctorRefusedCode, lastOut)
}

// readVPPSRv6StubEvidence reads the VPP stub JSONL log in order and decodes
// every sr_policy_add and sr_steering_add_del entry.
func readVPPSRv6StubEvidence(logPath string) (vppSRv6StubEvidence, error) {
	entries, err := plugin16ReadVPPLog(logPath)
	if err != nil {
		return vppSRv6StubEvidence{}, err
	}
	var ev vppSRv6StubEvidence
	for index, entry := range entries {
		switch entry.Message {
		case vppSRv6MsgPolicyAdd:
			rec, decodeErr := decodeVPPSRv6PolicyRecord(index, entry.Fields)
			if decodeErr != nil {
				return ev, decodeErr
			}
			ev.policies = append(ev.policies, rec)
		case vppSRv6MsgSteeringAddDel:
			rec, decodeErr := decodeVPPSRv6SteeringRecord(index, entry.Fields)
			if decodeErr != nil {
				return ev, decodeErr
			}
			ev.steerings = append(ev.steerings, rec)
		}
	}
	return ev, nil
}

func decodeVPPSRv6PolicyRecord(index int, fields map[string]any) (vppSRv6PolicyRecord, error) {
	bsid, ok := fields[vppSRv6FieldBSID].(string)
	if !ok {
		return vppSRv6PolicyRecord{}, fmt.Errorf("sr_policy_add missing string %s: %v", vppSRv6FieldBSID, fields)
	}
	isEncap, ok := fields[vppSRv6FieldIsEncap].(bool)
	if !ok {
		return vppSRv6PolicyRecord{}, fmt.Errorf("sr_policy_add missing bool %s: %v", vppSRv6FieldIsEncap, fields)
	}
	retval, ok := fields[vppSRv6FieldRetval].(float64)
	if !ok {
		return vppSRv6PolicyRecord{}, fmt.Errorf("sr_policy_add missing numeric %s: %v", vppSRv6FieldRetval, fields)
	}
	rawSIDs, ok := fields[vppSRv6FieldSIDs].([]any)
	if !ok {
		return vppSRv6PolicyRecord{}, fmt.Errorf("sr_policy_add missing list %s: %v", vppSRv6FieldSIDs, fields)
	}
	sids := make([]string, 0, len(rawSIDs))
	for _, raw := range rawSIDs {
		sid, isStr := raw.(string)
		if !isStr {
			return vppSRv6PolicyRecord{}, fmt.Errorf("sr_policy_add non-string SID element %T", raw)
		}
		sids = append(sids, sid)
	}
	return vppSRv6PolicyRecord{
		logIndex: index,
		bsid:     bsid,
		isEncap:  isEncap,
		retval:   int64(retval),
		sids:     sids,
	}, nil
}

func decodeVPPSRv6SteeringRecord(index int, fields map[string]any) (vppSRv6SteeringRecord, error) {
	bsid, ok := fields[vppSRv6FieldBSID].(string)
	if !ok {
		return vppSRv6SteeringRecord{}, fmt.Errorf("sr_steering_add_del missing string %s: %v", vppSRv6FieldBSID, fields)
	}
	prefix, ok := fields[vppStubFieldPrefix].(string)
	if !ok {
		return vppSRv6SteeringRecord{}, fmt.Errorf("sr_steering_add_del missing string %s: %v", vppStubFieldPrefix, fields)
	}
	isDel, ok := fields[vppSRv6FieldIsDel].(bool)
	if !ok {
		return vppSRv6SteeringRecord{}, fmt.Errorf("sr_steering_add_del missing bool %s: %v", vppSRv6FieldIsDel, fields)
	}
	retval, ok := fields[vppSRv6FieldRetval].(float64)
	if !ok {
		return vppSRv6SteeringRecord{}, fmt.Errorf("sr_steering_add_del missing numeric %s: %v", vppSRv6FieldRetval, fields)
	}
	return vppSRv6SteeringRecord{
		logIndex: index,
		bsid:     bsid,
		prefix:   prefix,
		isDel:    isDel,
		retval:   int64(retval),
	}, nil
}

func vppSRv6HasSteerAdd(steerings []vppSRv6SteeringRecord) bool {
	for _, s := range steerings {
		if !s.isDel {
			return true
		}
	}
	return false
}

// verifyVPPSRv6ConfiguredEvidence validates all Case A ordering, BSID,
// encapsulation, SID, and steering invariants.
func verifyVPPSRv6ConfiguredEvidence(ev *vppSRv6StubEvidence) error {
	if len(ev.policies) == 0 {
		return errors.New("missing sr_policy_add entry in VPP stub log")
	}
	var steer vppSRv6SteeringRecord
	foundSteer := false
	for _, s := range ev.steerings {
		if !s.isDel {
			steer = s
			foundSteer = true
			break
		}
	}
	if !foundSteer {
		return errors.New("missing sr_steering_add_del (is_del=false) entry in VPP stub log")
	}

	policy := ev.policies[0]
	if policy.logIndex >= steer.logIndex {
		return fmt.Errorf("sr_policy_add (log index %d) must precede sr_steering_add_del (log index %d)", policy.logIndex, steer.logIndex)
	}
	if !policy.isEncap {
		return errors.New("sr_policy_add has is_encap=false, want true")
	}
	if policy.retval != 0 {
		return fmt.Errorf("sr_policy_add retval=%d, want 0", policy.retval)
	}
	if !slices.Equal(policy.sids, []string{vppSRv6ServiceSID}) {
		return fmt.Errorf("sr_policy_add sids=%v, want [%s]", policy.sids, vppSRv6ServiceSID)
	}

	bsid, err := netip.ParseAddr(policy.bsid)
	if err != nil {
		return fmt.Errorf("parse policy bsid %q: %w", policy.bsid, err)
	}
	if !bsid.Is6() {
		return fmt.Errorf("policy bsid %s is not IPv6", bsid)
	}
	locatorPrefix := netip.MustParsePrefix(vppSRv6LocatorPrefix)
	if !locatorPrefix.Contains(bsid) {
		return fmt.Errorf("policy bsid %s is outside configured locator %s", bsid, locatorPrefix)
	}
	expectedBSID := netip.MustParseAddr(vppSRv6ExpectedBSID)
	if bsid != expectedBSID {
		return fmt.Errorf("policy bsid=%s, want deterministic %s", bsid, expectedBSID)
	}
	serviceSID := netip.MustParseAddr(vppSRv6ServiceSID)
	if bsid == serviceSID {
		return fmt.Errorf("policy bsid %s must not reuse remote Service SID %s", bsid, serviceSID)
	}

	if steer.isDel {
		return errors.New("sr_steering_add_del has is_del=true, want false")
	}
	if steer.retval != 0 {
		return fmt.Errorf("sr_steering_add_del retval=%d, want 0", steer.retval)
	}
	if steer.prefix != vppSRv6ServicePrefix {
		return fmt.Errorf("sr_steering_add_del prefix=%q, want %q", steer.prefix, vppSRv6ServicePrefix)
	}
	steerBSID, err := netip.ParseAddr(steer.bsid)
	if err != nil {
		return fmt.Errorf("parse steering bsid %q: %w", steer.bsid, err)
	}
	if steerBSID != bsid {
		return fmt.Errorf("sr_steering_add_del bsid=%s does not match sr_policy_add bsid=%s", steerBSID, bsid)
	}
	return nil
}
