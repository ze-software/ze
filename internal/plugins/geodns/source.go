// Design: docs/architecture/dns/geodns.md -- geodns source expansion and CIDR longest-prefix matcher
// Design: docs/architecture/dns/server-harness.md -- longest-prefix mechanism moved to
// internal/core/dnsserver; only the host-set label mapping stays geodns's.
// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: config.go -- parseGeoDNS reads source entries through parseGeoDNSSources
// Related: register.go -- registers validateGeoDNSSources under service/geodns

package geodns

import (
	"cmp"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/dnsserver"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	geodnsBlock        = "service/geodns"
	geodnsSourceList   = "service geodns source"
	sourceListKey      = "source"
	sourceFieldHostSet = "host-set"
	sourceKeyNone      = "none"
)

type geoSourceSpec struct {
	key     string
	hostSet string
}

type sourceOrigin struct {
	key     string
	hostSet string
}

// parseGeoDNSSources reads the service.geodns.source list from a delivered
// config map and expands @address-group keys together against groups.
func parseGeoDNSSources(raw any, groups policygroup.Lookup) ([]sourceEntry, error) {
	entries := configvalue.ListEntries(raw)
	if len(entries) == 0 {
		return nil, nil
	}
	specs := make([]geoSourceSpec, 0, len(entries))
	for _, entry := range entries {
		key, err := configvalue.EntryKey(entry.Key, entry.Fields)
		if err != nil {
			return nil, err
		}
		setName, _ := asString(entry.Fields, sourceFieldHostSet)
		specs = append(specs, geoSourceSpec{key: key, hostSet: setName})
	}
	slices.SortFunc(specs, compareGeoSourceSpecs)
	return expandGeoDNSSources(specs, groups)
}

// validateGeoDNSSources is the scoped original-tree validator for
// service/geodns source entries. Shared member, reference, and definition
// errors (unknown or broken @group, literal syntax or host bits, bare none
// key, all-empty-group list) are deferred to the whole-tree reference walk so
// startup preserves ExcludedBlock.LeftOut cause propagation. Once static
// resolution succeeds (or refuses a registered live source not rejected by the
// reference walk), GeoDNS-specific invariants (missing host-set, conflicting
// host-sets for the same canonical prefix) are enforced here.
func validateGeoDNSSources(tree *config.Tree) error {
	if tree == nil {
		return nil
	}
	svc := tree.GetContainer(configRootService)
	if svc == nil {
		return nil
	}
	if svc.IsInactive() {
		return nil
	}
	g := svc.GetContainer(pluginName)
	if g == nil {
		return nil
	}
	if g.IsInactive() {
		return nil
	}
	rawEntries := g.GetListOrdered(sourceListKey)
	if len(rawEntries) == 0 {
		return nil
	}
	specs := make([]geoSourceSpec, 0, len(rawEntries))
	for _, entry := range rawEntries {
		if entry.Value != nil {
			if entry.Value.IsInactive() {
				continue
			}
		}
		key := g.ListEntryKey(sourceListKey, entry.Key)
		hostSet := ""
		if entry.Value != nil {
			hostSet, _ = entry.Value.Get(sourceFieldHostSet)
		}
		specs = append(specs, geoSourceSpec{key: key, hostSet: hostSet})
	}
	if len(specs) == 0 {
		return nil
	}
	slices.SortFunc(specs, compareGeoSourceSpecs)
	keys := make([]string, len(specs))
	for i, spec := range specs {
		keys[i] = spec.key
	}
	lookup := policy.LookupFromPolicyTree(tree.GetContainer(policy.RootName))
	// refuse-by-default: guards expandGeoDNSSources -- DeferAddressValidationToReferenceWalk defers unknown, broken, and live-source @group, literal syntax/host bits, bare none keys, and all-empty lists to the whole-tree reference walk.
	if policy.DeferAddressValidationToReferenceWalk(geodnsSourceList, keys, lookup, true) {
		return nil
	}
	_, err := expandGeoDNSSources(specs, lookup)
	return err
}

// expandGeoDNSSources validates and expands the complete sorted source list
// together so an empty @standby key beside a real key is accepted while an
// all-empty key set is refused. Bare hosts normalize to /32 or /128, host bits
// and bare none keys are refused, identical (prefix, host-set) pairs merge, and
// conflicting host-sets for the same canonical prefix are refused naming both
// keys.
func expandGeoDNSSources(specs []geoSourceSpec, groups policygroup.Lookup) ([]sourceEntry, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	keys := make([]string, len(specs))
	for i, spec := range specs {
		if spec.key == sourceKeyNone {
			return nil, policygroup.NoneKeyError(geodnsSourceList)
		}
		if !isGeoDNSGroupRef(spec.key) {
			if err := policygroup.CheckLiteral(geodnsSourceList, spec.key, nil, true); err != nil {
				return nil, err
			}
		}
		keys[i] = spec.key
	}

	resolved, err := policygroup.ResolveStatic(geodnsSourceList, keys, groups)
	if err != nil {
		return nil, err
	}

	seen := make(map[netip.Prefix]sourceOrigin, len(resolved.IPv4)+len(resolved.IPv6))
	sources := make([]sourceEntry, 0, len(resolved.IPv4)+len(resolved.IPv6))
	for i, contribution := range resolved.Values {
		spec := specs[i]
		// Validate host-set presence even on dormant keys (@standby, @nobody,
		// EmptyComplements). Unknown host-set names are refused by the YANG
		// leafref on source/host-set (ze-geodns-conf.yang).
		if spec.hostSet == "" {
			return nil, missingHostSetError(spec.key)
		}
		for _, prefix := range contribution.IPv4 {
			if err := addGeoDNSSourcePrefix(&sources, seen, prefix, spec.key, spec.hostSet); err != nil {
				return nil, err
			}
		}
		for _, prefix := range contribution.IPv6 {
			if err := addGeoDNSSourcePrefix(&sources, seen, prefix, spec.key, spec.hostSet); err != nil {
				return nil, err
			}
		}
	}
	if len(sources) == 0 {
		return nil, nil
	}
	slices.SortFunc(sources, compareSourceEntries)
	return sources, nil
}

func isGeoDNSGroupRef(key string) bool {
	name, isRef := strings.CutPrefix(key, "@")
	if !isRef {
		return false
	}
	return policygroup.ValidName(name)
}

func addGeoDNSSourcePrefix(
	sources *[]sourceEntry,
	seen map[netip.Prefix]sourceOrigin,
	prefix netip.Prefix,
	key, hostSet string,
) error {
	if existing, duplicate := seen[prefix]; duplicate {
		if existing.hostSet == hostSet {
			return nil
		}
		return sourceCollisionError(prefix, existing.key, existing.hostSet, key, hostSet)
	}
	seen[prefix] = sourceOrigin{key: key, hostSet: hostSet}
	*sources = append(*sources, sourceEntry{Prefix: prefix, HostSet: hostSet})
	return nil
}

func missingHostSetError(key string) error {
	word := configtext.QuoteCommandWord(key)
	var tb textbuf.Buffer
	problem := tb.Str(geodnsSourceList).Byte(' ').Str(word).Str(" has no host-set").String()
	why := "Every GeoDNS source entry must name a host-set to answer matching clients."
	fix := tb.Reset().Str("set ").Str(geodnsSourceList).Byte(' ').Str(word).Str(" host-set <host-set>").String()
	return opererr.New(problem, why, fix)
}

func sourceCollisionError(prefix netip.Prefix, firstKey, firstSet, secondKey, secondSet string) error {
	firstWord := configtext.QuoteCommandWord(firstKey)
	secondWord := configtext.QuoteCommandWord(secondKey)
	var tb textbuf.Buffer
	problem := tb.Str(geodnsSourceList).Byte(' ').Str(firstWord).Str(" (host-set ").Str(firstSet).
		Str(") and ").Str(geodnsSourceList).Byte(' ').Str(secondWord).Str(" (host-set ").Str(secondSet).
		Str(") both map ").Prefix(prefix).String()
	why := "GeoDNS cannot choose a unique answer when two source entries assign different host-sets to the same prefix."
	fix := tb.Reset().Str("delete ").Str(geodnsSourceList).Byte(' ').Str(secondWord).String()
	return opererr.New(problem, why, fix)
}

func compareGeoSourceSpecs(a, b geoSourceSpec) int {
	return cmp.Compare(a.key, b.key)
}

func compareSourceEntries(a, b sourceEntry) int {
	if c := a.Prefix.Addr().Compare(b.Prefix.Addr()); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Prefix.Bits(), b.Prefix.Bits()); c != 0 {
		return c
	}
	return cmp.Compare(a.HostSet, b.HostSet)
}

// buildMatcher maps each source entry's host-set name to the core matcher's
// generic label, then builds the shared longest-prefix matcher.
func buildMatcher(sources []sourceEntry) *dnsserver.Matcher {
	entries := make([]dnsserver.Entry, len(sources))
	for i, s := range sources {
		entries[i] = dnsserver.Entry{Prefix: s.Prefix, Label: s.HostSet}
	}
	return dnsserver.BuildMatcher(entries)
}
