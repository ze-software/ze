// Design: docs/architecture/cli/output-and-pipes.md -- standalone CLI and RPKI pipe-summary functional fixtures

package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// plugin15PollDelay is the cadence of every readiness poll in this fixture. The
// COUNT of attempts comes from WaitAttempts, so the wait ends inside the budget
// the .ci declared rather than after a number written here.
const plugin15PollDelay = 100 * time.Millisecond

func plugin15FreePort() (int, error) {
	// The listener closes on return, so there is nothing to cancel.
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close() //nolint:errcheck // fixture teardown, so a close failure changes no assertion
	address, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("a tcp listener answered %T, want *net.TCPAddr", listener.Addr())
	}
	return address.Port, nil
}

func plugin15RunCommand(ctx context.Context, env []string, stdin string, args ...string) (int, string, string, error) {
	command := exec.CommandContext(ctx, "ze", args...) //nolint:gosec // the fixture chooses the program and its arguments
	command.Env = env
	command.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	if err == nil {
		return 0, stdout.String(), stderr.String(), nil
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exit.ExitCode(), stdout.String(), stderr.String(), nil
	}
	return -1, stdout.String(), stderr.String(), err
}

func plugin15Environment(updates map[string]string) []string {
	return childEnvironment(os.Environ(), updates)
}

func plugin15RPKIPipeSummary(ctx context.Context, _ []string) error {
	for _, path := range []string{"ssh.addr", fieldReady} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove stale %s: %w", path, err)
		}
	}
	cachePort, err := plugin15FreePort()
	if err != nil {
		return err
	}
	bgpPort, err := plugin15FreePort()
	if err != nil {
		return err
	}
	code, passwordHash, passwordErr, err := plugin15RunCommand(ctx, os.Environ(), "secret\n", "passwd")
	if err != nil {
		return fmt.Errorf("ze passwd did not run: %w\n%s", err, passwordErr)
	}
	if code != 0 {
		return fmt.Errorf("ze passwd exited %d, want 0\n%s", code, passwordErr)
	}
	var configBuf textbuf.Buffer
	configBuf.Str("bus {\n    endpoint rpki {\n        internal bgp-rpki\n    }\n    endpoint adj-rib-in {\n        internal bgp-adj-rib-in\n    }\n}\n\nbgp {\n    router-id 203.0.113.253;\n    session { asn { local 65000; } }\n    rpki {\n        cache-server 127.0.0.1 {\n            trusted-network true\n            port ").
		Int(int64(cachePort)).
		Str("\n            source-address auto\n        }\n    }\n}\n\nsystem {\n    authentication {\n        user ci {\n            password ").
		Quoted(strings.TrimSpace(passwordHash)).
		Str("\n            profile [ admin ]\n        }\n    }\n    authorization {\n        profile admin { run { default-action allow; } edit { default-action allow; } }\n    }\n}\n")
	config := configBuf.String()
	if err := os.WriteFile("rpki-pipe.conf", []byte(config), 0o600); err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	daemonEnv := plugin15Environment(map[string]string{
		envSSHEphemeral: cwd + "/ssh.addr",
		envReadyFile:    cwd + "/ready",
		envConfigDir:    cwd,
		envTestBGPPort:  fmt.Sprint(bgpPort),
	})
	daemon := exec.CommandContext(ctx, "ze", "-f", "rpki-pipe.conf")
	daemon.Env = daemonEnv
	var daemonOut, daemonErr bytes.Buffer
	daemon.Stdout = &daemonOut
	daemon.Stderr = &daemonErr
	if err := daemon.Start(); err != nil {
		return err
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- daemon.Wait() }()
	exited := false
	defer func() {
		if exited {
			return
		}
		_ = daemon.Process.Signal(syscall.SIGTERM)
		select {
		case <-waitCh: //nolint:errcheck // This stops the daemon; only its exit matters.
		case <-time.After(5 * time.Second):
			_ = daemon.Process.Kill()
			<-waitCh //nolint:errcheck // This stops the daemon; only its exit matters.
		}
	}()

	ready := false
	var host, port string
	for range WaitAttempts(50, plugin15PollDelay, 300) {
		select {
		case waitErr := <-waitCh:
			exited = true
			return fmt.Errorf("daemon exited early: %w\nstdout:\n%s\nstderr:\n%s", waitErr, daemonOut.String(), daemonErr.String())
		default:
		}
		addressBytes, sshErr := os.ReadFile("ssh.addr")
		_, readyErr := os.Stat("ready")
		if sshErr == nil && readyErr == nil {
			host, port, err = net.SplitHostPort(strings.TrimSpace(string(addressBytes)))
			if err == nil && host != "" && port != "" {
				ready = true
				break
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(plugin15PollDelay):
		}
	}
	if !ready {
		return fmt.Errorf("daemon did not become ready")
	}
	cliEnv := plugin15Environment(map[string]string{
		envSSHHost:     host,
		envSSHPort:     port,
		envSSHUsername: "ci",
		envSSHPassword: valueSecret,
		envConfigDir:   cwd,
	})
	cli := func(command string) (int, string, string, error) {
		return plugin15RunCommand(ctx, cliEnv, "", "cli", "-c", command)
	}
	answered := false
	for range WaitAttempts(25, plugin15PollDelay, 200) {
		code, out, stderr, runErr := cli("show bgp rpki | json")
		if runErr == nil && code == 0 && strings.Contains(out, "vrp-count") {
			answered = true
			break
		}
		_ = stderr
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(plugin15PollDelay):
		}
	}
	if !answered {
		return fmt.Errorf("`show bgp rpki` never answered")
	}
	cliJSON := func(command string) (map[string]any, error) {
		code, out, stderr, runErr := cli(command)
		if runErr != nil || code != 0 {
			return nil, fmt.Errorf("%s exit=%d: %w %s%s", command, code, runErr, out, stderr)
		}
		value := map[string]any{}
		if err := json.Unmarshal([]byte(out), &value); err != nil {
			return nil, fmt.Errorf("%s: %w", command, err)
		}
		return value, nil
	}
	whole, err := cliJSON("show bgp rpki | json")
	if err != nil {
		return err
	}
	summaryFields := []string{fieldVRPCount, "validation-enabled", "sessions-total", "sessions-established", "sessions-synced", "aspa-enabled", "aspa-records"}
	for _, field := range summaryFields {
		if _, ok := whole[field]; !ok {
			return fmt.Errorf("the bare answer is missing %s: %v", field, whole)
		}
	}
	rows, ok := whole["cache-servers"].([]any)
	if !ok || len(rows) != 1 {
		return fmt.Errorf("the bare answer carries no cache server row: %v", whole)
	}
	row, _ := rows[0].(map[string]any)
	if row["address"] != addrLoopback {
		return fmt.Errorf("the cache server row names another address: %v", row)
	}
	half, err := cliJSON("show bgp rpki | summary | json")
	if err != nil {
		return err
	}
	gotFields := make([]string, 0, len(half))
	for field := range half {
		gotFields = append(gotFields, field)
	}
	sortStrings := func(values []string) []string {
		copyValues := append([]string(nil), values...)
		slicesSort(copyValues)
		return copyValues
	}
	if !reflect.DeepEqual(sortStrings(gotFields), sortStrings(summaryFields)) {
		return fmt.Errorf("`| summary` answered another field set: %v", half)
	}
	if _, ok := half["cache-servers"]; ok {
		return fmt.Errorf("a cache server row survived `| summary`: %v", half)
	}
	// `summary` and `status` typed alone are view words of `show bgp rpki`:
	// each line runs as its pipe form and answers what the pipe form answers
	// (spec-cli-command-rationalization-families AC-9, Choice B).
	// No cache listens on the fixture's cache port, so each cache server row's
	// `state` cycles between idle and connect (rtr_session.go) and two calls
	// may differ there: `| status` is compared on every other field, and the
	// state must be present in both. `| summary` carries no such field.
	for _, view := range []struct {
		command    string
		pipeForm   string
		cycleState bool
	}{
		{"show bgp rpki summary | json", "show bgp rpki | summary | json", false},
		{"show bgp rpki status | json", "show bgp rpki | status | json", true},
	} {
		viewAnswer, viewErr := cliJSON(view.command)
		if viewErr != nil {
			return fmt.Errorf("%s failed: %w", view.command, viewErr)
		}
		pipeAnswer, pipeErr := cliJSON(view.pipeForm)
		if pipeErr != nil {
			return fmt.Errorf("%s failed: %w", view.pipeForm, pipeErr)
		}
		if view.cycleState {
			if viewAnswer, viewErr = rpkiWithoutCacheServerState(viewAnswer); viewErr != nil {
				return fmt.Errorf("%s: %w", view.command, viewErr)
			}
			if pipeAnswer, pipeErr = rpkiWithoutCacheServerState(pipeAnswer); pipeErr != nil {
				return fmt.Errorf("%s: %w", view.pipeForm, pipeErr)
			}
		}
		if !reflect.DeepEqual(viewAnswer, pipeAnswer) {
			return fmt.Errorf("%s answered %v, want what %s answers: %v", view.command, viewAnswer, view.pipeForm, pipeAnswer)
		}
	}
	statusView, err := cliJSON("show bgp rpki | status | json")
	if err != nil {
		return fmt.Errorf("`show bgp rpki | status | json` failed: %w", err)
	}
	if _, ok := statusView["aspa-enabled"]; !ok {
		return fmt.Errorf("`show bgp rpki | status` omitted scalar aspa-enabled: %v", statusView)
	}
	if _, ok := statusView["sessions"]; !ok {
		return fmt.Errorf("`show bgp rpki | status` omitted scalar sessions: %v", statusView)
	}
	if _, ok := statusView["cache-servers"]; !ok {
		return fmt.Errorf("`show bgp rpki | status` omitted cache-servers: %v", statusView)
	}
	if _, leaked := statusView["sessions-total"]; leaked {
		return fmt.Errorf("`show bgp rpki | status` unexpectedly carried summary field sessions-total: %v", statusView)
	}
	// The status view replaces the plugin's answer: a `| summary` typed after
	// it runs as the generic over the status answer, and a `| limit` typed
	// after it is refused with the line that narrows before the view
	// (docs/architecture/api/commands.md, the row on `| limit` as
	// pre-processing).
	const summaryAfterView = "show bgp rpki | status | summary"
	code, out, stderr, runErr := cli(summaryAfterView)
	if runErr != nil {
		return fmt.Errorf("`%s` failed to execute: %w", summaryAfterView, runErr)
	}
	if code != 0 {
		return fmt.Errorf("`%s` must answer the generic summary of the status: exit=%d out=%s stderr=%s", summaryAfterView, code, out, stderr)
	}
	const limitAfterView = "show bgp rpki | status | limit prefix 192.0.2.0/24"
	code, out, stderr, runErr = cli(limitAfterView)
	if runErr != nil {
		return fmt.Errorf("`%s` failed to execute: %w", limitAfterView, runErr)
	}
	if code == 0 {
		return fmt.Errorf("`%s` must be refused: exit=%d out=%s stderr=%s", limitAfterView, code, out, stderr)
	}
	if !strings.Contains(out+stderr, "fix: show bgp rpki | limit prefix 192.0.2.0/24 | status") {
		return fmt.Errorf("`%s` must be refused with the reordered line as its fix: exit=%d out=%s stderr=%s", limitAfterView, code, out, stderr)
	}
	for _, command := range []string{"show bgp rpki", "show bgp rpki | summary", cmdShowBGPRPKIStatus} {
		code, out, stderr, runErr := cli(command)
		if runErr != nil || code != 0 {
			return fmt.Errorf("%s exit=%d: %w %s%s", command, code, runErr, out, stderr)
		}
		fmt.Printf("--- %s\n%s", command, out)
	}
	fmt.Println("OK")
	return nil
}

// rpkiWithoutCacheServerState answers a copy of a `show bgp rpki | status`
// answer with the `state` field removed from each cache server row, leaving
// every other field to compare. A row that carries no state, or an answer with
// no cache server list, is refused: the removal must not hide a missing field.
func rpkiWithoutCacheServerState(answer map[string]any) (map[string]any, error) {
	rows, ok := answer["cache-servers"].([]any)
	if !ok {
		return nil, fmt.Errorf("the answer carries no cache-servers list: %v", answer)
	}
	stripped := maps.Clone(answer)
	strippedRows := make([]any, 0, len(rows))
	for _, entry := range rows {
		row, isRow := entry.(map[string]any)
		if !isRow {
			return nil, fmt.Errorf("a cache server row is not an object: %v", entry)
		}
		if _, hasState := row["state"]; !hasState {
			return nil, fmt.Errorf("a cache server row carries no state: %v", row)
		}
		strippedRow := maps.Clone(row)
		delete(strippedRow, "state")
		strippedRows = append(strippedRows, strippedRow)
	}
	stripped["cache-servers"] = strippedRows
	return stripped, nil
}

func slicesSort(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

func plugin15StreamAnswerTable(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("plugin/stream-answer-renders-table takes no arguments")
	}
	if err := os.WriteFile("daemon.ready", nil, 0o600); err != nil {
		return err
	}
	const config = `bus {
	endpoint record-plugin {
		external {
			run "le mock record-plugin"
		}
		encoding json
	}
}

bgp {
	router-id 203.0.113.253;
	peer peer1 {
		connection {
			remote {
				ip 127.0.0.2
			}
			local {
				ip 127.0.0.1
				accept false
			}
		}
		session {
			asn {
				local 65533
				remote 65533
			}
		}
	}
}

system {
	authentication {
		user admin {
			password "$2a$04$UlwuiuH82Unfsq.XEMPGJeDkXwbm3KW.nvVaVXOd/JeFK8VjMjrQO"
			profile [ admin ]
		}
	}
	authorization {
		profile admin {
			run {
				default-action allow
			}
			edit {
				default-action allow
			}
		}
	}
}

environment {
	ssh {
		enabled true
		server main {
			ip 127.0.0.1;
			port 0;
		}
	}
}
`
	if err := os.WriteFile("stream-answer-renders-table.conf", []byte(config), 0o600); err != nil {
		return err
	}
	bgpPort, err := plugin15FreePort()
	if err != nil {
		return err
	}
	logFile, err := os.Create("daemon.log")
	if err != nil {
		return err
	}
	defer logFile.Close() //nolint:errcheck // the fixture is exiting, so a close failure changes no assertion
	daemon := exec.CommandContext(ctx, "ze", "start", "stream-answer-renders-table.conf")
	daemon.Env = plugin15Environment(map[string]string{envTestBGPPort: fmt.Sprint(bgpPort)})
	daemon.Stdout = os.Stdout
	daemon.Stderr = logFile
	if err := daemon.Start(); err != nil {
		return err
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- daemon.Wait() }()
	exited := false
	defer func() {
		if exited {
			return
		}
		_ = daemon.Process.Signal(syscall.SIGTERM)
		select {
		case <-waitCh: //nolint:errcheck // This stops the daemon; only its exit matters.
		case <-time.After(5 * time.Second):
			_ = daemon.Process.Kill()
			<-waitCh //nolint:errcheck // This stops the daemon; only its exit matters.
		}
	}()
	readLog := func() string {
		_ = logFile.Sync()
		data, _ := os.ReadFile("daemon.log")
		return string(data)
	}
	addressPattern := regexp.MustCompile(`127\.0\.0\.1:\d+`)
	var sshAddress string
	for range 50 {
		select {
		case waitErr := <-waitCh:
			exited = true
			return fmt.Errorf("daemon exited before SSH started: %w\n%s", waitErr, readLog())
		default:
		}
		sshAddress = addressPattern.FindString(readLog())
		if sshAddress != "" {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	if sshAddress == "" {
		return fmt.Errorf("SSH server did not start (no address in daemon.log):\n%s", readLog())
	}
	host, port, err := net.SplitHostPort(sshAddress)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "SSH port: %s\n", port)

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(500 * time.Millisecond):
	}
	adminDir, err := os.MkdirTemp("", "ze-stream-answer-admin-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(adminDir) //nolint:errcheck // scratch cleanup on exit, so a removal failure changes no assertion
	initEnv := plugin15Environment(map[string]string{envConfigDir: adminDir})
	initInput := strings.Join([]string{valueTestUser, valueTestPassword, host, port, ""}, "\n")
	code, _, initErr, runErr := plugin15RunCommand(ctx, initEnv, initInput, "init")
	if runErr != nil || code != 0 {
		return fmt.Errorf("ze init exit=%d: %w %s", code, runErr, initErr)
	}
	cliEnv := plugin15Environment(map[string]string{
		envConfigDir:   adminDir,
		envSSHPassword: valueTestPassword,
	})
	cli := func(command string) (int, string, string, error) {
		return plugin15RunCommand(ctx, cliEnv, "", "cli", "-c", command)
	}
	registered := false
	for range 50 {
		code, out, _, runErr := cli("system command list | raw")
		if runErr == nil && code == 0 && strings.Contains(out, "show test records table") {
			registered = true
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	if !registered {
		return fmt.Errorf("the plugin never registered its schema-declaring command:\n%s", readLog())
	}
	runCLI := func(command string) (string, error) {
		code, out, stderr, runErr := cli(command)
		if runErr != nil {
			return "", fmt.Errorf("%s failed to execute: %w", command, runErr)
		}
		if code != 0 {
			return "", fmt.Errorf("%s exit=%d: %s", command, code, stderr)
		}
		return out, nil
	}
	tableJSON, err := runCLI("show test records table | first 100 | raw")
	if err != nil {
		return fmt.Errorf("show test records table did not answer: %w", err)
	}
	objectJSON, err := runCLI("show test records object | first 100 | raw")
	if err != nil {
		return fmt.Errorf("show test records object did not answer: %w", err)
	}
	if tableJSON != objectJSON {
		return fmt.Errorf("the declared schema answered a different document from its schema-less twin: %.400s", tableJSON)
	}
	rendered, err := runCLI("show test records table | first 5 | table")
	if err != nil {
		return fmt.Errorf("the table rendering did not answer: %w", err)
	}
	if err := plugin15ValidateStreamAnswer([]byte(tableJSON), rendered); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: the declared schema and its schema-less twin answered one document")
	return nil
}

func plugin15ValidateStreamAnswer(answerBytes []byte, rendered string) error {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(answerBytes, &envelope); err != nil {
		return err
	}
	rowsRaw, ok := envelope["rows"]
	if !ok {
		return fmt.Errorf("the answer is %.200s, want the rows envelope", answerBytes)
	}
	var rows []json.RawMessage
	if err := json.Unmarshal(rowsRaw, &rows); err != nil {
		return fmt.Errorf("the answer rows are not an array: %w", err)
	}
	if len(rows) != 100 {
		return fmt.Errorf("the answer carries %d rows, want the 100 the chain asked for", len(rows))
	}
	for number, raw := range rows {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		token, err := decoder.Token()
		if err != nil || token != json.Delim('{') {
			return fmt.Errorf("row %d reached the operator as a non-object", number)
		}
		keys := make([]string, 0, 2)
		values := make(map[string]any, 2)
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return fmt.Errorf("row %d carries a non-string key", number)
			}
			keys = append(keys, key)
			var value any
			if err := decoder.Decode(&value); err != nil {
				return err
			}
			values[key] = value
		}
		if _, err := decoder.Token(); err != nil {
			return err
		}
		if !reflect.DeepEqual(keys, []string{"index", "fill"}) {
			return fmt.Errorf("row %d carries %v, want [index fill] in that order", number, keys)
		}
		if plugin15Number(values["index"]) != float64(number) {
			return fmt.Errorf("row %d carries index %v; the values landed under the wrong names", number, values["index"])
		}
	}
	fmt.Fprintf(os.Stderr, "OK: %d positional rows reached the operator under the names the head declared\n", len(rows))
	for _, column := range []string{"index", "fill"} {
		if !strings.Contains(rendered, column) {
			return fmt.Errorf("the table has no %s column:\n%.400s", column, rendered)
		}
	}
	for number := range 5 {
		if !strings.Contains(rendered, fmt.Sprint(number)) {
			return fmt.Errorf("the table has no row %d:\n%.600s", number, rendered)
		}
	}
	fmt.Fprintln(os.Stderr, "OK: the streamed answer rendered as a table under its declared columns")
	return nil
}

func plugin15SummaryFormat(ctx context.Context, _ []string) error {
	declaration := &sdk.Registration{
		Receives: bgpReceiveDecls([]string{eventUpdate}, nil),
	}
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	p, err := newObserver("summary-check")
	if err != nil {
		return err
	}
	defer p.Close() //nolint:errcheck // fixture teardown, so a close failure changes no assertion
	p.SetEventFormat("summary")
	var validated sync.Once
	validatedCh := make(chan struct{})
	// The first summary event the format check refuses fails the scenario:
	// rejection is written once, before rejectedCh closes, and read only
	// after a receive from rejectedCh, so the close orders the two.
	var rejected sync.Once
	rejectedCh := make(chan struct{})
	var rejection error
	reject := func(err error) error {
		rejected.Do(func() {
			rejection = err
			ReportFailure(err)
			close(rejectedCh)
		})
		return err
	}
	p.OnEvent(func(event string) error {
		select {
		case <-rejectedCh:
			return rejection
		default:
		}
		var root map[string]any
		if json.Unmarshal([]byte(event), &root) != nil {
			return nil //nolint:nilerr // appendSummaryJSON writes every summary UPDATE as JSON, so an event that does not parse is not one this check reads
		}
		bgp, _ := root["bgp"].(map[string]any)
		message, _ := bgp["message"].(map[string]any)
		if message["type"] != eventUpdate {
			return nil
		}
		nlri, err := plugin15SummaryNLRI(bgp, message)
		if err != nil {
			return reject(err)
		}
		if nlri[fieldAnnounce] != true {
			fmt.Fprintln(os.Stderr, "FAIL: announce should be true for default route")
			return nil
		}
		var updateErr error
		validated.Do(func() {
			fmt.Fprintf(os.Stderr, "OK: summary format validated: %v\n", nlri)
			close(validatedCh)
			updateCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			_, _, updateErr = p.UpdateRoute(updateCtx, "127.0.0.1", "update text origin igp local-preference 100 nhop 5.6.7.8 nlri add 1.2.3.4/32")
			if updateErr != nil {
				return
			}
			// The configured route, EOR and summary success signal are the
			// three UPDATEs this peer's script consumes.
			if !p12WaitPeerCounter(ctx, p, "peer1", "updates-sent", 3) {
				updateErr = fmt.Errorf("peer1 was never sent the summary success signal")
			}
		})
		if updateErr != nil {
			return reject(updateErr)
		}
		return nil
	})
	timedOut := make(chan struct{})
	var timer *time.Timer
	p.OnStarted(func(context.Context) error {
		timer = time.AfterFunc(8*time.Second, func() {
			select {
			case <-rejectedCh:
				_ = p.Close()
				return
			default:
			}
			select {
			case <-validatedCh:
				return
			default:
			}
			fmt.Fprintln(os.Stderr, "FAIL: timeout waiting for summary event")
			close(timedOut)
			_ = p.Close()
		})
		return nil
	})
	runErr := runObserver(ctx, p, declaration)
	if timer != nil {
		timer.Stop()
	}
	select {
	case <-rejectedCh:
		return rejection
	default:
	}
	select {
	case <-timedOut:
		return fmt.Errorf("timeout waiting for summary event")
	default:
		return runErr
	}
}

// plugin15SummaryNLRI answers the bgp.nlri object of one summary-format
// UPDATE event, or an error naming the first field the summary format always
// writes (appendSummaryJSON, internal/component/bgp/format/summary.go) that
// the event lacks or carries with another type.
func plugin15SummaryNLRI(bgp, message map[string]any) (map[string]any, error) {
	nlri, isObject := bgp["nlri"].(map[string]any)
	if !isObject {
		return nil, fmt.Errorf("summary event bgp.nlri is not an object: %T", bgp["nlri"])
	}
	for _, key := range []string{fieldAnnounce, "withdrawn", "mp-reach", "mp-unreach"} {
		if _, held := nlri[key]; !held {
			return nil, fmt.Errorf("summary event bgp.nlri lacks %s: %v", key, nlri)
		}
	}
	for _, key := range []string{fieldAnnounce, "withdrawn"} {
		if _, isBool := nlri[key].(bool); !isBool {
			return nil, fmt.Errorf("summary event bgp.nlri.%s is not a boolean: %T", key, nlri[key])
		}
	}
	for _, key := range []string{"mp-reach", "mp-unreach"} {
		if _, isString := nlri[key].(string); !isString {
			return nil, fmt.Errorf("summary event bgp.nlri.%s is not a string: %T", key, nlri[key])
		}
	}
	if _, held := message["id"]; !held {
		return nil, fmt.Errorf("summary event bgp.message lacks id: %v", message)
	}
	return nlri, nil
}
