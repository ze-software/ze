// Design: docs/architecture/pki/pki-store.md -- diagnose readiness of a validated source.
// Related: local_ca_source.go -- read-only inspection before startup activation.

package pki

import (
	"errors"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/resolve"
)

func validateLocalCATarget(tree *config.Tree, path string, target config.ValidationContext) []diagnostic.Diagnostic {
	source, err := ParseLocalCASource(tree)
	if err != nil {
		return []diagnostic.Diagnostic{localCAFailure("", err)}
	}
	if target.IsDaemon() {
		return validateLocalCAInDaemon(source)
	}
	if target.IsLocalStart() {
		return validateLocalCAOnHost(source, path)
	}
	if source.UsesInline() {
		return validateInspectedLocalCA(source, nil, source.Description())
	}
	return nil // A detached artifact has no host filesystem to verify.
}

func validateLocalCAInDaemon(source LocalCASource) []diagnostic.Diagnostic {
	if active := localCAObservation.Load(); active != nil && source.Equal(active.source) {
		if active.failure != nil {
			return []diagnostic.Diagnostic{localCAFailure(source.Description(), active.failure)}
		}
		return nil // The same source can rely on the daemon's retained verdict.
	}
	if source.UsesInline() {
		// Inline material needs no host access, even for a different source.
		if findings := validateInspectedLocalCA(source, nil, source.Description()); len(findings) > 0 {
			return findings
		}
	}
	return []diagnostic.Diagnostic{localCAUnverified(source)}
}

func validateLocalCAOnHost(source LocalCASource, path string) (findings []diagnostic.Diagnostic) {
	observation := source.Description() + " inspected by " + localCAInspectionAuthority()
	if source.kind != localCASourceDefault {
		if verdict := validateInspectedLocalCA(source, nil, observation); len(verdict) > 0 {
			return verdict
		}
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorPKICARootStatus,
			Severity: diagnostic.SeverityInfo,
			Message:  "local CA source " + observation + " permits startup",
			Fix:      "ze start <config-file>",
		}}
	}
	dir := resolve.StoreDir(path)
	store, err := storage.OpenReadOnly(dir, dir)
	if errors.Is(err, storage.ErrNoStore) {
		return nil // A file start can create its store. Storeless stdin uses memory.
	}
	if err != nil {
		return []diagnostic.Diagnostic{localCAFailure(observation, err)}
	}
	defer func() {
		if err := store.Close(); err != nil {
			findings = append(findings, localCAFailure(observation, err))
		}
	}()
	return validateInspectedLocalCA(source, store, observation)
}

func validateInspectedLocalCA(source LocalCASource, store RootStore, observation string) []diagnostic.Diagnostic {
	if _, err := source.Inspect(store); err != nil {
		return []diagnostic.Diagnostic{localCAFailure(observation, err)}
	}
	return nil // Eligible initial generation and a verified pair both permit this start.
}
