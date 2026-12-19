// Design: docs/architecture/config/syntax.md — config variable substitution for dynamic peers
// Related: library_chains.go — compileLibraryChain, which marks a templated chain
// Related: peers.go — validateChainNames, which judges a templated member at load
// Related: ../reactor/reactor_dynamic.go — resolveDynamicPolicy, which resolves and compiles per peer

package bgpconfig

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// chainVariables are the config variables a dynamic peer resolves in a chain
// member's name (reactor resolveFilterVars), each with the pattern its value
// takes: an AS number, or an address in either family.
var chainVariables = []struct{ name, value string }{
	{"$remote_as", `[0-9]+`},
	{"$local_as", `[0-9]+`},
	{"$remote_ip", `[0-9A-Fa-f.:]+`},
}

// attachmentExport is the export chain's attachment, the one a loop-detection
// ref is refused at: loop detection is an ingress stage.
const attachmentExport = "bgp export"

// isTemplatedMember reports whether a chain member names its filter through a
// config variable.
func isTemplatedMember(name string) bool { return strings.ContainsRune(name, '$') }

// templatedPattern answers the pattern every name the member can resolve to
// matches, or an error naming a `$` that starts no variable Ze resolves.
// The scan is bounded by the name's length.
func templatedPattern(name string) (*regexp.Regexp, error) {
	var pattern strings.Builder
	pattern.WriteString("^")
	rest := name
	for {
		at := strings.IndexByte(rest, '$')
		if at < 0 {
			pattern.WriteString(regexp.QuoteMeta(rest))
			break
		}
		pattern.WriteString(regexp.QuoteMeta(rest[:at]))
		rest = rest[at:]
		value, length := variableAt(rest)
		if length == 0 {
			return nil, fmt.Errorf("%q holds %s, which is not a variable Ze resolves; the variables are $remote_as, $local_as and $remote_ip",
				name, variableToken(rest))
		}
		pattern.WriteString(value)
		rest = rest[length:]
	}
	pattern.WriteString("$")
	return regexp.Compile(pattern.String())
}

// variableAt answers the value pattern and the length of the variable that
// text starts with, or a zero length when it starts none. A variable followed
// by a letter, digit or underscore is a longer, unknown token.
func variableAt(text string) (string, int) {
	for _, v := range chainVariables {
		if !strings.HasPrefix(text, v.name) {
			continue
		}
		if len(text) > len(v.name) {
			if isTokenByte(text[len(v.name)]) {
				continue
			}
		}
		return v.value, len(v.name)
	}
	return "", 0
}

// variableToken answers the `$`-led token text starts with, for an error.
func variableToken(text string) string {
	end := 1
	for end < len(text) && isTokenByte(text[end]) {
		end++
	}
	return text[:end]
}

func isTokenByte(c byte) bool {
	return c == '_' || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') || ('0' <= c && c <= '9')
}

// checkTemplatedMember judges, at load, a chain member naming its filter
// through a config variable. Only a dynamic group resolves variables, from the
// peer's OPEN, so a static peer is refused. The name's variables must be ones
// Ze resolves, and some instance under the policy root must match the
// pattern: an unqualified name no instance can match is refused, as an
// unknown plain name is (policy.Registry.ValidateName). A qualified name no
// instance of that qualifier's type matches is a plugin's filter: pluginFilter
// is true, and the caller judges it as one (judgeKnownChainRef). So is every
// name of a plugin that registered that its names take no variable, before the
// variable or the chain's owner is judged: naming a variable Ze resolves, or a
// dynamic group, would only bring the operator to that refusal. Which
// concrete filter a peer names, and whether the attachment admits it, is
// judged when the peer resolves the chain (templatedChain.CompileResolved).
func checkTemplatedMember(reg *policy.Registry, name string, dynamic bool, context string) (pluginFilter bool, err error) {
	if strings.HasPrefix(name, policychain.BuiltinNextHopPrefix+":") {
		return false, fmt.Errorf("%s: unknown built-in next-hop reference %q; valid built-in next-hop references are %s, %s, and %s",
			context, name, policychain.BuiltinNextHopSelf, policychain.BuiltinNextHopUnchanged, policychain.BuiltinNextHopAuto)
	}
	prefix, _, qualified := strings.Cut(name, ":")
	if qualified {
		if filterapi.FilterNamesTakeNoVariable(prefix) {
			return true, nil
		}
	}
	if !dynamic {
		return false, fmt.Errorf("%s: %q names a filter through a config variable, which only a dynamic group resolves (from the peer's OPEN); "+
			"name the filter itself, or move the chain to a dynamic group", context, name)
	}
	pattern, err := templatedPattern(filterInstanceName(name))
	if err != nil {
		return false, fmt.Errorf("%s: %w", context, err)
	}
	typesMap := registry.FilterTypesMap()
	for _, candidate := range reg.Names() {
		if !pattern.MatchString(candidate) {
			continue
		}
		if qualified {
			entry, _ := reg.Lookup(candidate)
			if !namesFilterType(prefix, entry.Type, typesMap) {
				continue
			}
		}
		return false, nil
	}
	if qualified {
		return true, nil
	}
	return false, fmt.Errorf("%s: %q names no filter: no instance under the %s root matches it once its variables are resolved; "+
		"define one, for instance policy { statement %s { ... } } with the AS a peer announces in place of the variable",
		context, name, policy.RootName, name)
}

// templatedChain compiles, per dynamic peer, a template chain that names a
// member through a config variable (filterapi.TemplatedChain). It holds only
// comparable values, so two built from the same config are reflect.DeepEqual
// and a reload that changes nothing swaps nothing.
type templatedChain struct {
	reg        *policy.Registry
	bases      policychain.Bases
	attachment string
	context    string
	// members indexes the refs that named their filter through a variable.
	members []int
	// conditional names the members plugins inserted under a session
	// condition, judged per peer once its OPEN gives its AS (insertForPeer).
	conditional []sessionMember
}

// sessionMember is a member a plugin inserted into a dynamic group's
// template under a session condition (rpc.FilterInsertion.Session): it stays
// in a member's chain only where the condition holds for that member's facts.
type sessionMember struct {
	filter    string
	condition []rpc.FilterSessionFact
}

var _ filterapi.TemplatedChain = (*templatedChain)(nil)

// CompileResolved judges and compiles resolved, the template chain with the
// peer's variables replaced, as a static peer's chain is judged and compiled
// at load: each resolved member is canonicalized and bound to its stage
// (canonicalizeFilterRefs), checked (validateChainNames), and the chain is
// compiled (compileLibraryChain). A refusal answers the error and a policy
// whose library rejects every route, for the caller to install.
func (c *templatedChain) CompileResolved(resolved filterapi.Policy, peer filterapi.PeerFilterInfo) (filterapi.Policy, error) {
	compiled, err := c.compile(resolved, peer)
	if err == nil {
		return compiled, nil
	}
	closed, closeErr := policychain.Compile(c.attachment, c.reg, nil, policy.FinalReject, c.bases)
	if closeErr != nil {
		panic("BUG: bgpconfig: a chain of no member with final deny does not compile: " + closeErr.Error())
	}
	return compiled.WithLibrary(closed), err
}

func (c *templatedChain) compile(resolved filterapi.Policy, peer filterapi.PeerFilterInfo) (filterapi.Policy, error) {
	refs, bound, members, implied, err := c.keepHolding(resolved, peer)
	if err != nil {
		return resolved, err
	}
	for _, i := range members {
		if err := validateChainNamesCollected(c.reg, refs[i:i+1], false, c.attachment, c.context, nil); err != nil {
			return resolved.WithFailedMember(refs[i].Name), err
		}
		canonical, binding := canonicalizeFilterRefs(refs[i:i+1], c.reg)
		refs[i] = canonical[0]
		if len(binding) > 0 && binding[0] && !refs[i].Inactive && c.attachment == attachmentExport {
			// The load refuses a written export loop ref
			// (validateExportPolicyReferences); one a variable names is known
			// only now. compileLibraryChain skips a bound ref as an ingress
			// stage, so without this the export would run as if it had passed.
			return resolved.WithFailedMember(refs[i].Name), fmt.Errorf("%s: export filter %s is only supported on import; its ingress check does not run on export, "+
				"so this peer rejects every route it would send.\nRemove it from the dynamic group's export filters, "+
				"or deactivate it there in the configuration editor", c.context, refs[i].Name)
		}
		if binding != nil {
			if bound == nil {
				bound = make([]bool, len(refs))
			}
			bound[i] = binding[0]
		}
	}
	updated := resolved.WithBoundFilters(refs, bound).WithImpliedList(implied)
	return compileLibraryChain(updated, c.reg, c.bases, c.attachment, c.context)
}

// keepHolding answers the refs, bindings, variable-resolved member indexes, and
// surviving implied-filter entries of resolved, less each member a plugin
// inserted under a session condition that does not hold for peer
// (policyview.SessionConditionHolds), in chain order. Built-in next-hop:* steps
// and trailing next-hop:auto implied metadata are always retained. The variables
// are already resolved, so the names no longer show which members those are.
// The answer owns new slices; resolved's borrowed ones are never written.
func (c *templatedChain) keepHolding(resolved filterapi.Policy, peer filterapi.PeerFilterInfo) ([]policy.Ref, []bool, []int, []filterapi.ImpliedFilter, error) {
	bindings := resolved.Bindings()
	refs := make([]policy.Ref, 0, len(resolved.Filters()))
	var bound []bool
	if bindings != nil {
		bound = make([]bool, 0, len(bindings))
	}
	var members []int
	var dropped []string
	for i, ref := range resolved.Filters() {
		holds, err := c.conditionHolds(ref.Name, peer)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		if !holds {
			dropped = append(dropped, ref.Name)
			continue
		}
		if slices.Contains(c.members, i) {
			members = append(members, len(refs))
		}
		refs = append(refs, ref)
		if bindings != nil {
			bound = append(bound, bindings[i])
		}
	}
	implied := filterSurvivingImplied(resolved.Implied(), dropped)
	return refs, bound, members, implied, nil
}

// filterSurvivingImplied removes implied entries whose ref was dropped because
// its session condition did not hold for this dynamic peer, while keeping every
// surviving implied member (including trailing next-hop:auto).
func filterSurvivingImplied(implied []filterapi.ImpliedFilter, dropped []string) []filterapi.ImpliedFilter {
	if len(dropped) == 0 {
		return implied
	}
	if len(implied) == 0 {
		return implied
	}
	kept := make([]filterapi.ImpliedFilter, 0, len(implied))
	for _, entry := range implied {
		if slices.Contains(dropped, entry.Ref) {
			continue
		}
		kept = append(kept, entry)
	}
	return kept
}

// conditionHolds reports whether the member named name stays in the peer's
// chain: true for a member no session condition placed.
func (c *templatedChain) conditionHolds(name string, peer filterapi.PeerFilterInfo) (bool, error) {
	for i := range c.conditional {
		if c.conditional[i].filter == name {
			return policyview.SessionConditionHolds(c.conditional[i].condition, peer)
		}
	}
	return true, nil
}
