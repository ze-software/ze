// Design: docs/architecture/irr-owner.md -- the destination assigns restored generations.
// Related: datasets.go -- the native dataset, generation, pointer and binding write order.

package irr

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"slices"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/pkg/zefs"
)

func prepareRestoreIRRInputs(read func(string) ([]byte, error), values []storage.RestoreNativeValue) ([]storage.RestoreNativeValue, error) {
	key := store.GenerationKey()
	current, err := read(key)
	var generation uint32
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	case len(current) != 4:
		return nil, store.ErrGenerationMalformed
	default:
		generation = binary.BigEndian.Uint32(current)
	}

	var datasets, pointers, bindings []storage.RestoreNativeValue
	for _, value := range values {
		switch {
		case zefs.KeyIRRDataset.Matches(value.Key):
			datasets = append(datasets, value)
		case zefs.KeyIRRSet.Matches(value.Key):
			if generation == math.MaxUint32 {
				return nil, errors.New("destination IRR generation counter is exhausted")
			}
			generation++
			pointer, err := store.DecodePointer(value.Data)
			if err != nil {
				return nil, err
			}
			pointer.Generation = generation
			data, err := store.EncodePointer(pointer)
			if err != nil {
				return nil, err
			}
			pointers = append(pointers, storage.RestoreNativeValue{Key: value.Key, Data: data})
		case zefs.KeyIRRASN.Matches(value.Key):
			bindings = append(bindings, value)
		default:
			return nil, fmt.Errorf("unexpected captured IRR record %q", value.Key)
		}
	}
	if len(pointers) == 0 {
		return nil, errors.New("restored IRR inputs have no active pointer")
	}
	counter := storage.RestoreNativeValue{Key: key, Data: binary.BigEndian.AppendUint32(nil, generation)}
	return slices.Concat(datasets, []storage.RestoreNativeValue{counter}, pointers, bindings), nil
}
