// Design: docs/functional-tests.md -- shared stub/daemon rig, config builders, and interface event observer for VPP firewall link-hold tests
// Related: misc_fixture_vpp.go -- vppWorkPaths, startVPPZe, stopFixtureProcess
// Related: vpp_stub_bundle_helper.go -- installVPPStubBundle managed VPP stub bundle
// Related: vpp_fixture_wedged.go -- wedgedRows, wedgedFinding, SSH CLI query helpers
// Related: vpp_fixture_firewall_wait_log.go -- pure stub JSONL log parsers and ordering assertions
// Related: vpp_fixture_firewall_wait_drivers.go -- boot, commit, restart, pending, and plugin-restart drivers
// Related: vpp_fixture_firewall_wait_fault_drivers.go -- late-refusal, Ze-started VPP, and unanswered-ACL drivers
// Related: vpp_fixture_firewall_mac_match.go -- drivers for an interface that finds its port by mac match

package fixture

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	vppMsgACLAddReplace   = "acl_add_replace"
	vppMsgACLDel          = "acl_del"
	vppMsgACLSetList      = "acl_interface_set_acl_list"
	vppMsgSetFlags        = "sw_interface_set_flags"
	vppMsgCreateVLANSubif = "create_vlan_subif"
	vppMsgDeleteSubif     = "delete_subif"
	vppMsgIPIPAddTunnel   = "ipip_add_tunnel"
	vppMsgIPIPDelTunnel   = "ipip_del_tunnel"
	vppMsgDeleteLoopback  = "delete_loopback"

	vppFieldSwIfIndex       = "sw_if_index"
	vppFieldParentSwIfIndex = "parent_sw_if_index"
	vppFieldFlags           = "flags"
	vppFieldACLs            = "acls"
	vppFieldACLIndex        = "acl_index"
	vppFieldRuleCount       = "rule_count"
	vppFieldWithheld        = "withheld"
	vppFieldRefused         = "refused"

	vppFlagAdminUp uint32 = 1

	vppFWCodePending     = "doctor-firewall-pending"
	vppFWCodeReapply     = "doctor-firewall-reapply"
	vppFWCodeLateRefusal = "doctor-firewall-late-refusal"

	vppFWReplyTimeout    = "1s"
	vppFWEnvReplyTimeout = "ze.firewall.vpp.reply-timeout"
	vppFWEnvVPPReply     = "ze.vpp.reply-timeout"
	vppFWEnvLogFirewall  = "ze.log.firewall"

	vppFWObserverFixture = "vpp/vpp-firewall-iface-observer"
	vppFWObserverName    = "vpp-fw-iface-observer"

	vppFWConnectedMsg    = "GoVPP connected"
	vppFWDisconnectedMsg = "vpp: process exited unexpectedly"

	vppFWPollDelay      = 100 * time.Millisecond
	vppFWStubLifetime   = 900
	vppFWRestartFixText = "request plugin restart firewall"
	vppFWFieldFix       = "fix"
	vppFWNameLo0        = "lo0"
	vppFWNoAnswerPhrase = "no answer"
)

const (
	vppFWTermSSH = "\t\t\tterm ssh { when { protocol tcp; destination-port 22; } then { accept; } }\n"
	vppFWTermDNS = "\t\t\tterm dns { when { protocol udp; destination-port 53; } then { accept; } }\n"
	// vppFWTermDenyTelnet adds a second explicit drop term so AC-4 can verify
	// the new ACL rule_count is bound before the newly added link goes up.
	vppFWTermDenyTelnet = "\t\t\tterm deny-telnet { when { protocol tcp; destination-port 23; } then { drop; } }\n"

	vppFWDummyLo0     = "\tdummy lo0 { unit 0 { ipv4 { address [ 10.10.0.1/24 ]; } } }\n"
	vppFWDummyLo0VLAN = "\tdummy lo0 { unit 0 { ipv4 { address [ 10.10.0.1/24 ]; } } unit 100 { vlan-id 100; ipv4 { address [ 10.10.100.1/24 ]; } } }\n"
	vppFWDummyLo1     = "\tdummy lo1 { unit 0 { ipv4 { address [ 10.11.0.1/24 ]; } } }\n"
	vppFWDummyLo1VLAN = "\tdummy lo1 { unit 0 { ipv4 { address [ 10.11.0.1/24 ]; } } unit 200 { vlan-id 200; ipv4 { address [ 10.11.200.1/24 ]; } } }\n"
	vppFWDummyLo2     = "\tdummy lo2 { unit 0 { ipv4 { address [ 10.12.0.1/24 ]; } } }\n"
	vppFWTunnelT0     = "\ttunnel t0 { encapsulation { ipip { local { ip 10.10.0.1; } remote { ip 10.10.0.2; } } } unit 0 { ipv4 { address [ 10.20.0.1/30 ]; } } }\n"
	vppFWTunnelT1     = "\ttunnel t1 { encapsulation { ipip { local { ip 10.11.0.1; } remote { ip 10.11.0.2; } } } unit 0 { ipv4 { address [ 10.21.0.1/30 ]; } } }\n"
)

// vppFWIfaceEvent is one interface/up or interface/down event observed from
// the daemon EventBus and persisted as JSONL by vppFWIfaceObserver.
type vppFWIfaceEvent struct {
	Event string `json:"event"`
	Name  string `json:"name"`
	Index int    `json:"index"`
}

// vppFWStartOpts configures a vppFWRig daemon + stub run.
type vppFWStartOpts struct {
	body         string
	vppExtra     string
	inject       []string
	ports        []vppFWStubPort
	noCarriers   []string
	withObserver bool
}

// vppFWStubPort is a port of VPP that Ze did not make: it has the name that VPP gives it, a
// MAC address, and no tag of Ze.
type vppFWStubPort struct {
	name string
	// late says that VPP has the port only once the fixture writes vppFWRig.latePortFile.
	late bool
}

// vppFWRig owns one ze daemon connected to a restartable Go VPP stub for the
// firewall link-hold functional tests.
type vppFWRig struct {
	dir        string
	socket     string
	stubLog    string
	eventLog   string
	login      string
	vppExtra   string
	bundle     *vppStubBundle
	ze         *fixtureProcess
	reloadFrom int
	stubSeq    int
	withObs    bool
}

// startVPPFWRig starts the VPP stub and ze on opts.body, returning once ze is
// ready, SSH is listening, and GoVPP is connected. The caller MUST call stop,
// which is non-nil when err is nil.
func startVPPFWRig(ctx context.Context, opts vppFWStartOpts) (rig *vppFWRig, stop func(), err error) {
	var cleanups []func()
	stopAll := func() {
		for _, cleanup := range slices.Backward(cleanups) {
			cleanup()
		}
	}
	defer func() {
		if err != nil {
			stopAll()
		}
	}()

	dir, socket, logPath, err := vppWorkPaths("vpp-fw-wait-")
	if err != nil {
		return nil, nil, err
	}
	cleanups = append(cleanups, func() { os.RemoveAll(dir) }) //nolint:errcheck // fixture cleanup

	login, err := vppForwardingShowLogin(ctx)
	if err != nil {
		return nil, nil, err
	}

	created := &vppFWRig{
		dir:      dir,
		socket:   socket,
		stubLog:  logPath,
		eventLog: filepath.Join(dir, "iface-events.jsonl"),
		login:    login,
		vppExtra: opts.vppExtra,
		stubSeq:  1,
		withObs:  opts.withObserver,
	}
	cleanups = append(cleanups, func() { created.stopStub() })

	stubArgs := vppFWInjectArgs(opts.inject)
	for _, port := range opts.ports {
		there := dir // It exists, so the first dump has the port.
		if port.late {
			there = created.latePortFile()
		}
		stubArgs = append(stubArgs, "--late-iface", port.name+":when="+there)
	}
	for _, spec := range opts.noCarriers {
		stubArgs = append(stubArgs, "--no-carrier", spec)
	}
	bundle, err := installVPPStubBundle(dir, socket, "", logPath, vppFWStubLifetime, false, stubArgs...)
	if err != nil {
		return nil, nil, err
	}
	created.bundle = bundle

	if err := created.store(ctx, opts.body); err != nil {
		return nil, nil, err
	}

	ready := filepath.Join(dir, "ready")
	ze, err := startVPPZe(ctx, created.config(opts.body), vppBundleZeEnv(bundle, map[string]string{
		envConfigDir:         dir,
		envSSHEphemeral:      created.addressFile(),
		envReadyFile:         ready,
		vppFWEnvVPPReply:     vppFWReplyTimeout,
		vppFWEnvReplyTimeout: vppFWReplyTimeout,
		envLogVPP:            logLevelInfo,
		envLogInterface:      logLevelInfo,
		vppFWEnvLogFirewall:  logLevelInfo,
		envLogBGP:            logLevelWarn,
	}))
	if err != nil {
		return nil, nil, err
	}
	cleanups = append(cleanups, func() { stopFixtureProcess(ze, 10*time.Second) })
	created.ze = ze

	for _, file := range []string{ready, created.addressFile()} {
		if !waitForFile(ctx, file, WaitAttempts(45, vppFWPollDelay, 350), vppFWPollDelay) {
			return nil, nil, fmt.Errorf("ze did not start: never wrote %s", file)
		}
	}
	if err := created.awaitConnected(ctx, 0); err != nil {
		return nil, nil, err
	}
	return created, stopAll, nil
}

func vppFWInjectArgs(specs []string) []string {
	if len(specs) == 0 {
		return nil
	}
	args := make([]string, 0, len(specs)*2)
	for _, spec := range specs {
		args = append(args, "--inject", spec)
	}
	return args
}

func (rig *vppFWRig) addressFile() string {
	return filepath.Join(rig.dir, "ssh.addr")
}

// latePortFile is the file whose presence puts the late ports of the rig into VPP.
func (rig *vppFWRig) latePortFile() string {
	return filepath.Join(rig.dir, "late-port")
}

// config renders the full daemon configuration around body.
func (rig *vppFWRig) config(body string) string {
	var tb textbuf.Buffer
	tb.Str("environment {\n}\n")
	tb.Str("bgp { router-id 10.0.0.1; session { asn { local 65533; } } }\n")
	if rig.withObs {
		tb.Str("bus { endpoint fw-iface-obs { external { run \"le test fixture ").
			Str(vppFWObserverFixture).Byte(' ').Str(rig.eventLog).
			Str("\"; } encoding json; } }\n")
	}
	tb.Str("vpp { enabled true; api-socket ").
		Str(rig.socket).Str("; lcp { enabled false; }")
	if rig.vppExtra != "" {
		tb.Byte(' ').Str(rig.vppExtra)
	}
	tb.Str(" }\n")
	tb.Str(body)
	tb.Str(rig.login)
	return tb.String()
}

// store initializes the daemon store and imports the initial config so
// `show doctor` runs every config-dependent diagnostic check.
func (rig *vppFWRig) store(ctx context.Context, body string) error {
	path := filepath.Join(rig.dir, "ze.conf")
	if err := os.WriteFile(path, []byte(rig.config(body)), 0o600); err != nil {
		return err
	}
	env := miscEnvironment(map[string]string{envConfigDir: rig.dir})
	initInput := vppForwardingShowUser + "\n" + valueSecret + "\n127.0.0.1\n2222\n\n"
	if code, stdout, stderr, err := runCaptured(ctx, env, initInput, "ze", argInit); err != nil {
		return fmt.Errorf("ze %s: %w", argInit, err)
	} else if code != 0 {
		return fmt.Errorf("ze %s: exit %d: %s%s", argInit, code, stdout, stderr)
	}
	if code, stdout, stderr, err := runCaptured(ctx, env, "", "ze", argConfig, impliedDirImport, "--yes", path); err != nil {
		return fmt.Errorf("ze %s %s: %w", argConfig, impliedDirImport, err)
	} else if code != 0 {
		return fmt.Errorf("ze %s %s: exit %d: %s%s", argConfig, impliedDirImport, code, stdout, stderr)
	}
	return nil
}

// stopStub terminates the running VPP stub while holding restarts and clears the socket path.
func (rig *vppFWRig) stopStub() {
	if rig == nil {
		return
	}
	if rig.bundle == nil {
		return
	}
	rig.bundle.stopRunningStub(true)
	_ = os.Remove(rig.socket)
}

// startFreshStub rotates the JSONL log and extra arguments on the held stub
// bundle, releases the hold so Ze's supervisor starts a new stub process, and
// waits for the new Unix socket.
func (rig *vppFWRig) startFreshStub(ctx context.Context, inject ...string) error {
	if rig == nil {
		return errors.New("vpp firewall rig is nil")
	}
	if rig.bundle == nil {
		return errors.New("vpp stub bundle is not initialized")
	}
	rig.stubSeq++
	var name textbuf.Buffer
	logPath := filepath.Join(rig.dir, name.Str("vpp-requests-").Int(int64(rig.stubSeq)).Str(".jsonl").String())
	if err := rig.bundle.setLogAndArgs(logPath, vppFWInjectArgs(inject)...); err != nil {
		return err
	}
	rig.stubLog = logPath
	if err := rig.bundle.releaseHold(); err != nil {
		return err
	}
	if !waitForFile(ctx, rig.socket, WaitAttempts(15, vppFWPollDelay, 100), vppFWPollDelay) {
		return errors.New("restarted VPP stub socket did not appear")
	}
	return nil
}

func (rig *vppFWRig) connectCount() int {
	return strings.Count(rig.ze.output.String(), vppFWConnectedMsg)
}

func (rig *vppFWRig) disconnectCount() int {
	return strings.Count(rig.ze.output.String(), vppFWDisconnectedMsg)
}

func (rig *vppFWRig) awaitConnected(ctx context.Context, prev int) error {
	if Poll(ctx, WaitAttempts(25, vppFWPollDelay, 250), vppFWPollDelay, func() bool {
		return rig.connectCount() > prev
	}) {
		return nil
	}
	return fmt.Errorf("ze did not connect to VPP stub (connections stayed at %d)", prev)
}

func (rig *vppFWRig) awaitDisconnected(ctx context.Context, prev int) error {
	if Poll(ctx, WaitAttempts(20, vppFWPollDelay, 200), vppFWPollDelay, func() bool {
		return rig.disconnectCount() > prev
	}) {
		return nil
	}
	return fmt.Errorf("ze did not observe VPP disconnect (disconnects stayed at %d)", prev)
}

// reload commits body via SIGHUP and waits until the daemon logs completion or
// failure.
func (rig *vppFWRig) reload(ctx context.Context, body string) (output string, completed bool, err error) {
	if err := os.WriteFile(filepath.Join(rig.dir, "vpp.conf"), []byte(rig.config(body)), 0o600); err != nil {
		return "", false, err
	}
	rig.reloadFrom = len(rig.ze.output.String())
	if err := rig.ze.command.Process.Signal(syscall.SIGHUP); err != nil {
		return "", false, fmt.Errorf("signal reload: %w", err)
	}
	ended := Poll(ctx, WaitAttempts(25, vppFWPollDelay, 250), vppFWPollDelay, func() bool {
		output = rig.ze.output.String()[rig.reloadFrom:]
		completed = strings.Contains(output, plugin16ReloadCompleted)
		if completed {
			return true
		}
		return strings.Contains(output, plugin16ReloadFailed)
	})
	if !ended {
		return output, false, errors.New("reload never completed")
	}
	return output, completed, nil
}

// reloaded commits body and requires the reload to succeed.
func (rig *vppFWRig) reloaded(ctx context.Context, body string) error {
	output, completed, err := rig.reload(ctx, body)
	if err != nil {
		return err
	}
	if !completed {
		return fmt.Errorf("expected reload to succeed, got refusal: %s", output)
	}
	return nil
}

// ask executes one CLI command over SSH against the running daemon.
func (rig *vppFWRig) ask(ctx context.Context, line string, allowedCodes ...int) (string, error) {
	address, err := os.ReadFile(rig.addressFile())
	if err != nil {
		return "", err
	}
	host, port, err := net.SplitHostPort(strings.TrimSpace(string(address)))
	if err != nil {
		return "", fmt.Errorf("SSH address %q: %w", address, err)
	}
	code, stdout, stderr, err := runCaptured(ctx, miscEnvironment(map[string]string{
		envSSHHost:     host,
		envSSHPort:     port,
		envSSHUsername: vppForwardingShowUser,
		envSSHPassword: valueSecret,
		envConfigDir:   rig.dir,
	}), "", "ze", "cli", "-c", line)
	if err != nil {
		return "", fmt.Errorf("%s: %w", line, err)
	}
	if code != 0 {
		if !slices.Contains(allowedCodes, code) {
			return "", fmt.Errorf("%s exited %d: %s%s", line, code, stdout, stderr)
		}
	}
	return stdout, nil
}

// findings returns the diagnostic rows from `show doctor | json`.
func (rig *vppFWRig) findings(ctx context.Context) ([]map[string]any, error) {
	answer, err := rig.ask(ctx, "show doctor | json", 1)
	if err != nil {
		return nil, err
	}
	rows, err := wedgedRows(answer, "diagnostics")
	if err != nil {
		return nil, fmt.Errorf("show doctor: %w", err)
	}
	return rows, nil
}

// awaitFinding polls `show doctor | json` until a finding with code matching
// subjects and a non-empty fix appears.
func (rig *vppFWRig) awaitFinding(ctx context.Context, code string, subjects ...string) (map[string]any, error) {
	var last []map[string]any
	var found map[string]any
	var lastErr error
	if Poll(ctx, WaitAttempts(20, vppFWPollDelay, 200), vppFWPollDelay, func() bool {
		rows, err := rig.findings(ctx)
		if err != nil {
			lastErr = err
			return false
		}
		last = rows
		found = wedgedFinding(rows, code, true, subjects...)
		return found != nil
	}) {
		return found, nil
	}
	if lastErr != nil {
		return nil, fmt.Errorf("wait for %s: %w", code, lastErr)
	}
	return nil, fmt.Errorf("show doctor never reported %s matching %q: %v", code, subjects, last)
}

// awaitNoFinding polls `show doctor | json` until code is absent.
func (rig *vppFWRig) awaitNoFinding(ctx context.Context, code string) error {
	var last []map[string]any
	var lastErr error
	if Poll(ctx, WaitAttempts(20, vppFWPollDelay, 200), vppFWPollDelay, func() bool {
		rows, err := rig.findings(ctx)
		if err != nil {
			lastErr = err
			return false
		}
		last = rows
		return wedgedFinding(rows, code, false) == nil
	}) {
		return nil
	}
	if lastErr != nil {
		return fmt.Errorf("wait for %s to clear: %w", code, lastErr)
	}
	return fmt.Errorf("show doctor still reports %s: %v", code, last)
}

// awaitLog polls the active stub JSONL log until holds returns true.
func (rig *vppFWRig) awaitLog(
	ctx context.Context,
	percent int,
	fallback int,
	what string,
	holds func([]plugin16VPPEntry) bool,
) ([]plugin16VPPEntry, error) {
	var entries []plugin16VPPEntry
	var readErr error
	if Poll(ctx, WaitAttempts(percent, vppFWPollDelay, fallback), vppFWPollDelay, func() bool {
		entries, readErr = plugin16ReadVPPLog(rig.stubLog)
		if readErr != nil {
			return false
		}
		return holds(entries)
	}) {
		return entries, nil
	}
	if readErr != nil {
		return nil, fmt.Errorf("%s: %w", what, readErr)
	}
	return nil, fmt.Errorf("%s (stub log has %d entries: %v)", what, len(entries), entries)
}

// awaitIfaceEvents polls the interface event observer JSONL log until holds
// returns true.
func (rig *vppFWRig) awaitIfaceEvents(
	ctx context.Context,
	what string,
	holds func([]vppFWIfaceEvent) bool,
) ([]vppFWIfaceEvent, error) {
	var events []vppFWIfaceEvent
	var readErr error
	if Poll(ctx, WaitAttempts(20, vppFWPollDelay, 200), vppFWPollDelay, func() bool {
		events, readErr = vppFWReadIfaceEvents(rig.eventLog)
		if readErr != nil {
			return false
		}
		return holds(events)
	}) {
		return events, nil
	}
	if readErr != nil {
		return nil, fmt.Errorf("%s: %w", what, readErr)
	}
	return nil, fmt.Errorf("%s (observer recorded %v)", what, events)
}

// vppFWIfaceObserver runs as an external bus endpoint plugin subscribing to
// interface/up and interface/down events and appending each to args[0] as JSONL.
func vppFWIfaceObserver(ctx context.Context, args []string) error {
	reg := &sdk.Registration{
		Receives: nsReceiveDecls(ifaceevents.Namespace, []string{
			ifaceevents.EventUp,
			ifaceevents.EventDown,
		}, nil),
	}
	if declared, err := answerQuery(reg); declared {
		return err
	}
	if len(args) != 1 {
		return errors.New("vpp-firewall-iface-observer requires the event log path")
	}
	logFile, err := os.OpenFile(args[0], os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // fixture scratch log
	if err != nil {
		return fmt.Errorf("open observer event log %s: %w", args[0], err)
	}
	defer logFile.Close() //nolint:errcheck // observer shutdown cleanup

	plugin, err := newObserver(vppFWObserverName)
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // observer shutdown cleanup
	plugin.SetEnvelope(true)

	var writeMu sync.Mutex
	plugin.OnEvent(func(raw string) error {
		env, parseErr := rpc.ParseEventEnvelope(raw)
		if parseErr != nil {
			return parseErr
		}
		if env.Namespace != ifaceevents.Namespace {
			return nil
		}
		if env.Event != ifaceevents.EventUp {
			if env.Event != ifaceevents.EventDown {
				return nil
			}
		}
		var payload struct {
			Name  string `json:"name"`
			Index int    `json:"index"`
		}
		if unmarshalErr := json.Unmarshal(env.Payload, &payload); unmarshalErr != nil {
			return unmarshalErr
		}
		encoded, marshalErr := json.Marshal(vppFWIfaceEvent{
			Event: env.Event,
			Name:  payload.Name,
			Index: payload.Index,
		})
		if marshalErr != nil {
			return marshalErr
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		_, writeErr := logFile.Write(append(encoded, '\n'))
		return writeErr
	})
	return plugin.Run(ctx, reg)
}

// vppFWReadIfaceEvents reads all complete JSONL event records written by
// vppFWIfaceObserver. A missing file returns nil, nil for polling callers.
func vppFWReadIfaceEvents(path string) ([]vppFWIfaceEvent, error) {
	file, err := os.Open(path) //nolint:gosec // fixture scratch file
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open interface event log %s: %w", path, err)
	}
	defer file.Close() //nolint:errcheck // read-only fixture log
	var out []vppFWIfaceEvent
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var record vppFWIfaceEvent
		if json.Unmarshal(scanner.Bytes(), &record) != nil {
			break
		}
		out = append(out, record)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read interface event log %s: %w", path, err)
	}
	return out, nil
}

// vppFWCountDownEvents counts interface/down events for name in events. When
// name is empty, all interface/down events are counted.
func vppFWCountDownEvents(events []vppFWIfaceEvent, name string) int {
	count := 0
	for _, ev := range events {
		if ev.Event != ifaceevents.EventDown {
			continue
		}
		if name != "" {
			if ev.Name != name {
				continue
			}
		}
		count++
	}
	return count
}

// vppFWConfigBody builds a minimal VPP interface + firewall config block.
func vppFWConfigBody(ifaces, fw string) string {
	var tb textbuf.Buffer
	tb.Str("interface {\n\tbackend vpp;\n").Str(ifaces).Str("}\n")
	if fw != "" {
		tb.Str(fw)
	}
	return tb.String()
}

// vppFWTableBlock renders one `firewall { backend vpp; ... }` block with terms.
func vppFWTableBlock(terms string) string {
	var tb textbuf.Buffer
	tb.Str("firewall {\n\tbackend vpp;\n\ttable edge {\n\t\tfamily ip;\n\t\tchain input {\n")
	tb.Str("\t\t\ttype filter;\n\t\t\thook input;\n\t\t\tpriority 0;\n\t\t\tpolicy drop;\n")
	tb.Str(terms)
	tb.Str("\t\t}\n\t}\n}\n")
	return tb.String()
}

func vppFWRequireNoArgs(args []string, name string) error {
	if len(args) != 0 {
		return fmt.Errorf("%s takes no arguments", name)
	}
	return nil
}

// vppFWAssertFixNotPluginRestart verifies that finding's fix does not tell the
// operator to run `request plugin restart firewall`.
func vppFWAssertFixNotPluginRestart(finding map[string]any, code string) error {
	fix, _ := finding[vppFWFieldFix].(string)
	if fix == "" {
		return fmt.Errorf("%s has an empty fix: %v", code, finding)
	}
	if strings.Contains(fix, vppFWRestartFixText) {
		return fmt.Errorf("%s fix still suggests %q: %s", code, vppFWRestartFixText, fix)
	}
	return nil
}

// vppFWFindingMessage returns the string message field of a doctor row.
func vppFWFindingMessage(finding map[string]any) string {
	msg, _ := finding[fieldMessage].(string)
	return msg
}
