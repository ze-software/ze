// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- Rule 2 and Rule 2b, WireGuard source-access producer table
// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: register.go -- plugin registration, config-time builder, and engine lifecycle
// Related: doctor.go -- kernel table readback readiness check

// Package wireguard implements the firewall-wireguard plugin, which augments
// WireGuard interfaces with allow-from and deny-from lists and enforces them
// through a reserved firewall table.
package wireguard

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	pluginName         = "firewall-wireguard"
	tableOwner         = "firewall-wireguard"
	tableName          = "ze_wireguard_source_access"
	inputChainName     = "input"
	configRoot         = "interface/wireguard"
	ifaceRoot          = "interface"
	wireguardList      = "wireguard"
	dependencyFirewall = "firewall"
	leafAllowFrom      = "allow-from"
	leafDenyFrom       = "deny-from"
	leafListenPort     = "listen-port"
	protocolUDP        = "udp"
	ifaceWireguardPath = "interface wireguard "
)

// maxSetElements caps the per-set prefix count lowered into one firewall
// interval set, matching firewall/config.go. It is a var so tests can lower it
// without constructing tens of thousands of prefixes.
var maxSetElements = 65536

// wireguardRule holds one WireGuard interface's validated port and disjoint
// winning source-access regions ready for lowering into firewall terms and sets.
type wireguardRule struct {
	Name    string
	Port    uint16
	Regions sourceaccess.RegionSet
}

// buildTablesFromTree lowers a candidate configuration tree into the reserved
// WireGuard source-access firewall table without mutating tree. Returns
// (nil, nil) when no WireGuard interface requires packet filtering.
//
// Safe for concurrent use.
func buildTablesFromTree(tree *config.Tree) ([]firewall.Table, error) {
	rules, err := parseWireguardTree(tree)
	if err != nil {
		return nil, err
	}
	tables := buildTables(rules)
	if len(tables) == 0 {
		return nil, nil
	}
	if err := firewall.ValidateTables(tables); err != nil {
		return nil, err
	}
	return tables, nil
}

// validateWireguardTree validates every WireGuard interface's source-access
// configuration across commit, reload, start, and `ze config validate`.
func validateWireguardTree(tree *config.Tree) error {
	_, err := buildTablesFromTree(tree)
	return err
}

// parseWireguardTree extracts active WireGuard interfaces and policy groups
// from tree without mutating it.
func parseWireguardTree(tree *config.Tree) ([]wireguardRule, error) {
	// refuse-by-default: guards firewall.RegisterConfigTableBuilder -- a nil tree holds no WireGuard configuration
	if tree == nil {
		return nil, nil
	}
	ifaceTree := tree.GetContainer(ifaceRoot)
	// refuse-by-default: guards firewall.RegisterConfigTableBuilder -- absent interface container holds no WireGuard list
	if ifaceTree == nil {
		return nil, nil
	}
	// refuse-by-default: guards firewall.RegisterConfigTableBuilder -- inactive interface container holds no active WireGuard list
	if ifaceTree.IsInactive() {
		return nil, nil
	}
	entries := ifaceTree.GetList(wireguardList)
	if len(entries) == 0 {
		return nil, nil
	}
	wgMap := make(map[string]any, len(entries))
	for name, entry := range entries {
		if entry == nil {
			continue
		}
		if entry.IsInactive() {
			continue
		}
		wgMap[name] = entry.ToPluginMap()
	}
	if len(wgMap) == 0 {
		return nil, nil
	}

	policyRoot := tree.GetContainer(policy.RootName)
	groups := policygroup.FromLookupData(func(kind, name string) (map[string]any, bool) {
		if policyRoot == nil {
			return nil, false
		}
		if policyRoot.IsInactive() {
			return nil, false
		}
		entry := policyRoot.GetList(kind)[name]
		if entry == nil {
			return nil, false
		}
		if entry.IsInactive() {
			return nil, false
		}
		return entry.ToPluginMap(), true
	})

	return parseWireguardMap(wgMap, groups)
}

// parseWireguardSections extracts WireGuard interfaces and policy groups from
// delivered plugin config sections in either order.
func parseWireguardSections(sections []sdk.ConfigSection) ([]wireguardRule, error) {
	var wgRoot map[string]any
	var hasWG bool
	var groups policygroup.Lookup

	for _, section := range sections {
		switch section.Root {
		case configRoot:
			var root map[string]any
			if err := json.Unmarshal([]byte(section.Data), &root); err != nil {
				return nil, fmt.Errorf("firewall-wireguard: decode %s: %w", section.Root, err)
			}
			wgRoot = root
			hasWG = true
		case policy.RootName:
			var root map[string]any
			if err := json.Unmarshal([]byte(section.Data), &root); err != nil {
				return nil, fmt.Errorf("firewall-wireguard: decode %s: %w", section.Root, err)
			}
			pol := configvalue.Section(policy.RootName, root)
			if pol == nil {
				pol = map[string]any{}
			}
			groups = policygroup.FromSection(pol)
		default:
			continue
		}
	}
	if !hasWG {
		return nil, nil
	}
	if !groups.Delivered() {
		groups = policygroup.FromSection(map[string]any{})
	}
	wgMap := extractWireguardMap(wgRoot)
	if len(wgMap) == 0 {
		return nil, nil
	}
	return parseWireguardMap(wgMap, groups)
}

func extractWireguardMap(root map[string]any) map[string]any {
	if len(root) == 0 {
		return nil
	}
	if ifaceMap, ok := root[ifaceRoot].(map[string]any); ok {
		if wgMap, ok := ifaceMap[wireguardList].(map[string]any); ok {
			return wgMap
		}
		return nil
	}
	if wgMap, ok := root[wireguardList].(map[string]any); ok {
		return wgMap
	}
	return nil
}

func parseWireguardMap(wgMap map[string]any, groups policygroup.Lookup) ([]wireguardRule, error) {
	names := make([]string, 0, len(wgMap))
	for name := range wgMap {
		if strings.HasPrefix(name, "$") {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)

	var rules []wireguardRule
	var tb textbuf.Buffer
	for _, name := range names {
		entry, ok := wgMap[name].(map[string]any)
		if !ok {
			continue
		}
		allow := sourceaccess.Members(entry, leafAllowFrom)
		deny := sourceaccess.Members(entry, leafDenyFrom)
		if allow == nil && deny == nil {
			continue
		}
		port, err := parseListenPort(name, entry)
		if err != nil {
			return nil, err
		}
		path := tb.Reset().Str(ifaceWireguardPath).Str(name).String()
		regions, err := sourceaccess.BuildRegions(path, allow, deny, groups)
		if err != nil {
			return nil, err
		}
		if err := checkRegionLimits(name, &regions); err != nil {
			return nil, err
		}
		rules = append(rules, wireguardRule{
			Name:    name,
			Port:    port,
			Regions: regions,
		})
	}
	return rules, nil
}

func parseListenPort(name string, entry map[string]any) (uint16, error) {
	raw, present := entry[leafListenPort]
	if !present {
		return 0, missingListenPortError(name)
	}
	var tb textbuf.Buffer
	var port uint64
	switch v := raw.(type) {
	case string:
		if v == "" {
			return 0, missingListenPortError(name)
		}
		parsed, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return 0, invalidListenPortError(name, v)
		}
		port = parsed
	case float64:
		if v < 0 {
			return 0, invalidListenPortError(name, strconv.FormatFloat(v, 'f', -1, 64))
		}
		if v > 65535 {
			return 0, invalidListenPortError(name, strconv.FormatFloat(v, 'f', -1, 64))
		}
		if v != float64(uint64(v)) {
			return 0, invalidListenPortError(name, strconv.FormatFloat(v, 'f', -1, 64))
		}
		port = uint64(v)
	case int:
		if v < 0 {
			return 0, invalidListenPortError(name, tb.Reset().Int(int64(v)).String())
		}
		if v > 65535 {
			return 0, invalidListenPortError(name, tb.Reset().Int(int64(v)).String())
		}
		port = uint64(v)
	case uint16:
		port = uint64(v)
	case uint64:
		if v > 65535 {
			return 0, invalidListenPortError(name, tb.Reset().Uint(v).String())
		}
		port = v
	default:
		return 0, missingListenPortError(name)
	}
	if port == 0 {
		return 0, missingListenPortError(name)
	}
	return uint16(port), nil //nolint:gosec // bounded above to 1..65535
}

func missingListenPortError(name string) error {
	var tb textbuf.Buffer
	problem := tb.Reset().Str(ifaceWireguardPath).Str(name).
		Str(" configures a source access list without an explicit nonzero listen-port").String()
	why := "Without a fixed listen-port, WireGuard picks an ephemeral UDP port that the firewall cannot match."
	fix := tb.Reset().Str("set ").Str(ifaceWireguardPath).Str(name).Str(" listen-port <1..65535>").String()
	return opererr.New(problem, why, fix)
}

func invalidListenPortError(name, raw string) error {
	var tb textbuf.Buffer
	problem := tb.Reset().Str(ifaceWireguardPath).Str(name).
		Str(" listen-port ").Quoted(raw).Str(" is not a valid UDP port").String()
	why := "WireGuard source access rules match UDP destination port 1..65535."
	fix := tb.Reset().Str("set ").Str(ifaceWireguardPath).Str(name).Str(" listen-port <1..65535>").String()
	return opererr.New(problem, why, fix)
}

func checkRegionLimits(name string, regions *sourceaccess.RegionSet) error {
	checks := []struct {
		list     string
		family   string
		prefixes []netip.Prefix
	}{
		{leafDenyFrom, "IPv4", regions.IPv4.Deny},
		{leafDenyFrom, "IPv6", regions.IPv6.Deny},
		{leafAllowFrom, "IPv4", regions.IPv4.Allow},
		{leafAllowFrom, "IPv6", regions.IPv6.Allow},
	}
	for _, c := range checks {
		if len(c.prefixes) <= maxSetElements {
			continue
		}
		var tb textbuf.Buffer
		problem := tb.Reset().Str(ifaceWireguardPath).Str(name).Byte(' ').Str(c.list).
			Str(" expands to ").Int(int64(len(c.prefixes))).Byte(' ').Str(c.family).
			Str(" prefixes, exceeding the limit of ").Int(int64(maxSetElements)).Str(" elements per firewall set").String()
		why := "Overlapping allow-from and deny-from lists split into disjoint prefixes per family for the firewall set, and the resulting set exceeds the backend element limit."
		fix := tb.Reset().Str("simplify ").Str(ifaceWireguardPath).Str(name).
			Str(" allow-from and deny-from to reduce overlapping prefixes").String()
		return opererr.New(problem, why, fix)
	}
	return nil
}

// buildTables lowers validated WireGuard source-access rules into the single
// reserved inet input-hook table. Returns nil when no rule emits any filtering
// term (for example when no interface carries a list or only deny-from [ none ]).
func buildTables(rules []wireguardRule) []firewall.Table {
	if len(rules) == 0 {
		return nil
	}
	sorted := slices.Clone(rules)
	slices.SortFunc(sorted, func(a, b wireguardRule) int {
		return strings.Compare(a.Name, b.Name)
	})

	matchUDP := firewall.MatchProtocol{Protocol: protocolUDP}
	var sets []firewall.Set
	var terms []firewall.Term

	for i := range sorted {
		r := &sorted[i]
		id := sanitizeName(r.Name)
		portMatch := firewall.MatchDestinationPort{
			Ranges: []firewall.PortRange{{Lo: r.Port, Hi: r.Port}},
		}

		if len(r.Regions.IPv4.Deny) > 0 {
			setName := wireguardSetName(id, "deny_v4")
			sets = append(sets, prefixSet(setName, firewall.SetTypeIPv4, r.Regions.IPv4.Deny))
			terms = append(terms, dropSetTerm(setName, matchUDP, portMatch))
		}
		if len(r.Regions.IPv6.Deny) > 0 {
			setName := wireguardSetName(id, "deny_v6")
			sets = append(sets, prefixSet(setName, firewall.SetTypeIPv6, r.Regions.IPv6.Deny))
			terms = append(terms, dropSetTerm(setName, matchUDP, portMatch))
		}
		if r.Regions.AllowWritten && len(r.Regions.IPv4.Allow) > 0 {
			setName := wireguardSetName(id, "allow_v4")
			sets = append(sets, prefixSet(setName, firewall.SetTypeIPv4, r.Regions.IPv4.Allow))
			terms = append(terms, acceptSetTerm(setName, matchUDP, portMatch))
		}
		if r.Regions.AllowWritten && len(r.Regions.IPv6.Allow) > 0 {
			setName := wireguardSetName(id, "allow_v6")
			sets = append(sets, prefixSet(setName, firewall.SetTypeIPv6, r.Regions.IPv6.Allow))
			terms = append(terms, acceptSetTerm(setName, matchUDP, portMatch))
		}
		if r.Regions.AllowWritten {
			terms = append(terms, firewall.Term{
				Name:    wireguardSetName(id, "default_drop"),
				Matches: []firewall.Match{matchUDP, portMatch},
				Actions: []firewall.Action{firewall.Counter{}, firewall.Drop{}},
			})
		}
	}
	if len(terms) == 0 {
		return nil
	}

	return []firewall.Table{{
		Name:   tableName,
		Family: firewall.FamilyInet,
		Chains: []firewall.Chain{{
			Name:     inputChainName,
			IsBase:   true,
			Type:     firewall.ChainFilter,
			Hook:     firewall.HookInput,
			Priority: 0,
			Policy:   firewall.PolicyAccept,
			Terms:    terms,
		}},
		Sets: sets,
	}}
}

func prefixSet(name string, setType firewall.SetType, prefixes []netip.Prefix) firewall.Set {
	elems := make([]firewall.SetElement, len(prefixes))
	for i, p := range prefixes {
		elems[i] = firewall.SetElement{Value: p.String()}
	}
	return firewall.Set{
		Name:     name,
		Type:     setType,
		Flags:    firewall.SetFlagInterval,
		Elements: elems,
	}
}

func dropSetTerm(name string, proto firewall.MatchProtocol, port firewall.MatchDestinationPort) firewall.Term {
	return firewall.Term{
		Name: name,
		Matches: []firewall.Match{
			proto,
			port,
			firewall.MatchInSet{SetName: name, MatchField: firewall.SetFieldSourceAddr},
		},
		Actions: []firewall.Action{firewall.Counter{}, firewall.Drop{}},
	}
}

func acceptSetTerm(name string, proto firewall.MatchProtocol, port firewall.MatchDestinationPort) firewall.Term {
	return firewall.Term{
		Name: name,
		Matches: []firewall.Match{
			proto,
			port,
			firewall.MatchInSet{SetName: name, MatchField: firewall.SetFieldSourceAddr},
		},
		Actions: []firewall.Action{firewall.Accept{}},
	}
}

func wireguardSetName(sanitizedIface, suffix string) string {
	var tb textbuf.Buffer
	return tb.Str("wg_").Str(sanitizedIface).Byte('_').Str(suffix).String()
}

// sanitizeName maps an interface name into an injective firewall identifier
// suffix matching firewall.ValidateName.
func sanitizeName(name string) string {
	const hexDigits = "0123456789abcdef"
	var tb textbuf.Buffer
	for i := range len(name) {
		c := name[i]
		if isSafeIdentByte(c) {
			tb.Byte(c)
			continue
		}
		tb.Str("_x").Byte(hexDigits[c>>4]).Byte(hexDigits[c&0x0f]).Byte('_')
	}
	return tb.String()
}

func isSafeIdentByte(c byte) bool {
	if c >= 'a' && c <= 'z' {
		return true
	}
	if c >= 'A' && c <= 'Z' {
		return true
	}
	if c >= '0' && c <= '9' {
		return true
	}
	return c == '-'
}

// wireguardDataPlaneInUse reports whether any WireGuard interface in the
// lowered candidate tree configures allow-from or deny-from.
func wireguardDataPlaneInUse(tree map[string]any) registry.DataPlaneFeatureUse {
	wgMap := extractWireguardMap(tree)
	if len(wgMap) == 0 {
		return registry.DataPlaneFeatureUse{}
	}
	names := make([]string, 0, len(wgMap))
	for name := range wgMap {
		if strings.HasPrefix(name, "$") {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)

	var tb textbuf.Buffer
	for _, name := range names {
		entry, ok := wgMap[name].(map[string]any)
		if !ok {
			continue
		}
		_, hasAllow := entry[leafAllowFrom]
		_, hasDeny := entry[leafDenyFrom]
		if !hasAllow && !hasDeny {
			continue
		}
		switch {
		case hasAllow && hasDeny:
			return registry.DataPlaneFeatureUse{
				InUse:      true,
				ConfigPath: tb.Reset().Str(ifaceWireguardPath).Str(name).Str(" allow-from").String(),
				SecondFix: tb.Reset().Str("delete ").Str(ifaceWireguardPath).Str(name).Str(" allow-from, delete ").
					Str(ifaceWireguardPath).Str(name).Str(" deny-from").String(),
			}
		case hasAllow:
			return registry.DataPlaneFeatureUse{
				InUse:      true,
				ConfigPath: tb.Reset().Str(ifaceWireguardPath).Str(name).Str(" allow-from").String(),
				SecondFix:  tb.Reset().Str("delete ").Str(ifaceWireguardPath).Str(name).Str(" allow-from").String(),
			}
		default:
			return registry.DataPlaneFeatureUse{
				InUse:      true,
				ConfigPath: tb.Reset().Str(ifaceWireguardPath).Str(name).Str(" deny-from").String(),
				SecondFix:  tb.Reset().Str("delete ").Str(ifaceWireguardPath).Str(name).Str(" deny-from").String(),
			}
		}
	}
	return registry.DataPlaneFeatureUse{}
}
