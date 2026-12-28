// Design: docs/architecture/storage-backends.md -- restoring a config with its filter inputs.
// Related: cmd_restore.go -- the standalone configuration restore entry point.

package cli

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	_ "github.com/ze-software/ze/internal/component/firewall"
	_ "github.com/ze-software/ze/internal/component/firewall/plugins/irr"
	irrstore "github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/internal/core/policygroup"
	_ "github.com/ze-software/ze/internal/plugins/addressgroup"
	_ "github.com/ze-software/ze/internal/plugins/irr"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	filterRestoreDevice      = "router.conf"
	filterRestoreSource      = "source.conf"
	filterRestoreBefore      = "firewall {}\n"
	filterRestoreOther       = "meta/test/restore-unrelated"
	filterRestoreSourceOnly  = "meta/test/restore-source-only"
	filterRestoreOldGRMarker = "meta/bgp/gr-marker"
	filterRestoreASN         = 65001
	filterRestoreExplicit    = "AS-EXPLICIT"
	filterRestoreBound       = "AS-BOUND"
	filterRestoreGroup       = "restore"
	filterRestoreUnusedGroup = "unused"
)

const filterRestoreConfig = `policy {
	address-group restore { dns [ api.example.com ]; }
	address-group unused { dns [ unused.example.com ]; }
}
firewall {
	backend kernel;
	table restore {
		family inet;
		chain inbound {
			type filter;
			hook input;
			priority 0;
			policy accept;
			term from-dns {
				when { source-address "@restore"; }
				then { accept; }
			}
			term from-set {
				when { source-as-set AS-EXPLICIT; }
				then { accept; }
			}
			term from-asn {
				when { source-asn 65001; }
				then { accept; }
			}
		}
	}
}
`

var filterRestoreGroupPointerKey = policygroup.PointerKey(filterRestoreGroup)

const (
	restoreDNSName  = "api.example.com"
	restoreDNSA     = `{"addresses":["192.0.2.8"],"status":"SERVFAIL","resolved-at":"2026-11-01T11:45:00Z","expires-at":"2026-11-01T11:55:00Z","failing-since":"2026-11-01T11:56:00Z"}`
	restoreDNSAAAA  = `{"addresses":["2001:db8::8"],"status":"NOERROR","resolved-at":"2026-11-01T12:00:00Z","expires-at":"2026-11-01T12:05:00Z"}`
	restoreDNSEmpty = `{"addresses":[],"status":"NOERROR","resolved-at":"2026-11-01T12:00:00Z","expires-at":"2026-11-01T12:03:00Z"}`
)

// VALIDATES: AC-2 restores the exact source answers, expiry and outage state.
// PREVENTS: the next refresh reusing a conflicting destination answer.
func TestOfflineRestoreDNSAnswers(t *testing.T) {
	a := policygroup.DNSAnswerKey(filterRestoreGroup, restoreDNSName, "ipv4")
	aaaa := policygroup.DNSAnswerKey(filterRestoreGroup, restoreDNSName, "ipv6")
	unused := policygroup.DNSAnswerKey(filterRestoreUnusedGroup, "unused.example.com", "ipv4")
	obsolete := policygroup.DNSAnswerKey(filterRestoreGroup, "old.example.com", "ipv6")
	for _, name := range []string{"outage", "known-empty"} {
		t.Run(name, func(t *testing.T) {
			inputs := filterRestoreSourceKeys(t)
			inputs[unused] = []byte("unreadable unused answer")
			inputs[obsolete] = []byte("unreadable obsolete answer")
			if name == "known-empty" {
				when := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
				pk, ptr, dk, ds := filterRestoreAddressGroupEntry(t, filterRestoreGroup, restoreDNSName, "", "", 9, when)
				inputs[pk], inputs[dk] = ptr, ds
				inputs[a], inputs[aaaa] = []byte(restoreDNSEmpty), []byte(restoreDNSEmpty)
			}
			target, _ := filterRestoreTarget(t, "tree")
			previous := []byte(`{"addresses":["192.0.2.9"],"status":"NOERROR","resolved-at":"2026-11-01T12:00:00Z","expires-at":"2026-11-02T12:00:00Z"}`)
			require.NoError(t, target.WriteKey(a, previous))
			require.NoError(t, target.WriteKey(unused, previous))
			_, _, err := restoreConfig(target, filterRestoreArtifact(t, inputs), filterRestoreDevice)
			require.NoError(t, err)
			for _, key := range []string{a, aaaa} {
				got, err := target.ReadKey(key)
				assert.NoError(t, err, key)
				assert.Equal(t, inputs[key], got, key)
			}
			got, err := target.ReadKey(unused)
			require.NoError(t, err)
			assert.Equal(t, previous, got)
			_, err = target.ReadKey(obsolete)
			require.ErrorIs(t, err, os.ErrNotExist)
		})
	}
}

// VALIDATES: AC-3 requires a valid answer for each family before staging.
// PREVENTS: filling a gap from the target or treating a bad record as empty.
func TestOfflineRestoreDNSRefusal(t *testing.T) {
	key := policygroup.DNSAnswerKey(filterRestoreGroup, restoreDNSName, "ipv6")
	for _, tc := range []struct{ name, record string }{
		{"missing", ""},
		{"malformed", "{"},
		{"uninitialized", "{}"},
		{"wrong-family", restoreDNSA},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inputs := filterRestoreSourceKeys(t)
			delete(inputs, key)
			if tc.record != "" {
				inputs[key] = []byte(tc.record)
			}
			target, _ := filterRestoreTarget(t, "tree")
			require.NoError(t, target.WriteKey(key, []byte(restoreDNSAAAA)))
			before := filterRestoreSnapshot(t, target)
			_, _, err := restoreConfig(target, filterRestoreArtifact(t, inputs), filterRestoreDevice)
			require.Error(t, err)
			assert.ErrorContains(t, err, filterRestoreSource)
			assert.ErrorContains(t, err, filterRestoreGroup)
			assert.ErrorContains(t, err, restoreDNSName)
			assert.ErrorContains(t, err, "ipv6")
			assert.Equal(t, before, filterRestoreSnapshot(t, target))
		})
	}
}

// VALIDATES: AC-1, AC-2, AC-4 and AC-7 through the standalone restore path.
// PREVENTS: text-only restore, copying unrelated records, and updating a writable artifact in place.
func TestOfflineRestorePublishesSelectedFilterInputs(t *testing.T) {
	inputs := filterRestoreSourceKeys(t)
	args := filterRestoreArtifact(t, inputs)
	for _, backend := range []string{"tree", "zefs"} {
		t.Run(backend, func(t *testing.T) {
			target, path := filterRestoreTarget(t, backend)
			when := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
			priorPtrKey, priorPtr, priorDSKey, priorDS := filterRestoreAddressGroupEntry(t, filterRestoreGroup, "api.example.com", "192.0.2.9/32", "", 4, when)
			require.NoError(t, target.WriteKey(priorDSKey, priorDS))
			require.NoError(t, target.WriteKey(priorPtrKey, priorPtr))
			prior, err := os.Open(path)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, prior.Close()) })
			// Keep the predecessor inode alive through both the policy and
			// cleanup publications so its inode number cannot be recycled.
			priorFile, err := prior.Stat()
			require.NoError(t, err)
			var previousImage []byte
			if backend == "zefs" {
				previousImage, err = io.ReadAll(prior)
				require.NoError(t, err)
			}

			_, source, err := restoreConfig(target, args, filterRestoreDevice)
			require.NoError(t, err)
			require.Equal(t, filterRestoreSource, source)
			requireActive(t, target, filterRestoreDevice, filterRestoreConfig)
			verifyFilterRestoreInputs(t, target, inputs)
			if backend == "zefs" {
				updatedFile, err := os.Stat(path)
				require.NoError(t, err)
				assert.False(t, os.SameFile(priorFile, updatedFile), "publication must install a new inode")
				_, err = prior.Seek(0, io.SeekStart)
				require.NoError(t, err)
				retained, err := io.ReadAll(prior)
				require.NoError(t, err)
				assert.Equal(t, previousImage, retained, "the previous inode must keep its complete old image")
			}
		})
	}
}

// VALIDATES: AC-3 refuses a broken selected input before any target writer runs.
// PREVENTS: a dangling or malformed active record being accepted as an empty rule input.
func TestOfflineRestoreRefusesIncompleteFilterInputs(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ref    string
		change func(*testing.T, map[string][]byte)
	}{
		{"dangling-pointer", filterRestoreExplicit, func(t *testing.T, inputs map[string][]byte) {
			delete(inputs, filterRestoreDatasetKey(t, inputs, filterRestoreExplicit))
		}},
		{"wrong-digest", filterRestoreExplicit, func(t *testing.T, inputs map[string][]byte) {
			key := filterRestoreDatasetKey(t, inputs, filterRestoreExplicit)
			inputs[key] = inputs[filterRestoreDatasetKey(t, inputs, filterRestoreBound)]
		}},
		{"missing-asn-binding", "65001", func(_ *testing.T, inputs map[string][]byte) {
			delete(inputs, irrstore.BindingKey(filterRestoreASN))
		}},
		{"removed-address-group", filterRestoreGroup, func(t *testing.T, inputs map[string][]byte) {
			removed, err := policygroup.EncodePointer(&policygroup.Pointer{
				Group:      filterRestoreGroup,
				Source:     policygroup.SourceIdentity{Kind: "dns", DNSNames: []string{"api.example.com"}},
				Generation: 9,
				Removed:    true,
			})
			require.NoError(t, err)
			inputs[filterRestoreGroupPointerKey] = removed
		}},
		{"missing-address-group-dataset", filterRestoreGroup, func(t *testing.T, inputs map[string][]byte) {
			delete(inputs, filterRestoreAddressGroupDatasetKey(t, inputs, filterRestoreGroup))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inputs := filterRestoreSourceKeys(t)
			tc.change(t, inputs)
			args := filterRestoreArtifact(t, inputs)
			target, _ := filterRestoreTarget(t, "tree")
			before := filterRestoreSnapshot(t, target)

			_, _, err := restoreConfig(target, args, filterRestoreDevice)
			require.Error(t, err)
			assert.ErrorContains(t, err, filterRestoreSource)
			assert.ErrorContains(t, err, tc.ref)
			assert.Equal(t, before, filterRestoreSnapshot(t, target), "refusal must precede staging")
		})
	}
}

// VALIDATES: AC-7 recovers an unambiguous legacy IRR binding and its saved prefixes.
// PREVENTS: a complete older backup requiring a network refresh before filtering.
func TestOfflineRestoreConvertsUnambiguousLegacyIRR(t *testing.T) {
	inputs := filterRestoreSourceKeys(t)
	delete(inputs, irrstore.BindingKey(filterRestoreASN))
	delete(inputs, filterRestoreDatasetKey(t, inputs, filterRestoreBound))
	delete(inputs, irrstore.PointerKey(filterRestoreBound))
	when := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
	prefix := netip.MustParsePrefix("198.51.100.0/24")
	legacyKey := zefs.KeyIRRPrefixCache.Key("AS65001")
	var err error
	inputs[legacyKey], err = json.Marshal(irrstore.CachedEntry{
		Name: "AS65001", ASSet: filterRestoreBound, IPv4: []netip.Prefix{prefix}, RefreshedAt: when,
	})
	require.NoError(t, err)
	args := filterRestoreArtifact(t, inputs)
	target, _ := filterRestoreTarget(t, "tree")

	_, _, err = restoreConfig(target, args, filterRestoreDevice)
	require.NoError(t, err)
	encodedBinding, err := target.ReadKey(irrstore.BindingKey(filterRestoreASN))
	require.NoError(t, err)
	binding, err := irrstore.DecodeBinding(encodedBinding)
	require.NoError(t, err)
	assert.Equal(t, filterRestoreBound, binding.ASSet)
	assert.True(t, binding.DiscoveredAt.IsZero(), "the old cache does not give a binding discovery time")
	encodedPointer, err := target.ReadKey(irrstore.PointerKey(binding.ASSet))
	require.NoError(t, err)
	pointer, err := irrstore.DecodePointer(encodedPointer)
	require.NoError(t, err)
	key := pointer.DatasetKey(binding.ASSet)
	encodedDataset, err := target.ReadKey(key)
	require.NoError(t, err)
	dataset, err := irrstore.DecodeDataset(key, encodedDataset)
	require.NoError(t, err)
	assert.Equal(t, []netip.Prefix{prefix}, dataset.IPv4())
	assert.Equal(t, when, dataset.RefreshedAt())
	assert.Equal(t, when, dataset.CheckedAt())
	_, err = target.ReadKey(legacyKey)
	assert.ErrorIs(t, err, os.ErrNotExist)
}

// VALIDATES: AC-5 keeps recovery evidence if a selected tree's inputs cannot finish publication.
// PREVENTS: a backup capturing mixed data after an incomplete selected restore.
func TestOfflineRestoreResumesAfterInputPublicationFailure(t *testing.T) {
	inputs := filterRestoreSourceKeys(t)
	args := filterRestoreArtifact(t, inputs)
	target, _ := filterRestoreTarget(t, "tree")
	interrupted := &filterRestoreFaultStore{Storage: target}

	_, _, err := restoreConfig(interrupted, args, filterRestoreDevice)
	require.Error(t, err)
	assert.True(t, interrupted.selected, "the new active stamp is installed before native inputs are visible")
	requireActive(t, target, filterRestoreDevice, filterRestoreConfig)
	_, err = storage.Backup(target, filepath.Join(t.TempDir(), "mixed.zefs"), false)
	require.Error(t, err)
	assert.ErrorContains(t, err, "restore")

	_, _, err = restoreConfig(target, args, filterRestoreDevice)
	require.NoError(t, err)
	verifyFilterRestoreInputs(t, target, inputs)
	_, err = storage.Backup(target, filepath.Join(t.TempDir(), "settled.zefs"), false)
	require.NoError(t, err)
}

// VALIDATES: AC-5 leaves the previous ZeFS artifact intact on failure before its full rename.
// PREVENTS: flushing the in-memory prefix of a failed multi-key restore.
func TestOfflineRestoreLeavesZeFSBackingOnFailedMaterialization(t *testing.T) {
	args := filterRestoreArtifact(t, filterRestoreSourceKeys(t))
	target, path := filterRestoreTarget(t, "zefs")
	// A value at this key prevents making its descendant key for the dataset.
	require.NoError(t, target.WriteKey("meta/address-group/data/restore", []byte("existing value")))
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	priorFile, err := os.Stat(path)
	require.NoError(t, err)

	_, _, err = restoreConfig(target, args, filterRestoreDevice)
	require.Error(t, err)
	requireActive(t, target, filterRestoreDevice, filterRestoreBefore)
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	currentFile, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, before, after)
	assert.True(t, os.SameFile(priorFile, currentFile), "failed staging must never rename over the prior artifact")
}

// VALIDATES: AC-5 publishes an explicit file with the selected config and its saved inputs.
// PREVENTS: changing only stored history while a loose file retains different policy text.
func TestOfflineRestorePublishesExplicitConfigFile(t *testing.T) {
	inputs := filterRestoreSourceKeys(t)
	args := filterRestoreArtifact(t, inputs)
	target, database := filterRestoreTarget(t, "tree")
	path := filepath.Join(filepath.Dir(database), filterRestoreDevice)
	require.NoError(t, storage.WriteConfigFile(target, path, []byte(filterRestoreBefore)))
	prior, err := os.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, prior.Close()) })
	priorFile, err := prior.Stat()
	require.NoError(t, err)
	bound := storage.BindConfigSource(target, path, storage.ConfigSourceFile)

	_, _, err = restoreConfig(bound, args, path)
	require.NoError(t, err)
	updatedFile, err := os.Stat(path)
	require.NoError(t, err)
	assert.False(t, os.SameFile(priorFile, updatedFile))
	old, err := io.ReadAll(prior)
	require.NoError(t, err)
	assert.Equal(t, filterRestoreBefore, string(old))
	disk, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, filterRestoreConfig, string(disk))
	verifyFilterRestoreInputs(t, target, inputs)
}

type filterRestoreFaultStore struct {
	storage.Storage
	selected bool
}

func (s *filterRestoreFaultStore) AcquireLock(name string) (storage.WriteGuard, error) {
	guard, err := s.Storage.AcquireLock(name)
	if err != nil {
		return nil, err
	}
	return &filterRestoreFaultGuard{WriteGuard: guard, target: s.Storage, selected: &s.selected}, nil
}

type filterRestoreFaultGuard struct {
	storage.WriteGuard
	target   storage.Storage
	selected *bool
}

func (g *filterRestoreFaultGuard) WriteKey(key string, data []byte) error {
	if key == filterRestoreGroupPointerKey {
		active, err := storage.ReadActiveConfigWithGuard(g.target, g.WriteGuard, filterRestoreDevice)
		if err != nil {
			return err
		}
		*g.selected = string(active) == filterRestoreConfig
		return errors.New("interrupted materialization of the selected address-group input")
	}
	return g.WriteGuard.WriteKey(key, data)
}

func filterRestoreTarget(t *testing.T, backend string) (storage.Storage, string) {
	t.Helper()
	dir := t.TempDir()
	var target storage.Storage
	var err error
	path := filepath.Join(dir, storage.TreeName)
	if backend == "tree" {
		target, err = storage.Create(dir)
	} else {
		path = filepath.Join(dir, "target.zefs")
		target, err = storage.CreateBlob(path, zefs.Spare(0))
	}
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, target.Close()) })
	_, err = storage.RestoreConfig(target, filterRestoreDevice, []byte(filterRestoreBefore))
	require.NoError(t, err)
	require.NoError(t, target.WriteKey(filterRestoreOther, []byte("target sentinel")))
	// The source's coordination generations should never be installed on a target.
	require.NoError(t, target.WriteKey(irrstore.GenerationKey(), []byte{0, 0, 0, 52}))
	require.NoError(t, target.WriteKey(policygroup.GenerationKey(), []byte{0, 0, 0, 52}))
	return target, path
}

func filterRestoreArtifact(t *testing.T, inputs map[string][]byte) restoreArgs {
	t.Helper()
	path := filepath.Join(t.TempDir(), "backup.zefs")
	artifact, err := storage.CreateBlobPopulated(path, func(source storage.Storage) error {
		if _, err := storage.RestoreConfig(source, filterRestoreSource, []byte(filterRestoreConfig)); err != nil {
			return err
		}
		if _, err := storage.RestoreConfig(source, "unrelated.conf", []byte(filterRestoreBefore)); err != nil {
			return err
		}
		for key, value := range inputs {
			if err := source.WriteKey(key, value); err != nil {
				return err
			}
		}
		return nil
	}, false, zefs.Spare(0))
	require.NoError(t, err)
	require.NoError(t, artifact.Close())
	return restoreArgs{file: path, sourceName: filterRestoreSource, mode: restoreModeConfig}
}

func filterRestoreAddressGroupEntry(t *testing.T, group, dnsName, v4, v6 string, gen uint32, when time.Time) (string, []byte, string, []byte) {
	t.Helper()
	sourceID := policygroup.SourceIdentity{Kind: "dns", DNSNames: []string{dnsName}}
	var ipv4, ipv6 []netip.Prefix
	if v4 != "" {
		ipv4 = []netip.Prefix{netip.MustParsePrefix(v4)}
	}
	if v6 != "" {
		ipv6 = []netip.Prefix{netip.MustParsePrefix(v6)}
	}
	dataset, err := policygroup.NewDataset(policygroup.DatasetInput{
		Group:       group,
		SourceKind:  sourceID.Kind,
		SourceKey:   sourceID.CanonicalKey(),
		IPv4:        ipv4,
		IPv6:        ipv6,
		FetchedAt:   when,
		ValidatedAt: when,
	})
	require.NoError(t, err)
	dsBytes := make([]byte, dataset.EncodedLen())
	dataset.WriteTo(dsBytes, 0)
	digest := policygroup.DatasetDigest(dsBytes)
	pointer := policygroup.Pointer{
		Group:       group,
		Source:      sourceID,
		Digest:      hex.EncodeToString(digest[:]),
		Generation:  gen,
		FetchedAt:   when,
		ValidatedAt: when,
	}
	ptrBytes, err := policygroup.EncodePointer(&pointer)
	require.NoError(t, err)
	return policygroup.PointerKey(group), ptrBytes, pointer.DatasetKey(), dsBytes
}

func filterRestoreSourceKeys(t *testing.T) map[string][]byte {
	t.Helper()
	when := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
	inputs := map[string][]byte{
		filterRestoreOther:               []byte("source sentinel"),
		filterRestoreSourceOnly:          []byte("source-only sentinel"),
		filterRestoreOldGRMarker:         []byte("old source restart permission"),
		irrstore.GenerationKey():         {0, 0, 0, 9},
		policygroup.GenerationKey():      {0, 0, 0, 9},
		zefs.KeyLocalAdminUsername.Key(): []byte("source-admin"),
	}
	inputs[policygroup.DNSAnswerKey(filterRestoreGroup, restoreDNSName, "ipv4")] = []byte(restoreDNSA)
	inputs[policygroup.DNSAnswerKey(filterRestoreGroup, restoreDNSName, "ipv6")] = []byte(restoreDNSAAAA)
	for _, ag := range []struct{ name, dnsName, v4, v6 string }{
		{filterRestoreGroup, "api.example.com", "192.0.2.8/32", "2001:db8::8/128"},
		{filterRestoreUnusedGroup, "unused.example.com", "203.0.113.8/32", ""},
	} {
		ptrKey, ptrBytes, dsKey, dsBytes := filterRestoreAddressGroupEntry(t, ag.name, ag.dnsName, ag.v4, ag.v6, 9, when)
		inputs[dsKey] = dsBytes
		inputs[ptrKey] = ptrBytes
	}
	for _, item := range []struct{ name, prefix string }{
		{filterRestoreExplicit, "192.0.2.0/24"},
		{filterRestoreBound, "198.51.100.0/24"},
		{"AS-UNUSED", "203.0.113.0/24"},
	} {
		dataset, err := irrstore.NewDataset(irrstore.DatasetInput{
			ASSet: item.name, Server: "whois.radb.net", IPv4: []netip.Prefix{netip.MustParsePrefix(item.prefix)},
			RefreshedAt: when, CheckedAt: when,
		})
		require.NoError(t, err)
		value := make([]byte, dataset.EncodedLen())
		dataset.WriteTo(value, 0)
		digest := irrstore.DatasetDigest(value)
		pointer := irrstore.Pointer{Server: dataset.Server(), Generation: 9, Digest: hex.EncodeToString(digest[:])}
		inputs[pointer.DatasetKey(item.name)] = value
		inputs[irrstore.PointerKey(item.name)], err = irrstore.EncodePointer(pointer)
		require.NoError(t, err)
	}
	var err error
	inputs[irrstore.BindingKey(filterRestoreASN)], err = irrstore.EncodeBinding(irrstore.Binding{
		ASSet: filterRestoreBound, PeeringDBURL: "https://www.peeringdb.com/api", DiscoveredAt: when,
	})
	require.NoError(t, err)
	return inputs
}

func filterRestoreDatasetKey(t *testing.T, keys map[string][]byte, name string) string {
	t.Helper()
	pointer, err := irrstore.DecodePointer(keys[irrstore.PointerKey(name)])
	require.NoError(t, err)
	return pointer.DatasetKey(name)
}

func filterRestoreAddressGroupDatasetKey(t *testing.T, keys map[string][]byte, name string) string {
	t.Helper()
	pointer, err := policygroup.DecodePointer(keys[policygroup.PointerKey(name)])
	require.NoError(t, err)
	return pointer.DatasetKey()
}

func verifyFilterRestoreInputs(t *testing.T, target storage.Storage, inputs map[string][]byte) {
	t.Helper()
	for _, key := range []string{
		filterRestoreAddressGroupDatasetKey(t, inputs, filterRestoreGroup),
		policygroup.DNSAnswerKey(filterRestoreGroup, restoreDNSName, "ipv4"),
		policygroup.DNSAnswerKey(filterRestoreGroup, restoreDNSName, "ipv6"),
		irrstore.BindingKey(filterRestoreASN),
		filterRestoreDatasetKey(t, inputs, filterRestoreExplicit),
		filterRestoreDatasetKey(t, inputs, filterRestoreBound),
	} {
		got, err := target.ReadKey(key)
		assert.NoError(t, err, key)
		assert.Equal(t, inputs[key], got, key)
	}
	agPtrBytes, err := target.ReadKey(filterRestoreGroupPointerKey)
	require.NoError(t, err)
	agPtr, err := policygroup.DecodePointer(agPtrBytes)
	require.NoError(t, err)
	assert.Equal(t, filterRestoreAddressGroupDatasetKey(t, inputs, filterRestoreGroup), agPtr.DatasetKey())
	assert.Greater(t, agPtr.Generation, uint32(52), "the target assigns its own address-group coordination generation")
	for _, name := range []string{filterRestoreExplicit, filterRestoreBound} {
		value, err := target.ReadKey(irrstore.PointerKey(name))
		require.NoError(t, err)
		pointer, err := irrstore.DecodePointer(value)
		require.NoError(t, err)
		assert.Equal(t, filterRestoreDatasetKey(t, inputs, name), pointer.DatasetKey(name))
		assert.Greater(t, pointer.Generation, uint32(52), "the target assigns its own coordination generation")
	}
	got, err := target.ReadKey(filterRestoreOther)
	require.NoError(t, err)
	assert.Equal(t, "target sentinel", string(got))
	for _, key := range []string{
		filterRestoreSourceOnly,
		filterRestoreOldGRMarker,
		policygroup.PointerKey(filterRestoreUnusedGroup),
		irrstore.PointerKey("AS-UNUSED"),
		zefs.KeyLocalAdminUsername.Key(),
	} {
		_, err := target.ReadKey(key)
		require.ErrorIs(t, err, os.ErrNotExist, key)
	}
}

func filterRestoreSnapshot(t *testing.T, target storage.Storage) map[string]string {
	t.Helper()
	keys, err := target.ListKeys("")
	require.NoError(t, err)
	snapshot := make(map[string]string, len(keys))
	for _, key := range keys {
		value, err := target.ReadKey(key)
		require.NoError(t, err, key)
		snapshot[key] = string(value)
	}
	return snapshot
}
