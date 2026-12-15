// Design: docs/architecture/address-group-owner.md -- show firewall ruleset provenance enricher
// Related: dns_cache.go -- supplies DNS address-to-hostname provenance
// Related: internal/core/policygroup/setname.go -- SetNames declared once and shared with firewall lowering

package addressgroup

import (
	"maps"

	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// nothingToAdd is an empty map rather than nil so registerProxyEnrichers merges
// cleanly with maps.Copy without signaling an uninitialized result.
var nothingToAdd = map[string]any{}

const (
	enrichCommand = "show firewall ruleset"
	enrichKey     = "address-group"

	keySets       = "sets"
	keyElements   = "elements"
	keyValue      = "value"
	keySourceName = "source-name"
	keyName       = "name"
)

// setProvenance holds either per-address provenance (for DNS groups, mapping
// each resolved address to its supplying DNS name) or a uniform source label
// (for URL groups, naming the configured URL).
type setProvenance struct {
	byAddress map[string]string
	fallback  string
}

func (p setProvenance) labelFor(elementValue string) (string, bool) {
	if len(p.byAddress) > 0 {
		if label, found := p.byAddress[elementValue]; found {
			return label, true
		}
	}
	if p.fallback != "" {
		return p.fallback, true
	}
	return "", false
}

// enrichShow augments `show firewall ruleset` sets whose names match
// policygroup.SetNames(groupName) (AC-25), attaching the supplying DNS name or
// URL source label to each element while copying all unrelated sets untouched.
func (o *owner) enrichShow(command, key, _ string, base map[string]any) (map[string]any, error) {
	if command != enrichCommand {
		return nothingToAdd, nil
	}
	if key != enrichKey {
		return nothingToAdd, nil
	}
	sets, ok := base[keySets].([]any)
	// refuse-by-default: guards enrichSet -- non-slice sets key has no ruleset sets to enrich
	if !ok {
		return nothingToAdd, nil
	}
	if len(sets) == 0 {
		return nothingToAdd, nil
	}

	bySet := o.provenanceBySet()
	if len(bySet) == 0 {
		return nothingToAdd, nil
	}

	out := make([]any, 0, len(sets))
	touched := false
	for _, raw := range sets {
		setMap, ok := raw.(map[string]any)
		if !ok {
			out = append(out, raw)
			continue
		}
		setName, _ := setMap[keyName].(string)
		prov, mine := bySet[setName]
		if !mine {
			out = append(out, raw)
			continue
		}
		enriched, changed := enrichSet(setMap, prov)
		touched = touched || changed
		out = append(out, enriched)
	}
	if !touched {
		return nothingToAdd, nil
	}
	return map[string]any{keySets: out}, nil
}

func enrichSet(set map[string]any, prov setProvenance) (map[string]any, bool) {
	elements, ok := set[keyElements].([]any)
	if !ok {
		return set, false
	}
	if len(elements) == 0 {
		return set, false
	}

	out := make([]any, 0, len(elements))
	changed := false
	for _, raw := range elements {
		element, ok := raw.(map[string]any)
		if !ok {
			out = append(out, raw)
			continue
		}
		value, _ := element[keyValue].(string)
		label, found := prov.labelFor(value)
		if !found {
			out = append(out, raw)
			continue
		}
		copied := make(map[string]any, len(element)+1)
		maps.Copy(copied, element)
		copied[keySourceName] = label
		out = append(out, copied)
		changed = true
	}
	if !changed {
		return set, false
	}

	copied := make(map[string]any, len(set))
	maps.Copy(copied, set)
	copied[keyElements] = out
	return copied, true
}

// provenanceBySet maps each sourced group's deterministic kernel set names
// (from policygroup.SetNames) to its element provenance.
func (o *owner) provenanceBySet() map[string]setProvenance {
	o.mu.Lock()
	cfg := o.snapshotCfg
	o.mu.Unlock()

	if len(cfg.groups) == 0 {
		return nil
	}
	out := make(map[string]setProvenance, len(cfg.groups)*2)
	for i := range cfg.groups {
		g := &cfg.groups[i]
		v4Name, v6Name := policygroup.SetNames(g.Name)
		switch g.Source.Kind {
		case sourceKindDNS:
			byAddr := o.dns.provenance(g.Name, g.DNSNames)
			if len(byAddr) == 0 {
				continue
			}
			prov := setProvenance{byAddress: byAddr}
			out[v4Name] = prov
			out[v6Name] = prov
		case sourceKindURL:
			if g.URL == "" {
				continue
			}
			prov := setProvenance{fallback: g.URL}
			out[v4Name] = prov
			out[v6Name] = prov
		case sourceKindCountry:
			if len(g.Countries) == 0 {
				continue
			}
			var tb textbuf.Buffer
			tb.Str("country:").Join(g.Countries, ",")
			prov := setProvenance{fallback: tb.String()}
			out[v4Name] = prov
			out[v6Name] = prov
		}
	}
	return out
}
