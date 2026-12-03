// Design: docs/architecture/appliance/release-build.md -- single authoritative release target matrix.
// Related: actions.go -- exposes the target table through `le build release targets`.
//
// Package buildrelease owns the `le build release` command and the single
// authoritative target matrix from which release archives, packages, and the
// Homebrew formula derive their target lists.
package buildrelease

import (
	"slices"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	osLinux   = "linux"
	osDarwin  = "darwin"
	osWindows = "windows"
	osFreeBSD = "freebsd"
	osOpenBSD = "openbsd"

	archAMD64 = "amd64"
	archARM64 = "arm64"
	archARM   = "arm"
	arch386   = "386"

	archiveTarGz = "tar.gz"
	archiveZip   = "zip"

	pinGOAMD64 = "v1"
	pinGOARM   = "7"
	pinGOARM64 = "v8.0"
	pinGO386   = "sse2"

	reasonWindowsStubs = "Windows build lacks non-Unix syscall, signal, and socket stubs"
	reasonFreeBSD64    = "FreeBSD build lacks verified daemon platform and syscall support"
	reasonOpenBSD64    = "OpenBSD build lacks verified daemon platform and syscall support"

	targetsCommand = "./le build release targets"
)

// Target describes one OS/architecture pair in the release matrix, carrying
// its support status, archive and Linux package metadata, and Go
// microarchitecture pin values.
type Target struct {
	OS                string `json:"os"`
	Arch              string `json:"arch"`
	Supported         bool   `json:"supported"`
	UnsupportedReason string `json:"unsupported-reason,omitempty"`
	ArchiveFormat     string `json:"archive-format"`
	DebArch           string `json:"deb-arch,omitempty"`
	RPMArch           string `json:"rpm-arch,omitempty"`
	GOAMD64           string `json:"goamd64,omitempty"`
	GOARM             string `json:"goarm,omitempty"`
	GOARM64           string `json:"goarm64,omitempty"`
	GO386             string `json:"go386,omitempty"`
}

// Pair answers the target formatted as "<os>/<arch>".
func (t Target) Pair() string {
	var tb textbuf.Buffer
	return tb.Str(t.OS).Byte('/').Str(t.Arch).String()
}

// TargetsResult is the structured payload answered by `le build release targets`.
type TargetsResult struct {
	Total       int      `json:"total"`
	Supported   int      `json:"supported"`
	Unsupported int      `json:"unsupported"`
	Targets     []Target `json:"targets"`
}

// Text renders the target matrix as an operator-readable table when no pipe
// operator overrides the output format.
func (r TargetsResult) Text() string {
	var tb textbuf.Buffer
	tb.Str("TARGET\tSTATUS\tARCHIVE\tREASON\n")
	for i := range r.Targets {
		target := &r.Targets[i]
		tb.Str(target.OS).Byte('/').Str(target.Arch).Byte('\t')
		if target.Supported {
			tb.Str("supported")
		} else {
			tb.Str("unsupported")
		}
		tb.Byte('\t').Str(target.ArchiveFormat).Byte('\t')
		if target.UnsupportedReason == "" {
			tb.Byte('-')
		} else {
			tb.Str(target.UnsupportedReason)
		}
		tb.Byte('\n')
	}
	return tb.String()
}

// releaseTargets is the single authoritative tuios target matrix:
// 5 OSes (linux, darwin, windows, freebsd, openbsd) x 4 arches
// (amd64, arm64, arm, 386) minus the 4 exclusions (windows/arm,
// windows/arm64, freebsd/arm, openbsd/arm) = 16 pairs.
var releaseTargets = []Target{
	{
		OS:            osLinux,
		Arch:          archAMD64,
		Supported:     true,
		ArchiveFormat: archiveTarGz,
		DebArch:       "amd64",
		RPMArch:       "x86_64",
		GOAMD64:       pinGOAMD64,
	},
	{
		OS:            osLinux,
		Arch:          archARM64,
		Supported:     true,
		ArchiveFormat: archiveTarGz,
		DebArch:       "arm64",
		RPMArch:       "aarch64",
		GOARM64:       pinGOARM64,
	},
	{
		OS:                osLinux,
		Arch:              archARM,
		Supported:         false,
		UnsupportedReason: "32-bit Linux ARM build fails on 64-bit syscall and architecture assumptions",
		ArchiveFormat:     archiveTarGz,
		DebArch:           "armhf",
		RPMArch:           "armv7hl",
		GOARM:             pinGOARM,
	},
	{
		OS:                osLinux,
		Arch:              arch386,
		Supported:         false,
		UnsupportedReason: "32-bit Linux 386 build fails on 64-bit syscall and architecture assumptions",
		ArchiveFormat:     archiveTarGz,
		DebArch:           "i386",
		RPMArch:           "i686",
		GO386:             pinGO386,
	},
	{
		OS:            osDarwin,
		Arch:          archAMD64,
		Supported:     true,
		ArchiveFormat: archiveTarGz,
		GOAMD64:       pinGOAMD64,
	},
	{
		OS:            osDarwin,
		Arch:          archARM64,
		Supported:     true,
		ArchiveFormat: archiveTarGz,
		GOARM64:       pinGOARM64,
	},
	{
		OS:                osDarwin,
		Arch:              archARM,
		Supported:         false,
		UnsupportedReason: "Go toolchain does not support macOS (darwin) on 32-bit ARM",
		ArchiveFormat:     archiveTarGz,
		GOARM:             pinGOARM,
	},
	{
		OS:                osDarwin,
		Arch:              arch386,
		Supported:         false,
		UnsupportedReason: "Go toolchain dropped darwin/386 support in Go 1.15",
		ArchiveFormat:     archiveTarGz,
		GO386:             pinGO386,
	},
	{
		OS:                osWindows,
		Arch:              archAMD64,
		Supported:         false,
		UnsupportedReason: reasonWindowsStubs,
		ArchiveFormat:     archiveZip,
		GOAMD64:           pinGOAMD64,
	},
	{
		OS:                osWindows,
		Arch:              arch386,
		Supported:         false,
		UnsupportedReason: reasonWindowsStubs,
		ArchiveFormat:     archiveZip,
		GO386:             pinGO386,
	},
	{
		OS:                osFreeBSD,
		Arch:              archAMD64,
		Supported:         false,
		UnsupportedReason: reasonFreeBSD64,
		ArchiveFormat:     archiveTarGz,
		GOAMD64:           pinGOAMD64,
	},
	{
		OS:                osFreeBSD,
		Arch:              archARM64,
		Supported:         false,
		UnsupportedReason: reasonFreeBSD64,
		ArchiveFormat:     archiveTarGz,
		GOARM64:           pinGOARM64,
	},
	{
		OS:                osFreeBSD,
		Arch:              arch386,
		Supported:         false,
		UnsupportedReason: "FreeBSD 32-bit build lacks verified daemon platform and 32-bit syscall support",
		ArchiveFormat:     archiveTarGz,
		GO386:             pinGO386,
	},
	{
		OS:                osOpenBSD,
		Arch:              archAMD64,
		Supported:         false,
		UnsupportedReason: reasonOpenBSD64,
		ArchiveFormat:     archiveTarGz,
		GOAMD64:           pinGOAMD64,
	},
	{
		OS:                osOpenBSD,
		Arch:              archARM64,
		Supported:         false,
		UnsupportedReason: reasonOpenBSD64,
		ArchiveFormat:     archiveTarGz,
		GOARM64:           pinGOARM64,
	},
	{
		OS:                osOpenBSD,
		Arch:              arch386,
		Supported:         false,
		UnsupportedReason: "OpenBSD 32-bit build lacks verified daemon platform and 32-bit syscall support",
		ArchiveFormat:     archiveTarGz,
		GO386:             pinGO386,
	},
}

// AllTargets returns a copy of every target pair in the release matrix.
func AllTargets() []Target {
	return slices.Clone(releaseTargets)
}

// SupportedTargets returns every target in the release matrix that is
// currently supported for release builds.
func SupportedTargets() []Target {
	out := make([]Target, 0, len(releaseTargets))
	for i := range releaseTargets {
		if releaseTargets[i].Supported {
			out = append(out, releaseTargets[i])
		}
	}
	return out
}

// LookupTarget returns the release matrix entry for goos/goarch when it is
// declared and supported. Unsupported targets are refused with an operator
// error naming both the target and its recorded blocker; unknown or excluded
// targets are refused with an operator error naming the target.
func LookupTarget(goos, goarch string) (Target, error) {
	if goos == "" {
		return Target{}, opererr.New(
			"release target OS is empty",
			"A release target must specify both an OS and an architecture.",
			targetsCommand,
		)
	}
	if goarch == "" {
		return Target{}, opererr.New(
			"release target architecture is empty",
			"A release target must specify both an OS and an architecture.",
			targetsCommand,
		)
	}
	for i := range releaseTargets {
		target := &releaseTargets[i]
		if target.OS != goos {
			continue
		}
		if target.Arch != goarch {
			continue
		}
		if !target.Supported {
			var problem textbuf.Buffer
			problem.Str("release target ").Str(target.Pair()).Str(" is not supported")
			return Target{}, opererr.New(
				problem.String(),
				target.UnsupportedReason,
				targetsCommand,
			)
		}
		return *target, nil
	}
	var problem textbuf.Buffer
	problem.Str("unknown release target ").Str(goos).Byte('/').Str(goarch)
	return Target{}, opererr.New(
		problem.String(),
		"The requested OS/architecture pair is not in the declared release matrix.",
		targetsCommand,
	)
}
