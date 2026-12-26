// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- VPP FIB batching and MPLS label-ownership functional fixtures
// Related: register_vpp_fib_batching.go -- registers the VPP FIB batching and MPLS label-ownership fixture drivers

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/textbuf"
	testpeer "github.com/ze-software/ze/internal/test/peer"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	vppMPLSSelectedPrefix    = "10.30.0.0/24"
	vppMPLSControlPrefix     = "10.31.0.0/24"
	vppMPLSSelectedLabel     = uint32(100)
	vppMPLSCompetingLabel    = uint32(200)
	vppMPLSControlLabel      = uint32(201)
	vppBatchingAdminUser     = "admin"
	vppBatchingShowFIBCmd    = "show fib vpp | json"
	vppStubFieldIsAdd        = "is_add"
	vppStubFieldPrefix       = "prefix"
	vppStubFieldLabels       = "labels"
	vppStubPollDelay         = 100 * time.Millisecond
	vppBatchingCLIPollDelay  = 200 * time.Millisecond
	vppMPLSSenderEndpoint    = "ldp-binding-sender"
	vppMPLSSenderDriverName  = "vpp/vpp-mpls-label-binding-sender"
	vppMPLSKeepDriverName    = "vpp/vpp-mpls-push-keeps-selected-route"
	vppFIBBatchingDriverName = "vpp/vpp-fib-batching"
)

var vppBatchingPrefixes = []string{
	"10.20.0.0/24",
	"10.21.0.0/24",
	"10.22.0.0/24",
	"10.23.0.0/24",
}

// vppMPLSKeepsEvidence summarizes every ip_route_add_del_v2 log record in the
// VPP stub for the BGP-LU selected prefix and the static positive-control
// prefix.
type vppMPLSKeepsEvidence struct {
	selectedAddExact100 int
	selectedAddLabel200 int
	selectedAddOther    int
	selectedDeletes     int
	controlAddAny       int
	controlAddLabel201  int
}

// vppDecodeLabelList decodes the stub's JSON "labels" field into a typed slice.
func vppDecodeLabelList(raw any) ([]uint32, error) {
	if raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("unexpected labels type %T", raw)
	}
	labels := make([]uint32, 0, len(items))
	for _, item := range items {
		num, isFloat := item.(float64)
		if !isFloat {
			return nil, fmt.Errorf("unexpected label element type %T", item)
		}
		if num < 0 {
			return nil, fmt.Errorf("negative label %v", num)
		}
		labels = append(labels, uint32(num))
	}
	return labels, nil
}

// readVPPMPLSKeepsEvidence scans the VPP stub JSONL log once and tallies all
// ip_route_add_del_v2 records for the BGP-LU and static control prefixes.
func readVPPMPLSKeepsEvidence(logPath string) (vppMPLSKeepsEvidence, error) {
	var ev vppMPLSKeepsEvidence
	var decodeErr error
	_, err := vppLogMatches(logPath, func(entry map[string]any) bool {
		if entry["msg"] != vppMsgIPRouteAddDelV2 {
			return false
		}
		fields, ok := entry["fields"].(map[string]any)
		if !ok {
			return false
		}
		prefix, _ := fields[vppStubFieldPrefix].(string)
		if prefix != vppMPLSSelectedPrefix {
			if prefix != vppMPLSControlPrefix {
				return false
			}
		}
		isAdd, hasAdd := fields[vppStubFieldIsAdd].(bool)
		if !hasAdd {
			return false
		}
		var labels []uint32
		if raw, present := fields[vppStubFieldLabels]; present {
			parsed, parseErr := vppDecodeLabelList(raw)
			if parseErr != nil {
				decodeErr = fmt.Errorf("malformed labels field for %s: %w", prefix, parseErr)
				return true
			}
			labels = parsed
		}
		if prefix == vppMPLSControlPrefix {
			if !isAdd {
				return false
			}
			ev.controlAddAny++
			if slices.Contains(labels, vppMPLSControlLabel) {
				ev.controlAddLabel201++
			}
			return false
		}
		if !isAdd {
			ev.selectedDeletes++
			return false
		}
		if slices.Equal(labels, []uint32{vppMPLSSelectedLabel}) {
			ev.selectedAddExact100++
			return false
		}
		if slices.Contains(labels, vppMPLSCompetingLabel) {
			ev.selectedAddLabel200++
			return false
		}
		ev.selectedAddOther++
		return false
	})
	if err != nil {
		return ev, err
	}
	if decodeErr != nil {
		return ev, decodeErr
	}
	return ev, nil
}

// dumpVPPFailureEvidence writes captured ze output and VPP stub JSONL lines to
// stderr before a fixture returns an error.
func dumpVPPFailureEvidence(ze *fixtureProcess, logPath string) {
	var dump textbuf.Buffer
	if ze != nil {
		dump.Str("--- ze output ---\n").Str(ze.output.String()).Str("--- end ze output ---\n")
	}
	if data, readErr := os.ReadFile(logPath); readErr == nil { //nolint:gosec // the path is the fixture's own scratch file
		dump.Str("--- stub log ---\n").Str(string(data)).Str("--- end stub log ---\n")
	}
	_ = dump.StdErr() //nolint:errcheck // diagnostic evidence for a failure already being returned
}

// vppMPLSPushKeepsSelectedRouteConfig builds the daemon configuration for
// AC-2: BGP-LU peer, connected cover, static positive-control route, real LDP,
// fib-vpp, and an external bus endpoint that emits (mpls-fib, label-binding)
// when triggered.
func vppMPLSPushKeepsSelectedRouteConfig(socket, triggerFile, doneFile string) string {
	var tb textbuf.Buffer
	tb.Str("environment {\n}\n").
		Str("bus {\n").
		Str("\tendpoint bgp-rib {\n\t\tinternal bgp-rib;\n\t}\n").
		Str("\tendpoint ").Str(vppMPLSSenderEndpoint).Str(" {\n").
		Str("\t\texternal {\n").
		Str("\t\t\trun \"le test fixture ").Str(vppMPLSSenderDriverName).Byte(' ').
		Str(triggerFile).Byte(' ').Str(doneFile).Str("\";\n").
		Str("\t\t}\n").
		Str("\t\tencoding json;\n").
		Str("\t}\n").
		Str("}\n").
		Str("bgp {\n").
		Str("\tpeer peer1 {\n").
		Str("\t\tconnection { remote { ip ").Str(addrLoopback).Str("; } local { ip ").Str(addrLoopback).Str("; accept false; } }\n").
		Str("\t\tsession {\n").
		Str("\t\t\tasn { local 1; remote 1; }\n").
		Str("\t\t\trouter-id 1.2.3.4;\n").
		Str("\t\t\tfamily {\n").
		Str("\t\t\t\tipv4/unicast { prefix { maximum 10000; } }\n").
		Str("\t\t\t\tipv4/mpls-label { prefix { maximum 10000; } }\n").
		Str("\t\t\t}\n").
		Str("\t\t\tcapability { graceful-restart disable; }\n").
		Str("\t\t}\n").
		Str("\t\tbehavior { group-updates disable; }\n").
		Str("\t}\n").
		Str("}\n").
		Str("vpp { enabled true; external true; api-socket ").Str(socket).Str("; lcp { enabled false; } }\n").
		Str("connected {}\n").
		Str("interface { backend vpp; dummy vpp-route0 { unit 0 { ipv4 { address [ 10.0.0.2/24 ]; } } } }\n").
		Str("static { table default { route ").Str(vppMPLSControlPrefix).Str(" { next { hop ").Str(addrPeerOne).Str(" { } } } } }\n").
		Str("ldp { lsr-id ").Str(addrPeerOne).Str("; transport-address ").Str(addrPeerOne).Str("; interfaces lo; }\n").
		Str("fib { vpp { } }\n")
	return tb.String()
}

// vppMPLSLabelBindingSenderDriver runs as an external bus endpoint declaring
// mpls-fib:label-binding. Once triggerFile appears, it emits LabelBindingAdd
// records for 10.30.0.0/24 -> 200 (competing with BGP-LU) and
// 10.31.0.0/24 -> 201 (decorating the static control route), writes doneFile,
// and remains connected cleanly until daemon shutdown.
func vppMPLSLabelBindingSenderDriver(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: " + vppMPLSSenderDriverName + " <trigger-file> <done-file>")
	}
	triggerFile, doneFile := args[0], args[1]
	reg := &sdk.Registration{
		Sends: []sdk.MessageSendDecl{
			{Message: mplsfib.Namespace + ":" + mplsfib.EventLabelBinding},
		},
	}
	return busRunPlugin(ctx, vppMPLSSenderEndpoint, reg, nil, func(ctx context.Context, p *sdk.Plugin) error {
		if err := busPollFile(ctx, triggerFile); err != nil {
			return fmt.Errorf("wait for label-binding trigger: %w", err)
		}
		nh := netip.MustParseAddr(addrPeerOne)
		batch := mplsfib.LabelBindingBatch{
			Bindings: []mplsfib.LabelBinding{
				{
					Action:   mplsfib.LabelBindingAdd,
					FEC:      netip.MustParsePrefix(vppMPLSSelectedPrefix),
					PeerID:   addrPeerOne,
					NextHops: []netip.Addr{nh},
					Label:    vppMPLSCompetingLabel,
				},
				{
					Action:   mplsfib.LabelBindingAdd,
					FEC:      netip.MustParsePrefix(vppMPLSControlPrefix),
					PeerID:   addrPeerOne,
					NextHops: []netip.Addr{nh},
					Label:    vppMPLSControlLabel,
				},
			},
		}
		raw, err := json.Marshal(&batch)
		if err != nil {
			return fmt.Errorf("marshal mpls-fib label-binding batch: %w", err)
		}
		delivered, err := p.EmitEvent(ctx, mplsfib.Namespace, mplsfib.EventLabelBinding, "", "", string(raw))
		if err != nil {
			return fmt.Errorf("emit mpls-fib label-binding: %w", err)
		}
		if delivered < 1 {
			return fmt.Errorf("emit mpls-fib label-binding delivered to %d subscribers, want at least 1", delivered)
		}
		return busWriteAtomicFile(doneFile, "done\n")
	})
}

// vppMPLSPushKeepsSelectedRouteDriver proves AC-2 end-to-end against the VPP
// stub on Linux (where VPP socket peer ownership is supported): BGP-LU
// 10.30.0.0/24 [100] stays untouched when
// remote LDP bindings arrive for 10.30.0.0/24 -> 200 and 10.31.0.0/24 -> 201,
// while the static positive-control route 10.31.0.0/24 is decorated with [201].
func vppMPLSPushKeepsSelectedRouteDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("VPP MPLS selected-route fixture requires the BGP port")
	}
	port, err := strconv.Atoi(args[0])
	if err != nil {
		return err
	}
	dir, socket, logPath, err := vppWorkPaths("vpp-mpls-keep-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	triggerFile := filepath.Join(dir, "label-binding.trigger")
	doneFile := filepath.Join(dir, "label-binding.done")

	stub, err := startVPPStub(ctx, socket, logPath, 40)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(stub, 2*time.Second)
	if !waitForFile(ctx, socket, WaitAttempts(20, 50*time.Millisecond, 100), 50*time.Millisecond) {
		return errors.New("stub socket did not appear")
	}

	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("read working directory: %w", err)
	}
	peer, err := startVPPPeer(ctx, port, filepath.Join(cwd, "peer-script"), testpeer.ModeSink)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(peer, 2*time.Second)

	cfg := vppMPLSPushKeepsSelectedRouteConfig(socket, triggerFile, doneFile)
	ze, err := startVPPZe(ctx, cfg, map[string]string{
		envConfigDir:   dir,
		envLogVPP:      logLevelInfo,
		envLogFIBVPP:   logLevelDebug,
		envLogBGP:      logLevelInfo,
		envTestBGPPort: strconv.Itoa(port),
	})
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	// Fence 1: wait until both BGP-LU 10.30.0.0/24 [100] and static 10.31.0.0/24
	// are programmed in the VPP stub.
	var scanErr error
	fence1 := Poll(ctx, WaitAttempts(35, vppStubPollDelay, 150), vppStubPollDelay, func() bool {
		ev, readErr := readVPPMPLSKeepsEvidence(logPath)
		if readErr != nil {
			scanErr = readErr
			return true
		}
		scanErr = nil
		if ev.selectedAddExact100 < 1 {
			return false
		}
		return ev.controlAddAny >= 1
	})
	if scanErr != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return scanErr
	}
	if !fence1 {
		dumpVPPFailureEvidence(ze, logPath)
		return errors.New("stub did not observe initial BGP-LU 10.30.0.0/24 [100] and static 10.31.0.0/24 installs")
	}

	// Trigger the external bus endpoint to emit the LDP label bindings.
	if err := busWriteAtomicFile(triggerFile, "send\n"); err != nil {
		return err
	}
	if !waitForFile(ctx, doneFile, WaitAttempts(20, vppStubPollDelay, 120), vppStubPollDelay) {
		dumpVPPFailureEvidence(ze, logPath)
		return errors.New("ldp-binding-sender did not write completion marker after trigger")
	}

	// Fence 2: wait until the positive-control static route 10.31.0.0/24 is
	// programmed with LDP label 201.
	fence2 := Poll(ctx, WaitAttempts(30, vppStubPollDelay, 150), vppStubPollDelay, func() bool {
		ev, readErr := readVPPMPLSKeepsEvidence(logPath)
		if readErr != nil {
			scanErr = readErr
			return true
		}
		scanErr = nil
		return ev.controlAddLabel201 >= 1
	})
	stopFixtureProcess(ze, 3*time.Second)
	if scanErr != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return scanErr
	}
	if !fence2 {
		dumpVPPFailureEvidence(ze, logPath)
		return errors.New("stub did not observe positive-control static 10.31.0.0/24 programmed with LDP label 201")
	}

	ev, err := readVPPMPLSKeepsEvidence(logPath)
	if err != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return err
	}
	if ev.controlAddLabel201 < 1 {
		dumpVPPFailureEvidence(ze, logPath)
		return errors.New("positive-control 10.31.0.0/24 missing is_add=true with label 201")
	}
	if ev.selectedAddExact100 < 1 {
		dumpVPPFailureEvidence(ze, logPath)
		return errors.New("selected BGP-LU 10.30.0.0/24 missing is_add=true with labels=[100]")
	}
	if ev.selectedAddLabel200 != 0 {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("selected BGP-LU 10.30.0.0/24 was overwritten with LDP label 200 (%d times)", ev.selectedAddLabel200)
	}
	if ev.selectedAddOther != 0 {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("selected BGP-LU 10.30.0.0/24 received %d unexpected add calls with labels != [100]", ev.selectedAddOther)
	}
	if ev.selectedDeletes != 0 {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("selected BGP-LU 10.30.0.0/24 received %d unexpected delete calls", ev.selectedDeletes)
	}

	var ok textbuf.Buffer
	return ok.Str("OK: fib-vpp preserved BGP-LU ").Str(vppMPLSSelectedPrefix).
		Str(" [100] while LDP decorated static ").Str(vppMPLSControlPrefix).
		Str(" [201]\n").StdErr()
}

// vppFIBBatchingConfig builds the daemon configuration for AC-7 with
// fib.vpp.batch-size=2, fib.vpp.batch-interval-ms=20, BGP peer, connected
// cover, and SSH CLI access.
func vppFIBBatchingConfig(socket string, sshPort int) string {
	var tb textbuf.Buffer
	tb.Str("system {\n\tauthentication {\n\t\tuser ").Str(vppBatchingAdminUser).Str(" {\n\t\t\tpassword \"").
		Str(lsTestPasswordHash).Str("\";\n\t\t}\n\t}\n}\n").
		Str("environment {\n\tssh {\n\t\tenabled true;\n\t\tserver main {\n\t\t\tip ").
		Str(addrLoopback).Str(";\n\t\t\tport ").Int(int64(sshPort)).Str(";\n\t\t}\n\t}\n}\n").
		Str("bus {\n\tendpoint bgp-rib {\n\t\tinternal bgp-rib;\n\t}\n}\n").
		Str("bgp {\n\tpeer peer1 {\n\t\tconnection { remote { ip ").Str(addrLoopback).
		Str("; } local { ip ").Str(addrLoopback).Str("; accept false; } }\n").
		Str("\t\tsession { asn { local 1; remote 1; } router-id 1.2.3.4; family { ipv4/unicast { prefix { maximum 10000; } } } capability { graceful-restart disable; } }\n").
		Str("\t\tbehavior { group-updates disable; }\n\t}\n}\n").
		Str("vpp { enabled true; external true; api-socket ").Str(socket).Str("; lcp { enabled false; } }\n").
		Str("connected {}\n").
		Str("interface { backend vpp; dummy vpp-route0 { unit 0 { ipv4 { address [ 10.0.0.2/24 ]; } } } }\n").
		Str("fib {\n\tvpp {\n\t\tbatch-size 2;\n\t\tbatch-interval-ms 20;\n\t}\n}\n")
	return tb.String()
}

// vppStubMissingPrefixes returns the subset of prefixes that do not yet have an
// ip_route_add_del_v2 is_add=true record in logPath.
func vppStubMissingPrefixes(logPath string, prefixes []string) ([]string, error) {
	seen := make(map[string]bool, len(prefixes))
	_, err := vppLogMatches(logPath, func(entry map[string]any) bool {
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
		prefix, _ := fields[vppStubFieldPrefix].(string)
		seen[prefix] = true
		return false
	})
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, prefix := range prefixes {
		if !seen[prefix] {
			missing = append(missing, prefix)
		}
	}
	return missing, nil
}

// vppFindErrorLine scans ze stderr/stdout for any level=ERROR line or any
// fib-vpp failure/refusal line.
func vppFindErrorLine(output string) (string, bool) {
	for line := range strings.SplitSeq(output, "\n") {
		if strings.Contains(line, "level=ERROR") {
			return line, true
		}
		if !strings.Contains(line, "fib-vpp:") {
			continue
		}
		if strings.Contains(line, "failed") {
			return line, true
		}
		if strings.Contains(line, "refused") {
			return line, true
		}
	}
	return "", false
}

// vppFIBBatchingDriver proves AC-7 end-to-end against the VPP stub on Linux
// (where VPP socket peer ownership is supported): validates fib { vpp { batch-size 2; batch-interval-ms 20; } },
// boots ze with 4 BGP routes, confirms all 4 prefixes are programmed into the
// VPP stub and reported by `show fib vpp | json`, and verifies zero error lines.
func vppFIBBatchingDriver(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("VPP fib-batching fixture requires BGP port and SSH port")
	}
	bgpPort, err := strconv.Atoi(args[0])
	if err != nil {
		return err
	}
	sshPort, err := strconv.Atoi(args[1])
	if err != nil {
		return err
	}

	dir, socket, logPath, err := vppWorkPaths("vpp-fib-batch-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	cfg := vppFIBBatchingConfig(socket, sshPort)
	configPath := filepath.Join(dir, "vpp.conf")
	if err := os.WriteFile(configPath, []byte(cfg), 0o600); err != nil {
		return fmt.Errorf("write fib-batching config: %w", err)
	}

	cliEnv := miscEnvironment(map[string]string{
		envConfigDir:         dir,
		vppEnvXDGDataHome:    dir,
		envSSHHost:           addrLoopback,
		envSSHPort:           strconv.Itoa(sshPort),
		envSSHUsername:       vppBatchingAdminUser,
		envSSHPasswordDotted: valueTestPassword,
	})

	valCode, valOut, valErr, runErr := runCaptured(ctx, cliEnv, "", "ze", "config", "validate", configPath)
	if runErr != nil {
		return fmt.Errorf("ze config validate failed: %w (stderr=%s)", runErr, valErr)
	}
	if valCode != 0 {
		return fmt.Errorf("ze config validate exited %d: stdout=%s stderr=%s", valCode, valOut, valErr)
	}

	var initStdin textbuf.Buffer
	initStdin.Str(vppBatchingAdminUser).Byte('\n').
		Str(valueTestPassword).Byte('\n').
		Str(addrLoopback).Byte('\n').
		Int(int64(sshPort)).Byte('\n')
	initCode, initOut, initErr, runErr := runCaptured(ctx, cliEnv, initStdin.String(), "ze", "init")
	if runErr != nil {
		return fmt.Errorf("ze init failed: %w (stderr=%s)", runErr, initErr)
	}
	if initCode != 0 {
		return fmt.Errorf("ze init exited %d: stdout=%s stderr=%s", initCode, initOut, initErr)
	}

	stub, err := startVPPStub(ctx, socket, logPath, 40)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(stub, 2*time.Second)
	if !waitForFile(ctx, socket, WaitAttempts(20, 50*time.Millisecond, 100), 50*time.Millisecond) {
		return errors.New("stub socket did not appear")
	}

	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("read working directory: %w", err)
	}
	peer, err := startVPPPeer(ctx, bgpPort, filepath.Join(cwd, "peer-script"), testpeer.ModeSink)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(peer, 2*time.Second)

	ze, err := startVPPZe(ctx, cfg, map[string]string{
		envConfigDir:         dir,
		vppEnvXDGDataHome:    dir,
		envLogVPP:            logLevelInfo,
		envLogFIBVPP:         logLevelDebug,
		envLogBGP:            logLevelInfo,
		envTestBGPPort:       strconv.Itoa(bgpPort),
		envSSHPasswordDotted: valueTestPassword,
	})
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	// Poll VPP stub JSONL until all 4 BGP prefixes are programmed.
	var missing []string
	var scanErr error
	allInStub := Poll(ctx, WaitAttempts(40, vppStubPollDelay, 150), vppStubPollDelay, func() bool {
		missing, scanErr = vppStubMissingPrefixes(logPath, vppBatchingPrefixes)
		if scanErr != nil {
			return true
		}
		return len(missing) == 0
	})
	if scanErr != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return scanErr
	}
	if !allInStub {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("stub did not observe all 4 batched BGP prefixes; missing=%v", missing)
	}

	// Poll `show fib vpp | json` until all 4 prefixes appear cleanly programmed.
	var lastShow string
	var lastShowErr error
	allInShow := Poll(ctx, WaitAttempts(35, vppBatchingCLIPollDelay, 120), vppBatchingCLIPollDelay, func() bool {
		code, stdout, stderr, cliErr := runCaptured(ctx, cliEnv, "", "ze", "cli", "-c", vppBatchingShowFIBCmd)
		if cliErr != nil {
			lastShowErr = cliErr
			return false
		}
		if code != 0 {
			lastShowErr = fmt.Errorf("show fib vpp exited %d: %s", code, strings.TrimSpace(stderr))
			return false
		}
		lastShow = stdout
		rows, parseErr := wedgedRows(stdout, wedgedRoutesKey)
		if parseErr != nil {
			lastShowErr = parseErr
			return false
		}
		lastShowErr = nil
		return wedgedProgrammed(rows, vppBatchingPrefixes...)
	})
	if !allInShow {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("show fib vpp did not list all 4 programmed prefixes (lastShow=%s): %w", lastShow, lastShowErr)
	}

	stopFixtureProcess(ze, 3*time.Second)

	if errLine, found := vppFindErrorLine(ze.output.String()); found {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("ze logged unexpected error during fib-vpp batching run: %s", errLine)
	}

	var ok textbuf.Buffer
	return ok.Str("OK: fib-vpp batching validated, programmed 4 BGP prefixes into stub, and reported all 4 via show fib vpp\n").StdErr()
}
