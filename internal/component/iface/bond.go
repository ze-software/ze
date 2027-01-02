// Design: docs/features/interfaces.md -- Bond interface specification and types
// Overview: iface.go -- shared types and topic constants
// Related: backend.go -- Backend bond operations
// Related: register_kind_bond.go -- bond interface-kind registration

package iface

import (
	"fmt"
	"strconv"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// BondMode selects the link aggregation mode for a bond interface.
type BondMode uint8

// BondMode values. Zero is BondModeUnspecified.
const (
	BondModeUnspecified BondMode = iota
	BondMode8023AD
	BondModeActiveBackup
	BondModeBalanceXOR
	BondModeBroadcast
	BondModeBalanceRR
)

// String returns the YANG spelling of the bond mode.
func (m BondMode) String() string {
	// enumeration: gated by TestBondNamesMatchTheModel
	switch m {
	case BondModeUnspecified:
		return ""
	case BondMode8023AD:
		return "802.3ad"
	case BondModeActiveBackup:
		return "active-backup"
	case BondModeBalanceXOR:
		return "balance-xor"
	case BondModeBroadcast:
		return "broadcast"
	case BondModeBalanceRR:
		return "balance-rr"
	default:
		panic("BUG: iface: unknown BondMode")
	}
}

// ParseBondMode parses a YANG bond mode string.
func ParseBondMode(name string) (BondMode, bool) {
	// enumeration: gated by TestBondNamesMatchTheModel
	switch name {
	case "802.3ad":
		return BondMode8023AD, true
	case "active-backup":
		return BondModeActiveBackup, true
	case "balance-xor":
		return BondModeBalanceXOR, true
	case "broadcast":
		return BondModeBroadcast, true
	case "balance-rr":
		return BondModeBalanceRR, true
	default:
		return BondModeUnspecified, false
	}
}

// BondHashPolicy selects the transmit hash policy for 802.3ad and balance-xor bonds.
type BondHashPolicy uint8

// BondHashPolicy values. Zero is BondHashPolicyUnspecified.
const (
	BondHashPolicyUnspecified BondHashPolicy = iota
	BondHashPolicyLayer2
	BondHashPolicyLayer23
	BondHashPolicyLayer34
	BondHashPolicyEncap23
	BondHashPolicyEncap34
	BondHashPolicyVLANSrcMAC
)

// String returns the YANG spelling of the bond hash policy.
func (p BondHashPolicy) String() string {
	// enumeration: gated by TestBondNamesMatchTheModel
	switch p {
	case BondHashPolicyUnspecified:
		return ""
	case BondHashPolicyLayer2:
		return "layer2"
	case BondHashPolicyLayer23:
		return "layer2+3"
	case BondHashPolicyLayer34:
		return "layer3+4"
	case BondHashPolicyEncap23:
		return "encap2+3"
	case BondHashPolicyEncap34:
		return "encap3+4"
	case BondHashPolicyVLANSrcMAC:
		return "vlan+srcmac"
	default:
		panic("BUG: iface: unknown BondHashPolicy")
	}
}

// ParseBondHashPolicy parses a YANG bond hash-policy string.
func ParseBondHashPolicy(name string) (BondHashPolicy, bool) {
	// enumeration: gated by TestBondNamesMatchTheModel
	switch name {
	case "layer2":
		return BondHashPolicyLayer2, true
	case "layer2+3":
		return BondHashPolicyLayer23, true
	case "layer3+4":
		return BondHashPolicyLayer34, true
	case "encap2+3":
		return BondHashPolicyEncap23, true
	case "encap3+4":
		return BondHashPolicyEncap34, true
	case "vlan+srcmac":
		return BondHashPolicyVLANSrcMAC, true
	default:
		return BondHashPolicyUnspecified, false
	}
}

// BondLACPRate selects the requested LACPDU transmit rate for 802.3ad bonds.
type BondLACPRate uint8

// BondLACPRate values. Zero is BondLACPRateUnspecified.
const (
	BondLACPRateUnspecified BondLACPRate = iota
	BondLACPRateSlow
	BondLACPRateFast
)

// String returns the YANG spelling of the LACP rate.
func (r BondLACPRate) String() string {
	switch r {
	case BondLACPRateUnspecified:
		return ""
	case BondLACPRateSlow:
		return "slow"
	case BondLACPRateFast:
		return "fast"
	default:
		panic("BUG: iface: unknown BondLACPRate")
	}
}

// ParseBondLACPRate parses a YANG lacp/rate string.
func ParseBondLACPRate(name string) (BondLACPRate, bool) {
	switch name {
	case "slow":
		return BondLACPRateSlow, true
	case "fast":
		return BondLACPRateFast, true
	default:
		return BondLACPRateUnspecified, false
	}
}

// BondLACPMode selects active or passive LACP negotiation for 802.3ad bonds.
type BondLACPMode uint8

// BondLACPMode values. Zero is BondLACPModeUnspecified.
const (
	BondLACPModeUnspecified BondLACPMode = iota
	BondLACPModeActive
	BondLACPModePassive
)

// String returns the YANG spelling of the LACP mode.
func (m BondLACPMode) String() string {
	switch m {
	case BondLACPModeUnspecified:
		return ""
	case BondLACPModeActive:
		return bondValueActive
	case BondLACPModePassive:
		return "passive"
	default:
		panic("BUG: iface: unknown BondLACPMode")
	}
}

// ParseBondLACPMode parses a YANG lacp/mode string.
func ParseBondLACPMode(name string) (BondLACPMode, bool) {
	switch name {
	case bondValueActive:
		return BondLACPModeActive, true
	case "passive":
		return BondLACPModePassive, true
	default:
		return BondLACPModeUnspecified, false
	}
}

// BondLACPSelect selects the 802.3ad aggregator selection policy.
type BondLACPSelect uint8

// BondLACPSelect values. Zero is BondLACPSelectUnspecified.
const (
	BondLACPSelectUnspecified BondLACPSelect = iota
	BondLACPSelectStable
	BondLACPSelectBandwidth
	BondLACPSelectCount
)

// String returns the YANG spelling of the LACP select policy.
func (s BondLACPSelect) String() string {
	// enumeration: gated by TestBondNamesMatchTheModel
	switch s {
	case BondLACPSelectUnspecified:
		return ""
	case BondLACPSelectStable:
		return "stable"
	case BondLACPSelectBandwidth:
		return "bandwidth"
	case BondLACPSelectCount:
		return "count"
	default:
		panic("BUG: iface: unknown BondLACPSelect")
	}
}

// ParseBondLACPSelect parses a YANG lacp/select string.
func ParseBondLACPSelect(name string) (BondLACPSelect, bool) {
	// enumeration: gated by TestBondNamesMatchTheModel
	switch name {
	case "stable":
		return BondLACPSelectStable, true
	case "bandwidth":
		return BondLACPSelectBandwidth, true
	case "count":
		return BondLACPSelectCount, true
	default:
		return BondLACPSelectUnspecified, false
	}
}

// BondPrimaryReselect selects when active-backup mode returns to its primary member.
type BondPrimaryReselect uint8

// BondPrimaryReselect values. Zero is BondPrimaryReselectUnspecified.
const (
	BondPrimaryReselectUnspecified BondPrimaryReselect = iota
	BondPrimaryReselectAlways
	BondPrimaryReselectBetter
	BondPrimaryReselectFailure
)

// String returns the YANG spelling of the primary-reselect policy.
func (r BondPrimaryReselect) String() string {
	// enumeration: gated by TestBondNamesMatchTheModel
	switch r {
	case BondPrimaryReselectUnspecified:
		return ""
	case BondPrimaryReselectAlways:
		return "always"
	case BondPrimaryReselectBetter:
		return "better"
	case BondPrimaryReselectFailure:
		return "failure"
	default:
		panic("BUG: iface: unknown BondPrimaryReselect")
	}
}

// ParseBondPrimaryReselect parses a YANG primary-reselect string.
func ParseBondPrimaryReselect(name string) (BondPrimaryReselect, bool) {
	// enumeration: gated by TestBondNamesMatchTheModel
	switch name {
	case "always":
		return BondPrimaryReselectAlways, true
	case "better":
		return BondPrimaryReselectBetter, true
	case "failure":
		return BondPrimaryReselectFailure, true
	default:
		return BondPrimaryReselectUnspecified, false
	}
}

// BondFailOverMac selects the MAC policy during active-backup failover.
type BondFailOverMac uint8

// BondFailOverMac values. Zero is BondFailOverMacUnspecified.
const (
	BondFailOverMacUnspecified BondFailOverMac = iota
	BondFailOverMacNone
	BondFailOverMacActive
	BondFailOverMacFollow
)

// String returns the YANG spelling of the fail-over-mac policy.
func (f BondFailOverMac) String() string {
	switch f {
	case BondFailOverMacUnspecified:
		return ""
	case BondFailOverMacNone:
		return bondValueNone
	case BondFailOverMacActive:
		return bondValueActive
	case BondFailOverMacFollow:
		return "follow"
	default:
		panic("BUG: iface: unknown BondFailOverMac")
	}
}

// ParseBondFailOverMac parses a YANG fail-over-mac string.
func ParseBondFailOverMac(name string) (BondFailOverMac, bool) {
	switch name {
	case bondValueNone:
		return BondFailOverMacNone, true
	case bondValueActive:
		return BondFailOverMacActive, true
	case "follow":
		return BondFailOverMacFollow, true
	default:
		return BondFailOverMacUnspecified, false
	}
}

// Default bond parameter values matching ze-iface-conf.yang.
const (
	defaultBondMiimon             uint32 = 100
	defaultBondLACPSystemPriority uint16 = 65535
	bondValueActive                      = "active"
	bondValueNone                        = "none"
)

// BondSpec holds the configuration parameters passed to Backend bond operations.
// Explicit *Set booleans preserve whether the operator wrote a leaf instead of
// relying on its YANG schema default, so Phase 2 verification can refuse
// mode-incompatible options cleanly.
type BondSpec struct {
	Name                  string
	Mode                  BondMode
	ModeSet               bool
	HashPolicy            BondHashPolicy
	HashPolicySet         bool
	MinLinks              uint16
	MinLinksSet           bool
	Primary               string
	PrimaryReselect       BondPrimaryReselect
	PrimaryReselectSet    bool
	FailOverMac           BondFailOverMac
	FailOverMacSet        bool
	Miimon                uint32
	MiimonSet             bool
	UpDelay               uint32
	UpDelaySet            bool
	DownDelay             uint32
	DownDelaySet          bool
	LACPSet               bool
	LACPRate              BondLACPRate
	LACPRateSet           bool
	LACPMode              BondLACPMode
	LACPModeSet           bool
	LACPSystemPriority    uint16
	LACPSystemPrioritySet bool
	LACPSelect            BondLACPSelect
	LACPSelectSet         bool
}

// defaultBondSpec returns a BondSpec populated with the YANG defaults for name.
func defaultBondSpec(name string) BondSpec {
	return BondSpec{
		Name:               name,
		Mode:               BondMode8023AD,
		HashPolicy:         BondHashPolicyLayer23,
		PrimaryReselect:    BondPrimaryReselectAlways,
		FailOverMac:        BondFailOverMacNone,
		Miimon:             defaultBondMiimon,
		LACPRate:           BondLACPRateSlow,
		LACPMode:           BondLACPModeActive,
		LACPSystemPriority: defaultBondLACPSystemPriority,
		LACPSelect:         BondLACPSelectStable,
	}
}

// bondEntry represents a configured bond interface.
type bondEntry struct {
	ifaceEntry
	Spec    BondSpec
	Members []string
}

// BondInfo reports live bond and 802.3ad aggregator state in show interface JSON.
type BondInfo struct {
	Mode           string           `json:"mode"`
	HashPolicy     string           `json:"hash-policy,omitempty"`
	MinLinks       uint16           `json:"min-links,omitempty"`
	LACPRate       string           `json:"lacp-rate,omitempty"`
	LACPMode       string           `json:"lacp-mode,omitempty"`
	SystemPriority uint16           `json:"system-priority,omitempty"`
	LACPSelect     string           `json:"lacp-select,omitempty"`
	Primary        string           `json:"primary,omitempty"`
	AggregatorID   uint16           `json:"aggregator-id,omitempty"`
	ActorKey       uint16           `json:"actor-key,omitempty"`
	PartnerKey     uint16           `json:"partner-key,omitempty"`
	PartnerMAC     string           `json:"partner-mac,omitempty"`
	Members        []BondMemberInfo `json:"members,omitempty"`
	// MembersUnread says that the backend could not read the members or their LACP state.
	// Members is then not the whole answer, and a reader MUST NOT count it.
	MembersUnread bool `json:"-"`
}

// BondMemberInfo reports per-member status and LACP state for a bond.
// LACPDURx and LACPDUTx are optional pointers so backends that expose no
// per-member packet counters (such as Linux rtnetlink) omit them rather than
// reporting fabricated zeros.
type BondMemberInfo struct {
	Name            string  `json:"name"`
	State           string  `json:"state,omitempty"`
	MIIStatus       string  `json:"mii-status,omitempty"`
	LinkFailures    uint32  `json:"link-failures,omitempty"`
	PermanentMAC    string  `json:"permanent-mac-address,omitempty"`
	AggregatorID    uint16  `json:"aggregator-id,omitempty"`
	ActorSystemID   string  `json:"actor-system-id,omitempty"`
	PartnerSystemID string  `json:"partner-system-id,omitempty"`
	ActorKey        uint16  `json:"actor-key,omitempty"`
	PartnerKey      uint16  `json:"partner-key,omitempty"`
	ActorState      string  `json:"actor-state,omitempty"`
	PartnerState    string  `json:"partner-state,omitempty"`
	LACPDURx        *uint64 `json:"lacpdu-rx,omitempty"`
	LACPDUTx        *uint64 `json:"lacpdu-tx,omitempty"`
}

// parseBondEntry walks the JSON map for one bond list entry.
func parseBondEntry(name string, m map[string]any) (bondEntry, error) {
	iface, err := parseIfaceEntry(TypeBond, name, m)
	if err != nil {
		return bondEntry{}, err
	}
	spec := defaultBondSpec(name)
	entry := bondEntry{ifaceEntry: iface, Spec: spec}
	if m == nil {
		return entry, nil
	}
	entry.Members = configvalue.LeafList(m["member"])
	if err := parseBondModeAndPolicy(&entry.Spec, m); err != nil {
		return bondEntry{}, err
	}
	if err := parseBondLinkOptions(&entry.Spec, m); err != nil {
		return bondEntry{}, err
	}
	if err := parseBondLACP(&entry.Spec, m); err != nil {
		return bondEntry{}, err
	}
	return entry, nil
}

func parseBondModeAndPolicy(spec *BondSpec, m map[string]any) error {
	if raw, ok := m["mode"].(string); ok && raw != "" {
		mode, valid := ParseBondMode(raw)
		if !valid {
			return fmt.Errorf("bond mode %q: invalid value", raw)
		}
		spec.Mode = mode
		spec.ModeSet = true
	}
	if raw, ok := m["hash-policy"].(string); ok && raw != "" {
		policy, valid := ParseBondHashPolicy(raw)
		if !valid {
			return fmt.Errorf("bond hash-policy %q: invalid value", raw)
		}
		spec.HashPolicy = policy
		spec.HashPolicySet = true
	}
	return nil
}

func parseBondLinkOptions(spec *BondSpec, m map[string]any) error {
	if raw, ok := m["min-links"].(string); ok && raw != "" {
		val, err := strconv.ParseUint(raw, 10, 16)
		if err != nil {
			return fmt.Errorf("bond min-links %q: %w", raw, err)
		}
		spec.MinLinks = uint16(val)
		spec.MinLinksSet = true
	}
	if raw, ok := m["primary"].(string); ok && raw != "" {
		spec.Primary = raw
	}
	if raw, ok := m["primary-reselect"].(string); ok && raw != "" {
		reselect, valid := ParseBondPrimaryReselect(raw)
		if !valid {
			return fmt.Errorf("bond primary-reselect %q: invalid value", raw)
		}
		spec.PrimaryReselect = reselect
		spec.PrimaryReselectSet = true
	}
	if raw, ok := m["fail-over-mac"].(string); ok && raw != "" {
		fom, valid := ParseBondFailOverMac(raw)
		if !valid {
			return fmt.Errorf("bond fail-over-mac %q: invalid value", raw)
		}
		spec.FailOverMac = fom
		spec.FailOverMacSet = true
	}
	if raw, ok := m["miimon"].(string); ok && raw != "" {
		val, err := strconv.ParseUint(raw, 10, 32)
		if err != nil {
			return fmt.Errorf("bond miimon %q: %w", raw, err)
		}
		spec.Miimon = uint32(val)
		spec.MiimonSet = true
	}
	if raw, ok := m["up-delay"].(string); ok && raw != "" {
		val, err := strconv.ParseUint(raw, 10, 32)
		if err != nil {
			return fmt.Errorf("bond up-delay %q: %w", raw, err)
		}
		spec.UpDelay = uint32(val)
		spec.UpDelaySet = true
	}
	if raw, ok := m["down-delay"].(string); ok && raw != "" {
		val, err := strconv.ParseUint(raw, 10, 32)
		if err != nil {
			return fmt.Errorf("bond down-delay %q: %w", raw, err)
		}
		spec.DownDelay = uint32(val)
		spec.DownDelaySet = true
	}
	return nil
}

func parseBondLACP(spec *BondSpec, m map[string]any) error {
	lacpMap, ok := m["lacp"].(map[string]any)
	// refuse-by-default: guards parseBondEntry -- an absent lacp container leaves the YANG defaults in place
	if !ok {
		return nil
	}
	spec.LACPSet = true
	if raw, ok := lacpMap["rate"].(string); ok && raw != "" {
		rate, valid := ParseBondLACPRate(raw)
		if !valid {
			return fmt.Errorf("bond lacp rate %q: invalid value", raw)
		}
		spec.LACPRate = rate
		spec.LACPRateSet = true
	}
	if raw, ok := lacpMap["mode"].(string); ok && raw != "" {
		mode, valid := ParseBondLACPMode(raw)
		if !valid {
			return fmt.Errorf("bond lacp mode %q: invalid value", raw)
		}
		spec.LACPMode = mode
		spec.LACPModeSet = true
	}
	if raw, ok := lacpMap["system-priority"].(string); ok && raw != "" {
		val, err := strconv.ParseUint(raw, 10, 16)
		if err != nil {
			return fmt.Errorf("bond lacp system-priority %q: %w", raw, err)
		}
		if val < 1 {
			bondPath := bondCLIPathPrefix + spec.Name
			return opererr.New(
				bondPath+" lacp system-priority 0 is outside range 1..65535",
				"IEEE 802.3ad requires a nonzero 16-bit actor system priority",
				"set "+bondPath+" lacp system-priority "+strconv.Itoa(int(defaultBondLACPSystemPriority)),
			)
		}
		spec.LACPSystemPriority = uint16(val)
		spec.LACPSystemPrioritySet = true
	}
	if raw, ok := lacpMap["select"].(string); ok && raw != "" {
		sel, valid := ParseBondLACPSelect(raw)
		if !valid {
			return fmt.Errorf("bond lacp select %q: invalid value", raw)
		}
		spec.LACPSelect = sel
		spec.LACPSelectSet = true
	}
	return nil
}

// IEEE 802.1AX LACP port state bitmask flags shared by kernel and VPP backends.
const (
	lacpPortStateActivity     uint16 = 1 << 0
	lacpPortStateTimeout      uint16 = 1 << 1
	lacpPortStateAggregation  uint16 = 1 << 2
	lacpPortStateSync         uint16 = 1 << 3
	lacpPortStateCollecting   uint16 = 1 << 4
	lacpPortStateDistributing uint16 = 1 << 5
	lacpPortStateDefaulted    uint16 = 1 << 6
	lacpPortStateExpired      uint16 = 1 << 7
)

var lacpPortStateFlags = []struct {
	bit  uint16
	name string
}{
	{lacpPortStateActivity, "activity"},
	{lacpPortStateTimeout, "timeout"},
	{lacpPortStateAggregation, "aggregation"},
	{lacpPortStateSync, "sync"},
	{lacpPortStateCollecting, "collecting"},
	{lacpPortStateDistributing, "distributing"},
	{lacpPortStateDefaulted, "defaulted"},
	{lacpPortStateExpired, "expired"},
}

// FormatLACPPortState renders an IEEE 802.1AX LACP port state bitmask as a
// comma-separated list of flag names, or "none" when no bits are set.
func FormatLACPPortState(state uint16) string {
	var tb textbuf.Buffer
	wrote := false
	for _, f := range lacpPortStateFlags {
		if state&f.bit == 0 {
			continue
		}
		if wrote {
			tb.Byte(',')
		}
		tb.Str(f.name)
		wrote = true
	}
	if !wrote {
		return bondValueNone
	}
	return tb.String()
}
