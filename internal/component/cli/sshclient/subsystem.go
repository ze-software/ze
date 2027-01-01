// Design: docs/architecture/api/ipc_protocol.md -- ze-cli SSH subsystem client opener.
// Related: answer.go -- dialDaemonHeartbeat; client.go -- Credentials.
// Related: heartbeat_client.go -- announceClient and HeartbeatResponder
// Related: heartbeat_settings.go -- operatorHeartbeatSettings

package sshclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"

	"golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

// ErrCLISubsystemUnsupported indicates that the remote SSH server rejected the
// "ze-cli" subsystem request (e.g., an older daemon that only supports server
// PTY sessions via `ze ssh`).
var ErrCLISubsystemUnsupported = errors.New("ze-cli SSH subsystem is not supported by the daemon")

// OpenCLISubsystem dials the daemon with creds, announces that this client
// answers the heartbeats of a monitored commit, requests the "ze-cli" SSH
// subsystem, and returns the bidirectional stream alongside the owning
// *ssh.Client. A heartbeat option with a refused value is the error, before
// anything is dialed.
//
// Caller MUST close both the returned CLIChannel and *ssh.Client when
// finished, and MUST show CLIChannel.SettingsWarnings. On error, any partially
// opened channel or dialed client is closed before returning.
func OpenCLISubsystem(ctx context.Context, creds Credentials) (*CLIChannel, *ssh.Client, error) {
	heartbeat, warnings, err := operatorHeartbeatSettings()
	if err != nil {
		return nil, nil, err
	}
	client, responder, err := dialDaemonHeartbeat(ctx, creds)
	if err != nil {
		return nil, nil, &InteractiveDialError{cause: err}
	}
	if err := announceClient(ctx, client, heartbeat); err != nil {
		_ = client.Close() //nolint:errcheck // Cleanup dialed connection after a missing reply.
		return nil, nil, err
	}
	ch, err := openCLISubsystemOnClient(ctx, client)
	if err != nil {
		_ = client.Close() //nolint:errcheck // Cleanup dialed connection after subsystem open failure.
		if errors.Is(err, ErrCLISubsystemUnsupported) && creds.Host != "" {
			return nil, nil, unsupportedCLISubsystemError(net.JoinHostPort(creds.Host, creds.Port))
		}
		return nil, nil, err
	}
	ch.heartbeat = responder
	ch.settingsWarnings = warnings
	return ch, client, nil
}

// openCLISubsystemOnClient opens a "ze-cli" subsystem channel on an already
// authenticated *ssh.Client.
//
// Caller MUST close the returned CLIChannel when finished; closing it does not
// close client. The caller also sets its heartbeat.
func openCLISubsystemOnClient(ctx context.Context, client *ssh.Client) (*CLIChannel, error) {
	if client == nil {
		return nil, opererr.New(
			"SSH client connection is missing",
			"cannot open the ze-cli subsystem without an authenticated SSH connection",
			"ze ssh",
		)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	channel, requests, err := client.OpenChannel("session", nil)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("open SSH session channel: %w", ctxErr)
		}
		return nil, fmt.Errorf("open SSH session channel: %w", err)
	}

	done := make(chan struct{})
	go discardSubsystemRequests(requests, done)

	stopOnEnd := context.AfterFunc(ctx, func() {
		_ = channel.Close() //nolint:errcheck // Unblock SendRequest when ctx ends.
	})
	accepted, err := channel.SendRequest("subsystem", true, ssh.Marshal(struct{ Name string }{protocol.SubsystemName}))
	stopped := stopOnEnd()
	if err != nil {
		_ = channel.Close() //nolint:errcheck // Cleanup on subsystem request failure.
		<-done
		if !stopped {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, fmt.Errorf("request %s subsystem: %w", protocol.SubsystemName, ctxErr)
			}
		}
		return nil, fmt.Errorf("request %s subsystem: %w", protocol.SubsystemName, err)
	}
	if !stopped {
		_ = channel.Close() //nolint:errcheck // Context canceled as subsystem request completed.
		<-done
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("request %s subsystem: %w", protocol.SubsystemName, ctxErr)
		}
		return nil, fmt.Errorf("request %s subsystem: %w", protocol.SubsystemName, context.Canceled)
	}
	if !accepted {
		_ = channel.Close() //nolint:errcheck // Cleanup after subsystem rejection.
		<-done
		return nil, unsupportedCLISubsystemError("")
	}
	return &CLIChannel{Channel: channel, done: done}, nil
}

func discardSubsystemRequests(requests <-chan *ssh.Request, done chan struct{}) {
	defer close(done)
	ssh.DiscardRequests(requests)
}

func unsupportedCLISubsystemError(target string) error {
	fix := "ze ssh"
	showVer := `ze cli -c "show version"`
	var tb textbuf.Buffer
	if target != "" {
		fix = tb.Str("ze ssh --remote ").Str(target).String()
		tb.Reset()
		showVer = tb.Str("ze cli --remote ").Str(target).Str(` -c "show version"`).String()
		tb.Reset()
	}
	why := tb.Str("the router rejected the ze-cli subsystem request; it is running an older Ze release that renders the CLI on the server (this client is ze ").
		Str(version.Release()).
		Str("). Run '").
		Str(showVer).
		Str("' to check the router's release").
		String()
	return opererr.Wrap(
		ErrCLISubsystemUnsupported,
		"the remote daemon does not support the ze-cli SSH subsystem",
		why,
		fix,
	)
}

// CLIChannel is the stream of one "ze-cli" subsystem session, with what this
// client knows of the connection under it. Only OpenCLISubsystem builds one.
type CLIChannel struct {
	ssh.Channel
	closeOnce sync.Once
	closeErr  error
	done      chan struct{}

	heartbeat        *HeartbeatResponder
	settingsWarnings []*opererr.Error
}

// Heartbeat answers the heartbeats of the connection. It is never nil, and its
// State stays readable after the channel closes.
func (c *CLIChannel) Heartbeat() *HeartbeatResponder { return c.heartbeat }

// SettingsWarnings are the operator's own heartbeat settings that Ze could not
// use. It is empty when there are none.
func (c *CLIChannel) SettingsWarnings() []*opererr.Error { return c.settingsWarnings }

// Close closes the channel and waits for its request reader.
func (c *CLIChannel) Close() error {
	c.closeOnce.Do(func() {
		c.closeErr = c.Channel.Close()
		<-c.done
	})
	return c.closeErr
}
