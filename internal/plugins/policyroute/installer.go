// Design: docs/architecture/policyroute/policy-routing.md -- the order of an install, and its undo
// Related: rules_diff.go -- replaceRules, which keeps the order of the writes
// Related: marks.go -- the numbers an install keeps and the fresh ones
// Related: guard.go -- the addresses of the members, read and written here
// Related: left.go -- what an earlier process left
// Related: repair.go -- the worker that settles a queued install and writes a lost route again

package policyroute

import (
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// policyKernel is what policy routing asks of the kernel. linuxRuleManager implements
// it, and a test provides its own.
type policyKernel interface {
	ruleInstaller
	guardKernel
	placeKernel
	// held answers the routing rules and next-hop routes of policy routing the kernel
	// holds, and every number of its ranges that is in use there. A route of a network
	// instance has the device name of its member (nameMembers).
	held() (*translationResult, usedNumbers, error)
	// addressesUp answers the IPv4 addresses member has while it is up. An empty member
	// stands for every interface of the default instance.
	addressesUp(member string) (map[netip.Addr]bool, error)
	// policyTableHeld asks whether the nftables table ze_pr is there. It answers
	// errTableUnseen when this process may not read nftables.
	policyTableHeld() (bool, error)
	deletePolicyTable() error
	close()
}

// tablesQueuedNotConnectedError is errTablesQueued when ze_pr waits because VPP is
// not connected.
type tablesQueuedNotConnectedError struct{}

func (tablesQueuedNotConnectedError) Error() string {
	return "VPP is not connected, and the nftables table waits until VPP connects"
}

func (tablesQueuedNotConnectedError) Unwrap() error { return errTablesQueued }

var (
	// errNeedsLinux answers every kernel operation on another system.
	errNeedsLinux = errors.New("policyroute: ip rule management requires Linux")
	// errNextHopUnreachable says that the kernel knows no way to a next hop now.
	errNextHopUnreachable = errors.New("the kernel cannot reach the next hop")
	// errTableUnseen says that this process has no right to read nftables.
	errTableUnseen = errors.New("this process may not read nftables")
	// errTablesUncertain says that ze_pr changed, or may have, and could not be put
	// back. The rules and routes of both configurations MUST stay then.
	errTablesUncertain = errors.New("the nftables table could not be put back")
	// errTablesQueued says that a filter restore owns the firewall, so the dataplane gets
	// ze_pr when that restore ends. It is no failure. The rules and routes of both
	// configurations MUST stay until then, because either ze_pr can be in the dataplane.
	errTablesQueued = errors.New("a filter restore is in progress, and the nftables table waits for its end")
	// errTablesQueuedNotConnected wraps errTablesQueued when VPP is not connected.
	errTablesQueuedNotConnected error = tablesQueuedNotConnectedError{}
	// errReconcileUnknown answers a result of the firewall that says nothing.
	errReconcileUnknown = errors.New("the firewall did not say whether the kernel has the nftables table")
)

// policyInstall is one configuration as it was installed. It is never written after
// that, so an undo installs it again with the numbers it had.
type policyInstall struct {
	policies   []PolicyRoute
	configured []configuredAddress
	instances  map[string]uint32
	members    map[string]string
	// devices holds the device of each member that has one of another name (memberDevicesNow).
	devices map[string]string
	result  *translationResult
	// holds lists the interfaces whose packets are dropped now. The registered ze_pr is
	// always the form that heldTables answers for them, whoever registers it, so no repair
	// and no new address ends a hold.
	holds []heldInterface
}

// policyConfig is what one configuration asks of policy routing.
type policyConfig struct {
	policies []PolicyRoute
	// configured holds the addresses of the interface section.
	configured []configuredAddress
	// instances holds the route table of each named network instance.
	instances map[string]uint32
	// members holds the named network instance of each interface that one lists.
	members map[string]string
}

// policyState holds what this process has installed. It belongs to the daemon and not
// to one run of the plugin: the boot effect and the runtime checks ask it too, a
// plugin that is started again moves from it, and an install that is queued when the
// plugin stops is still finished. One lock covers each install, repair and removal up to
// its end. Safe for concurrent use.
type policyState struct {
	openKernel func() (policyKernel, error)
	register   func(tables []firewall.Table) error
	// reconcile asks the firewall for the registered tables. nil says that the kernel has
	// them, and errTablesQueued that it gets them later.
	reconcile func() error
	// resolve answers the kernel name of the interface a policy names. nil stands for
	// iface.ResolveDevice.
	resolve func(name string) (string, error)

	// deviceFailure says why the last rebind failed, or nil. mu covers it.
	deviceFailure error
	// refused is the rebind that failed last, so an unchanged one is not written at each look.
	refused refusedRebind
	// known holds, by the name of the policy, the devices of members that each left out before
	// the reload that is open. A commit does not refuse those: the card came after the commit
	// that made the policy, and a rejected commit must go back to it.
	known map[string][]string

	mu      sync.Mutex
	current *policyInstall
	// unsettled says why the kernel can hold a ze_pr that is not current's, or nil. The
	// rules and routes of both configurations stay until finish clears it.
	unsettled error
	// outgoing holds the numbers of the configurations the kernel can still hold beside
	// current while unsettled is set. An install that brings one of them back takes its
	// numbers again, so installs that follow each other cannot use them all up.
	outgoing numbers
	// removalFailure says why finish could not remove the earlier rules and routes, or nil.
	removalFailure error
	// reloading is true from the apply of a reload to its completion. settle waits then,
	// because an undo can still come.
	reloading bool
	// reloadingSince is when reloading was set last.
	reloadingSince time.Time
	// abandoned says that the run of the plugin ended while its reload held interfaces. The
	// transaction can still move them, so the hold stays until the next commit.
	abandoned bool
	// owed is the configuration an undo could not go back to, because the kernel did not
	// answer, or nil. current is then the one the undo was to take away, with its holds.
	owed *policyInstall
	// changing lists the interfaces that this reload moves, held or not.
	changing movingInterfaces
	// routeFailure says why the last look at the next-hop routes failed, or nil.
	routeFailure error
	// guardFailure says why the sets of the guards can miss an address, or nil.
	guardFailure error
	// leftReasons holds, by the name of the object, why the last delete of something an
	// earlier process left failed.
	leftReasons map[string]error
	// moved names the interfaces that hold began to hold in this reload.
	moved []string
	// holdFailure says why the last look at the held interfaces, or the last change of the
	// holds, failed, or nil.
	holdFailure error

	// worker starts the repair worker once, and wake is its channel (repair.go).
	worker sync.Once
	wake   chan struct{}
}

// policyRouting is the state of this process. There is one, because one network
// namespace has one ze_pr.
var policyRouting = &policyState{
	openKernel: func() (policyKernel, error) {
		manager, err := newRuleManager()
		if err != nil {
			return nil, err
		}
		return manager, nil
	},
	register:  func(tables []firewall.Table) error { return firewall.RegisterTables(pluginName, tables) },
	reconcile: reconcileTables,
}

// reconcileTables is policyState.reconcile over the firewall of this process.
func reconcileTables() error { return reconcileAnswer(firewall.Reconcile()) }

// reconcileAnswer turns what the firewall says into the answer of policyState.reconcile.
func reconcileAnswer(result firewall.ReconcileResult, err error) error {
	if err != nil {
		return err
	}
	switch result {
	case firewall.ReconcileApplied:
		return nil
	case firewall.ReconcileQueued:
		return queuedTablesError(firewall.LastQueuedReason())
	case firewall.ReconcileUnspecified:
	}
	return errReconcileUnknown
}

func queuedTablesError(reason firewall.QueuedReason) error {
	switch reason {
	case firewall.QueuedNotConnected:
		return errTablesQueuedNotConnected
	case firewall.QueuedRestore, firewall.QueuedNone:
		return errTablesQueued
	}
	return errTablesQueued
}

func queuedMoveLog(err error) string {
	if errors.Is(err, errTablesQueuedNotConnected) {
		return "policy routes wait because VPP is not connected; the earlier rules and routes stay until VPP connects"
	}
	return "policy routes wait because a filter restore is in progress; the earlier rules and routes stay until it ends"
}

func queuedFinishRefusedLog(unsettled error) string {
	if errors.Is(unsettled, errTablesQueuedNotConnected) {
		return "policy routes: the firewall refused the nftables table after VPP connected, and Ze tries again every 5 seconds"
	}
	return "policy routes: the firewall refused the nftables table after a filter restore, and Ze tries again every 5 seconds"
}

// snapshot answers the running configuration, for the undo of a commit. nil says that there
// is none. While an undo is owed, the installed one belongs to a commit that was refused, so
// the answer is the one owed.
func (s *policyState) snapshot() *policyInstall {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owed != nil {
		return s.owed
	}
	return s.current
}

// installedPolicies answers what the kernel has, also while an undo is owed.
func (s *policyState) installedPolicies() []PolicyRoute {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil {
		return nil
	}
	return s.current.policies
}

// hasPolicy reports whether this process has a policy installed. The caller MUST hold mu.
func (s *policyState) hasPolicy() bool {
	return s.current != nil && len(s.current.policies) > 0
}

// queued reports whether ze_pr waits in the firewall queue (a filter restore is in
// progress or VPP is not connected). The caller MUST hold mu.
func (s *policyState) queued() bool { return errors.Is(s.unsettled, errTablesQueued) }

// uncertain reports whether the kernel refused to take ze_pr back. The caller MUST hold mu.
func (s *policyState) uncertain() bool { return errors.Is(s.unsettled, errTablesUncertain) }

// beginReload keeps settle and lift away until endReload. The caller takes its snapshot
// after it, so an undo that is still owed is tried first. An install that follows hold in the
// same reload MUST NOT call it, because it forgets which interfaces move.
func (s *policyState) beginReload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setReloading(true)
	if err := s.goBackOwed(); err != nil {
		logger().Warn("policy routes: the configuration from before a failed commit is still not back",
			"code", codePolicyRouteHeld, "error", err)
		return // The undo that is owed still needs the interfaces of its reload.
	}
	s.forgetMoves()
}

// forgetMoves drops the interfaces of a reload that is over. The next reload does it too, once
// nothing is owed, because a reload can end with neither release nor a completion. The caller
// MUST hold mu.
func (s *policyState) forgetMoves() { s.moved, s.changing = nil, nil }

// setReloading keeps settle and lift away, or lets them in. Either way a reload that was
// abandoned is over. A reload that goes back has no completion before it, so known stays that
// of the first one. The caller MUST hold mu.
func (s *policyState) setReloading(reloading bool) {
	if !reloading {
		s.forgetMoves()
	}
	if reloading && !s.reloading {
		s.known = s.takenNow()
	}
	s.reloading, s.reloadingSince = reloading, time.Now()
	s.setAbandoned(false)
}

func (s *policyState) setAbandoned(abandoned bool) { s.abandoned = abandoned }

// movesInterfaces reports whether an open reload changes the network instance of an
// interface while a policy is installed. The caller MUST hold mu.
func (s *policyState) movesInterfaces() bool {
	return s.reloading && len(s.changing) > 0 && s.current != nil
}

// endReload ends the holds that can end: a rollback whose budget is used up never sends
// release. The interface component has the selectors of the commit now, so the devices are
// looked up again.
func (s *policyState) endReload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setReloading(false)
	s.lift()
	s.rebind()
}

// runEnded is the end of a run of the plugin, which no completion reaches. The transaction
// goes on until it needs this plugin, and then takes the interfaces back without it, so a
// hold must stay and an install needs one again. checkHeld reports it, and the next commit
// that reaches policy routing ends it.
func (s *policyState) runEnded() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.movesInterfaces() {
		s.setReloading(false)
		s.lift()
		return
	}
	if !daemonStopping() {
		s.holdFailure = s.holdAgain(nil)
		if s.holdFailure != nil {
			logger().Warn("policy routes: the packets of an interface that changes its network instance are not dropped",
				"code", codePolicyRouteHeld, "error", s.holdFailure)
		}
	}
	s.setAbandoned(true)
}

// apply moves the kernel from what it holds to config. It is also the operation after
// interfaces changed their network instance: its update of ze_pr ends each hold whose
// interface is in its place, once the new rules and routes are in. One that is not in its
// place is held, whether or not hold asked for it (toHold).
//
// It first finishes an earlier install that is not settled, when the firewall lets it.
// It finds the device of each interface (bind), so an interface with another device is a change.
// A commit is refused when one of its policies takes the device of a member. At a start the
// policy leaves that device out instead, since a refusal would take every policy away.
// Then, when the policies equal the installed ones and no hold begins or ends, it touches
// only the addresses in the guards and the next-hop routes the kernel lost: the policy,
// interface and network roots are read roots of this plugin, so every commit that changes
// one of them reaches here. A ze_pr that could not be put back is asked for again also then,
// so a success is never answered over it.
//
// While an earlier install is unsettled the kernel holds the numbers of more than one
// configuration, and this one keeps those of each (outgoing). A rejected filter restore
// reaches here with the configuration from before it, still queued.
//
// Otherwise the order is the one of replaceRules. When the install fails, nothing of the
// old configuration was touched but ze_pr, and that is put back first. An install that is
// queued is a success, and the worker removes the old rules and routes later.
func (s *policyState) apply(config policyConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.unsettled != nil {
		s.finish()
	}
	policies, devices := s.bind(config.policies, config.members)
	config.policies = policies
	install := &policyInstall{
		policies: policies, configured: config.configured, instances: config.instances,
		members: config.members, devices: devices,
	}
	if s.reloading {
		if taken := install.takenMembers(s.known); len(taken) > 0 {
			return taken[0]
		}
	}
	if s.current == nil && len(policies) == 0 && !s.uncertain() {
		// What an earlier process left is the boot effect's to remove (left.go).
		return nil
	}
	kept := s.outgoing
	holds := s.toHold(config)
	if s.abandoned { // A new run of the plugin, while the transaction of the last one can go on.
		holds = mergeHolds(holds, install.asked(s.changing))
	}
	if s.current != nil {
		unchanged := policiesUnchanged(s.current.result, s.current.policies, policies) &&
			sameForm(s.current.result.Tables, s.current.holds, holds)
		if unchanged && !s.uncertain() {
			logger().Debug("policy routes unchanged, nothing reinstalled", "count", len(policies))
			next := *s.current
			next.configured, next.instances, next.holds = install.configured, install.instances, holds
			next.members, next.devices = install.members, install.devices
			s.current = &next
			s.owed = nil
			s.syncGuards()
			s.writeLostRoutes()
			return nil
		}
		kept = s.current.result.numbers.over(s.outgoing)
	}

	kernel, err := s.openKernel()
	if err != nil {
		return err
	}
	defer kernel.close()

	held, used, err := kernel.held()
	if err != nil {
		return err
	}
	result, err := newAllocatorOver(kept, used).translate(policies)
	if s.current == nil && s.unsettled == nil && errors.Is(err, errNoNumbersLeft) {
		// A crash during an install can leave the tables of two configurations. No
		// policy of this process is installed, so nothing it steers is lost.
		s.removeLeft(kernel)
		if held, used, err = kernel.held(); err != nil {
			return err
		}
		result, err = newAllocatorOver(kept, used).translate(policies)
	}
	if err != nil {
		return fmt.Errorf("translate: %w", err)
	}
	if s.current == nil && len(held.IPRules) > 0 {
		logger().Info("ip rules of an earlier ze run found, reconciling them with the configuration",
			"rules", len(held.IPRules))
	}

	install.result, install.holds = result, holds
	if err := s.move(&installWriter{policyKernel: kernel, configured: install.configured}, held, install); err != nil {
		return err
	}
	s.owed = nil
	s.deviceFailure, s.refused = nil, refusedRebind{}
	logger().Info("policy routes applied", "count", len(policies))
	noteAbsent(policies)
	noteTaken(install)
	return nil
}

// undo goes back to old, which snapshot answered before the install it undoes. The old
// configuration takes its own numbers again: the newer one used none of them, so the undo
// needs no room. A rule or a route that the kernel refuses does not stop it, and the
// answer is then an error, so the rollback is reported as incomplete.
//
// It returns to the holds of old, because the interfaces have not moved back yet, and it
// also holds each interface that is out of its place now.
func (s *policyState) undo(old *policyInstall) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.current == nil && s.unsettled == nil {
		return nil
	}
	if old == nil {
		old = &policyInstall{result: &translationResult{}}
	}
	return s.goBack(old)
}

// goBack is undo without its lock. When the kernel does not answer, the rules of the newer
// configuration stay, and the interfaces go back all the same. So each interface of this
// reload is held then, and old is owed: release, and lift after the reload, try it again.
// The caller MUST hold mu.
func (s *policyState) goBack(old *policyInstall) error {
	next := *old
	next.holds = mergeHolds(old.holds, s.toHold(policyConfig{policies: old.policies, instances: old.instances}))
	if s.unsettled == nil && s.current != nil && s.current.result == old.result && sameForm(old.result.Tables, s.current.holds, next.holds) {
		s.current = &next
		s.owed = nil
		return nil
	}
	installed := s.current
	err := s.moveBack(&next)
	if err == nil {
		s.owed = nil
		return nil
	}
	if s.current != installed { // It is back, and err says what the kernel or the firewall refused.
		s.owed = nil
		return err
	}
	out := next.holds
	if s.owed != nil || len(s.changing) > 0 {
		// The interfaces that move are known, so places that Ze cannot read add none.
		out = slices.DeleteFunc(slices.Clone(out), func(h heldInterface) bool { return h.Unread })
	}
	s.owed = old
	err = errors.Join(err, s.holdAgain(out))
	s.holdFailure = err
	return err
}

// moveBack brings the kernel from what it holds to next, for goBack. The caller MUST hold mu.
func (s *policyState) moveBack(next *policyInstall) error {
	kernel, err := s.openKernel()
	if err != nil {
		return err
	}
	defer kernel.close()
	held, _, err := kernel.held()
	if err != nil {
		return err
	}
	return s.move(&installWriter{policyKernel: kernel, configured: next.configured, undo: true}, held, next)
}

// move brings the kernel from held to next, with the guards filled from the kernel. The
// caller MUST hold mu.
func (s *policyState) move(writer *installWriter, held *translationResult, next *policyInstall) error {
	filled, err := readGuards(writer, next.result)
	if err != nil {
		// A guard that misses an address sends packets for the router away from it.
		if !writer.undo {
			return err
		}
		writer.refused = append(writer.refused, err)
	}
	installed := *next
	installed.result = filled
	next = &installed
	writer.holds = next.holds
	nameMembers(held.AutoRoutes, filled.AutoRoutes)
	// The update of ze_pr leaves the elements of a set that is there alone, so an address
	// that cannot be written now would be missing from the new guards too.
	if unwritten := writeGuards(writer, filled); unwritten != nil {
		if !writer.undo {
			return unwritten
		}
		writer.refused = append(writer.refused, unwritten)
		err = errors.Join(err, unwritten)
	}
	s.noteGuards(err)

	err = replaceRules(writer, held, filled, func() error {
		return s.switchTo(next, writer.undo)
	})
	if errors.Is(err, errTablesUncertain) {
		if writer.undo {
			s.setUnsettled(err, next) // settle goes on from here.
			return err
		}
		s.outgoing = next.result.numbers.over(s.outgoing) // Its rules and routes stay.
		return err
	}
	if errors.Is(err, errTablesQueued) {
		s.setUnsettled(err, next)
		logger().Info(queuedMoveLog(err))
		return errors.Join(writer.refused...)
	}
	if err != nil {
		return err
	}
	s.current = next
	s.markSettled()
	return errors.Join(writer.refused...)
}

// switchTo makes the ze_pr of next, with its holds, that of the kernel in one transaction
// there. When that fails it puts the installed one back, holds included, because the kernel
// can take an update whose answer is lost. An undo has nothing newer to go back to, so it
// keeps what it asked for.
//
// A nil answer says that the kernel has the new table: the removals follow it.
// errTablesQueued says that the table is registered and comes later.
func (s *policyState) switchTo(next *policyInstall, undo bool) error {
	if err := s.register(heldTables(next.result.Tables, next.holds)); err != nil {
		return err
	}
	err := s.reconcile()
	if err == nil {
		return nil
	}
	if errors.Is(err, errTablesQueued) {
		return err
	}
	err = fmt.Errorf("nftables apply: %w", err)
	if !undo {
		var previous []firewall.Table
		if s.current != nil {
			previous = heldTables(s.current.result.Tables, s.current.holds)
		}
		back := s.register(previous)
		if back == nil {
			back = s.reconcile()
		}
		if back == nil {
			return err
		}
		err = errors.Join(err, back)
	}
	s.unsettled = errors.Join(errTablesUncertain, err)
	return s.unsettled
}

// settle finishes an install that is queued, or whose ze_pr could not be put back, ends each
// hold that can end, and follows an interface to another device. The repair worker calls it
// every few seconds. It waits for the end of a reload, except for the hold of one that lost its
// plugin (retryHold).
//
// A reload that is older than one can be is over. The engine sends neither an undo nor a
// completion when it rejects a commit and another plugin fails to go back.
func (s *policyState) settle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reloading && time.Since(s.reloadingSince) >= longestReload {
		logger().Info("policy routes: a commit did not end, and Ze follows the interfaces of the policies again")
		s.setReloading(false)
	}
	s.retryHold()
	if s.reloading {
		return
	}
	if s.unsettled != nil {
		s.finish()
	}
	s.lift()
	s.rebind()
}

// finish asks for the registered ze_pr again and, once the kernel has it, removes the
// rules and routes that the installed configuration does not use. Until then it changes
// nothing. The caller MUST hold mu, and unsettled MUST be set.
func (s *policyState) finish() {
	err := s.reconcile()
	if errors.Is(err, errTablesQueued) {
		return
	}
	if err != nil {
		// Said once: the next look, a few seconds later, meets the same failure.
		if !s.uncertain() {
			logger().Warn(queuedFinishRefusedLog(s.unsettled),
				"code", codePolicyRouteLeft, "error", err)
			s.unsettled = errors.Join(errTablesUncertain, err)
		}
		return
	}
	if err := s.removeEarlier(); err != nil {
		if s.removalFailure == nil { // Said once, for the same reason.
			logger().Warn("policy routes: the earlier rules and routes stay, and Ze tries again every 5 seconds",
				"code", codePolicyRouteLeft, "error", err)
		}
		s.removalFailure = err
		return
	}
	s.markSettled()
	s.syncGuards()
	logger().Info("policy routes: the nftables table is in place, and the earlier rules and routes are removed")
}

// removeEarlier deletes the rules and routes that the installed configuration does not
// use. The caller MUST hold mu.
func (s *policyState) removeEarlier() error {
	kernel, err := s.openKernel()
	if err != nil {
		return err
	}
	defer kernel.close()
	held, _, err := kernel.held()
	if err != nil {
		return err
	}
	keep := &translationResult{}
	if s.current != nil {
		keep = s.current.result
	}
	removeOld(kernel, held, keep)
	return nil
}

// repair is lift, rebind and writeLostRoutes for the worker, at an event of an interface.
func (s *policyState) repair() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lift()
	s.rebind()
	s.writeLostRoutes()
}

// writeLostRoutes writes each next-hop route of the installed configuration that the kernel
// does not hold. The kernel deletes one when its interface goes down, changes its network
// instance or loses its last address, and does not write it back. A next hop that still
// cannot be reached stays owed, and the check checkNextHopRoutes reports it. So does one
// over a member that is held or out of its place: that route would lead out of the network
// instance. The caller MUST hold mu.
func (s *policyState) writeLostRoutes() {
	if s.current == nil {
		return
	}
	if len(s.current.result.AutoRoutes) == 0 {
		return
	}
	failure := s.tryLostRoutes()
	if failure != nil && s.routeFailure == nil { // Said once: each later look meets the same failure.
		logger().Warn("policy next-hop routes: not every lost route is written again, and Ze tries again at the next event of an interface",
			"code", codePolicyRouteNextHop, "error", failure)
	}
	s.routeFailure = failure
}

// tryLostRoutes is writeLostRoutes for an installed configuration with a next hop, and
// answers what failed. A next hop that cannot be reached is no failure. The caller MUST
// hold mu.
func (s *policyState) tryLostRoutes() error {
	kernel, err := s.openKernel()
	if err != nil {
		return err
	}
	defer kernel.close()
	held, _, err := kernel.held()
	if err != nil {
		return err
	}
	var failed []error
	nameMembers(held.AutoRoutes, s.current.result.AutoRoutes)
	lost := missing(s.current.result.AutoRoutes, held.AutoRoutes)
	holds := s.current.holds
	if slices.ContainsFunc(lost, func(route autoRouteSpec) bool { return route.Member != "" }) {
		out, err := outOfPlace(kernel, s.current.policies, s.current.instances)
		if err != nil {
			failed = append(failed, err)
			out = allHeld(s.current.policies, s.current.instances)
		}
		holds = mergeHolds(holds, out)
	}
	for _, route := range lost {
		if holdsMember(holds, route.Member) {
			continue
		}
		err := kernel.applyAutoRoutes([]autoRouteSpec{route})
		if err == nil {
			logger().Info("policy next-hop route written again", "next-hop", route.NextHop, "table", route.Table)
			continue
		}
		if !errors.Is(err, errNextHopUnreachable) {
			failed = append(failed, fmt.Errorf("write the route %s: %w", autoRouteText(route), err))
		}
	}
	return errors.Join(failed...)
}

// refreshGuards gives the guards of the installed policies the addresses the members have
// now. An address that came or went changes one element of a set, and no rule.
func (s *policyState) refreshGuards() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.syncGuards()
}

// syncGuards is refreshGuards for a caller that holds mu. It asks the kernel for nothing
// when no installed policy is on a member. The registered table gets the addresses too,
// because a table that is made again takes its elements from there.
func (s *policyState) syncGuards() {
	if s.current == nil {
		return
	}
	if len(s.current.result.guarded) == 0 {
		return
	}
	kernel, err := s.openKernel()
	if err != nil {
		s.noteGuards(err)
		return
	}
	defer kernel.close()
	filled, err := readGuards(kernel, s.current.result)
	look := s.guardFailure != nil // The table can be out since a failed putTableBack.
	if !reflect.DeepEqual(filled.Tables, s.current.result.Tables) {
		err = errors.Join(err, s.register(heldTables(filled.Tables, s.current.holds)))
		next := *s.current
		next.result = filled
		s.current = &next
		look = true
	}
	err = errors.Join(err, writeGuards(kernel, filled))
	if look {
		err = errors.Join(err, s.putTableBack(kernel))
	}
	s.noteGuards(err)
}

// noteGuards keeps what checkGuards reports, and logs a failure when it starts. The caller
// MUST hold mu.
func (s *policyState) noteGuards(failure error) {
	if failure != nil && s.guardFailure == nil {
		logger().Warn("policy routes: the addresses of a network instance are not all in the nftables table, so a policy can send packets for the router away",
			"code", codePolicyRouteGuard, "error", failure)
	}
	s.guardFailure = failure
}

// stop takes the installed policies out at the end of a run of the plugin, unless it is a
// daemon stop under `firewall { flush-on-shutdown false; }`. Ze is then a one-shot
// provisioner: the ze_pr table, the ip rules and the auto routes stay, and the next start
// moves from them. A removal by a reload always withdraws, because the operator took the
// policies away.
//
// A restart of this plugin alone withdraws too, since it sends no bye either. With flush
// false the replacement finds its rules in place.
func (s *policyState) stop(removed, flush bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !removed && !flush {
		logger().Info("firewall flush-on-shutdown is false: the ze_pr table, its ip rules and its auto routes stay in the kernel")
		return
	}
	s.withdraw()
}

// withdraw takes out ze_pr and then every rule and route of policy routing the kernel
// holds, those a failed commit left included. While a filter restore owns the firewall, or
// when the firewall refuses the removal, the old ze_pr can stay in the kernel. The rules and
// routes stay with it then, and the worker removes them later. The caller MUST hold mu.
func (s *policyState) withdraw() {
	installed := s.current
	settled := s.unsettled == nil
	s.guardFailure, s.owed = nil, nil
	err := s.register(nil)
	if err == nil {
		err = s.reconcile()
	}
	if errors.Is(err, errTablesQueued) {
		s.setUnsettled(err, nil)
		return
	}
	if err != nil {
		logger().Warn("policy routes: the firewall did not remove the nftables table", "code", codePolicyRouteLeft, "error", err)
		// While the daemon runs on, the worker tries again. At its stop nobody can: the
		// firewall can be closed already, and it removes the table itself.
		if !daemonStopping() {
			s.setUnsettled(errors.Join(errTablesUncertain, err), nil)
			return
		}
	}
	s.current = nil
	s.markSettled()
	if installed == nil && settled {
		return
	}
	kernel, err := s.openKernel()
	if err != nil {
		logger().Warn("policy routes: the rules and routes stay in the kernel", "code", codePolicyRouteLeft, "error", err)
		return
	}
	defer kernel.close()
	held, _, err := kernel.held()
	if err != nil {
		logger().Warn("policy routes: cannot list the rules and routes, removing what was installed", "code", codePolicyRouteLeft, "error", err)
		held = &translationResult{}
		if installed != nil {
			held = installed.result
		}
	}
	removeOld(kernel, held, &translationResult{})
}

// installWriter writes the rules and routes of one install. A next hop behind an
// interface that is not there yet is owed and fails nothing. In an undo no refusal of
// the kernel stops the rest: refused collects them.
type installWriter struct {
	policyKernel
	configured []configuredAddress
	holds      []heldInterface
	undo       bool
	refused    []error
}

func (w *installWriter) applyAutoRoutes(routes []autoRouteSpec) error {
	for _, route := range routes {
		if holdsMember(w.holds, route.Member) {
			continue // Owed: writeLostRoutes writes it once the member is in its place.
		}
		err := w.policyKernel.applyAutoRoutes([]autoRouteSpec{route})
		if errors.Is(err, errNextHopUnreachable) {
			err = w.owe(route, err)
		}
		if err == nil {
			continue
		}
		if !w.undo {
			return err
		}
		w.refused = append(w.refused, err)
	}
	return nil
}

func (w *installWriter) applyIPRules(rules []ipRuleSpec) error {
	for _, rule := range rules {
		err := w.policyKernel.applyIPRules([]ipRuleSpec{rule})
		if err == nil {
			continue
		}
		if !w.undo {
			return err
		}
		w.refused = append(w.refused, err)
	}
	return nil
}

// owe answers nil when the next hop only waits for a configured interface, and the
// refusal of the commit otherwise.
func (w *installWriter) owe(route autoRouteSpec, unreachable error) error {
	up, err := w.addressesUp(route.Member)
	if err != nil {
		return errors.Join(unreachable, err)
	}
	name, waits := awaitedInterface(route, w.configured, up)
	if !waits {
		var problem textbuf.Buffer
		return opererr.Wrap(unreachable,
			problem.Str("policy next-hop ").Str(route.NextHop.String()).Str(" cannot be reached").String(),
			"no interface that is down or without its address has an IPv4 prefix that holds it",
			"use a next-hop inside the IPv4 prefix of an interface, or add an address in that prefix to one")
	}
	logger().Warn("policy next-hop route is owed until its interface is up with its address",
		"code", codePolicyRouteNextHop, "next-hop", route.NextHop, "table", route.Table, "interface", name)
	return nil
}
