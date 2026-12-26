// Design: docs/architecture/policyroute/policy-routing.md -- the move of an interface between network instances
// Related: hold.go -- the interfaces of a hold, and the ze_pr it makes
// Related: installer.go -- policyState, whose apply ends a hold
// Related: repair.go -- the worker that ends a hold after a reload

package policyroute

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// hold is the operation before interfaces change their network instance, or the table of
// it. In one update of ze_pr it puts a rule that drops in front of each installed marking
// rule that can take a packet of one of changing, for that interface alone. Nothing else
// changes. It lasts until apply finds the interface in the place its configuration says, or
// release undoes it, and no tick or event before endReload ends it.
//
// When it fails, nothing is held and the ruleset from before is registered, so no interface
// may move. A hold that a filter restore would queue fails too: the kernel would have it
// only after the move.
func (s *policyState) hold(changing movingInterfaces) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setReloading(true)
	if s.unsettled != nil {
		s.finish()
	}
	if s.unsettled != nil {
		// The kernel can have the rules of another configuration, and no hold is in front of
		// those that only that one has.
		return holdUnsettled(s.unsettled, changing)
	}
	if err := s.goBackOwed(); err != nil {
		return fmt.Errorf("go back to the policies from before a failed commit: %w", err)
	}
	s.forgetMoves()
	var asked []heldInterface
	if s.current != nil {
		asked = s.current.asked(changing)
	}
	if len(asked) == 0 {
		s.changing = append(s.changing, changing...) // A policy of the new configuration can steer it.
		return nil
	}
	var begun []string
	for _, h := range asked {
		if !holdsSame(s.current.holds, h) {
			begun = append(begun, h.Name, h.Device) // A policy can name either, and outOfPlace answers its name.
		}
	}
	before, unsettled, outgoing := s.current, s.unsettled, s.outgoing
	err := s.changeHolds(mergeHolds(s.current.holds, asked))
	if onlyQueued(err) {
		// At its end the restore writes what is registered then. The second reconcile is
		// for one that ended since, and wrote the hold.
		back := s.register(heldTables(before.result.Tables, before.holds))
		if back == nil {
			back = s.reconcile()
		}
		s.current, s.unsettled, s.outgoing = before, unsettled, outgoing
		if back != nil && !onlyQueued(back) {
			s.unsettled = errors.Join(errTablesUncertain, back)
		}
		return holdQueued(err, before.policies, asked)
	}
	if err != nil {
		return fmt.Errorf("drop the packets of %s before the change of network instance: %w", heldNames(asked), err)
	}
	s.moved = append(s.moved, begun...)
	s.changing = append(s.changing, changing...)
	return nil
}

// release undoes hold, after the interfaces went back. Each interface that is in its place
// again gets its rules, and the next-hop routes the kernel deleted are written again. One
// that is not back stays held, and the answer is then an error that names it, so the
// rollback is reported as incomplete. lift ends such a hold later.
//
// It is the last inverse of a reload here, so it ends the reload, whatever it answers: after
// an inverse that failed no completion comes, and lift would wait for one.
func (s *policyState) release() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.setReloading(false)
	if err := s.goBackOwed(); err != nil {
		return fmt.Errorf("go back to the policies from before the commit: %w", err)
	}
	if s.current == nil {
		return nil
	}
	if err := s.lookAgain(); err != nil {
		return fmt.Errorf("give the packets of %s back to their policies: %w", heldNames(s.current.holds), err)
	}
	var stay []heldInterface
	for _, h := range s.current.holds {
		// Another interface of a policy can have the device that moved.
		moved := h.Device != "" && slices.Contains(s.moved, h.Device)
		if moved || slices.Contains(s.moved, h.Name) {
			stay = append(stay, h)
		}
	}
	if len(stay) == 0 {
		return nil
	}
	first := stay[0]
	var problem textbuf.Buffer
	return opererr.New(
		problem.Str(first.subject()).Str(" is in ").Str(first.Is.text()).
			Str(" and not back in ").Str(first.Wanted.text()).String(),
		"the routes of a policy would be the wrong ones, so Ze keeps "+heldNames(stay)+" held until each is in its network instance",
		first.fix())
}

// lift ends each hold whose interface is in its place, after a reload, and first goes back to
// the configuration that an undo owes. The worker calls it at each tick and event, and
// endReload once. The caller MUST hold mu.
func (s *policyState) lift() {
	if s.reloading {
		return // The interfaces have not moved yet, or an undo can still come.
	}
	if s.uncertain() {
		return // finish puts the registered ze_pr in the kernel first.
	}
	said := s.holdFailure != nil
	err := s.goBackOwed()
	if err == nil {
		if s.current == nil {
			return
		}
		if len(s.current.holds) == 0 {
			return
		}
		err = s.lookAgain()
	}
	if err != nil && !said {
		var held string
		if s.current != nil {
			held = heldNames(s.current.holds)
		}
		logger().Warn("policy routes: the packets of an interface stay dropped, and Ze tries again every 5 seconds",
			"code", codePolicyRouteHeld, "interfaces", held, "error", err)
	}
}

// lookAgain asks the kernel where the interfaces of the installed policies are, and holds
// those that are out of their place and no other. When the kernel does not say, or refuses
// the change, the holds stay as they are. The caller MUST hold mu, and current MUST be set.
func (s *policyState) lookAgain() error {
	before := s.current.holds
	if len(before) > 0 {
		holds, err := s.outNow(s.current.policies, s.current.instances)
		if err == nil {
			err = s.changeHolds(holds)
		}
		if onlyQueued(err) {
			err = nil // The kernel drops the packets until the filter restore ends.
		}
		s.holdFailure = err
		if err != nil {
			return err
		}
		for _, h := range before {
			if !holdsSame(holds, h) {
				logger().Info("policy routes: an interface is in its network instance, and its hold is over", "interface", h.text())
			}
		}
	}
	s.writeLostRoutes()
	return nil
}

// changeHolds makes holds those of the installed configuration, in one update of ze_pr. When
// the firewall refuses it, the form from before is put back and stays installed. The answer
// is errTablesQueued when a filter restore owns the firewall: the new form is registered
// then, and the kernel has the old one. The caller MUST hold mu, and current MUST be set.
func (s *policyState) changeHolds(holds []heldInterface) error {
	next := *s.current
	next.holds = holds
	if s.unsettled == nil && sameForm(next.result.Tables, s.current.holds, holds) {
		s.current = &next
		return nil
	}
	err := s.switchTo(&next, false)
	if onlyQueued(err) {
		s.setUnsettled(err, &next)
		return err
	}
	if err != nil {
		return err
	}
	s.current = &next
	return nil
}

// toHold answers the interfaces that an install of config has to hold. A router with no
// named network instance, before or after, asks the kernel nothing. When the kernel does
// not say where the interfaces are, each one is held: its rules could be the wrong ones.
// The caller MUST hold mu.
func (s *policyState) toHold(config policyConfig) []heldInterface {
	inUse := len(config.instances) > 0
	if s.current != nil {
		inUse = inUse || len(s.current.instances) > 0 || len(s.current.holds) > 0
	}
	if !inUse {
		return nil
	}
	if len(wantedPlaces(config.policies, config.instances)) == 0 {
		return nil
	}
	holds, err := s.outNow(config.policies, config.instances)
	s.holdFailure = err
	if err != nil {
		holds = allHeld(config.policies, config.instances)
	}
	if len(holds) > 0 && s.owed == nil { // The first undo said it.
		logger().Warn("policy routes: an interface is held until Ze sees it in its network instance, and the packets its policies steer are dropped",
			"code", codePolicyRouteHeld, "interfaces", heldNames(holds), "error", err)
	}
	return holds
}

// goBackOwed tries again an undo that the kernel did not answer. The caller MUST hold mu.
func (s *policyState) goBackOwed() error {
	if s.owed == nil {
		return nil
	}
	return s.goBack(s.owed)
}

// holdAgain holds each interface that this reload moves and each of others, as far as an
// installed policy steers it. The caller MUST hold mu.
func (s *policyState) holdAgain(others []heldInterface) error {
	if s.current == nil {
		return nil
	}
	asked := s.current.asked(append(slices.Clone(s.changing), movingOf(others)...))
	if len(asked) == 0 {
		return nil
	}
	err := s.changeHolds(mergeHolds(s.current.holds, asked))
	if onlyQueued(err) {
		return nil // The kernel has the ze_pr from before until the filter restore ends.
	}
	return err
}

// retryHold asks again for the hold that the firewall refused when the run of the plugin ended
// (runEnded). No completion comes for that reload, and until the hold is there a policy can
// send packets by the routes of the wrong network instance. The caller MUST hold mu.
func (s *policyState) retryHold() {
	if !s.abandoned {
		return
	}
	if s.holdFailure == nil {
		return
	}
	if s.unsettled != nil {
		s.finish()
	}
	s.holdFailure = s.holdAgain(nil)
	if s.holdFailure == nil {
		logger().Info("policy routes: the packets of the interfaces that change their network instance are dropped now",
			"interfaces", textbuf.Join(movingNames(s.changing), ", "))
	}
}

// outNow is outOfPlace with a kernel of its own.
func (s *policyState) outNow(policies []PolicyRoute, instances map[string]uint32) ([]heldInterface, error) {
	kernel, err := s.openKernel()
	if err != nil {
		return nil, err
	}
	defer kernel.close()
	return outOfPlace(kernel, policies, instances)
}

// asked answers a hold for each of changing that an installed policy steers packets of, or
// reaches a next hop over: one for each device of it that a policy can match. The installed
// policies add the device that their rules match, and the running selectors the one that
// `mac match` gives the interface now.
func (p *policyInstall) asked(changing movingInterfaces) []heldInterface {
	wanted := wantedPlaces(p.policies, p.instances)
	moving := make(movingInterfaces, 0, len(changing))
	for _, m := range changing {
		m.Devices = slices.Clone(m.Devices)
		for _, want := range wanted {
			if want.Name != m.Name {
				continue
			}
			if want.Wildcard {
				continue
			}
			if want.Reached {
				continue
			}
			if device := want.device(); device != "" && !slices.Contains(m.Devices, device) {
				m.Devices = append(m.Devices, device)
			}
		}
		moving = append(moving, m)
	}
	excluded := excludedDevices(p.policies)
	var asked []heldInterface
	for _, h := range candidateHolds(moving, iface.ResolveDevice) {
		by := wanted
		if slices.Contains(excluded, h.Device) { // The policies of the default instance leave it out.
			by = slices.DeleteFunc(slices.Clone(wanted), func(w wantedPlace) bool { return w.Instance == "" })
		}
		at, steered := wantedAt(by, h)
		if !steered {
			continue
		}
		h.Wanted = at
		asked = append(asked, h)
	}
	return mergeHolds(asked, nil)
}

// onlyQueued reports whether ze_pr is queued in the firewall (a filter restore is in
// progress or VPP is not connected), and the dataplane holds the one from before until then.
func onlyQueued(err error) bool {
	return errors.Is(err, errTablesQueued) && !errors.Is(err, errTablesUncertain)
}

func holdQueued(queued error, policies []PolicyRoute, asked []heldInterface) error {
	var names []string
	for _, h := range asked {
		steering, reaching := policiesOver(policies, h)
		for _, name := range slices.Concat(steering, reaching) {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	why := "a filter restore is in progress and owns the firewall until it ends, so Ze cannot drop the packets of the policy during the change"
	fix := "commit the change of network instance first, and then restore"
	if errors.Is(queued, errTablesQueuedNotConnected) {
		why = "VPP is not connected, so Ze cannot drop the packets of the policy during the change"
		fix = "wait until VPP connects, and then commit again"
	}
	var problem textbuf.Buffer
	return opererr.Wrap(queued,
		problem.Str("interface ").Str(heldNames(asked)).Str(" cannot change its network instance now, because policy route ").
			Str(textbuf.Join(names, ", ")).Str(" uses it").String(),
		why, fix)
}

func holdUnsettled(unsettled error, changing movingInterfaces) error {
	why := "the kernel can still have the policies of an earlier commit, so Ze cannot drop the packets that they take during the change"
	fix := policyRouteShowDoctor
	if onlyQueued(unsettled) {
		why = "a filter restore is in progress and owns the firewall until it ends, so Ze cannot drop the packets of the policies during the change"
		fix = "wait for the end of the filter restore, and then commit again"
		if errors.Is(unsettled, errTablesQueuedNotConnected) {
			why = "VPP is not connected, so Ze cannot drop the packets of the policies during the change"
			fix = "wait until VPP connects, and then commit again"
		}
	}
	var problem textbuf.Buffer
	return opererr.Wrap(unsettled,
		problem.Str("interface ").Str(textbuf.Join(movingNames(changing), ", ")).Str(" cannot change its network instance now").String(), why, fix)
}

// heldNames lists the interfaces for a message, once for one that is held on two devices.
func heldNames(holds []heldInterface) string {
	names := make([]string, 0, len(holds))
	for _, h := range holds {
		if name := h.text(); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return textbuf.Join(names, ", ")
}

func (h heldInterface) text() string {
	if h.Wildcard {
		return h.Name + "*"
	}
	if h.Name == "" {
		return "every interface"
	}
	return h.Name
}

// subject is text as the start of a sentence, or after "of".
func (h heldInterface) subject() string {
	if h.Name == "" && !h.Wildcard {
		return h.text()
	}
	return "interface " + h.text()
}

// fix answers what puts the interface in its place by hand, as one line for a shell.
func (h heldInterface) fix() string {
	if !h.Ready {
		return "commit the change of network instance again"
	}
	device := "ip link set dev " + h.Device
	command := device + " nomaster"
	if h.Wanted.Instance != "" {
		command = device + " master " + h.Wanted.Instance
	}
	if !h.Up {
		command += " && " + device + " up"
	}
	return command
}
