// Design: docs/guide/config-archive.md -- archive credentials, secret masking, and upload validation
// Related: register_config_archive_credentials.go -- the registration

package fixture

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
)

const (
	archiveFixtureHost      = "ci-archive-creds"
	archiveCredsName        = "offsite"
	archiveCredsUser        = "backup"
	archiveCredsPass        = "s3cret:val"
	archiveCredsUploadPath  = "/upload"
	archiveFixtureMaskText  = "/* SECRET-DATA */"
	archiveCredsDollar9Mark = "$9$"
)

type capturedArchiveUpload struct {
	method          string
	path            string
	contentType     string
	archiveFilename string
	hasBasicAuth    bool
	user            string
	pass            string
	body            string
}

type archiveUploadRecorder struct {
	mu      sync.Mutex
	uploads []capturedArchiveUpload
}

func (r *archiveUploadRecorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		http.Error(w, "read body failed", http.StatusInternalServerError)
		return
	}
	user, pass, ok := req.BasicAuth()

	r.mu.Lock()
	r.uploads = append(r.uploads, capturedArchiveUpload{
		method:          req.Method,
		path:            req.URL.Path,
		contentType:     req.Header.Get("Content-Type"),
		archiveFilename: req.Header.Get("X-Archive-Filename"),
		hasBasicAuth:    ok,
		user:            user,
		pass:            pass,
		body:            string(body),
	})
	r.mu.Unlock()

	w.WriteHeader(http.StatusOK)
}

func (r *archiveUploadRecorder) snapshot() []capturedArchiveUpload {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]capturedArchiveUpload, len(r.uploads))
	copy(out, r.uploads)
	return out
}

// configArchiveCredentials proves end-to-end through a live ze daemon and real
// ze CLI commands that:
//  1. `ze config archive offsite` uploads to a loopback HTTP receiver with
//     HTTP Basic auth matching `username` and `password` (including a colon in
//     the password), `X-Archive-Filename`, and a `$9$`-encoded body that never
//     carries the plaintext password.
//  2. `ze config show` and live `show config running | json` mask `password` to
//     `/* SECRET-DATA */`, keep `username` clear, and never print plaintext.
//  3. `ze config fmt` emits `$9$` for `password` and never prints plaintext.
//  4. `ze config validate -` refuses URL userinfo (redacting the secret) and
//     non-loopback plain `http://` (suggesting `https://`).
func configArchiveCredentials(ctx context.Context, args []string) error {
	recorder := &archiveUploadRecorder{}
	srv := httptest.NewServer(recorder)
	defer srv.Close()

	uploadURL := srv.URL + archiveCredsUploadPath
	daemon, cliEnv, err := startFixtureDaemon(ctx, args, configArchiveCredentialsConfig(uploadURL))
	if err != nil {
		return err
	}
	defer daemon.stop() //nolint:errcheck // fixture teardown, so a stop failure changes no assertion

	if err := verifyArchiveUploadWithBasicAuth(ctx, cliEnv, recorder, uploadURL); err != nil {
		return err
	}

	configPath := filepath.Join(daemon.workdir, "ze.conf")
	if err := verifyArchiveShowAndRunningMasking(ctx, cliEnv, configPath); err != nil {
		return err
	}
	if err := verifyArchiveFmtEncoding(ctx, cliEnv, configPath); err != nil {
		return err
	}
	if err := verifyArchiveValidateRefusals(ctx, cliEnv); err != nil {
		return err
	}

	fmt.Println("OK: config archive credentials verified (Basic auth upload, $9$ body/fmt, /* SECRET-DATA */ show/running, userinfo and remote http refused)")
	return nil
}

func verifyArchiveUploadWithBasicAuth(ctx context.Context, cliEnv []string, recorder *archiveUploadRecorder, uploadURL string) error {
	code, stdout, stderr, runErr := runCaptured(ctx, cliEnv, "", "ze", "config", "archive", archiveCredsName)
	if runErr != nil {
		return fmt.Errorf("ze config archive %s failed to run: %w\n%s%s", archiveCredsName, runErr, stdout, stderr)
	}
	if code != 0 {
		return fmt.Errorf("ze config archive %s exit=%d, want 0\n%s%s", archiveCredsName, code, stdout, stderr)
	}

	uploads := recorder.snapshot()
	if len(uploads) != 1 {
		return fmt.Errorf("receiver saw %d requests, want 1", len(uploads))
	}
	got := uploads[0]
	if got.method != http.MethodPost {
		return fmt.Errorf("archive HTTP method = %q, want %q", got.method, http.MethodPost)
	}
	if got.path != archiveCredsUploadPath {
		return fmt.Errorf("archive HTTP path = %q, want %q", got.path, archiveCredsUploadPath)
	}
	if got.contentType != "text/plain" {
		return fmt.Errorf("archive Content-Type = %q, want text/plain", got.contentType)
	}
	if !got.hasBasicAuth {
		return fmt.Errorf("archive request missing Authorization: Basic header")
	}
	if got.user != archiveCredsUser {
		return fmt.Errorf("archive Basic auth user = %q, want %q", got.user, archiveCredsUser)
	}
	if got.pass != archiveCredsPass {
		return fmt.Errorf("archive Basic auth password mismatch (got len %d, want len %d)", len(got.pass), len(archiveCredsPass))
	}
	if got.archiveFilename == "" {
		return fmt.Errorf("archive X-Archive-Filename header is empty")
	}
	if !strings.HasSuffix(got.archiveFilename, ".conf") {
		return fmt.Errorf("archive X-Archive-Filename = %q, want .conf suffix", got.archiveFilename)
	}
	if !strings.Contains(got.body, archiveCredsDollar9Mark) {
		return fmt.Errorf("archive body missing %s encoded password:\n%s", archiveCredsDollar9Mark, got.body)
	}
	if strings.Contains(got.body, archiveCredsPass) {
		return fmt.Errorf("archive body leaked plaintext password:\n%s", got.body)
	}
	if !strings.Contains(got.body, archiveCredsUser) {
		return fmt.Errorf("archive body missing username %q:\n%s", archiveCredsUser, got.body)
	}
	if !strings.Contains(got.body, uploadURL) {
		return fmt.Errorf("archive body missing upload URL %q:\n%s", uploadURL, got.body)
	}
	return nil
}

func verifyArchiveShowAndRunningMasking(ctx context.Context, cliEnv []string, configPath string) error {
	code, stdout, stderr, runErr := runCaptured(ctx, cliEnv, "", "ze", "config", "show", configPath, "system", "archive", archiveCredsName)
	if runErr != nil {
		return fmt.Errorf("ze config show failed to run: %w\n%s%s", runErr, stdout, stderr)
	}
	if code != 0 {
		return fmt.Errorf("ze config show exit=%d, want 0\n%s%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, archiveFixtureMaskText) {
		return fmt.Errorf("ze config show did not mask archive password with %s:\n%s", archiveFixtureMaskText, stdout)
	}
	if !strings.Contains(stdout, archiveCredsUser) {
		return fmt.Errorf("ze config show missing archive username %q:\n%s", archiveCredsUser, stdout)
	}
	if strings.Contains(stdout+stderr, archiveCredsPass) {
		return fmt.Errorf("ze config show leaked plaintext archive password:\n%s%s", stdout, stderr)
	}

	code, stdout, stderr, runErr = runCaptured(ctx, cliEnv, "", "ze", "cli", "-c", "show config running | json")
	if runErr != nil {
		return fmt.Errorf("show config running | json failed to run: %w\n%s%s", runErr, stdout, stderr)
	}
	if code != 0 {
		return fmt.Errorf("show config running | json exit=%d, want 0\n%s%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, archiveFixtureMaskText) {
		return fmt.Errorf("show config running | json did not mask archive password with %s:\n%s", archiveFixtureMaskText, stdout)
	}
	if !strings.Contains(stdout, archiveCredsUser) {
		return fmt.Errorf("show config running | json missing archive username %q:\n%s", archiveCredsUser, stdout)
	}
	if strings.Contains(stdout+stderr, archiveCredsPass) {
		return fmt.Errorf("show config running | json leaked plaintext archive password:\n%s%s", stdout, stderr)
	}
	return nil
}

func verifyArchiveFmtEncoding(ctx context.Context, cliEnv []string, configPath string) error {
	code, stdout, stderr, runErr := runCaptured(ctx, cliEnv, "", "ze", "config", "fmt", configPath)
	if runErr != nil {
		return fmt.Errorf("ze config fmt failed to run: %w\n%s%s", runErr, stdout, stderr)
	}
	if code != 0 {
		return fmt.Errorf("ze config fmt exit=%d, want 0\n%s%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, archiveCredsDollar9Mark) {
		return fmt.Errorf("ze config fmt missing %s encoded password:\n%s", archiveCredsDollar9Mark, stdout)
	}
	if !strings.Contains(stdout, archiveCredsUser) {
		return fmt.Errorf("ze config fmt missing username %q:\n%s", archiveCredsUser, stdout)
	}
	if strings.Contains(stdout+stderr, archiveCredsPass) {
		return fmt.Errorf("ze config fmt leaked plaintext password:\n%s%s", stdout, stderr)
	}
	return nil
}

func verifyArchiveValidateRefusals(ctx context.Context, cliEnv []string) error {
	const leakMarker = "s3cret-leak"
	userinfoCfg := "system {\n\tarchive offsite {\n\t\tlocation \"https://backup:" + leakMarker + "@archive.example.com/configs\";\n\t\tsource-address auto;\n\t}\n}\n"
	code, stdout, stderr, runErr := runCaptured(ctx, cliEnv, userinfoCfg, "ze", "config", "validate", "-")
	if runErr != nil {
		return fmt.Errorf("ze config validate (userinfo) failed to run: %w\n%s%s", runErr, stdout, stderr)
	}
	if code != 1 {
		return fmt.Errorf("ze config validate (userinfo) exit=%d, want 1\n%s%s", code, stdout, stderr)
	}
	combined := stdout + stderr
	if strings.Contains(combined, leakMarker) {
		return fmt.Errorf("ze config validate (userinfo) echoed secret %q:\n%s", leakMarker, combined)
	}
	for _, want := range []string{"system/archive[offsite]/location", "username", "password"} {
		if !strings.Contains(combined, want) {
			return fmt.Errorf("ze config validate (userinfo) missing %q in diagnostic:\n%s", want, combined)
		}
	}

	remoteHTTPCfg := "system {\n\tarchive offsite {\n\t\tlocation \"http://archive.example.com/configs\";\n\t\tsource-address auto;\n\t}\n}\n"
	code, stdout, stderr, runErr = runCaptured(ctx, cliEnv, remoteHTTPCfg, "ze", "config", "validate", "-")
	if runErr != nil {
		return fmt.Errorf("ze config validate (remote http) failed to run: %w\n%s%s", runErr, stdout, stderr)
	}
	if code != 1 {
		return fmt.Errorf("ze config validate (remote http) exit=%d, want 1\n%s%s", code, stdout, stderr)
	}
	combined = stdout + stderr
	for _, want := range []string{"system/archive[offsite]/location", "https://archive.example.com/configs", addrLoopback} {
		if !strings.Contains(combined, want) {
			return fmt.Errorf("ze config validate (remote http) missing %q in diagnostic:\n%s", want, combined)
		}
	}
	return nil
}

func configArchiveCredentialsConfig(uploadURL string) string {
	return `system {
    host ` + archiveFixtureHost + `
    archive ` + archiveCredsName + ` {
        location "` + uploadURL + `";
        source-address auto;
        username "` + archiveCredsUser + `";
        password "` + archiveCredsPass + `";
    }
    authentication {
        user ci {
            password "$PASSWORD_HASH"
            profile [ admin ]
        }
    }
    authorization {
        profile admin { run { default-action allow; } edit { default-action allow; } }
    }
}
`
}
