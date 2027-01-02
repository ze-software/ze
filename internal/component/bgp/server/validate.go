// Design: docs/architecture/core-design.md — BGP server events and hooks
// Overview: event_dispatcher.go — EventDispatcher calls validation functions
// Related: peer_ready.go — whether a peer may start, where silence always means wait

package server

import (
	"context"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// OpenValidationError is returned by BroadcastValidateOpen when a plugin rejects an OPEN pair.
// Carries NOTIFICATION code/subcode so the engine can send the correct BGP NOTIFICATION
// without knowing the protocol-specific reason for rejection.
//
// Implements the NotifyCodes() interface used by session.go for error dispatch.
type OpenValidationError struct {
	NotifyCode    uint8  // BGP NOTIFICATION error code (e.g., 2 = OPEN Message Error)
	NotifySubcode uint8  // BGP NOTIFICATION error subcode (e.g., 11 = Role Mismatch)
	Reason        string // Human-readable reason for rejection
}

// Error returns a human-readable error message.
func (e *OpenValidationError) Error() string {
	if e.Reason != "" {
		return "open validation rejected: " + e.Reason
	}
	return "open validation rejected"
}

// NotifyCodes returns the NOTIFICATION code and subcode for this validation error.
// Used by session.go via interface assertion: interface{ NotifyCodes() (uint8, uint8) }.
func (e *OpenValidationError) NotifyCodes() (uint8, uint8) {
	return e.NotifyCode, e.NotifySubcode
}

// OpenValidationUnavailableError is returned by broadcastStampedValidateOpen when a plugin that
// holds per-peer OPEN policy for this peer could not be asked about it. It is a third
// state, and the two the engine had before it both read as consent: a nil return says
// every plugin holding policy accepted, and OpenValidationError says one of them looked
// at the OPEN and refused it.
//
// A plugin holds per-peer OPEN policy for a peer when it declared a capability for that
// peer alone rather than for every peer (plugin.InjectedCapability.PeerAddr) AND it
// registered a validate-open callback (PluginRegistration.WantsValidateOpen). The caller
// resolves both conditions in Server.PluginsWithPerPeerOpenPolicy
// (internal/component/plugin/server/server.go). bgp-role is the only plugin meeting them
// today: it declares the RFC 9234 Role capability for exactly the peers that carry role
// configuration (extractRoleCapabilities, internal/component/bgp/plugins/role/config.go),
// so this state is reached for a role-configured peer and for no other peer. bgp-gr and
// bgp-softver declare per-peer capabilities too and validate no OPEN, which is why the
// callback condition is not redundant.
type OpenValidationUnavailableError struct {
	Peer    string   // the peer whose OPEN nothing could validate
	Plugins []string // the plugins that held policy and did not answer, sorted
}

// Error names the peer and the silent plugins, because the operator has to repair the
// plugin rather than the peer's configuration.
func (e *OpenValidationUnavailableError) Error() string {
	var buf textbuf.Buffer
	buf.Reset().Str("open validation unavailable for peer ").Str(e.Peer).Str(": no answer from ")
	for i, name := range e.Plugins {
		if i > 0 {
			buf.Str(", ")
		}
		buf.Str(name)
	}
	return buf.String()
}

// NotifyCodes returns OPEN Message Error (2) with the Role Mismatch subcode (11).
//
// RFC 9234 Section 4.2: "If the Roles do not correspond, the BGP speaker MUST reject the
// connection using the Role Mismatch Notification (code 2, subcode 11)."
//
// A peer holding an unanswered per-peer OPEN policy is a peer whose Roles ze cannot
// confirm correspond, so ze rejects the connection rather than assume they do (owner
// decision, 2026-08-30). bgp-role is the only plugin that validates an OPEN today, and
// runOpenValidator (internal/component/bgp/reactor/session_open_validation.go) already
// sends this pair for a validator error that names no codes.
func (e *OpenValidationUnavailableError) NotifyCodes() (uint8, uint8) {
	return uint8(message.NotifyOpenMessage), message.NotifyOpenRoleMismatch
}

// remoteOpenAS returns the AS a plugin is told the peer's OPEN names: the AS the session
// judged it by, under the one rule (capability.OpenPeerAS), with localASN4 read from the
// OPEN ze sent.
//
// openMessageToRPC's own ASN read is right only for ze's OPEN, whose ASN4 field buildOpen
// sets. UnpackOpen never sets it on a received OPEN, so for the remote that read answered
// My AS, and a four-octet peer reached every OPEN validator as AS 23456 (AS_TRANS).
func remoteOpenAS(localOpen, remoteOpen *message.Open) (uint32, error) {
	localCaps, err := capability.ParseFromOptionalParams(localOpen.OptionalParams, localOpen.ExtendedParams)
	if err != nil {
		return 0, fmt.Errorf("local OPEN capabilities: %w", err)
	}
	remoteCaps, err := capability.ParseFromOptionalParams(remoteOpen.OptionalParams, remoteOpen.ExtendedParams)
	if err != nil {
		return 0, fmt.Errorf("OPEN capabilities: %w", err)
	}
	// RFC 6793 Section 4.1
	return capability.OpenPeerAS(remoteOpen.MyAS, remoteCaps, capability.AdvertisesASN4(localCaps)), nil
}

// openMessageToRPC converts a message.Open to rpc.ValidateOpenMessage for plugin IPC.
// Extracts capabilities as raw {code, hex} pairs from the OptionalParams TLV structure.
// An OPEN whose Optional Parameters do not frame is an error, never an empty
// capability list a policy plugin would judge as the peer's.
func openMessageToRPC(open *message.Open) (rpc.ValidateOpenMessage, error) {
	asn := uint32(open.MyAS)
	if open.ASN4 > 0 {
		asn = open.ASN4
	}

	// Convert BGP Identifier (uint32) to dotted IP string
	var ridBuf textbuf.Buffer
	routerID := ridBuf.Reset().Uint(uint64((open.BGPIdentifier >> 24) & 0xFF)).Byte('.').Uint(uint64((open.BGPIdentifier >> 16) & 0xFF)).Byte('.').Uint(uint64((open.BGPIdentifier >> 8) & 0xFF)).Byte('.').Uint(uint64(open.BGPIdentifier & 0xFF)).String()

	msg := rpc.ValidateOpenMessage{
		ASN:      asn,
		RouterID: routerID,
		HoldTime: open.HoldTime,
	}

	// RFC 9072 Section 2: the OPEN's own framing decides the Parameter Length width.
	caps, err := extractCapabilitiesFromOptParams(open.OptionalParams, open.ExtendedParams)
	if err != nil {
		return rpc.ValidateOpenMessage{}, err
	}
	msg.Capabilities = caps
	return msg, nil
}

// extractCapabilitiesFromOptParams extracts raw capability {code, hex} pairs
// from the BGP OPEN OptionalParams field, framed as extended says
// (message.Open.ExtendedParams).
// Does NOT parse capability values — just extracts code and raw value bytes.
// A parameter that runs past the field is an error (capability.ErrShortRead); a
// capability TLV that runs past its parameter ends that parameter's list.
func extractCapabilitiesFromOptParams(optParams []byte, extended bool) ([]rpc.ValidateOpenCapability, error) {
	var caps []rpc.ValidateOpenCapability
	err := capability.WalkOptionalParams(optParams, extended, func(paramType uint8, paramData []byte) error {
		// Type 2 = Capabilities Optional Parameter (RFC 3392/5492)
		if paramType != 2 {
			return nil
		}

		// Parse capability TLVs within this parameter
		capOffset := 0
		for capOffset < len(paramData) {
			if capOffset+2 > len(paramData) {
				break
			}

			capCode := paramData[capOffset]
			capLen := int(paramData[capOffset+1])
			capOffset += 2

			if capOffset+capLen > len(paramData) {
				break
			}

			capValue := paramData[capOffset : capOffset+capLen]
			capOffset += capLen

			caps = append(caps, rpc.ValidateOpenCapability{
				Code: capCode,
				Hex:  hex.EncodeToString(capValue),
			})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("OPEN optional parameters: %w", err)
	}
	return caps, nil
}

// validateOpenTimeout is the timeout for a single validate-open RPC call.
const validateOpenTimeout = 5 * time.Second

// broadcastStampedValidateOpen validates OPEN messages via all plugins that declared WantsValidateOpen.
// local and remote are *message.Open passed as any from the generic hook.
// Iterates processes, sends validate-open RPC, fails fast on first rejection.
//
// group is the peer's enclosing group, empty for a peer that stands alone. A
// peer created from a dynamic group's template shares no other identity with
// the operator's config document. A plugin that keys per-peer policy on that
// document resolves such a peer through the group or not at all
// (rpc.ValidateOpenInput).
//
// generation is the newest forward generation the reactor had issued when it
// read this OPEN (rpc.ValidateOpenInput.Generation): it orders the OPEN
// against the peer's state events, which a plugin receives on another loop.
// provisional asks validators to check an unselected connection without
// publishing learned peer state; selection repeats the retained pair with false.
//
// policyPlugins names the plugins that declared a capability for THIS peer alone, which
// the reactor resolved from the same declarations it injected into the local OPEN
// (openPolicyPlugins, internal/component/bgp/reactor/peer.go). Each of them owes an
// answer, and one that does not give it refuses the OPEN rather than passing for
// consent: see OpenValidationUnavailableError.
func broadcastStampedValidateOpen(s *pluginserver.Server, peerAddr, group string, generation uint64, provisional bool, policyPlugins []string, local, remote any) error {
	localOpen, ok := local.(*message.Open)
	if !ok {
		return fmt.Errorf("broadcastStampedValidateOpen: local not *message.Open: %T", local)
	}

	remoteOpen, ok := remote.(*message.Open)
	if !ok {
		return fmt.Errorf("broadcastStampedValidateOpen: remote not *message.Open: %T", remote)
	}

	// A plugin is struck off as it answers, so what is left at the end is per-peer
	// policy that nothing evaluated.
	pending := make(map[string]bool, len(policyPlugins))
	for _, name := range policyPlugins {
		pending[name] = true
	}

	// A nil process manager means the plugin phase never ran (Server.runPluginPhase
	// performs the single procManager.Store), so no plugin declared a capability and
	// pending is empty. The unanswered check below still governs this exit: it is the
	// one place that decides what an unasked policy means.
	if pm := s.ProcessManager(); pm != nil {
		input, err := validateOpenInput(peerAddr, group, generation, localOpen, remoteOpen)
		if err != nil {
			return fmt.Errorf("broadcastStampedValidateOpen: %w", err)
		}
		input.Provisional = provisional

		if err := askOpenValidators(s.Context(), pm.RunningProcesses(), input, pending); err != nil {
			return err
		}
	}

	return unansweredOpenValidation(peerAddr, pending)
}

// validateOpenInput is the validate-open request for one OPEN pair. An OPEN whose
// capabilities do not frame is an error that names the side.
func validateOpenInput(peerAddr, group string, generation uint64, localOpen, remoteOpen *message.Open) (*rpc.ValidateOpenInput, error) {
	localMsg, err := openMessageToRPC(localOpen)
	if err != nil {
		return nil, fmt.Errorf("local %w", err)
	}
	remoteMsg, err := openMessageToRPC(remoteOpen)
	if err != nil {
		return nil, fmt.Errorf("remote %w", err)
	}
	// RFC 6793 Section 4.1
	remoteMsg.ASN, err = remoteOpenAS(localOpen, remoteOpen)
	if err != nil {
		return nil, fmt.Errorf("remote %w", err)
	}
	return &rpc.ValidateOpenInput{
		Peer:       peerAddr,
		Group:      group,
		Generation: generation,
		Local:      localMsg,
		Remote:     remoteMsg,
	}, nil
}

// RepeatedOpen is the OPEN pair of a session that is up, as the plugins were
// first asked about it. Generation MUST be the one of that first request: the
// removal of the peer is ordered against it (rpc.ValidateOpenInput.Generation).
type RepeatedOpen struct {
	NetworkInstance string
	Peer            string
	Group           string
	Generation      uint64
	Local           *message.Open
	Remote          *message.Open
}

// RepeatValidateOpen gives proc alone the OPEN pair of a session that came up
// before proc started, and returns its answer. The caller owns what a refusal
// means: the session is up, so it MUST NOT end it. The wait is validateOpenTimeout
// at most, and no answer is an error.
func RepeatValidateOpen(ctx context.Context, proc *process.Process, open RepeatedOpen) (*rpc.ValidateOpenOutput, error) {
	input, err := validateOpenInput(open.Peer, open.Group, open.Generation, open.Local, open.Remote)
	if err != nil {
		return nil, fmt.Errorf("OPEN of peer %s: %w", open.Peer, err)
	}
	input.NetworkInstance = open.NetworkInstance
	input.Repeated = true

	conn := proc.Conn()
	if conn == nil {
		return nil, fmt.Errorf("OPEN of peer %s: the plugin has no connection", open.Peer)
	}
	callCtx, cancel := context.WithTimeout(ctx, validateOpenTimeout)
	defer cancel()
	output, err := conn.SendValidateOpen(callCtx, input)
	if err != nil {
		return nil, fmt.Errorf("OPEN of peer %s: no answer: %w", open.Peer, err)
	}
	return output, nil
}

// askOpenValidators sends the validate-open RPC to every running process that
// registered the callback, and strikes the plugin off pending when it answers.
// Callers supply pm.RunningProcesses() so a replacement still in its handshake
// is skipped and remains in pending. It returns the first rejection, and nil
// when no plugin refused the OPEN.
//
// A plugin that could not be asked stays in pending. Skipping it here is correct: the
// engine cannot make a plugin answer, and the caller owns what an unanswered policy
// means for the session.
func askOpenValidators(ctx context.Context, procs []*process.Process, input *rpc.ValidateOpenInput, pending map[string]bool) error {
	for _, proc := range procs {
		reg := proc.Registration()
		if reg == nil || !reg.WantsValidateOpen {
			continue
		}

		conn := proc.Conn()
		if conn == nil {
			logger().Warn("validate-open not sent: plugin has no connection",
				"plugin", proc.Name(), "peer", input.Peer,
				"code", CodeDoctorBGPOpenValidationUnavailable, "fix", OpenValidationUnavailableFix)
			continue
		}

		callCtx, cancel := context.WithTimeout(ctx, validateOpenTimeout)
		output, err := conn.SendValidateOpen(callCtx, input)
		cancel()

		if err != nil {
			logger().Warn("validate-open RPC failed", "plugin", proc.Name(), "peer", input.Peer, "error", err,
				"code", CodeDoctorBGPOpenValidationUnavailable, "fix", OpenValidationUnavailableFix)
			continue
		}

		delete(pending, proc.Name())

		if !output.Accept {
			return openRefusal(output)
		}
	}

	return nil
}

// openRefusal is the error for an answer that refuses an OPEN. A plugin that names
// an Error Code keeps it and its subcode, Cease included: a refusal by policy is
// the plugin's decision. A subcode without a code is not sent, because each Error
// Code numbers its own subcodes, so alone it names nothing.
func openRefusal(output *rpc.ValidateOpenOutput) *OpenValidationError {
	refusal := &OpenValidationError{
		NotifyCode:    output.NotifyCode,
		NotifySubcode: output.NotifySubcode,
		Reason:        output.Reason,
	}
	if output.NotifyCode == 0 {
		// RFC 4271 Section 6.2: "All errors detected while processing the OPEN message
		// MUST be indicated by sending the NOTIFICATION message with the Error Code
		// OPEN Message Error."
		refusal.NotifyCode = uint8(message.NotifyOpenMessage)
		// RFC 4271 Section 6: "If no Error Subcode is specified, then a zero MUST be used."
		refusal.NotifySubcode = 0
	}
	return refusal
}

// unansweredOpenValidation reports the plugins that held per-peer OPEN policy for this
// peer and did not answer, and nil when every one of them did.
//
// RFC 9234 Section 4.2: "If the Roles do not correspond, the BGP speaker MUST reject the
// connection using the Role Mismatch Notification (code 2, subcode 11)."
//
// Returning nil for an unanswered policy establishes the session with the RFC 9234
// Section 5 route-leak guard silently absent, which is a failure reported as consent
// (ai/rules/principles.md). A peer with no per-peer declaration has no policy to leave
// unanswered, so it keeps the behavior it had before this check existed.
func unansweredOpenValidation(peerAddr string, pending map[string]bool) error {
	if len(pending) == 0 {
		return nil
	}

	return &OpenValidationUnavailableError{
		Peer:    peerAddr,
		Plugins: slices.Sorted(maps.Keys(pending)),
	}
}
