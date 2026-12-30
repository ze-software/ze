// Design: docs/architecture/config/system-update.md -- unit tests for update checker

package system

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/config/system/yang" // registers ze-system-conf.yang for LoadConfig tests
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/updatesig"
)

func testSigningKeyPair(t *testing.T) (updatesig.PublicKey, *ecdsa.PrivateKey) {
	t.Helper()
	pub, priv, err := updatesig.GenerateKey()
	if err != nil {
		t.Fatalf("updatesig.GenerateKey: %v", err)
	}
	return pub, priv
}

func makeSignedManifest(
	t *testing.T,
	priv crypto.Signer,
	stmt updatesig.BinaryStatement,
	paused bool,
) updatesig.BinaryManifest {
	t.Helper()
	if stmt.Format == "" {
		stmt.Format = updatesig.FormatBinary
	}
	if stmt.OS == "" {
		stmt.OS = runtime.GOOS
	}
	if stmt.Arch == "" {
		stmt.Arch = runtime.GOARCH
	}
	if stmt.Flavor == "" {
		stmt.Flavor = updatesig.FlavorDistro
	}
	if stmt.SHA256 == "" {
		stmt.SHA256 = strings.Repeat("a", 64)
	}
	if stmt.Size == 0 {
		stmt.Size = 1024
	}
	if stmt.Issued.IsZero() {
		stmt.Issued = time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC)
	}
	rawStmt, err := json.Marshal(stmt)
	if err != nil {
		t.Fatalf("marshal BinaryStatement: %v", err)
	}
	sig, err := updatesig.Sign(rawStmt, updatesig.NamespaceBinary, priv)
	if err != nil {
		t.Fatalf("updatesig.Sign: %v", err)
	}
	return updatesig.BinaryManifest{
		Statement: base64.StdEncoding.EncodeToString(rawStmt),
		Signature: string(sig),
		Paused:    paused,
	}
}

func writeSignedVersionJSON(t *testing.T, w http.ResponseWriter, ver string, priv crypto.Signer) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	m := makeSignedManifest(t, priv, updatesig.BinaryStatement{Version: ver}, false)
	_ = json.NewEncoder(w).Encode(m)
}

func TestUpdateCheckConfigParse(t *testing.T) {
	t.Run("url and default interval", func(t *testing.T) {
		tree := config.NewTree()
		sys := tree.GetOrCreateContainer("system")
		uc := sys.GetOrCreateContainer("update-check")
		uc.Set("url", "https://example.com/version.json")

		sc := ExtractSystemConfig(tree)
		if sc.UpdateCheckURL != "https://example.com/version.json" {
			t.Errorf("UpdateCheckURL = %q, want %q", sc.UpdateCheckURL, "https://example.com/version.json")
		}
		if sc.UpdateCheckInterval != 86400 {
			t.Errorf("UpdateCheckInterval = %d, want %d", sc.UpdateCheckInterval, 86400)
		}
	})

	t.Run("url and custom interval", func(t *testing.T) {
		tree := config.NewTree()
		sys := tree.GetOrCreateContainer("system")
		uc := sys.GetOrCreateContainer("update-check")
		uc.Set("url", "https://example.com/v.json")
		uc.Set("interval", "3600")

		sc := ExtractSystemConfig(tree)
		if sc.UpdateCheckURL != "https://example.com/v.json" {
			t.Errorf("UpdateCheckURL = %q, want %q", sc.UpdateCheckURL, "https://example.com/v.json")
		}
		if sc.UpdateCheckInterval != 3600 {
			t.Errorf("UpdateCheckInterval = %d, want %d", sc.UpdateCheckInterval, 3600)
		}
	})

	t.Run("trusted-key leaf-list", func(t *testing.T) {
		pub1, _ := testSigningKeyPair(t)
		pub2, _ := testSigningKeyPair(t)
		tree := config.NewTree()
		uc := tree.GetOrCreateContainer("system").GetOrCreateContainer("update-check")
		uc.Set("url", "https://example.com/v.json")
		uc.SetSlice("trusted-key", []string{pub1.AuthorizedKey(), pub2.AuthorizedKey()})

		sc := ExtractSystemConfig(tree)
		if len(sc.UpdateSelfUpdate.TrustedKeys) != 2 {
			t.Fatalf("TrustedKeys len = %d, want 2", len(sc.UpdateSelfUpdate.TrustedKeys))
		}
		if sc.UpdateSelfUpdate.TrustedKeys[0] != pub1.AuthorizedKey() {
			t.Errorf("TrustedKeys[0] = %q, want %q", sc.UpdateSelfUpdate.TrustedKeys[0], pub1.AuthorizedKey())
		}
		if sc.UpdateSelfUpdate.TrustedKeys[1] != pub2.AuthorizedKey() {
			t.Errorf("TrustedKeys[1] = %q, want %q", sc.UpdateSelfUpdate.TrustedKeys[1], pub2.AuthorizedKey())
		}
	})

	t.Run("no update-check block", func(t *testing.T) {
		tree := config.NewTree()
		sys := tree.GetOrCreateContainer("system")
		sys.Set("host", "router1")

		sc := ExtractSystemConfig(tree)
		if sc.UpdateCheckURL != "" {
			t.Errorf("UpdateCheckURL = %q, want empty", sc.UpdateCheckURL)
		}
		if sc.UpdateCheckInterval != 0 {
			t.Errorf("UpdateCheckInterval = %d, want 0", sc.UpdateCheckInterval)
		}
	})
}

func mustNewUpdateChecker(t *testing.T, url string, intervalSecs uint32, trustedKeys []string) *UpdateChecker {
	t.Helper()
	uc, err := newUpdateChecker(url, "auto", intervalSecs, trustedKeys)
	if err != nil {
		t.Fatalf("newUpdateChecker: %v", err)
	}
	return uc
}

func TestUpdateCheckFetch(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeSignedVersionJSON(t, w, "26.23.11", priv)
	}))
	defer srv.Close()

	uc := mustNewUpdateChecker(t, srv.URL, 86400, []string{pub.AuthorizedKey()})
	uc.flavor = updatesig.FlavorDistro
	ver, err := uc.fetchVersion(context.Background())
	if err != nil {
		t.Fatalf("fetchVersion() error = %v", err)
	}
	if ver != "26.23.11" {
		t.Errorf("fetchVersion() = %q, want %q", ver, "26.23.11")
	}
}

func TestUpdateCheckFetchError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		if _, err := fmt.Fprint(w, "server error"); err != nil {
			panic(err)
		}
	}))
	defer srv.Close()

	uc := mustNewUpdateChecker(t, srv.URL, 86400, nil)
	_, err := uc.fetchVersion(context.Background())
	if err == nil {
		t.Fatal("fetchVersion() expected error for 500 response with invalid JSON")
	}
}

func TestUpdateCheckFetchInvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, err := fmt.Fprint(w, "not json at all"); err != nil {
			panic(err)
		}
	}))
	defer srv.Close()

	uc := mustNewUpdateChecker(t, srv.URL, 86400, nil)
	_, err := uc.fetchVersion(context.Background())
	if err == nil {
		t.Fatal("fetchVersion() expected error for invalid JSON")
	}
}

func TestUpdateCheckEvent(t *testing.T) {
	report.ResetForTest()
	pub, priv := testSigningKeyPair(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeSignedVersionJSON(t, w, "99.53.41", priv)
	}))
	defer srv.Close()

	uc := mustNewUpdateChecker(t, srv.URL, 86400, []string{pub.AuthorizedKey()})
	uc.running = "26.20.71"
	uc.flavor = updatesig.FlavorDistro
	uc.check(context.Background())

	st := uc.Status()
	if !st.UpdateAvailable {
		t.Error("expected UpdateAvailable = true for version 99.53.41")
	}
	if st.RemoteVersion != "99.53.41" {
		t.Errorf("RemoteVersion = %q, want %q", st.RemoteVersion, "99.53.41")
	}
	if st.SigningKeyFingerprint != pub.Fingerprint() {
		t.Errorf("SigningKeyFingerprint = %q, want %q", st.SigningKeyFingerprint, pub.Fingerprint())
	}

	warnings := report.Warnings()
	found := false
	for _, w := range warnings {
		if w.Source == "system" && w.Code == "update-available" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected report bus warning with source=system, code=update-available")
	}
}

func TestUpdateCheckNoEvent(t *testing.T) {
	report.ResetForTest()
	pub, priv := testSigningKeyPair(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeSignedVersionJSON(t, w, "00.01.11", priv)
	}))
	defer srv.Close()

	uc := mustNewUpdateChecker(t, srv.URL, 86400, []string{pub.AuthorizedKey()})
	uc.running = "26.20.71"
	uc.flavor = updatesig.FlavorDistro
	uc.check(context.Background())

	st := uc.Status()
	if st.UpdateAvailable {
		t.Error("expected UpdateAvailable = false for old version")
	}

	warnings := report.Warnings()
	for _, w := range warnings {
		if w.Source == "system" && w.Code == "update-available" {
			t.Error("unexpected update-available warning for old version")
		}
	}
}

func TestUpdateCheckStartStop(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeSignedVersionJSON(t, w, "99.53.41", priv)
	}))
	defer srv.Close()

	uc := mustNewUpdateChecker(t, srv.URL, 1, []string{pub.AuthorizedKey()})
	uc.flavor = updatesig.FlavorDistro
	ctx, cancel := context.WithCancel(context.Background())
	uc.Start(ctx)

	st := uc.Status()
	deadline := time.Now().Add(10 * time.Second)
	for st.LastCheck.IsZero() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		st = uc.Status()
	}
	if st.LastCheck.IsZero() {
		t.Error("expected at least one check after Start")
	}

	cancel()
	uc.Stop()
}

func TestIsNewer(t *testing.T) {
	tests := []struct {
		remote  string
		running string
		want    bool
	}{
		{"26.23.11", "26.20.71", true},
		{"26.20.71", "26.20.71", false},
		{"26.14.31", "26.20.71", false},
		{"dev", "26.20.71", false},
		{"99.53.41", "dev", false},
		{"26.53.51", "26.53.41", true},
		{"26.20.72", "26.20.71", true},
		{"26.20.73", "26.20.72", true},
		{"26.20.79", "26.20.73", true},
		{"26.20.73", "26.20.79", false},
	}
	for _, tt := range tests {
		t.Run(tt.remote+"_vs_"+tt.running, func(t *testing.T) {
			if got := isNewerRelease(tt.remote, tt.running); got != tt.want {
				t.Errorf("isNewerRelease(%q, %q) = %v, want %v", tt.remote, tt.running, got, tt.want)
			}
		})
	}
}

// VALIDATES: AC-13 -- in check-only mode, an unsigned newer manifest records the
// signature failure in UpdateStatus.LastError, suppresses/clears any active
// update-available warning, and raises doctor-update-signature-invalid with its
// fix on the report bus so show doctor reports it.
// PREVENTS: a compromised update server raising false firmware-available alerts
// or leaving a stale update-available warning active after signature failure.
func TestCheckerIgnoresUnsignedNewerVersion(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	pub, priv := testSigningKeyPair(t)
	var serveUnsigned atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if serveUnsigned.Load() {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"version":"99.53.41"}`))
			return
		}
		writeSignedVersionJSON(t, w, "26.23.11", priv)
	}))
	defer srv.Close()

	uc := mustNewUpdateChecker(t, srv.URL, 86400, []string{pub.AuthorizedKey()})
	uc.running = "26.20.71"
	uc.flavor = updatesig.FlavorDistro

	// First check raises a valid update-available warning.
	uc.check(context.Background())
	if !uc.Status().UpdateAvailable {
		t.Fatal("expected initial signed manifest to mark UpdateAvailable=true")
	}

	// Second check serves an unsigned newer manifest: must clear update-available
	// and raise doctor-update-signature-invalid with a fix.
	serveUnsigned.Store(true)
	uc.check(context.Background())

	st := uc.Status()
	if st.UpdateAvailable {
		t.Error("expected UpdateAvailable=false on unsigned manifest")
	}
	if !strings.Contains(st.LastError, "sent no signature") {
		t.Errorf("LastError = %q, want unsigned manifest refusal", st.LastError)
	}
	if !strings.Contains(st.LastError, "ze appliance sign binary") {
		t.Errorf("LastError = %q, want signing command fix", st.LastError)
	}

	var foundSigWarn bool
	for _, w := range report.Warnings() {
		if w.Code == updateCode {
			t.Errorf("stale update-available warning was not cleared: %+v", w)
		}
		if w.Code == codeUpdateSignatureInvalid {
			foundSigWarn = true
			if !strings.Contains(w.Fix, "ze appliance sign binary") {
				t.Errorf("doctor-update-signature-invalid Fix = %q, want signing command", w.Fix)
			}
		}
	}
	if !foundSigWarn {
		t.Fatalf("expected %s warning on report bus, got %+v", codeUpdateSignatureInvalid, report.Warnings())
	}
}

// VALIDATES: ExtractUpdateCheckFromMap reads 0, 1 (bare string), 1 ([]string),
// and 2+ ([]string and JSON-decoded []any) trusted-key entries via
// configvalue.LeafList, mirroring both UpdateCheckConfig.TrustedKeys and
// SelfUpdateConfig.TrustedKeys.
// PREVENTS: a single configured trusted-key being silently dropped on reload
// when Tree.ToMap delivers a bare string instead of a slice.
func TestExtractUpdateCheckTrustedKeySingleAndMultiple(t *testing.T) {
	pub1, _ := testSigningKeyPair(t)
	pub2, _ := testSigningKeyPair(t)
	k1 := pub1.AuthorizedKey()
	k2 := pub2.AuthorizedKey()

	cases := []struct {
		name string
		raw  any
		want []string
	}{
		{name: "absent", raw: nil, want: nil},
		{name: "single bare string", raw: k1, want: []string{k1}},
		{name: "single string slice", raw: []string{k1}, want: []string{k1}},
		{name: "multiple string slice", raw: []string{k1, k2}, want: []string{k1, k2}},
		{name: "multiple json any slice", raw: []any{k1, k2}, want: []string{k1, k2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ucMap := map[string]any{
				"url": "https://updates.example.com/version.json",
			}
			if tc.raw != nil {
				ucMap["trusted-key"] = tc.raw
			}
			cfg := ExtractUpdateCheckFromMap(map[string]any{
				"system": map[string]any{
					"update-check": ucMap,
				},
			})
			if len(cfg.TrustedKeys) != len(tc.want) {
				t.Fatalf("TrustedKeys len = %d, want %d (%v)", len(cfg.TrustedKeys), len(tc.want), cfg.TrustedKeys)
			}
			if len(cfg.SelfUpdate.TrustedKeys) != len(tc.want) {
				t.Fatalf("SelfUpdate.TrustedKeys len = %d, want %d", len(cfg.SelfUpdate.TrustedKeys), len(tc.want))
			}
			for i := range tc.want {
				if cfg.TrustedKeys[i] != tc.want[i] {
					t.Errorf("TrustedKeys[%d] = %q, want %q", i, cfg.TrustedKeys[i], tc.want[i])
				}
				if cfg.SelfUpdate.TrustedKeys[i] != tc.want[i] {
					t.Errorf("SelfUpdate.TrustedKeys[%d] = %q, want %q", i, cfg.SelfUpdate.TrustedKeys[i], tc.want[i])
				}
			}
		})
	}
}

// VALIDATES: AC-25 and YANG trusted-key bounds -- valid ecdsa-sha2-nistp384
// and ssh-mldsa-87 keys (up to 16) pass LoadConfig while unsupported key types
// (RSA, ECDSA P-256, Ed25519, sk-ssh-ed25519), authorized_keys options,
// malformed lines, and 17 entries are refused.
// PREVENTS: malformed or unsupported keys entering running configuration.
func TestTrustedKeyLeafValidated(t *testing.T) {
	pub, _ := testSigningKeyPair(t)
	mldsaPub, _, err := updatesig.GenerateMLDSA87Key()
	if err != nil {
		t.Fatalf("updatesig.GenerateMLDSA87Key: %v", err)
	}
	cfgPath := filepath.Join(t.TempDir(), "trusted-key.conf")

	validCfg := fmt.Sprintf("system {\n\tupdate-check {\n\t\turl \"https://updates.example.com/version.json\";\n\t\tsource-address auto;\n\t\ttrusted-key %q;\n\t\ttrusted-key %q;\n\t}\n}\n", pub.AuthorizedKey(), mldsaPub.AuthorizedKey())
	if _, err := config.LoadConfig(validCfg, cfgPath, nil); err != nil {
		t.Fatalf("LoadConfig refused valid P-384 and ML-DSA-87 trusted-keys: %v", err)
	}

	// Boundary test: 16 entries accepted, 17 entries refused (max-elements 16).
	var b16 strings.Builder
	b16.WriteString("system {\n\tupdate-check {\n\t\turl \"https://updates.example.com/version.json\";\n\t\tsource-address auto;\n")
	for range 16 {
		k, _ := testSigningKeyPair(t)
		fmt.Fprintf(&b16, "\t\ttrusted-key %q;\n", k.AuthorizedKey())
	}
	b16.WriteString("\t}\n}\n")
	if _, err := config.LoadConfig(b16.String(), cfgPath, nil); err != nil {
		t.Fatalf("LoadConfig refused 16 valid trusted-key entries (last valid bound): %v", err)
	}

	var b17 strings.Builder
	b17.WriteString("system {\n\tupdate-check {\n\t\turl \"https://updates.example.com/version.json\";\n")
	for range 17 {
		k, _ := testSigningKeyPair(t)
		fmt.Fprintf(&b17, "\t\ttrusted-key %q;\n", k.AuthorizedKey())
	}
	b17.WriteString("\t}\n}\n")
	if _, err := config.LoadConfig(b17.String(), cfgPath, nil); err == nil {
		t.Fatal("LoadConfig accepted 17 trusted-key entries, expected max-elements 16 refusal")
	}

	// Direct validator checks for unsupported key types, options, and multi-line lines.
	v := config.UpdateTrustedKeyValidator()
	rejected := []struct {
		name    string
		keyLine string
		wantSub string
	}{
		{"ed25519", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGqep+l01OsktwNyNfjcBKR2uQjq/BZjozb2DIYClNT6 test", "ssh-ed25519"},
		{"rsa", "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQ test", "ssh-rsa"},
		{"ecdsa-p256", "ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTY= test", "ecdsa-sha2-nistp256"},
		{"sk-ed25519", "sk-ssh-ed25519@openssh.com AAAAGnNrLXNzaC1lZDI1NTE5QG9wZW5zc2guY29t test", "sk-ssh-ed25519@openssh.com"},
		{"authorized_keys option", `from="10.0.0.1" ` + pub.AuthorizedKey(), updatesig.KeyTypeECDSAP384},
		{"multiline", pub.AuthorizedKey() + "\n" + pub.AuthorizedKey(), updatesig.KeyTypeECDSAP384},
		{"malformed", "not-a-valid-key", updatesig.KeyTypeECDSAP384},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			err := v.ValidateFn("system/update-check/trusted-key", tc.keyLine)
			if err == nil {
				t.Fatalf("validator accepted %s key line %q", tc.name, tc.keyLine)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("validator error = %q, want substring %q", err.Error(), tc.wantSub)
			}
		})
	}
}

// VALIDATES: config.RegisterServiceBlock("system/update-check", "system update-check")
// isolates an invalid trusted-key block during LoadConfigForStart so ze start
// stays up with sibling config intact, while strict LoadConfig refuses it.
// PREVENTS: a bad trusted-key entry in stored config blocking daemon boot.
func TestInvalidTrustedKeyExcludedAtStartRefusedAtValidate(t *testing.T) {
	const cfg = `system {
	host router1;
	update-check {
		url "https://updates.example.com/version.json";
		source-address auto;
		trusted-key "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQ bad-rsa-key";
	}
}
`
	cfgPath := filepath.Join(t.TempDir(), "bad-trusted-key.conf")

	res, err := config.LoadConfigForStart(cfg, cfgPath, nil)
	if err != nil {
		t.Fatalf("LoadConfigForStart refused config with invalid system/update-check block: %v", err)
	}
	if res.Tree.GetContainerPath("system/update-check") != nil {
		t.Fatal("failing system/update-check block was not removed by LoadConfigForStart")
	}
	sys := res.Tree.GetContainer("system")
	if sys == nil {
		t.Fatal("system container was dropped alongside update-check")
	}
	hostVal, ok := sys.Get("host")
	if !ok || hostVal != "router1" {
		t.Fatalf("system/host = %q (ok=%v), want router1", hostVal, ok)
	}
	if len(res.ExcludedBlocks) != 1 {
		t.Fatalf("ExcludedBlocks len = %d, want 1 (%+v)", len(res.ExcludedBlocks), res.ExcludedBlocks)
	}
	if res.ExcludedBlocks[0].Path != "system/update-check" {
		t.Errorf("ExcludedBlocks[0].Path = %q, want system/update-check", res.ExcludedBlocks[0].Path)
	}
	if res.ExcludedBlocks[0].Service != "system update-check" {
		t.Errorf("ExcludedBlocks[0].Service = %q, want system update-check", res.ExcludedBlocks[0].Service)
	}
	if res.ExcludedBlocks[0].Cause == nil || !strings.Contains(res.ExcludedBlocks[0].Cause.Error(), "ssh-rsa") {
		t.Errorf("ExcludedBlocks[0].Cause = %v, want ssh-rsa refusal", res.ExcludedBlocks[0].Cause)
	}

	// Strict LoadConfig (validate / commit / reload) must still refuse.
	_, loadErr := config.LoadConfig(cfg, cfgPath, nil)
	if loadErr == nil {
		t.Fatal("LoadConfig accepted invalid trusted-key, expected refusal")
	}
	if !errors.Is(loadErr, config.ErrCustomValidation) {
		t.Errorf("LoadConfig error = %v, want ErrCustomValidation", loadErr)
	}
}

// newCountingServer starts a server that answers with handler and counts every
// request it receives. A redirect target an update request must never reach
// is one: it answers as a valid update server would, so a followed redirect
// shows as a count rather than as a failure that could pass for the refusal.
// httptest's TLS servers share one certificate, so a client that trusts one
// TLS server would complete the handshake with any other.
func newCountingServer(t *testing.T, useTLS bool, handler http.HandlerFunc) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	hits := &atomic.Int32{}
	counted := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		handler(w, r)
	})
	var srv *httptest.Server
	if useTLS {
		srv = httptest.NewTLSServer(counted)
	} else {
		srv = httptest.NewServer(counted)
	}
	t.Cleanup(srv.Close)
	return srv, hits
}

// requireUpdateRedirectRefusal fails t unless err is the operator error an
// update request answers for a refused redirect: its problem names target,
// its why names what the redirect leaves, and its fix is fix.
func requireUpdateRedirectRefusal(t *testing.T, err error, target, left, fix string) {
	t.Helper()
	var refusal *opererr.Error
	if !errors.As(err, &refusal) {
		t.Fatalf("refused redirect is not an operator error: %v", err)
	}
	if !strings.Contains(refusal.Problem(), "redirects to "+target) {
		t.Errorf("problem does not name the redirect target %s: %q", target, refusal.Problem())
	}
	if !strings.Contains(refusal.Why(), "leaves "+left) {
		t.Errorf("why does not name what the redirect leaves (%s): %q", left, refusal.Why())
	}
	if refusal.Fix() != fix {
		t.Errorf("fix = %q, want %q", refusal.Fix(), fix)
	}
}

// VALIDATES: the version check follows a redirect within the scheme and host
// of the configured url, and refuses one to another host or from https to
// http with an operator error naming the target and the fix.
// PREVENTS: a manifest request, and the userinfo of the configured url, sent
// to a server nobody configured or over plain http because a server answered
// with a redirect.
// METHOD: the configured server is TLS and redirects /version.json; the
// target counts its requests and answers a valid manifest, so a followed
// redirect is a count above zero. The checker's client keeps its redirect
// policy and only takes the transport that trusts the test certificate.
func TestUpdateCheckRedirectLeavingOriginRefused(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	tests := []struct {
		name      string
		targetTLS bool
		left      func(origin *httptest.Server) string
		fix       func(origin, target *httptest.Server) string
	}{
		{
			name:      "other host",
			targetTLS: true,
			left:      func(origin *httptest.Server) string { return "host " + origin.Listener.Addr().String() },
			fix: func(_, target *httptest.Server) string {
				return "set system update-check url " + target.URL + "/version.json"
			},
		},
		{
			name: "https to http",
			left: func(*httptest.Server) string { return "scheme https" },
			fix: func(origin, _ *httptest.Server) string {
				return "serve the manifest at " + origin.URL + "/version.json over https, with no redirect"
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target, targetHits := newCountingServer(t, tt.targetTLS, func(w http.ResponseWriter, _ *http.Request) {
				writeSignedVersionJSON(t, w, "26.23.11", priv)
			})
			origin, _ := newCountingServer(t, true, func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, target.URL+"/version.json", http.StatusFound)
			})

			uc := mustNewUpdateChecker(t, origin.URL+"/version.json", 86400, []string{pub.AuthorizedKey()})
			uc.flavor = updatesig.FlavorDistro
			uc.client.Transport = origin.Client().Transport
			_, err := uc.fetchVersion(context.Background())
			if err == nil {
				t.Fatal("fetchVersion followed a redirect that leaves the configured origin")
			}
			if targetHits.Load() != 0 {
				t.Fatalf("redirect target received %d requests, want 0", targetHits.Load())
			}
			requireUpdateRedirectRefusal(t, err, target.URL+"/version.json", tt.left(origin), tt.fix(origin, target))

			uc.check(context.Background())
			if !strings.Contains(uc.Status().LastError, "fix: "+tt.fix(origin, target)) {
				t.Errorf("status does not report the refusal and its fix: %q", uc.Status().LastError)
			}
		})
	}
}

// VALIDATES: a redirect within the scheme and host of the configured url is
// still followed by the version check.
// PREVENTS: a redirect policy that refuses every redirect, which would break
// an update server that moves its manifest on the same host.
func TestUpdateCheckRedirectWithinOriginFollowed(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	origin, _ := newCountingServer(t, true, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/version.json" {
			http.Redirect(w, r, "/current/version.json", http.StatusFound)
			return
		}
		writeSignedVersionJSON(t, w, "26.23.11", priv)
	})
	uc := mustNewUpdateChecker(t, origin.URL+"/version.json", 86400, []string{pub.AuthorizedKey()})
	uc.flavor = updatesig.FlavorDistro
	uc.client.Transport = origin.Client().Transport
	ver, err := uc.fetchVersion(context.Background())
	if err != nil {
		t.Fatalf("same-origin redirect refused: %v", err)
	}
	if ver != "26.23.11" {
		t.Errorf("fetchVersion() = %q, want %q", ver, "26.23.11")
	}
}

// TestIsNewerReleaseAndDevGuard verifies that isNewerRelease orders YY.WW.DR
// by ISO year, week, weekday and release within the day, enforces the week,
// weekday and release bounds on both sides, and refuses upgrades whenever
// either side is a non-release stamp ("dev", "dev-YY.WW.DR", or "unknown").
//
// VALIDATES: spec-release-build AC-3, AC-4, AC-5, AC-6, and AC-7 (Q-9).
// PREVENTS: a development build (dev or dev-YY.WW.DR) self-upgrading, a
// release, weekday or week ordering wrongly, or a week or weekday outside its
// bounds passing as a newer release.
func TestIsNewerReleaseAndDevGuard(t *testing.T) {
	cases := []struct {
		name    string
		remote  string
		running string
		want    bool
	}{
		// YY.WW.DR ordering by week, then weekday, then release.
		{"release 1 > nightly 0", "26.39.11", "26.39.10", true},
		{"release 2 > 1", "26.39.12", "26.39.11", true},
		{"release 9 > 2", "26.39.19", "26.39.12", true},
		{"release 2 not newer than 9", "26.39.12", "26.39.19", false},
		{"next weekday > release 9", "26.39.20", "26.39.19", true},
		{"next week > Sunday release 9", "26.40.10", "26.39.79", true},
		{"leap day 2028-02-29 > 2028-02-28", "28.09.21", "28.09.11", true},
		{"year 00.01.11 older than 26.01.41", "26.01.41", "00.01.11", true},
		// Non-release dev and dev-YY.WW.DR guards on either side.
		{"dev running never upgrades", "99.53.41", "dev", false},
		{"dev-dated running never upgrades", "99.53.41", "dev-26.49.41", false},
		{"unknown running never upgrades", "99.53.41", "unknown", false},
		{"dev remote never newer", "dev", "26.40.11", false},
		{"dev-dated remote never newer", "dev-26.49.41", "26.40.11", false},
		// Strict week, weekday and form refusals on either side.
		{"week 99 remote", "99.99.99", "26.40.11", false},
		{"week 53 of 52-week ISO year remote", "27.53.11", "26.09.61", false},
		{"weekday 0 remote", "26.39.00", "26.40.11", false},
		{"weekday 8 remote", "26.39.80", "26.40.11", false},
		{"superseded day-counter form remote", "26.09.28.1", "26.40.11", false},
		{"four-digit year remote", "2026.09.29", "26.40.11", false},
		{"week 53 of 52-week ISO year running", "26.40.21", "27.53.11", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isNewerRelease(tc.remote, tc.running); got != tc.want {
				t.Errorf("isNewerRelease(%q, %q) = %v, want %v", tc.remote, tc.running, got, tc.want)
			}
		})
	}
}
