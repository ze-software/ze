// Design: docs/architecture/core-design.md -- sysctl plugin
// Detail: backend.go -- platform-specific read/write
// Detail: register.go -- plugin registration and EventBus wiring
// Detail: config_apply.go -- how a config section reaches the store
// Detail: absent_settings.go -- the refusal of a setting whose key the kernel does not have
// Detail: waiting.go -- the settings that wait for their key
// Detail: names.go -- the kernel values that have two names
// Detail: write.go -- one write to the kernel, and what Linux changes with it
// Detail: default_now.go -- a default whose caller waits for the result
//
// Package sysctl implements the sysctl plugin that centralizes all kernel
// tunable management. Three value layers (config > transient > default)
// with strict precedence. Plugins contribute defaults via EventBus.
// Config values are authoritative and win over all other layers.
package sysctl

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"slices"
	"strconv"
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

// entry tracks a single kernel value's state across all layers.
type entry struct {
	key      string // its one name in this store (sysctlreg.Canonical), also that of original
	original string // OS value before ze touched it
	hasSaved bool   // whether original was captured; false again once it was given back
	// copiedFrom is the propagating key whose value original is, when Ze held that key as
	// original was read. That value is Ze's own, so the present value of the propagating key
	// is given back in its place.
	copiedFrom string
	// inverted says that Linux wrote the opposite of copiedFrom, and not its value.
	inverted bool
	// follows is the propagating key that Ze still held when it let go of this one, and given
	// the value that this one got then. Linux stops the copies of a `default` key into a device
	// key that was written, so Ze gives it the later values of that key (follow).
	follows, given string

	// waiting is why Ze could not write the value that a layer holds: the kernel does not have
	// the key now, or the value was refused. It is nil when the value is not waiting. warned
	// is the name of the setting that the operator was told of, empty for none.
	waiting error
	warned  string

	// names holds the name that each layer uses for the key, for a layer that has a value.
	names [layerConfig + 1]string
	// Layer values, each in the unit of its name. Empty string means layer not set.
	configValue    string
	transientValue string
	defaultValue   string
	defaultSource  string // plugin name that set the default
	defaultFloor   bool   // true when defaultSource holds a minimum numeric floor

	// shadowed holds the default each other source still claims, keyed by
	// source, while a later source's default is the one in effect. Clearing
	// the source in effect promotes one of these instead of dropping the key
	// to its original, so two sources that both need a value (fib-kernel and
	// the interface component on net.ipv6.conf.all.forwarding) do not lose
	// it when one of them withdraws.
	shadowed map[string]claim
}

// name returns the name that the layer in effect uses for the key. Without one it is the key.
func (e *entry) name() string {
	_, l := e.effective()
	if l < 0 {
		return e.key
	}
	return e.names[l]
}

// setting returns the config layer, or the zero claim when it is not set.
func (e *entry) setting() claim {
	if e.configValue == "" {
		return claim{}
	}
	return claim{name: e.names[layerConfig], value: e.configValue}
}

func (e *entry) setConfig(setting claim) {
	e.names[layerConfig], e.configValue = setting.name, setting.value
}

// dropDefaults removes every default claim whose source match accepts. When
// the claim in effect goes, any remaining floor claim is promoted by highest
// numeric floor (breaking ties by sorted source name); otherwise the claim of
// the lowest-sorting remaining source takes its place. It reports whether the
// default in effect changed.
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
	e.defaultFloor = false
	if len(e.shadowed) == 0 {
		return true
	}
	winner := pickNextDefault(e.shadowed)
	c := e.shadowed[winner]
	e.defaultSource = winner
	e.names[layerDefault], e.defaultValue, e.defaultFloor = c.name, c.value, c.floor
	delete(e.shadowed, winner)
	return true
}

func pickNextDefault(shadowed map[string]claim) string {
	sources := make([]string, 0, len(shadowed))
	for source := range shadowed {
		sources = append(sources, source)
	}
	slices.Sort(sources)
	best := sources[0]
	var bestFloor int64
	hasFloor := false
	for _, source := range sources {
		c := shadowed[source]
		if !c.floor {
			continue
		}
		v, err := strconv.ParseInt(c.value, 10, 64)
		if err != nil {
			continue
		}
		if !hasFloor {
			best, bestFloor, hasFloor = source, v, true
			continue
		}
		if v > bestFloor {
			best, bestFloor = source, v
		}
	}
	return best
}

func floorSatisfiedString(now, floor string) bool {
	nowInt, err := sysctlreg.ParseInteger(now)
	// refuse-by-default: guards setFloorDefaultLocked -- unparseable value must not satisfy a floor
	if err != nil {
		return false
	}
	floorInt, err := sysctlreg.ParseInteger(floor)
	// refuse-by-default: guards setFloorDefaultLocked -- unparseable floor must not satisfy a floor
	if err != nil {
		return false
	}
	return nowInt >= floorInt
}

func (e *entry) satisfiesLayer(l layer, now, want string) bool {
	if sameValue(now, want) {
		return true
	}
	if l != layerDefault {
		return false
	}
	if !e.defaultFloor {
		return false
	}
	return floorSatisfiedString(now, want)
}

// forgetOriginal ends the claim on the value from before Ze. The next layer that holds the
// key saves the value of that moment.
func (e *entry) forgetOriginal() {
	e.original, e.hasSaved, e.copiedFrom, e.inverted, e.follows, e.given = "", false, "", false, "", ""
}

// clone returns the state of e, to be put back when a write fails.
func (e *entry) clone() entry {
	state := *e
	state.shadowed = maps.Clone(e.shadowed)
	return state
}

// held reports whether a layer has a value for the key.
func (e *entry) held() bool {
	_, l := e.effective()
	return l >= 0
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
	// ready is false while a start or a commit is under way. An interface that the config makes
	// can come later in it, so a waiting key is no problem before its end.
	ready bool

	// started holds, by name, the config values that the start could not write. A commit can
	// bring one back.
	started map[string]string
	// unused holds, by name, the settings of the config that Ze leaves out, and why. told has
	// those that the operator was told of.
	unused map[string]string
	told   map[string]bool
}

func newStore(be backend, log *slog.Logger) *store {
	return &store{
		entries:         make(map[string]*entry),
		warnedConflicts: make(map[string]bool),
		started:         make(map[string]string),
		told:            make(map[string]bool),
		be:              be,
		log:             log,
	}
}

// getOrCreate returns the entry for the kernel value of a key, creating it if needed.
// Caller MUST hold s.mu (write lock).
func (s *store) getOrCreate(name string) *entry {
	key := sysctlreg.Canonical(name)
	e, ok := s.entries[key]
	if !ok {
		e = &entry{key: key}
		s.entries[key] = e
	}
	return e
}

// saveOriginal captures the current kernel value before first write, and reports whether this
// call did it. Caller MUST hold s.mu (write lock).
func (s *store) saveOriginal(e *entry) bool {
	if e.hasSaved {
		return false
	}
	val, err := s.be.read(e.key)
	if errors.Is(err, fs.ErrNotExist) {
		return false // The write fails too, so there is nothing to give back.
	}
	// refuse-by-default: guards hasSaved -- it stays false, so the stop gives nothing back that was never read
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
		return false
	}
	e.original, e.hasSaved = val, true
	e.copiedFrom, e.inverted = s.copySource(e.key, val)
	return true
}

// copySource returns the key that Ze holds and whose write gave value to key, or "" when there is
// none. inverted says that Linux wrote the opposite of it. Caller MUST hold s.mu.
func (s *store) copySource(key, value string) (source string, inverted bool) {
	for _, e := range s.entries {
		if e.waiting != nil {
			continue
		}
		if !e.held() {
			continue
		}
		def, _ := sysctlreg.Lookup(e.key) // A key that is not registered declares no other effect.
		opposite := slices.Contains(def.Inverts, key)
		if !opposite && !copiesInto(e.key, key) {
			continue
		}
		now, err := s.be.read(e.key)
		if err != nil {
			continue // Nothing says that value came from it.
		}
		if opposite {
			now = invert(now)
		}
		if !sameValue(now, value) {
			continue
		}
		if source == "" || e.key < source {
			source, inverted = e.key, opposite
		}
	}
	return source, inverted
}

// invert is what Linux writes into a key of KeyDef.Inverts for value.
func invert(value string) string {
	if sameValue(value, "0") {
		return "1"
	}
	return "0"
}

// copiesInto reports whether Linux can copy a write of source into key.
func copiesInto(source, key string) bool {
	if source == key {
		return false
	}
	return slices.ContainsFunc(copyTemplates(source), func(template string) bool { return matchesPattern(key, template) })
}

// valueFromBefore is the value to give back when no layer holds e any more. An original that
// was the copy of a propagating key is now what that key is: Ze's value while Ze holds it, and
// its own original after that. Caller MUST hold s.mu, and e.hasSaved MUST be true.
func (s *store) valueFromBefore(e *entry) string {
	if e.copiedFrom == "" {
		return e.original
	}
	now, err := s.be.read(e.copiedFrom)
	if err != nil {
		return e.original
	}
	if e.inverted {
		return invert(now)
	}
	return now
}

// applyEffective writes the effective value to the kernel.
// Caller MUST hold s.mu (write lock). Returns the applied value and layer.
func (s *store) applyEffective(e *entry) (string, layer, error) {
	val, l := e.effective()
	if l < 0 {
		return "", -1, nil // No value to apply.
	}
	if err := s.write(e.name(), val); err != nil {
		return "", -1, err
	}
	s.stopWaiting(e)
	s.fillDevices(e)
	return val, l, nil
}

// settle brings the kernel to the value e has after one of its layers changed:
// its effective value, or the value from before Ze wrote it when no layer holds
// the key any more. It returns the applied payload when a layer holds the key.
// It does not write a value the kernel already has, because Linux flushes Router
// Advertisement default routes on every write of 1 to a forwarding key. A key the
// kernel no longer has (its device is gone) waits when a layer holds it. The original of a
// key that no layer holds is forgotten here: a value set by hand after it is not Ze's.
// Caller MUST hold s.mu (write lock).
func (s *store) settle(e *entry) (appliedPayload string, err error) {
	want, l := e.effective()
	name, write := e.name(), s.write
	if l < 0 {
		write = s.giveBack
		s.stopWaiting(e)
		if !e.hasSaved {
			return "", nil // The original is not known, so the kernel value stays.
		}
		want = s.valueFromBefore(e)
	} else if refused := sysctlreg.Validate(name, want); refused != nil {
		s.startWaiting(e, refused)
		return "", nil
	}
	if l == layerDefault && e.defaultFloor {
		want = s.floorTarget(e, want)
	}
	now, err := s.be.read(name)
	if err == nil && !sameValue(now, want) {
		s.saveOriginal(e) // A key that waited has none yet.
		err = write(name, want)
	}
	if errors.Is(err, fs.ErrNotExist) {
		if l < 0 {
			e.forgetOriginal()
			return "", nil
		}
		s.startWaiting(e, err)
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if l < 0 {
		s.release(e, want)
		return "", nil
	}
	s.stopWaiting(e)
	return appliedJSON(name, want, l.String()), nil
}

// release ends the claim on the original of e, once the kernel has it back as given. Linux
// itself writes an inverted key at each change of its source, so that one follows nothing.
// Caller MUST hold s.mu (write lock).
func (s *store) release(e *entry, given string) {
	source, inverted := e.copiedFrom, e.inverted
	e.forgetOriginal()
	if inverted {
		return
	}
	if source != "" && s.entries[source].held() {
		e.follows, e.given = source, given
	}
}

// sameValue compares two values of one key. The kernel prints a tab between the numbers of
// a key that has several, and prints as decimal what a config can write as 0x1.
func sameValue(a, b string) bool {
	return slices.EqualFunc(strings.Fields(a), strings.Fields(b), func(x, y string) bool {
		if x == y {
			return true
		}
		first, err := sysctlreg.ParseInteger(x)
		if err != nil {
			return false
		}
		second, err := sysctlreg.ParseInteger(y)
		return err == nil && first == second
	})
}

// sortForSettle puts a key whose write the kernel copies into per-device keys
// before the others, so the value of a per-device key is the last write. A key that clears
// the copies of another one goes before that one.
func sortForSettle(entries []*entry) {
	rank := func(key string) int {
		if def, known := sysctlreg.Lookup(key); known && def.ZeroClears != "" {
			return 0
		}
		if propagatesWrite(key) {
			return 1
		}
		return 2
	}
	slices.SortFunc(entries, func(a, b *entry) int {
		return cmp.Or(cmp.Compare(rank(a.key), rank(b.key)), strings.Compare(a.key, b.key))
	})
}

// follow gives e the present value of source, when Ze let go of e while it held source. A value
// that somebody set by hand after that stays. Caller MUST hold s.mu (write lock).
func (s *store) follow(e *entry, source string) {
	if e.follows != source {
		return
	}
	now, err := s.be.read(e.key)
	if errors.Is(err, fs.ErrNotExist) {
		e.follows = "" // The next device of that name gets the value from Linux.
		return
	}
	value := ""
	if err == nil {
		value, err = s.be.read(source)
	}
	if err == nil && !sameValue(now, value) {
		if !sameValue(now, e.given) {
			e.follows = ""
			return
		}
		err = s.be.write(e.key, value)
	}
	if err != nil {
		s.log.Warn("sysctl: cannot give an interface the new value of the key it had its value from",
			"key", e.key, "source", source, "err", err, "fix", "ze show sysctl", "code", codeDoctorSysctlNotApplied)
		return
	}
	e.given = value
}

// reapplyManaged writes back each managed key matching pattern, a key or a
// template, whose kernel value the write of key changed. A key whose value did
// not change is not written, because Linux flushes Router Advertisement default
// routes on every write of 1 to a forwarding key, even one that changes nothing
// (net/ipv6/addrconf.c addrconf_fixup_forwarding). Caller MUST hold s.mu.
func (s *store) reapplyManaged(key, pattern string) {
	for instance, e := range s.entries {
		if instance == key {
			continue
		}
		if !matchesPattern(instance, pattern) {
			continue
		}
		if e.waiting != nil {
			continue // The end of its wait writes it, when it can be written.
		}
		want, l := e.effective()
		name := e.name()
		if l < 0 {
			s.follow(e, key) // Nothing holds this key now, so a copy by the kernel stands.
			continue
		}
		now, err := s.be.read(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue // Its device is gone, so the write changed nothing there.
		}
		if err != nil {
			s.warnWriteFailed(name, "cannot read "+name+" after a write of "+key+
				" that can change it, so its value can be another one than "+want, err)
			continue
		}
		if sameValue(now, want) {
			continue
		}
		if werr := s.be.write(name, want); werr != nil {
			s.warnWriteFailed(name, "a write of "+key+" changed "+name+" to "+now+
				", and Ze cannot put it back to "+want, werr)
		}
	}
}

// matchesPattern reports whether key is pattern, or fills its <iface> with a
// non-empty interface name. `all` is no interface: it holds the global value.
func matchesPattern(key, pattern string) bool {
	prefix, suffix, template := strings.Cut(pattern, "<iface>")
	if !template {
		return key == pattern
	}
	middle, ok := strings.CutPrefix(key, prefix)
	if !ok {
		return false
	}
	middle, ok = strings.CutSuffix(middle, suffix)
	if !ok {
		return false
	}
	return middle != "" && middle != allDevices
}

// floorTarget returns the value to settle onto when the active layer is a
// floor default. Keeping a strictly higher captured original prevents lowering
// the host below its pre-Ze value when an overriding config or higher floor is
// withdrawn.
func (s *store) floorTarget(e *entry, floorValue string) string {
	if !e.hasSaved {
		return floorValue
	}
	orig := s.valueFromBefore(e)
	origInt, err := sysctlreg.ParseInteger(orig)
	if err != nil {
		return floorValue
	}
	floorInt, err := sysctlreg.ParseInteger(floorValue)
	if err != nil {
		return floorValue
	}
	if origInt > floorInt {
		return orig
	}
	return floorValue
}

// setDefault sets a plugin default for a key. Returns the applied event payload
// if the value was written, or empty string if a higher-priority layer blocked it
// or the device of the key is not there now. After an error the layer is as it was.
func (s *store) setDefault(key, value, source string) (appliedPayload string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setDefaultLocked(key, value, source, false)
}

// setFloorDefault sets a minimum numeric floor default for a key. Among floor
// claims, the highest numeric floor wins without conflict warnings, and a
// pre-existing higher kernel value is never lowered.
func (s *store) setFloorDefault(key, value, source string) (appliedPayload string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setDefaultLocked(key, value, source, true)
}

// setDefaultLocked is setDefault for a caller that holds s.mu (write lock).
func (s *store) setDefaultLocked(key, value, source string, floor bool) (appliedPayload string, err error) {
	if err := validateKey(key); err != nil {
		return "", err
	}
	if verr := sysctlreg.Validate(key, value); verr != nil {
		return "", verr
	}
	if floor {
		newFloor, perr := strconv.ParseInt(value, 10, 64)
		if perr != nil {
			return "", fmt.Errorf("sysctl: floor value %q for %s must be an integer: %w", value, key, perr)
		}
		return s.setFloorDefaultLocked(key, value, source, newFloor)
	}

	e := s.getOrCreate(key)
	before := e.clone()

	// A default another source set stays claimed under that source, so
	// clearing this source later hands the key back to it.
	if e.defaultSource != "" && e.defaultSource != source {
		if e.shadowed == nil {
			e.shadowed = make(map[string]claim)
		}
		e.shadowed[e.defaultSource] = claim{name: e.names[layerDefault], value: e.defaultValue, floor: e.defaultFloor}
	}
	delete(e.shadowed, source)

	// Same value from a different source is redundant, not a conflict.
	// Update source silently, skip kernel write and applied event, unless the
	// kernel lost the value: a device that was made again has the values of a new one.
	// Only applies when no higher-priority layer overrides this default.
	_, inEffect := e.effective()
	if inEffect == layerDefault && e.defaultValue == value && e.names[layerDefault] == key && !e.defaultFloor {
		e.defaultSource = source
		now, rerr := s.be.read(key)
		if rerr == nil && sameValue(now, value) {
			return "", nil
		}
		if rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			return "", nil // Nothing says that the value is lost.
		}
		e.forgetOriginal()
	}

	// The last value counts. Two sources that disagree is a problem, unless a config value wins
	// over both. A source that changes its own value is normal.
	if e.defaultValue != "" && e.defaultValue != value {
		if e.defaultSource == source {
			s.log.Info("sysctl: default changed by its own source",
				"key", key, "source", source, "old-value", e.defaultValue, "new-value", value)
		} else if e.configValue == "" {
			s.warnDefaultConflict(key, e.defaultValue, e.defaultSource, value, source)
		}
	}

	e.names[layerDefault], e.defaultValue, e.defaultFloor = key, value, false
	e.defaultSource = source

	// Check if a higher-priority layer overrides this default.
	if e.configValue != "" {
		s.log.Info("sysctl: default overridden by config",
			"key", key, "config-key", e.names[layerConfig], "config-value", e.configValue,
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
	if errors.Is(werr, fs.ErrNotExist) && s.comesWithDevice(key) {
		s.startWaiting(e, werr)
		return "", nil
	}
	if werr != nil {
		*e = before
		return "", werr
	}

	// Check for conflicts with other active defaults on the same interface.
	if strings.HasPrefix(source, "profile:") {
		s.checkProfileConflicts(key, source)
	}

	return appliedJSON(key, val, l.String()), nil
}

func (s *store) setFloorDefaultLocked(key, value, source string, newFloor int64) (appliedPayload string, err error) {
	e := s.getOrCreate(key)
	before := e.clone()

	delete(e.shadowed, source)

	if e.defaultSource != "" && e.defaultSource != source {
		if e.shadowed == nil {
			e.shadowed = make(map[string]claim)
		}
		if e.defaultFloor {
			existingFloor, ferr := strconv.ParseInt(e.defaultValue, 10, 64)
			if ferr == nil && existingFloor > newFloor {
				e.shadowed[source] = claim{name: key, value: value, floor: true}
				return "", nil
			}
			e.shadowed[e.defaultSource] = claim{name: e.names[layerDefault], value: e.defaultValue, floor: true}
		} else {
			e.shadowed[e.defaultSource] = claim{name: e.names[layerDefault], value: e.defaultValue, floor: false}
			if e.defaultValue != "" && e.defaultValue != value && e.configValue == "" {
				s.warnDefaultConflict(key, e.defaultValue, e.defaultSource, value, source)
			}
		}
	} else if e.defaultSource == source && e.defaultValue != "" && e.defaultValue != value {
		s.log.Info("sysctl: default changed by its own source",
			"key", key, "source", source, "old-value", e.defaultValue, "new-value", value)
	}

	e.names[layerDefault], e.defaultValue, e.defaultFloor = key, value, true
	e.defaultSource = source

	if len(e.shadowed) > 0 {
		winner := pickNextDefault(e.shadowed)
		if wc := e.shadowed[winner]; wc.floor {
			if wf, werr := strconv.ParseInt(wc.value, 10, 64); werr == nil && wf > newFloor {
				e.shadowed[source] = claim{name: key, value: value, floor: true}
				e.defaultSource = winner
				e.names[layerDefault], e.defaultValue, e.defaultFloor = wc.name, wc.value, true
				delete(e.shadowed, winner)
			}
		}
	}

	if e.configValue != "" {
		s.log.Info("sysctl: default overridden by config",
			"key", key, "config-key", e.names[layerConfig], "config-value", e.configValue,
			"default-value", e.defaultValue, "plugin", e.defaultSource)
		return "", nil
	}
	if e.transientValue != "" {
		s.log.Info("sysctl: default overridden by transient",
			"key", key, "transient-value", e.transientValue,
			"default-value", e.defaultValue, "plugin", e.defaultSource)
		return "", nil
	}

	s.saveOriginal(e)
	activeFloorVal, _ := e.effective()
	now, rerr := s.be.read(key)
	if errors.Is(rerr, fs.ErrNotExist) {
		if s.comesWithDevice(key) {
			s.startWaiting(e, rerr)
			return "", nil
		}
	}
	if rerr == nil {
		if floorSatisfiedString(now, activeFloorVal) {
			s.stopWaiting(e)
			return "", nil
		}
	}

	val, l, werr := s.applyEffective(e)
	if errors.Is(werr, fs.ErrNotExist) {
		if s.comesWithDevice(key) {
			s.startWaiting(e, werr)
			return "", nil
		}
	}
	if werr != nil {
		*e = before
		return "", werr
	}
	return appliedJSON(key, val, l.String()), nil
}

// setTransient sets a transient value for a key. Returns error if config
// already claims the key, or if a registered write guard refuses the write.
// Returns applied payload if written. After an error the layer is as it was.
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
		return "", fmt.Errorf("sysctl: key %s is claimed by config (setting %s, value %s), cannot set transient", key, e.names[layerConfig], e.configValue)
	}

	before := e.clone()
	e.names[layerTransient], e.transientValue = key, value
	s.saveOriginal(e)

	if e.defaultValue != "" && e.defaultSource != "" {
		s.log.Info("sysctl: transient overrides default",
			"key", key, "transient-value", value,
			"default-value", e.defaultValue, "plugin", e.defaultSource)
	}

	val, l, werr := s.applyEffective(e)
	if werr != nil {
		*e = before
		return "", werr
	}
	return appliedJSON(key, val, l.String()), nil
}

// applyConfig makes settings the whole config layer. Of two names for one kernel value it takes
// one setting (oneNameEach), and it leaves out a setting with no value (replaceUnused). A key no longer in config
// falls back to its transient value, then its default, then the value from
// before Ze wrote it. A key whose config value the kernel already has is not
// written again.
// Validation is atomic: if a key fails validation or cannot be read, nothing
// changes, except for a setting that waits already (waits). A key can be missing from the kernel when it comes with a device, or when this
// config leaves its setting as it was: the setting then waits (startWaiting), and the others
// are applied. Any other missing key is an *absentSettings error, the last one.
// A failed write leaves the earlier ones in place, so the caller MUST
// call rollbackConfig when applyConfig returns an error.
func (s *store) applyConfig(settings map[string]string) ([]string, []error) {
	return s.applyConfigLayer(settings, false)
}

// applyConfigAtStart is applyConfig for the config a router boots with. A commit accepted that
// config, so a setting that the kernel does not have, or that the kernel or the registry refuses
// now, is no error: it waits.
func (s *store) applyConfigAtStart(settings map[string]string) ([]string, []error) {
	return s.applyConfigLayer(settings, true)
}

func (s *store) applyConfigLayer(settings map[string]string, starting bool) ([]string, []error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var applied []string
	var errs []error

	s.ready = false // configApplier.complete or allStarted ends it.
	mayWait := func(setting claim) bool { return starting || s.waits(setting.name, setting.value) }
	missing := make(map[string]error) // The settings that wait, and why.
	wanted, unused := oneNameEach(settings)

	// First, validate all keys.
	for key, setting := range wanted {
		err := cmp.Or(validateKey(setting.name), sysctlreg.Validate(setting.name, setting.value))
		if err != nil && !mayWait(setting) {
			errs = append(errs, err)
			continue
		}
		if setting.value == "" {
			unused[setting.name] = "it has no value"
			delete(wanted, key)
			continue
		}
		if err != nil {
			missing[key] = err
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}

	// Preflight: verify all keys are readable before changing any.
	kernel := make(map[string]string, len(wanted))
	absent := &absentSettings{values: make(map[string]string)}
	for key, setting := range wanted {
		if missing[key] != nil {
			continue
		}
		now, err := s.be.read(setting.name)
		if err == nil {
			kernel[key] = now
			continue
		}
		if mayWait(setting) {
			missing[key] = err
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("sysctl: preflight read %s: %w", setting.name, err))
			continue
		}
		if s.configured(setting) == nil && !s.comesWithDevice(setting.name) {
			absent.values[setting.name] = setting.value
			continue
		}
		missing[key] = err
	}
	if len(absent.values) > 0 {
		errs = append(errs, absent)
	}
	if len(errs) > 0 {
		return nil, errs
	}
	s.replaceUnused(unused)
	if starting {
		s.noteUnused(settings, wanted)
	}

	// Clear config layer for keys no longer in config.
	var removed []*entry
	for _, e := range s.entries {
		if e.configValue == "" {
			continue
		}
		if _, inConfig := wanted[e.key]; inConfig {
			continue
		}
		e.setConfig(claim{})
		removed = append(removed, e)
	}
	sortForSettle(removed)
	for _, e := range removed {
		payload, err := s.settle(e)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if payload != "" {
			applied = append(applied, payload)
		}
	}

	// A write of one key can change another one, so every original is read before the first
	// write. It is read after the removals, because they take back what Ze's own writes put
	// into the keys that Ze did not manage.
	var changed []*entry
	savedNow := make(map[*entry]bool)
	for key, now := range kernel {
		setting := wanted[key]
		e := s.getOrCreate(setting.name)
		if e.setting() == setting && sameValue(now, setting.value) {
			s.saveOriginal(e) // A key that waited has none yet.
			s.stopWaiting(e)
			continue
		}
		savedNow[e] = s.saveOriginal(e)
		changed = append(changed, e)
	}
	wait := func(e *entry, why error) {
		setting := wanted[e.key]
		e.setConfig(setting)
		if starting {
			s.started[setting.name] = setting.value
		}
		s.startWaiting(e, why)
	}
	for key, why := range missing {
		wait(s.getOrCreate(wanted[key].name), why)
	}

	// Apply config values.
	sortForSettle(changed)
	for _, e := range changed {
		setting := wanted[e.key]
		key, value := setting.name, setting.value

		// Log override of plugin default.
		if e.defaultValue != "" && e.defaultSource != "" {
			s.log.Info("sysctl: config overrides plugin default",
				"key", key, "config-value", value,
				"default-value", e.defaultValue, "plugin", e.defaultSource)
		}
		if e.transientValue != "" {
			s.log.Info("sysctl: config overrides transient",
				"key", key, "config-value", value,
				"transient-value", e.transientValue)
		}

		if err := s.write(key, value); err != nil {
			if savedNow[e] {
				e.forgetOriginal() // This write was the first, so nothing has to be given back.
			}
			switch {
			case mayWait(setting), errors.Is(err, fs.ErrNotExist): // The device can go after the read above.
				wait(e, err)
			default: // The kernel refused a value of this commit.
				errs = append(errs, refusedSetting(key, value, err, deleteSettingFix(key)))
			}
			continue
		}
		// Set config value only after successful kernel write.
		e.setConfig(setting)
		s.stopWaiting(e)
		applied = append(applied, appliedJSON(key, value, "config"))
	}
	if len(errs) > 0 {
		return applied, errs
	}
	// Now each device key that this config sets is held, so fillDevices leaves it alone.
	for _, e := range changed {
		s.fillDevices(e)
	}

	return applied, nil
}

// configured returns the entry whose config layer is setting, or nil.
// Caller MUST hold s.mu.
func (s *store) configured(setting claim) *entry {
	e, known := s.entries[sysctlreg.Canonical(setting.name)]
	// refuse-by-default: guards applyConfigLayer -- nil says that the config layer does not hold the key
	if !known {
		return nil
	}
	if e.setting() != setting {
		return nil
	}
	return e
}

// waits reports whether the config layer holds key at value and Ze could not write it yet, or
// the start let that value wait. A commit that leaves such a setting alone is not refused for
// it, and neither is the one that brings it back after a commit without it was rejected.
// Caller MUST hold s.mu.
func (s *store) waits(key, value string) bool {
	if e := s.configured(claim{name: key, value: value}); e != nil && e.waiting != nil {
		return true
	}
	started, found := s.started[key]
	return found && started == value
}

// mayWait is waits for a caller outside the store. Safe for concurrent use.
func (s *store) mayWait(key, value string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.waits(key, value)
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
			Key:        e.name(),
			Value:      val,
			Source:     e.source(),
			Persistent: e.persistent(),
		})
	}

	return entries
}

// configSnapshot captures the config-layer state for rollback.
type configSnapshot struct {
	values map[string]string // name of the setting -> its value
	// originals holds the value from before Ze of those keys, for one that the failed
	// config gave back and forgot.
	originals map[string]savedOriginal
	waiting   map[string]error  // the values that waited, and why
	unused    map[string]string // the settings that Ze left out, and why
}

// savedOriginal is the original of an entry, and the key it was copied from.
type savedOriginal struct {
	value, copiedFrom string
	inverted          bool
}

// snapshotConfig returns a snapshot of all current config-layer values.
func (s *store) snapshotConfig() configSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	snap := configSnapshot{
		values:    make(map[string]string, len(s.entries)),
		originals: make(map[string]savedOriginal, len(s.entries)),
		waiting:   make(map[string]error),
		unused:    maps.Clone(s.unused),
	}
	for _, e := range s.entries {
		if e.configValue == "" {
			continue
		}
		snap.values[e.names[layerConfig]] = e.configValue
		if e.waiting != nil {
			snap.waiting[e.key] = e.waiting
		}
		if e.hasSaved {
			snap.originals[e.key] = savedOriginal{value: e.original, copiedFrom: e.copiedFrom, inverted: e.inverted}
		}
	}
	return snap
}

// rollbackConfig puts the config layer of snap back and brings the kernel to
// it. It touches only the keys whose config value differs from snap, so a key
// that the failed config added gets its value from before that config. A value
// that waited in snap waits again, and is not written. It
// returns every failed write, because the kernel then does not run snap. Such a
// key keeps the config value it had, so a second call tries it again.
func (s *store) rollbackConfig(snap configSnapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	before := make(map[string]claim, len(snap.values)) // The settings of snap, by the key of the entry.
	for name, value := range snap.values {
		before[s.getOrCreate(name).key] = claim{name: name, value: value}
	}
	s.replaceUnused(maps.Clone(snap.unused))
	var changed []*entry
	replaced := make(map[string]claim)
	for _, e := range s.entries {
		if e.setting() == before[e.key] {
			continue
		}
		replaced[e.key] = e.setting()
		e.setConfig(before[e.key])
		if snap.waiting[e.key] != nil {
			e.setConfig(claim{}) // It comes back below, once the kernel is without the failed value.
		}
		if saved, found := snap.originals[e.key]; found && !e.hasSaved {
			e.original, e.hasSaved, e.copiedFrom, e.inverted = saved.value, true, saved.copiedFrom, saved.inverted
		}
		changed = append(changed, e)
	}

	// The apply gave keys back and then wrote its own, so its own go first here: a
	// propagating key that comes back then has the last word on a device nothing holds.
	sortForSettle(changed)
	slices.SortStableFunc(changed, func(a, b *entry) int {
		if a.held() == b.held() {
			return 0
		}
		if b.held() {
			return -1
		}
		return 1
	})
	var errs []error
	for _, e := range changed {
		if _, err := s.settle(e); err != nil {
			e.setConfig(replaced[e.key])
			errs = append(errs, fmt.Errorf("sysctl: rollback %s: %w", e.key, err))
			continue
		}
		if why := snap.waiting[e.key]; why != nil {
			e.setConfig(before[e.key])
			s.startWaiting(e, why)
		}
	}
	return errors.Join(errs...)
}

// restoreAll restores all saved original values on clean stop.
func (s *store) restoreAll() {
	s.mu.Lock()
	defer s.mu.Unlock()

	// A key whose write the kernel copies into per-device keys goes first:
	// the per-device originals restored after it are then the last word.
	entries := slices.Collect(maps.Values(s.entries))
	sortForSettle(entries)
	for _, e := range entries {
		if !e.hasSaved {
			continue
		}
		value := s.valueFromBefore(e)
		err := s.giveBack(e.key, value)
		if errors.Is(err, fs.ErrNotExist) {
			continue // Its device is gone, and its value with it.
		}
		if err != nil {
			s.warnWriteFailed(e.key, "Ze stops and cannot put "+e.key+" back to "+value+", its value from before Ze", err)
			continue
		}
		s.log.Info("sysctl: restored original value", "key", e.key, "value", value)
	}
}

// propagatesWrite reports whether Linux rewrites other keys with a write of key.
func propagatesWrite(key string) bool {
	def, _ := sysctlreg.Lookup(key) // A key that is not registered declares no other effect.
	return len(copyTemplates(key))+len(def.AlsoWrites)+len(def.Inverts) > 0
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
	for i := range all {
		entries = append(entries, listEntry{
			Key:         all[i].Name,
			Description: all[i].Description,
			Type:        valueTypeName(all[i].Type),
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
	var foundInStore, otherName bool
	s.mu.RLock()
	if e, ok := s.entries[sysctlreg.Canonical(key)]; ok {
		otherName = e.name() != key
		if !otherName {
			result.Value, _ = e.effective()
		}
		result.Source = e.source()
		foundInStore = true
	}
	s.mu.RUnlock()

	// For keys not tracked in the store, or held there under another name whose unit can be
	// another one, read current kernel value.
	// Done outside the lock to avoid blocking writers on slow reads.
	if !foundInStore || otherName {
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

// canonicalKeys returns the set of the kernel values of names.
func canonicalKeys(names []string) map[string]bool {
	keys := make(map[string]bool, len(names))
	for _, name := range names {
		keys[sysctlreg.Canonical(name)] = true
	}
	return keys
}

// clearSourceDefaults removes all default-layer entries whose source
// matches exactly. Called before re-emitting defaults from a component
// to ensure removed keys revert to their original OS value. next names the keys that the
// source gives a value again after this: the kernel keeps their present value until then.
func (s *store) clearSourceDefaults(source string) {
	_, _ = s.clearSourceDefaultsResult(source)
}

func (s *store) clearSourceDefaultsResult(source string, next ...string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var (
		applied []string
		errs    []error
	)
	kept := canonicalKeys(next)
	for key, e := range s.entries {
		if !e.dropDefaults(func(claimant string) bool { return claimant == source }) {
			continue
		}
		if kept[key] {
			continue
		}
		payload, err := s.settle(e)
		if err != nil {
			s.warnWriteFailed(e.key, source+" no longer asks for a value of "+e.key+", and Ze cannot put the next one in its place", err)
			errs = append(errs, err)
			continue
		}
		if payload != "" {
			applied = append(applied, payload)
		}
	}
	return applied, errors.Join(errs...)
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
// profile defaults on config reload to clean stale keys. next names the keys that the set to
// come gives a value: the kernel keeps their present value until then, because the value from
// before Ze in between can stop the forwarding of the interface.
func (s *store) clearProfileDefaults(ifaceName string, next ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	kept := canonicalKeys(next)

	// Reset conflict warning dedup for this interface so new conflicts
	// are reported fresh after re-emission.
	for k := range s.warnedConflicts {
		if strings.HasPrefix(k, ifaceName+":") {
			delete(s.warnedConflicts, k)
		}
	}

	for key, e := range s.entries {
		// The whole name is compared: eth0 also begins the name of its VLAN eth0.100.
		split, ofDevice := splitDeviceKey(key)
		if !ofDevice {
			continue
		}
		if split.device != ifaceName {
			continue
		}
		if !e.dropDefaults(func(claimant string) bool { return strings.HasPrefix(claimant, "profile:") }) {
			continue
		}
		if kept[key] {
			continue
		}
		// Config, transient or another source may still hold the key.
		if _, err := s.settle(e); err != nil {
			s.warnWriteFailed(key, "the profiles of "+ifaceName+" no longer ask for a value of "+key+", and Ze cannot put the next one in its place", err)
		}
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
	// refuse-by-default: guards verifySettings -- a section with no profile has none to check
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
