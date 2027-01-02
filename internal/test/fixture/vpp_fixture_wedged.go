// Design: docs/functional-tests.md -- a VPP that accepts a request and never answers it
// Related: misc_fixture_vpp.go -- the VPP stub, the ze process and the stub paths
// Related: register_vpp_mpls_forwarding_show.go -- the SSH login the CLI calls use
// Related: vpp_fixture_wedged_drivers.go -- the three drivers over this rig

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	// wedgedReplyLimit is the wait for one answer of VPP, the shortest that Ze
	// accepts.
	wedgedReplyLimit = "1s"
	wedgedPollDelay  = 100 * time.Millisecond
	// wedgedStubSeconds outlives every budget: the driver stops the stub.
	wedgedStubSeconds = 900
)

// wedgedVPP is one ze daemon on a VPP stub that leaves one message unanswered
// while its silence file exists. Every other request, the health ping of GoVPP
// included, is answered, so the connection stays up.
type wedgedVPP struct {
	dir         string
	stubLog     string
	silenceFile string
	// message is the request the stub can leave unanswered.
	message string
	socket  string
	login   string
	// metricsPort is where ze serves its Prometheus page.
	metricsPort string
	ze          *fixtureProcess
	// vppSettings is the part of the vpp block that only this rig has.
	vppSettings string
	// reloadFrom is where the output of the last reload starts.
	reloadFrom int
}

// wedgedSetup is what a test wants of a wedgedVPP.
type wedgedSetup struct {
	// message is the request that the stub can leave unanswered, and body the config
	// around it.
	message, body string
	// replyLimit is the wait of ze for one answer.
	replyLimit string
	// recovery is the recovery block of vpp, or "" for the defaults.
	recovery string
	// ports are the ports of VPP that ze did not make.
	ports []string
	// withStats gives VPP a stats segment with the counters of a port named eth0.
	withStats bool
}

// startWedgedVPP is startWedgedVPPWith for a VPP without ports and counters.
func startWedgedVPP(ctx context.Context, args []string, message, body string) (rig *wedgedVPP, stop func(), err error) {
	return startWedgedVPPWith(ctx, args, &wedgedSetup{message: message, body: body, replyLimit: wedgedReplyLimit})
}

// startWedgedVPPWith starts the stub and ze on setup, and returns once ze is ready
// to take a reload and connected to the stub. The stub answers everything until silence. The caller MUST
// call stop, which is non-nil when err is nil.
func startWedgedVPPWith(ctx context.Context, args []string, setup *wedgedSetup) (rig *wedgedVPP, stop func(), err error) {
	if len(args) != 1 {
		return nil, nil, errors.New("this fixture requires the port of the metrics page")
	}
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
	dir, socket, log, err := vppWorkPaths("vpp-wedged-")
	if err != nil {
		return nil, nil, err
	}
	cleanups = append(cleanups, func() { os.RemoveAll(dir) }) //nolint:errcheck // fixture cleanup
	login, err := vppForwardingShowLogin(ctx)
	if err != nil {
		return nil, nil, err
	}
	rig = &wedgedVPP{
		dir: dir, stubLog: log, silenceFile: filepath.Join(dir, "silent"), message: setup.message,
		socket: socket, login: login, metricsPort: args[0], vppSettings: setup.recovery,
	}
	stubArgs := []string{"--inject", setup.message + ":no-reply:while=" + rig.silenceFile}
	statsSocket := ""
	if setup.withStats {
		statsSocket = filepath.Join(dir, "stats.sock")
		stubArgs = append(stubArgs, "--stats-traffic-file", rig.trafficFile())
		rig.vppSettings += " stats { socket-path " + statsSocket + "; poll-interval 1; }"
	}
	// VPP has its ports before ze asks for them.
	portsFile := filepath.Join(dir, "ports")
	if err := os.WriteFile(portsFile, nil, 0o600); err != nil {
		return nil, nil, err
	}
	for _, port := range setup.ports {
		stubArgs = append(stubArgs, "--late-iface", port+":when="+portsFile)
	}
	bundle, err := installVPPStubBundle(dir, socket, statsSocket, log, wedgedStubSeconds, false, stubArgs...)
	if err != nil {
		return nil, nil, err
	}
	cleanups = append(cleanups, func() { bundle.stopRunningStub(false) })
	if err := rig.store(ctx, setup.body); err != nil {
		return nil, nil, err
	}
	ready := filepath.Join(dir, "ready")
	ze, err := startVPPZe(ctx, rig.config(setup.body), vppBundleZeEnv(bundle, map[string]string{
		envConfigDir: dir, envSSHEphemeral: rig.addressFile(), envReadyFile: ready,
		"ze.vpp.reply-timeout": setup.replyLimit, "ze.fib.vpp.reply-timeout": setup.replyLimit,
		envLogVPP: logLevelInfo, envLogFIBVPP: logLevelInfo, envLogInterface: logLevelInfo, envLogBGP: logLevelWarn,
	}))
	if err != nil {
		return nil, nil, err
	}
	cleanups = append(cleanups, func() { stopFixtureProcess(ze, 10*time.Second) })
	rig.ze = ze
	for _, file := range []string{ready, rig.addressFile()} {
		if !waitForFile(ctx, file, WaitAttempts(35, wedgedPollDelay, 400), wedgedPollDelay) {
			return nil, nil, fmt.Errorf("ze did not start: it never wrote %s", file)
		}
	}
	if !Poll(ctx, WaitAttempts(15, wedgedPollDelay, 200), wedgedPollDelay, func() bool {
		return strings.Contains(ze.output.String(), "GoVPP connected")
	}) {
		return nil, nil, errors.New("ze did not connect to the stub")
	}
	return rig, stopAll, nil
}

func (rig *wedgedVPP) addressFile() string { return filepath.Join(rig.dir, "ssh.addr") }

// trafficFile holds what the stub counts for eth0 on top of its first octets.
func (rig *wedgedVPP) trafficFile() string { return filepath.Join(rig.dir, "traffic") }

// config answers the whole config around body.
func (rig *wedgedVPP) config(body string) string {
	return "environment {\n}\n" +
		"bgp { router-id 10.0.0.1; session { asn { local 65533; } } }\n" +
		"telemetry { prometheus { enabled true; server main { ip 127.0.0.1; port " + rig.metricsPort + "; } } }\n" +
		"vpp { enabled true; api-socket " + rig.socket + "; lcp { enabled false; } " + rig.vppSettings + " }\n" +
		body + rig.login
}

// store puts the config around body in the store of ze, as on a router. Without a
// stored config `show doctor` runs no check that comes after the config, and the
// check for skipped static routes is one.
func (rig *wedgedVPP) store(ctx context.Context, body string) error {
	path := filepath.Join(rig.dir, "ze.conf")
	if err := os.WriteFile(path, []byte(rig.config(body)), 0o600); err != nil {
		return err
	}
	env := miscEnvironment(map[string]string{envConfigDir: rig.dir})
	// ze init asks for a user, a password, an address and a port. The port is
	// not used: the daemon listens on a free one.
	for _, step := range []struct {
		stdin string
		argv  []string
	}{
		{vppForwardingShowUser + "\n" + valueSecret + "\n127.0.0.1\n2222\n\n", []string{"ze", argInit}},
		{"", []string{"ze", argConfig, "import", "--yes", path}},
	} {
		code, stdout, stderr, err := runCaptured(ctx, env, step.stdin, step.argv...)
		if err != nil {
			return fmt.Errorf("%s: %w", strings.Join(step.argv, " "), err)
		}
		if code != 0 {
			return fmt.Errorf("%s: exit %d: %s%s", strings.Join(step.argv, " "), code, stdout, stderr)
		}
	}
	return nil
}

// silence makes the stub leave the message of the rig unanswered.
func (rig *wedgedVPP) silence() error { return os.WriteFile(rig.silenceFile, nil, 0o600) }

// answerAgain makes the stub answer everything again.
func (rig *wedgedVPP) answerAgain() error { return os.Remove(rig.silenceFile) }

// reload commits body through a SIGHUP and waits until ze says how that ended.
// It answers what ze printed since, and whether the reload completed.
func (rig *wedgedVPP) reload(ctx context.Context, body string) (output string, completed bool, err error) {
	if err := os.WriteFile(filepath.Join(rig.dir, "vpp.conf"), []byte(rig.config(body)), 0o600); err != nil {
		return "", false, err
	}
	rig.reloadFrom = len(rig.ze.output.String())
	if err := rig.ze.command.Process.Signal(syscall.SIGHUP); err != nil {
		return "", false, fmt.Errorf("reload ze: %w", err)
	}
	ended := Poll(ctx, WaitAttempts(25, wedgedPollDelay, 300), wedgedPollDelay, func() bool {
		output = rig.ze.output.String()[rig.reloadFrom:]
		completed = strings.Contains(output, plugin16ReloadCompleted)
		return completed || strings.Contains(output, plugin16ReloadFailed)
	})
	if !ended {
		return output, false, errors.New("the reload never ended: ze is stuck on the answer VPP does not give")
	}
	return output, completed, nil
}

// awaitRefusal polls the refusal of the last reload, which spans lines, until it
// holds every one of wants, and answers it.
func (rig *wedgedVPP) awaitRefusal(ctx context.Context, wants ...string) (string, error) {
	refusal := ""
	if !Poll(ctx, WaitAttempts(5, wedgedPollDelay, 50), wedgedPollDelay, func() bool {
		_, refusal, _ = strings.Cut(rig.ze.output.String()[rig.reloadFrom:], plugin16ReloadFailed)
		return !slices.ContainsFunc(wants, func(want string) bool { return !strings.Contains(refusal, want) })
	}) {
		return "", fmt.Errorf("the refusal does not say all of %q: %s", wants, refusal)
	}
	return refusal, nil
}

// awaitUndone polls the stub log until it holds the undo of the second loopback.
func (rig *wedgedVPP) awaitUndone(ctx context.Context) error {
	var entries []plugin16VPPEntry
	var err error
	created := ""
	if Poll(ctx, WaitAttempts(10, wedgedPollDelay, 100), wedgedPollDelay, func() bool {
		if entries, err = plugin16ReadVPPLog(rig.stubLog); err != nil {
			return false
		}
		var undone bool
		created, undone = wedgedUndone(entries)
		return undone
	}) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("the commit was not undone: the loopback %q it made was not deleted: %v", created, entries)
}

// reloaded is reload for a commit that must be accepted.
func (rig *wedgedVPP) reloaded(ctx context.Context, body string) error {
	output, completed, err := rig.reload(ctx, body)
	if err != nil {
		return err
	}
	if !completed {
		return fmt.Errorf("the reload was refused: %s", output)
	}
	return nil
}

// ask runs one command on the daemon. An exit code outside codes, or outside 0
// when there are none, is an error.
func (rig *wedgedVPP) ask(ctx context.Context, line string, codes ...int) (string, error) {
	address, err := os.ReadFile(rig.addressFile())
	if err != nil {
		return "", err
	}
	host, port, err := net.SplitHostPort(strings.TrimSpace(string(address)))
	if err != nil {
		return "", fmt.Errorf("SSH address %q: %w", address, err)
	}
	code, stdout, stderr, err := runCaptured(ctx, miscEnvironment(map[string]string{
		envSSHHost: host, envSSHPort: port, envSSHUsername: vppForwardingShowUser,
		envSSHPassword: valueSecret, envConfigDir: rig.dir,
	}), "", "ze", "cli", "-c", line)
	if err != nil {
		return "", fmt.Errorf("%s: %w", line, err)
	}
	if code != 0 && !slices.Contains(codes, code) {
		return "", fmt.Errorf("%s exited %d: %s%s", line, code, stdout, stderr)
	}
	return stdout, nil
}

// rows asks line and answers the rows it holds under key.
func (rig *wedgedVPP) rows(ctx context.Context, line, key string, codes ...int) ([]map[string]any, error) {
	answer, err := rig.ask(ctx, line+" | json", codes...)
	if err != nil {
		return nil, err
	}
	rows, err := wedgedRows(answer, key)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", line, err)
	}
	return rows, nil
}

// findings answers the rows of `show doctor`, which exits 1 while one of them
// says that the box is not ready.
func (rig *wedgedVPP) findings(ctx context.Context) ([]map[string]any, error) {
	return rig.rows(ctx, "show doctor", "diagnostics", 1)
}

// awaitRows polls line until holds accepts its rows. what names the state.
func (rig *wedgedVPP) awaitRows(ctx context.Context, line, key, what string, holds func([]map[string]any) bool) ([]map[string]any, error) {
	var rows []map[string]any
	var err error
	if Poll(ctx, WaitAttempts(20, wedgedPollDelay, 200), wedgedPollDelay, func() bool {
		rows, err = rig.rows(ctx, line, key)
		return err == nil && holds(rows)
	}) {
		return rows, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	return nil, fmt.Errorf("%s: %s last answered %v", what, line, rows)
}

// counter reads one counter of the metrics page.
func (rig *wedgedVPP) counter(ctx context.Context, name string) (int, error) {
	page, err := busFetchMetrics(ctx, rig.metricsPort)
	if err != nil {
		return 0, err
	}
	value, found := metricValue09(page, name)
	if !found {
		return 0, fmt.Errorf("the metrics page has no %s", name)
	}
	return int(value), nil
}

// nothingCounted checks that the counter name exists and holds nothing yet.
func (rig *wedgedVPP) nothingCounted(ctx context.Context, name string) error {
	count, err := rig.counter(ctx, name)
	if err != nil {
		return err
	}
	if count != 0 {
		return fmt.Errorf("%s is %d before VPP is silent, want 0", name, count)
	}
	return nil
}

// sentAnswered reports, as an error, that VPP never answered an add of prefix.
func (rig *wedgedVPP) sentAnswered(prefix string) error {
	entries, err := plugin16ReadVPPLog(rig.stubLog)
	if err != nil {
		return err
	}
	// The stub decodes only a request it answers, so a withheld one has no prefix.
	if !slices.ContainsFunc(entries, func(entry plugin16VPPEntry) bool {
		return entry.Message == rig.message && entry.Fields[columnPrefix] == prefix && entry.Fields["is_add"] == true
	}) {
		return fmt.Errorf("VPP never answered an add of %s", prefix)
	}
	return nil
}

// withheld counts the requests the stub left unanswered.
func (rig *wedgedVPP) withheld() (int, error) {
	entries, err := plugin16ReadVPPLog(rig.stubLog)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, entry := range entries {
		if entry.Message == rig.message && entry.Fields["withheld"] == true {
			count++
		}
	}
	return count, nil
}

// awaitCounted polls until the counter name holds one for each request the stub
// left unanswered, at least one of them, and answers that number.
func (rig *wedgedVPP) awaitCounted(ctx context.Context, name string) (int, error) {
	counted, withheld := 0, 0
	var err error
	if Poll(ctx, WaitAttempts(20, wedgedPollDelay, 200), wedgedPollDelay, func() bool {
		if withheld, err = rig.withheld(); err != nil {
			return false
		}
		if counted, err = rig.counter(ctx, name); err != nil {
			return false
		}
		return withheld > 0 && counted == withheld
	}) {
		return counted, nil
	}
	if err != nil {
		return 0, err
	}
	return 0, fmt.Errorf("%s is %d, and the stub left %d requests unanswered", name, counted, withheld)
}

// answersWhileSilent runs a command that has nothing to do with VPP, while the
// stub is still silent.
func (rig *wedgedVPP) answersWhileSilent(ctx context.Context) error {
	if _, err := os.Stat(rig.silenceFile); err != nil {
		return fmt.Errorf("the stub is not silent any more: %w", err)
	}
	answer, err := rig.ask(ctx, cmdShowVersion)
	if err != nil {
		return fmt.Errorf("ze does not answer while VPP is silent: %w", err)
	}
	if strings.TrimSpace(answer) == "" {
		return errors.New("ze answered nothing while VPP is silent")
	}
	return nil
}

// recovered checks what the end of a test must still hold: the counter name did
// not move from counted since VPP answers again, and ze had one connection to
// VPP all along, so the fault was a missing answer and never a lost connection.
func (rig *wedgedVPP) recovered(ctx context.Context, name string, counted int) error {
	now, err := rig.awaitCounted(ctx, name)
	if err != nil {
		return err
	}
	if now != counted {
		return fmt.Errorf("%s went from %d to %d after VPP answered again", name, counted, now)
	}
	return rig.oneConnection()
}

// oneConnection checks that ze connected to VPP once since the start.
func (rig *wedgedVPP) oneConnection() error {
	entries, err := plugin16ReadVPPLog(rig.stubLog)
	if err != nil {
		return err
	}
	connections := 0
	for _, entry := range entries {
		if entry.Message == vppMsgConnect {
			connections++
		}
	}
	if connections != 1 {
		return fmt.Errorf("ze connected to VPP %d times, want 1", connections)
	}
	return nil
}

// wedgedRows decodes the rows of a `| json` answer: a bare array, or an object
// that holds them under key.
func wedgedRows(answer, key string) ([]map[string]any, error) {
	var rows []map[string]any
	if err := json.Unmarshal([]byte(answer), &rows); err == nil {
		return rows, nil
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal([]byte(answer), &object); err != nil {
		return nil, fmt.Errorf("the answer is no JSON rows: %w: %s", err, answer)
	}
	held, found := object[key]
	if !found {
		return nil, fmt.Errorf("the answer holds no %s: %s", key, answer)
	}
	if err := json.Unmarshal(held, &rows); err != nil {
		return nil, fmt.Errorf("%s holds no rows: %w: %s", key, err, answer)
	}
	return rows, nil
}

// wedgedRow answers the row whose field is value, or nil.
func wedgedRow(rows []map[string]any, field, value string) map[string]any {
	for _, row := range rows {
		if row[field] == value {
			return row
		}
	}
	return nil
}

// wedgedSkipReason answers why the route of row is not in VPP, or "". A row of
// show rib holds it in its attributes, a row of show fib in itself.
func wedgedSkipReason(row map[string]any) string {
	if attributes, nested := row[fieldAttributes].(map[string]any); nested {
		row = attributes
	}
	reason, _ := row["skip-reason"].(string)
	return reason
}

// wedgedFinding answers the first row with code whose message names every one of
// subjects and that says how to fix it, or nil.
func wedgedFinding(rows []map[string]any, code string, needsFix bool, subjects ...string) map[string]any {
	for _, row := range rows {
		if row["code"] != code {
			continue
		}
		message, _ := row[fieldMessage].(string)
		if slices.ContainsFunc(subjects, func(subject string) bool { return !strings.Contains(message, subject) }) {
			continue
		}
		if fix, _ := row["fix"].(string); needsFix && fix == "" {
			continue
		}
		return row
	}
	return nil
}

// wedgedUndone reports whether entries hold the create of a second loopback and,
// after it, the delete of that same one. It answers the interface index VPP gave.
func wedgedUndone(entries []plugin16VPPEntry) (index string, undone bool) {
	created := ""
	loopbacks := 0
	for _, entry := range entries {
		number, isNumber := entry.Fields["sw_if_index"].(float64)
		if !isNumber {
			continue
		}
		name := strconv.Itoa(int(number))
		switch entry.Message {
		case vppMsgCreateLoopback:
			loopbacks++
			if loopbacks == 2 {
				created = name
			}
		case "delete_loopback":
			if created != "" && name == created {
				return created, true
			}
		}
	}
	return created, false
}
