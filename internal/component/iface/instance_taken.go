// Design: docs/architecture/iface/management.md -- a member that somebody takes out of its instance
// Related: instance_owed.go -- memberKeeper, whose tick calls this, and the devices that are new
// Related: pppoe_instance.go -- recheckPPPoEClients, which ends a session outside its instance

package iface

import (
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// lowerTaken sets down each member of cfg that the keeper knew in its instance and that is up
// outside it. It MUST run with operations held. A member that waits for its place after an undo
// is left to place, which sets it down itself. infos can be older than the lock, so the
// device is read again.
func (k *memberKeeper) lowerTaken(cfg *ifaceConfig, b Backend, infos []InterfaceInfo) {
	if !cfg.hasInstances() {
		return
	}
	links := newLinkTable(infos)
	for _, member := range cfg.instanceMembers(cfg.bindDevices(infos)) {
		link, present := links.byName[member.Device]
		if !present {
			continue
		}
		if link.AdminState != AdminStateUp {
			continue
		}
		if links.isIn(link, member.Instance) {
			continue
		}
		if _, inVRF := links.vrfOf(link); !inVRF && link.MasterIndex != 0 {
			continue // A port of a bridge or a bond has its one master.
		}
		session := cfg.isPPPoEClient(member.Name) // Its device joins before it is up.
		if !session && (k.undone || k.seen[member.Name].index != link.Index) {
			continue
		}
		now, err := b.GetLink(member.Device)
		if err != nil {
			continue // The device is gone, or the list of the next second asks again.
		}
		if now.Index != link.Index {
			continue
		}
		if now.MasterIndex != link.MasterIndex {
			continue
		}
		if err := setAdmin(b, member.Device, AdminStateDown, b.SetAdminDown); err != nil {
			reportTaken(&member, " and Ze could not set it down: "+err.Error())
			continue
		}
		reportTaken(&member, " so Ze set it down")
		if !session {
			if k.taken == nil {
				k.taken = map[string]bool{}
			}
			k.taken[member.Name] = true
			continue
		}
		if set := globalPPPoEClients.Load(); set != nil {
			recheckPPPoEClients(set.active, set.mu)
		}
	}
}

// reportTaken reports a member outside its instance once in each arrivalReportWindow.
func reportTaken(member *instanceMember, outcome string) {
	var problem, fix textbuf.Buffer
	problem.Str("Interface ").Quoted(member.Name).Str(" was taken out of network instance ").Quoted(member.Instance).
		Str(". Its packets would take the routes of another instance,").Str(outcome)
	fix.Str("ip link set dev ").Str(member.Device).Str(" master ").Str(member.Instance)
	message := report.FitMessage(problem.String())
	if report.RaiseErrorFixOnce(reportSourceIface, codeDoctorInstanceMember, member.Name, message, fix.String(), arrivalReportWindow) {
		loggerPtr.Load().Warn("interface: a member is outside its network instance",
			"iface", member.Name, "problem", message, "code", codeDoctorInstanceMember, "fix", fix.String())
	}
}
