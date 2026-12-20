// Design: docs/architecture/container/runtime.md -- container health-check config parsing and validation
// Related: health_config.go -- parseHealthCheck, healthCheckEqual
// Related: config.go -- parseInstance, instanceConfigEqual

package container

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
)

// TestHealthCheckConfigParsesAndEnforcesRules validates AC-1 and AC-2: schema
// defaults, inclusive numeric bounds, command length and quoting grammar,
// timeout <= interval, and operator error fix commands.
func TestHealthCheckConfigParsesAndEnforcesRules(t *testing.T) {
	base, _, err := parseContainerSections(containerSections(sectionDefaultWeb))
	if err != nil {
		t.Fatalf("base config refused: %v", err)
	}
	if base.instances[0].healthCheck != nil {
		t.Fatalf("absent health-check parsed as %+v, want nil", base.instances[0].healthCheck)
	}

	// Minimal valid config with defaults.
	minimal := map[string]any{
		containerHealthCheck: map[string]any{
			leafHealthCommand: `/bin/probe "check now" | ok`,
		},
	}
	parsed, _, err := parseContainerSections(containerSections(sectionWithFields(t, minimal)))
	if err != nil {
		t.Fatalf("minimal health-check refused: %v", err)
	}
	hc := parsed.instances[0].healthCheck
	if hc == nil {
		t.Fatal("minimal health-check parsed as nil")
	}
	if hc.Command != `/bin/probe "check now" | ok` {
		t.Errorf("command = %q", hc.Command)
	}
	wantArgv := []string{"/bin/probe", "check now", "|", "ok"}
	if !slices.Equal(hc.Argv, wantArgv) {
		t.Errorf("argv = %v, want %v", hc.Argv, wantArgv)
	}
	if hc.IntervalSeconds != 30 || hc.interval() != 30*time.Second {
		t.Errorf("interval = %d (%v), want 30s", hc.IntervalSeconds, hc.interval())
	}
	if hc.TimeoutSeconds != 5 || hc.timeout() != 5*time.Second {
		t.Errorf("timeout = %d (%v), want 5s", hc.TimeoutSeconds, hc.timeout())
	}
	if hc.Retries != 3 {
		t.Errorf("retries = %d, want 3", hc.Retries)
	}
	if hc.HasStartPeriod {
		t.Errorf("HasStartPeriod = true, want false")
	}
	if d, ok := hc.startPeriod(); ok || d != 0 {
		t.Errorf("startPeriod() = (%v, %v), want (0, false)", d, ok)
	}

	// Boundary valid configs.
	validCases := []struct {
		name  string
		block map[string]any
		want  healthConfig
	}{
		{
			name: "min bounds",
			block: map[string]any{
				leafHealthCommand:  "p",
				leafHealthInterval: "1",
				leafHealthTimeout:  "1",
				leafHealthRetries:  "1",
				leafStartPeriod:    "1",
			},
			want: healthConfig{
				Command:            "p",
				IntervalSeconds:    1,
				TimeoutSeconds:     1,
				Retries:            1,
				StartPeriodSeconds: 1,
				HasStartPeriod:     true,
			},
		},
		{
			name: "max bounds with timeout equal interval",
			block: map[string]any{
				leafHealthCommand:  strings.Repeat("x", healthCommandLengthMax),
				leafHealthInterval: "3600",
				leafHealthTimeout:  "300",
				leafHealthRetries:  "20",
				leafStartPeriod:    "3600",
			},
			want: healthConfig{
				Command:            strings.Repeat("x", healthCommandLengthMax),
				IntervalSeconds:    3600,
				TimeoutSeconds:     300,
				Retries:            20,
				StartPeriodSeconds: 3600,
				HasStartPeriod:     true,
			},
		},
		{
			name: "timeout equal interval at 300",
			block: map[string]any{
				leafHealthCommand:  "/bin/true",
				leafHealthInterval: "300",
				leafHealthTimeout:  "300",
			},
			want: healthConfig{
				Command:         "/bin/true",
				IntervalSeconds: 300,
				TimeoutSeconds:  300,
				Retries:         3,
			},
		},
	}
	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, _, parseErr := parseContainerSections(containerSections(sectionWithFields(t, map[string]any{
				containerHealthCheck: tc.block,
			})))
			if parseErr != nil {
				t.Fatalf("unexpected refusal: %v", parseErr)
			}
			got := cfg.instances[0].healthCheck
			if got == nil {
				t.Fatal("healthCheck is nil")
			}
			if !healthCheckEqual(got, &tc.want) {
				t.Fatalf("got %+v, want %+v", *got, tc.want)
			}
		})
	}

	// Boundary and malformed invalid configs.
	invalidCases := []struct {
		name    string
		field   any
		wantFix string
	}{
		{
			name:    "non-object",
			field:   "true",
			wantFix: `set container instance web health-check command "PROGRAM"`,
		},
		{
			name:    "missing command",
			field:   map[string]any{leafHealthInterval: "10"},
			wantFix: `set container instance web health-check command "PROGRAM"`,
		},
		{
			name:    "empty command",
			field:   map[string]any{leafHealthCommand: ""},
			wantFix: `set container instance web health-check command "PROGRAM"`,
		},
		{
			name:    "whitespace command",
			field:   map[string]any{leafHealthCommand: "   "},
			wantFix: `set container instance web health-check command "PROGRAM"`,
		},
		{
			name:    "command too long",
			field:   map[string]any{leafHealthCommand: strings.Repeat("a", healthCommandLengthMax+1)},
			wantFix: `set container instance web health-check command "PROGRAM"`,
		},
		{
			name:    "unclosed quote",
			field:   map[string]any{leafHealthCommand: `echo "unclosed`},
			wantFix: `set container instance web health-check command "PROGRAM"`,
		},
		{
			name:    "interval zero",
			field:   map[string]any{leafHealthCommand: "/bin/true", leafHealthInterval: "0"},
			wantFix: "set container instance web health-check interval 30",
		},
		{
			name:    "interval too high",
			field:   map[string]any{leafHealthCommand: "/bin/true", leafHealthInterval: "3601"},
			wantFix: "set container instance web health-check interval 30",
		},
		{
			name:    "interval non-numeric",
			field:   map[string]any{leafHealthCommand: "/bin/true", leafHealthInterval: "abc"},
			wantFix: "set container instance web health-check interval 30",
		},
		{
			name:    "timeout zero",
			field:   map[string]any{leafHealthCommand: "/bin/true", leafHealthTimeout: "0"},
			wantFix: "set container instance web health-check timeout 5",
		},
		{
			name:    "timeout too high",
			field:   map[string]any{leafHealthCommand: "/bin/true", leafHealthTimeout: "301"},
			wantFix: "set container instance web health-check timeout 5",
		},
		{
			name:    "timeout exceeds interval",
			field:   map[string]any{leafHealthCommand: "/bin/true", leafHealthInterval: "5", leafHealthTimeout: "10"},
			wantFix: "set container instance web health-check timeout 5",
		},
		{
			name:    "retries zero",
			field:   map[string]any{leafHealthCommand: "/bin/true", leafHealthRetries: "0"},
			wantFix: "set container instance web health-check retries 3",
		},
		{
			name:    "retries too high",
			field:   map[string]any{leafHealthCommand: "/bin/true", leafHealthRetries: "21"},
			wantFix: "set container instance web health-check retries 3",
		},
		{
			name:    "start-period zero",
			field:   map[string]any{leafHealthCommand: "/bin/true", leafStartPeriod: "0"},
			wantFix: "set container instance web health-check start-period 30",
		},
		{
			name:    "start-period too high",
			field:   map[string]any{leafHealthCommand: "/bin/true", leafStartPeriod: "3601"},
			wantFix: "set container instance web health-check start-period 30",
		},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, parseErr := parseContainerSections(containerSections(sectionWithFields(t, map[string]any{
				containerHealthCheck: tc.field,
			})))
			refusal, isOper := errors.AsType[*opererr.Error](parseErr)
			if !isOper {
				t.Fatalf("got %v, want *opererr.Error", parseErr)
			}
			if refusal.Fix() != tc.wantFix {
				t.Errorf("fix = %q, want %q", refusal.Fix(), tc.wantFix)
			}
		})
	}
}

// TestHealthCheckEqualAndInstanceConfigEqual validates AC-9 and AC-10: editing
// or removing health-check leaves instanceConfigEqual true (no container
// restart), while healthCheckEqual detects every leaf and presence change.
func TestHealthCheckEqualAndInstanceConfigEqual(t *testing.T) {
	base, _, err := parseContainerSections(containerSections(sectionDefaultWeb))
	if err != nil {
		t.Fatalf("base config refused: %v", err)
	}
	withHC, _, err := parseContainerSections(containerSections(sectionWithFields(t, map[string]any{
		containerHealthCheck: map[string]any{
			leafHealthCommand:  "/bin/true",
			leafHealthInterval: "30",
			leafHealthTimeout:  "5",
			leafHealthRetries:  "3",
			leafStartPeriod:    "10",
		},
	})))
	if err != nil {
		t.Fatalf("health-check config refused: %v", err)
	}

	if !instanceConfigEqual(&base.instances[0], &withHC.instances[0]) {
		t.Fatal("adding health-check made instanceConfigEqual return false")
	}
	if healthCheckEqual(base.instances[0].healthCheck, withHC.instances[0].healthCheck) {
		t.Fatal("healthCheckEqual treated nil and non-nil as equal")
	}
	if !healthCheckEqual(nil, nil) {
		t.Fatal("healthCheckEqual(nil, nil) = false, want true")
	}

	orig := withHC.instances[0].healthCheck
	if !healthCheckEqual(orig, orig) {
		t.Fatal("healthCheckEqual returned false for identical config")
	}

	mutations := []struct {
		name string
		edit func(*healthConfig)
	}{
		{name: "command", edit: func(c *healthConfig) { c.Command = "/bin/false" }},
		{name: "interval", edit: func(c *healthConfig) { c.IntervalSeconds = 15 }},
		{name: "timeout", edit: func(c *healthConfig) { c.TimeoutSeconds = 2 }},
		{name: "retries", edit: func(c *healthConfig) { c.Retries = 5 }},
		{name: "start-period-value", edit: func(c *healthConfig) { c.StartPeriodSeconds = 20 }},
		{name: "start-period-absent", edit: func(c *healthConfig) { c.HasStartPeriod = false; c.StartPeriodSeconds = 0 }},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			copyHC := *orig
			tc.edit(&copyHC)
			if healthCheckEqual(orig, &copyHC) {
				t.Errorf("healthCheckEqual missed change to %s", tc.name)
			}
			otherInst := withHC.instances[0]
			otherInst.healthCheck = &copyHC
			if !instanceConfigEqual(&withHC.instances[0], &otherInst) {
				t.Errorf("changing %s made instanceConfigEqual return false", tc.name)
			}
		})
	}
}

// TestHealthCheckRefusesTraceCapableContainer validates AC-2 and R-3: health
// checks are refused on containers granting CAP_SYS_PTRACE or all capabilities
// under entry design A1, while capability-drop: all remains permitted.
func TestHealthCheckRefusesTraceCapableContainer(t *testing.T) {
	raw := map[string]any{leafHealthCommand: "/bin/true"}
	cases := []struct {
		name      string
		grants    instanceGrants
		wantErr   bool
		wantToken string
	}{
		{
			name:      "ptrace",
			grants:    instanceGrants{capabilities: []string{capSysPtrace}},
			wantErr:   true,
			wantToken: capSysPtrace,
		},
		{
			name:      "all",
			grants:    instanceGrants{capabilities: []string{wordCapAll}},
			wantErr:   true,
			wantToken: wordAll,
		},
		{
			name:      "CAP_ALL",
			grants:    instanceGrants{capabilities: []string{"CAP_ALL"}},
			wantErr:   true,
			wantToken: wordAll,
		},
		{
			name:    "drop-all-only",
			grants:  instanceGrants{capabilityDropAll: true},
			wantErr: false,
		},
		{
			name:    "default-caps",
			grants:  instanceGrants{},
			wantErr: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseHealthCheck("web", raw, &tc.grants)
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("unexpected refusal: %v", err)
				}
				return
			}
			refusal, isOper := errors.AsType[*opererr.Error](err)
			if !isOper {
				t.Fatalf("got %v, want *opererr.Error", err)
			}
			msg := refusal.Error()
			if !strings.Contains(msg, tc.wantToken) {
				t.Errorf("error %q missing capability token %q", msg, tc.wantToken)
			}
			if !strings.Contains(msg, "A1") {
				t.Errorf("error %q missing A1 rationale", msg)
			}
			if !strings.Contains(refusal.Fix(), "delete container instance web capability") {
				t.Errorf("fix %q missing capability removal command", refusal.Fix())
			}
		})
	}
}
