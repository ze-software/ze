// Design: docs/architecture/core-design.md -- RFC 8654 OPEN size ceiling, per-peer startup isolation, and replay fence release diagnostics
// RFC: standards/rfc/short/rfc8654.md -- Section 4 & Section 6 (4096-octet OPEN message ceiling)
// Related: session_negotiate.go -- buildOpenMessage enforces the 4096-octet ceiling
// Related: peer.go -- holdOpenTooLarge and replay fence release
package reactor

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// CodeDoctorBGPOpenTooLarge identifies a peer whose OPEN message exceeds the
	// RFC 8654 Section 6 4096-octet ceiling and was left unstarted at startup.
	CodeDoctorBGPOpenTooLarge = "doctor-bgp-open-too-large"

	// CodeDoctorBGPReplayFenceReleased identifies a peer whose live-forward replay
	// fence was lowered because an owning plugin exited, was removed, or timed out.
	CodeDoctorBGPReplayFenceReleased = "doctor-bgp-replay-fence-released"
)

// ErrOpenTooLarge is the sentinel cause of OpenTooLargeError when an OPEN
// message exceeds the RFC 8654 Section 6 4096-octet limit.
var ErrOpenTooLarge = errors.New("BGP OPEN message exceeds RFC 8654 4096-octet limit")

// OpenTooLargeError reports that a peer's OPEN message exceeds the 4096-octet
// RFC 8654 Section 6 ceiling before serialization or transmission.
type OpenTooLargeError struct {
	Peer         string
	Owner        string
	Size         int
	Limit        int
	Capabilities []string
	Fix          string
}

// Error names the peer, the exact OPEN size against the 4096-octet limit, the
// offending capability set, and the operator fix.
func (e *OpenTooLargeError) Error() string {
	var b textbuf.Buffer
	if e.Owner != "" {
		b.Str(e.Owner).Str(": ")
	} else if e.Peer != "" {
		b.Str("peer ").Str(e.Peer).Str(": ")
	}
	b.Str("BGP OPEN message is ").Int(int64(e.Size)).
		Str(" octets, exceeding the RFC 8654 Section 6 limit of ").Int(int64(e.Limit)).
		Str(" octets (").Int(int64(len(e.Capabilities))).Str(" capabilities")
	if len(e.Capabilities) > 0 {
		b.Str(": ").Str(summarizeCapabilitySet(e.Capabilities))
	}
	b.Str(")")
	if e.Fix != "" {
		b.Str("; ").Str(e.Fix)
	}
	return b.String()
}

// Unwrap matches ErrOpenTooLarge via errors.Is.
func (e *OpenTooLargeError) Unwrap() error { return ErrOpenTooLarge }

const maxNamedOpenCapabilities = 8

func summarizeCapabilitySet(names []string) string {
	if len(names) <= maxNamedOpenCapabilities {
		return strings.Join(names, ", ")
	}
	var b textbuf.Buffer
	b.Str(strings.Join(names[:maxNamedOpenCapabilities], ", ")).
		Str(", and ").Int(int64(len(names) - maxNamedOpenCapabilities)).Str(" more")
	return b.String()
}

func describeCapability(c capability.Capability) string {
	var b textbuf.Buffer
	b.Str(c.Code().String()).Byte('[').Int(int64(c.Len())).Str("B]")
	return b.String()
}

func newOpenTooLargeError(settings *PeerSettings, openLen int, caps []capability.Capability) *OpenTooLargeError {
	capNames := make([]string, len(caps))
	for i, c := range caps {
		capNames[i] = describeCapability(c)
	}
	var peerAddr, owner, fix string
	if settings != nil {
		if settings.Address.IsValid() {
			peerAddr = settings.Address.String()
		}
		owner = peerListenOwner(settings)
	}
	if owner == "" {
		fix = "reduce configured or plugin-declared capabilities so the OPEN message fits within 4096 octets, then commit"
	} else {
		fix = "reduce configured or plugin-declared capabilities on " + owner + " so the OPEN message fits within 4096 octets, then commit"
	}
	return &OpenTooLargeError{
		Peer:         peerAddr,
		Owner:        owner,
		Size:         openLen,
		Limit:        message.MaxMsgLen,
		Capabilities: capNames,
		Fix:          fix,
	}
}

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  CodeDoctorBGPOpenTooLarge,
		Title: "BGP peer OPEN message exceeds 4096 octets",
		Description: "RFC 8654 Section 6 caps BGP OPEN messages at 4096 octets even when Extended Message is enabled. " +
			"The affected peer was left unstarted while the rest of the BGP engine remained in service. " +
			"Reduce the configured or plugin-declared capabilities on the named peer and commit; Ze retries the held peer without restarting established peers.",
		Examples: []string{exampleShowDoctor, exampleShowBGPPeerList, "ze show diagnostic " + CodeDoctorBGPOpenTooLarge},
	}); err != nil {
		panic("BUG: reactor: open-too-large doctor code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorBGPOpenTooLarge}); err != nil {
		panic("BUG: reactor: open-too-large event code registration failed: " + err.Error())
	}
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  CodeDoctorBGPReplayFenceReleased,
		Title: "BGP peer replay fence released without owner completion report",
		Description: "A plugin owning this peer's initial-update replay fence exited, was removed by reload, or did not report readiness and sent no first route for 150 seconds. " +
			"Ze lowered the replay fence, so the End-of-RIB and the later changes that waited for that plugin leave, and the peer can miss routes. " +
			"Inspect the named plugin, then reset the peer session to have its routes sent again.",
		Examples: []string{exampleShowDoctor, exampleShowBGPPeerList, "ze show diagnostic " + CodeDoctorBGPReplayFenceReleased},
	}); err != nil {
		panic("BUG: reactor: replay-fence-released doctor code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorBGPReplayFenceReleased}); err != nil {
		panic("BUG: reactor: replay-fence-released event code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name:         "bgp-open-size",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        737,
		Component:    reportSourceBGP,
		Dependencies: []string{doctorDepBGPReactor},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{CodeDoctorBGPOpenTooLarge},
		Check:        bgpOpenSizeDiagnostics,
	}); err != nil {
		panic("BUG: reactor: bgp-open-size doctor check registration failed: " + err.Error())
	}
	if err := pluginserver.RegisterConfigPreparation("bgp-open-size-retry", prepareOpenSizeRetry); err != nil {
		panic("BUG: reactor: bgp-open-size-retry preparation registration failed: " + err.Error())
	}
}

// bgpOpenSizeDiagnostics reports every live reactor peer currently held
// unstarted because its OPEN message exceeds the RFC 8654 4096-octet ceiling.
func bgpOpenSizeDiagnostics(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	doctorReactors.mu.Lock()
	running := slices.Clone(doctorReactors.running)
	doctorReactors.mu.Unlock()

	var findings []diagnostic.Diagnostic
	for _, r := range running {
		findings = append(findings, r.openSizeDiagnostics()...)
	}
	return findings
}

func (r *Reactor) openSizeDiagnostics() []diagnostic.Diagnostic {
	r.mu.RLock()
	peers := make([]*Peer, 0, len(r.peers))
	for _, peer := range r.peers {
		peers = append(peers, peer)
	}
	r.mu.RUnlock()

	var findings []diagnostic.Diagnostic
	for _, peer := range peers {
		refusal := peer.openTooLargeRefusal()
		if refusal == nil {
			continue
		}
		var msg textbuf.Buffer
		msg.Str("BGP peer ").Str(peer.peerAddrLabel()).Str(" is not started: ").Str(refusal.Error())
		findings = append(findings, diagnostic.Diagnostic{
			Code:     CodeDoctorBGPOpenTooLarge,
			Severity: diagnostic.SeverityError,
			Message:  msg.String(),
			Fix:      refusal.Fix,
		})
	}
	slices.SortFunc(findings, func(a, b diagnostic.Diagnostic) int {
		return strings.Compare(a.Message, b.Message)
	})
	return findings
}

type openSizeRetryCandidate struct {
	reactor *Reactor
}

func prepareOpenSizeRetry(server *pluginserver.Server, _ context.Context, _ map[string]any, _ uint64) (pluginserver.ConfigPreparation, error) {
	adapter, _ := server.Reactor().(*reactorAPIAdapter)
	if adapter == nil {
		return nil, nil //nolint:nilnil // No BGP reactor owns this reload.
	}
	if adapter.r == nil {
		return nil, nil //nolint:nilnil // No BGP reactor owns this reload.
	}
	if !adapter.r.hasHeldOpenSizePeers() {
		return nil, nil //nolint:nilnil // No peer is held on an oversized OPEN.
	}
	return &openSizeRetryCandidate{reactor: adapter.r}, nil
}

func (c *openSizeRetryCandidate) Complete(_ context.Context, accepted bool) error {
	if !accepted {
		return nil
	}
	if c.reactor == nil {
		return nil
	}
	c.reactor.retryHeldOpenSizePeers()
	return nil
}

func (r *Reactor) hasHeldOpenSizePeers() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if !r.running {
		return false
	}
	if r.stopping {
		return false
	}
	for _, peer := range r.peers {
		if peer.openTooLargeRefusal() != nil {
			return true
		}
	}
	return false
}

// retryHeldOpenSizePeers re-evaluates every peer held at startup for an
// oversized OPEN after an accepted corrective commit, starting each peer whose
// OPEN now fits within 4096 octets without disturbing established peers.
func (r *Reactor) retryHeldOpenSizePeers() {
	r.mu.RLock()
	if !r.running {
		r.mu.RUnlock()
		return
	}
	if r.stopping {
		r.mu.RUnlock()
		return
	}
	if !r.peersStarted {
		r.mu.RUnlock()
		return
	}
	var held []*Peer
	for _, peer := range r.peers {
		if peer.openTooLargeRefusal() != nil {
			held = append(held, peer)
		}
	}
	ctx := r.ctx
	r.mu.RUnlock()

	for _, peer := range held {
		if openErr := peer.checkOpenSize(); openErr != nil {
			peer.openTooLarge.Store(openErr)
			continue
		}
		peer.clearOpenTooLarge()
		r.mu.RLock()
		stillPresent := r.peers[peer.Settings().PeerKey()] == peer && r.running && !r.stopping && r.peersStarted
		r.mu.RUnlock()
		if !stillPresent {
			continue
		}
		peer.StartWithContext(ctx)
		reactorLogger().Info("retrying BGP peer previously held for oversized OPEN",
			"peer", peer.peerAddrLabel(), "owner", peerListenOwner(peer.Settings()))
	}
}

// startPeerOrHoldOpenTooLarge checks that peer's OPEN fits within the RFC 8654
// 4096-octet ceiling before starting it. If oversized, only this peer is left
// unstarted with a declared doctor code while healthy peers start normally.
func (r *Reactor) startPeerOrHoldOpenTooLarge(peer *Peer) {
	if openErr := peer.checkOpenSize(); openErr != nil {
		peer.holdOpenTooLarge(openErr)
		return
	}
	peer.clearOpenTooLarge()
	peer.StartWithContext(r.ctx)
}

// validateConfigOpenSizes verifies that every peer and dynamic group template
// in a candidate configuration fits within 4096 octets from its configured
// capabilities alone (used by VerifyConfig before plugin capabilities stage).
func validateConfigOpenSizes(loaded loadedConfig) error {
	for _, ps := range loaded.peers {
		if err := ValidatePeerOpenSize(ps); err != nil {
			return err
		}
	}
	if loaded.groups.read {
		for _, g := range loaded.groups.groups {
			if g == nil {
				continue
			}
			if g.Settings == nil {
				continue
			}
			if err := ValidatePeerOpenSize(g.Settings); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateCandidateOpenSizes verifies that every candidate peer's OPEN fits
// within 4096 octets (accounting for live plugin-declared capabilities).
func (r *Reactor) validateCandidateOpenSizes(peers []*PeerSettings) error {
	for _, ps := range peers {
		if err := r.validateCandidatePeerOpenSize(ps); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reactor) validateCandidatePeerOpenSize(settings *PeerSettings) error {
	if settings == nil {
		return nil
	}
	var plugins pluginCapabilitySnapshot
	if r != nil {
		var injected []plugin.InjectedCapability
		switch {
		case r.pluginCapabilitySeam != nil:
			injected = r.pluginCapabilitySeam(capabilitySelectors(settings)...)
		case r.api != nil:
			injected = r.api.GetPluginCapabilitiesForSelectorsInInstance(settings.NetworkInstance, capabilitySelectors(settings)...)
		}
		if len(injected) > 0 {
			caps := make([]capability.Capability, len(injected))
			for i, ic := range injected {
				caps[i] = capability.NewPlugin(ic.Code, ic.Value)
			}
			plugins = pluginCapabilitySnapshot{
				declarations: pluginDeclarationIndex(injected),
				capabilities: caps,
			}
		}
	}
	var familiesGetter func() []string
	if r != nil && r.api != nil && settings.Address.IsValid() {
		addr := settings.Address.String()
		familiesGetter = func() []string {
			g := r.DeliveryGraph()
			if g == nil {
				return nil
			}
			return r.api.DecodeFamiliesForPlugins(g.ProcessListForPeerInInstance(settings.NetworkInstance, addr))
		}
	}
	_, err := buildOpenMessage(settings, settings.Capabilities, familiesGetter, nil, plugins)
	return err
}
