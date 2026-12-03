// Design: docs/architecture/appliance/release-build.md -- Debian 12, Fedora 45, tarball, and macOS Homebrew smoke checks.
// Related: actions.go -- wires `le build release smoke`; .github/workflows/release-rebuild.yml -- runs smoke checks after CI rebuild (AC-15..AC-17, AC-32).
package buildrelease

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

const (
	debianSmokeImage = "debian:12"
	fedoraSmokeImage = "fedora:45"

	releaseKeyRelPath = "website/release/ze-release.asc"

	smokeStatusPassed = "passed"
)

// SmokeRunner abstracts external tool execution (`docker`, `brew`) so smoke
// tests run live containers in CI/maintainer shells and deterministic fakes in
// unit tests.
type SmokeRunner interface {
	LookPath(file string) (string, error)
	Run(ctx context.Context, name string, args ...string) (string, error)
}

type execSmokeRunner struct{}

func (execSmokeRunner) LookPath(file string) (string, error) {
	return exec.LookPath(file)
}

func (execSmokeRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // fixed container/homebrew smoke command
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}

// SmokeOptions configures `Smoke` (`le build release smoke`).
type SmokeOptions struct {
	RepoRoot string
	Tag      string
	Dir      string
	HostOS   string
	HostArch string
	Runner   SmokeRunner
}

// SmokeCheckResult records the outcome of one smoke check target.
type SmokeCheckResult struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// SmokeResult is the structured answer of `le build release smoke`.
type SmokeResult struct {
	Tag    string             `json:"tag"`
	Dir    string             `json:"dir"`
	Checks []SmokeCheckResult `json:"checks"`
}

// Smoke verifies built release artifacts in opts.Dir: Debian 12 container
// checks (`.deb` install/remove + tarball extraction), Fedora 45 container
// checks (unsigned `.rpm` refusal + signed `.rpm` install/remove + tarball
// extraction), and macOS Homebrew local-URL formula checks when run on darwin
// (AC-15, AC-16, AC-17, AC-32).
func Smoke(ctx context.Context, opts *SmokeOptions) (SmokeResult, error) {
	if opts == nil {
		return SmokeResult{}, opererr.New(
			"release smoke options are nil",
			"Running release smoke checks requires a CalVer tag and built artifacts directory.",
			targetsCommand,
		)
	}
	parsed, err := version.ParseRelease(opts.Tag)
	if err != nil {
		return SmokeResult{}, err
	}
	tag := parsed.String()
	dir := resolveOutputDir(opts.RepoRoot, tag, opts.Dir)
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return SmokeResult{}, err
	}
	info, err := os.Stat(absDir)
	if err != nil {
		return SmokeResult{}, opererr.Wrap(
			err,
			"release artifact directory "+absDir+" does not exist",
			"Build or rebuild release artifacts before running smoke checks.",
			"./le build release rebuild tag "+tag,
		)
	}
	if !info.IsDir() {
		return SmokeResult{}, opererr.New(
			"release artifact path "+absDir+" is not a directory",
			"Smoke checks inspect built artifacts in a directory.",
			"./le build release rebuild tag "+tag,
		)
	}

	hostOS := opts.HostOS
	if hostOS == "" {
		hostOS = runtime.GOOS
	}
	hostArch := opts.HostArch
	if hostArch == "" {
		hostArch = runtime.GOARCH
	}
	runner := opts.Runner
	if runner == nil {
		runner = execSmokeRunner{}
	}

	var checks []SmokeCheckResult

	if hostOS == osLinux {
		runtimeBin, err := findContainerRuntime(runner)
		if err != nil {
			return SmokeResult{}, err
		}
		target, err := LookupTarget(osLinux, hostArch)
		if err != nil {
			return SmokeResult{}, err
		}
		tarballName := ArchiveName(tag, target)
		if _, statErr := os.Stat(filepath.Join(absDir, tarballName)); statErr != nil {
			return SmokeResult{}, opererr.Wrap(
				statErr,
				"missing Linux release tarball "+tarballName+" in "+absDir,
				"Linux container smoke checks require the built tarball matching the host architecture ("+hostArch+").",
				"./le build release rebuild tag "+tag,
			)
		}

		debName, err := findMatchingPackage(absDir, tag, target.DebArch, ".deb")
		if err != nil {
			return SmokeResult{}, err
		}
		if err := runDebianSmoke(ctx, runner, runtimeBin, absDir, tag, tarballName, debName); err != nil {
			return SmokeResult{}, err
		}
		checks = append(checks, SmokeCheckResult{
			Name:   "debian-12",
			Status: smokeStatusPassed,
			Detail: smokeDetail(tarballName, debName),
		})

		rpmName, err := findMatchingPackage(absDir, tag, target.RPMArch, rpmFileSuffix)
		if err != nil {
			return SmokeResult{}, err
		}
		keyPath := ""
		if opts.RepoRoot != "" {
			candidate := filepath.Join(opts.RepoRoot, filepath.FromSlash(releaseKeyRelPath))
			if _, keyErr := os.Stat(candidate); keyErr == nil {
				keyPath = candidate
			}
		}
		if err := runFedoraSmoke(ctx, runner, runtimeBin, absDir, tag, tarballName, rpmName, keyPath); err != nil {
			return SmokeResult{}, err
		}
		checks = append(checks, SmokeCheckResult{
			Name:   "fedora-45",
			Status: smokeStatusPassed,
			Detail: smokeDetail(tarballName, rpmName),
		})
	}

	if hostOS == osDarwin {
		check, err := runDarwinFormulaSmoke(ctx, runner, absDir, tag)
		if err != nil {
			return SmokeResult{}, err
		}
		checks = append(checks, check)
	}

	if len(checks) == 0 {
		return SmokeResult{}, opererr.New(
			"no smoke checks are defined for host OS "+hostOS,
			"Release smoke checks run Debian 12 and Fedora 45 containers on Linux hosts and Homebrew formula checks on macOS hosts.",
			targetsCommand,
		)
	}

	return SmokeResult{
		Tag:    tag,
		Dir:    absDir,
		Checks: checks,
	}, nil
}

func findContainerRuntime(runner SmokeRunner) (string, error) {
	for _, bin := range []string{"docker", "podman"} {
		if _, err := runner.LookPath(bin); err == nil {
			return bin, nil
		}
	}
	return "", opererr.New(
		"neither docker nor podman is installed for Linux release smoke checks",
		"Debian 12 and Fedora 45 release smoke checks require a container runtime.",
		"install docker or podman and retry ./le build release smoke",
	)
}

func findMatchingPackage(dir, tag, archToken, ext string) (string, error) {
	if archToken == "" {
		return "", nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", opererr.Wrap(
			err,
			"cannot read release artifact directory "+dir,
			"Release smoke checks inspect the output directory for matching packages.",
			"check read permissions on "+dir,
		)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ext) {
			continue
		}
		if !strings.Contains(name, tag) {
			continue
		}
		if !strings.Contains(name, archToken) {
			continue
		}
		return name, nil
	}
	return "", nil
}

func smokeDetail(tarballName, pkgName string) string {
	if pkgName == "" {
		return "verified tarball " + tarballName
	}
	return "verified package " + pkgName + " and tarball " + tarballName
}

func debianSmokeScript(tag, tarballName, debName string) string {
	var tb textbuf.Buffer
	tb.Str("set -eu\n")
	if debName != "" {
		tb.Str("dpkg -i /dist/").Str(debName).Str("\n")
		tb.Str(`out="$(/usr/bin/ze version)"`).Str("\n")
		tb.Str(`case "$out" in *`).Str(tag).Str(`*) ;; *) echo "unexpected ze version: $out" >&2; exit 1 ;; esac`).Str("\n")
		tb.Str("id ze >/dev/null\n")
		tb.Str(`mode="$(stat -c '%a %U:%G' /etc/ze)"`).Str("\n")
		tb.Str(`test "$mode" = "700 ze:ze"`).Str("\n")
		tb.Str("dpkg -r ze\n")
		tb.Str("test -d /etc/ze\n")
		tb.Str("id ze >/dev/null\n")
	}
	tb.Str("mkdir -p /tmp/ze-tar-root\n")
	tb.Str("tar -C /tmp/ze-tar-root -xzf /dist/").Str(tarballName).Str("\n")
	tb.Str(`tar_out="$(/tmp/ze-tar-root/usr/local/bin/ze version)"`).Str("\n")
	tb.Str(`case "$tar_out" in *`).Str(tag).Str(`*) ;; *) echo "unexpected tarball ze version: $tar_out" >&2; exit 1 ;; esac`).Str("\n")
	return tb.String()
}

func runDebianSmoke(ctx context.Context, runner SmokeRunner, runtimeBin, absDir, tag, tarballName, debName string) error {
	script := debianSmokeScript(tag, tarballName, debName)
	out, err := runner.Run(
		ctx,
		runtimeBin,
		"run", "--rm",
		"-v", absDir+":/dist:ro",
		debianSmokeImage,
		"/bin/sh", "-c", script,
	)
	if err != nil {
		return opererr.Wrap(
			wrapSmokeOutput(err, out),
			"Debian 12 release smoke check failed for tag "+tag,
			"Verify the built Debian package and Linux tarball install and report version "+tag+".",
			"./le build release smoke tag "+tag,
		)
	}
	return nil
}

func fedoraSmokeScript(tag, tarballName, rpmName string, hasKey bool) string {
	var tb textbuf.Buffer
	tb.Str("set -eu\n")
	if rpmName != "" {
		// AC-17: Fedora 45 / RPM 6.0 must refuse installing an unverified/unsigned RPM.
		tb.Str("if rpm -i /dist/").Str(rpmName).Str(" >/dev/null 2>&1; then\n")
		tb.Str(`  echo "ERROR: rpm -i accepted unverified/unsigned package without imported key" >&2`).Str("\n")
		tb.Str("  exit 1\n")
		tb.Str("fi\n")
		if hasKey {
			tb.Str("rpm --import /keys/ze-release.asc\n")
			tb.Str("rpm -i /dist/").Str(rpmName).Str("\n")
			tb.Str(`out="$(/usr/bin/ze version)"`).Str("\n")
			tb.Str(`case "$out" in *`).Str(tag).Str(`*) ;; *) echo "unexpected ze version: $out" >&2; exit 1 ;; esac`).Str("\n")
			tb.Str("id ze >/dev/null\n")
			tb.Str(`mode="$(stat -c '%a %U:%G' /etc/ze)"`).Str("\n")
			tb.Str(`test "$mode" = "700 ze:ze"`).Str("\n")
			tb.Str("rpm -e ze\n")
			tb.Str("test -d /etc/ze\n")
			tb.Str("id ze >/dev/null\n")
		}
	}
	tb.Str("mkdir -p /tmp/ze-tar-root\n")
	tb.Str("tar -C /tmp/ze-tar-root -xzf /dist/").Str(tarballName).Str("\n")
	tb.Str(`tar_out="$(/tmp/ze-tar-root/usr/local/bin/ze version)"`).Str("\n")
	tb.Str(`case "$tar_out" in *`).Str(tag).Str(`*) ;; *) echo "unexpected tarball ze version: $tar_out" >&2; exit 1 ;; esac`).Str("\n")
	return tb.String()
}

func runFedoraSmoke(ctx context.Context, runner SmokeRunner, runtimeBin, absDir, tag, tarballName, rpmName, keyPath string) error {
	script := fedoraSmokeScript(tag, tarballName, rpmName, keyPath != "")
	args := []string{"run", "--rm", "-v", absDir + ":/dist:ro"}
	if keyPath != "" {
		args = append(args, "-v", keyPath+":/keys/ze-release.asc:ro")
	}
	args = append(args, fedoraSmokeImage, "/bin/sh", "-c", script)

	out, err := runner.Run(ctx, runtimeBin, args...)
	if err != nil {
		return opererr.Wrap(
			wrapSmokeOutput(err, out),
			"Fedora 45 release smoke check failed for tag "+tag,
			"Verify Fedora 45 refuses an unsigned/untrusted RPM (AC-17) and extracts the Linux tarball cleanly.",
			"./le build release smoke tag "+tag,
		)
	}
	return nil
}

// RewriteFormulaLocalURLs rewrites every GitHub release download URL in a
// rendered ze.rb Homebrew formula to a local `file://<absDir>/<filename>` URL
// so macOS smoke checks install directly from built artifacts before upload.
func RewriteFormulaLocalURLs(formula, absDir string) string {
	var out textbuf.Buffer
	lines := strings.Split(formula, "\n")
	for i, line := range lines {
		if i > 0 {
			out.Byte('\n')
		}
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, `url "https://github.com/`) {
			out.Str(line)
			continue
		}
		indentLen := len(line) - len(strings.TrimLeft(line, " \t"))
		urlStart := strings.Index(line, `"`)
		if urlStart < 0 {
			out.Str(line)
			continue
		}
		urlEnd := strings.LastIndex(line, `"`)
		if urlEnd <= urlStart {
			out.Str(line)
			continue
		}
		rawURL := line[urlStart+1 : urlEnd]
		slash := strings.LastIndex(rawURL, "/")
		if slash < 0 {
			out.Str(line)
			continue
		}
		if slash+1 >= len(rawURL) {
			out.Str(line)
			continue
		}
		filename := rawURL[slash+1:]
		localURL := "file://" + filepath.ToSlash(filepath.Join(absDir, filename))
		out.Str(line[:indentLen]).Str(`url "`).Str(localURL).Byte('"')
	}
	return out.String()
}

func runDarwinFormulaSmoke(ctx context.Context, runner SmokeRunner, absDir, tag string) (SmokeCheckResult, error) {
	if _, err := runner.LookPath("brew"); err != nil {
		return SmokeCheckResult{}, opererr.Wrap(
			err,
			"Homebrew (brew) is not installed for macOS formula smoke check",
			"macOS release smoke checks validate the rendered ze.rb formula with local file:// URLs.",
			"install Homebrew and retry ./le build release smoke tag "+tag,
		)
	}
	formulaPath := filepath.Join(absDir, FormulaFile)
	rawFormula, err := os.ReadFile(formulaPath) //nolint:gosec // built formula path under release output directory
	if err != nil {
		return SmokeCheckResult{}, opererr.Wrap(
			err,
			"missing "+FormulaFile+" in "+absDir,
			"macOS smoke checks require the rendered Homebrew formula.",
			"./le build release build tag "+tag,
		)
	}

	tmpDir, err := os.MkdirTemp("", "ze-brew-smoke-*")
	if err != nil {
		return SmokeCheckResult{}, err
	}
	defer os.RemoveAll(tmpDir) //nolint:errcheck // temporary formula directory

	localFormulaPath := filepath.Join(tmpDir, FormulaFile)
	rewritten := RewriteFormulaLocalURLs(string(rawFormula), absDir)
	if err := os.WriteFile(localFormulaPath, []byte(rewritten), 0o600); err != nil {
		return SmokeCheckResult{}, err
	}

	out, err := runner.Run(ctx, "brew", "audit", "--formula", localFormulaPath)
	if err != nil {
		return SmokeCheckResult{}, opererr.Wrap(
			wrapSmokeOutput(err, out),
			"macOS Homebrew formula smoke check failed for tag "+tag,
			"Verify ze.rb passes brew audit with local artifact file:// URLs.",
			"brew audit --formula "+formulaPath,
		)
	}
	return SmokeCheckResult{
		Name:   "macos-homebrew",
		Status: smokeStatusPassed,
		Detail: "audited local-URL " + FormulaFile,
	}, nil
}

func wrapSmokeOutput(err error, output string) error {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return err
	}
	return errors.New(err.Error() + ": " + trimmed)
}
