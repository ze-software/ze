// Design: docs/architecture/hub-architecture.md -- hub archive generation lifecycle, boot exclusions, reload swap, and manual reader draining
package hub

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/archive"
	"github.com/ze-software/ze/internal/component/config/storage"
	zepki "github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/pkg/zefs"
)

// archiveNameArgs answers name judged against the mandatory name leaf of
// request config archive, as the dispatcher hands it to the handler.
func archiveNameArgs(t *testing.T, name string) command.ValidatedArgs {
	t.Helper()
	defs := []command.ArgDef{
		commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{Mandatory: true})),
	}
	validated, err := command.ValidateArgs([]string{name}, defs, nil)
	require.NoError(t, err)
	return validated
}

func archiveTriggerHandler(t *testing.T) plugindispatch.Handler {
	t.Helper()
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		if reg.WireMethod == "ze-config:archive-trigger" {
			return reg.Handler
		}
	}
	t.Fatal("ze-config:archive-trigger handler is not registered")
	return nil
}

func waitSingleArchiveFile(t *testing.T, dir string, timeout time.Duration) []byte {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		entries, err := os.ReadDir(dir)
		if err == nil && len(entries) > 0 {
			for _, e := range entries {
				if strings.HasSuffix(e.Name(), ".conf") {
					data, readErr := os.ReadFile(filepath.Join(dir, e.Name()))
					require.NoError(t, readErr)
					return data
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for archive file in %s", dir)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func clearArchiveDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return
	}
	require.NoError(t, err)
	for _, e := range entries {
		require.NoError(t, os.Remove(filepath.Join(dir, e.Name())))
	}
}

func archiveRespMessage(t *testing.T, resp *plugin.Response) string {
	t.Helper()
	require.NotNil(t, resp)
	dataMap, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "expected plugin.Map response data, got %T", resp.Data)
	msg, _ := dataMap["message"].(string)
	return msg
}

func parseRestoredHost(t *testing.T, raw []byte) string {
	t.Helper()
	tree, err := parseArchiveConfigBytes(raw)
	require.NoError(t, err)
	sys := tree.GetContainer("system")
	require.NotNil(t, sys)
	host, ok := sys.Get("host")
	require.True(t, ok, "restored archive must include system host")
	return host
}

// VALIDATES: across boot exclusion, unapplied disk edit, refused reload, and
// clean accepted reload, healthy manual and scheduled archives restore the
// running configuration (omitting the excluded archive block and its
// credentials while keeping the raw disk file untouched for repair) and switch
// back to live source reading once a clean reload is durably accepted.
// PREVENTS: an excluded archive block breaking healthy siblings, leaking
// credentials or unapplied disk edits into backups, or a refused reload
// replacing the active archive generation.
func TestArchiveInvalidEntryKeepsHealthySiblings(t *testing.T) {
	keepPublishedNameServers(t)
	resetAAABundleForTest(t)
	clearAPIEnv(t)
	t.Cleanup(func() {
		stopArchiveScheduler()
		stopSmartManager()
		_ = zepki.Load(nil)
	})
	require.NoError(t, zepki.Load(nil))

	dir := t.TempDir()
	alphaDir := filepath.Join(dir, "alpha")
	schedDir := filepath.Join(dir, "scheduled")
	configPath := filepath.Join(dir, "router.conf")

	bootRaw := `system {
	host running-v1;
	archive alpha {
		location "file://` + alphaDir + `";
		password "alpha-plain-pass";
	}
	archive legacy {
		location "http://admin:legacy-topsecret@archive.example.com/configs";
	}
	archive scheduled {
		location "file://` + schedDir + `";
		password "sched-plain-pass";
		trigger hourly;
	}
}
`
	require.NoError(t, os.WriteFile(configPath, []byte(bootRaw), 0o600))

	loadResult, err := zeconfig.LoadConfigForStart(bootRaw, configPath, nil)
	require.NoError(t, err)
	require.Len(t, loadResult.ExcludedBlocks, 1)
	assert.Equal(t, "system/archive[legacy]", loadResult.ExcludedBlocks[0].Path)
	assert.NotContains(t, loadResult.ExcludedBlocks[0].Cause.Error(), "legacy-topsecret")

	// Strict validation of the complete candidate still refuses.
	_, strictErr := zeconfig.ReadConfig(bootRaw, configPath, nil)
	require.Error(t, strictErr)
	assert.NotContains(t, strictErr.Error(), "legacy-topsecret")

	store := newTestFileStore(t, configPath)
	oldStamp := "20261201-090000.000"
	require.NoError(t, store.WriteVersion(configPath, []byte(bootRaw), mustParseReloadStamp(t, oldStamp)))
	setConfigPointer(t, store, configPath, zefs.KeyConfigActive, oldStamp)

	srv, cp := reloadDriver(t, loadResult.Tree.ToPluginMap())
	cp.SetRoot("system", map[string]any{"authentication": map[string]any{}})
	resolveCandidate := liveLocalUsers(nil, func() ([]authz.UserConfig, error) {
		return liveConfigUsers(cp)
	}, nil)
	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(nil, nil, resolveCandidate, "accepted-token"))

	var eventMu sync.Mutex
	var events [][]byte
	unsub := srv.Subscribe("config", "archive", func(payload any) {
		raw, ok := payload.([]byte)
		if !ok {
			return
		}
		cpBytes := make([]byte, len(raw))
		copy(cpBytes, raw)
		eventMu.Lock()
		events = append(events, cpBytes)
		eventMu.Unlock()
	})
	defer unsub()

	startArchiveGeneration(loadResult.Tree, configPath, store, srv, []byte(bootRaw), loadResult.ExcludedBlocks)

	// Scheduled boot archive writes the accepted running snapshot without legacy.
	schedBytes := waitSingleArchiveFile(t, schedDir, 3*time.Second)
	assert.Equal(t, "running-v1", parseRestoredHost(t, schedBytes))
	assert.NotContains(t, string(schedBytes), "legacy")
	assert.NotContains(t, string(schedBytes), "legacy-topsecret")
	assert.NotContains(t, string(schedBytes), "alpha-plain-pass")
	assert.NotContains(t, string(schedBytes), "sched-plain-pass")
	assert.Contains(t, string(schedBytes), "$9$")

	// Make an unapplied edit on disk (keeping legacy on disk for operator repair).
	unappliedRaw := strings.ReplaceAll(bootRaw, "running-v1", "unapplied-disk-edit")
	require.NoError(t, os.WriteFile(configPath, []byte(unappliedRaw), 0o600))

	trigger := archiveTriggerHandler(t)
	cmdCtx := &plugindispatch.CommandContext{Server: srv}

	// Requesting the excluded entry returns its retained redacted refusal.
	badResp, err := trigger(cmdCtx, archiveNameArgs(t, "legacy"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, badResp.Status)
	assert.Contains(t, badResp.Error, "archive.example.com")
	assert.NotContains(t, badResp.Error, "legacy-topsecret")

	// Manual trigger before reload backs up running-v1 (not unapplied-disk-edit) and names omitted legacy.
	okResp, err := trigger(cmdCtx, archiveNameArgs(t, "alpha"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, okResp.Status, "alpha failed: %s", okResp.Error)
	msg := archiveRespMessage(t, okResp)
	assert.Contains(t, msg, "legacy")

	manualBytes := waitSingleArchiveFile(t, alphaDir, time.Second)
	assert.Equal(t, "running-v1", parseRestoredHost(t, manualBytes))
	assert.NotContains(t, string(manualBytes), "unapplied-disk-edit")
	assert.NotContains(t, string(manualBytes), "legacy")
	assert.NotContains(t, string(manualBytes), "legacy-topsecret")

	eventMu.Lock()
	require.NotEmpty(t, events)
	lastEvent := events[len(events)-1]
	eventMu.Unlock()
	assert.Equal(t, manualBytes, lastEvent, "manual archive event must match written snapshot bytes")

	// Refused reload must retain the boot-exclusion snapshot and leave disk untouched.
	cleanRaw := `system {
	host accepted-v2;
	archive alpha {
		location "file://` + alphaDir + `";
		password "alpha-v2-secret";
	}
	archive scheduled {
		location "file://` + schedDir + `";
		password "sched-v2-secret";
		trigger hourly;
	}
}
`
	cleanTree, err := parseArchiveConfigBytes([]byte(cleanRaw))
	require.NoError(t, err)
	loadClean := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
		pluginMap := cleanTree.ToPluginMap()
		return pluginMap, cleanTree, nil, nil
	}

	_, err = storage.WriteCandidateVersion(store, configPath, []byte(cleanRaw), mustParseReloadStamp(t, "20261201-100000.000"))
	require.NoError(t, err)
	err = runReloadContext(t.Context(), reloadSourceSignal, srv, nil, cp, failAcquireStorage{Storage: store}, configPath, loadClean, nil)
	require.Error(t, err, "failed promotion must refuse reload")

	clearArchiveDir(t, alphaDir)
	afterRefusedResp, err := trigger(cmdCtx, archiveNameArgs(t, "alpha"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, afterRefusedResp.Status)
	afterRefusedMsg := archiveRespMessage(t, afterRefusedResp)
	assert.Contains(t, afterRefusedMsg, "legacy", "refused reload must preserve boot-exclusion snapshot")
	afterRefusedBytes := waitSingleArchiveFile(t, alphaDir, time.Second)
	assert.Equal(t, "running-v1", parseRestoredHost(t, afterRefusedBytes))
	assert.NotContains(t, string(afterRefusedBytes), "accepted-v2")

	// Raw file on disk still retains the rejected block until operator repair.
	diskBytes, err := os.ReadFile(configPath)
	require.NoError(t, err)
	assert.Contains(t, string(diskBytes), "archive legacy")

	// Clean accepted reload promotes and switches manual archiving to live accepted-v2.
	require.NoError(t, os.WriteFile(configPath, []byte(cleanRaw), 0o600))
	_, err = storage.WriteCandidateVersion(store, configPath, []byte(cleanRaw), mustParseReloadStamp(t, "20261201-110000.000"))
	require.NoError(t, err)
	err = runReloadContext(t.Context(), reloadSourceSignal, srv, nil, cp, store, configPath, loadClean, nil)
	require.NoError(t, err)

	clearArchiveDir(t, alphaDir)
	afterCleanResp, err := trigger(cmdCtx, archiveNameArgs(t, "alpha"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, afterCleanResp.Status, "alpha after clean reload failed: %s", afterCleanResp.Error)
	afterCleanMsg := archiveRespMessage(t, afterCleanResp)
	assert.NotContains(t, afterCleanMsg, "omitted", "clean reload must clear boot omissions")

	afterCleanBytes := waitSingleArchiveFile(t, alphaDir, time.Second)
	assert.Equal(t, "accepted-v2", parseRestoredHost(t, afterCleanBytes))
	assert.NotContains(t, string(afterCleanBytes), "alpha-v2-secret")
	assert.Contains(t, string(afterCleanBytes), "$9$")
}

// VALIDATES: stopArchiveScheduler drains an in-flight manual archive read
// before returning so the hub never releases or closes its borrowed store while
// a manual request is reading from it.
// PREVENTS: shutdown or reload closing storage underneath an active manual
// `ze config archive` request.
func TestArchiveGenerationStopDrainsManualReader(t *testing.T) {
	stopArchiveScheduler()
	t.Cleanup(stopArchiveScheduler)

	dir := t.TempDir()
	outDir := filepath.Join(dir, "manual-out")
	path := filepath.Join(dir, "router.conf")
	base := newTestStore(t, dir)

	storedCfg := []byte(`system {
	host drain-host;
	archive manual-only {
		location "file://` + outDir + `";
	}
}
`)
	stamp := "20261201-120000.000"
	require.NoError(t, base.WriteVersion(path, storedCfg, mustParseReloadStamp(t, stamp)))
	setConfigPointer(t, base, path, zefs.KeyConfigActive, stamp)

	release := make(chan struct{})
	held := &archiveHeldRead{
		Storage:  base,
		entered:  make(chan struct{}),
		release:  release,
		finished: make(chan struct{}),
	}
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)

	store := storage.BindConfigSource(held, path, storage.ConfigSourceStored)
	tree, err := parseArchiveConfigBytes(storedCfg)
	require.NoError(t, err)

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{ConfigPath: path}, nil)
	require.NoError(t, err)

	startArchiveScheduler(tree, path, store, srv)

	trigger := archiveTriggerHandler(t)
	manualDone := make(chan *plugin.Response, 1)
	go func() {
		resp, _ := trigger(&plugindispatch.CommandContext{Server: srv}, archiveNameArgs(t, "manual-only"))
		manualDone <- resp
	}()

	select {
	case <-held.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("manual archive trigger did not reach its stored active-version read")
	}

	stopAttempted := make(chan struct{})
	stopDone := make(chan struct{})
	go func() {
		close(stopAttempted)
		stopArchiveScheduler()
		close(stopDone)
	}()

	<-stopAttempted
	select {
	case <-stopDone:
		t.Fatal("stopArchiveScheduler returned while an in-flight manual archive read was still held")
	case <-time.After(150 * time.Millisecond):
		// Controlled hold: stopArchiveScheduler must wait for the manual read to release.
	}

	unblock()

	select {
	case <-stopDone:
	case <-time.After(3 * time.Second):
		t.Fatal("stopArchiveScheduler did not return after manual read finished")
	}
	select {
	case <-held.finished:
	default:
		t.Fatal("stopArchiveScheduler returned without joining the manual read")
	}

	resp := <-manualDone
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status, "manual archive failed: %s", resp.Error)
}

// VALIDATES: an excluded-entry boot from a set-with-metadata source preserves
// session metadata on kept leaves, $9$-encodes secrets, and prunes excluded
// archive metadata so zero lines or credentials for the excluded block appear.
// PREVENTS: SerializeSetWithMeta emitting delete lines or credentials for an
// excluded system/archive[*] block.
func TestArchiveGenerationSetMetaExclusionPrunesMeta(t *testing.T) {
	stopArchiveScheduler()
	t.Cleanup(stopArchiveScheduler)

	dir := t.TempDir()
	alphaDir := filepath.Join(dir, "alpha")
	configPath := filepath.Join(dir, "router.conf")

	metaRaw := `#admin @local %2026-12-01T00:00:00Z set system host meta-host
#admin @local %2026-12-01T00:00:00Z set system archive alpha location "file://` + alphaDir + `"
#admin @local %2026-12-01T00:00:00Z set system archive alpha password "meta-alpha-pass"
#admin @local %2026-12-01T00:00:00Z set system archive legacy location "http://ops:meta-legacy-secret@archive.example.com/configs"
`
	require.NoError(t, os.WriteFile(configPath, []byte(metaRaw), 0o600))

	loadResult, err := zeconfig.LoadConfigForStart(metaRaw, configPath, nil)
	require.NoError(t, err)
	require.Len(t, loadResult.ExcludedBlocks, 1)

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{ConfigPath: configPath}, nil)
	require.NoError(t, err)

	startArchiveGeneration(loadResult.Tree, configPath, nil, srv, []byte(metaRaw), loadResult.ExcludedBlocks)

	trigger := archiveTriggerHandler(t)
	resp, err := trigger(&plugindispatch.CommandContext{Server: srv}, archiveNameArgs(t, "alpha"))
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status, "alpha failed: %s", resp.Error)

	written := waitSingleArchiveFile(t, alphaDir, time.Second)
	text := string(written)
	assert.Contains(t, text, "#admin @local %2026-12-01T00:00:00Z set system host meta-host")
	assert.Contains(t, text, "$9$")
	assert.NotContains(t, text, "meta-alpha-pass")
	assert.NotContains(t, text, "legacy")
	assert.NotContains(t, text, "meta-legacy-secret")
	assert.NotContains(t, text, "delete system archive")

	// Reparse the archived set-with-metadata output and confirm it restores cleanly.
	schema, err := zeconfig.YANGSchema()
	require.NoError(t, err)
	restoredTree, _, err := zeconfig.NewSetParser(schema).ParseWithMeta(text)
	require.NoError(t, err)
	entries := archive.ExtractArchiveEntries(restoredTree)
	require.Len(t, entries.Valid, 1)
	assert.Equal(t, "alpha", entries.Valid[0].Name)
	assert.Equal(t, "meta-alpha-pass", entries.Valid[0].Password)
	assert.Empty(t, entries.Invalid)
}
