// VALIDATES: the doctor check over the local certificate authority root reports
// absence, an unreadable pair and an approaching expiry, each under its own
// code, and is registered with those codes (AC-11).
// PREVENTS: a root that quietly disappears or expires under a fleet that still
// trusts it, and a code an operator cannot look up because the central code
// table lost the entry.
package pki

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/zefs"
)

// caRootDiagnostic runs the check over one store and returns the single
// diagnostic it reported, failing the test when the count is not one.
func caRootDiagnostic(t *testing.T, store storage.Storage) diagnostic.Diagnostic {
	t.Helper()

	diags := checkCARoot(diagnostic.DoctorCheckContext{Store: store})
	if len(diags) != 1 {
		t.Fatalf("check reported %d diagnostics, want 1: %v", len(diags), diags)
	}
	return diags[0]
}

// atRootAge runs the check with the clock moved to age past the root's
// NotBefore, so the boundary cases are reached without minting a certificate
// the production path would never issue.
func atRootAge(t *testing.T, store storage.Storage, remaining time.Duration) []diagnostic.Diagnostic {
	t.Helper()

	root, err := LoadOrGenerateRoot(store)
	if err != nil {
		t.Fatalf("LoadOrGenerateRoot: %v", err)
	}
	at := root.Certificate().NotAfter.Add(-remaining)
	caRootNow = func() time.Time { return at }
	t.Cleanup(func() { caRootNow = time.Now })

	return checkCARoot(diagnostic.DoctorCheckContext{Store: store})
}

func TestCARootDoctorCheck(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		store, _ := newRootStore(t)

		diag := caRootDiagnostic(t, store)
		if diag.Code != codeDoctorPKICARootMissing {
			t.Fatalf("code = %q, want %q", diag.Code, codeDoctorPKICARootMissing)
		}
		if diag.Severity != diagnostic.SeverityWarning {
			t.Fatalf("severity = %q, want warning", diag.Severity)
		}
	})

	t.Run("half written", func(t *testing.T) {
		store, _ := newRootStore(t)
		if _, err := LoadOrGenerateRoot(store); err != nil {
			t.Fatalf("LoadOrGenerateRoot: %v", err)
		}
		if err := store.Remove(zefs.KeyCAKey.Pattern); err != nil {
			t.Fatalf("remove the stored root key: %v", err)
		}

		diag := caRootDiagnostic(t, store)
		if diag.Code != diagnostic.CodeDoctorTLSInvalid {
			t.Fatalf("code = %q, want %q", diag.Code, diagnostic.CodeDoctorTLSInvalid)
		}
		if diag.Severity != diagnostic.SeverityError {
			t.Fatalf("severity = %q, want error", diag.Severity)
		}
	})

	t.Run("unreadable", func(t *testing.T) {
		store, _ := newRootStore(t)
		for _, key := range []string{zefs.KeyCACert.Pattern, zefs.KeyCAKey.Pattern} {
			if err := store.WriteFile(key, []byte("not a certificate"), fs.FileMode(0o600)); err != nil {
				t.Fatalf("write %s: %v", key, err)
			}
		}

		diag := caRootDiagnostic(t, store)
		if diag.Code != diagnostic.CodeDoctorTLSInvalid {
			t.Fatalf("code = %q, want %q", diag.Code, diagnostic.CodeDoctorTLSInvalid)
		}
		if diag.Severity != diagnostic.SeverityError {
			t.Fatalf("severity = %q, want error", diag.Severity)
		}
	})

	t.Run("healthy", func(t *testing.T) {
		store, _ := newRootStore(t)
		if _, err := LoadOrGenerateRoot(store); err != nil {
			t.Fatalf("LoadOrGenerateRoot: %v", err)
		}

		diags := checkCARoot(diagnostic.DoctorCheckContext{Store: store})
		if len(diags) != 0 {
			t.Fatalf("a fresh root reported %v", diags)
		}
	})

	t.Run("the last second before the warning window", func(t *testing.T) {
		store, _ := newRootStore(t)

		diags := atRootAge(t, store, caRootExpiryWarnWindow)
		if len(diags) != 0 {
			t.Fatalf("exactly %v remaining reported %v", caRootExpiryWarnWindow, diags)
		}
	})

	t.Run("inside the warning window", func(t *testing.T) {
		store, _ := newRootStore(t)

		diags := atRootAge(t, store, caRootExpiryWarnWindow-time.Second)
		if len(diags) != 1 {
			t.Fatalf("check reported %d diagnostics, want 1: %v", len(diags), diags)
		}
		if diags[0].Code != codeDoctorPKICARootExpiry {
			t.Fatalf("code = %q, want %q", diags[0].Code, codeDoctorPKICARootExpiry)
		}
		if diags[0].Severity != diagnostic.SeverityWarning {
			t.Fatalf("severity = %q, want warning", diags[0].Severity)
		}
	})

	t.Run("expired", func(t *testing.T) {
		store, _ := newRootStore(t)

		diags := atRootAge(t, store, -time.Second)
		if len(diags) != 1 {
			t.Fatalf("check reported %d diagnostics, want 1: %v", len(diags), diags)
		}
		if diags[0].Code != codeDoctorPKICARootExpiry {
			t.Fatalf("code = %q, want %q", diags[0].Code, codeDoctorPKICARootExpiry)
		}
		if diags[0].Severity != diagnostic.SeverityError {
			t.Fatalf("severity = %q, want error", diags[0].Severity)
		}
	})

	t.Run("no store", func(t *testing.T) {
		// VALIDATES: AC-24, a run with no store refuses the CA root by name in
		// one warning; the run's exit is decided by the storage diagnostic.
		diag := caRootDiagnostic(t, nil)
		if diag.Code != diagnostic.CodeDoctorStorageUnavailable {
			t.Fatalf("code = %q, want %q", diag.Code, diagnostic.CodeDoctorStorageUnavailable)
		}
		if diag.Severity != diagnostic.SeverityWarning {
			t.Fatalf("severity = %q, want warning", diag.Severity)
		}
		if !strings.Contains(diag.Message, "certificate authority root") {
			t.Fatalf("message = %q, want the feature named", diag.Message)
		}
	})
}

func TestCARootDoctorCheckRegistered(t *testing.T) {
	var found *diagnostic.DoctorCheck
	checks := diagnostic.DoctorChecksForPhase(caRootDoctorCheck.Phase)
	for i := range checks {
		if checks[i].Name == caRootDoctorCheck.Name {
			found = &checks[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("doctor check %q is not registered for phase %q", caRootDoctorCheck.Name, caRootDoctorCheck.Phase)
	}

	// The codes are declared in a central table many sessions edit at once, so
	// assert they are REGISTERED rather than merely spelled here.
	diagnostic.RegisterBuiltinCodes()
	codes := []string{
		codeDoctorPKICARootMissing,
		codeDoctorPKICARootExpiry,
		diagnostic.CodeDoctorTLSInvalid,
	}
	for _, code := range codes {
		if diagnostic.Lookup(code) == nil {
			t.Errorf("diagnostic code %q is not registered", code)
		}
		if !slices.Contains(found.Codes, code) {
			t.Errorf("the check does not declare code %q", code)
		}
	}
}

// VALIDATES: local doctor inspects only the selected source and only as a
// reader. Runtime doctor uses the boot result even after the files disappear.
func TestDoctorUsesSelectedLocalCASource(t *testing.T) {
	path := filepath.Join(doctorCAParent(t), "issuer")
	tree := doctorLocalCASource(path)
	ctx := diagnostic.DoctorCheckContext{Tree: tree}
	requireFinding := func(findings []diagnostic.Diagnostic, code, messagePart string) {
		t.Helper()
		if len(findings) != 1 || findings[0].Code != code || !strings.Contains(findings[0].Message, messagePart) {
			t.Fatalf("findings = %+v, want %s mentioning %q", findings, code, messagePart)
		}
	}

	requireFinding(checkCARoot(ctx), codeDoctorPKICARootMissing, path)
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("doctor created the selected directory: stat = %v", err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	template := testLocalCATemplate()
	template.NotAfter = template.NotBefore.Add(2 * caRootExpiryWarnWindow)
	certPEM, keyPEM := testLocalCAPair(t, template)
	certPath := filepath.Join(path, "ca-cert.pem")
	keyPath := filepath.Join(path, "ca-key.pem")
	if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	requireFinding(checkCARoot(ctx), diagnostic.CodeDoctorTLSInvalid, keyPath)
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	source, err := ParseLocalCASource(tree)
	if err != nil {
		t.Fatal(err)
	}
	inspection, err := source.Inspect(nil)
	if err != nil {
		t.Fatal(err)
	}
	requireFinding(checkCARoot(ctx), codeDoctorPKICARootStatus, path)
	t.Cleanup(PublishLocalCAObservation(source, inspection.Root(), nil))
	if err := os.Chmod(path, 0o777); err != nil {
		t.Fatal(err)
	}
	if findings := checkCARoot(ctx); len(findings) != 0 {
		t.Fatalf("parsed-config doctor reopened the accepted source: %+v", findings)
	}
	requireFinding(checkRuntimeCARoot(diagnostic.DoctorCheckContext{}), codeDoctorPKICARootStatus, path)
	other := filepath.Join(path, "operator-supplied")
	ctx.Tree = doctorLocalCASource(other)
	requireFinding(checkCARoot(ctx), codeDoctorPKICARootStatus, "host readiness is unverified")
}

// PREVENTS: a running daemon without an issuer authorizing a read of another
// directory on the daemon validation route.
func TestLocalCAValidationAgreesAcrossEntryPoints(t *testing.T) {
	path := doctorCAParent(t)
	if err := os.Chmod(path, 0o777); err != nil {
		t.Fatal(err)
	}
	tree := doctorLocalCASource(path)
	local := validateLocalCATarget(tree, "router.conf", config.LocalFileValidationContext())
	if len(local) != 1 || local[0].Severity != diagnostic.SeverityError || !strings.Contains(local[0].Message, path) {
		t.Fatalf("local readiness = %+v, want a refusal naming the directory", local)
	}
	if findings := config.ValidateTarget(tree, "router.conf", config.DetachedValidationContext()); len(findings) != 0 {
		t.Fatalf("detached validation inspected the location: %+v", findings)
	}
	active, err := ParseLocalCASource(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(PublishLocalCAObservation(active, nil, errors.New("synthetic CA boot refusal")))
	remote := config.ValidateTarget(tree, "router.conf", config.DaemonValidationContext(false))
	if len(remote) != 1 || remote[0].Severity != diagnostic.SeverityInfo || !strings.Contains(remote[0].Message, "host readiness is unverified") {
		t.Fatalf("daemon readiness = %+v, want a structural verdict with no host file read", remote)
	}
}

// VALIDATES: a parsed-config doctor recognizes inactive declarations before
// pruning and gives expiry the same diagnostic code for an explicit source.
func TestDoctorClassifiesInactiveAndExpiredLocalCA(t *testing.T) {
	template := testLocalCATemplate()
	template.NotAfter = time.Now().Add(-time.Hour)
	template.NotBefore = template.NotAfter.Add(-time.Hour)
	cert, key := testLocalCAPair(t, template)
	tree := config.NewTree()
	selection := tree.GetOrCreateContainer("pki").GetOrCreateContainer("local-ca")
	selection.Set("type", "blob")
	selection.Set("blob", string(cert)+string(key))
	ctx := diagnostic.DoctorCheckContext{Tree: tree}
	findings := checkCARoot(ctx)
	if len(findings) != 1 || findings[0].Code != codeDoctorPKICARootExpiry || findings[0].Severity != diagnostic.SeverityError {
		t.Fatalf("explicit expired CA findings = %+v", findings)
	}
	if !strings.Contains(findings[0].Message, "offline caller (effective UID") || strings.Contains(findings[0].Help, pemBlockPrivateKey) {
		t.Fatalf("explicit expiry finding lacked inspection context or disclosed a key: %+v", findings[0])
	}
	for _, date := range []time.Time{template.NotBefore, template.NotAfter} {
		if !strings.Contains(findings[0].Help, date.UTC().Format(time.RFC3339)) {
			t.Fatalf("explicit expiry finding omits validity date %s: %+v", date, findings[0])
		}
	}
	ctx.TargetStore = diagnostic.TargetStoreAbsent
	selection.SetInactive(true)
	findings = checkCARoot(ctx)
	if len(findings) != 1 || findings[0].Code != diagnostic.CodeDoctorStorageUnavailable || findings[0].Severity != diagnostic.SeverityWarning {
		t.Fatalf("inactive CA should report only the default store warning: %+v", findings)
	}
	finding := findings[0]
	if !strings.Contains(finding.Message, "certificate authority root: refused") || !strings.Contains(finding.Help, "storeless stdin start can create a process-local CA") {
		t.Fatalf("default store warning should explain the inspection refusal and eligible start: %+v", finding)
	}
	text := finding.Message + finding.Help + finding.Fix
	for _, inactive := range []string{"pki local-ca blob", template.NotAfter.UTC().Format(time.RFC3339), pemBlockPrivateKey} {
		if strings.Contains(text, inactive) {
			t.Fatalf("inactive CA content reached the default warning: %+v", finding)
		}
	}
}

// VALIDATES: a fatal recovery decision survives in the existing last-stop
// record with the owning code, the refused source and the operator's fix.
func TestLocalCAStartupFailureRetainsDiagnostic(t *testing.T) {
	store, _ := newRootStore(t)
	previous := statestore.Store()
	statestore.SetStore(store)
	t.Cleanup(func() { statestore.SetStore(previous) })
	const source = "/test/incompatible-authority"
	const fix = "run ze start <verified-config>"
	RecordLocalCAStartupFailure(opererr.Wrap(ErrLocalCARecovery,
		"automatic recovery refused", "the CA selected at "+source+" would change client trust", fix))
	record, found, err := server.ReadLastStopFrom(store)
	if err != nil || !found || len(record.Entries) != 1 {
		t.Fatalf("last-stop = %+v, found %v, err %v", record, found, err)
	}
	entry := record.Entries[0]
	if entry.Reason != server.LastStopDependencyRefused || entry.DiagnosticCode != codeDoctorPKICARootRecovery {
		t.Fatalf("last-stop reason = %+v", entry)
	}
	if !strings.Contains(entry.Detail, source) || entry.Fix != fix {
		t.Fatalf("last-stop lost recovery context: %+v", entry)
	}
}

// VALIDATES: the inline key notice is emitted once, when the accepted issuer
// becomes available, and carries no configured material.
func TestLocalCAInlineNoticeOnlyOnAcceptedActivation(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&output, &slog.HandlerOptions{Level: slogutil.DefaultLevel}))
	previous := caLog
	caLog = func() *slog.Logger { return logger }
	t.Cleanup(func() { caLog = previous })

	cert, key := testLocalCAPair(t, testLocalCATemplate())
	source := testParseLocalCA(t, "blob", string(cert)+string(key))
	inspection, err := source.Inspect(nil)
	if err != nil {
		t.Fatal(err)
	}
	if output.Len() != 0 {
		t.Fatalf("inspection emitted an activation notice: %s", output.String())
	}
	t.Cleanup(PublishLocalCAObservation(source, inspection.Root(), nil))

	log := output.String()
	if strings.Count(log, "can recover the local CA signing key from its $9$ value") != 1 || !strings.Contains(log, "configuration or its backup") {
		t.Fatalf("activation did not emit one recoverability notice: %s", log)
	}
	if !strings.Contains(log, "level=WARN") || !strings.Contains(log, codeDoctorPKICARootStatus) || !strings.Contains(log, "restrict access to the configuration and its backups") {
		t.Fatalf("activation notice lacked default visibility, a diagnostic code, or a fix: %s", log)
	}
	if strings.Contains(log, pemBlockPrivateKey) || strings.Contains(log, string(cert)) {
		t.Fatal("activation notice contained configured PEM material")
	}
}

// VALIDATES: runtime doctor retains the public verification reason from the
// leaf that the accepted authority could not supply for a listener.
func TestLocalCALeafFailureReportsVerificationReason(t *testing.T) {
	template := testLocalCATemplate()
	template.PermittedDNSDomains = []string{"example.org"}
	cert, key := testLocalCAPair(t, template)
	source := testParseLocalCA(t, "blob", string(cert)+string(key))
	inspection, err := source.Inspect(nil)
	if err != nil {
		t.Fatal(err)
	}
	root := inspection.Root()
	t.Cleanup(PublishLocalCAObservation(source, root, nil))
	_, err = root.IssueLeaf("listener", []string{"ze.example.net"})
	if !errors.Is(err, ErrLocalCAIssuer) {
		t.Fatalf("the location outside permitted names was accepted: %v", err)
	}
	verifier, ok := errors.AsType[*localCALeafVerifierError](err)
	if !ok || !strings.Contains(verifier.Error(), "ze.example.net") {
		t.Fatalf("issuer error did not carry the rejected name: %v", err)
	}
	ReportLocalCAConsumerFailure(err)
	findings := checkRuntimeCARoot(diagnostic.DoctorCheckContext{})
	if len(findings) == 0 || findings[0].Code != diagnostic.CodeDoctorTLSInvalid || !strings.Contains(findings[0].Help, verifier.Error()) {
		t.Fatalf("runtime doctor omitted the verification reason: %+v", findings)
	}
}

func doctorLocalCASource(path string) *config.Tree {
	tree := config.NewTree()
	localCA := tree.GetOrCreateContainer("pki").GetOrCreateContainer("local-ca")
	localCA.Set("type", "location")
	localCA.Set("location", path)
	return tree
}

func doctorCAParent(t *testing.T) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return path
}
