// Design: docs/architecture/config/system-update.md -- package-managed update refusal functional fixture.
// Related: register_package_managed_update.go, selfupdate_signed.go.

package fixture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	pkgManagedRelease    = "26.48.61"
	pkgManagedMethod     = "deb"
	pkgManagedUpgradeFix = "sudo apt install ./ze_<version>_<arch>.deb"
	pkgManagedCmdCheck   = "update system firmware check"
	pkgManagedCmdApply   = "update system firmware apply"
)

type packageManagedStatusJSON struct {
	Backend string `json:"backend"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

// runUIUpdateRefusedPackageManaged stages a scratch versioned install prefix
// carrying <prefix>/share/ze/install-method="deb", verifies ze doctor reports
// install method deb, starts the staged daemon with no update-check URL, and
// proves show system update and update system firmware check/download/apply
// refuse with deb upgrade instructions without modifying the binary.
func runUIUpdateRefusedPackageManaged(ctx context.Context, _ []string) error {
	zeBin, err := uiZEBinary()
	if err != nil {
		return err
	}

	relDir, err := os.MkdirTemp(".", "pkg-managed-update-")
	if err != nil {
		return opererr.Wrap(err, "cannot create package-managed scratch directory", "fixture needs a scratch prefix to stage the launcher and marker", "check write permissions in the test working directory")
	}
	absDir, err := filepath.Abs(relDir)
	if err != nil {
		_ = os.RemoveAll(relDir)
		return opererr.Wrap(err, "cannot resolve scratch directory path", "fixture needs absolute paths for the staged install prefix", "check test working directory")
	}
	defer os.RemoveAll(absDir) //nolint:errcheck // fixture-owned scratch tree

	prefix := filepath.Join(absDir, "prefix", "usr")
	launcherPath := installlayout.LauncherPath(prefix)
	versionedBin := filepath.Join(installlayout.VersionDir(prefix, pkgManagedRelease), installlayout.BinaryName)
	markerPath := installlayout.InstallMethodPath(prefix)

	if err := writeFixtureFileAtomic(launcherPath, installlayout.LauncherScript, 0o755); err != nil {
		return err
	}
	beforeSHA, _, err := copyExecutableAndHash(zeBin, versionedBin)
	if err != nil {
		return err
	}
	if err := writeFixtureFileAtomic(markerPath, []byte(pkgManagedMethod+"\n"), 0o644); err != nil {
		return err
	}

	if err := verifyPackageManagedDoctor(ctx, absDir, launcherPath); err != nil {
		return err
	}

	daemonDir := filepath.Join(absDir, "daemon")
	daemon, sshPort, err := startZEDaemonWithBinary(
		ctx,
		launcherPath,
		daemonDir,
		"pkg.conf",
		"pkg.log",
		selfUpdateServeOnlyConfig("0"),
		map[string]string{envZeVersion: ""},
	)
	if err != nil {
		return err
	}
	defer daemon.stop()

	var status packageManagedStatusJSON
	if err := selfUpdateQueryJSON(sshPort, selfUpdateCmdShow, &status); err != nil {
		return err
	}
	if status.Backend != "package-managed" {
		return opererr.New(
			"show system update reported backend "+status.Backend+" instead of package-managed",
			"NewBackend must select package-managed when <prefix>/share/ze/install-method is present",
			"check NewBackend in internal/component/config/system/backend.go",
		)
	}
	if !strings.Contains(status.Status, pkgManagedMethod) {
		return opererr.New(
			"show system update status did not name deb: "+status.Status,
			"package-managed status must report the detected install method",
			"check packageManagedBackend.Status in internal/component/config/system/backend_package.go",
		)
	}

	cliDir := filepath.Join(absDir, "cli")
	if err := os.MkdirAll(cliDir, 0o750); err != nil {
		return err
	}

	checkOut, err := assertPackageManagedCLIRefused(ctx, zeBin, cliDir, sshPort, pkgManagedCmdCheck)
	if err != nil {
		return err
	}
	if _, err := assertPackageManagedCLIRefused(ctx, zeBin, cliDir, sshPort, selfUpdateCmdDownload); err != nil {
		return err
	}
	applyOut, err := assertPackageManagedCLIRefused(ctx, zeBin, cliDir, sshPort, pkgManagedCmdApply)
	if err != nil {
		return err
	}

	daemon.stop()

	afterSHA, err := sha256FileHex(versionedBin)
	if err != nil {
		return err
	}
	if afterSHA != beforeSHA {
		return opererr.New(
			"staged ze binary changed after refused package-managed update",
			"package-managed refusal must never touch the installed binary",
			"check packageManagedBackend in internal/component/config/system/backend_package.go",
		)
	}

	var out textbuf.Buffer
	out.Str("doctor-install-method: ").Str(pkgManagedMethod).Byte('\n')
	out.Str("backend: ").Str(status.Backend).Byte('\n')
	out.Str("status: ").Str(status.Status).Byte('\n')
	out.Str("check-refused: ").Str(checkOut).Byte('\n')
	out.Str("apply-refused: ").Str(applyOut).Byte('\n')
	out.Str("binary-unchanged: ").Str(afterSHA).Byte('\n')
	return out.StdOut()
}

func verifyPackageManagedDoctor(ctx context.Context, absDir, launcherPath string) error {
	doctorConf := filepath.Join(absDir, "doctor.conf")
	const confText = "environment {\n\tntp {\n\t\tenabled true;\n\t}\n}\n"
	if err := writeFixtureFileAtomic(doctorConf, []byte(confText), 0o600); err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, launcherPath, "doctor", "config", doctorConf, "|", renderJSON) //nolint:gosec // fixture runs staged launcher
	cmd.Env = extra1Environment(map[string]string{
		"ze.test.doctor.platform": "plain-linux",
		envZeVersion:              "",
	})
	raw, err := cmd.CombinedOutput()
	output := string(raw)
	if err != nil {
		return opererr.Wrap(err, "staged ze doctor failed: "+output, "doctor must exit 0 with an info finding for deb install-method", "check checkInstallMethod in internal/component/config/system/doctor.go")
	}
	if !strings.Contains(output, "doctor-install-method") {
		return opererr.New("staged ze doctor omitted doctor-install-method: "+output, "AC-24 requires ze doctor to report the install method", "check checkInstallMethod in internal/component/config/system/doctor.go")
	}
	if !strings.Contains(output, "install method: deb") {
		return opererr.New("staged ze doctor did not report install method deb: "+output, "AC-24 requires ze doctor to name deb when <prefix>/share/ze/install-method holds deb", "check checkInstallMethod in internal/component/config/system/doctor.go")
	}
	return nil
}

func assertPackageManagedCLIRefused(ctx context.Context, zeBin, cliDir, sshPort, commandText string) (string, error) {
	out, err := selfUpdateRunCLI(ctx, zeBin, cliDir, sshPort, commandText)
	if err == nil {
		return "", opererr.New(
			commandText+" unexpectedly succeeded on a deb-managed install: "+out,
			"package-managed installs must refuse all firmware update operations",
			"check packageManagedBackend in internal/component/config/system/backend_package.go",
		)
	}
	combined := out + "\n" + err.Error()
	if !strings.Contains(combined, pkgManagedMethod) {
		return "", opererr.New(
			commandText+" refusal omitted install method deb: "+combined,
			"AC-21 requires package-managed refusals to name the install method",
			"check packageManagedBackend in internal/component/config/system/backend_package.go",
		)
	}
	if !strings.Contains(combined, pkgManagedUpgradeFix) {
		return "", opererr.New(
			commandText+" refusal omitted upgrade fix "+pkgManagedUpgradeFix+": "+combined,
			"AC-21 requires package-managed refusals to name the package upgrade command",
			"check packageManagedBackend in internal/component/config/system/backend_package.go",
		)
	}
	if strings.Contains(strings.ToLower(combined), "gokrazy") {
		return "", opererr.New(
			commandText+" refusal fell back to gokrazy wording: "+combined,
			"package-managed refusals must never fall back to updates managed by gokrazy",
			"check errorResponse in internal/plugins/update-cmd/cmd/firmware.go",
		)
	}
	return out, nil
}

func sha256FileHex(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // fixture hashes its own copied binary
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // read-only hash
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
