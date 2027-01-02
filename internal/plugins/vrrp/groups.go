// RFC: standards/rfc/short/rfc9568.md -- VRRPv3 config semantics (Sections 5.2.4, 5.2.7, 5.2.9, 6.1)
// RFC: standards/rfc/short/rfc3768.md -- VRRPv2 config semantics (Section 5.3.7)
//
// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VRRP config extraction and verification
//
// Extraction walks ONLY the vrrp-bearing path of the shared `interface` config
// section (type list -> name -> unit -> ipv4|ipv6 -> vrrp -> group) and ignores
// every other key at each level, so hosting the plugin on the same config root
// as the iface component stays cheap on reload (spec-vrrp-5 R-1).
//
// Cross-leaf rules live here rather than in per-leaf `ze:validate` handlers
// because each needs sibling context: the interval range depends on the version
// leaf, owner detection compares a group's VIPs against the unit's real
// addresses, and duplicate-VIP detection spans groups (spec-vrrp-5 D-4).
package vrrp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sort"
	"strconv"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/vrrp/packet"
)

// configRoot is the config section this plugin consumes. It is the iface
// component's root: vrrp config lives under interface units, so both plugins
// receive the same section (umbrella A-2).
const configRoot = "interface"

// Address families. VRID namespaces are independent per family: RFC 9568
// Section 1.2 models IPv4 and IPv6 virtual routers as separate virtual routers.
const (
	FamilyIPv4 = "ipv4"
	FamilyIPv6 = "ipv6"

	familyIPv4 = FamilyIPv4
	familyIPv6 = FamilyIPv6
)

// Protocol versions.
const (
	VersionV2 = 2
	VersionV3 = 3

	versionV2 = VersionV2
	versionV3 = VersionV3
)

// OwnerPriority is the RFC 9568 Section 5.2.4 priority reserved for the
// address owner.
const OwnerPriority = 255

// Leaf defaults. These mirror the YANG defaults in yang/ze-vrrp-conf.yang; the
// engine never sees an unset field, so a group extracted from a sparse tree
// behaves exactly like one whose defaults were written out.
const (
	defaultPriority         = 100
	defaultAdvertIntervalMs = 1000
	ownerPriority           = OwnerPriority // RFC 9568 Section 5.2.4: reserved for the address owner.
	maxVIPs                 = 16
	// maxTrackedInterfaces mirrors the max-elements on the track interface
	// list. Re-checked here for a producer that skipped schema validation, the
	// way maxVIPs is.
	maxTrackedInterfaces = 16
	// backupPriorityMin is the lowest priority a router backing up a virtual
	// router may advertise.
	//
	// RFC 9568 Section 5.2.4: "VRRP Routers backing up a Virtual Router MUST
	// use priority values between 1-254 (decimal)." Zero is excluded because
	// the same section gives it a meaning of its own: "The priority value zero
	// (0) has special meaning, indicating that the current Active Router has
	// stopped participating in VRRP", so a decrement must never reach it.
	backupPriorityMin = 1
	// trackDecrementMin and trackDecrementMax mirror the YANG range on
	// priority-decrement. A decrement of 0 configures tracking that can never
	// change the priority, and 255 is the owner's reserved value.
	trackDecrementMin = 1
	trackDecrementMax = 254
)

// Interval bounds per version, in milliseconds.
const (
	v3IntervalMinMs  = 10    // 1 centisecond (RFC 9568 erratum 8301).
	v3IntervalMaxMs  = 40950 // 4095 centiseconds (12-bit Max Advertise Interval).
	v3IntervalStepMs = 10    // Wire unit is centiseconds.
	v2IntervalMinMs  = 1000  // 1 second (RFC 3768 Section 5.3.7, 8-bit seconds).
	v2IntervalMaxMs  = 255000
	v2IntervalStepMs = 1000
)

var (
	// errMissingVRID fires when a group carries no vrid. The schema marks it
	// mandatory, so this only reaches an operator through a producer that
	// bypassed schema validation -- still a hard error, never a default.
	errMissingVRID = errors.New("vrid is required: it is the virtual router's identity on the wire (RFC 9568 Section 5.2.3), and the group name is a local label only")
	// errZeroVRID fires on vrid 0, which the range constraint already rejects.
	errZeroVRID = errors.New("vrid 0 is not valid: configure 1..255")
)

// configSection mirrors the SDK/RPC config section shape without importing
// either into the pure config layer (ospf model, config.go:530).
type configSection struct {
	Root string
	Data string
}

// GroupSpec is one configured virtual router: the (interface, unit, family,
// vrid) key plus its resolved leaves. It is the single config value type shared
// by the verifier, the engine, and the show surface.
type GroupSpec struct {
	IfType    string
	Interface string
	Unit      string
	Family    string
	// Name is the operator's label for this group and the config list key. It
	// never reaches the wire: VRID is the protocol identity. Naming the group
	// lets an operator rename or renumber independently (and matches the
	// wireguard peer precedent, ze-iface-conf.yang list peer { key "name" }).
	Name string
	// VLANID is the unit's 802.1Q tag, 0 when the unit is untagged. It is kept
	// as the config fact it is rather than pre-composed into a device name,
	// because the device the tag hangs off is not known until the interface's
	// hardware selector is answered (parentDevice).
	VLANID uint16
	// ParentDevice is the KERNEL device that hosts this virtual router: the
	// device the interface's hardware selector answers, or that device's VLAN
	// sub-interface when the unit carries a vlan-id (the iface naming rule,
	// config_apply.go unitOSName). Sockets, the macvlan parent, the per-device
	// sysctls and the tie-break source address all belong to THIS device, not
	// to the logical interface name.
	//
	// It is EMPTY until engine.apply binds it (parentDevice below). Extraction
	// stays pure -- `ze config validate` and `ze doctor` must not need the
	// hardware present -- so a spec that has never been applied carries no
	// device, and no group runs on an unbound one.
	ParentDevice        string
	VRID                uint8
	VIPs                []netip.Addr // Wire order == configuration order (RFC 9568 Section 5.2.9).
	Priority            uint8
	Preempt             bool
	PreemptDelaySeconds uint16
	AdvertIntervalMs    uint32
	Version             uint8
	AcceptMode          bool
	// Checksum is the VRRPv3 IPv4 checksum form, from the `checksum` leaf:
	// packet.ChecksumRFC9568 unless the group opts into
	// packet.ChecksumRFC5798Compatible. Every spec the parser builds carries
	// one of the two; IPv6 and version 2 groups carry the default, which
	// changes nothing for them.
	Checksum packet.ChecksumMode
	IsOwner  bool // VIP equals a real address on the same unit+family.

	// TrackedInterfaces are the interfaces whose loss lowers the priority this
	// group advertises, sorted by name so one configuration always extracts to
	// one spec. Empty when the group carries no `track` container, which is
	// every group that does not ask for tracking.
	TrackedInterfaces []TrackedInterface

	// realAddresses are the unit's configured addresses for this family, kept
	// for owner detection. Not part of the key.
	realAddresses []netip.Addr

	// realPrefixes are the unit's configured addresses WITH their prefix length,
	// for this family. A virtual address is installed on the macvlan with the
	// prefix of the parent subnet that contains it (vipCIDR), so the macvlan
	// carries the subnet's connected route -- the kernel needs that route to
	// answer ARP/ND for the VIP from the virtual MAC (spec-vrrp-6 dataplane
	// recipe). Not part of the key.
	realPrefixes []netip.Prefix
}

// TrackedInterface is one interface whose operational state lowers the priority
// a group advertises. The tracked object is the interface's OPERATIONAL state
// and nothing else: an interface that is up while it blackholes traffic still
// counts as up.
type TrackedInterface struct {
	// Name is the interface to watch. It is a name the iface resolver answers,
	// which is a logical interface name when the interface tree carries one and
	// the kernel device name otherwise (osDeviceFor,
	// internal/component/iface/resolve.go).
	Name string
	// PriorityDecrement is subtracted from the configured priority while this
	// interface is down. It has no default: a default would pick the operator's
	// failover policy.
	PriorityDecrement uint8
}

// Equal reports whether both specs configure one virtual router in the same way. Each
// field of GroupSpec MUST be compared here: a running group does not learn of a change
// that this method misses (TestGroupSpecEqualReadsEachField).
func (g GroupSpec) Equal(other GroupSpec) bool {
	sameIdentity := g.IfType == other.IfType &&
		g.Interface == other.Interface &&
		g.Unit == other.Unit &&
		g.Family == other.Family &&
		g.Name == other.Name &&
		g.VRID == other.VRID
	sameDevice := g.VLANID == other.VLANID &&
		g.ParentDevice == other.ParentDevice
	sameSettings := g.Priority == other.Priority &&
		g.Preempt == other.Preempt &&
		g.PreemptDelaySeconds == other.PreemptDelaySeconds &&
		g.AdvertIntervalMs == other.AdvertIntervalMs &&
		g.Version == other.Version &&
		g.AcceptMode == other.AcceptMode &&
		g.Checksum == other.Checksum &&
		g.IsOwner == other.IsOwner
	sameLists := slices.Equal(g.VIPs, other.VIPs) &&
		slices.Equal(g.TrackedInterfaces, other.TrackedInterfaces) &&
		slices.Equal(g.realAddresses, other.realAddresses) &&
		slices.Equal(g.realPrefixes, other.realPrefixes)
	return sameIdentity && sameDevice && sameSettings && sameLists
}

// EffectivePriority is the priority the FSM runs with, given the summed
// decrement of the tracked interfaces that are down.
//
// The decrement is a uint16 because 16 tracked interfaces of 254 do not fit a
// uint8.
//
// RFC 9568 Section 5.2.4: "The priority value for the VRRP Router that owns the
// IPvX address associated with the Virtual Router MUST be 255 (decimal)." The
// owner branch runs before any subtraction, so tracking can never lower an
// owner. Configuring both is refused at verify (validateGroup), and this branch
// is the second half of the pair: the rule holds even for a spec a producer
// built without passing through the verifier.
//
// RFC 9568 Section 5.2.4: "VRRP Routers backing up a Virtual Router MUST use
// priority values between 1-254 (decimal)." So a decrement at or past the
// configured priority floors at 1 rather than reaching 0, which the same
// section reserves for the Active Router that stopped participating.
func (g GroupSpec) EffectivePriority(decrement uint16) uint8 {
	if g.IsOwner {
		return ownerPriority
	}
	if uint16(g.Priority) <= decrement+backupPriorityMin {
		return backupPriorityMin
	}
	return uint8(uint16(g.Priority) - decrement)
}

// EffectiveAcceptMode is the accept-mode the FSM runs with.
//
// RFC 9568 Section 6.1: the owner always accepts packets addressed to the
// virtual addresses regardless of the configured Accept_Mode.
func (g GroupSpec) EffectiveAcceptMode() bool {
	return g.IsOwner || g.AcceptMode
}

// Key identifies the instance this spec configures.
//
// Keyed on the config NAME, not the VRID: renumbering a group's vrid must
// reconfigure that same instance, not silently create a second one alongside it.
func (g GroupSpec) Key() string {
	var tb textbuf.Buffer
	return tb.Str(g.Interface).Byte('/').Str(g.Unit).Byte('/').Str(g.Family).Byte('/').Str(g.Name).String()
}

// Describe names the group for diagnostics: every error message must locate the
// offending config node for the operator (ai/rules/cli.md). The name
// is what the operator typed, so it leads; the vrid follows because it is what
// the peers see, and is omitted while it is still unknown (the error that
// reports a MISSING vrid must not claim the group has vrid 0).
//
// No "vrrp:" prefix: the config pipeline already labels a plugin's errors with
// its name, and doubling it reads as a bug to the operator.
func (g GroupSpec) Describe() string {
	var tb textbuf.Buffer
	tb.Str("interface ").Str(g.Interface).
		Str(" unit ").Str(g.Unit).
		Byte(' ').Str(g.Family).
		Str(" group ").Quoted(g.Name)
	if g.VRID != 0 {
		tb.Str(" (vrid ").Uint8(g.VRID).Byte(')')
	}
	return tb.String()
}

// vipKey identifies a virtual address within one unit+family scope.
func (g GroupSpec) vipKey(vip netip.Addr) string {
	var tb textbuf.Buffer
	return tb.Str(g.Interface).Byte('|').Str(g.Unit).Byte('|').Str(g.Family).Byte('|').Addr(vip).String()
}

// vridKey identifies a VRID within one unit+family scope: the scope in which
// RFC 9568 Section 1.2 requires it to be unique.
func (g GroupSpec) vridKey() string {
	var tb textbuf.Buffer
	return tb.Str(g.Interface).Byte('|').Str(g.Unit).Byte('|').Str(g.Family).Byte('|').Uint8(g.VRID).String()
}

// sectionTree decodes a section's JSON payload and returns the `interface`
// subtree. Callers filter on Root before calling.
func sectionTree(s configSection) (map[string]any, error) {
	var outer map[string]any
	if err := json.Unmarshal([]byte(s.Data), &outer); err != nil {
		return nil, fmt.Errorf("vrrp: decode interface config section: %w", err)
	}
	tree, _ := outer[configRoot].(map[string]any)
	if tree == nil {
		// Some producers deliver the section already rooted at the container.
		tree = outer
	}
	return tree, nil
}

// extractGroupSpecs walks the interface sections and returns every configured
// group, sorted by key for deterministic diffing. Keys other than the vrrp path
// are skipped without inspection (extract-only walk, spec-vrrp-5 R-1).
//
// Every interface list is walked, in name order so two runs over one tree answer
// one order. Which lists carry a group is decided by the augment statements in
// yang/ze-vrrp-conf.yang, and until 2026-09-14 a second list of those names sat
// here with a comment asking the reader to keep the two in step. A list without
// the augment never holds a vrrp container under a family, so the walk finds
// nothing under it, and a list the module gains reaches this walk unchanged
// (ai/rules/principles.md). yang_vocabulary_test.go proves the walk reaches
// every list the module augments.
func extractGroupSpecs(sections []configSection) ([]GroupSpec, error) {
	var specs []GroupSpec
	for _, s := range sections {
		if s.Root != configRoot {
			continue
		}
		tree, err := sectionTree(s)
		if err != nil {
			return nil, err
		}
		ifTypes := make([]string, 0, len(tree))
		for ifType := range tree {
			ifTypes = append(ifTypes, ifType)
		}
		slices.Sort(ifTypes)
		for _, ifType := range ifTypes {
			byName, ok := tree[ifType].(map[string]any)
			if !ok {
				continue
			}
			for name, raw := range byName {
				ifCfg, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				units, ok := ifCfg["unit"].(map[string]any)
				if !ok {
					continue
				}
				for unit, rawUnit := range units {
					unitCfg, ok := rawUnit.(map[string]any)
					if !ok {
						continue
					}
					vlanID, err := unitVLANID(name, unitCfg)
					if err != nil {
						return nil, err
					}
					for _, family := range []string{familyIPv4, familyIPv6} {
						famCfg, ok := unitCfg[family].(map[string]any)
						if !ok {
							continue
						}
						got, gerr := groupsForFamily(ifType, name, unit, vlanID, family, famCfg)
						if gerr != nil {
							return nil, gerr
						}
						specs = append(specs, got...)
					}
				}
			}
		}
	}
	sort.Slice(specs, func(i, j int) bool { return specs[i].Key() < specs[j].Key() })
	return specs, nil
}

// unitVLANID returns the unit's 802.1Q tag, or 0 when the unit is untagged.
func unitVLANID(iface string, unitCfg map[string]any) (uint16, error) {
	v, ok := unitCfg["vlan-id"]
	if !ok {
		return 0, nil
	}
	vlan, err := asUint(v, 4094)
	if err != nil {
		return 0, fmt.Errorf("vrrp: interface %s: vlan-id: %w", iface, err)
	}
	return uint16(vlan), nil
}

// UnitDeviceName names the device a unit lives on: the parent device itself,
// or its VLAN sub-interface when the unit carries a tag.
//
// The suffix hangs off the RESOLVED device, never the logical name, because
// both backends compose the VLAN netdev name from the parent they are handed
// (iface config_apply.go unitOSName). A VLAN on selected hardware is therefore
// named after that hardware, and "<logical>.<vid>" names a device that does not
// exist.
func UnitDeviceName(device string, vlanID uint16) string {
	if vlanID == 0 {
		return device
	}
	var tb textbuf.Buffer
	return tb.Str(device).Byte('.').Uint(uint64(vlanID)).String()
}

// deviceResolver answers "which kernel device does this logical interface
// name mean". iface.ResolveDevice is the one production answer, injected
// through enginePlatform so this file keeps its no-iface-import property.
//
// Only engine.apply holds one. The config verifier and the `ze doctor` check
// call extractGroupSpecs, which binds no device at all: they judge the CONFIG,
// and asking the kernel there would make `ze config validate` refuse a
// configuration whose NIC has not enumerated yet.
type deviceResolver func(name string) (string, error)

// parentDevice returns the kernel device that hosts this group's virtual router.
//
// The interface's hardware selector decides it: an operator who pinned the
// interface to a NIC by permanent MAC asked for the virtual router to live on
// THAT NIC. RFC 9568 Section 7.3 puts the virtual MAC on the interface the
// virtual router protects, so building it elsewhere is not a degraded VRRP, it
// is VRRP for the wrong link.
//
// An error means the selector answered no device, or more than one. The group
// must not run: a name that merely matches some other device is exactly the
// wrong-link failure this resolution exists to prevent.
func (g GroupSpec) parentDevice(resolve deviceResolver) (string, error) {
	device, err := resolve(g.Interface)
	if err != nil {
		return "", fmt.Errorf("%s: %w", g.Describe(), err)
	}
	return UnitDeviceName(device, g.VLANID), nil
}

// groupsForFamily extracts the vrrp groups configured under one unit's family
// container, resolving owner status against that family's real addresses.
func groupsForFamily(ifType, name, unit string, vlanID uint16, family string, famCfg map[string]any) ([]GroupSpec, error) {
	vrrpCfg, ok := famCfg["vrrp"].(map[string]any)
	if !ok {
		return nil, nil
	}
	groups, ok := vrrpCfg["group"].(map[string]any)
	if !ok {
		return nil, nil
	}
	real := parseAddressList(famCfg["address"])
	realPfx := parsePrefixList(famCfg["address"])

	var out []GroupSpec
	for groupName, raw := range groups {
		groupCfg, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		spec := GroupSpec{
			IfType:           ifType,
			Interface:        name,
			Unit:             unit,
			VLANID:           vlanID,
			Family:           family,
			Name:             groupName,
			Priority:         defaultPriority,
			Preempt:          true,
			AdvertIntervalMs: defaultAdvertIntervalMs,
			Version:          versionV3,
			Checksum:         packet.ChecksumRFC9568,
			realAddresses:    real,
			realPrefixes:     realPfx,
		}
		if err := applyGroupLeaves(&spec, groupCfg); err != nil {
			return nil, fmt.Errorf("%s: %w", spec.Describe(), err)
		}
		spec.IsOwner = ownsAny(spec.VIPs, real)
		out = append(out, spec)
	}
	return out, nil
}

// applyGroupLeaves overlays the configured leaves onto a spec pre-loaded with
// YANG defaults.
func applyGroupLeaves(spec *GroupSpec, groupCfg map[string]any) error {
	// vrid is mandatory in the schema, but a config delivered by a producer that
	// skipped schema validation must still fail loudly rather than run as VRID 0
	// (a wire-invalid value that would make every peer discard our adverts).
	v, ok := groupCfg["vrid"]
	if !ok {
		return errMissingVRID
	}
	vrid, err := asUint(v, 255)
	if err != nil {
		return fmt.Errorf("vrid: %w", err)
	}
	if vrid == 0 {
		return errZeroVRID
	}
	spec.VRID = uint8(vrid)

	for _, v := range asSlice(groupCfg["virtual-address"]) {
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("virtual-address %v is not a string", v)
		}
		addr, err := netip.ParseAddr(s)
		if err != nil {
			return fmt.Errorf("virtual-address %q is not an IP address: %w", s, err)
		}
		spec.VIPs = append(spec.VIPs, addr)
	}
	if v, ok := groupCfg["priority"]; ok {
		n, err := asUint(v, 255)
		if err != nil {
			return fmt.Errorf("priority: %w", err)
		}
		spec.Priority = uint8(n)
	}
	if v, ok := groupCfg["preempt"]; ok {
		b, err := asBool(v)
		if err != nil {
			return fmt.Errorf("preempt: %w", err)
		}
		spec.Preempt = b
	}
	if v, ok := groupCfg["preempt-delay-seconds"]; ok {
		n, err := asUint(v, 3600)
		if err != nil {
			return fmt.Errorf("preempt-delay-seconds: %w", err)
		}
		spec.PreemptDelaySeconds = uint16(n)
	}
	if v, ok := groupCfg["advertise-interval-milliseconds"]; ok {
		n, err := asUint(v, 1<<32-1)
		if err != nil {
			return fmt.Errorf("advertise-interval-milliseconds: %w", err)
		}
		spec.AdvertIntervalMs = uint32(n)
	}
	if v, ok := groupCfg["accept-mode"]; ok {
		b, err := asBool(v)
		if err != nil {
			return fmt.Errorf("accept-mode: %w", err)
		}
		spec.AcceptMode = b
	}
	if v, ok := groupCfg["version"]; ok {
		n, err := parseVersion(v)
		if err != nil {
			return err
		}
		spec.Version = n
	}
	if v, ok := groupCfg["checksum"]; ok {
		mode, err := parseChecksumMode(v)
		if err != nil {
			return err
		}
		spec.Checksum = mode
	}
	tracked, err := trackedInterfaces(groupCfg["track"])
	if err != nil {
		return err
	}
	spec.TrackedInterfaces = tracked
	return nil
}

// trackedInterfaces extracts the `track interface` list, sorted by name.
//
// The sort is what makes extraction deterministic: the list arrives as a JSON
// object keyed by interface name, and Go map iteration order is random, so an
// unsorted result would make two extractions of one tree produce two specs and
// every config diff report a change.
//
// An ABSENT container is no tracking, not an error: a group that does not ask
// for tracking is the common case, and so is a container that holds no entry.
//
// A container that is PRESENT in a shape this function cannot read is a hard
// error, from the same producer as the malformed entry below: one that skipped
// schema validation. Reading it as no tracking would leave the group
// advertising its configured priority for ever, so the failover the operator
// configured never happens and no line is logged. A caller cannot tell that
// silence from a group that asked for no tracking (ai/rules/principles.md).
func trackedInterfaces(v any) ([]TrackedInterface, error) {
	if v == nil {
		return nil, nil
	}
	container, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("track is not a configuration node: it holds %T, so the tracked interfaces cannot be read; configure track as a container of interface entries, or remove it", v)
	}
	entries, ok := container["interface"]
	if !ok {
		return nil, nil
	}
	byName, ok := entries.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("track interface is not a configuration node: it holds %T, so the tracked interfaces cannot be read; configure one interface entry per tracked interface name", entries)
	}
	out := make([]TrackedInterface, 0, len(byName))
	for name, raw := range byName {
		entry, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("track interface %q is not a configuration node", name)
		}
		// priority-decrement is mandatory in the schema, so this only fires for
		// a producer that skipped schema validation. It is still a hard error:
		// a default here would pick the operator's failover policy, and a
		// decrement of 0 configures tracking that can never take effect.
		configured, ok := entry["priority-decrement"]
		if !ok {
			return nil, fmt.Errorf("track interface %q: priority-decrement is required: it is how far this interface's loss lowers the advertised priority, and Ze has no default for it (RFC 9568 Section 8.3.2)", name)
		}
		decrement, err := asUint(configured, 255)
		if err != nil {
			return nil, fmt.Errorf("track interface %q: priority-decrement: %w", name, err)
		}
		out = append(out, TrackedInterface{Name: name, PriorityDecrement: uint8(decrement)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// parseVersion accepts the enum in the shapes a config tree can carry.
func parseVersion(v any) (uint8, error) {
	switch t := v.(type) {
	case string:
		n, err := strconv.ParseUint(t, 10, 8)
		if err != nil || (n != versionV2 && n != versionV3) {
			return 0, fmt.Errorf("version %q: configure 2 (RFC 3768) or 3 (RFC 9568)", t)
		}
		return uint8(n), nil
	case float64:
		if t != versionV2 && t != versionV3 {
			return 0, fmt.Errorf("version %v: configure 2 (RFC 3768) or 3 (RFC 9568)", t)
		}
		return uint8(t), nil
	default:
		return 0, fmt.Errorf("version %v: configure 2 (RFC 3768) or 3 (RFC 9568)", v)
	}
}

// parseChecksumMode maps the `checksum` enum to its packet.ChecksumMode.
func parseChecksumMode(v any) (packet.ChecksumMode, error) {
	t, ok := v.(string)
	if !ok {
		return packet.ChecksumUnspecified, fmt.Errorf("checksum %v: configure rfc9568 or rfc5798-compatible", v)
	}
	switch t {
	case "rfc9568":
		return packet.ChecksumRFC9568, nil
	case "rfc5798-compatible":
		return packet.ChecksumRFC5798Compatible, nil
	}
	return packet.ChecksumUnspecified, fmt.Errorf("checksum %q: configure rfc9568 or rfc5798-compatible", t)
}

// validateGroups applies every cross-leaf rule the YANG grammar cannot express.
// It is pure: no side effects, safe to run at verify time. Backend-specific
// verification runs via validateForBackend.
func validateGroups(specs []GroupSpec) error {
	seenVIP := make(map[string]string)  // unit+family+VIP -> owning group name
	seenVRID := make(map[string]string) // unit+family+vrid -> owning group name
	for i := range specs {
		g := &specs[i]
		if err := validateGroup(*g); err != nil {
			return err
		}
		// Naming the group made the VRID a leaf, so two groups can now claim the
		// same VRID on one unit+family. That has to be rejected: they would be
		// the same virtual router to every peer on the link, and ze would run
		// two state machines fighting over one identity, one virtual MAC, and
		// one macvlan name (RFC 9568 Section 1.2 -- a VRID is unique per
		// interface per family).
		vk := g.vridKey()
		if other, dup := seenVRID[vk]; dup {
			return fmt.Errorf("%s: vrid %d is also configured by group %q on the same unit and family; a VRID identifies one virtual router, so give one group a different vrid",
				g.Describe(), g.VRID, other)
		}
		seenVRID[vk] = g.Name

		for _, vip := range g.VIPs {
			k := g.vipKey(vip)
			if other, dup := seenVIP[k]; dup {
				return fmt.Errorf("%s: virtual-address %s is also configured by group %q on the same unit; each virtual address belongs to exactly one group",
					g.Describe(), vip, other)
			}
			seenVIP[k] = g.Name
		}
	}
	return nil
}

// validateGroup applies the per-group cross-leaf rules.
func validateGroup(g GroupSpec) error {
	where := g.Describe()

	if len(g.VIPs) == 0 {
		return fmt.Errorf("%s: at least one virtual-address is required", where)
	}
	if len(g.VIPs) > maxVIPs {
		return fmt.Errorf("%s: %d virtual-address entries exceed the maximum of %d", where, len(g.VIPs), maxVIPs)
	}
	// RFC 9568 Section 5.2.4: 255 is the owner's priority and is assigned by
	// ze, never configured; 0 is reserved for the resignation advertisement.
	if g.Priority == 0 || g.Priority == ownerPriority {
		return fmt.Errorf("%s: priority %d is out of range; configure 1..254 (255 is assigned automatically to the address owner)", where, g.Priority)
	}

	// IPv6 is VRRPv3 only (RFC 9568); the version leaf does not exist there.
	if g.Family == familyIPv6 && g.Version != versionV3 {
		return fmt.Errorf("%s: IPv6 groups are always VRRPv3; version %d cannot be configured for an IPv6 group", where, g.Version)
	}

	for _, vip := range g.VIPs {
		if g.Family == familyIPv4 && !vip.Is4() {
			return fmt.Errorf("%s: virtual-address %s is not an IPv4 address", where, vip)
		}
		if g.Family == familyIPv6 && vip.Is4() {
			return fmt.Errorf("%s: virtual-address %s is not an IPv6 address", where, vip)
		}
	}

	// RFC 9568 Section 5.2.9 (with erratum 8300): for IPv6 the first address in
	// the list is the link-local address, and it is the advertisement source
	// identity, so a global-first list would emit non-conformant advertisements.
	if g.Family == familyIPv6 && !g.VIPs[0].IsLinkLocalUnicast() {
		return fmt.Errorf("%s: the first virtual-address must be an IPv6 link-local (fe80::/10) address, but it is %s; the first address is the advertisement source identity (RFC 9568 Section 5.2.9)",
			where, g.VIPs[0])
	}

	// Accept_Mode exists only in VRRPv3 (RFC 9568 Section 6.1); RFC 3768 has no
	// such concept, so accepting the leaf under version 2 would silently lie.
	if g.Version == versionV2 && g.AcceptMode {
		return fmt.Errorf("%s: accept-mode is a VRRPv3 feature and cannot be combined with version 2; remove accept-mode or configure version 3", where)
	}

	// RFC 3768 Section 5.3.7 fixes the v2 checksum to the message alone, so the
	// RFC 5798 pseudo-header form is a VRRPv3 choice: under version 2 the leaf
	// would be accepted and then do nothing.
	if g.Version == versionV2 && g.Checksum == packet.ChecksumRFC5798Compatible {
		return fmt.Errorf("%s: checksum rfc5798-compatible is a VRRPv3 setting and cannot be combined with version 2, whose checksum never covers a pseudo-header (RFC 3768 Section 5.3.7); remove checksum or configure version 3", where)
	}

	if err := validateTracking(g, where); err != nil {
		return err
	}

	return validateInterval(g, where)
}

// validateTracking applies the cross-leaf rules the track container needs
// sibling context for: ownership, which lives on the group rather than on the
// container, and the list maximum the YANG grammar states per leaf.
func validateTracking(g GroupSpec, where string) error {
	if len(g.TrackedInterfaces) == 0 {
		return nil
	}

	// RFC 9568 Section 5.2.4: "The priority value for the VRRP Router that owns
	// the IPvX address associated with the Virtual Router MUST be 255
	// (decimal)." A decrement can never take effect on that router, so ze
	// refuses the leaf rather than accepting it and ignoring it: a group that
	// reports tracking in `show configuration` and never lowers its priority
	// reads to an operator as a broken failover.
	if g.IsOwner {
		return fmt.Errorf("%s: track cannot be combined with an address-owner group, whose priority is fixed at 255 (RFC 9568 Section 5.2.4) so no decrement can take effect; remove track, or move the virtual address off this unit's address list",
			where)
	}

	if len(g.TrackedInterfaces) > maxTrackedInterfaces {
		return fmt.Errorf("%s: %d track interface entries exceed the maximum of %d", where, len(g.TrackedInterfaces), maxTrackedInterfaces)
	}

	for _, t := range g.TrackedInterfaces {
		if t.PriorityDecrement < trackDecrementMin || t.PriorityDecrement > trackDecrementMax {
			return fmt.Errorf("%s: track interface %q: priority-decrement %d is out of range; configure %d..%d",
				where, t.Name, t.PriorityDecrement, trackDecrementMin, trackDecrementMax)
		}
	}
	return nil
}

// validateInterval narrows the YANG-native interval range to what the group's
// version can actually encode on the wire.
func validateInterval(g GroupSpec, where string) error {
	switch g.Version {
	case versionV3:
		// RFC 9568 Section 5.2.7: the Max Advertise Interval field is 12 bits of
		// centiseconds, so ze rejects sub-centisecond granularity at verify time
		// rather than rounding behind the operator's back.
		if g.AdvertIntervalMs < v3IntervalMinMs || g.AdvertIntervalMs > v3IntervalMaxMs {
			return fmt.Errorf("%s: advertise-interval-milliseconds %d is out of range for VRRPv3; configure %d..%d",
				where, g.AdvertIntervalMs, v3IntervalMinMs, v3IntervalMaxMs)
		}
		if g.AdvertIntervalMs%v3IntervalStepMs != 0 {
			return fmt.Errorf("%s: advertise-interval-milliseconds %d is not a multiple of %d; VRRPv3 encodes centiseconds on the wire (RFC 9568 Section 5.2.7)",
				where, g.AdvertIntervalMs, v3IntervalStepMs)
		}
	case versionV2:
		// RFC 3768 Section 5.3.7: the Adver Int field is 8 bits of whole seconds.
		if g.AdvertIntervalMs < v2IntervalMinMs || g.AdvertIntervalMs > v2IntervalMaxMs {
			return fmt.Errorf("%s: advertise-interval-milliseconds %d is out of range for VRRPv2; configure %d..%d",
				where, g.AdvertIntervalMs, v2IntervalMinMs, v2IntervalMaxMs)
		}
		if g.AdvertIntervalMs%v2IntervalStepMs != 0 {
			return fmt.Errorf("%s: advertise-interval-milliseconds %d is not a whole number of seconds; VRRPv2 encodes seconds on the wire (RFC 3768 Section 5.3.7)",
				where, g.AdvertIntervalMs)
		}
	default:
		return fmt.Errorf("%s: unsupported version %d; configure 2 or 3", where, g.Version)
	}
	return nil
}

// ownsAny reports whether any VIP equals one of the unit's real addresses,
// which makes this router the address owner for the group.
func ownsAny(vips, real []netip.Addr) bool {
	for _, vip := range vips {
		if slices.Contains(real, vip) {
			return true
		}
	}
	return false
}

// parseAddressList extracts the bare addresses from a unit's address leaf-list,
// dropping the prefix length (owner detection compares addresses, not prefixes).
func parseAddressList(v any) []netip.Addr {
	var out []netip.Addr
	for _, e := range asSlice(v) {
		s, ok := e.(string)
		if !ok {
			continue
		}
		if pfx, err := netip.ParsePrefix(s); err == nil {
			out = append(out, pfx.Addr())
			continue
		}
		if addr, err := netip.ParseAddr(s); err == nil {
			out = append(out, addr)
		}
	}
	return out
}

// parsePrefixList extracts the addresses WITH their prefix length from a unit's
// address leaf-list, keeping only entries that carry a prefix (a bare address
// has no subnet to contribute). Used to size the VIP mask (register.go vipCIDR).
func parsePrefixList(v any) []netip.Prefix {
	var out []netip.Prefix
	for _, e := range asSlice(v) {
		s, ok := e.(string)
		if !ok {
			continue
		}
		if pfx, err := netip.ParsePrefix(s); err == nil {
			out = append(out, pfx)
		}
	}
	return out
}

// asSlice normalizes a leaf-list value, which arrives as a JSON array or, when
// a single element was configured, as a bare scalar.
func asSlice(v any) []any {
	switch t := v.(type) {
	case []any:
		return t
	case nil:
		return nil
	default:
		return []any{t}
	}
}

// asBool accepts the shapes a boolean leaf can arrive in.
//
// The text config parser stores scalars as strings ("true"), while a JSON
// producer sends a real bool. Accepting only one shape drops the other
// silently, which is how `accept-mode true` once parsed as false and slipped
// past its own validator. An uninterpretable value is an error, never a
// default: config an operator wrote must take effect or be refused.
func asBool(v any) (bool, error) {
	switch t := v.(type) {
	case bool:
		return t, nil
	case string:
		b, err := strconv.ParseBool(t)
		if err != nil {
			return false, fmt.Errorf("%q is not a boolean (want true or false)", t)
		}
		return b, nil
	default:
		return false, fmt.Errorf("%v is not a boolean (want true or false)", v)
	}
}

// asUint accepts the numeric shapes a config tree can carry (JSON numbers, or
// strings from text-form producers) and range-checks the result.
func asUint(v any, max uint64) (uint64, error) {
	var n uint64
	switch t := v.(type) {
	case float64:
		if t < 0 || t != float64(uint64(t)) {
			return 0, fmt.Errorf("%v is not a whole number", t)
		}
		n = uint64(t)
	case string:
		parsed, err := strconv.ParseUint(t, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%q is not a number", t)
		}
		n = parsed
	default:
		return 0, fmt.Errorf("%v is not a number", v)
	}
	if n > max {
		return 0, fmt.Errorf("%d exceeds the maximum of %d", n, max)
	}
	return n, nil
}
