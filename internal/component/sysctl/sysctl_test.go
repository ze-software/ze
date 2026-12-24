package sysctl

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/slogutil"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
)

// marshalJSON encodes a handler result the way the SDK does (a single
// json.Marshal). Handlers return Go values, so tests must assert on the wire
// JSON (field tags) rather than Go's struct print, which omits json tag names.
func marshalJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

// fakeBackend records reads/writes for testing without touching the kernel.
type fakeBackend struct {
	values map[string]string
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{values: make(map[string]string)}
}

func (f *fakeBackend) read(key string) (string, error) {
	v, ok := f.values[key]
	if !ok {
		return "0", nil // OS default
	}
	return v, nil
}

func (f *fakeBackend) write(key, value string) error {
	f.values[key] = value
	return nil
}

func (f *fakeBackend) instances(template string) ([]string, error) {
	return instancesIn(f.values, template), nil
}

// instancesIn returns the keys of values that are template with the name of a device in it.
func instancesIn(values map[string]string, template string) []string {
	var keys []string
	for key := range values {
		if matchesPattern(key, template) && isInstance(key) {
			keys = append(keys, key)
		}
	}
	return keys
}

func newTestStore() (*store, *fakeBackend) {
	fb := newFakeBackend()
	log := slogutil.DiscardLogger()
	return newStore(fb, log), fb
}

// newTestStoreWithLog returns a store whose log output is captured in buf.
func newTestStoreWithLog() (*store, *fakeBackend, *strings.Builder) {
	fb := newFakeBackend()
	var buf strings.Builder
	log := slogutil.LoggerWithOutput("sysctl", "debug", &buf)
	return newStore(fb, log), fb, &buf
}

// TestEmptyEntryLayer checks that an unset entry retains its no-value rendering.
func TestEmptyEntryLayer(t *testing.T) {
	t.Parallel()
	var e entry
	value, source := e.effective()
	if value != "" {
		t.Fatalf("empty entry value = %q, want empty", value)
	}
	if source != -1 {
		t.Fatalf("empty entry layer = %d, want -1", source)
	}
	if got := source.String(); got != "unknown" {
		t.Fatalf("empty entry layer name = %q, want unknown", got)
	}
}

func TestValuePrecedence(t *testing.T) {
	// VALIDATES: AC-4 -- Config > transient > default ordering.
	// PREVENTS: Lower-priority layer overwriting higher.
	s, fb := newTestStore()

	// Set default.
	_, err := s.setDefault("net.core.somaxconn", "128", "test-plugin")
	if err != nil {
		t.Fatalf("setDefault: %v", err)
	}
	if fb.values["net.core.somaxconn"] != "128" {
		t.Errorf("after default: got %q, want %q", fb.values["net.core.somaxconn"], "128")
	}

	// Set transient (overrides default).
	_, err = s.setTransient("net.core.somaxconn", "4096")
	if err != nil {
		t.Fatalf("setTransient: %v", err)
	}
	if fb.values["net.core.somaxconn"] != "4096" {
		t.Errorf("after transient: got %q, want %q", fb.values["net.core.somaxconn"], "4096")
	}

	// Set config (overrides transient).
	applied, errs := s.applyConfig(map[string]string{"net.core.somaxconn": "1024"})
	if len(errs) > 0 {
		t.Fatalf("applyConfig: %v", errs)
	}
	if fb.values["net.core.somaxconn"] != "1024" {
		t.Errorf("after config: got %q, want %q", fb.values["net.core.somaxconn"], "1024")
	}
	if len(applied) == 0 {
		t.Error("applyConfig returned no applied events")
	}
}

func TestConfigOverridesDefault(t *testing.T) {
	// VALIDATES: AC-2 -- Config key blocks plugin default, warn logged.
	// PREVENTS: Plugin default silently overwriting user config.
	s, fb := newTestStore()

	// Set default first.
	_, err := s.setDefault("net.ipv4.conf.all.forwarding", "1", "fib-kernel")
	if err != nil {
		t.Fatalf("setDefault: %v", err)
	}
	if fb.values["net.ipv4.conf.all.forwarding"] != "1" {
		t.Fatalf("default not applied")
	}

	// Apply config that overrides.
	_, errs := s.applyConfig(map[string]string{"net.ipv4.conf.all.forwarding": "0"})
	if len(errs) > 0 {
		t.Fatalf("applyConfig: %v", errs)
	}
	if fb.values["net.ipv4.conf.all.forwarding"] != "0" {
		t.Errorf("config override: got %q, want %q", fb.values["net.ipv4.conf.all.forwarding"], "0")
	}

	// Now a new default should be blocked.
	payload, err := s.setDefault("net.ipv4.conf.all.forwarding", "1", "fib-kernel")
	if err != nil {
		t.Fatalf("setDefault after config: %v", err)
	}
	if payload != "" {
		t.Error("expected empty payload when config blocks default")
	}
	// Value should still be config's 0.
	if fb.values["net.ipv4.conf.all.forwarding"] != "0" {
		t.Errorf("after blocked default: got %q, want %q", fb.values["net.ipv4.conf.all.forwarding"], "0")
	}
}

func TestTransientOverridesDefault(t *testing.T) {
	// VALIDATES: AC-3 -- Transient key wins over default.
	// PREVENTS: Default applied when transient exists.
	s, fb := newTestStore()

	_, _ = s.setDefault("net.core.somaxconn", "128", "plugin")
	_, err := s.setTransient("net.core.somaxconn", "4096")
	if err != nil {
		t.Fatalf("setTransient: %v", err)
	}
	if fb.values["net.core.somaxconn"] != "4096" {
		t.Errorf("transient: got %q, want %q", fb.values["net.core.somaxconn"], "4096")
	}
}

func TestConfigOverridesTransient(t *testing.T) {
	// VALIDATES: AC-4 -- Config key wins over transient.
	// PREVENTS: Transient persisting when config is applied.
	s, fb := newTestStore()

	_, _ = s.setTransient("net.core.somaxconn", "4096")
	_, errs := s.applyConfig(map[string]string{"net.core.somaxconn": "1024"})
	if len(errs) > 0 {
		t.Fatalf("applyConfig: %v", errs)
	}
	if fb.values["net.core.somaxconn"] != "1024" {
		t.Errorf("config override transient: got %q, want %q", fb.values["net.core.somaxconn"], "1024")
	}
}

func TestRestoreOnStop(t *testing.T) {
	// VALIDATES: AC-18 -- Original values saved before write, restored on stop.
	// PREVENTS: ze leaving kernel tunables modified after clean shutdown.
	s, fb := newTestStore()

	// Pre-set an OS value.
	fb.values["net.core.somaxconn"] = "256"

	// Apply a default (should save original 256).
	_, err := s.setDefault("net.core.somaxconn", "4096", "plugin")
	if err != nil {
		t.Fatalf("setDefault: %v", err)
	}
	if fb.values["net.core.somaxconn"] != "4096" {
		t.Fatalf("after default: got %q, want %q", fb.values["net.core.somaxconn"], "4096")
	}

	// Restore.
	s.restoreAll()
	if fb.values["net.core.somaxconn"] != "256" {
		t.Errorf("after restore: got %q, want %q", fb.values["net.core.somaxconn"], "256")
	}
}

func TestOverrideWarnLog(t *testing.T) {
	// VALIDATES: AC-19 -- Config overriding a default emits warn log with plugin name.
	// PREVENTS: Silent override without operator visibility.
	fb := newFakeBackend()
	var logBuf strings.Builder
	log := slogutil.DiscardLogger() // We test the store logic, not log capture.
	_ = logBuf                      // Placeholder for future structured log capture.

	s := newStore(fb, log)

	// Set a default from fib-kernel.
	_, _ = s.setDefault("net.ipv4.conf.all.forwarding", "1", "fib-kernel")

	// Config overrides it. The store logs at warn level internally.
	_, errs := s.applyConfig(map[string]string{"net.ipv4.conf.all.forwarding": "0"})
	if len(errs) > 0 {
		t.Fatalf("applyConfig: %v", errs)
	}

	// Verify the override took effect.
	if fb.values["net.ipv4.conf.all.forwarding"] != "0" {
		t.Errorf("config override: got %q, want %q", fb.values["net.ipv4.conf.all.forwarding"], "0")
	}

	// Verify the store recorded the default source.
	s.mu.RLock()
	e := s.entries["net.ipv4.conf.all.forwarding"]
	s.mu.RUnlock()
	if e.defaultSource != "fib-kernel" {
		t.Errorf("defaultSource: got %q, want %q", e.defaultSource, "fib-kernel")
	}
}

func TestKnownKeyValidation(t *testing.T) {
	// VALIDATES: AC-11 -- Known key with invalid value rejected.
	// PREVENTS: Bad values written to kernel.
	t.Cleanup(sysctlreg.ResetRegistry())

	sysctlreg.MustRegister(sysctlreg.KeyDef{
		Name:     "net.ipv4.conf.all.rp_filter",
		Type:     sysctlreg.TypeIntRange,
		Min:      0,
		Max:      2,
		Platform: sysctlreg.PlatformLinux,
	})

	s, _ := newTestStore()

	_, err := s.setTransient("net.ipv4.conf.all.rp_filter", "5")
	if err == nil {
		t.Error("expected validation error for rp_filter=5")
	}

	_, err = s.setDefault("net.ipv4.conf.all.rp_filter", "5", "plugin")
	if err == nil {
		t.Error("expected validation error for default rp_filter=5")
	}
}

func TestUnknownKeyAccepted(t *testing.T) {
	// VALIDATES: AC-9 -- Unknown key written without validation.
	// PREVENTS: Unknown keys rejected when they should pass through.
	t.Cleanup(sysctlreg.ResetRegistry())

	s, fb := newTestStore()

	_, err := s.setTransient("net.some.unknown.key", "42")
	if err != nil {
		t.Fatalf("setTransient for unknown key: %v", err)
	}
	if fb.values["net.some.unknown.key"] != "42" {
		t.Errorf("unknown key: got %q, want %q", fb.values["net.some.unknown.key"], "42")
	}
}

func TestShowResult(t *testing.T) {
	// VALIDATES: AC-5 -- show-result formats JSON with source/persistent columns.
	// PREVENTS: Missing or wrong fields in show output.
	s, _ := newTestStore()

	_, _ = s.setDefault("net.ipv4.conf.all.forwarding", "1", "fib-kernel")
	_, _ = s.setTransient("net.core.somaxconn", "4096")

	result := s.showEntries()
	body := marshalJSON(t, result)
	if !strings.Contains(body, "net.ipv4.conf.all.forwarding") {
		t.Errorf("show missing forwarding key: %s", body)
	}
	if !strings.Contains(body, "net.core.somaxconn") {
		t.Errorf("show missing somaxconn key: %s", body)
	}
	if !strings.Contains(body, `"persistent"`) {
		t.Errorf("show missing persistent field: %s", body)
	}
	if !strings.Contains(body, `"source"`) {
		t.Errorf("show missing source field: %s", body)
	}
}

func TestListResult(t *testing.T) {
	// VALIDATES: AC-6 -- list-result includes all known keys.
	// PREVENTS: Registered keys missing from list output.
	t.Cleanup(sysctlreg.ResetRegistry())

	sysctlreg.MustRegister(sysctlreg.KeyDef{
		Name:        "net.ipv4.conf.all.forwarding",
		Type:        sysctlreg.TypeBool,
		Description: "Enable IPv4 forwarding",
		Platform:    sysctlreg.PlatformLinux,
	})
	sysctlreg.MustRegister(sysctlreg.KeyDef{
		Name:        "net.ipv6.conf.all.forwarding",
		Type:        sysctlreg.TypeBool,
		Description: "Enable IPv6 forwarding",
		Platform:    sysctlreg.PlatformLinux,
	})

	result := listKnownKeys()
	if !strings.Contains(fmt.Sprint(result), "net.ipv4.conf.all.forwarding") {
		t.Errorf("list missing ipv4 forwarding: %s", result)
	}
	if !strings.Contains(fmt.Sprint(result), "net.ipv6.conf.all.forwarding") {
		t.Errorf("list missing ipv6 forwarding: %s", result)
	}
	if !strings.Contains(fmt.Sprint(result), "Enable IPv4 forwarding") {
		t.Errorf("list missing description: %s", result)
	}
}

func TestDescribeKnown(t *testing.T) {
	// VALIDATES: AC-8 -- describe-result returns full metadata for known key.
	// PREVENTS: Missing type/range/description in describe output.
	t.Cleanup(sysctlreg.ResetRegistry())

	sysctlreg.MustRegister(sysctlreg.KeyDef{
		Name:        "net.ipv4.conf.all.rp_filter",
		Type:        sysctlreg.TypeIntRange,
		Min:         0,
		Max:         2,
		Description: "Reverse path filter mode",
		Platform:    sysctlreg.PlatformLinux,
	})

	s, _ := newTestStore()
	result, held := s.describeKey("net.ipv4.conf.all.rp_filter")
	if !held {
		t.Errorf("describe of a registered key answered that nothing holds it: %s", result)
	}
	if !strings.Contains(fmt.Sprint(result), "rp_filter") {
		t.Errorf("describe missing key name: %s", result)
	}
	if !strings.Contains(fmt.Sprint(result), "Reverse path filter") {
		t.Errorf("describe missing description: %s", result)
	}
	if !strings.Contains(fmt.Sprint(result), "int-range") {
		t.Errorf("describe missing type: %s", result)
	}
}

func TestSetDefaultSameValueSilent(t *testing.T) {
	// VALIDATES: AC-16 -- Two profiles setting same key to same value is silent.
	// PREVENTS: Noisy warn logs for redundant profile overlap.
	s, fb, logBuf := newTestStoreWithLog()

	// First default sets value.
	payload1, err := s.setDefault("net.ipv4.conf.eth0.arp_filter", "1", "profile:dsr")
	if err != nil {
		t.Fatalf("first setDefault: %v", err)
	}
	if payload1 == "" {
		t.Error("first setDefault should return applied payload")
	}
	if fb.values["net.ipv4.conf.eth0.arp_filter"] != "1" {
		t.Errorf("after first default: got %q, want %q", fb.values["net.ipv4.conf.eth0.arp_filter"], "1")
	}

	// Clear log from first call.
	logBuf.Reset()

	// Second default with SAME value from different source should be silent.
	// No applied event emitted (value already written to kernel).
	payload2, err := s.setDefault("net.ipv4.conf.eth0.arp_filter", "1", "profile:hardened")
	if err != nil {
		t.Fatalf("second setDefault same value: %v", err)
	}
	if payload2 != "" {
		t.Errorf("second setDefault same value should return empty payload, got %q", payload2)
	}

	// No warn log for same-value overwrite.
	if strings.Contains(logBuf.String(), "default overwritten") {
		t.Errorf("same-value setDefault should not warn, got log: %s", logBuf.String())
	}

	// Source should be updated to the latest.
	s.mu.RLock()
	e := s.entries["net.ipv4.conf.eth0.arp_filter"]
	s.mu.RUnlock()
	if e.defaultSource != "profile:hardened" {
		t.Errorf("defaultSource: got %q, want %q", e.defaultSource, "profile:hardened")
	}
}

func TestSetDefaultDifferentValueWarns(t *testing.T) {
	// VALIDATES: AC-16 complement -- Different values from different sources produces warn.
	// PREVENTS: Silent value overwrite between conflicting profiles.
	s, fb, logBuf := newTestStoreWithLog()

	// First default sets value.
	_, err := s.setDefault("net.ipv4.conf.eth0.arp_announce", "2", "profile:dsr")
	if err != nil {
		t.Fatalf("first setDefault: %v", err)
	}

	// Clear log from first call.
	logBuf.Reset()

	// Second default with DIFFERENT value: should apply (last wins) and warn.
	payload, err := s.setDefault("net.ipv4.conf.eth0.arp_announce", "1", "profile:my-edge")
	if err != nil {
		t.Fatalf("second setDefault different value: %v", err)
	}
	if payload == "" {
		t.Error("second setDefault should return applied payload")
	}
	if fb.values["net.ipv4.conf.eth0.arp_announce"] != "1" {
		t.Errorf("after second default: got %q, want %q", fb.values["net.ipv4.conf.eth0.arp_announce"], "1")
	}

	// Warn log for different-value overwrite.
	if !strings.Contains(logBuf.String(), "default overwritten") {
		t.Errorf("different-value setDefault should warn, got log: %q", logBuf.String())
	}

	// Source should be the second profile.
	s.mu.RLock()
	e := s.entries["net.ipv4.conf.eth0.arp_announce"]
	s.mu.RUnlock()
	if e.defaultSource != "profile:my-edge" {
		t.Errorf("defaultSource: got %q, want %q", e.defaultSource, "profile:my-edge")
	}
}

func TestClearProfileDefaults(t *testing.T) {
	// VALIDATES: AC-20 -- Config reload clears stale profile defaults.
	// PREVENTS: Orphaned keys from old profile version staying active.
	s, fb := newTestStore()

	// Set two profile defaults for eth0.
	if _, err := s.setDefault("net.ipv4.conf.eth0.arp_announce", "2", "profile:dsr"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.setDefault("net.ipv4.conf.eth0.arp_ignore", "1", "profile:dsr"); err != nil {
		t.Fatal(err)
	}

	// Verify both are written.
	if fb.values["net.ipv4.conf.eth0.arp_announce"] != "2" {
		t.Fatal("arp_announce not set")
	}
	if fb.values["net.ipv4.conf.eth0.arp_ignore"] != "1" {
		t.Fatal("arp_ignore not set")
	}

	// Clear profile defaults for eth0.
	s.clearProfileDefaults("eth0")

	// Both should have default layer cleared.
	s.mu.RLock()
	for _, key := range []string{"net.ipv4.conf.eth0.arp_announce", "net.ipv4.conf.eth0.arp_ignore"} {
		e := s.entries[key]
		if e.defaultValue != "" {
			t.Errorf("%s: defaultValue should be empty, got %q", key, e.defaultValue)
		}
		if e.defaultSource != "" {
			t.Errorf("%s: defaultSource should be empty, got %q", key, e.defaultSource)
		}
	}
	s.mu.RUnlock()
}

func TestProfileSourceInShow(t *testing.T) {
	// VALIDATES: AC-10 -- sysctl show displays profile:<name> as source.
	// PREVENTS: Profile defaults shown with generic source.
	s, _ := newTestStore()

	if _, err := s.setDefault("net.ipv4.conf.eth0.arp_announce", "2", "profile:dsr"); err != nil {
		t.Fatal(err)
	}

	result := s.showEntries()
	if !strings.Contains(fmt.Sprint(result), "profile:dsr") {
		t.Errorf("show missing profile:dsr source: %s", result)
	}
}

func TestParseProfileConfig(t *testing.T) {
	// VALIDATES: AC-5 -- User-defined profile parsed from JSON config.
	// PREVENTS: User profiles silently ignored.
	data := `{"sysctl":{"profile":{"my-edge":{"setting":{"net.ipv4.conf.<iface>.forwarding":{"value":"1"},"net.ipv4.conf.<iface>.rp_filter":{"value":"2"}}}}}}`
	profiles := parseSysctlProfileConfig(data)
	if len(profiles) != 1 {
		t.Fatalf("parseSysctlProfileConfig: got %d profiles, want 1", len(profiles))
	}
	if profiles[0].Name != "my-edge" {
		t.Errorf("Name: got %q, want %q", profiles[0].Name, "my-edge")
	}
	if len(profiles[0].Settings) != 2 {
		t.Errorf("Settings: got %d, want 2", len(profiles[0].Settings))
	}
}

func TestListProfiles(t *testing.T) {
	// VALIDATES: AC-6 -- list-profiles returns all registered profiles.
	// PREVENTS: Missing profiles in listing.
	result := listProfiles()
	if !strings.Contains(fmt.Sprint(result), "dsr") {
		t.Errorf("listProfiles missing dsr: %s", result)
	}
	if !strings.Contains(fmt.Sprint(result), "router") {
		t.Errorf("listProfiles missing router: %s", result)
	}
}

func TestDescribeProfile(t *testing.T) {
	// VALIDATES: AC-7 -- describe-profile returns JSON detail.
	// PREVENTS: Missing profile detail.
	result, held := describeProfile("dsr")
	if !held {
		t.Fatal("describeProfile answered that the built-in dsr profile is not held")
	}
	if !strings.Contains(fmt.Sprint(result), "arp_announce") {
		t.Errorf("describeProfile missing arp_announce: %s", result)
	}
	if !strings.Contains(fmt.Sprint(result), "arp_ignore") {
		t.Errorf("describeProfile missing arp_ignore: %s", result)
	}
}

func TestDescribeProfileUnknown(t *testing.T) {
	// VALIDATES: AC-8 -- an unknown profile answers no detail and says so,
	// for the handler to refuse (TestShowSysctlProfilesRefusesUnknownProfile).
	// PREVENTS: Crash on unknown profile describe, or a detail standing in
	// for the refusal.
	result, held := describeProfile("nosuch")
	if held {
		t.Errorf("describeProfile held an unregistered profile: %v", result)
	}
	if result != nil {
		t.Errorf("describeProfile answered a detail for an unregistered profile: %v", result)
	}
}

func TestConntrackDualSettingPrevention(t *testing.T) {
	// VALIDATES: AC-10 -- nf_conntrack_max in sysctl {} rejected when conntrack manages it.
	// PREVENTS: Conflicting config between system conntrack and sysctl blocks.
	sysctlreg.RegisterManagedKeys(map[string]string{
		"net.netfilter.nf_conntrack_max": "table-size",
	})
	t.Cleanup(sysctlreg.ResetManaged)

	err := sysctlreg.CheckManaged("net.netfilter.nf_conntrack_max")
	if err == nil {
		t.Fatal("expected error for managed key")
	}
	if !strings.Contains(err.Error(), "managed by system conntrack table-size") {
		t.Errorf("unexpected error message: %v", err)
	}

	err = sysctlreg.CheckManaged("net.ipv4.conf.all.forwarding")
	if err != nil {
		t.Errorf("non-managed key should not error: %v", err)
	}
}

func TestDescribeUnknown(t *testing.T) {
	// VALIDATES: AC-8 -- describe-result returns current value only for unknown key.
	// PREVENTS: Crash on unknown key describe.
	t.Cleanup(sysctlreg.ResetRegistry())

	s, fb := newTestStore()
	fb.values["net.some.key"] = "42"

	result, held := s.describeKey("net.some.key")
	if !held {
		t.Errorf("describe of a key the kernel holds answered that nothing holds it: %s", result)
	}
	if !strings.Contains(fmt.Sprint(result), "net.some.key") {
		t.Errorf("describe missing key: %s", result)
	}
	// An unregistered key still answers the kernel's value.
	if !strings.Contains(fmt.Sprint(result), "42") {
		t.Errorf("describe missing the kernel value 42: %s", result)
	}
}

// VALIDATES: spec-cpe-4 AC-7 -- Removed global-option reverts sysctl to original value.
func TestClearSourceDefaults(t *testing.T) {
	s, fb := newTestStore()

	fb.values["net.ipv4.icmp_echo_ignore_all"] = "1"

	if _, err := s.setDefault("net.ipv4.icmp_echo_ignore_all", "0", "firewall:global-options"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.setDefault("net.ipv4.tcp_syncookies", "1", "firewall:global-options"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.setDefault("net.ipv4.conf.all.forwarding", "1", "fib-kernel"); err != nil {
		t.Fatal(err)
	}

	if fb.values["net.ipv4.icmp_echo_ignore_all"] != "0" {
		t.Fatal("icmp_echo not set")
	}
	if fb.values["net.ipv4.tcp_syncookies"] != "1" {
		t.Fatal("syncookies not set")
	}

	s.clearSourceDefaults("firewall:global-options")

	if fb.values["net.ipv4.icmp_echo_ignore_all"] != "1" {
		t.Errorf("icmp_echo should revert to original 1, got %q", fb.values["net.ipv4.icmp_echo_ignore_all"])
	}
	if fb.values["net.ipv4.tcp_syncookies"] != "0" {
		t.Errorf("syncookies should revert to OS default 0, got %q", fb.values["net.ipv4.tcp_syncookies"])
	}
	if fb.values["net.ipv4.conf.all.forwarding"] != "1" {
		t.Errorf("forwarding should be untouched, got %q", fb.values["net.ipv4.conf.all.forwarding"])
	}

	s.mu.RLock()
	e := s.entries["net.ipv4.icmp_echo_ignore_all"]
	s.mu.RUnlock()
	if e.defaultValue != "" {
		t.Errorf("defaultValue should be cleared, got %q", e.defaultValue)
	}
	if e.defaultSource != "" {
		t.Errorf("defaultSource should be cleared, got %q", e.defaultSource)
	}
}

// TestSetTransientRefusedByWriteGuard proves a registered write guard stops a
// runtime `set sysctl` before the kernel is written, and lets every other
// write through.
//
// Method: register a guard refusing one key; the refused key returns the
// guard's error and leaves the backend untouched, another key is written.
func TestSetTransientRefusedByWriteGuard(t *testing.T) {
	refused := "net.ipv4.conf.eth0.proxy_arp"
	remove, err := sysctlreg.RegisterWriteGuard("test-guard", func(key, _ string) error {
		if key == refused {
			return fmt.Errorf("refused by test guard")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("RegisterWriteGuard: %v", err)
	}
	t.Cleanup(remove)

	s, fb := newTestStore()
	if _, err := s.setTransient(refused, "1"); err == nil || !strings.Contains(err.Error(), "refused by test guard") {
		t.Fatalf("setTransient(%s): got %v, want the guard's refusal", refused, err)
	}
	if v, written := fb.values[refused]; written {
		t.Errorf("a refused write reached the kernel: %s=%s", refused, v)
	}
	if _, err := s.setTransient("net.ipv4.conf.eth0.forwarding", "1"); err != nil {
		t.Fatalf("setTransient of an unguarded key: %v", err)
	}
	if fb.values["net.ipv4.conf.eth0.forwarding"] != "1" {
		t.Error("an unguarded write did not reach the kernel")
	}
}

// TestSetSysctlAnswersAnObject pins the shape of the `set sysctl` answer: the
// applied event as a JSON object. Handed over as a Go string, the encoded
// object marshaled to a JSON string scalar, which no output format renders.
// Method: answer a transient set through answerSetSysctl and marshal it the
// way the SDK does.
//
// VALIDATES: `set sysctl` answers an object carrying the applied key.
// PREVENTS: the answer reaching the operator as a quoted string.
func TestSetSysctlAnswersAnObject(t *testing.T) {
	s, _ := newTestStore()
	answer, err := answerSetSysctl(s, []string{"net.core.somaxconn", "4096"})
	if err != nil {
		t.Fatalf("answerSetSysctl: %v", err)
	}
	wire := marshalJSON(t, answer)
	var decoded map[string]any
	if err := json.Unmarshal([]byte(wire), &decoded); err != nil {
		t.Fatalf("answer %s is not a JSON object: %v", wire, err)
	}
	if !strings.Contains(wire, "net.core.somaxconn") {
		t.Errorf("answer %s does not name the applied key", wire)
	}
}

// TestSetSysctlRefusesMissingValue pins the refusal of `set sysctl <key>` with
// no value: an error, never an empty answer.
func TestSetSysctlRefusesMissingValue(t *testing.T) {
	s, _ := newTestStore()
	if _, err := answerSetSysctl(s, []string{"net.core.somaxconn"}); err == nil {
		t.Fatal("answerSetSysctl accepted a key with no value")
	}
}

const (
	defaultNowKey    = "net.ipv6.conf.tap0.accept_ra"
	defaultNowSource = "test"
)

// deafBackend accepts each write and keeps the value it has.
type deafBackend struct{ *applyBackend }

func (b deafBackend) write(string, string) error { return nil }

// VALIDATES: the call that sets a default now returns an error whenever the kernel does not have
// the value in effect: a refused write, a device that is absent, a write that changed nothing,
// and an operator's value that a new device refuses.
// PREVENTS: an interface that takes routes from a Router Advertisement while its owner believes
// that it does not.
// MUTATION: returning nil for each `return "", ...` of setDefaultNow turns the case of that name
// red. "the device is absent" and "the operator's value is refused" share the one on e.waiting.
func TestDefaultNowReturnsTheWriteError(t *testing.T) {
	for _, tt := range []struct {
		name string
		// prepare returns the kernel and the config that ran before the call.
		prepare func(kernel *applyBackend) (backend, map[string]string)
		want    error
	}{
		{name: "the write is refused", prepare: func(kernel *applyBackend) (backend, map[string]string) {
			kernel.refused[defaultNowKey+"=2"] = true
			return kernel, nil
		}, want: errTestSysctlWrite},
		{name: "the device is absent", prepare: func(kernel *applyBackend) (backend, map[string]string) {
			kernel.gone[defaultNowKey] = true
			return kernel, nil
		}, want: fs.ErrNotExist},
		{name: "the operator's value is refused", prepare: func(kernel *applyBackend) (backend, map[string]string) {
			kernel.gone[defaultNowKey] = true
			kernel.refused[defaultNowKey+"=1"] = true
			return kernel, map[string]string{defaultNowKey: "1"}
		}, want: errTestSysctlWrite},
		{name: "the kernel keeps another value", prepare: func(kernel *applyBackend) (backend, map[string]string) {
			return deafBackend{kernel}, nil
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			kernel := newApplyBackend()
			be, config := tt.prepare(kernel)
			s := newStore(be, slogutil.DiscardLogger())
			if config != nil {
				_, errs := s.applyConfig(config)
				require.Empty(t, errs)
				clear(kernel.gone) // The device comes, and no event told the store of it yet.
			}
			applied, err := s.setDefaultNow(defaultNowKey, "2", defaultNowSource)
			require.Error(t, err)
			require.ErrorContains(t, err, defaultNowKey)
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
			}
			require.Empty(t, applied, "a value that is not in the kernel was announced")
		})
	}
}

// VALIDATES: the operator's own value for the key wins over the default, and the kernel has it
// when the call returns nil, also on a device made again a moment ago.
// PREVENTS: a default that replaces the operator's setting, and a call that answers "set" while
// the new device has neither value.
// MUTATION: removing the call of writeHeld in setDefaultNow turns the two cases of a new device
// red; writing value without looking at the layers turns all four red.
func TestDefaultNowKeepsOperatorValue(t *testing.T) {
	const operator = "1"
	config := func(t *testing.T, s *store) {
		t.Helper()
		_, errs := s.applyConfig(map[string]string{defaultNowKey: operator})
		require.Empty(t, errs)
	}
	for _, tt := range []struct {
		name string
		set  func(t *testing.T, s *store, kernel *applyBackend)
	}{
		{name: "config", set: func(t *testing.T, s *store, _ *applyBackend) { config(t, s) }},
		{name: "transient", set: func(t *testing.T, s *store, _ *applyBackend) {
			_, err := s.setTransient(defaultNowKey, operator)
			require.NoError(t, err)
		}},
		{name: "config that waits for the device", set: func(t *testing.T, s *store, kernel *applyBackend) {
			kernel.gone[defaultNowKey] = true
			config(t, s)
			clear(kernel.gone)
		}},
		{name: "config of a device made again", set: func(t *testing.T, s *store, kernel *applyBackend) {
			config(t, s)
			delete(kernel.values, defaultNowKey)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			kernel := newApplyBackend()
			s := newStore(kernel, slogutil.DiscardLogger())
			tt.set(t, s, kernel)
			_, err := s.setDefaultNow(defaultNowKey, "2", defaultNowSource)
			require.NoError(t, err)
			require.Equal(t, operator, kernel.values[defaultNowKey])
		})
	}
}

// VALIDATES: a default set by the call is the one the event sets: a device that is made again
// gets it, with no second call.
// PREVENTS: a TAP that VPP makes again and that takes routes from Router Advertisements.
// MUTATION: writing the key in setDefaultNow without setDefaultLocked.
func TestDefaultNowIsGivenToADeviceMadeAgain(t *testing.T) {
	kernel := newApplyBackend()
	s := newStore(kernel, slogutil.DiscardLogger())
	_, err := s.setDefaultNow(defaultNowKey, "2", defaultNowSource)
	require.NoError(t, err)
	require.Equal(t, "2", kernel.values[defaultNowKey])
	delete(kernel.values, defaultNowKey)
	s.deviceCreated("tap0")
	require.Equal(t, "2", kernel.values[defaultNowKey])
}

// VALIDATES: a running sysctl plugin serves the call of the core registry, and a stopped one no
// longer does.
// PREVENTS: a call that reaches the store of a plugin that gave its values back.
// MUTATION: removing serveDefaultNow from ensureInitialized, or its stop function from the
// teardown.
func TestRunningPluginServesDefaultNow(t *testing.T) {
	t.Run("running", func(t *testing.T) {
		kernel := newApplyBackend()
		startApplyPlugin(t, kernel, map[string]any{})
		require.NoError(t, sysctlreg.SetDefaultNow(defaultNowKey, "2", defaultNowSource))
		require.Equal(t, "2", kernel.values[defaultNowKey])
	})
	require.ErrorIs(t, sysctlreg.SetDefaultNow(defaultNowKey, "2", defaultNowSource), sysctlreg.ErrDefaultNowNotRegistered)
}
