// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Per-instance ACL expansion and deterministic tag bounding
// Related: verify.go -- uses expandChainACLTargets and desiredInstanceScopes for per-instance hidden-chain checks
// Related: reconcile_linux.go -- uses expandChainACLTargets for per-instance ACL planning and selective binding
// Related: backend_linux.go -- uses expandChainACLTargets for desired ACL tag discovery

package firewallvpp

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const instanceDefaultName = "default"

// chainACLTarget is one compiled VPP ACL target produced from a base filter
// chain. An unscoped chain produces one target with instance == "" and tag
// ze/<table>/<chain>; a chain carrying input-network-instance or
// output-network-instance produces one target per covered network instance with
// instance-scoped terms filtered and network-instance matches stripped.
type chainACLTarget struct {
	table    *firewall.Table
	chain    *firewall.Chain
	instance string
	tag      string
	input    bool
}

// aclInstanceTag builds the VPP ACL tag for an instance-scoped ACL as
// ze/<table>/<chain>/<inst>. When that raw string exceeds VPP's aclTagMaxLen
// (63 bytes), it compacts the prefix and appends a 16-hex-character SHA-256
// digest of (table, chain, instance) so tags remain bounded, deterministic,
// Ze-owned (ze/ prefix), and unique.
func aclInstanceTag(tableName, chainName, instanceName string) string {
	var tb textbuf.Buffer
	raw := tb.Str(aclTagPrefix).Str(tableName).Byte('/').Str(chainName).Byte('/').Str(instanceName).String()
	if len(raw) <= aclTagMaxLen {
		return raw
	}
	sum := sha256.Sum256([]byte(tableName + "\x00" + chainName + "\x00" + instanceName))
	var hexBuf [16]byte
	hex.Encode(hexBuf[:], sum[:8])
	const suffixSep = "-"
	maxPrefix := aclTagMaxLen - len(aclTagPrefix) - len(suffixSep) - len(hexBuf)
	body := raw[len(aclTagPrefix):]
	if len(body) > maxPrefix {
		body = body[:maxPrefix]
	}
	body = strings.TrimRight(body, "/-")
	tb.Reset()
	return tb.Str(aclTagPrefix).Str(body).Str(suffixSep).Str(string(hexBuf[:])).String()
}

func chainHasInstanceMatch(ch *firewall.Chain) bool {
	for i := range ch.Terms {
		for _, m := range ch.Terms[i].Matches {
			switch m.(type) {
			case firewall.MatchInputNetworkInstance, firewall.MatchOutputNetworkInstance:
				return true
			}
		}
	}
	return false
}

func termNetworkInstance(prefix string, ch *firewall.Chain, term *firewall.Term) (instance string, scoped bool, err error) {
	arriving := hookIsInput(ch.Hook)
	for _, m := range term.Matches {
		switch v := m.(type) {
		case firewall.MatchInputNetworkInstance:
			if !arriving {
				return "", false, opererr.New(
					prefix+": input-network-instance on hook "+ch.Hook.String()+" is not supported by backend vpp",
					"a VPP input ACL evaluates arriving packets only, so input-network-instance cannot match on an output hook",
					"move this term to a chain with hook input, forward, prerouting, or ingress, or "+kernelFix,
				)
			}
			if strings.TrimSpace(v.Name) == "" {
				return "", false, opererr.New(
					prefix+": input-network-instance requires a network instance name",
					"specify \"default\" or a configured network instance name",
					"set input-network-instance on this term",
				)
			}
			if scoped && instance != v.Name {
				return "", false, opererr.New(
					prefix+": more than one network instance in one term is not supported by backend vpp",
					"a packet arrives in one network instance, so two distinct instances cannot match together",
					"keep one network instance match in this term",
				)
			}
			instance = v.Name
			scoped = true
		case firewall.MatchOutputNetworkInstance:
			if arriving {
				return "", false, opererr.New(
					prefix+": output-network-instance on hook "+ch.Hook.String()+" is not supported by backend vpp",
					"a VPP input ACL runs before routing and does not know the output network instance",
					"move this term to a chain with hook output, postrouting, or egress, or "+kernelFix,
				)
			}
			if strings.TrimSpace(v.Name) == "" {
				return "", false, opererr.New(
					prefix+": output-network-instance requires a network instance name",
					"specify \"default\" or a configured network instance name",
					"set output-network-instance on this term",
				)
			}
			if scoped && instance != v.Name {
				return "", false, opererr.New(
					prefix+": more than one network instance in one term is not supported by backend vpp",
					"a packet leaves via one network instance, so two distinct instances cannot match together",
					"keep one network instance match in this term",
				)
			}
			instance = v.Name
			scoped = true
		}
	}
	return instance, scoped, nil
}

// expandChainACLTargets expands a base filter chain into one global target (when
// no term matches network-instance) or one target per covered network instance.
// When all terms in the chain carry a network-instance match, only the named
// instances get ACLs so sibling instances and default are not touched. When
// unscoped terms exist beside instance-scoped terms, default and every named
// instance in tbl.Topology receive an expanded ACL preserving chain order.
func expandChainACLTargets(tbl *firewall.Table, ch *firewall.Chain) ([]chainACLTarget, error) {
	if !ch.IsBase {
		return nil, nil
	}
	if ch.Type == firewall.ChainNAT {
		return nil, nil
	}
	arriving := hookIsInput(ch.Hook)
	if !chainHasInstanceMatch(ch) {
		return []chainACLTarget{{
			table:    tbl,
			chain:    ch,
			instance: "",
			tag:      aclTag(tbl.Name, ch.Name),
			input:    arriving,
		}}, nil
	}

	type classifiedTerm struct {
		term     firewall.Term
		instance string
		scoped   bool
	}
	classified := make([]classifiedTerm, 0, len(ch.Terms))
	namedSet := make(map[string]struct{})
	hasUnscoped := false

	for i := range ch.Terms {
		term := &ch.Terms[i]
		inst, scoped, err := termNetworkInstance(termLocation(tbl, ch, term), ch, term)
		if err != nil {
			return nil, err
		}
		if scoped {
			namedSet[inst] = struct{}{}
		} else {
			hasUnscoped = true
		}
		classified = append(classified, classifiedTerm{
			term:     stripNetworkInstanceMatches(term),
			instance: inst,
			scoped:   scoped,
		})
	}

	targetSet := make(map[string]struct{}, len(namedSet)+1)
	for inst := range namedSet {
		targetSet[inst] = struct{}{}
	}
	if hasUnscoped {
		targetSet[instanceDefaultName] = struct{}{}
		if tbl.Topology != nil {
			for i := range tbl.Topology.Instances {
				targetSet[tbl.Topology.Instances[i].Name] = struct{}{}
			}
		}
	}

	targets := make([]string, 0, len(targetSet))
	for inst := range targetSet {
		targets = append(targets, inst)
	}
	slices.Sort(targets)

	out := make([]chainACLTarget, 0, len(targets))
	for _, inst := range targets {
		instChain := *ch
		instChain.Terms = make([]firewall.Term, 0, len(classified))
		for i := range classified {
			ct := &classified[i]
			if ct.scoped && ct.instance != inst {
				continue
			}
			instChain.Terms = append(instChain.Terms, ct.term)
		}
		out = append(out, chainACLTarget{
			table:    tbl,
			chain:    &instChain,
			instance: inst,
			tag:      aclInstanceTag(tbl.Name, ch.Name, inst),
			input:    arriving,
		})
	}
	return out, nil
}

func stripNetworkInstanceMatches(term *firewall.Term) firewall.Term {
	cp := *term
	if len(term.Matches) == 0 {
		return cp
	}
	filtered := make([]firewall.Match, 0, len(term.Matches))
	for _, m := range term.Matches {
		switch m.(type) {
		case firewall.MatchInputNetworkInstance, firewall.MatchOutputNetworkInstance:
			continue
		default:
			filtered = append(filtered, m)
		}
	}
	cp.Matches = filtered
	return cp
}

func desiredInstanceScopes(desired []firewall.Table, arriving bool) []string {
	named := make(map[string]struct{})
	for i := range desired {
		tbl := &desired[i]
		if tbl.Topology != nil {
			for j := range tbl.Topology.Instances {
				if tbl.Topology.Instances[j].Name != "" && tbl.Topology.Instances[j].Name != instanceDefaultName {
					named[tbl.Topology.Instances[j].Name] = struct{}{}
				}
			}
		}
		for j := range tbl.Chains {
			ch := &tbl.Chains[j]
			if !filtersPackets(ch, arriving) {
				continue
			}
			for k := range ch.Terms {
				for _, m := range ch.Terms[k].Matches {
					switch v := m.(type) {
					case firewall.MatchInputNetworkInstance:
						if v.Name != "" && v.Name != instanceDefaultName {
							named[v.Name] = struct{}{}
						}
					case firewall.MatchOutputNetworkInstance:
						if v.Name != "" && v.Name != instanceDefaultName {
							named[v.Name] = struct{}{}
						}
					}
				}
			}
		}
	}
	extra := make([]string, 0, len(named))
	for name := range named {
		extra = append(extra, name)
	}
	slices.Sort(extra)
	return append([]string{instanceDefaultName}, extra...)
}
