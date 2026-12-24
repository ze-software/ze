// Design: docs/features/interfaces.md -- a commit fails on the first answer VPP does not give
// Related: commit_step.go -- commitStep, commitBudgets and the errors these tests read
// Related: config_apply.go -- applyConfigPass and applyBackendStep
// Related: restored_test.go -- restartedVPP, which registers the fake VPP

package iface

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The addresses of the commit that the tests refuse: dum0 changes its address, and dum1 is new.
const (
	earlierAddress = "10.9.0.1/24"
	refusedAddress = "10.9.0.2/24"
	refusedDummy   = "dum1"
	newAddress     = "10.9.1.1/24"
)

var errFakeViewClosed = errors.New("fake vpp: a request on a view that is closed")

// fakeVPP is a VPP that can leave a request unanswered, lose its connection and restart. Its
// backend offers views that keep the contract of CommitView. The hooks run with mu held.
type fakeVPP struct {
	mu sync.Mutex
	// process is what the VPP process that runs now holds. It is nil after a restart until Ze
	// loads the backend again.
	process *fakeBackend
	// gone says that Ze has no connection.
	gone bool
	// silent says which request gets no answer, and late that VPP makes that change all the same.
	silent func(request string) bool
	late   bool
	// before runs before each request of a view.
	before func(request string)
	// asked are the requests of the views, the ones of an undo after "undo ". outside are those
	// that went to the backend itself.
	asked, outside []string
}

// fakeVPPCalls sends the calls that the tests watch through ask. The others reach the fake
// directly.
type fakeVPPCalls struct {
	*fakeBackend
	ask func(request string, change func() error) error
}

func (c *fakeVPPCalls) ListInterfaces() (infos []InterfaceInfo, err error) {
	err = c.ask("list", func() error {
		infos, err = c.fakeBackend.ListInterfaces()
		for i := range infos {
			infos[i].AddressesRead = true
		}
		return err
	})
	return infos, err
}

func (c *fakeVPPCalls) GetLink(name string) (info *InterfaceInfo, err error) {
	err = c.ask("read "+name, func() error {
		info, err = c.fakeBackend.GetLink(name)
		return err
	})
	return info, err
}

func (c *fakeVPPCalls) GetInterface(name string) (*InterfaceInfo, error) {
	infos, err := c.ListInterfaces()
	if err != nil {
		return nil, err
	}
	info := findInterface(infos, name)
	if info == nil {
		return nil, fmt.Errorf("interface %s: %w", name, ErrInterfaceNotFound)
	}
	return info, nil
}

func (c *fakeVPPCalls) ListMirrors() (mirrors []MirrorState, err error) {
	err = c.ask("mirrors", func() error {
		mirrors, err = c.fakeBackend.ListMirrors()
		return err
	})
	return mirrors, err
}

func (c *fakeVPPCalls) CreateDummy(name string) error {
	return c.ask("create "+name, func() error {
		if _, exists := c.ifaces[name]; exists {
			return fmt.Errorf("fake vpp: create %s: %w", name, ErrInterfaceExists)
		}
		return c.fakeBackend.CreateDummy(name)
	})
}

func (c *fakeVPPCalls) CreateTunnel(spec TunnelSpec) error {
	return c.ask("create "+spec.Name, func() error { return c.fakeBackend.CreateTunnel(spec) })
}

func (c *fakeVPPCalls) CreateWireguardDevice(name string) error {
	return c.ask("create "+name, func() error { return c.fakeBackend.CreateWireguardDevice(name) })
}

func (c *fakeVPPCalls) ConfigureWireguardDevice(spec WireguardSpec) error {
	return c.ask("configure "+spec.Name, func() error { return c.fakeBackend.ConfigureWireguardDevice(spec) })
}

func (c *fakeVPPCalls) DeleteInterface(name string) error {
	return c.ask("delete "+name, func() error {
		delete(c.addrs, name)
		return c.fakeBackend.DeleteInterface(name)
	})
}

func (c *fakeVPPCalls) AddAddress(name, cidr string) error {
	return c.ask("add "+cidr+" to "+name, func() error {
		if slices.Contains(c.addrs[name], cidr) {
			return fmt.Errorf("fake vpp: %s has the address %s already", name, cidr)
		}
		return c.fakeBackend.AddAddress(name, cidr)
	})
}

func (c *fakeVPPCalls) RemoveAddress(name, cidr string) error {
	return c.ask("remove "+cidr+" from "+name, func() error { return c.fakeBackend.RemoveAddress(name, cidr) })
}

func (c *fakeVPPCalls) SetMTU(name string, mtu int) error {
	return c.ask("mtu "+name, func() error { return c.fakeBackend.SetMTU(name, mtu) })
}

func (c *fakeVPPCalls) SetAdminUp(name string) error {
	return c.ask("up "+name, func() error { return c.fakeBackend.SetAdminUp(name) })
}

func (c *fakeVPPCalls) SetAdminDown(name string) error {
	return c.ask("down "+name, func() error { return c.fakeBackend.SetAdminDown(name) })
}

func (c *fakeVPPCalls) SetupLCPPair(name, host string) error {
	return c.ask("pair "+name, func() error { return c.fakeBackend.SetupLCPPair(name, host) })
}

func (c *fakeVPPCalls) RemoveLCPPair(name string) error {
	return c.ask("unpair "+name, func() error { return c.fakeBackend.RemoveLCPPair(name) })
}

func (c *fakeVPPCalls) BondAddMember(bond, port string, spec BondSpec) error {
	return c.ask("bond "+port, func() error { return c.fakeBackend.BondAddMember(bond, port, spec) })
}

func (c *fakeVPPCalls) BondDelMember(port string) error {
	return c.ask("free "+port, func() error { return c.fakeBackend.BondDelMember(port) })
}

// fakeRequestReads reports whether request changes nothing in VPP.
func fakeRequestReads(request string) bool {
	return request == "list" || request == "mirrors" || strings.HasPrefix(request, "read ")
}

// viewedVPP is the backend that Ze loads. It is good for the process it was loaded for.
type viewedVPP struct {
	*fakeVPPCalls
	vpp *fakeVPP
}

func (b *viewedVPP) send(request string, change func() error) error {
	b.vpp.mu.Lock()
	defer b.vpp.mu.Unlock()
	b.vpp.outside = append(b.vpp.outside, request)
	if b.vpp.gone || b.vpp.process != b.fakeBackend {
		return ErrBackendNotConnected
	}
	return change()
}

func (b *viewedVPP) DataplaneRestarted() bool {
	b.vpp.mu.Lock()
	defer b.vpp.mu.Unlock()
	return b.vpp.process != b.fakeBackend
}

func (b *viewedVPP) OpenCommitView() CommitView {
	view := &fakeCommitView{vpp: b.vpp}
	view.fakeVPPCalls = &fakeVPPCalls{fakeBackend: b.fakeBackend, ask: view.send}
	return view
}

// fakeCommitView keeps the first missing answer and then sends nothing, as the view of ifacevpp
// does (TestCommitViewKeepsFirstMissingAnswer there).
type fakeCommitView struct {
	*fakeVPPCalls
	vpp          *fakeVPP
	kept         error
	closed, undo bool
}

func (v *fakeCommitView) send(request string, change func() error) error {
	v.vpp.mu.Lock()
	defer v.vpp.mu.Unlock()
	if v.closed {
		return errFakeViewClosed
	}
	if v.undo {
		request = "undo " + request
	}
	if v.kept != nil && !v.undo {
		return v.kept
	}
	v.vpp.asked = append(v.vpp.asked, request)
	if v.vpp.before != nil {
		v.vpp.before(request)
	}
	if v.vpp.gone || v.vpp.process != v.fakeBackend {
		return v.keep(ErrBackendNotConnected)
	}
	if v.vpp.silent == nil || !v.vpp.silent(request) {
		return change()
	}
	if v.vpp.late {
		_ = change() //nolint:errcheck // nobody hears the late answer
	}
	return v.keep(ErrBackendTimeout)
}

func (v *fakeCommitView) keep(err error) error {
	if v.kept == nil {
		v.kept = err
	}
	return err
}

func (v *fakeCommitView) MissingAnswer() error {
	v.vpp.mu.Lock()
	defer v.vpp.mu.Unlock()
	return v.kept
}

func (v *fakeCommitView) BeginUndo() bool {
	v.vpp.mu.Lock()
	defer v.vpp.mu.Unlock()
	v.kept, v.closed, v.undo = nil, false, true
	return v.vpp.gone || v.vpp.process == v.fakeBackend
}

func (v *fakeCommitView) Close() error {
	v.vpp.mu.Lock()
	defer v.vpp.mu.Unlock()
	v.closed, v.undo = true, false
	return nil
}

// startFakeVPP loads the vpp backend over a VPP that holds one NIC.
func startFakeVPP(t *testing.T) *fakeVPP {
	t.Helper()
	vpp := &fakeVPP{}
	restartedVPP(t, func(_ int, fb *fakeBackend) Backend { return vpp.connect(fb) })
	return vpp
}

// connect answers a backend for the process that runs. After a restart that is fresh.
func (v *fakeVPP) connect(fresh *fakeBackend) Backend {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.process == nil {
		v.process = fresh
	}
	b := &viewedVPP{vpp: v}
	b.fakeVPPCalls = &fakeVPPCalls{fakeBackend: v.process, ask: b.send}
	return b
}

// lose takes the connection away. The process keeps what it holds.
func (v *fakeVPP) lose() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.gone = true
}

// comeBack gives the connection back. A VPP that restarted holds nothing that Ze made.
func (v *fakeVPP) comeBack(restarted bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.gone, v.before = false, nil
	if restarted {
		v.process = nil
	}
}

// loseAt takes the connection away when a view asks request.
func (v *fakeVPP) loseAt(request string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.before = func(asked string) { v.gone = v.gone || asked == request }
}

// leave makes silent say which request gets no answer, and forgets the requests until now.
func (v *fakeVPP) leave(late bool, silent func(request string) bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.late, v.silent = late, silent
	v.asked, v.outside = nil, nil
}

func (v *fakeVPP) requests() (asked, outside []string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.asked), slices.Clone(v.outside)
}

// heldDevice is what the tests compare of one interface.
type heldDevice struct {
	mtu       int
	state     string
	paired    bool
	addresses []string
}

// holds answers what the process has. It has nothing after a restart, until Ze connects.
func (v *fakeVPP) holds() map[string]heldDevice {
	v.mu.Lock()
	defer v.mu.Unlock()
	held := make(map[string]heldDevice)
	if v.process == nil {
		return held
	}
	for name, link := range v.process.ifaces {
		_, paired := v.process.lcpPairs[name]
		held[name] = heldDevice{
			mtu: link.mtu, state: link.state, paired: paired,
			addresses: slices.Sorted(slices.Values(v.process.addrs[name])),
		}
	}
	return held
}

// once says yes to the first request that is want.
func once(want string) func(string) bool {
	done := false
	return func(request string) bool {
		if done || request != want {
			return false
		}
		done = true
		return true
	}
}

// from says yes to want and to each request after it.
func from(want string) func(string) bool {
	reached := false
	return func(request string) bool {
		reached = reached || request == want
		return reached
	}
}

func fakeVPPDummy(name string, mtu int, address string) ifaceEntry {
	return ifaceEntry{Name: name, MTU: mtu, Units: []unitEntry{{Label: "default", Addresses: []string{address}}}}
}

// earlierVPPConfig is the config that runs. An apply writes into its config, so each caller gets
// one of its own.
func earlierVPPConfig() *ifaceConfig {
	return &ifaceConfig{Backend: vppBackendName, Dummy: []ifaceEntry{fakeVPPDummy("dum0", 1400, earlierAddress)}}
}

// nextVPPConfig is the config of the commit.
func nextVPPConfig() *ifaceConfig {
	return &ifaceConfig{Backend: vppBackendName, Dummy: []ifaceEntry{
		fakeVPPDummy("dum0", 1500, refusedAddress), fakeVPPDummy(refusedDummy, 1300, newAddress),
	}}
}

// TestIfaceCommitFailsOnWedgedDataplane leaves one request in the middle of a commit unanswered.
//
// VALIDATES: AC-3 and AC-10 of spec-vpp-reply-deadline-iface-fib-static -- the commit fails with
// an error that names VPP and the command to type, what it did before is undone, no lock stays
// held, and the next commit succeeds on the same backend.
// PREVENTS: a commit that reports success while VPP holds half of it, and a router that takes no
// interface commit after one missing answer.
func TestIfaceCommitFailsOnWedgedDataplane(t *testing.T) {
	vpp := startFakeVPP(t)
	running := earlierVPPConfig()
	require.Empty(t, applyConfig(running, nil, GetBackend()))
	held := vpp.holds()
	vpp.leave(false, once("add "+newAddress+" to "+refusedDummy))

	errs := applyConfig(nextVPPConfig(), running, GetBackend())

	require.NotEmpty(t, errs)
	err := joinApplyErrors("interface config", errs)
	require.ErrorIs(t, err, ErrBackendTimeout)
	require.ErrorContains(t, err, "VPP did not answer within the limit")
	require.ErrorContains(t, err, "ze show doctor")
	assert.Equal(t, held, vpp.holds(), "VPP holds what it held before the commit")
	assert.False(t, applyIsOwed(), "the undo is over")
	for name, lock := range map[string]*sync.Mutex{"applyMu": &applyMu, "reconcileMu": &reconcileMu} {
		require.True(t, lock.TryLock(), "the refused commit still holds %s", name)
		lock.Unlock()
	}

	require.Empty(t, applyConfig(nextVPPConfig(), running, GetBackend()))
	held = vpp.holds()
	assert.Equal(t, []string{refusedAddress}, held["dum0"].addresses)
	assert.Equal(t, []string{newAddress}, held[refusedDummy].addresses)
}

// TestIfaceCommitFailsOnAnyMissingAnswer records the requests of a commit that VPP answers, and
// then runs that commit once for each of them, with that one unanswered. A change is left
// unanswered twice: VPP did not make it, and VPP made it. The tunnel is one that VPP has and that
// no config of this process knows, as after a restart of Ze.
//
// VALIDATES: AC-13 (a) to (d) -- the link facts and the listing whose error a read hides, the
// create of a device that was there, the first read of a tunnel that was there, and the last read
// of the apply. Each fails the commit with ErrBackendTimeout, and VPP then holds exactly what it
// held before: no kept tunnel, address or LCP pair goes, and no device that got no name stays.
// PREVENTS: a commit that is accepted although VPP did not do all of it, and an undo that takes
// away what was there before the commit.
//
// MUTATION: drop the last test of step.missing from applyConfigPass, and the last read is red.
// Record no undo for a missing answer in applyBackendStep, and the late changes are red. Answer
// false in madeUnanswered, and the late create is red.
func TestIfaceCommitFailsOnAnyMissingAnswer(t *testing.T) {
	prepare := func(t *testing.T) *fakeVPP {
		t.Helper()
		vpp := startFakeVPP(t)
		first := earlierVPPConfig()
		first.Tunnel = tunnelTestConfig("192.0.2.9").Tunnel
		require.Empty(t, applyConfig(first, nil, GetBackend()))
		return vpp
	}
	commit := func() []error {
		next := nextVPPConfig()
		next.Tunnel = tunnelTestConfig("192.0.2.9").Tunnel
		return applyConfig(next, earlierVPPConfig(), GetBackend())
	}

	var requests []string
	t.Run("VPP answers each request", func(t *testing.T) {
		vpp := prepare(t)
		vpp.leave(false, nil)
		require.Empty(t, commit())
		var outside []string
		requests, outside = vpp.requests()
		require.Empty(t, outside, "a request of the commit went around its view")
	})
	for _, request := range []string{"list", "read tgre0", "create dum0", "create " + refusedDummy, "pair dum0", "mtu dum0", "up " + refusedDummy} {
		require.Contains(t, requests, request, "the commit no longer covers a case of AC-13")
	}
	require.Equal(t, "mirrors", requests[len(requests)-1], "the last request must be a read that hides its error")

	for i, request := range requests {
		for _, late := range []bool{false, true} {
			if late && fakeRequestReads(request) {
				continue
			}
			t.Run(fmt.Sprintf("%d %s, late %t", i, request, late), func(t *testing.T) {
				vpp := prepare(t)
				held := vpp.holds()
				n := -1
				vpp.leave(late, func(string) bool {
					n++
					return n == i
				})

				errs := commit()

				require.NotEmpty(t, errs, "the commit was accepted")
				require.ErrorIs(t, errs[0], ErrBackendTimeout)
				assert.Equal(t, held, vpp.holds(), "VPP holds what it held before the commit")
				assert.False(t, applyIsOwed(), "the undo is over")
			})
		}
	}
}

// TestHiddenReadLeavesABondMemberInPlace leaves the read unanswered that says whether a port is in
// its bond already. The port then looks new, and the view refuses the request that adds it.
//
// VALIDATES: AC-13 (a) -- the undo of a change that was never sent does nothing.
// PREVENTS: a refused commit that takes a port out of the bond it was in before.
//
// MUTATION: drop the test of unsent from applyBackendStep.
func TestHiddenReadLeavesABondMemberInPlace(t *testing.T) {
	vpp := startFakeVPP(t)
	vpp.process.ifaces["bond0"] = fakeIface{name: "bond0", linkType: TypeBond, index: 7}
	vpp.process.ifaces["eth0"] = fakeIface{name: "eth0", linkType: zeTypeEthernet, masterIndex: 7}
	cfg := &ifaceConfig{
		Backend:  vppBackendName,
		Ethernet: []ifaceEntry{{Name: "eth0"}},
		Bond:     []bondEntry{{Spec: defaultBondSpec("bond0"), Members: []string{"eth0"}}},
	}
	cfg.Bond[0].Name = "bond0"
	vpp.leave(false, once("read eth0"))
	step, journal := openCommitStep(GetBackend()), sdk.NewJournal()
	defer step.close()

	errs, _, stopped := enslaveBondMembers(cfg, newInterfaceTargets(cfg, map[string]string{"eth0": "eth0"}),
		nil, nil, nil, nil, step.backend, journal,
		func(what string, err error) ([]error, bool) { return []error{fmt.Errorf("%s: %w", what, err)}, false })

	require.True(t, stopped, "the read was not left unanswered")
	require.ErrorIs(t, errs[0], ErrBackendTimeout)
	undone, ran := step.undo(journal)
	require.True(t, ran)
	require.Empty(t, undone)
	asked, _ := vpp.requests()
	assert.NotContains(t, asked, "undo free eth0", "the undo took the port out of its bond")
}

// TestCreateWithoutItsTagIsUndone answers the create of a loopback too late, or not the tag that
// comes after it: CreateDummy of ifacevpp is both, and answers ErrBackendTimeout either way.
//
// VALIDATES: AC-13, in an operation of its own -- a create that failed on a missing answer is
// undone, and the operation answers no undo of its own.
// PREVENTS: a loopback in VPP that no config names.
//
// MUTATION: answer err alone at the end of applyBackendStep.
func TestCreateWithoutItsTagIsUndone(t *testing.T) {
	vpp := startFakeVPP(t)
	running := earlierVPPConfig()
	require.Empty(t, applyConfig(running, nil, GetBackend()))
	held := vpp.holds()
	vpp.leave(true, once("create "+refusedDummy))
	op := ifaceInterfaceOperation(operationAddInterface, refusedDummy, TypeDummy)
	step := openCommitStep(GetBackend())

	journal, err := applyResourceOperation(&op, nextVPPConfig(), running, step.backend)
	journal, err = step.finish("interface operation", journal, err)

	require.ErrorIs(t, err, ErrBackendTimeout)
	require.Nil(t, journal)
	require.False(t, isUndoUnfinished(err))
	assert.Equal(t, held, vpp.holds())
	asked, _ := vpp.requests()
	assert.Contains(t, asked, "undo delete "+refusedDummy)
}

// TestRollbackVerdictMatchesFirewall is the interface half of the pair with
// TestFirewallVPPRollsBackOnReplyTimeout (internal/plugins/firewall/vpp), with the same two cases.
//
// VALIDATES: AC-7 -- a missing answer in the middle of an apply undoes each step before it. When
// VPP answers the undo, the earlier state is back. When it stays silent, each step of the undo is
// still tried, the error says that the undo is not over, and the earlier config stays owed until
// an apply ends the undo.
// PREVENTS: a rollback that is reported as complete although VPP never confirmed it.
//
// MUTATION: drop the append of errUndoUnfinished from commitStep.undo.
func TestRollbackVerdictMatchesFirewall(t *testing.T) {
	const failing = "add " + newAddress + " to " + refusedDummy
	for _, tt := range []struct {
		name       string
		unanswered func(string) func(string) bool
		lost       bool
	}{
		{"VPP answers the undo", once, false},
		{"VPP stays silent", from, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			vpp := startFakeVPP(t)
			running := earlierVPPConfig()
			require.Empty(t, applyConfig(running, nil, GetBackend()))
			held := vpp.holds()
			vpp.leave(false, tt.unanswered(failing))

			errs := applyConfig(nextVPPConfig(), running, GetBackend())

			require.NotEmpty(t, errs)
			err := joinApplyErrors("interface config", errs)
			require.ErrorIs(t, err, ErrBackendTimeout)
			assert.Equal(t, tt.lost, isUndoUnfinished(err), "err = %v", err)
			assert.Equal(t, tt.lost, undoIsOwed())
			assert.Equal(t, tt.lost, restoreWarned())
			asked, _ := vpp.requests()
			for _, undo := range []string{"undo delete " + refusedDummy, "undo mtu dum0", "undo remove " + refusedAddress + " from dum0"} {
				assert.Contains(t, asked, undo, "a step before the missing answer was not undone")
			}
			if tt.lost {
				require.Contains(t, vpp.holds(), refusedDummy)
				vpp.leave(false, nil)
				require.Empty(t, applyConfig(earlierVPPConfig(), running, GetBackend()), "the commit after VPP answers again")
				assert.False(t, applyIsOwed())
				assert.False(t, restoreWarned())
			}
			assert.Equal(t, held, vpp.holds())
		})
	}
}

// TestRefusedCommitCommittedAgainIsApplied refuses a commit whose first change and undo got no
// answer, so VPP still holds the earlier object, and then commits the same config again.
//
// VALIDATES: the owed undo ends before a commit is measured, so the second commit reaches VPP
// whole: a changed tunnel, a tunnel that it removes, and a changed WireGuard device.
// PREVENTS: a commit that succeeds and clears the finding while VPP keeps the earlier object,
// because it was compared with the refused config, which is the same one.
//
// MUTATION: drop the call of endOwedUndo from applyConfig.
func TestRefusedCommitCommittedAgainIsApplied(t *testing.T) {
	withTunnel := func(remote string) *ifaceConfig {
		cfg := earlierVPPConfig()
		cfg.Tunnel = tunnelTestConfig(remote).Tunnel
		return cfg
	}
	withWireguard := func(port uint16) *ifaceConfig {
		cfg := earlierVPPConfig()
		cfg.Wireguard = []wireguardEntry{{Name: "wg0", Spec: WireguardSpec{Name: "wg0", ListenPort: port, ListenPortSet: true}}}
		return cfg
	}
	remote := func(process *fakeBackend) any { return process.tunnels["tgre0"].RemoteAddress }
	port := func(process *fakeBackend) any { return process.wgConfigs["wg0"].ListenPort }
	present := func(process *fakeBackend) any {
		_, found := process.ifaces["tgre0"]
		return found
	}
	for _, tt := range []struct {
		name          string
		earlier, next func() *ifaceConfig
		unanswered    string
		read          func(*fakeBackend) any
		before, after any
	}{
		{
			"a changed tunnel", func() *ifaceConfig { return withTunnel("192.0.2.9") }, func() *ifaceConfig { return withTunnel("192.0.2.10") },
			"delete tgre0", remote, "192.0.2.9", "192.0.2.10",
		},
		{
			"a removed tunnel", func() *ifaceConfig { return withTunnel("192.0.2.9") }, earlierVPPConfig,
			"delete tgre0", present, true, false,
		},
		{
			"a changed WireGuard device", func() *ifaceConfig { return withWireguard(51820) }, func() *ifaceConfig { return withWireguard(51821) },
			"configure wg0", port, uint16(51820), uint16(51821),
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			vpp := startFakeVPP(t)
			read := func() any {
				vpp.mu.Lock()
				defer vpp.mu.Unlock()
				return tt.read(vpp.process)
			}
			running := tt.earlier()
			require.Empty(t, applyConfig(running, nil, GetBackend()))
			vpp.leave(false, from(tt.unanswered))
			require.NotEmpty(t, applyConfig(tt.next(), running, GetBackend()))
			require.True(t, undoIsOwed())
			require.True(t, restoreWarned())
			require.Equal(t, tt.before, read())

			vpp.leave(false, nil)
			require.Empty(t, applyConfig(tt.next(), running, GetBackend()))

			assert.Equal(t, tt.after, read(), "the commit was accepted, and VPP does not hold it")
			assert.False(t, applyIsOwed())
			assert.False(t, restoreWarned())
		})
	}
}

// TestEveryRefusedCommitIsTakenBack refuses two commits after each other, each one with an undo
// that VPP did not answer. Each makes an interface of its own.
//
// VALIDATES: the next connection, or the next commit, leaves VPP with exactly the config it applies.
// PREVENTS: the interface of the second refused commit that stays in VPP, because only the first
// refused one was remembered.
//
// MUTATION: drop the call of endOwedUndo from applyConfig.
func TestEveryRefusedCommitIsTakenBack(t *testing.T) {
	const secondDummy, secondAddress = "dum9", "10.9.9.1/24"
	for _, tt := range []struct {
		name string
		pay  func(t *testing.T, running *ifaceConfig)
	}{
		{"by a reconnect", func(_ *testing.T, running *ifaceConfig) {
			var activeCfg atomic.Pointer[ifaceConfig]
			activeCfg.Store(running)
			reconcileOnVPPReady(&activeCfg)
		}},
		{"by a later commit", func(t *testing.T, running *ifaceConfig) {
			t.Helper()
			require.Empty(t, applyConfig(earlierVPPConfig(), running, GetBackend()))
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			vpp := startFakeVPP(t)
			running := earlierVPPConfig()
			require.Empty(t, applyConfig(running, nil, GetBackend()))
			held := vpp.holds()
			vpp.leave(false, from("add "+newAddress+" to "+refusedDummy))
			require.NotEmpty(t, applyConfig(nextVPPConfig(), running, GetBackend()))
			require.Contains(t, vpp.holds(), refusedDummy)

			second := earlierVPPConfig()
			second.Dummy = append(second.Dummy, fakeVPPDummy(secondDummy, 1300, secondAddress))
			vpp.leave(false, from("add "+secondAddress+" to "+secondDummy))
			require.NotEmpty(t, applyConfig(second, running, GetBackend()))
			require.Contains(t, vpp.holds(), secondDummy)
			require.True(t, undoIsOwed())
			require.True(t, restoreWarned())

			vpp.leave(false, nil)
			tt.pay(t, running)

			assert.Equal(t, held, vpp.holds(), "VPP holds a part of a refused commit")
			assert.False(t, applyIsOwed())
			assert.False(t, restoreWarned())
		})
	}
}

// TestFirstCommitThatIsRefusedIsTakenBack refuses the first interface config, whose undo VPP did
// not answer either. No config runs then.
//
// VALIDATES: the operator gets a finding, and the next commit removes what the first one made.
// PREVENTS: an interface in VPP that no config names and that nothing reports.
//
// MUTATION: owe the undo in applyConfig only when a config ran before.
func TestFirstCommitThatIsRefusedIsTakenBack(t *testing.T) {
	vpp := startFakeVPP(t)
	vpp.leave(false, from("add "+newAddress+" to "+refusedDummy))
	require.NotEmpty(t, applyConfig(nextVPPConfig(), nil, GetBackend()))
	require.Contains(t, vpp.holds(), refusedDummy)
	require.True(t, undoIsOwed())
	require.True(t, restoreWarned())

	vpp.leave(false, nil)
	require.Empty(t, applyConfig(earlierVPPConfig(), nil, GetBackend()))

	held := vpp.holds()
	assert.ElementsMatch(t, []string{"eth0", "dum0"}, slices.Collect(maps.Keys(held)))
	assert.Equal(t, []string{earlierAddress}, held["dum0"].addresses)
	assert.False(t, applyIsOwed())
	assert.False(t, restoreWarned())
}

// TestIfaceBudgetsFollowReplyLimit reads the budgets for a build with no limit and for several.
//
// VALIDATES: AC-12 -- the verify has room for one missing answer, and the apply for one more in
// its undo: 12 and 30 seconds at the default limit, 62 and 130 at 60 seconds, and 2 and 10 in a
// build whose backends have no limit.
// PREVENTS: a commit that ends in "context deadline exceeded" before the error that names VPP.
func TestIfaceBudgetsFollowReplyLimit(t *testing.T) {
	backendsMu.Lock()
	registered := maps.Clone(replyLimits)
	backendsMu.Unlock()
	set := func(limits map[string]func() time.Duration) {
		backendsMu.Lock()
		defer backendsMu.Unlock()
		replyLimits = limits
	}
	t.Cleanup(func() { set(registered) })

	for _, tt := range []struct {
		name          string
		limit         time.Duration
		verify, apply int
	}{
		{"no limit", 0, 2, 10},
		{"the default", 10 * time.Second, 12, 30},
		{"a part of a second counts whole", 10*time.Second + 500*time.Millisecond, 13, 32},
		{"the longest", 60 * time.Second, 62, 130},
	} {
		t.Run(tt.name, func(t *testing.T) {
			limits := map[string]func() time.Duration{}
			if tt.limit > 0 {
				limits[vppBackendName] = func() time.Duration { return tt.limit }
			}
			set(limits)
			verify, apply := commitBudgets()
			assert.Equal(t, tt.verify, verify, "verify")
			assert.Equal(t, tt.apply, apply, "apply")
		})
	}
}
