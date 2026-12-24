package appliance

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/ze-software/ze/internal/core/env"
)

func initTestAppliance(t *testing.T, name string, passphrase []byte) string {
	t.Helper()
	dir := t.TempDir()
	baseDir = dir

	t.Setenv("ZE_APPLIANCE_SSH_PASSWORD", "test-password")
	if len(passphrase) > 0 {
		t.Setenv("ZE_APPLIANCE_PASSPHRASE", string(passphrase))
	}
	env.ResetCache()

	cfg := DefaultConfig(name)
	cfgPath := filepath.Join(dir, "input.json")
	data, _ := json.MarshalIndent(&cfg, "", "  ")
	os.WriteFile(cfgPath, data, 0o644) //nolint:errcheck,gosec // test

	args := []string{"--config", cfgPath, name}
	code := runInit(args)
	if code != exitOK {
		t.Fatalf("init returned %d, want 0", code)
	}
	return dir
}

// pinTestApplianceHostArch sets an initialized appliance's image arch to the
// host's. DefaultConfig names amd64, and buildOne resolves a foreign arch's
// runtime kernel against the fixture root before anything else, so a build
// test that needs to reach a later step pins the arch the host builds.
func pinTestApplianceHostArch(t *testing.T, dir, name string) {
	t.Helper()
	cfg, err := LoadConfig(ConfigPath(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Image.Arch = runtime.GOARCH
	if err := saveConfig(ConfigPath(dir, name), cfg); err != nil {
		t.Fatal(err)
	}
}

func TestInitCreatesApplianceDir(t *testing.T) {
	dir := initTestAppliance(t, "lab", nil)

	appDir := filepath.Join(dir, "lab")
	if _, err := os.Stat(appDir); err != nil {
		t.Fatalf("appliance dir missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(appDir, "appliance.json")); err != nil {
		t.Fatalf("appliance.json missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(appDir, "secrets")); err != nil {
		t.Fatalf("secrets dir missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(appDir, "secrets", "tls", "cert.pem")); err != nil {
		t.Fatalf("cert.pem missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(appDir, "secrets", "password.hash")); err != nil {
		t.Fatalf("password.hash missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(appDir, "secrets", "update.token")); err != nil {
		t.Fatalf("update.token missing: %v", err)
	}
}

func TestInitPasswordNeverInJSON(t *testing.T) {
	dir := initTestAppliance(t, "lab", nil)

	data, err := os.ReadFile(filepath.Join(dir, "lab", "appliance.json"))
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if strings.Contains(content, "test-password") {
		t.Error("appliance.json must not contain the password")
	}
	if strings.Contains(content, "password") {
		t.Error("appliance.json must not have a password field")
	}
}

func TestInitGeneratesCert(t *testing.T) {
	dir := initTestAppliance(t, "lab", nil)

	certPath := filepath.Join(dir, "lab", "secrets", "tls", "cert.pem")
	certData, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(certData), "BEGIN CERTIFICATE") {
		t.Error("cert.pem should contain PEM certificate")
	}

	keyPath := filepath.Join(dir, "lab", "secrets", "tls", "key.pem")
	keyData, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(keyData) == 0 {
		t.Error("key.pem should not be empty")
	}
}

func TestInitFromConfigFile(t *testing.T) {
	dir := t.TempDir()
	baseDir = dir

	cfg := DefaultConfig("fromfile")
	cfg.Credentials.Username = "operator"
	cfg.Managed = true
	cfgPath := filepath.Join(dir, "input.json")
	data, _ := json.MarshalIndent(&cfg, "", "  ")
	os.WriteFile(cfgPath, data, 0o644) //nolint:errcheck,gosec // test

	t.Setenv("ZE_APPLIANCE_SSH_PASSWORD", "pw")
	env.ResetCache()
	code := runInit([]string{"--config", cfgPath, "fromfile"})
	if code != exitOK {
		t.Fatalf("init returned %d", code)
	}

	loaded, err := LoadConfig(ConfigPath(dir, "fromfile"))
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Credentials.Username != "operator" {
		t.Errorf("username = %q, want operator", loaded.Credentials.Username)
	}
	if !loaded.Managed {
		t.Error("managed should be true")
	}
}

func TestInitManagedFlag(t *testing.T) {
	dir := initTestAppliance(t, "managed-test", nil)

	loaded, err := LoadConfig(ConfigPath(dir, "managed-test"))
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Managed {
		t.Error("managed should be false by default")
	}
}

func TestEncryptedInitCreatesMarker(t *testing.T) {
	dir := initTestAppliance(t, "enc", []byte("my-passphrase"))

	if !isEncrypted(dir, "enc") {
		t.Error("should have .encrypted marker")
	}

	keyPath := filepath.Join(dir, "enc", "secrets", "tls", "key.pem")
	keyData, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(keyData), "BEGIN") {
		t.Error("key.pem should be encrypted, not plaintext PEM")
	}

	certPath := filepath.Join(dir, "enc", "secrets", "tls", "cert.pem")
	certData, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(certData), "BEGIN CERTIFICATE") {
		t.Error("cert.pem should be plaintext (not encrypted)")
	}
}

func TestPlaintextInitNoMarker(t *testing.T) {
	dir := initTestAppliance(t, "plain", nil)

	if isEncrypted(dir, "plain") {
		t.Error("should not have .encrypted marker")
	}

	keyPath := filepath.Join(dir, "plain", "secrets", "tls", "key.pem")
	keyData, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(keyData), "BEGIN") {
		t.Error("key.pem should be plaintext PEM without encryption")
	}
}

func TestInitGeneratesUpdateToken(t *testing.T) {
	dir := initTestAppliance(t, "tok", nil)

	tokenPath := filepath.Join(dir, "tok", "secrets", "update.token")
	data, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 {
		t.Error("update.token should not be empty")
	}
}

func TestInitWithAuthorizedKeys(t *testing.T) {
	dir := t.TempDir()
	baseDir = dir

	cfg := DefaultConfig("keys")
	cfg.Credentials.SSHAuthorizedKeys = []string{
		"ssh-ed25519 AAAA... test@host",
		"ssh-rsa BBBB... other@host",
	}
	cfgPath := filepath.Join(dir, "input.json")
	data, _ := json.MarshalIndent(&cfg, "", "  ")
	os.WriteFile(cfgPath, data, 0o644) //nolint:errcheck,gosec // test

	t.Setenv("ZE_APPLIANCE_SSH_PASSWORD", "pw")
	env.ResetCache()
	code := runInit([]string{"--config", cfgPath, "keys"})
	if code != exitOK {
		t.Fatalf("init returned %d", code)
	}

	authPath := filepath.Join(dir, "keys", "secrets", "authorized_keys")
	authData, err := os.ReadFile(authPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(authData)), "\n")
	if len(lines) != 2 {
		t.Errorf("expected 2 authorized keys, got %d", len(lines))
	}
}

func TestInitAdminDisabled(t *testing.T) {
	dir := t.TempDir()
	baseDir = dir

	cfg := DefaultConfig("noadmin")
	cfg.Credentials.AdminEnabled = false
	cfgPath := filepath.Join(dir, "input.json")
	data, _ := json.MarshalIndent(&cfg, "", "  ")
	os.WriteFile(cfgPath, data, 0o644) //nolint:errcheck,gosec // test

	t.Setenv("ZE_APPLIANCE_SSH_PASSWORD", "pw")
	env.ResetCache()
	code := runInit([]string{"--config", cfgPath, "noadmin"})
	if code != exitOK {
		t.Fatalf("init returned %d", code)
	}

	loaded, err := LoadConfig(ConfigPath(dir, "noadmin"))
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Credentials.AdminEnabled {
		t.Error("admin-enabled should be false")
	}
}

func TestInitPasswordHashIsBcrypt(t *testing.T) {
	dir := initTestAppliance(t, "bcr", nil)

	hashPath := filepath.Join(dir, "bcr", "secrets", "password.hash")
	hashData, err := os.ReadFile(hashPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := bcrypt.CompareHashAndPassword(hashData, []byte("test-password")); err != nil {
		t.Errorf("bcrypt verify failed: %v", err)
	}
}

func TestInitAlreadyExists(t *testing.T) {
	dir := initTestAppliance(t, "dup", nil)

	baseDir = dir
	t.Setenv("ZE_APPLIANCE_SSH_PASSWORD", "pw")
	env.ResetCache()

	cfg := DefaultConfig("dup")
	cfgPath := filepath.Join(dir, "input2.json")
	data, _ := json.MarshalIndent(&cfg, "", "  ")
	os.WriteFile(cfgPath, data, 0o644) //nolint:errcheck,gosec // test

	code := runInit([]string{"--config", cfgPath, "dup"})
	if code != exitError {
		t.Errorf("init should fail for existing appliance, got %d", code)
	}
}

func TestBatchInitCreatesMultiple(t *testing.T) {
	dir := t.TempDir()
	baseDir = dir

	manifest := `[
		{"name": "edge-01", "hostname": "edge-01.lab", "password": "pw1"},
		{"name": "edge-02", "hostname": "edge-02.lab", "password": "pw2"},
		{"name": "edge-03", "hostname": "edge-03.lab", "password": "pw3"}
	]`
	manifestPath := filepath.Join(dir, "manifest.json")
	os.WriteFile(manifestPath, []byte(manifest), 0o644) //nolint:errcheck,gosec // test

	env.ResetCache()
	code := runInit([]string{"--batch", manifestPath})
	if code != exitOK {
		t.Fatalf("batch init returned %d, want 0", code)
	}

	for _, name := range []string{"edge-01", "edge-02", "edge-03"} {
		appDir := filepath.Join(dir, name)
		if _, err := os.Stat(filepath.Join(appDir, "appliance.json")); err != nil {
			t.Errorf("%s: appliance.json missing", name)
		}
		if _, err := os.Stat(filepath.Join(appDir, "secrets", "password.hash")); err != nil {
			t.Errorf("%s: password.hash missing", name)
		}
		if _, err := os.Stat(filepath.Join(appDir, "secrets", "update.token")); err != nil {
			t.Errorf("%s: update.token missing", name)
		}
	}
}

func TestBatchInitMissingPasswordFails(t *testing.T) {
	dir := t.TempDir()
	baseDir = dir

	manifest := `[{"name": "nopass"}]`
	manifestPath := filepath.Join(dir, "manifest.json")
	os.WriteFile(manifestPath, []byte(manifest), 0o644) //nolint:errcheck,gosec // test

	t.Setenv("ZE_APPLIANCE_SSH_PASSWORD", "")
	env.ResetCache()
	code := runInit([]string{"--batch", manifestPath})
	if code != exitError {
		t.Errorf("batch init should fail without password, got %d", code)
	}
}

func TestBatchInitPerDevicePasswords(t *testing.T) {
	dir := t.TempDir()
	baseDir = dir

	manifest := `[
		{"name": "gen1", "password": "generate"},
		{"name": "gen2", "password": "generate"}
	]`
	manifestPath := filepath.Join(dir, "manifest.json")
	os.WriteFile(manifestPath, []byte(manifest), 0o644) //nolint:errcheck,gosec // test

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	env.ResetCache()
	code := runInit([]string{"--batch", manifestPath})

	w.Close() //nolint:errcheck // test pipe
	os.Stdout = old

	if code != exitOK {
		t.Fatalf("batch init returned %d, want 0", code)
	}

	buf := make([]byte, 4096)
	n, _ := r.Read(buf)
	output := string(buf[:n])

	if !strings.Contains(output, "gen1:") {
		t.Errorf("output should contain gen1 password, got: %q", output)
	}
	if !strings.Contains(output, "gen2:") {
		t.Errorf("output should contain gen2 password, got: %q", output)
	}

	lines := strings.Split(strings.TrimSpace(output), "\n")
	passwords := make(map[string]bool)
	for _, line := range lines {
		parts := strings.SplitN(line, ": ", 2)
		if len(parts) == 2 {
			passwords[parts[1]] = true
		}
	}
	if len(passwords) < 2 {
		t.Errorf("generated passwords should be unique, got %d distinct values", len(passwords))
	}
}

// TestInitWritesValidatedTLSSecrets covers AC-6: initialization reaches cert.pem
// and key.pem through the same validated write as replace-cert, so the very
// first material an appliance gets is checked too.
func TestInitWritesValidatedTLSSecrets(t *testing.T) {
	dir := t.TempDir()
	baseDir = dir

	t.Setenv("ZE_APPLIANCE_SSH_PASSWORD", "test-password")
	env.ResetCache()

	cfg := DefaultConfig("initcert")
	cfgPath := filepath.Join(dir, "input.json")
	data, err := json.MarshalIndent(&cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if writeErr := os.WriteFile(cfgPath, data, 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}

	certPEM, _ := makeCertPair(t, time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))
	_, otherKeyPEM := makeCertPair(t, time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))
	certPath, keyPath := writeCertPair(t, dir, certPEM, otherKeyPEM)

	var code int
	stderr := captureStderr(t, func() {
		code = runInit([]string{"--config", cfgPath, "--cert", certPath, "--key", keyPath, "initcert"})
	})
	if code == exitOK {
		t.Fatal("init accepted a mismatched certificate and key")
	}
	if !strings.Contains(stderr, "are not a pair") {
		t.Errorf("error should name the mismatch, got: %s", stderr)
	}

	stderr = captureStderr(t, func() {
		code = runInit([]string{"--config", cfgPath, "--cert", certPath, "initcert"})
	})
	if code == exitOK {
		t.Fatal("init accepted --cert without --key")
	}
	if !strings.Contains(stderr, "--cert and --key must be given together") {
		t.Errorf("error should name both flags, got: %s", stderr)
	}

	matchedCert, matchedKey := makeCertPair(t, time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))
	goodCertPath, goodKeyPath := writeCertPair(t, filepath.Join(dir, "good"), matchedCert, matchedKey)
	if runInit([]string{"--config", cfgPath, "--cert", goodCertPath, "--key", goodKeyPath, "initcert"}) != exitOK {
		t.Fatal("init refused a valid certificate and key")
	}

	storedCert, err := os.ReadFile(filepath.Join(dir, "initcert", "secrets", "tls", "cert.pem")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(storedCert, matchedCert) {
		t.Error("stored certificate should be the supplied certificate")
	}
}

// initializedConfig answers the config init wrote for lab, decoded and as its
// JSON keys of image.
func initializedConfig(t *testing.T) (*applianceConfig, map[string]any) {
	t.Helper()
	path := ConfigPath(baseDir, "lab")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var whole struct {
		Image map[string]any `json:"image"`
	}
	if err := json.Unmarshal(data, &whole); err != nil {
		t.Fatal(err)
	}
	return cfg, whole.Image
}

func removeLab(t *testing.T) {
	t.Helper()
	if err := os.RemoveAll(AppliancePath(baseDir, "lab")); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-1, AC-2 -- --model takes
// the place of the default architecture and of the default kernel profile, and
// show prints the model.
// PREVENTS: the default qemu read as the operator's choice against the model.
func TestInitModelReplacesTheDefaultArchAndProfile(t *testing.T) {
	enterModelBuildTree(t)
	writeModelFile(t, "basalt-9", modelBody(archARM64, `"kernel-profile": "`+modelTestProfile+`"`))
	tests := []struct {
		name string
		args []string
		// model is the value of the key image.model, nil when there is no key.
		model         any
		arch, profile string
		shown         string
	}{
		{"model", []string{"--model", "basalt-9"}, "basalt-9", archARM64, "", "basalt-9"},
		{"generic", []string{"--model", "generic"}, "generic", archAMD64, "", "generic"},
		{"no model", nil, nil, archAMD64, "qemu", "generic"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			removeLab(t)
			if code, _, stderr := runAppliance(t, slices.Concat([]string{"init"}, tt.args, []string{"lab"})...); code != exitOK {
				t.Fatalf("init = %d\n%s", code, stderr)
			}
			cfg, image := initializedConfig(t)
			if image["model"] != tt.model {
				t.Errorf("image.model = %v, want %v", image["model"], tt.model)
			}
			if cfg.Image.Arch != tt.arch {
				t.Errorf("image.arch = %q, want %q", cfg.Image.Arch, tt.arch)
			}
			if cfg.Image.KernelProfile != tt.profile {
				t.Errorf("image.kernel-profile = %q, want %q", cfg.Image.KernelProfile, tt.profile)
			}
			_, stdout, _ := runAppliance(t, "show", "lab")
			if want := "model:      " + tt.shown + "\narch:       " + tt.arch + "\n"; !strings.Contains(stdout, want) {
				t.Errorf("show does not print\n%s\nit prints\n%s", want, stdout)
			}
		})
	}

	t.Run("an empty name", func(t *testing.T) {
		removeLab(t)
		code, _, stderr := runAppliance(t, "init", "--model", "", "lab")
		if code != exitError {
			t.Errorf("init = %d, want %d", code, exitError)
		}
		requireModelError(t, stderr, modelListFix, "--model names no hardware model")
		requireNoAppliance(t, "lab")
	})
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-1 -- --model and the
// image.model of the --config file have to be one name, generic included, and
// the last line is the command without --model.
// PREVENTS: one of two contradicting models chosen in silence.
func TestInitModelAgainstTheConfigFileModel(t *testing.T) {
	enterModelBuildTree(t)
	writeModelFile(t, "basalt-9", modelBody(archAMD64, ""))
	writeModelFile(t, "quartz-2", modelBody(archAMD64, ""))
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	writeConfigJSON(t, "input.json", map[string]any{"model": "basalt-9"})
	if code, _, stderr := runAppliance(t, "init", "--config", "input.json", "--model", "basalt-9", "lab"); code != exitOK {
		t.Errorf("init with the file's own model = %d\n%s", code, stderr)
	}

	for _, tt := range []struct{ file, option string }{
		{"quartz-2", "basalt-9"}, {genericModelName, "basalt-9"}, {"basalt-9", genericModelName},
	} {
		t.Run(tt.option+" against "+tt.file, func(t *testing.T) {
			removeLab(t)
			writeConfigJSON(t, "input.json", map[string]any{"model": tt.file})
			code, _, stderr := runAppliance(t, "init", "--config", "input.json", "--model", tt.option, "--managed", "lab")
			if code != exitError {
				t.Errorf("init = %d, want %d", code, exitError)
			}
			requireModelError(t, stderr,
				"fix: ./bin/ze-host appliance --dir "+baseDir+" init --config "+root+"/input.json --managed lab",
				`names hardware model "`+tt.file+`"`, `--model names "`+tt.option+`"`, "edit image.model in that file")
			requireNoAppliance(t, "lab")
		})
	}
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-34 -- a field the file
// states is kept, a missing model or architecture is filled, and nothing else.
// PREVENTS: a stated value overwritten, and a profile copied from the model.
func TestInitModelFillsWhatTheConfigFileLeavesOut(t *testing.T) {
	const noArch = `image.arch "" names an architecture Ze builds no kernel for`
	enterModelBuildTree(t)
	writeModelFile(t, "basalt-9", modelBody(archARM64, `"kernel-profile": "`+modelTestProfile+`"`))
	tests := []struct {
		name    string
		image   map[string]any
		option  string
		model   string
		profile string
		// refusal is what stderr holds when no appliance is created.
		refusal string
	}{
		{name: "both left out", image: map[string]any{"arch": nil, "kernel-profile": nil}, option: "basalt-9", model: "basalt-9"},
		{name: "both empty", image: map[string]any{"arch": "", "model": "", "kernel-profile": nil}, option: "basalt-9", model: "basalt-9"},
		{name: "arch agrees", image: map[string]any{"arch": archARM64, "kernel-profile": nil}, option: "basalt-9", model: "basalt-9"},
		{name: "arch differs", image: map[string]any{"arch": archAMD64}, option: "basalt-9", refusal: `The architecture is "amd64"`},
		{name: "profile stated", image: map[string]any{"arch": nil, "kernel-profile": "hardware"}, option: "basalt-9", model: "basalt-9", profile: "hardware"},
		{name: "the file names the model", image: map[string]any{"model": "basalt-9", "arch": nil, "kernel-profile": nil}, model: "basalt-9"},
		{name: "the file names the model, empty arch", image: map[string]any{"model": "basalt-9", "arch": "", "kernel-profile": nil}, model: "basalt-9"},
		{name: "generic option", image: map[string]any{"arch": nil}, option: genericModelName, refusal: noArch},
		{name: "generic option, empty arch", image: map[string]any{"arch": ""}, option: genericModelName, refusal: noArch},
		{name: "no model", image: map[string]any{"arch": nil}, refusal: noArch},
		{name: "no model, empty arch", image: map[string]any{"arch": ""}, refusal: noArch},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			removeLab(t)
			tt.image["memory"] = "8gb"
			input := filepath.Join(t.TempDir(), "input.json")
			writeConfigJSON(t, input, tt.image)
			args := []string{"init", "--config", input}
			if tt.option != "" {
				args = append(args, "--model", tt.option)
			}
			code, _, stderr := runAppliance(t, append(args, "lab")...)
			if tt.refusal != "" {
				if code != exitError || !strings.Contains(stderr, tt.refusal) {
					t.Errorf("init = %d, want a refusal that holds %q:\n%s", code, tt.refusal, stderr)
				}
				requireNoAppliance(t, "lab")
				return
			}
			if code != exitOK {
				t.Fatalf("init = %d\n%s", code, stderr)
			}
			got, _ := initializedConfig(t)
			want := DefaultConfig("lab")
			want.Image.Model, want.Image.Arch, want.Image.KernelProfile, want.Image.Memory = tt.model, archARM64, tt.profile, "8gb"
			gotJSON, gotErr := json.Marshal(got)
			wantJSON, wantErr := json.Marshal(&want)
			if gotErr != nil || wantErr != nil {
				t.Fatal(gotErr, wantErr)
			}
			if !bytes.Equal(gotJSON, wantJSON) {
				t.Errorf("init writes\n%s\nwant\n%s", gotJSON, wantJSON)
			}
		})
	}
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-35 -- a --managed that is
// given wins over the --config file, and one that is not leaves it alone.
// PREVENTS: a fleet appliance created unmanaged with no word.
func TestInitManagedWithAConfigFile(t *testing.T) {
	enterModelBuildTree(t)
	tests := []struct {
		name string
		args []string
		// stated is the file's value, nil when it leaves the key out.
		stated any
		want   bool
	}{
		{"given over false", []string{"--managed"}, false, true},
		{"given over a key left out", []string{"--managed"}, nil, true},
		{"given as false over true", []string{"--managed=false"}, true, false},
		{"not given over true", nil, true, true},
		{"not given over false", nil, false, false},
		{"not given over a key left out", nil, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			removeLab(t)
			cfg := DefaultConfig("lab")
			data, err := json.Marshal(&cfg)
			if err != nil {
				t.Fatal(err)
			}
			var whole map[string]any
			if err := json.Unmarshal(data, &whole); err != nil {
				t.Fatal(err)
			}
			delete(whole, "managed")
			if tt.stated != nil {
				whole["managed"] = tt.stated
			}
			data, err = json.Marshal(whole)
			if err != nil {
				t.Fatal(err)
			}
			input := filepath.Join(t.TempDir(), "input.json")
			if err := os.WriteFile(input, data, 0o644); err != nil {
				t.Fatal(err)
			}

			args := slices.Concat([]string{"init", "--config", input}, tt.args, []string{"lab"})
			if code, _, stderr := runAppliance(t, args...); code != exitOK {
				t.Fatalf("init = %d\n%s", code, stderr)
			}
			if got, _ := initializedConfig(t); got.Managed != tt.want {
				t.Errorf("managed = %v, want %v", got.Managed, tt.want)
			}
			_, stdout, _ := runAppliance(t, "show", "lab")
			if fleet := strings.Contains(stdout, "fleet mode"); fleet != tt.want {
				t.Errorf("show prints fleet mode: %v, want %v\n%s", fleet, tt.want, stdout)
			}
		})
	}
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-1 -- --batch refuses each
// other option and a name before it reads the manifest or a model.
// PREVENTS: a manifest initialized with an option dropped in silence.
func TestInitBatchRefusesAnotherFlag(t *testing.T) {
	enterModelBuildTree(t)
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	const manifest = "manifest.json"
	fix := "fix: ./bin/ze-host appliance --dir " + baseDir + " init --batch " + root + "/" + manifest

	tests := []struct {
		name  string
		args  []string
		names []string
	}{
		{"model", []string{"--model", "no-such-box"}, []string{"--model"}},
		{"config", []string{"--config", "input.json"}, []string{"--config"}},
		{"cert", []string{"--cert", "c.pem"}, []string{"--cert"}},
		{"key", []string{"--key", "k.pem"}, []string{"--key"}},
		{"managed", []string{"--managed"}, []string{"--managed"}},
		{"name", []string{"lab"}, []string{`"lab"`}},
		{"two options and a name", []string{"--managed", "--model", "no-such-box", "lab"}, []string{"--managed", "--model", `"lab"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// No manifest exists, so one that was read first is another error.
			code, _, stderr := runAppliance(t, slices.Concat([]string{"init", "--batch", manifest}, tt.args)...)
			if code != exitError {
				t.Errorf("init --batch = %d, want %d", code, exitError)
			}
			requireModelError(t, stderr, fix, append(tt.names, "A batch entry carries no such field", "with its own init")...)
			for _, never := range []string{"read manifest", "Unknown hardware model"} {
				if strings.Contains(stderr, never) {
					t.Errorf("stderr holds %q:\n%s", never, stderr)
				}
			}
			if files := readTree(t, baseDir); len(files) != 0 {
				t.Errorf("the refusal left %d files", len(files))
			}
		})
	}

	if err := os.WriteFile(manifest, []byte(`[{"name": "edge-01", "password": "pw"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runAppliance(t, "init", "--batch", manifest); code != exitOK {
		t.Fatalf("init --batch alone = %d\n%s", code, stderr)
	}
	if _, err := os.Stat(ConfigPath(baseDir, "edge-01")); err != nil {
		t.Errorf("init --batch alone created no appliance: %v", err)
	}
}

// VALIDATES: init refuses what follows the name, and its last line is the
// command with the options in front.
// PREVENTS: a generic appliance for a box whose --model came after the name.
func TestInitRefusesWordsAfterTheName(t *testing.T) {
	for _, tt := range []struct {
		name string
		args []string
		fix  string
	}{
		{"option", []string{"lab", "--model", "basalt-9"}, "--model basalt-9 lab"},
		{"options on both sides", []string{"--managed", "lab", "--model", "basalt-9"}, "--managed --model basalt-9 lab"},
		{"file after the name", []string{"lab", "--config", "in.json"}, "--config ROOT/in.json lab"},
		{"second name", []string{"--managed", "lab", "other"}, "--help"},
		{"option between two names", []string{"lab", "--model", "basalt-9", "other"}, "--help"},
		{"value of a switch", []string{"--managed", "false", "lab"}, "--help"},
		{"batch after the name", []string{"lab", "--batch", "m.json"}, "--help"},
		{"unknown option after the name", []string{"lab", "--paint"}, "--help"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			enterModelBuildTree(t)
			code, _, stderr := runAppliance(t, append([]string{"init"}, tt.args...)...)
			if code != exitError {
				t.Errorf("init = %d, want %d", code, exitError)
			}
			root, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			requireModelError(t, stderr, "fix: ./bin/ze-host appliance --dir "+baseDir+" init "+strings.ReplaceAll(tt.fix, "ROOT", root),
				"takes one name", "goes before the name", initYieldsNothing)
			for _, name := range []string{"lab", "other", "false"} {
				if _, err := os.Stat(AppliancePath(baseDir, name)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("the refusal left the appliance %s: %v", name, err)
				}
			}
		})
	}
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-1 -- --batch with a name
// is refused when the manifest path is empty too.
// PREVENTS: one ordinary appliance where a script's manifest variable is unset.
func TestInitRefusesAnEmptyBatch(t *testing.T) {
	enterModelBuildTree(t)
	code, _, stderr := runAppliance(t, "init", "--batch", "", "lab")
	if code != exitError {
		t.Errorf("init = %d, want %d", code, exitError)
	}
	requireModelError(t, stderr, "fix: ./bin/ze-host appliance --dir "+baseDir+" init --help",
		"--batch names no manifest", initYieldsNothing)
	if _, err := os.Stat(AppliancePath(baseDir, "lab")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the refusal left the appliance lab: %v", err)
	}
}
