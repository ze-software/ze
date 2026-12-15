// Design: docs/architecture/address-group-owner.md -- destination generation rebasing for live restore
// Related: live_restore.go -- fences worker and adopts rebased pointers and DNS answers
// Related: datasets.go -- native dataset, generation, and pointer write order

package addressgroup

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"math"
	"strings"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

// prepareRestoreAddressGroupInputs rebases captured address-group pointers onto
// the destination host's monotonic generation counter and validates all
// captured datasets, DNS answers, and change-log records before atomic restore
// publication.
func prepareRestoreAddressGroupInputs(read func(string) ([]byte, error), values []storage.RestoreNativeValue) ([]storage.RestoreNativeValue, error) {
	genKey := policygroup.GenerationKey()
	current, err := read(genKey)
	var generation uint32
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	case len(current) != 4:
		return nil, policygroup.ErrGenerationMalformed
	default:
		generation = binary.BigEndian.Uint32(current)
	}

	var datasets, pointers, dnsAnswers, histories []storage.RestoreNativeValue
	for _, value := range values {
		switch {
		case zefs.KeyAddressGroupDataset.Matches(value.Key):
			datasets = append(datasets, value)
		case zefs.KeyAddressGroupSet.Matches(value.Key):
			if generation == math.MaxUint32 {
				return nil, errors.New("destination address-group generation counter is exhausted")
			}
			generation++
			pointer, decErr := policygroup.DecodePointer(value.Data)
			if decErr != nil {
				return nil, decErr
			}
			pointer.Generation = generation
			encoded, encErr := policygroup.EncodePointer(pointer)
			if encErr != nil {
				return nil, encErr
			}
			pointers = append(pointers, storage.RestoreNativeValue{Key: value.Key, Data: encoded})
		case zefs.KeyAddressGroupDNS.Matches(value.Key):
			rest, found := strings.CutPrefix(value.Key, policygroup.DNSAnswerPrefix)
			if !found {
				var tb textbuf.Buffer
				return nil, errors.New(tb.Str("unexpected address-group DNS key ").Quoted(value.Key).String())
			}
			unit, ok := parseDNSAnswerKeySuffix(rest)
			if !ok {
				var tb textbuf.Buffer
				return nil, errors.New(tb.Str("malformed address-group DNS key ").Quoted(value.Key).String())
			}
			if _, decErr := decodeSavedAnswer(value.Data, unit.family); decErr != nil {
				return nil, decErr
			}
			dnsAnswers = append(dnsAnswers, value)
		case zefs.KeyAddressGroupHistory.Matches(value.Key):
			histories = append(histories, value)
		default:
			var tb textbuf.Buffer
			return nil, errors.New(tb.Str("unexpected captured address-group record ").Quoted(value.Key).String())
		}
	}

	if len(pointers) == 0 {
		if len(dnsAnswers) == 0 {
			return nil, errors.New("restored address-group inputs have no pointer or DNS answer")
		}
	}

	result := make([]storage.RestoreNativeValue, 0, len(datasets)+1+len(pointers)+len(dnsAnswers)+len(histories))
	result = append(result, datasets...)
	result = append(result, storage.RestoreNativeValue{
		Key:  genKey,
		Data: binary.BigEndian.AppendUint32(nil, generation),
	})
	result = append(result, pointers...)
	result = append(result, dnsAnswers...)
	result = append(result, histories...)
	return result, nil
}
