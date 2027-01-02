// Design: docs/architecture/doctor-and-health-checks.md -- runtime health check for configured bond interfaces
// Related: doctor_codes.go -- codeDoctorIfaceBondDegraded registration metadata
// Related: register.go -- installs bondDoctorCheck cross-platform
// Related: metric_bond.go -- counts the active members of a bond with bondMemberIsActive
// Related: bond.go -- BondMemberInfo and BondMode types

package iface

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// bondOperstateUnknown is the operstate value reported for links whose kernel
// driver does not track carrier. Declared here because doctor_linux.go's
// operstateUnknown is gated to //go:build linux.
const bondOperstateUnknown = "unknown"

// bondDoctorCheck is the cross-platform runtime doctor check installed from
// register.go's init().
var bondDoctorCheck = diagnostic.DoctorCheck{
	Name:         "iface-bond",
	Phase:        diagnostic.DoctorPhaseRuntime,
	Order:        135,
	Component:    reportSourceIface,
	Dependencies: []string{"interface-backend"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeDoctorIfaceBondDegraded},
	Check:        checkBondInterfaces,
}

// bondMemberIsActive reports whether a bond member is actively forwarding
// traffic for mode. Shared by doctor_bond.go and metric_bond.go so doctor
// warnings and the metrics agree on what counts as an active member.
//
// For 802.3ad, formatLACPPortState (internal/plugins/iface/netlink/bond_rtnetlink_linux.go)
// emits comma-separated IEEE 802.1AX flag names; a member is active only when
// MII status is "up" (when reported) and ActorState contains both "collecting"
// and "distributing" (or, when ActorState is absent, State is "active" and
// MIIStatus is "up").
func bondMemberIsActive(mode string, m BondMemberInfo) bool {
	if parsed, ok := ParseBondMode(mode); ok && parsed == BondMode8023AD {
		if m.MIIStatus != "" && m.MIIStatus != LinkStateUp {
			return false
		}
		if m.ActorState != "" {
			return lacpStateHasFlag(m.ActorState, "collecting") && lacpStateHasFlag(m.ActorState, "distributing")
		}
		return m.State == bondValueActive && m.MIIStatus == LinkStateUp
	}
	return m.MIIStatus == LinkStateUp || m.State == bondValueActive
}

func lacpStateHasFlag(state, flag string) bool {
	for token := range strings.SplitSeq(state, ",") {
		if strings.TrimSpace(token) == flag {
			return true
		}
	}
	return false
}

// checkBondInterfaces inspects every enabled configured bond against live
// backend state and emits doctor-iface-bond-degraded when a bond is missing,
// operationally down with configured members, below min-links, has an 802.3ad
// member not collecting and distributing, or has fewer active members than
// configured. Skips silently when no bonds are configured or no backend is
// available.
func checkBondInterfaces(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards bondDoctorCheck -- a doctor run without a parsed *config.Tree has no configured bonds to evaluate
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	ifaceBlock := tree.GetContainer(configRootInterface)
	if ifaceBlock == nil {
		return nil
	}
	bondList := ifaceBlock.GetList(TypeBond)
	if len(bondList) == 0 {
		return nil
	}
	backend := GetBackend()
	if backend == nil {
		return nil
	}
	liveList, err := backend.ListInterfaces()
	// refuse-by-default: guards bondDoctorCheck -- when the backend is not ready or refuses to list interfaces, live bond health cannot be judged so skip silently instead of raising false degraded warnings
	if err != nil {
		return nil
	}
	liveByName := make(map[string]InterfaceInfo, len(liveList))
	for i := range liveList {
		liveByName[liveList[i].Name] = liveList[i]
	}

	var diags []diagnostic.Diagnostic
	for _, name := range slices.Sorted(maps.Keys(bondList)) {
		entry := bondList[name]
		if entry == nil {
			continue
		}
		if entry.IsInactive() {
			continue
		}
		if raw, has := entry.Get("disable"); has && raw == "true" {
			continue
		}
		if diag := evaluateBondHealth(name, entry, liveByName); diag != nil {
			diags = append(diags, *diag)
		}
	}
	return diags
}

func configuredBondMembers(entry *config.Tree) int {
	if members := entry.GetSlice("member"); len(members) > 0 {
		return len(members)
	}
	if raw, ok := entry.Get("member"); ok && raw != "" {
		return len(strings.Fields(raw))
	}
	return 0
}

func isBondMode8023AD(raw string) bool {
	parsed, ok := ParseBondMode(raw)
	return ok && parsed == BondMode8023AD
}

func evaluateBondHealth(name string, entry *config.Tree, liveByName map[string]InterfaceInfo) *diagnostic.Diagnostic {
	mode := BondMode8023AD
	if raw, ok := entry.Get("mode"); ok && raw != "" {
		if parsed, valid := ParseBondMode(raw); valid {
			mode = parsed
		} else {
			mode = BondModeUnspecified
		}
	}
	var minLinks int
	if raw, ok := entry.Get("min-links"); ok && raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			minLinks = v
		}
	}
	configured := configuredBondMembers(entry)
	fix := "ze show interface | limit name " + name

	live, found := liveByName[name]
	if !found {
		var tb textbuf.Buffer
		tb.Str("bond ").Str(name).Str(" is missing (0/").Int(int64(configured)).
			Str(" active members); inspect with ze show interface ").Str(name)
		return &diagnostic.Diagnostic{
			Code:     codeDoctorIfaceBondDegraded,
			Severity: diagnostic.SeverityWarning,
			Message:  tb.String(),
			Fix:      fix,
		}
	}

	if live.Bond != nil && live.Bond.MembersUnread {
		return nil // No count is known. The backend reported the failed read itself.
	}
	active, nonCollecting := countBondMembers(mode, live.Bond)
	reasons := collectBondDegradedReasons(mode, configured, minLinks, active, live, nonCollecting)
	if len(reasons) == 0 {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str("bond ").Str(name).Str(" degraded (").Join(reasons, "; ").
		Str("): ").Int(int64(active)).Byte('/').Int(int64(configured)).
		Str(" active members; inspect with ze show interface ").Str(name)
	return &diagnostic.Diagnostic{
		Code:     codeDoctorIfaceBondDegraded,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
		Fix:      fix,
	}
}

func countBondMembers(configuredMode BondMode, info *BondInfo) (active int, nonCollecting []string) {
	if info == nil {
		return 0, nil
	}
	evalMode := configuredMode.String()
	isLACP := configuredMode == BondMode8023AD
	if info.Mode != "" {
		evalMode = info.Mode
		if !isLACP {
			isLACP = isBondMode8023AD(info.Mode)
		}
	}
	for i := range info.Members {
		m := info.Members[i]
		if bondMemberIsActive(evalMode, m) {
			active++
			continue
		}
		if isLACP {
			nonCollecting = append(nonCollecting, m.Name)
		}
	}
	return active, nonCollecting
}

func collectBondDegradedReasons(mode BondMode, configured, minLinks, active int, live InterfaceInfo, nonCollecting []string) []string {
	var reasons []string
	var tb textbuf.Buffer
	if configured > 0 && live.State != LinkStateUp && live.State != bondOperstateUnknown {
		state := live.State
		if state == "" {
			state = "unset"
		}
		reasons = append(reasons, tb.Reset().Str("operstate ").Str(state).String())
	}
	if minLinks > 0 && active < minLinks {
		reasons = append(reasons, tb.Reset().Str("below min-links ").Int(int64(minLinks)).String())
	}
	isLACP := mode == BondMode8023AD
	if !isLACP && live.Bond != nil {
		isLACP = isBondMode8023AD(live.Bond.Mode)
	}
	if isLACP && len(nonCollecting) > 0 {
		slices.Sort(nonCollecting)
		reasons = append(reasons, tb.Reset().Str("member not collecting/distributing: ").Join(nonCollecting, ", ").String())
	}
	if configured > 0 && active < configured {
		reasons = append(reasons, "active members below configured")
	}
	return reasons
}
