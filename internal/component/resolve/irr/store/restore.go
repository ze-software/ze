// Design: docs/architecture/irr-owner.md -- active and legacy IRR records in configuration restore.
// Related: consumer.go -- binding, pointer and verified dataset reads.

package store

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

// OwnerConfigRoot is the section that supplies the provider for legacy lists.
const OwnerConfigRoot = "system"

// RestoreRecords is the authorized source capture held by one IRR consumer.
type RestoreRecords interface {
	ReadKey(string) ([]byte, error)
	ListKeys(string) ([]string, error)
	Keep(string, []byte) error
}

// RestoreReader selects the durable records an IRR reference actually names.
// It MUST be used only while its source is held. Not safe for concurrent use.
type RestoreReader struct {
	source RestoreRecords
	server string
	legacy map[string][]string
}

// NewRestoreReader binds selection to the source's configured provider, used
// only when converting old per-name records with no provider in their codec.
// When the configuration names no server and source-address, old records are
// converted with UnknownProvider rather than an invented default server.
func NewRestoreReader(source RestoreRecords, sections []rpc.ConfigSection) (*RestoreReader, error) {
	server := ""
	for _, section := range sections {
		if section.Root != OwnerConfigRoot {
			continue
		}
		var root struct {
			System struct {
				IRR struct {
					Server        string `json:"server"`
					SourceAddress string `json:"source-address"`
				} `json:"irr"`
			} `json:"system"`
		}
		if err := json.Unmarshal([]byte(section.Data), &root); err != nil {
			return nil, err
		}
		if root.System.IRR.Server != "" && root.System.IRR.SourceAddress != "" {
			server = root.System.IRR.Server
		}
	}
	return &RestoreReader{source: source, server: server}, nil
}

// Capture checks the selected IRR reference and remembers its records. When
// asSet is empty the caller MUST supply a nonzero bare ASN. An explicit
// AS-SET does not need an ASN binding.
func (r *RestoreReader) Capture(ctx context.Context, asSet string, asn uint32) (StoredSet, error) {
	reader := &restoreStateReader{source: r.source, values: make(map[string][]byte)}
	var legacy *legacyRecord
	var err error
	if asSet == "" {
		asSet, legacy, err = r.restoreBinding(ctx, reader, asn)
	} else {
		asSet, err = ASSetName(asSet)
	}
	if err != nil {
		return StoredSet{}, err
	}

	pointer, err := ReadPointer(ctx, reader, asSet)
	var stored StoredSet
	if errors.Is(err, ErrNotStored) {
		stored, err = r.restoreLegacySet(reader, asSet, legacy)
	} else if err == nil {
		stored, err = ReadDataset(ctx, reader, asSet, pointer)
	}
	if err != nil {
		return StoredSet{}, fmt.Errorf("AS-SET %s: %w", asSet, err)
	}
	if len(stored.Dataset.IPv4()) == 0 && len(stored.Dataset.IPv6()) == 0 {
		return StoredSet{}, fmt.Errorf("AS-SET %s: %w", asSet, ErrNoPrefixes)
	}
	for key, value := range reader.values {
		if err := r.source.Keep(key, value); err != nil {
			return StoredSet{}, err
		}
	}
	return stored, nil
}

func (r *RestoreReader) restoreBinding(ctx context.Context, reader *restoreStateReader, asn uint32) (string, *legacyRecord, error) {
	if asn == 0 {
		return "", nil, errors.New("stored IRR reference has no ASN")
	}
	binding, err := ReadBinding(ctx, reader, asn)
	if err == nil {
		return binding.ASSet, nil, nil
	}
	if !errors.Is(err, ErrNotStored) {
		return "", nil, fmt.Errorf("ASN %d: read binding: %w", asn, err)
	}
	legacy, err := r.findLegacy("AS" + textbuf.StringUint32(asn))
	if err != nil {
		return "", nil, fmt.Errorf("ASN %d: read legacy binding: %w", asn, err)
	}
	value, err := EncodeBinding(Binding{ASSet: legacy.asSet})
	if err != nil {
		return "", nil, err
	}
	reader.values[BindingKey(asn)] = value
	return legacy.asSet, &legacy, nil
}

func (r *RestoreReader) restoreLegacySet(reader *restoreStateReader, asSet string, supplied *legacyRecord) (StoredSet, error) {
	legacy, err := r.findLegacy(asSet)
	if errors.Is(err, ErrNotStored) && supplied != nil {
		legacy, err = *supplied, nil
	}
	if err != nil {
		return StoredSet{}, err
	}
	dataset, err := legacyDataset(asSet, r.server, legacy)
	if err != nil {
		return StoredSet{}, err
	}
	value := make([]byte, dataset.EncodedLen())
	dataset.WriteTo(value, 0)
	if supplied != nil && legacy.entry.Name != supplied.entry.Name {
		other, err := legacyDataset(asSet, r.server, *supplied)
		if err != nil {
			return StoredSet{}, err
		}
		otherValue := make([]byte, other.EncodedLen())
		other.WriteTo(otherValue, 0)
		if !bytes.Equal(value, otherValue) {
			return StoredSet{}, errors.New("legacy prefix records disagree")
		}
	}
	digest := DatasetDigest(value)
	// Source conversion has no generation. One is only a syntactically valid
	// private pointer; the destination assigns the published generation.
	pointer := Pointer{Server: dataset.Server(), Digest: hex.EncodeToString(digest[:]), Generation: 1}
	encoded, err := EncodePointer(pointer)
	if err != nil {
		return StoredSet{}, err
	}
	reader.values[PointerKey(asSet)] = encoded
	reader.values[pointer.DatasetKey(asSet)] = value
	return StoredSet{Pointer: pointer, Dataset: dataset}, nil
}

func (r *RestoreReader) findLegacy(name string) (legacyRecord, error) {
	prefix := zefs.KeyIRRPrefixCache.Prefix()
	if r.legacy == nil {
		keys, err := r.source.ListKeys(prefix)
		if err != nil {
			return legacyRecord{}, err
		}
		r.legacy = make(map[string][]string)
		for _, key := range keys {
			segment := strings.TrimPrefix(key, prefix)
			canonical, err := ASSetName(segment)
			if err != nil {
				continue
			}
			r.legacy[canonical] = append(r.legacy[canonical], key)
		}
	}
	keys := r.legacy[name]
	if len(keys) == 0 {
		return legacyRecord{}, ErrNotStored
	}
	if len(keys) != 1 {
		return legacyRecord{}, fmt.Errorf("more than one legacy key names %s", name)
	}
	key := keys[0]
	value, err := r.source.ReadKey(key)
	if err != nil {
		return legacyRecord{}, err
	}
	set, entry, err := DecodeLegacyEntry(strings.TrimPrefix(key, prefix), value)
	if err != nil {
		return legacyRecord{}, err
	}
	return legacyRecord{asSet: set, entry: entry}, nil
}

type legacyRecord struct {
	asSet string
	entry CachedEntry
}

// DecodeLegacyEntry validates an old per-name record and returns the AS-SET
// it supplies. Both startup conversion and restore use this identity rule.
func DecodeLegacyEntry(name string, value []byte) (string, CachedEntry, error) {
	var entry CachedEntry
	if err := json.Unmarshal(value, &entry); err != nil {
		return "", CachedEntry{}, err
	}
	if entry.Name != name {
		return "", CachedEntry{}, fmt.Errorf("stored entry names %s, not the key's %s", entry.Name, name)
	}
	queried := entry.ASSet
	if queried == "" {
		queried = name
	}
	asSet, err := ASSetName(queried)
	if err != nil {
		return "", CachedEntry{}, err
	}
	return asSet, entry, nil
}

func legacyDataset(asSet, server string, record legacyRecord) (Dataset, error) {
	if record.asSet != asSet {
		return Dataset{}, fmt.Errorf("legacy record names %s, not %s", record.asSet, asSet)
	}
	if record.entry.RefreshedAt.IsZero() {
		return Dataset{}, errors.New("legacy prefix record has no successful refresh time")
	}
	in := DatasetInput{
		ASSet: asSet, Server: server, IPv4: record.entry.IPv4, IPv6: record.entry.IPv6,
		RefreshedAt: record.entry.RefreshedAt, CheckedAt: record.entry.RefreshedAt, StaleSince: record.entry.StaleSince,
	}
	if server == "" {
		in.UnknownProvider = true
	}
	return NewDataset(in)
}

type restoreStateReader struct {
	source RestoreRecords
	values map[string][]byte
}

func (r *restoreStateReader) StateGet(ctx context.Context, key string) ([]byte, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if bytes, found := r.values[key]; found {
		return bytes, true, nil
	}
	value, err := r.source.ReadKey(key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	r.values[key] = value
	return value, true, nil
}
