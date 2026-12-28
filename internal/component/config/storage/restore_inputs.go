// Design: docs/architecture/storage-backends.md -- selecting the saved inputs of a restored configuration.
// Related: restore.go -- selection occurs while the verified archive is open.

package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// RestoreSectionParser lowers the available schema without querying programs
// named by the archive. It MUST return the same active sections owners see
// at configure time, or refuse when the schema cannot read the config.
type RestoreSectionParser func(config []byte, roots []string) ([]rpc.ConfigSection, error)

// RestoreNativeValue carries raw bytes between selection and an owner's
// publication planner. The returned records are checked against state grants.
// A planner MUST NOT mutate its borrowed input bytes.
type RestoreNativeValue struct {
	Key  string
	Data []byte
}

// RestoreInputPublisher MUST use read for destination state, perform no
// writes or RPCs, and return native writes in their publication order.
type RestoreInputPublisher func(read func(string) ([]byte, error), values []RestoreNativeValue) ([]RestoreNativeValue, error)

var restorePublishers struct {
	sync.RWMutex
	byOwner map[string]RestoreInputPublisher
}

// RegisterRestoreInputPublisher declares an owner's destination-specific
// record transformation or write order. Other owners use their saved bytes.
func RegisterRestoreInputPublisher(owner string, prepare RestoreInputPublisher) error {
	if owner == "" {
		return errors.New("restore input publisher needs an owner")
	}
	if prepare == nil {
		return errors.New("restore input publisher needs a planner")
	}
	restorePublishers.Lock()
	defer restorePublishers.Unlock()
	if restorePublishers.byOwner == nil {
		restorePublishers.byOwner = make(map[string]RestoreInputPublisher)
	}
	if _, exists := restorePublishers.byOwner[owner]; exists {
		return fmt.Errorf("restore input publisher %s is already registered", owner)
	}
	restorePublishers.byOwner[owner] = prepare
	return nil
}

// RestoreInputSelector identifies and validates the references one plugin
// enforces. The selector and its WhenSelected callbacks MUST finish capture
// under the source lock. They MUST perform no destination write or query.
type RestoreInputSelector func(context.Context, []rpc.ConfigSection, *RestoreInputCapture) error

type restoreSelector struct {
	owner string
	roots []string
	read  RestoreInputSelector
}

var restoreSelectors struct {
	sync.RWMutex
	byOwner map[string]restoreSelector
}

// RegisterRestoreInputSelector is called once from a filter owner's
// registration. The roots MUST match the configuration the selector reads.
func RegisterRestoreInputSelector(owner string, roots []string, read RestoreInputSelector) error {
	if owner == "" {
		return errors.New("restore input selector needs an owner")
	}
	if len(roots) == 0 {
		return errors.New("restore input selector needs config roots")
	}
	if read == nil {
		return errors.New("restore input selector needs a reader")
	}
	restoreSelectors.Lock()
	defer restoreSelectors.Unlock()
	if restoreSelectors.byOwner == nil {
		restoreSelectors.byOwner = make(map[string]restoreSelector)
	}
	if _, exists := restoreSelectors.byOwner[owner]; exists {
		return fmt.Errorf("restore input selector %s is already registered", owner)
	}
	restoreSelectors.byOwner[owner] = restoreSelector{owner: owner, roots: slices.Clone(roots), read: read}
	return nil
}

// AddRestoreInputSelectorRoot appends root to an already-registered restore
// input selector for owner, ignoring duplicates. It lets extra read-only config
// roots registered in any init() order reach the selector during restore.
func AddRestoreInputSelectorRoot(owner, root string) error {
	if owner == "" {
		return errors.New("restore input selector needs an owner")
	}
	if root == "" {
		return errors.New("restore input selector needs a config root")
	}
	restoreSelectors.Lock()
	defer restoreSelectors.Unlock()
	sel, exists := restoreSelectors.byOwner[owner]
	if !exists {
		return fmt.Errorf("restore input selector %s is not registered", owner)
	}
	if slices.Contains(sel.roots, root) {
		return nil
	}
	sel.roots = append(slices.Clone(sel.roots), root)
	restoreSelectors.byOwner[owner] = sel
	return nil
}

// restoreRecordsMax is the ZeFS decoded entry limit. A legacy source can
// produce more than one native record per entry; the resulting publication
// still has to fit the supported store census.
const restoreRecordsMax = 100_000

type restoreInputRecord struct {
	owner string
	key   string
	data  []byte
}

type restoreInputSet struct {
	byKey   map[string][]byte
	records []restoreInputRecord
	related map[string][]func() error
}

// RestoreInputCapture belongs to one compiled selector. Its source handle
// is valid only during that selector and its WhenSelected callbacks.
// It is not safe for concurrent use.
type RestoreInputCapture struct {
	source Storage
	inputs *restoreInputSet
	owner  string
	seen   map[string]struct{}
}

// WhenSelected lets an owner capture private inputs for a key selected by
// a consumer. A selector MUST register these callbacks during its first pass.
// They run once per registration, after all selectors and before source close.
func (c *RestoreInputCapture) WhenSelected(key string, read func() error) error {
	if !statestore.PluginKeyReadable(c.owner, key) {
		return fmt.Errorf("%s may not read filter input %q", c.owner, key)
	}
	c.inputs.related[key] = append(c.inputs.related[key], func() error {
		if err := read(); err != nil {
			return fmt.Errorf("%s: %w", c.owner, err)
		}
		return nil
	})
	return nil
}

// ReadKey reads owned bytes from the source while the archive is held. A
// selector MUST validate them through the owning codec before retaining them.
// It may read legacy keys, but Keep admits only native granted keys.
func (c *RestoreInputCapture) ReadKey(key string) ([]byte, error) {
	if err := validateRestoreRuntimeKey(key, nil); err != nil {
		return nil, err
	}
	value, err := c.source.ReadKey(key)
	if err != nil {
		return nil, err
	}
	if err := validateRestoreRuntimeKey(key, value); err != nil {
		return nil, err
	}
	return value, nil
}

// ListKeys lists a native or legacy key family while the source is held. The
// selector MUST read and validate only the entries its references require.
func (c *RestoreInputCapture) ListKeys(prefix string) ([]string, error) {
	if !RuntimeKey(prefix) {
		return nil, fmt.Errorf("filter input prefix %q is outside runtime state", prefix)
	}
	return c.source.ListKeys(prefix)
}

// Keep retains one validated native record required by this owner's config.
// The caller MUST relinquish the contents of value on success. Shared keys
// may be captured by multiple owners only when their values agree.
func (c *RestoreInputCapture) Keep(key string, value []byte) error {
	if err := validateRestoreRuntimeKey(key, value); err != nil {
		return err
	}
	if !statestore.PluginKeyReadable(c.owner, key) {
		return fmt.Errorf("%s may not read filter input %q", c.owner, key)
	}
	if previous, exists := c.inputs.byKey[key]; exists {
		if !bytes.Equal(previous, value) {
			return fmt.Errorf("saved filter input %q disagrees between references", key)
		}
		value = previous
	}
	if _, exists := c.seen[key]; exists {
		return nil
	}
	if len(c.inputs.records) == restoreRecordsMax {
		return fmt.Errorf("configuration references more than %d saved filter records", restoreRecordsMax)
	}
	c.seen[key] = struct{}{}
	c.inputs.byKey[key] = value
	c.inputs.records = append(c.inputs.records, restoreInputRecord{owner: c.owner, key: key, data: value})
	return nil
}

func validateRestoreRuntimeKey(key string, value []byte) error {
	if !RuntimeKey(key) {
		return fmt.Errorf("filter input %q is outside native runtime state", key)
	}
	if strings.HasSuffix(key, "/") {
		return fmt.Errorf("filter input %q refers to a directory", key)
	}
	return rpc.ValidateStateInput(rpc.StateInput{Key: key, Data: value})
}

func selectRestoreInputs(ctx context.Context, source Storage, config []byte, parse RestoreSectionParser) ([]restoreInputRecord, error) {
	restoreSelectors.RLock()
	selectors := make([]restoreSelector, 0, len(restoreSelectors.byOwner))
	for _, selector := range restoreSelectors.byOwner {
		selectors = append(selectors, selector)
	}
	restoreSelectors.RUnlock()
	slices.SortFunc(selectors, func(a, b restoreSelector) int { return strings.Compare(a.owner, b.owner) })

	var roots []string
	for _, selector := range selectors {
		roots = append(roots, selector.roots...)
	}
	slices.Sort(roots)
	sections, err := parse(config, slices.Compact(roots))
	if err != nil {
		return nil, err
	}

	inputs := restoreInputSet{
		byKey:   make(map[string][]byte),
		related: make(map[string][]func() error),
	}
	for _, selector := range selectors {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var published []rpc.ConfigSection
		for _, section := range sections {
			if slices.Contains(selector.roots, section.Root) {
				published = append(published, section)
			}
		}
		capture := &RestoreInputCapture{source: source, inputs: &inputs, owner: selector.owner, seen: make(map[string]struct{})}
		if err := selector.read(ctx, published, capture); err != nil {
			return nil, fmt.Errorf("%s: %w", selector.owner, err)
		}
	}
	// Range visits only the original selection. Shared keys trigger one
	// lookup even when several consumers retained the same record.
	for _, record := range inputs.records {
		reads := inputs.related[record.key]
		delete(inputs.related, record.key)
		for _, read := range reads {
			if err := read(); err != nil {
				return nil, err
			}
		}
	}
	slices.SortFunc(inputs.records, compareRestoreInputRecords)
	return inputs.records, nil
}

func compareRestoreInputRecords(a, b restoreInputRecord) int {
	if delta := strings.Compare(a.owner, b.owner); delta != 0 {
		return delta
	}
	return strings.Compare(a.key, b.key)
}

func prepareRestoreNativeInputs(guard WriteGuard, captured []restoreInputRecord) ([]restoreInputRecord, error) {
	seen := make(map[string]bool, len(captured))
	byOwner := make(map[string][]RestoreNativeValue)
	for _, record := range captured {
		if seen[record.key] {
			continue
		}
		seen[record.key] = true
		owners := statestore.PluginKeyOwners(record.key)
		if len(owners) != 1 {
			return nil, fmt.Errorf("filter record %q needs one state writer, found %v", record.key, owners)
		}
		owner := owners[0]
		byOwner[owner] = append(byOwner[owner], RestoreNativeValue{Key: record.key, Data: record.data})
	}

	owners := make([]string, 0, len(byOwner))
	for owner := range byOwner {
		owners = append(owners, owner)
	}
	slices.Sort(owners)
	var result []restoreInputRecord
	clear(seen)
	for _, owner := range owners {
		values := byOwner[owner]
		slices.SortFunc(values, func(a, b RestoreNativeValue) int { return strings.Compare(a.Key, b.Key) })
		restorePublishers.RLock()
		prepare := restorePublishers.byOwner[owner]
		restorePublishers.RUnlock()
		if prepare != nil {
			var err error
			values, err = prepare(guard.ReadKey, values)
			if err != nil {
				return nil, fmt.Errorf("prepare native filter inputs for %s: %w", owner, err)
			}
		}
		for _, value := range values {
			if err := validateRestoreRuntimeKey(value.Key, value.Data); err != nil {
				return nil, err
			}
			if !statestore.PluginKeyWritable(owner, value.Key) {
				return nil, fmt.Errorf("%s may not publish filter input %s", owner, value.Key)
			}
			if seen[value.Key] {
				return nil, fmt.Errorf("filter input %q has more than one native publication", value.Key)
			}
			if len(result) == restoreRecordsMax {
				return nil, fmt.Errorf("restore publication exceeds %d native filter records", restoreRecordsMax)
			}
			seen[value.Key] = true
			result = append(result, restoreInputRecord{owner: owner, key: value.Key, data: value.Data})
		}
	}
	return result, nil
}
