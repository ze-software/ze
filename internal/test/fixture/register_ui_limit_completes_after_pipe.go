// Design: docs/architecture/cli/command-completion.md -- keyed pipe-argument completion in SSH CLI
// Related: ui_fixture_display_fill_completion.go -- shares displayFill PTY and daemon helpers

package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func init() {
	Register("ui/limit-completes-after-pipe", uiDriver(limitCompletesAfterPipe))
}

func limitCompletesAfterPipe(ctx context.Context) error {
	var hash bytes.Buffer
	passwd := exec.CommandContext(ctx, "ze", "passwd")
	passwd.Stdin = strings.NewReader("secret\n")
	passwd.Stdout = &hash
	passwd.Stderr = os.Stderr
	if err := passwd.Run(); err != nil {
		return fmt.Errorf("ze passwd: %w", err)
	}
	passwordHash := strings.TrimSpace(hash.String())

	config := `bus {
    endpoint bgp-rib {
        internal bgp-rib
    }
}

bgp {
    router-id 192.0.2.254
    session {
        asn {
            local 65000
        }
    }
    peer edge1 {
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
	work, err := os.MkdirTemp("", "ze-ui-limit-completes-after-pipe-")
	if err != nil {
		return fmt.Errorf("create fixture directory: %w", err)
	}
	defer os.RemoveAll(work) //nolint:errcheck // fixture cleanup

	configPath := filepath.Join(work, "peers.conf")
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		return fmt.Errorf("write peers.conf: %w", err)
	}

	sshAddr := filepath.Join(work, "ssh.addr")
	readyFile := filepath.Join(work, "ready")

	bgpPort, err := uiFreeTCPPort()
	if err != nil {
		return err
	}
	daemonEnv := displayFillEnvironment(os.Environ(), map[string]string{
		envSSHEphemeral: sshAddr,
		envReadyFile:    readyFile,
		envConfigDir:    work,
		envTestBGPPort:  strconv.Itoa(bgpPort),
	})

	var daemonStdout, daemonStderr bytes.Buffer
	daemonCmd := exec.CommandContext(ctx, "ze", "-f", configPath) //nolint:gosec // the fixture chooses the program and its arguments
	daemonCmd.Dir = work
	daemonCmd.Stdin = os.Stdin
	daemonCmd.Stdout = &daemonStdout
	daemonCmd.Stderr = &daemonStderr
	daemonCmd.Env = daemonEnv
	daemon, err := displayFillStart(daemonCmd)
	if err != nil {
		return fmt.Errorf("start daemon: %w", err)
	}
	defer displayFillStop(daemon, syscall.SIGTERM, 5*time.Second)

	ready, err := displayFillPoll(ctx, WaitAttempts(50, 100*time.Millisecond, 200), 100*time.Millisecond, func() (bool, error) {
		if displayFillExited(daemon) {
			return false, fmt.Errorf("daemon exited early\nstdout:\n%s\nstderr:\n%s", daemonStdout.String(), daemonStderr.String())
		}
		return displayFillExists(sshAddr) && displayFillExists(readyFile), nil
	})
	if err != nil {
		return err
	}
	if !ready {
		return errors.New("daemon did not become ready")
	}

	addrBytes, err := os.ReadFile(sshAddr) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return fmt.Errorf("read ssh.addr: %w", err)
	}
	addr := strings.TrimSpace(string(addrBytes))
	host, port, found := strings.CutLast(addr, ":")
	if !found {
		return fmt.Errorf("invalid SSH address %q", addr)
	}

	cliEnv := displayFillEnvironment(os.Environ(), map[string]string{
		envSSHHost:     host,
		envSSHPort:     port,
		envSSHUsername: "ci",
		envSSHPassword: valueSecret,
		envConfigDir:   work,
		envTerm:        termXterm,
		envNoColor:     "1",
	})

	// The operations `show bgp peer` declares (registerBgpPeerPipes,
	// internal/component/bgp/plugins/cmd/peer/peer.go): its `| limit` keys, its
	// two views and its two pipe aliases. `| extensive` is gone, because every
	// row carries the detail it added, so Tab must not offer it.
	peerOps := []string{pipeLimit, pipeHistory, "session-facts", pipeCapabilities, pipeStatistics}
	afterPipe, err := displayFillTabAfter(ctx, cliEnv, "show bgp peer | ", peerOps...)
	if err != nil {
		return err
	}
	for _, op := range peerOps {
		if !strings.Contains(afterPipe, op) {
			return fmt.Errorf("tab after `show bgp peer | ` did not offer %q:\n%s", op, afterPipe)
		}
	}
	if strings.Contains(afterPipe, pipeExtensive) {
		return fmt.Errorf("tab after `show bgp peer | ` offered the retired %q view:\n%s", pipeExtensive, afterPipe)
	}

	peerKeys := []string{fieldName, "ip", fieldASN, fieldFamily}
	afterPeerLimit, err := displayFillTabAfter(ctx, cliEnv, "show bgp peer | limit ", peerKeys...)
	if err != nil {
		return err
	}
	for _, key := range peerKeys {
		if !strings.Contains(afterPeerLimit, key) {
			return fmt.Errorf("tab after `show bgp peer | limit ` did not offer %q:\n%s", key, afterPeerLimit)
		}
	}

	afterRIBLimit, err := displayFillTabAfter(ctx, cliEnv, "show rib bgp | limit ", fieldPeer)
	if err != nil {
		return err
	}
	if !strings.Contains(afterRIBLimit, fieldPeer) {
		return fmt.Errorf("tab after `show rib bgp | limit ` did not offer %q:\n%s", fieldPeer, afterRIBLimit)
	}

	// show bgp reject-asn names one list through `| limit name <name>` since its
	// `name` leaf retired (ze-filter-path-asn-cmd.yang), so Tab after the pipe
	// is how an operator finds that key now. The bare word is no longer offered:
	// test/ui/completion-words-reject-asn-show.ci refuses it.
	afterRejectASNLimit, err := displayFillTabAfter(ctx, cliEnv, "show bgp reject-asn | limit ", argName)
	if err != nil {
		return err
	}
	if !strings.Contains(afterRejectASNLimit, argName) {
		return fmt.Errorf("tab after `show bgp reject-asn | limit ` did not offer %q:\n%s", argName, afterRejectASNLimit)
	}

	ifaceKeys := []string{columnName, "type"}
	afterIfaceLimit, err := displayFillTabAfter(ctx, cliEnv, "show interface | limit ", ifaceKeys...)
	if err != nil {
		return err
	}
	for _, key := range ifaceKeys {
		if !strings.Contains(afterIfaceLimit, key) {
			return fmt.Errorf("tab after `show interface | limit ` did not offer %q:\n%s", key, afterIfaceLimit)
		}
	}

	fmt.Println("OK")
	return nil
}
