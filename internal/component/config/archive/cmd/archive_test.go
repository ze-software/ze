// Design: docs/guide/config-archive.md -- manual config archive trigger tests
package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	iconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/archive"
	_ "github.com/ze-software/ze/internal/component/config/system/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// archiveArgs answers name judged against the one leaf request config archive
// declares, as the dispatcher hands it to the handler. The shipped model is
// held to the same leaf by TestArchiveCommandDeclaresItsName
// (internal/plugins/config-archive-cmd/yang).
func archiveArgs(t *testing.T, name string) command.ValidatedArgs {
	t.Helper()
	defs := []command.ArgDef{
		commandtest.Must(command.NewStringArg(archiveNameLeaf, nil, nil, command.ArgOptions{Mandatory: true})),
	}
	validated, err := command.ValidateArgs([]string{name}, defs, nil)
	require.NoError(t, err)
	return validated
}

func mustSingleArchiveFile(t *testing.T, dir string) []byte {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "expected exactly one archived file in %s", dir)
	data, err := os.ReadFile(filepath.Join(dir, entries[0].Name()))
	require.NoError(t, err)
	return data
}

func captureArchiveEvents(srv *pluginserver.Server) (get func() [][]byte, unsub func()) {
	var mu sync.Mutex
	var events [][]byte
	unsub = srv.Subscribe("config", "archive", func(payload any) {
		raw, ok := payload.([]byte)
		if !ok {
			return
		}
		cp := make([]byte, len(raw))
		copy(cp, raw)
		mu.Lock()
		events = append(events, cp)
		mu.Unlock()
	})
	get = func() [][]byte {
		mu.Lock()
		defer mu.Unlock()
		out := make([][]byte, len(events))
		copy(out, events)
		return out
	}
	return get, unsub
}

// VALIDATES: one invalid archive entry (invalid location or malformed timeout)
// between two healthy siblings returns its own redacted refusal when requested,
// keeps both healthy siblings selectable and secret-encoded, and preserves the
// missing-name diagnostic listing available valid names.
// PREVENTS: one broken archive entry blocking manual archiving of healthy
// siblings or echoing credentials in its refusal.
func TestHandleArchiveTrigger_InvalidEntryKeepsHealthySiblings(t *testing.T) {
	t.Cleanup(func() { SetGenerationProvider(nil) })

	cases := []struct {
		name           string
		invalidBlock   string
		wantErrContain string
		forbiddenText  string
	}{
		{
			name: "invalid location with userinfo",
			invalidBlock: `	archive broken {
		location "http://ops:topsecret-pass@archive.example.com/configs";
		source-address auto;
	}`,
			wantErrContain: "archive.example.com",
			forbiddenText:  "topsecret-pass",
		},
		{
			name: "malformed timeout",
			invalidBlock: `	archive broken {
		location "https://archive.example.com/configs";
		source-address auto;
		timeout "not-a-duration";
	}`,
			wantErrContain: "not-a-duration",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			SetGenerationProvider(nil)

			dir := t.TempDir()
			alphaDir := filepath.Join(dir, "alpha")
			omegaDir := filepath.Join(dir, "omega")
			cfgPath := filepath.Join(dir, "ze.conf")

			rawCfg := `system {
	host edge-01;
	archive alpha {
		location "file://` + alphaDir + `";
		password "alpha-plain-secret";
	}
` + tc.invalidBlock + `
	archive omega {
		location "file://` + omegaDir + `";
		password "omega-plain-secret";
	}
}
`
			require.NoError(t, os.WriteFile(cfgPath, []byte(rawCfg), 0o600))

			srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{ConfigPath: cfgPath}, nil)
			require.NoError(t, err)
			getEvents, unsub := captureArchiveEvents(srv)
			defer unsub()

			cmdCtx := &plugindispatch.CommandContext{Server: srv}

			// Invalid entry returns its own named redacted refusal.
			badResp, err := handleArchiveTrigger(cmdCtx, archiveArgs(t, "broken"))
			require.NoError(t, err)
			require.NotNil(t, badResp)
			assert.Equal(t, plugin.StatusError, badResp.Status)
			assert.Contains(t, badResp.Error, tc.wantErrContain)
			if tc.forbiddenText != "" {
				assert.NotContains(t, badResp.Error, tc.forbiddenText)
			}
			assert.Empty(t, getEvents(), "refused entry must emit no config:archive event")

			// Healthy siblings still archive with $9$-encoded secrets and matching events.
			for _, sibling := range []struct {
				name string
				dir  string
			}{
				{name: "alpha", dir: alphaDir},
				{name: "omega", dir: omegaDir},
			} {
				beforeEvents := len(getEvents())
				resp, triggerErr := handleArchiveTrigger(cmdCtx, archiveArgs(t, sibling.name))
				require.NoError(t, triggerErr)
				require.NotNil(t, resp)
				assert.Equal(t, plugin.StatusDone, resp.Status, "sibling %s failed: %s", sibling.name, resp.Error)

				written := mustSingleArchiveFile(t, sibling.dir)
				assert.NotContains(t, string(written), "alpha-plain-secret")
				assert.NotContains(t, string(written), "omega-plain-secret")
				assert.Contains(t, string(written), "$9$")

				events := getEvents()
				require.Len(t, events, beforeEvents+1)
				assert.Equal(t, written, events[len(events)-1], "event payload must match archived file bytes")
			}

			// Unknown name lists available healthy archive names.
			missResp, err := handleArchiveTrigger(cmdCtx, archiveArgs(t, "nonexistent"))
			require.NoError(t, err)
			require.NotNil(t, missResp)
			assert.Equal(t, plugin.StatusError, missResp.Status)
			assert.Contains(t, missResp.Error, "nonexistent")
			assert.Contains(t, missResp.Error, "available: alpha, omega")
		})
	}
}

// VALIDATES: when startup excluded an invalid archive entry, manual archiving
// refuses the excluded name with its retained redacted cause, archives healthy
// siblings from the immutable accepted snapshot without rereading unapplied
// disk edits, reports the omitted entry name, emits matching event bytes, and
// invokes the generation's Release callback.
// PREVENTS: manual archiving rereading a rejected file, leaking excluded
// credentials, or picking up unapplied disk edits.
func TestHandleArchiveTrigger_ExcludedBootSnapshot(t *testing.T) {
	t.Cleanup(func() { SetGenerationProvider(nil) })

	dir := t.TempDir()
	healthyDir := filepath.Join(dir, "healthy")
	cfgPath := filepath.Join(dir, "ze.conf")

	bootCfg := `system {
	host boot-host;
	archive healthy {
		location "file://` + healthyDir + `";
		password "healthy-plain-pass";
	}
	archive legacy {
		location "http://admin:legacy-secret@archive.example.com/configs";
		source-address auto;
	}
}
`
	require.NoError(t, os.WriteFile(cfgPath, []byte(bootCfg), 0o600))

	loadResult, err := iconfig.LoadConfigForStart(bootCfg, cfgPath, nil)
	require.NoError(t, err)
	require.Len(t, loadResult.ExcludedBlocks, 1)
	assert.Equal(t, "system/archive[legacy]", loadResult.ExcludedBlocks[0].Path)

	prepared, err := archive.PrepareTreeContent(loadResult.Tree, iconfig.FormatHierarchical, nil)
	require.NoError(t, err)

	// Mutate the file on disk after boot; manual archiving must NOT reread it.
	unappliedCfg := strings.ReplaceAll(bootCfg, "boot-host", "unapplied-disk-edit")
	require.NoError(t, os.WriteFile(cfgPath, []byte(unappliedCfg), 0o600))

	var releases atomic.Int32
	SetGenerationProvider(func() (GenerationSnapshot, bool) {
		return GenerationSnapshot{
			ConfigPath: cfgPath,
			Prepared:   prepared,
			Tree:       loadResult.Tree,
			Excluded: []archive.InvalidArchiveEntry{
				{Name: "legacy", Cause: loadResult.ExcludedBlocks[0].Cause},
			},
			Release: func() { releases.Add(1) },
		}, true
	})

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{ConfigPath: cfgPath}, nil)
	require.NoError(t, err)
	getEvents, unsub := captureArchiveEvents(srv)
	defer unsub()
	cmdCtx := &plugindispatch.CommandContext{Server: srv}

	// Requesting the excluded archive returns its retained redacted cause.
	exclResp, err := handleArchiveTrigger(cmdCtx, archiveArgs(t, "legacy"))
	require.NoError(t, err)
	require.NotNil(t, exclResp)
	assert.Equal(t, plugin.StatusError, exclResp.Status)
	assert.Contains(t, exclResp.Error, "archive.example.com")
	assert.NotContains(t, exclResp.Error, "legacy-secret")
	assert.Empty(t, getEvents())

	// Requesting the healthy sibling delivers the accepted snapshot and names the omitted entry.
	okResp, err := handleArchiveTrigger(cmdCtx, archiveArgs(t, "healthy"))
	require.NoError(t, err)
	require.NotNil(t, okResp)
	assert.Equal(t, plugin.StatusDone, okResp.Status, "unexpected error: %s", okResp.Error)
	dataMap, ok := okResp.Data.(plugin.Map)
	require.True(t, ok)
	msg, _ := dataMap["message"].(string)
	assert.Contains(t, msg, "archived healthy to file://")
	assert.Contains(t, msg, "legacy")

	written := mustSingleArchiveFile(t, healthyDir)
	assert.Equal(t, prepared, written)
	assert.NotContains(t, string(written), "legacy")
	assert.NotContains(t, string(written), "legacy-secret")
	assert.NotContains(t, string(written), "unapplied-disk-edit")
	assert.NotContains(t, string(written), "healthy-plain-pass")
	assert.Contains(t, string(written), "$9$")

	events := getEvents()
	require.Len(t, events, 1)
	assert.Equal(t, written, events[0])

	// Reparse the archived bytes and verify they restore boot-host and the decoded password.
	schema, err := iconfig.YANGSchema()
	require.NoError(t, err)
	restored, err := iconfig.NewParser(schema).Parse(string(written))
	require.NoError(t, err)
	host, ok := restored.GetContainer("system").Get("host")
	require.True(t, ok)
	assert.Equal(t, "boot-host", host)
	restoredEntries := archive.ExtractArchiveEntries(restored)
	require.Len(t, restoredEntries.Valid, 1)
	assert.Equal(t, "healthy", restoredEntries.Valid[0].Name)
	assert.Equal(t, "healthy-plain-pass", restoredEntries.Valid[0].Password)
	assert.Empty(t, restoredEntries.Invalid)

	assert.Equal(t, int32(2), releases.Load(), "every acquired generation snapshot must call Release")
}

// VALIDATES: manual archiving refuses a normal stdin start with a clear error
// saying stdin has no rereadable source.
// PREVENTS: os.ReadFile("-") failing with an opaque ENOENT or reading stdin.
func TestHandleArchiveTrigger_StdinRefused(t *testing.T) {
	t.Cleanup(func() { SetGenerationProvider(nil) })

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{ConfigPath: "-"}, nil)
	require.NoError(t, err)
	cmdCtx := &plugindispatch.CommandContext{Server: srv}

	t.Run("standalone fallback", func(t *testing.T) {
		SetGenerationProvider(nil)
		resp, triggerErr := handleArchiveTrigger(cmdCtx, archiveArgs(t, "local"))
		require.NoError(t, triggerErr)
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusError, resp.Status)
		assert.Contains(t, resp.Error, "stdin")
	})

	t.Run("registered live generation", func(t *testing.T) {
		SetGenerationProvider(func() (GenerationSnapshot, bool) {
			return GenerationSnapshot{ConfigPath: "-"}, true
		})
		resp, triggerErr := handleArchiveTrigger(cmdCtx, archiveArgs(t, "local"))
		require.NoError(t, triggerErr)
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusError, resp.Status)
		assert.Contains(t, resp.Error, "stdin")
	})
}

// VALIDATES: when a hub generation provider is registered but closed (reloading
// or shutting down), manual archiving refuses cleanly instead of falling back
// to reading a loose file on disk.
// PREVENTS: a reload or shutdown race bypassing the daemon's ConfigSource.
func TestHandleArchiveTrigger_UnavailableGenerationDoesNotFallBackToDisk(t *testing.T) {
	t.Cleanup(func() { SetGenerationProvider(nil) })

	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	cfgPath := filepath.Join(dir, "ze.conf")
	require.NoError(t, os.WriteFile(cfgPath, []byte(`system {
	archive local {
		location "file://`+outDir+`";
	}
}
`), 0o600))

	SetGenerationProvider(func() (GenerationSnapshot, bool) {
		return GenerationSnapshot{}, false
	})

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{ConfigPath: cfgPath}, nil)
	require.NoError(t, err)

	resp, err := handleArchiveTrigger(&plugindispatch.CommandContext{Server: srv}, archiveArgs(t, "local"))
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "reloading or shutting down")
	_, statErr := os.Stat(outDir)
	assert.True(t, os.IsNotExist(statErr), "closed generation must never read loose disk file")
}
