package appliance

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/env"
)

func TestConfigDefaults(t *testing.T) {
	cfg := DefaultConfig("lab")

	if cfg.Identity.Name != "lab" {
		t.Errorf("name = %q, want lab", cfg.Identity.Name)
	}
	if cfg.Identity.Hostname != "lab" {
		t.Errorf("hostname = %q, want lab", cfg.Identity.Hostname)
	}
	if cfg.Credentials.Username != "admin" {
		t.Errorf("username = %q, want admin", cfg.Credentials.Username)
	}
	if !cfg.Credentials.AdminEnabled {
		t.Error("admin-enabled should default to true")
	}
	if cfg.SSH.Host != "0.0.0.0" {
		t.Errorf("ssh.host = %q, want 0.0.0.0", cfg.SSH.Host)
	}
	if cfg.SSH.Port != "22" {
		t.Errorf("ssh.port = %q, want 22", cfg.SSH.Port)
	}
	if !cfg.Web.Enabled {
		t.Error("web.enabled should default to true")
	}
	if cfg.Web.Port != "8080" {
		t.Errorf("web.port = %q, want 8080", cfg.Web.Port)
	}
	if cfg.TLS.ValidityYears != 10 {
		t.Errorf("tls.validity-years = %d, want 10", cfg.TLS.ValidityYears)
	}
	if cfg.Image.Arch != "amd64" {
		t.Errorf("image.arch = %q, want amd64", cfg.Image.Arch)
	}
	if cfg.Image.SizeBytes != 2*1024*1024*1024 {
		t.Errorf("image.size-bytes = %d, want 2G", cfg.Image.SizeBytes)
	}
	if cfg.Managed {
		t.Error("managed should default to false")
	}
	if cfg.Device.UpdatePort != 443 {
		t.Errorf("device.update-port = %d, want 443", cfg.Device.UpdatePort)
	}
	if cfg.QEMU.SSHPort != 2222 {
		t.Errorf("qemu.ssh-port = %d, want 2222", cfg.QEMU.SSHPort)
	}
}

func TestConfigMarshalRoundtrip(t *testing.T) {
	original := DefaultConfig("edge-01")
	original.Managed = true
	original.ConfigBase = "../_shared/ze.conf"
	original.Credentials.SSHAuthorizedKeys = []string{"ssh-ed25519 AAAA... test@host"}
	original.Device.Address = "10.0.100.1"

	data, err := json.Marshal(&original)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var restored applianceConfig
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if restored.Identity.Name != original.Identity.Name {
		t.Errorf("name roundtrip: got %q, want %q", restored.Identity.Name, original.Identity.Name)
	}
	if restored.Managed != original.Managed {
		t.Errorf("managed roundtrip: got %v, want %v", restored.Managed, original.Managed)
	}
	if restored.ConfigBase != original.ConfigBase {
		t.Errorf("config-base roundtrip: got %q, want %q", restored.ConfigBase, original.ConfigBase)
	}
	if len(restored.Credentials.SSHAuthorizedKeys) != 1 {
		t.Fatalf("ssh-authorized-keys length: got %d, want 1", len(restored.Credentials.SSHAuthorizedKeys))
	}
	if restored.Credentials.SSHAuthorizedKeys[0] != original.Credentials.SSHAuthorizedKeys[0] {
		t.Errorf("ssh-authorized-keys[0] roundtrip mismatch")
	}
	if restored.Device.Address != "10.0.100.1" {
		t.Errorf("device.address roundtrip: got %q, want 10.0.100.1", restored.Device.Address)
	}
	if restored.TLS.ValidityYears != 10 {
		t.Errorf("tls.validity-years roundtrip: got %d, want 10", restored.TLS.ValidityYears)
	}
}

func TestConfigValidation(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(*applianceConfig)
		wantErr string
	}{
		{
			name:   "valid defaults",
			modify: func(_ *applianceConfig) {},
		},
		{
			name:    "empty name",
			modify:  func(c *applianceConfig) { c.Identity.Name = "" },
			wantErr: "identity.name is required",
		},
		{
			name:    "name with path traversal",
			modify:  func(c *applianceConfig) { c.Identity.Name = "../evil" },
			wantErr: "identity.name",
		},
		{
			name:    "name with slash",
			modify:  func(c *applianceConfig) { c.Identity.Name = "foo/bar" },
			wantErr: "identity.name",
		},
		{
			name:    "port zero",
			modify:  func(c *applianceConfig) { c.SSH.Port = "0" },
			wantErr: "ssh.port 0: must be 1-65535",
		},
		{
			name:    "port too high",
			modify:  func(c *applianceConfig) { c.SSH.Port = "65536" },
			wantErr: "ssh.port 65536: must be 1-65535",
		},
		{
			name:    "port last valid",
			modify:  func(c *applianceConfig) { c.SSH.Port = "65535" },
			wantErr: "",
		},
		{
			name:    "port not a number",
			modify:  func(c *applianceConfig) { c.SSH.Port = "abc" },
			wantErr: "not a valid port number",
		},
		{
			name:    "image too small",
			modify:  func(c *applianceConfig) { c.Image.SizeBytes = 536870911 },
			wantErr: "minimum is",
		},
		{
			name:    "image at minimum",
			modify:  func(c *applianceConfig) { c.Image.SizeBytes = 512 * 1024 * 1024 },
			wantErr: "",
		},
		{
			name:    "validity zero",
			modify:  func(c *applianceConfig) { c.TLS.ValidityYears = 0 },
			wantErr: "minimum is 1",
		},
		{
			name:    "validity too high",
			modify:  func(c *applianceConfig) { c.TLS.ValidityYears = 26 },
			wantErr: "maximum is 25",
		},
		{
			name:    "bad arch",
			modify:  func(c *applianceConfig) { c.Image.Arch = "mips" },
			wantErr: "names an architecture Ze builds no kernel for: Ze builds kernels for amd64 and arm64 only",
		},
		{
			name:   "arm64 valid",
			modify: func(c *applianceConfig) { c.Image.Arch = "arm64" },
		},
		{
			name:   "kernel profile qemu valid",
			modify: func(c *applianceConfig) { c.Image.KernelProfile = defaultKernelProfile },
		},
		{
			name:   "kernel profile hardware valid",
			modify: func(c *applianceConfig) { c.Image.KernelProfile = "hardware" },
		},
		{
			name:   "kernel profile hardware-kms valid",
			modify: func(c *applianceConfig) { c.Image.KernelProfile = hardwareKMSProfile },
		},
		{
			name:   "kernel profile empty valid",
			modify: func(c *applianceConfig) { c.Image.KernelProfile = "" },
		},
		{
			name:   "kernel profile custom token valid",
			modify: func(c *applianceConfig) { c.Image.KernelProfile = "bare-metal" },
		},
		{
			name:    "kernel profile invalid",
			modify:  func(c *applianceConfig) { c.Image.KernelProfile = "../bad" },
			wantErr: "must match",
		},
		{
			name:    "qemu port below 1024",
			modify:  func(c *applianceConfig) { c.QEMU.SSHPort = 1023 },
			wantErr: "must be 1024-65535",
		},
		{
			name:   "name at max length",
			modify: func(c *applianceConfig) { c.Identity.Name = strings.Repeat("a", maxNameLen) },
		},
		{
			name:    "name exceeds max length",
			modify:  func(c *applianceConfig) { c.Identity.Name = strings.Repeat("a", maxNameLen+1) },
			wantErr: "maximum length",
		},
		// config-base path validation deferred to assemble time (needs resolved appliance dir)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DefaultConfig("test")
			tt.modify(&cfg)
			err := cfg.Validate()

			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}
			if got := err.Error(); !contains(got, tt.wantErr) {
				t.Errorf("error = %q, want containing %q", got, tt.wantErr)
			}
		})
	}
}

// TestParseByteSize verifies the byte-size string parser: unit multipliers
// (1024-based), case-insensitivity, required unit suffix, and rejection of bad
// input.
func TestParseByteSize(t *testing.T) {
	ok := []struct {
		in   string
		want int64
	}{
		{"10b", 10},
		{"1kb", 1024},
		{"2mb", 2 * 1024 * 1024},
		{"1gb", 1024 * 1024 * 1024},
		{"1tb", 1024 * 1024 * 1024 * 1024},
		{"8gb", 8 * 1024 * 1024 * 1024},
		{"1GB", 1024 * 1024 * 1024}, // case-insensitive
		{"  512mb  ", 512 * 1024 * 1024},
		{"0b", 0},
	}
	for _, tc := range ok {
		got, err := parseByteSize(tc.in)
		if err != nil {
			t.Errorf("parseByteSize(%q): unexpected error %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("parseByteSize(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}

	bad := []string{"10", "8g", "abc", "-5mb", "", "mb", "1.5gb"}
	for _, in := range bad {
		if _, err := parseByteSize(in); err == nil {
			t.Errorf("parseByteSize(%q): expected an error", in)
		}
	}
}

// TestHugepageConfigValidate covers AC-4/AC-7: image.hugepages ({size,page-size}
// byte-size strings) and image.memory (byte-size string) bounds, including the
// 512 GiB ceiling and the 50%-of-memory cap.
func TestHugepageConfigValidate(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(*applianceConfig)
		wantErr string
	}{
		{
			name:   "no hugepages (default) valid",
			modify: func(_ *applianceConfig) {},
		},
		{
			name:   "1gb of 2mb pages valid",
			modify: func(c *applianceConfig) { c.Image.Hugepages = &Hugepages{Size: "1gb", PageSize: "2mb"} },
		},
		{
			name:   "one 2mb page valid",
			modify: func(c *applianceConfig) { c.Image.Hugepages = &Hugepages{Size: "2mb", PageSize: "2mb"} },
		},
		{
			name:    "size below one page rejected",
			modify:  func(c *applianceConfig) { c.Image.Hugepages = &Hugepages{Size: "1mb", PageSize: "2mb"} },
			wantErr: "at least one",
		},
		{
			name:    "size not a whole multiple of page-size rejected",
			modify:  func(c *applianceConfig) { c.Image.Hugepages = &Hugepages{Size: "3mb", PageSize: "2mb"} },
			wantErr: "whole multiple",
		},
		{
			name:    "bad page-size rejected",
			modify:  func(c *applianceConfig) { c.Image.Hugepages = &Hugepages{Size: "1gb", PageSize: "4mb"} },
			wantErr: "must be 2mb or 1gb",
		},
		{
			name:    "size missing unit rejected",
			modify:  func(c *applianceConfig) { c.Image.Hugepages = &Hugepages{Size: "1g", PageSize: "2mb"} },
			wantErr: "must end in b, kb, mb, gb, or tb",
		},
		{
			name:   "2mb pages at the 512 GiB ceiling valid",
			modify: func(c *applianceConfig) { c.Image.Hugepages = &Hugepages{Size: "512gb", PageSize: "2mb"} },
		},
		{
			name:    "1gb pages one past the ceiling rejected",
			modify:  func(c *applianceConfig) { c.Image.Hugepages = &Hugepages{Size: "513gb", PageSize: "1gb"} },
			wantErr: "512 GiB",
		},
		{
			name: "reservation at exactly 50% of memory valid",
			modify: func(c *applianceConfig) {
				c.Image.Memory = "8gb"
				c.Image.Hugepages = &Hugepages{Size: "4gb", PageSize: "2mb"} // 4gb == 50%
			},
		},
		{
			name: "reservation over 50% of memory rejected",
			modify: func(c *applianceConfig) {
				c.Image.Memory = "8gb"
				c.Image.Hugepages = &Hugepages{Size: "6gb", PageSize: "2mb"} // > 4gb
			},
			wantErr: "50% of image.memory",
		},
		{
			name:    "memory below minimum rejected",
			modify:  func(c *applianceConfig) { c.Image.Memory = "1mb" },
			wantErr: "minimum is 256mb",
		},
		{
			name:   "memory at minimum valid",
			modify: func(c *applianceConfig) { c.Image.Memory = "256mb" },
		},
		{
			name:   "memory at maximum valid",
			modify: func(c *applianceConfig) { c.Image.Memory = "1tb" },
		},
		{
			name:    "memory above maximum rejected",
			modify:  func(c *applianceConfig) { c.Image.Memory = "2tb" },
			wantErr: "maximum is 1tb",
		},
		{
			name:    "memory missing unit rejected",
			modify:  func(c *applianceConfig) { c.Image.Memory = "8g" },
			wantErr: "must end in b, kb, mb, gb, or tb",
		},
		{
			name: "per-node hugepages valid",
			modify: func(c *applianceConfig) {
				c.Image.Memory = "8gb"
				c.Image.Hugepages = &Hugepages{PageSize: "2mb", Nodes: map[string]string{"0": "2gb", "1": "2gb"}}
			},
		},
		{
			name: "per-node hugepages mutually exclusive with size",
			modify: func(c *applianceConfig) {
				c.Image.Hugepages = &Hugepages{Size: "2gb", PageSize: "2mb", Nodes: map[string]string{"0": "1gb", "1": "1gb"}}
			},
			wantErr: "cannot set both size and nodes",
		},
		{
			name: "per-node hugepages invalid page-size rejected",
			modify: func(c *applianceConfig) {
				c.Image.Hugepages = &Hugepages{PageSize: "4mb", Nodes: map[string]string{"0": "1gb"}}
			},
			wantErr: "must be 2mb or 1gb",
		},
		{
			name: "per-node hugepages negative node id rejected",
			modify: func(c *applianceConfig) {
				c.Image.Hugepages = &Hugepages{PageSize: "2mb", Nodes: map[string]string{"-1": "1gb"}}
			},
			wantErr: "non-negative base-10 integer",
		},
		{
			name: "per-node hugepages empty node id rejected",
			modify: func(c *applianceConfig) {
				c.Image.Hugepages = &Hugepages{PageSize: "2mb", Nodes: map[string]string{"": "1gb"}}
			},
			wantErr: "must not be empty",
		},
		{
			name: "per-node hugepages leading zero node id rejected",
			modify: func(c *applianceConfig) {
				c.Image.Hugepages = &Hugepages{PageSize: "2mb", Nodes: map[string]string{"01": "1gb"}}
			},
			wantErr: "leading zeros",
		},
		{
			name: "per-node hugepages zero size rejected",
			modify: func(c *applianceConfig) {
				c.Image.Hugepages = &Hugepages{PageSize: "2mb", Nodes: map[string]string{"0": "0mb"}}
			},
			wantErr: "at least one",
		},
		{
			name: "per-node hugepages unaligned size rejected",
			modify: func(c *applianceConfig) {
				c.Image.Hugepages = &Hugepages{PageSize: "2mb", Nodes: map[string]string{"0": "3mb"}}
			},
			wantErr: "whole multiple",
		},
		{
			name: "per-node hugepages sum at 512 GiB ceiling valid",
			modify: func(c *applianceConfig) {
				c.Image.Hugepages = &Hugepages{PageSize: "1gb", Nodes: map[string]string{"0": "256gb", "1": "256gb"}}
			},
		},
		{
			name: "per-node hugepages sum above 512 GiB ceiling rejected",
			modify: func(c *applianceConfig) {
				c.Image.Hugepages = &Hugepages{PageSize: "1gb", Nodes: map[string]string{"0": "256gb", "1": "257gb"}}
			},
			wantErr: "512 GiB",
		},
		{
			name: "per-node hugepages sum overflow rejected safely",
			modify: func(c *applianceConfig) {
				c.Image.Hugepages = &Hugepages{PageSize: "1gb", Nodes: map[string]string{"0": "1000tb", "1": "1000tb"}}
			},
			wantErr: "512 GiB",
		},
		{
			name: "per-node hugepages sum over 50% of memory rejected",
			modify: func(c *applianceConfig) {
				c.Image.Memory = "8gb"
				c.Image.Hugepages = &Hugepages{PageSize: "2mb", Nodes: map[string]string{"0": "2gb", "1": "4gb"}}
			},
			wantErr: "50% of image.memory",
		},
		{
			name: "hugepages with neither size nor nodes rejected",
			modify: func(c *applianceConfig) {
				c.Image.Hugepages = &Hugepages{PageSize: "2mb"}
			},
			wantErr: "must end in b, kb, mb, gb, or tb",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DefaultConfig("test")
			tt.modify(&cfg)
			err := cfg.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}
			if got := err.Error(); !contains(got, tt.wantErr) {
				t.Errorf("error = %q, want containing %q", got, tt.wantErr)
			}
		})
	}
}

func TestLoadSaveRoundtrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "appliance.json")

	original := DefaultConfig("roundtrip")
	original.Managed = true

	if err := saveConfig(path, &original); err != nil {
		t.Fatalf("save: %v", err)
	}

	loaded, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if loaded.Identity.Name != "roundtrip" {
		t.Errorf("name = %q, want roundtrip", loaded.Identity.Name)
	}
	if !loaded.Managed {
		t.Error("managed should be true after roundtrip")
	}
}

func TestLoadConfigMissing(t *testing.T) {
	_, err := LoadConfig("/nonexistent/appliance.json")
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestLoadConfigInvalidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(path, []byte("{invalid"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadConfig(path)
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestLoadConfigRejectsUnknownFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "appliance.json")
	data := []byte(`{"identity":{"name":"test","hostname":"test"},"kernel-profile":"hardware"}`)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadConfig(path)
	if err == nil {
		t.Fatal("expected error for unknown top-level field kernel-profile")
	}
	if !strings.Contains(err.Error(), "kernel-profile") {
		t.Errorf("error should mention the unknown field, got: %v", err)
	}
}

func contains(s, substr string) bool {
	return strings.Contains(s, substr)
}

// enterModelBuildTree makes a source tree the working directory, with an empty
// model directory and the installer kernel profiles testrig, qemu and hardware,
// and gives the test an empty base directory and an empty kernel cache. A kernel
// or image build fails the test.
func enterModelBuildTree(t *testing.T) {
	t.Helper()
	enterModelTree(t)
	writeInstallerKernelRegistry(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Cleanup(env.ResetCache) // Runs after the variables are restored.
	t.Setenv("ZE_APPLIANCE_SSH_PASSWORD", "test-password")
	env.ResetCache()

	oldBase, oldGok := baseDir, gokBuildFn
	baseDir = t.TempDir()
	gokBuildFn = func([]string) error { t.Error("an image build started"); return nil }
	t.Cleanup(func() { baseDir, gokBuildFn = oldBase, oldGok })
	setTestKernelBuild(t, func(kernelBuildSpec) error {
		t.Error("a kernel build started")
		return errors.New("no kernel build in this test")
	})
}

// runAppliance runs `appliance --dir <the test's base directory>` with args.
func runAppliance(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return captureCommand(t, func() int { return Run(append([]string{"--dir", baseDir}, args...)) })
}

// cacheInstallerKernel puts a kernel of profile in the cache, for both
// architectures, and answers the path of the amd64 one.
func cacheInstallerKernel(t *testing.T, profile string) string {
	t.Helper()
	var amd64 string
	for _, arch := range []string{archARM64, archAMD64} {
		amd64 = kernelCachePath(defaultKernelVersion, mustKernelCacheVariant(t, arch, profile))
		if err := os.MkdirAll(filepath.Dir(amd64), 0o755); err != nil {
			t.Fatal(err)
		}
		writeIsoTestKernelAny(t, amd64)
	}
	return amd64
}

// writeConfigJSON writes the default config of lab to path, with the keys of
// image set to the values given. A nil value leaves the key out.
func writeConfigJSON(t *testing.T, path string, image map[string]any) {
	t.Helper()
	cfg := DefaultConfig("lab")
	data, err := json.Marshal(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	var whole map[string]any
	if err := json.Unmarshal(data, &whole); err != nil {
		t.Fatal(err)
	}
	stated, isObject := whole["image"].(map[string]any)
	if !isObject {
		t.Fatal("the config holds no image object")
	}
	for key, value := range image {
		if value == nil {
			delete(stated, key)
			continue
		}
		stated[key] = value
	}
	data, err = json.MarshalIndent(whole, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// readTree answers the content of each file under dir. An absent dir holds none.
func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return files
	}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		files[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func requireNoAppliance(t *testing.T, name string) {
	t.Helper()
	if _, err := os.Stat(AppliancePath(baseDir, name)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the refusal left an appliance directory for %s (%v)", name, err)
	}
}

// modelReader is a command that reads image.model from the config of lab.
type modelReader struct {
	name string
	// prepare gives the command what it needs beside the config and a kernel.
	prepare func(t *testing.T)
	// passed is a text the command prints once it is past the config.
	passed string
	// plainRefusal is what the command prints for refusal, one of Validate that
	// is not about a model, of the config at path.
	plainRefusal func(path, refusal string) string
}

var modelReaders = []modelReader{
	{
		name: "build", prepare: func(*testing.T) {},
		// The scratch tree is no Go checkout, so the next check stops the build.
		passed:       "gokrazy module cache not found",
		plainRefusal: func(path, refusal string) string { return "error: " + path + ": " + refusal + "\n" },
	},
	{
		name: "kernel", prepare: func(*testing.T) {},
		passed: "kernel ready: ",
		plainRefusal: func(path, refusal string) string {
			return `error: appliance "lab" config ` + path + ": " + refusal + "\n"
		},
	},
	{
		name: "iso", prepare: prepareISO, passed: "iso ready: ",
		plainRefusal: func(path, refusal string) string {
			return "cannot build installer ISO for appliance \"lab\"\n" +
				"Correct the image, filesystem, or builder failure reported above; check this appliance's prerequisites before retrying the ISO build: " +
				path + ": " + refusal + "\n" +
				"fix: ./bin/ze-host appliance --dir " + baseDir + " iso --check lab\n"
		},
	},
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-4 -- Validate compares
// image.arch with the model before it checks the value on its own.
// PREVENTS: advice to set this host's architecture for a box whose model states
// another one.
func TestValidateRefusesArchAgainstModel(t *testing.T) {
	const hostAdvice = " names an architecture Ze builds no kernel for: Ze builds kernels for amd64 and arm64 only, " +
		"each on a host of its own arch; set this host's arch in the appliance's config file:\n\"image\": {\"arch\": \""
	enterModelTree(t)
	writeModelFile(t, "basalt-9", modelBody(archARM64, ""))
	validate := func(t *testing.T, model, arch any) error {
		t.Helper()
		path := filepath.Join(t.TempDir(), configFileName)
		writeConfigJSON(t, path, map[string]any{"model": model, "arch": arch})
		cfg, err := LoadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		return cfg.Validate()
	}

	differs := []struct {
		name string
		arch any
		want string
	}{
		{"the other architecture", archAMD64, archAMD64},
		{"missing", nil, ""},
		{"empty", "", ""},
		{"unsupported", "riscv64", "riscv64"},
	}
	for _, tt := range differs {
		t.Run("model against "+tt.name, func(t *testing.T) {
			err := validate(t, "basalt-9", tt.arch)
			failure, isModel := errors.AsType[*modelFailure](err)
			if !isModel {
				t.Fatalf("Validate = %v, want a model failure", err)
			}
			if failure.kind != modelArchDiffers {
				t.Errorf("kind = %d, want modelArchDiffers", failure.kind)
			}
			if failure.model != "basalt-9" || failure.arch != tt.want || failure.modelArch != archARM64 {
				t.Errorf("failure = %+v, want basalt-9 with %q against arm64", failure, tt.want)
			}
		})
	}

	accepted := []struct {
		name        string
		model, arch any
	}{
		{"model agrees", "basalt-9", archARM64},
		{"generic with amd64", genericModelName, archAMD64},
		{"generic with arm64", genericModelName, archARM64},
		{"no model with arm64", nil, archARM64},
	}
	for _, tt := range accepted {
		t.Run(tt.name, func(t *testing.T) {
			if err := validate(t, tt.model, tt.arch); err != nil {
				t.Errorf("Validate = %v, want nil", err)
			}
		})
	}

	for _, model := range []any{nil, genericModelName} {
		for _, arch := range []any{nil, "riscv64"} {
			quoted := `""`
			if arch != nil {
				quoted = `"riscv64"`
			}
			t.Run("generic keeps the advice", func(t *testing.T) {
				want := "image.arch " + quoted + hostAdvice + runtime.GOARCH + "\"}"
				if err := validate(t, model, arch); err == nil || err.Error() != want {
					t.Errorf("Validate with model %v = %v, want %q", model, err, want)
				}
			})
		}
	}
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-3 -- a config that names a
// model whose file was renamed is refused with the known names, nothing is
// built, and a name that breaks the rule reaches no path.
// PREVENTS: a build that falls back to generic for a model it does not know.
func TestValidateRefusesAnUnknownModel(t *testing.T) {
	enterModelBuildTree(t)
	writeModelFile(t, "basalt-9", modelBody(archAMD64, ""))
	if code, _, stderr := runAppliance(t, "init", "--model", "basalt-9", "lab"); code != exitOK {
		t.Fatalf("init = %d\n%s", code, stderr)
	}
	if err := os.Rename(modelPath("basalt-9"), modelPath("quartz-2")); err != nil {
		t.Fatal(err)
	}
	path := ConfigPath(baseDir, "lab")

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	failure, isModel := errors.AsType[*modelFailure](cfg.Validate())
	if !isModel {
		t.Fatal("Validate answered no model failure")
	}
	if failure.kind != modelUnknown || failure.model != "basalt-9" {
		t.Errorf("failure = %+v, want basalt-9 unknown", failure)
	}
	if want := []string{genericModelName, "quartz-2"}; !slices.Equal(failure.known, want) {
		t.Errorf("known = %q, want %q", failure.known, want)
	}
	if _, err := cfg.installerKernelProfile(); err == nil {
		t.Error("the profile of an unknown model was answered")
	}

	for _, reader := range modelReaders {
		t.Run(reader.name, func(t *testing.T) {
			reader.prepare(t)
			before := readTree(t, baseDir)
			code, stdout, stderr := runAppliance(t, reader.name, "lab")
			if code != exitError {
				t.Errorf("%s = %d, want %d", reader.name, code, exitError)
			}
			requireModelError(t, stderr, modelListFix, path+": image.model: ", "Unknown hardware model basalt-9",
				"nothing is built for this appliance", "The known models are generic, quartz-2",
				"Set image.model in that file", "remove the field for generic")
			if strings.Contains(stdout+stderr, "iso --check") {
				t.Errorf("the refusal sends the operator to iso --check:\n%s", stderr)
			}
			if !maps.Equal(before, readTree(t, baseDir)) {
				t.Error("the refusal changed the appliance")
			}
		})
	}

	t.Run("a path as the name", func(t *testing.T) {
		// A path built from the name would reach this well-formed model.
		if err := os.WriteFile(filepath.Join(modelDir, "..", "x.model"), []byte(modelBody(archAMD64, "")), 0o644); err != nil {
			t.Fatal(err)
		}
		code, _, stderr := runAppliance(t, "init", "--model", "../x", "other")
		if code != exitError {
			t.Errorf("init = %d, want %d", code, exitError)
		}
		requireModelError(t, stderr, modelListFix, `Unknown hardware model "../x"`, "no appliance is created")
		requireNoAppliance(t, "other")
	})
}

// modelBreakage is one way the model of a config can fail its command.
type modelBreakage struct {
	name string
	// image are the keys of image the config of the appliance states.
	image map[string]any
	// breakIt spoils the tree, whose one model, basalt-9, is an arm64 box.
	breakIt func(t *testing.T)
	// says is what the refusal holds, and never what it does not.
	says  []string
	never string
	// fix is the last line, for the config at path and the command typed.
	fix func(path, command string) string
	// byFile says that only a config file can meet this failure.
	byFile bool
}

func modelBreakages() []modelBreakage {
	listFix := func(string, string) string { return modelListFix }
	setArch := func(path, _ string) string { return `fix: set image.arch to "arm64" in ` + path }
	stated := map[string]any{"model": "basalt-9", "arch": archARM64}
	return []modelBreakage{
		{
			name: "another architecture", image: map[string]any{"model": "basalt-9", "arch": archAMD64},
			breakIt: func(*testing.T) {}, byFile: true, fix: setArch,
			says:  []string{"image.arch", `The architecture is "amd64"`, `hardware model basalt-9 has "arm64"`, "would not start on the box", "name another model"},
			never: "Ze builds no kernel for",
		},
		{
			name: "no directory", image: stated,
			breakIt: func(t *testing.T) {
				t.Helper()
				if err := os.RemoveAll(modelDir); err != nil {
					t.Fatal(err)
				}
			},
			says: []string{modelDir + " was not found", "the facts of basalt-9", "Ze source tree"}, never: "nknown",
			fix: func(_, command string) string { return "fix: " + command },
		},
		{
			name: "malformed file", image: stated,
			breakIt: func(t *testing.T) { t.Helper(); writeModelFile(t, "basalt-9", modelBody(archARM64, `"paint": "red"`)) },
			says:    []string{"basalt-9.model", `key "paint"`, "Accepted: "}, never: "nknown", fix: listFix,
		},
		{
			name: "unreadable directory", image: stated,
			breakIt: func(t *testing.T) {
				t.Helper()
				if err := os.RemoveAll(modelDir); err != nil {
					t.Fatal(err)
				}
				writeIsoTestFile(t, modelDir, "not a directory")
			},
			says: []string{"Cannot read the hardware model directory " + modelDir}, never: "not found", fix: listFix,
		},
	}
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-4, AC-16, AC-31, AC-32 --
// each failure of a model, at each command that reads it, exits non-zero with
// its own text, the config file and its exact last line, and changes nothing.
// PREVENTS: one command that prints a failure without the file to edit, and a
// malformed or unreachable model called unknown.
func TestModelRefusalsOfEachCommand(t *testing.T) {
	arm64Box := modelBody(archARM64, "")
	missingArch := modelBreakages()[0]
	missingArch.name = "missing architecture"
	missingArch.image = map[string]any{"model": "basalt-9", "arch": nil}
	missingArch.says = []string{"image.arch", "The architecture is not set", `hardware model basalt-9 has "arm64"`, "would not start on the box"}

	for _, broken := range append(modelBreakages(), missingArch) {
		for _, reader := range modelReaders {
			t.Run(reader.name+" with "+broken.name, func(t *testing.T) {
				enterModelBuildTree(t)
				writeModelFile(t, "basalt-9", arm64Box)
				cacheInstallerKernel(t, defaultKernelProfile)
				path := ConfigPath(baseDir, "lab")
				writeConfigJSON(t, path, broken.image)
				reader.prepare(t)
				broken.breakIt(t)
				before := readTree(t, baseDir)

				code, stdout, stderr := runAppliance(t, reader.name, "lab")
				if code != exitError {
					t.Errorf("%s = %d, want %d", reader.name, code, exitError)
				}
				command := "./bin/ze-host appliance --dir " + baseDir + " " + reader.name + " lab"
				requireModelError(t, stderr, broken.fix(path, command), append(broken.says, path+": image.")...)
				if strings.Contains(stderr, broken.never) {
					t.Errorf("stderr holds %q:\n%s", broken.never, stderr)
				}
				if strings.Contains(stdout+stderr, reader.passed) {
					t.Errorf("%s went on after the refusal:\n%s%s", reader.name, stdout, stderr)
				}
				if !maps.Equal(before, readTree(t, baseDir)) {
					t.Error("the refusal changed the appliance")
				}

				// Repaired, the same command goes past the config.
				if err := os.RemoveAll(modelDir); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(modelDir, 0o755); err != nil {
					t.Fatal(err)
				}
				writeModelFile(t, "basalt-9", arm64Box)
				writeConfigJSON(t, path, map[string]any{"model": "basalt-9", "arch": archARM64})
				_, stdout, stderr = runAppliance(t, reader.name, "lab")
				if !strings.Contains(stdout+stderr, reader.passed) {
					t.Errorf("the repaired %s does not print %q:\n%s%s", reader.name, reader.passed, stdout, stderr)
				}
			})
		}
	}

	for _, broken := range modelBreakages() {
		t.Run("init from a file with "+broken.name, func(t *testing.T) {
			enterModelBuildTree(t)
			writeModelFile(t, "basalt-9", arm64Box)
			broken.breakIt(t)
			path := filepath.Join(t.TempDir(), "input.json")
			writeConfigJSON(t, path, broken.image)

			code, _, stderr := runAppliance(t, "init", "--config", path, "lab")
			if code != exitError {
				t.Errorf("init = %d, want %d", code, exitError)
			}
			command := "./bin/ze-host appliance --dir " + baseDir + " init --config " + path + " lab"
			requireModelError(t, stderr, broken.fix(path, command), append(broken.says, path+": image.")...)
			if strings.Contains(stderr, broken.never) {
				t.Errorf("stderr holds %q:\n%s", broken.never, stderr)
			}
			requireNoAppliance(t, "lab")
		})
		if broken.byFile {
			continue
		}
		t.Run("init --model with "+broken.name, func(t *testing.T) {
			enterModelBuildTree(t)
			writeModelFile(t, "basalt-9", arm64Box)
			broken.breakIt(t)

			code, _, stderr := runAppliance(t, "init", "--model", "basalt-9", "lab")
			if code != exitError {
				t.Errorf("init = %d, want %d", code, exitError)
			}
			command := "./bin/ze-host appliance --dir " + baseDir + " init --model basalt-9 lab"
			requireModelError(t, stderr, broken.fix("", command), broken.says...)
			if strings.Contains(stderr, broken.never) {
				t.Errorf("stderr holds %q:\n%s", broken.never, stderr)
			}
			requireNoAppliance(t, "lab")
		})
	}

	t.Run("a refusal of another field", func(t *testing.T) {
		const refusal = "ssh.port 70000: must be 1-65535"
		enterModelBuildTree(t)
		cfg := DefaultConfig("lab")
		cfg.SSH.Port = "70000"
		path := ConfigPath(baseDir, "lab")
		writeConfigJSON(t, path, nil)
		if err := saveConfig(path, &cfg); err != nil {
			t.Fatal(err)
		}
		for _, reader := range modelReaders {
			reader.prepare(t)
			code, _, stderr := runAppliance(t, reader.name, "lab")
			if want := reader.plainRefusal(path, refusal); code != exitError || stderr != want {
				t.Errorf("%s = %d and prints\n%s\nwant\n%s", reader.name, code, stderr, want)
			}
		}
		code, _, stderr := runAppliance(t, "init", "--config", path, "other")
		if want := "error: " + path + ": " + refusal + "\n"; code != exitError || stderr != want {
			t.Errorf("init = %d and prints\n%s\nwant\n%s", code, stderr, want)
		}
	})
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-33 -- a malformed file of
// a model the appliance does not name is reported once, and the command goes on.
// PREVENTS: one bad file that stops every other box, or that is dropped in
// silence.
func TestAnotherMalformedModelStopsNothing(t *testing.T) {
	enterModelBuildTree(t)
	writeModelFile(t, "basalt-9", modelBody(archAMD64, ""))
	writeModelFile(t, "quartz-2", modelBody(archAMD64, `"paint": "red"`))
	cacheInstallerKernel(t, defaultKernelProfile)
	reports := func(stderr string) int {
		return strings.Count(stderr, `Malformed hardware model file "deploy/appliance/models/quartz-2.model"`)
	}

	code, stdout, stderr := runAppliance(t, "init", "--model", "basalt-9", "lab")
	if code != exitOK || !strings.Contains(stdout, "initialized appliance") {
		t.Fatalf("init = %d\n%s%s", code, stdout, stderr)
	}
	if got := reports(stderr); got != 1 {
		t.Errorf("init reports the other file %d times, want 1:\n%s", got, stderr)
	}

	for _, reader := range modelReaders {
		t.Run(reader.name, func(t *testing.T) {
			reader.prepare(t)
			_, stdout, stderr := runAppliance(t, reader.name, "lab")
			if !strings.Contains(stdout+stderr, reader.passed) {
				t.Errorf("%s does not print %q:\n%s%s", reader.name, reader.passed, stdout, stderr)
			}
			if got := reports(stderr); got != 1 {
				t.Errorf("%s reports the other file %d times, want 1:\n%s", reader.name, got, stderr)
			}
		})
	}

	t.Run("build --all", func(t *testing.T) {
		writeConfigJSON(t, ConfigPath(baseDir, "second"), map[string]any{"model": "basalt-9"})
		writeConfigJSON(t, ConfigPath(baseDir, "third"), nil)
		_, _, stderr := runAppliance(t, "build", "--all")
		if got := reports(stderr); got != 2 {
			t.Errorf("build --all reports the other file %d times, want one for each of the 2 appliances with a model:\n%s", got, stderr)
		}
	})
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-4 -- a build this host has
// no kernel for never advises an architecture the appliance's model refuses.
// PREVENTS: two refusals that send the operator from one to the other.
func TestBuildOfAModelNeverAdvisesTheHostArch(t *testing.T) {
	foreign := archARM64
	if runtime.GOARCH == archARM64 {
		foreign = archAMD64
	}
	enterModelBuildTree(t)
	writeRuntimeKernelRegistry(t)
	if err := os.WriteFile("go.mod", []byte("module github.com/ze-software/ze\n\ngo 1.27.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join("third_party", "gokrazy", "modcache"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFakeGo(t, "go1.27.1")
	writeModelFile(t, "basalt-9", modelBody(foreign, ""))

	const hostAdvice = `or set "image"`
	here := "\n./bin/ze-host appliance --dir " + baseDir + " build lab\n"
	// The other host holds neither the appliance nor this base directory.
	exported := "so build the image on an " + foreign + " host. Export the appliance here, into the current directory:\n" +
		"./bin/ze-host appliance --dir " + baseDir + " export lab\n" +
		"Copy lab.ze.enc to the top of the same Ze source tree on that host."
	there := " Then run there, with that host's own --dir after `appliance` if it does not use the default:\n" +
		"./bin/ze-host appliance import lab.ze.enc\n" +
		"./bin/ze-host appliance build lab\n"
	for _, tt := range []struct {
		model   any
		advises bool
		last    string
	}{{"basalt-9", false, exported + there}, {genericModelName, true, here}, {nil, true, here}} {
		writeConfigJSON(t, ConfigPath(baseDir, "lab"), map[string]any{"model": tt.model, "arch": foreign})
		code, _, stderr := runAppliance(t, "build", "lab")
		if code != exitError {
			t.Errorf("build with model %v = %d, want %d", tt.model, code, exitError)
		}
		if !strings.Contains(stderr, "build the image on an "+foreign+" host") || !strings.HasSuffix(stderr, tt.last) {
			t.Errorf("build with model %v does not send the operator to an %s host:\n%s", tt.model, foreign, stderr)
		}
		if got := strings.Contains(stderr, hostAdvice); got != tt.advises {
			t.Errorf("build with model %v advises this host's architecture: %v, want %v\n%s", tt.model, got, tt.advises, stderr)
		}
	}

	// An archive holds the appliance directory alone, so a base outside it is
	// named, and one inside it is not.
	path := ConfigPath(baseDir, "lab")
	for _, tt := range []struct{ base, last string }{
		{"../_shared/base.conf", exported + " The export leaves out the config-base file ../_shared/base.conf: copy it to the same place there." + there},
		{"base.conf", exported + there},
	} {
		writeConfigJSON(t, path, map[string]any{"model": "basalt-9", "arch": foreign})
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		stated := strings.Replace(string(data), "{", `{"config-base": "`+tt.base+`",`, 1)
		if err := os.WriteFile(path, []byte(stated), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, stderr := runAppliance(t, "build", "lab"); !strings.HasSuffix(stderr, tt.last) {
			t.Errorf("build with config-base %s does not end with\n%s\ngot\n%s", tt.base, tt.last, stderr)
		}
	}
}

// What `init` wrote for lab before image.model existed. These are literals, and
// never what the code under test answers.
const (
	genericConfigStart = `{
  "identity": {
    "name": "lab",
    "hostname": "lab"
  },
  "credentials": {
    "username": "admin",
    "admin-enabled": true
  },
  "ssh": {
    "host": "0.0.0.0",
    "port": "22"
  },
  "web": {
    "enabled": true,
    "host": "0.0.0.0",
    "port": "8080"
  },
  "tls": {
    "cert-name": "",
    "validity-years": 10
  },
  "managed": false,
  "device": {
    "update-port": 443
  },
  "image": {
`
	genericConfigEnd = `
    "size-bytes": 2147483648,
    "kernel-profile": "qemu"
  },
  "qemu": {
    "ssh-port": 2222,
    "web-port": 28080,
    "gokrazy-port": 18080
  }
}
`
	genericConfigAMD64 = genericConfigStart + `    "arch": "amd64",` + genericConfigEnd
	genericConfigARM64 = genericConfigStart + `    "arch": "arm64",` + genericConfigEnd
)

// VALIDATES: spec-onie-1-model-in-appliance-config AC-2 -- with no model, init
// writes the bytes it wrote before the field existed, and the architecture and
// the installer kernel are the same, on amd64 and arm64. generic changes no
// build input either.
// PREVENTS: a rebuilt image that differs with no config change (R-1).
func TestGenericModelLeavesBuildInputsUnchanged(t *testing.T) {
	enterModelBuildTree(t)
	kernels := map[string]string{
		"qemu":     cacheInstallerKernel(t, "qemu"),
		"hardware": cacheInstallerKernel(t, "hardware"),
	}
	input := filepath.Join(t.TempDir(), "input.json")
	written := func(t *testing.T, name string) string {
		t.Helper()
		data, err := os.ReadFile(ConfigPath(baseDir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	if code, _, stderr := runAppliance(t, "init", "lab"); code != exitOK {
		t.Fatalf("init = %d\n%s", code, stderr)
	}
	if got := written(t, "lab"); got != genericConfigAMD64 {
		t.Errorf("init writes\n%s\nwant\n%s", got, genericConfigAMD64)
	}

	for arch, want := range map[string]string{archAMD64: genericConfigAMD64, archARM64: genericConfigARM64} {
		t.Run(arch, func(t *testing.T) {
			if err := os.WriteFile(input, []byte(want), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(AppliancePath(baseDir, "lab")); err != nil {
				t.Fatal(err)
			}
			if code, _, stderr := runAppliance(t, "init", "--config", input, "lab"); code != exitOK {
				t.Fatalf("init --config = %d\n%s", code, stderr)
			}
			if got := written(t, "lab"); got != want {
				t.Errorf("init --config writes\n%s\nwant\n%s", got, want)
			}

			prepareISO(t)
			for _, model := range []any{nil, genericModelName} {
				for stated, profile := range map[string]string{"": "qemu", "qemu": "qemu", "hardware": "hardware"} {
					writeConfigJSON(t, input, map[string]any{"model": model, "arch": arch, "kernel-profile": stated})
					cfg, err := LoadConfig(input)
					if err != nil {
						t.Fatal(err)
					}
					if err := cfg.Validate(); err != nil {
						t.Fatalf("Validate with model %v: %v", model, err)
					}
					got, err := cfg.installerKernelProfile()
					if err != nil || got != profile {
						t.Errorf("model %v and profile %q select %q (%v), want %q", model, stated, got, err, profile)
					}
					if cfg.Image.Arch != arch {
						t.Errorf("image.arch = %q, want %q", cfg.Image.Arch, arch)
					}
					writeConfigJSON(t, ConfigPath(baseDir, "lab"), map[string]any{"model": model, "arch": arch, "kernel-profile": stated})
					kernel := strings.Replace(kernels[profile], archAMD64, arch, 1)
					if got := resolvedISOKernel(t); got != kernel {
						t.Errorf("model %v and profile %q put the kernel %s into the ISO, want %s", model, stated, got, kernel)
					}
				}
			}
		})
	}
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-2, AC-14 -- a config with
// no model, or generic, is served whatever the model directory is.
// PREVENTS: an appliance with no model that needs the Ze source tree.
func TestConfigWithoutModelReadsNoModelDirectory(t *testing.T) {
	directories := map[string]func(t *testing.T){
		"absent": func(*testing.T) {},
		// Any reading of it would be refused.
		"a regular file": func(t *testing.T) { t.Helper(); writeIsoTestFile(t, modelDir, "not a directory") },
	}
	for name, arrange := range directories {
		for _, model := range []any{nil, genericModelName} {
			t.Run(name, func(t *testing.T) {
				enterModelBuildTree(t)
				if err := os.RemoveAll(modelDir); err != nil {
					t.Fatal(err)
				}
				arrange(t)
				cacheInstallerKernel(t, defaultKernelProfile)

				if code, _, stderr := runAppliance(t, "init", "fresh"); code != exitOK {
					t.Errorf("init = %d\n%s", code, stderr)
				}
				if code, _, stderr := runAppliance(t, "init", "--model", genericModelName, "named"); code != exitOK {
					t.Errorf("init --model generic = %d\n%s", code, stderr)
				}
				writeConfigJSON(t, ConfigPath(baseDir, "lab"), map[string]any{"model": model})
				for _, reader := range modelReaders {
					reader.prepare(t)
					_, stdout, stderr := runAppliance(t, reader.name, "lab")
					if !strings.Contains(stdout+stderr, reader.passed) {
						t.Errorf("%s with model %v does not print %q:\n%s%s", reader.name, model, reader.passed, stdout, stderr)
					}
				}
			})
		}
	}
}

// absentDirectoryCase is a command run where no model directory is, and its
// last line. ROOT stands for the working directory in the line.
type absentDirectoryCase struct {
	args []string
	fix  string
}

func absentDirectoryCases() []absentDirectoryCase {
	return []absentDirectoryCase{
		{[]string{"--dir", "apps", "init", "--model", "basalt-9", "new"}, "--dir ROOT/apps init --model basalt-9 new"},
		{[]string{"--dir", "apps", "init", "--config", "my input.json", "new"}, "--dir ROOT/apps init --config 'ROOT/my input.json' new"},
		{[]string{"--dir", "apps", "init", "--managed=false", "--config", "my input.json", "new"},
			"--dir ROOT/apps init --config 'ROOT/my input.json' --managed=false new"},
		{[]string{"--dir", "apps", "init", "--model", "basalt-9", "--managed", "--key", "k.pem", "--cert", "c.pem", "new"},
			"--dir ROOT/apps init --cert ROOT/c.pem --key ROOT/k.pem --managed --model basalt-9 new"},
		{[]string{"--dir", "apps", "init", "--config", "-", "new"}, "--dir ROOT/apps init --config - new"},
		{[]string{"--dir", "apps", "init", "--model", "basalt-9", "--config", "", "new"}, "--dir ROOT/apps init --config '' --model basalt-9 new"},
		{[]string{"--dir", "apps", "build", "lab"}, "--dir ROOT/apps build lab"},
		{[]string{"--dir", "apps", "build", "--all"}, "--dir ROOT/apps build --all"},
		{[]string{"--dir", "apps", "kernel", "--target", "runtime", "--jobs", "2", "lab"}, "--dir ROOT/apps kernel --jobs 2 --target runtime lab"},
		{[]string{"build", "lab"}, "--dir ROOT/apps build lab"},
		{[]string{"model", "show", "basalt-9"}, "model show basalt-9"},
	}
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-16 -- outside the source
// tree, the last line is the operator's own command, which reaches the same
// files from the source tree.
// PREVENTS: a repair whose relative paths name other files where it has to run.
func TestNamedModelWithoutDirectoryIsRefused(t *testing.T) {
	requireAbsentDirectoryRefusals(t, absentDirectoryCases())
}

func requireAbsentDirectoryRefusals(t *testing.T, tests []absentDirectoryCase) {
	t.Helper()
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			enterModelBuildTree(t)
			if err := os.RemoveAll(modelDir); err != nil {
				t.Fatal(err)
			}
			root, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(env.ResetCache)
			t.Setenv("ZE_APPLIANCE_DIR", "apps")
			env.ResetCache()
			named := map[string]any{"model": "basalt-9"}
			writeConfigJSON(t, filepath.Join("apps", "lab", configFileName), named)
			writeConfigJSON(t, "my input.json", named)
			input, err := os.Open("my input.json")
			if err != nil {
				t.Fatal(err)
			}
			defer input.Close() //nolint:errcheck // read-only fixture
			defer cliio.SwapStreams(input, os.Stdout)()

			code, _, stderr := captureCommand(t, func() int { return Run(tt.args) })
			if code != exitError {
				t.Errorf("exit code = %d, want %d", code, exitError)
			}
			fix := "fix: ./bin/ze-host appliance " + strings.ReplaceAll(tt.fix, "ROOT", root)
			if tt.args[len(tt.args)-1] == "--all" {
				// The count of failed appliances follows the refusal.
				stderr, _, _ = strings.Cut(stderr, "FAILED: ")
			}
			requireModelError(t, stderr, fix, "hardware model basalt-9: the model directory "+modelDir+" was not found",
				"the facts of basalt-9", "from the top of that tree")
			if strings.Contains(stderr, "nknown") {
				t.Errorf("stderr calls the model unknown:\n%s", stderr)
			}
			if _, err := os.Stat(filepath.Join("apps", "new")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the refusal left an appliance directory (%v)", err)
			}
		})
	}
}
