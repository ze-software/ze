// Design: docs/architecture/pki/pki-store.md -- inspect and activate a local CA.
// Related: ca.go -- generated roots, stored-root compatibility, and leaf issuance.

package pki

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/zefs"
)

type localCAState uint8

const (
	localCAUninspected localCAState = iota
	localCAPresent
	localCAEmpty
	localCAEphemeral
)

// LocalCAInspection records what the selected source held at inspection time.
// It is valid only after Inspect succeeds. Inspect writes and publishes nothing.
type LocalCAInspection struct {
	source LocalCASource
	store  RootStore
	root   *Root
	state  localCAState
}

// Inspect reads the selected source. For the default source only, a nil store
// means the caller has already determined that this is a storeless stdin
// start. Callers MUST pass an owned store for a persistent boot.
func (s LocalCASource) Inspect(store RootStore) (LocalCAInspection, error) {
	switch s.kind {
	case localCASourceDefault:
		if store == nil {
			return LocalCAInspection{source: s, state: localCAEphemeral}, nil
		}
		root, err := inspectStoredLocalCA(store)
		return s.inspection(store, root, err)
	case localCASourceDirectory:
		root, err := inspectLocalCADirectory(s.directory)
		return s.inspection(nil, root, err)
	case localCASourceInline:
		root, err := explicitLocalCA(s.inline)
		return s.inspection(nil, root, err)
	case localCASourceUnknown:
		return LocalCAInspection{}, errLocalCAUnresolved
	}
	return LocalCAInspection{}, errLocalCAUnresolved
}

func (s LocalCASource) inspection(store RootStore, root *Root, err error) (LocalCAInspection, error) {
	if err != nil {
		return LocalCAInspection{}, err
	}
	state := localCAPresent
	if root == nil {
		state = localCAEmpty
	}
	return LocalCAInspection{source: s, store: store, root: root, state: state}, nil
}

// Root returns the inspected authority. On a successful inspection, nil means
// the source requires generation before it can issue.
func (i LocalCAInspection) Root() *Root { return i.root }

// Ephemeral reports whether the authority would exist only for this process.
func (i LocalCAInspection) Ephemeral() bool { return i.state == localCAEphemeral }

// SameGenerationDestination reports whether both inspections selected the
// same empty persistent source. The caller MUST use its one borrowed store
// for both inspections. Admission MUST separately check legacy artifacts.
func (i LocalCAInspection) SameGenerationDestination(other LocalCAInspection) bool {
	return i.state == localCAEmpty && other.state == localCAEmpty && i.source.Equal(other.source)
}

var errLocalCAUnresolved = errors.New("pki: local CA source was not resolved")

// Activate returns the already inspected root or generates the first pair.
// Callers MUST authorize generation before calling Activate on an inspection
// with a nil Root. The persistent source is rechecked under its generation
// lock. The caller owns the resulting authority and its export publication.
func (i LocalCAInspection) Activate() (*Root, error) {
	switch i.state {
	case localCAPresent:
		return i.root, nil
	case localCAEmpty:
		if i.source.UsesLocation() {
			return activateLocalCADirectory(i.source.directory)
		}
		return activateStoredLocalCA(i.store)
	case localCAEphemeral:
		if err := CheckLegacyLocalCA(); err != nil {
			return nil, err
		}
		return generateEphemeralLocalCA()
	case localCAUninspected:
		return nil, errLocalCAUnresolved
	}
	return nil, errLocalCAUnresolved
}

func activateStoredLocalCA(store RootStore) (*Root, error) {
	rootGenerationMu.Lock()
	defer rootGenerationMu.Unlock()
	root, err := inspectStoredLocalCA(store)
	if err != nil {
		return nil, err
	}
	if root != nil {
		return root, nil
	}
	if err := CheckLegacyLocalCA(); err != nil {
		return nil, err
	}
	return generateStoredLocalCA(store, rootValidity)
}

func inspectStoredLocalCA(store RootStore) (*Root, error) {
	pair, err := readLocalCAPair(store.ReadFile, zefs.KeyCACert.Pattern, zefs.KeyCAKey.Pattern, true)
	if err != nil {
		return nil, err
	}
	if pair.absent {
		return nil, nil // refuse-by-default: guards Activate -- absence is authorized only after reading both keys
	}
	return parseRootMaterial(pair.cert, pair.key)
}

type localCAPair struct {
	cert   []byte
	key    []byte
	absent bool
}

func readLocalCAPair(read func(string) ([]byte, error), cert, key string, stored bool) (localCAPair, error) {
	certPEM, certErr := read(cert)
	keyPEM, keyErr := read(key)
	if certErr != nil && !errors.Is(certErr, fs.ErrNotExist) {
		return localCAPair{}, fmt.Errorf("read CA certificate %s: %w", cert, certErr)
	}
	if keyErr != nil && !errors.Is(keyErr, fs.ErrNotExist) {
		return localCAPair{}, fmt.Errorf("read CA private key %s: %w", key, keyErr)
	}
	certMissing := errors.Is(certErr, fs.ErrNotExist)
	keyMissing := errors.Is(keyErr, fs.ErrNotExist)
	if certMissing && keyMissing {
		return localCAPair{absent: true}, nil
	}
	if certMissing {
		return localCAPair{}, localCAMissingHalf("certificate", cert, key, stored)
	}
	if keyMissing {
		return localCAPair{}, localCAMissingHalf("private key", key, cert, stored)
	}
	return localCAPair{cert: certPEM, key: keyPEM}, nil
}

func localCAMissingHalf(kind, missing, survivor string, stored bool) error {
	const alternate = ", or configure pki local-ca with a known complete pair"
	if stored {
		return opererr.Wrap(fs.ErrNotExist, "the local CA "+kind+" is missing from ZeFS key "+missing,
			"the surviving CA material is in ZeFS key "+survivor+" and must remain available to preserve trust",
			"stop the daemon and restore the verified matching "+kind+" using ze data write "+missing+" <file>"+alternate)
	}
	return opererr.Wrap(fs.ErrNotExist, "the local CA "+kind+" is missing at "+missing,
		"the surviving CA material is at "+survivor+" and must remain available to preserve trust",
		"restore the matching "+kind+" to "+missing+" from a verified backup"+alternate)
}

// ErrLegacyLocalCA identifies a generation refusal caused by the presence or
// an inconclusive inspection of the retired working-directory CA paths.
var ErrLegacyLocalCA = errors.New("legacy local CA must be checked before replacing trust")

func localCALegacyError(path string, err error) error {
	const fix = "verify both legacy halves, restore any missing half from a matching backup, and install the verified pair in a private pki local-ca location"
	if err != nil {
		return opererr.Wrap(ErrLegacyLocalCA, "cannot check legacy CA material at "+path,
			err.Error(), fix)
	}
	return opererr.Wrap(ErrLegacyLocalCA, "found legacy CA material at "+path,
		"generating a new CA could break clients that already trust this certificate", fix)
}
