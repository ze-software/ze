// Design: docs/research/vpp-deployment-reference.md -- VPP interface role registry
// Related: startup_feature.go -- RegisterStartupFeature registration pattern
// Related: register.go -- candidate verifier and doctor check registration
// Related: register_doctor_codes.go -- doctor-vpp-interface-in-use metadata

package vpp

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/iface/ifacekind"
	"github.com/ze-software/ze/internal/core/naming"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	dataPlaneVPP = "vpp"
	doctorFixCmd = "ze doctor"
	validateCmd  = "ze config validate"
)

// InterfaceRoleKind identifies how a VPP feature or interface configuration
// uses a target interface or VLAN sub-interface.
type InterfaceRoleKind uint8

const (
	// RoleUnspecified is the zero value and MUST NOT be used as a registered role.
	RoleUnspecified InterfaceRoleKind = iota
	// RoleMember marks an exclusive L2 bridge or bond member port.
	RoleMember
	// RoleMirrorDestination marks an exclusive SPAN mirror destination sink.
	RoleMirrorDestination
	// RoleLCPPaired marks an interface paired with a Linux Control Plane TAP.
	RoleLCPPaired
	// RoleFeature marks a VPP forwarding feature binding on an interface.
	RoleFeature
)

// String returns the operator-facing label for a role kind.
func (k InterfaceRoleKind) String() string {
	// Open set: callers may pass an out-of-range uint8 value.
	switch k {
	case RoleUnspecified:
		return "unspecified"
	case RoleMember:
		return "member"
	case RoleMirrorDestination:
		return "mirror-destination"
	case RoleLCPPaired:
		return "lcp-paired"
	case RoleFeature:
		return "feature"
	default:
		return "unknown"
	}
}

// InterfaceUsage declares one VPP interface or VLAN sub-interface role found in
// a candidate configuration tree.
type InterfaceUsage struct {
	Interface string
	Role      InterfaceRoleKind
	Source    string
}

// InterfaceRoleProvider inspects a candidate configuration tree and returns
// every VPP interface usage owned by the registering feature. Providers MUST
// be pure, MUST NOT mutate candidate, and MUST be safe for concurrent calls.
type InterfaceRoleProvider func(candidate *config.Tree) ([]InterfaceUsage, error)

type namedRoleProvider struct {
	name     string
	provider InterfaceRoleProvider
}

type interfaceRoleProviderRegistry struct {
	mu        sync.RWMutex
	providers map[string]InterfaceRoleProvider
}

var interfaceRoleProviders interfaceRoleProviderRegistry

// RegisterInterfaceRoleProvider registers a VPP interface-role provider under
// name. Rejects invalid names, nil providers, and duplicate names. Safe for
// concurrent use.
func RegisterInterfaceRoleProvider(name string, provider InterfaceRoleProvider) error {
	if err := naming.ValidateNodeName("VPP interface role provider", name, 63); err != nil {
		return err
	}
	if provider == nil {
		return fmt.Errorf("VPP interface role provider %q: provider function is nil", name)
	}
	interfaceRoleProviders.mu.Lock()
	defer interfaceRoleProviders.mu.Unlock()
	if _, exists := interfaceRoleProviders.providers[name]; exists {
		return fmt.Errorf("VPP interface role provider %q is already registered", name)
	}
	if interfaceRoleProviders.providers == nil {
		interfaceRoleProviders.providers = make(map[string]InterfaceRoleProvider)
	}
	interfaceRoleProviders.providers[name] = provider
	return nil
}

func snapshotInterfaceRoleProviders() func() {
	interfaceRoleProviders.mu.Lock()
	saved := make(map[string]InterfaceRoleProvider, len(interfaceRoleProviders.providers))
	maps.Copy(saved, interfaceRoleProviders.providers)
	interfaceRoleProviders.mu.Unlock()
	return func() {
		interfaceRoleProviders.mu.Lock()
		interfaceRoleProviders.providers = saved
		interfaceRoleProviders.mu.Unlock()
	}
}

func registeredInterfaceRoleProviders() []namedRoleProvider {
	interfaceRoleProviders.mu.RLock()
	defer interfaceRoleProviders.mu.RUnlock()
	names := make([]string, 0, len(interfaceRoleProviders.providers))
	for name := range interfaceRoleProviders.providers {
		names = append(names, name)
	}
	slices.Sort(names)
	out := make([]namedRoleProvider, 0, len(names))
	for _, name := range names {
		out = append(out, namedRoleProvider{name: name, provider: interfaceRoleProviders.providers[name]})
	}
	return out
}

type conflictKey struct {
	iface string
	roleA InterfaceRoleKind
	srcA  string
	roleB InterfaceRoleKind
	srcB  string
}

// isVPPDataPlane reports whether tree selects VPP.
func isVPPDataPlane(tree *config.Tree) (bool, error) {
	return selectsVPP(func(schema *config.Schema) (string, error) {
		return config.ResolvePrimaryDataPlane(tree, schema)
	})
}

// isVPPDataPlaneMap is isVPPDataPlane over a lowered config map. It reads the
// selector alone, so a commit on another data plane is not rebuilt into a tree.
func isVPPDataPlaneMap(candidate map[string]any) (bool, error) {
	return selectsVPP(func(schema *config.Schema) (string, error) {
		return config.ResolvePrimaryDataPlaneFromMap(candidate, schema)
	})
}

// selectsVPP asks resolve for the chosen data plane and reports whether it is
// VPP. The interface component declares the primary selector, so a build with no
// selector has no interface configuration and no interface VPP could own.
func selectsVPP(resolve func(*config.Schema) (string, error)) (bool, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return false, opererr.Wrap(err,
			"VPP interface references could not be checked: YANG schema unavailable",
			"The compiled schema is required to resolve the active data plane.",
			doctorFixCmd,
		)
	}
	plane, err := resolve(schema)
	if errors.Is(err, config.ErrNoPrimaryDataPlane) {
		return false, nil
	}
	if err != nil {
		return false, opererr.Wrap(err,
			"VPP interface references could not be checked: primary data plane unavailable",
			"The primary data-plane selector could not be resolved from the config tree and schema.",
			doctorFixCmd,
		)
	}
	return plane == dataPlaneVPP, nil
}

func collectInterfaceUsages(tree *config.Tree) ([]InterfaceUsage, error) {
	var all []InterfaceUsage
	for _, entry := range registeredInterfaceRoleProviders() {
		usages, err := entry.provider(tree)
		if err != nil {
			if _, isOper := errors.AsType[*opererr.Error](err); isOper {
				return nil, err
			}
			return nil, opererr.Wrap(err,
				"VPP interface references could not be collected from provider "+entry.name,
				"A registered VPP interface-role provider failed while inspecting the configuration tree.",
				doctorFixCmd,
			)
		}
		all = append(all, usages...)
	}
	return all, nil
}

func incompatibleRoles(a, b InterfaceUsage) bool {
	switch a.Role {
	case RoleMember:
		switch b.Role {
		case RoleFeature, RoleMirrorDestination, RoleLCPPaired:
			return true
		case RoleMember:
			return a.Source != b.Source
		case RoleUnspecified:
			return false
		default:
			// Open set: callers may construct an out-of-range InterfaceRoleKind.
			return false
		}
	case RoleMirrorDestination:
		switch b.Role {
		case RoleFeature, RoleMember, RoleLCPPaired:
			return true
		case RoleUnspecified, RoleMirrorDestination:
			return false
		default:
			// Open set: callers may construct an out-of-range InterfaceRoleKind.
			return false
		}
	case RoleLCPPaired:
		switch b.Role {
		case RoleMember, RoleMirrorDestination:
			return true
		case RoleUnspecified, RoleLCPPaired, RoleFeature:
			return false
		default:
			// Open set: callers may construct an out-of-range InterfaceRoleKind.
			return false
		}
	case RoleFeature:
		switch b.Role {
		case RoleMember, RoleMirrorDestination:
			return true
		case RoleUnspecified, RoleLCPPaired, RoleFeature:
			return false
		default:
			// Open set: callers may construct an out-of-range InterfaceRoleKind.
			return false
		}
	case RoleUnspecified:
		return false
	default:
		// Open set: callers may construct an out-of-range InterfaceRoleKind.
		return false
	}
}

func detectRoleConflicts(usages []InterfaceUsage) []*opererr.Error {
	byIface := make(map[string][]InterfaceUsage)
	for _, u := range usages {
		if u.Interface == "" {
			continue
		}
		if u.Role == RoleUnspecified {
			continue
		}
		byIface[u.Interface] = append(byIface[u.Interface], u)
	}
	if len(byIface) == 0 {
		return nil
	}

	ifaces := make([]string, 0, len(byIface))
	for iface := range byIface {
		ifaces = append(ifaces, iface)
	}
	slices.Sort(ifaces)

	seen := make(map[conflictKey]struct{})
	var conflicts []*opererr.Error
	for _, iface := range ifaces {
		list := byIface[iface]
		slices.SortFunc(list, func(a, b InterfaceUsage) int {
			if c := cmp.Compare(a.Role, b.Role); c != 0 {
				return c
			}
			return cmp.Compare(a.Source, b.Source)
		})
		for i := range list {
			for j := i + 1; j < len(list); j++ {
				a, b := list[i], list[j]
				if !incompatibleRoles(a, b) {
					continue
				}
				key := conflictKey{
					iface: iface,
					roleA: a.Role,
					srcA:  a.Source,
					roleB: b.Role,
					srcB:  b.Source,
				}
				if _, dup := seen[key]; dup {
					continue
				}
				seen[key] = struct{}{}
				conflicts = append(conflicts, opererr.New(
					"VPP interface \""+iface+"\" has conflicting roles: "+a.Source+" ("+a.Role.String()+") and "+b.Source+" ("+b.Role.String()+")",
					"VPP cannot apply both dataplane roles to the same interface simultaneously.",
					"remove one of the conflicting references to "+iface+" and re-validate with "+validateCmd,
				))
			}
		}
	}
	return conflicts
}

func detectReferencedDeletions(
	prevTargets, candTargets map[string]declaredTarget,
	prevUsages, candUsages []InterfaceUsage,
) []error {
	candRefs := make(map[string][]string)
	for _, u := range candUsages {
		if u.Interface == "" {
			continue
		}
		if u.Role == RoleUnspecified {
			continue
		}
		// Exclude self-owned LCP pair so deleting an unreferenced dummy or bond stays allowed.
		if u.Role == RoleLCPPaired {
			continue
		}
		candRefs[u.Interface] = append(candRefs[u.Interface], u.Source)
	}
	prevLCP := make(map[string][]string)
	for _, u := range prevUsages {
		if u.Interface == "" {
			continue
		}
		if u.Role != RoleLCPPaired {
			continue
		}
		prevLCP[u.Interface] = append(prevLCP[u.Interface], u.Source)
	}

	names := make([]string, 0, len(prevTargets))
	for name := range prevTargets {
		names = append(names, name)
	}
	slices.Sort(names)

	var errs []error
	for _, name := range names {
		if _, exists := candTargets[name]; exists {
			continue
		}
		refs := sortedUnique(candRefs[name])
		if len(refs) == 0 {
			continue
		}
		refList := strings.Join(refs, ", ")
		lcpSuffix := ""
		if lcpSources := sortedUnique(prevLCP[name]); len(lcpSources) > 0 {
			lcpSuffix = " (previously paired via " + strings.Join(lcpSources, ", ") + ")"
		}
		target := prevTargets[name]
		errs = append(errs, referencedDeletionError(target, candTargets, refList, lcpSuffix))
	}
	return errs
}

func referencedDeletionError(
	target declaredTarget,
	candTargets map[string]declaredTarget,
	refList, lcpSuffix string,
) error {
	if target.parent == "" {
		return opererr.New(
			"cannot delete VPP interface \""+target.name+"\" while it is still referenced by "+refList+lcpSuffix,
			"Removing this interface while it is still referenced would leave dangling VPP forwarding, mirror, or member state.",
			"remove the referencing configuration ("+refList+") first, or keep "+target.name+", and re-validate with "+validateCmd,
		)
	}
	if _, parentExists := candTargets[target.parent]; parentExists {
		return opererr.New(
			"cannot remove VPP VLAN sub-interface \""+target.name+"\" while it is still referenced by "+refList+lcpSuffix,
			"Removing this VLAN sub-interface while it is still referenced would leave dangling VPP forwarding, mirror, or member state.",
			"remove the referencing configuration ("+refList+") first, or keep "+target.name+", and re-validate with "+validateCmd,
		)
	}
	return opererr.New(
		"cannot delete VPP interface \""+target.parent+"\" because removing it deletes VLAN sub-interface \""+target.name+"\", which is still referenced by "+refList+lcpSuffix,
		"Deleting the parent interface removes this VLAN sub-interface while it is still referenced, leaving dangling VPP forwarding, mirror, or member state.",
		"remove the referencing configuration ("+refList+") first, or keep "+target.parent+" and "+target.name+", and re-validate with "+validateCmd,
	)
}

func sortedUnique(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := slices.Clone(items)
	slices.Sort(out)
	return slices.Compact(out)
}

// verifyVPPInterfaceRefs is registered with config.RegisterCandidateVerifier.
// It checks candidate trees for incompatible VPP interface roles and checks
// transitions (previous != nil) for deletions of still-referenced targets.
func verifyVPPInterfaceRefs(previous, candidate map[string]any) error {
	// refuse-by-default: guards config.RunCandidateVerifiers -- a nil candidate holds no configuration to check
	if candidate == nil {
		return nil
	}
	candVPP, err := isVPPDataPlaneMap(candidate)
	if err != nil {
		return err
	}
	// refuse-by-default: guards config.RunCandidateVerifiers -- non-VPP data plane configs are outside VPP role checks
	if !candVPP {
		return nil
	}
	candTree, err := config.TreeFromPluginMap(candidate)
	if err != nil {
		return opererr.Wrap(err,
			"VPP interface references could not be checked: candidate config could not be read",
			"The candidate configuration map could not be reconstructed into a config tree.",
			doctorFixCmd,
		)
	}
	candUsages, err := collectInterfaceUsages(candTree)
	if err != nil {
		return err
	}
	var errs []error
	for _, c := range detectRoleConflicts(candUsages) {
		errs = append(errs, c)
	}
	if previous != nil {
		prevTree, err := config.TreeFromPluginMap(previous)
		if err != nil {
			return opererr.Wrap(err,
				"VPP interface references could not be checked: previous config could not be read",
				"The previous configuration map could not be reconstructed into a config tree.",
				doctorFixCmd,
			)
		}
		prevTargets, err := collectDeclaredTargets(prevTree)
		if err != nil {
			return err
		}
		candTargets, err := collectDeclaredTargets(candTree)
		if err != nil {
			return err
		}
		prevVPP, err := isVPPDataPlane(prevTree)
		if err != nil {
			return err
		}
		var prevUsages []InterfaceUsage
		if prevVPP {
			prevUsages, err = collectInterfaceUsages(prevTree)
			if err != nil {
				return err
			}
		}
		errs = append(errs, detectReferencedDeletions(prevTargets, candTargets, prevUsages, candUsages)...)
	}
	return errors.Join(errs...)
}

// vppInterfaceInUseConflicts checks candidate for incompatible VPP interface roles
// and reports each conflict or check failure as a doctor diagnostic.
func vppInterfaceInUseConflicts(candidate *config.Tree) []diagnostic.Diagnostic {
	candVPP, err := isVPPDataPlane(candidate)
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     doctorVPPInterfaceInUseCode,
			Severity: diagnostic.SeverityError,
			Message:  err.Error(),
			Fix:      doctorFixCmd,
		}}
	}
	// refuse-by-default: guards checkVPPInterfaceInUse -- non-VPP data plane configs are outside VPP role checks
	if !candVPP {
		return nil
	}
	usages, err := collectInterfaceUsages(candidate)
	if err != nil {
		fix := doctorFixCmd
		if opErr, ok := errors.AsType[*opererr.Error](err); ok {
			fix = opErr.Fix()
		}
		return []diagnostic.Diagnostic{{
			Code:     doctorVPPInterfaceInUseCode,
			Severity: diagnostic.SeverityError,
			Message:  err.Error(),
			Fix:      fix,
		}}
	}
	conflicts := detectRoleConflicts(usages)
	if len(conflicts) == 0 {
		return nil
	}
	diags := make([]diagnostic.Diagnostic, 0, len(conflicts))
	for _, c := range conflicts {
		diags = append(diags, diagnostic.Diagnostic{
			Code:     doctorVPPInterfaceInUseCode,
			Severity: diagnostic.SeverityError,
			Message:  c.Problem() + ": " + c.Why(),
			Fix:      c.Fix(),
		})
	}
	return diags
}

func vppInterfaceInUseDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         "vpp-interface-in-use",
		Phase:        diagnostic.DoctorPhaseParsedConfig,
		Order:        110,
		Component:    componentVPP,
		Dependencies: []string{"config-tree"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{doctorVPPInterfaceInUseCode},
		Check:        checkVPPInterfaceInUse,
	}
}

func checkVPPInterfaceInUse(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards vppInterfaceInUseDoctorCheck -- a context holding a non-*Tree is rejected by the doctor runner
	if !ok {
		return nil
	}
	// refuse-by-default: guards vppInterfaceInUseDoctorCheck -- missing-config phase supplies a nil tree
	if tree == nil {
		return nil
	}
	return vppInterfaceInUseConflicts(tree)
}

// declaredTarget records one active interface or VLAN sub-interface declared
// under /interface in a config tree. parent is empty for top-level entries,
// peer ends and ports, and names the parent interface for <parent>.<vlan-id> units.
type declaredTarget struct {
	name   string
	parent string
}

// collectDeclaredTargets returns every active interface, peer end, port, and
// <parent>.<vlan-id> VLAN sub-interface declared under /interface in tree,
// discovering interface kinds dynamically from the compiled YANG schema.
// Fails closed with opererr if the schema lookup fails.
func collectDeclaredTargets(tree *config.Tree) (map[string]declaredTarget, error) {
	kinds, err := schemaInterfaceKinds()
	if err != nil {
		return nil, err
	}
	targets := make(map[string]declaredTarget)
	if tree == nil {
		return targets, nil
	}
	ifaceTree := tree.GetContainer("interface")
	if ifaceTree == nil {
		return targets, nil
	}
	if ifaceTree.IsInactive() {
		return targets, nil
	}
	for _, kind := range kinds {
		entries := ifaceTree.GetList(kind)
		if len(entries) == 0 {
			continue
		}
		names := ifacekind.Of(kind)
		for _, name := range sortedTreeKeys(entries) {
			entry := entries[name]
			if isInterfaceEntryDisabled(entry) {
				continue
			}
			if names.PortList != "" {
				recordPortTargets(targets, entry.GetList(names.PortList))
				continue
			}
			targets[name] = declaredTarget{name: name}
			if names.PeerLeaf != "" {
				recordPeerTarget(targets, entry, names.PeerLeaf)
			}
			recordVLANUnitTargets(targets, name, entry)
		}
	}
	return targets, nil
}

// recordPortTargets records the ports of one entry that is no device itself.
func recordPortTargets(targets map[string]declaredTarget, ports map[string]*config.Tree) {
	for _, name := range sortedTreeKeys(ports) {
		if isInterfaceEntryDisabled(ports[name]) {
			continue
		}
		targets[name] = declaredTarget{name: name}
		recordVLANUnitTargets(targets, name, ports[name])
	}
}

// recordPeerTarget records the second device of one entry, which leaf names.
func recordPeerTarget(targets map[string]declaredTarget, entry *config.Tree, leaf string) {
	if entry.IsLeafInactive(leaf) {
		return
	}
	peer, ok := entry.Get(leaf)
	if !ok {
		return
	}
	if peer == "" {
		return
	}
	targets[peer] = declaredTarget{name: peer}
}

func recordVLANUnitTargets(targets map[string]declaredTarget, parent string, entry *config.Tree) {
	units := entry.GetList("unit")
	if len(units) == 0 {
		return
	}
	for _, unitName := range sortedTreeKeys(units) {
		unit := units[unitName]
		if isInterfaceEntryDisabled(unit) {
			continue
		}
		if unit.IsLeafInactive("vlan-id") {
			continue
		}
		vlanID, ok := unit.Get("vlan-id")
		if !ok {
			continue
		}
		if vlanID == "" {
			continue
		}
		sub := parent + "." + vlanID
		targets[sub] = declaredTarget{name: sub, parent: parent}
	}
}

func schemaInterfaceKinds() ([]string, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, opererr.Wrap(err,
			"VPP interface targets could not be read: YANG schema unavailable",
			"The compiled interface schema is required to discover declared interface kinds and VLAN units.",
			doctorFixCmd,
		)
	}
	node, err := schema.Lookup("interface")
	if err != nil {
		return nil, opererr.Wrap(err,
			"VPP interface targets could not be read: interface schema missing",
			"The compiled interface schema is required to discover declared interface kinds and VLAN units.",
			doctorFixCmd,
		)
	}
	container, ok := node.(*config.ContainerNode)
	if !ok {
		return nil, opererr.New(
			"VPP interface targets could not be read: interface schema node is not a container",
			"The compiled interface schema is invalid, so declared interface kinds cannot be discovered.",
			doctorFixCmd,
		)
	}
	children := container.Children()
	kinds := make([]string, 0, len(children))
	for _, child := range children {
		if container.Get(child).Kind() == config.NodeList {
			kinds = append(kinds, child)
		}
	}
	slices.Sort(kinds)
	return kinds, nil
}

func isInterfaceEntryDisabled(entry *config.Tree) bool {
	if entry == nil {
		return true
	}
	if entry.IsInactive() {
		return true
	}
	if entry.IsLeafInactive("disable") {
		return false
	}
	v, ok := entry.Get("disable")
	return ok && v == "true"
}

func sortedTreeKeys(m map[string]*config.Tree) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
