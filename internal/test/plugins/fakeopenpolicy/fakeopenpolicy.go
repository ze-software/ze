// Design: docs/architecture/api/process-protocol.md -- per-peer OPEN-policy lifecycle test plugin
// Related: register.go -- compiled-in registration for internal and forked test modes
//
// Package fakeopenpolicy provides a test-only BGP OPEN-policy plugin that
// declares failure-policy ignore, advertises a per-peer RFC 9234 Role
// capability (code 9, local Provider = 0x00) for targetPeerAddr at Stage 3,
// validates incoming OPENs (WantsValidateOpen: true) expecting Customer (0x03),
// and serves status/exit commands so functional tests can retire generation 1
// deterministically and restart generation 2 in both internal and forked modes.
package fakeopenpolicy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// Name is the plugin's registry name.
	Name = "fake-open-policy"

	// StatusCommand reports the active generation token.
	StatusCommand = "show test open-policy status"

	// ExitCommand ends the current generation after answering the caller.
	ExitCommand = "request test open-policy exit"

	// TargetPeerAddr is the peer address for which this plugin declares its
	// per-peer RFC 9234 Role capability.
	TargetPeerAddr = "127.0.0.2"

	// RFC 9234 Section 4.1: BGP Role Capability code 9; Provider = 0x00, Customer = 0x03.
	roleCapCode       = 9
	localRoleHex      = "00"
	expectedRemoteHex = "03"

	// RFC 9234 Section 4.2: OPEN Message Error (2), Role Mismatch (11).
	notifyOpenMessage  = 2
	notifyRoleMismatch = 11

	generationKey    = "generation"
	generationToken  = "open-policy-"
	generationMarker = "fake-open-policy.generation"
	messageKey       = "message"

	// exitDelay gives the socket transport time to flush the exit command's
	// response line before the run context cancels and closes the connection.
	exitDelay = 100 * time.Millisecond
)

var (
	errUnknownTestCommand = errors.New("fake-open-policy: unknown command")
	markerMu              sync.Mutex
)

// commandDecls names the commands this plugin serves. Both registry.Registration
// in register.go and sdk.Registration in runPlugin call this single function so
// compiled-in metadata and Stage 1 declarations cannot drift.
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{Name: StatusCommand},
		{Name: ExitCommand},
	}
}

// extractCapabilities declares the per-peer RFC 9234 Role capability (code 9,
// local Provider = 0x00) for TargetPeerAddr at Stage 3.
func extractCapabilities([]sdk.ConfigSection) (sdk.CapabilityDeclaration, error) {
	return sdk.CapabilityDeclaration{
		Capabilities: []sdk.CapabilityDecl{{
			Code:     roleCapCode,
			Encoding: sdk.CapEncodingHex,
			Payload:  localRoleHex,
			Peers:    []string{TargetPeerAddr},
		}},
	}, nil
}

// validateOpen accepts a peer OPEN carrying RFC 9234 Role capability Customer
// (0x03) and rejects every other OPEN with Role Mismatch (2/11).
func validateOpen(input *sdk.ValidateOpenInput) *sdk.ValidateOpenOutput {
	if input == nil {
		return &sdk.ValidateOpenOutput{
			Accept:        false,
			NotifyCode:    notifyOpenMessage,
			NotifySubcode: notifyRoleMismatch,
			Reason:        "fake-open-policy: missing validate-open input",
		}
	}
	for _, cap := range input.Remote.Capabilities {
		if cap.Code != roleCapCode {
			continue
		}
		if strings.EqualFold(cap.Hex, expectedRemoteHex) {
			return &sdk.ValidateOpenOutput{Accept: true}
		}
		return &sdk.ValidateOpenOutput{
			Accept:        false,
			NotifyCode:    notifyOpenMessage,
			NotifySubcode: notifyRoleMismatch,
			Reason:        "fake-open-policy: remote role hex " + cap.Hex + " does not match expected Customer (" + expectedRemoteHex + ")",
		}
	}
	return &sdk.ValidateOpenOutput{
		Accept:        false,
		NotifyCode:    notifyOpenMessage,
		NotifySubcode: notifyRoleMismatch,
		Reason:        "fake-open-policy: remote OPEN omitted Role capability (code 9)",
	}
}

// nextGeneration appends one byte to the working-directory marker file and
// returns the 1-based generation number.
func nextGeneration() (int, error) {
	markerMu.Lock()
	defer markerMu.Unlock()

	previous, err := os.ReadFile(generationMarker)
	if err != nil {
		if !os.IsNotExist(err) {
			return 0, fmt.Errorf("read %s: %w", generationMarker, err)
		}
		previous = nil
	}
	next := len(previous) + 1
	if err := os.WriteFile(generationMarker, append(previous, 'x'), 0o600); err != nil {
		return 0, fmt.Errorf("write %s: %w", generationMarker, err)
	}
	return next, nil
}

// commandHandler serves status and exit requests for one generation. Safe for
// concurrent use.
type commandHandler struct {
	generation func() (int, error)
	trigger    func()
}

func (h *commandHandler) dispatch(_, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
	switch command {
	case StatusCommand:
		count, err := h.generation()
		if err != nil {
			return rpc.StatusError, nil, err
		}
		var token textbuf.Buffer
		token.Str(generationToken).Int(int64(count))
		return rpc.StatusDone, map[string]any{generationKey: token.String()}, nil
	case ExitCommand:
		count, err := h.generation()
		if err != nil {
			return rpc.StatusError, nil, err
		}
		h.trigger()
		var msg textbuf.Buffer
		msg.Str("open-policy generation ").Int(int64(count)).Str(" exiting")
		return rpc.StatusDone, map[string]any{messageKey: msg.String()}, nil
	default:
		return rpc.StatusError, nil, fmt.Errorf("%w: %s", errUnknownTestCommand, command)
	}
}

// runPlugin is the engine-mode entry point for both internal and forked runs.
func runPlugin(conn net.Conn) int {
	p := sdk.NewWithConn(Name, conn)
	defer p.Close() //nolint:errcheck // test plugin teardown

	signaled, cancelSignals := sdk.SignalContext()
	defer cancelSignals()
	ctx, stop := context.WithCancel(signaled)
	defer stop()

	var (
		exitOnce  sync.Once
		timerMu   sync.Mutex
		exitTimer *time.Timer
	)
	defer func() {
		timerMu.Lock()
		if exitTimer != nil {
			exitTimer.Stop()
		}
		timerMu.Unlock()
	}()

	triggerExit := func() {
		exitOnce.Do(func() {
			timerMu.Lock()
			exitTimer = time.AfterFunc(exitDelay, stop)
			timerMu.Unlock()
		})
	}

	p.DeclareCapabilitiesFrom(extractCapabilities)
	p.OnValidateOpen(validateOpen)

	handler := &commandHandler{
		generation: sync.OnceValues(nextGeneration),
		trigger:    triggerExit,
	}
	p.OnExecuteCommand(handler.dispatch)

	if err := p.Run(ctx, &sdk.Registration{
		FailurePolicy: sdk.FailureIgnore,
		Commands:      commandDecls(),
	}); err != nil {
		return 1
	}
	return 0
}
