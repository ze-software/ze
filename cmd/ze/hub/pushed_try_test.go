// Design: docs/architecture/storage-backends.md -- the boot record of a pushed text

package hub

import (
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	pushedTryName   = "ze.conf"
	pushedTryStored = "set system log level info\n"
)

// pushedTryStore answers a store whose active version is pushedTryStored. Each
// call of bind answers a new handle on it, as each start has its own.
func pushedTryStore(t *testing.T) (bind func() storage.Storage) {
	t.Helper()
	raw, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { raw.Close() }) //nolint:errcheck // test cleanup
	bind = func() storage.Storage {
		return storage.BindConfigSource(raw, pushedTryName, storage.ConfigSourceStored)
	}
	require.NoError(t, publishBootText(bind(), pushedTryName, []byte(pushedTryStored)))
	return bind
}

// configKeysOf answers the configuration keys of store: the history, the
// pointers and the content. Runtime state, such as the last-stop record, is no
// configuration.
func configKeysOf(t *testing.T, store storage.Storage) map[string][]byte {
	t.Helper()
	held := snapshotStoreKeys(t, store)
	maps.DeleteFunc(held, func(key string, _ []byte) bool { return storage.RuntimeKey(key) })
	return held
}

// newTestTry answers a try of text that counts what the record calls.
func newTestTry(text string, active, failed *int) *PushedTry {
	return &PushedTry{
		Text:           []byte(text),
		KeptPath:       "/perm/ze/config-pushed.conf.refused",
		OnActive:       func() { *active++ },
		OnRecordFailed: func(error) { *failed++ },
	}
}

func setTestTry(t *testing.T, try *PushedTry) {
	t.Helper()
	SetActivePushedTry(try)
	t.Cleanup(func() { SetActivePushedTry(nil) })
}

// VALIDATES: AC-7. A refusal that depends on the host, such as a container on a Ze
// that is not root, sends a pushed text the way of every other refusal: the launcher
// starts Ze again on the stored configuration.
// PREVENTS: an exit 1, after which nobody starts a Ze that was started by hand, while
// a configuration that ran on this host is stored.
func TestPushedConfigRefusedByTheHostStartsAgain(t *testing.T) {
	refusal := diagnostic.HostVerdict(errors.New("this host cannot run it"))
	require.Nil(t, newRescueRequest(pushedTryName, RescueReasonLoadConfig, refusal), "a stored text ends the start")

	var active, failed int
	setTestTry(t, newTestTry("set system log level err\n", &active, &failed))
	request := newRescueRequest(pushedTryName, RescueReasonLoadConfig, refusal)
	require.NotNil(t, request)
	require.True(t, request.Pushed)
}

// VALIDATES: AC-13. Until Ze serves, a start with a pushed text writes no
// version and no pointer, whether a schema evolution changes the text or a newer
// Ze wrote it. The record then makes the changed text the active version, with
// the pushed bytes as its rollback. The text of a newer Ze is refused as a
// pushed one, and no older version replaces it.
// PREVENTS: a failed try that leaves its text in the store, and a downgrade
// recovery that hides the refusal of the operator's file.
func TestPushedConfigLeavesTheStoreUntilItServes(t *testing.T) {
	t.Run("evolution", func(t *testing.T) {
		defer evolveTestSetup(t)()
		registerStartEvolution(t)
		bind := pushedTryStore(t)
		var active, failed int
		text := "# ze-schema: " + evolveStartOld + "\n" + evolveStartBody
		try := newTestTry(text, &active, &failed)
		setTestTry(t, try)
		before := configKeysOf(t, bind())

		start := startUntilBNG(t, bind(), pushedTryName, []byte(text))
		require.Equal(t, "err", evolveStartLevel(start.tree), "the start runs the evolved tree")
		require.Equal(t, evolveStartRelease, zeconfig.ScanStampRelease(start.booted), "reads answer the text that runs")
		require.Equal(t, before, configKeysOf(t, bind()), "nothing is stored before Ze serves")
		require.False(t, try.Served())
		require.Zero(t, active)

		require.NoError(t, try.Record(bind(), pushedTryName, start.booted))
		require.Equal(t, 1, active)
		require.Zero(t, failed)
		stored, err := storage.ReadActiveConfig(bind(), pushedTryName)
		require.NoError(t, err)
		require.Equal(t, string(start.booted), string(stored))
		stamp, err := bind().ReadKey(zefs.KeyConfigRollback.Key(pushedTryName))
		require.NoError(t, err)
		rollback, err := bind().ReadVersion(pushedTryName, strings.TrimSpace(string(stamp)))
		require.NoError(t, err)
		require.Equal(t, text, string(rollback), "the pushed bytes stay in the history")
	})

	t.Run("newer release", func(t *testing.T) {
		defer evolveTestSetup(t)()
		t.Chdir(t.TempDir())
		resetAAABundleForTest(t)
		clearAPIEnv(t)
		withCleanRegistry(t)
		oldDir := env.Get("ze.config.dir")
		require.NoError(t, env.Set("ze.config.dir", t.TempDir()))
		t.Cleanup(func() { require.NoError(t, env.Set("ze.config.dir", oldDir)) })
		savedRescue := ConfigRescue
		t.Cleanup(func() { ConfigRescue = savedRescue })
		var requests []RescueRequest
		ConfigRescue = func(req RescueRequest) { requests = append(requests, req) }

		bind := pushedTryStore(t)
		var active, failed int
		text := "# ze-schema: 99.01.41\nset unknown-future-leaf value\n"
		setTestTry(t, newTestTry(text, &active, &failed))
		before := configKeysOf(t, bind())
		exit := runYANGConfig(bind(), pushedTryName, []byte(text), nil, 0, -1,
			false, false, "", false, "", "", false, nil)
		require.Equal(t, 1, exit)
		require.Equal(t, before, configKeysOf(t, bind()), "no older version is made active")
		require.Len(t, requests, 1)
		require.True(t, requests[0].Pushed, "the launcher starts Ze again without the mark")
	})
}

// VALIDATES: AC-7. A pushed text that needs a kernel feature this host lacks gives way to
// the stored configuration, which this kernel ran.
// PREVENTS: an exit 1 that leaves a Ze started by hand stopped.
func TestPushedConfigNeedsAKernelFeature(t *testing.T) {
	t.Chdir(t.TempDir())
	resetAAABundleForTest(t)
	clearAPIEnv(t)
	oldDir := env.Get("ze.config.dir")
	require.NoError(t, env.Set("ze.config.dir", t.TempDir()))
	t.Cleanup(func() { require.NoError(t, env.Set("ze.config.dir", oldDir)) })
	t.Cleanup(kernelcap.SnapshotForTest())
	kernelcap.EnrolForTest(kernelcap.Capability{
		Subsystem: "pushed-probe", Component: "hub", Kernel: "CONFIG_PUSHED_PROBE", ConfigLeaf: "system host",
		ModuleSource: kernelcap.SourceBuiltIn, CodeAbsent: "doctor-pushed-probe-unavailable",
		CodeUnknown: "doctor-pushed-probe-unknown", Order: 997,
		InUse: func(*zeconfig.Tree) bool { return true },
		Probe: func() kernelcap.Result { return kernelcap.Result{State: kernelcap.StateAbsent} },
	})
	savedRescue := ConfigRescue
	t.Cleanup(func() { ConfigRescue = savedRescue })
	var requests []RescueRequest
	ConfigRescue = func(req RescueRequest) { requests = append(requests, req) }

	bind := pushedTryStore(t)
	var active, failed int
	const text = "set system host pushed-router\n"
	setTestTry(t, newTestTry(text, &active, &failed))
	require.Equal(t, 1, runYANGConfig(bind(), pushedTryName, []byte(text), nil, 0, -1,
		false, false, "", false, "", "", false, nil))
	require.Len(t, requests, 1)
	require.True(t, requests[0].Pushed)
	require.ErrorContains(t, requests[0].Cause, "CONFIG_PUSHED_PROBE")
}

// VALIDATES: AC-15. When the store refuses the record, Ze says so, refuses each
// commit and goes on. Before the active pointer moved the stored text is still
// active and the taken file stays. After it, the pushed text is active and the
// file is gone.
func TestPushedConfigRecordFails(t *testing.T) {
	const text = "set system log level err\n"
	stage := func(t *testing.T, store storage.Storage) {
		_, err := storage.StageMachineCandidate(store, pushedTryName, []byte("set system log level debug\n"), time.Now())
		require.NoError(t, err)
	}
	for _, tc := range []struct {
		name   string
		moved  bool // the store refuses after the pointer moved
		stored string
	}{
		{name: "before the active pointer", stored: pushedTryStored},
		{name: "after the active pointer", moved: true, stored: text},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bind := pushedTryStore(t)
			var active, failed int
			try := newTestTry(text, &active, &failed)
			running := try.Text
			// A candidate that is already staged is what the store refuses.
			if tc.moved {
				running = []byte("set system log level warn\n")
				try.OnActive = func() { active++; stage(t, bind()) }
			} else {
				stage(t, bind())
			}
			bound := bind()
			record, err := storage.DeferBootRecord(bound, running)
			require.NoError(t, err)
			record.Start(func(view storage.Storage) error { return try.Record(view, pushedTryName, running) })
			record.Wait()

			require.Equal(t, 1, failed, "the operator is told once")
			require.Equal(t, tc.moved, active == 1)
			runs, err := storage.ReadActiveConfig(bound, pushedTryName)
			require.NoError(t, err)
			require.Equal(t, string(running), string(runs), "Ze goes on with the text it runs")
			_, err = storage.WriteCandidateVersion(bound, pushedTryName, []byte("set system log level warn\n"), time.Now())
			require.ErrorIs(t, err, storage.ErrCandidateExists)
			require.ErrorContains(t, err, "was not recorded in the store")
			stored, err := storage.ReadActiveConfig(bind(), pushedTryName)
			require.NoError(t, err)
			require.Equal(t, tc.stored, string(stored), "what the next start runs")
		})
	}
}

// VALIDATES: AC-10. The hub reverts a confirmed commit that the last daemon left
// open, and only then takes the pushed file.
// PREVENTS: a revert that lands after the choice, and a pushed text compared
// with a configuration that is about to go.
func TestPushedConfigTakenAfterTheConfirmWindow(t *testing.T) {
	isolateBaseLogLevel(t)
	saved := TakePushedConfig
	t.Cleanup(func() { TakePushedConfig = saved })
	SetActivePushedTry(nil)
	t.Cleanup(func() { SetActivePushedTry(nil) })
	bind := pushedTryStore(t)
	store := bind()
	require.NoError(t, publishRecoveredConfig(store, pushedTryName, []byte(pushedTryStored), []byte("unconfirmed")))
	recorder := confirm.NewStoreRecorder(store, pushedTryName)
	require.NoError(t, recorder.Save(confirm.Pending{User: "alice", Deadline: time.Now(), Rollback: []byte(pushedTryStored)}))

	var seen []string
	TakePushedConfig = func(stored []byte) *PushedTry {
		seen = append(seen, string(stored))
		// A malformed text ends the start at the first parse.
		return &PushedTry{Text: []byte("this is { not"), KeptPath: "kept", OnActive: func() {}, OnRecordFailed: func(error) {}}
	}
	savedRescue := ConfigRescue
	t.Cleanup(func() { ConfigRescue = savedRescue })
	var refused error
	ConfigRescue = func(req RescueRequest) {
		if !req.Pushed {
			refused = errors.New("the refusal is not the pushed text's")
		}
	}
	require.Equal(t, 1, Run(store, pushedTryName, nil, 0, -1, false, "", false, "", ""))
	require.Equal(t, []string{pushedTryStored}, seen, "the step sees the reverted configuration, once")
	require.NoError(t, refused)
	stored, err := storage.ReadActiveConfig(bind(), pushedTryName)
	require.NoError(t, err)
	require.Equal(t, pushedTryStored, string(stored))
}
