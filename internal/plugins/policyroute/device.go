// Design: docs/architecture/policyroute/policy-routing.md -- the kernel device of an interface that a policy names
// Related: model.go -- InterfaceSpec, which holds the device
// Related: translate.go -- ruleTerms, which matches it
// Related: installer.go -- apply, which binds, and the callers of rebind
// Related: placement.go -- takenMembers, the refusal of a policy that takes the device of a member
// Related: repair.go -- the worker that looks again

package policyroute

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// bindDevices answers policies with the kernel device of each interface they name. resolve is
// iface.ResolveDevice in production. installed is the running configuration: an interface keeps
// the device it has there when resolve cannot say now which one it is. Neither list is changed.
func bindDevices(policies, installed []PolicyRoute, resolve func(name string) (string, error)) []PolicyRoute {
	bound := slices.Clone(policies)
	for i := range bound {
		bound[i].Interfaces = slices.Clone(bound[i].Interfaces)
		for j, spec := range bound[i].Interfaces {
			bound[i].Interfaces[j] = bindDevice(spec, installed, resolve)
		}
	}
	return bound
}

func bindDevice(spec InterfaceSpec, installed []PolicyRoute, resolve func(name string) (string, error)) InterfaceSpec {
	if spec.Wildcard {
		return spec
	}
	device, err := resolve(spec.Name)
	if err == nil {
		spec.Device, spec.Absent = "", false
		if device != spec.Name {
			spec.Device = device
		}
		return spec
	}
	spec.Device, spec.Absent = "", true
	if errors.Is(err, iface.ErrInterfaceNotFound) {
		return spec
	}
	for i := range installed {
		for _, known := range installed[i].Interfaces {
			if known.Name == spec.Name && !known.Wildcard {
				spec.Device, spec.Absent = known.Device, known.Absent
				return spec
			}
		}
	}
	return spec
}

// absentNames lists the interfaces of policies that no device has, each once.
func absentNames(policies []PolicyRoute) []string {
	var names []string
	for i := range policies {
		for _, spec := range policies[i].Interfaces {
			if spec.Absent && !slices.Contains(names, spec.Name) {
				names = append(names, spec.Name)
			}
		}
	}
	return names
}

func noteAbsent(policies []PolicyRoute) {
	if names := absentNames(policies); len(names) > 0 {
		logger().Info("policy routes: no device has an interface that a policy names, so the policy matches no packet of it until one has",
			"interfaces", textbuf.Join(names, ", "))
	}
}

// takesDevice reports whether a rule on this interface matches the packets of device.
func (s InterfaceSpec) takesDevice(device string) bool {
	if s.Wildcard {
		return strings.HasPrefix(device, s.Name)
	}
	return s.device() == device
}

// leavesOut reports whether spec, an interface of p, takes no packet of device, because a
// member of a network instance has it.
func (p *PolicyRoute) leavesOut(spec InterfaceSpec, device string) bool {
	return spec.Instance == "" && slices.Contains(p.Excluded, device)
}

// excludedFrom lists the devices of members that a rule of p on spec would match.
func (p *PolicyRoute) excludedFrom(spec InterfaceSpec) []string {
	var devices []string
	for _, device := range p.Excluded {
		if spec.takesDevice(device) && p.leavesOut(spec, device) {
			devices = append(devices, device)
		}
	}
	return devices
}

// excludedDevices lists what every policy of policies leaves out.
func excludedDevices(policies []PolicyRoute) []string {
	var devices []string
	for i := range policies {
		devices = append(devices, policies[i].Excluded...)
	}
	return devices
}

// steersDefault reports whether p sends packets of an interface of the default instance to a
// table or a next hop. Only such a policy can take the device of a member.
func (p *PolicyRoute) steersDefault() bool {
	return policySteers(p) && slices.ContainsFunc(p.Interfaces, func(spec InterfaceSpec) bool { return spec.Instance == "" })
}

// excludeMembers notes on each of policies the devices of members that it would take. devices
// is what memberDevicesNow answers. The verify refuses such a policy when the configuration
// says which device the member has. With `mac match` only the kernel knows it.
func excludeMembers(policies []PolicyRoute, devices map[string]string) {
	members := slices.Sorted(maps.Keys(devices))
	for i := range policies {
		policy := &policies[i]
		policy.Excluded = nil
		if !policy.steersDefault() {
			continue
		}
		for _, member := range members {
			device := devices[member]
			takes := func(spec InterfaceSpec) bool { return spec.Instance == "" && spec.takesDevice(device) }
			if slices.ContainsFunc(policy.Interfaces, takes) {
				policy.Excluded = append(policy.Excluded, device)
			}
		}
	}
}

// deviceNamed answers the kernel name of an interface, as iface.ResolveDevice does.
func (s *policyState) deviceNamed(name string) (string, error) {
	if s.resolve != nil {
		return s.resolve(name)
	}
	return iface.ResolveDevice(name)
}

// memberDevicesNow answers the device of each of members that has one of another name. A
// member keeps the device it had when nobody can say now which one it is. It asks nothing when
// no policy could take one. The caller MUST hold mu.
func (s *policyState) memberDevicesNow(policies []PolicyRoute, members map[string]string) map[string]string {
	if !slices.ContainsFunc(policies, func(p PolicyRoute) bool { return p.steersDefault() }) {
		return nil
	}
	devices := make(map[string]string)
	for name := range members {
		device, err := s.deviceNamed(name)
		if errors.Is(err, iface.ErrInterfaceNotFound) {
			continue
		}
		if err != nil {
			device = "" // Unknown, unless the running configuration has it.
			if s.current != nil {
				device = s.current.devices[name]
			}
		}
		if device != "" && device != name {
			devices[name] = device
		}
	}
	return devices
}

// bind is bindDevices over the running configuration. members holds the network instance of
// each member. The second answer is the devices of the members, which policies leave out. The
// caller MUST hold mu.
func (s *policyState) bind(policies []PolicyRoute, members map[string]string) ([]PolicyRoute, map[string]string) {
	var installed []PolicyRoute
	if s.current != nil {
		installed = s.current.policies
	}
	bound := bindDevices(policies, installed, s.deviceNamed)
	devices := s.memberDevicesNow(bound, members)
	excludeMembers(bound, devices)
	return bound, devices
}

// takenNow answers what each installed policy leaves out, by its name. The caller MUST hold mu.
func (s *policyState) takenNow() map[string][]string {
	taken := make(map[string][]string)
	if s.current == nil {
		return taken
	}
	for i := range s.current.policies {
		if policy := &s.current.policies[i]; len(policy.Excluded) > 0 {
			taken[policy.Name] = policy.Excluded
		}
	}
	return taken
}

// noteTaken logs each policy of p that leaves out the device of a member.
func noteTaken(p *policyInstall) {
	for _, taken := range p.takenMembers(nil) {
		logger().Warn("policy routes: a policy leaves out the packets of an interface, because the interface is in a network instance",
			"code", codePolicyRouteMember, "error", taken)
	}
}

// refusedRebindWait is how long an unchanged rebind waits after it was refused twice. Each try
// writes ze_pr and then puts the old one back.
const refusedRebindWait = time.Minute

// refusedRebind is the last rebind that failed. The zero value is none.
type refusedRebind struct {
	policies []PolicyRoute
	times    int
	last     time.Time
}

// waits reports whether a rebind to policies is not due yet. The second try comes at the next
// look, for a failure that is over at once.
func (r *refusedRebind) waits(policies []PolicyRoute) bool {
	if r.times < 2 {
		return false
	}
	if time.Since(r.last) >= refusedRebindWait {
		return false
	}
	return reflect.DeepEqual(r.policies, policies)
}

func (r *refusedRebind) note(policies []PolicyRoute) {
	if !reflect.DeepEqual(r.policies, policies) {
		r.times = 0
	}
	r.policies, r.last = policies, time.Now()
	r.times++
}

// rebind makes the installed policies match the devices that their interfaces have now. It
// writes nothing when each has the device it had. The worker calls it at each tick and event,
// and endReload once, because this plugin can apply a commit before the interface component
// knows its new selectors.
//
// It waits while a reload is open, an undo is owed or ze_pr is not settled: those decide first
// which configuration stays. A failure leaves the old ze_pr, and the next look tries again, or
// one a minute later when it was refused twice (refusedRebind).
//
// A member can come back with its new device, so the lost next-hop routes are written too.
// The caller MUST hold mu.
func (s *policyState) rebind() {
	if s.reloading {
		return
	}
	if s.owed != nil {
		return
	}
	if s.unsettled != nil {
		return
	}
	if s.current == nil {
		s.deviceFailure, s.refused = nil, refusedRebind{}
		return
	}
	policies, devices := s.bind(s.current.policies, s.current.members)
	if reflect.DeepEqual(policies, s.current.policies) {
		s.deviceFailure, s.refused = nil, refusedRebind{}
		if !maps.Equal(devices, s.current.devices) {
			next := *s.current
			next.devices = devices
			s.current = &next
		}
		return
	}
	if s.refused.waits(policies) {
		return
	}
	failure := s.moveToDevices(policies, devices)
	if failure != nil && s.deviceFailure == nil { // Said once: each later look meets the same failure.
		logger().Warn("policy routes: an interface has another device now, and the nftables table still matches the old one; Ze tries again within a minute",
			"code", codePolicyRouteLeft, "error", failure)
	}
	s.deviceFailure = failure
	if failure != nil {
		s.refused.note(policies)
		return
	}
	s.refused = refusedRebind{}
	if !s.queued() { // move said that the table waits, and finish says when it is in place.
		logger().Info("policy routes match the devices that their interfaces have now", "count", len(policies))
	}
	noteAbsent(policies)
	noteTaken(s.current)
	s.writeLostRoutes()
}

// moveToDevices installs policies, which are the installed ones over other devices. devices
// holds those of the members. Marks,
// routing rules and next-hop routes do not depend on a device, so ze_pr alone changes. An
// interface whose new device is not in its network instance is held. The caller MUST hold mu,
// and current MUST be set.
func (s *policyState) moveToDevices(policies []PolicyRoute, devices map[string]string) error {
	next := *s.current
	next.policies, next.devices = policies, devices
	result, err := newAllocatorOver(next.result.numbers, usedNumbers{}).translate(policies)
	if err != nil {
		return fmt.Errorf("translate: %w", err)
	}
	next.result = result
	next.holds = s.toHold(policyConfig{policies: policies, instances: next.instances})
	kernel, err := s.openKernel()
	if err != nil {
		return err
	}
	defer kernel.close()
	// The rules and routes of result are those of the running configuration. So move finds none
	// to write, and a next hop that is out of reach now fails nothing.
	return s.move(&installWriter{policyKernel: kernel, configured: next.configured}, result, &next)
}
