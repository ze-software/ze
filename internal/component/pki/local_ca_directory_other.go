// Design: docs/architecture/pki/pki-store.md -- configured CA directory ownership and publication.
// Related: local_ca_directory_unix.go -- supported descriptor-relative source implementation.

//go:build !linux && !darwin && !freebsd

package pki

import (
	"errors"

	"github.com/ze-software/ze/internal/core/opererr"
)

func inspectLocalCADirectory(path string) (*Root, bool, error) {
	return nil, false, opererr.New("cannot inspect the local CA directory at "+path,
		"this platform does not support Ze's protected directory operations",
		"configure pki local-ca with a verified inline pair or run on a supported platform")
}

func activateLocalCADirectory(path string) (*Root, error) {
	_, _, err := inspectLocalCADirectory(path)
	return nil, err
}

// CheckLegacyLocalCA refuses first generation on platforms without the
// protected name checks required for the historical paths.
func CheckLegacyLocalCA() error {
	return localCALegacyError("the daemon working directory", errors.New("this platform does not support Ze's protected directory operations"))
}
