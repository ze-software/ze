// Design: docs/architecture/appliance/release-build.md -- Homebrew formula generation.
// Related: targets.go -- single authoritative target matrix; build.go -- writes ze.rb alongside archives.
package buildrelease

import (
	"cmp"
	"io"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

const (
	// FormulaFile is the canonical Homebrew formula filename emitted in dist/<T>/.
	FormulaFile = "ze.rb"

	// DefaultGitHubRepo is the default GitHub repository hosting Ze release downloads.
	DefaultGitHubRepo = "ze-software/ze"

	artifactKindFormula = "formula"
)

// FormulaOptions configures Homebrew formula rendering (AC-19, AC-34).
type FormulaOptions struct {
	Tag string
	// Repo is the GitHub "<owner>/<name>" hosting release assets. Defaults to
	// DefaultGitHubRepo when empty.
	Repo string
	// Targets is the target list from which on_macos and on_linux blocks are
	// derived. Defaults to SupportedTargets() when empty (AC-34).
	Targets []Target
	// Hashes maps each archive filename (ArchiveName(tag, target)) to its
	// lowercase hex SHA-256 digest.
	Hashes map[string]string
}

// RenderFormula renders the Homebrew formula (ze.rb) for a release tag.
// Every macOS and Linux target URL and SHA-256 block is derived from
// opts.Targets (defaulting to SupportedTargets()) rather than hardcoded
// platform lists (AC-19, AC-34). The install block places the POSIX launcher
// at bin/ze, the versioned directory under lib/ze/<tag>/ without any vpp/
// directory (Q-10(a), AC-56), and writes share/ze/install-method holding
// "homebrew".
func RenderFormula(opts *FormulaOptions) (string, error) {
	if opts == nil {
		return "", opererr.New(
			"Homebrew formula options are nil",
			"Rendering ze.rb requires a release tag and artifact checksums.",
			targetsCommand,
		)
	}
	parsed, err := version.ParseRelease(opts.Tag)
	if err != nil {
		return "", err
	}
	tag := parsed.String()

	repo := opts.Repo
	if repo == "" {
		repo = DefaultGitHubRepo
	}

	targets := opts.Targets
	if len(targets) == 0 {
		targets = SupportedTargets()
	}

	var darwinTargets []Target
	var linuxTargets []Target
	for i := range targets {
		target := targets[i]
		if !target.Supported {
			continue
		}
		if target.OS == osDarwin {
			darwinTargets = append(darwinTargets, target)
			continue
		}
		if target.OS == osLinux {
			linuxTargets = append(linuxTargets, target)
		}
	}
	if len(darwinTargets) == 0 && len(linuxTargets) == 0 {
		return "", opererr.New(
			"no supported macOS or Linux targets available for Homebrew formula",
			"ze.rb requires at least one supported darwin or linux target in the target matrix.",
			targetsCommand,
		)
	}

	sortFormulaTargets(darwinTargets)
	sortFormulaTargets(linuxTargets)

	var tb textbuf.Buffer
	tb.Str("class Ze < Formula\n")
	tb.Str("  desc \"Ze Network OS\"\n")
	tb.Str("  homepage \"https://ze-software.net\"\n")
	tb.Str("  version \"").Str(tag).Str("\"\n")
	tb.Str("  license \"Apache-2.0\"\n")

	if len(darwinTargets) > 0 {
		if err := writeFormulaOSBlock(&tb, "on_macos", repo, tag, darwinTargets, opts.Hashes); err != nil {
			return "", err
		}
	}
	if len(linuxTargets) > 0 {
		if err := writeFormulaOSBlock(&tb, "on_linux", repo, tag, linuxTargets, opts.Hashes); err != nil {
			return "", err
		}
	}

	var versionRel textbuf.Buffer
	versionRel.Str(archiveHomePrefix).Str(tag).Byte('/')
	verPrefix := versionRel.String()

	shareRel := strings.TrimPrefix(installlayout.InstallMethodRelPath, "share/")

	tb.Str("\n  def install\n")
	tb.Str("    bin.install \"").Str(archiveLauncherRel).Str("\"\n")
	for _, member := range []string{installlayout.BinaryName, "LICENSE", "README.md"} {
		tb.Str("    (lib/\"ze\"/\"").Str(tag).Str("\").install \"").Str(verPrefix).Str(member).Str("\"\n")
	}
	tb.Str("    (share/\"").Str(shareRel).Str("\").write(\"").Str(installlayout.InstallMethodHomebrew).Str("\\n\")\n")
	tb.Str("  end\n")

	tb.Str("\n  service do\n")
	tb.Str("    run [opt_bin/\"ze\", \"start\"]\n")
	tb.Str("    keep_alive true\n")
	tb.Str("  end\n")

	tb.Str("\n  test do\n")
	tb.Str("    assert_match version.to_s, shell_output(\"#{bin}/ze version\")\n")
	tb.Str("  end\n")
	tb.Str("end\n")

	return tb.String(), nil
}

// WriteFormula renders the Homebrew formula and publishes it atomically to destPath.
func WriteFormula(destPath string, opts *FormulaOptions) error {
	content, err := RenderFormula(opts)
	if err != nil {
		return err
	}
	return writeFileAtomically(destPath, func(w io.Writer) error {
		_, writeErr := io.WriteString(w, content)
		return writeErr
	})
}

func writeFormulaOSBlock(
	tb *textbuf.Buffer,
	osDirective, repo, tag string,
	targets []Target,
	hashes map[string]string,
) error {
	tb.Str("\n  ").Str(osDirective).Str(" do\n")
	for i := range targets {
		target := targets[i]
		cond, err := homebrewArchCondition(target.Arch)
		if err != nil {
			return err
		}
		archiveName := ArchiveName(tag, target)
		sha := hashes[archiveName]
		if sha == "" {
			var problem textbuf.Buffer
			problem.Str("missing SHA-256 hash for Homebrew target ").Str(target.Pair()).
				Str(" (").Str(archiveName).Byte(')')
			return opererr.New(
				problem.String(),
				"Every supported macOS and Linux target in ze.rb must carry its archive SHA-256.",
				"./le build release build tag "+tag,
			)
		}
		if i > 0 {
			tb.Byte('\n')
		}
		tb.Str("    ").Str(cond).Byte('\n')
		tb.Str("      url \"https://github.com/").Str(repo).Str("/releases/download/").
			Str(tag).Byte('/').Str(archiveName).Str("\"\n")
		tb.Str("      sha256 \"").Str(sha).Str("\"\n")
		tb.Str("    end\n")
	}
	tb.Str("  end\n")
	return nil
}

func homebrewArchCondition(arch string) (string, error) {
	switch arch {
	case archARM64:
		return "on_arm do", nil
	case archAMD64:
		return "on_intel do", nil
	case archARM:
		return "if Hardware::CPU.arm? && Hardware::CPU.is_32_bit?", nil
	case arch386:
		return "if Hardware::CPU.intel? && Hardware::CPU.is_32_bit?", nil
	default:
		return "", opererr.New(
			"unsupported Homebrew architecture "+arch,
			"Homebrew formulas map Go architectures arm64, amd64, arm, and 386.",
			targetsCommand,
		)
	}
}

func sortFormulaTargets(targets []Target) {
	slices.SortFunc(targets, func(a, b Target) int {
		return cmp.Or(
			cmp.Compare(formulaArchRank(a.Arch), formulaArchRank(b.Arch)),
			cmp.Compare(a.Arch, b.Arch),
		)
	})
}

func formulaArchRank(arch string) int {
	switch arch {
	case archARM64:
		return 0
	case archAMD64:
		return 1
	case archARM:
		return 2
	case arch386:
		return 3
	default:
		return 4
	}
}
