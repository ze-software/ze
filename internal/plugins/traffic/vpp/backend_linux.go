// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- VPP traffic backend
// Related: ops.go -- vppOps interface consumed by applyWithOps / applyAll / applyInterface / reconcileRemovals
// Related: classify_linux.go -- the classify half of applyInterface and reconcileRemovals
// Related: answer_linux.go -- which errors say that VPP did not answer
// Related: restored_linux.go -- what a VPP restart does to this backend

//go:build linux

package trafficvpp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/policer"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/traffic"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/component/vpp/incarnation"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// errPreviousDeleted reports a removal that failed after it deleted a table or
// policer of the previous config, which no undo step can put back.
var errPreviousDeleted = errors.New("part of the previous config is already deleted")

// backend implements traffic.Backend on top of VPP's binary API.
//
// HTB and TBF classes bind either to interface output or, with steering
// filters, to the policer-classify pipeline. The verifier rejects unsupported
// qdiscs and ambiguous multi-class steering.
//
// Apply acquires a fresh api.Channel per call (spec Decision 3) and
// tears it down before returning; no channel is held across calls.
// Cross-Apply state: the (iface -> name -> policer index) set currently
// bound to interface output, and the (iface -> qdisc type) map so
// ListQdiscs reports what was actually configured. The next Apply
// diffs against the policer set to remove policers that the new
// desired no longer references.
type backend struct {
	mu sync.Mutex

	// connector is the accessor func used at Apply time. The connector
	// may be unavailable when LoadBackend runs (if VPP starts after
	// traffic), so we capture the accessor and resolve lazily.
	connector func() *vppcomp.Connector

	// interfaceOutputPolicers maps ifaceName -> (policer name -> policer
	// index). PolicerDel takes the index, and the name confirms that the index
	// is still Ze's. PolicerOutput takes the name.
	interfaceOutputPolicers map[string]map[string]uint32

	// interfaceOutputIndex maps ifaceName -> the VPP index those policers were
	// bound at. An interface that is deleted and made again can come back with
	// another index, and VPP took the policer off with the old one.
	interfaceOutputIndex map[string]interface_types.InterfaceIndex

	// interfaceQdiscTypes records the qdisc type configured per
	// interface so ListQdiscs reports the correct type. Populated
	// alongside interfaceOutputPolicers at the end of a successful Apply.
	interfaceQdiscTypes map[string]traffic.QdiscType

	// interfaceClassifyBindings records, per interface, the classify tables
	// bound to its policer-classify feature for a class with protocol
	// filters. VPP classify tables are anonymous, so this in-memory tracker
	// is the only handle to unbind + delete them on a later Apply (see
	// classify_linux.go). Absent key == no classify pipeline on that iface.
	interfaceClassifyBindings map[string]classifyBinding

	// leftClassifySlots holds the classify tables still in the slot of an
	// interface that is gone from VPP (releaseClassifyTables).
	leftClassifySlots map[interface_types.InterfaceIndex]classifyBinding

	// process is the VPP process the maps above describe
	// (forgetRestartedProcess).
	process incarnation.Tracker

	// restored applies the traffic control again after a VPP restart. Nil when
	// the process has no EventBus, as in a unit test.
	restored *iface.RestoreFollower

	connectedFn func() bool

	orphanMu             sync.Mutex
	orphanPolicers       []string
	orphanClassifyTables []uint32
}

// newBackend is the factory registered with traffic.RegisterBackend("vpp").
// Captures the live accessor for the VPP component; the connector itself
// is resolved at each Apply so late VPP startup is tolerated.
func newBackend() (traffic.Backend, error) {
	b := &backend{
		connector:                 vppcomp.GetActiveConnector,
		interfaceOutputPolicers:   make(map[string]map[string]uint32),
		interfaceQdiscTypes:       make(map[string]traffic.QdiscType),
		interfaceClassifyBindings: make(map[string]classifyBinding),
		restored:                  followRestoredInterfaces(),
	}
	activeTrafficVPP.Store(b)
	return b, nil
}

func (b *backend) isConnected() bool {
	if b.connectedFn != nil {
		return b.connectedFn()
	}
	if b.connector == nil {
		return false
	}
	conn := b.connector()
	if conn == nil {
		return false
	}
	return conn.IsConnected()
}

func (b *backend) setOrphanState(policers []string, tables []uint32) {
	if b == nil {
		return
	}
	sortedPols := slices.Clone(policers)
	slices.Sort(sortedPols)
	sortedTables := slices.Clone(tables)
	slices.Sort(sortedTables)
	b.orphanMu.Lock()
	b.orphanPolicers = sortedPols
	b.orphanClassifyTables = sortedTables
	b.orphanMu.Unlock()
}

func (b *backend) orphanStateSnapshot() ([]string, []uint32) {
	// refuse-by-default: guards checkTrafficVPPOrphan -- nil backend holds no orphan state
	if b == nil {
		return nil, nil
	}
	b.orphanMu.Lock()
	pols := slices.Clone(b.orphanPolicers)
	tbls := slices.Clone(b.orphanClassifyTables)
	b.orphanMu.Unlock()
	return pols, tbls
}

// Apply reconciles VPP's policer state to match desired InterfaceQoS.
// On an apply error, the backend MUST undo new resources, restore read-back
// configurations of updated policers and bind again what the removal released.
// When it cannot confirm that the previous config is back, the error wraps
// sdk.ErrRunningConfigLost and the caller MUST apply the previous config again
// (undoApply). Startup cleanup has no undo, so a failure after it is such a case.
//
// When VPP is not connected at the start of Apply (before anything is sent),
// Apply answers traffic.ErrBackendNotReady immediately with no wait (also marked
// with traffic.ErrDataplaneUnreachable so a commit that leaves this backend is
// not held by it).
//
// ctx is propagated from the traffic component's plugin lifecycle so caller
// deadlines and cancellations bound the binary-API channel round-trips.
func (b *backend) Apply(ctx context.Context, desired map[string]traffic.InterfaceQoS) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return unreached(ctx, fmt.Errorf("traffic-vpp: %w", err))
	}
	if b.connector == nil {
		return unreached(ctx, fmt.Errorf("traffic-vpp: %w", traffic.ErrBackendNotReady))
	}
	conn := b.connector()
	if conn == nil {
		return unreached(ctx, fmt.Errorf("traffic-vpp: %w", traffic.ErrBackendNotReady))
	}
	if !conn.IsConnected() {
		return unreached(ctx, fmt.Errorf("traffic-vpp: %w", traffic.ErrBackendNotReady))
	}
	if err := b.forgetRestartedProcess(conn); err != nil {
		return fmt.Errorf("traffic-vpp: %w", err)
	}

	ch, err := conn.NewChannel()
	if err != nil {
		if !conn.IsConnected() {
			return unreached(ctx, fmt.Errorf("traffic-vpp: %w: %w", traffic.ErrBackendNotReady, err))
		}
		return unreached(ctx, fmt.Errorf("traffic-vpp: new channel: %w", err))
	}
	// ch.Close on GoVPP is a void method (no error return), so nothing
	// to log here. Kept documented so a future GoVPP version bump that
	// gains an error return is a compile-time signal to decide how to
	// handle it (propagate vs warn-only via logger()).
	defer ch.Close()
	return b.applyOnChannel(ctx, ch, desired)
}

// applyOnChannel is Apply once VPP is connected: it runs the pipeline on ch, held
// to the deadline of ctx. The caller MUST hold b.mu, and closes ch.
func (b *backend) applyOnChannel(ctx context.Context, ch api.Channel, desired map[string]traffic.InterfaceQoS) error {
	// newGovppOps binds the reply deadline to the channel before the first
	// request goes out. govpp leaves a new channel on core.DefaultReplyTimeout,
	// which is 0 and means "wait forever", and a pooled one carries whatever
	// its previous owner set (timeout_linux.go).
	err := b.applyWithOps(newGovppOps(boundByDeadline(ctx, ch)), desired)
	if noAnswer(err) {
		return unreached(ctx, err)
	}
	return err
}

// applyWithOps runs the Apply pipeline against a vppOps seam. Split from Apply
// so unit tests can inject a scripted fakeOps without touching the ctx /
// connector / channel lifecycle logic.
//
// Called with b.mu held.
func (b *backend) applyWithOps(ops vppOps, desired map[string]traffic.InterfaceQoS) error {
	for _, qos := range desired {
		if qos.Qdisc.RateBps != 0 {
			return errRootRateNotSupportedByBackend
		}
		// The verifier rejects an ingress policer. Refuse it here too, before VPP
		// is changed: a programmatic caller (the l2tp shaper) reaches Apply
		// without passing through OnConfigVerify, and programming the egress half
		// alone would leave the subscriber's upload rate stored, shown and
		// unenforced.
		if qos.Egress.Set() {
			return errEgressPolicerNotSupportedByBackend
		}
		if qos.Ingress.Set() {
			return errIngressPolicerNotSupportedByBackend
		}
	}
	nameIndex, err := ops.dumpInterfaces()
	if err != nil {
		return fmt.Errorf("traffic-vpp: %w", err)
	}
	emptied, orphanPols, orphanTbls, err := b.cleanupStartupOrphans(ops, nameIndex)
	if err != nil {
		b.setOrphanState(orphanPols, orphanTbls)
		return b.undoApply(err, nil, emptied)
	}

	newOutputPolicers := make(map[string]map[string]uint32)
	newQdiscTypes := make(map[string]traffic.QdiscType, len(desired))
	newClassifyBindings := make(map[string]classifyBinding)
	var undo []func() error
	if err := b.applyAll(ops, nameIndex, desired, newOutputPolicers, newQdiscTypes, newClassifyBindings, &undo); err != nil {
		return b.undoApply(err, undo, emptied)
	}
	left, orphanPols, orphanTbls, err := b.reconcileRemovals(ops, nameIndex, newOutputPolicers, newClassifyBindings, &undo)
	if err != nil {
		b.setOrphanState(orphanPols, orphanTbls)
		return b.undoApply(fmt.Errorf("remove the previous classes: %w", err), undo, emptied)
	}

	b.leftClassifySlots = left
	b.interfaceOutputIndex = make(map[string]interface_types.InterfaceIndex, len(newOutputPolicers))
	for ifaceName := range newOutputPolicers {
		b.interfaceOutputIndex[ifaceName] = nameIndex[ifaceName]
	}
	b.interfaceOutputPolicers = newOutputPolicers
	b.interfaceQdiscTypes = newQdiscTypes
	b.interfaceClassifyBindings = newClassifyBindings
	b.setOrphanState(nil, leftClassifyTableIDs(left))
	return nil
}

// undoApply puts back what VPP held before a failed Apply, and answers the error
// Apply returns. The component journal records its undo only after Apply
// succeeds, so this backend MUST recover its own partial work.
//
// The previous config is not known to be back when an undo step fails, when a
// request may have been carried out although it failed, when the removal already
// deleted a part of it, or when emptied says the startup cleanup took it out. The
// trackers are then forgotten, so the next Apply asks VPP what is left and
// removes it. The error wraps sdk.ErrRunningConfigLost, so the transaction
// rollback gives that next Apply the previous config.
//
// Called with b.mu held.
func (b *backend) undoApply(cause error, undo []func() error, emptied bool) error {
	known := !emptied
	if mayHaveTakenEffect(cause) {
		known = false
	}
	if errors.Is(cause, errPreviousDeleted) {
		known = false
	}
	cause = fmt.Errorf("traffic-vpp: %w", cause)
	for _, step := range slices.Backward(undo) {
		if err := step(); err != nil {
			// The later steps delete tables and policers, and VPP deletes one
			// that a packet can still reach.
			cause = fmt.Errorf("%w; rollback: %w", cause, err)
			known = false
			break
		}
	}
	if known {
		return cause
	}
	b.forgetApplied()
	return sdk.RunningConfigLost(cause,
		"backend vpp could not apply the traffic control config, and could not confirm that VPP holds the one that ran before",
		"correct what the error above names")
}

// cleanupStartupOrphans reconciles names left by a previous Ze process, and
// answers whether it changed anything in VPP.
// PolicerDetails has no index, even for PolicerDumpV2. Delete confirmed owned
// names before recreating desired policers to recover their real indices:
// PolicerAddDel is create/delete, NOT upsert. This introduces an unpoliced
// startup interval and occurs before the apply undo list.
//
// Classify tables have no name. Their sessions carry Ze's tag, so they are
// found and removed first: their sessions name the policers deleted here.
//
// The encoded interface is exclusively managed by Ze. VPP 26.06 unbind clears
// its output slot regardless of which policer a concurrent writer put there.
// Unrelated names and unrelated interfaces are not touched.
//
// Called with b.mu held.
func (b *backend) cleanupStartupOrphans(
	ops vppOps,
	nameIndex map[string]interface_types.InterfaceIndex,
) (bool, []string, []uint32, error) {
	if len(b.interfaceOutputPolicers) != 0 {
		return false, nil, nil, nil
	}
	if len(b.interfaceClassifyBindings) != 0 {
		return false, nil, nil, nil
	}
	if len(b.leftClassifySlots) != 0 {
		return false, nil, nil, nil
	}
	tables, err := ops.steerTables()
	if err != nil {
		return false, nil, nil, err
	}
	changed := len(tables) != 0
	if remainingTables, err := removeOrphanTables(ops, nameIndex, tables); err != nil {
		return changed, nil, remainingTables, err
	}
	existing, err := ops.dumpPolicers()
	if err != nil {
		return changed, nil, nil, fmt.Errorf("dump policers: %w", err)
	}
	for idx, name := range existing {
		ifaceName, owned := ifaceNameFromPolicerName(name)
		if !owned {
			continue
		}
		changed = true
		if swIfIndex, present := nameIndex[ifaceName]; present {
			if err := ops.policerOutputRelease(name, swIfIndex); err != nil {
				return changed, remainingOwnedPolicers(existing[idx:]), nil, fmt.Errorf("unbind startup policer %q: %w", name, err)
			}
		}
		if err := ops.policerDeleteByName(name); err != nil {
			return changed, remainingOwnedPolicers(existing[idx:]), nil, fmt.Errorf("delete startup policer %q: %w", name, err)
		}
	}
	return changed, nil, nil, nil
}

func remainingOwnedPolicers(names []string) []string {
	var out []string
	for _, name := range names {
		if _, owned := ifaceNameFromPolicerName(name); owned {
			out = append(out, name)
		}
	}
	return out
}

func leftClassifyTableIDs(left map[interface_types.InterfaceIndex]classifyBinding) []uint32 {
	var ids []uint32
	for _, binding := range left {
		ids = append(ids, binding.ip4Tables...)
		ids = append(ids, binding.ip6Tables...)
	}
	return ids
}

// boundOutputAt reports whether the output policers Ze tracks for an interface
// were bound at this index. VPP writes the output slot of an index on an unbind
// without checking that the slot exists, so an unbind is sent only then.
// Called with b.mu held.
func (b *backend) boundOutputAt(ifaceName string, swIfIndex interface_types.InterfaceIndex) bool {
	bound, known := b.interfaceOutputIndex[ifaceName]
	if !known {
		return false
	}
	return bound == swIfIndex
}

// mayHaveTakenEffect reports whether VPP can have carried out a request that
// failed, in full or in part. After such an output bind the policer MUST NOT be
// deleted before the slot is released: VPP keeps the index of a deleted policer
// in the slot and reads it for every packet.
//
// core.ErrNotConnected is not such a failure: GoVPP answers it before it sends
// anything (processRequest).
func mayHaveTakenEffect(err error) bool {
	if errors.Is(err, errOutputHalfBound) {
		return true
	}
	if errors.Is(err, errOutputSlotStale) {
		return true
	}
	if errors.Is(err, core.ErrReplyTimeout) {
		return true
	}
	return connectionBroke(err)
}

func ifaceNameFromPolicerName(name string) (string, bool) {
	rest, ok := strings.CutPrefix(name, policerNamePrefix)
	if !ok {
		return "", false
	}
	separator := strings.LastIndexByte(rest, '/')
	if separator <= 0 {
		return "", false
	}
	if separator == len(rest)-1 {
		return "", false
	}
	ifaceName := rest[:separator]
	return ifaceName, true
}

// applyAll walks every interface in desired and programs its state.
// Returns the first interface-level error it encounters -- unlike the
// verifier which aggregates errors via errors.Join, this path has side
// effects in VPP so short-circuiting keeps the undo list manageable.
// The caller is responsible for running the undo list on error.
//
// Called with b.mu held.
func (b *backend) applyAll(
	ops vppOps,
	nameIndex map[string]interface_types.InterfaceIndex,
	desired map[string]traffic.InterfaceQoS,
	newOutputPolicers map[string]map[string]uint32,
	newQdiscTypes map[string]traffic.QdiscType,
	newClassifyBindings map[string]classifyBinding,
	undo *[]func() error,
) error {
	for ifaceName, qos := range desired {
		swIfIndex, ok := nameIndex[ifaceName]
		if !ok {
			return &traffic.MissingInterfaceError{Interface: ifaceName, Cause: fmt.Errorf("interface %q not present in vpp", ifaceName)}
		}
		if err := b.applyInterface(ops, ifaceName, swIfIndex, qos, newOutputPolicers, newQdiscTypes, newClassifyBindings, undo); err != nil {
			return fmt.Errorf("interface %q: %w", ifaceName, err)
		}
	}
	return nil
}

// applyInterface programs one interface's policers. CREATE undo deletes new
// resources; UPDATE undo restores the actual read-back configuration in place,
// without deleting an existing owned policer.
//
// UPDATE still replays `PolicerOutput(apply=true)`: VPP-side events can
// remove the output binding while leaving Ze's in-memory tracker intact.
// Rebinding on every successful Apply makes same-process reapply converge
// back to the desired state.
//
// Called with b.mu held.
func (b *backend) applyInterface(
	ops vppOps,
	ifaceName string,
	swIfIndex interface_types.InterfaceIndex,
	desired traffic.InterfaceQoS,
	newOutputPolicers map[string]map[string]uint32,
	newQdiscTypes map[string]traffic.QdiscType,
	newClassifyBindings map[string]classifyBinding,
	undo *[]func() error,
) error {
	qdisc := desired.Qdisc
	if qdisc.Type != traffic.QdiscHTB && qdisc.Type != traffic.QdiscTBF {
		// Verifier rejects every other qdisc type. Fail loudly here so a
		// verifier bypass (test harness, programmatic injection, future
		// refactor) does not silently leave the interface unconfigured.
		return fmt.Errorf("qdisc %s: not supported by backend vpp (verifier bypass?)", qdisc.Type)
	}
	// The verifier guarantees at least one class; a zero-class qdisc programs
	// nothing. Fail loudly on a verifier bypass rather than silently no-op.
	// Multi-class is supported: unfiltered classes bind to the egress
	// policer-output arc, filtered classes (protocol/dscp) steer through the
	// ingress policer-classify pipeline (built once per interface below).
	if len(qdisc.Classes) == 0 {
		return fmt.Errorf("qdisc %s: expected at least 1 class, got 0 (verifier bypass?)", qdisc.Type)
	}

	prevOutput := b.interfaceOutputPolicers[ifaceName]              // nil on first Apply
	prevClassify := b.interfaceClassifyBindings[ifaceName].policers // nil on first Apply
	thisOutputPolicers := make(map[string]uint32, len(qdisc.Classes))
	classifyPolicers := make(map[string]uint32)
	var steerings []classifySteer

	for _, cls := range qdisc.Classes {
		name := policerName(ifaceName, cls.Name)
		policerIdx, wasOutput := prevOutput[name]
		isUpdate := wasOutput
		if !wasOutput {
			policerIdx, isUpdate = prevClassify[name]
		}
		var prior policer.PolicerAddDel
		if isUpdate {
			var err error
			prior, isUpdate, err = ops.policerRead(name, policerIdx)
			if err != nil {
				return fmt.Errorf("class %q: %w", cls.Name, err)
			}
		}

		p, err := policerFromClass(cls, qdisc.Type)
		if err != nil {
			return fmt.Errorf("class %q: %w", cls.Name, err)
		}
		p.Name = name
		if isUpdate {
			err = ops.policerUpdate(policerIdx, &p)
		} else {
			policerIdx, err = ops.policerAddDel(&p)
		}
		if err != nil {
			return fmt.Errorf("class %q: %w", cls.Name, err)
		}
		if isUpdate {
			*undo = append(*undo, func() error {
				if err := ops.policerUpdate(policerIdx, &prior); err != nil {
					return fmt.Errorf("restore policer %q: %w", name, err)
				}
				return nil
			})
		} else {
			addedIdx := policerIdx
			*undo = append(*undo, func() error {
				return ops.policerDelete(name, addedIdx)
			})
		}

		if classSteers(cls) {
			// Filtered class: only matching traffic is policed, via the ingress
			// policer-classify pipeline. Its steerings are collected here and
			// programmed once per interface (after the class loop) so multiple
			// filtered classes share one table chain per family. The policer is
			// tracked in classifyPolicers (not thisOutputPolicers) so the output
			// reconcile never unbinds a feature that was never applied.
			// A session carries the index in 16 bits (vnet_classify_add_del_session).
			if policerIdx > math.MaxUint16 {
				return fmt.Errorf("class %q: VPP gave its policer index %d, and a classify session holds at most %d", cls.Name, policerIdx, math.MaxUint16)
			}
			classifyPolicers[name] = policerIdx
			steerings = append(steerings, collectClassSteerings(cls, policerIdx)...)
			continue
		}

		// Unfiltered class: bind on both CREATE and UPDATE. UPDATE rebinding
		// repairs the same-process case where VPP loses the output feature
		// binding between two Apply calls but Ze still tracks the policer.
		bindErr := ops.policerOutput(name, swIfIndex, true)
		// An interface that was made again can have another index. Nothing of the
		// previous config is bound there, so the undo leaves nothing there: the
		// tracker keeps the old index, and no later removal would unbind this one.
		boundHere := b.boundOutputAt(ifaceName, swIfIndex)
		needsOutputUndo := !wasOutput || !isUpdate || !boundHere
		if bindErr != nil {
			needsOutputUndo = needsOutputUndo && mayHaveTakenEffect(bindErr)
		}
		if needsOutputUndo {
			var previousName string
			// The verifier permits only one unfiltered class per interface.
			// A renamed class replaces that output slot, not a second binding.
			if boundHere {
				for oldName := range prevOutput {
					if oldName != name {
						previousName = oldName
					}
				}
			}
			*undo = append(*undo, func() error {
				if previousName != "" {
					return ops.policerOutput(previousName, swIfIndex, true)
				}
				if bindErr != nil {
					return ops.policerOutputRelease(name, swIfIndex)
				}
				return ops.policerOutput(name, swIfIndex, false)
			})
		}
		if bindErr != nil {
			return fmt.Errorf("class %q: %w", cls.Name, bindErr)
		}
		thisOutputPolicers[name] = policerIdx
	}

	// Program the classify pipeline once for all filtered classes on this
	// interface: fresh tables (anonymous, no upsert) chained per family and
	// bound to the interface policer-classify feature. The previous binding is
	// deleted by reconcileRemovals.
	if len(steerings) > 0 {
		if qdisc.DefaultClass != "" {
			defaultPolicer, configured := classifyPolicers[policerName(ifaceName, qdisc.DefaultClass)]
			if !configured {
				return fmt.Errorf("default-class %q does not name any configured class (verifier bypass?)", qdisc.DefaultClass)
			}
			steerings = append(steerings, defaultClassSteerings(defaultPolicer)...)
		}
		binding, err := applyInterfaceClassify(ops, ifaceName, swIfIndex, steerings, classifyPolicers, b.classifySlots()[swIfIndex], undo)
		if err != nil {
			return fmt.Errorf("interface %q classify: %w", ifaceName, err)
		}
		newClassifyBindings[ifaceName] = binding
		// VPP updates retain attachments. Migration MUST remove the old
		// output attachment without deleting the newly classified policer.
		for name := range prevOutput {
			if _, migrated := classifyPolicers[name]; !migrated {
				continue
			}
			if !b.boundOutputAt(ifaceName, swIfIndex) {
				continue
			}
			if err := ops.policerOutput(name, swIfIndex, false); err != nil {
				return fmt.Errorf("unbind migrated policer %q: %w", name, err)
			}
			*undo = append(*undo, func() error {
				return ops.policerOutput(name, swIfIndex, true)
			})
		}
	}

	newOutputPolicers[ifaceName] = thisOutputPolicers
	newQdiscTypes[ifaceName] = qdisc.Type
	return nil
}

// reconcileRemovals takes out of VPP what the previous Apply made and the new state
// does not keep. It runs after the new state is programmed.
//
// VPP deletes a table that a slot still holds and a policer that a slot or a
// session still names, and a packet then reads memory that was freed. So every
// slot is released first, then the tables go, and the policers last. A failure
// ends the removal and is returned, and undo then holds how to fill the released
// slots again. A table or policer that is deleted has no undo, so a failure after
// the first one wraps errPreviousDeleted. An object that VPP no longer holds is
// not a failure.
//
// It answers the classify slots of interfaces that are gone
// (releaseClassifyTables).
//
// Called with b.mu held.
func (b *backend) reconcileRemovals(
	ops vppOps,
	nameIndex map[string]interface_types.InterfaceIndex,
	newOutputPolicers map[string]map[string]uint32,
	newClassifyBindings map[string]classifyBinding,
	undo *[]func() error,
) (map[interface_types.InterfaceIndex]classifyBinding, []string, []uint32, error) {
	policers, err := b.releaseOutputs(ops, nameIndex, newOutputPolicers, newClassifyBindings, undo)
	if err != nil {
		return nil, nil, leftClassifyTableIDs(b.leftClassifySlots), err
	}
	left, tables, err := b.releaseClassifyTables(ops, nameIndex, newClassifyBindings, undo)
	if err != nil {
		return nil, nil, leftClassifyTableIDs(b.leftClassifySlots), err
	}
	maps.Copy(policers, b.staleClassifyPolicers(newClassifyBindings, newOutputPolicers))
	deleted := false
	refused := func(err error) error {
		if deleted {
			return fmt.Errorf("%w: %w", errPreviousDeleted, err)
		}
		return err
	}
	deletedTables := make(map[uint32]bool, len(tables))
	for _, table := range tables {
		_, err := ops.classifyAddDelTable(table, nil, classifySkipVectors, noTable, false)
		if alreadyGone(err) {
			logger().Info("traffic-vpp: VPP no longer holds a classify table of the previous config", "table", table)
			deletedTables[table] = true
			continue
		}
		if err != nil {
			orphanTbls := append(leftClassifyTableIDs(left), remainingTableIDs(tables, deletedTables)...)
			return nil, slices.Collect(maps.Keys(policers)), orphanTbls, refused(fmt.Errorf("delete classify table %d: %w", table, err))
		}
		deletedTables[table] = true
		deleted = true
	}
	deletedPolicers := make(map[string]bool, len(policers))
	for name, policerIdx := range policers {
		err := ops.policerDelete(name, policerIdx)
		if alreadyGone(err) {
			logger().Info("traffic-vpp: VPP no longer holds a policer of the previous config", "policer", name)
			deletedPolicers[name] = true
			continue
		}
		if err != nil {
			return nil, remainingPolicerMapNames(policers, deletedPolicers), leftClassifyTableIDs(left), refused(fmt.Errorf("delete policer %q: %w", name, err))
		}
		deletedPolicers[name] = true
		deleted = true
	}
	return left, nil, nil, nil
}

func remainingTableIDs(tables []uint32, deleted map[uint32]bool) []uint32 {
	var out []uint32
	for _, tbl := range tables {
		if !deleted[tbl] {
			out = append(out, tbl)
		}
	}
	return out
}

func remainingPolicerMapNames(policers map[string]uint32, deleted map[string]bool) []string {
	var out []string
	for name := range policers {
		if !deleted[name] {
			out = append(out, name)
		}
	}
	return out
}

// releaseOutputs takes the output policers that the new state does not keep off
// their interfaces, and answers every such policer, for its deletion.
//
// A policer of an interface that is gone from VPP is answered too: VPP took the
// policer node off with the interface, and keeps the policer.
//
// Called with b.mu held.
func (b *backend) releaseOutputs(
	ops vppOps,
	nameIndex map[string]interface_types.InterfaceIndex,
	newOutputPolicers map[string]map[string]uint32,
	newClassifyBindings map[string]classifyBinding,
	undo *[]func() error,
) (map[string]uint32, error) {
	stale := make(map[string]uint32)
	for ifaceName, previous := range b.interfaceOutputPolicers {
		swIfIndex, bound := nameIndex[ifaceName]
		if !b.boundOutputAt(ifaceName, swIfIndex) {
			bound = false
		}
		// VPP has one output slot per interface. A new output policer already
		// took it, and an unbind by the old name would empty it.
		if len(newOutputPolicers[ifaceName]) != 0 {
			bound = false
		}
		for name, policerIdx := range previous {
			if _, keep := newOutputPolicers[ifaceName][name]; keep {
				continue
			}
			// The class gained a match and keeps its policer. applyInterface took
			// it off the output.
			if _, keep := newClassifyBindings[ifaceName].policers[name]; keep {
				continue
			}
			stale[name] = policerIdx
			if !bound {
				continue
			}
			err := ops.policerOutput(name, swIfIndex, false)
			if alreadyGone(err) {
				// Nothing to put back: VPP binds a policer by name.
				logger().Info("traffic-vpp: VPP no longer holds an output policer of the previous config",
					"policer", name, "iface", ifaceName)
				continue
			}
			if err == nil || mayHaveTakenEffect(err) {
				*undo = append(*undo, func() error {
					return ops.policerOutput(name, swIfIndex, true)
				})
			}
			if err != nil {
				return nil, fmt.Errorf("unbind policer %q from the output of %q: %w", name, ifaceName, err)
			}
		}
	}
	return stale, nil
}

// ListQdiscs returns the currently-desired state for an interface. VPP
// does not have a symmetric read-back that recomposes ze's Qdisc shape;
// returning the last-applied desired is a pragmatic stub that keeps the
// CLI `ze cli traffic show` useful against a VPP backend. The qdisc
// type comes from interfaceQdiscTypes so the returned shape matches
// what the operator actually configured (HTB vs TBF). Stats remain nil
// because VPP has no Linux egress qdisc queue. An interface no Apply
// recorded is an error, as an unknown link is on the kernel backend: an
// empty qdisc would read as "configured with nothing" rather than "not
// held", and `show traffic control | limit name` refuses on this error.
func (b *backend) ListQdiscs(ifaceName string) (traffic.InterfaceQoS, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.holdsInterfaceLocked(ifaceName) {
		return traffic.InterfaceQoS{}, fmt.Errorf("traffic-vpp: interface %q: no traffic control applied to it", ifaceName)
	}
	return b.listQdiscsLocked(ifaceName), nil
}

// holdsInterfaceLocked reports whether any Apply-state map records
// ifaceName: the same three maps ListAllQdiscs enumerates. MUST be
// called with b.mu held.
func (b *backend) holdsInterfaceLocked(ifaceName string) bool {
	if _, ok := b.interfaceQdiscTypes[ifaceName]; ok {
		return true
	}
	if _, ok := b.interfaceOutputPolicers[ifaceName]; ok {
		return true
	}
	_, ok := b.interfaceClassifyBindings[ifaceName]
	return ok
}

// ListAllQdiscs returns the tracked QoS state for every VPP interface managed
// by this backend, sorted by interface name. Stats remain nil so callers never
// receive synthetic zeros for Linux queue metrics VPP does not expose.
func (b *backend) ListAllQdiscs() ([]traffic.InterfaceQoS, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	ifaceSet := make(map[string]struct{}, len(b.interfaceQdiscTypes)+len(b.interfaceOutputPolicers)+len(b.interfaceClassifyBindings))
	for name := range b.interfaceQdiscTypes {
		ifaceSet[name] = struct{}{}
	}
	for name := range b.interfaceOutputPolicers {
		ifaceSet[name] = struct{}{}
	}
	for name := range b.interfaceClassifyBindings {
		ifaceSet[name] = struct{}{}
	}
	ifaces := make([]string, 0, len(ifaceSet))
	for name := range ifaceSet {
		ifaces = append(ifaces, name)
	}
	slices.Sort(ifaces)

	out := make([]traffic.InterfaceQoS, 0, len(ifaces))
	for _, name := range ifaces {
		out = append(out, b.listQdiscsLocked(name))
	}
	return out, nil
}

var _ traffic.QdiscReader = (*backend)(nil)

func (b *backend) listQdiscsLocked(ifaceName string) traffic.InterfaceQoS {
	outputPolicers := b.interfaceOutputPolicers[ifaceName]
	classifyPolicers := b.interfaceClassifyBindings[ifaceName].policers
	nameSet := make(map[string]struct{}, len(outputPolicers)+len(classifyPolicers))
	for name := range outputPolicers {
		nameSet[name] = struct{}{}
	}
	for name := range classifyPolicers {
		nameSet[name] = struct{}{}
	}
	names := make([]string, 0, len(nameSet))
	for name := range nameSet {
		names = append(names, name)
	}
	slices.Sort(names)

	classes := make([]traffic.TrafficClass, 0, len(names))
	for _, name := range names {
		classes = append(classes, traffic.TrafficClass{Name: name})
	}
	qdiscType, ok := b.interfaceQdiscTypes[ifaceName]
	if !ok {
		// A policer map holds the interface but no qdisc type was
		// recorded for it; surface the zero-value qdisc
		// (Type=qdiscUnknown) rather than lying with HTB. An interface no
		// map holds never reaches here: ListQdiscs refuses it.
		qdiscType = 0
	}
	return traffic.InterfaceQoS{
		Interface: ifaceName,
		Qdisc: traffic.Qdisc{
			Type:    qdiscType,
			Classes: classes,
		},
	}
}

// Close releases backend resources. The VPP connection itself is owned by
// the vpp component; this backend holds no persistent channel. It does not wait
// for a reapply in progress, because LoadBackend calls it under a lock that
// reapply takes.
func (b *backend) Close() error {
	activeTrafficVPP.CompareAndSwap(b, nil)
	b.setOrphanState(nil, nil)
	if b.restored != nil {
		b.restored.Stop()
	}
	return b.process.Close()
}
