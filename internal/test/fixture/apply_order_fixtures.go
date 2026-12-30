// Design: docs/architecture/hub-architecture.md -- management-before-routing boot staging and distance-ordered staggered routing activation.
// Design: docs/architecture/config/apply-ordering.md -- management-before-routing live reload and distance-ordered Phase 5b apply.
// Related: register_apply_order.go -- registers these six fixture drivers.
// Related: login_service_helpers.go -- shared lsManagedDaemon, SSH dial, and SIGHUP helpers.

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	aoUserAdmin  = "admin"
	aoUserOper2  = "operator2"
	aoUserOper3  = "operator3"
	aoConfigFile = "ze-apply-order.conf"

	aoLogSSHListening  = "SSH server listening"
	aoLogStaticLoaded  = "static routes loaded"
	aoLogStaticReload  = "static routes reloaded"
	aoLogBGPStarted    = "bgp peers started"
	aoLogOSPFStarted   = "ospf: engine started"
	aoLogISISStarted   = "isis: engine started"
	aoLogReconfigSSH   = "reconfiguring listeners"
	aoLogRollbackSSH   = "rolling back listener migration"
	aoLogReloadError   = "reload error: "
	aoServiceSSHMarker = "service=ssh"

	aoCmdShowSubsystemList = "show system subsystem list | json"
	aoCmdShowBGPPeer       = "show bgp peer | json"
	aoCmdShowRIBStatic     = "show rib static | json"
	aoCmdShowOSPFInterface = "show ospf interface | json"
	aoCmdShowISISInterface = "show isis interface | json"
	aoCmdShowReloadHistory = "show system reload | history | json"
	aoCmdShowEventConfig   = "show event recent | limit namespace config | json"

	aoEventApplyStatic   = "apply-static"
	aoEventOpApplyStatic = "operation-apply-static"
	aoEventApplyISIS     = "apply-isis"
	aoEventApplyOSPF     = "apply-ospf"
	aoEventApplyBGP      = "apply-bgp"
	aoEventOpApplyBGP    = "operation-apply-bgp"

	// aoMinStaggerGap tolerates minor OS scheduling jitter around the 1s
	// production start-to-start stagger while rejecting unstaggered bursts.
	aoMinStaggerGap = 800 * time.Millisecond
	// aoMinTwoGapReloadMS is the minimum reload duration for 3 staggered
	// routing protocols (2 inter-protocol gaps of ~1s each).
	aoMinTwoGapReloadMS = 1800

	aoTriggerFailName = "fail-phase5b.trigger"
	aoFailPluginName  = "zz-mgmt-before-routing-fail"
	aoFailPluginErr   = "mgmt-before-routing-fail: deliberate Phase 5b routing failure after candidate barrier"
)

type aoLogHit struct {
	lineIdx int
	ts      time.Time
	hasTS   bool
	line    string
}

type aoSubsystemRow struct {
	Name string `json:"name"`
}

type aoSubsystemListEnvelope struct {
	Subsystems []aoSubsystemRow `json:"subsystems"`
}

type aoReloadHistoryEntry struct {
	Generation uint64 `json:"generation"`
	OpID       string `json:"operation-id"`
	Outcome    string `json:"outcome"`
	DurationMS int64  `json:"duration-ms"`
}

type aoReloadHistoryEnvelope struct {
	Entries []aoReloadHistoryEntry `json:"entries"`
	Count   int                    `json:"count"`
}

type aoConfigEventEntry struct {
	Timestamp string `json:"timestamp"`
	Namespace string `json:"namespace"`
	EventType string `json:"event-type"`
	OpID      string `json:"operation-id"`
}

type aoConfigEventEnvelope struct {
	Events []aoConfigEventEntry `json:"events"`
	Count  int                  `json:"count"`
}

func aoDaemonEnv(workDir string) map[string]string {
	return map[string]string{
		envConfigDir:          workDir,
		"ze.log.color":        valueFalse,
		"ze.log.hub.infra":    logLevelInfo,
		"ze.log.hub.listener": logLevelInfo,
		"ze.log.hub.reload":   logLevelInfo,
		"ze.log.static":       logLevelInfo,
		"ze.log.bgp.reactor":  logLevelInfo,
		"ze.log.bgp.plugin":   logLevelInfo,
		"ze.log.ospf":         logLevelInfo,
		"ze.log.isis":         logLevelInfo,
	}
}

func aoFindLogLine(logText string, needles ...string) (aoLogHit, bool) {
	lines := strings.Split(logText, "\n")
	for idx, line := range lines {
		matched := true
		for _, needle := range needles {
			if !strings.Contains(line, needle) {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		ts, hasTS := aoParseLogTimestamp(line)
		return aoLogHit{
			lineIdx: idx,
			ts:      ts,
			hasTS:   hasTS,
			line:    line,
		}, true
	}
	return aoLogHit{}, false
}

func aoParseLogTimestamp(line string) (time.Time, bool) {
	if _, rest, ok := strings.Cut(line, "time="); ok {
		token, _, _ := strings.Cut(rest, " ")
		if ts, err := time.Parse(time.RFC3339Nano, token); err == nil {
			return ts, true
		}
	}
	if len(line) >= len("2006/01/02 15:04:05") {
		if ts, err := time.Parse("2006/01/02 15:04:05", line[:len("2006/01/02 15:04:05")]); err == nil {
			return ts, true
		}
	}
	return time.Time{}, false
}

func aoWaitLogContains(ctx context.Context, daemon *lsManagedDaemon, label string, needles ...string) (aoLogHit, error) {
	var hit aoLogHit
	if !Poll(ctx, WaitAttempts(60, lsPollDelay, 200), lsPollDelay, func() bool {
		var ok bool
		hit, ok = aoFindLogLine(daemon.logText(), needles...)
		return ok
	}) {
		return aoLogHit{}, fmt.Errorf("timed out waiting for log %s (%v):\n%s", label, needles, daemon.logText())
	}
	return hit, nil
}

func aoWaitLogCount(ctx context.Context, daemon *lsManagedDaemon, marker string, wantCount int) error {
	if !Poll(ctx, WaitAttempts(60, lsPollDelay, 200), lsPollDelay, func() bool {
		return strings.Count(daemon.logText(), marker) >= wantCount
	}) {
		return fmt.Errorf("timed out waiting for %d occurrences of %q (got %d):\n%s",
			wantCount, marker, strings.Count(daemon.logText(), marker), daemon.logText())
	}
	return nil
}

func aoSignalReload(daemon *lsManagedDaemon) error {
	if daemon == nil {
		return errors.New("cannot signal SIGHUP to nil daemon")
	}
	if daemon.cmd == nil {
		return errors.New("cannot signal SIGHUP to stopped daemon")
	}
	if daemon.cmd.Process == nil {
		return errors.New("cannot signal SIGHUP to unstarted daemon")
	}
	if err := daemon.cmd.Process.Signal(syscall.SIGHUP); err != nil {
		return fmt.Errorf("send SIGHUP: %w", err)
	}
	return nil
}

// aoWaitSSHLogin waits until user logs in over SSH on sshPort with the fixture
// password and runs `show version`.
func aoWaitSSHLogin(ctx context.Context, sshPort, user string) error {
	var out string
	var lastErr error
	if !Poll(ctx, WaitAttempts(45, lsPollDelay, 120), lsPollDelay, func() bool {
		got, err := lsExecSSHPassword(sshPort, user, lsTestPassword, lsCmdShowVersion)
		if err != nil {
			out, lastErr = got, err
			return false
		}
		return true
	}) {
		return fmt.Errorf("SSH %s as %s on port %s failed: %w (out=%q)", lsCmdShowVersion, user, sshPort, lastErr, out)
	}
	return nil
}

func aoAssertSSHRejected(sshPort, user, password string) error {
	client, err := lsDialSSHPassword(sshPort, user, password)
	if err == nil {
		_ = client.Close()
		return fmt.Errorf("SSH login unexpectedly succeeded for user %q on port %s", user, sshPort)
	}
	return nil
}

func aoAssertOrderedStagger(hits []aoLogHit, labels []string, staggerStartIdx int) error {
	if len(hits) != len(labels) {
		return fmt.Errorf("internal mismatch: %d hits vs %d labels", len(hits), len(labels))
	}
	for i := 1; i < len(hits); i++ {
		prev := hits[i-1]
		curr := hits[i]
		if prev.lineIdx >= curr.lineIdx {
			return fmt.Errorf("expected %s (line %d) strictly before %s (line %d):\n  prev: %s\n  curr: %s",
				labels[i-1], prev.lineIdx, labels[i], curr.lineIdx, prev.line, curr.line)
		}
		if i < staggerStartIdx {
			continue
		}
		if !prev.hasTS {
			return fmt.Errorf("missing parseable timestamp for %s:\n  line: %s", labels[i-1], prev.line)
		}
		if !curr.hasTS {
			return fmt.Errorf("missing parseable timestamp for %s:\n  line: %s", labels[i], curr.line)
		}
		gap := curr.ts.Sub(prev.ts)
		if gap < aoMinStaggerGap {
			return fmt.Errorf("stagger between %s (%s) and %s (%s) was %s, want >= %s",
				labels[i-1], prev.ts.Format(time.RFC3339Nano),
				labels[i], curr.ts.Format(time.RFC3339Nano),
				gap, aoMinStaggerGap)
		}
	}
	return nil
}

func aoWriteSystemAuthBlock(tb *textbuf.Buffer, users []string) {
	tb.Str("system {\n")
	tb.Str("\tdns {\n\t\tresolv-conf-path \"\"\n\t}\n")
	tb.Str("\tauthentication {\n")
	for _, user := range users {
		tb.Str("\t\tuser ").Str(user).Str(" {\n")
		tb.Str("\t\t\tpassword \"").Str(lsTestPasswordHash).Str("\"\n")
		tb.Str("\t\t}\n")
	}
	tb.Str("\t}\n")
	tb.Str("}\n")
}

func aoWriteSSHBlock(tb *textbuf.Buffer, sshPort string) {
	tb.Str("environment {\n")
	tb.Str("\tssh {\n")
	tb.Str("\t\tenabled true\n")
	tb.Str("\t\tserver main {\n")
	tb.Str("\t\t\tip 127.0.0.1;\n")
	tb.Str("\t\t\tport ").Str(sshPort).Str(";\n")
	tb.Str("\t\t}\n")
	tb.Str("\t}\n")
	tb.Str("}\n")
}

func aoWriteFibDummyBlock(tb *textbuf.Buffer) {
	tb.Str("fib {\n\tdummy { }\n}\n")
}

func aoWriteStaticBlock(tb *textbuf.Buffer, prefixes []string) {
	tb.Str("static {\n\ttable default {\n")
	for _, prefix := range prefixes {
		tb.Str("\t\troute ").Str(prefix).Str(" {\n")
		tb.Str("\t\t\tnext { hop 192.0.2.1 { } }\n")
		tb.Str("\t\t}\n")
	}
	tb.Str("\t}\n}\n")
}

func aoWriteBGPBlock(tb *textbuf.Buffer, bgpPort string, localAS, remoteAS int) {
	tb.Str("bgp {\n")
	tb.Str("\trouter-id 10.0.0.1\n")
	tb.Str("\tpeer peer1 {\n")
	tb.Str("\t\tconnection {\n")
	tb.Str("\t\t\tremote {\n")
	tb.Str("\t\t\t\tip 127.0.0.1\n")
	tb.Str("\t\t\t\tport ").Str(bgpPort).Str("\n")
	tb.Str("\t\t\t}\n")
	tb.Str("\t\t\tlocal {\n")
	tb.Str("\t\t\t\tip 127.0.0.1\n")
	tb.Str("\t\t\t\taccept false\n")
	tb.Str("\t\t\t}\n")
	tb.Str("\t\t}\n")
	tb.Str("\t\tsession {\n")
	tb.Str("\t\t\tasn {\n")
	tb.Str("\t\t\t\tlocal ").Str(strconv.Itoa(localAS)).Str("\n")
	tb.Str("\t\t\t\tremote ").Str(strconv.Itoa(remoteAS)).Str("\n")
	tb.Str("\t\t\t}\n")
	tb.Str("\t\t\trouter-id 10.0.0.1\n")
	tb.Str("\t\t\tfamily {\n")
	tb.Str("\t\t\t\tipv4/unicast { prefix { maximum 10000; } }\n")
	tb.Str("\t\t\t}\n")
	tb.Str("\t\t}\n")
	tb.Str("\t}\n")
	tb.Str("}\n")
}

func aoWriteOSPFBlock(tb *textbuf.Buffer, cost int) {
	tb.Str("ospf {\n")
	tb.Str("\trouter-id 10.0.0.1\n")
	tb.Str("\tareas {\n\t\tarea 0.0.0.0 {\n\t\t\tarea-type normal\n\t\t}\n\t}\n")
	tb.Str("\tinterfaces {\n")
	tb.Str("\t\tinterface passive0 {\n")
	tb.Str("\t\t\tarea 0.0.0.0\n")
	tb.Str("\t\t\tpassive true\n")
	tb.Str("\t\t\tcost ").Str(strconv.Itoa(cost)).Str("\n")
	tb.Str("\t\t}\n")
	tb.Str("\t}\n")
	tb.Str("}\n")
}

func aoWriteISISBlock(tb *textbuf.Buffer, metric int) {
	tb.Str("isis {\n")
	tb.Str("\tnet 49.0001.0000.0000.0001.00\n")
	tb.Str("\tlevel l2\n")
	tb.Str("\tinterfaces {\n")
	tb.Str("\t\tinterface passive0 {\n")
	tb.Str("\t\t\tpassive true\n")
	tb.Str("\t\t\tmetric ").Str(strconv.Itoa(metric)).Str("\n")
	tb.Str("\t\t}\n")
	tb.Str("\t}\n")
	tb.Str("}\n")
}

func aoWriteRIBDistanceBlock(tb *textbuf.Buffer, isisDist, ospfDist, ebgpDist int) {
	tb.Str("rib {\n\tdistance {\n")
	tb.Str("\t\tisis ").Str(strconv.Itoa(isisDist)).Str("\n")
	tb.Str("\t\tospf ").Str(strconv.Itoa(ospfDist)).Str("\n")
	tb.Str("\t\tebgp ").Str(strconv.Itoa(ebgpDist)).Str("\n")
	tb.Str("\t}\n}\n")
}

func aoWriteFailPluginBusBlock(tb *textbuf.Buffer, triggerPath, probeSSHPort, probeUser string) {
	tb.Str("bus {\n")
	tb.Str("\tendpoint ").Str(aoFailPluginName).Str(" {\n")
	tb.Str("\t\texternal {\n")
	tb.Str("\t\t\trun \"le test fixture reload/mgmt-before-routing-fail-plugin ").
		Str(triggerPath).Byte(' ').Str(probeSSHPort).Byte(' ').Str(probeUser).Str("\";\n")
	tb.Str("\t\t}\n")
	tb.Str("\t\tencoding json;\n")
	tb.Str("\t}\n")
	tb.Str("}\n")
}

func aoCheckSubsystems(raw string, wantBGP bool) error {
	var env aoSubsystemListEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		return fmt.Errorf("decode subsystem list %q: %w", raw, err)
	}
	found := false
	for _, sub := range env.Subsystems {
		if sub.Name == "bgp" {
			found = true
			break
		}
	}
	if found != wantBGP {
		return fmt.Errorf("subsystem bgp present=%t, want %t (raw=%s)", found, wantBGP, raw)
	}
	return nil
}

func aoCheckOSPFCost(raw string, wantCost uint16) error {
	trimmed := strings.TrimSpace(raw)
	var ifaces []igpRuntimeOSPFInterface
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &ifaces); err != nil {
			return fmt.Errorf("decode OSPF interfaces %q: %w", raw, err)
		}
	} else {
		var env igpRuntimeOSPFInterfacesEnvelope
		if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
			return fmt.Errorf("decode OSPF interfaces %q: %w", raw, err)
		}
		ifaces = env.Interfaces
	}
	for _, iface := range ifaces {
		if iface.Name == "passive0" {
			if iface.Cost != wantCost {
				return fmt.Errorf("OSPF passive0 cost = %d, want %d", iface.Cost, wantCost)
			}
			return nil
		}
	}
	return fmt.Errorf("OSPF interface passive0 not found in %s", raw)
}

func aoCheckISISMetric(raw string, wantMetric uint32) error {
	trimmed := strings.TrimSpace(raw)
	var ifaces []igpRuntimeISISInterface
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &ifaces); err != nil {
			return fmt.Errorf("decode IS-IS interfaces %q: %w", raw, err)
		}
	} else {
		var env igpRuntimeISISInterfacesEnvelope
		if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
			return fmt.Errorf("decode IS-IS interfaces %q: %w", raw, err)
		}
		ifaces = env.Interfaces
	}
	for _, iface := range ifaces {
		if iface.Name == "passive0" {
			if iface.Metric != wantMetric {
				return fmt.Errorf("IS-IS passive0 metric = %d, want %d", iface.Metric, wantMetric)
			}
			return nil
		}
	}
	return fmt.Errorf("IS-IS interface passive0 not found in %s", raw)
}

// runBootManagementBeforeRouting proves Test 1: Stage 2 SSH management is ready
// and answers logins strictly before Stage 3 routing protocols activate in
// ascending rib/distance order (static=10 -> ebgp=20 -> ospf=110 -> isis=115)
// with ~1s start-to-start stagger.
func runBootManagementBeforeRouting(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: reload/boot-management-before-routing <ssh-port> <bgp-port>")
	}
	sshPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	bgpPort, err := lsRequirePort(args[1])
	if err != nil {
		return err
	}
	workDir, err := os.Getwd()
	if err != nil {
		return err
	}
	var cfg textbuf.Buffer
	aoWriteSystemAuthBlock(&cfg, []string{aoUserAdmin})
	aoWriteSSHBlock(&cfg, sshPort)
	aoWriteFibDummyBlock(&cfg)
	aoWriteStaticBlock(&cfg, []string{prefixTestNet2})
	aoWriteBGPBlock(&cfg, bgpPort, 65001, 65002)
	aoWriteOSPFBlock(&cfg, 10)
	aoWriteISISBlock(&cfg, 10)

	cfgPath := filepath.Join(workDir, aoConfigFile)
	if err := lsWriteFile(cfgPath, cfg.String()); err != nil {
		return err
	}
	daemon, err := lsStartDaemon(ctx, workDir, cfgPath, aoDaemonEnv(workDir))
	if err != nil {
		return err
	}
	defer daemon.stop()

	sshHit, err := aoWaitLogContains(ctx, daemon, "SSH listening", aoLogSSHListening, "subsystem=hub.infra")
	if err != nil {
		return err
	}
	if err := aoWaitSSHLogin(ctx, sshPort, aoUserAdmin); err != nil {
		return err
	}
	staticHit, err := aoWaitLogContains(ctx, daemon, "static activation", aoLogStaticLoaded)
	if err != nil {
		return err
	}
	bgpHit, err := aoWaitLogContains(ctx, daemon, "bgp activation", aoLogBGPStarted)
	if err != nil {
		return err
	}
	ospfHit, err := aoWaitLogContains(ctx, daemon, "ospf activation", aoLogOSPFStarted)
	if err != nil {
		return err
	}
	isisHit, err := aoWaitLogContains(ctx, daemon, "isis activation", aoLogISISStarted)
	if err != nil {
		return err
	}
	hits := []aoLogHit{sshHit, staticHit, bgpHit, ospfHit, isisHit}
	// A label for each log line above, in the order this scenario asserts. A failure prints it.
	labels := []string{"ssh", protocolStatic, protocolBGP, protocolOSPF, protocolISIS}
	if err := aoAssertOrderedStagger(hits, labels, 2); err != nil {
		return fmt.Errorf("boot apply order failed: %w\n%s", err, daemon.logText())
	}

	var out textbuf.Buffer
	out.Str("OK: boot management-before-routing ordered ssh -> static -> bgp -> ospf -> isis with stagger\n").StdErr() //nolint:errcheck // assertions above decide fixture result
	return nil
}

// runBootBGPIBGPDistanceOrder proves Test 2: an iBGP-only configuration
// resolves BGP's distance key to rib/distance/ibgp (200), activating BGP after
// ospf (110) and isis (115) instead of at ebgp (20), with ~1s stagger.
func runBootBGPIBGPDistanceOrder(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: reload/boot-bgp-ibgp-distance-order <ssh-port> <bgp-port>")
	}
	sshPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	bgpPort, err := lsRequirePort(args[1])
	if err != nil {
		return err
	}
	workDir, err := os.Getwd()
	if err != nil {
		return err
	}
	var cfg textbuf.Buffer
	aoWriteSystemAuthBlock(&cfg, []string{aoUserAdmin})
	aoWriteSSHBlock(&cfg, sshPort)
	aoWriteFibDummyBlock(&cfg)
	aoWriteBGPBlock(&cfg, bgpPort, 65000, 65000)
	aoWriteOSPFBlock(&cfg, 10)
	aoWriteISISBlock(&cfg, 10)

	cfgPath := filepath.Join(workDir, aoConfigFile)
	if err := lsWriteFile(cfgPath, cfg.String()); err != nil {
		return err
	}
	daemon, err := lsStartDaemon(ctx, workDir, cfgPath, aoDaemonEnv(workDir))
	if err != nil {
		return err
	}
	defer daemon.stop()

	sshHit, err := aoWaitLogContains(ctx, daemon, "SSH listening", aoLogSSHListening, "subsystem=hub.infra")
	if err != nil {
		return err
	}
	if err := aoWaitSSHLogin(ctx, sshPort, aoUserAdmin); err != nil {
		return err
	}
	ospfHit, err := aoWaitLogContains(ctx, daemon, "ospf activation", aoLogOSPFStarted)
	if err != nil {
		return err
	}
	isisHit, err := aoWaitLogContains(ctx, daemon, "isis activation", aoLogISISStarted)
	if err != nil {
		return err
	}
	bgpHit, err := aoWaitLogContains(ctx, daemon, "ibgp activation", aoLogBGPStarted)
	if err != nil {
		return err
	}
	hits := []aoLogHit{sshHit, ospfHit, isisHit, bgpHit}
	// A label for each log line above, in the order this scenario asserts. A failure prints it.
	labels := []string{"ssh", protocolOSPF, protocolISIS, "ibgp"}
	if err := aoAssertOrderedStagger(hits, labels, 2); err != nil {
		return fmt.Errorf("iBGP boot distance order failed: %w\n%s", err, daemon.logText())
	}

	var out textbuf.Buffer
	out.Str("OK: iBGP-only boot ordered ssh -> ospf -> isis -> bgp(ibgp=200) with stagger\n").StdErr() //nolint:errcheck // assertions above decide fixture result
	return nil
}

// runSSHSurvivesBGPLifecycle proves Test 3: a single persistent SSH connection
// established before BGP exists survives adding BGP, modifying the BGP peer,
// and removing BGP completely with zero disconnect.
func runSSHSurvivesBGPLifecycle(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: reload/ssh-survives-bgp-lifecycle <ssh-port> <bgp-port>")
	}
	sshPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	bgpPort, err := lsRequirePort(args[1])
	if err != nil {
		return err
	}
	workDir, err := os.Getwd()
	if err != nil {
		return err
	}
	cfgNoBGP := func() string {
		var tb textbuf.Buffer
		aoWriteSystemAuthBlock(&tb, []string{aoUserAdmin})
		aoWriteSSHBlock(&tb, sshPort)
		return tb.String()
	}
	cfgWithBGP := func(remoteAS int) string {
		var tb textbuf.Buffer
		aoWriteSystemAuthBlock(&tb, []string{aoUserAdmin})
		aoWriteSSHBlock(&tb, sshPort)
		aoWriteBGPBlock(&tb, bgpPort, 65001, remoteAS)
		return tb.String()
	}

	cfgPath := filepath.Join(workDir, aoConfigFile)
	if err := lsWriteFile(cfgPath, cfgNoBGP()); err != nil {
		return err
	}
	daemon, err := lsStartDaemon(ctx, workDir, cfgPath, aoDaemonEnv(workDir))
	if err != nil {
		return err
	}
	defer daemon.stop()

	if _, err := aoWaitLogContains(ctx, daemon, "SSH listening", aoLogSSHListening, "subsystem=hub.infra"); err != nil {
		return err
	}

	// Dial ONE persistent SSH client and hold it across all three reloads.
	var clientErr error
	var client *ssh.Client
	if !Poll(ctx, WaitAttempts(30, lsPollDelay, 80), lsPollDelay, func() bool {
		c, err := lsDialSSHPassword(sshPort, aoUserAdmin, lsTestPassword)
		if err != nil {
			clientErr = err
			return false
		}
		client = c
		return true
	}) {
		return fmt.Errorf("initial SSH dial failed: %w\n%s", clientErr, daemon.logText())
	}
	defer client.Close() //nolint:errcheck // fixture teardown

	if _, err := lsRunSSHCommand(client, lsCmdShowVersion); err != nil {
		return fmt.Errorf("initial show version on persistent SSH failed: %w", err)
	}
	subBefore, err := lsRunSSHCommand(client, aoCmdShowSubsystemList)
	if err != nil {
		return fmt.Errorf("initial subsystem list on persistent SSH failed: %w", err)
	}
	if err := aoCheckSubsystems(subBefore, false); err != nil {
		return fmt.Errorf("initial boot should not have bgp loaded: %w", err)
	}

	// Transition 1: add bgp block on live reload.
	if err := lsWriteFile(cfgPath, cfgWithBGP(65002)); err != nil {
		return err
	}
	if err := aoSignalReload(daemon); err != nil {
		return err
	}
	if err := aoWaitLogCount(ctx, daemon, lsReloadComplete, 1); err != nil {
		return err
	}
	peerAddOut, err := lsRunSSHCommand(client, aoCmdShowBGPPeer)
	if err != nil {
		return fmt.Errorf("persistent SSH failed after adding BGP: %w", err)
	}
	if !strings.Contains(peerAddOut, "65002") {
		return fmt.Errorf("show bgp peer after adding BGP missing remote ASN 65002:\n%s", peerAddOut)
	}

	// Transition 2: modify bgp peer remote ASN on live reload.
	if err := lsWriteFile(cfgPath, cfgWithBGP(65003)); err != nil {
		return err
	}
	if err := aoSignalReload(daemon); err != nil {
		return err
	}
	if err := aoWaitLogCount(ctx, daemon, lsReloadComplete, 2); err != nil {
		return err
	}
	peerModOut, err := lsRunSSHCommand(client, aoCmdShowBGPPeer)
	if err != nil {
		return fmt.Errorf("persistent SSH failed after modifying BGP: %w", err)
	}
	if !strings.Contains(peerModOut, "65003") {
		return fmt.Errorf("show bgp peer after modifying BGP missing remote ASN 65003:\n%s", peerModOut)
	}
	if strings.Contains(peerModOut, "65002") {
		return fmt.Errorf("show bgp peer after modifying BGP still contains stale remote ASN 65002:\n%s", peerModOut)
	}

	// Transition 3: remove bgp block completely on live reload.
	if err := lsWriteFile(cfgPath, cfgNoBGP()); err != nil {
		return err
	}
	if err := aoSignalReload(daemon); err != nil {
		return err
	}
	if err := aoWaitLogCount(ctx, daemon, lsReloadComplete, 3); err != nil {
		return err
	}
	if _, err := lsRunSSHCommand(client, lsCmdShowVersion); err != nil {
		return fmt.Errorf("persistent SSH failed after removing BGP: %w", err)
	}
	subAfter, err := lsRunSSHCommand(client, aoCmdShowSubsystemList)
	if err != nil {
		return fmt.Errorf("subsystem list on persistent SSH after removing BGP failed: %w", err)
	}
	if err := aoCheckSubsystems(subAfter, false); err != nil {
		return fmt.Errorf("after removing BGP, bgp subsystem still present: %w", err)
	}

	var out textbuf.Buffer
	out.Str("OK: persistent SSH session survived BGP add, modify, and remove with zero disconnect\n").StdErr() //nolint:errcheck // assertions above decide fixture result
	return nil
}

// runLiveCommitCustomDistanceOrder proves Test 4: a live reload overriding
// rib/distance (isis=15, ospf=30, ebgp=50) alongside protocol config changes
// applies changed routing protocols in exact ascending candidate distance order
// (isis -> ospf -> bgp) with ~1s stagger and skips unchanged static.
func runLiveCommitCustomDistanceOrder(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: reload/live-commit-custom-distance-order <ssh-port> <bgp-port>")
	}
	sshPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	bgpPort, err := lsRequirePort(args[1])
	if err != nil {
		return err
	}
	workDir, err := os.Getwd()
	if err != nil {
		return err
	}
	var bootCfg textbuf.Buffer
	aoWriteSystemAuthBlock(&bootCfg, []string{aoUserAdmin})
	aoWriteSSHBlock(&bootCfg, sshPort)
	aoWriteFibDummyBlock(&bootCfg)
	aoWriteStaticBlock(&bootCfg, []string{prefixTestNet2})
	aoWriteBGPBlock(&bootCfg, bgpPort, 65001, 65002)
	aoWriteOSPFBlock(&bootCfg, 10)
	aoWriteISISBlock(&bootCfg, 10)

	cfgPath := filepath.Join(workDir, aoConfigFile)
	if err := lsWriteFile(cfgPath, bootCfg.String()); err != nil {
		return err
	}
	daemon, err := lsStartDaemon(ctx, workDir, cfgPath, aoDaemonEnv(workDir))
	if err != nil {
		return err
	}
	defer daemon.stop()

	if _, err := aoWaitLogContains(ctx, daemon, "initial isis boot", aoLogISISStarted); err != nil {
		return err
	}
	if err := aoWaitSSHLogin(ctx, sshPort, aoUserAdmin); err != nil {
		return err
	}

	// Candidate config overrides rib/distance (isis=15 < ospf=30 < ebgp=50)
	// and updates isis, ospf, and bgp while leaving static byte-identical.
	var reloadCfg textbuf.Buffer
	aoWriteSystemAuthBlock(&reloadCfg, []string{aoUserAdmin})
	aoWriteSSHBlock(&reloadCfg, sshPort)
	aoWriteFibDummyBlock(&reloadCfg)
	aoWriteRIBDistanceBlock(&reloadCfg, 15, 30, 50)
	aoWriteStaticBlock(&reloadCfg, []string{prefixTestNet2})
	aoWriteBGPBlock(&reloadCfg, bgpPort, 65001, 65003)
	aoWriteOSPFBlock(&reloadCfg, 25)
	aoWriteISISBlock(&reloadCfg, 25)

	if err := lsWriteFile(cfgPath, reloadCfg.String()); err != nil {
		return err
	}
	if err := aoSignalReload(daemon); err != nil {
		return err
	}
	if err := aoWaitLogCount(ctx, daemon, lsReloadComplete, 1); err != nil {
		return err
	}

	histRaw, err := lsExecSSHPassword(sshPort, aoUserAdmin, lsTestPassword, aoCmdShowReloadHistory)
	if err != nil {
		return fmt.Errorf("show reload history: %w", err)
	}
	var hist aoReloadHistoryEnvelope
	if err := json.Unmarshal([]byte(histRaw), &hist); err != nil {
		return fmt.Errorf("decode reload history %q: %w", histRaw, err)
	}
	if len(hist.Entries) == 0 {
		return fmt.Errorf("reload history empty after completed reload: %s", histRaw)
	}
	latest := hist.Entries[0]
	if latest.Outcome != reloadOutcomeApplied {
		return fmt.Errorf("latest reload outcome = %q, want applied (%s)", latest.Outcome, histRaw)
	}
	if latest.DurationMS < aoMinTwoGapReloadMS {
		return fmt.Errorf("reload duration = %dms, want >= %dms for 3 staggered routing protocols (%s)",
			latest.DurationMS, aoMinTwoGapReloadMS, histRaw)
	}

	evRaw, err := lsExecSSHPassword(sshPort, aoUserAdmin, lsTestPassword, aoCmdShowEventConfig)
	if err != nil {
		return fmt.Errorf("show config events: %w", err)
	}
	var evEnv aoConfigEventEnvelope
	if err := json.Unmarshal([]byte(evRaw), &evEnv); err != nil {
		return fmt.Errorf("decode config events %q: %w", evRaw, err)
	}
	// EventRing snapshot is newest-first; walk oldest-first for this reload op.
	idxISIS, idxOSPF, idxBGP := -1, -1, -1
	chronological := 0
	for _, ev := range slices.Backward(evEnv.Events) {
		if latest.OpID != "" && ev.OpID != "" && ev.OpID != latest.OpID {
			continue
		}
		switch ev.EventType {
		case aoEventApplyStatic, aoEventOpApplyStatic:
			return fmt.Errorf("unchanged static was unexpectedly applied during reload (op=%s):\n%s", latest.OpID, evRaw)
		case aoEventApplyISIS:
			if idxISIS < 0 {
				idxISIS = chronological
			}
		case aoEventApplyOSPF:
			if idxOSPF < 0 {
				idxOSPF = chronological
			}
		case aoEventApplyBGP, aoEventOpApplyBGP:
			if idxBGP < 0 {
				idxBGP = chronological
			}
		}
		chronological++
	}
	if idxISIS < 0 {
		return fmt.Errorf("missing expected apply-isis event (op=%s):\n%s", latest.OpID, evRaw)
	}
	if idxOSPF < 0 {
		return fmt.Errorf("missing expected apply-ospf event (op=%s):\n%s", latest.OpID, evRaw)
	}
	if idxBGP < 0 {
		return fmt.Errorf("missing expected apply-bgp event (op=%s):\n%s", latest.OpID, evRaw)
	}
	ordered := idxISIS < idxOSPF && idxOSPF < idxBGP
	if !ordered {
		return fmt.Errorf("live commit apply order wrong: want isis < ospf < bgp, got isis=%d ospf=%d bgp=%d:\n%s",
			idxISIS, idxOSPF, idxBGP, evRaw)
	}

	// Verify live runtime state matches the committed config and static stayed intact.
	ospfRaw, err := lsExecSSHPassword(sshPort, aoUserAdmin, lsTestPassword, aoCmdShowOSPFInterface)
	if err != nil {
		return fmt.Errorf("show ospf interface: %w", err)
	}
	if err := aoCheckOSPFCost(ospfRaw, 25); err != nil {
		return err
	}
	isisRaw, err := lsExecSSHPassword(sshPort, aoUserAdmin, lsTestPassword, aoCmdShowISISInterface)
	if err != nil {
		return fmt.Errorf("show isis interface: %w", err)
	}
	if err := aoCheckISISMetric(isisRaw, 25); err != nil {
		return err
	}
	bgpRaw, err := lsExecSSHPassword(sshPort, aoUserAdmin, lsTestPassword, aoCmdShowBGPPeer)
	if err != nil {
		return fmt.Errorf("show bgp peer: %w", err)
	}
	if !strings.Contains(bgpRaw, "65003") {
		return fmt.Errorf("show bgp peer missing updated remote ASN 65003:\n%s", bgpRaw)
	}
	staticRaw, err := lsExecSSHPassword(sshPort, aoUserAdmin, lsTestPassword, aoCmdShowRIBStatic)
	if err != nil {
		return fmt.Errorf("show rib static: %w", err)
	}
	if !strings.Contains(staticRaw, prefixTestNet2) {
		return fmt.Errorf("show rib static missing unchanged prefix 198.51.100.0/24:\n%s", staticRaw)
	}

	var out textbuf.Buffer
	out.Str("OK: live commit applied custom distance order isis(15) -> ospf(30) -> bgp(50) with stagger and skipped unchanged static\n").StdErr() //nolint:errcheck // assertions above decide fixture result
	return nil
}

// runLiveCommitManagementBeforeRouting proves Test 5:
// (a) A live reload changing SSH/AAA (port migration + adding operator2) and
// routing protocols applies management BEFORE routing and enables operator2.
// (b) A subsequent live reload migrating SSH back to sshPort1 and adding
// operator3 alongside routing changes that fails in Phase 5b after proving
// candidate SSH listener and AAA reached live state rolls back both management
// (restoring sshPort2, rejecting operator3, preserving admin/operator2) and
// routing runtimes.
func runLiveCommitManagementBeforeRouting(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: reload/live-commit-management-before-routing <ssh-port-1> <ssh-port-2>")
	}
	sshPort1, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	sshPort2, err := lsRequirePort(args[1])
	if err != nil {
		return err
	}
	workDir, err := os.Getwd()
	if err != nil {
		return err
	}
	triggerPath := filepath.Join(workDir, aoTriggerFailName)

	buildCfg := func(sshPort string, users []string, prefixes []string, ospfCost, isisMetric int) string {
		var tb textbuf.Buffer
		aoWriteSystemAuthBlock(&tb, users)
		aoWriteSSHBlock(&tb, sshPort)
		aoWriteFibDummyBlock(&tb)
		aoWriteFailPluginBusBlock(&tb, triggerPath, sshPort1, aoUserOper3)
		aoWriteStaticBlock(&tb, prefixes)
		aoWriteOSPFBlock(&tb, ospfCost)
		aoWriteISISBlock(&tb, isisMetric)
		return tb.String()
	}

	cfgPath := filepath.Join(workDir, aoConfigFile)
	if err := lsWriteFile(cfgPath, buildCfg(sshPort1, []string{aoUserAdmin}, []string{prefixTestNet2}, 10, 10)); err != nil {
		return err
	}
	daemon, err := lsStartDaemon(ctx, workDir, cfgPath, aoDaemonEnv(workDir))
	if err != nil {
		return err
	}
	defer daemon.stop()

	if _, err := aoWaitLogContains(ctx, daemon, "initial isis boot", aoLogISISStarted); err != nil {
		return err
	}
	if err := aoWaitSSHLogin(ctx, sshPort1, aoUserAdmin); err != nil {
		return err
	}

	// Reload 1 (success): migrate SSH to sshPort2, add operator2, and update routing.
	cfg1 := buildCfg(sshPort2, []string{aoUserAdmin, aoUserOper2}, []string{prefixTestNet2, prefixTestNet3}, 20, 20)
	if err := lsWriteFile(cfgPath, cfg1); err != nil {
		return err
	}
	if err := aoSignalReload(daemon); err != nil {
		return err
	}
	if err := aoWaitLogCount(ctx, daemon, lsReloadComplete, 1); err != nil {
		return err
	}

	reconfigHit, ok := aoFindLogLine(daemon.logText(), aoLogReconfigSSH, aoServiceSSHMarker)
	if !ok {
		return fmt.Errorf("expected SSH listener reconfiguration log (%q + %q):\n%s",
			aoLogReconfigSSH, aoServiceSSHMarker, daemon.logText())
	}
	staticReloadHit, ok := aoFindLogLine(daemon.logText(), aoLogStaticReload)
	if !ok {
		return fmt.Errorf("expected static routes reloaded log (%q):\n%s", aoLogStaticReload, daemon.logText())
	}
	if reconfigHit.lineIdx >= staticReloadHit.lineIdx {
		return fmt.Errorf("management SSH reconfigure (line %d) did not precede static routing reload (line %d):\n%s",
			reconfigHit.lineIdx, staticReloadHit.lineIdx, daemon.logText())
	}
	if err := aoWaitSSHLogin(ctx, sshPort2, aoUserOper2); err != nil {
		return fmt.Errorf("new SSH credential %s failed after reload 1: %w", aoUserOper2, err)
	}
	ospf1, err := lsExecSSHPassword(sshPort2, aoUserOper2, lsTestPassword, aoCmdShowOSPFInterface)
	if err != nil {
		return fmt.Errorf("show ospf interface after reload 1: %w", err)
	}
	if err := aoCheckOSPFCost(ospf1, 20); err != nil {
		return err
	}
	isis1, err := lsExecSSHPassword(sshPort2, aoUserOper2, lsTestPassword, aoCmdShowISISInterface)
	if err != nil {
		return fmt.Errorf("show isis interface after reload 1: %w", err)
	}
	if err := aoCheckISISMetric(isis1, 20); err != nil {
		return err
	}

	// Reload 2 (failure + rollback): arm Phase 5b fault plugin, migrate SSH to
	// sshPort1, add operator3, and update routing. The plugin proves sshPort1
	// and operator3 are live during Phase 5b before deliberately failing so
	// rollback must restore sshPort2, SSH/AAA, and routing.
	if err := lsWriteFile(triggerPath, "fail\n"); err != nil {
		return err
	}
	cfg2 := buildCfg(sshPort1, []string{aoUserAdmin, aoUserOper2, aoUserOper3}, []string{prefixTestNet2, prefixTestNet3, "198.18.0.0/24"}, 30, 30)
	if err := lsWriteFile(cfgPath, cfg2); err != nil {
		return err
	}
	if err := aoSignalReload(daemon); err != nil {
		return err
	}
	if err := aoWaitLogCount(ctx, daemon, aoLogReloadError, 1); err != nil {
		return err
	}
	if !strings.Contains(daemon.logText(), aoFailPluginErr) {
		return fmt.Errorf("reload 2 failed without reaching Phase 5b candidate barrier (%q):\n%s",
			aoFailPluginErr, daemon.logText())
	}
	if _, ok := aoFindLogLine(daemon.logText(), aoLogRollbackSSH, aoServiceSSHMarker); !ok {
		return fmt.Errorf("expected SSH listener rollback log (%q + %q):\n%s",
			aoLogRollbackSSH, aoServiceSSHMarker, daemon.logText())
	}

	// Verify rollback restored SSH listener and AAA: sshPort1 closed, sshPort2
	// rejects operator3 while admin and operator2 still authenticate.
	if err := aoAssertSSHRejected(sshPort1, aoUserAdmin, lsTestPassword); err != nil {
		return fmt.Errorf("rollback did not close candidate SSH port %s: %w", sshPort1, err)
	}
	if err := aoAssertSSHRejected(sshPort2, aoUserOper3, lsTestPassword); err != nil {
		return fmt.Errorf("rollback did not revoke candidate user %s: %w", aoUserOper3, err)
	}
	if _, err := lsExecSSHPassword(sshPort2, aoUserAdmin, lsTestPassword, lsCmdShowVersion); err != nil {
		return fmt.Errorf("admin SSH failed after rollback: %w", err)
	}
	if _, err := lsExecSSHPassword(sshPort2, aoUserOper2, lsTestPassword, lsCmdShowVersion); err != nil {
		return fmt.Errorf("operator2 SSH failed after rollback: %w", err)
	}
	// Verify routing runtimes were also restored to reload 1 values.
	ospf2, err := lsExecSSHPassword(sshPort2, aoUserAdmin, lsTestPassword, aoCmdShowOSPFInterface)
	if err != nil {
		return fmt.Errorf("show ospf interface after rollback: %w", err)
	}
	if err := aoCheckOSPFCost(ospf2, 20); err != nil {
		return fmt.Errorf("OSPF not restored after rollback: %w", err)
	}
	isis2, err := lsExecSSHPassword(sshPort2, aoUserAdmin, lsTestPassword, aoCmdShowISISInterface)
	if err != nil {
		return fmt.Errorf("show isis interface after rollback: %w", err)
	}
	if err := aoCheckISISMetric(isis2, 20); err != nil {
		return fmt.Errorf("IS-IS not restored after rollback: %w", err)
	}
	static2, err := lsExecSSHPassword(sshPort2, aoUserAdmin, lsTestPassword, aoCmdShowRIBStatic)
	if err != nil {
		return fmt.Errorf("show rib static after rollback: %w", err)
	}
	if strings.Contains(static2, "198.18.0.0/24") {
		return fmt.Errorf("static route 198.18.0.0/24 was not rolled back:\n%s", static2)
	}
	// The absence above proves a rollback only from a real listing: the route
	// both configurations hold is still answered in the same reply.
	if !strings.Contains(static2, prefixTestNet2) {
		return fmt.Errorf("show rib static after rollback missing kept prefix 198.51.100.0/24:\n%s", static2)
	}

	var out textbuf.Buffer
	out.Str("OK: live commit applied management before routing and rolled back SSH/AAA and routing on Phase 5b failure\n").StdErr() //nolint:errcheck // assertions above decide fixture result
	return nil
}

// runMgmtBeforeRoutingFailPlugin is an external Phase 5b routing participant
// (distance key "ibgp" = 200, running strictly after static/ospf/isis and after
// the Zone 2 -> Zone 3 management hook). When its trigger file exists, it first
// verifies that the candidate SSH credential already authenticates (proving
// management applied before Phase 5b), then returns a deliberate error to drive
// full management + routing rollback.
func runMgmtBeforeRoutingFailPlugin(ctx context.Context, args []string) error {
	reg := &sdk.Registration{
		WantsConfig:        []string{busTagSourceStatic},
		RoutingDistanceKey: distanceKeyIBGP,
	}
	// Answer declaration queries before checking arguments or connecting.
	if declared, err := answerQuery(reg); declared {
		return err
	}
	if len(args) != 3 {
		return errors.New("usage: reload/mgmt-before-routing-fail-plugin <trigger-file> <ssh-port> <candidate-user>")
	}
	triggerPath := args[0]
	sshPort := args[1]
	candidateUser := args[2]

	plugin, err := newObserver(aoFailPluginName)
	if err != nil {
		return fmt.Errorf("connect %s: %w", aoFailPluginName, err)
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown

	plugin.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		if _, statErr := os.Stat(triggerPath); statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("stat trigger file %s: %w", triggerPath, statErr)
		}
		if _, sshErr := lsExecSSHPassword(sshPort, candidateUser, lsTestPassword, lsCmdShowVersion); sshErr != nil {
			var msg textbuf.Buffer
			msg.Str("candidate user ").Str(candidateUser).Str(" did not authenticate during Phase 5b before routing failure: ").Str(sshErr.Error())
			return errors.New(msg.String())
		}
		return errors.New(aoFailPluginErr)
	})
	plugin.OnConfigRollback(func(_ string) error {
		return nil
	})
	return plugin.Run(ctx, reg)
}
