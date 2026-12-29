// Design: ai/rules/plugins.md -- inversion-of-control seams for the gated BGP engine
// Related: hook.go -- the daemon-startup hook the same engine calls back through

package infra

import (
	"errors"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
)

// The seams below invert the edges that used to run always-on -> BGP engine.
// Always-on code (`ze config dump|diff|validate`, the daemon's reboot path)
// needs work only the BGP engine can do; rather than importing
// internal/component/bgp -- which would pin it into every binary and defeat
// //go:build ze_bgp -- the engine self-registers here from its own init().
// With the engine compiled out every seam stays nil and the caller takes the
// no-BGP path, which is correct: a bgp{} block cannot exist in that build
// (its YANG schema is gated out too, so the parser rejects it as unknown).

// BGPTreeResolver resolves the bgp{} section of a parsed config tree into the
// flattened engine-facing peer map (group/peer template inheritance applied).
type BGPTreeResolver func(tree *config.Tree) (map[string]any, error)

// BGPPeerValidator reports whether every peer in the tree resolves to complete,
// consistent settings. It returns only the error because callers use it purely
// as a validation gate; the built peer objects are BGP types the always-on side
// must not name. A refusal the engine's peer parser makes of one statically
// configured peer is a *BGPPeerRefusal; any other refusal is a plain error.
type BGPPeerValidator func(tree *config.Tree) error

// BGPPeerRefusal is the engine's refusal of one statically configured peer,
// with the peer kept apart from what is refused. The engine names a peer by
// its list key in the tree it was handed. A caller that reaches the peer by
// another key reads Peer and names it by its own: the config editor judges
// the active configuration, where a peer written beside a deactivated twin
// carries the key as written, and its candidate stores that peer under a
// generated key, the only one a typed path reaches it by.
type BGPPeerRefusal struct {
	Peer    string   // the peer's list key in the tree the validator was handed
	Reason  error    // what the engine refuses, without the peer's name
	Setting []string // the setting under the peer whose value ends the refusal; nil when the engine names none
}

// Error names the peer by the key the engine read it under.
func (r *BGPPeerRefusal) Error() string {
	return "peer " + r.Peer + ": " + r.Reason.Error()
}

// Unwrap answers the reason, so errors.Is and errors.As reach its cause.
func (r *BGPPeerRefusal) Unwrap() error { return r.Reason }

// BGPPolicyAbsence explains a missing policy on one peer or dynamic group.
// Its Code distinguishes RFC8212 external rejection from ordinary internal
// learned-export rejection. The valid configuration still permits a session.
type BGPPolicyAbsence struct {
	Owner     string // "peer <name>" or "group <name>", as the config names it
	Direction string // import or export
	Message   string // what the missing policy stops, as the establishment warning
	Fix       string // the configuration editor command that configures the direction
	Code      string // the shared diagnostic code; empty retains the legacy warning code
}

// BGPPolicyValidator runs the engine's peer validation (BGPPeerValidator's
// walk) and, on a config that passes it, names every policy absence.
// One walk answers both, so the report judges exactly the peers the daemon
// would build.
type BGPPolicyValidator func(tree *config.Tree) ([]BGPPolicyAbsence, error)

// BGPPeerSummary is one peer as the daemon builds it from the config: group
// inheritance and schema defaults applied by the engine's own peer parser.
type BGPPeerSummary struct {
	Instance string // network instance name; empty for the default instance
	Name     string // the peer's list key
	Group    string // the group it inherits from; empty for a standalone peer
	Address  string // connection > remote > ip
	PeerAS   uint32 // session > asn > remote, after inheritance; never 0 for a built peer
	LocalAS  uint32 // the effective local AS, after inheritance; never 0 for a built peer
	Connect  bool   // connection > remote > connect, after defaults
	Accept   bool   // connection > local > accept, after defaults
}

// BGPIncompletePeer is a configured peer the daemon skips, with the parser's
// reason: the setting its resolved config lacks.
type BGPIncompletePeer struct {
	Instance string // network instance name; empty for the default instance
	Name     string // the peer's list key
	Reason   string // e.g. "missing required session > asn > remote"
}

// BGPPeerSummaries answers which peers the daemon would start from a config,
// and which it would skip as incomplete.
type BGPPeerSummaries struct {
	Peers      []BGPPeerSummary    // built peers, in name order
	Incomplete []BGPIncompletePeer // peers the daemon skips, in name order
	Refused    []BGPMissingSetting // settings whose absence makes a commit fail
}

// BGPMissingSetting is a setting a peer has no value for after inheritance, and
// without which a commit or a reload refuses the configuration.
type BGPMissingSetting struct {
	Peer    string // the peer as the operator names it: "bgp peer paris"
	Setting string // e.g. "session asn remote"
	Fix     string // the set command that gives it a value
}

// BGPPeerSummarizer builds the peers of a tree with the engine's own parser
// and summarizes them. It does not modify the tree.
type BGPPeerSummarizer func(tree *config.Tree) (BGPPeerSummaries, error)

// GRMarkerHooks connects the always-on daemon to the BGP owner of restart
// authorization. Other builds have no BGP restart precondition.
type GRMarkerHooks struct {
	Reserve func([]plugin.InjectedCapability, storage.Storage)
	Prepare func([]plugin.InjectedCapability, storage.Storage, string) error
}

var (
	bgpTreeResolver    BGPTreeResolver
	bgpPeerValidator   BGPPeerValidator
	bgpPolicyValidator BGPPolicyValidator
	bgpPeerSummarizer  BGPPeerSummarizer
	grMarkerHooks      GRMarkerHooks
)

// SetBGPTreeResolver registers the engine's bgp{} resolver. Called from the
// gated BGP config package's init().
func SetBGPTreeResolver(fn BGPTreeResolver) { bgpTreeResolver = fn }

// SaveBGPHooks snapshots the registered BGP validation/resolution seams and
// returns a function that restores them. Tests that temporarily override
// those seams must defer or register the returned restore function so later
// tests in the same binary keep the production registrations.
func SaveBGPHooks() func() {
	prevResolver := bgpTreeResolver
	prevPeerValidator := bgpPeerValidator
	prevPolicyValidator := bgpPolicyValidator
	prevSummarizer := bgpPeerSummarizer
	return func() {
		bgpTreeResolver = prevResolver
		bgpPeerValidator = prevPeerValidator
		bgpPolicyValidator = prevPolicyValidator
		bgpPeerSummarizer = prevSummarizer
	}
}

// SetBGPPeerValidator registers the engine's peer validator. Called from the
// gated BGP config package's init().
func SetBGPPeerValidator(fn BGPPeerValidator) { bgpPeerValidator = fn }

// SetBGPPolicyValidator registers the engine's peer validator that also
// reports RFC 8212 policy absences. Called from the gated BGP config package's
// init().
func SetBGPPolicyValidator(fn BGPPolicyValidator) { bgpPolicyValidator = fn }

// SetBGPPeerSummarizer registers the engine's peer summarizer. Called from the
// gated BGP config package's init().
func SetBGPPeerSummarizer(fn BGPPeerSummarizer) { bgpPeerSummarizer = fn }

// SetGRMarkerHooks installs the BGP implementation at registration.
func SetGRMarkerHooks(hooks GRMarkerHooks) { grMarkerHooks = hooks }

// errNoBGPEngine reports a tree that carries BGP configuration on a binary with
// no BGP engine to resolve it.
var errNoBGPEngine = errors.New(
	"config contains a bgp block but this binary was built without the BGP engine")

// ResolveBGPTree resolves the bgp{} section through the registered engine.
//
// A tree with no bgp{} block resolves to an EMPTY tree, whether or not an engine
// is registered: there is nothing to resolve, and every caller carries on with
// the rest of the config. The engine is not asked, because its own resolver
// refuses a missing block, and a caller here may hold a config that runs IS-IS
// or L2TP alone. An empty map rather than nil so callers read and range it
// exactly as they would a real result.
//
// It FAILS CLOSED on the one combination that should be impossible: a tree that
// does carry a bgp{} block while no resolver is registered. The bgp{} YANG
// schema is gated by the same tag as the engine, so a parser that accepted the
// block means schema and seam have drifted apart -- and silently returning an
// empty tree there would let `ze config dump` print a config with its whole BGP
// section missing, or `ze config validate` call it valid without having checked
// any of it. The guard lives here, not in each caller, so every consumer of the
// seam inherits it (ai/rules/evidence.md).
func ResolveBGPTree(tree *config.Tree) (map[string]any, error) {
	if tree == nil {
		return map[string]any{}, nil
	}
	if !config.HasAnyBGPBlock(tree) {
		return map[string]any{}, nil
	}
	if bgpTreeResolver == nil {
		return nil, errNoBGPEngine
	}
	return bgpTreeResolver(tree)
}

// ValidateBGPPeers runs the engine's peer validation. It returns nil when no
// engine is compiled in (nothing to validate).
func ValidateBGPPeers(tree *config.Tree) error {
	if bgpPeerValidator == nil {
		return nil
	}
	return bgpPeerValidator(tree)
}

// ValidateBGPPeersWithPolicy runs the engine's peer validation and names the
// policy absences of a config that passes it. It returns nothing when
// no engine is compiled in: without a BGP speaker there is no peer to validate
// and no session RFC 8212 can close.
//
// With a peer validator registered and no policy validator, it still runs the
// peer validator and reports no absence. The policy seam only adds the RFC
// 8212 report, so a missing one must not turn peer validation off: `ze config
// validate` and every editor's commit verify reach peers only through here.
func ValidateBGPPeersWithPolicy(tree *config.Tree) ([]BGPPolicyAbsence, error) {
	if bgpPolicyValidator == nil {
		return nil, ValidateBGPPeers(tree)
	}
	return bgpPolicyValidator(tree)
}

// SummarizeBGPPeers answers the peers the daemon would build from tree, through
// the registered engine. With no engine it answers no peers for a tree without
// a bgp{} block, and fails closed on one that has it, as ResolveBGPTree does:
// an empty answer there would print a summary of peers nobody checked.
func SummarizeBGPPeers(tree *config.Tree) (BGPPeerSummaries, error) {
	if bgpPeerSummarizer == nil {
		if config.HasAnyBGPBlock(tree) {
			return BGPPeerSummaries{}, errNoBGPEngine
		}
		return BGPPeerSummaries{}, nil
	}
	return bgpPeerSummarizer(tree)
}

// ReserveGRMarker prepares local storage for a restart of BGP that declares graceful restart.
func ReserveGRMarker(caps []plugin.InjectedCapability, store storage.Storage) {
	if grMarkerHooks.Reserve != nil {
		grMarkerHooks.Reserve(caps, store)
	}
}

// PrepareGRMarker durably authorizes this restart, optionally bound to the
// private staged restore. A failed preparation must reach the requester.
func PrepareGRMarker(caps []plugin.InjectedCapability, store storage.Storage, recoveryID string) error {
	if grMarkerHooks.Prepare == nil {
		return nil
	}
	return grMarkerHooks.Prepare(caps, store, recoveryID)
}
