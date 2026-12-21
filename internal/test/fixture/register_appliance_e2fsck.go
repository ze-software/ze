// Design: docs/architecture/appliance/builder.md -- build refusal when e2fsck is missing.
// Related: register_selfupdate_signed.go, appliance_signed_statement.go -- sibling appliance fixture conventions.

package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/appliance/permformat"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	applianceE2fsckName          = "lab"
	applianceE2fsckDebugfs       = "debugfs"
	applianceE2fsckInstall       = "install e2fsprogs 1.43 or later"
	applianceE2fsckGuestHint     = "./le test qemu ci test test/appliance/appliance-build-requires-e2fsck.ci"
	applianceE2fsckSSHPassword   = "ZE_APPLIANCE_SSH_PASSWORD" //nolint:gosec // environment variable name, not a credential
	applianceE2fsckPassphraseEnv = "ZE_APPLIANCE_PASSPHRASE"   //nolint:gosec // environment variable name, not a credential
)

func init() {
	Register("appliance/build-requires-e2fsck", runApplianceBuildRequiresE2fsck)
}

// runApplianceBuildRequiresE2fsck proves AC-1 of spec-appliance-perm-format:
// `ze appliance build <name>` run with a PATH holding mkfs.ext4, debugfs, and
// tune2fs but no e2fsck exits 1, names e2fsck and its install fix on stderr,
// and writes no image.
func runApplianceBuildRequiresE2fsck(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("appliance/build-requires-e2fsck takes no arguments")
	}
	repoRoot := os.Getenv(envRepoRoot)
	if repoRoot == "" {
		return fmt.Errorf("%s is not set", envRepoRoot)
	}
	zeBin, err := uiZEBinary()
	if err != nil {
		return err
	}
	arch := kernelbuilder.HostArch()
	if !kernelbuilder.ArchSupported(arch) {
		return fmt.Errorf("host arch %q is not supported by kernelbuilder (supported: %s)",
			arch, strings.Join(kernelbuilder.SupportedArches(), ", "))
	}

	// ResolveE2FSTool searches /usr/sbin, /sbin, and /usr/local/sbin before
	// PATH. On Ze's docker-host QEMU guest those directories do not hold e2fsck.
	for _, sbinDir := range []string{"/usr/sbin", "/sbin", "/usr/local/sbin"} {
		candidate := filepath.Join(sbinDir, permformat.CheckTool)
		_, statErr := os.Stat(candidate)
		if statErr == nil {
			return fmt.Errorf("%s exists on this host, so ResolveE2FSTool finds it regardless of PATH; run inside Ze's docker-host QEMU guest with: %s",
				candidate, applianceE2fsckGuestHint)
		}
		if !errors.Is(statErr, os.ErrNotExist) {
			return fmt.Errorf("stat %s: %w", candidate, statErr)
		}
	}

	// Also drop a minimal go stub into fakeBin that answers `go env GOVERSION`
	// with the version go.mod requires: Ze's docker-host QEMU guest carries no
	// Go toolchain, and checkGokHost runs before missingE2FSToolsError.
	goVersion, err := readGoModVersion(filepath.Join(repoRoot, "go.mod"))
	if err != nil {
		return err
	}

	relDir, err := os.MkdirTemp(".", "appliance-e2fsck-")
	if err != nil {
		return err
	}
	dir, err := filepath.Abs(relDir)
	if err != nil {
		_ = os.RemoveAll(relDir)
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture-owned scratch tree

	appliancesDir := filepath.Join(dir, "appliances")
	if err := os.MkdirAll(appliancesDir, 0o750); err != nil {
		return err
	}
	fakeBin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(fakeBin, 0o750); err != nil {
		return err
	}
	for _, tool := range []string{permformat.FormatTool, applianceE2fsckDebugfs, permformat.QuotaTool} {
		stubPath := filepath.Join(fakeBin, tool)
		stub := "#!/bin/sh\necho \"unexpected invocation of $0\" >&2\nexit 99\n"
		if err := writeFixtureFileAtomic(stubPath, []byte(stub), 0o755); err != nil {
			return fmt.Errorf("write stub %s: %w", tool, err)
		}
	}
	goStub := "#!/bin/sh\nif [ \"$1\" = \"env\" ] && [ \"$2\" = \"GOVERSION\" ]; then echo \"go" + goVersion + "\"; exit 0; fi\necho \"unexpected go invocation: $*\" >&2\nexit 99\n"
	if err := writeFixtureFileAtomic(filepath.Join(fakeBin, "go"), []byte(goStub), 0o755); err != nil {
		return fmt.Errorf("write stub go: %w", err)
	}

	var cfgBuf textbuf.Buffer
	cfgBuf.Str("{\n").
		Str(`  "identity": {"name": "lab", "hostname": "lab"},` + "\n").
		Str(`  "credentials": {"username": "admin", "admin-enabled": true},` + "\n").
		Str(`  "ssh": {"host": "0.0.0.0", "port": "22"},` + "\n").
		Str(`  "web": {"enabled": true, "host": "0.0.0.0", "port": "8080"},` + "\n").
		Str(`  "tls": {"cert-name": "lab", "validity-years": 10},` + "\n").
		Str(`  "managed": false,` + "\n").
		Str(`  "device": {"address": "192.0.2.10", "update-port": 443},` + "\n").
		Str(`  "image": {"arch": "`).Str(arch).Str(`", "size-bytes": 2147483648},` + "\n").
		Str(`  "qemu": {"ssh-port": 2222, "web-port": 28080, "gokrazy-port": 18080}` + "\n").
		Str("}\n")
	cfgPath := filepath.Join(dir, "lab-config.json")
	if err := writeFixtureFileAtomic(cfgPath, []byte(cfgBuf.String()), 0o600); err != nil {
		return err
	}

	initCmd := exec.CommandContext(ctx, zeBin, applianceSubcommand, "--dir", appliancesDir, argInit, "--config", cfgPath, applianceE2fsckName) //nolint:gosec // fixture runs real ze appliance init
	initCmd.Env = extra1Environment(map[string]string{
		applianceE2fsckSSHPassword:   valueSecret,
		applianceE2fsckPassphraseEnv: "",
	})
	if initOut, initErr := initCmd.CombinedOutput(); initErr != nil {
		return fmt.Errorf("ze appliance init failed: %w\n%s", initErr, strings.TrimSpace(string(initOut)))
	}

	buildPath := fakeBin
	buildCmd := exec.CommandContext(ctx, zeBin, applianceSubcommand, "--dir", appliancesDir, "build", applianceE2fsckName) //nolint:gosec // fixture runs real ze appliance build
	buildCmd.Dir = repoRoot
	buildCmd.Env = extra1Environment(map[string]string{
		envPath:                      buildPath,
		applianceE2fsckSSHPassword:   valueSecret,
		applianceE2fsckPassphraseEnv: "",
	})
	var stdout, stderr bytes.Buffer
	buildCmd.Stdout = &stdout
	buildCmd.Stderr = &stderr
	buildErr := buildCmd.Run()

	if buildErr == nil {
		return fmt.Errorf("ze appliance build succeeded unexpectedly (want exit code 1)\nstdout: %s\nstderr: %s",
			strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String()))
	}
	exitErr, isExit := errors.AsType[*exec.ExitError](buildErr)
	if !isExit {
		return fmt.Errorf("ze appliance build returned err=%w (want exit code 1)\nstdout: %s\nstderr: %s",
			buildErr, strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String()))
	}
	if exitErr.ExitCode() != 1 {
		return fmt.Errorf("ze appliance build returned exit code %d (want 1)\nstdout: %s\nstderr: %s",
			exitErr.ExitCode(), strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String()))
	}

	stderrText := stderr.String()
	wantMissing := "e2fsprogs tools not found (" + permformat.CheckTool + ")"
	if !strings.Contains(stderrText, wantMissing) {
		return fmt.Errorf("stderr %q does not contain %q (stdout: %s)",
			strings.TrimSpace(stderrText), wantMissing, strings.TrimSpace(stdout.String()))
	}
	if !strings.Contains(stderrText, applianceE2fsckInstall) {
		return fmt.Errorf("stderr %q does not contain install fix %q",
			strings.TrimSpace(stderrText), applianceE2fsckInstall)
	}

	images, err := filepath.Glob(filepath.Join(appliancesDir, applianceE2fsckName, "*.img"))
	if err != nil {
		return fmt.Errorf("glob appliance images: %w", err)
	}
	if len(images) != 0 {
		return fmt.Errorf("ze appliance build unexpectedly wrote image(s): %v", images)
	}

	var tb textbuf.Buffer
	return tb.Str("OK: ze appliance build refused missing ").Str(permformat.CheckTool).
		Str(" with exit 1 and no image\n").StdErr()
}

func readGoModVersion(path string) (string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // repository go.mod under ZE_REPO_ROOT
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "go" {
			return fields[1], nil
		}
	}
	return "", fmt.Errorf("%s has no go directive", path)
}
