// Design: docs/architecture/cli/plugin-modes.md -- failed service install recovery.

package local

import "github.com/ze-software/ze/cmd/ze/install"

// recoverInstall resumes a previously active service when native installation
// stops before finishing. Go install copies no binary, so no file rollback is
// performed (Q-1 (a), AC-52).
func (rt *nativeRuntime) recoverInstall(stopped install.StoppedService) error {
	if stopped == nil {
		return nil
	}
	return stopped.Restore()
}
