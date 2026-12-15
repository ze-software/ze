// Design: docs/architecture/api/commands.md -- show bgp summary column order functional fixture

package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

// bgpSummaryPeerOrder is the peer-row order bare `show bgp` declares for its
// "peers" rows, bgpPeerRowColumns in
// internal/component/bgp/plugins/cmd/peer/peer.go.
var bgpSummaryPeerOrder = []string{
	columnAddress, fieldName, columnRemoteAS, "peer-type",
	columnState, fieldPeerState, columnStateReason, "reason-detail", "next-retry",
	"administrative-down", "family-negotiated", "up-down", "established-at",
	"bgp-version", fieldLocalAS, fieldRouterID, columnUptime,
	"hostname", "domain", columnDescription, columnGroup,
	"state-changed", fieldLastError,
	"messages-received", "messages-sent", "session-messages-received", "session-messages-sent",
	"incoming-queue-updates", "outgoing-queue-work-items", "outgoing-buffer-bytes",
	"accepted-prefixes", "sent-prefixes",
	fieldRoutesReceived, fieldRoutesAccepted, "routes-sent",
	"updates-received", "updates-sent",
	columnKeepalivesReceived, "keepalives-sent",
	"eor-received", "eor-sent",
	"connections-established", columnConnectionsDropped, fieldFlapCount, "connect-retry-counter",
	"connect", "accept",
	"timers", "messages", columnCapabilities, columnStatistics,
}

// bgpSummaryRecordOrder is the order bare `show bgp` declares for the record
// that carries the peer rows, the first ColumnOrder of its registration in
// registerColumns.
var bgpSummaryRecordOrder = []string{
	fieldRouterID, fieldLocalAS, columnUptime,
	fieldTableVersion, fieldRIBEntries,
	fieldPeersConfigured, fieldPeersEstablished, fieldPeersNotEstablished, "peers-down", aliasPeersFieldAdminDown,
	"healthy", fieldCount, fieldRIBRecordBytes, fieldPeerRecordBytes, fieldPeerOutgoingBufferBytes, fieldPeers,
}

// bgpPeerColumnHeadings maps each heading `show bgp` and `show bgp peer`
// declare for a peer-row column back to the key it heads (bgpPeerColumnLabels
// in internal/component/bgp/plugins/cmd/peer/peer.go). A column with no
// declared heading is headed by its key.
var bgpPeerColumnHeadings = map[string]string{
	"Neighbor": columnAddress, bgpPeerHeadingName: fieldName, summaryHeadingRemoteAS: columnRemoteAS, "Local AS": fieldLocalAS,
	"V": "bgp-version", summaryHeadingState: columnState, "Peer state": fieldPeerState,
	"Reason": columnStateReason, "Admin down": "administrative-down",
	"Up/Down": "up-down", "Established (UTC)": "established-at", "Negotiated": "family-negotiated",
	"MsgRcvd": "messages-received", "MsgSent": "messages-sent", "PfxRcd": "accepted-prefixes",
	"InQ (UPDATEs)": "incoming-queue-updates", "OutQ (work items)": "outgoing-queue-work-items",
	"Out buffer (bytes)": "outgoing-buffer-bytes", "Flaps": fieldFlapCount, "Last error": fieldLastError,
	"PfxSnt": "sent-prefixes", summaryHeadingUptime: columnUptime, "Description": columnDescription,
}

// bgpHeaderCellSeparator is the gap the plain text renderer writes between two
// cells: two spaces, then the padding of the cell before (tableStyle in
// internal/component/command/pipe_table.go). A heading holds single spaces
// only, so a run of two or more ends a cell.
var bgpHeaderCellSeparator = regexp.MustCompile(` {2,}`)

// bgpPeerHeaderKeys splits a `| text` header line of `show bgp peer` peer rows into
// its cells and maps each heading to the key it heads. A leading cell naming
// the record key that holds the rows is dropped.
func bgpPeerHeaderKeys(line string) []string {
	cells := bgpHeaderCellSeparator.Split(strings.TrimSpace(line), -1)
	if len(cells) != 0 && cells[0] == aliasPeers {
		cells = cells[1:]
	}
	keys := make([]string, 0, len(cells))
	for _, cell := range cells {
		if key, ok := bgpPeerColumnHeadings[cell]; ok {
			keys = append(keys, key)
			continue
		}
		keys = append(keys, cell)
	}
	return keys
}

func init() {
	Register("ui/show-bgp-summary-column-order", uiDriver(showBGPSummaryColumnOrder))
}

func showBGPSummaryColumnOrder(ctx context.Context) (retErr error) {
	ze, err := uiZEBinary()
	if err != nil {
		return err
	}
	passwordCode, passwordOut, passwordErr, err := runBGPColumnOrderCommand(ctx, nil, "secret\n", ze, "passwd")
	if err != nil {
		return fmt.Errorf("run ze passwd: %w", err)
	}
	if passwordCode != 0 {
		return fmt.Errorf("ze passwd exit=%d: %s%s", passwordCode, passwordOut, passwordErr)
	}
	passwordHash := strings.TrimSpace(passwordOut)

	config := `bgp {
    router-id 192.0.2.254
    session {
        asn {
            local 65000
        }
    }
    group transit {
        peer peer1 {
            connection {
                remote {
                    ip 192.0.2.1
                }
                local {
                    ip 127.0.0.1
                }
            }
            session {
                asn {
                    remote 65001
                }
            }
        }
        peer peer2 {
            connection {
                remote {
                    ip 192.0.2.2
                }
                local {
                    ip 127.0.0.1
                }
            }
            session {
                asn {
                    remote 65002
                }
            }
        }
    }
}

system {
    authentication {
        user ci {
            password "` + passwordHash + `"
            profile [ admin ]
        }
    }
    authorization {
        profile admin { run { default-action allow; } edit { default-action allow; } }
    }
}
`
	cwd, err := os.MkdirTemp("", "ze-ui-show-bgp-summary-columns-")
	if err != nil {
		return fmt.Errorf("create fixture directory: %w", err)
	}
	defer os.RemoveAll(cwd) //nolint:errcheck // fixture cleanup
	configPath := filepath.Join(cwd, "summary.conf")
	if err := writeBGPColumnOrderFile(configPath, []byte(config)); err != nil {
		return fmt.Errorf("write summary.conf: %w", err)
	}
	sshAddressFile, err := fullBGPColumnOrderPath(cwd, "ssh.addr")
	if err != nil {
		return err
	}
	readyFile, err := fullBGPColumnOrderPath(cwd, "ready")
	if err != nil {
		return err
	}

	// Leave port 179 alone: the suite runs unprivileged, and a bind failure
	// there takes the daemon down before it writes the ready file.
	bgpPort, err := uiFreeTCPPort()
	if err != nil {
		return err
	}
	daemonEnv := replaceBGPColumnOrderEnv(os.Environ(),
		envSSHEphemeral, sshAddressFile,
		"ZE_READY_FILE", readyFile,
		"ZE_CONFIG_DIR", cwd,
		"ze_test_bgp_port", strconv.Itoa(bgpPort),
	)

	var daemonStdout bytes.Buffer
	var daemonStderr bytes.Buffer
	daemon := exec.CommandContext(ctx, ze, "-f", configPath) //nolint:gosec // the fixture chooses the program and its arguments
	daemon.Dir = cwd
	daemon.Env = daemonEnv
	daemon.Stdout = &daemonStdout
	daemon.Stderr = &daemonStderr
	if err := daemon.Start(); err != nil {
		return fmt.Errorf("start daemon: %w", err)
	}

	daemonDone := make(chan error, 1)
	go func() {
		daemonDone <- daemon.Wait()
	}()
	defer func() {
		if err := stopBGPColumnOrderDaemon(daemon, daemonDone); retErr == nil && err != nil {
			retErr = err
		}
	}()

	ready, err := pollBGPColumnOrder(ctx, WaitAttempts(50, 100*time.Millisecond, 200), 100*time.Millisecond, func() (bool, error) {
		select {
		case waitErr := <-daemonDone:
			return false, fmt.Errorf(
				"daemon exited early: %w\nstdout:\n%s\nstderr:\n%s",
				waitErr, daemonStdout.String(), daemonStderr.String(),
			)
		default:
		}
		return bgpColumnOrderPathExists(sshAddressFile) && bgpColumnOrderPathExists(readyFile), nil
	})
	if err != nil {
		return err
	}
	if !ready {
		return errors.New("daemon did not become ready")
	}

	addressBytes, err := os.ReadFile(sshAddressFile) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return fmt.Errorf("read ssh.addr: %w", err)
	}
	address := strings.TrimSpace(string(addressBytes))
	host, port, found := strings.CutLast(address, ":")
	if !found {
		return fmt.Errorf("invalid SSH listener address %q", address)
	}

	cliEnv := replaceBGPColumnOrderEnv(os.Environ(),
		envSSHHost, host,
		envSSHPort, port,
		envSSHUsername, "ci",
		envSSHPassword, valueSecret,
		"ZE_CONFIG_DIR", cwd,
	)

	code, out, stderr, err := runBGPColumnOrderCommand(ctx, cliEnv, "", ze, "cli", "-c", cmdShowBGPData+" | text")
	if err != nil {
		return fmt.Errorf("run show bgp | text: %w", err)
	}
	if code != 0 {
		return fmt.Errorf("show bgp | text exit=%d: %s%s", code, out, stderr)
	}

	// The peer table renders full-width below the "peers:" heading line.
	// connections-dropped identifies its header unambiguously because no value
	// in the table carries that text, and the column has no heading of its own.
	// The other columns are headed by the headings the command declares, so each
	// is mapped back to its key.
	var header []string
	for line := range strings.SplitSeq(out, "\n") {
		if strings.Contains(line, columnConnectionsDropped) {
			header = bgpPeerHeaderKeys(line)
			break
		}
	}
	if header == nil {
		return fmt.Errorf("no peer table in the answer: %q", out)
	}

	expectedHeader := presentBGPColumnOrderKeys(bgpSummaryPeerOrder, header)
	if !equalBGPColumnOrderStrings(header, expectedHeader) {
		return fmt.Errorf("peer columns %q, want %q", header, expectedHeader)
	}
	if len(header) == 0 || header[0] != columnAddress {
		return fmt.Errorf("the peer row must lead with the peer it is about: %q", header)
	}
	// Four identity columns lead every peer row (`address`, `name`, `remote-as`,
	// `peer-type`), and `state` sits directly after them.
	if len(header) <= 4 {
		return fmt.Errorf("state must be the fifth column, directly after the four that identify the peer, not buried: %q", header)
	}
	if header[4] != columnState {
		return fmt.Errorf("state must be the fifth column, directly after the four that identify the peer, not buried: %q", header)
	}
	if sortedBGPColumnOrderStrings(header) {
		return fmt.Errorf("the peer columns are still alphabetical: %q", header)
	}

	// The outer record carries its own order because it and the peer rows both
	// hold an uptime key in a different place. Under the 2026-12-06 layout
	// decision, the scalar block sits above a "\n\npeers:\n" heading and the
	// peer table renders full-width below it.
	outerBlock, _, foundPeers := strings.Cut(out, "\n\n"+aliasPeers+":\n")
	if !foundPeers {
		return fmt.Errorf("missing %s section heading below scalar summary block: %q", aliasPeers, out)
	}
	var record []string
	for line := range strings.SplitSeq(outerBlock, "\n") {
		if line == "" {
			continue
		}
		first, _ := utf8.DecodeRuneInString(line)
		if unicode.IsSpace(first) {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 0 {
			record = append(record, fields[0])
		}
	}
	expectedRecord := presentBGPColumnOrderKeys(bgpSummaryRecordOrder, record)
	if !equalBGPColumnOrderStrings(record, expectedRecord) {
		return fmt.Errorf("summary record keys %q, want %q", record, expectedRecord)
	}
	if sortedBGPColumnOrderStrings(record) {
		return fmt.Errorf("the summary record is still alphabetical: %q", record)
	}

	// A program reads JSON, so the column order must not have reached it. JSON
	// object keys have no order to a parser; this verifies that rendering stayed
	// JSON rather than becoming a table.
	code, out, stderr, err = runBGPColumnOrderCommand(ctx, cliEnv, "", ze, "cli", "-c", cmdShowBGPData+" | json")
	if err != nil {
		return fmt.Errorf("run show bgp | json: %w", err)
	}
	if code != 0 {
		return fmt.Errorf("show bgp | json exit=%d: %s%s", code, out, stderr)
	}
	if strings.Contains(out, "┌") || strings.Contains(out, "│") {
		return fmt.Errorf("| json answered a table: %q", out)
	}
	if !strings.HasPrefix(strings.TrimLeftFunc(out, unicode.IsSpace), "{") {
		return fmt.Errorf("| json did not answer JSON: %q", out)
	}

	fmt.Println("OK")
	return nil
}

func runBGPColumnOrderCommand(ctx context.Context, env []string, stdin, name string, args ...string) (int, string, string, error) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // the fixture chooses the program and its arguments
	if env != nil {
		cmd.Env = env
	}
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return 0, stdout.String(), stderr.String(), nil
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode(), stdout.String(), stderr.String(), nil
	}
	return -1, stdout.String(), stderr.String(), err
}

func pollBGPColumnOrder(ctx context.Context, attempts int, delay time.Duration, check func() (bool, error)) (bool, error) {
	for attempt := range attempts {
		ready, err := check()
		if err != nil || ready {
			return ready, err
		}
		if attempt == attempts-1 {
			break
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return false, ctx.Err()
		case <-timer.C:
		}
	}
	return false, nil
}

func stopBGPColumnOrderDaemon(cmd *exec.Cmd, done <-chan error) error {
	if cmd.ProcessState != nil {
		return nil
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("terminate daemon: %w", err)
	}

	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-done:
		return nil
	case <-timer.C:
	}

	if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("kill daemon: %w", err)
	}
	timer.Reset(5 * time.Second)
	select {
	case <-done:
		return nil
	case <-timer.C:
		return errors.New("daemon did not exit after being killed")
	}
}

func writeBGPColumnOrderFile(name string, data []byte) error {
	file, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func fullBGPColumnOrderPath(dir, name string) (string, error) {
	path := filepath.Join(dir, name)
	absolute, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("stat working directory: %w", err)
	}
	if !absolute.IsDir() {
		return "", fmt.Errorf("working directory %q is not a directory", dir)
	}
	return path, nil
}

func bgpColumnOrderPathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func replaceBGPColumnOrderEnv(base []string, pairs ...string) []string {
	replacements := make(map[string]string, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		replacements[pairs[i]] = pairs[i+1]
	}

	env := make([]string, 0, len(base)+len(replacements))
	for _, entry := range base {
		key := entry
		if before, _, found := strings.Cut(entry, "="); found {
			key = before
		}
		if _, replaced := replacements[key]; !replaced {
			env = append(env, entry)
		}
	}
	for i := 0; i < len(pairs); i += 2 {
		env = append(env, pairs[i]+"="+pairs[i+1])
	}
	return env
}

func presentBGPColumnOrderKeys(order, actual []string) []string {
	present := make(map[string]struct{}, len(actual))
	for _, key := range actual {
		present[key] = struct{}{}
	}
	declared := make(map[string]struct{}, len(order))
	result := make([]string, 0, len(actual))
	for _, key := range order {
		declared[key] = struct{}{}
		if _, ok := present[key]; ok {
			result = append(result, key)
		}
	}
	var rest []string
	for _, key := range actual {
		if _, ok := declared[key]; !ok {
			rest = append(rest, key)
		}
	}
	slices.Sort(rest)
	return append(result, rest...)
}

func equalBGPColumnOrderStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func sortedBGPColumnOrderStrings(values []string) bool {
	ordered := append([]string(nil), values...)
	slices.Sort(ordered)
	return equalBGPColumnOrderStrings(values, ordered)
}
