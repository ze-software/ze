// Design: docs/architecture/address-group-owner.md -- no built-in RIR addresses, digest backfill, cleared pause, candidate verifier, and findings
// Related: config.go -- verifyCountryGroupsHaveAllRIRSources, missingRegistriesError
// Related: datasets.go -- backfillCountryPointerDigests, writeClearTombstone, logCountryGroupsAtStart
// Related: owner.go -- shouldReleasePauseOnSourceChange, refreshGroupNow

package addressgroup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

func seedOldCountryPointerAndDataset(
	t *testing.T,
	store *memStateStore,
	group string,
	countries []string,
	sources map[string]rirSourceSpec,
	fetchedAt, validatedAt time.Time,
) policygroup.Pointer {
	t.Helper()
	var specBuf textbuf.Buffer
	for _, reg := range irr.RegistryTokens() {
		specBuf.Str(sources[reg].identityString()).Byte('\n')
	}
	sum := sha256.Sum256(specBuf.Bytes())
	var keyBuf textbuf.Buffer
	keyBuf.Str("countries=").Join(countries, ",").Str(";rir=").Str(hex.EncodeToString(sum[:]))
	srcID := policygroup.SourceIdentity{Kind: sourceKindCountry, Key: keyBuf.String()}

	v4 := []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}
	ds, err := policygroup.NewDataset(policygroup.DatasetInput{
		Group:       group,
		SourceKind:  srcID.Kind,
		SourceKey:   srcID.CanonicalKey(),
		RawFamilies: policygroup.FamilyBitIPv4,
		IPv4:        v4,
		FetchedAt:   fetchedAt,
		ValidatedAt: validatedAt,
	})
	if err != nil {
		t.Fatalf("NewDataset: %v", err)
	}
	rawDS := make([]byte, ds.EncodedLen())
	ds.WriteTo(rawDS, 0)
	digest := policygroup.DatasetDigest(rawDS)
	digestHex := hex.EncodeToString(digest[:])
	dsKey := zefs.KeyAddressGroupDataset.Key(group, digestHex)

	ptr := policygroup.Pointer{
		Group:       group,
		Source:      srcID,
		Digest:      digestHex,
		Generation:  1,
		FetchedAt:   fetchedAt,
		ValidatedAt: validatedAt,
		LastOutcome: outcomeUpdated,
	}
	rawPtr, err := policygroup.EncodePointer(&ptr)
	if err != nil {
		t.Fatalf("EncodePointer: %v", err)
	}
	ctx := context.Background()
	if err := store.StatePut(ctx, dsKey, rawDS); err != nil {
		t.Fatalf("put dataset: %v", err)
	}
	if err := store.StatePut(ctx, policygroup.PointerKey(group), rawPtr); err != nil {
		t.Fatalf("put pointer: %v", err)
	}
	return ptr
}

func seedFiveRIRManifests(t *testing.T, store *memStateStore, sources map[string]rirSourceSpec, fetchedAt map[string]time.Time) {
	t.Helper()
	ctx := context.Background()
	fixtures := standardFiveRIRFixtures()
	rs := newRIRStore(store, nil)
	for _, reg := range irr.RegistryTokens() {
		raw := []byte(fixtures[reg])
		parsed, err := parseRIRDelegatedFile(reg, raw)
		if err != nil {
			t.Fatalf("parseRIRDelegatedFile(%s): %v", reg, err)
		}
		if err := rs.storeFile(ctx, reg, sources[reg], raw, parsed, fetchedAt[reg]); err != nil {
			t.Fatalf("storeFile(%s): %v", reg, err)
		}
	}
}

// VALIDATES: spec-no-built-in-servers A-6 and AC-28 --
//  1. Owner backfills SubSourceDigests on an older stored country pointer from
//     the five stored RIR manifests and emits a dataset-stored notice.
//  2. Backfill ALSO succeeds after an unchanged refresh where the files have a
//     later FetchedAt than the list's FetchedAt and only ValidatedAt moved.
//  3. Backfill leaves the pointer untouched when any file was fetched after
//     ValidatedAt, or when any of the five manifests is missing.
//
// PREVENTS: using FetchedAt instead of ValidatedAt (breaking refreshed lists),
// or attaching digests from files newer than the list.
func TestCountryListGainsRegistryDigests(t *testing.T) {
	ctx := context.Background()
	mock := newRIRMockServer(t, standardFiveRIRFixtures())
	allFive := mock.sources(true)

	// 1. Old pointer (no SubSourceDigests), 5 manifests fetched at or before ValidatedAt,
	//    including unchanged-refresh case where file FetchedAt > list FetchedAt but <= ValidatedAt!
	t.Run("backfills when file FetchedAt is between list FetchedAt and ValidatedAt", func(t *testing.T) {
		store := newMemStateStore()
		notices := &memNoticeSink{store: store}
		listFetched := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
		fileFetched := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
		listValidated := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

		seedOldCountryPointerAndDataset(t, store, "home", []string{"NL"}, allFive, listFetched, listValidated)
		times := make(map[string]time.Time, 5)
		for _, reg := range irr.RegistryTokens() {
			times[reg] = fileFetched
		}
		seedFiveRIRManifests(t, store, allFive, times)

		// Start with only 3 of 5 registries written (matching allFive).
		partialSources := map[string]rirSourceSpec{
			"afrinic": allFive["afrinic"],
			"apnic":   allFive["apnic"],
			"ripencc": allFive["ripencc"],
		}
		cfg := makeCountryOwnerConfig(t, partialSources, map[string][]string{"home": {"NL"}})

		o := newOwner(store, notices, nil, nil, nil)
		o.installConfig(ctx, cfg)
		o.loadStored(ctx)

		ptr, err := policygroup.ReadPointer(ctx, store, "home")
		if err != nil {
			t.Fatalf("ReadPointer: %v", err)
		}
		if len(ptr.SubSourceDigests) != 5 {
			t.Fatalf("expected 5 backfilled SubSourceDigests, got %v", ptr.SubSourceDigests)
		}
		for _, reg := range irr.RegistryTokens() {
			if ptr.SubSourceDigests[reg] != allFive[reg].sourceDigest() {
				t.Errorf("SubSourceDigests[%s] = %q, want %q", reg, ptr.SubSourceDigests[reg], allFive[reg].sourceDigest())
			}
		}
		if !policygroup.PointerMatchesSource("home", &ptr, cfg.groups[0].Source, policygroup.MatchModeStart) {
			t.Fatal("backfilled pointer must match 3-of-5 written registries at start")
		}
		notices.mu.Lock()
		noticeCount := len(notices.notices)
		notices.mu.Unlock()
		if noticeCount == 0 {
			t.Fatal("backfill MUST emit dataset-stored notice so firewall re-reads and enforces")
		}
	})

	// 2. One file fetched AFTER list ValidatedAt -> pointer left untouched.
	t.Run("leaves pointer untouched when a file is newer than ValidatedAt", func(t *testing.T) {
		store := newMemStateStore()
		notices := &memNoticeSink{store: store}
		listTime := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

		seedOldCountryPointerAndDataset(t, store, "home", []string{"NL"}, allFive, listTime, listTime)
		times := make(map[string]time.Time, 5)
		for _, reg := range irr.RegistryTokens() {
			times[reg] = listTime
		}
		times["arin"] = listTime.Add(time.Minute)
		seedFiveRIRManifests(t, store, allFive, times)

		cfg := makeCountryOwnerConfig(t, map[string]rirSourceSpec{"ripencc": allFive["ripencc"]}, map[string][]string{"home": {"NL"}})
		o := newOwner(store, notices, nil, nil, nil)
		o.installConfig(ctx, cfg)
		o.loadStored(ctx)

		ptr, err := policygroup.ReadPointer(ctx, store, "home")
		if err != nil {
			t.Fatalf("ReadPointer: %v", err)
		}
		if len(ptr.SubSourceDigests) != 0 {
			t.Fatalf("expected SubSourceDigests untouched when arin file is newer than ValidatedAt, got %v", ptr.SubSourceDigests)
		}
	})

	// 3. Missing one manifest -> pointer left untouched.
	t.Run("leaves pointer untouched when a manifest is missing", func(t *testing.T) {
		store := newMemStateStore()
		notices := &memNoticeSink{store: store}
		listTime := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

		seedOldCountryPointerAndDataset(t, store, "home", []string{"NL"}, allFive, listTime, listTime)
		times := make(map[string]time.Time, 5)
		for _, reg := range irr.RegistryTokens() {
			times[reg] = listTime
		}
		seedFiveRIRManifests(t, store, allFive, times)
		_ = store.StateRemove(ctx, zefs.KeyAddressGroupRIRManifest.Key("lacnic"))

		cfg := makeCountryOwnerConfig(t, map[string]rirSourceSpec{"ripencc": allFive["ripencc"]}, map[string][]string{"home": {"NL"}})
		o := newOwner(store, notices, nil, nil, nil)
		o.installConfig(ctx, cfg)
		o.loadStored(ctx)

		ptr, err := policygroup.ReadPointer(ctx, store, "home")
		if err != nil {
			t.Fatalf("ReadPointer: %v", err)
		}
		if len(ptr.SubSourceDigests) != 0 {
			t.Fatalf("expected SubSourceDigests untouched when lacnic manifest is missing, got %v", ptr.SubSourceDigests)
		}
	})
}

// VALIDATES: spec-no-built-in-servers AC-6, AC-14, and A-9 -- the candidate
// verifier names the group, every missing registry, and their url +
// source-address fix lines; a deactivated registry entry counts as not
// written; a deactivated country group needs none; a config with no country
// group is accepted.
// PREVENTS: accepting an incomplete country group at validate/commit/reload,
// or counting deactivated entries as active sources.
func TestCountryGroupNamesMissingRegistries(t *testing.T) {
	t.Run("three of five registries written names only missing two", func(t *testing.T) {
		cand := map[string]any{
			policy.RootName: map[string]any{
				leafAddressGroup: map[string]any{
					"blocked": map[string]any{sourceKindCountry: []any{"NL"}},
				},
			},
			configRootSystem: map[string]any{
				leafRIR: map[string]any{
					leafDelegationSource: map[string]any{
						"afrinic": map[string]any{leafFile: "delegated-afrinic-extended-latest"},
						"apnic":   map[string]any{leafFile: "delegated-apnic-extended-latest"},
						"ripencc": map[string]any{sourceKindURL: "https://mirror.example.net/ripencc", leafSourceAddress: "auto"},
					},
				},
			},
		}
		err := verifyCountryGroupsHaveAllRIRSources(nil, cand)
		if err == nil {
			t.Fatal("expected candidate verifier refusal when arin and lacnic are missing")
		}
		msg := err.Error()
		for _, want := range []string{
			"policy address-group blocked",
			"arin and lacnic",
			"set system rir delegation-source arin url " + irr.SuggestedRIRDelegationURL("arin"),
			"set system rir delegation-source arin source-address auto",
			"set system rir delegation-source lacnic url " + irr.SuggestedRIRDelegationURL("lacnic"),
			"set system rir delegation-source lacnic source-address auto",
		} {
			if !strings.Contains(msg, want) {
				t.Errorf("refusal %q missing %q", msg, want)
			}
		}
		for _, unwanted := range []string{"afrinic", "apnic", "ripencc"} {
			if strings.Contains(msg, unwanted) {
				t.Errorf("refusal must NOT name already-written registry %q: %s", unwanted, msg)
			}
		}
	})

	t.Run("deactivated registry entry counts as not written", func(t *testing.T) {
		tree := config.NewTree()
		pol := config.NewTree()
		grp := config.NewTree()
		grp.SetSlice(sourceKindCountry, []string{"NL"})
		pol.AddListEntry(leafAddressGroup, "blocked", grp)
		tree.SetContainer(policy.RootName, pol)

		sys := config.NewTree()
		rir := config.NewTree()
		for _, reg := range irr.RegistryTokens() {
			entry := config.NewTree()
			entry.Set(leafFile, "delegated-"+reg+"-extended-latest")
			if reg == "arin" {
				entry.SetInactive(true)
			}
			rir.AddListEntry(leafDelegationSource, reg, entry)
		}
		sys.SetContainer(leafRIR, rir)
		tree.SetContainer(configRootSystem, sys)

		schema, err := config.YANGSchema()
		if err != nil {
			t.Fatalf("YANGSchema: %v", err)
		}
		config.PruneInactive(tree, schema)

		err = verifyCountryGroupsHaveAllRIRSources(nil, tree.ToPluginMap())
		if err == nil {
			t.Fatal("expected refusal when arin is deactivated")
		}
		if !strings.Contains(err.Error(), "arin") {
			t.Errorf("expected refusal to name deactivated arin, got: %v", err)
		}
	})

	t.Run("deactivated country group needs no registries", func(t *testing.T) {
		tree := config.NewTree()
		pol := config.NewTree()
		grp := config.NewTree()
		grp.SetSlice(sourceKindCountry, []string{"NL"})
		grp.SetInactive(true)
		pol.AddListEntry(leafAddressGroup, "blocked", grp)
		tree.SetContainer(policy.RootName, pol)

		schema, err := config.YANGSchema()
		if err != nil {
			t.Fatalf("YANGSchema: %v", err)
		}
		config.PruneInactive(tree, schema)

		if err := verifyCountryGroupsHaveAllRIRSources(nil, tree.ToPluginMap()); err != nil {
			t.Fatalf("deactivated country group must be accepted without RIR files, got: %v", err)
		}
	})

	t.Run("config with no country group is accepted", func(t *testing.T) {
		cand := map[string]any{
			policy.RootName: map[string]any{
				leafAddressGroup: map[string]any{
					"static-net": map[string]any{"cidr": []any{"192.0.2.0/24"}},
				},
			},
		}
		if err := verifyCountryGroupsHaveAllRIRSources(nil, cand); err != nil {
			t.Fatalf("config with no country group must be accepted, got: %v", err)
		}
	})

	t.Run("all five active registries accepted", func(t *testing.T) {
		cand := map[string]any{
			policy.RootName: map[string]any{
				leafAddressGroup: map[string]any{
					"blocked": map[string]any{sourceKindCountry: []any{"NL"}},
				},
			},
			configRootSystem: map[string]any{
				leafRIR: map[string]any{
					leafDelegationSource: map[string]any{
						"afrinic": map[string]any{leafFile: "delegated-afrinic-extended-latest"},
						"apnic":   map[string]any{leafFile: "delegated-apnic-extended-latest"},
						"arin":    map[string]any{leafFile: "delegated-arin-extended-latest"},
						"lacnic":  map[string]any{leafFile: "delegated-lacnic-extended-latest"},
						"ripencc": map[string]any{sourceKindURL: "https://mirror.example.net/ripencc", leafSourceAddress: "auto"},
					},
				},
			},
		}
		if err := verifyCountryGroupsHaveAllRIRSources(nil, cand); err != nil {
			t.Fatalf("all five registries configured should be accepted, got: %v", err)
		}
	})
}

// VALIDATES: spec-no-built-in-servers AC-14 -- while any registry is not
// written, NO doctor/report finding of the address-group owner gives
// `update policy address-group` as its fix for a country group (it gives the
// `set system rir delegation-source` lines instead), and the startup log
// carries the refusal text and `config-plugin-verify` code.
// PREVENTS: recommending a command (`update policy address-group`) that will
// immediately refuse until the missing registries are configured.
func TestCountryFindingsGiveRegistryLines(t *testing.T) {
	ctx := context.Background()
	store := newMemStateStore()
	cfg := makeCountryOwnerConfig(t, map[string]rirSourceSpec{}, map[string][]string{"blocked": {"NL"}})

	// 1. Post-config doctor findings with no stored list & no registries written.
	diags := evaluateStoredGroupDiagnostics(ctx, cfg, store, time.Now())
	if len(diags) == 0 {
		t.Fatal("expected at least one finding for country group without stored data")
	}
	for _, d := range diags {
		if strings.Contains(d.Fix, "update policy address-group") {
			t.Errorf("post-config finding gave update fix while registries are missing: %+v", d)
		}
		if !strings.Contains(d.Fix, "set system rir delegation-source") {
			t.Errorf("post-config finding should give set system rir delegation-source lines, got: %+v", d)
		}
	}

	// The identity a consumer reads carries the same lines, so the firewall's
	// finding for a held table gives them too.
	id, err := countrySourceIdentity(map[string]any{sourceKindCountry: []any{"NL"}}, nil)
	if err != nil {
		t.Fatalf("countrySourceIdentity: %v", err)
	}
	if id.Partial == nil {
		t.Fatal("identity without registries must be partial")
	}
	if want := missingRegistriesFix(cfg.rirSources); id.Partial.Fix != want {
		t.Errorf("Partial.Fix = %q, want %q", id.Partial.Fix, want)
	}

	// 2. Runtime findings when an RIR failure or problem exists while registries are missing.
	o := newOwner(store, &memNoticeSink{store: store}, nil, nil, nil)
	o.installConfig(ctx, cfg)
	o.rir.recordFetchFailure("arin", codeAddressGroupFetchFailed, errors.New("simulated"), time.Now())
	o.recordProblem("blocked", codeAddressGroupUnreadable, errors.New("unreadable"), o.fixForGroupName("blocked"))
	o.publishView(ctx)

	runtimeFindings, err := o.answerDoctorCheck(runtimeCheckName)
	if err != nil {
		t.Fatalf("answerDoctorCheck: %v", err)
	}
	if len(runtimeFindings) == 0 {
		t.Fatal("expected runtime findings")
	}
	for _, f := range runtimeFindings {
		if strings.Contains(f.Fix, "update policy address-group") {
			t.Errorf("runtime finding gave update fix while registries are missing: %+v", f)
		}
		if !strings.Contains(f.Fix, "set system rir delegation-source") {
			t.Errorf("runtime finding should give set system rir delegation-source lines, got: %+v", f)
		}
	}

	// 3. Startup log emits the refusal text and code=config-plugin-verify.
	var logBuf bytes.Buffer
	prevLogger := logger
	testLog := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	logger = func() *slog.Logger { return testLog }
	t.Cleanup(func() { logger = prevLogger })

	o2 := newOwner(store, &memNoticeSink{store: store}, nil, nil, nil)
	o2.installConfig(ctx, cfg)
	o2.loadStored(ctx)

	logged := logBuf.String()
	for _, want := range []string{
		"code=" + diagnostic.CodeConfigPluginVerify,
		"policy address-group blocked",
		"set system rir delegation-source arin url",
	} {
		if !strings.Contains(logged, want) {
			t.Errorf("start log missing %q:\n%s", want, logged)
		}
	}
}

// VALIDATES: spec-no-built-in-servers AC-32 --
//  1. Clearing a country group with no registries written records the source
//     of the list it lost (or country codes alone when it had no list).
//  2. A refused `update policy address-group <group>` leaves the pause intact
//     and contacts no registry.
//  3. A commit that writes registries for the first time leaves the cleared
//     group paused (while another non-cleared country group fills!).
//  4. A commit that changes country codes or an already-written registry DOES
//     release the pause.
//
// PREVENTS: a cleared country group silently refilling when registries are
// added or after a refused update.
func TestClearedCountryGroupStaysCleared(t *testing.T) {
	ctx := context.Background()
	mock := newRIRMockServer(t, standardFiveRIRFixtures())
	allFive := mock.sources(true)

	t.Run("clear without registries keeps lost source or country codes alone", func(t *testing.T) {
		// Case A: group had a stored list.
		storeA := newMemStateStore()
		listTime := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
		origPtr := seedOldCountryPointerAndDataset(t, storeA, "blocked", []string{"NL"}, allFive, listTime, listTime)
		cfgNone := makeCountryOwnerConfig(t, map[string]rirSourceSpec{}, map[string][]string{"blocked": {"NL"}})

		oA := newOwner(storeA, &memNoticeSink{store: storeA}, nil, nil, nil)
		oA.installConfig(ctx, cfgNone)
		oA.loadStored(ctx)

		g, _ := oA.cfg.groupByName("blocked")
		if _, _, err := oA.writeClearTombstone(ctx, g); err != nil {
			t.Fatalf("writeClearTombstone (with list): %v", err)
		}
		rawPtr, err := policygroup.ReadPointerRaw(ctx, storeA, "blocked")
		if err != nil {
			t.Fatalf("ReadPointerRaw: %v", err)
		}
		if !rawPtr.Removed {
			t.Fatal("expected Removed tombstone")
		}
		if !policygroup.SameConfiguredSource(rawPtr.Source, origPtr.Source) {
			t.Fatalf("tombstone Source = %+v, want lost list source %+v", rawPtr.Source, origPtr.Source)
		}

		// Case B: group had NO list.
		storeB := newMemStateStore()
		oB := newOwner(storeB, &memNoticeSink{store: storeB}, nil, nil, nil)
		oB.installConfig(ctx, cfgNone)
		oB.loadStored(ctx)

		gB, _ := oB.cfg.groupByName("blocked")
		if _, _, err := oB.writeClearTombstone(ctx, gB); err != nil {
			t.Fatalf("writeClearTombstone (no list): %v", err)
		}
		rawPtrB, err := policygroup.ReadPointerRaw(ctx, storeB, "blocked")
		if err != nil {
			t.Fatalf("ReadPointerRaw(B): %v", err)
		}
		if !rawPtrB.Removed || rawPtrB.Source.Kind != sourceKindCountry || rawPtrB.Source.Key != "countries=NL" {
			t.Fatalf("tombstone without list = %+v, want kind=country key=countries=NL", rawPtrB)
		}
	})

	t.Run("refused update and first-time registries commit preserve pause; changing written registry releases pause", func(t *testing.T) {
		store := newMemStateStore()
		notices := &memNoticeSink{store: store}
		now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

		// Seed a durable clear tombstone for "cleared" (as from a prior clear).
		tombstone := policygroup.Pointer{
			Group:       "cleared",
			Source:      policygroup.SourceIdentity{Kind: sourceKindCountry, Key: "countries=NL"},
			Generation:  1,
			Removed:     true,
			LastOutcome: "cleared",
		}
		rawTomb, err := policygroup.EncodePointer(&tombstone)
		if err != nil {
			t.Fatalf("EncodePointer: %v", err)
		}
		if err := store.StatePut(ctx, policygroup.PointerKey("cleared"), rawTomb); err != nil {
			t.Fatalf("put tombstone: %v", err)
		}

		cfgNone := makeCountryOwnerConfig(t, map[string]rirSourceSpec{}, map[string][]string{
			"cleared": {"NL"},
			"active":  {"US"},
		})
		o := newOwner(store, notices, nil, nil, nil)
		o.clock = func() time.Time { return now }
		o.installConfig(ctx, cfgNone)
		o.loadStored(ctx)
		o.publishView(ctx)

		if !o.sched.isPaused("cleared") {
			t.Fatal("cleared group must be paused after loadStored")
		}

		// 1. Refused update leaves pause intact and contacts no registry.
		if _, err := o.refreshGroupNow(ctx, "cleared"); err == nil {
			t.Fatal("update policy address-group cleared must be refused with no registries written")
		}
		if !o.sched.isPaused("cleared") {
			t.Fatal("refused update MUST NOT release pause on cleared group")
		}

		// 2. Commit writing all 5 registries for the first time leaves "cleared" paused!
		cfgAll := makeCountryOwnerConfig(t, allFive, map[string][]string{
			"cleared": {"NL"},
			"active":  {"US"},
		})
		o.installConfig(ctx, cfgAll)
		o.publishView(ctx)

		if !o.sched.isPaused("cleared") {
			t.Fatal("commit writing registries for the first time MUST NOT release pause on cleared group")
		}
		if o.sched.isPaused("active") {
			t.Fatal("non-cleared country group must NOT be paused")
		}
		row := o.buildShowRow(ctx, o.mustGroup("cleared"), now)
		if row.NextAttempt != "paused" {
			t.Fatalf("show next-attempt for cleared group = %q, want paused", row.NextAttempt)
		}
		// Refreshing active group rebuilds active but MUST NOT rebuild cleared.
		if _, err := o.refreshGroupNow(ctx, "active"); err != nil {
			t.Fatalf("refreshGroupNow(active): %v", err)
		}
		if _, populated := o.datasets["cleared"]; populated {
			t.Fatal("cleared group must remain empty after active group refreshes")
		}

		// 3. Explicit non-refused update on cleared releases pause and populates it.
		if _, err := o.refreshGroupNow(ctx, "cleared"); err != nil {
			t.Fatalf("refreshGroupNow(cleared): %v", err)
		}
		if o.sched.isPaused("cleared") {
			t.Fatal("explicit non-refused update must release pause")
		}
		if _, populated := o.datasets["cleared"]; !populated {
			t.Fatal("explicit non-refused update must populate cleared group")
		}

		// 4. Re-clear, then commit changing an ALREADY-written registry -> releases pause!
		gCleared, _ := o.cfg.groupByName("cleared")
		if _, _, err := o.writeClearTombstone(ctx, gCleared); err != nil {
			t.Fatalf("writeClearTombstone: %v", err)
		}
		if !o.sched.isPaused("cleared") {
			t.Fatal("cleared group should be paused again")
		}
		changedFive := mock.sources(true)
		changedFive["arin"] = rirSourceSpec{
			Registry:      "arin",
			URL:           mock.srv.URL + "/arin?v=2",
			VerifyMD5:     true,
			SourceAddress: network.SourceAddressAuto(),
			SourceRaw:     "auto",
		}
		cfgChanged := makeCountryOwnerConfig(t, changedFive, map[string][]string{
			"cleared": {"NL"},
			"active":  {"US"},
		})
		o.installConfig(ctx, cfgChanged)
		if o.sched.isPaused("cleared") {
			t.Fatal("commit changing an already-written registry MUST release pause")
		}

		// 5. Re-clear, then commit changing country codes -> releases pause!
		gCleared2, _ := o.cfg.groupByName("cleared")
		if _, _, err := o.writeClearTombstone(ctx, gCleared2); err != nil {
			t.Fatalf("writeClearTombstone(2): %v", err)
		}
		cfgCountryChanged := makeCountryOwnerConfig(t, changedFive, map[string][]string{
			"cleared": {"NL", "BE"},
			"active":  {"US"},
		})
		o.installConfig(ctx, cfgCountryChanged)
		if o.sched.isPaused("cleared") {
			t.Fatal("commit changing country codes MUST release pause")
		}
	})
}

// Sanity check that show policy address-group prints empty source for unwritten
// registries while keeping prefixes/count/age for a kept stored list (AC-14).
func TestShowCountryGroupEmptySourceAndKeptList(t *testing.T) {
	ctx := context.Background()
	mock := newRIRMockServer(t, standardFiveRIRFixtures())
	allFive := mock.sources(true)
	store := newMemStateStore()
	listTime := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	seedOldCountryPointerAndDataset(t, store, "blocked", []string{"NL"}, allFive, listTime, listTime)

	cfgNone := makeCountryOwnerConfig(t, map[string]rirSourceSpec{}, map[string][]string{"blocked": {"NL"}})
	o := newOwner(store, &memNoticeSink{store: store}, nil, nil, nil)
	o.clock = func() time.Time { return listTime.Add(time.Hour) }
	o.installConfig(ctx, cfgNone)
	o.loadStored(ctx)
	o.publishView(ctx)

	row := o.buildShowRow(ctx, o.mustGroup("blocked"), listTime.Add(time.Hour))
	if row.MembersIPv4 != 1 {
		t.Fatalf("MembersIPv4 = %d, want 1 for kept stored list", row.MembersIPv4)
	}
	if row.FetchedAt == "" {
		t.Fatal("expected FetchedAt to be shown for kept stored list")
	}
	if row.NextAttempt != "" {
		t.Fatalf("NextAttempt = %q, want empty when registries are not written", row.NextAttempt)
	}
	if len(row.Registries) != 5 {
		t.Fatalf("expected 5 registry rows, got %d", len(row.Registries))
	}
	for _, r := range row.Registries {
		if r.Source != "" {
			t.Errorf("unwritten registry %s source = %q, want empty", r.Registry, r.Source)
		}
	}

	// Verify restore selector refuses partial RIR sources too.
	polJSON, _ := json.Marshal(map[string]any{
		leafAddressGroup: map[string]any{
			"blocked": map[string]any{sourceKindCountry: []any{"NL"}},
		},
	})
	if err := selectAddressGroupRestoreInputs(ctx, []rpc.ConfigSection{{Root: policy.RootName, Data: string(polJSON)}}, nil); err == nil {
		t.Fatal("selectAddressGroupRestoreInputs must refuse country group without RIR sources")
	}
}
