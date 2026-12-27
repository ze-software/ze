// Design: docs/architecture/cli/command-namespacing.md -- instance-first CLI commands
// Design: docs/architecture/api/commands.md -- BGP peer command network-instance routing
// Related: peer.go -- registers Instance: true across BGP peer command verbs

package peer

import (
	"context"
	"errors"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	peersel "github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Optional narrow reactor capabilities for per-instance operations beyond
// plugin.ReactorInstanceIntrospector and plugin.ReactorInstancePeerController.
type (
	instanceStatsProvider interface {
		StatsInInstance(networkInstance string) plugin.ReactorStats
	}
	instanceUpdateDelayProvider interface {
		UpdateDelayStatusInInstance(networkInstance string) plugin.UpdateDelayStatus
	}
	instanceAppliedStaticProvider interface {
		AppliedStaticPeersInInstance(networkInstance string) ([]plugin.AppliedPeerInfo, error)
	}
	dynamicPeerGrantInstanceReactor interface {
		AddDynamicPeerWithGrantInInstance(networkInstance string, addr netip.Addr, tree map[string]any, createdBy string, grantedEndpoints []string) error
	}
	instanceAdvertisedClearReactor interface {
		WithdrawAdvertisedInInstance(ctx context.Context, networkInstance string, sel *peersel.Selector, afi uint16, safi uint8, sender plugin.Sender) (int, error)
	}
)

var (
	errNoSpecificPeer        = errors.New("requires one specific peer")
	errExcludePeerSelector   = errors.New("exclusion selector cannot name one peer")
	errNoPeerMatchesSelector = errors.New("no peer matches selector")
	errAmbiguousPeerSelector = errors.New("selector matches multiple peers")
)

// effectiveInstance returns the canonical network instance for ctx: the CLI
// line's Instance when set, else the RPC-level NetworkInstance, normalizing
// "default" to "".
func effectiveInstance(ctx *plugindispatch.CommandContext) string {
	if ctx == nil {
		return ""
	}
	inst := ctx.Instance
	if inst == "" {
		inst = ctx.NetworkInstance
	}
	if inst == ni.DefaultName {
		return ""
	}
	return inst
}

// instanceCommand puts `network instance <name>` immediately after the verb of
// bare when instance is non-empty, and returns bare unchanged for the default
// instance (AC-22, AC-47).
func instanceCommand(bare, instance string) string {
	if instance == "" {
		return bare
	}
	words := strings.Fields(bare)
	if len(words) == 0 {
		return bare
	}
	return textbuf.Join(command.WithInstance(words, instance), " ")
}

// zeInstanceCommand returns `"ze " + instanceCommand(bare, instance)`.
func zeInstanceCommand(bare, instance string) string {
	return "ze " + instanceCommand(bare, instance)
}

// bgpConfigPath returns the config-tree path under the instance's BGP block:
// ["bgp", suffix...] for default, ["network", "instance", inst, "bgp", suffix...]
// for a named network instance (AC-39).
func bgpConfigPath(instance string, suffix ...string) []string {
	if instance == "" {
		path := make([]string, 0, 1+len(suffix))
		path = append(path, configRootBGP)
		return append(path, suffix...)
	}
	path := make([]string, 0, 4+len(suffix))
	path = append(path, ni.ConfigRoot, ni.InstanceListKey, instance, configRootBGP)
	return append(path, suffix...)
}

// bgpConfigContainer extracts the active BGP config subtree for instance from
// tree: tree["bgp"] for default, or tree["network"]["instance"][instance]["bgp"]
// for a named instance.
func bgpConfigContainer(tree map[string]any, instance string) map[string]any {
	tree = config.ActiveConfigMap(tree)
	if tree == nil {
		return nil
	}
	if instance == "" {
		bgp, _ := tree[configRootBGP].(map[string]any)
		return bgp
	}
	network, _ := tree[ni.ConfigRoot].(map[string]any)
	instances, _ := network[ni.InstanceListKey].(map[string]any)
	instMap, _ := instances[instance].(map[string]any)
	bgp, _ := instMap[configRootBGP].(map[string]any)
	return bgp
}

// bgpBusPeerPath returns the canonical bus participant path for peer name in
// instance ("/bgp/peer/<name>" for default,
// "/network/instance/<inst>/bgp/peer/<name>" for a named instance).
func bgpBusPeerPath(instance, name string) string {
	if instance == "" {
		return "/" + configRootBGP + "/" + configListPeer + "/" + name
	}
	return "/" + ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + instance + "/" + configRootBGP + "/" + configListPeer + "/" + name
}

// peersForInstance returns the live peers belonging strictly to ctx's network
// instance. When instance != "", it requires ReactorInstanceIntrospector and
// fails closed rather than returning default-instance peers.
func peersForInstance(ctx *plugindispatch.CommandContext) ([]plugin.PeerInfo, *plugin.Response, error) {
	r := ctx.Reactor()
	if r == nil {
		return nil, nil, nil
	}
	inst := effectiveInstance(ctx)
	if inst == "" {
		if ii, ok := r.(plugin.ReactorInstanceIntrospector); ok {
			return ii.PeersInInstance(""), nil, nil
		}
		return r.Peers(), nil, nil
	}
	ii, ok := r.(plugin.ReactorInstanceIntrospector)
	if !ok {
		fault := opererr.New(
			"BGP reactor does not support network instance "+inst,
			"the running BGP reactor cannot isolate peers by network instance, so default peers are never substituted",
			instanceCommand(cmdBgp, ""),
		)
		return nil, plugin.OperatorErrorResponse(fault), fault
	}
	return ii.PeersInInstance(inst), nil, nil
}

// appliedStaticPeersForInstance returns the configured static peers belonging
// strictly to ctx's network instance.
func appliedStaticPeersForInstance(ctx *plugindispatch.CommandContext) ([]plugin.AppliedPeerInfo, bool, error) {
	r := ctx.Reactor()
	inst := effectiveInstance(ctx)
	if inst != "" {
		if ip, ok := r.(instanceAppliedStaticProvider); ok {
			peers, err := ip.AppliedStaticPeersInInstance(inst)
			return peers, true, err
		}
		return nil, false, nil
	}
	if ip, ok := r.(instanceAppliedStaticProvider); ok {
		peers, err := ip.AppliedStaticPeersInInstance("")
		return peers, true, err
	}
	if provider, ok := r.(plugin.AppliedPeerSettingsProvider); ok {
		peers, err := provider.AppliedStaticPeers()
		return peers, true, err
	}
	return nil, false, nil
}

// statsForInstance returns speaker figures for ctx's network instance. When
// instance != "" and the reactor does not implement instanceStatsProvider, it
// derives router-id and local-as from the instance's BGP config subtree instead
// of echoing the default instance's values.
func statsForInstance(ctx *plugindispatch.CommandContext) plugin.ReactorStats {
	r := ctx.Reactor()
	if r == nil {
		return plugin.ReactorStats{}
	}
	inst := effectiveInstance(ctx)
	if sp, ok := r.(instanceStatsProvider); ok {
		return sp.StatsInInstance(inst)
	}
	stats := r.Stats()
	if inst == "" {
		return stats
	}
	bgpCfg := bgpConfigContainer(r.GetConfigTree(), inst)
	stats.RouterID = 0
	stats.LocalAS = 0
	if bgpCfg != nil {
		if ridStr, ok := bgpCfg["router-id"].(string); ok {
			if rid, err := parseRouterID(ridStr); err == nil {
				stats.RouterID = rid
			}
		}
		if sess, ok := bgpCfg["session"].(map[string]any); ok {
			if asnCfg, ok := sess["asn"].(map[string]any); ok {
				if localStr, ok := asnCfg["local"].(string); ok {
					if localAS, err := asn.Parse(localStr); err == nil {
						stats.LocalAS = localAS
					}
				}
			}
		}
	}
	return stats
}

// peersMatchingInInstance returns live peers in ctx's network instance matching
// sel.
func peersMatchingInInstance(ctx *plugindispatch.CommandContext, sel *peersel.Selector) ([]plugin.PeerInfo, *plugin.Response, error) {
	if sel == nil {
		return nil, nil, nil
	}
	peers, errResp, err := peersForInstance(ctx)
	if err != nil {
		return nil, errResp, err
	}
	return selectSessionFactPeers(peers, sel), nil, nil
}

// resolveSinglePeerInInstance resolves ctx.PeerSelector() to one peer strictly
// within ctx's network instance, printing the instance-form `show bgp` hint on
// refusal when instance != "".
func resolveSinglePeerInInstance(ctx *plugindispatch.CommandContext, action string) (netip.Addr, *plugin.Response, error) {
	inst := effectiveInstance(ctx)
	if inst == "" {
		return plugindispatch.ResolveSinglePeer(ctx, action)
	}
	if _, errResp, err := plugindispatch.RequireBGP(ctx, noBGPToChange); err != nil {
		return netip.Addr{}, errResp, err
	}
	sel := ctx.PeerSelector()
	if isWildcardOrEmptySelector(sel) {
		var tb textbuf.Buffer
		msg := tb.Str(action).Str(" requires one specific peer, got ").Quoted(sel).
			Str("; use a peer address or a configured peer name").String()
		return netip.Addr{}, &plugin.Response{Status: plugin.StatusError, Error: msg}, errNoSpecificPeer
	}
	parsed := peersel.ParseDefault(sel)
	showHint := instanceCommand(cmdBgp, inst)
	if isExcludeSelector(parsed, sel) {
		var tb textbuf.Buffer
		msg := tb.Str(action).Str(": selector ").Quoted(sel).
			Str(" excludes peers instead of naming one; this command acts on a single peer, so give its address or configured name (see `").
			Str(showHint).Str("`)").String()
		return netip.Addr{}, &plugin.Response{Status: plugin.StatusError, Error: msg}, errExcludePeerSelector
	}
	found, errResp, err := peersMatchingInInstance(ctx, parsed)
	if err != nil {
		return netip.Addr{}, errResp, err
	}
	matched := make([]netip.Addr, 0, len(found))
	for i := range found {
		matched = append(matched, found[i].Address)
	}
	switch len(matched) {
	case 1:
		if errResp, err := plugindispatch.PermitSenderPeer(ctx, matched[0]); err != nil {
			return netip.Addr{}, errResp, err
		}
		return matched[0], nil, nil
	case 0:
		if ip, perr := netip.ParseAddr(sel); perr == nil {
			if errResp, err := plugindispatch.PermitSenderPeer(ctx, ip); err != nil {
				return netip.Addr{}, errResp, err
			}
			return ip, nil, nil
		}
		var tb textbuf.Buffer
		msg := tb.Str(action).Str(": no peer matches selector ").Quoted(sel).
			Str("; use a peer address or a configured peer name (see `").
			Str(showHint).Str("`)").String()
		return netip.Addr{}, &plugin.Response{Status: plugin.StatusError, Error: msg}, errNoPeerMatchesSelector
	default:
		var tb textbuf.Buffer
		msg := tb.Str(action).Str(": selector ").Quoted(sel).Str(" matches ").Int(int64(len(matched))).
			Str(" peers; it must identify exactly one").String()
		return netip.Addr{}, &plugin.Response{Status: plugin.StatusError, Error: msg}, errAmbiguousPeerSelector
	}
}

func isWildcardOrEmptySelector(sel string) bool {
	return sel == "" || sel == "*"
}

func isExcludeSelector(parsed *peersel.Selector, sel string) bool {
	return parsed.IsExclude() || strings.HasPrefix(strings.TrimSpace(sel), "!")
}

func instanceController(r plugin.ReactorLifecycle, inst string) (plugin.ReactorInstancePeerController, *plugin.Response, error) {
	ctrl, ok := r.(plugin.ReactorInstancePeerController)
	if !ok {
		fault := opererr.New(
			"BGP reactor does not support peer operations in network instance "+inst,
			"the running BGP reactor cannot route this operation to network instance "+inst,
			instanceCommand(cmdBgp, ""),
		)
		return nil, plugin.OperatorErrorResponse(fault), fault
	}
	return ctrl, nil, nil
}
