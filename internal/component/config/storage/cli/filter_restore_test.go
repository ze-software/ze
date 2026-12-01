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
	_ "github.com/ze-software/ze/internal/component/firewall/plugins/domain"
	_ "github.com/ze-software/ze/internal/component/firewall/plugins/irr"
	irrstore "github.com/ze-software/ze/internal/component/resolve/irr/store"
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
	filterRestoreDNS4        = `{"addresses":["192.0.2.8"],"resolved-at":"2026-11-01T12:00:00Z","status":"SERVFAIL","failing-since":"2026-11-01T12:05:00Z","expires-at":"2026-11-01T13:00:00Z"}`
	filterRestoreDNS6        = `{"addresses":null,"resolved-at":"2026-11-01T12:00:00Z","status":"NXDOMAIN"}`
	filterRestoreExistingDNS = `{"addresses":["192.0.2.9"],"resolved-at":"2026-11-01T12:00:00Z","status":"NOERROR"}`
)

const filterRestoreConfig = `firewall {
	backend kernel;
	domain-group restore { domain-names [ api.example.com ]; }
	domain-group unused { domain-names [ unused.example.com ]; }
	table restore {
		family inet;
		chain inbound {
			type filter;
			hook input;
			priority 0;
			policy accept;
			term from-dns {
				from { source-domain-group restore; }
				then { accept; }
			}
			term from-set {
				from { source-as-set AS-EXPLICIT; }
				then { accept; }
			}
			term from-asn {
				from { source-asn 65001; }
				then { accept; }
			}
		}
	}
}
`

var (
	filterRestoreV4Key = zefs.KeyFirewallDomainGroup.Key("restore", "api.example.com", "ipv4")
	filterRestoreV6Key = zefs.KeyFirewallDomainGroup.Key("restore", "api.example.com", "ipv6")
)

// VALIDATES: AC-1, AC-2, AC-4 and AC-7 through the standalone restore path.
// PREVENTS: text-only restore, copying unrelated records, and updating a writable artifact in place.
func TestOfflineRestorePublishesSelectedFilterInputs(t *testing.T) {
	inputs := filterRestoreSourceKeys(t)
	args := filterRestoreArtifact(t, inputs)
	for _, backend := range []string{"tree", "zefs"} {
		t.Run(backend, func(t *testing.T) {
			target, path := filterRestoreTarget(t, backend)
			require.NoError(t, target.WriteKey(filterRestoreV4Key, []byte(filterRestoreExistingDNS)))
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
		{"uninitialized-dns", "api.example.com", func(_ *testing.T, inputs map[string][]byte) {
			inputs[filterRestoreV6Key] = []byte(`{"addresses":null}`)
		}},
		{"missing-dns-family", "api.example.com", func(_ *testing.T, inputs map[string][]byte) {
			delete(inputs, filterRestoreV6Key)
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
	// A value at this key prevents making its descendant key for the answers.
	require.NoError(t, target.WriteKey("meta/firewall/domain-group/restore", []byte("existing value")))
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
	if key == filterRestoreV6Key {
		active, err := storage.ReadActiveConfigWithGuard(g.target, g.WriteGuard, filterRestoreDevice)
		if err != nil {
			return err
		}
		*g.selected = string(active) == filterRestoreConfig
		return errors.New("interrupted materialization of the selected DNS input")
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
	// The source's coordination generation should never be installed on a target.
	require.NoError(t, target.WriteKey(irrstore.GenerationKey(), []byte{0, 0, 0, 52}))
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

func filterRestoreSourceKeys(t *testing.T) map[string][]byte {
	t.Helper()
	inputs := map[string][]byte{
		filterRestoreV4Key:               []byte(filterRestoreDNS4),
		filterRestoreV6Key:               []byte(filterRestoreDNS6),
		filterRestoreOther:               []byte("source sentinel"),
		filterRestoreSourceOnly:          []byte("source-only sentinel"),
		filterRestoreOldGRMarker:         []byte("old source restart permission"),
		irrstore.GenerationKey():         {0, 0, 0, 9},
		zefs.KeyLocalAdminUsername.Key(): []byte("source-admin"),
	}
	when := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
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

func verifyFilterRestoreInputs(t *testing.T, target storage.Storage, inputs map[string][]byte) {
	t.Helper()
	for _, key := range []string{
		filterRestoreV4Key, filterRestoreV6Key, irrstore.BindingKey(filterRestoreASN),
		filterRestoreDatasetKey(t, inputs, filterRestoreExplicit),
		filterRestoreDatasetKey(t, inputs, filterRestoreBound),
	} {
		got, err := target.ReadKey(key)
		assert.NoError(t, err, key)
		assert.Equal(t, inputs[key], got, key)
	}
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
	for _, key := range []string{filterRestoreSourceOnly, filterRestoreOldGRMarker, irrstore.PointerKey("AS-UNUSED"), zefs.KeyLocalAdminUsername.Key()} {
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
