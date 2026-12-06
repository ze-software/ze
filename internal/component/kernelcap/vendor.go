// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: loader/vendor.go -- re-exported VendorFamily and DetectVendor aliases for loader
// Related: doctor_modules.go -- ze doctor kernel-modules readiness check
// Related: render.go -- refusal and warning rendering using family fix commands
//
// VendorFamily identifies the Linux distribution family solely to select
// static package-manager fix commands in refusal and doctor messages. Raw
// os-release values are untrusted text and are never interpolated into any
// command built here.

package kernelcap

import (
	"os"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	etcOSReleasePath = "/etc/os-release"
	usrOSReleasePath = "/usr/lib/os-release"
)

// VendorFamily classifies a vendor Linux distribution for selecting static
// package-manager fix commands.
type VendorFamily string

const (
	// FamilyDebian covers Debian and Debian derivatives such as Ubuntu.
	FamilyDebian VendorFamily = "debian"
	// FamilyRHEL covers RHEL, Fedora, Rocky, AlmaLinux, CentOS Stream, and Oracle Linux.
	FamilyRHEL VendorFamily = "rhel"
	// FamilyArch covers Arch Linux and derivatives.
	FamilyArch VendorFamily = "arch"
	// FamilyAlpine covers Alpine Linux.
	FamilyAlpine VendorFamily = "alpine"
	// FamilyUnrecognised covers any distribution not matching the families above.
	FamilyUnrecognised VendorFamily = "unrecognised" //nolint:misspell // spec contract spelling
)

const (
	fixInstallKmodNeutral = "install kmod (modprobe)"
	fixModprobeTemplate   = "sudo modprobe -- <module>"
)

// KmodInstallCommand returns the static package-manager command to install
// kmod (providing modprobe) for this distribution family.
func (f VendorFamily) KmodInstallCommand() string {
	// Open set: VendorFamily may arrive from a LoadRecord string.
	switch f {
	case FamilyDebian:
		return "sudo apt install kmod"
	case FamilyRHEL:
		return "sudo dnf install kmod"
	case FamilyArch:
		return "sudo pacman -S kmod"
	case FamilyAlpine:
		return "sudo apk add kmod"
	case FamilyUnrecognised:
		return fixInstallKmodNeutral
	default:
		return fixInstallKmodNeutral
	}
}

// ExtraModulesInstallCommand returns the static package-manager command to
// install extra kernel modules for release on this distribution family.
// Untrusted os-release values are never interpolated; release is appended only
// when it consists exclusively of safe kernel-release token characters.
func (f VendorFamily) ExtraModulesInstallCommand(release string) string {
	// Open set: VendorFamily may arrive from a LoadRecord string.
	switch f {
	case FamilyRHEL:
		if isSafeKernelRelease(release) {
			return "sudo dnf install kernel-modules-extra-" + release
		}
		return "sudo dnf install kernel-modules-extra"
	case FamilyDebian:
		if isSafeKernelRelease(release) {
			return "sudo apt install linux-image-" + release
		}
		return "sudo apt install linux-image"
	case FamilyArch:
		return "sudo pacman -S linux"
	case FamilyAlpine:
		return "sudo apk add linux-lts"
	case FamilyUnrecognised:
		return fixModprobeTemplate
	default:
		return fixModprobeTemplate
	}
}

// extraModulesFixForModule returns the concrete package or modprobe fix command
// when loading module failed on release. For known families it returns the
// family's package install command; for an unrecognized family it returns the
// neutral modprobe command naming module.
func (f VendorFamily) extraModulesFixForModule(release, module string) string {
	// Open set: VendorFamily may arrive from a LoadRecord string.
	switch f {
	case FamilyDebian, FamilyRHEL, FamilyArch, FamilyAlpine:
		return f.ExtraModulesInstallCommand(release)
	case FamilyUnrecognised:
		if module != "" {
			return "sudo modprobe -- " + module
		}
		return fixModprobeTemplate
	default:
		if module != "" {
			return "sudo modprobe -- " + module
		}
		return fixModprobeTemplate
	}
}

// isSafeKernelRelease reports whether release contains only safe kernel release
// token characters ([A-Za-z0-9._+-], starting with an ASCII letter or digit)
// and fits a bounded length so no shell metacharacters or whitespace can enter
// a suggested install command.
func isSafeKernelRelease(release string) bool {
	if release == "" {
		return false
	}
	if len(release) > 128 {
		return false
	}
	if !isASCIIAlphaNum(release[0]) {
		return false
	}
	for i := 1; i < len(release); i++ {
		c := release[i]
		if isASCIIAlphaNum(c) {
			continue
		}
		switch c {
		case '.', '_', '+', '-':
			continue
		default:
			return false
		}
	}
	return true
}

func isASCIIAlphaNum(c byte) bool {
	if c >= '0' && c <= '9' {
		return true
	}
	if c >= 'a' && c <= 'z' {
		return true
	}
	return c >= 'A' && c <= 'Z'
}

// DetectVendor reads os-release and classifies the host distribution family,
// returning both the family and the raw ID value for logging and diagnostics.
//
// When paths are given, the first readable path is parsed. Otherwise, if
// TestOSReleasePath() is non-empty (zetest builds only), only that path is
// consulted. Otherwise, /etc/os-release then /usr/lib/os-release are tried per
// os-release(5). An unreadable file yields FamilyUnrecognised, "".
func DetectVendor(paths ...string) (family VendorFamily, id string) {
	candidates := osReleaseCandidates(paths)
	for _, p := range candidates {
		data, err := os.ReadFile(p) //nolint:gosec // os-release path from fixed os-release(5) locations or test fixture
		if err != nil {
			continue
		}
		return ParseOSRelease(data)
	}
	return FamilyUnrecognised, ""
}

// ParseOSRelease parses os-release(5) content into a VendorFamily and the raw
// ID value. All values are treated as untrusted text and only select a static
// family constant.
func ParseOSRelease(data []byte) (family VendorFamily, id string) {
	var idLike string
	for rawLine := range strings.SplitSeq(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		key, rawVal, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val := unquoteOSReleaseValue(strings.TrimSpace(rawVal))
		switch key {
		case "ID":
			id = val
		case "ID_LIKE":
			idLike = val
		}
	}
	if fam, ok := classifyVendorToken(id); ok {
		return fam, id
	}
	for tok := range strings.FieldsSeq(idLike) {
		if fam, ok := classifyVendorToken(tok); ok {
			return fam, id
		}
	}
	return FamilyUnrecognised, id
}

func osReleaseCandidates(paths []string) []string {
	if len(paths) > 0 {
		return paths
	}
	if override := TestOSReleasePath(); override != "" {
		return []string{override}
	}
	return []string{etcOSReleasePath, usrOSReleasePath}
}

func classifyVendorToken(token string) (VendorFamily, bool) {
	switch strings.ToLower(strings.TrimSpace(token)) {
	case "debian":
		return FamilyDebian, true
	case "rhel", "fedora":
		return FamilyRHEL, true
	case "arch":
		return FamilyArch, true
	case "alpine":
		return FamilyAlpine, true
	default:
		return "", false
	}
}

func unquoteOSReleaseValue(raw string) string {
	if len(raw) < 2 {
		return raw
	}
	first := raw[0]
	last := raw[len(raw)-1]
	if first == '\'' && last == '\'' {
		return raw[1 : len(raw)-1]
	}
	if first != '"' {
		return raw
	}
	if last != '"' {
		return raw
	}
	inner := raw[1 : len(raw)-1]
	var tb textbuf.Buffer
	for i := 0; i < len(inner); i++ {
		if inner[i] == '\\' && i+1 < len(inner) {
			switch next := inner[i+1]; next {
			case '"', '\\', '$', '`':
				tb.Byte(next)
				i++
				continue
			}
		}
		tb.Byte(inner[i])
	}
	return tb.String()
}
