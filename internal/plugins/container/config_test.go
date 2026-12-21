// Design: docs/architecture/container/runtime.md -- the container config and its one rule set

package container

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// containerSections is one delivery that carries the container root with
// data as its body, as the engine delivers it: wrapped in the root's name.
func containerSections(data string) []sdk.ConfigSection {
	return []sdk.ConfigSection{{Root: configRoot, Data: data}}
}

// testImage is the image every container of the plugin's tests names. The
// image leaf is mandatory, and no test here resolves it against a real store:
// the fake stores and the test build's fixture store answer the same image
// whatever the reference, so the functional tests under test/container/ name
// the same one.
const testImage = "probe"

const (
	sectionNoContainer  = `{"container":{}}`
	sectionRemovedRoot  = `{}`
	sectionDisabledWeb  = `{"container":{"instance":{"web":{"image":"probe","enabled":"false"}}}}`
	sectionEnabledWeb   = `{"container":{"instance":{"web":{"image":"probe","enabled":"true"}}}}`
	sectionDefaultWeb   = `{"container":{"instance":{"web":{"image":"probe"}}}}`
	sectionMalformed    = `{`
	sectionBadName      = `{"container":{"instance":{"Bad_Name":{"image":"probe","enabled":"false"}}}}`
	sectionEnabledMaybe = `{"container":{"instance":{"web":{"image":"probe","enabled":"maybe"}}}}`
	sectionNoImage      = `{"container":{"instance":{"web":{"enabled":"false"}}}}`
	sectionImageUpper   = `{"container":{"instance":{"web":{"image":"Redis"}}}}`
)

// errorText answers the text of err, and the empty string for nil, so two
// verdicts compare as one value.
func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// TestOneRuleSetServesValidateVerifyAndConfigure proves that `ze config
// validate`, a reload and a boot cannot disagree about one config.
//
// Method: run the registry's static verifier, the config transaction's
// reload verify and its boot configure over the same deliveries. All three
// accept, or all three refuse with the same text.
func TestOneRuleSetServesValidateVerifyAndConfigure(t *testing.T) {
	reg := registry.Lookup(pluginName)
	if reg == nil {
		t.Fatal("the container plugin is not registered")
	}
	if reg.InProcessConfigVerifier == nil {
		t.Fatal("the container plugin registers no static config verifier")
	}
	cases := []struct {
		name    string
		data    string
		refused bool
	}{
		{"no container", sectionNoContainer, false},
		{"removed root", sectionRemovedRoot, false},
		{"disabled container", sectionDisabledWeb, false},
		{"malformed delivery", sectionMalformed, true},
		{"name outside the rule", sectionBadName, true},
		{"enabled neither true nor false", sectionEnabledMaybe, true},
		{"no image", sectionNoImage, true},
		{"image the store cannot complete", sectionImageUpper, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sections := containerSections(tc.data)
			newTx := func() *sdk.ConfigTx[containerConfig] {
				sup := newSupervisor(slogutil.DiscardLogger(), nil, nil, nil)
				return sdk.NewConfigTx(containerConfig{}, parseContainerSections, sup.install)
			}

			static := reg.InProcessConfigVerifier(sections)
			reload := newTx().Verify(sections)
			boot := newTx().Configure(sections)

			if (static != nil) != tc.refused {
				t.Fatalf("the static verifier answered %v, want refused=%v", static, tc.refused)
			}
			if errorText(reload) != errorText(static) {
				t.Errorf("the reload verify answered %q, the static verifier %q", errorText(reload), errorText(static))
			}
			if errorText(boot) != errorText(static) {
				t.Errorf("the boot configure answered %q, the static verifier %q", errorText(boot), errorText(static))
			}
		})
	}
}

// TestRemovedRootStopsEveryContainer proves a removed container root is read
// as "no container", never as "no change": the delivery is present, it holds
// no instance, and applying it empties the supervisor's desired set.
//
// MUTATION: make parseContainerSections answer present false for an empty
// body. The reload then installs nothing and the container stays configured.
func TestRemovedRootStopsEveryContainer(t *testing.T) {
	sup := newSupervisor(slogutil.DiscardLogger(), nil, nil, nil)
	tx := sdk.NewConfigTx(containerConfig{}, parseContainerSections, sup.install)
	if err := tx.Configure(containerSections(sectionDisabledWeb)); err != nil {
		t.Fatalf("the boot configure refused a disabled container: %v", err)
	}
	if _, configured := sup.instance("web"); !configured {
		t.Fatal("the supervisor does not hold the container the boot configured")
	}

	cfg, present, err := parseContainerSections(containerSections(sectionRemovedRoot))
	if err != nil {
		t.Fatalf("a removed root was refused: %v", err)
	}
	if !present {
		t.Fatal("a removed root parsed as an absent section, which a reload reads as no change")
	}
	if len(cfg.instances) != 0 {
		t.Fatalf("a removed root parsed to %d containers, want 0", len(cfg.instances))
	}

	if err := tx.Verify(containerSections(sectionRemovedRoot)); err != nil {
		t.Fatalf("the reload verify refused a removed root: %v", err)
	}
	if err := tx.Apply(); err != nil {
		t.Fatalf("the reload apply of a removed root failed: %v", err)
	}
	if _, configured := sup.instance("web"); configured {
		t.Fatal("the container is still configured after its root was removed")
	}
}

// TestDeliveryWithoutTheRootChangesNothing proves the other reading stays
// available: a delivery that carries no container section at all is absent,
// which a reload means as "unchanged".
func TestDeliveryWithoutTheRootChangesNothing(t *testing.T) {
	_, present, err := parseContainerSections([]sdk.ConfigSection{{Root: "interface", Data: `{}`}})
	if err != nil {
		t.Fatalf("a delivery with no container section was refused: %v", err)
	}
	if present {
		t.Fatal("a delivery with no container section parsed as present")
	}
}

// TestDisabledContainerTakesTheDisabledState proves the one state the config
// alone decides: a container whose enabled leaf is false is held in the
// disabled state.
func TestDisabledContainerTakesTheDisabledState(t *testing.T) {
	cfg, _, err := parseContainerSections(containerSections(sectionDisabledWeb))
	if err != nil {
		t.Fatalf("a disabled container was refused: %v", err)
	}
	sup := newSupervisor(slogutil.DiscardLogger(), nil, nil, nil)
	if err := sup.install(cfg); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	state, known := sup.state("web")

	if !known {
		t.Fatal("a disabled container holds no state")
	}
	if state != StateDisabled {
		t.Fatalf("a disabled container is in state %s, want %s", state, StateDisabled)
	}
}

// TestEnabledContainerIsAccepted proves the rule set accepts a container to
// run, whether enabled is written or left to its default of true, and that
// the parsed container is enabled: a container the config enables is one the
// supervisor starts.
//
// Method: the three callers of the one rule set (the static verifier, the
// reload verify and the boot configure) over both deliveries, then the
// installed value itself. The boot configure applies through sup.apply, the
// production path, which also wakes the container's worker: with no runtime
// library that worker's start is refused, which changes neither verdict nor
// the installed value, and close ends it.
func TestEnabledContainerIsAccepted(t *testing.T) {
	prevEuid := currentEuid
	currentEuid = func() int { return 0 }
	t.Cleanup(func() { currentEuid = prevEuid })

	reg := registry.Lookup(pluginName)
	if reg == nil {
		t.Fatal("the container plugin is not registered")
	}
	for name, data := range map[string]string{
		"enabled true":     sectionEnabledWeb,
		"enabled defaults": sectionDefaultWeb,
	} {
		t.Run(name, func(t *testing.T) {
			sections := containerSections(data)
			sup := newSupervisor(slogutil.DiscardLogger(), nil, nil, nil)
			t.Cleanup(sup.close)

			if err := reg.InProcessConfigVerifier(sections); err != nil {
				t.Fatalf("the static verifier refused an enabled container: %v", err)
			}
			if err := sdk.NewConfigTx(containerConfig{}, parseContainerSections, sup.install).Verify(sections); err != nil {
				t.Fatalf("the reload verify refused an enabled container: %v", err)
			}
			if err := sdk.NewConfigTx(containerConfig{}, parseContainerSections, sup.apply).Configure(sections); err != nil {
				t.Fatalf("the boot configure refused an enabled container: %v", err)
			}
			instance, configured := sup.instance("web")
			if !configured {
				t.Fatal("the boot configure did not install the enabled container")
			}
			if !instance.enabled {
				t.Fatal("the installed container is not enabled")
			}
		})
	}
}

// TestImageIsParsed proves the image leaf reaches the parsed container as the
// operator wrote it: it is what the supervisor hands the store to resolve.
func TestImageIsParsed(t *testing.T) {
	cfg, _, err := parseContainerSections(containerSections(sectionEnabledWeb))
	if err != nil {
		t.Fatalf("a container with an image was refused: %v", err)
	}
	if len(cfg.instances) != 1 {
		t.Fatalf("the config parsed to %d containers, want 1", len(cfg.instances))
	}
	if cfg.instances[0].image != testImage {
		t.Fatalf("the parsed container names image %q, want %q", cfg.instances[0].image, testImage)
	}
}

// sectionWithImage answers a delivery of container web whose image leaf
// holds value, which may be of any JSON type.
func sectionWithImage(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		configRoot: map[string]any{listInstance: map[string]any{"web": map[string]any{leafImage: value}}},
	})
	if err != nil {
		t.Fatalf("the test delivery could not be built: %v", err)
	}
	return string(data)
}

// TestImageRule covers both sides of each bound of the image leaf: absent,
// empty, one past the longest, not a string, and a value the store's
// reference grammar refuses, each refused with the statement that sets the
// leaf; and each accepted form, the longest included.
//
// MUTATION: drop the registry.ParseReference call of parseImage and the
// upper-case reference is accepted; drop the length check and the 256
// character reference is refused by the grammar with another problem, which
// the problem assertion catches.
func TestImageRule(t *testing.T) {
	const hosted = "registry.example/"
	longest := hosted + strings.Repeat("a", imageLengthMax-len(hosted))
	for _, accepted := range []string{
		"probe",
		"redis:7",
		"ghcr.io/ze/probe:1.0",
		"ghcr.io/ze/probe@sha256:" + strings.Repeat("0", 64),
		longest,
	} {
		cfg, _, err := parseContainerSections(containerSections(sectionWithImage(t, accepted)))
		if err != nil {
			t.Errorf("image %q was refused: %v", accepted, err)
			continue
		}
		if cfg.instances[0].image != accepted {
			t.Errorf("image %q parsed as %q", accepted, cfg.instances[0].image)
		}
	}
	refused := []struct {
		name    string
		data    string
		problem string
	}{
		{"absent", sectionNoImage, "names no image"},
		{"empty", sectionWithImage(t, ""), "the image is empty"},
		{"one past the longest", sectionWithImage(t, longest+"a"), "longer than 255 characters"},
		{"not a string", sectionWithImage(t, 7), "not a string"},
		{"upper case", sectionImageUpper, "not a reference the store can complete"},
	}
	for _, tc := range refused {
		_, _, err := parseContainerSections(containerSections(tc.data))
		refusal, isOperator := errors.AsType[*opererr.Error](err)
		if !isOperator {
			t.Errorf("%s: answered %v, want an operator error", tc.name, err)
			continue
		}
		if !strings.Contains(refusal.Problem(), tc.problem) {
			t.Errorf("%s: refused with problem %q, want it to hold %q", tc.name, refusal.Problem(), tc.problem)
		}
		if refusal.Fix() != "set container instance web image REFERENCE" {
			t.Errorf("%s: refused with fix %q, want the image statement", tc.name, refusal.Fix())
		}
	}
}

// TestSchemaRefusesInstanceWithoutImage proves the first check of the pair:
// the config loader refuses an instance with no image leaf by the schema's
// mandatory statement, naming the leaf's path, before any delivery reaches
// the plugin's parser; and loads the same instance once it names one.
//
// MUTATION: remove "mandatory true" from the image leaf and the config
// without an image loads.
func TestSchemaRefusesInstanceWithoutImage(t *testing.T) {
	const withoutImage = "container {\n\tinstance web {\n\t\tenabled false\n\t}\n}\n"
	_, err := config.LoadConfig(withoutImage, "test.conf", nil)
	if err == nil {
		t.Fatal("the loader accepted an instance with no image")
	}
	if !errors.Is(err, config.ErrCustomValidation) {
		t.Fatalf("the refusal is not a validation refusal: %v", err)
	}
	if !strings.Contains(err.Error(), "container/instance[web]/image") {
		t.Fatalf("the refusal %q does not name the image leaf's path", err)
	}
	const withImage = "container {\n\tinstance web {\n\t\timage " + testImage + "\n\t\tenabled false\n\t}\n}\n"
	if _, err := config.LoadConfig(withImage, "test.conf", nil); err != nil {
		t.Fatalf("the loader refused an instance that names its image: %v", err)
	}
}

// TestInstanceNameRule covers both sides of each bound of the name rule: the
// length, the first and last character, and the character set.
func TestInstanceNameRule(t *testing.T) {
	longest := strings.Repeat("a", instanceNameLengthMax)
	cases := []struct {
		name  string
		valid bool
	}{
		{"a", true},
		{"web-1", true},
		{"0", true},
		{longest, true},
		{"", false},
		{longest + "a", false},
		{"-web", false},
		{"web-", false},
		{"Web", false},
		{"web_1", false},
		{"web.1", false},
		{"web/1", false},
	}
	for _, tc := range cases {
		err := checkInstanceName(tc.name)
		if (err == nil) != tc.valid {
			t.Errorf("checkInstanceName(%q) answered %v, want valid=%v", tc.name, err, tc.valid)
		}
	}
}

// sectionWithFields answers a delivery of container web carrying image plus fields.
func sectionWithFields(t *testing.T, fields map[string]any) string {
	t.Helper()
	instance := map[string]any{leafImage: testImage}
	maps.Copy(instance, fields)
	data, err := json.Marshal(map[string]any{
		configRoot: map[string]any{listInstance: map[string]any{"web": instance}},
	})
	if err != nil {
		t.Fatalf("the test delivery could not be built: %v", err)
	}
	return string(data)
}

// TestConfigRulesRefuseALimitBelowItsFloor covers both sides of each numeric
// resource limit bound (memory, shared-memory, process-limit, cpu): the exact
// floor and ceiling pass, one below the floor and one above the ceiling fail
// with an operator error naming the offending value and the set statement.
//
// VALIDATES: spec-container-1-runtime Boundary Tests table for Phase 5 limits.
func TestConfigRulesRefuseALimitBelowItsFloor(t *testing.T) {
	saved := hostCPUCount
	hostCPUCount = func() int { return 1024 }
	t.Cleanup(func() { hostCPUCount = saved })

	cases := []struct {
		leaf    string
		value   any
		valid   bool
		problem string
	}{
		{leafMemory, "63", false, "63 is below 64"},
		{leafMemory, "64", true, ""},
		{leafMemory, "1048576", true, ""},
		{leafMemory, "1048577", false, "1048577 is above 1048576"},
		{leafSharedMemory, "0", false, "0 is below 1"},
		{leafSharedMemory, "1", true, ""},
		{leafSharedMemory, "1048576", true, ""},
		{leafSharedMemory, "1048577", false, "1048577 is above 1048576"},
		{leafProcessLimit, "0", false, "0 is below 1"},
		{leafProcessLimit, "1", true, ""},
		{leafProcessLimit, "32768", true, ""},
		{leafProcessLimit, "32769", false, "32769 is above 32768"},
		{leafCPU, "0", false, "0 is below 1"},
		{leafCPU, "1", true, ""},
		{leafCPU, "102400", true, ""},
		{leafCPU, "102401", false, "102401 is above 102400"},
	}

	for _, tc := range cases {
		fields := map[string]any{tc.leaf: tc.value}
		// Keep V-3 satisfied when testing the upper bound of shared-memory.
		if tc.leaf == leafSharedMemory && tc.value == "1048576" {
			fields[leafMemory] = "1048576"
		}
		cfg, _, err := parseContainerSections(containerSections(sectionWithFields(t, fields)))
		if tc.valid {
			if err != nil {
				t.Errorf("%s=%v refused unexpectedly: %v", tc.leaf, tc.value, err)
				continue
			}
			if len(cfg.instances) != 1 {
				t.Errorf("%s=%v parsed %d instances, want 1", tc.leaf, tc.value, len(cfg.instances))
			}
			continue
		}
		refusal, isOper := errors.AsType[*opererr.Error](err)
		if !isOper {
			t.Errorf("%s=%v answered %v, want *opererr.Error", tc.leaf, tc.value, err)
			continue
		}
		if !strings.Contains(refusal.Problem(), tc.problem) {
			t.Errorf("%s=%v problem %q does not contain %q", tc.leaf, tc.value, refusal.Problem(), tc.problem)
		}
		if !strings.HasPrefix(refusal.Fix(), "set container instance web "+tc.leaf+" ") {
			t.Errorf("%s=%v fix %q does not target %s", tc.leaf, tc.value, refusal.Fix(), tc.leaf)
		}
	}
}

// TestConfigRulesOfTheVerifyTable validates the Phase 5 cross-leaf and
// host-capacity verify rules: V-3 (shared-memory exceeding memory) and V-8
// (cpu exceeding 100 times host processors), including an indeterminate host
// processor count. Phase 6 extends this test with V-2, V-7, and V-10.
func TestConfigRulesOfTheVerifyTable(t *testing.T) {
	saved := hostCPUCount
	hostCPUCount = func() int { return 4 }
	t.Cleanup(func() { hostCPUCount = saved })

	// Default config parses with all mandatory defaults populated.
	defCfg, _, err := parseContainerSections(containerSections(sectionDefaultWeb))
	if err != nil {
		t.Fatalf("default instance refused: %v", err)
	}
	inst := defCfg.instances[0]
	if inst.memoryMiB != 512 || inst.sharedMemoryMiB != 64 || inst.cpuPercent != 100 || inst.processLimit != 256 {
		t.Fatalf("unexpected default limits: %+v", inst)
	}

	// V-3: equal passes, one over fails with table E-1 wording.
	if _, _, err := parseContainerSections(containerSections(sectionWithFields(t, map[string]any{
		leafMemory: "128", leafSharedMemory: "128",
	}))); err != nil {
		t.Errorf("V-3 refused equal memory and shared-memory: %v", err)
	}
	_, _, err = parseContainerSections(containerSections(sectionWithFields(t, map[string]any{
		leafMemory: "128", leafSharedMemory: "129",
	})))
	refusal, isOper := errors.AsType[*opererr.Error](err)
	if !isOper {
		t.Fatalf("V-3 answered %v, want *opererr.Error", err)
	}
	wantV3Problem := "container web: its memory-backed mounts need 129 mebibytes and its memory limit is 128"
	if refusal.Problem() != wantV3Problem {
		t.Errorf("V-3 problem = %q, want %q", refusal.Problem(), wantV3Problem)
	}
	if refusal.Fix() != "set container instance web memory 129" {
		t.Errorf("V-3 fix = %q, want %q", refusal.Fix(), "set container instance web memory 129")
	}

	// V-8: 400 passes on a 4-CPU host, 401 fails with table E-1 wording.
	if _, _, err := parseContainerSections(containerSections(sectionWithFields(t, map[string]any{
		leafCPU: "400",
	}))); err != nil {
		t.Errorf("V-8 refused cpu=400 on 4-CPU host: %v", err)
	}
	_, _, err = parseContainerSections(containerSections(sectionWithFields(t, map[string]any{
		leafCPU: "401",
	})))
	refusal, isOper = errors.AsType[*opererr.Error](err)
	if !isOper {
		t.Fatalf("V-8 answered %v, want *opererr.Error", err)
	}
	wantV8Problem := "container web: cpu 401 is more than the 4 processors of this host give"
	if refusal.Problem() != wantV8Problem {
		t.Errorf("V-8 problem = %q, want %q", refusal.Problem(), wantV8Problem)
	}
	if refusal.Fix() != "set container instance web cpu 400" {
		t.Errorf("V-8 fix = %q, want %q", refusal.Fix(), "set container instance web cpu 400")
	}

	// Unknown host CPU count refuses rather than defaulting.
	hostCPUCount = func() int { return 0 }
	if _, _, err := parseContainerSections(containerSections(sectionDefaultWeb)); err == nil {
		t.Error("expected refusal when host CPU count is 0")
	}
	hostCPUCount = func() int { return 4 }

	// V-3 with tmpfs: shared-memory (64) + tmpfs (100) > memory (128) fails.
	_, _, err = parseContainerSections(containerSections(sectionWithFields(t, map[string]any{
		leafMemory: "128",
		listTmpfs: map[string]any{
			"scratch": map[string]any{leafDestination: "/scratch", leafSize: "100"},
		},
	})))
	refusal, isOper = errors.AsType[*opererr.Error](err)
	if !isOper {
		t.Fatalf("V-3 with tmpfs answered %v, want *opererr.Error", err)
	}
	if refusal.Problem() != "container web: its memory-backed mounts need 164 mebibytes and its memory limit is 128" {
		t.Errorf("V-3 tmpfs problem = %q", refusal.Problem())
	}

	// V-2: allowlisted per-namespace sysctl passes; host sysctl fails with table E-1 wording.
	if _, _, err := parseContainerSections(containerSections(sectionWithFields(t, map[string]any{
		listSysctl: map[string]any{
			"net.ipv4.ip_forward": map[string]any{leafSysctlValue: "1"},
			"kernel.shmmax":       map[string]any{leafSysctlValue: "67108864"},
			"fs.mqueue.msg_max":   map[string]any{leafSysctlValue: "10"},
		},
	}))); err != nil {
		t.Errorf("V-2 refused allowlisted sysctls: %v", err)
	}
	_, _, err = parseContainerSections(containerSections(sectionWithFields(t, map[string]any{
		listSysctl: map[string]any{
			"vm.swappiness": map[string]any{leafSysctlValue: "0"},
		},
	})))
	refusal, isOper = errors.AsType[*opererr.Error](err)
	if !isOper {
		t.Fatalf("V-2 answered %v, want *opererr.Error", err)
	}
	if refusal.Problem() != "container web: kernel setting vm.swappiness is not a setting of the container's own namespaces" {
		t.Errorf("V-2 problem = %q", refusal.Problem())
	}

	// V-7: duplicate path across volume, tmpfs, and device fails; ".." segment fails.
	_, _, err = parseContainerSections(containerSections(sectionWithFields(t, map[string]any{
		listVolume: map[string]any{
			"data": map[string]any{leafDestination: "/data"},
		},
		listTmpfs: map[string]any{
			"dup": map[string]any{leafDestination: "/data/", leafSize: "8"},
		},
	})))
	refusal, isOper = errors.AsType[*opererr.Error](err)
	if !isOper {
		t.Fatalf("V-7 duplicate answered %v, want *opererr.Error", err)
	}
	if refusal.Problem() != "container web: path /data is named by two of its volumes, memory-backed mounts and devices" {
		t.Errorf("V-7 problem = %q", refusal.Problem())
	}
	if _, _, err := parseContainerSections(containerSections(sectionWithFields(t, map[string]any{
		listVolume: map[string]any{
			"esc": map[string]any{leafDestination: "/data/../etc"},
		},
	}))); err == nil {
		t.Error("V-7 accepted path with .. segment")
	}

	// V-10: capability in both add and drop fails; drop all + add back succeeds.
	_, _, err = parseContainerSections(containerSections(sectionWithFields(t, map[string]any{
		leafCapability:     []string{"net-raw"},
		leafCapabilityDrop: []string{"net-raw"},
	})))
	refusal, isOper = errors.AsType[*opererr.Error](err)
	if !isOper {
		t.Fatalf("V-10 answered %v, want *opererr.Error", err)
	}
	if refusal.Problem() != "container web: capability net-raw is both added and dropped" {
		t.Errorf("V-10 problem = %q", refusal.Problem())
	}
	if _, _, err := parseContainerSections(containerSections(sectionWithFields(t, map[string]any{
		leafCapabilityDrop: "all",
		leafCapability:     []string{"net-bind-service"},
	}))); err != nil {
		t.Errorf("V-10 refused capability-drop all with capability net-bind-service: %v", err)
	}
}

// TestRestartAndLogLeavesParseWithDefaults proves the restart and log leaves
// parse every valid enum word, apply defaults on-failure and buffer when
// absent, and refuse invalid words with operator errors naming their fix.
func TestRestartAndLogLeavesParseWithDefaults(t *testing.T) {
	cfg, _, err := parseContainerSections(containerSections(`{"container":{"instance":{"web":{"image":"probe"}}}}`))
	if err != nil {
		t.Fatalf("default config refused: %v", err)
	}
	if got := cfg.instances[0].restart; got != restartPolicyOnFailure {
		t.Errorf("default restart = %s, want on-failure", got)
	}
	if got := cfg.instances[0].log; got != logModeBuffer {
		t.Errorf("default log = %s, want buffer", got)
	}

	for _, word := range []string{"never", "on-failure", "always"} {
		parsed, _, parseErr := parseContainerSections(containerSections(sectionWithFields(t, map[string]any{leafRestart: word})))
		if parseErr != nil {
			t.Fatalf("restart=%s refused: %v", word, parseErr)
		}
		if parsed.instances[0].restart.String() != word {
			t.Errorf("restart=%s parsed as %s", word, parsed.instances[0].restart)
		}
	}
	for _, word := range []string{"buffer", "system", "none"} {
		parsed, _, parseErr := parseContainerSections(containerSections(sectionWithFields(t, map[string]any{leafLog: word})))
		if parseErr != nil {
			t.Fatalf("log=%s refused: %v", word, parseErr)
		}
		if parsed.instances[0].log.String() != word {
			t.Errorf("log=%s parsed as %s", word, parsed.instances[0].log)
		}
	}

	_, _, err = parseContainerSections(containerSections(sectionWithFields(t, map[string]any{leafRestart: "sometimes"})))
	var refusal *opererr.Error
	if !errors.As(err, &refusal) {
		t.Fatalf("invalid restart answered %v, want *opererr.Error", err)
	}
	if refusal.Fix() != "set container instance web restart on-failure" {
		t.Errorf("invalid restart fix = %q", refusal.Fix())
	}

	_, _, err = parseContainerSections(containerSections(sectionWithFields(t, map[string]any{leafLog: "syslog"})))
	refusal = nil
	if !errors.As(err, &refusal) {
		t.Fatalf("invalid log answered %v, want *opererr.Error", err)
	}
	if refusal.Fix() != "set container instance web log buffer" {
		t.Errorf("invalid log fix = %q", refusal.Fix())
	}
}

// TestInstanceDescriptionParsedWithoutRestart proves the optional description
// leaf accepts 1 to 255 characters, refuses empty/over-length/non-string
// values with an operator error, and stays excluded from instanceConfigEqual
// so updating a description does not restart a running container.
func TestInstanceDescriptionParsedWithoutRestart(t *testing.T) {
	base, _, err := parseContainerSections(containerSections(sectionDefaultWeb))
	if err != nil {
		t.Fatalf("default config refused: %v", err)
	}
	if base.instances[0].description != "" {
		t.Fatalf("default description = %q, want empty", base.instances[0].description)
	}

	longest := strings.Repeat("d", descriptionLengthMax)
	withDesc, _, err := parseContainerSections(containerSections(sectionWithFields(t, map[string]any{leafDescription: longest})))
	if err != nil {
		t.Fatalf("255-char description refused: %v", err)
	}
	if withDesc.instances[0].description != longest {
		t.Fatalf("parsed description length = %d, want %d", len(withDesc.instances[0].description), descriptionLengthMax)
	}
	if !instanceConfigEqual(&base.instances[0], &withDesc.instances[0]) {
		t.Fatal("changing description made instanceConfigEqual return false (would restart running container)")
	}

	for name, bad := range map[string]any{
		"empty":    "",
		"too long": longest + "x",
		"not text": 42,
	} {
		_, _, err := parseContainerSections(containerSections(sectionWithFields(t, map[string]any{leafDescription: bad})))
		refusal, isOper := errors.AsType[*opererr.Error](err)
		if !isOper {
			t.Errorf("%s: answered %v, want *opererr.Error", name, err)
			continue
		}
		if refusal.Fix() != "set container instance web description TEXT" {
			t.Errorf("%s: fix = %q, want %q", name, refusal.Fix(), "set container instance web description TEXT")
		}
	}
}

// TestInstanceStorageConfigAndResolve verifies instance storage defaults to
// 256 MiB, accepts 1..1048576, refuses values outside those bounds with an
// operator error targeting storage, invalidates instanceConfigEqual on change,
// and forwards StorageMebibytes in ResolveRequest.
//
// VALIDATES: spec-container-8-capped-storage instance storage wiring (S-1).
// PREVENTS: zero/unbounded storage caps, missed restarts on resize, or lost
// StorageMebibytes forwarding to the image store.
func TestInstanceStorageConfigAndResolve(t *testing.T) {
	defCfg, _, err := parseContainerSections(containerSections(sectionDefaultWeb))
	if err != nil {
		t.Fatalf("default config refused: %v", err)
	}
	if got := defCfg.instances[0].storageMiB; got != storageSizeMiBDefault {
		t.Fatalf("default storageMiB = %d, want %d", got, storageSizeMiBDefault)
	}

	for _, tc := range []struct {
		raw  string
		want uint32
	}{
		{"1", 1},
		{"512", 512},
		{"1048576", 1048576},
	} {
		cfg, _, parseErr := parseContainerSections(containerSections(sectionWithFields(t, map[string]any{leafStorage: tc.raw})))
		if parseErr != nil {
			t.Fatalf("storage=%s refused unexpectedly: %v", tc.raw, parseErr)
		}
		if got := cfg.instances[0].storageMiB; got != tc.want {
			t.Errorf("storage=%s parsed as %d, want %d", tc.raw, got, tc.want)
		}
	}

	for _, tc := range []struct {
		raw     string
		problem string
	}{
		{"0", "0 is below 1"},
		{"1048577", "1048577 is above 1048576"},
	} {
		_, _, parseErr := parseContainerSections(containerSections(sectionWithFields(t, map[string]any{leafStorage: tc.raw})))
		refusal, isOper := errors.AsType[*opererr.Error](parseErr)
		if !isOper {
			t.Errorf("storage=%s answered %v, want *opererr.Error", tc.raw, parseErr)
			continue
		}
		if !strings.Contains(refusal.Problem(), tc.problem) {
			t.Errorf("storage=%s problem %q does not contain %q", tc.raw, refusal.Problem(), tc.problem)
		}
		if !strings.HasPrefix(refusal.Fix(), "set container instance web storage ") {
			t.Errorf("storage=%s fix %q does not target storage", tc.raw, refusal.Fix())
		}
	}

	resized, _, err := parseContainerSections(containerSections(sectionWithFields(t, map[string]any{leafStorage: "512"})))
	if err != nil {
		t.Fatalf("storage=512 refused: %v", err)
	}
	if instanceConfigEqual(&defCfg.instances[0], &resized.instances[0]) {
		t.Fatal("changing storage left instanceConfigEqual true (would skip re-resolve/restart)")
	}

	store := &fakeStore{}
	store.setAnswer(Absent{Reference: testImage, Reason: AbsentNeverFetched})
	library := &fakeLibrary{events: &eventLog{}}
	sup := newSupervisor(slogutil.DiscardLogger(), library, storeFactoryOf(store), nil)
	if err := sup.install(resized); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if _, err := sup.start(t.Context(), "web"); err != nil {
		t.Fatalf("start answered %v, want waiting-image with no error", err)
	}
	got := store.requested()
	if len(got) != 1 {
		t.Fatalf("store received %d resolves, want 1", len(got))
	}
	if got[0].StorageMebibytes != 512 {
		t.Errorf("ResolveRequest.StorageMebibytes = %d, want 512", got[0].StorageMebibytes)
	}
}

// TestNoCapSysResourceInContainerCapabilities verifies CAP_SYS_RESOURCE and
// sys-resource are absent from both defaultCapabilities and capabilityAddNames
// because CAP_SYS_RESOURCE bypasses hard ext4 project quota limits.
//
// VALIDATES: spec-container-8-capped-storage AC-5 (assumption A-3).
// PREVENTS: granting CAP_SYS_RESOURCE to a capped container and bypassing quotas.
func TestNoCapSysResourceInContainerCapabilities(t *testing.T) {
	if slices.Contains(defaultCapabilities, "CAP_SYS_RESOURCE") {
		t.Fatal("defaultCapabilities contains CAP_SYS_RESOURCE, which bypasses project quota hard limits")
	}
	if _, exists := capabilityAddNames["sys-resource"]; exists {
		t.Fatal("capabilityAddNames contains key sys-resource, which bypasses project quota hard limits")
	}
	for word, capName := range capabilityAddNames {
		if capName == "CAP_SYS_RESOURCE" {
			t.Fatalf("capabilityAddNames[%q] grants CAP_SYS_RESOURCE, which bypasses project quota hard limits", word)
		}
	}
}
