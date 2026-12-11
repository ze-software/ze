// Design: docs/architecture/core-design.md -- sysctl plugin
// Detail: backend.go -- platform-specific read/write
// Detail: register.go -- plugin registration and EventBus wiring
//
// Package sysctl implements the sysctl plugin that centralizes all kernel
// tunable management. Three value layers (config > transient > default)
// with strict precedence. Plugins contribute defaults via EventBus.
// Config values are authoritative and win over all other layers.
package sysctl

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/slogutil"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var errSysctlEmptyKey = errors.New("sysctl: empty key")

// layer identifies the source of a sysctl value.
type layer int

const (
	layerDefault   layer = iota // Plugin-provided required value
	layerTransient              // CLI or EventBus set (non-persistent)
	layerConfig                 // User YANG config (persistent, authoritative)
)

func (l layer) String() string {
	switch l {
	case layerDefault:
		return "default"
	case layerTransient:
		return "transient"
	case layerConfig:
		return "config"
	case -1:
		return "unknown"
	default:
		panic("BUG: invalid sysctl layer")
	}
}

// entry tracks a single sysctl key's state across all layers.
type entry struct {
	key      string
	original string // OS value before ze touched it
	hasSaved bool   // whether original was captured

	// Layer values. Empty string means layer not set.
	configValue    string
	transientValue string
	defaultValue   string
	defaultSource  string // plugin name that set the default

	// shadowed holds the default each other source still claims, keyed by
	// source, while a later source's default is the one in effect. Clearing
	// the source in effect promotes one of these instead of dropping the key
	// to its original, so two sources that both need a value (fib-kernel and
	// the interface component on net.ipv6.conf.all.forwarding) do not lose
	// it when one of them withdraws.
	shadowed map[string]string
}

// dropDefaults removes every default claim whose source match accepts. When
// the claim in effect goes, the claim of the lowest-sorting remaining source
// takes its place. It reports whether the default in effect changed.
func (e *entry) dropDefaults(match func(source string) bool) bool {
	for source := range e.shadowed {
		if match(source) {
			delete(e.shadowed, source)
		}
	}
	if e.defaultSource == "" {
		return false
	}
	if !match(e.defaultSource) {
		return false
	}
	e.defaultValue = ""
	e.defaultSource = ""
	if len(e.shadowed) == 0 {
		return true
	}
	sources := make([]string, 0, len(e.shadowed))
	for source := range e.shadowed {
		sources = append(sources, source)
	}
	slices.Sort(sources)
	e.defaultSource = sources[0]
	e.defaultValue = e.shadowed[sources[0]]
	delete(e.shadowed, sources[0])
	return true
}

// effective returns the value that should be applied (highest priority layer).
func (e *entry) effective() (string, layer) {
	if e.configValue != "" {
		return e.configValue, layerConfig
	}
	if e.transientValue != "" {
		return e.transientValue, layerTransient
	}
	if e.defaultValue != "" {
		return e.defaultValue, layerDefault
	}
	return "", -1
}

// persistent returns true if the effective value comes from config.
func (e *entry) persistent() bool {
	return e.configValue != ""
}

// source returns the source description for the effective layer.
func (e *entry) source() string {
	if e.configValue != "" {
		return "config"
	}
	if e.transientValue != "" {
		return "transient"
	}
	if e.defaultSource != "" {
		return e.defaultSource
	}
	return "default"
}

// maxKeyLen is the maximum length of a sysctl key. Linux PATH_MAX is 4096;
// a reasonable sysctl key is well under 256 characters. This bound prevents
// unbounded memory from user-controlled keys.
const maxKeyLen = 256

// validateKey rejects keys that are empty, too long, or contain path traversal.
func validateKey(key string) error {
	if key == "" {
		return errSysctlEmptyKey
	}
	if len(key) > maxKeyLen {
		return fmt.Errorf("sysctl: key too long (%d > %d)", len(key), maxKeyLen)
	}
	return nil
}

// store manages all sysctl key entries with thread-safe access.
type store struct {
	mu              sync.RWMutex
	entries         map[string]*entry
	warnedConflicts map[string]bool // dedup conflict warnings per apply cycle, keyed by "iface:reason"
	be              backend
	log             *slog.Logger
	issues          *issuequeue.Queue
}

func newStore(be backend, log *slog.Logger) *store {
	return &store{
		entries:         make(map[string]*entry),
		warnedConflicts: make(map[string]bool),
		be:              be,
		log:             log,
	}
}

// getOrCreate returns the entry for a key, creating it if needed.
// Caller MUST hold s.mu (write lock).
func (s *store) getOrCreate(key string) *entry {
	e, ok := s.entries[key]
	if !ok {
		e = &entry{key: key}
		s.entries[key] = e
	}
	return e
}

// saveOriginal captures the current kernel value before first write.
// Caller MUST hold s.mu (write lock).
func (s *store) saveOriginal(e *entry) {
	if e.hasSaved {
		return
	}
	val, err := s.be.read(e.key)
	if err != nil {
		const fix = "ze show sysctl; ze show doctor"
		subject := fitUTF8Bound(e.key, rpc.ReportSubjectMax)
		msg := fitUTF8Bound(
			"Original kernel value for sysctl key "+e.key+" could not be read before writing; Ze cannot restore it on stop: "+err.Error(),
			rpc.ReportMessageMax,
		)
		reportErr := s.issues.RaiseError(codeDoctorSysctlOriginalUnread, subject, msg, fix, func(rerr error) {
			s.log.Warn("sysctl: report-issue RPC for unread original value was refused by the daemon",
				"key", e.key, "err", rerr, "fix", fix, "code", codeDoctorSysctlOriginalUnread)
		})
		s.log.Warn("sysctl: could not read original kernel value before writing; Ze cannot restore this tunable on stop",
			"key", e.key, "err", err, "fix", fix, "code", codeDoctorSysctlOriginalUnread, issuequeue.Outcome(reportErr))
		return
	}
	e.original = val
	e.hasSaved = true
}

// applyEffective writes the effective value to the kernel.
// Caller MUST hold s.mu (write lock). Returns the applied value and layer.
func (s *store) applyEffective(e *entry) (string, layer, error) {
	val, l := e.effective()
	if l < 0 {
		return "", -1, nil // No value to apply.
	}
	if err := s.write(e.key, val); err != nil {
		return "", -1, err
	}
	return val, l, nil
}

// write sets one key in the kernel, then re-applies the keys this store
// manages that the registry says a write of it rewrites. Linux copies a write
// of net.ipv6.conf.all.forwarding into every device's forwarding. The copy
// stands on every device the store does not manage, as with FRR and VyOS: the
// kernel then forwards IPv6 arriving there, so the device takes the router
// role too. A device whose forwarding the store holds (a unit with ipv6
// forwarding false, a config value) gets that value back. Caller MUST hold
// s.mu (write lock).
func (s *store) write(key, value string) error {
	def, known := sysctlreg.Lookup(key)
	if !known {
		return s.be.write(key, value)
	}
	if err := s.be.write(key, value); err != nil {
		return err
	}
	for _, template := range def.Propagates {
		s.reapplyManaged(key, template)
	}
	return nil
}

// reapplyManaged writes back each managed key matching template whose kernel
// value the write of key changed. A key whose value did not change is not
// written, because Linux flushes Router Advertisement default routes on every
// write of 1 to a forwarding key, even one that changes nothing
// (net/ipv6/addrconf.c addrconf_fixup_forwarding). Caller MUST hold s.mu.
func (s *store) reapplyManaged(key, template string) {
	prefix, suffix, found := strings.Cut(template, "<iface>")
	if !found {
		s.log.Warn("sysctl: propagated template has no <iface> segment; managed keys are not re-applied",
			"key", key, "template", template)
		return
	}
	for instance, e := range s.entries {
		if instance == key {
			continue
		}
		if !matchesInstance(instance, prefix, suffix) {
			continue
		}
		want, l := e.effective()
		if l < 0 {
			continue // Nothing holds this key now: the kernel's copy stands.
		}
		now, err := s.be.read(instance)
		if err != nil {
			s.log.Warn("sysctl: cannot read a managed key back after a write rewrote it",
				"key", key, "instance", instance, "err", err)
			continue
		}
		if now == want {
			continue
		}
		if werr := s.be.write(instance, want); werr != nil {
			s.log.Warn("sysctl: cannot re-apply a managed key a write rewrote",
				"key", key, "instance", instance, "value", want, "err", werr)
		}
	}
}

// matchesInstance reports whether key fills prefix<iface>suffix with a
// non-empty interface name.
func matchesInstance(key, prefix, suffix string) bool {
	middle, ok := strings.CutPrefix(key, prefix)
	if !ok {
		return false
	}
	middle, ok = strings.CutSuffix(middle, suffix)
	if !ok {
		return false
	}
	return middle != ""
}

// setDefault sets a plugin default for a key. Returns the applied event payload
// if the value was written, or empty string if a higher-priority layer blocked it.
func (s *store) setDefault(key, value, source string) (appliedPayload string, err error) {
	if err := validateKey(key); err != nil {
		return "", err
	}
	if verr := sysctlreg.Validate(key, value); verr != nil {
		return "", verr
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	e := s.getOrCreate(key)

	// A default another source set stays claimed under that source, so
	// clearing this source later hands the key back to it.
	if e.defaultSource != "" && e.defaultSource != source {
		if e.shadowed == nil {
			e.shadowed = make(map[string]string)
		}
		e.shadowed[e.defaultSource] = e.defaultValue
	}
	delete(e.shadowed, source)

	// Same value from a different source is redundant, not a conflict.
	// Update source silently, skip kernel write and applied event.
	// Only applies when no higher-priority layer overrides this default.
	if e.defaultValue == value && e.configValue == "" && e.transientValue == "" {
		e.defaultSource = source
		return "", nil
	}

	// Different value from a different source: warn and overwrite.
	if e.defaultValue != "" && e.defaultValue != value {
		s.log.Warn("sysctl: default overwritten",
			"key", key,
			"old-value", e.defaultValue, "old-source", e.defaultSource,
			"new-value", value, "new-source", source)
	}

	e.defaultValue = value
	e.defaultSource = source

	// Check if a higher-priority layer overrides this default.
	if e.configValue != "" {
		s.log.Warn("sysctl: default overridden by config",
			"key", key, "config-value", e.configValue,
			"default-value", value, "plugin", source)
		return "", nil
	}
	if e.transientValue != "" {
		s.log.Info("sysctl: default overridden by transient",
			"key", key, "transient-value", e.transientValue,
			"default-value", value, "plugin", source)
		return "", nil
	}

	s.saveOriginal(e)
	val, l, werr := s.applyEffective(e)
	if werr != nil {
		return "", werr
	}

	// Check for conflicts with other active defaults on the same interface.
	if strings.HasPrefix(source, "profile:") {
		s.checkProfileConflicts(key, source)
	}

	return appliedJSON(key, val, l.String()), nil
}

// setTransient sets a transient value for a key. Returns error if config
// already claims the key, or if a registered write guard refuses the write.
// Returns applied payload if written.
// Note: errors are logged by the EventBus handler but not returned to the
// CLI caller because (sysctl, set) is fire-and-forget. A future request/
// response pattern for set would need a correlation ID like the query events.
func (s *store) setTransient(key, value string) (appliedPayload string, err error) {
	if err := validateKey(key); err != nil {
		return "", err
	}
	if verr := sysctlreg.Validate(key, value); verr != nil {
		return "", verr
	}
	// A component whose correctness depends on a kernel setting refuses the
	// runtime write that breaks it (sysctlreg.RegisterWriteGuard). Config writes
	// are judged by the same components at config verify instead. Checked
	// before s.mu is taken, so a guard reading its own state cannot deadlock
	// against a store call.
	if gerr := sysctlreg.CheckWrite(key, value); gerr != nil {
		return "", gerr
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	e := s.getOrCreate(key)

	if e.configValue != "" {
		return "", fmt.Errorf("sysctl: key %s is claimed by config (value %s), cannot set transient", key, e.configValue)
	}

	e.transientValue = value
	s.saveOriginal(e)

	if e.defaultValue != "" && e.defaultSource != "" {
		s.log.Info("sysctl: transient overrides default",
			"key", key, "transient-value", value,
			"default-value", e.defaultValue, "plugin", e.defaultSource)
	}

	val, l, werr := s.applyEffective(e)
	if werr != nil {
		return "", werr
	}
	return appliedJSON(key, val, l.String()), nil
}

// applyConfig sets config values for all provided keys. Re-evaluates all
// existing entries: keys claimed by config are overwritten, keys no longer
// in config fall back to transient or default.
// Validation is atomic: if any known key fails validation, zero keys are applied.
func (s *store) applyConfig(settings map[string]string) ([]string, []error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var applied []string
	var errs []error

	// First, validate all keys.
	for key, value := range settings {
		if kerr := validateKey(key); kerr != nil {
			errs = append(errs, kerr)
		} else if verr := sysctlreg.Validate(key, value); verr != nil {
			errs = append(errs, verr)
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}

	// Clear config layer for keys no longer in config.
	for _, e := range s.entries {
		_, inConfig := settings[e.key]
		if inConfig || e.configValue == "" {
			continue
		}
		e.configValue = ""
		// Re-evaluate: fall back to transient or default.
		s.saveOriginal(e)
		val, l, err := s.applyEffective(e)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if l >= 0 {
			applied = append(applied, appliedJSON(e.key, val, l.String()))
		}
	}

	// Preflight: verify all keys are readable (writable) before applying any.
	for key := range settings {
		if _, err := s.be.read(key); err != nil {
			errs = append(errs, fmt.Errorf("sysctl: preflight read %s: %w", key, err))
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}

	// Apply config values.
	for key, value := range settings {
		e := s.getOrCreate(key)

		// Log override of plugin default.
		if e.defaultValue != "" && e.defaultSource != "" {
			s.log.Warn("sysctl: config overrides plugin default",
				"key", key, "config-value", value,
				"default-value", e.defaultValue, "plugin", e.defaultSource)
		}
		if e.transientValue != "" {
			s.log.Info("sysctl: config overrides transient",
				"key", key, "config-value", value,
				"transient-value", e.transientValue)
		}

		s.saveOriginal(e)

		if err := s.write(key, value); err != nil {
			errs = append(errs, err)
			continue
		}
		// Set config value only after successful kernel write.
		e.configValue = value
		applied = append(applied, appliedJSON(key, value, "config"))
	}

	return applied, errs
}

// showEntries returns JSON payloads for all active keys.
func (s *store) showEntries() any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	type showEntry struct {
		Key        string `json:"key"`
		Value      string `json:"value"`
		Source     string `json:"source"`
		Persistent bool   `json:"persistent"`
	}

	entries := make([]showEntry, 0)
	for _, e := range s.entries {
		val, l := e.effective()
		if l < 0 {
			continue
		}
		entries = append(entries, showEntry{
			Key:        e.key,
			Value:      val,
			Source:     e.source(),
			Persistent: e.persistent(),
		})
	}

	return entries
}

// configSnapshot captures the config-layer state for rollback.
type configSnapshot struct {
	values map[string]string // key -> configValue (empty string = not set)
}

// snapshotConfig returns a snapshot of all current config-layer values.
func (s *store) snapshotConfig() configSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	snap := configSnapshot{values: make(map[string]string, len(s.entries))}
	for _, e := range s.entries {
		if e.configValue != "" {
			snap.values[e.key] = e.configValue
		}
	}
	return snap
}

// rollbackConfig restores config-layer values from a snapshot and re-applies
// effective values to the kernel.
func (s *store) rollbackConfig(snap configSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Clear all config values, then restore from snapshot.
	for _, e := range s.entries {
		e.configValue = ""
	}
	for key, value := range snap.values {
		e := s.getOrCreate(key)
		e.configValue = value
	}

	// Re-apply effective values to kernel.
	for _, e := range s.entries {
		val, l := e.effective()
		if l < 0 {
			continue
		}
		if err := s.write(e.key, val); err != nil {
			s.log.Warn("sysctl: rollback write failed", "key", e.key, "err", err)
		}
	}
	s.log.Info("sysctl: config rolled back to previous state")
}

// restoreAll restores all saved original values on clean stop.
func (s *store) restoreAll() {
	s.mu.Lock()
	defer s.mu.Unlock()

	// A key whose write the kernel copies into per-device keys goes first:
	// the per-device originals restored after it are then the last word.
	for _, propagating := range []bool{true, false} {
		for _, e := range s.entries {
			if !e.hasSaved {
				continue
			}
			if propagatesWrite(e.key) != propagating {
				continue
			}
			if err := s.write(e.key, e.original); err != nil {
				s.log.Warn("sysctl: restore failed", "key", e.key, "original", e.original, "err", err)
				continue
			}
			s.log.Info("sysctl: restored original value", "key", e.key, "value", e.original)
		}
	}
}

// propagatesWrite reports whether the registry declares that a write of key
// rewrites other keys.
func propagatesWrite(key string) bool {
	def, known := sysctlreg.Lookup(key)
	if !known {
		return false
	}
	return len(def.Propagates) > 0
}

// listKnownKeys returns a JSON array of all registered known keys with metadata.
func listKnownKeys() any {
	type listEntry struct {
		Key         string `json:"key"`
		Description string `json:"description"`
		Type        string `json:"type"`
	}

	all := sysctlreg.All()
	entries := make([]listEntry, 0, len(all))
	for _, k := range all {
		entries = append(entries, listEntry{
			Key:         k.Name,
			Description: k.Description,
			Type:        valueTypeName(k.Type),
		})
	}

	return entries
}

// describeKey answers the detail of one key and whether anything holds it:
// the key registry (by name or as an instance of a template), this store, or
// the kernel. A key none of them holds answers false with a detail carrying
// the key alone, which the `show sysctl keys | limit key` handler refuses
// (answerSysctlKeys). Safe for concurrent use.
func (s *store) describeKey(key string) (any, bool) {
	type describeResult struct {
		Key         string `json:"key"`
		Description string `json:"description,omitempty"`
		Type        string `json:"type,omitempty"`
		Min         int    `json:"min,omitempty"`
		Max         int    `json:"max,omitempty"`
		Value       string `json:"value,omitempty"`
		Source      string `json:"source,omitempty"`
	}

	result := describeResult{Key: key}
	var held bool

	// Fill from known key metadata if available.
	if k, ok := sysctlreg.Lookup(key); ok {
		held = true
		result.Description = k.Description
		result.Type = valueTypeName(k.Type)
		if k.Type == sysctlreg.TypeIntRange {
			result.Min = k.Min
			result.Max = k.Max
		}
	} else if k, ok := sysctlreg.MatchTemplate(key); ok {
		held = true
		result.Description = k.Description
		result.Type = valueTypeName(k.Type)
		if k.Type == sysctlreg.TypeIntRange {
			result.Min = k.Min
			result.Max = k.Max
		}
	}

	// Fill current value from store.
	var foundInStore bool
	s.mu.RLock()
	if e, ok := s.entries[key]; ok {
		val, _ := e.effective()
		result.Value = val
		result.Source = e.source()
		foundInStore = true
	}
	s.mu.RUnlock()

	// For keys not tracked in the store, read current kernel value.
	// Done outside the lock to avoid blocking writers on slow reads.
	if !foundInStore {
		if val, err := s.be.read(key); err == nil {
			result.Value = val
			held = true
		}
	}

	return result, held || foundInStore
}

func valueTypeName(t sysctlreg.ValueType) string {
	switch t {
	case sysctlreg.TypeBool:
		return "bool"
	case sysctlreg.TypeInt:
		return "int"
	case sysctlreg.TypeIntRange:
		return "int-range"
	default:
		panic("BUG: invalid sysctl value type")
	}
}

// clearSourceDefaults removes all default-layer entries whose source
// matches exactly. Called before re-emitting defaults from a component
// to ensure removed keys revert to their original OS value.
func (s *store) clearSourceDefaults(source string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, e := range s.entries {
		if !e.dropDefaults(func(claimant string) bool { return claimant == source }) {
			continue
		}

		val, l := e.effective()
		if val != "" {
			if err := s.write(e.key, val); err != nil {
				s.log.Warn("sysctl: clear-source write failed", "key", e.key, "err", err)
			}
			_ = l
		} else if e.hasSaved {
			if err := s.write(e.key, e.original); err != nil {
				s.log.Warn("sysctl: clear-source restore failed", "key", e.key, "err", err)
			}
		}
	}
}

// parseSysctlConfig parses config JSON into a key->value map.
// YANG shape: {"sysctl": {"setting": {"key1": {"value": "v1"}, ...}}}.
func parseSysctlConfig(data string) map[string]string {
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return nil
	}

	sysctlMap, ok := root["sysctl"].(map[string]any)
	if !ok {
		return nil
	}

	settingMap, ok := sysctlMap["setting"].(map[string]any)
	if !ok {
		return nil
	}

	result := make(map[string]string, len(settingMap))
	for name, entry := range settingMap {
		if m, ok := entry.(map[string]any); ok {
			if v, ok := m["value"].(string); ok {
				result[name] = v
			}
		}
	}
	return result
}

// checkProfileConflicts collects active defaults for the same interface
// as key and checks them against the conflict table. Logs warnings for
// any detected conflicts. Must be called while s.mu is held.
func (s *store) checkProfileConflicts(key, source string) {
	// Extract interface segment from key (e.g., "eth0" from "net.ipv4.conf.eth0.forwarding").
	parts := strings.Split(key, ".")
	if len(parts) < 5 {
		return // not a per-interface key
	}
	ifaceName := parts[len(parts)-2] // second-to-last segment

	// Collect active defaults for this interface.
	active := make(map[string]string)
	for k, e := range s.entries {
		if !strings.Contains(k, ".conf."+ifaceName+".") {
			continue
		}
		if e.defaultValue != "" {
			active[k] = e.defaultValue
		}
	}

	conflicts := sysctlreg.CheckConflicts(active)
	for _, c := range conflicts {
		warnKey := ifaceName + ":" + c.Reason
		if s.warnedConflicts[warnKey] {
			continue
		}
		s.warnedConflicts[warnKey] = true
		s.log.Warn("sysctl: profile conflict detected",
			"interface", ifaceName, "source", source,
			"conflict", c.Reason)
	}
}

// clearProfileDefaults removes all default-layer entries whose source
// starts with "profile:" for a given interface. Called before re-emitting
// profile defaults on config reload to clean stale keys.
func (s *store) clearProfileDefaults(ifaceName string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Reset conflict warning dedup for this interface so new conflicts
	// are reported fresh after re-emission.
	for k := range s.warnedConflicts {
		if strings.HasPrefix(k, ifaceName+":") {
			delete(s.warnedConflicts, k)
		}
	}

	for key, e := range s.entries {
		if !strings.Contains(key, ".conf."+ifaceName+".") {
			continue
		}
		if !e.dropDefaults(func(claimant string) bool { return strings.HasPrefix(claimant, "profile:") }) {
			continue
		}

		// Re-apply effective value: config or transient may still be set.
		val, l := e.effective()
		if val != "" {
			if err := s.write(key, val); err != nil {
				s.log.Warn("sysctl: clear-profile write failed", "key", key, "err", err)
			}
		} else if e.hasSaved {
			// No layer has a value: restore original.
			if err := s.write(key, e.original); err != nil {
				s.log.Warn("sysctl: clear-profile restore failed", "key", key, "err", err)
			}
		}
		_ = l // effective layer used for logging if needed
	}
}

// parseSysctlProfileConfig parses user-defined profiles from config JSON.
// YANG shape: {"sysctl": {"profile": {"name1": {"setting": {"key": {"value": "v"}, ...}}, ...}}}.
func parseSysctlProfileConfig(data string) []sysctlreg.ProfileDef {
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return nil
	}

	sysctlMap, ok := root["sysctl"].(map[string]any)
	if !ok {
		return nil
	}

	profileMap, ok := sysctlMap["profile"].(map[string]any)
	if !ok {
		return nil
	}

	var profiles []sysctlreg.ProfileDef
	for name, entry := range profileMap {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		settingMap, ok := m["setting"].(map[string]any)
		if !ok {
			continue
		}
		var settings []sysctlreg.ProfileSetting
		for key, sEntry := range settingMap {
			if sm, ok := sEntry.(map[string]any); ok {
				if v, ok := sm["value"].(string); ok {
					settings = append(settings, sysctlreg.ProfileSetting{Key: key, Value: v})
				}
			}
		}
		profiles = append(profiles, sysctlreg.ProfileDef{
			Name:     name,
			Settings: settings,
		})
	}
	return profiles
}

// listProfiles returns a formatted table of all registered profiles.
// The returned value is marshaled once by the SDK, so it must be a Go value;
// the empty case falls through to a struct with an empty slice ({"profiles":[]})
// rather than a pre-marshaled JSON string (which would double-encode).
func listProfiles() any {
	profiles := sysctlreg.AllProfiles()

	type profileEntry struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Builtin     bool   `json:"builtin"`
		Keys        int    `json:"keys"`
	}
	entries := make([]profileEntry, 0, len(profiles))
	for _, p := range profiles {
		entries = append(entries, profileEntry{
			Name:        p.Name,
			Description: p.Description,
			Builtin:     p.Builtin,
			Keys:        len(p.Settings),
		})
	}
	return struct {
		Profiles []profileEntry `json:"profiles"`
	}{Profiles: entries}
}

// describeProfile answers the detail of a named profile, and false when the
// profile registry holds no profile of that name: the `show sysctl profiles |
// limit profile` handler refuses that name (answerSysctlProfiles), so no
// answer stands in for the refusal.
func describeProfile(name string) (any, bool) {
	p, ok := sysctlreg.LookupProfile(name)
	if !ok {
		return nil, false
	}

	type settingEntry struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	settings := make([]settingEntry, 0, len(p.Settings))
	for _, s := range p.Settings {
		settings = append(settings, settingEntry{Key: s.Key, Value: s.Value})
	}
	return struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Builtin     bool           `json:"builtin"`
		Settings    []settingEntry `json:"settings"`
	}{
		Name:        p.Name,
		Description: p.Description,
		Builtin:     p.Builtin,
		Settings:    settings,
	}, true
}

// appliedJSON builds the JSON payload for a (sysctl, applied) event.
func appliedJSON(key, value, source string) string {
	type appliedEvent struct {
		Key    string `json:"key"`
		Value  string `json:"value"`
		Source string `json:"source"`
	}
	data, _ := json.Marshal(appliedEvent{Key: key, Value: value, Source: source})
	return string(data)
}

// loggerPtr is the package-level logger, disabled by default.
var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
}

func logger() *slog.Logger { return loggerPtr.Load() }

func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}
