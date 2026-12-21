// Design: docs/architecture/appliance/installer-initrd.md -- PID-1 installer initrd binary

package disk

import (
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
)

// TestInstallerMainAppliesThePathRules proves that the installer program puts the
// certification path rules on the default HTTP transport, which every download
// of this package uses, before RunInitrd starts. The source is read because
// RunInitrd acts as PID 1, and the test is here because no test group runs the
// program's own directory.
func TestInstallerMainAppliesThePathRules(t *testing.T) {
	certpathtest.RequireMainEnforces(t, filepath.Join("..", "..", "..", "cmd", "ze-installer", "main.go"), "RunInitrd")
}
