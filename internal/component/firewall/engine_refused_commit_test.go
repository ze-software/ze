// Design: docs/architecture/firewall/README.md -- what a refused commit leaves in the dataplane, the registry and the engine
// Related: engine.go -- OnConfigApply, answerRefusedApply, OnConfigRollback
// Related: engine_failed_apply_test.go -- startConfigEngine

package firewall

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// otherOwner is a table owner beside the engine, as FlowSpec and VRRP are.
const otherOwner = "refused-commit-other-owner"

// lostText is what an operator reads when the running firewall is lost.
const lostText = "could not put the running one back"

var errTestRefusal = errors.New("the data plane refused the tables")

// scriptedBackend asks answer about each set of tables. Safe for concurrent use.
type scriptedBackend struct {
	mu       sync.Mutex
	answer   func(names []string) (taken bool, err error)
	holds    []string
	attempts int
}

func (b *scriptedBackend) Apply(desired []Table) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.attempts++
	names := tableNames(desired)
	taken, err := true, error(nil)
	if b.answer != nil {
		taken, err = b.answer(names)
	}
	if taken {
		b.holds = names
	}
	return err
}

func (b *scriptedBackend) script(answer func(names []string) (bool, error)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.answer = answer
}

func (b *scriptedBackend) state() (holds []string, attempts int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.holds), b.attempts
}

func (*scriptedBackend) ListTables() ([]Table, error)                { return nil, nil }
func (*scriptedBackend) GetCounters(string) ([]ChainCounters, error) { return nil, nil }
func (*scriptedBackend) Close() error                                { return nil }

// refuses answers a plain refusal for every set that holds the bare table name.
func refuses(bare string) func([]string) (bool, error) {
	return func(names []string) (bool, error) {
		if slices.Contains(names, tableNamePrefix+bare) {
			return false, errTestRefusal
		}
		return true, nil
	}
}

// installScripted registers one scripted backend for each name, and leaves the
// package state as it was when the test ends.
func installScripted(t *testing.T, names ...string) []*scriptedBackend {
	t.Helper()
	backends := make([]*scriptedBackend, 0, len(names))
	for _, name := range names {
		b := &scriptedBackend{}
		require.NoError(t, RegisterBackend(name, func() (Backend, error) { return b, nil }))
		backends = append(backends, b)
	}
	t.Cleanup(func() {
		setFlushOnShutdown(true)
		for _, owner := range []string{ConfigRoot, conntrackHelperOwner, otherOwner} {
			require.NoError(t, RegisterTables(owner, nil))
		}
		require.NoError(t, CloseBackend())
		for _, name := range names {
			require.NoError(t, UnregisterBackendForTest(name))
		}
	})
	return backends
}

// refusedCommitConfig is a firewall with one table. extra is more JSON members.
func refusedCommitConfig(backend, table string, flush bool, extra string) string {
	return fmt.Sprintf(`{"firewall":{"backend":%q,"flush-on-shutdown":"%t",%s"table":{%q:{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept"}}}}}}`,
		backend, flush, extra, table)
}

func commitConfig(t *testing.T, call func(string, any) error, config string) error {
	t.Helper()
	sections := []rpc.ConfigSection{{Root: ConfigRoot, Data: config}}
	require.NoError(t, call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{Sections: sections}))
	return call("ze-plugin-callback:config-apply", rpc.ConfigApplyInput{})
}

func rollBack(call func(string, any) error) error {
	return call("ze-plugin-callback:config-rollback", struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: "refused-commit"})
}

// VALIDATES: a commit that fails on a table another owner left in the registry
// changes nothing: the backend gets one apply, the tables it holds stay, the
// registry has the previous tables of the engine, and the error does not say
// that the running firewall is lost. The flush option keeps its value.
// PREVENTS: a restart of the firewall, which removes the tables of every owner,
// after a commit that the kernel only refused.
func TestCommitRefusedForAnotherOwnersTableKeepsTheFirewall(t *testing.T) {
	const name = "refused-other-owner"
	backend := installScripted(t, name)[0]
	call := startConfigEngine(t, refusedCommitConfig(name, "kept", false, ""))
	kept := []string{tableNamePrefix + "kept"}

	backend.script(refuses("others"))
	require.NoError(t, RegisterTables(otherOwner, []Table{{Name: tableNamePrefix + "others", Family: FamilyInet}}))
	require.ErrorIs(t, ApplyAll(), errTestRefusal)
	_, before := backend.state()

	err := commitConfig(t, call, refusedCommitConfig(name, "new", true, ""))
	require.ErrorContains(t, err, errTestRefusal.Error())
	require.NotContains(t, err.Error(), lostText)

	holds, attempts := backend.state()
	require.Equal(t, kept, holds)
	require.Equal(t, before+1, attempts, "a plain refusal needs no second apply")
	require.Equal(t, kept, tableNames(registeredTables(ConfigRoot)))
	require.False(t, FlushOnShutdownEnabled(), "the refused commit set the flush option")
}

// VALIDATES: a commit whose answer was lost is applied back, because the backend
// can hold the refused tables.
// PREVENTS: a refused ruleset that filters traffic until the next reconcile.
func TestCommitWithALostAnswerAppliesThePreviousTables(t *testing.T) {
	const name = "refused-lost-answer"
	backend := installScripted(t, name)[0]
	call := startConfigEngine(t, refusedCommitConfig(name, "kept", false, ""))

	backend.script(func(names []string) (bool, error) {
		if slices.Contains(names, tableNamePrefix+"new") {
			return true, fmt.Errorf("no answer: %w", ErrApplyUnconfirmed)
		}
		return true, nil
	})
	err := commitConfig(t, call, refusedCommitConfig(name, "new", true, ""))
	require.ErrorContains(t, err, "applied the previous firewall rules again")
	require.NotContains(t, err.Error(), lostText)

	holds, _ := backend.state()
	require.Equal(t, []string{tableNamePrefix + "kept"}, holds)
	require.False(t, FlushOnShutdownEnabled())
}

// VALIDATES: when the previous tables cannot be applied after a lost answer, the
// error says that the running firewall is lost, the flush option has its earlier
// value at once, and the rollback of the transaction applies the tables.
// PREVENTS: a stop that removes tables the running config asked to keep.
func TestCommitThatCannotBeUndoneIsRepairedByTheRollback(t *testing.T) {
	const name = "refused-put-back-fails"
	backend := installScripted(t, name)[0]
	call := startConfigEngine(t, refusedCommitConfig(name, "kept", false, ""))

	backend.script(func(names []string) (bool, error) {
		if slices.Contains(names, tableNamePrefix+"new") {
			return true, fmt.Errorf("no answer: %w", ErrApplyUnconfirmed)
		}
		return false, errTestRefusal
	})
	err := commitConfig(t, call, refusedCommitConfig(name, "new", true, ""))
	require.ErrorContains(t, err, lostText)
	require.False(t, FlushOnShutdownEnabled(), "the refused commit left its flush option")

	backend.script(nil)
	require.NoError(t, rollBack(call))
	holds, _ := backend.state()
	require.Equal(t, []string{tableNamePrefix + "kept"}, holds)
}

// VALIDATES: a commit that the new backend refuses loads the previous backend
// again and applies the previous tables there.
// PREVENTS: a refused backend switch that leaves the engine on the new backend.
func TestRefusedBackendSwitchLoadsThePreviousBackend(t *testing.T) {
	const oldName, newName = "refused-switch-old", "refused-switch-new"
	backends := installScripted(t, oldName, newName)
	call := startConfigEngine(t, refusedCommitConfig(oldName, "kept", false, ""))
	_, before := backends[0].state()

	backends[1].script(refuses("new"))
	err := commitConfig(t, call, refusedCommitConfig(newName, "new", false, ""))
	require.ErrorContains(t, err, errTestRefusal.Error())
	require.NotContains(t, err.Error(), lostText)

	require.Equal(t, oldName, ActiveBackendName())
	holds, attempts := backends[0].state()
	require.Equal(t, []string{tableNamePrefix + "kept"}, holds)
	require.Equal(t, before+1, attempts, "the previous backend did not get its tables again")
}

// VALIDATES: the rollback of an accepted commit puts back the tables, the flush
// option and the global options of the previous config.
// PREVENTS: sysctl values of a commit that was rolled back.
func TestRollbackOfAnAcceptedCommitPutsTheOptionsBack(t *testing.T) {
	const name = "refused-rollback-options"
	bus := &optionsBus{}
	setEventBusRef(bus)
	t.Cleanup(func() { setEventBusRef(nil) })
	backend := installScripted(t, name)[0]
	call := startConfigEngine(t, refusedCommitConfig(name, "kept", false, `"global-options":{"syn-cookies":"enable"},`))
	require.NoError(t, commitConfig(t, call, refusedCommitConfig(name, "new", true, `"global-options":{"all-ping":"enable"},`)))
	require.True(t, FlushOnShutdownEnabled())

	sent := len(bus.sent)
	require.NoError(t, rollBack(call))
	require.Equal(t, [][2]string{
		{sysctlevents.EventClearSourceDefaults, `{"source":"firewall:global-options","next":["net.ipv4.tcp_syncookies"]}`},
		{sysctlevents.EventDefault, `{"key":"net.ipv4.tcp_syncookies","value":"1","source":"firewall:global-options"}`},
	}, bus.sent[sent:])
	require.False(t, FlushOnShutdownEnabled())
	holds, _ := backend.state()
	require.Equal(t, []string{tableNamePrefix + "kept"}, holds)
}

// VALIDATES: a reload to a config with no firewall block clears the options.
// PREVENTS: a rollback to such a config that keeps the options rolled back.
func TestGlobalOptionsAreClearedForAConfigWithNoFirewall(t *testing.T) {
	bus := &optionsBus{}
	emitGlobalOptionsSysctlDefaults(bus, "", true, slogutil.DiscardLogger())
	require.Equal(t, [][2]string{{sysctlevents.EventClearSourceDefaults, `{"source":"firewall:global-options"}`}}, bus.sent)
}

// VALIDATES: the rollback of a transaction that changed nothing here undoes nothing.
// PREVENTS: a rollback that replays the journal of an earlier, accepted commit.
func TestRollbackDoesNotReplayAnEarlierCommit(t *testing.T) {
	const name = "refused-stale-journal"
	backend := installScripted(t, name)[0]
	call := startConfigEngine(t, refusedCommitConfig(name, "kept", false, ""))
	require.NoError(t, commitConfig(t, call, refusedCommitConfig(name, "new", false, "")))

	// An apply with no verify before it is accepted and changes nothing.
	require.NoError(t, call("ze-plugin-callback:config-apply", rpc.ConfigApplyInput{}))
	require.NoError(t, rollBack(call))
	holds, _ := backend.state()
	require.Equal(t, []string{tableNamePrefix + "new"}, holds)
}

// VALIDATES: an owner that reconciles while the dataplane judges a commit never gives the
// dataplane the tables of that commit once they are refused, and its own table is active.
// PREVENTS: a FlowSpec or DDoS rule that fails, or that brings a refused ruleset in, because
// it met a commit in progress.
// MUTATION: an engine that registers its tables before the apply turns the check of the
// registry red.
func TestRefusedCommitIsNeverSeenByAnotherOwner(t *testing.T) {
	const name = "refused-interleaved"
	backend := installScripted(t, name)[0]
	call := startConfigEngine(t, refusedCommitConfig(name, "kept", false, ""))
	kept, refused := []string{tableNamePrefix + "kept"}, []string{tableNamePrefix + "new"}
	together := []string{tableNamePrefix + "kept", tableNamePrefix + "others"}

	entered, blocked := make(chan struct{}, 1), make(chan struct{})
	release := sync.OnceFunc(func() { close(blocked) })
	defer release()
	var given [][]string // Every set the dataplane was asked to take from here on.
	backend.script(func(names []string) (bool, error) {
		given = append(given, names)
		if !slices.Contains(names, refused[0]) {
			return true, nil
		}
		entered <- struct{}{}
		<-blocked
		return false, errTestRefusal
	})
	committed := make(chan error, 1)
	sections := []rpc.ConfigSection{{Root: ConfigRoot, Data: refusedCommitConfig(name, "new", false, "")}}
	require.NoError(t, call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{Sections: sections}))
	go func() { committed <- call("ze-plugin-callback:config-apply", rpc.ConfigApplyInput{}) }()
	select {
	case <-entered:
	case err := <-committed:
		t.Fatalf("the commit ended before its apply: %v", err)
	}
	// Any other owner merges what the registry holds now.
	require.Equal(t, kept, tableNames(registeredTables(ConfigRoot)), "another owner can apply the tables that are being judged")

	reconciled := make(chan error, 1)
	go func() {
		_, err := ApplyTables(otherOwner, []Table{{Name: tableNamePrefix + "others", Family: FamilyInet}})
		reconciled <- err
	}()
	release()
	require.ErrorContains(t, <-committed, errTestRefusal.Error())
	require.NoError(t, <-reconciled)
	holds, _ := backend.state()
	require.Equal(t, together, holds)
	require.Equal(t, [][]string{refused, together}, given)
}

// VALIDATES: a refused commit sends no sysctl event.
// PREVENTS: global options of a config that is not running.
// MUTATION: an OnConfigApply that emits the options before the apply turns this red.
func TestRefusedCommitSendsNoOptions(t *testing.T) {
	const name = "refused-options"
	bus := &optionsBus{}
	setEventBusRef(bus)
	t.Cleanup(func() { setEventBusRef(nil) })
	backend := installScripted(t, name)[0]
	call := startConfigEngine(t, refusedCommitConfig(name, "kept", false, `"global-options":{"syn-cookies":"enable"},`))
	sent := len(bus.sent)
	require.NotZero(t, sent, "the start sent no option, so the engine does not use this bus")

	backend.script(refuses("new"))
	err := commitConfig(t, call, refusedCommitConfig(name, "new", true, `"global-options":{"all-ping":"enable"},`))
	require.ErrorContains(t, err, errTestRefusal.Error())
	require.Len(t, bus.sent, sent)
}

// VALIDATES: a commit to a backend that does not load changes nothing.
// PREVENTS: an engine with no backend, or with the tables or options of a refused config.
// MUTATION: a LoadBackend that closes the active backend before the new one is made, or an
// OnConfigApply that sets the flush option first, turns this red.
func TestCommitToABackendThatDoesNotLoadChangesNothing(t *testing.T) {
	const name, broken = "refused-load-old", "refused-load-broken"
	backend := installScripted(t, name)[0]
	require.NoError(t, RegisterBackend(broken, func() (Backend, error) { return nil, errTestRefusal }))
	t.Cleanup(func() { require.NoError(t, UnregisterBackendForTest(broken)) })
	call := startConfigEngine(t, refusedCommitConfig(name, "kept", false, ""))
	kept := []string{tableNamePrefix + "kept"}
	_, before := backend.state()

	err := commitConfig(t, call, refusedCommitConfig(broken, "new", true, ""))
	require.ErrorContains(t, err, errTestRefusal.Error())
	require.NotContains(t, err.Error(), lostText)
	require.Equal(t, name, ActiveBackendName())
	require.NotNil(t, GetBackend())
	holds, attempts := backend.state()
	require.Equal(t, kept, holds)
	require.Equal(t, before, attempts)
	require.Equal(t, kept, tableNames(registeredTables(ConfigRoot)))
	require.False(t, FlushOnShutdownEnabled())
}

// VALIDATES: a commit loads the backend its config names when another one is loaded,
// whatever the previous config named.
// PREVENTS: a commit that answers success and programs a backend its config does not name.
// MUTATION: an OnConfigApply that compares with the previous config turns this red.
func TestCommitLoadsTheBackendItNames(t *testing.T) {
	const named, loaded = "loaded-named", "loaded-other"
	backends := installScripted(t, named, loaded)
	call := startConfigEngine(t, refusedCommitConfig(named, "kept", false, ""))
	// What a refused switch leaves when the previous backend does not load again.
	require.NoError(t, LoadBackend(loaded))

	require.NoError(t, commitConfig(t, call, refusedCommitConfig(named, "new", false, "")))
	require.Equal(t, named, ActiveBackendName())
	holds, _ := backends[0].state()
	require.Equal(t, []string{tableNamePrefix + "new"}, holds)
	_, attempts := backends[1].state()
	require.Zero(t, attempts)
}

// VALIDATES: the first commit after a start with no firewall leaves no table, no registered
// table and no backend when it is refused, when its answer is lost, and when it is rolled
// back. A backend that holds a table of another owner stays.
// PREVENTS: a refused first ruleset that filters traffic, and the withdrawal of another
// owner that finds no backend to remove its table.
// MUTATION: OnConfigApply without unloadNewBackend turns the first three cases red, and a
// closeUnusedBackend that does not read LastApplied turns the last one red.
func TestFirstCommitThatDoesNotStand(t *testing.T) {
	const name = "refused-first"
	others := []string{tableNamePrefix + "others"}
	for title, tt := range map[string]struct {
		answer   func([]string) (bool, error)
		accepted bool
		other    bool
	}{
		"refused": {answer: refuses("new")},
		"answer lost": {answer: func(names []string) (bool, error) {
			if slices.Contains(names, tableNamePrefix+"new") {
				return true, fmt.Errorf("no answer: %w", ErrApplyUnconfirmed)
			}
			return true, nil
		}},
		"rolled back":                            {accepted: true},
		"rolled back, another owner has a table": {accepted: true, other: true},
	} {
		t.Run(title, func(t *testing.T) {
			resetBackends()
			setActiveBackendName("") // resetBackends leaves the name of an earlier test.
			StoreLastApplied(nil)
			backend := installScripted(t, name)[0]
			call := startConfigEngine(t, `{}`)
			require.Nil(t, GetBackend(), "a start with no firewall loaded a backend")

			backend.script(tt.answer)
			err := commitConfig(t, call, refusedCommitConfig(name, "new", false, ""))
			if tt.accepted {
				require.NoError(t, err)
				if tt.other {
					_, err = ApplyTables(otherOwner, []Table{{Name: others[0], Family: FamilyInet}})
					require.NoError(t, err)
				}
				require.NoError(t, rollBack(call))
			} else {
				require.Error(t, err)
				require.NotContains(t, err.Error(), lostText)
			}

			require.Empty(t, registeredTables(ConfigRoot))
			require.True(t, FlushOnShutdownEnabled(), "the commit left its flush option")
			holds, _ := backend.state()
			if tt.other {
				require.Equal(t, others, holds)
				require.Equal(t, name, ActiveBackendName())
				return
			}
			require.Empty(t, holds)
			require.Nil(t, GetBackend(), "the backend of the commit is still loaded")
		})
	}
}

// VALIDATES: after a refused commit the registry holds the running config with the
// newest address-group dataset, and a later notice pass still follows it. An
// accepted commit whose verify read an older dataset asks for a read, which
// enforces the newest one. A rollback that the backend refuses puts the reader
// back too.
// PREVENTS: a refused config that the next notice pass or reconcile applies, and
// an address-group update that a commit undoes, refused or accepted.
// MUTATION: applyAndInstallVerifiedConfig without requestReadAll turns the
// generation after the accepted commit red.
func TestRefusedCommitKeepsTheSourcedGroups(t *testing.T) {
	const name = "refused-sourced"
	registerTestSourcedSources(t)
	installRecordingBackend(t, name)
	backend := &scriptedBackend{}
	require.NoError(t, RegisterBackend(name+"-scripted", func() (Backend, error) { return backend, nil }))
	require.NoError(t, LoadBackend(name+"-scripted"))

	mem := newMemStateStore()
	reader := newSourcedReader(slogutil.DiscardLogger())
	reader.bind(mem, newFakeIssueReporter())
	id := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/refused.txt"}
	publish := func(generation uint32, prefix string) {
		t.Helper()
		mem.putDataset(t, "listed", id, generation, []netip.Prefix{mustTestPrefix(prefix)}, nil)
	}
	pass := func(generation uint32) {
		t.Helper()
		require.False(t, reader.executePass(t.Context(), sourcedPassReq{
			groups: map[string]struct{}{"listed": {}}, generations: []uint32{generation},
		}))
	}
	parse := func(table string, previous *firewallConfig) *firewallConfig {
		t.Helper()
		cfg, err := parseAndVerifyFirewallSections([]sdk.ConfigSection{
			{Root: ConfigRoot, Data: fmt.Sprintf(`{"firewall":{"backend":%q,"table":{%q:{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"drop-listed","when":{"source-address":"@listed"},"then":{"drop":{}}}]}}}}}}`, name, table)},
			{Root: configRootPolicy, Data: `{"policy":{"address-group":{"listed":{"url":"https://lists.example.net/refused.txt"}}}}`},
		}, previous)
		require.NoError(t, err)
		return cfg
	}

	publish(1, "198.51.100.0/24")
	running := parse("running", nil)
	reader.setInitialConfig(running)
	require.False(t, reader.reconcileInitial(t.Context()))

	candidate := parse("candidate", running)
	datasets, parsed, err := reader.verifyCandidate(t.Context(), candidate)
	require.NoError(t, err)
	candidate.attachLoweredSourced(parsed, datasets)

	// A notice pass ends between the verify and the refused apply.
	publish(2, "203.0.113.0/24")
	pass(2)
	newest := registeredTables(ConfigRoot)
	require.Equal(t, []string{tableNamePrefix + "running"}, tableNames(newest))

	backend.script(refuses("candidate"))
	_, err = reader.applyAndInstallVerifiedConfig(context.Background(), candidate)
	require.ErrorIs(t, err, errTestRefusal)
	require.Equal(t, newest, registeredTables(ConfigRoot))
	publish(3, "192.0.2.0/24")
	pass(3)
	require.Equal(t, []string{tableNamePrefix + "running"}, tableNames(registeredTables(ConfigRoot)))

	// An accepted commit installs the dataset that its verify read, which is older than
	// the one enforced. It asks for a read, because no notice comes for that one again.
	backend.script(nil)
	snap, err := reader.applyAndInstallVerifiedConfig(context.Background(), candidate)
	require.NoError(t, err)
	installed := registeredTables(ConfigRoot)
	require.Equal(t, uint32(1), reader.captureSnapshot().enforcedDatasets["listed"].Pointer.Generation)
	require.False(t, reader.executePass(t.Context(), reader.takeQueued()))
	require.Equal(t, uint32(3), reader.captureSnapshot().enforcedDatasets["listed"].Pointer.Generation)
	require.NotEqual(t, installed, registeredTables(ConfigRoot))

	// The backend refuses its rollback.
	backend.script(refuses("running"))
	require.ErrorIs(t, reader.rollbackAndRestoreSnapshot(context.Background(), running, snap), errTestRefusal)
	backend.script(nil)
	publish(4, "198.51.100.128/25")
	pass(4)
	require.Equal(t, []string{tableNamePrefix + "running"}, tableNames(registeredTables(ConfigRoot)))
}
