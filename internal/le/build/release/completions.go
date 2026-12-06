// Design: docs/architecture/appliance/release-build.md -- tagged ze shell completion generation for Linux packages.
// Related: build.go -- invokes host-native tagged ze completion; packages.go -- installs bash/zsh/fish drop-ins.
package buildrelease

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	shellBash = "bash"
	shellZsh  = "zsh"
	shellFish = "fish"

	completionFixCommand = "./le build release build"
	completionWhyMessage = "Linux packages must ship non-empty bash, zsh, and fish completions generated from a tagged ze binary without le verbs."
)

// PackageCompletions holds shell completion scripts generated from a tagged
// ze binary for packaging into .deb and .rpm archives.
type PackageCompletions struct {
	Bash []byte
	Zsh  []byte
	Fish []byte
}

// GeneratePackageCompletions executes `<hostBinary> completion <shell>` for
// bash, zsh, and fish using a clean minimal environment, verifying every
// generated script is non-empty and free of `le` completion roots.
func GeneratePackageCompletions(
	ctx context.Context,
	_ string,
	_ TagMetadata,
	hostBinary string,
) (PackageCompletions, error) {
	if strings.TrimSpace(hostBinary) == "" {
		return PackageCompletions{}, opererr.New(
			"host ze binary path is empty for shell completion generation",
			completionWhyMessage,
			completionFixCommand,
		)
	}
	info, err := lstatRegularFile(hostBinary)
	if err != nil {
		return PackageCompletions{}, opererr.Wrap(
			err,
			"cannot inspect host ze binary "+hostBinary+" for shell completion generation",
			completionWhyMessage,
			completionFixCommand,
		)
	}
	if info.Mode().Perm()&0o111 == 0 {
		return PackageCompletions{}, opererr.New(
			"host ze binary "+hostBinary+" is not executable",
			completionWhyMessage,
			completionFixCommand,
		)
	}

	envDir, err := os.MkdirTemp("", "ze-completion-env-*")
	if err != nil {
		return PackageCompletions{}, opererr.Wrap(
			err,
			"cannot create isolated environment directory for shell completion generation",
			completionWhyMessage,
			"check TMPDIR space and permissions",
		)
	}
	defer os.RemoveAll(envDir) //nolint:errcheck // temporary isolated completion env

	cleanEnv := []string{
		"HOME=" + envDir,
		"TMPDIR=" + envDir,
		"PATH=/usr/bin:/bin",
		"LC_ALL=C",
		"LANG=C",
	}

	bashOut, err := runCompletionCommand(ctx, hostBinary, shellBash, envDir, cleanEnv)
	if err != nil {
		return PackageCompletions{}, err
	}
	zshOut, err := runCompletionCommand(ctx, hostBinary, shellZsh, envDir, cleanEnv)
	if err != nil {
		return PackageCompletions{}, err
	}
	fishOut, err := runCompletionCommand(ctx, hostBinary, shellFish, envDir, cleanEnv)
	if err != nil {
		return PackageCompletions{}, err
	}

	out := PackageCompletions{
		Bash: bashOut,
		Zsh:  zshOut,
		Fish: fishOut,
	}
	if err := ValidatePackageCompletions(out); err != nil {
		return PackageCompletions{}, err
	}
	return out, nil
}

func runCompletionCommand(ctx context.Context, hostBinary, shell, workDir string, cleanEnv []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, hostBinary, "completion", shell) //nolint:gosec // built host-native tagged ze binary with fixed subcommand
	cmd.Dir = workDir
	cmd.Env = cleanEnv
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			return nil, opererr.Wrap(
				err,
				"cannot generate "+shell+" completion from "+hostBinary,
				completionWhyMessage,
				completionFixCommand,
			)
		}
		return nil, opererr.Wrap(
			err,
			"cannot generate "+shell+" completion from "+hostBinary+": "+detail,
			completionWhyMessage,
			completionFixCommand,
		)
	}
	return stdout.Bytes(), nil
}

// ValidatePackageCompletions rejects empty completion payloads or any script
// containing an `le` completion root command.
func ValidatePackageCompletions(c PackageCompletions) error {
	if len(bytes.TrimSpace(c.Bash)) == 0 {
		return opererr.New(
			"generated bash completion script is empty",
			completionWhyMessage,
			completionFixCommand,
		)
	}
	if len(bytes.TrimSpace(c.Zsh)) == 0 {
		return opererr.New(
			"generated zsh completion script is empty",
			completionWhyMessage,
			completionFixCommand,
		)
	}
	if len(bytes.TrimSpace(c.Fish)) == 0 {
		return opererr.New(
			"generated fish completion script is empty",
			completionWhyMessage,
			completionFixCommand,
		)
	}
	if hasBashLERoot(c.Bash) {
		return opererr.New(
			"generated bash completion includes forbidden 'le' root command",
			completionWhyMessage,
			completionFixCommand,
		)
	}
	if hasZshLERoot(c.Zsh) {
		return opererr.New(
			"generated zsh completion includes forbidden 'le' root command",
			completionWhyMessage,
			completionFixCommand,
		)
	}
	if hasFishLERoot(c.Fish) {
		return opererr.New(
			"generated fish completion includes forbidden 'le' root command",
			completionWhyMessage,
			completionFixCommand,
		)
	}
	return nil
}

func hasBashLERoot(script []byte) bool {
	for rawLine := range strings.SplitSeq(string(script), "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "le)" {
			return true
		}
		rest, ok := strings.CutPrefix(trimmed, "local commands=")
		if !ok {
			continue
		}
		unquoted := strings.Trim(rest, `"'`)
		for tok := range strings.FieldsSeq(unquoted) {
			if tok == "le" {
				return true
			}
		}
	}
	return false
}

func hasZshLERoot(script []byte) bool {
	for rawLine := range strings.SplitSeq(string(script), "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if strings.HasPrefix(trimmed, "'le:") {
			return true
		}
	}
	return false
}

func hasFishLERoot(script []byte) bool {
	for rawLine := range strings.SplitSeq(string(script), "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if strings.Contains(trimmed, "__ze_under_command le'") {
			return true
		}
		if strings.Contains(trimmed, "__ze_under_command le ") {
			return true
		}
		if strings.Contains(trimmed, "__ze_needs_command") {
			if hasFishWordArg(trimmed, "le") {
				return true
			}
		}
	}
	return false
}

func hasFishWordArg(line, target string) bool {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return false
	}
	for i := range len(fields) - 1 {
		if fields[i] != "-a" {
			continue
		}
		arg := strings.Trim(fields[i+1], `"'`)
		if arg == target {
			return true
		}
	}
	return false
}

func hostCompletionTarget() (Target, error) {
	target, err := LookupTarget(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return Target{}, opererr.Wrap(
			err,
			"host platform "+runtime.GOOS+"/"+runtime.GOARCH+" cannot build host completion binary",
			"Generating release package completions requires building a host-native tagged ze executable.",
			targetsCommand,
		)
	}
	return target, nil
}

func hasLinuxTarget(targets []Target) bool {
	for i := range targets {
		if targets[i].OS == osLinux {
			return true
		}
	}
	return false
}
