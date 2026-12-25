// Design: docs/architecture/appliance/gokrazy-build-pins.md
// Related: internal/appliance/cmd_build_test.go

package appliance

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	gokrazyHeartbeatPackage = "github.com/gokrazy/gokrazy/cmd/heartbeat"
	gusServerFlagName       = "gus_server"
	gusServerFlagWithDash   = "-gus_server"
)

type gokrazyHeartbeatConfig struct {
	PackageConfig map[string]struct {
		CommandLineFlags []string `json:"CommandLineFlags"`
		Environment      []string `json:"Environment"`
	} `json:"PackageConfig"`
}

func isGUSServerFlag(arg string) bool {
	trimmed := strings.TrimSpace(arg)
	switch {
	case strings.HasPrefix(trimmed, "--"):
		trimmed = trimmed[2:]
	case strings.HasPrefix(trimmed, "-"):
		trimmed = trimmed[1:]
	default:
		return false
	}
	if trimmed == gusServerFlagName {
		return true
	}
	return strings.HasPrefix(trimmed, gusServerFlagName+"=")
}

func checkHeartbeatHasNoServer(data []byte) error {
	var cfg gokrazyHeartbeatConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("parse gokrazy config: %w", err)
	}
	pkgCfg, ok := cfg.PackageConfig[gokrazyHeartbeatPackage]
	if !ok {
		return nil
	}
	for _, flag := range pkgCfg.CommandLineFlags {
		if isGUSServerFlag(flag) {
			return fmt.Errorf(
				"appliance heartbeat package %q sets %s (%q); remove it so heartbeat contacts no telemetry server",
				gokrazyHeartbeatPackage,
				gusServerFlagWithDash,
				flag,
			)
		}
	}
	for _, entry := range pkgCfg.Environment {
		if strings.Contains(strings.ToLower(entry), gusServerFlagName) {
			return fmt.Errorf(
				"appliance heartbeat package %q sets %s in Environment (%q); remove it so heartbeat contacts no telemetry server",
				gokrazyHeartbeatPackage,
				gusServerFlagWithDash,
				entry,
			)
		}
	}
	return nil
}

func withHeartbeatFlags(t *testing.T, base []byte, flags []string) []byte {
	t.Helper()
	var raw map[string]any
	if err := json.Unmarshal(base, &raw); err != nil {
		t.Fatalf("parse base gokrazy config: %v", err)
	}
	pkgConfig, ok := raw["PackageConfig"].(map[string]any)
	if !ok {
		pkgConfig = make(map[string]any)
		raw["PackageConfig"] = pkgConfig
	}
	pkgConfig[gokrazyHeartbeatPackage] = map[string]any{
		"CommandLineFlags": flags,
	}
	mutated, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal mutated gokrazy config: %v", err)
	}
	return mutated
}

// VALIDATES: spec-no-built-in-servers AC-23 — shipped appliance gokrazy configs
// pass no -gus_server flag to github.com/gokrazy/gokrazy/cmd/heartbeat, and
// adding -gus_server fails the guard and names the option.
// PREVENTS: accidentally enabling gokrazy's heartbeat telemetry client in an
// appliance image so it posts machine metadata to an external server at boot.
func TestApplianceHeartbeatHasNoServer(t *testing.T) {
	zeConfigPath := filepath.Join("..", "..", "deploy", "appliance", "ze", "config.json")
	zeData, err := os.ReadFile(zeConfigPath) //nolint:gosec // repo fixture
	if err != nil {
		t.Fatalf("read %s: %v", zeConfigPath, err)
	}
	if err := checkHeartbeatHasNoServer(zeData); err != nil {
		t.Fatalf("shipped %s failed heartbeat guard: %v", zeConfigPath, err)
	}

	dockerHostConfigPath := filepath.Join("..", "..", "deploy", "appliance", "docker-host", "config.json")
	dockerHostData, err := os.ReadFile(dockerHostConfigPath) //nolint:gosec // repo fixture
	if err != nil {
		t.Fatalf("read %s: %v", dockerHostConfigPath, err)
	}
	if err := checkHeartbeatHasNoServer(dockerHostData); err != nil {
		t.Fatalf("shipped %s failed heartbeat guard: %v", dockerHostConfigPath, err)
	}

	cases := []struct {
		name  string
		flags []string
	}{
		{
			name:  "separate flag and value",
			flags: []string{gusServerFlagWithDash, "https://gus.example.test"},
		},
		{
			name:  "equals form",
			flags: []string{gusServerFlagWithDash + "=https://gus.example.test"},
		},
		{
			name:  "double dash separate",
			flags: []string{"--" + gusServerFlagName, "https://gus.example.test"},
		},
		{
			name:  "double dash equals",
			flags: []string{"--" + gusServerFlagName + "=https://gus.example.test"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mutated := withHeartbeatFlags(t, zeData, tc.flags)
			err := checkHeartbeatHasNoServer(mutated)
			if err == nil {
				t.Fatalf("checkHeartbeatHasNoServer accepted flags %v, want refusal", tc.flags)
			}
			if !strings.Contains(err.Error(), gusServerFlagWithDash) {
				t.Fatalf("error %q does not name %s", err.Error(), gusServerFlagWithDash)
			}
		})
	}
}
