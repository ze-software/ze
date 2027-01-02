// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- the groups follow the accepted commit
// Related: backend.go -- backendHost.applyGroups, which brings the running groups to one set
// Related: register.go -- runVRRPEngine starts the worker and stops it
// Related: cardwatch.go -- the watch that wakes the worker when a network card comes or goes
// Related: doctor.go -- the finding for a group that waits
//
// What a virtual router does is seen by other routers, and no undo takes back a
// resignation. So a commit changes no group until Ze accepted it: the handlers only
// keep the new groups, and one worker applies them when no commit is open.

package vrrp

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/clock"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// The delay between two attempts for a group that failed doubles from the first to the
// longest. There is no last attempt: the configuration asks for the group until a
// commit removes it.
const (
	groupRetryFirst = time.Second
	groupRetryMax   = 30 * time.Second
)

const (
	// cardLookRest is the least time between the end of a look that a link event started and
	// the next one. A router whose links flap, or that gets thousands of devices, would
	// otherwise compare its groups without a pause. The end of a commit does not wait for it.
	cardLookRest = time.Second
	// cardLookInterval is how often the worker looks with no event. The link monitor of the
	// kernel can lose messages and end, and then no event comes for a card that came or went.
	cardLookInterval = groupRetryMax
)

// errCommitOpen and errStopping say why a pass over the groups ended early.
var (
	errCommitOpen = errors.New("another commit has not ended yet")
	errStopping   = errors.New("VRRP is stopping")
)

// groupConfig is the part of one configuration that VRRP runs.
type groupConfig struct {
	backend string
	specs   []GroupSpec
}

// openCommit holds the groups of one commit from its apply to its receipt.
type openCommit struct {
	// id is empty from the apply to OnConfigCommitted or OnConfigRollback, because
	// the apply carries no transaction ID.
	id     string
	groups groupConfig
	// undone is set when the plugins were asked to undo this commit. Its groups never
	// count, and its receipt says when the other plugins are back too.
	undone bool
}

// groupKeeper knows which groups Ze accepted last, and which commits are open. Its
// worker brings the running groups to the accepted ones.
//
// The handlers never wait for a device or for the worker. The owner MUST call
// startGroups before run, and MUST call halt and join run before it stops the host.
// Safe for concurrent use.
type groupKeeper struct {
	host *backendHost
	clk  clock.Clock
	wake chan struct{}
	stop chan struct{}

	mu sync.Mutex
	// checked is the configuration of the last check, until its apply takes it.
	checked *groupConfig
	// accepted is the configuration that Ze runs.
	accepted groupConfig
	// open holds the commits that have not ended, the oldest first. Ze runs one
	// transaction at a time, so only the last one can lack its ID. Each accepted
	// commit removes all those before it.
	open []openCommit
	// results answers for each group of the configuration of the last pass, by
	// GroupSpec.Key.
	results map[string]groupResult
	// removed holds the groups that the configuration no longer has and that can still
	// serve their address after the last pass.
	removed []groupResult
	// setErr is the failure of the last pass to remove a virtual router that no group in
	// results or removed explains.
	setErr error
	// passErr is the failure of the last pass when it names nothing that can still serve:
	// the pass ended early, or the backend did not answer. It only asks for another pass.
	passErr error
	// backend is the one of the last pass.
	backend string
	// passesAsked and passesDone differ while the worker has accepted groups to apply.
	passesAsked uint64
	passesDone  uint64
}

func newGroupKeeper(host *backendHost, clk clock.Clock) *groupKeeper {
	return &groupKeeper{
		host: host,
		clk:  clk,
		wake: make(chan struct{}, 1),
		stop: make(chan struct{}),
	}
}

// registerGroupHandlers connects the configuration callbacks of p to groups. started
// runs before the first groups start, after the configuration passed its check.
func registerGroupHandlers(p *sdk.Plugin, groups *groupKeeper, started func()) {
	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		backend, specs, err := parseAndVerify(sdkConfigSections(sections))
		if err != nil {
			return err
		}
		groups.checkCommit(groupConfig{backend: backend, specs: specs})
		return nil
	})
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		backend, specs, err := parseAndVerify(sdkConfigSections(sections))
		if err != nil {
			return err
		}
		started()
		groups.startGroups(groupConfig{backend: backend, specs: specs})
		return nil
	})
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		groups.applyCommit()
		return nil
	})
	p.OnConfigCommitted(func(id string) error {
		groups.commitApplied(id)
		return nil
	})
	p.OnConfigRollback(func(id string) error {
		groups.commitUndone(id)
		return nil
	})
	p.OnConfigComplete(func(_ context.Context, input sdk.ConfigCompleteInput) error {
		groups.endCommit(input.TransactionID, input.Accepted)
		return nil
	})
}

// startGroups runs the groups of the configuration that Ze starts with, before the
// plugin reports that it is ready. A group that fails is left to the worker.
func (k *groupKeeper) startGroups(cfg groupConfig) {
	k.mu.Lock()
	k.accepted = cfg
	k.passesAsked++
	k.mu.Unlock()
	k.pass()
}

// checkCommit keeps the groups of a commit that passed the check of VRRP.
func (k *groupKeeper) checkCommit(cfg groupConfig) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.checked = &cfg
}

// applyCommit opens a commit. No group changes here, on the kernel and in VPP alike:
// a refusal of VPP comes after the acceptance, and the worker tries again. To refuse
// the commit for it instead, the apply to VPP has to come back to this function, and
// then a commit that fails later has already changed what runs in VPP.
func (k *groupKeeper) applyCommit() {
	k.mu.Lock()
	cfg := k.newestLocked()
	if k.checked != nil {
		cfg = *k.checked
		k.checked = nil
	}
	k.open = append(k.open, openCommit{groups: cfg})
	k.mu.Unlock()

	// The interface component applied before this plugin, and it writes the ARP
	// settings of the card from its own configuration.
	k.host.reassertRecipe()
}

// newestLocked answers the groups of the newest commit that was not undone.
func (k *groupKeeper) newestLocked() groupConfig {
	for _, commit := range slices.Backward(k.open) {
		if !commit.undone {
			return commit.groups
		}
	}
	return k.accepted
}

// commitApplied learns the ID of the commit whose apply came last.
func (k *groupKeeper) commitApplied(id string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if last := k.unnamedLocked(); last != nil {
		last.id = id
	}
}

// commitUndone drops the groups of the commit whose apply came last. The commit stays
// open until its receipt, because other plugins have not put their configuration back.
func (k *groupKeeper) commitUndone(id string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if last := k.unnamedLocked(); last != nil {
		last.id = id
		last.undone = true
		last.groups = groupConfig{}
	}
}

// unnamedLocked answers the last open commit when it has no ID yet, and nil otherwise.
func (k *groupKeeper) unnamedLocked() *openCommit {
	if len(k.open) == 0 {
		return nil
	}
	last := &k.open[len(k.open)-1]
	if last.id != "" {
		return nil
	}
	return last
}

// endCommit takes the receipt of one commit. The groups of an accepted commit become
// the accepted ones, and the commits before it end with it, because it was built on
// their result. A receipt whose commit is not open changes no group: a later commit
// replaced that one, or it failed before its apply reached VRRP.
func (k *groupKeeper) endCommit(id string, accepted bool) {
	k.mu.Lock()
	at := slices.IndexFunc(k.open, func(c openCommit) bool { return c.id == id })
	if at >= 0 {
		first := at
		if accepted {
			first = 0
			if !k.open[at].undone {
				k.accepted = k.open[at].groups
			}
		}
		k.open = slices.Delete(k.open, first, at+1)
	}
	remaining := len(k.open)
	ask := at >= 0 && remaining == 0
	if ask {
		k.passesAsked++
	}
	k.mu.Unlock()

	if !accepted {
		// The interfaces have their old configuration back, and that wrote the ARP
		// settings of the card once more.
		k.host.reassertRecipe()
	}
	if ask {
		k.wakeWorker()
		return
	}
	if at >= 0 {
		logger().Info("vrrp: the groups wait, because another commit has not ended yet",
			"transaction", id, "open-commits", remaining)
	}
}

// retry asks the worker to apply the accepted groups again. It waits for nothing, and while
// a commit is open the end of that commit does what it asks.
func (k *groupKeeper) retry() {
	k.mu.Lock()
	k.passesAsked++
	k.mu.Unlock()
	k.wakeWorker()
}

func (k *groupKeeper) wakeWorker() {
	select {
	case k.wake <- struct{}{}:
	default: // The pass this asks for has not started yet.
	}
}

// interrupted answers why a pass over the groups has to end now, and nil when it can
// go on. The engine asks before it changes a group, and while it waits for a device.
func (k *groupKeeper) interrupted() error {
	select {
	case <-k.stop:
		return errStopping
	default: // VRRP runs.
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.open) > 0 {
		return errCommitOpen
	}
	return nil
}

// halt ends the worker and the wait of a pass that runs. It MUST be called once, and
// the caller MUST join run after it.
func (k *groupKeeper) halt() { close(k.stop) }

// run is the worker: one goroutine for the plugin, until halt. It is the only caller
// that changes the set of groups after startGroups. It retries no group while every one
// runs, or while a commit is open.
//
// A link event and the slow tick only ask where the groups belong (cardsMoved). A pass
// follows when that changed, and so an event neither touches a healthy group nor hurries the
// retry of one that fails.
func (k *groupKeeper) run() {
	var (
		timer clock.Timer
		delay time.Duration // Zero while no timer is armed.
		rest  clock.Timer
	)
	due := make(chan struct{}, 1)
	rested := make(chan struct{}, 1)
	arm := func(d time.Duration) {
		stopTimer(timer)
		delay = d
		timer = k.signalAfter(d, due)
	}
	cards := cardWatch{watch: k.host.eng.deps.watchLinks}
	defer func() {
		stopTimer(timer)
		stopTimer(rest)
		cards.end()
	}()

	slow := k.clk.NewTicker(cardLookInterval)
	defer slow.Stop()

	cards.follow(k.cardNames())
	if k.cardsMoved() {
		k.pass() // A card can have come or gone before the watch began.
	}
	if k.owesRetry() {
		arm(groupRetryFirst)
	}
	resting, byCard := false, false
	for {
		// An event that comes during the rest stays in its channel, and starts a pass at the end.
		cardMoved := cards.changes
		if resting {
			cardMoved = nil
		}
		select {
		case <-k.stop:
			return
		case <-rested:
			resting = false
			continue
		case <-k.wake:
			delay = 0
		case <-due:
		case <-slow.C():
			if !k.cardsMoved() {
				continue
			}
			delay = 0 // The new device can need more than one attempt.
		case <-cardMoved:
			moved := k.cardsMoved()
			if moved {
				delay = 0
			}
			if !moved && !k.runsDriver() {
				resting = true
				rest = k.signalAfter(cardLookRest, rested)
				continue
			}
			byCard = true
		}
		// Before the pass, so that a card that moves during it is not missed.
		cards.follow(k.cardNames())
		k.pass()
		next := 2 * delay
		if byCard {
			next = delay // An event is no failed attempt of the retry, so it does not slow it.
			byCard = false
			resting = true
			rest = k.signalAfter(cardLookRest, rested)
		}
		if k.owesRetry() {
			arm(min(max(next, groupRetryFirst), groupRetryMax))
			continue
		}
		stopTimer(timer)
		delay = 0
	}
}

// signalAfter puts one signal in slot after d.
func (k *groupKeeper) signalAfter(d time.Duration, slot chan<- struct{}) clock.Timer {
	return k.clk.AfterFunc(d, func() {
		select {
		case slot <- struct{}{}:
		default: // The signal before it was not taken yet.
		}
	})
}

// pass applies the accepted groups once. It does nothing while a commit is open: the
// end of that commit asks for it again.
func (k *groupKeeper) pass() {
	k.mu.Lock()
	if len(k.open) > 0 {
		k.mu.Unlock()
		return
	}
	cfg := k.accepted
	asked := k.passesAsked
	k.mu.Unlock()

	k.keepReport(cfg, k.host.applyGroups(cfg.backend, cfg.specs), asked)
}

// keepReport keeps the answer of the pass over cfg that was asked as number asked, and
// logs what changed since the pass before it.
func (k *groupKeeper) keepReport(cfg groupConfig, report groupReport, asked uint64) {
	k.mu.Lock()
	before, removedBefore, setErrBefore, passErrBefore := k.results, k.removed, k.setErr, k.passErr
	after := make(map[string]groupResult, len(cfg.specs))
	for i := range cfg.specs {
		// A pass that was interrupted leaves groups out, and those stay as they were.
		key := cfg.specs[i].Key()
		if last, known := before[key]; known {
			after[key] = last
		}
	}
	configured := make([]groupResult, 0, len(report.groups))
	var removed []groupResult
	for i := range report.groups {
		if report.groups[i].outcome == groupNotRemoved {
			removed = append(removed, report.groups[i])
			continue
		}
		configured = append(configured, report.groups[i])
		result := report.groups[i]
		result.served = result.ran(before[result.spec.Key()], report.unjudged)
		after[result.spec.Key()] = result
	}
	if report.unjudged {
		// A backend that is used for the first time has no group from before.
		if k.backend == cfg.backend {
			removed = groupsLeft(before, removedBefore, cfg.specs, report.err)
		}
	}
	var passErr error
	if report.stray == nil {
		if !anyFailed(configured) {
			if len(removed) == 0 {
				passErr = report.err
			}
		}
	}
	k.results, k.removed, k.backend = after, removed, cfg.backend
	k.setErr, k.passErr = report.stray, passErr
	k.passesDone = max(k.passesDone, asked)
	k.mu.Unlock()

	logGroupChanges(before, configured, GroupSpec.Key)
	known := make(map[string]groupResult, len(removedBefore))
	for i := range removedBefore {
		known[removedBefore[i].spec.Describe()] = removedBefore[i]
	}
	logGroupChanges(known, removed, GroupSpec.Describe)
	logSetChange("vrrp: a virtual router that the configuration does not have could not be removed, and it can still serve its address; Ze tries again by itself",
		setErrBefore, report.stray)
	logSetChange("vrrp: the dataplane did not answer, so Ze does not know whether it has a virtual router left; Ze tries again by itself",
		passErrBefore, passErr)
}

// ran reports whether the group of r can have run, in this pass or in the ones before it,
// whose last answer is last. After a pass that judged no group, a group with another VRID
// is a new virtual router, and groupsLeft answers for the old one.
func (r *groupResult) ran(last groupResult, unjudged bool) bool {
	if r.outcome == groupRuns {
		return true
	}
	if unjudged {
		if last.spec.Describe() != r.spec.Describe() {
			return false
		}
	}
	return last.served
}

// groupsLeft answers the groups from before a pass that the configuration specs does not
// have, when the backend answered err and nothing about any group. A group that never ran
// is not left. A group with another VRID is another virtual router, so the groups are
// compared by their description.
func groupsLeft(before map[string]groupResult, removed []groupResult, specs []GroupSpec, err error) []groupResult {
	wanted := make(map[string]bool, len(specs))
	for i := range specs {
		wanted[specs[i].Describe()] = true
	}
	var left []groupResult
	add := func(spec GroupSpec) {
		name := spec.Describe()
		if wanted[name] {
			return
		}
		wanted[name] = true // Each group once.
		left = append(left, groupResult{spec: spec, outcome: groupNotRemoved, err: err})
	}
	for i := range removed {
		add(removed[i].spec)
	}
	for _, key := range slices.Sorted(maps.Keys(before)) {
		if before[key].served {
			add(before[key].spec)
		}
	}
	return left
}

func anyFailed(results []groupResult) bool {
	return slices.ContainsFunc(results, func(r groupResult) bool { return r.err != nil })
}

// logGroupChanges writes one line for each group whose answer is another than in the
// pass before, so a group that waits for days does not fill the log. identity gives the
// key that before has for a group.
func logGroupChanges(before map[string]groupResult, now []groupResult, identity func(GroupSpec) string) {
	for i := range now {
		result := &now[i]
		last := before[identity(result.spec)]
		if result.err == nil {
			if last.err != nil {
				logger().Info("vrrp: the group that waited runs",
					"interface", result.spec.Interface, "unit", result.spec.Unit,
					"family", result.spec.Family, "group", result.spec.Name, "vrid", result.spec.VRID)
			}
			continue
		}
		if errors.Is(result.err, errCommitOpen) {
			continue // The next pass answers for it.
		}
		if errors.Is(result.err, errStopping) {
			continue
		}
		if last.err != nil {
			if last.err.Error() == result.err.Error() {
				continue
			}
		}
		logger().Warn(result.outcome.message(), "code", codeVRRPGroupWaiting,
			"interface", result.spec.Interface, "unit", result.spec.Unit,
			"family", result.spec.Family, "group", result.spec.Name, "vrid", result.spec.VRID,
			"device", result.spec.ParentDevice, "error", result.err)
	}
}

// logSetChange writes message for a failure that no group carries, when it is another than
// in the pass before.
func logSetChange(message string, before, now error) {
	if now == nil {
		return
	}
	if errors.Is(now, errCommitOpen) {
		return
	}
	if errors.Is(now, errStopping) {
		return
	}
	if before != nil {
		if before.Error() == now.Error() {
			return
		}
	}
	logger().Warn(message, "code", codeVRRPGroupWaiting, "error", now)
}

// cardMissing reports whether the group of r waits because its interface has no network card.
// A card that could not be read, or that two devices answer for, is not such a case: the read
// can answer the next time, so the group is tried again after a delay.
func (r *groupResult) cardMissing() bool {
	return r.outcome == groupHasNoCard && errors.Is(r.err, iface.ErrInterfaceNotFound)
}

// cardsMoved reports whether an accepted group belongs on another device than at the last
// pass. While a commit is open it answers false, because the end of that commit asks for a
// pass anyway.
func (k *groupKeeper) cardsMoved() bool {
	k.mu.Lock()
	open, cfg := len(k.open) > 0, k.accepted
	k.mu.Unlock()
	return !open && k.host.cardsMoved(cfg.backend, cfg.specs)
}

// runsDriver reports whether a registered Driver runs the accepted groups.
func (k *groupKeeper) runsDriver() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return usesDriver(k.accepted.backend)
}

// cardNames answers the names whose link events can change where an accepted group runs.
func (k *groupKeeper) cardNames() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return groupCards(k.accepted.specs)
}

// owesRetry reports whether the last pass left something undone that time can cure. An
// open commit is not such a thing: its end wakes the worker. A missing network card is not
// one either: its event does, or the slow tick when that event was lost.
func (k *groupKeeper) owesRetry() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.open) > 0 {
		return false
	}
	if k.setErr != nil {
		return true
	}
	if k.passErr != nil {
		return true
	}
	if len(k.removed) > 0 {
		return true
	}
	for key := range k.results {
		result := k.results[key]
		if result.err == nil {
			continue
		}
		if !result.cardMissing() {
			return true
		}
	}
	return false
}

// settled reports whether no commit is open and the worker applied the accepted groups.
func (k *groupKeeper) settled() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.open) == 0 && k.passesAsked == k.passesDone
}

// commitWait says whether the accepted groups wait for the end of a commit.
type commitWait uint8

const (
	commitWaitUnspecified commitWait = iota
	commitWaitNone                   // No commit is open.
	commitWaitOpen                   // A commit has not ended.
	commitWaitUndone                 // A commit was refused, and Ze has not put everything back.
)

// waitingGroup is one group that Ze has not brought to what the configuration says. Its
// err is nil when no pass has reached the group yet.
type waitingGroup struct {
	spec GroupSpec
	err  error
	// cardMissing is set when the interface of the group has no network card.
	cardMissing bool
}

// groupStatus is what the finding for a waiting group is made of.
type groupStatus struct {
	commit commitWait
	// waiting holds accepted groups that do not run as the configuration says.
	waiting []waitingGroup
	// removed holds groups that the configuration no longer has and that can still serve.
	removed []waitingGroup
	// setErr is the failure that no group of the two lists carries.
	setErr error
}

// status answers which accepted groups wait, in the order of the configuration, and which
// removed groups can still serve.
func (k *groupKeeper) status() groupStatus {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := groupStatus{commit: commitWaitNone}
	for _, commit := range k.open {
		if commit.undone {
			out.commit = commitWaitUndone
			break
		}
		out.commit = commitWaitOpen
	}
	for i := range k.accepted.specs {
		spec := k.accepted.specs[i]
		result, known := k.results[spec.Key()]
		if known {
			if result.err == nil {
				continue
			}
		}
		out.waiting = append(out.waiting, waitingGroup{spec: spec, err: result.err, cardMissing: result.cardMissing()})
	}
	for i := range k.removed {
		out.removed = append(out.removed, waitingGroup{spec: k.removed[i].spec, err: k.removed[i].err})
	}
	out.setErr = k.setErr
	return out
}
