// Design: docs/architecture/api/commands.md — the payload keys the peer handlers answer with
// Overview: peer.go — the handlers that write these keys

package peer

import (
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
)

// The keys these handlers write into a response, and the same keys the column
// orders and address-field lists in peer.go, health.go and summary.go declare.
//
// Each one is named in two places at least: the declaration that publishes it,
// and the row builder that writes it. The renderer pairs the two by exact
// spelling (commandRegistry.lookup in
// internal/component/command/column_order.go), so a typo in either spelling is
// SILENT -- the column stops being ordered, or `| resolve` stops finding the
// address, and nothing reports it. Naming the key once removes that pairing
// from the reader's hands.
//
// The keys NOT named here are written in one or two places, where a reader
// sees every spelling at once and a name removes no pairing. Two vocabularies
// stay literal for a stronger reason than that, and MUST NOT be folded in even
// though they spell the same words: the `| summary` view name
// in peer.go is what an OPERATOR types, and the path segments in
// prefix_update.go name YANG schema nodes.
const (
	// The peer address on every peer row ("address"), and the key the
	// lifecycle commands (`create bgp peer`, `request peer ... teardown`,
	// flush, pause, resume) answer the peer's address under ("peer"). A peer
	// row names the configured peer under fieldName and holds no "peer" field
	// (docs/architecture/api/commands.md, Design decisions, the second
	// 2026-12-14 row).
	fieldAddress = "address"
	fieldPeer    = "peer"

	// The rows themselves, under the key every multi-peer answer holds them in.
	fieldPeers = "peers"

	// The NOTIFICATION error subcode: the last one a peer saw, or the one
	// teardown and notify sent.
	fieldSubcode = "subcode"

	// What the session IS: who configured it, what it negotiated, how long it
	// has been up.
	fieldName                = "name"
	fieldHostname            = "hostname"
	fieldDomain              = "domain"
	fieldDescription         = "description"
	fieldGroup               = "group"
	fieldState               = "state"
	fieldPeerState           = "peer-state"
	fieldStateReason         = "state-reason"
	fieldReasonDetail        = "reason-detail"
	fieldNextRetry           = "next-retry"
	fieldBFDSubState         = "bfd-sub-state"
	fieldUptime              = "uptime"
	fieldRemoteAS            = "remote-as"
	fieldLocalAS             = "local-as"
	fieldRouterID            = "router-id"
	fieldPeerType            = "peer-type"
	fieldNegotiationComplete = "negotiation-complete"

	// What the session has CARRIED, as cumulative counters.
	fieldUpdatesReceived    = "updates-received"
	fieldUpdatesSent        = "updates-sent"
	fieldKeepalivesReceived = "keepalives-received"
	fieldKeepalivesSent     = "keepalives-sent"
	fieldEORReceived        = "eor-received"
	fieldEORSent            = "eor-sent"
	fieldConnectionsDropped = "connections-dropped"
	// fieldConnectionsEstablished, fieldConnect and fieldAccept name the
	// session counters and the connection direction leaves (`connection remote
	// connect`, `connection local accept`), in the tree and in the answer.
	fieldConnectionsEstablished = "connections-established"
	fieldConnect                = "connect"
	fieldAccept                 = "accept"

	// What a lifecycle command DID, in the operator's own words. `create bgp
	// peer`, `delete bgp peer` and `update bgp peer prefix` each answer under
	// this key, so an operator reading one reads all three the same way.
	fieldMessage = "message"

	// The same counters divided by uptime, which `| statistics` answers beside
	// them.
	fieldRateUpdatesReceived    = "rate-updates-received"
	fieldRateUpdatesSent        = "rate-updates-sent"
	fieldRateKeepalivesReceived = "rate-keepalives-received"
	fieldRateKeepalivesSent     = "rate-keepalives-sent"

	// The operation a request handler ran, echoed back so the operator reads
	// what happened rather than inferring it from an empty answer.
	fieldAction = "action"
)

// addPeerStateFields writes the same state and reason snapshot on each command
// that displays a peer. Optional fields are absent when the reason has no
// detail or scheduled retry.
func addPeerStateFields(row map[string]any, p *plugin.PeerInfo) {
	state := p.FSMState.LowerString()
	if state == "" {
		state = fsmstate.Idle.LowerString()
	}
	row[fieldState] = state
	row[fieldPeerState] = p.State.String()
	reason := p.StateReason
	if reason == plugin.PeerStateReasonUnspecified {
		reason = plugin.PeerStateReasonNone
	}
	row[fieldStateReason] = reason.String()
	if p.ReasonDetail != "" {
		row[fieldReasonDetail] = p.ReasonDetail
	}
	if !p.NextRetry.IsZero() {
		row[fieldNextRetry] = p.NextRetry.UTC().Format(time.RFC3339Nano)
	}
}

// addPathsLimitFields serves both inspection commands and their standard text
// and JSON renderers. The maps contain only nonzero negotiated limits.
func addPathsLimitFields(fields map[string]any, send, receive map[string]uint16) {
	if len(send) == 0 && len(receive) == 0 {
		return
	}
	limits := make(map[string]any)
	if len(send) > 0 {
		limits["send"] = send
	}
	if len(receive) > 0 {
		limits["receive"] = receive
	}
	fields["paths-limit"] = limits
}

// addPeerFQDNRowFields writes the peer's advertised hostname and domain name
// (draft-walton-bgp-hostname-capability, code 73) onto a peer row when present.
// Absent fields are omitted so a peer that did not advertise code 73 carries
// no empty keys.
func addPeerFQDNRowFields(row map[string]any, hostname, domain string) {
	if hostname != "" {
		row[fieldHostname] = hostname
	}
	if domain != "" {
		row[fieldDomain] = domain
	}
}

// addFQDNFields writes the peer's advertised FQDN capability (code 73) under
// "fqdn" in a peer capabilities or detail capabilities map when at least one
// component is non-empty, omitting empty sub-keys and omitting "fqdn" entirely
// when absent.
func addFQDNFields(fields map[string]any, hostname, domain string) {
	if hostname == "" && domain == "" {
		return
	}
	fqdn := make(map[string]any, 2)
	if hostname != "" {
		fqdn[fieldHostname] = hostname
	}
	if domain != "" {
		fqdn[fieldDomain] = domain
	}
	fields["fqdn"] = fqdn
}
