// Design: docs/architecture/firewall/README.md -- nftables backend Linux implementation
// Related: readback_linux.go -- ListTables' kernel read-back path
// Related: lower_linux.go -- forward lowering helpers
// Upstream: https://github.com/google/nftables v0.3.0 and https://github.com/mdlayher/netlink v1.11.2.

//go:build linux

package firewallnft

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"github.com/mdlayher/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// zeTablePrefix is the ownership prefix for ze-managed tables in the kernel.
const zeTablePrefix = "ze_"

// backend implements firewall.Backend using google/nftables.
type backend struct {
	conn          *nftables.Conn
	newBatchConn  func(spec *batchBufferSpec) (*nftables.Conn, error)
	applied       map[string]struct{}
	appliedSets   map[tableKey][]firewall.Set
	appliedTables map[tableKey]firewall.Table
}

// tableKey uniquely identifies a kernel table by its name and nftables family.
type tableKey struct {
	name   string
	family nftables.TableFamily
}

// inPlaceTableSnapshot holds the pre-apply kernel state of an existing ze_*
// table that carries at least one surviving stateful (dynamic or external) set
// and therefore must be updated in place instead of deleted whole (Decision 15).
type inPlaceTableSnapshot struct {
	table                 *nftables.Table
	chains                []*nftables.Chain
	sets                  []*nftables.Set
	flowtables            []*nftables.Flowtable
	objs                  []nftables.Obj
	survivingStatefulSets map[string]*nftables.Set
}

// nftBatch buffers one reconciliation. Nothing may reuse its connection: a
// lowering error can leave buffered operations or serialization errors there.
type nftBatch struct{ conn *nftables.Conn }

func newBackend() (firewall.Backend, error) {
	// Every netlink round-trip is bounded: firewall.ApplyAll holds the
	// process-wide reconcileMu across Apply, so an unbounded call would let a
	// wedged kernel stall every firewall owner. See withNetlinkDeadline.
	newConn := func() (*nftables.Conn, error) { return nftables.New(withNetlinkDeadline(netlinkTimeout())) }
	conn, err := newConn()
	if err != nil {
		return nil, fmt.Errorf("firewallnft: open netlink socket: %w", err)
	}
	newBatchConn := func(spec *batchBufferSpec) (*nftables.Conn, error) {
		return nftables.New(withNetlinkDeadline(netlinkTimeout()), nftables.WithSockOptions(netlinkBatchBuffers(spec)))
	}
	return &backend{
		conn:          conn,
		newBatchConn:  newBatchConn,
		applied:       make(map[string]struct{}),
		appliedSets:   make(map[tableKey][]firewall.Set),
		appliedTables: make(map[tableKey]firewall.Table),
	}, nil
}

// Apply receives the full desired state and reconciles against the kernel.
// Creates new ze_* tables, replaces changed ones, deletes orphans, and, on the
// FIRST reconcile of the process only, deletes the tables an earlier ze build
// wrote without the ownership prefix.
// All operations are atomic via Flush().
func (b *backend) Apply(desired []firewall.Table) error {
	// R-2 host-safety gate: under the functional-test netns launch mode, refuse
	// to touch the kernel firewall unless this process is provably in an isolated
	// namespace. No-op in production (the env is test-only). Runs before any
	// kernel op so a refused apply never stages, let alone flushes, to the host.
	if err := refuseHostNetnsFirewall(); err != nil {
		return err
	}

	desiredNames := tableNameSet(desired)

	// The removal of what an older ze build left in the kernel is a migration
	// with an end, not a standing deletion policy: it runs on the first
	// reconcile of the process and on no later one. Read once, before the loop,
	// so every table in one reconcile gets the same answer
	// (firewall.LegacySweepPending, cleared by ApplyAll once this returns).
	sweepLegacy := firewall.LegacySweepPending()

	// List current ze_* tables.
	currentTables, err := b.conn.ListTables()
	if err != nil {
		return fmt.Errorf("firewallnft: list tables: %w", asKernelTimeout(err))
	}
	desiredByKey, err := indexDesiredTablesByKey(desired)
	if err != nil {
		return err
	}

	// Delete only tables this Apply owns: current desired names and tables
	// applied by this backend instance earlier. Unknown ze_* tables may belong
	// to another Ze producer or process and must not be swept by prefix alone.
	//
	// Tables that already exist in the kernel and hold at least one surviving
	// stateful (dynamic or external) set are NOT deleted whole: they are
	// updated in place inside the same atomic batch so runtime-learned or
	// externally populated entries survive unrelated reloads (Decision 15).
	//
	// This loop is also where a withdrawn route stops being enforced. RFC 8955
	// Section 4 carries a flow specification in MP_REACH_NLRI and
	// MP_UNREACH_NLRI, so it is an ordinary BGP route, and RFC 4271 Section 9
	// says a withdrawn route "SHALL be removed from the Adj-RIB-In ... the
	// previously advertised route is no longer available for use". The withdraw
	// leaves the owner's table out of desiredNames, and deleting it here is what
	// takes the rules out of the kernel. RFC 8955 states no withdrawal rule of
	// its own: it never uses the word.
	deletes := make([]*nftables.Table, 0, len(currentTables))
	inPlace := make(map[tableKey]*inPlaceTableSnapshot)
	unchanged := make(map[tableKey]struct{})
	for _, ct := range currentTables {
		if sweepLegacy && b.isLegacyTable(ct) {
			// An earlier ze build wrote this table without the ownership prefix,
			// so no sweep could ever reach it and an upgrade would leave its
			// rules enforcing for the life of the box. Delete it once.
			firewall.Logger().Info("firewallnft: deleting a table an earlier ze build left without the ownership prefix",
				"table", ct.Name)
			deletes = append(deletes, ct)
			continue
		}
		if !b.shouldDeleteTable(ct, desiredNames) {
			continue
		}
		key := tableKey{name: ct.Name, family: ct.Family}
		if dt, ok := desiredByKey[key]; ok {
			if prev, applied := b.appliedTables[key]; applied && prev.Equal(*dt) {
				unchanged[key] = struct{}{}
				continue
			}
			if hasDesiredStatefulSet(dt) {
				snap, hasSurviving, snapErr := snapshotInPlaceTable(b.conn, ct, dt, b.appliedSets[key])
				if snapErr != nil {
					if _, isOp := errors.AsType[*opererr.Error](snapErr); isOp {
						return snapErr
					}
					return fmt.Errorf("firewallnft: snapshot table %q: %w", ct.Name, asKernelTimeout(snapErr))
				}
				if hasSurviving {
					inPlace[key] = snap
					continue
				}
			}
		}
		deletes = append(deletes, ct)
	}

	changedDesired := make([]firewall.Table, 0, len(desired))
	changedFamilies := make([]nftables.TableFamily, 0, len(desired))
	for i := range desired {
		family, famErr := lowerFamily(desired[i].Family)
		if famErr != nil {
			return fmt.Errorf("firewallnft: table %q: %w", desired[i].Name, famErr)
		}
		key := tableKey{name: desired[i].Name, family: family}
		if _, same := unchanged[key]; same {
			continue
		}
		changedDesired = append(changedDesired, desired[i])
		changedFamilies = append(changedFamilies, family)
	}
	if len(deletes) == 0 && len(inPlace) == 0 && len(changedDesired) == 0 {
		b.applied = desiredNames
		b.appliedSets = indexTableSetsByKey(desired)
		b.appliedTables = indexAppliedTablesByKey(desired)
		return nil
	}

	spec := batchBufferSpecFor(len(deletes)+inPlaceExtraOps(inPlace), changedDesired)
	conn, err := b.newBatchConn(&spec)
	if err != nil {
		return fmt.Errorf("firewallnft: prepare netlink batch: %w", err)
	}
	batch := nftBatch{conn: conn}
	for _, ct := range deletes {
		batch.conn.DelTable(ct)
	}

	// Create or replace desired tables, updating tables with surviving dynamic
	// sets in place inside the same atomic batch, and leaving unchanged tables untouched.
	for i := range changedDesired {
		key := tableKey{name: changedDesired[i].Name, family: changedFamilies[i]}
		if snap, ok := inPlace[key]; ok {
			if err := batch.applyTableInPlace(&changedDesired[i], snap); err != nil {
				return fmt.Errorf("firewallnft: table %q: %w", changedDesired[i].Name, err)
			}
			continue
		}
		if err := batch.applyTable(&changedDesired[i]); err != nil {
			return fmt.Errorf("firewallnft: table %q: %w", changedDesired[i].Name, err)
		}
	}

	// Commit all changes atomically.
	if err := batch.conn.Flush(); err != nil {
		if batchUnconfirmed(err, &spec) {
			b.noteLostBatch(desired)
		}
		return nftApplyBatchError(err, &spec)
	}
	b.applied = desiredNames
	b.appliedSets = indexTableSetsByKey(desired)
	b.appliedTables = indexAppliedTablesByKey(desired)
	return nil
}

// batchUnconfirmed reports whether Flush failed with err after it sent the batch, and
// without an answer of the kernel, so the kernel may have committed it. A batch that could
// not be sent is not one. Neither is one the kernel refused: Flush joins the failures in
// their order, and a refusal has a sequence number.
//
// Every failure to send or to receive is a netlink.OpError. Another error comes from
// before the dial, or from an answer that nftables could not read.
func batchUnconfirmed(err error, spec *batchBufferSpec) bool {
	if _, ok := errors.AsType[*netlink.OpError](err); ok {
		return failedToReceive(err)
	}
	return spec.dialed()
}

// failedToReceive reports whether the first netlink failure in err is a receive that
// failed. A receive syscall failure has no sequence number. A kernel error reply can
// carry the same errno with the rejected request's sequence.
func failedToReceive(err error) bool {
	op, ok := errors.AsType[*netlink.OpError](err)
	return ok && op.Op == "receive" && op.Sequence == 0
}

func isNetlinkSendTooLarge(err error) bool {
	if !errors.Is(err, unix.EMSGSIZE) {
		return false
	}
	op, ok := errors.AsType[*netlink.OpError](err)
	return ok && op.Op == "send-messages" && op.Sequence == 0
}

// unconfirmedBatchError is the error of a batch for which batchUnconfirmed holds.
func unconfirmedBatchError(err error, spec *batchBufferSpec) error {
	unconfirmed := fmt.Errorf("%w: %w", firewall.ErrApplyUnconfirmed, asKernelTimeout(err))
	if !failedToReceive(err) {
		return fmt.Errorf("firewallnft: flush: %w", unconfirmed)
	}
	why := "The answer of the kernel could not be read. The new rules may already be active. " +
		"Check the active rules before you retry"
	switch {
	case errors.Is(err, os.ErrDeadlineExceeded):
		why = "The kernel did not answer in time. The new rules may already be active. " +
			"Check the active rules before you retry"
	case errors.Is(err, unix.ENOBUFS) && spec.recvClamped():
		why = "The kernel clamped the netlink receive buffer below the batch size (net.core.rmem_max) and it overflowed. " +
			"The new rules may already be active. Raise net.core.rmem_max and check the active rules before you retry"
	case errors.Is(err, unix.ENOBUFS):
		why = "The netlink receive buffer overflowed. The new rules may already be active. " +
			"Check the active rules before you retry"
	}
	return opererr.Wrap(unconfirmed, "Ze could not confirm the firewall update", why, "nft list ruleset")
}

func nftApplyBatchError(err error, spec *batchBufferSpec) error {
	if batchUnconfirmed(err, spec) {
		return unconfirmedBatchError(err, spec)
	}
	if isNetlinkSendTooLarge(err) {
		if spec.sendClamped() {
			var fix textbuf.Buffer
			fix.Str("sysctl -w net.core.wmem_max=").Int(int64(spec.requestedSend))
			return opererr.Wrap(err, "The firewall update exceeded the netlink send buffer",
				"The kernel clamped the netlink send buffer below the batch size (net.core.wmem_max), so no rules changed",
				fix.String())
		}
		return opererr.Wrap(err, "The firewall update exceeded the netlink send buffer",
			"The atomic nftables batch is larger than the socket send buffer, so no rules changed",
			"nft list ruleset")
	}
	return fmt.Errorf("firewallnft: flush: %w", asKernelTimeout(err))
}

// isLegacyTable reports whether a kernel table is one an earlier ze build wrote
// under a name carrying no ownership prefix, so no sweep could reach it. The
// caller decides WHETHER to ask: Apply asks on the first reconcile of the
// process only, which is what keeps this a migration rather than a policy.
//
// The name and the family are only the pre-filter. The decision needs the
// table's CHAINS as well, because these names are ordinary words that another
// tool programming nftables can use: deleting that tool's table would be a
// worse failure than the stale rule this removal exists to clear
// (firewall.IsLegacyTable). Reading the chains costs a netlink round trip, so
// IsLegacyTableName runs first and keeps that cost off every other table.
//
// A kernel that cannot be read here answers no. The table then survives, which
// is the safe direction: a missed removal leaves a stale rule, and a wrong one
// destroys somebody else's.
func (b *backend) isLegacyTable(t *nftables.Table) bool {
	if t == nil {
		return false
	}
	family, err := raiseFamily(t.Family)
	if err != nil || !firewall.IsLegacyTableName(t.Name, family) {
		return false
	}
	chains, err := b.conn.ListChainsOfTableFamily(t.Family)
	if err != nil {
		return false
	}
	names := make([]string, 0, len(chains))
	for _, kc := range chains {
		if kc.Table != nil && kc.Table.Name == t.Name {
			names = append(names, kc.Name)
		}
	}
	return firewall.IsLegacyTable(t.Name, family, names)
}

func (b *backend) shouldDeleteTable(t *nftables.Table, desiredNames map[string]struct{}) bool {
	if t == nil || !strings.HasPrefix(t.Name, zeTablePrefix) {
		return false
	}
	if _, ok := desiredNames[t.Name]; ok {
		return true
	}
	_, ok := b.applied[t.Name]
	return ok
}

func tableNameSet(tables []firewall.Table) map[string]struct{} {
	result := make(map[string]struct{}, len(tables))
	for i := range tables {
		result[tables[i].Name] = struct{}{}
	}
	return result
}

func indexDesiredTablesByKey(tables []firewall.Table) (map[tableKey]*firewall.Table, error) {
	byKey := make(map[tableKey]*firewall.Table, len(tables))
	for i := range tables {
		family, err := lowerFamily(tables[i].Family)
		if err != nil {
			return nil, fmt.Errorf("firewallnft: table %q: %w", tables[i].Name, err)
		}
		byKey[tableKey{name: tables[i].Name, family: family}] = &tables[i]
	}
	return byKey, nil
}

func indexTableSetsByKey(tables []firewall.Table) map[tableKey][]firewall.Set {
	byKey := make(map[tableKey][]firewall.Set, len(tables))
	for i := range tables {
		family, err := lowerFamily(tables[i].Family)
		if err != nil {
			continue
		}
		byKey[tableKey{name: tables[i].Name, family: family}] = slices.Clone(tables[i].Sets)
	}
	return byKey
}

func indexAppliedTablesByKey(tables []firewall.Table) map[tableKey]firewall.Table {
	cloned := firewall.CloneTables(tables)
	byKey := make(map[tableKey]firewall.Table, len(cloned))
	for i := range cloned {
		family, err := lowerFamily(cloned[i].Family)
		if err != nil {
			continue
		}
		byKey[tableKey{name: cloned[i].Name, family: family}] = cloned[i]
	}
	return byKey
}

func isStatefulSet(s *firewall.Set) bool {
	return s.Flags&(firewall.SetFlagDynamic|firewall.SetFlagExternal) != 0
}

func hasDesiredStatefulSet(tbl *firewall.Table) bool {
	for i := range tbl.Sets {
		if isStatefulSet(&tbl.Sets[i]) {
			return true
		}
	}
	return false
}

// findSurvivingStatefulSets returns every dynamic or external set in desired
// that already exists in kernelSets with compatible attributes (Decision 15).
//
// For SetFlagDynamic sets, set-level timeout is intentionally not required to
// match so timeout-only edits keep the live set untouched while per-rule
// expr.Dynset.Timeout carries the updated timeout.
//
// For SetFlagExternal sets, key type, interval, dynamic,
// constant, timeout flag, timeout value, and size must all match. If an
// existing kernel set with the same name is incompatible:
//   - when prevSets carried a Ze-managed external set matching the kernel set,
//     the operator explicitly changed the group's own attributes, so the set is
//     recreated cleanly;
//   - otherwise (an unexpected/out-of-band pre-existing kernel set), Apply is
//     refused with an operator diagnostic rather than silently wiping
//     externally managed elements.
func findSurvivingStatefulSets(desired *firewall.Table, prevSets []firewall.Set, kernelSets []*nftables.Set) (map[string]*nftables.Set, error) {
	byName := make(map[string]*nftables.Set, len(kernelSets))
	for _, ks := range kernelSets {
		if ks.Anonymous {
			continue
		}
		byName[ks.Name] = ks
	}
	// ownedByZe reports whether Ze gave ks the attributes it has. prevSets can hold two
	// sets of one name after a batch whose answer was lost (noteLostBatch).
	ownedByZe := func(ks *nftables.Set) bool {
		return slices.ContainsFunc(prevSets, func(prev firewall.Set) bool {
			if prev.Name != ks.Name {
				return false
			}
			if prev.Flags&firewall.SetFlagExternal == 0 {
				return false
			}
			compat, _, err := statefulSetCompatible(&prev, ks)
			return err == nil && compat
		})
	}
	var surviving map[string]*nftables.Set
	for i := range desired.Sets {
		ds := &desired.Sets[i]
		if !isStatefulSet(ds) {
			continue
		}
		ks, ok := byName[ds.Name]
		if !ok {
			continue
		}
		compat, reason, err := statefulSetCompatible(ds, ks)
		if err != nil {
			return nil, fmt.Errorf("set %q: %w", ds.Name, err)
		}
		if compat {
			if surviving == nil {
				surviving = make(map[string]*nftables.Set)
			}
			surviving[ds.Name] = ks
			continue
		}
		if ds.Flags&firewall.SetFlagExternal != 0 {
			if ownedByZe(ks) {
				// Operator explicitly changed this Ze-managed external set's
				// attributes in config: recreate it cleanly.
				continue
			}
			return nil, incompatibleExternalSetError(desired.Name, ds, reason)
		}
	}
	return surviving, nil
}

func statefulSetCompatible(ds *firewall.Set, ks *nftables.Set) (bool, string, error) {
	wantKeyType, err := lowerSetType(ds.Type)
	if err != nil {
		return false, "", err
	}
	if ks.KeyType.Name != wantKeyType.Name {
		var tb textbuf.Buffer
		return false, tb.Str("key type (kernel has ").Str(ks.KeyType.Name).Str(", config expects ").Str(wantKeyType.Name).Byte(')').String(), nil
	}
	if ks.Concatenation {
		return false, "concatenation flag", nil
	}
	wantDynamic := ds.Flags&firewall.SetFlagDynamic != 0
	if ks.Dynamic != wantDynamic {
		return false, "dynamic flag", nil
	}
	wantConstant := ds.Flags&firewall.SetFlagConstant != 0
	if ks.Constant != wantConstant {
		return false, "constant flag", nil
	}
	wantInterval := ds.Flags&firewall.SetFlagInterval != 0
	if ks.Interval != wantInterval {
		return false, "interval flag", nil
	}
	wantHasTimeout := ds.Flags&firewall.SetFlagTimeout != 0
	if ks.HasTimeout != wantHasTimeout {
		return false, "timeout flag", nil
	}
	if ks.Size != ds.Size {
		var tb textbuf.Buffer
		return false, tb.Str("size (kernel has ").Uint(uint64(ks.Size)).Str(", config expects ").Uint(uint64(ds.Size)).Byte(')').String(), nil
	}
	if ds.Flags&firewall.SetFlagExternal != 0 {
		wantTimeout := time.Duration(ds.Timeout) * time.Second
		if ks.Timeout != wantTimeout {
			var tb textbuf.Buffer
			return false, tb.Str("timeout (kernel has ").Str(ks.Timeout.String()).Str(", config expects ").Str(wantTimeout.String()).Byte(')').String(), nil
		}
	}
	return true, "", nil
}

func incompatibleExternalSetError(tableName string, ds *firewall.Set, reason string) *opererr.Error {
	bareTable := firewall.StripZeTablePrefix(tableName)
	target := ds.Name
	if ds.GroupName != "" {
		target = ds.GroupName
	}
	var tb textbuf.Buffer
	what := tb.Str("external firewall set ").Quoted(ds.Name).Str(" in table ").Quoted(bareTable).
		Str(" already exists in the kernel with incompatible ").Str(reason).String()
	why := "Ze refuses to silently wipe an externally managed kernel set whose attributes disagree with the configured external policy group."
	fix := tb.Reset().Str("align the external settings of policy group ").Quoted(target).
		Str(" with the existing kernel set, or delete set ").Str(ds.Name).Str(" in nft table ").Str(tableName).Str(" before reapplying").String()
	return opererr.New(what, why, fix)
}

// snapshotInPlaceTable inspects an existing kernel table and returns a
// snapshot with ok=true when at least one stateful (dynamic or external) set in
// desired survives unchanged; returns ok=false when no stateful set survives so
// the caller falls back to ordinary table delete and recreate.
func snapshotInPlaceTable(conn *nftables.Conn, ct *nftables.Table, desired *firewall.Table, prevSets []firewall.Set) (*inPlaceTableSnapshot, bool, error) {
	sets, err := conn.GetSets(ct)
	if err != nil {
		return nil, false, fmt.Errorf("get sets: %w", err)
	}
	surviving, err := findSurvivingStatefulSets(desired, prevSets, sets)
	if err != nil {
		return nil, false, err
	}
	if len(surviving) == 0 {
		return nil, false, nil
	}
	allChains, err := conn.ListChainsOfTableFamily(ct.Family)
	if err != nil {
		return nil, false, fmt.Errorf("list chains: %w", err)
	}
	tableChains := make([]*nftables.Chain, 0, len(allChains))
	for _, kc := range allChains {
		if kc.Table == nil {
			continue
		}
		if kc.Table.Name != ct.Name {
			continue
		}
		tableChains = append(tableChains, kc)
	}
	flowtables, err := conn.ListFlowtables(ct)
	if err != nil {
		return nil, false, fmt.Errorf("list flowtables: %w", err)
	}
	objs, err := conn.GetNamedObjects(ct)
	if err != nil {
		return nil, false, fmt.Errorf("get objects: %w", err)
	}
	return &inPlaceTableSnapshot{
		table:                 ct,
		chains:                tableChains,
		sets:                  sets,
		flowtables:            flowtables,
		objs:                  objs,
		survivingStatefulSets: surviving,
	}, true, nil
}

// snapshotFromModelTable builds a synthetic inPlaceTableSnapshot representing
// the kernel state that applying current will produce, for pre-building an
// in-place compensation rollback batch back to desired (restore_linux.go).
// Returns ok=false when no stateful (dynamic or external) set survives between
// current and desired.
func snapshotFromModelTable(current, desired *firewall.Table) (*inPlaceTableSnapshot, bool, error) {
	if current.Name != desired.Name {
		return nil, false, nil
	}
	if current.Family != desired.Family {
		return nil, false, nil
	}
	family, err := lowerFamily(current.Family)
	if err != nil {
		return nil, false, err
	}
	kt := &nftables.Table{Name: current.Name, Family: family}
	sets := make([]*nftables.Set, 0, len(current.Sets))
	for i := range current.Sets {
		ns, _, err := lowerSet(kt, &current.Sets[i])
		if err != nil {
			return nil, false, fmt.Errorf("set %q: %w", current.Sets[i].Name, err)
		}
		sets = append(sets, ns)
	}
	surviving, err := findSurvivingStatefulSets(desired, current.Sets, sets)
	if err != nil {
		return nil, false, err
	}
	if len(surviving) == 0 {
		return nil, false, nil
	}
	chains := make([]*nftables.Chain, 0, len(current.Chains))
	for i := range current.Chains {
		c, err := lowerChainShell(kt, &current.Chains[i])
		if err != nil {
			return nil, false, fmt.Errorf("chain %q: %w", current.Chains[i].Name, err)
		}
		chains = append(chains, c)
	}
	flowtables := make([]*nftables.Flowtable, 0, len(current.Flowtables))
	for i := range current.Flowtables {
		flowtables = append(flowtables, &nftables.Flowtable{Table: kt, Name: current.Flowtables[i].Name})
	}
	objs := make([]nftables.Obj, 0, len(current.CtHelpers))
	for i := range current.CtHelpers {
		obj, err := lowerCtHelper(kt, &current.CtHelpers[i])
		if err != nil {
			return nil, false, fmt.Errorf("ct helper %q: %w", current.CtHelpers[i].Name, err)
		}
		objs = append(objs, obj)
	}
	return &inPlaceTableSnapshot{
		table:                 kt,
		chains:                chains,
		sets:                  sets,
		flowtables:            flowtables,
		objs:                  objs,
		survivingStatefulSets: surviving,
	}, true, nil
}

func inPlaceExtraOps(inPlace map[tableKey]*inPlaceTableSnapshot) int {
	extra := 0
	for _, snap := range inPlace {
		// FlushChain + potential DelChain per existing chain, plus DelSet,
		// DelFlowtable, and DeleteObject.
		extra += len(snap.chains)*2 + len(snap.sets) + len(snap.flowtables) + len(snap.objs)
	}
	return extra
}

func chainMatchesKernel(family nftables.TableFamily, kc *nftables.Chain, dc *firewall.Chain) (bool, error) {
	kcIsBase := kc.Hooknum != nil && kc.Priority != nil
	if kcIsBase != dc.IsBase {
		return false, nil
	}
	if !dc.IsBase {
		return true, nil
	}
	wantHook, err := lowerHook(family, dc.Hook)
	if err != nil {
		return false, err
	}
	if *kc.Hooknum != *wantHook {
		return false, nil
	}
	if int32(*kc.Priority) != dc.Priority {
		return false, nil
	}
	wantType, err := lowerChainType(dc.Type)
	if err != nil {
		return false, err
	}
	if kc.Type != wantType {
		return false, nil
	}
	wantPolicy, err := lowerPolicy(dc.Policy)
	if err != nil {
		return false, err
	}
	if kc.Policy == nil {
		return false, nil
	}
	return *kc.Policy == wantPolicy, nil
}

// applyTableInPlace updates an existing kernel table in place inside one
// atomic netlink batch so surviving dynamic sets keep their live elements and
// remaining timeouts across reloads (Decision 15):
//  1. Flush all existing chains to release rule references to old sets/chains.
//  2. Delete removed chains and base chains whose hook/priority/type/policy changed.
//  3. Delete removed sets, non-dynamic sets, and resized/re-familied dynamic sets,
//     leaving every surviving dynamic set untouched.
//  4. Delete old flowtables and ct helper objects.
//  5. Add desired non-dynamic sets and new/resized dynamic sets; map surviving
//     dynamic sets directly from the kernel snapshot for rule lowering.
//  6. Add desired flowtables, ct helpers, and new/recreated chains.
//  7. Add all desired rules to every desired chain.
func (b nftBatch) applyTableInPlace(bound *firewall.Table, snap *inPlaceTableSnapshot) error {
	onDevices := bound.OnDevices()
	tbl := &onDevices
	t := snap.table

	// 1. Flush every existing chain first to drop rule references.
	for _, kc := range snap.chains {
		b.conn.FlushChain(kc)
	}

	// 2. Delete chains no longer present or whose base attributes changed.
	desiredChains := make(map[string]*firewall.Chain, len(tbl.Chains))
	for i := range tbl.Chains {
		desiredChains[tbl.Chains[i].Name] = &tbl.Chains[i]
	}
	keptChains := make(map[string]*nftables.Chain, len(snap.chains))
	for _, kc := range snap.chains {
		dc, wanted := desiredChains[kc.Name]
		if !wanted {
			b.conn.DelChain(kc)
			continue
		}
		matches, err := chainMatchesKernel(t.Family, kc, dc)
		if err != nil {
			return fmt.Errorf("chain %q: %w", dc.Name, err)
		}
		if !matches {
			b.conn.DelChain(kc)
			continue
		}
		keptChains[kc.Name] = kc
	}

	// 3. Delete sets other than surviving stateful sets. Anonymous sets are
	// already freed by FlushChain above and must not be deleted explicitly.
	for _, ks := range snap.sets {
		if ks.Anonymous {
			continue
		}
		if _, keep := snap.survivingStatefulSets[ks.Name]; keep {
			continue
		}
		b.conn.DelSet(ks)
	}

	// 4. Delete old flowtables and stateful objects.
	for _, kft := range snap.flowtables {
		b.conn.DelFlowtable(kft)
	}
	for _, kobj := range snap.objs {
		b.conn.DeleteObject(kobj)
	}

	// 5. Register surviving stateful sets into sets map and add all other sets.
	sets := make(map[string]*nftables.Set, len(tbl.Sets))
	for i := range tbl.Sets {
		ds := &tbl.Sets[i]
		if ks, keep := snap.survivingStatefulSets[ds.Name]; keep {
			sets[ds.Name] = ks
			continue
		}
		ns, err := b.applySet(t, ds)
		if err != nil {
			return fmt.Errorf("set %q: %w", ds.Name, err)
		}
		sets[ds.Name] = ns
	}

	// 6. Add desired flowtables, ct helpers, and new/recreated chains.
	for i := range tbl.Flowtables {
		if err := b.applyFlowtable(t, &tbl.Flowtables[i]); err != nil {
			return fmt.Errorf("flowtable %q: %w", tbl.Flowtables[i].Name, err)
		}
	}
	for i := range tbl.CtHelpers {
		obj, err := lowerCtHelper(t, &tbl.CtHelpers[i])
		if err != nil {
			return fmt.Errorf("ct helper %q: %w", tbl.CtHelpers[i].Name, err)
		}
		b.conn.AddObj(obj)
	}
	chains := make([]*nftables.Chain, len(tbl.Chains))
	for i := range tbl.Chains {
		if kc, kept := keptChains[tbl.Chains[i].Name]; kept {
			chains[i] = kc
			continue
		}
		c, err := b.addChain(t, &tbl.Chains[i])
		if err != nil {
			return fmt.Errorf("chain %q: %w", tbl.Chains[i].Name, err)
		}
		chains[i] = c
	}

	// 7. Add all desired rules once every chain and set exists.
	for i := range tbl.Chains {
		if err := b.addChainRules(t, sets, chains[i], tbl, &tbl.Chains[i]); err != nil {
			return fmt.Errorf("chain %q: %w", tbl.Chains[i].Name, err)
		}
	}
	return nil
}

func (b nftBatch) applyTable(bound *firewall.Table) error {
	onDevices := bound.OnDevices()
	tbl := &onDevices
	family, err := lowerFamily(tbl.Family)
	if err != nil {
		return err
	}
	t := b.conn.AddTable(&nftables.Table{
		Name:   tbl.Name,
		Family: family,
	})

	// Sets are applied BEFORE chains so that chain rules that reference
	// them via MatchInSet can resolve the set's ID/Name from the map
	// below when lowering expressions. google/nftables assigns each
	// *nftables.Set a monotonically increasing ID inside AddSet; by the
	// time addChainRules runs its Lookup expressions, the IDs are stable.
	sets := make(map[string]*nftables.Set, len(tbl.Sets))
	for i := range tbl.Sets {
		ns, err := b.applySet(t, &tbl.Sets[i])
		if err != nil {
			return fmt.Errorf("set %q: %w", tbl.Sets[i].Name, err)
		}
		sets[tbl.Sets[i].Name] = ns
	}

	// Flowtables are added before any rule for the same reason as the chains
	// below: a flow_offload expression names its flowtable, and the kernel
	// resolves that name when it adds the rule (nft_flow_offload_init calls
	// nft_flowtable_lookup on the rule's table, net/netfilter/nft_flow_offload.c
	// in 7.3). A flowtable that follows the rule in the batch is not yet in
	// the table, so the rule, and with it the whole batch, fails with ENOENT.
	for i := range tbl.Flowtables {
		if err := b.applyFlowtable(t, &tbl.Flowtables[i]); err != nil {
			return fmt.Errorf("flowtable %q: %w", tbl.Flowtables[i].Name, err)
		}
	}

	// Ct helper objects are added before any rule for the same reason: a
	// `ct helper set` rule is an objref the kernel resolves by name when it
	// adds the rule (nft_objref_init, net/netfilter/nft_objref.c in 7.3).
	for i := range tbl.CtHelpers {
		obj, err := lowerCtHelper(t, &tbl.CtHelpers[i])
		if err != nil {
			return fmt.Errorf("ct helper %q: %w", tbl.CtHelpers[i].Name, err)
		}
		b.conn.AddObj(obj)
	}

	// Every chain is added before any rule. A jump or goto names its target
	// chain, and the kernel resolves that name when it adds the rule, so a
	// rule in one chain that jumps to a chain listed after it is refused
	// with ENOENT when the chains go in one at a time with their rules.
	chains := make([]*nftables.Chain, len(tbl.Chains))
	for i := range tbl.Chains {
		c, err := b.addChain(t, &tbl.Chains[i])
		if err != nil {
			return fmt.Errorf("chain %q: %w", tbl.Chains[i].Name, err)
		}
		chains[i] = c
	}
	for i := range tbl.Chains {
		if err := b.addChainRules(t, sets, chains[i], tbl, &tbl.Chains[i]); err != nil {
			return fmt.Errorf("chain %q: %w", tbl.Chains[i].Name, err)
		}
	}

	return nil
}

func lowerChainShell(t *nftables.Table, chain *firewall.Chain) (*nftables.Chain, error) {
	c := &nftables.Chain{
		Name:  chain.Name,
		Table: t,
	}
	if chain.IsBase {
		hooknum, err := lowerHook(t.Family, chain.Hook)
		if err != nil {
			return nil, err
		}
		policy, err := lowerPolicy(chain.Policy)
		if err != nil {
			return nil, err
		}
		chainType, err := lowerChainType(chain.Type)
		if err != nil {
			return nil, err
		}
		c.Type = chainType
		c.Hooknum = hooknum
		c.Priority = new(nftables.ChainPriority(chain.Priority))
		c.Policy = &policy
	}
	return c, nil
}

// addChain adds one chain, with its hook and policy when it is a base chain,
// and none of its rules: applyTable adds the rules once every chain exists.
func (b nftBatch) addChain(t *nftables.Table, chain *firewall.Chain) (*nftables.Chain, error) {
	c, err := lowerChainShell(t, chain)
	if err != nil {
		return nil, err
	}
	return b.conn.AddChain(c), nil
}

// addChainRules lowers each term of chain into rules of c. applyTable calls
// it only after addChain added every chain of the table.
func (b nftBatch) addChainRules(t *nftables.Table, sets map[string]*nftables.Set, c *nftables.Chain, tbl *firewall.Table, chain *firewall.Chain) error {
	var topology *firewall.NetworkTopology
	if tbl != nil {
		topology = tbl.Topology
	}
	ctx := &lowerCtx{
		conn:       b.conn,
		table:      t,
		sets:       sets,
		topology:   topology,
		chainHooks: chainReachableHooks(tbl, chain),
		hasHooks:   true,
	}
	for i := range chain.Terms {
		term := &chain.Terms[i]
		// A term is usually one rule, and is two in an inet table when an
		// action rewrites a network-header field: lowerTerm carries why.
		// Every rule of a term takes the term's name, which is what lets
		// mergeRuleCounters put the two rules' packets back under the one
		// term the operator wrote.
		rules, err := lowerTerm(ctx, term)
		if err != nil {
			return fmt.Errorf("term %q: %w", term.Name, err)
		}
		for _, rule := range rules {
			exprs := rule.exprs
			var userData []byte
			if !term.SuppressCounter {
				// Ensure the rule carries at least one counter expression so
				// `show firewall ruleset` can always report per-term packet and
				// byte counts. The counter goes at the term's match/action
				// boundary, which is what makes it count the term's own packets:
				// nftables evaluates a rule from left to right and abandons it at
				// the first match that fails, so a counter ahead of the matches
				// counts every packet the chain offered this rule (loweredRule,
				// lower_linux.go). If the operator already declared an explicit
				// `counter` action (lowered to an expr.Counter in the actions),
				// use theirs -- a second one would give us two Counter exprs on
				// the wire and readRuleCounter would silently pick whichever
				// comes first, making any named/explicit counter inaccessible.
				if !hasCounterExpr(exprs) {
					exprs = rule.withCounter()
				}
				userData = []byte(term.Name)
			}
			b.conn.AddRule(&nftables.Rule{
				Table:    t,
				Chain:    c,
				Exprs:    exprs,
				UserData: userData,
			})
		}
	}
	return nil
}

// hasCounterExpr reports whether the lowered expression list already
// contains a counter expression -- avoids double-Counter rules when the
// operator declared `counter` explicitly in the term's `then` block.
func hasCounterExpr(exprs []expr.Any) bool {
	for _, e := range exprs {
		if _, ok := e.(*expr.Counter); ok {
			return true
		}
	}
	return false
}

// applySet registers the set on the nftables connection and returns the
// *nftables.Set so applyTable can expose it to addChainRules via the sets
// map. The returned pointer carries the kernel-assigned ID (allocated
// inside conn.AddSet) that expr.Lookup needs.
func (b nftBatch) applySet(t *nftables.Table, s *firewall.Set) (*nftables.Set, error) {
	nftSet, elements, err := lowerSet(t, s)
	if err != nil {
		return nil, err
	}
	if err := b.conn.AddSet(nftSet, elements); err != nil {
		return nil, fmt.Errorf("add set: %w", err)
	}
	return nftSet, nil
}

func (b nftBatch) applyFlowtable(t *nftables.Table, ft *firewall.Flowtable) error {
	hooknum, err := lowerFlowtableHook(ft.Hook)
	if err != nil {
		return err
	}
	b.conn.AddFlowtable(&nftables.Flowtable{
		Table:    t,
		Name:     ft.Name,
		Hooknum:  hooknum,
		Priority: new(nftables.FlowtablePriority(ft.Priority)),
		Devices:  ft.Devices,
	})
	return nil
}

// ListTables returns current ze_* tables from the kernel, each populated
// with its chains (and per-chain term names), sets (including elements),
// and flowtables. Term matches/actions are intentionally left empty:
// the forward lowering is not bijective, so faithfully reversing it is
// not possible without extra metadata beyond what nftables stores.
// Operators who need the full rule body consult config.
func (b *backend) ListTables() ([]firewall.Table, error) {
	return b.readTables()
}

// GetCounters returns per-term packet/byte counter values for a table.
// Each rule carries its term name in UserData (set by addChainRules) and an
// anonymous counter expression that sits after the term's matches, ahead of
// its actions (also set by addChainRules). readRuleCounter decodes both; rules
// lacking either (e.g. inserted out-of-band) surface with empty Name and
// zeroes.
//
// One term can hold more than one rule, so the counters of the rules
// sharing a term name are summed into one entry: the result is one row per
// TERM, which is the unit the operator wrote and the unit every caller
// looks up by.
func (b *backend) GetCounters(tableName string) ([]firewall.ChainCounters, error) {
	tables, err := b.conn.ListTables()
	if err != nil {
		return nil, fmt.Errorf("firewallnft: list tables: %w", err)
	}

	var target *nftables.Table
	for _, t := range tables {
		if t.Name == tableName {
			target = t
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("firewallnft: table %q not found", tableName)
	}

	chains, err := b.conn.ListChainsOfTableFamily(target.Family)
	if err != nil {
		return nil, fmt.Errorf("firewallnft: list chains: %w", err)
	}

	tableChains := make([]*nftables.Chain, 0, len(chains))
	rulesByChain := make(map[string][]*nftables.Rule, len(chains))
	for _, c := range chains {
		if c.Table == nil {
			continue
		}
		if c.Table.Name != tableName {
			continue
		}
		rules, err := b.conn.GetRules(target, c)
		if err != nil {
			return nil, fmt.Errorf("firewallnft: get rules for chain %q: %w", c.Name, err)
		}
		tableChains = append(tableChains, c)
		rulesByChain[c.Name] = rules
	}
	return collectChainCounters(tableChains, rulesByChain), nil
}

// collectChainCounters builds per-chain term counters for every operator chain
// in chains, attributing counters on synthetic _ze_dyn_*_act helper rules back
// to the owning operator chain and omitting synthetic helper chains from the
// result.
func collectChainCounters(chains []*nftables.Chain, rulesByChain map[string][]*nftables.Rule) []firewall.ChainCounters {
	result := make([]firewall.ChainCounters, 0, len(chains))
	for _, c := range chains {
		if firewall.IsDynamicHelperChain(c.Name) {
			continue
		}
		opRules := rulesByChain[c.Name]
		expanded := make([]*nftables.Rule, 0, len(opRules))
		seenDynTargets := make(map[string]bool)
		for _, r := range opRules {
			if len(r.UserData) == 0 {
				target := ruleJumpTarget(r)
				if firewall.IsDynamicHelperChain(target) {
					if !seenDynTargets[target] {
						seenDynTargets[target] = true
						expanded = append(expanded, collectDynamicHelperRules(target, rulesByChain)...)
					}
					continue
				}
			}
			expanded = append(expanded, r)
		}
		result = append(result, firewall.ChainCounters{
			Chain: c.Name,
			Terms: mergeRuleCounters(expanded),
		})
	}
	return result
}

// ruleJumpTarget returns the target chain name when r carries a Jump or Goto
// verdict, or "" otherwise.
func ruleJumpTarget(r *nftables.Rule) string {
	for _, e := range r.Exprs {
		v, ok := e.(*expr.Verdict)
		if !ok {
			continue
		}
		// Only jump and goto verdicts transfer control to another chain.
		//exhaustive:ignore
		switch v.Kind {
		case expr.VerdictJump, expr.VerdictGoto:
			return v.Chain
		}
	}
	return ""
}

// collectDynamicHelperRules walks synthetic _ze_dyn_ helper chains reachable
// from startChain and collects every rule carrying non-empty UserData (the
// single final action rule of the operator term). A visited set prevents
// revisiting a shared _act chain reached through multiple goto branches.
func collectDynamicHelperRules(startChain string, rulesByChain map[string][]*nftables.Rule) []*nftables.Rule {
	if !firewall.IsDynamicHelperChain(startChain) {
		return nil
	}
	visited := make(map[string]bool)
	queue := []string{startChain}
	var found []*nftables.Rule
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		if visited[curr] {
			continue
		}
		visited[curr] = true
		for _, hr := range rulesByChain[curr] {
			if len(hr.UserData) > 0 {
				found = append(found, hr)
				continue
			}
			target := ruleJumpTarget(hr)
			if firewall.IsDynamicHelperChain(target) && !visited[target] {
				queue = append(queue, target)
			}
		}
	}
	return found
}

// mergeRuleCounters turns one chain's kernel rules into one TermCounter per
// TERM, in rule order.
//
// A term becomes more than one rule when an action needs an address family
// (lowerTerm, lower_linux.go), and every one of those rules carries the term's
// name. Their packets are summed back into the one term the operator wrote:
// every caller keys the result by name (handleShowFirewallRuleset in
// cmd_show.go, the web firewall page), so a second row for one term would
// replace the first and report one family's packets as the term's total.
//
// A rule carrying no name was not programmed by ze, so each one stays its own
// row and stays visible.
func mergeRuleCounters(rules []*nftables.Rule) []firewall.TermCounter {
	terms := make([]firewall.TermCounter, 0, len(rules))
	at := make(map[string]int, len(rules))
	for _, r := range rules {
		tc := readRuleCounter(r)
		if tc.Name == "" {
			terms = append(terms, tc)
			continue
		}
		first, seen := at[tc.Name]
		if !seen {
			at[tc.Name] = len(terms)
			terms = append(terms, tc)
			continue
		}
		terms[first].Packets += tc.Packets
		terms[first].Bytes += tc.Bytes
	}
	return terms
}

// readRuleCounter extracts the term name (from Rule.UserData) and the
// first Counter expression's packet/byte values, for ONE rule. Rules
// programmed outside ze (no UserData, no Counter) return a zero-valued
// TermCounter with an empty Name, and the caller still surfaces each one
// so a rule ze did not write is visible rather than dropped.
func readRuleCounter(r *nftables.Rule) firewall.TermCounter {
	tc := firewall.TermCounter{Name: string(r.UserData)}
	for _, e := range r.Exprs {
		ctr, ok := e.(*expr.Counter)
		if !ok {
			continue
		}
		tc.Packets = ctr.Packets
		tc.Bytes = ctr.Bytes
		break
	}
	return tc
}

// Close releases resources. nftables.Conn has no explicit close.
func (b *backend) Close() error {
	return nil
}
