// Design: docs/architecture/appliance/release-build.md -- deterministic .deb (ar+tar+gzip) and .rpm (google/rpmpack) package generation.
// Related: build.go -- emits .deb and .rpm packages for every supported Linux target; scripts.go -- embedded maintainer scripts; compare.go -- signature-header-free RPM hashing (AC-12, AC-14, AC-34, AC-56).
package buildrelease

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/md5" //nolint:gosec // Debian Policy mandates MD5 digests in control.tar.gz ./md5sums
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/google/rpmpack"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
	"github.com/ze-software/ze/internal/plugins/systemd"
)

const (
	artifactKindDeb = "deb"
	artifactKindRPM = "rpm"

	pkgName        = "ze"
	pkgRelease     = "1"
	pkgMaintainer  = "Ze Software <thomas@ze-software.net>"
	pkgVendor      = "Ze Software"
	pkgHomepage    = "https://ze-software.net"
	pkgSummary     = "Ze Network OS"
	pkgDescription = "Ze is a Network OS written in Go with BGP, interface, and routing daemon support."
	pkgLicenseName = "AGPL-3.0-only"
	pkgRPMGroup    = "System Environment/Daemons"
	rpmBuildHost   = "ze-release-builder"

	pkgPrefix          = "/usr"
	pkgLauncherPath    = "/usr/bin/ze"
	pkgConfigDir       = "/etc/ze"
	pkgSystemdUnitPath = "/usr/lib/systemd/system/ze.service"
	pkgSysusersPath    = "/usr/lib/sysusers.d/ze.conf"
	pkgTmpfilesZePath  = "/usr/lib/tmpfiles.d/ze.conf"
	pkgTmpfilesPkgPath = "/usr/lib/tmpfiles.d/ze-package.conf"
	pkgBashCompPath    = "/usr/share/bash-completion/completions/ze"
	pkgFishCompPath    = "/usr/share/fish/vendor_completions.d/ze.fish"
	pkgDebZshCompPath  = "/usr/share/zsh/vendor-completions/_ze"
	pkgRPMZshCompPath  = "/usr/share/zsh/site-functions/_ze"
	pkgRPMLicensePath  = "/usr/share/licenses/ze/LICENSE"
	pkgRPMPresetPath   = "/usr/lib/systemd/system-preset/50-ze.preset"
	pkgInstallMethod   = "/usr/share/ze/install-method"
	pkgCopyrightPath   = "/usr/share/doc/ze/copyright"

	pkgSysusersContent    = "g ze - -\nu ze - \"Ze Network OS\" /etc/ze /usr/sbin/nologin\n"
	pkgTmpfilesZeContent  = "d /etc/ze 0700 ze ze -\n"
	pkgTmpfilesPkgContent = "d /var/lib/ze-package 0700 root root -\n"
	pkgRPMPresetContent   = "enable ze.service\n"

	debDepends    = "passwd"
	debRecommends = "systemd"

	arMagicHeader = "!<arch>\n"
	arFileMode    = "100644"
	arHeaderSize  = 60
	arNameWidth   = 16
	arMTimeWidth  = 12
	arUIDWidth    = 6
	arGIDWidth    = 6
	arModeWidth   = 8
	arSizeWidth   = 10

	rpmModeRegularFlag = 0o100000
	rpmModeDir         = 0o040755
)

// PackageOptions supplies all inputs required to assemble a deterministic
// Debian (.deb) or RPM (.rpm) package for one Linux release target.
type PackageOptions struct {
	Tag         string
	Target      Target
	BinaryPath  string
	License     []byte
	Readme      []byte
	ModulesTxt  []byte
	Launcher    []byte
	Completions PackageCompletions
	CommitTime  time.Time
	GPGSigner   GPGSigner
	IncludeVPP  bool
	VPPLicenses []VPPComponentLicense
}

type packageFile struct {
	absPath string
	mode    int64
	body    []byte
	rpmType rpmpack.FileType
}

// DebName returns the canonical Debian package filename for tag and target,
// derived strictly from target.DebArch (AC-14, AC-34).
func DebName(tag string, target Target) string {
	var tb textbuf.Buffer
	return tb.Str("ze_").Str(tag).Byte('_').Str(target.DebArch).Str(".deb").String()
}

// RPMName returns the canonical RPM package filename for tag and target,
// derived strictly from target.RPMArch (AC-14, AC-34).
func RPMName(tag string, target Target) string {
	var tb textbuf.Buffer
	return tb.Str("ze-").Str(tag).Byte('-').Str(pkgRelease).Byte('.').Str(target.RPMArch).Str(rpmFileSuffix).String()
}

// PackageUnitContent renders the canonical systemd unit shipped inside .deb
// and .rpm packages, derived directly from systemd.BuildUnitFile with no
// WritableZeHome and explicit opt-in to the root kernel-module loading
// pre-step because /usr/lib/ze is root-owned (AC-14,
// spec-ze-loads-kernel-modules-on-vendor-kernels AC-15).
func PackageUnitContent() []byte {
	return PackageUnitContentForRelease("")
}

// PackageUnitContentForRelease renders the canonical package systemd unit
// admitting only the dedicated /usr/lib/ze/<tag>/vpp runtime directory for
// embedded VPP extraction while preserving the root kernel-module pre-step
// (`spec-vpp-embedded-runtime` AC-37).
func PackageUnitContentForRelease(tag string) []byte {
	var vppRuntimeDir string
	if tag != "" {
		var dirBuf textbuf.Buffer
		dirBuf.Str(pkgPrefix).Byte('/').Str(installlayout.HomeRelPath).Byte('/').Str(tag).Str("/vpp")
		vppRuntimeDir = dirBuf.String()
	}
	return []byte(systemd.BuildUnitFile(systemd.UnitSpec{
		BinaryPath:               pkgLauncherPath,
		ConfigDir:                pkgConfigDir,
		LoadKernelModulesPreStep: true,
		PackageVPPRuntimeDir:     vppRuntimeDir,
	}))
}

// PackageServiceFiles returns a fresh copy of the systemd files keyed by
// absolute install path. The preview checker verifies these same bytes.
func PackageServiceFiles() map[string][]byte {
	return map[string][]byte{
		pkgSystemdUnitPath: PackageUnitContent(),
		pkgSysusersPath:    []byte(pkgSysusersContent),
		pkgTmpfilesZePath:  []byte(pkgTmpfilesZeContent),
		pkgTmpfilesPkgPath: []byte(pkgTmpfilesPkgContent),
	}
}

// PackageServiceFile is one service file of a package that carries VPP.
type PackageServiceFile struct {
	Mode int64
	Body []byte
}

// PackageServiceFilesWithVPP returns, by absolute install path, all base service
// files with the dedicated <tag>/vpp unit directive plus every single-source VPP
// setup file rendered for distribution packages (`AC-36`). The package writer
// installs these files, and the preview checker compares a package with them.
func PackageServiceFilesWithVPP(tag string) map[string]PackageServiceFile {
	files := map[string]PackageServiceFile{
		pkgSystemdUnitPath: {Mode: archiveFileMode, Body: PackageUnitContentForRelease(tag)},
		pkgSysusersPath:    {Mode: archiveFileMode, Body: []byte(pkgSysusersContent)},
		pkgTmpfilesZePath:  {Mode: archiveFileMode, Body: []byte(pkgTmpfilesZeContent)},
		pkgTmpfilesPkgPath: {Mode: archiveFileMode, Body: []byte(pkgTmpfilesPkgContent)},
	}
	for _, f := range systemd.BuildVPPSetupFiles(systemd.PackageVPPSetupLayout()) {
		files[f.Path] = PackageServiceFile{Mode: int64(f.Mode), Body: []byte(f.Body)}
	}
	return files
}

// RenderPackageCopyright renders /usr/share/doc/ze/copyright deterministically
// from the repository LICENSE and vendored Go module list in vendor/modules.txt
// with zero VPP components (AC-14, AC-56).
func RenderPackageCopyright(license, modulesTxt []byte) []byte {
	return RenderPackageCopyrightWithVPP(license, modulesTxt, nil)
}

// RenderPackageCopyrightWithVPP renders /usr/share/doc/ze/copyright including
// attribution for each bundled VPP component when vppLicenses is non-empty
// (`spec-vpp-embedded-runtime` AC-24).
func RenderPackageCopyrightWithVPP(license, modulesTxt []byte, vppLicenses []VPPComponentLicense) []byte {
	var tb textbuf.Buffer
	tb.Str("Format: https://www.debian.org/doc/packaging-manuals/copyright-format/1.0/\n")
	tb.Str("Upstream-Name: ze\n")
	tb.Str("Source: https://github.com/ze-software/ze\n\n")
	tb.Str("Files: *\n")
	tb.Str("Copyright: 2025-2026 Thomas Mangin\n")
	tb.Str("License: ").Str(pkgLicenseName).Str("\n\n")

	licText := strings.TrimSpace(string(license))
	for line := range strings.SplitSeq(licText, "\n") {
		if strings.TrimSpace(line) == "" {
			tb.Str(" .\n")
			continue
		}
		tb.Byte(' ').Str(line).Byte('\n')
	}

	modules := parseBundledModules(modulesTxt)
	if len(modules) > 0 {
		tb.Str("\nBundled Go Modules:\n")
		for _, mod := range modules {
			tb.Str(" - ").Str(mod).Byte('\n')
		}
	}
	return append([]byte(tb.String()), RenderVPPComponentLicenses(vppLicenses)...)
}

// RenderVPPComponentLicenses renders the attribution of the bundled VPP
// components, the last part of a copyright file whose package carries VPP. It
// answers nothing for no licences. The preview checker compares a package's
// copyright file with it.
func RenderVPPComponentLicenses(vppLicenses []VPPComponentLicense) []byte {
	if len(vppLicenses) == 0 {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str("\nBundled VPP Components:\n")
	for _, comp := range vppLicenses {
		tb.Str("\nComponent: ").Str(comp.Component).Byte('\n')
		if comp.Copyright != "" {
			tb.Str("Copyright: ").Str(comp.Copyright).Byte('\n')
		}
		tb.Str("License: ").Str(comp.License).Byte('\n')
		trimmed := strings.TrimSpace(comp.Text)
		if trimmed == "" {
			continue
		}
		for line := range strings.SplitSeq(trimmed, "\n") {
			if strings.TrimSpace(line) == "" {
				tb.Str(" .\n")
				continue
			}
			tb.Byte(' ').Str(line).Byte('\n')
		}
	}
	return []byte(tb.String())
}

func parseBundledModules(modulesTxt []byte) []string {
	if len(modulesTxt) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	var modules []string
	for rawLine := range strings.SplitSeq(string(modulesTxt), "\n") {
		line := strings.TrimSpace(rawLine)
		rest, ok := strings.CutPrefix(line, "# ")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) < 2 {
			continue
		}
		entry := fields[0] + " " + fields[1]
		if seen[entry] {
			continue
		}
		seen[entry] = true
		modules = append(modules, entry)
	}
	slices.Sort(modules)
	return modules
}

func validatePackageOptions(opts *PackageOptions, method string) error {
	if opts == nil {
		return opererr.New(
			"package options are nil",
			"Assembling a Linux release package requires tag, target, binary, and metadata.",
			targetsCommand,
		)
	}
	if _, err := version.ParseRelease(opts.Tag); err != nil {
		return err
	}
	if opts.Target.OS != osLinux {
		return opererr.New(
			"cannot build "+method+" package for non-Linux target "+opts.Target.Pair(),
			"Debian and RPM packages are produced only for Linux release targets.",
			targetsCommand,
		)
	}
	if method == installlayout.InstallMethodDeb {
		if opts.Target.DebArch == "" {
			return opererr.New(
				"missing Debian architecture mapping for target "+opts.Target.Pair(),
				"Every Linux release target must define a DebArch value in targets.go.",
				targetsCommand,
			)
		}
	}
	if method == installlayout.InstallMethodRPM {
		if opts.Target.RPMArch == "" {
			return opererr.New(
				"missing RPM architecture mapping for target "+opts.Target.Pair(),
				"Every Linux release target must define an RPMArch value in targets.go.",
				targetsCommand,
			)
		}
	}
	if opts.BinaryPath == "" {
		return opererr.New(
			"package binary path is empty",
			"A compiled Linux ze binary is required to build a release package.",
			targetsCommand,
		)
	}
	if len(opts.Launcher) == 0 {
		return opererr.New(
			"package launcher script is empty",
			"Every release package must embed internal/core/installlayout/launcher.sh at /usr/bin/ze.",
			"verify internal/core/installlayout/launcher.sh is embedded",
		)
	}
	if len(opts.License) == 0 {
		return opererr.New(
			"package LICENSE content is empty",
			"Every release package must include LICENSE in the version directory and copyright file.",
			"verify LICENSE is committed in the release tag",
		)
	}
	if len(opts.Readme) == 0 {
		return opererr.New(
			"package README.md content is empty",
			"Every release package must include README.md in the version directory.",
			"verify README.md is committed in the release tag",
		)
	}
	if opts.CommitTime.IsZero() {
		return opererr.New(
			"package commit time is zero",
			"Reproducible packages require the tagged commit's UTC timestamp for all file headers.",
			targetsCommand,
		)
	}
	return ValidatePackageCompletions(opts.Completions)
}

func buildPackagePayload(opts *PackageOptions, method string) ([]packageFile, error) {
	if err := validatePackageOptions(opts, method); err != nil {
		return nil, err
	}
	binaryBytes, err := os.ReadFile(opts.BinaryPath) //nolint:gosec // caller supplies built target binary path
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"cannot read built binary "+opts.BinaryPath+" for "+method+" package",
			"The compiled ze binary must be readable when assembling release packages.",
			"verify "+opts.BinaryPath+" was built",
		)
	}

	versionDir := pkgPrefix + "/" + installlayout.HomeRelPath + "/" + opts.Tag
	files := []packageFile{
		{absPath: pkgLauncherPath, mode: archiveExecMode, body: opts.Launcher},
		{absPath: versionDir + "/LICENSE", mode: archiveFileMode, body: opts.License},
		{absPath: versionDir + "/README.md", mode: archiveFileMode, body: opts.Readme},
		{absPath: versionDir + "/" + installlayout.BinaryName, mode: archiveExecMode, body: binaryBytes},
		{absPath: pkgBashCompPath, mode: archiveFileMode, body: opts.Completions.Bash},
		{absPath: pkgFishCompPath, mode: archiveFileMode, body: opts.Completions.Fish},
		{absPath: pkgInstallMethod, mode: archiveFileMode, body: []byte(method + "\n")},
	}
	// The final sort by absolute path fixes the order for both package formats.
	if opts.IncludeVPP {
		for name, file := range PackageServiceFilesWithVPP(opts.Tag) {
			files = append(files, packageFile{absPath: name, mode: file.Mode, body: file.Body})
		}
	} else {
		for name, body := range PackageServiceFiles() {
			files = append(files, packageFile{absPath: name, mode: archiveFileMode, body: body})
		}
	}
	copyrightBody := RenderPackageCopyrightWithVPP(opts.License, opts.ModulesTxt, opts.VPPLicenses)
	switch method {
	case installlayout.InstallMethodDeb:
		files = append(files,
			packageFile{absPath: pkgCopyrightPath, mode: archiveFileMode, body: copyrightBody},
			packageFile{absPath: pkgDebZshCompPath, mode: archiveFileMode, body: opts.Completions.Zsh},
		)
	case installlayout.InstallMethodRPM:
		files = append(files,
			packageFile{absPath: pkgRPMPresetPath, mode: archiveFileMode, body: []byte(pkgRPMPresetContent)},
			packageFile{absPath: pkgRPMLicensePath, mode: archiveFileMode, body: opts.License, rpmType: rpmpack.LicenceFile},
			packageFile{absPath: pkgRPMZshCompPath, mode: archiveFileMode, body: opts.Completions.Zsh},
		)
		if opts.IncludeVPP {
			files = append(files,
				packageFile{absPath: pkgCopyrightPath, mode: archiveFileMode, body: copyrightBody},
			)
		}
	}
	slices.SortFunc(files, func(a, b packageFile) int {
		return cmp.Compare(a.absPath, b.absPath)
	})
	for i := range files {
		if err := validatePackageFilePath(files[i].absPath, opts.IncludeVPP); err != nil {
			return nil, err
		}
	}
	return files, nil
}

func isAllowedPackageVPPSetupPath(absPath string) bool {
	layout := systemd.PackageVPPSetupLayout()
	allowed := []string{
		layout.UnitPath,
		layout.PolkitRulePath,
		layout.TmpfilesPath,
		layout.VhostUdevRulePath,
		layout.VhostTmpfilesPath,
		layout.CardHelperPath,
	}
	return slices.Contains(allowed, absPath)
}

func validatePackageFilePath(absPath string, includeVPP bool) error {
	lower := strings.ToLower(absPath)
	if strings.Contains(lower, "vpp") {
		if !includeVPP {
			return opererr.New(
				"forbidden VPP path in release package: "+absPath,
				"A package written without IncludeVPP holds a ze without the VPP bundle, so VPP setup files would name a runtime it does not have.",
				targetsCommand,
			)
		}
		if !isAllowedPackageVPPSetupPath(absPath) {
			return opererr.New(
				"forbidden VPP payload path in release package: "+absPath,
				"Release packages carry VPP inside /usr/lib/ze/<release>/ze and include only systemd/udev/polkit setup companions, never VPP binaries, libraries, or plugins (AC-24).",
				targetsCommand,
			)
		}
	}
	if includeVPP {
		if strings.HasSuffix(lower, ".so") {
			return opererr.New(
				"forbidden VPP shared library path in release package: "+absPath,
				"Release packages carry VPP inside /usr/lib/ze/<release>/ze and never ship loose VPP libraries or plugins (AC-24).",
				targetsCommand,
			)
		}
		if strings.Contains(lower, "/vpp_plugins/") {
			return opererr.New(
				"forbidden VPP shared library path in release package: "+absPath,
				"Release packages carry VPP inside /usr/lib/ze/<release>/ze and never ship loose VPP libraries or plugins (AC-24).",
				targetsCommand,
			)
		}
	}
	if strings.HasPrefix(lower, "/etc/ze") {
		return opererr.New(
			"forbidden daemon config path in release package: "+absPath,
			"Release packages must never embed /etc/ze configuration or credentials (AC-6).",
			targetsCommand,
		)
	}
	if strings.HasPrefix(lower, "/etc/apt") {
		return opererr.New(
			"forbidden repository config path in release package: "+absPath,
			"First-release packages must carry no repository configuration or keys (AC-6).",
			targetsCommand,
		)
	}
	if strings.HasPrefix(lower, "/etc/yum.repos.d") {
		return opererr.New(
			"forbidden repository config path in release package: "+absPath,
			"First-release packages must carry no repository configuration or keys (AC-6).",
			targetsCommand,
		)
	}
	return nil
}

// WriteDebPackage builds a byte-reproducible Debian binary package (.deb) at
// destPath using stdlib GNU ar + USTAR tar + gzip with fixed root ownership,
// commit timestamps, and zero gzip header timestamps (AC-12, AC-14, AC-15, AC-16).
func WriteDebPackage(destPath string, opts *PackageOptions) error {
	files, err := buildPackagePayload(opts, installlayout.InstallMethodDeb)
	if err != nil {
		return err
	}
	modTime := opts.CommitTime.UTC().Truncate(time.Second)

	controlTarGz, err := buildDebControlTarGz(opts, files, modTime)
	if err != nil {
		return err
	}
	dataTarGz, err := buildDebDataTarGz(files, modTime)
	if err != nil {
		return err
	}

	return writeFileAtomically(destPath, func(w io.Writer) error {
		if _, err := io.WriteString(w, arMagicHeader); err != nil {
			return err
		}
		if err := writeArMember(w, "debian-binary", modTime, []byte("2.0\n")); err != nil {
			return err
		}
		if err := writeArMember(w, "control.tar.gz", modTime, controlTarGz); err != nil {
			return err
		}
		return writeArMember(w, "data.tar.gz", modTime, dataTarGz)
	})
}

func buildDebControlTarGz(opts *PackageOptions, files []packageFile, modTime time.Time) ([]byte, error) {
	var totalBytes int64
	for i := range files {
		totalBytes += int64(len(files[i].body))
	}
	installedKiB := max((totalBytes+1023)/1024, 1)

	var control textbuf.Buffer
	control.Str("Package: ").Str(pkgName).Byte('\n')
	control.Str("Version: ").Str(opts.Tag).Byte('\n')
	control.Str("Architecture: ").Str(opts.Target.DebArch).Byte('\n')
	control.Str("Maintainer: ").Str(pkgMaintainer).Byte('\n')
	control.Str("Installed-Size: ").Int(installedKiB).Byte('\n')
	control.Str("Section: net\n")
	control.Str("Priority: optional\n")
	control.Str("Depends: ").Str(debDepends).Byte('\n')
	control.Str("Recommends: ").Str(debRecommends).Byte('\n')
	control.Str("Homepage: ").Str(pkgHomepage).Byte('\n')
	control.Str("Description: ").Str(pkgSummary).Byte('\n')
	control.Byte(' ').Str(pkgDescription).Byte('\n')

	var md5sums textbuf.Buffer
	for i := range files {
		rel := strings.TrimPrefix(files[i].absPath, "/")
		sum := md5.Sum(files[i].body) //nolint:gosec // Debian Policy mandates MD5 digests in ./md5sums
		md5sums.Str(hex.EncodeToString(sum[:])).Str("  ").Str(rel).Byte('\n')
	}

	scripts := PackageMaintainerScripts()
	members := []tarMember{
		{name: "./control", mode: archiveFileMode, body: []byte(control.String())},
		{name: "./md5sums", mode: archiveFileMode, body: []byte(md5sums.String())},
		{name: "./postinst", mode: archiveExecMode, body: []byte(scripts.PostInstall)},
		{name: "./postrm", mode: archiveExecMode, body: []byte(scripts.PostRemove)},
		{name: "./preinst", mode: archiveExecMode, body: []byte(scripts.PreInstall)},
		{name: "./prerm", mode: archiveExecMode, body: []byte(scripts.PreRemove)},
	}

	var buf bytes.Buffer
	if err := writeDeterministicTarGz(&buf, nil, members, modTime); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func buildDebDataTarGz(files []packageFile, modTime time.Time) ([]byte, error) {
	dirSet := make(map[string]bool)
	members := make([]tarMember, 0, len(files))
	for i := range files {
		tarPath := "." + files[i].absPath
		members = append(members, tarMember{
			name: tarPath,
			mode: files[i].mode,
			body: files[i].body,
		})
		for cur := path.Dir(tarPath); cur != "." && cur != "/"; cur = path.Dir(cur) {
			dirSet["./"+strings.TrimPrefix(cur, "./")+"/"] = true
		}
	}
	dirs := make([]string, 0, len(dirSet))
	for dir := range dirSet {
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)

	var buf bytes.Buffer
	if err := writeDeterministicTarGz(&buf, dirs, members, modTime); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeDeterministicTarGz(w io.Writer, dirs []string, members []tarMember, modTime time.Time) error {
	gz, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	gz.Header.ModTime = time.Time{}
	gz.Header.OS = gzipOSUnknown
	gz.Header.Name = ""
	gz.Header.Comment = ""

	tw := tar.NewWriter(gz)
	for _, dir := range dirs {
		hdr := &tar.Header{
			Typeflag: tar.TypeDir,
			Name:     dir,
			Mode:     archiveExecMode,
			Uid:      0,
			Gid:      0,
			Uname:    archiveRootOwner,
			Gname:    archiveRootOwner,
			ModTime:  modTime,
			Format:   tar.FormatUSTAR,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return err
		}
	}
	for i := range members {
		m := members[i]
		hdr := &tar.Header{
			Typeflag: tar.TypeReg,
			Name:     m.name,
			Size:     int64(len(m.body)),
			Mode:     m.mode,
			Uid:      0,
			Gid:      0,
			Uname:    archiveRootOwner,
			Gname:    archiveRootOwner,
			ModTime:  modTime,
			Format:   tar.FormatUSTAR,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return err
		}
		if _, err := tw.Write(m.body); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return err
		}
	}
	if err := tw.Close(); err != nil {
		_ = gz.Close()
		return err
	}
	return gz.Close()
}

func writeArMember(w io.Writer, name string, modTime time.Time, body []byte) error {
	if len(name) > arNameWidth {
		return errors.New("ar member name exceeds 16 bytes: " + name)
	}
	var mtimeBuf textbuf.Buffer
	mtimeBuf.Int(modTime.Unix())
	var sizeBuf textbuf.Buffer
	sizeBuf.Int(int64(len(body)))

	var hdr [arHeaderSize]byte
	for i := range hdr {
		hdr[i] = ' '
	}
	copy(hdr[0:arNameWidth], name)
	copy(hdr[16:16+arMTimeWidth], mtimeBuf.String())
	copy(hdr[28:28+arUIDWidth], "0")
	copy(hdr[34:34+arGIDWidth], "0")
	copy(hdr[40:40+arModeWidth], arFileMode)
	copy(hdr[48:48+arSizeWidth], sizeBuf.String())
	hdr[58] = '`'
	hdr[59] = '\n'

	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if _, err := w.Write(body); err != nil {
		return err
	}
	if len(body)%2 != 0 {
		if _, err := w.Write([]byte{'\n'}); err != nil {
			return err
		}
	}
	return nil
}

// WriteRPMPackage builds a byte-reproducible RPM package at destPath using
// github.com/google/rpmpack (AC-12, AC-14, AC-15, AC-16, AC-17). When
// opts.GPGSigner is non-nil, the signature header carries OpenPGP header and
// header+payload signatures while leaving lead, main header, and payload
// byte-identical to an unsigned build.
func WriteRPMPackage(ctx context.Context, destPath string, opts *PackageOptions) error {
	files, err := buildPackagePayload(opts, installlayout.InstallMethodRPM)
	if err != nil {
		return err
	}
	modTime := opts.CommitTime.UTC().Truncate(time.Second)
	mtimeU32 := uint32(modTime.Unix()) //nolint:gosec // CalVer release timestamps fit in uint32 until year 2106

	meta := rpmpack.RPMMetaData{
		Name:        pkgName,
		Summary:     pkgSummary,
		Description: pkgDescription,
		Version:     opts.Tag,
		Release:     pkgRelease,
		Arch:        opts.Target.RPMArch,
		OS:          osLinux,
		Vendor:      pkgVendor,
		URL:         pkgHomepage,
		Packager:    pkgMaintainer,
		Group:       pkgRPMGroup,
		Licence:     pkgLicenseName,
		BuildHost:   rpmBuildHost,
		Compressor:  "gzip",
		Epoch:       rpmpack.NoEpoch,
		BuildTime:   modTime,
		Requires: rpmpack.Relations{
			{Name: "/bin/sh", Sense: rpmpack.SenseAny},
			{Name: "shadow-utils", Sense: rpmpack.SenseAny},
		},
		Recommends: rpmpack.Relations{
			{Name: "systemd", Sense: rpmpack.SenseAny},
		},
	}
	rpm, err := rpmpack.NewRPM(meta)
	if err != nil {
		return opererr.Wrap(
			err,
			"cannot initialize RPM package builder for "+opts.Target.Pair(),
			"Check RPM package metadata and compressor configuration.",
			targetsCommand,
		)
	}

	scripts := PackageMaintainerScripts()
	rpm.AddPrein(scripts.PreInstall)
	rpm.AddPostin(scripts.PostInstall)
	rpm.AddPreun(scripts.PreRemove)
	rpm.AddPostun(scripts.PostRemove)

	// Own only Ze-specific directories so installing on Rocky/Fedora never
	// conflicts with system directories owned by filesystem or systemd RPMs.
	ownedDirs := []string{
		"/usr/lib/ze",
		"/usr/lib/ze/" + opts.Tag,
		"/usr/share/licenses/ze",
		"/usr/share/ze",
	}
	if opts.IncludeVPP {
		ownedDirs = append(ownedDirs, "/usr/share/doc/ze")
	}
	for _, dir := range ownedDirs {
		rpm.AddFile(rpmpack.RPMFile{
			Name:  dir,
			Mode:  rpmModeDir,
			Owner: archiveRootOwner,
			Group: archiveRootOwner,
			MTime: mtimeU32,
			Type:  rpmpack.GenericFile,
		})
	}

	for i := range files {
		f := files[i]
		rpm.AddFile(rpmpack.RPMFile{
			Name:  f.absPath,
			Body:  f.body,
			Mode:  rpmModeRegularFlag | uint(f.mode), //nolint:gosec // fixed POSIX permissions 0644/0755
			Owner: archiveRootOwner,
			Group: archiveRootOwner,
			MTime: mtimeU32,
			Type:  f.rpmType,
		})
	}

	if opts.GPGSigner != nil {
		rpm.SetPGPSigner(func(payload []byte) ([]byte, error) {
			return opts.GPGSigner.DetachSignBinary(ctx, payload)
		})
	}

	return writeFileAtomically(destPath, func(w io.Writer) error {
		if writeErr := rpm.Write(w); writeErr != nil {
			return opererr.Wrap(
				writeErr,
				"cannot write RPM package "+destPath,
				"Verify disk space and GPG signing availability for RPM generation.",
				gpgCardFix,
			)
		}
		return nil
	})
}
