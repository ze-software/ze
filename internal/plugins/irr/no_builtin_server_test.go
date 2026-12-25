// Design: docs/architecture/irr-owner.md -- running without configured IRR or PeeringDB servers and legacy unknown-provider records
// Related: legacy_test.go -- legacy conversion with a configured server
// Related: irr_test.go -- owner lifecycle tests with a configured server

package irr

import (
	"context"
	"encoding/json"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	resolveirr "github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/internal/component/resolve/peeringdb"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type fakeRestoreRecords struct {
	data map[string][]byte
	kept map[string][]byte
}

func newFakeRestoreRecords(data map[string][]byte) *fakeRestoreRecords {
	return &fakeRestoreRecords{data: data, kept: make(map[string][]byte)}
}

func (r *fakeRestoreRecords) ReadKey(key string) ([]byte, error) {
	v, ok := r.data[key]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return slices.Clone(v), nil
}

func (r *fakeRestoreRecords) ListKeys(prefix string) ([]string, error) {
	var keys []string
	for k := range r.data {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (r *fakeRestoreRecords) Keep(key string, value []byte) error {
	r.kept[key] = slices.Clone(value)
	return nil
}

// VALIDATES: AC-30 -- an old meta/irr/{name} record converted when no IRR
// server is written takes provider "(unknown)" with no invented server and no
// network query; DatasetServer rejects parentheses, NewDataset writes
// "(unknown)" only through UnknownProvider: true; consumers still read the
// converted list, doctor reports the unknown provider with both set lines, and
// once a server is written the owner calls the list due at once while keeping
// it enforced until the server answers.
// PREVENTS: legacy conversion inventing whois.radb.net or losing enforced
// firewall lists across upgrade when no IRR server is configured.
func TestOldIRRRecordKeepsNoInventedServer(t *testing.T) {
	if _, err := store.DatasetServer(store.UnknownProvider); err == nil {
		t.Fatalf("DatasetServer(%q) succeeded, want error rejecting parentheses", store.UnknownProvider)
	}
	if _, err := store.NewDataset(store.DatasetInput{
		ASSet:       "AS-BAD",
		Server:      store.UnknownProvider,
		IPv4:        prefixes("198.51.100.0/24"),
		RefreshedAt: time.Unix(1_700_000_000, 0).UTC(),
	}); err == nil {
		t.Fatal("NewDataset accepted Server=(unknown) without UnknownProvider=true")
	}

	state := newFakeState()
	refreshed := time.Date(2026, 11, 15, 9, 30, 0, 0, time.UTC)
	entry := store.CachedEntry{
		Name: "AS-OLD", ASSet: "AS-OLD",
		IPv4:        prefixes("198.51.100.0/24"),
		IPv6:        prefixes("2001:db8:1::/48"),
		RefreshedAt: refreshed,
	}
	storeLegacyEntry(t, state, "meta/irr/AS-OLD", entry)

	h := newHarness(t, state, defaultOwnerConfig())
	h.writeInterest(consumerFirewall, store.Interest{ASSets: []string{"AS-OLD"}})
	h.boot()

	if state.has("meta/irr/AS-OLD") {
		t.Fatal("legacy key meta/irr/AS-OLD was not removed after conversion")
	}
	if len(h.resolver.queries) != 0 {
		t.Fatalf("conversion without a server queried IRR %v, want nothing", h.resolver.queries)
	}

	// Consumers read the converted dataset with provider "(unknown)" and its prefixes intact.
	stored, err := store.ReadSet(context.Background(), state, "AS-OLD")
	if err != nil {
		t.Fatalf("store.ReadSet(AS-OLD): %v", err)
	}
	if stored.Dataset.Server() != store.UnknownProvider {
		t.Fatalf("converted server = %q, want %q", stored.Dataset.Server(), store.UnknownProvider)
	}
	dsKey := stored.Pointer.DatasetKey("AS-OLD")
	if err := rpc.ValidateStateInput(rpc.StateInput{Key: dsKey, Data: []byte{0}}); err != nil {
		t.Fatalf("converted unknown-provider dataset key %q rejected by RPC state validator: %v", dsKey, err)
	}
	if !slices.Equal(stored.Dataset.IPv4(), entry.IPv4) || !slices.Equal(stored.Dataset.IPv6(), entry.IPv6) {
		t.Fatalf("converted prefixes = (%v, %v), want (%v, %v)", stored.Dataset.IPv4(), stored.Dataset.IPv6(), entry.IPv4, entry.IPv6)
	}
	if !stored.Dataset.RefreshedAt().Equal(refreshed) {
		t.Fatalf("refreshed-at = %s, want %s", stored.Dataset.RefreshedAt(), refreshed)
	}

	// show irr reports empty configured server, row server "(unknown)", and next-refresh "none".
	show, err := h.owner.showIRR()
	if err != nil {
		t.Fatalf("showIRR: %v", err)
	}
	if show.Server != "" {
		t.Errorf("show.Server = %q, want empty", show.Server)
	}
	if len(show.Datasets) != 1 || show.Datasets[0].Server != store.UnknownProvider || show.Datasets[0].NextRefresh != nextNone {
		t.Fatalf("show.Datasets = %+v, want AS-OLD with server %q and next-refresh %q", show.Datasets, store.UnknownProvider, nextNone)
	}

	// Doctor reports the unknown provider with both set system irr lines.
	findings := h.owner.findings()
	foundUnknown := false
	for _, f := range findings {
		if strings.Contains(f.Message, "AS-OLD") && strings.Contains(f.Message, "unknown") {
			foundUnknown = true
			if !strings.Contains(f.Fix, "set system irr server "+resolveirr.SuggestedWhoisServer) ||
				!strings.Contains(f.Fix, "set system irr source-address auto") {
				t.Errorf("unknown-provider finding fix = %q, want both set system irr lines", f.Fix)
			}
		}
	}
	if !foundUnknown {
		t.Fatalf("expected unknown-provider doctor finding for AS-OLD, got %+v", findings)
	}

	// Once a server and source-address are written, the owner calls AS-OLD due
	// at once and replaces the (unknown) dataset once the server answers.
	h.resolver.answers["AS-OLD"] = fakeAnswer{ipv4: prefixes("203.0.113.0/24")}
	cfg := testOwnerConfig()
	if err := h.owner.configure(cfg); err != nil {
		t.Fatalf("configure: %v", err)
	}
	h.pass()
	if !slices.Contains(h.resolver.queries, "AS-OLD") {
		t.Fatalf("queries after writing server = %v, want AS-OLD fetched at once", h.resolver.queries)
	}
	after, err := store.ReadSet(context.Background(), state, "AS-OLD")
	if err != nil {
		t.Fatalf("store.ReadSet after server configured: %v", err)
	}
	if after.Dataset.Server() != "whois.radb.net" {
		t.Fatalf("server after fetch = %q, want whois.radb.net", after.Dataset.Server())
	}
	for _, f := range h.owner.findings() {
		if strings.Contains(f.Message, "unknown") {
			t.Errorf("unknown-provider finding still present after server refresh: %+v", f)
		}
	}

	// Restore reader uses "(unknown)" when no server is written, and the written server when set.
	rawLegacy, err := json.Marshal(store.CachedEntry{
		Name: "AS-RESTORE", ASSet: "AS-RESTORE",
		IPv4:        prefixes("192.0.2.0/24"),
		RefreshedAt: refreshed,
	})
	if err != nil {
		t.Fatal(err)
	}
	backup := map[string][]byte{"meta/irr/AS-RESTORE": rawLegacy}
	readerNoSrv, err := store.NewRestoreReader(newFakeRestoreRecords(backup), nil)
	if err != nil {
		t.Fatalf("NewRestoreReader(empty): %v", err)
	}
	dsNoSrv, err := readerNoSrv.Capture(context.Background(), "AS-RESTORE", 0)
	if err != nil {
		t.Fatalf("RestoreReader(empty).Capture: %v", err)
	}
	if dsNoSrv.Dataset.Server() != store.UnknownProvider {
		t.Errorf("restore without server gave %q, want %q", dsNoSrv.Dataset.Server(), store.UnknownProvider)
	}
	withServerSections := []rpc.ConfigSection{{
		Root: store.OwnerConfigRoot,
		Data: `{"system":{"irr":{"server":"whois.example.test","source-address":"auto"}}}`,
	}}
	readerWithSrv, err := store.NewRestoreReader(newFakeRestoreRecords(backup), withServerSections)
	if err != nil {
		t.Fatalf("NewRestoreReader(configured): %v", err)
	}
	dsWithSrv, err := readerWithSrv.Capture(context.Background(), "AS-RESTORE", 0)
	if err != nil {
		t.Fatalf("RestoreReader(configured).Capture: %v", err)
	}
	if dsWithSrv.Dataset.Server() != "whois.example.test" {
		t.Errorf("restore with server gave %q, want whois.example.test", dsWithSrv.Dataset.Server())
	}
}

// VALIDATES: A-7, AC-10, AC-12, AC-13, AC-25 -- an IRR owner running with no
// configured IRR server removes no stored list, keeps consumers reading it,
// refuses update commands before releasing holds or mutating state, falls back
// to unconfirmed AS<n> when PeeringDB is absent while keeping existing
// bindings, and keeps stored lists when source-address changes.
// PREVENTS: an absent server deleting stored IRR datasets or update commands
// mutating state before refusing.
func TestStoredListKeptWithNoServer(t *testing.T) {
	// Seed a stored dataset and binding from an earlier run with servers configured.
	state := newFakeState()
	first := newHarness(t, state, testOwnerConfig())
	first.resolver.answers["AS-KEPT"] = fakeAnswer{ipv4: prefixes("198.51.100.0/24")}
	first.resolver.sets[65001] = "AS-KEPT"
	first.writeInterest(consumerBGP, store.Interest{ASSets: []string{"AS-KEPT"}, ASNs: []uint32{65001}})
	first.boot()

	// Restart with NO system irr and NO system peeringdb configured.
	noSrv := newHarness(t, state, defaultOwnerConfig())
	noSrv.boot()

	if len(noSrv.resolver.queries) != 0 || len(noSrv.resolver.asked) != 0 {
		t.Fatalf("owner with no server queried IRR %v PeeringDB %v, want nothing", noSrv.resolver.queries, noSrv.resolver.asked)
	}
	kept, err := store.ReadSet(context.Background(), state, "AS-KEPT")
	if err != nil {
		t.Fatalf("stored dataset removed when no server configured: %v", err)
	}
	if !slices.Equal(kept.Dataset.IPv4(), prefixes("198.51.100.0/24")) {
		t.Fatalf("kept prefixes = %v, want 198.51.100.0/24", kept.Dataset.IPv4())
	}

	show, err := noSrv.owner.showIRR()
	if err != nil {
		t.Fatalf("showIRR: %v", err)
	}
	if show.Server != "" {
		t.Errorf("show.Server = %q, want empty", show.Server)
	}
	if len(show.Datasets) != 1 || show.Datasets[0].Server != "whois.radb.net" || show.Datasets[0].NextRefresh != nextNone {
		t.Fatalf("show.Datasets = %+v, want AS-KEPT from whois.radb.net with next-refresh none", show.Datasets)
	}

	// Hold AS-KEPT, then prove update commands refuse before clearing the hold or touching state.
	noSrv.owner.heldSets["AS-KEPT"] = struct{}{}
	if ans := noSrv.owner.updateASSet(context.Background(), "AS-KEPT"); ans.err == nil {
		t.Fatal("updateASSet without server succeeded, want refusal")
	} else if !strings.Contains(ans.err.Error(), "set system irr server "+resolveirr.SuggestedWhoisServer) {
		t.Errorf("updateASSet error = %q, want set system irr server fix line", ans.err.Error())
	}
	if _, held := noSrv.owner.heldSets["AS-KEPT"]; !held {
		t.Error("refused updateASSet released clear irr hold on AS-KEPT")
	}
	if ans := noSrv.owner.updateASN(context.Background(), 65001); ans.err == nil {
		t.Fatal("updateASN without server succeeded, want refusal")
	}
	if ans := noSrv.owner.updateAll(context.Background()); ans.err == nil {
		t.Fatal("updateAll without server succeeded, want refusal")
	}

	// With refresh-interval 0 and no server, show irr reports next-refresh "manual".
	manualCfg := defaultOwnerConfig()
	manualCfg.refreshInterval = 0
	if err := noSrv.owner.configure(manualCfg); err != nil {
		t.Fatalf("configure manual: %v", err)
	}
	noSrv.pass()
	showManual, err := noSrv.owner.showIRR()
	if err != nil {
		t.Fatalf("showIRR manual: %v", err)
	}
	if len(showManual.Datasets) != 1 || showManual.Datasets[0].NextRefresh != nextManual {
		t.Fatalf("manual show.Datasets = %+v, want next-refresh manual", showManual.Datasets)
	}

	// AC-13: IRR configured without PeeringDB keeps existing binding 65001 -> AS-KEPT
	// and binds a newly referenced bare ASN 65002 to AS65002 marked unconfirmed.
	irrOnly := newHarness(t, state, ownerConfig{
		server:          "whois.radb.net",
		sourceAddress:   "127.0.0.1",
		refreshInterval: defaultRefreshInterval,
	})
	irrOnly.resolver.answers["AS65002"] = fakeAnswer{ipv4: prefixes("203.0.113.0/24")}
	irrOnly.writeInterest(consumerBGP, store.Interest{ASSets: []string{"AS-KEPT"}, ASNs: []uint32{65001, 65002}})
	irrOnly.boot()

	if len(irrOnly.resolver.asked) != 0 {
		t.Fatalf("owner without PeeringDB contacted PeeringDB for %v, want none", irrOnly.resolver.asked)
	}
	b1, err := store.ReadBinding(context.Background(), state, 65001)
	if err != nil || b1.ASSet != "AS-KEPT" {
		t.Fatalf("existing binding 65001 = (%+v, %v), want AS-KEPT kept", b1, err)
	}
	b2, err := store.ReadBinding(context.Background(), state, 65002)
	if err != nil || b2.ASSet != "AS65002" || !b2.Unconfirmed {
		t.Fatalf("new binding 65002 = (%+v, %v), want AS65002 unconfirmed", b2, err)
	}
	foundPDBFix := false
	for _, f := range irrOnly.owner.findings() {
		if strings.Contains(f.Fix, "set system peeringdb url "+peeringdb.KnownURL) &&
			strings.Contains(f.Fix, "set system peeringdb source-address auto") {
			foundPDBFix = true
		}
	}
	if !foundPDBFix {
		t.Fatalf("expected doctor finding with PeeringDB fix lines, got %+v", irrOnly.owner.findings())
	}

	// AC-25: changing system irr source-address keeps stored lists and triggers no immediate refetch.
	queriesBefore := len(irrOnly.resolver.queries)
	if err := irrOnly.owner.configure(ownerConfig{
		server:          "whois.radb.net",
		sourceAddress:   "127.0.0.2",
		refreshInterval: defaultRefreshInterval,
	}); err != nil {
		t.Fatalf("configure new source-address: %v", err)
	}
	irrOnly.pass()
	if len(irrOnly.resolver.queries) != queriesBefore {
		t.Fatalf("changing source-address triggered immediate refetch: before=%d after=%d", queriesBefore, len(irrOnly.resolver.queries))
	}
	if _, err := store.ReadSet(context.Background(), state, "AS-KEPT"); err != nil {
		t.Fatalf("stored list lost after source-address change: %v", err)
	}
}
