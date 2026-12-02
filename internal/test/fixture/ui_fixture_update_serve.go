// Design: docs/architecture/appliance/self-update.md -- standalone signed update server fixture.
// Related: selfupdate_signed.go -- shared signed binary copy and self-update scenario fixtures.

package fixture

import (
	"fmt"
	"os"

	"github.com/ze-software/ze/internal/core/crashlog"
)

func init() {
	Register("ui/update-serve", uiDriver(runUIUpdateServe))
}

// runUIUpdateServe copies the DUT ze binary into a private temp directory under
// the test's working directory, writes an ephemeral Ed25519-signed .statement
// and .statement.sig beside that copy, and execs `ze update serve` from it so
// the shared runner binary stays untouched.
func runUIUpdateServe(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("update-serve fixture requires the listener port")
	}
	ze, err := uiZEBinary()
	if err != nil {
		return err
	}
	copyPath, _, _, err := prepareSignedZECopy(ze, selfUpdateSignedVersion)
	if err != nil {
		return fmt.Errorf("prepare signed ze binary for update serve: %w", err)
	}
	port := args[0]

	argv := []string{
		"ze",
		actionUpdate,
		"serve",
		"--listen",
		selfUpdateLoopbackColon + port,
	}
	if err := crashlog.Exec(copyPath, argv, os.Environ()); err != nil {
		return fmt.Errorf("exec ze update serve: %w", err)
	}
	return nil
}
