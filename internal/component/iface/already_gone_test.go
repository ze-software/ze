package iface

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// stuckBackend refuses each removal, and what it was to remove is still there.
type stuckBackend struct{ *strictBackend }

func (b *stuckBackend) DeleteInterface(string) error       { return errInstanceWrite }
func (b *stuckBackend) RemoveAddress(string, string) error { return errInstanceWrite }

// handBackend is a kernel in which somebody removes each thing right before Ze does.
type handBackend struct {
	*strictBackend
	first []string
}

func (b *handBackend) DeleteInterface(name string) error {
	b.first = append(b.first, name)
	if err := b.strictBackend.DeleteInterface(name); err != nil {
		return err
	}
	return b.strictBackend.DeleteInterface(name)
}

func (b *handBackend) RemoveAddress(device, cidr string) error {
	b.first = append(b.first, device+" "+cidr)
	if err := b.strictBackend.RemoveAddress(device, cidr); err != nil {
		return err
	}
	return b.strictBackend.RemoveAddress(device, cidr)
}

// portBackend refuses to free a port that is not there, as the kernel does.
type portBackend struct{ *fakeBackend }

func (b *portBackend) free(port string) error {
	if _, present := b.ifaces[port]; !present {
		return fmt.Errorf("free %s: %w", port, errStrict)
	}
	return nil
}

func (b *portBackend) BridgeDelPort(port string) error {
	if err := b.free(port); err != nil {
		return err
	}
	return b.fakeBackend.BridgeDelPort(port)
}

func (b *portBackend) BondDelMember(port string) error {
	if err := b.free(port); err != nil {
		return err
	}
	return b.fakeBackend.BondDelMember(port)
}

// unlistedBackend has a bridge that no read reports, as the VPP backend does.
type unlistedBackend struct{ *stuckBackend }

func (b *unlistedBackend) HoldsUnlisted(name string) bool { return name == "br0" }

func newStrictBackend(links ...fakeIface) *strictBackend {
	b := &strictBackend{&fakeBackend{}}
	b.ensureMaps()
	for _, link := range links {
		b.ifaces[link.name] = link
	}
	return b
}

func stopOn(_ string, err error) ([]error, bool) { return []error{err}, false }

// VALIDATES: an interface or an address that somebody removed before the commit counts as
// removed, and the undo does not make it. A removal that fails for another reason fails.
// PREVENTS: a commit, or the revert of a `commit confirmed` window, that fails because an
// operator was first, and an undo that brings back what the operator removed.
//
// MUTATION: answer err at once in unlessUndone, and each apply fails. Drop the test of removed
// from the undo of remove-interface or remove-address, and dum0 or its address is back. Answer
// true at once in deviceGone or deviceHolds, and a failure is hidden or an apply fails.
func TestWhatIsAlreadyGoneCountsAsRemoved(t *testing.T) {
	const cidr = "10.0.0.1/24"
	dum0 := fakeIface{name: "dum0", linkType: "dummy"}
	for _, tc := range []struct {
		name  string
		links []fakeIface
		op    tx.ConfigOperation
	}{
		{"remove-interface", nil, ifaceInterfaceOperation(operationRemoveInterface, "dum0", TypeDummy)},
		{"remove-address", []fakeIface{dum0}, ifaceAddressOperation(operationRemoveAddress, "dum0", cidr)},
		{"remove-address, no device", nil, ifaceAddressOperation(operationRemoveAddress, "dum0", cidr)},
		{"remove-instance-address", []fakeIface{dum0}, ifaceAddressOperation(operationRemoveInstanceAddress, "dum0", cidr)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newStrictBackend(tc.links...)
			journal, err := applyIfaceOperation(&tc.op, b, b)
			require.NoError(t, err)
			assert.Empty(t, journal.Rollback())
			assert.Len(t, b.ifaces, len(tc.links))
			assert.Empty(t, b.addrs["dum0"])

			stuck := &stuckBackend{newStrictBackend(dum0)}
			stuck.addrs["dum0"] = []string{cidr}
			_, err = applyIfaceOperation(&tc.op, stuck, stuck)
			assert.ErrorIs(t, err, errInstanceWrite)
		})
	}
}

// VALIDATES: each removal of an apply and of an undo is judged by a fresh read: gone is no
// failure, still there is one, and so is a device that nobody can read. A bridge that the
// backend does not report counts as there.
// PREVENTS: a failure of the kernel that is taken for the work of an operator.
//
// MUTATION: answer err in takenAway in place of unlessUndone, and the first of each fails. Drop
// the test of readErr from unlessUndone, and "nobody can read" passes. Drop the test of
// UnlistedHolder from deviceGone, and br0 counts as gone.
func TestRemovalIsJudgedByAFreshRead(t *testing.T) {
	const cidr = "10.0.0.1/24"
	refuse := func(string) error { return errInstanceWrite }
	for name, remove := range map[string]func(b Backend) error{
		"interface": func(b Backend) error { return deleteIfThere(b, "dum0") },
		"address":   func(b Backend) error { return removeAddressIfThere(b, "dum0", cidr) },
		"mirror":    func(b Backend) error { return removeMirrorIfThere(b, "dum0") },
		"port": func(b Backend) error {
			_, err := releasePort(b, "dum0", refuse)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := &stuckBackend{newStrictBackend()}
			b.removeMirrorErr = map[string]error{"dum0": errInstanceWrite}
			require.NoError(t, remove(b), "gone")

			b.ifaces["dum0"] = fakeIface{name: "dum0", linkType: "dummy"}
			b.addrs["dum0"] = []string{cidr}
			require.ErrorIs(t, remove(b), errInstanceWrite, "still there")

			delete(b.ifaces, "dum0")
			b.getLinkErr = map[string]error{"dum0": errStrict}
			b.listErr = errStrict
			require.ErrorIs(t, remove(b), errInstanceWrite, "nobody can read")
		})
	}
	b := &unlistedBackend{&stuckBackend{newStrictBackend()}}
	require.ErrorIs(t, deleteIfThere(b, "br0"), errInstanceWrite)
	require.NoError(t, deleteIfThere(b, "br1"))
}

// VALIDATES: an apply goes on when somebody removes an address or an interface between the
// listing and the write.
// PREVENTS: a commit that fails over a removal that has happened.
//
// MUTATION: call RemoveAddress in place of removeAddress in the stale address step, or
// DeleteInterface in place of deleteDevice in the prune step, and the apply has an error.
func TestApplyGoesOnWhenSomebodyIsFirst(t *testing.T) {
	b := &handBackend{strictBackend: newStrictBackend(
		fakeIface{name: "dum0", linkType: "dummy", index: 4, state: LinkStateUp},
		fakeIface{name: "dum1", linkType: "dummy", index: 5, state: LinkStateUp})}
	b.addrs["dum0"] = []string{"10.0.0.1/24", "10.0.0.2/24"}
	const unit = `"unit":{"default":{"ipv4":{"address":["10.0.0.1/24"%s]}}}`
	config := func(more, dum1 string) *ifaceConfig {
		return parsedConfig(t, `{"interface":{"backend":"test","dummy":{"dum0":{`+fmt.Sprintf(unit, more)+`}`+dum1+`}}}`, networkNone)
	}

	errs, _ := applyConfigPass(config("", ""), config(`,"10.0.0.2/24"`, `,"dum1":{}`), b)
	require.Empty(t, errs)
	assert.ElementsMatch(t, []string{"dum0 10.0.0.2/24", "dum1"}, b.first)
	assert.Equal(t, []string{"10.0.0.1/24"}, b.addrs["dum0"])
	assert.NotContains(t, b.ifaces, "dum1")
}

// VALIDATES: a port whose device somebody deleted counts as freed from its bridge or bond, and
// the undo does not put it back.
// PREVENTS: a commit that takes a port from a bridge and fails because its device is gone.
//
// MUTATION: call BridgeDelPort or BondDelMember in place of releasePort, and the release stops
// with an error. Drop the test of taken from the undo, and it adds the port.
func TestPortOfADeletedDeviceIsFree(t *testing.T) {
	previous := &ifaceConfig{
		Bridge: []bridgeEntry{{Name: "br0", Members: []string{"dum0"}}},
		Bond:   []bondEntry{{Name: "bond0", Spec: defaultBondSpec("bond0"), Members: []string{"dum1"}}},
	}
	targets := newInterfaceTargets(previous, map[string]string{"dum0": "dum0", "dum1": "dum1"})
	b := &portBackend{newStrictBackend(
		fakeIface{name: "br0", linkType: "bridge", index: 5},
		fakeIface{name: "bond0", linkType: TypeBond, index: 6}).fakeBackend}
	infos, err := b.ListInterfaces()
	require.NoError(t, err)
	journal, held := sdk.NewJournal(), indexInterfaceInfos(infos)

	errs, _, stopped := releaseRemovedBridgeMembers(&ifaceConfig{}, previous, targets, targets, held, nil, b, journal, stopOn)
	require.False(t, stopped, "%v", errs)
	_, errs, _, stopped = releaseRemovedBondMembers(&ifaceConfig{}, previous, targets, targets, held, nil, b, journal, stopOn)
	require.False(t, stopped, "%v", errs)

	assert.Empty(t, journal.Rollback())
	assert.False(t, slices.ContainsFunc(b.bridgePorts, func(c bridgePortCall) bool { return c.op == bridgePortOpAdd }))
	assert.Empty(t, b.bondMemberAdds)
}

// VALIDATES: the undo of a port that goes to a bridge accepts that somebody deleted the port.
// The undo of one that leaves accepts that somebody deleted the bridge before the commit, and
// fails when the bridge was there then.
// PREVENTS: an undo that is reported as incomplete over a device the operator deleted, and a
// port that Ze lost with nobody told.
//
// MUTATION: call BridgeDelPort in place of releasePort in enslaveBridgeMembers, and the first
// rollback has an error. Answer err at once in portReturned, and the second has one. Drop the
// test of held.has there, and the third has none.
func TestUndoOfAPortWhoseBridgeOrDeviceIsGone(t *testing.T) {
	member := &ifaceConfig{Bridge: []bridgeEntry{{Name: "br0", Members: []string{"dum0"}}}}
	targets := newInterfaceTargets(member, map[string]string{"dum0": "dum0"})
	dum0 := fakeIface{name: "dum0", linkType: "dummy", index: 4}

	b := &portBackend{newStrictBackend(dum0, fakeIface{name: "br0", linkType: "bridge", index: 5}).fakeBackend}
	journal := sdk.NewJournal()
	errs, _, stopped := enslaveBridgeMembers(member, targets, false, nil, b, journal, stopOn)
	require.False(t, stopped, "%v", errs)
	delete(b.ifaces, "dum0")
	assert.Empty(t, journal.Rollback())

	for _, tc := range []struct {
		held heldInterfaces
		want int
	}{
		{heldInterfaces{"dum0": {}}, 0},
		{heldInterfaces{"dum0": {}, "br0": {}}, 1},
	} {
		b := &portBackend{newStrictBackend(dum0).fakeBackend}
		infos, err := b.ListInterfaces()
		require.NoError(t, err)
		journal := sdk.NewJournal()
		errs, _, stopped := releaseRemovedBridgeMembers(&ifaceConfig{held: tc.held}, member, targets, targets,
			indexInterfaceInfos(infos), nil, b, journal, stopOn)
		require.False(t, stopped, "%v", errs)
		assert.Len(t, journal.Rollback(), tc.want)
	}
}

// VALIDATES: a commit that deletes a bridge somebody deleted already goes on, and its undo sets
// the port up again and makes no bridge.
// PREVENTS: an undo that fails because it puts a port in a bridge that is not there, and leaves
// the port down.
//
// MUTATION: drop the test of present from removeBridge, and the rollback has an error.
func TestBridgeThatIsAlreadyGone(t *testing.T) {
	change := ruleChanges()["a bridge goes, and its port joins"]
	r := startRule(t, &change)
	r.k.watch = nil // The operator frees the port himself.
	delete(r.k.ifaces, "br0")
	port := r.k.ifaces["dum0"]
	port.masterIndex = 0
	r.k.ifaces["dum0"] = port
	require.Equal(t, LinkStateUp, port.state)

	op := ifaceInterfaceOperation(operationRemoveInterface, "br0", TypeBridge)
	journal, err := applyResourceOperation(&op, r.candidate, r.running, r.k)
	require.NoError(t, err)
	assert.Equal(t, LinkStateDown, r.k.ifaces["dum0"].state)
	assert.Empty(t, journal.Rollback())
	assert.Equal(t, LinkStateUp, r.k.ifaces["dum0"].state)
	assert.NotContains(t, r.k.ifaces, "br0")
}

// VALIDATES: the undo of a new network instance, and that of a new cross-connect, accept that
// somebody deleted the device.
// PREVENTS: an undo that is reported as incomplete because there is nothing left to undo.
//
// MUTATION: drop unlessAbsent from the undo in openDevice, or call DeleteInterface in place of
// deleteIfThere in makeDevices or applyCrossConnects, and the rollback has an error.
func TestUndoOfADeviceThatIsGone(t *testing.T) {
	t.Run("instance", func(t *testing.T) {
		k := newRuleKernel(t, instanceLinks()...)
		journal := sdk.NewJournal()
		k.place(instancesConfig(t, instance("red", 1001)), nil, journal)
		require.Contains(t, k.ifaces, "red")
		delete(k.ifaces, "red")
		delete(k.tables, "red")
		assert.Empty(t, journal.Rollback())
		assert.NotContains(t, k.ifaces, "red")
	})
	t.Run("cross-connect", func(t *testing.T) {
		k := newRuleKernel(t)
		journal := sdk.NewJournal()
		require.NoError(t, applyCrossConnects(parsedConfig(t, ruleCross, networkNone), nil, k, k, journal))
		require.NotEmpty(t, k.ifaces)
		clear(k.ifaces)
		assert.Empty(t, journal.Rollback())
	})
}

// VALIDATES: after a refused commit, a VLAN that somebody put in a VRF device of Ze is back in
// it, up or down as it was, and follows its parent. ruleKernel judges each write on the way.
// PREVENTS: a VLAN that a refused commit leaves down, loose and in the default instance.
//
// MUTATION: drop the test of stays and sparesPort from leaves, and the apply of the previous
// config takes cust7 out of red again.
func TestVLANOfSomebodyElseIsBackAfterARefusedCommit(t *testing.T) {
	change := ruleChanges()[ruleHandChange]
	startRule(t, &change)
	ops := change.plan(t)
	for _, state := range []string{LinkStateUp, LinkStateDown} {
		t.Run(state, func(t *testing.T) {
			r := startRule(t, &change)
			if state == LinkStateDown {
				require.NoError(t, r.k.SetAdminDown(r.hand))
				require.NoError(t, r.candidate.readHeld(r.running))
			}
			before := r.k.state()
			require.Empty(t, r.commit(ops))
			assert.Equal(t, before, r.k.state())
			link := r.k.ifaces[r.hand]
			assert.Equal(t, state, link.state)
			assert.Equal(t, r.k.ifaces["red"].index, link.masterIndex)
			assert.False(t, link.loose)
		})
	}
}

// staleIndexBackend simulates a VPP backend whose cached sw_if_index now
// points at another interface and whose stale mapping has already been
// evicted, so a follow-up GetLink/ListInterfaces reports the old name absent.
type staleIndexBackend struct {
	*strictBackend
	staleErr error
}

func (b *staleIndexBackend) DeleteInterface(string) error       { return b.staleErr }
func (b *staleIndexBackend) RemoveAddress(string, string) error { return b.staleErr }

// VALIDATES: AC-8 -- takenAway propagates ErrStaleInterfaceIndex verbatim even
// when gone reports true (and preserves *opererr.Error structure across
// remove-address and remove-interface), while still tolerating genuine
// ErrInterfaceNotFound absence.
// PREVENTS: already_gone.go silently swallowing a VPP sw_if_index reuse
// refusal after resolveVerified evicts the stale name mapping.
//
// MUTATION: drop the ErrStaleInterfaceIndex check from takenAway, and every
// stale-index assertion below turns red.
func TestTakenAwayPreservesStaleIndexError(t *testing.T) {
	staleErr := opererr.Wrap(
		ErrStaleInterfaceIndex,
		"interface dum0 index 5 now belongs to dum1",
		"mutating or deleting index 5 would modify another VPP interface",
		"ze show interface",
	)

	removed, err := takenAway(staleErr, func() (bool, error) { return true, nil })
	assert.False(t, removed)
	require.ErrorIs(t, err, ErrStaleInterfaceIndex)
	opErr, isOperErr := errors.AsType[*opererr.Error](err)
	require.True(t, isOperErr)
	assert.Equal(t, staleErr.Problem(), opErr.Problem())
	assert.Equal(t, staleErr.Why(), opErr.Why())
	assert.Equal(t, staleErr.Fix(), opErr.Fix())

	// Genuine absence without stale-index collision remains tolerated.
	removed, err = takenAway(ErrInterfaceNotFound, func() (bool, error) { return true, nil })
	assert.False(t, removed)
	assert.NoError(t, err)

	// End-to-end through applyIfaceOperation for both remove-address and
	// remove-interface when GetLink/ListInterfaces report dum0 absent.
	for _, tc := range []struct {
		name string
		op   tx.ConfigOperation
	}{
		{"remove-interface", ifaceInterfaceOperation(operationRemoveInterface, "dum0", TypeDummy)},
		{"remove-address", ifaceAddressOperation(operationRemoveAddress, "dum0", "10.0.0.1/24")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &staleIndexBackend{strictBackend: newStrictBackend(), staleErr: staleErr}
			_, applyErr := applyIfaceOperation(&tc.op, b, b)
			require.ErrorIs(t, applyErr, ErrStaleInterfaceIndex)
			gotOp, ok := errors.AsType[*opererr.Error](applyErr)
			require.True(t, ok)
			assert.Equal(t, staleErr.Fix(), gotOp.Fix())
		})
	}
}
