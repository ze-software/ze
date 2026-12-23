package iface

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// addHandVLAN puts cust7, a VLAN over eth0, in the kernel.
func (k *instanceKernel) addHandVLAN(master, state string, loose bool) {
	k.ifaces["cust7"] = fakeIface{
		name: "cust7", linkType: linkTypeVLAN, index: 70, parentIndex: k.ifaces["eth0"].index,
		masterIndex: k.ifaces[master].index, state: state, loose: loose,
	}
}

// VALIDATES: a VLAN that somebody made with a name of his own, and that loses its instance,
// stays down when its parent goes up, in the run and at any time later. The undo gives it
// back as it was, up or down, and it follows its parent again. Both kernels are judged: the
// one that sets up a VLAN at once, and Linux 7.3, which does it later.
// PREVENTS: frames of a named instance that the default one routes after a cable was plugged.
//
// MUTATION: drop the loop over loosened from releaseMembers, and cust7 is up. Drop its undo,
// and cust7 is loose. Drop the test of LooseBinding from quietVLAN, and a VLAN that was down is
// up in the default instance for a moment.
func TestVLANOfSomebodyElseStaysDown(t *testing.T) {
	for _, state := range []string{LinkStateUp, LinkStateDown} {
		for _, deferred := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/deferred=%v", state, deferred), func(t *testing.T) {
				k := newInstanceKernel(t, instanceLinks()...)
				k.deferred = deferred
				red, none := instancesConfig(t, instance("red", 1001, "eth0")), instancesConfig(t)
				k.place(red, nil, nil)
				k.flush()
				k.addHandVLAN("red", state, false)
				before := k.snapshot()
				k.watch = func() {
					if link := k.ifaces["cust7"]; link.state == LinkStateUp && link.masterIndex == 0 {
						t.Errorf("cust7 is up in the default instance after %v", k.log)
					}
				}

				journal := sdk.NewJournal()
				k.place(none, red, journal)
				k.flush()
				require.NoError(t, k.SetAdminDown("eth0"))
				k.flush()
				require.NoError(t, k.SetAdminUp("eth0"))
				k.flush()
				assert.Equal(t, LinkStateDown, k.ifaces["cust7"].state)
				assert.True(t, k.ifaces["cust7"].loose)

				require.Empty(t, journal.Rollback())
				k.flush()
				assert.Equal(t, before, k.snapshot())
				assert.False(t, k.ifaces["cust7"].loose)
			})
		}
	}
}

// VALIDATES: a config that takes a VLAN that Ze left down for good sets it up, and it follows
// its parent again. One that the config disables stays as it is, and so does one that an
// operator made loose and that is up. The undo of such a config leaves the VLAN down for good.
// PREVENTS: a configured VLAN that ignores its parent, and a failed commit after which the
// kernel sets the VLAN up in the default instance.
//
// MUTATION: drop tightenVLANs from applyConfigPass, and the first is loose. Drop the test of
// Disabled there, and the second follows. Answer LooseBinding alone in isRetired, and the third
// changes. Drop the loop over u.retired from clear, and the last one is not loose.
func TestConfigTakesALeftVLAN(t *testing.T) {
	const active = `{"interface":{"backend":"test","ethernet":{"eth0":{}}}}`
	taking := func(cust7 string) string {
		return `{"interface":{"backend":"test","ethernet":{"eth0":{},"cust7":` + cust7 + `}}}`
	}
	card := fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateUp}
	for _, tc := range []struct {
		name, cust7, state, want string
		loose                    bool
	}{
		{"taken", "{}", LinkStateDown, LinkStateUp, false},
		{"disabled", `{"disable":"true"}`, LinkStateDown, LinkStateDown, true},
		{"loose by hand", "{}", LinkStateUp, LinkStateUp, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newRuleKernel(t, card)
			k.addHandVLAN("", tc.state, true)
			errs, _ := applyConfigPass(parsedConfig(t, taking(tc.cust7), networkNone), nil, k)
			require.Empty(t, errs)
			assert.Equal(t, tc.want, k.ifaces["cust7"].state)
			assert.Equal(t, tc.loose, k.ifaces["cust7"].loose)
		})
	}

	t.Run("undone", func(t *testing.T) {
		k := newRuleKernel(t, card)
		k.addHandVLAN("", LinkStateDown, true)
		useAsRunning(t, k, nil)
		t.Cleanup(func() { setResolverConfig(&ifaceConfig{}) })
		running := parsedConfig(t, active, networkNone)
		refused := parsedConfig(t, taking("{}"), ruleInstance("red", "1001", "cust7"))
		require.Empty(t, applyAndPublish(running, nil, k))
		before := k.state()
		undo, err := newConfigUndo(refused, running, k)
		require.NoError(t, err)
		require.Empty(t, applyAndPublish(refused, running, k))
		require.Equal(t, LinkStateUp, k.ifaces["cust7"].state)
		require.Equal(t, "red", k.instanceOf("cust7"))
		require.NoError(t, undo.run(otherOperations{}, running))
		require.NoError(t, undo.raise())
		assert.Equal(t, before, k.state())
	})
}

// VALIDATES: a session whose device can still be there after its end refuses the change of its
// instance, with the command to type, and its device is down. A client that stays where it is
// is not stopped.
// PREVENTS: the address of a session in another network instance.
//
// MUTATION: answer nil from stopMovedPPPoEClients. Drop setAdmin there, and wan0 is up. Drop the
// comparison of place, and wan1 is stopped.
func TestPendingSessionRefusesTheMove(t *testing.T) {
	k := newRuleKernel(t, fakeIface{name: "wan0", linkType: "ppp", index: 9, state: LinkStateUp})
	useAsRunning(t, k, nil)
	r := &commitRun{k: k, sessions: map[string]*PPPoEClient{}}
	for _, name := range []string{"wan0", "wan1"} {
		r.sessions[name] = NewPPPoEClient(PPPoEClientConfig{Name: name}, nil, loggerPtr.Load())
	}
	r.sessions["wan0"].pendingCleanup = func() error { return ErrNativePPPPending }
	next := instancesConfig(t, instance("red", 1001, "wan0"))

	err := r.release(next)
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, pppoeCleanupFix, refusal.Fix())
	assert.Contains(t, r.sessions, "wan0", "it is asked again")
	assert.Equal(t, LinkStateDown, k.ifaces["wan0"].state)
	assert.False(t, r.sessions["wan1"].stopped())
}
