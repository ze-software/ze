// Design: docs/architecture/config/apply-ordering.md -- a commit makes a lost VRF device again
// Related: instance_validate.go -- lostInstance, the code under test
// Related: instance_undo_test.go -- startRule and commitRun, which apply the plan
// Related: adoption_test.go -- windowRouter

package iface

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// networkRedRoute is networkRed with a block that is not for the interface component.
const networkRedRoute = `{"network":{"instance":{"red":{"table":"1001","interface":["dum0"],"static":{"route":{"0.0.0.0/0":{}}}}}}}`

// addRoute is a commit that changes nothing but a block of red.
func addRoute(root string) instanceChange {
	return instanceChange{active: root, candidate: root, from: networkRed, to: networkRedRoute}
}

// loseRed deletes the VRF device red as an operator does by hand. It turns off the check of the
// places, because it is the operator who puts dum0 in the default instance.
func loseRed(t *testing.T, k *ruleKernel) {
	t.Helper()
	k.allowed = nil
	require.NoError(t, k.DeleteInterface("red"))
	require.Zero(t, k.ifaces["dum0"].masterIndex)
	k.log = nil
}

// VALIDATES: spec-vrf-4 AC-30 -- a commit that moves no interface plans place-interfaces and
// configure-interfaces when the VRF device of a named instance is absent, or has another type or
// another table. Both come before the management boundary, and so before each engine. With the
// device there, and with no named instance, the plan is as before.
// PREVENTS: a route of an instance that is applied while the instance has no device.
//
// MUTATION: drop the call of lostInstance from decomposeIfaceOperations, and the lost devices
// plan nothing. Compare no table in lostInstance, and "another table" plans nothing. Drop
// placedByConfigure from the condition, and "another backend" is refused. Drop hasInstances from
// lostInstance, and "no named instance" ends the test in a panic.
func TestLostDevicePlansPlaceInterfaces(t *testing.T) {
	withCard := strings.Replace(dum0Root, `"dummy"`, `"ethernet":{"eth0":{}},"dummy"`, 1)
	otherMTU := strings.Replace(dum0Root, `"dum0":{`, `"dum0":{"mtu":"1400",`, 1)
	otherBackend := strings.Replace(dum0Root, `"backend":"test"`, `"backend":"other"`, 1)
	const engine = "section-apply"
	both := []string{"place-interfaces", "configure-interfaces", engine}

	there := func(k *instanceKernel) { k.addVRF("red", 1001, instanceAlias, LinkStateUp) }
	absent := func(*instanceKernel) {}
	unread := func(k *instanceKernel) { k.readErr = errInstanceWrite }
	for _, tc := range []struct {
		name   string
		change instanceChange
		kernel func(k *instanceKernel)
		want   []string
	}{
		{"the device is there", addRoute(dum0Root), there, []string{engine}},
		{"the device is there, with a network card", addRoute(withCard), there, []string{engine}},
		{"no device", addRoute(dum0Root), absent, both},
		{"no device, with a network card", addRoute(withCard), absent, both},
		{"no device, and an MTU", instanceChange{active: dum0Root, candidate: otherMTU, from: networkRed, to: networkRed}, absent, both},
		{"another type", addRoute(dum0Root), func(k *instanceKernel) {
			k.ifaces["red"] = fakeIface{name: "red", linkType: TypeDummy, index: 90, state: LinkStateUp}
		}, both},
		{"another table", addRoute(dum0Root), func(k *instanceKernel) { k.addVRF("red", 1002, instanceAlias, LinkStateUp) }, both},
		{
			"another backend", instanceChange{active: dum0Root, candidate: otherBackend, from: networkRed, to: networkRedRoute},
			unread, []string{"configure-interfaces", engine},
		},
		{
			"no named instance", instanceChange{active: dum0Root, candidate: otherMTU, from: networkNone, to: networkNone},
			unread, []string{"configure-interfaces", engine},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newInstanceKernel(t, instanceLinks()...)
			tc.kernel(k)
			installBackend(t, k)
			ops := tc.change.plan(t, tx.SectionApplyNode("static", nil))
			assert.Equal(t, tc.want, describeOperations(ops))
			assert.Equal(t, len(ops)-1, tx.ManagementBoundaryIndex(ops), "only the engine comes after the management boundary")
			assert.Empty(t, tx.DisturbedAddresses(ops))
		})
	}
}

// VALIDATES: spec-vrf-4 AC-30 -- a commit is refused when nothing says whether the VRF device of
// a named instance is there, and the refusal names the instance and a command.
// PREVENTS: a failed read that is taken for an absent device, or for one that is there.
//
// MUTATION: answer false and no error from any one of the refusals of lostInstance.
func TestUnreadDevicesRefuseTheCommit(t *testing.T) {
	const unknown = "network instance red: Ze cannot tell whether its VRF device is there"
	k := newInstanceKernel(t, instanceLinks()...)
	k.addVRF("red", 1001, instanceAlias, LinkStateUp)
	change := addRoute(dum0Root)
	refused := func(b Backend) error {
		installBackend(t, b)
		ops, err := decomposeIfaceOperations(t.Context(), change.request())
		assert.Empty(t, ops)
		return err
	}

	for _, cause := range []error{errInstanceWrite, ErrBackendNotReady} {
		k.readErr = cause
		err := refused(k)
		assertBondOperErr(t, err, unknown, "the list of the VRF devices failed", "fix: "+fixListVRF)
		require.ErrorIs(t, err, cause)
	}
	assertBondOperErr(t, refused(nil), unknown, "no interface backend is loaded", "fix: "+fixInstanceRestart)
	assertBondOperErr(t, refused(plainBackend{k}), "network instance red: the interface backend cannot hold a named network instance")
}

// VALIDATES: spec-vrf-4 AC-30 -- a commit that adds only a route to an instance makes its lost
// VRF device again, with its table, and puts its interface back with its addresses. A device of
// somebody else under the name refuses the commit, which changes nothing.
// PREVENTS: an instance that stays broken until a restart, and a device of the operator that a
// commit deletes.
//
// MUTATION: drop the call of lostInstance from decomposeIfaceOperations, and the plan is empty.
func TestBlockCommitMakesLostDevice(t *testing.T) {
	const create = "create red 1001 " + instanceAlias
	for _, tc := range []struct {
		name string
		// instead is what has the name after the device is lost.
		instead func(k *ruleKernel)
		log     []string
		refusal string
	}{
		{name: "absent", instead: func(*ruleKernel) {}, log: []string{create, "join dum0 red"}},
		{
			name:    "another table",
			instead: func(k *ruleKernel) { k.addVRF("red", 1002, instanceAlias, LinkStateUp) },
			log:     []string{"delete red", create, "join dum0 red"},
		},
		{
			name: "another type",
			instead: func(k *ruleKernel) {
				k.ifaces["red"] = fakeIface{name: "red", linkType: TypeDummy, index: 90, state: LinkStateUp}
			},
			refusal: "network instance red: the kernel has a device of type dummy of that name",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			change := addRoute(dum0Root)
			r := startRule(t, &change)
			healthy := r.k.state()
			loseRed(t, r.k)
			tc.instead(r.k)
			lost := r.k.state()
			require.NoError(t, r.candidate.readHeld(r.running))

			ops := change.plan(t)
			require.Equal(t, []string{"place-interfaces", "configure-interfaces"}, describeOperations(ops))
			if tc.refusal != "" {
				assertBondOperErr(t, r.apply(&ops[0]), tc.refusal)
				assert.Equal(t, lost, r.k.state())
				return
			}
			for i := range ops {
				require.NoError(t, r.apply(&ops[i]), "%s after %v", ops[i].ID, r.k.log)
			}
			checkSequence(t, r.k.log, tc.log...)
			assert.Equal(t, healthy, r.k.state())
		})
	}
}

// VALIDATES: the look at the kernel refuses no return to the earlier config. When nothing lists the
// VRF devices, or a device that Ze did not make is in the way, the plan is the one without the
// look, and one warning gives the command. The next placement that succeeds clears it.
// PREVENTS: a confirmed commit that cannot be undone because of what somebody did in the kernel.
//
// MUTATION: call lostInstance for ReloadReverts or for ReloadRejected, and the unread cases are
// refused. Drop refusedDevice from lostInstanceOnReturn, and the other cases plan
// place-interfaces. Drop the ClearWarning of placeInterfaces, and the warning stays.
func TestReturnGoesOnWithoutTheDevices(t *testing.T) {
	require.Contains(t, diagnostic.EventCodes(), codeDoctorInstanceDevice)
	otherMTU := strings.Replace(dum0Root, `"dum0":{`, `"dum0":{"mtu":"1400",`, 1)
	const unread = "Ze cannot tell whether its VRF device is there"
	for _, tc := range []struct {
		name    string
		kernel  func(k *instanceKernel)
		absent  bool // No backend is loaded.
		message string
		fix     string
	}{
		{name: "the list fails", kernel: func(k *instanceKernel) { k.readErr = errInstanceWrite }, message: unread, fix: fixListVRF},
		{name: "the backend is not ready", kernel: func(k *instanceKernel) { k.readErr = ErrBackendNotReady }, message: unread, fix: fixListVRF},
		{name: "no backend", kernel: func(*instanceKernel) {}, absent: true, message: unread, fix: fixInstanceRestart},
		{
			name: "another type",
			kernel: func(k *instanceKernel) {
				k.ifaces["red"] = fakeIface{name: "red", linkType: TypeDummy, index: 90, state: LinkStateUp}
			},
			message: "the kernel has a device of type dummy of that name", fix: "ip link delete red",
		},
		{
			name:    "a VRF device of somebody else",
			kernel:  func(k *instanceKernel) { k.addVRF("red", 1002, "", LinkStateUp) },
			message: "the kernel has a VRF device with table 1002", fix: "ip link delete red",
		},
		{
			name:    "the table is taken",
			kernel:  func(k *instanceKernel) { k.addVRF("blue", 1001, "", LinkStateUp) },
			message: "the VRF device blue has its table 1001", fix: "ip link delete blue",
		},
	} {
		for _, cause := range []tx.ReloadCause{tx.ReloadReverts, tx.ReloadRejected} {
			t.Run(tc.name+", "+string(cause), func(t *testing.T) {
				report.ResetForTest()
				t.Cleanup(report.ResetForTest)
				k := newInstanceKernel(t, instanceLinks()...)
				tc.kernel(k)
				planned := func(change instanceChange) []string {
					req := change.request()
					req.Origin = tx.ReloadOrigin{Cause: cause, Trial: 1}
					ops, err := decomposeIfaceOperations(t.Context(), req)
					require.NoError(t, err)
					return describeOperations(ops)
				}
				if tc.absent {
					installBackend(t, nil)
				} else {
					installBackend(t, k)
					assert.Equal(t, []string{"configure-interfaces"},
						planned(instanceChange{active: otherMTU, candidate: dum0Root, from: networkRedRoute, to: networkRed}))
				}
				assert.Empty(t, planned(instanceChange{active: dum0Root, candidate: dum0Root, from: networkRedRoute, to: networkRed}))

				raised := report.Warnings()
				require.Len(t, raised, 1)
				assert.Equal(t, codeDoctorInstanceDevice, raised[0].Code)
				assert.Contains(t, raised[0].Message, tc.message)
				assert.Equal(t, tc.fix, raised[0].Fix)

				k.readErr = nil
				for _, name := range []string{"red", "blue"} {
					delete(k.ifaces, name)
					delete(k.tables, name)
				}
				k.place(instancesConfig(t, instance("red", 1001, "dum0")), nil, nil)
				assert.Empty(t, report.Warnings())
			})
		}
	}
}

// VALIDATES: the return to the earlier config, at the end of a confirmed commit, makes a VRF
// device again that somebody deleted in the window.
// PREVENTS: a revert that ends with an instance that has no device.
//
// MUTATION: drop the call of lostInstance from decomposeIfaceOperations, and red stays away.
func TestRevertMakesLostDevice(t *testing.T) {
	const (
		earlier = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `}}}`
		made    = earlier + " " // The same interfaces: windowRouter finds the network root by this text.
	)
	r := newWindowRouter(t, nil)
	r.networks = map[string]string{earlier: networkRed, made: networkRedRoute}
	require.NoError(t, r.reload(earlier, tx.ReloadApplies))
	healthy := r.k.state()
	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(made)))
	loseRed(t, r.k)

	require.NoError(t, r.window.Abort("alice"))
	r.wait(t)
	assert.Equal(t, healthy, r.k.state())
}
