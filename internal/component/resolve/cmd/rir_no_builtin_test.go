// Design: docs/architecture/resolve.md -- update resolve rir refusal for missing registries and local file entries
// Related: rir.go -- handleRIRRefresh, validateRIRRefreshEntries

package cmd

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/zefs"
)

// VALIDATES: spec-no-built-in-servers AC-10 -- `update resolve rir` refuses a
// registry configured with `file` naming that registry and its file, prints NO
// `set ... url` line for it, explains why it downloads rather than reading a
// local file, contacts no registry, and leaves the stored table untouched.
// Also validates refusal when registries are omitted.
// PREVENTS: suggesting `set ... url` for an entry that already has `file`,
// or downloading from built-in URLs when registries are omitted.
func TestUpdateRIRNamesRegistryWithFile(t *testing.T) {
	registerTempStore(t)

	previous := []byte("# Generated: 2026-01-01\n# Source: http://127.0.0.1:8080/arin\n1 10 arin\n")
	if _, err := statestore.Put(zefs.KeyRIRDelegation.Pattern, previous); err != nil {
		t.Fatalf("seed previous table: %v", err)
	}

	t.Run("registry configured with local file", func(t *testing.T) {
		entries := allFiveTestEntries()
		entries["arin"] = system.RIRDelegationEntry{File: "delegated-arin-local.txt"}
		useDelegationEntries(t, entries)

		fetched := false
		useDelegationFetch(t, func(_ context.Context, _ string) (io.ReadCloser, error) {
			fetched = true
			return io.NopCloser(strings.NewReader(fixtureDelegation)), nil
		})

		resp, err := handlerFor(t, "ze-resolve:update-rir")(nil, commandtest.Args())
		if err != nil {
			t.Fatalf("handler error: %v", err)
		}
		if resp.Status != plugin.StatusError {
			t.Fatalf("status = %q, want error", resp.Status)
		}
		if fetched {
			t.Fatal("update resolve rir fetched a URL despite a registry having file configured")
		}
		for _, want := range []string{"arin", "delegated-arin-local.txt", "downloads and does not read a local file"} {
			if !strings.Contains(resp.Error, want) {
				t.Errorf("error %q missing %q", resp.Error, want)
			}
		}
		if strings.Contains(resp.Error, "set system rir delegation-source arin url") {
			t.Errorf("error must NOT print a `set ... url` line for registry with file: %q", resp.Error)
		}

		after, ok := statestore.Get(zefs.KeyRIRDelegation.Pattern)
		if !ok || !bytes.Equal(after, previous) {
			t.Fatal("stored RIR delegation table was modified on refusal")
		}
	})

	t.Run("missing registries refused with set lines", func(t *testing.T) {
		entries := map[string]system.RIRDelegationEntry{
			"afrinic": {URL: "http://127.0.0.1:8080/afrinic", SourceAddress: "auto"},
			"apnic":   {URL: "http://127.0.0.1:8080/apnic", SourceAddress: "auto"},
			"ripencc": {URL: "http://127.0.0.1:8080/ripencc", SourceAddress: "auto"},
		}
		useDelegationEntries(t, entries)

		fetched := false
		useDelegationFetch(t, func(_ context.Context, _ string) (io.ReadCloser, error) {
			fetched = true
			return io.NopCloser(strings.NewReader(fixtureDelegation)), nil
		})

		resp, err := handlerFor(t, "ze-resolve:update-rir")(nil, commandtest.Args())
		if err != nil {
			t.Fatalf("handler error: %v", err)
		}
		if resp.Status != plugin.StatusError {
			t.Fatalf("status = %q, want error", resp.Status)
		}
		if fetched {
			t.Fatal("update resolve rir fetched despite missing arin and lacnic")
		}
		for _, want := range []string{
			"set system rir delegation-source arin url " + irr.SuggestedRIRDelegationURL("arin"),
			"set system rir delegation-source arin source-address auto",
			"set system rir delegation-source lacnic url " + irr.SuggestedRIRDelegationURL("lacnic"),
			"set system rir delegation-source lacnic source-address auto",
		} {
			if !strings.Contains(resp.Error, want) {
				t.Errorf("error %q missing %q", resp.Error, want)
			}
		}
		if strings.Contains(resp.Error, "delegation-source ripencc") {
			t.Errorf("error should name missing registries only, got: %q", resp.Error)
		}
	})
}
