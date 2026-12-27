// Design: docs/architecture/api/commands.md -- policy inspection and dry-run handlers

package policy

import (
	"encoding/hex"
	"errors"
	"net/netip"
	"strconv"
	"strings"

	selectorpkg "github.com/ze-software/ze/internal/core/selector"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

type policyFilterRef struct {
	Name      string `json:"name"`
	Canonical string `json:"canonical"`
	Type      string `json:"type,omitempty"`
}

// policyChain is one direction of `show policy chain`. Final and FinalSource
// carry plugin.PolicyInfo's effective final unchanged, so the chain view and peer
// detail never disagree on a default reject (RFC 8212) or an undetermined final.
type policyChain struct {
	Filters     []policyFilterRef `json:"filters"`
	Final       string            `json:"final,omitempty"`
	FinalSource string            `json:"final-source,omitempty"`
}

func toPolicyChain(policy *plugin.PolicyInfo) *policyChain {
	if policy == nil {
		return nil
	}
	return &policyChain{Filters: toFilterRefs(policy.Filters), Final: policy.Final, FinalSource: policy.FinalSource}
}

const (
	bgpMinMessageLen = 19
	bgpMaxMessageLen = 65535
	policyDirImport  = "import"
	policyDirExport  = "export"

	// policyLeafDirection is the YANG leaf of `show policy chain` that holds
	// the direction (ze-policy-cmd.yang, the `direction` choice group).
	policyLeafDirection = "direction"
)

// noBGPConsequence says what these commands cannot do on a daemon that runs no
// BGP (plugin.BGPNotRunning).
const noBGPConsequence = "there is no peer whose policy can be shown or tested"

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

func peersInInstance(ctx *plugindispatch.CommandContext) ([]plugin.PeerInfo, *plugin.Response, error) {
	r := ctx.Reactor()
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
			"show bgp peer",
		)
		return nil, plugin.OperatorErrorResponse(fault), fault
	}
	return ii.PeersInInstance(inst), nil, nil
}

func handleShowPolicyChain(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if _, refusal, err := plugindispatch.RequireBGP(ctx, noBGPConsequence); err != nil {
		return refusal, err
	}
	inst := effectiveInstance(ctx)

	// The direction is the `direction` leaf of the command's choice modifier
	// group: the validator binds the word typed, import or export, to that
	// leaf (command.ValidateCommandArgs, ValidateModelArgs) and refuses a
	// second one; every other word was rewritten into `| limit peer <word>` or
	// refused by the dispatcher before this handler runs, so it reads no
	// positional word itself. Absent, both halves are shown.
	direction, _ := validated.Value(policyLeafDirection)

	selectors := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyPeer)
	matched, peersResp, peersErr := peersInInstance(ctx)
	if peersErr != nil {
		return peersResp, peersErr
	}
	for _, selector := range selectors {
		matched = filterPeersByPolicySelector(matched, selector)
	}

	if len(selectors) > 0 {
		if len(matched) == 0 {
			var tb textbuf.Buffer
			fault := opererr.New(
				tb.Str("peer not found: ").Str(selectors[len(selectors)-1]).String(),
				"no configured BGP peer matched the selector",
				instanceCommand("show bgp peer", inst),
			)
			return plugin.OperatorErrorResponse(fault), nil
		}
	}

	statementNames := configuredStatementNames(ctx.Reactor().GetConfigTree())

	type peerChain struct {
		Peer   string       `json:"peer"`
		Name   string       `json:"name,omitempty"`
		Import *policyChain `json:"import,omitempty"`
		Export *policyChain `json:"export,omitempty"`
	}

	chains := make([]peerChain, 0, len(matched))
	for i := range matched {
		p := &matched[i]
		entry := peerChain{
			Peer: p.Address.String(),
			Name: p.Name,
		}
		if direction == "" || direction == policyDirImport {
			entry.Import = annotateStatementChain(toPolicyChain(p.ImportPolicy), statementNames)
		}
		if direction == "" || direction == policyDirExport {
			entry.Export = annotateStatementChain(toPolicyChain(p.ExportPolicy), statementNames)
		}
		chains = append(chains, entry)
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"chains": chains,
		},
	}, nil
}

func isPolicyTestKeyword(tok string) bool {
	switch strings.ToLower(tok) {
	case policyDirImport, policyDirExport, "filter", "update", "source-asn4", "route-kind":
		return true
	default:
		return false
	}
}

type policyTestError string

func (e policyTestError) Error() string { return string(e) }

var (
	errMissingDirection  = policyTestError("missing direction (import or export)")
	errMissingFilterName = policyTestError("missing filter name after 'filter' keyword")
	errMissingUpdateHex  = policyTestError("missing UPDATE hex bytes after the 'update' keyword")
	errMissingASN4Value  = policyTestError("missing value after 'source-asn4' (true or false)")
	errInvalidASN4Value  = policyTestError("invalid source-asn4 value (expected true or false)")
	errMissingRouteKind  = policyTestError("missing value after 'route-kind' (learned or local)")
	errInvalidRouteKind  = policyTestError("invalid route-kind value (expected learned or local)")
	errImportRouteKind   = policyTestError("route-kind is only available for export; import has one policy answer")
	errRepeatedRouteKind = policyTestError("route-kind is accepted only once (learned or local)")
)

type policyTestArgs struct {
	direction     string
	filter        string
	hexPayload    string
	simulatedKind string
	asn4          bool
}

func parsePolicyTestArgs(args []string) (policyTestArgs, error) {
	parsed := policyTestArgs{asn4: true}

	i := 0
	for i < len(args) {
		switch strings.ToLower(args[i]) {
		case policyDirImport, policyDirExport:
			parsed.direction = strings.ToLower(args[i])
			i++
		case "filter":
			i++
			if i >= len(args) {
				return policyTestArgs{}, errMissingFilterName
			}
			parsed.filter = args[i]
			i++
		case "update":
			i++
			if i >= len(args) {
				return policyTestArgs{}, errMissingUpdateHex
			}
			if strings.EqualFold(args[i], "hex") {
				i++
				if i >= len(args) {
					return policyTestArgs{}, errMissingUpdateHex
				}
			}
			parsed.hexPayload = args[i]
			i++
		case "source-asn4":
			i++
			if i >= len(args) {
				return policyTestArgs{}, errMissingASN4Value
			}
			switch strings.ToLower(args[i]) {
			case "true":
				parsed.asn4 = true
			case "false":
				parsed.asn4 = false
			default:
				return policyTestArgs{}, errInvalidASN4Value
			}
			i++
		case "route-kind":
			if parsed.simulatedKind != "" {
				return policyTestArgs{}, errRepeatedRouteKind
			}
			i++
			if i >= len(args) {
				return policyTestArgs{}, errMissingRouteKind
			}
			switch args[i] {
			case "learned", "local":
				parsed.simulatedKind = args[i]
			default:
				return policyTestArgs{}, errInvalidRouteKind
			}
			i++
		default:
			var tb textbuf.Buffer
			return policyTestArgs{}, policyTestError(tb.Str("unexpected token ").Str(strconv.Quote(args[i])).Str(" (expected import, export, filter, update, source-asn4, or route-kind)").String())
		}
	}

	if parsed.direction == "" {
		return policyTestArgs{}, errMissingDirection
	}
	if parsed.direction == policyDirImport && parsed.simulatedKind != "" {
		return policyTestArgs{}, errImportRouteKind
	}
	if parsed.hexPayload == "" {
		return policyTestArgs{}, errMissingUpdateHex
	}

	return parsed, nil
}

func handleShowPolicyTest(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	parsed, err := parsePolicyTestArgs(validated.Tokens())
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(err,
			"policy test arguments are invalid", "The UPDATE was not tested.",
			"ze help show policy test")), nil
	}

	hexPayload := strings.TrimPrefix(parsed.hexPayload, "0x")
	hexPayload = strings.TrimPrefix(hexPayload, "0X")
	if len(hexPayload) > bgpMaxMessageLen*2 {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "BGP message too long (maximum 65535 bytes)",
		}, nil
	}
	raw, err := hex.DecodeString(hexPayload)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: "invalid hex: " + err.Error()}, nil //nolint:nilerr // operational error in Response
	}

	if len(raw) < bgpMinMessageLen {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "BGP message too short (minimum 19 bytes)",
		}, nil
	}

	if len(raw) > bgpMaxMessageLen {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "BGP message too long (maximum 65535 bytes)",
		}, nil
	}

	if raw[18] != 2 {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "not a BGP UPDATE message (type byte is not 2)",
		}, nil
	}

	updateBody := raw[bgpMinMessageLen:]

	if _, refusal, err := plugindispatch.RequireBGP(ctx, noBGPConsequence); err != nil {
		return refusal, err
	}
	inst := effectiveInstance(ctx)

	selectors := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyPeer)
	if len(selectors) == 0 {
		var fix textbuf.Buffer
		fix.Str(instanceCommand(cmdShowPolicyTest, inst)).Byte(' ').Str(parsed.direction).Str(" update <hex> | limit peer <peer>")
		fault := opererr.New(
			"no peer specified for policy test",
			"show policy test runs a dry-run against one peer's policy chain",
			fix.String(),
		)
		return plugin.OperatorErrorResponse(fault), nil
	}

	matched, peersResp, peersErr := peersInInstance(ctx)
	if peersErr != nil {
		return peersResp, peersErr
	}
	for _, selector := range selectors {
		matched = filterPeersByPolicySelector(matched, selector)
	}

	if len(matched) == 0 {
		var tb2 textbuf.Buffer
		fault := opererr.New(
			tb2.Str("peer not found: ").Str(selectors[len(selectors)-1]).String(),
			"no configured BGP peer matched the selector",
			instanceCommand("show bgp peer", inst),
		)
		return plugin.OperatorErrorResponse(fault), nil
	}

	if len(matched) > 1 {
		var problem, fix textbuf.Buffer
		problem.Str("selector matches multiple peers, narrow to one: ").Str(selectors[len(selectors)-1])
		fix.Str(instanceCommand(cmdShowPolicyTest, inst)).Byte(' ').Str(parsed.direction).Str(" update <hex> | limit peer <peer>")
		fault := opererr.New(
			problem.String(),
			"show policy test evaluates one peer's policy chain at a time",
			fix.String(),
		)
		return plugin.OperatorErrorResponse(fault), nil
	}

	peer := matched[0]

	dryRunner, ok := ctx.Reactor().(plugin.PolicyDryRunner)
	if !ok {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "reactor does not support policy dry-run",
		}, nil
	}

	result, err := dryRunner.PolicyDryRun(peer.PeerOwner, parsed.direction, parsed.filter, updateBody, parsed.asn4, parsed.simulatedKind)
	if err != nil {
		if refusal, ok := errors.AsType[*opererr.Error](err); ok {
			return plugin.OperatorErrorResponse(refusal), nil
		}
		//nolint:nilerr // operational error in Response
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  err.Error(),
		}, nil
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   result,
	}, nil
}

func filterPeersByPolicySelector(peers []plugin.PeerInfo, selector string) []plugin.PeerInfo {
	if selector == "*" {
		return peers
	}

	if filterIP, err := netip.ParseAddr(selector); err == nil {
		for i := range peers {
			if peers[i].Address == filterIP {
				return []plugin.PeerInfo{peers[i]}
			}
		}
		return nil
	}

	for i := range peers {
		if peers[i].Name == selector {
			return []plugin.PeerInfo{peers[i]}
		}
	}

	// selectorpkg.ParseASNSelector is the one declaration of the `as<N>` form,
	// shared with the selector every other peer command parses. It reads all
	// three RFC 5396 spellings, so `AS1.10` selects the peers `AS65546` does.
	if number, ok := selectorpkg.ParseASNSelector(selector); ok {
		var matched []plugin.PeerInfo
		for i := range peers {
			// A peer whose AS is not yet negotiated matches no AS selector.
			if peerAS, known := peers[i].PeerAS.ASN(); known && peerAS == number {
				matched = append(matched, peers[i])
			}
		}
		return matched
	}

	return nil
}

func toFilterRefs(canonicals []string) []policyFilterRef {
	if len(canonicals) == 0 {
		return nil
	}
	refs := make([]policyFilterRef, len(canonicals))
	for i, c := range canonicals {
		inactive := strings.TrimPrefix(c, "inactive:")
		name := inactive
		if _, after, ok := strings.Cut(inactive, ":"); ok {
			name = after
		}
		if c != inactive {
			var tb3 textbuf.Buffer
			name = tb3.Str("inactive:").Str(name).String()
		}
		refs[i] = policyFilterRef{Name: name, Canonical: c}
	}
	return refs
}

const (
	policyRootKey      = "policy"
	policyStatementKey = "statement"
)

func configuredStatementNames(cfgTree map[string]any) map[string]struct{} {
	if len(cfgTree) == 0 {
		return nil
	}
	policyMap, ok := cfgTree[policyRootKey].(map[string]any)
	// refuse-by-default: guards annotateStatementChain -- absent policy root leaves chain refs unannotated
	if !ok {
		return nil
	}
	stmtMap, ok := policyMap[policyStatementKey].(map[string]any)
	// refuse-by-default: guards annotateStatementChain -- absent statement map leaves chain refs unannotated
	if !ok {
		return nil
	}
	if len(stmtMap) == 0 {
		return nil
	}
	names := make(map[string]struct{}, len(stmtMap))
	for name := range stmtMap {
		if strings.HasPrefix(name, "@") {
			continue
		}
		names[name] = struct{}{}
	}
	return names
}

func annotateStatementChain(chain *policyChain, statementNames map[string]struct{}) *policyChain {
	if chain == nil {
		return nil
	}
	if len(statementNames) == 0 {
		return chain
	}
	for i := range chain.Filters {
		raw := strings.TrimPrefix(chain.Filters[i].Canonical, "inactive:")
		if prefix, after, ok := strings.Cut(raw, ":"); ok {
			if prefix == policyStatementKey {
				if _, exists := statementNames[after]; exists {
					chain.Filters[i].Type = policyStatementKey
				}
			}
			continue
		}
		if _, exists := statementNames[raw]; exists {
			chain.Filters[i].Type = policyStatementKey
		}
	}
	return chain
}
