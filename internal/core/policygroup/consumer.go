// Design: docs/architecture/config/yang-config-design.md -- Shared consumer reader for sourced address-groups
// Related: dataset.go -- binary dataset codec verified on read
// Related: pointer.go -- pointer and generation values read from state store
// Related: notice.go -- dataset-stored notices driving consumer re-reads

package policygroup

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
)

// StateReader is the read half of the plugin SDK state RPCs (sdk.Plugin.StateGet),
// all a consumer holding a read-only grant needs to read sourced address-groups.
type StateReader interface {
	StateGet(ctx context.Context, key string) ([]byte, bool, error)
}

// Named outcomes of consumer reads. ErrNotStored is the only error meaning the
// owner holds no active copy for the requested group and source (never fetched,
// cleared, or source identity changed). Every other error means a stored value
// exists and cannot be used: the consumer MUST keep what is currently enforced
// and report the failure.
var (
	ErrNotStored           = errors.New("policygroup: nothing is stored")
	ErrDatasetNotPointed   = errors.New("policygroup: the stored dataset is not the one its pointer names")
	ErrGenerationMalformed = errors.New("policygroup: the stored generation is malformed")
)

const generationLen = 4

// StoredDataset pairs the pointer a consumer read with the verified dataset it
// names. Only ReadDataset and ReadGroup construct one, so Dataset always passed
// its SHA-256 digest and key identity check.
type StoredDataset struct {
	Pointer Pointer
	Dataset Dataset
}

// ReadGeneration returns the last generation counter raised by the owner. A
// missing counter returns 0 with nil error; a value whose length is not 4
// bytes returns ErrGenerationMalformed.
func ReadGeneration(ctx context.Context, r StateReader) (uint32, error) {
	value, found, err := r.StateGet(ctx, GenerationKey())
	if err != nil {
		return 0, err
	}
	// refuse-by-default: guards GenerationKey -- StateIncrement starts at 1, so 0 unambiguously means no generation has been raised yet.
	if !found {
		return 0, nil
	}
	if len(value) != generationLen {
		return 0, fmt.Errorf("%w: %d bytes, want %d", ErrGenerationMalformed, len(value), generationLen)
	}
	return binary.BigEndian.Uint32(value), nil
}

// ReadPointerRaw reads and decodes group's stored pointer, including Removed
// tombstones as-is for the owner plugin. A missing key returns ErrNotStored.
func ReadPointerRaw(ctx context.Context, r StateReader, group string) (Pointer, error) {
	if !ValidName(group) {
		return Pointer{}, fmt.Errorf("%w: invalid group name %q", ErrPointerMalformed, group)
	}
	value, found, err := r.StateGet(ctx, PointerKey(group))
	if err != nil {
		return Pointer{}, err
	}
	if !found {
		return Pointer{}, ErrNotStored
	}
	ptr, err := DecodePointer(value)
	if err != nil {
		return Pointer{}, err
	}
	if ptr.Group != group {
		return Pointer{}, fmt.Errorf("%w: pointer under %s names group %q", ErrPointerMalformed, group, ptr.Group)
	}
	return ptr, nil
}

// ReadPointer reads group's active stored pointer. Both a missing pointer and
// a Removed clear tombstone return ErrNotStored.
func ReadPointer(ctx context.Context, r StateReader, group string) (Pointer, error) {
	ptr, err := ReadPointerRaw(ctx, r, group)
	if err != nil {
		return Pointer{}, err
	}
	if ptr.Removed {
		return Pointer{}, ErrNotStored
	}
	return ptr, nil
}

// ReadPointerForSource reads group's active stored pointer and verifies its
// Source matches want strictly (commit, reload, restore). A missing, removed,
// or mismatched-source pointer returns ErrNotStored.
func ReadPointerForSource(ctx context.Context, r StateReader, group string, want SourceIdentity) (Pointer, error) {
	return ReadPointerForSourceMode(ctx, r, group, want, MatchModeStrict)
}

// ReadPointerForSourceMode reads group's active stored pointer and verifies
// it against want using PointerMatchesSource under mode. A missing, removed,
// or non-matching pointer returns ErrNotStored.
func ReadPointerForSourceMode(ctx context.Context, r StateReader, group string, want SourceIdentity, mode SourceMatchMode) (Pointer, error) {
	ptr, err := ReadPointer(ctx, r, group)
	if err != nil {
		return Pointer{}, err
	}
	if !PointerMatchesSource(group, &ptr, want, mode) {
		return Pointer{}, ErrNotStored
	}
	return ptr, nil
}

// ReadDataset reads the dataset named by ptr for group. Because the owner
// deletes a replaced dataset after flipping the pointer, a missing dataset
// triggers one pointer re-read: if the pointer was removed, ReadDataset returns
// ErrNotStored; if unchanged, ErrDatasetNotPointed; if moved, it reads and
// returns the new dataset with the moved pointer (or ErrDatasetNotPointed if
// still missing).
func ReadDataset(ctx context.Context, r StateReader, group string, ptr *Pointer) (StoredDataset, error) {
	if ptr == nil {
		return StoredDataset{}, fmt.Errorf("%w: nil pointer", ErrDatasetNotPointed)
	}
	if !ValidName(group) {
		return StoredDataset{}, fmt.Errorf("%w: invalid group name %q", ErrDatasetNotPointed, group)
	}
	if ptr.Removed {
		return StoredDataset{}, ErrNotStored
	}
	if ptr.Group != group {
		return StoredDataset{}, fmt.Errorf("%w: pointer names %q, want %q", ErrDatasetNotPointed, ptr.Group, group)
	}
	if !isHexDigest(ptr.Digest) {
		return StoredDataset{}, fmt.Errorf("%w: pointer for %s has invalid digest %q", ErrDatasetNotPointed, group, ptr.Digest)
	}
	stored, found, err := readPointedDataset(ctx, r, ptr)
	if err != nil {
		return StoredDataset{}, err
	}
	if found {
		return stored, nil
	}
	moved, err := ReadPointer(ctx, r, group)
	if err != nil {
		return StoredDataset{}, err
	}
	if samePointerVersion(&moved, ptr) {
		return StoredDataset{}, missingDatasetError(ptr)
	}
	stored, found, err = readPointedDataset(ctx, r, &moved)
	if err != nil {
		return StoredDataset{}, err
	}
	if !found {
		return StoredDataset{}, missingDatasetError(&moved)
	}
	return stored, nil
}

// ReadGroup reads group's active pointer for want strictly and then the
// verified dataset it names. If ReadDataset follows a moved pointer that no
// longer matches want, ReadGroup returns ErrNotStored.
func ReadGroup(ctx context.Context, r StateReader, group string, want SourceIdentity) (StoredDataset, error) {
	return ReadGroupMode(ctx, r, group, want, MatchModeStrict)
}

// ReadGroupMode reads group's active pointer for want under mode and then the
// verified dataset it names. If ReadDataset follows a moved pointer that no
// longer matches want under mode, ReadGroupMode returns ErrNotStored.
func ReadGroupMode(ctx context.Context, r StateReader, group string, want SourceIdentity, mode SourceMatchMode) (StoredDataset, error) {
	ptr, err := ReadPointerForSourceMode(ctx, r, group, want, mode)
	if err != nil {
		return StoredDataset{}, err
	}
	stored, err := ReadDataset(ctx, r, group, &ptr)
	if err != nil {
		return StoredDataset{}, err
	}
	if !PointerMatchesSource(group, &stored.Pointer, want, mode) {
		return StoredDataset{}, ErrNotStored
	}
	return stored, nil
}

func samePointerVersion(a, b *Pointer) bool {
	if a.Generation != b.Generation {
		return false
	}
	if a.Digest != b.Digest {
		return false
	}
	if a.Group != b.Group {
		return false
	}
	return a.Source.Equal(b.Source)
}

func missingDatasetError(ptr *Pointer) error {
	return fmt.Errorf("%w: %s is named by its pointer and not stored", ErrDatasetNotPointed, ptr.DatasetKey())
}

func readPointedDataset(ctx context.Context, r StateReader, ptr *Pointer) (stored StoredDataset, found bool, err error) {
	key := ptr.DatasetKey()
	value, found, err := r.StateGet(ctx, key)
	if err != nil {
		return StoredDataset{}, false, err
	}
	if !found {
		return StoredDataset{}, false, nil
	}
	dataset, err := DecodeDataset(key, value)
	if errors.Is(err, ErrDatasetIdentity) {
		return StoredDataset{}, false, fmt.Errorf("%w: %w", ErrDatasetNotPointed, err)
	}
	if err != nil {
		return StoredDataset{}, false, err
	}
	return StoredDataset{Pointer: *ptr, Dataset: dataset}, true, nil
}
