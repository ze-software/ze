// Design: docs/architecture/api/commands.md — runtime BGP peer creation
// RFC: standards/rfc/short/rfc4724.md — the graceful restart time this speaker advertises
// RFC: standards/rfc/short/rfc6286.md — the router id leaf is the BGP Identifier
// RFC: standards/rfc/short/rfc6793.md — the AS number leaves are four octets wide
// RFC: standards/rfc/short/rfc7607.md — AS 0 is refused
// Overview: peer.go — the BGP peer lifecycle handlers and their registration
// Related: internal/component/bgp/reactor/reactor_peers.go — AddDynamicPeer, which this handler calls

package peer

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// cmdBgpPeerCreate is the path an operator types to reach handleBgpPeerCreate.
const cmdBgpPeerCreate = "create bgp peer"

// dynamicPeerGrantReactor is the narrow optional reactor capability satisfied
// by *reactorAPIAdapter to attach creator attribution, inherited RIB exchange
// policy, and granted send-target endpoints when creating a runtime peer
// (C-4, C-8, C-9).
type dynamicPeerGrantReactor interface {
	AddDynamicPeerWithGrant(addr netip.Addr, tree map[string]any, createdBy string, grantedEndpoints []string) error
}

type peerCreateSpec struct {
	tree      map[string]any
	endpoints []string
}

var (
	errCreateAddress = errors.New("create bgp peer takes one peer address")
	errCreateKeyword = errors.New("create bgp peer does not take this keyword")
	errCreateValue   = errors.New("this keyword takes a value")
)

// handleBgpPeerCreate handles `create bgp peer <address> asn <asn> ...`.
//
// It is the runtime counterpart of `delete bgp peer <selector>`
// (handleBgpPeerDelete, peer.go), and it mirrors that command's reach: the peer
// is built in the reactor and started there, and the configuration file is not
// touched. So a created peer does not appear in `show config`, and a commit or
// a reload whose configuration does not declare it keeps it running
// (createdPeers, internal/component/bgp/reactor/reactor.go).
//
// Every keyword the command accepts is a leaf of the same name in
// ze-peer-cmd.yang, so the dispatcher types each value before the handler sees
// it. The handler types them AGAIN, because a plugin reaching `ze-bgp:peer-create`
// over the IPC transport sends arguments the CLI never checked, and because a
// keyword this handler cannot honor must be refused BY NAME rather than dropped
// (ai/rules/principles.md).
func handleBgpPeerCreate(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	_, errResp, err := pluginserver.RequireBGP(ctx, noBGPToCreateOn)
	if err != nil {
		return errResp, err
	}

	// The address is the selector the dispatcher bound from the token after
	// `peer`. It is parsed rather than resolved: the peer does not exist yet, so
	// a name, a glob, an AS pattern and the wildcard each name nothing here, and
	// ResolveSinglePeer would answer "no peer matches selector" for the one
	// address this command is about to create.
	selector := ctx.PeerSelector()
	addr, err := netip.ParseAddr(selector)
	if err != nil {
		var tb textbuf.Buffer
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  tb.Str("create: ").Quoted(selector).Str(" is not a peer address").String(),
		}, fmt.Errorf("%w, got %q: %w", errCreateAddress, selector, err)
	}

	spec, err := parsePeerCreateSpec(selector, args)
	if err != nil {
		if refusal, ok := errors.AsType[*opererr.Error](err); ok {
			return plugin.OperatorErrorResponse(refusal), refusal
		}
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}

	// Validate every granted endpoint against the running configuration BEFORE
	// creating the peer so an unknown endpoint refuses the entire command and
	// leaves no partial peer behind (C-4, AC-21).
	for _, endpoint := range spec.endpoints {
		if isDeclaredBusEndpoint(ctx, endpoint) {
			continue
		}
		var problem, why, fix textbuf.Buffer
		problem.Str("create bgp peer: unknown bus endpoint ").Quoted(endpoint)
		why.Str("create bgp peer only grants send access to bus endpoints declared in the running configuration")
		fix.Str("name an endpoint declared under bus { endpoint ").Str(endpoint).Str(" { ... } } or declare the endpoint first")
		refusal := opererr.New(problem.String(), why.String(), fix.String())
		return plugin.OperatorErrorResponse(refusal), refusal
	}

	// The peer grants send access to its creator by name alone, which is the
	// plugin of the default instance (spec-vrf-4e-1, Phase 8).
	issuer, isProcess := ctx.Sender.Issuer()
	createdBy := issuer.Name()
	if _, held := pluginserver.BusGrantPath(issuer); isProcess && !held {
		refusal := opererr.New(
			"create bgp peer refused for plugin "+createdBy+" of network instance "+issuer.Scope().Name(),
			"the new peer would grant send access to the plugin of that name in the default network instance, not to the one that asked",
			"run the command from the plugin in the default network instance, or from the CLI",
		)
		return plugin.OperatorErrorResponse(refusal), refusal
	}
	if grantReactor, ok := ctx.Reactor().(dynamicPeerGrantReactor); ok {
		err = grantReactor.AddDynamicPeerWithGrant(addr, spec.tree, createdBy, spec.endpoints)
	} else {
		err = ctx.Reactor().AddDynamicPeer(addr, spec.tree)
	}
	if err != nil {
		var tb textbuf.Buffer
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  tb.Str("create peer failed: ").Str(err.Error()).String(),
		}, fmt.Errorf("create peer %s: %w", addr, err)
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldPeer:     addr.String(),
			fieldRemoteAS: remoteASOf(spec.tree),
			fieldMessage:  "peer created",
		},
	}, nil
}

// isDeclaredBusEndpoint reports whether name identifies a bus endpoint present
// in the running configuration, active compiled delivery graph, or process
// manager.
func isDeclaredBusEndpoint(ctx *pluginserver.CommandContext, name string) bool {
	if name == "" {
		return false
	}
	if ctx == nil {
		return false
	}
	if ctx.Server == nil {
		return false
	}
	if _, ok := ctx.Server.BusConfig().Endpoints[name]; ok {
		return true
	}
	if graph := ctx.Server.DeliveryGraph(); graph != nil {
		if compiled := graph.Compiled(); compiled != nil {
			if compiled.EndpointFilter(name) != nil {
				return true
			}
		}
	}
	if pm := ctx.Server.ProcessManager(); pm != nil {
		// The default instance, until the bus names endpoints by pair (spec-vrf-4e-1,
		// Phase 4). An issuer that names itself states its own instance.
		key := plugin.DefaultKey(name)
		if issuer, isProcess := ctx.Sender.Issuer(); isProcess && issuer.Name() == name {
			key = issuer
		}
		if pm.Get(key) != nil {
			return true
		}
		if slices.Contains(pm.ConfiguredKeys(), key) {
			return true
		}
	}
	if r := ctx.Reactor(); r != nil {
		if tree := config.ActiveConfigMap(r.GetConfigTree()); tree != nil {
			if busMap, ok := tree[configRootBus].(map[string]any); ok {
				if epMap, ok := busMap["endpoint"].(map[string]any); ok {
					if _, exists := epMap[name]; exists {
						return true
					}
				}
			}
		}
	}
	return false
}

// parsePeerCreateSpec turns the command's keyword-value tail into the peer
// config tree parsePeerFromTree reads plus any bus endpoints granted send
// access to the newly created peer.
//
// selector is the address token the dispatcher bound. It arrives again as the
// first argument, because the dispatcher hands the handler every token after
// the command path, so it is skipped here rather than refused.
func parsePeerCreateSpec(selector string, args []string) (*peerCreateSpec, error) {
	spec := &peerCreateSpec{tree: make(map[string]any)}

	for i := 0; i < len(args); i++ {
		keyword := args[i]
		if i == 0 && keyword == selector {
			continue
		}

		apply, known := peerCreateKeywords[keyword]
		if !known {
			var tb textbuf.Buffer
			return nil, fmt.Errorf("%w: %q. It takes %s",
				errCreateKeyword, keyword, tb.Join(peerCreateKeywordNames(), ", ").String())
		}
		if i+1 >= len(args) {
			return nil, fmt.Errorf("%q: %w", keyword, errCreateValue)
		}

		i++
		if err := apply(spec, args[i]); err != nil {
			return nil, fmt.Errorf("%s: %w", keyword, err)
		}
	}

	remoteAS := remoteASOf(spec.tree)
	if remoteAS == "" {
		return nil, fmt.Errorf("%q: %w", "asn", errCreateValue)
	}
	localAddr := localAddressOf(spec.tree)
	if localAddr == "" {
		return nil, opererr.New(
			"create bgp peer: local-address is required",
			"Ze opens this connection, so the command states the local address it sends from",
			"create bgp peer "+selector+" asn "+remoteAS+" local-address <ip | auto>",
		)
	}
	if localAddr != "auto" {
		if accept, _ := treeReach(spec.tree, "connection", "local")[fieldAccept].(string); accept == "false" {
			if addr, parseErr := netip.ParseAddr(localAddr); parseErr == nil && addr.Unmap().IsUnspecified() {
				return nil, opererr.New(
					"local ip "+localAddr+" is not an address Ze can send from",
					"it means any address, and the word for that is auto",
					"create bgp peer "+selector+" asn "+remoteAS+" local-address auto, or give an address of this router",
				)
			}
		}
	}
	return spec, nil
}

// localAddressOf returns the configured local-address leaf from tree, or "".
func localAddressOf(tree map[string]any) string {
	val, _ := treeReach(tree, "connection", "local")["ip"].(string)
	return val
}

// remoteASOf reads back the remote AS the tree states, written in the notation
// the operator reads. It answers the empty string when the command stated none,
// which is the one keyword that has no default and no answer without it.
//
// The tree holds the decimal form whatever the operator typed (setASN above),
// so the echo would otherwise contradict every other surface under asdot.
func remoteASOf(tree map[string]any) string {
	remote, _ := treeReach(tree, "session", "asn")["remote"].(string)
	number, err := asn.Parse(remote)
	if err != nil {
		return remote
	}
	return asn.Text(number, asn.Configured())
}

// peerCreateKeywords maps each keyword `create bgp peer` accepts to the leaf it
// writes in the peer config tree (or to the peer-creation endpoint grants). A
// table rather than a switch, so the refusal above can name the whole set from
// the code that defines it (ai/rules/evidence.md).
//
// Each key is a leaf of the same name under `create bgp peer` in
// ze-peer-cmd.yang, and each config path is the one parsePeerFromTree reads
// (internal/component/bgp/reactor/config.go).
var peerCreateKeywords = map[string]func(spec *peerCreateSpec, value string) error{
	"asn":               func(s *peerCreateSpec, v string) error { return setASN(s.tree, "remote", v) },
	"local-as":          func(s *peerCreateSpec, v string) error { return setASN(s.tree, "local", v) },
	"local-address":     func(s *peerCreateSpec, v string) error { return setLocalAddress(s.tree, v) },
	"router-id":         func(s *peerCreateSpec, v string) error { return setRouterID(s.tree, v) },
	"receive-hold-time": func(s *peerCreateSpec, v string) error { return setSeconds(s.tree, "receive-hold-time", v) },
	"send-hold-time":    func(s *peerCreateSpec, v string) error { return setSeconds(s.tree, "send-hold-time", v) },
	"connect-retry":     func(s *peerCreateSpec, v string) error { return setSeconds(s.tree, "connect-retry", v) },
	fieldConnect:        func(s *peerCreateSpec, v string) error { return setConnect(s.tree, v) },
	fieldAccept:         func(s *peerCreateSpec, v string) error { return setAccept(s.tree, v) },
	"family":            func(s *peerCreateSpec, v string) error { return setFamilies(s.tree, v) },
	"graceful-restart":  func(s *peerCreateSpec, v string) error { return setGracefulRestart(s.tree, v) },
	"group-updates":     func(s *peerCreateSpec, v string) error { return setGroupUpdates(s.tree, v) },
	"endpoint":          addEndpoints,
}

func addEndpoints(spec *peerCreateSpec, value string) error {
	if value == "" {
		return errors.New("endpoint name must not be empty")
	}
	for name := range strings.SplitSeq(value, ",") {
		if name == "" {
			return fmt.Errorf("endpoint name must not be empty in %q", value)
		}
		if !slices.Contains(spec.endpoints, name) {
			spec.endpoints = append(spec.endpoints, name)
		}
	}
	return nil
}

// peerCreateKeywordNames answers every keyword the command takes, sorted, so a
// refusal states the set the operator can choose from.
func peerCreateKeywordNames() []string {
	names := make([]string, 0, len(peerCreateKeywords))
	for name := range peerCreateKeywords {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func setASN(tree map[string]any, leaf, value string) error {
	// RFC 6793 Section 2: "BGP speakers that support four-octet Autonomous
	// System numbers". AS 0 names no speaker: RFC 7607 Section 1 states "AS 0
	// is reserved and MUST NOT be used", so it is refused here rather than
	// carried into an OPEN.
	// asn.Parse reads the asdot spellings beside asplain. The tree stores the
	// decimal form whichever one the operator typed, so the loader downstream
	// keeps reading one spelling.
	number, err := asn.Parse(value)
	if err != nil || number == 0 {
		return fmt.Errorf("an AS number is 1 to 4294967295, got %q", value)
	}
	treeReach(tree, "session", "asn")[leaf] = asn.Text(number, asn.NotationPlain)
	return nil
}

func setLocalAddress(tree map[string]any, value string) error {
	if value == "auto" {
		treeReach(tree, "connection", "local")["ip"] = value
		return nil
	}
	if _, err := netip.ParseAddr(value); err != nil {
		return fmt.Errorf("expected an IP address or \"auto\", got %q", value)
	}
	treeReach(tree, "connection", "local")["ip"] = value
	return nil
}

func setRouterID(tree map[string]any, value string) error {
	// RFC 6286 Section 2.1: "the BGP Identifier is a 4-octet, unsigned,
	// non-zero integer". Ze writes it as a dotted quad on every surface, and
	// parseRouterID refuses a zero one, so the shape is what this checks.
	id, err := netip.ParseAddr(value)
	if err != nil || !id.Is4() {
		return fmt.Errorf("a router id is a dotted quad, got %q", value)
	}
	treeReach(tree, "session")["router-id"] = value
	return nil
}

func setSeconds(tree map[string]any, leaf, value string) error {
	if _, err := strconv.ParseUint(value, 10, 16); err != nil {
		return fmt.Errorf("a time in seconds is 0 to 65535, got %q", value)
	}
	treeReach(tree, "timer")[leaf] = value
	return nil
}

func setConnect(tree map[string]any, value string) error {
	if err := checkBoolean(value); err != nil {
		return err
	}
	treeReach(tree, "connection", "remote")[fieldConnect] = value
	return nil
}

func setAccept(tree map[string]any, value string) error {
	if err := checkBoolean(value); err != nil {
		return err
	}
	treeReach(tree, "connection", "local")[fieldAccept] = value
	return nil
}

func setGroupUpdates(tree map[string]any, value string) error {
	if err := checkBoolean(value); err != nil {
		return err
	}
	treeReach(tree, "behavior")["group-updates"] = value
	return nil
}

// defaultDynamicPeerPrefixMax is the RFC 4486 prefix maximum assigned to each
// address family created via `create bgp peer ... family <list>`, matching the
// ExaBGP migration default so parsePeerFromTree accepts dynamic peers created
// with explicit families.
const defaultDynamicPeerPrefixMax = "10000"

// setFamilies enables each named family in the session's OPEN.
//
// The value is comma separated because the dispatcher binds exactly ONE token
// to a keyword, so a space-separated list would reach the handler as a run of
// tokens that name no keyword and be refused.
func setFamilies(tree map[string]any, value string) error {
	families := treeReach(tree, "session", "family")
	for name := range strings.SplitSeq(value, ",") {
		if _, known := family.LookupFamily(name); !known {
			return fmt.Errorf("no such address family: %q", name)
		}
		families[name] = map[string]any{
			"mode":   "enable",
			"prefix": map[string]any{"maximum": defaultDynamicPeerPrefixMax},
		}
	}
	return nil
}

// setGracefulRestart states the Restart Time this speaker advertises.
func setGracefulRestart(tree map[string]any, value string) error {
	// RFC 4724 Section 3: "Restart Time: This is the estimated time (in
	// seconds) it will take for the BGP session to be re-established after a
	// restart. This can be used to speed up routing convergence by its peer in
	// case that the BGP speaker does not come back after a restart." The field
	// is 12 bits wide in the same section's figure, so 4095 is its maximum.
	seconds, err := strconv.ParseUint(value, 10, 16)
	if err != nil || seconds > 4095 {
		return fmt.Errorf("a graceful restart time is 0 to 4095 seconds, got %q", value)
	}
	treeReach(tree, "session", "capability", "graceful-restart", "short-lived")["restart-time"] = value
	return nil
}

func checkBoolean(value string) error {
	if value == "true" || value == "false" {
		return nil
	}
	return fmt.Errorf("true or false, got %q", value)
}

// treeReach answers the container at the named path, creating each level the
// tree does not hold yet.
func treeReach(tree map[string]any, path ...string) map[string]any {
	node := tree
	for _, key := range path {
		child, ok := node[key].(map[string]any)
		if !ok {
			child = make(map[string]any)
			node[key] = child
		}
		node = child
	}
	return node
}
