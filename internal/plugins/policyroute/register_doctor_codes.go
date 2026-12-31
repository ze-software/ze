// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/policyroute.
// Related: left.go -- the objects checkLeftPolicy lists
// Related: installer.go -- the installed configuration checkNextHopRoutes compares with the kernel

package policyroute

import (
	"errors"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// longestReload is how long a commit takes at most, in practice. The apply has 30 seconds
// (runReloadContext in cmd/ze/hub). The undo of its operations has three times the sum of the
// apply budgets of all participants (computeRollbackDeadline in the transaction package):
// 6 minutes for a sum of 2 minutes. The restore of the configuration and the completion have
// 90 seconds each (reloadCompletionBudget in the plugin server). A commit that takes longer is
// reported too early, and loses nothing.
const longestReload = 10 * time.Minute

// codePolicyRouteNetlink names a route netlink handle this process cannot
// open. internal/core/diagnostic/codes.go declares it, so `ze show diagnostic
// doctor-policyroute-netlink` answers.
const codePolicyRouteNetlink = "doctor-policyroute-netlink"

const (
	// codePolicyRouteNextHop names a next hop of a policy whose route the kernel
	// does not hold.
	codePolicyRouteNextHop = "doctor-policy-route-next-hop"
	// codePolicyRouteLeft names policy routing in the kernel that no installed policy
	// of this process uses.
	codePolicyRouteLeft = "doctor-policy-route-left"
	// codePolicyRouteGuard names a network instance whose addresses a guard can miss.
	codePolicyRouteGuard = "doctor-policy-route-guard-addresses"
	// codePolicyRouteHeld names an interface whose packets a policy drops, because the
	// interface is not in the network instance of the configuration.
	codePolicyRouteHeld = "doctor-policy-route-held"
	// codePolicyRouteMember names a policy of the default instance that fits the device of a
	// member of a network instance.
	codePolicyRouteMember = "doctor-policy-route-member"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codePolicyRouteNetlink,
		Title:       "Policy route netlink socket unavailable",
		Description: "Policy routing is configured but a route netlink handle could not be opened.",
		Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-policyroute-netlink"},
	},
	{
		Code:  codePolicyRouteNextHop,
		Title: "Policy next hop has no route",
		Description: "A policy sends packets to a next hop that the kernel has no route for, because the interface that " +
			"reaches it is down, missing or without its address. The packets take the ordinary routes. Ze writes the " +
			"route when the interface is up again with its address, with no commit.",
		Examples: []string{policyRouteShowDoctor, "ze show diagnostic " + codePolicyRouteNextHop},
	},
	{
		Code:  codePolicyRouteLeft,
		Title: "Policy routing that no policy uses is left in the kernel",
		Description: "The kernel holds policy routing that no installed policy uses: the nftables table " +
			"ze_pr, a routing rule or a next-hop route. A crash leaves them. Ze removes them at " +
			"its start and at a change of the policies, and reports here what it could not remove. It is also reported " +
			"when an interface of a policy has another device and the firewall refuses the table that matches it.",
		Examples: []string{policyRouteShowDoctor, "ze show diagnostic " + codePolicyRouteLeft},
	},
	{
		Code:  codePolicyRouteGuard,
		Title: "Policy routing can miss an address of a network instance",
		Description: "A policy on an interface of a network instance leaves out the packets for the router itself. Ze could " +
			"not read the addresses of that instance, or could not write them to the nftables table ze_pr, so the policy can " +
			"send packets for a missing address away from the router. Ze tries again every 5 seconds, at each address change and " +
			"at each commit. If the finding stays, its message has the reason, and ze show firewall ruleset lists the addresses " +
			"in the sets member4_<instance> and member6_<instance> of ze_pr.",
		Examples: []string{policyRouteShowDoctor, "ze show diagnostic " + codePolicyRouteGuard},
	},
	{
		Code:  codePolicyRouteHeld,
		Title: "Packets of a policy are dropped, because its interface is in the wrong network instance",
		Description: "When Ze installed a policy, the kernel had its interface in another network instance, or with another " +
			"route table, than the configuration says. The routes of the policy would be the wrong ones, so Ze drops the packets " +
			"of that interface that the policy steers. An interface that only leads to a next hop drops nothing: the route over " +
			"it waits. The same follows when Ze cannot read where the interface is, or when the firewall refuses the change that " +
			"ends the drop. Ze looks again every 5 seconds and when the interface comes up, and ends it with no commit. After a " +
			"commit that did not end, Ze looks again once the commit is older than 10 minutes. An interface that you move by hand after " +
			"the install gets no drop, and has no finding here.",
		Examples: []string{policyRouteShowDoctor, "ze show diagnostic " + codePolicyRouteHeld},
	},
	{
		Code:  codePolicyRouteMember,
		Title: "A policy names the device of an interface of a network instance",
		Description: "A policy route names a pattern or a device, and that is also the device of an interface of a network " +
			"instance. The policy would send the packets of that interface by the routes of the default instance, so Ze leaves " +
			"them out of the policy. A policy that names the interface itself works. Ze refuses a commit that makes such a " +
			"policy. This finding is for a card that came later, or that Ze found at its start.",
		Examples: []string{policyRouteShowDoctor, "ze show diagnostic " + codePolicyRouteMember},
	},
}

// runtimeDoctorChecks read the kernel in the daemon, whether or not the plugin runs.
var runtimeDoctorChecks = []diagnostic.DoctorCheck{
	{
		Name:         "policyroute-next-hop",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        2081,
		Component:    pluginName,
		Dependencies: []string{depNetlink},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codePolicyRouteNextHop},
		Check: func(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
			return policyRouting.checkNextHopRoutes()
		},
	},
	{
		Name:         "policyroute-left",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        2082,
		Component:    pluginName,
		Dependencies: []string{depNetlink},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codePolicyRouteLeft},
		Check: func(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
			return policyRouting.checkLeftPolicy()
		},
	},
	{
		Name:         "policyroute-guard-addresses",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        2083,
		Component:    pluginName,
		Dependencies: []string{depNetlink},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codePolicyRouteGuard},
		Check: func(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
			return policyRouting.checkGuards()
		},
	},
	{
		Name:         "policyroute-held",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        2084,
		Component:    pluginName,
		Dependencies: []string{depNetlink},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codePolicyRouteHeld},
		Check: func(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
			return policyRouting.checkHeld()
		},
	},
	{
		Name:         "policyroute-member",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        2085,
		Component:    pluginName,
		Dependencies: []string{depNetlink},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codePolicyRouteMember},
		Check: func(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
			return policyRouting.checkMembers()
		},
	},
}

const policyRouteShowDoctor = "ze show doctor"

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: policyroute: doctor code registration refused: " + err.Error())
		}
	}
	for _, check := range runtimeDoctorChecks {
		if err := diagnostic.RegisterDoctorCheck(check); err != nil {
			panic("BUG: policyroute: doctor check registration refused: " + err.Error())
		}
	}
}

// checkNextHopRoutes reports each installed next hop whose route the kernel does not
// hold. It reads the kernel at each request, so a finding is gone once its route is there.
func (s *policyState) checkNextHopRoutes() []diagnostic.Diagnostic {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil {
		return nil
	}
	if len(s.current.result.AutoRoutes) == 0 {
		return nil
	}
	kernel, err := s.openKernel()
	if err != nil {
		return []diagnostic.Diagnostic{unreadable(codePolicyRouteNextHop, "the routes of the policy next hops", err)}
	}
	defer kernel.close()
	held, _, err := kernel.held()
	if err != nil {
		return []diagnostic.Diagnostic{unreadable(codePolicyRouteNextHop, "the routes of the policy next hops", err)}
	}
	nameMembers(held.AutoRoutes, s.current.result.AutoRoutes)
	var found []diagnostic.Diagnostic
	for _, route := range missing(s.current.result.AutoRoutes, held.AutoRoutes) {
		var b textbuf.Buffer
		b.Str("policy next-hop ").Str(route.NextHop.String()).Str(" has no route in table ").Uint32(route.Table).
			Str(", so the packets of its rules take the ordinary routes")
		// No address counts as up here: this names the interface, and does not judge it.
		if name, configured := awaitedInterface(route, s.current.configured, nil); configured {
			b.Str("; Ze writes the route when interface ").Str(name).Str(" is up with its address")
		}
		found = append(found, diagnostic.Diagnostic{
			Code:     codePolicyRouteNextHop,
			Severity: diagnostic.SeverityWarning,
			Message:  b.String(),
			Fix:      "ze show interface",
		})
	}
	return found
}

// checkGuards reports the last failure to give the guards the addresses of their network
// instances. The worker tries again at each tick and a success clears it, so the fix is
// where to look when it stays.
func (s *policyState) checkGuards() []diagnostic.Diagnostic {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.guardFailure == nil {
		return nil
	}
	var b textbuf.Buffer
	return []diagnostic.Diagnostic{{
		Code:     codePolicyRouteGuard,
		Severity: diagnostic.SeverityWarning,
		Message: b.Str("a policy on a network instance can send packets for an address of the router away from it, because Ze could not update the addresses: ").
			Err(s.guardFailure).
			Str(". Ze tries again every 5 seconds. If this stays, compare the sets member4_<instance> and member6_<instance> of ze_pr with the addresses of the instance").
			String(),
		Fix: "ze show firewall ruleset",
	}}
}

// checkHeld reports each interface that is held after a reload, with what puts it in its
// place. During a reload a hold is no problem, until the reload is older than one can be:
// the engine then stopped before it sent release or the completion. No worker ends that
// hold before that, because the interface can still move. The next tick then looks again (settle).
func (s *policyState) checkHeld() []diagnostic.Diagnostic {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := s.checkNotHeld()
	if s.reloading && time.Since(s.reloadingSince) < longestReload {
		return found
	}
	if s.current == nil {
		return found
	}
	if len(s.current.holds) == 0 {
		return found
	}
	out, err := s.outNow(s.current.policies, s.current.instances)
	if err == nil {
		err = s.holdFailure
	}
	if err == nil && s.uncertain() {
		err = s.unsettled
	}
	if s.owed != nil {
		out = nil // current is not the running configuration, so its places are not the wanted ones.
	}
	for _, h := range s.current.holds {
		at := slices.IndexFunc(out, func(other heldInterface) bool {
			return other.Name == h.Name && (h.Device == "" || other.Device == h.Device)
		})
		if at >= 0 {
			h = out[at] // Where it is now.
		} else if err == nil && !s.reloading {
			continue // It is in its place, and the worker ends the hold at its next look.
		}
		steering, reaching := policiesOver(s.current.policies, h)
		var b textbuf.Buffer
		if len(steering) > 0 {
			b.Str("Ze drops the packets of ").Str(h.subject()).Str(" that policy route ").Str(textbuf.Join(steering, ", ")).Str(" steers")
		} else {
			b.Str("policy route ").Str(textbuf.Join(reaching, ", ")).Str(" has no route to its next hop over ").Str(h.subject())
		}
		fix, byHand := h.fix(), false
		switch {
		case s.reloading:
			b.Str(": the commit that changes its network instance did not end. Ze looks again within 5 seconds, and the next commit of a policy route ends this too")
		case at >= 0:
			b.Str(": the kernel has the interface in ").Str(h.Is.text()).Str(", and the configuration in ").Str(h.Wanted.text())
			byHand = true
		default:
			b.Str(": ").Err(err).Str(". Ze tries again every 5 seconds")
		}
		if names := slices.Concat(steering, reaching); len(names) > 0 && !byHand {
			fix = "delete policy route " + names[0]
		}
		found = append(found, diagnostic.Diagnostic{
			Code:     codePolicyRouteHeld,
			Severity: diagnostic.SeverityWarning,
			Message:  b.String(),
			Fix:      fix,
		})
	}
	return found
}

// checkMembers reports each policy that leaves out the device of a member, with the change of
// the policy that ends it.
func (s *policyState) checkMembers() []diagnostic.Diagnostic {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil {
		return nil
	}
	var found []diagnostic.Diagnostic
	for _, taken := range s.current.takenMembers(nil) {
		var refusal *opererr.Error
		if !errors.As(taken, &refusal) {
			panic("BUG: policyroute: checkNamedInterfaces answers no operator error")
		}
		var b textbuf.Buffer
		found = append(found, diagnostic.Diagnostic{
			Code:     codePolicyRouteMember,
			Severity: diagnostic.SeverityWarning,
			Message: b.Str(refusal.Problem()).Str(". Ze leaves the packets of that interface out of the policy, because ").
				Str(refusal.Why()).String(),
			Fix: refusal.Fix(),
		})
	}
	return found
}

// checkNotHeld reports each interface that an unfinished commit can still move and that the
// firewall refused to hold when the run of the plugin ended. It does not wait for
// longestReload, because the packets are not dropped. The worker tries again at each tick
// (retryHold), and its success clears the finding. The caller MUST hold mu.
func (s *policyState) checkNotHeld() []diagnostic.Diagnostic {
	if !s.abandoned {
		return nil
	}
	if s.holdFailure == nil {
		return nil
	}
	if s.current == nil {
		return nil
	}
	var found []diagnostic.Diagnostic
	for _, h := range s.current.asked(s.changing) {
		if holdsSame(s.current.holds, h) {
			continue
		}
		steering, reaching := policiesOver(s.current.policies, h)
		names := slices.Concat(steering, reaching)
		if len(names) == 0 {
			continue
		}
		var b textbuf.Buffer
		found = append(found, diagnostic.Diagnostic{
			Code:     codePolicyRouteHeld,
			Severity: diagnostic.SeverityWarning,
			Message: b.Str("policy route ").Str(textbuf.Join(names, ", ")).Str(" can send packets of ").Str(h.subject()).
				Str(" by the routes of the wrong network instance: policy routing ended during the commit that moves the interface, and Ze could not drop them: ").
				Err(s.holdFailure).Str(". Ze tries again every 5 seconds").String(),
			Fix: "delete policy route " + names[0],
		})
	}
	return found
}

// checkLeftPolicy looks for policy routing in the kernel that no installed policy of this
// process uses. With a policy installed ze_pr is its own, and only a rule or a route can
// be left. A table this process may not read is no finding: the log of the start says so.
func (s *policyState) checkLeftPolicy() []diagnostic.Diagnostic {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.queued() {
		return nil // Both configurations stay until the filter restore ends.
	}
	kernel, err := s.openKernel()
	if err != nil {
		if errors.Is(err, errNeedsLinux) {
			return nil
		}
		return []diagnostic.Diagnostic{unreadable(codePolicyRouteLeft, "policy routing that an earlier ze left", err)}
	}
	defer kernel.close()

	problem := "no policy route is installed, and the kernel still holds policy routing that acts on packets: "
	var found []diagnostic.Diagnostic
	var objects []leftObject
	var unseen []error
	if s.hasPolicy() {
		problem = "the kernel still holds policy routing that the running configuration does not use: "
		held, _, err := kernel.held()
		if err != nil {
			unseen = append(unseen, err)
		} else {
			installed := s.current.result
			nameMembers(held.AutoRoutes, installed.AutoRoutes)
			objects = leftObjects(kernel, missing(held.IPRules, installed.IPRules), missing(held.AutoRoutes, installed.AutoRoutes))
		}
	} else {
		objects, unseen = lookForLeft(kernel)
	}
	for _, err := range unseen {
		if !errors.Is(err, errTableUnseen) {
			found = append(found, unreadable(codePolicyRouteLeft, "policy routing that an earlier ze left", err))
		}
	}
	if s.deviceFailure != nil {
		var b textbuf.Buffer
		found = append(found, diagnostic.Diagnostic{
			Code:     codePolicyRouteLeft,
			Severity: diagnostic.SeverityWarning,
			Message: b.Str("an interface of a policy route has another device now, and the nftables table ze_pr still matches the old one: ").
				Err(s.deviceFailure).Str(". Ze tries again within a minute").String(),
			Fix: "ze show firewall ruleset",
		})
	}
	if len(objects) == 0 {
		return found
	}
	var b textbuf.Buffer
	b.Str(problem)
	for i, object := range objects {
		if i > 0 {
			b.Str("; ")
		}
		b.Str(object.name)
		if reason := s.leftReasons[object.name]; reason != nil {
			b.Str(" (").Err(reason).Byte(')')
		}
	}
	return append(found, diagnostic.Diagnostic{
		Code:     codePolicyRouteLeft,
		Severity: diagnostic.SeverityWarning,
		Message:  b.String(),
		Fix:      objects[0].command,
	})
}

func unreadable(code, what string, err error) diagnostic.Diagnostic {
	var b textbuf.Buffer
	return diagnostic.Diagnostic{
		Code:     code,
		Severity: diagnostic.SeverityWarning,
		Message:  b.Str("cannot read ").Str(what).Str(" from the kernel: ").Err(err).String(),
		Fix:      "ze show doctor kernel-capabilities",
	}
}
