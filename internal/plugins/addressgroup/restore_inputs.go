// Design: docs/architecture/address-group-owner.md -- destination generation rebasing for live restore
// Related: live_restore.go -- fences worker and adopts rebased pointers and DNS answers
// Related: datasets.go -- native dataset, generation, and pointer write order

package addressgroup

import (
	"context"
	"encoding/binary"
	"errors"
	"io/fs"
	"math"
	"strings"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

// selectAddressGroupRestoreInputs captures DNS answers for the groups a
// consumer selects and the shared RIR inputs for configured country groups.
func selectAddressGroupRestoreInputs(ctx context.Context, sections []rpc.ConfigSection, capture *storage.RestoreInputCapture) error {
	cfg, err := parseOwnerConfig(sections)
	if err != nil {
		return err
	}
	for i := range cfg.groups {
		group := &cfg.groups[i]
		if group.Source.Kind != sourceKindDNS {
			continue
		}
		if err := capture.WhenSelected(policygroup.PointerKey(group.Name), func() error {
			return captureDNSAnswers(ctx, capture, group)
		}); err != nil {
			return err
		}
	}
	if !cfg.hasCountryGroups() {
		return nil
	}
	if !cfg.allRIRSourcesUsable() {
		return missingRegistriesError(cfg.firstCountryGroupName(), cfg.rirSources)
	}

	for _, reg := range irr.RegistryTokens() {
		if err := ctx.Err(); err != nil {
			return err
		}
		manifestKey := zefs.KeyAddressGroupRIRManifest.Key(reg)
		manifestRaw, err := capture.ReadKey(manifestKey)
		if err != nil {
			var tb textbuf.Buffer
			return errors.New(tb.Str("address-group: saved RIR manifest for ").Str(reg).Str(" is unavailable: ").Err(err).String())
		}
		manifest, err := decodeRIRManifest(reg, manifestRaw)
		if err != nil {
			return err
		}
		expectedSource := cfg.rirSources[reg].sourceDigest()
		if manifest.Source != expectedSource {
			var tb textbuf.Buffer
			return errors.New(tb.Str("address-group: saved RIR manifest for ").Str(reg).Str(" does not match configured delegation source").String())
		}
		chunks := make([][]byte, manifest.ChunkCount)
		chunkKeys := make([]string, manifest.ChunkCount)
		rawFile, err := reassembleRIRChunks(manifest, func(key string) ([]byte, bool, error) {
			data, readErr := capture.ReadKey(key)
			if errors.Is(readErr, fs.ErrNotExist) {
				return nil, false, nil
			}
			if readErr != nil {
				return nil, false, readErr
			}
			_, idx, ok := parseRIRChunkKey(reg, key)
			if ok && idx < len(chunks) {
				chunks[idx] = data
				chunkKeys[idx] = key
			}
			return data, true, nil
		})
		if err != nil {
			return err
		}
		if _, err := parseRIRDelegatedFile(reg, rawFile); err != nil {
			return err
		}
		for i := range chunks {
			if err := capture.Keep(chunkKeys[i], chunks[i]); err != nil {
				return err
			}
		}
		if err := capture.Keep(manifestKey, manifestRaw); err != nil {
			return err
		}
	}

	cgroups := cfg.countryGroups()
	for i := range cgroups {
		g := &cgroups[i]
		if err := ctx.Err(); err != nil {
			return err
		}
		ptrKey := policygroup.PointerKey(g.Name)
		ptrRaw, err := capture.ReadKey(ptrKey)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		ptr, err := policygroup.DecodePointer(ptrRaw)
		if err != nil {
			return err
		}
		if ptr.Removed {
			continue
		}
		if ptr.Group != g.Name {
			continue
		}
		if !policygroup.PointerMatchesSource(g.Name, &ptr, g.Source, policygroup.MatchModeStrict) {
			continue
		}
		dsKey := ptr.DatasetKey()
		if dsKey == "" {
			continue
		}
		dsRaw, err := capture.ReadKey(dsKey)
		if err != nil {
			return err
		}
		if _, err := policygroup.DecodeDataset(dsKey, dsRaw); err != nil {
			return err
		}
		if err := capture.Keep(ptrKey, ptrRaw); err != nil {
			return err
		}
		if err := capture.Keep(dsKey, dsRaw); err != nil {
			return err
		}
	}
	return nil
}

// The aggregate dataset cannot tell a recorded empty answer from a missing
// record, or recover each name's expiry and outage times.
func captureDNSAnswers(ctx context.Context, capture *storage.RestoreInputCapture, group *groupConfig) error {
	for _, name := range group.DNSNames {
		for _, family := range dnsFamilies {
			if err := ctx.Err(); err != nil {
				return err
			}
			key := dnsUnitKey(dnsNameKey{group: group.Name, name: name, family: family})
			raw, err := capture.ReadKey(key)
			if err == nil {
				_, err = decodeSavedAnswer(raw, family)
			}
			if err != nil {
				var tb textbuf.Buffer
				return errors.New(tb.Str("cannot restore the ").Str(family.label).Str(" DNS answer for ").
					Str(name).Str(" in address group ").Str(group.Name).Str(": ").Err(err).String())
			}
			if err := capture.Keep(key, raw); err != nil {
				return err
			}
		}
	}
	return nil
}

// prepareRestoreAddressGroupInputs rebases captured address-group pointers onto
// the destination host's monotonic generation counter and validates all
// captured RIR chunks/manifests, datasets, DNS answers, and change-log records
// before atomic restore publication, keeping RIR chunks ahead of manifests.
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

	var rirChunks, rirManifests, datasets, pointers, dnsAnswers, histories []storage.RestoreNativeValue
	chunkByKey := make(map[string][]byte)
	var decodedManifests []rirManifest

	for _, value := range values {
		switch {
		case zefs.KeyAddressGroupRIRChunk.Matches(value.Key):
			if len(value.Data) > zefs.AddressGroupRIRChunkValueMax {
				return nil, errRIRTooLarge
			}
			rest, found := strings.CutPrefix(value.Key, zefs.AddressGroupRIRChunkPrefix)
			if !found {
				var tb textbuf.Buffer
				return nil, errors.New(tb.Str("unexpected address-group RIR chunk key ").Quoted(value.Key).String())
			}
			reg, _, hasSlash := strings.Cut(rest, "/")
			if !hasSlash {
				var tb textbuf.Buffer
				return nil, errors.New(tb.Str("malformed address-group RIR chunk key ").Quoted(value.Key).String())
			}
			if _, _, ok := parseRIRChunkKey(reg, value.Key); !ok {
				var tb textbuf.Buffer
				return nil, errors.New(tb.Str("malformed address-group RIR chunk key ").Quoted(value.Key).String())
			}
			chunkByKey[value.Key] = value.Data
			rirChunks = append(rirChunks, value)
		case zefs.KeyAddressGroupRIRManifest.Matches(value.Key):
			reg, found := strings.CutPrefix(value.Key, zefs.AddressGroupRIRManifestPrefix)
			if !found {
				var tb textbuf.Buffer
				return nil, errors.New(tb.Str("unexpected address-group RIR manifest key ").Quoted(value.Key).String())
			}
			manifest, decErr := decodeRIRManifest(reg, value.Data)
			if decErr != nil {
				return nil, decErr
			}
			decodedManifests = append(decodedManifests, manifest)
			rirManifests = append(rirManifests, value)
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
			encoded, encErr := policygroup.EncodePointer(&pointer)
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

	for _, manifest := range decodedManifests {
		rawFile, err := reassembleRIRChunks(manifest, func(key string) ([]byte, bool, error) {
			data, ok := chunkByKey[key]
			return data, ok, nil
		})
		if err != nil {
			return nil, err
		}
		if _, err := parseRIRDelegatedFile(manifest.Registry, rawFile); err != nil {
			return nil, err
		}
	}

	if len(pointers) == 0 {
		if len(dnsAnswers) == 0 {
			if len(rirManifests) == 0 {
				return nil, errors.New("restored address-group inputs have no pointer, DNS answer, or RIR manifest")
			}
		}
	}

	result := make([]storage.RestoreNativeValue, 0, len(rirChunks)+len(rirManifests)+len(datasets)+1+len(pointers)+len(dnsAnswers)+len(histories))
	result = append(result, rirChunks...)
	result = append(result, rirManifests...)
	result = append(result, datasets...)
	if len(pointers) > 0 || len(dnsAnswers) > 0 {
		result = append(result, storage.RestoreNativeValue{
			Key:  genKey,
			Data: binary.BigEndian.AppendUint32(nil, generation),
		})
	}
	result = append(result, pointers...)
	result = append(result, dnsAnswers...)
	result = append(result, histories...)
	return result, nil
}
