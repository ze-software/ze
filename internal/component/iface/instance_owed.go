// Design: docs/architecture/iface/management.md -- a member whose device comes after the commit
// Related: instance_config.go -- instanceMembers, which says what is in which instance
// Related: instance_place.go -- placeInterfaces, which leaves an owed member out
// Related: instance_taken.go -- lowerTaken, for a member that leaves its instance later
// Related: static_ipv6.go -- the repair of lost IPv6 addresses, which waits for the same thing
// Related: register.go -- the events, the list of each second and the worker that call this

package iface

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// arrivalRetryMin and arrivalRetryMax bound the wait before Ze tries a device again that
	// it could not place. Each attempt logs, so they also bound the log.
	arrivalRetryMin = 5 * time.Second
	arrivalRetryMax = time.Minute

	// arrivalReportWindow is how often one interface is reported at most.
	arrivalReportWindow = time.Minute

	fixArrival = "ze show doctor"

	// sectionReload stands for a reload that applies whole sections. Its apply carries no
	// transaction ID.
	sectionReload = ""
)

// openReloads holds the reloads that changed an interface and are not complete, the oldest
// first. NOT safe for concurrent use.
type openReloads struct{ ids []string }

func (r *openReloads) open(id string) bool {
	wasEmpty := len(r.ids) == 0
	if !slices.Contains(r.ids, id) {
		r.ids = append(r.ids, id)
	}
	return wasEmpty && len(r.ids) > 0
}

// complete ends the reload id and reports whether this call closed the last
// open reload. An accepted one also ends each reload before it, because it was
// built on their result: one whose completion got lost does not stay open for
// good. A section reload ends with any completion. It is one apply, so nothing
// can come between its parts.
func (r *openReloads) complete(id string, accepted bool) bool {
	wasOpen := len(r.ids) > 0
	at := slices.Index(r.ids, id)
	switch {
	case at < 0:
	case accepted:
		r.ids = slices.Delete(r.ids, 0, at+1)
	default:
		r.ids = slices.Delete(r.ids, at, at+1)
	}
	r.ids = slices.DeleteFunc(r.ids, func(open string) bool { return open == sectionReload })
	return wasOpen && len(r.ids) == 0
}

func (r *openReloads) any() bool { return len(r.ids) > 0 }

// linkTable is one interface listing by name and by index.
type linkTable struct {
	byName  map[string]*InterfaceInfo
	byIndex map[int]*InterfaceInfo
}

func newLinkTable(infos []InterfaceInfo) linkTable {
	links := linkTable{
		byName:  make(map[string]*InterfaceInfo, len(infos)),
		byIndex: make(map[int]*InterfaceInfo, len(infos)),
	}
	for i := range infos {
		links.byName[infos[i].Name] = &infos[i]
		links.byIndex[infos[i].Index] = &infos[i]
	}
	return links
}

// vrfOf answers the name of the VRF device that link is in, and false when it is in none.
func (t *linkTable) vrfOf(link *InterfaceInfo) (string, bool) {
	master, found := t.byIndex[link.MasterIndex]
	if !found {
		return "", false
	}
	if master.Type != linkTypeVRF {
		return "", false
	}
	return master.Name, true
}

// isIn reports whether link is in the VRF device of instance.
func (t *linkTable) isIn(link *InterfaceInfo, instance string) bool {
	vrf, inVRF := t.vrfOf(link)
	return inVRF && vrf == instance
}

// strayMembers answers the devices of infos that cfg puts in a named network instance and
// that are not in it. Such a device MUST NOT get an address: it would be one of the default
// instance. With no named instance it answers nil.
func (cfg *ifaceConfig) strayMembers(infos []InterfaceInfo) map[string]bool {
	if !cfg.hasInstances() {
		return nil
	}
	links := newLinkTable(infos)
	stray := make(map[string]bool)
	members := cfg.instanceMembers(cfg.bindDevices(infos))
	for i := range members {
		link, present := links.byName[members[i].Device]
		if present && !links.isIn(link, members[i].Instance) {
			stray[link.Name] = true
		}
	}
	return stray
}

// strayMembersFor answers the devices of infos that cfg puts in a named network
// instance and that are not yet placed in it on b (via TableInstanceBackend
// interface table bindings when implemented, otherwise Linux VRF masters).
func (cfg *ifaceConfig) strayMembersFor(b Backend, infos []InterfaceInfo) map[string]bool {
	if !cfg.hasInstances() {
		return nil
	}
	if tb, ok := b.(TableInstanceBackend); ok {
		bindings, err := tb.ListInterfaceTableBindings()
		members := cfg.instanceMembers(cfg.bindDevices(infos))
		stray := make(map[string]bool)
		if err != nil {
			for i := range members {
				if members[i].Device != "" {
					stray[members[i].Device] = true
				}
			}
			return stray
		}
		byName := make(map[string]InterfaceTableBinding, len(bindings))
		for i := range bindings {
			byName[bindings[i].Name] = bindings[i]
		}
		for i := range members {
			if members[i].Device == "" {
				continue
			}
			bind, present := byName[members[i].Device]
			if !present || bind.Table4 != members[i].Table || bind.Table6 != members[i].Table {
				stray[members[i].Device] = true
			}
		}
		return stray
	}
	return cfg.strayMembers(infos)
}

// cameSince reports whether a network card that placeInterfaces missed in this apply is
// there by now. The apply would set it up in the default instance, so it has to join first.
func cameSince(unplaced []unplacedMember, devices map[string]string) bool {
	return slices.ContainsFunc(unplaced, func(m unplacedMember) bool {
		return m.Reason == unplacedOwed && devices[m.Name] != ""
	})
}

// vlanParents answers the device under each VLAN device of cfg.
func (cfg *ifaceConfig) vlanParents(devices map[string]string) map[string]string {
	parents := make(map[string]string)
	entries := allIfaceEntries(cfg)
	for i := range entries {
		device, bound := deviceFor(devices, entries[i].Name)
		if !bound {
			continue
		}
		for j := range entries[i].Units {
			if u := &entries[i].Units[j]; u.VLANID > 0 {
				parents[unitOSName(device, u)] = device
			}
		}
	}
	return parents
}

// mayTake reports whether a new device of this name can be a member of a named instance, or
// the parent of one. It reads the config only, so an event handler can ask it. A selector by
// MAC address can take any device.
func (cfg *ifaceConfig) mayTake(device string) bool {
	if !cfg.hasInstances() {
		return false
	}
	for i := range cfg.Ethernet {
		if cfg.Ethernet[i].MatchMAC != "" {
			return true
		}
		if cfg.Ethernet[i].OSName == device {
			return true
		}
	}
	for _, instance := range cfg.Instances.Named() {
		for _, name := range instance.Interfaces {
			unit, found := strings.CutPrefix(name, device)
			if found && (unit == "" || unit[0] == '.') {
				return true
			}
		}
	}
	return false
}

// memberSight is the device a member was seen with: its kernel index, and that of the device
// under it for a VLAN. The kernel gives a device that comes back a new index.
type memberSight struct {
	name          string
	index, parent int
}

// arrival is a member whose device is new.
type arrival struct {
	member instanceMember
	sight  memberSight
	// stray says that the device is there, outside its instance, and down that it is in its
	// instance and was left down.
	stray, down bool
}

// failedArrivals is the last attempt that failed. The same devices wait until retryAt. A new
// device or a new config does not.
type failedArrivals struct {
	cfg     *ifaceConfig
	sights  []memberSight
	delay   time.Duration
	retryAt time.Time
}

// memberKeeper puts each owed member in its network instance once its device is there, by
// applying the running config again. It acts once for each device: a member that somebody
// takes out of its instance keeps its index. It is set down, and stays out until the next
// commit or until somebody puts it back. One that a commit left out because its undo failed is
// put back.
//
// tick runs for the interface list of each second, and created for each new device. Both
// only wake the one worker, which MUST be the only caller of place. No call does anything
// from the first change of a reload until the reload is complete.
//
// Every field but wake and running is guarded by operations.
type memberKeeper struct {
	// operations is the lock that every apply and every undo of the interfaces holds.
	operations *sync.Mutex
	running    *atomic.Pointer[ifaceConfig]
	// wake is never closed, so an event can still come while the worker stops.
	wake chan struct{}
	// kernel answers the backend that can hold an instance.
	kernel func() (Backend, error)
	// follow starts what a commit starts after its apply. It runs with operations held.
	follow func(*ifaceConfig)
	now    func() time.Time

	reloads openReloads
	seen    map[string]memberSight
	failed  failedArrivals
	// undone is true after a reload that was undone, while a member is outside its instance.
	undone bool
	// taken holds the members that lowerTaken set down. One that is back in its instance goes
	// up again.
	taken map[string]bool
}

// completed ends the reload id and reports whether this closed the last open
// reload. The undo of one that is not accepted can have failed to put a member
// back.
func (k *memberKeeper) completed(id string, accepted bool) bool {
	ended := k.reloads.complete(id, accepted)
	k.undone = !accepted
	return ended
}

// hold takes the lock unless a reload is open or has the lock. It never waits: the list of
// the next second asks again.
func (k *memberKeeper) hold() bool {
	if !k.operations.TryLock() {
		return false
	}
	if k.reloads.any() {
		k.operations.Unlock()
		return false
	}
	return true
}

// tick repairs lost IPv6 addresses, sets down a member that was taken out, and wakes the worker
// for a member whose device is new.
func (k *memberKeeper) tick(infos []InterfaceInfo) {
	if !k.hold() {
		return
	}
	defer k.operations.Unlock()
	b, err := k.kernel()
	if err != nil {
		return // Another backend holds no instance, and loses no IPv6 address.
	}
	cfg := k.running.Load()
	restoreStaticIPv6(cfg, b, infos)
	k.lowerTaken(cfg, b, infos)
	if len(k.due(cfg, infos)) > 0 {
		nonBlockingNotify(k.wake)
	}
}

// created wakes the worker for a device that can be one of an owed member. It takes no lock,
// because the netlink monitor waits for it.
func (k *memberKeeper) created(device string) {
	if k.running.Load().mayTake(device) {
		nonBlockingNotify(k.wake)
	}
}

// place puts the members whose device is new in their instances.
func (k *memberKeeper) place() {
	if !k.hold() {
		return
	}
	defer k.operations.Unlock()
	cfg := k.running.Load()
	if !cfg.hasInstances() {
		return
	}
	b, err := k.kernel()
	if err != nil {
		return // Another backend holds no instance.
	}
	infos, err := b.ListInterfaces()
	if err != nil {
		reportArrival("interfaces", "Ze could not look for the new interfaces of the network instances: ", err)
		return
	}
	arrivals := k.due(cfg, infos)
	if len(arrivals) == 0 {
		return
	}
	if err := placeArrivals(cfg, b, arrivals); err != nil {
		k.postpone(cfg, arrivals)
		for i := range arrivals {
			member := &arrivals[i].member
			var problem textbuf.Buffer
			problem.Str("Interface ").Quoted(member.Name).Str(" has a new device, and Ze could not bring it up in network instance ").
				Quoted(member.Instance).Str(". Its packets go nowhere until then: ")
			reportArrival(member.Name, problem.String(), err)
		}
		return
	}
	k.failed = failedArrivals{}
	for i := range arrivals {
		k.seen[arrivals[i].sight.name] = arrivals[i].sight
		delete(k.taken, arrivals[i].sight.name)
		loggerPtr.Load().Info("interface: the device of the interface came, and is in its network instance",
			"iface", arrivals[i].member.Name, "instance", arrivals[i].member.Instance)
	}
	k.follow(cfg)
}

// reportArrival reports a failure once in each arrivalReportWindow.
func reportArrival(subject, problem string, err error) {
	message := report.FitMessage(problem + err.Error())
	if report.RaiseErrorFixOnce(reportSourceIface, codeDoctorInstanceMember, subject, message, fixArrival, arrivalReportWindow) {
		loggerPtr.Load().Warn("interface: a new device is not in its network instance, and Ze tries again",
			"iface", subject, "problem", message, "code", codeDoctorInstanceMember, "fix", fixArrival)
	}
}

// due answers the arrivals of infos that do not wait after a failure.
func (k *memberKeeper) due(cfg *ifaceConfig, infos []InterfaceInfo) []arrival {
	if !cfg.hasInstances() {
		k.seen, k.failed, k.undone, k.taken = nil, failedArrivals{}, false, nil
		return nil
	}
	arrivals := k.arrivals(cfg, infos)
	if k.isRepeat(cfg, arrivals) && k.now().Before(k.failed.retryAt) {
		return nil
	}
	return arrivals
}

func (k *memberKeeper) isRepeat(cfg *ifaceConfig, arrivals []arrival) bool {
	return k.failed.cfg == cfg && slices.Equal(k.failed.sights, sightsOf(arrivals))
}

func sightsOf(arrivals []arrival) []memberSight {
	sights := make([]memberSight, 0, len(arrivals))
	for i := range arrivals {
		sights = append(sights, arrivals[i].sight)
	}
	return sights
}

// postpone doubles the wait of devices that failed before.
func (k *memberKeeper) postpone(cfg *ifaceConfig, arrivals []arrival) {
	delay := arrivalRetryMin
	if k.isRepeat(cfg, arrivals) {
		delay = min(2*k.failed.delay, arrivalRetryMax)
	}
	k.failed = failedArrivals{cfg: cfg, sights: sightsOf(arrivals), delay: delay, retryAt: k.now().Add(delay)}
}

// arrivals answers the members whose device is new and needs the apply. It remembers the
// device of each member that needs nothing.
func (k *memberKeeper) arrivals(cfg *ifaceConfig, infos []InterfaceInfo) []arrival {
	devices := cfg.bindDevices(infos)
	links, parents := newLinkTable(infos), cfg.vlanParents(devices)
	members := cfg.instanceMembers(devices)
	seen := make(map[string]memberSight, len(members))
	var arrivals []arrival
	anyStray := false
	for i := range members {
		member := &members[i]
		if cfg.isPPPoEClient(member.Name) {
			continue // The session puts its own device in the instance.
		}
		before, wasSeen := k.seen[member.Name]
		if wasSeen {
			seen[member.Name] = before
		}
		sight := memberSight{name: member.Name}
		parent, hasParent := links.byName[parents[member.Device]]
		if hasParent {
			sight.parent = parent.Index
		}
		link, present := links.byName[member.Device]
		if !present {
			if !hasParent {
				continue
			}
			// Ze makes the VLAN once, over a new parent.
			if !member.Disabled && before.parent != parent.Index {
				arrivals = append(arrivals, arrival{member: *member, sight: sight})
			}
			continue
		}
		sight.index = link.Index
		inInstance := links.isIn(link, member.Instance)
		known := before.index == link.Index
		if known && !inInstance && !k.undone {
			continue
		}
		if known && inInstance && !k.taken[member.Name] {
			continue
		}
		if inInstance {
			// An apply that the device came in the middle of can have left it down, and so can
			// one that ended before its last step. A VLAN over a parent that is down waits for
			// that one.
			follows := hasParent && parent.AdminState != AdminStateUp
			if !follows && !member.Disabled && link.AdminState == AdminStateDown {
				arrivals = append(arrivals, arrival{member: *member, sight: sight, down: true})
				continue
			}
			seen[member.Name] = sight
			delete(k.taken, member.Name)
			continue
		}
		if _, inVRF := links.vrfOf(link); !inVRF && link.MasterIndex != 0 {
			continue // A port of a bridge or a bond has its one master.
		}
		arrivals = append(arrivals, arrival{member: *member, sight: sight, stray: true})
		anyStray = true
	}
	k.seen, k.undone = seen, k.undone && anyStray
	return arrivals
}

func (cfg *ifaceConfig) isPPPoEClient(name string) bool {
	return slices.ContainsFunc(cfg.PPPoEClient, func(c pppoeClientEntry) bool { return c.Name == name })
}

// placeArrivals applies cfg again, which it already runs. A stray device is down before, so
// neither the apply nor its undo has it up in the default instance, and it stays down when
// the apply fails.
func placeArrivals(cfg *ifaceConfig, b Backend, arrivals []arrival) error {
	if err := lowerStray(b, arrivals); err != nil {
		return err
	}
	if errs := applyAndPublish(cfg, cfg, b); len(errs) > 0 {
		return errors.Join(errors.Join(errs...), lowerStray(b, arrivals))
	}
	for i := range arrivals {
		if !arrivals[i].stray && !arrivals[i].down {
			continue
		}
		if arrivals[i].member.Disabled {
			continue
		}
		// The apply sets up an interface, and leaves a VLAN that is there as it is.
		if err := setAdmin(b, arrivals[i].member.Device, AdminStateUp, b.SetAdminUp); err != nil {
			return err
		}
	}
	return nil
}

func lowerStray(b Backend, arrivals []arrival) error {
	var errs []error
	for i := range arrivals {
		if arrivals[i].stray {
			errs = append(errs, setAdmin(b, arrivals[i].member.Device, AdminStateDown, b.SetAdminDown))
		}
	}
	return errors.Join(errs...)
}

// setAdmin calls write unless device has the state. A device that is gone is no failure.
func setAdmin(b Backend, device string, state AdminState, write func(string) error) error {
	link, err := b.GetLink(device)
	if errors.Is(err, ErrInterfaceNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if link.AdminState == state {
		return nil
	}
	if err := write(device); err != nil {
		if _, readErr := b.GetLink(device); errors.Is(readErr, ErrInterfaceNotFound) {
			return nil
		}
		return err
	}
	return nil
}
