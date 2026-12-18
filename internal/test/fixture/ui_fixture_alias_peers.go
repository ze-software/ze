// Design: docs/architecture/api/commands.md -- CLI peer-row selection functional fixture

package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// aliasPeersFieldAdminDown is the speaker figure counting the administratively
// down peers, which buildBgpOverviewResponse writes beside the other counts.
const aliasPeersFieldAdminDown = "peers-admin-down"

// aliasPeersAggregateKeys are the keys of the record `show bgp` answers beside
// its peer rows. `| select peers` keeps the rows alone, so none of them may
// render.
var aliasPeersAggregateKeys = []string{
	fieldRouterID, fieldLocalAS, columnUptime, fieldPeersConfigured, fieldPeersEstablished, fieldPeersNotEstablished,
	aliasPeersFieldAdminDown, fieldTableVersion, fieldRIBEntries, fieldRIBRecordBytes, fieldPeerRecordBytes,
	fieldPeerOutgoingBufferBytes,
}

func init() {
	Register("ui/alias-peers", uiDriver(uiAliasPeers))
}

type uiAliasPeersResult struct {
	code   int
	stdout string
	stderr string
}

func uiAliasPeersRun(ctx context.Context, argv, env []string) (uiAliasPeersResult, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // the fixture chooses the program and its arguments
	cmd.Env = env

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	result := uiAliasPeersResult{
		code:   0,
		stdout: stdout.String(),
		stderr: stderr.String(),
	}
	if err == nil {
		return result, nil
	}

	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		result.code = exitErr.ExitCode()
		return result, nil
	}
	return result, err
}

func uiAliasPeersEnv(base []string, values map[string]string) []string {
	env := make([]string, 0, len(base)+len(values))
	for _, entry := range base {
		name, _, ok := strings.Cut(entry, "=")
		if ok {
			if _, replaced := values[name]; replaced {
				continue
			}
		}
		env = append(env, entry)
	}
	for name, value := range values {
		env = append(env, name+"="+value)
	}
	return env
}

func uiAliasPeersExists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}

func uiAliasPeers(ctx context.Context) error {
	passwd := exec.CommandContext(ctx, "ze", "passwd")
	passwd.Stdin = strings.NewReader("secret\n")
	var passwdOutput bytes.Buffer
	passwd.Stdout = &passwdOutput
	passwd.Stderr = os.Stderr
	if err := passwd.Run(); err != nil {
		return fmt.Errorf("ze passwd: %w", err)
	}
	passwordHash := strings.TrimSpace(passwdOutput.String())

	config := fmt.Sprintf(`bgp {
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
            password "%s"
            profile [ admin ]
        }
    }
    authorization {
        profile admin { run { default-action allow; } edit { default-action allow; } }
    }
}
`, passwordHash)
	work, err := os.MkdirTemp("", "ze-ui-alias-peers-")
	if err != nil {
		return fmt.Errorf("create fixture directory: %w", err)
	}
	defer os.RemoveAll(work) //nolint:errcheck // fixture cleanup
	configPath := filepath.Join(work, "summary.conf")
	sshAddressPath := filepath.Join(work, "ssh.addr")
	readyPath := filepath.Join(work, "ready")
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		return fmt.Errorf("write summary.conf: %w", err)
	}
	bgpPort, err := uiFreeTCPPort()
	if err != nil {
		return err
	}
	daemonEnv := uiAliasPeersEnv(os.Environ(), map[string]string{
		envSSHEphemeral: sshAddressPath,
		envReadyFile:    readyPath,
		envConfigDir:    work,
		// Leave port 179 alone: this suite runs unprivileged and a bind failure there
		// takes the daemon down before it writes `ready`.
		envTestBGPPort: strconv.Itoa(bgpPort),
	})

	daemon := exec.CommandContext(ctx, "ze", "-f", configPath) //nolint:gosec // the fixture chooses the program and its arguments
	daemon.Dir = work
	daemon.Env = daemonEnv
	var daemonStdout bytes.Buffer
	var daemonStderr bytes.Buffer
	daemon.Stdout = &daemonStdout
	daemon.Stderr = &daemonStderr
	if err := daemon.Start(); err != nil {
		return fmt.Errorf("start daemon: %w", err)
	}

	daemonDone := make(chan error, 1)
	go func() {
		daemonDone <- daemon.Wait()
	}()

	daemonExited := false
	markDaemonExited := func() error {
		daemonExited = true
		return fmt.Errorf("daemon exited early\nstdout:\n%s\nstderr:\n%s", daemonStdout.String(), daemonStderr.String())
	}

	waitForDaemon := func(timeout time.Duration) bool {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case <-daemonDone: //nolint:errcheck // This waits for the stop; only the exit matters.
			daemonExited = true
			return true
		case <-timer.C:
			return false
		}
	}

	cleanupDaemon := func() error {
		if daemonExited {
			return nil
		}

		if err := daemon.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return fmt.Errorf("terminate daemon: %w", err)
		}
		if waitForDaemon(5 * time.Second) {
			return nil
		}

		if err := daemon.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return fmt.Errorf("kill daemon: %w", err)
		}
		if !waitForDaemon(5 * time.Second) {
			return errors.New("daemon did not exit after being killed")
		}
		return nil
	}

	testErr := func() error {
		ready := false
		for range 200 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-daemonDone: //nolint:errcheck // markDaemonExited reports the exit with the daemon's output.
				return markDaemonExited()
			default:
			}

			if uiAliasPeersExists(sshAddressPath) && uiAliasPeersExists(readyPath) {
				ready = true
				break
			}

			timer := time.NewTimer(100 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-daemonDone: //nolint:errcheck // markDaemonExited reports the exit with the daemon's output.
				timer.Stop()
				return markDaemonExited()
			case <-timer.C:
			}
		}
		if !ready {
			return errors.New("daemon did not become ready")
		}

		addressBytes, err := os.ReadFile(sshAddressPath) //nolint:gosec // the path is the fixture's own scratch file
		if err != nil {
			return fmt.Errorf("read ssh.addr: %w", err)
		}
		address := strings.TrimSpace(string(addressBytes))
		host, port, found := strings.CutLast(address, ":")
		if !found {
			return fmt.Errorf("invalid SSH address %q", address)
		}
		cliEnv := uiAliasPeersEnv(os.Environ(), map[string]string{
			envSSHHost:     host,
			envSSHPort:     port,
			envSSHUsername: "ci",
			envSSHPassword: valueSecret,
			envConfigDir:   work,
		})

		cli := func(command string) (string, error) {
			result, err := uiAliasPeersRun(ctx, []string{"ze", areaCLI, "-c", command}, cliEnv)
			if err != nil {
				return "", fmt.Errorf("run %q: %w", command, err)
			}
			if result.code != 0 {
				return "", fmt.Errorf("%s exit=%d: %s%s", command, result.code, result.stdout, result.stderr)
			}
			return result.stdout, nil
		}

		// The whole answer first, so the assertions below measure a CHANGE rather
		// than an answer that was always narrow.
		whole, err := cli(cmdShowBGPData + " | text")
		if err != nil {
			return err
		}
		for _, key := range []string{fieldRouterID, fieldLocalAS, fieldPeersConfigured} {
			if !strings.Contains(whole, key) {
				return fmt.Errorf("the summary does not carry %s: %q", key, whole)
			}
		}
		if !strings.Contains(whole, "192.0.2.1") || !strings.Contains(whole, "192.0.2.2") {
			return fmt.Errorf("the peer rows are missing: %q", whole)
		}

		rows, err := cli(cmdShowBGPData + " | select peers | text")
		if err != nil {
			return err
		}
		if !strings.Contains(rows, "192.0.2.1") {
			return fmt.Errorf("`| select peers` dropped the first peer row: %q", rows)
		}
		if !strings.Contains(rows, "192.0.2.2") {
			return fmt.Errorf("`| select peers` dropped the second peer row: %q", rows)
		}
		// A peer row carries its own local-as and router-id, so the aggregate
		// record is proven gone by its keys: an aggregate renders as an unindented
		// line that starts with its key, and no such line may remain.
		for line := range strings.SplitSeq(rows, "\n") {
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			if strings.HasPrefix(line, " ") {
				continue
			}
			if slices.Contains(aliasPeersAggregateKeys, fields[0]) {
				return fmt.Errorf("the aggregate %s survived `| select peers`: %q", fields[0], rows)
			}
		}

		// The rows render as a TABLE, so one header line names the peer columns and
		// each peer sits on a line of its own. The columns are headed by their exact
		// lowercase kebab-case JSON keys.
		var header []string
		for line := range strings.SplitSeq(rows, "\n") {
			cells := bgpHeaderCellSeparator.Split(strings.TrimSpace(line), -1)
			if !slices.Contains(cells, columnState) {
				continue
			}
			header = bgpPeerHeaderKeys(line)
			break
		}
		if header == nil {
			return fmt.Errorf("the peer rows did not render as a table with a state column: %q", rows)
		}
		if len(header) == 0 || header[0] != columnAddress {
			return fmt.Errorf("the peer table must lead with the peer: %q", header)
		}
		if !slices.Contains(header, columnState) {
			return fmt.Errorf("the peer table lost its state column: %q", header)
		}

		// The selection is data, so every format carries it. A program reading
		// `| json` sees the same fields the table drew. `| json` unwraps a
		// single-key wrapper containing an array, so `| select peers | json`
		// answers the peer rows as a bare JSON array with no outer aggregate
		// object.
		asJSON, err := cli(cmdShowBGPData + " | select peers | json")
		if err != nil {
			return err
		}
		if !strings.Contains(asJSON, `"address"`) {
			return fmt.Errorf("`| select peers | json` dropped the rows: %q", asJSON)
		}
		var jsonRows []map[string]json.RawMessage
		if err := json.Unmarshal([]byte(asJSON), &jsonRows); err != nil {
			return fmt.Errorf("`| select peers | json` is not a JSON array of peer rows: %w: %q", err, asJSON)
		}
		if len(jsonRows) == 0 {
			return fmt.Errorf("`| select peers | json` returned no peer rows: %q", asJSON)
		}
		// Decoding as a JSON array already proves no outer aggregate object
		// survived; each peer row carries its own router-id, local-as and uptime, so
		// verify every aggregate-only key is absent from every row as well.
		aggregateOnlyKeys := []string{
			fieldPeersConfigured, fieldPeersEstablished, fieldPeersNotEstablished, aliasPeersFieldAdminDown,
			fieldTableVersion, fieldRIBEntries, fieldRIBRecordBytes, fieldPeerRecordBytes,
			fieldPeerOutgoingBufferBytes, fieldPeers,
		}
		for i, row := range jsonRows {
			if _, ok := row[columnAddress]; !ok {
				return fmt.Errorf("`| select peers | json` row %d has no %s key: %q", i, columnAddress, asJSON)
			}
			if _, ok := row[columnState]; !ok {
				return fmt.Errorf("`| select peers | json` row %d has no %s key: %q", i, columnState, asJSON)
			}
			for _, key := range aggregateOnlyKeys {
				if _, ok := row[key]; ok {
					return fmt.Errorf("`| select peers | json` row %d kept the aggregate %s: %q", i, key, asJSON)
				}
			}
		}

		// `show bgp peer` answers the same rows with no select: the subject is
		// the peer list itself, a JSON array of rows, so neither an outer record
		// nor any aggregate key may reach a row, and both configured peers are
		// listed.
		peerList, err := cli(cmdShowBGP + " | json")
		if err != nil {
			return err
		}
		var peerRows []map[string]json.RawMessage
		if err := json.Unmarshal([]byte(peerList), &peerRows); err != nil {
			return fmt.Errorf("`show bgp peer | json` is not a JSON array of peer rows: %w: %q", err, peerList)
		}
		var peerAddresses []string
		for i, row := range peerRows {
			rawAddress, ok := row[columnAddress]
			if !ok {
				return fmt.Errorf("`show bgp peer | json` row %d has no %s key: %q", i, columnAddress, peerList)
			}
			var peerAddress string
			if err := json.Unmarshal(rawAddress, &peerAddress); err != nil {
				return fmt.Errorf("`show bgp peer | json` row %d %s is not a string: %w: %q", i, columnAddress, err, peerList)
			}
			peerAddresses = append(peerAddresses, peerAddress)
			if _, ok := row[columnState]; !ok {
				return fmt.Errorf("`show bgp peer | json` row %d has no %s key: %q", i, columnState, peerList)
			}
			for _, key := range aggregateOnlyKeys {
				if _, ok := row[key]; ok {
					return fmt.Errorf("`show bgp peer | json` row %d carries the aggregate %s: %q", i, key, peerList)
				}
			}
		}
		for _, want := range []string{"192.0.2.1", "192.0.2.2"} {
			if !slices.Contains(peerAddresses, want) {
				return fmt.Errorf("`show bgp peer | json` lists no row for %s: %q", want, peerList)
			}
		}

		// `show bgp peer` is the peer list, so it declares no `peers` view
		// (docs/architecture/api/commands.md, Design decisions, 2026-12-14):
		// the word is an unknown pipe filter of the command, refused by name
		// with the filters the command takes, and no row is answered. The
		// refusal is asserted on the message rather than on the word, which the
		// accepted answer would carry as a section heading too.
		unknown, err := uiAliasPeersRun(ctx, []string{"ze", areaCLI, "-c", "show bgp peer | peers"}, cliEnv)
		if err != nil {
			return fmt.Errorf("run show bgp peer | peers: %w", err)
		}
		unknownRefusal := unknown.stdout + unknown.stderr
		if unknown.code == 0 {
			return fmt.Errorf("show bgp peer | peers was accepted: %q", unknownRefusal)
		}
		if !strings.Contains(unknownRefusal, "unknown pipe filter for show bgp peer: peers") {
			return fmt.Errorf("show bgp peer | peers was not refused as an unknown filter: %q %q", unknown.stdout, unknown.stderr)
		}
		if strings.Contains(unknownRefusal, "192.0.2.1") {
			return fmt.Errorf("the refused chain answered rows anyway: %q", unknownRefusal)
		}

		// An alias takes no argument, and a word after it is refused by name.
		// `show host` declares the `cpu` alias; the refusal comes before
		// dispatch, so no host inventory is read. The refusal is asserted on the
		// message rather than on the alias name, which the accepted answer would
		// carry as a key too.
		refused, err := uiAliasPeersRun(ctx, []string{"ze", areaCLI, "-c", "show host | cpu established"}, cliEnv)
		if err != nil {
			return fmt.Errorf("run refused alias chain: %w", err)
		}
		refusal := refused.stdout + refused.stderr
		if refused.code == 0 {
			return fmt.Errorf("an argument after the alias was answered: %q", refusal)
		}
		if !strings.Contains(refusal, "does not accept an argument") {
			return fmt.Errorf("an argument after the alias was accepted in silence: %q %q", refused.stdout, refused.stderr)
		}
		if !strings.Contains(refusal, "cpu") {
			return fmt.Errorf("the refusal does not name the alias: %q %q", refused.stdout, refused.stderr)
		}
		return nil
	}()

	cleanupErr := cleanupDaemon()
	if testErr != nil {
		return testErr
	}
	if cleanupErr != nil {
		return cleanupErr
	}
	if _, err := fmt.Fprintln(os.Stdout, "OK"); err != nil {
		return fmt.Errorf("write success marker: %w", err)
	}
	return nil
}
