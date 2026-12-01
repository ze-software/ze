// Design: docs/architecture/storage-backends.md -- immutable restore records beside the candidate.
// Related: restore_publication.go -- the active stamp chooses which records recover.

package storage

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/zefs"
)

type restoreManifestEntry struct {
	Owner  string `json:"owner"`
	Key    string `json:"key"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

type restoreManifest struct {
	Stamp    string                 `json:"stamp"`
	Captured []restoreManifestEntry `json:"captured"`
	Native   []restoreManifestEntry `json:"native"`
}

type restoreObjects struct {
	manifest []byte
	data     map[string][]byte
}

func buildRestoreObjects(stamp string, captured, native []restoreInputRecord) (restoreObjects, error) {
	objects := restoreObjects{data: make(map[string][]byte)}
	manifest := restoreManifest{Stamp: stamp}
	manifest.Captured = objects.entries(captured)
	manifest.Native = objects.entries(native)
	var err error
	objects.manifest, err = json.Marshal(manifest)
	return objects, err
}

func (o restoreObjects) entries(records []restoreInputRecord) []restoreManifestEntry {
	entries := make([]restoreManifestEntry, 0, len(records))
	for _, record := range records {
		digest := contentDigest(record.data)
		o.data[digest] = record.data
		entries = append(entries, restoreManifestEntry{Owner: record.owner, Key: record.key, Digest: digest, Size: len(record.data)})
	}
	return entries
}

func (o restoreObjects) write(guard WriteGuard, stamp string) error {
	for digest, value := range o.data {
		if err := guard.WriteKey(zefs.KeyConfigRestoreObject.Key(stamp, digest), value); err != nil {
			return err
		}
	}
	return guard.WriteKey(zefs.KeyConfigRestoreManifest.Key(stamp), o.manifest)
}

func readRestoreManifest(read func(string) ([]byte, error), stamp, digest string) (restoreManifest, error) {
	value, err := read(zefs.KeyConfigRestoreManifest.Key(stamp))
	if err != nil {
		return restoreManifest{}, err
	}
	if contentDigest(value) != digest {
		return restoreManifest{}, errors.New("saved filter manifest digest does not match its publication")
	}
	var manifest restoreManifest
	if err := json.Unmarshal(value, &manifest); err != nil {
		return restoreManifest{}, err
	}
	if manifest.Stamp != stamp {
		return restoreManifest{}, errors.New("saved filter manifest belongs to another version")
	}
	if max(len(manifest.Captured), len(manifest.Native)) > restoreRecordsMax {
		return restoreManifest{}, fmt.Errorf("saved filter manifest exceeds %d records", restoreRecordsMax)
	}
	if !slices.IsSortedFunc(manifest.Captured, compareRestoreManifestEntries) {
		return restoreManifest{}, errors.New("saved filter manifest entries are out of order")
	}
	return manifest, nil
}

func compareRestoreManifestEntries(a, b restoreManifestEntry) int {
	if cmp := strings.Compare(a.Owner, b.Owner); cmp != 0 {
		return cmp
	}
	return strings.Compare(a.Key, b.Key)
}

func (e restoreManifestEntry) readValue(read func(string) ([]byte, error), stamp string) ([]byte, error) {
	if err := validateRestoreDigest(e.Digest); err != nil {
		return nil, fmt.Errorf("invalid digest for restored filter key %q: %w", e.Key, err)
	}
	data, err := read(zefs.KeyConfigRestoreObject.Key(stamp, e.Digest))
	if err != nil {
		return nil, fmt.Errorf("read object for filter key %q: %w", e.Key, err)
	}
	if len(data) != e.Size {
		return nil, fmt.Errorf("saved object for filter key %q does not match its manifest", e.Key)
	}
	if contentDigest(data) != e.Digest {
		return nil, fmt.Errorf("saved object for filter key %q does not match its manifest", e.Key)
	}
	if err := validateRestoreRuntimeKey(e.Key, data); err != nil {
		return nil, err
	}
	return data, nil
}

func validateRestoreDigest(digest string) error {
	if len(digest) != 64 {
		return errors.New("digest must contain 64 hexadecimal digits")
	}
	var raw [32]byte
	_, err := hex.Decode(raw[:], []byte(digest))
	return err
}

func (m restoreManifest) materialize(target Storage, guard WriteGuard) error {
	seen := make(map[string]struct{}, len(m.Native))
	for _, record := range m.Native {
		if !statestore.PluginKeyWritable(record.Owner, record.Key) {
			return fmt.Errorf("filter record %s is not writable by %s", record.Key, record.Owner)
		}
		if _, exists := seen[record.Key]; exists {
			return fmt.Errorf("filter record %s is listed twice", record.Key)
		}
		seen[record.Key] = struct{}{}
		data, err := record.readValue(guard.ReadKey, m.Stamp)
		if err != nil {
			return err
		}
		current, found, err := readAdmissionKeyLocked(guard, record.Key)
		if err != nil {
			return err
		}
		if found && bytes.Equal(current, data) {
			// A previous attempt may have installed these bytes and lost the
			// directory barrier. Recovery must confirm their durability.
			if err := syncRestoreTreeKey(target, record.Key); err != nil {
				return err
			}
			continue
		}
		if err := guard.WriteKey(record.Key, data); err != nil {
			return fmt.Errorf("publish filter key %q: %w", record.Key, err)
		}
	}
	return nil
}
