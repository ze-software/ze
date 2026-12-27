// Design: docs/architecture/iface/logical-name-resolution.md -- Phase 2a translates aggregator members through interfaceTargets
// Related: config_apply.go -- applyConfigPass runs releaseRemovedAggregatorMembers, applyBondReload, enslaveBondMembers, enslaveBridgeMembers
// Related: config_bridge_members.go -- enslaveBridgeMembers runs after enslaveBondMembers so a bond can be a bridge member
// Related: bond.go -- BondSpec and typed enums

package iface

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// bondReloadAction classifies how an existing bond is updated when its desired
// configuration differs from the previous config or live kernel/VPP state.
type bondReloadAction uint8

// bondReloadAction values ordered by escalating impact (None < Live < IfDown < NoSlaves).
const (
	bondReloadNone bondReloadAction = iota
	bondReloadLive
	bondReloadIfDown
	bondReloadNoSlaves
	bondReloadVPPReattach
	bondReloadVPPRecreate
)

// String returns a human-readable label for the reload action.
func (a bondReloadAction) String() string {
	switch a {
	case bondReloadNone:
		return bondValueNone
	case bondReloadLive:
		return "live"
	case bondReloadIfDown:
		return "ifdown"
	case bondReloadNoSlaves:
		return "noslaves"
	case bondReloadVPPReattach:
		return "vpp-reattach"
	case bondReloadVPPRecreate:
		return "vpp-recreate"
	default:
		panic("BUG: iface: unknown bondReloadAction")
	}
}

func upgradeBondReload(cur, next bondReloadAction) bondReloadAction {
	if next > cur {
		return next
	}
	return cur
}

// normalizeBondSpec fills YANG schema defaults for unset fields so comparisons
// treat an omitted leaf identically to its explicit default value.
func normalizeBondSpec(spec BondSpec) BondSpec {
	if spec.Mode == BondModeUnspecified {
		spec.Mode = BondMode8023AD
	}
	if spec.HashPolicy == BondHashPolicyUnspecified {
		spec.HashPolicy = BondHashPolicyLayer23
	}
	if spec.LACPRate == BondLACPRateUnspecified {
		spec.LACPRate = BondLACPRateSlow
	}
	if spec.LACPMode == BondLACPModeUnspecified {
		spec.LACPMode = BondLACPModeActive
	}
	if !spec.LACPSystemPrioritySet && spec.LACPSystemPriority == 0 {
		spec.LACPSystemPriority = defaultBondLACPSystemPriority
	}
	if spec.LACPSelect == BondLACPSelectUnspecified {
		spec.LACPSelect = BondLACPSelectStable
	}
	if spec.PrimaryReselect == BondPrimaryReselectUnspecified {
		spec.PrimaryReselect = BondPrimaryReselectAlways
	}
	if spec.FailOverMac == BondFailOverMacUnspecified {
		spec.FailOverMac = BondFailOverMacNone
	}
	if !spec.MiimonSet && spec.Miimon == 0 {
		spec.Miimon = defaultBondMiimon
	}
	return spec
}

// classifyBondReload compares live BondInfo against desired BondSpec and
// returns the least-disruptive reload action needed. A matching live bond
// returns bondReloadNone so daemon restarts adopt with zero member flap (AC-13).
func classifyBondReload(current *BondInfo, desired BondSpec, primaryDevice, backendName string) bondReloadAction {
	if current == nil {
		return bondReloadNone
	}
	want := normalizeBondSpec(desired)
	if backendName == vppBackendName {
		return classifyBondReloadVPP(current, want)
	}
	return classifyBondReloadKernel(current, want, primaryDevice)
}

func classifyBondReloadVPP(current *BondInfo, want BondSpec) bondReloadAction {
	if current.Mode != "" {
		curMode, ok := ParseBondMode(current.Mode)
		if !ok {
			return bondReloadVPPRecreate
		}
		if curMode != want.Mode {
			return bondReloadVPPRecreate
		}
	}
	if want.Mode == BondMode8023AD || want.Mode == BondModeBalanceXOR {
		if current.HashPolicy != "" {
			curPolicy, ok := ParseBondHashPolicy(current.HashPolicy)
			if !ok {
				return bondReloadVPPRecreate
			}
			if curPolicy != want.HashPolicy {
				return bondReloadVPPRecreate
			}
		}
	}
	if want.Mode == BondMode8023AD {
		if current.LACPRate != "" {
			curRate, ok := ParseBondLACPRate(current.LACPRate)
			if !ok {
				return bondReloadVPPReattach
			}
			if curRate != want.LACPRate {
				return bondReloadVPPReattach
			}
		}
		if current.LACPMode != "" {
			curLACPMode, ok := ParseBondLACPMode(current.LACPMode)
			if !ok {
				return bondReloadVPPReattach
			}
			if curLACPMode != want.LACPMode {
				return bondReloadVPPReattach
			}
		}
	}
	return bondReloadNone
}

func classifyBondReloadKernel(current *BondInfo, want BondSpec, primaryDevice string) bondReloadAction {
	action := bondReloadNone
	if current.Mode != "" {
		curMode, ok := ParseBondMode(current.Mode)
		if !ok {
			return bondReloadNoSlaves
		}
		if curMode != want.Mode {
			return bondReloadNoSlaves
		}
	}
	if want.Mode == BondMode8023AD {
		if current.LACPRate != "" {
			curRate, ok := ParseBondLACPRate(current.LACPRate)
			if !ok || curRate != want.LACPRate {
				action = upgradeBondReload(action, bondReloadIfDown)
			}
		}
		if current.LACPMode != "" {
			curLACPMode, ok := ParseBondLACPMode(current.LACPMode)
			if !ok || curLACPMode != want.LACPMode {
				action = upgradeBondReload(action, bondReloadIfDown)
			}
		}
		if current.LACPSelect != "" {
			curSel, ok := ParseBondLACPSelect(current.LACPSelect)
			if !ok || curSel != want.LACPSelect {
				action = upgradeBondReload(action, bondReloadIfDown)
			}
		}
		if current.SystemPriority > 0 && current.SystemPriority != want.LACPSystemPriority {
			action = upgradeBondReload(action, bondReloadLive)
		}
	}
	if want.Mode == BondMode8023AD || want.Mode == BondModeBalanceXOR {
		if current.HashPolicy != "" {
			curPolicy, ok := ParseBondHashPolicy(current.HashPolicy)
			if !ok || curPolicy != want.HashPolicy {
				action = upgradeBondReload(action, bondReloadLive)
			}
		}
	}
	if current.MinLinks != want.MinLinks {
		action = upgradeBondReload(action, bondReloadLive)
	}
	if want.Mode == BondModeActiveBackup && primaryDevice != "" && current.Primary != primaryDevice {
		action = upgradeBondReload(action, bondReloadLive)
	}
	return action
}

// classifyBondSpecReload compares previous and desired BondSpec values across
// every configurable bond parameter, including kernel fields not carried in
// BondInfo (fail-over-mac, primary-reselect, miimon, up-delay, down-delay).
func classifyBondSpecReload(prev, desired BondSpec, prevPrimary, desiredPrimary, backendName string) bondReloadAction {
	p := normalizeBondSpec(prev)
	d := normalizeBondSpec(desired)
	if backendName == vppBackendName {
		return classifyBondSpecReloadVPP(p, d)
	}
	return classifyBondSpecReloadKernel(p, d, prevPrimary, desiredPrimary)
}

func classifyBondSpecReloadVPP(p, d BondSpec) bondReloadAction {
	if p.Mode != d.Mode {
		return bondReloadVPPRecreate
	}
	if d.Mode == BondMode8023AD || d.Mode == BondModeBalanceXOR {
		if p.HashPolicy != d.HashPolicy {
			return bondReloadVPPRecreate
		}
	}
	if d.Mode == BondMode8023AD {
		if p.LACPRate != d.LACPRate {
			return bondReloadVPPReattach
		}
		if p.LACPMode != d.LACPMode {
			return bondReloadVPPReattach
		}
	}
	return bondReloadNone
}

func classifyBondSpecReloadKernel(p, d BondSpec, prevPrimary, desiredPrimary string) bondReloadAction {
	if p.Mode != d.Mode {
		return bondReloadNoSlaves
	}
	if p.FailOverMac != d.FailOverMac {
		return bondReloadNoSlaves
	}
	action := bondReloadNone
	if d.Mode == BondMode8023AD {
		if p.LACPRate != d.LACPRate || p.LACPMode != d.LACPMode || p.LACPSelect != d.LACPSelect {
			action = upgradeBondReload(action, bondReloadIfDown)
		}
		if p.LACPSystemPriority != d.LACPSystemPriority {
			action = upgradeBondReload(action, bondReloadLive)
		}
	}
	if d.Mode == BondMode8023AD || d.Mode == BondModeBalanceXOR {
		if p.HashPolicy != d.HashPolicy {
			action = upgradeBondReload(action, bondReloadLive)
		}
	}
	if p.MinLinks != d.MinLinks {
		action = upgradeBondReload(action, bondReloadLive)
	}
	if d.Mode == BondModeActiveBackup {
		if prevPrimary != desiredPrimary {
			action = upgradeBondReload(action, bondReloadLive)
		}
		if p.PrimaryReselect != d.PrimaryReselect {
			action = upgradeBondReload(action, bondReloadLive)
		}
	}
	if p.Miimon != d.Miimon || p.UpDelay != d.UpDelay || p.DownDelay != d.DownDelay {
		action = upgradeBondReload(action, bondReloadLive)
	}
	return action
}

// bondMemberDevices returns the set of resolved kernel device names that are
// enslaved to any enabled bond in cfg. Phase 2, Phase 2c, and Phase 3 skip
// these devices so member-local settings and admin-up never disturb the bond.
func bondMemberDevices(cfg *ifaceConfig, targets interfaceTargets) map[string]bool {
	if cfg == nil {
		return nil
	}
	if len(cfg.Bond) == 0 {
		return nil
	}
	var members map[string]bool
	for i := range cfg.Bond {
		e := &cfg.Bond[i]
		if e.Disable {
			continue
		}
		for _, member := range e.Members {
			device, bound := targets.device(member)
			if !bound {
				continue
			}
			if members == nil {
				members = make(map[string]bool)
			}
			members[device] = true
		}
	}
	return members
}

func indexBondEntries(cfg *ifaceConfig) map[string]bondEntry {
	if cfg == nil {
		return nil
	}
	if len(cfg.Bond) == 0 {
		return nil
	}
	out := make(map[string]bondEntry, len(cfg.Bond))
	for i := range cfg.Bond {
		out[cfg.Bond[i].Name] = cfg.Bond[i]
	}
	return out
}

func indexInterfaceInfos(infos []InterfaceInfo) map[string]InterfaceInfo {
	out := make(map[string]InterfaceInfo, len(infos))
	for i := range infos {
		out[infos[i].Name] = infos[i]
	}
	return out
}

// releaseRemovedAggregatorMembers implements Step 1 of Phase 2a: before any
// BondAddMember or BridgeAddPort runs, release every member removed from a
// previous bond or bridge so single-commit bond<->bond and bridge<->bond moves
// never fail with EBUSY (AC-15). Returns the kernel device names released from
// previous bonds so MAC restoration can run once bond membership settles. A port
// that goes to a network instance (joining) is down before it is free.
func releaseRemovedAggregatorMembers(
	cfg, previous *ifaceConfig,
	targets, prevTargets interfaceTargets,
	infos []InterfaceInfo,
	joining map[string]bool,
	b Backend,
	journal *sdk.Journal,
	record func(string, error) ([]error, bool),
) (releasedBondMembers []string, errs []error, deferred, stopped bool) {
	if previous == nil {
		return nil, nil, false, false
	}
	byName := indexInterfaceInfos(infos)
	if releasedBondMembers, errs, deferred, stopped = releaseRemovedBondMembers(cfg, previous, targets, prevTargets, byName, joining, b, journal, record); stopped {
		return releasedBondMembers, errs, deferred, true
	}
	errs, deferred, stopped = releaseRemovedBridgeMembers(cfg, previous, targets, prevTargets, byName, joining, b, journal, record)
	return releasedBondMembers, errs, deferred, stopped
}

func releaseRemovedBondMembers(
	cfg, previous *ifaceConfig,
	targets, prevTargets interfaceTargets,
	byName map[string]InterfaceInfo,
	joining map[string]bool,
	b Backend,
	journal *sdk.Journal,
	record func(string, error) ([]error, bool),
) (released []string, errs []error, deferred, stopped bool) {
	if len(previous.Bond) == 0 {
		return nil, nil, false, false
	}
	staying := make(map[string]map[string]bool, len(cfg.Bond))
	for i := range cfg.Bond {
		e := &cfg.Bond[i]
		if e.Disable {
			continue
		}
		set := make(map[string]bool, len(e.Members))
		for _, member := range e.Members {
			if dev, bound := targets.device(member); bound {
				set[dev] = true
			}
		}
		staying[e.Name] = set
	}
	for i := range previous.Bond {
		prevBond := &previous.Bond[i]
		if prevBond.Disable {
			continue
		}
		bondInfo, bondKnown := byName[prevBond.Name]
		keep := staying[prevBond.Name]
		for _, member := range prevBond.Members {
			port, bound := prevTargets.device(member)
			if !bound {
				continue
			}
			if keep[port] {
				continue
			}
			if previous.sparesPort(port, prevBond.Name) {
				continue
			}
			if bondInfo.Type == linkTypeVRF {
				continue // A network instance has the name now (freeNames), and can hold the port.
			}
			if bondKnown && bondInfo.Index > 0 {
				if portInfo, ok := byName[port]; ok && portInfo.MasterIndex != bondInfo.Index {
					continue
				}
			}
			bondName := prevBond.Name
			prevSpec := prevBond.Spec
			if joining[port] {
				if !bondKnown {
					continue // Somebody deleted the bond, so it holds no port.
				}
				if err := lowerPort(b, journal, bondName, port); err != nil {
					var tb textbuf.Buffer
					errs, deferred = record(tb.Str("bond ").Str(bondName).Str(" set member ").Str(port).Str(" down").String(), err)
					return released, errs, deferred, true
				}
			}
			taken := false
			if err := applyBackendStep(b, journal, func() error {
				var applyErr error
				taken, applyErr = releasePort(b, port, b.BondDelMember)
				return applyErr
			}, func() error {
				if !taken {
					return nil
				}
				return cfg.portReturned(b, bondName, b.BondAddMember(bondName, port, prevSpec))
			}); err != nil {
				var tb textbuf.Buffer
				errs, deferred = record(tb.Str("bond ").Str(bondName).Str(" release member ").Str(port).String(), err)
				return released, errs, deferred, true
			}
			released = append(released, port)
		}
	}
	return released, nil, false, false
}

func releaseRemovedBridgeMembers(
	cfg, previous *ifaceConfig,
	targets, prevTargets interfaceTargets,
	byName map[string]InterfaceInfo,
	joining map[string]bool,
	b Backend,
	journal *sdk.Journal,
	record func(string, error) ([]error, bool),
) (errs []error, deferred, stopped bool) {
	if len(previous.Bridge) == 0 {
		return nil, false, false
	}
	staying := make(map[string]map[string]bool, len(cfg.Bridge))
	for i := range cfg.Bridge {
		e := &cfg.Bridge[i]
		if e.Disable {
			continue
		}
		set := make(map[string]bool, len(e.Members))
		for _, member := range e.Members {
			if dev, bound := targets.device(member); bound {
				set[dev] = true
			}
		}
		staying[e.Name] = set
	}
	for i := range previous.Bridge {
		prevBridge := &previous.Bridge[i]
		if prevBridge.Disable {
			continue
		}
		bridgeInfo, bridgeKnown := byName[prevBridge.Name]
		keep := staying[prevBridge.Name]
		for _, member := range prevBridge.Members {
			port, bound := prevTargets.device(member)
			if !bound {
				continue
			}
			if keep[port] {
				continue
			}
			if previous.sparesPort(port, prevBridge.Name) {
				continue
			}
			if bridgeInfo.Type == linkTypeVRF {
				continue // As above.
			}
			if bridgeKnown && bridgeInfo.Index > 0 {
				if portInfo, ok := byName[port]; ok && portInfo.MasterIndex != bridgeInfo.Index {
					continue
				}
			}
			bridgeName := prevBridge.Name
			if joining[port] {
				if !bridgeKnown {
					continue // The commit has deleted the bridge, and the port is in its instance.
				}
				if err := lowerPort(b, journal, bridgeName, port); err != nil {
					var tb textbuf.Buffer
					errs, deferred = record(tb.Str("bridge ").Str(bridgeName).Str(" set port ").Str(port).Str(" down").String(), err)
					return errs, deferred, true
				}
			}
			taken := false
			if err := applyBackendStep(b, journal, func() error {
				var applyErr error
				taken, applyErr = releasePort(b, port, b.BridgeDelPort)
				return applyErr
			}, func() error {
				if !taken {
					return nil
				}
				return cfg.portReturned(b, bridgeName, b.BridgeAddPort(bridgeName, port))
			}); err != nil {
				var tb textbuf.Buffer
				errs, deferred = record(tb.Str("bridge ").Str(bridgeName).Str(" release port ").Str(port).String(), err)
				return errs, deferred, true
			}
		}
	}
	return nil, false, false
}

// applyBondReload applies parameter changes to existing bonds between Step 1
// (member release) and Step 2a (member enslave), returning the set of member
// devices released by NOSLAVES reloads so enslaveBondMembers re-enslaves them.
func applyBondReload(
	cfg, previous *ifaceConfig,
	targets, prevTargets interfaceTargets,
	infos []InterfaceInfo,
	bondCreated map[string]bool,
	b Backend,
	journal *sdk.Journal,
	record func(string, error) ([]error, bool),
) (released map[string]bool, errs []error, deferred, stopped bool) {
	if len(cfg.Bond) == 0 {
		return nil, nil, false, false
	}
	prevBonds := indexBondEntries(previous)
	byName := indexInterfaceInfos(infos)
	released = make(map[string]bool)

	for i := range cfg.Bond {
		e := &cfg.Bond[i]
		if e.Disable {
			continue
		}
		if bondCreated[e.Name] {
			continue
		}
		primaryDevice := ""
		if e.Spec.Mode == BondModeActiveBackup && e.Spec.Primary != "" {
			if dev, bound := targets.device(e.Spec.Primary); bound {
				primaryDevice = dev
			}
		}
		prev, hadPrev := prevBonds[e.Name]
		var currentInfo *BondInfo
		var bondIndex int
		if info, ok := byName[e.Name]; ok {
			currentInfo = info.Bond
			bondIndex = info.Index
		}

		var action bondReloadAction
		if hadPrev {
			prevPrimary := ""
			if prev.Spec.Mode == BondModeActiveBackup && prev.Spec.Primary != "" {
				if dev, bound := prevTargets.device(prev.Spec.Primary); bound {
					prevPrimary = dev
				}
			}
			action = classifyBondSpecReload(prev.Spec, e.Spec, prevPrimary, primaryDevice, cfg.Backend)
			if action == bondReloadNone {
				action = classifyBondReload(currentInfo, e.Spec, primaryDevice, cfg.Backend)
			}
		} else {
			action = classifyBondReload(currentInfo, e.Spec, primaryDevice, cfg.Backend)
		}
		if action == bondReloadNone {
			continue
		}

		// Primary-only updates run after enslaveBondMembers so a newly added
		// primary member is already enslaved before IFLA_BOND_PRIMARY is sent.
		if hadPrev && action == bondReloadLive {
			if classifyBondSpecReload(prev.Spec, e.Spec, primaryDevice, primaryDevice, cfg.Backend) == bondReloadNone {
				continue
			}
		}

		updateSpec := e.Spec
		updateSpec.Primary = ""
		var undoSpec BondSpec
		if hadPrev {
			undoSpec = prev.Spec
			undoSpec.Primary = ""
		}

		switch action {
		case bondReloadLive:
			if err := applyBackendStep(b, journal, func() error {
				return b.UpdateBond(updateSpec)
			}, func() error {
				if !hadPrev {
					return nil
				}
				return b.UpdateBond(undoSpec)
			}); err != nil {
				errs, deferred = record("bond "+e.Name+" update", err)
				return released, errs, deferred, true
			}
		case bondReloadIfDown:
			if errs, deferred, stopped = runBondIfDownReload(e.Name, updateSpec, undoSpec, hadPrev, b, journal, record); stopped {
				return released, errs, deferred, true
			}
		case bondReloadNoSlaves:
			if errs, deferred, stopped = runBondNoSlavesReload(e.Name, bondIndex, infos, prev, hadPrev, updateSpec, undoSpec, released, b, journal, record); stopped {
				return released, errs, deferred, true
			}
		case bondReloadVPPReattach:
			if errs, deferred, stopped = runBondVPPReattachReload(e.Name, bondIndex, infos, prev, hadPrev, released, b, journal, record); stopped {
				return released, errs, deferred, true
			}
		case bondReloadVPPRecreate:
			if errs, deferred, stopped = runBondVPPRecreateReload(cfg, previous, e.Name, bondIndex, infos, prev, hadPrev, updateSpec, undoSpec, released, b, journal, record); stopped {
				return released, errs, deferred, true
			}
		case bondReloadNone:
		}
	}
	return released, nil, false, false
}

func runBondVPPReattachReload(
	bondName string,
	bondIndex int,
	infos []InterfaceInfo,
	prev bondEntry,
	hadPrev bool,
	released map[string]bool,
	b Backend,
	journal *sdk.Journal,
	record func(string, error) ([]error, bool),
) (errs []error, deferred, stopped bool) {
	if bondIndex <= 0 {
		return nil, false, false
	}
	for i := range infos {
		if infos[i].MasterIndex != bondIndex {
			continue
		}
		port := infos[i].Name
		prevSpec := prev.Spec
		if err := applyBackendStep(b, journal, func() error {
			return b.BondDelMember(port)
		}, func() error {
			if !hadPrev {
				return nil
			}
			return b.BondAddMember(bondName, port, prevSpec)
		}); err != nil {
			var tb textbuf.Buffer
			errs, deferred = record(tb.Str("bond ").Str(bondName).Str(" detach member ").Str(port).String(), err)
			return errs, deferred, true
		}
		released[port] = true
	}
	return nil, false, false
}

func runBondVPPRecreateReload(
	cfg *ifaceConfig,
	previous *ifaceConfig,
	bondName string,
	bondIndex int,
	infos []InterfaceInfo,
	prev bondEntry,
	hadPrev bool,
	updateSpec, undoSpec BondSpec,
	released map[string]bool,
	b Backend,
	journal *sdk.Journal,
	record func(string, error) ([]error, bool),
) (errs []error, deferred, stopped bool) {
	if errs, deferred, stopped = runBondVPPReattachReload(bondName, bondIndex, infos, prev, hadPrev, released, b, journal, record); stopped {
		return errs, deferred, true
	}
	undoCfg := previous
	if undoCfg == nil {
		undoCfg = cfg
	}
	if err := applyBackendStep(b, journal, func() error {
		return b.DeleteInterface(bondName)
	}, func() error {
		if !hadPrev {
			return nil
		}
		if err := b.CreateBond(undoSpec); err != nil {
			return err
		}
		return remakeOwnedHostSide(undoCfg, b, bondName)
	}); err != nil {
		errs, deferred = record("bond "+bondName+" delete for recreate", err)
		return errs, deferred, true
	}
	if err := applyBackendStep(b, journal, func() error {
		if err := b.CreateBond(updateSpec); err != nil {
			return err
		}
		return remakeOwnedHostSide(cfg, b, bondName)
	}, func() error {
		return b.DeleteInterface(bondName)
	}); err != nil {
		errs, deferred = record("bond "+bondName+" recreate", err)
		return errs, deferred, true
	}
	return nil, false, false
}

// bondDrainWait pauses after detaching VPP 802.3ad members on clean daemon
// stop so VPP's LACP TX loop flushes the final LACPDU before exiting.
var bondDrainWait = 200 * time.Millisecond

// drainActiveBonds gracefully withdraws 802.3ad LACP members on managed VPP
// stops so remote slow-rate peers do not blackhole traffic for up to 90s.
// Kernel bonds and externally supervised VPP instances (vpp.external == true)
// stay untouched for hitless daemon restarts.
func drainActiveBonds(ctx context.Context, cfg *ifaceConfig, b Backend) error {
	if cfg == nil {
		return nil
	}
	if cfg.Backend != vppBackendName {
		return nil
	}
	if b == nil {
		return nil
	}
	if db, ok := b.(bondDrainBackend); ok && !db.ShouldDrainBonds() {
		return nil
	}
	log := loggerPtr.Load()
	var errs []error
	detached := 0
	for i := range cfg.Bond {
		e := &cfg.Bond[i]
		if e.Disable {
			continue
		}
		if normalizeBondSpec(e.Spec).Mode != BondMode8023AD {
			continue
		}
		for _, member := range e.Members {
			if err := b.BondDelMember(member); err != nil {
				log.Warn("iface: failed to detach 802.3ad bond member during drain", "bond", e.Name, "member", member, "err", err, "code", codeDoctorIfaceBondDegraded)
				errs = append(errs, fmt.Errorf("drain bond %q member %q: %w", e.Name, member, err))
				continue
			}
			detached++
		}
	}
	if detached > 0 && bondDrainWait > 0 {
		timer := time.NewTimer(bondDrainWait)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
		}
	}
	return errors.Join(errs...)
}

func runBondIfDownReload(
	bondName string,
	updateSpec, undoSpec BondSpec,
	hadPrev bool,
	b Backend,
	journal *sdk.Journal,
	record func(string, error) ([]error, bool),
) (errs []error, deferred, stopped bool) {
	wasUp := adminUpHeld(b, bondName)
	if wasUp {
		if err := applyBackendStep(b, journal, func() error {
			return b.SetAdminDown(bondName)
		}, func() error {
			return b.SetAdminUp(bondName)
		}); err != nil {
			errs, deferred = record("bond "+bondName+" admin down for reload", err)
			return errs, deferred, true
		}
	}
	if err := applyBackendStep(b, journal, func() error {
		return b.UpdateBond(updateSpec)
	}, func() error {
		if !hadPrev {
			return nil
		}
		return b.UpdateBond(undoSpec)
	}); err != nil {
		errs, deferred = record("bond "+bondName+" update", err)
		return errs, deferred, true
	}
	if wasUp {
		if err := applyBackendStep(b, journal, func() error {
			return b.SetAdminUp(bondName)
		}, func() error {
			return b.SetAdminDown(bondName)
		}); err != nil {
			errs, deferred = record("bond "+bondName+" admin up after reload", err)
			return errs, deferred, true
		}
	}
	return nil, false, false
}

func runBondNoSlavesReload(
	bondName string,
	bondIndex int,
	infos []InterfaceInfo,
	prev bondEntry,
	hadPrev bool,
	updateSpec, undoSpec BondSpec,
	released map[string]bool,
	b Backend,
	journal *sdk.Journal,
	record func(string, error) ([]error, bool),
) (errs []error, deferred, stopped bool) {
	if bondIndex > 0 {
		for i := range infos {
			if infos[i].MasterIndex != bondIndex {
				continue
			}
			port := infos[i].Name
			prevSpec := prev.Spec
			taken := false
			if err := applyBackendStep(b, journal, func() error {
				var applyErr error
				taken, applyErr = releasePort(b, port, b.BondDelMember)
				return applyErr
			}, func() error {
				if !hadPrev {
					return nil
				}
				if !taken {
					return nil
				}
				return b.BondAddMember(bondName, port, prevSpec)
			}); err != nil {
				var tb textbuf.Buffer
				errs, deferred = record(tb.Str("bond ").Str(bondName).Str(" release member ").Str(port).String(), err)
				return errs, deferred, true
			}
			released[port] = true
		}
	}
	wasUp := adminUpHeld(b, bondName)
	if wasUp {
		if err := applyBackendStep(b, journal, func() error {
			return b.SetAdminDown(bondName)
		}, func() error {
			return b.SetAdminUp(bondName)
		}); err != nil {
			errs, deferred = record("bond "+bondName+" admin down for reload", err)
			return errs, deferred, true
		}
	}
	if err := applyBackendStep(b, journal, func() error {
		return b.UpdateBond(updateSpec)
	}, func() error {
		if !hadPrev {
			return nil
		}
		return b.UpdateBond(undoSpec)
	}); err != nil {
		errs, deferred = record("bond "+bondName+" update", err)
		return errs, deferred, true
	}
	return nil, false, false
}

// enslaveBondMembers implements Step 2a of Phase 2a: enslave every enabled
// bond's resolved members, skipping ports already enslaved to avoid flap, and
// then apply active-backup primary once members are present. The undo sets a
// port of waiting down before it is free, as it was (portMoves).
func enslaveBondMembers(
	cfg *ifaceConfig,
	targets interfaceTargets,
	releasedByReload, waiting map[string]bool,
	infos []InterfaceInfo,
	macTracker *macSnapshotTracker,
	b Backend,
	journal *sdk.Journal,
	record func(string, error) ([]error, bool),
) (errs []error, deferred, stopped bool) {
	log := loggerPtr.Load()
	byName := indexInterfaceInfos(infos)
	for i := range cfg.Bond {
		e := &cfg.Bond[i]
		if e.Disable {
			continue
		}
		bondName := e.Name
		spec := e.Spec
		for _, member := range e.Members {
			port, bound := targets.device(member)
			if !bound {
				log.Warn("iface config: no present device answers this bond member's hardware selector, enslaving deferred",
					"bond", bondName, "member", member, "code", codeDoctorIfaceSelectorUnmatched)
				continue
			}
			if !releasedByReload[port] && portInBond(b, bondName, port) {
				continue
			}
			if macTracker != nil && !releasedByReload[port] {
				if portInfo, ok := byName[port]; ok && portInfo.MasterIndex == 0 && portInfo.PermanentMAC == "" {
					oldMAC, macErr := b.GetMACAddress(port)
					if macErr != nil {
						logUnreadState(port, macErr)
					} else if oldMAC != "" {
						if err := recordOriginalMACBeforeOverride(macTracker, port, "", oldMAC); err != nil {
							errs, deferred = record(port+" record original mac", err)
							return errs, deferred, true
						}
					}
				}
			}
			if err := applyBackendStep(b, journal, func() error {
				return b.BondAddMember(bondName, port, spec)
			}, func() error {
				if waiting[port] {
					if err := setAdmin(b, port, AdminStateDown, b.SetAdminDown); err != nil {
						return err
					}
				}
				_, err := releasePort(b, port, b.BondDelMember)
				return err
			}); err != nil {
				var tb textbuf.Buffer
				errs, deferred = record(tb.Str("bond ").Str(bondName).Str(" add member ").Str(port).String(), err)
				return errs, deferred, true
			}
		}
		if e.Spec.Mode == BondModeActiveBackup && e.Spec.Primary != "" {
			primaryDevice, bound := targets.device(e.Spec.Primary)
			if !bound {
				log.Warn("iface config: no present device answers this bond primary member's hardware selector, primary update deferred",
					"bond", bondName, "primary", e.Spec.Primary, "code", codeDoctorIfaceSelectorUnmatched)
				continue
			}
			heldPrimary := ""
			if held := linkFacts(b, bondName); held != nil && held.Bond != nil {
				heldPrimary = held.Bond.Primary
			}
			if heldPrimary == primaryDevice {
				continue
			}
			primarySpec := e.Spec
			primarySpec.Primary = primaryDevice
			undoSpec := e.Spec
			undoSpec.Primary = heldPrimary
			if err := applyBackendStep(b, journal, func() error {
				return b.UpdateBond(primarySpec)
			}, func() error {
				if heldPrimary == "" {
					return nil
				}
				return b.UpdateBond(undoSpec)
			}); err != nil {
				errs, deferred = record("bond "+bondName+" set primary "+primaryDevice, err)
				return errs, deferred, true
			}
		}
	}
	return nil, false, false
}

// portInBond reports whether port is already a member of bondName. An unread
// link state answers false so the caller does not mistake an unreadable
// membership for a present one.
func portInBond(b Backend, bondName, port string) bool {
	return portInBridge(b, bondName, port)
}
