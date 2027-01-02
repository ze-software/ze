// Design: docs/plugin-development/metrics.md -- the members of a bond in the metrics
// Overview: metric_objects.go -- the interfaces of a configuration, and when an object comes and goes
// Related: metric_traffic.go -- interfaceListing, which finds the device of a bond
// Related: doctor_bond.go -- bondMemberIsActive, which the doctor uses too

package iface

import "github.com/ze-software/ze/internal/core/metrics"

// The states of the subject bond.
const (
	bondNotConfigured metrics.State = iota
	bondDisabled
	bondPresent
	bondMissing
	bondUnreadable
)

const (
	numberMembers    = "members"
	memberConfigured = "configured"
	memberActive     = "active"
)

// bondSubject is the bond of each interface. An interface of another kind is not configured
// as one, and has no members.
var bondSubject = metrics.MustDeclareSubject(metrics.SubjectDeclaration{
	Target: metricTargetInterface,
	About:  TypeBond,
	Labels: []string{metricTargetInterface},
	States: []string{
		bondNotConfigured: metricStateNotConfigured,
		bondDisabled:      metricStateDisabled,
		bondPresent:       metricStatePresent,
		bondMissing:       metricStateMissing,
		bondUnreadable:    metricStateUnreadable,
	},
	Numbers: []metrics.NumberDeclaration{{
		Type: numberMembers, Kind: metrics.NumberGauge,
		Details: []metrics.DetailDeclaration{{Label: "member", Options: []string{memberConfigured, memberActive}}},
	}},
	Owner:    componentNameInterface,
	FreshFor: listingFreshFor,
})

// bondObjects answers the objects of the subject bond in a configuration.
func bondObjects(interfaces []configuredInterface) []metrics.ObjectUse {
	objects := make([]metrics.ObjectUse, 0, len(interfaces))
	for i := range interfaces {
		use := metrics.UseOff
		if interfaces[i].isBond {
			use = useOf(interfaces[i].disabled)
		}
		objects = append(objects, metrics.ObjectUse{Name: metrics.ObjectName{interfaces[i].name}, Use: use})
	}
	return objects
}

// writeConfiguredMembers says how many members the configuration gives each bond. It MUST
// run after the bonds got their objects.
func writeConfiguredMembers(interfaces []configuredInterface) {
	for i := range interfaces {
		if interfaces[i].isBond {
			writeBondMembers(metrics.ObjectName{interfaces[i].name}, memberConfigured, interfaces[i].bondMembers)
		}
	}
}

func writeBondMembers(object metrics.ObjectName, member string, count int) {
	members, found := bondSubject.GaugeOf(object, numberMembers, member)
	if found {
		members.Set(float64(count))
	}
}

// writeBond says what a listing knows of a bond of the configuration. info is its device, or
// nil when the listing does not have it. The state comes last, so that it never vouches for
// an older number.
func writeBond(object metrics.ObjectName, info *InterfaceInfo) {
	if info == nil {
		bondSubject.SetState(object, bondMissing)
		return
	}
	if info.Bond == nil {
		bondSubject.SetState(object, bondUnreadable) // The backend did not read the bond.
		return
	}
	if info.Bond.MembersUnread {
		bondSubject.SetState(object, bondUnreadable)
		return
	}
	active := 0
	for i := range info.Bond.Members {
		if bondMemberIsActive(info.Bond.Mode, info.Bond.Members[i]) {
			active++
		}
	}
	writeBondMembers(object, memberActive, active)
	bondSubject.SetState(object, bondPresent)
}
