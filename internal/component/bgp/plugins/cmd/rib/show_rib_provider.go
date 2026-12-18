// Design: docs/architecture/api/commands.md — per-command declarations: protocol providers (the bgp provider of show rib)
// Related: rib.go — forwardRibRoutes, the handler of the provider's hidden RPC request bgp rib provider-query
// Related: ../../../plugin/register_rib_value_kinds.go — the value kinds the provider's keys and redirect name

package rib

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
)

// ribProviderCommand is the command BGP answers for as a protocol provider;
// its owner, sysrib, opened it to providers.
const ribProviderCommand = "show rib"

// ribProviderProtocol is the name BGP registers with the redistribution
// protocol registry (internal/component/bgp/redistribute), the word that
// selects BGP's table on show rib: `show rib bgp`, `show rib | limit
// protocol bgp`.
const ribProviderProtocol = "bgp"

// The views the bgp provider adds to show rib, each a pipe operation of BGP's
// table: the scope words, the Adj-RIB-In views bgp-adj-rib-in answers, BGP's
// own status, summary and count of its table, and the reductions bgp-rib runs
// over its rows. show rib's shared views (| best, | hidden, | ecmp, | totals,
// | histogram) are show rib's own and are not declared here.
const (
	pipeOpReceived     = "received"
	pipeOpAdvertised   = "advertised"
	pipeOpSentReceived = "sent-received"
	pipeOpCandidates   = "candidates"
	pipeOpReason       = "reason"
	pipeOpAdjRIBIn     = "adj-rib-in"
	pipeOpPrePolicy    = "pre-policy"
	pipeOpStatus       = "status"
	pipeOpSummary      = "summary"
	pipeOpCount        = "count"
	pipeOpFirst        = "first"
	pipeOpLast         = "last"
	pipeOpMatch        = "match"
	pipeOpDepth        = "depth"
	pipeOpRecursive    = "recursive"
	pipeOpCIDROnly     = "cidr-only"
	pipeOpGraph        = "graph"
)

// The `| limit` keys the bgp provider adds to show rib's shared keys
// (ribrows.KeyFamily and the rest, which the provider may not declare again).
const (
	limitKeyPeer          = "peer"
	limitKeyASN           = "asn"
	limitKeyPath          = "path"
	limitKeyRegexp        = "regexp"
	limitKeyCommunity     = "community"
	limitKeyCommunityList = "community-list"
	limitKeyASPathList    = "as-path-list"
	limitKeyOrigin        = "origin"
	limitKeyRPKI          = "rpki"
	limitKeyStale         = "stale"
)

// The value kinds the provider's keys and redirect name, by the names their
// registrants register them under: internal/component/bgp/plugin registers
// peer-selection, as-number, rib-path-pattern, as-path-regexp, community,
// mistyped-ip-form, bgp-origin, rpki-validation-state and bgp-stale; the
// system RIB (internal/component/sysrib) registers address-family and
// ip-prefix-fragment. A kind is named, never imported: the dispatcher resolves
// the name when it judges a value, and the registry walk test refuses a key or
// a redirect entry whose kind no package registered.
const (
	valueKindPeerSelection       = "peer-selection"
	valueKindASNumber            = "as-number"
	valueKindRIBPathPattern      = "rib-path-pattern"
	valueKindASPathRegexp        = "as-path-regexp"
	valueKindCommunity           = "community"
	valueKindBGPOrigin           = "bgp-origin"
	valueKindRPKIValidationState = "rpki-validation-state"
	valueKindBGPStale            = "bgp-stale"
	valueKindAddressFamily       = "address-family"
	valueKindIPPrefixFragment    = "ip-prefix-fragment"
	valueKindMistypedIPForm      = "mistyped-ip-form"
)

// The sentences the entries of the provider's leftover-word redirect give a
// refusal's why.
const (
	whyWordIsAddress   = "An IP address selects the routes of the longest prefix containing it with | limit longest-match"
	whyWordIsPrefix    = "An IP prefix selects the routes of exactly that prefix with | limit exact"
	whyWordIsFragment  = "The start of an IP prefix selects the routes whose prefix begins with it with | limit prefix"
	whyWordIsASN       = "A number that cannot begin an IP prefix is read as an AS number, and | limit asn selects the routes learned from the peers in that AS"
	whyWordIsFamily    = "An address family selects routes with | limit family"
	whyWordIsCommunity = "A community selects routes with | limit community"
	whyWordIsPeer      = "A word that is not an IP address, an IP prefix or the start of one is read as a peer, and | limit peer selects the routes of the peers it names"
)

// ribProvider is the bgp provider of show rib: keyed by the protocol name BGP
// registered, answering through cmdRibProviderQuery, whose handler routes the
// line between bgp-rib and bgp-adj-rib-in (forwardRibRoutes). Its families are
// none: BGP answers every address family a build registers, so the provider
// narrows show rib's `| limit family` to no subset.
func ribProvider() command.ProtocolProvider {
	return command.ProtocolProvider{
		Command:       ribProviderCommand,
		Protocol:      ribProviderProtocol,
		HiddenCommand: cmdRibProviderQuery,
		Keys:          ribProviderKeys(),
		Views:         ribProviderViews(),
		Redirect:      ribProviderRedirect(),
	}
}

// ribProviderKeys answers the `| limit` keys BGP adds, in the order help lists
// them, each with the kind that judges its value.
func ribProviderKeys() []command.ProviderKey {
	return []command.ProviderKey{
		{Key: limitKeyPeer, Kind: valueKindPeerSelection},
		{Key: limitKeyASN, Kind: valueKindASNumber},
		{Key: limitKeyPath, Kind: valueKindRIBPathPattern},
		{Key: limitKeyRegexp, Kind: valueKindASPathRegexp},
		{Key: limitKeyCommunity, Kind: valueKindCommunity},
		{Key: limitKeyCommunityList, Kind: command.ValueKindName},
		{Key: limitKeyASPathList, Kind: command.ValueKindName},
		{Key: limitKeyOrigin, Kind: valueKindBGPOrigin},
		{Key: limitKeyRPKI, Kind: valueKindRPKIValidationState},
		{Key: limitKeyStale, Kind: valueKindBGPStale},
	}
}

// ribProviderViews answers the views BGP adds, each declared as a command
// declares its own pipe operation. The views that replace BGP's answer with
// another of its own (| reason, | graph) say so.
func ribProviderViews() []command.PipeFilter {
	return []command.PipeFilter{
		{Name: pipeOpReceived, Description: "Select received routes, the default"},
		{Name: pipeOpAdvertised, Description: "Select advertised routes"},
		{Name: pipeOpSentReceived, Description: "Select received and advertised routes"},
		{Name: pipeOpCandidates, Description: "Select accepted and locally originated route candidates"},
		{Name: pipeOpReason, Description: "Explain best-path selection (RFC 4271 Section 9.1.2)", ReplacesAnswer: true},
		{Name: pipeOpAdjRIBIn, Description: "Show raw Adj-RIB-In routes from bgp-adj-rib-in"},
		{Name: pipeOpPrePolicy, Description: "Show pre-import routes retained by bgp-adj-rib-in"},
		{Name: pipeOpStatus, Description: "Show RIB or Adj-RIB-In status, peer counts, and graceful restart state", Argument: command.ArgNone},
		{Name: pipeOpSummary, Description: "Show compact RIB totals without dumping routes", Argument: command.ArgNone},
		{Name: pipeOpCount, Description: "Count matching routes without serializing rows", Argument: command.ArgNone},
		{Name: pipeOpFirst, Description: "Take first N routes", Argument: command.ArgCount},
		{Name: pipeOpLast, Description: "Take last N routes", Argument: command.ArgCount},
		{Name: pipeOpMatch, Description: "Cross-field structured match", Argument: command.ArgText},
		{Name: pipeOpDepth, Description: "Expand nested structures and route provenance up to depth N", Argument: command.ArgCount},
		{Name: pipeOpRecursive, Description: "Expand all nested structures including route provenance", Argument: command.ArgNone},
		{Name: pipeOpCIDROnly, Description: "Select IPv4 unicast routes with non-classful masks"},
		{Name: pipeOpGraph, Description: "Render AS-path topology graph", ReplacesAnswer: true},
	}
}

// ribProviderRedirect answers BGP's leftover-word redirect, the order in
// which a word typed after show rib bgp is read as the value of a key. The
// word was not consumed by show rib's selector, which took bgp, so a valid IP
// form reaches the redirect too: the IP forms of show rib's selector are
// tried first, in the selector's order, so an IP form gets its IP fix even
// when another kind also takes it (`10`, the start of an IPv4 prefix, is fixed
// as `| limit prefix 10`, never `| limit asn 10`; the 2026-12-12 row of
// docs/architecture/api/commands.md). BGP's own order follows: an AS number,
// a registered address family, a community, a mistyped IP form (no key: the
// fix shows the IP forms), then any word a peer selection reads. An entry
// with no kind is judged by its key's declared type, as show rib's selector
// judges the same key.
func ribProviderRedirect() []command.RedirectEntry {
	return []command.RedirectEntry{
		{Key: ribrows.KeyLongestMatch, Why: whyWordIsAddress},
		{Key: ribrows.KeyExact, Why: whyWordIsPrefix},
		{Key: ribrows.KeyPrefix, Kind: valueKindIPPrefixFragment, Why: whyWordIsFragment},
		{Key: limitKeyASN, Kind: valueKindASNumber, Why: whyWordIsASN},
		{Key: ribrows.KeyFamily, Kind: valueKindAddressFamily, Why: whyWordIsFamily},
		{Key: limitKeyCommunity, Kind: valueKindCommunity, Why: whyWordIsCommunity},
		{Kind: valueKindMistypedIPForm},
		{Key: limitKeyPeer, Kind: valueKindPeerSelection, Why: whyWordIsPeer},
	}
}
