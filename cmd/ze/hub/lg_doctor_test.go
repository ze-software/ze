//go:build ze_lg

// Design: docs/architecture/pki/tls-listeners.md -- each looking-glass entry chooses HTTPS or HTTP, one rule for start, reload and doctor

package hub

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/doctor"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/resolve"
)

// lgListenerDoctor returns the registered looking-glass listener check, after
// proving it declares each code it reports and that each code is explained.
func lgListenerDoctor(t *testing.T) diagnostic.DoctorCheck {
	t.Helper()
	diagnostic.RegisterBuiltinCodes()
	for _, check := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhaseParsedConfig) {
		if check.Name != "lg-listener-protocol" {
			continue
		}
		for _, code := range []string{
			diagnostic.CodeConfigLGInvalid,
			codeDoctorLGListenUnreadable,
			codeDoctorLGTLSUnservable,
			codeDoctorLGPlainHTTP,
		} {
			if !slices.Contains(check.Codes, code) {
				t.Fatalf("the looking-glass listener check does not declare %s", code)
			}
			meta := diagnostic.Lookup(code)
			if meta == nil {
				t.Fatalf("%s has no explanation for `ze show diagnostic`", code)
			}
			if meta.Title == "" {
				t.Fatalf("%s has an explanation with no title", code)
			}
		}
		return check
	}
	t.Fatal("the looking-glass listener check is absent from the parsed-config doctor registry")
	return diagnostic.DoctorCheck{}
}

// lgOneFinding fails unless diags is one finding of code at severity, and
// returns it.
func lgOneFinding(t *testing.T, diags []diagnostic.Diagnostic, code string, severity diagnostic.Severity) diagnostic.Diagnostic {
	t.Helper()
	if len(diags) != 1 {
		t.Fatalf("got %d findings, want one: %+v", len(diags), diags)
	}
	if diags[0].Code != code {
		t.Fatalf("finding code = %s, want %s: %+v", diags[0].Code, code, diags[0])
	}
	if diags[0].Severity != severity {
		t.Fatalf("finding severity = %s, want %s: %+v", diags[0].Severity, severity, diags[0])
	}
	return diags[0]
}

func TestDoctorReportsLGListenerProtocol(t *testing.T) {
	// VALIDATES: `ze doctor` reports, through its registered post-config
	// check, each looking-glass answer the operator has to act on, decided by
	// the start path's own planLGTransports: an entry that left tls unset and
	// serves plain HTTP for want of a certificate (a warning naming the entry
	// and the fix), an entry that says `tls true` with no certificate (the
	// refusal ze starts with), and an unreadable ze.looking-glass.listen. A
	// store, a named certificate or `tls false` reports nothing.
	// PREVENTS: a looking glass quietly serving HTTP that doctor calls healthy,
	// and a doctor rule that disagrees with what ze does with the same config.
	check := lgListenerDoctor(t)
	const addr = "127.0.0.1:3443"
	entry := func(leaves map[string]any) map[string]any {
		server := map[string]any{"ip": "127.0.0.1", "port": "3443"}
		maps.Copy(server, leaves)
		return map[string]any{"secure": server}
	}
	enabled := map[string]any{"enabled": "true", "auth-mode": "open"}

	t.Run("an unset leaf with no store and no name serves HTTP, with a warning", func(t *testing.T) {
		diags := check.Check(diagnostic.DoctorCheckContext{Tree: lgEntriesTree(enabled, entry(nil))})
		diag := lgOneFinding(t, diags, codeDoctorLGPlainHTTP, diagnostic.SeverityWarning)
		for _, want := range []string{addr, "plain HTTP", "tls leaf is unset"} {
			if !strings.Contains(diag.Message, want) {
				t.Fatalf("message %q does not name %q", diag.Message, want)
			}
		}
		for _, want := range []string{"ze init", "tls false"} {
			if !strings.Contains(diag.Fix, want) {
				t.Fatalf("fix %q does not name %q", diag.Fix, want)
			}
		}
	})

	t.Run("a store keeps the self-signed certificate, so the unset leaf serves HTTPS", func(t *testing.T) {
		diags := check.Check(diagnostic.DoctorCheckContext{Tree: lgEntriesTree(enabled, entry(nil)), Store: lgBlobStorage(t)})
		if len(diags) != 0 {
			t.Fatalf("a looking glass that serves HTTPS was reported: %+v", diags)
		}
	})

	t.Run("a named certificate serves HTTPS without a store", func(t *testing.T) {
		block := map[string]any{"enabled": "true", "auth-mode": "open", "certificate": "lg-cert"}
		diags := check.Check(diagnostic.DoctorCheckContext{Tree: lgEntriesTree(block, entry(nil))})
		if len(diags) != 0 {
			t.Fatalf("a looking glass that presents a named certificate was reported: %+v", diags)
		}
	})

	t.Run("tls false asked for HTTP and owes no finding", func(t *testing.T) {
		diags := check.Check(diagnostic.DoctorCheckContext{Tree: lgEntriesTree(enabled, entry(map[string]any{"tls": "false"}))})
		if len(diags) != 0 {
			t.Fatalf("an entry that asked for HTTP was reported: %+v", diags)
		}
	})

	t.Run("tls true with no certificate is the refusal ze starts with", func(t *testing.T) {
		diags := check.Check(diagnostic.DoctorCheckContext{Tree: lgEntriesTree(enabled, entry(map[string]any{"tls": "true"}))})
		diag := lgOneFinding(t, diags, codeDoctorLGTLSUnservable, diagnostic.SeverityError)
		_, startErr := planLGTransports(zeconfig.LGAuthModeOpen, []lgListener{{addr: addr, tls: zeconfig.LGServerTLSRequired}}, "", nil, false)
		if startErr == nil {
			t.Fatal("the start path must refuse a tls true entry with no certificate")
		}
		if !strings.Contains(startErr.Error(), diag.Fix) {
			t.Fatalf("doctor fix %q is not the fix of the start refusal %v", diag.Fix, startErr)
		}
	})

	t.Run("an unreadable ze.looking-glass.listen is reported", func(t *testing.T) {
		if err := env.Set("ze.looking-glass.listen", "not-an-endpoint"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = env.Set("ze.looking-glass.listen", "") })
		diags := check.Check(diagnostic.DoctorCheckContext{Tree: lgEntriesTree(enabled, entry(nil))})
		diag := lgOneFinding(t, diags, codeDoctorLGListenUnreadable, diagnostic.SeverityError)
		if !strings.Contains(diag.Message, "not-an-endpoint") {
			t.Fatalf("the finding must name the value: %+v", diag)
		}
		if diag.Actual == nil {
			t.Fatalf("the finding must carry the parse error: %+v", diag)
		}
		if !strings.Contains(diag.Fix, "ze.looking-glass.listen") {
			t.Fatalf("the fix must name the variable to correct: %+v", diag)
		}
	})

	t.Run("a config that starts no looking glass reports nothing", func(t *testing.T) {
		diags := check.Check(diagnostic.DoctorCheckContext{Tree: lgEntriesTree(nil, entry(nil))})
		if len(diags) != 0 {
			t.Fatalf("a dormant block was reported: %+v", diags)
		}
	})
}

// VALIDATES: AC-17, AC-21 -- doctor runs LG auth-mode and endpoint exposure
// checks at DoctorPhaseParsedConfig ahead of strict ReadConfig, reports
// config-lg-invalid once per offending address without duplicating, preserves
// doctor-lg-plain-http for open/loopback fallback, borrows a daemon's memory
// store without closing it (allowing inherited HTTPS), and refuses inherited
// non-loopback credential mode when the daemon is storeless.
// PREVENTS: invalid auth-mode hiding behind ReadConfig refusal, duplicate
// config-lg-invalid diagnostics, or doctor closing a live daemon's store.
func TestLGDoctorReportsAuthModeAndPlaintextExposure(t *testing.T) {
	runDaemonDoctor := func(t *testing.T, args ...string) diagnostic.DoctorResult {
		t.Helper()
		ans := doctor.Answer(commandtest.Args(args...), nil)
		if ans.Diagnostic != "" {
			t.Fatalf("doctor.Answer diagnostic: %s", ans.Diagnostic)
		}
		raw, err := json.Marshal(ans.Payload)
		if err != nil {
			t.Fatalf("marshal doctor payload: %v", err)
		}
		var res diagnostic.DoctorResult
		if err := json.Unmarshal(raw, &res); err != nil {
			t.Fatalf("unmarshal doctor result: %v", err)
		}
		return res
	}

	writeConfined := func(t *testing.T, content string) string {
		t.Helper()
		dir := t.TempDir()
		if realDir, err := filepath.EvalSymlinks(dir); err == nil {
			dir = realDir
		}
		origDir := env.Get("ze.config.dir")
		if err := env.Set("ze.config.dir", dir); err != nil {
			t.Fatalf("set ze.config.dir: %v", err)
		}
		t.Cleanup(func() { _ = env.Set("ze.config.dir", origDir) })
		p := filepath.Join(dir, "lg-doctor.conf")
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}
		return p
	}

	t.Run("unset auth-mode is reported at parsed-config phase", func(t *testing.T) {
		p := writeConfined(t, "environment {\n\tlooking-glass {\n\t\tenabled true;\n\t\tserver main { ip 127.0.0.1; port 18441; }\n\t}\n}\n")
		t.Cleanup(doctor.SetDaemonStore(nil))
		res := runDaemonDoctor(t, "--json", "config", p)
		var count int
		for _, d := range res.Diagnostics {
			if d.Code == diagnostic.CodeConfigLGInvalid {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("config-lg-invalid count = %d, want 1: %+v", count, res.Diagnostics)
		}
	})

	t.Run("mixed credential endpoints emit one config-lg-invalid per offending address and preserve plain-http on loopback", func(t *testing.T) {
		p := writeConfined(t, `environment {
	looking-glass {
		enabled true;
		auth-mode user;
		server bad-explicit { ip 0.0.0.0; port 18442; tls false; }
		server bad-inherited { ip 192.0.2.1; port 18443; }
		server ok-loopback { ip 127.0.0.1; port 18444; }
	}
}
`)
		// Storeless daemon: both non-loopback entries fail with config-lg-invalid;
		// loopback inherited falls back with doctor-lg-plain-http warning.
		t.Cleanup(doctor.SetDaemonStore(nil))
		res := runDaemonDoctor(t, "--json", "config", p)

		var invalidAddrs, plainAddrs []string
		for _, d := range res.Diagnostics {
			switch d.Code {
			case diagnostic.CodeConfigLGInvalid:
				invalidAddrs = append(invalidAddrs, d.Message)
			case codeDoctorLGPlainHTTP:
				plainAddrs = append(plainAddrs, d.Message)
			}
		}
		if len(invalidAddrs) != 2 {
			t.Fatalf("config-lg-invalid count = %d, want 2 (once per non-loopback address): %+v", len(invalidAddrs), invalidAddrs)
		}
		joined := strings.Join(invalidAddrs, "\n")
		for _, want := range []string{"0.0.0.0:18442", "192.0.2.1:18443"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("expected %s in config-lg-invalid findings: %s", want, joined)
			}
		}
		if len(plainAddrs) != 1 || !strings.Contains(plainAddrs[0], "127.0.0.1:18444") {
			t.Fatalf("expected one doctor-lg-plain-http warning for 127.0.0.1:18444, got %+v", plainAddrs)
		}
	})

	t.Run("memory-store daemon reads active config without closing store and permits inherited HTTPS", func(t *testing.T) {
		memStore := storage.CreateMemory()
		t.Cleanup(func() { _ = memStore.Close() })
		const cfg = `environment {
	looking-glass {
		enabled true;
		auth-mode user;
		server remote { ip 0.0.0.0; port 18445; }
	}
}
`
		if err := memStore.WriteFile(resolve.DefaultConfigName, []byte(cfg), 0o600); err != nil {
			t.Fatalf("seed memory store: %v", err)
		}
		t.Cleanup(doctor.SetDaemonStore(memStore))

		res := runDaemonDoctor(t, "--json")
		for _, d := range res.Diagnostics {
			if d.Code == diagnostic.CodeConfigLGInvalid || d.Code == codeDoctorLGTLSUnservable {
				t.Fatalf("memory-backed daemon must allow inherited HTTPS for 0.0.0.0:18445, got %+v", d)
			}
		}
		if _, err := memStore.ReadFile(resolve.DefaultConfigName); err != nil {
			t.Fatalf("doctor closed or corrupted the borrowed daemon memory store: %v", err)
		}
	})
}
