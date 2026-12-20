// Design: docs/architecture/container/image-store.md -- the configured instances and volumes snapshot
// Related: register.go -- registers parseConfigSnapshotSections and appliedConfig.apply as a config sibling
// Related: registry_list.go -- the registry list config sibling, kept separate so an instance-only config stays the zero registry list

package imagestore

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/internal/plugins/container/registry"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// configSnapshotSiblingName names the instance/volume snapshot sibling in the
// container plugin's config transaction. It is registered separately from
// registrySiblingName so registryList remains the zero value for configs that
// hold instances without any registry entry.
const configSnapshotSiblingName = "image-store-config"

// Config words and YANG defaults for the instance snapshot (../yang/ze-container-conf.yang).
const (
	listInstance                 = "instance"
	leafImage                    = "image"
	leafStorage                  = "storage"
	listVolume                   = "volume"
	leafDestination              = "destination"
	leafSize                     = "size"
	nodeStore                    = "store"
	leafLargestImage             = "largest-image"
	largestImageMiBMin           = 1
	largestImageMiBMax           = 65536
	storageSizeMiBDefault uint32 = 256
	volumeSizeMiBDefault  uint32 = 64
)

// configuredVolume is one volume declared in the running container config.
type configuredVolume struct {
	name          string
	destination   string
	sizeMebibytes uint32
}

// configuredInstance is one instance declared in the running container config.
type configuredInstance struct {
	name             string
	reference        string
	storageMebibytes uint32
	volumes          map[string]configuredVolume
}

// configSnapshot holds the configured instances and their declared volumes.
// Its zero value holds no instance, and it contains no func or channel so the
// config transaction compares snapshots with reflect.DeepEqual.
type configSnapshot struct {
	// instances are sorted by name and nil when empty so an empty config
	// equals the zero value.
	instances []configuredInstance
	// largestImageMiB holds the configured store largest-image limit in MiB.
	// Zero means the default (1024 MiB) so an empty config equals the zero
	// value.
	largestImageMiB uint32
}

// appliedConfigSnapshot stores the latest applied configSnapshot for concurrent
// reads by update, rollback, delete, clear, volume listing and store totals.
// Safe for concurrent use.
type appliedConfigSnapshot struct {
	mu       sync.RWMutex
	snapshot configSnapshot
}

// appliedConfig is the process snapshot written through the config sibling
// register.go installs.
var appliedConfig appliedConfigSnapshot

// apply makes snapshot the running config snapshot. It is idempotent and
// cannot fail.
func (a *appliedConfigSnapshot) apply(_ context.Context, snapshot configSnapshot) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.snapshot = snapshot
	return nil
}

// configuredInstances returns a cloned slice of configured instances, sorted
// by name.
func (a *appliedConfigSnapshot) configuredInstances() []configuredInstance {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if len(a.snapshot.instances) == 0 {
		return nil
	}
	out := make([]configuredInstance, len(a.snapshot.instances))
	for i, inst := range a.snapshot.instances {
		inst.volumes = maps.Clone(inst.volumes)
		out[i] = inst
	}
	return out
}

// configuredInstanceByName answers the configured instance named name and true
// when present.
func (a *appliedConfigSnapshot) configuredInstanceByName(name string) (configuredInstance, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, inst := range a.snapshot.instances {
		if inst.name == name {
			inst.volumes = maps.Clone(inst.volumes)
			return inst, true
		}
	}
	return configuredInstance{}, false
}

// largestImageBytes answers the configured expanded-bytes limit per image,
// or largestImageDefault (1024 MiB) when unset.
func (a *appliedConfigSnapshot) largestImageBytes() uint64 {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.snapshot.largestImageMiB == 0 {
		return largestImageDefault
	}
	return uint64(a.snapshot.largestImageMiB) << 20
}

// isVolumeDeclared reports whether instance declares volume in the running
// config snapshot.
func (a *appliedConfigSnapshot) isVolumeDeclared(instance, volume string) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, inst := range a.snapshot.instances {
		if inst.name != instance {
			continue
		}
		_, ok := inst.volumes[volume]
		return ok
	}
	return false
}

// parseConfigSnapshotSections extracts the configured instances and declared
// volumes from the delivered container section. The runtime's own parser runs
// first and validates every instance and volume leaf, so this sibling records
// a normalized snapshot without rejecting synthetic test image references.
func parseConfigSnapshotSections(sections []sdk.ConfigSection) (configSnapshot, error) {
	for _, section := range sections {
		if section.Root != containerRoot {
			continue
		}
		var delivered map[string]any
		if err := json.Unmarshal([]byte(section.Data), &delivered); err != nil {
			return configSnapshot{}, err
		}
		return parseConfigSnapshot(configvalue.Section(containerRoot, delivered))
	}
	return configSnapshot{}, nil
}

// parseConfigSnapshot builds a sorted configSnapshot from the container root body.
func parseConfigSnapshot(body map[string]any) (configSnapshot, error) {
	parsedLimit, set, err := parseLargestImageMiB(body)
	if err != nil {
		return configSnapshot{}, err
	}
	var largestImageMiB uint32
	if set {
		largestImageMiB = parsedLimit
	}
	entries := configvalue.ListEntries(body[listInstance])
	if len(entries) == 0 && !set {
		return configSnapshot{}, nil
	}
	var instances []configuredInstance
	if len(entries) > 0 {
		instances = make([]configuredInstance, 0, len(entries))
		for _, entry := range entries {
			instances = append(instances, parseConfiguredInstance(entry))
		}
		slices.SortFunc(instances, func(a, b configuredInstance) int {
			return strings.Compare(a.name, b.name)
		})
	}
	return configSnapshot{instances: instances, largestImageMiB: largestImageMiB}, nil
}

// parseLargestImageMiB reads store largest-image from body, returning
// (0, false, nil) when absent or refusing values outside 1..65536 MiB.
func parseLargestImageMiB(body map[string]any) (uint32, bool, error) {
	rawStore, present := body[nodeStore]
	if !present {
		return 0, false, nil
	}
	storeMap, isMap := rawStore.(map[string]any)
	if !isMap {
		return 0, false, opererr.New(
			"container store is not a group of statements",
			"the store container holds image-store settings such as largest-image",
			container.FixLargestImage,
		)
	}
	rawLimit, hasLimit := storeMap[leafLargestImage]
	if !hasLimit {
		return 0, false, nil
	}
	size, ok := configvalue.Int(rawLimit)
	if !ok {
		return 0, false, opererr.New(
			"container store largest-image is not a whole number",
			"largest-image caps the expanded bytes of one image in mebibytes (1 to 65536)",
			container.FixLargestImage,
		)
	}
	if size < largestImageMiBMin {
		return 0, false, opererr.New(
			"container store largest-image is below 1 mebibyte",
			"largest-image caps the expanded bytes of one image in mebibytes (1 to 65536)",
			container.FixLargestImage,
		)
	}
	if size > largestImageMiBMax {
		return 0, false, opererr.New(
			"container store largest-image is above 65536 mebibytes",
			"largest-image caps the expanded bytes of one image in mebibytes (1 to 65536)",
			container.FixLargestImage,
		)
	}
	return uint32(size), true, nil
}

// parseConfiguredInstance reads one instance entry into a configuredInstance.
func parseConfiguredInstance(entry configvalue.ListEntry) configuredInstance {
	inst := configuredInstance{
		name:             entry.Key,
		storageMebibytes: storageSizeMiBDefault,
	}
	if raw, present := entry.Fields[leafImage]; present {
		if text, ok := raw.(string); ok {
			if ref, err := registry.ParseReference(text); err == nil {
				inst.reference = ref.String()
			} else {
				inst.reference = text
			}
		}
	}
	if raw, present := entry.Fields[leafStorage]; present {
		if size, ok := parsePositiveMiB(raw); ok {
			inst.storageMebibytes = size
		}
	}
	volEntries := configvalue.ListEntries(entry.Fields[listVolume])
	if len(volEntries) > 0 {
		inst.volumes = make(map[string]configuredVolume, len(volEntries))
		for _, ve := range volEntries {
			vol := configuredVolume{
				name:          ve.Key,
				sizeMebibytes: volumeSizeMiBDefault,
			}
			if rawDest, hasDest := ve.Fields[leafDestination]; hasDest {
				if dest, ok := rawDest.(string); ok {
					vol.destination = dest
				}
			}
			if rawSize, hasSize := ve.Fields[leafSize]; hasSize {
				if size, ok := parsePositiveMiB(rawSize); ok {
					vol.sizeMebibytes = size
				}
			}
			inst.volumes[ve.Key] = vol
		}
	}
	return inst
}

// parsePositiveMiB converts a raw config value into a positive uint32 size in
// mebibytes.
func parsePositiveMiB(raw any) (uint32, bool) {
	size, ok := configvalue.Int(raw)
	if !ok {
		return 0, false
	}
	if size <= 0 {
		return 0, false
	}
	if size > math.MaxUint32 {
		return 0, false
	}
	return uint32(size), true
}
