// Design: docs/architecture/testing/qemu-integration.md -- appliance ISO evidence
// Overview: install.go -- the shared installer runner
// Related: install_build.go -- artifacts assembled into the ISO
// Related: install_ventoy.go -- Ventoy imports these ISO primitives
package testqemu

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/ext4fs"
	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The default preserves the appliance config's full valid image range when no exact size is set.
const installImageExtractBytesMaxDefault = int64(64 << 30)

// installDiskExtraBytes sizes the HTTP and ISO proof target disks larger than
// the appliance image so growth is exercised on every install proof.
const installDiskExtraBytes = int64(512 << 20)

type installISOImage struct {
	Image  string
	AppDir string
	Env    []string
	Ze     string
}

func (installer *Installer) prepareISOImage(ctx context.Context, work string) (installISOImage, error) {
	return installer.prepareISOImageInputs(ctx, work, "", "")
}

// prepareISOImageInputs accepts only run-owned init JSON and a complete seed.
// The empty inputs preserve the ordinary installer and OTA preparation.
func (installer *Installer) prepareISOImageInputs(ctx context.Context, work, initJSON, seed string) (installISOImage, error) {
	// Only a run with no ZE_INSTALL_IMAGE spawns `ze appliance build`, which
	// would build a missing runtime kernel. The OTA proof's second build
	// follows this one in the same run, under the same cache key.
	if installer.Options.Image == "" {
		if err := requireCachedRuntimeKernel(installer.Tree, installer.Options.Arch); err != nil {
			return installISOImage{}, err
		}
	}
	ze, err := installer.buildHostZe(ctx, work)
	if err != nil {
		return installISOImage{}, err
	}
	applianceDir := filepath.Join(work, "appliances")
	environ, err := installer.applianceEnv(applianceDir)
	if err != nil {
		return installISOImage{}, err
	}
	initArgs := []string{zeApplianceArea, "init"}
	if initJSON != "" {
		initArgs = append(initArgs, "--config", initJSON)
	}
	initArgs = append(initArgs, InstallApplianceName)
	result, err := installer.run(ctx, commandSpec{Name: ze, Args: initArgs, Dir: installer.Tree, Env: environ, Stdin: strings.NewReader("")})
	if err != nil {
		return installISOImage{}, err
	}
	var tb textbuf.Buffer
	if result.Code != 0 {
		return installISOImage{}, errors.New(tb.Str("ze appliance init failed:\n").
			Str(result.Stdout).Str(result.Stderr).String())
	}
	appDir := filepath.Join(applianceDir, InstallApplianceName)
	if installer.Options.Image != "" {
		source := installer.Options.Image
		if !filepath.IsAbs(source) {
			source = filepath.Join(installer.Tree, source)
		}
		if info, statErr := installer.ops.FS.Stat(source); statErr != nil || !info.Mode().IsRegular() {
			tb.Reset()
			return installISOImage{}, errors.New(tb.Str("ZE_INSTALL_IMAGE does not exist: ").Str(source).String())
		}
		target := filepath.Join(appDir, "ze-override.img")
		if err := copyInstallFile(source, target); err != nil {
			return installISOImage{}, err
		}
		if err := writeInstallSidecar(target); err != nil {
			return installISOImage{}, err
		}
		return installISOImage{Image: target, AppDir: appDir, Env: environ, Ze: ze}, nil
	}
	if err := installer.setApplianceArch(filepath.Join(appDir, "appliance.json")); err != nil {
		return installISOImage{}, err
	}
	if seed != "" {
		if err := installer.ops.FS.WriteFile(filepath.Join(appDir, "ze.conf"), []byte(seed), 0o600); err != nil {
			return installISOImage{}, err
		}
	}
	result, err = installer.run(ctx, commandSpec{Name: ze, Args: []string{zeApplianceArea, zeApplianceVerbBuild, InstallApplianceName}, Dir: installer.Tree, Env: environ})
	if err != nil {
		return installISOImage{}, err
	}
	if result.Code != 0 {
		tb.Reset()
		return installISOImage{}, errors.New(tb.Str("ze appliance build failed:\n").
			Str(result.Stdout).Str(result.Stderr).String())
	}
	images, err := filepath.Glob(filepath.Join(appDir, "ze-*.img"))
	if err != nil {
		return installISOImage{}, err
	}
	if len(images) == 0 {
		return installISOImage{}, errors.New("appliance build produced no image")
	}
	return installISOImage{Image: images[len(images)-1], AppDir: appDir, Env: environ, Ze: ze}, nil
}

func writeInstallSidecar(path string) error {
	digest, err := installSHA256(path)
	if err != nil {
		return err
	}
	return os.WriteFile(path+".sha256", []byte(digest+"  "+filepath.Base(path)+"\n"), 0o600)
}

func (installer *Installer) createISO(ctx context.Context, image installISOImage, kernel, initrd, target string) (string, error) {
	return installer.createISOWithReformat(ctx, image, kernel, initrd, target, "", "ze-install.iso")
}

func (installer *Installer) createISOWithReformat(ctx context.Context, image installISOImage, kernel, initrd, target, reformat, filename string) (string, error) {
	iso := filepath.Join(image.AppDir, filename)
	argv := []string{zeApplianceArea, "iso", "--kernel", kernel, "--initrd", initrd, "--image", filepath.Base(image.Image), "--output", iso}
	if target != "" {
		argv = append(argv, "--target", target)
	}
	if reformat != "" {
		argv = append(argv, "--reformat", reformat)
	}
	argv = append(argv, InstallApplianceName)
	result, err := installer.run(ctx, commandSpec{Name: image.Ze, Args: argv, Dir: installer.Tree, Env: image.Env})
	if err != nil {
		return "", err
	}
	if result.Code != 0 {
		var tb textbuf.Buffer
		return "", errors.New(tb.Str("ze appliance iso failed:\n").Str(result.Stdout).Str(result.Stderr).String())
	}
	if info, statErr := installer.ops.FS.Stat(iso); statErr != nil || !info.Mode().IsRegular() {
		return "", errors.New("ISO command returned success but produced no ISO")
	}
	return iso, nil
}

func (installer *Installer) extractISOFile(ctx context.Context, iso, source, target string) error {
	xorriso, err := installer.ops.Look("xorriso")
	if err != nil {
		return errors.New("xorriso missing after prerequisite check")
	}
	result, err := installer.run(ctx, commandSpec{Name: xorriso, Args: []string{"-osirrox", "on", "-indev", iso, "-extract", source, target}, Env: installer.ops.Environ()})
	if err != nil {
		return err
	}
	var tb textbuf.Buffer
	if result.Code != 0 {
		return errors.New(tb.Str("extract ISO file failed:\n").Str(result.Stdout).Str(result.Stderr).String())
	}
	if info, statErr := installer.ops.FS.Stat(target); statErr != nil || !info.Mode().IsRegular() {
		tb.Reset()
		return errors.New(tb.Str("extract ISO file produced no output: ").Str(target).String())
	}
	return nil
}

func (installer *Installer) extractISOImage(
	ctx context.Context,
	iso, imageName, work string,
) (result string, resultErr error) {
	compressed := strings.HasSuffix(imageName, ".gz")
	target := filepath.Join(work, "iso-contained.img")
	extracted := target
	if compressed {
		extracted += ".gz"
	}
	var tb textbuf.Buffer
	source := tb.Str("/ze-install/images/").Str(imageName).String()
	if err := installer.extractISOFile(ctx, iso, source, extracted); err != nil {
		return "", err
	}
	if !compressed {
		return extracted, nil
	}
	if err := installer.extractISOImageGzip(extracted, target); err != nil {
		return "", err
	}
	return target, nil
}

func (installer *Installer) extractISOImageGzip(source, target string) (resultErr error) {
	// #nosec G304 -- source is produced beneath the installer-owned work directory.
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer func() {
		resultErr = joinInstallCleanup(resultErr, input.Close, "close extracted installer image")
	}()
	archive, err := gzip.NewReader(input)
	if err != nil {
		return err
	}
	defer func() {
		resultErr = joinInstallCleanup(resultErr, archive.Close, "close installer image gzip reader")
	}()
	imageBytesMax := installer.Options.ImageSize
	if imageBytesMax == 0 {
		imageBytesMax = installImageExtractBytesMaxDefault
	}
	// #nosec G304 -- target is constructed beneath the installer-owned work directory.
	output, err := os.Create(target)
	if err != nil {
		return err
	}
	removeIncomplete := func(cause error) error {
		closeErr := output.Close()
		removeErr := os.Remove(target)
		return errors.Join(cause, closeErr, removeErr)
	}
	written, err := io.Copy(output, io.LimitReader(archive, imageBytesMax))
	if err != nil {
		return removeIncomplete(err)
	}
	if written == imageBytesMax {
		var extra [1]byte
		_, readErr := io.ReadFull(archive, extra[:])
		if readErr == nil {
			return removeIncomplete(fmt.Errorf(
				"decompress installer image: output exceeds %d-byte ceiling",
				imageBytesMax,
			))
		}
		if !errors.Is(readErr, io.EOF) {
			return removeIncomplete(readErr)
		}
	}
	if err := output.Close(); err != nil {
		removeErr := os.Remove(target)
		return errors.Join(err, removeErr)
	}
	return nil
}

func (installer *Installer) findUEFIFirmware() string {
	if installer.Options.Arch == ArchARM64 {
		if installer.Options.AArch64BIOS != "" {
			if installer.regularFile(installer.Options.AArch64BIOS) {
				return installer.Options.AArch64BIOS
			}
		}
		candidates := append((&Run{ops: installer.ops.runOps}).brewFiles(
			"share/qemu/edk2-aarch64-code.fd"),
			"/usr/share/AAVMF/AAVMF_CODE.fd",
			"/usr/share/edk2/aarch64/QEMU_EFI.fd",
			"/usr/share/qemu-efi-aarch64/QEMU_EFI.fd",
			"/usr/share/qemu/edk2-aarch64-code.fd")
		for _, candidate := range candidates {
			if installer.regularFile(candidate) {
				return candidate
			}
		}
		return ""
	}
	if installer.Options.X86UEFIBIOS != "" {
		if installer.regularFile(installer.Options.X86UEFIBIOS) {
			return installer.Options.X86UEFIBIOS
		}
	}
	candidates := append((&Run{ops: installer.ops.runOps}).brewFiles(
		"share/qemu/edk2-x86_64-code.fd"),
		"/usr/share/OVMF/OVMF_CODE_4M.fd",
		"/usr/share/OVMF/OVMF_CODE.fd",
		"/usr/share/ovmf/OVMF.fd",
		"/usr/share/edk2/ovmf/OVMF_CODE.fd",
		"/usr/share/qemu/OVMF.fd")
	for _, candidate := range candidates {
		if installer.regularFile(candidate) {
			return candidate
		}
	}
	return ""
}

func (installer *Installer) regularFile(path string) bool {
	info, err := installer.ops.FS.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

const isoDriveArg = "-drive"

func (installer *Installer) isoCDROMArgs(iso string) []string {
	var tb textbuf.Buffer
	if installer.Options.Arch == ArchARM64 {
		drive := tb.Str("file=").Str(iso).Str(",if=none,id=cdrom,media=cdrom,readonly=on").String()
		return []string{isoDriveArg, drive, "-device", "virtio-scsi-pci,id=scsi0", "-device", "scsi-cd,drive=cdrom,bus=scsi0.0"}
	}
	drive := tb.Str("file=").Str(iso).Str(",media=cdrom,readonly=on,if=ide").String()
	return []string{isoDriveArg, drive, "-boot", "d"}
}

// ISOArgv returns the complete UEFI ISO installer invocation.
func (installer *Installer) ISOArgv(iso, disk, extraDisk, firmware string) ([]string, error) {
	base := installer.qemuBase(false)
	argv := slices.Clone(base)
	firmwareArgs, err := installer.isoFirmwareArgs(firmware)
	if err != nil {
		return nil, err
	}
	argv = append(argv, firmwareArgs...)
	argv = append(argv, installer.isoCDROMArgs(iso)...)
	var tb textbuf.Buffer
	targetDrive := tb.Str("file=").Str(disk).Str(",format=raw,if=virtio").String()
	tb.Reset()
	extraDrive := tb.Str("file=").Str(extraDisk).Str(",format=raw,if=virtio").String()
	return append(argv, isoDriveArg, targetDrive, isoDriveArg, extraDrive), nil
}

// isoFirmwareArgs keeps split firmware variable stores private to this QEMU
// process. QEMU MUST discard its snapshot when the process exits; the installed
// firmware files MUST remain unchanged for other sessions. A split code image
// whose variable image is missing is refused rather than booted with -bios. A
// descriptor that does not parse refuses the run only when nothing that parsed
// paired the code image, because it may be the one that describes it.
func (installer *Installer) isoFirmwareArgs(firmware string) ([]string, error) {
	pairing, err := installer.isoFirmwarePairing(firmware)
	if err != nil {
		return nil, err
	}
	var b textbuf.Buffer
	codeDrive := b.Str("if=pflash,unit=0,format=raw,readonly=on,file=").Str(firmware).String()
	if pairing.stateless {
		// QEMU docs/interop/firmware.json, FirmwareFlashMode: "the executable
		// file contains code and variable storage is not persisted", and a
		// flash device maps the executable into a pflash chip, never -bios.
		return []string{isoDriveArg, codeDrive}, nil
	}
	vars := ""
	for _, candidate := range pairing.vars {
		if installer.regularFile(candidate) {
			vars = candidate
			break
		}
	}
	if vars != "" {
		b.Reset()
		varsDrive := b.Str("if=pflash,unit=1,format=raw,snapshot=on,file=").Str(vars).String()
		return []string{isoDriveArg, codeDrive, isoDriveArg, varsDrive}, nil
	}
	override := "ZE_INSTALL_X86_UEFI_BIOS"
	if installer.Options.Arch == ArchARM64 {
		override = "ZE_INSTALL_AARCH64_BIOS"
	}
	if pairing.unreadable != nil {
		return nil, fmt.Errorf("QEMU firmware descriptors that may pair %s with its variable image do not parse (%w); repair them or set %s to a complete firmware image", firmware, pairing.unreadable, override)
	}
	if len(pairing.vars) == 0 {
		return []string{"-bios", firmware}, nil
	}
	return nil, fmt.Errorf("split UEFI firmware %s requires its matching variable image %s; install the complete OVMF/AAVMF firmware package or set %s to a complete firmware image", firmware, strings.Join(pairing.vars, " or "), override)
}

// isoFirmwareMapping is what the firmware directory says about one code image.
type isoFirmwareMapping struct {
	// vars names the variable images that may pair with the code image, in
	// the order they are tried. None means the image is complete (-bios).
	vars []string
	// stateless is set when the first descriptor naming the code image maps
	// it alone into a pflash chip, with variable storage not persisted.
	stateless bool
	// unreadable joins one error per descriptor that did not parse, each
	// naming its file. Any of them may describe the code image.
	unreadable error
}

// qemuFirmwareDescriptor is the part of a QEMU firmware descriptor (QEMU's
// docs/interop/firmware.json schema) that pairs a split flash executable with
// its variable-store template.
type qemuFirmwareDescriptor struct {
	Mapping struct {
		Device string `json:"device"`
		// Mode is FirmwareFlashMode: split (the default when absent),
		// combined or stateless.
		Mode       string `json:"mode"`
		Executable struct {
			Filename string `json:"filename"`
		} `json:"executable"`
		NVRAMTemplate struct {
			Filename string `json:"filename"`
		} `json:"nvram-template"`
	} `json:"mapping"`
}

// isoFirmwarePairing names the variable images that may pair with a split
// UEFI code image, in the order they are tried. No candidate means the image
// is complete and boots with -bios, unless a descriptor maps it stateless.
//
// QEMU's own descriptors come first, because QEMU's bundled edk2 pairs names
// no rename derives: edk2-aarch64-code.fd with edk2-arm-vars.fd, and
// edk2-x86_64-code.fd with edk2-i386-vars.fd. They sit in the firmware
// directory beside the images (Homebrew's share/qemu/firmware, a source
// build's /usr/share/qemu/firmware), sorted so the lowest priority prefix
// wins as it does for QEMU. A template is looked up beside the code image,
// so both halves come from one installation. The OVMF/AAVMF rename
// (_CODE to _VARS, -code to -vars) follows for packages that ship no
// descriptor there.
//
// A descriptor that does not parse cannot say which image it describes, so
// it is recorded rather than refused here: isoFirmwareArgs refuses on it
// only when no parsed descriptor and no present renamed image paired the
// code image. One malformed descriptor for an unrelated firmware then never
// stops a run whose own image is described.
func (installer *Installer) isoFirmwarePairing(firmware string) (isoFirmwareMapping, error) {
	dir, name := filepath.Dir(firmware), filepath.Base(firmware)
	var pairing isoFirmwareMapping
	matched := false
	descriptors := filepath.Join(dir, "firmware")
	entries, err := installer.ops.FS.ReadDir(descriptors)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return pairing, fmt.Errorf("read QEMU firmware descriptors %s to pair %s with its variable image: %w", descriptors, firmware, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		path := filepath.Join(descriptors, entry.Name())
		data, err := installer.ops.FS.ReadFile(path)
		if err != nil {
			return pairing, fmt.Errorf("read QEMU firmware descriptor %s to pair %s with its variable image: %w", path, firmware, err)
		}
		var descriptor qemuFirmwareDescriptor
		if err := json.Unmarshal(data, &descriptor); err != nil {
			pairing.unreadable = errors.Join(pairing.unreadable, fmt.Errorf("%s: %w", path, err))
			continue
		}
		mapping := descriptor.Mapping
		if mapping.Device != "flash" {
			continue
		}
		if filepath.Base(mapping.Executable.Filename) != name {
			continue
		}
		if !matched && mapping.Mode == "stateless" {
			// The lowest priority prefix decides, as it does for QEMU.
			pairing.stateless = true
			return pairing, nil
		}
		matched = true
		if mapping.NVRAMTemplate.Filename == "" {
			continue
		}
		vars := filepath.Join(dir, filepath.Base(mapping.NVRAMTemplate.Filename))
		if !slices.Contains(pairing.vars, vars) {
			pairing.vars = append(pairing.vars, vars)
		}
	}
	if matched {
		// A parsed descriptor describes the code image, so no descriptor that
		// failed to parse is needed to pair it.
		pairing.unreadable = nil
	}
	for _, marker := range [][2]string{{"_CODE", "_VARS"}, {"-code", "-vars"}} {
		varsName := strings.Replace(name, marker[0], marker[1], 1)
		if varsName == name {
			continue
		}
		vars := filepath.Join(dir, varsName)
		if !slices.Contains(pairing.vars, vars) {
			pairing.vars = append(pairing.vars, vars)
		}
		break
	}
	return pairing, nil
}

func (installer *Installer) bootISO(ctx context.Context, iso, disk, extraDisk, firmware string) (string, error) {
	argv, err := installer.ISOArgv(iso, disk, extraDisk, firmware)
	if err != nil {
		return "", err
	}
	return installer.runCaptureUntilExit(ctx, argv, installer.Options.BootTimeout)
}

type installGPTEntry struct {
	First uint64
	Last  uint64
	Type  string
}

func installGPTEntries(path string) (entries []installGPTEntry, resultErr error) {
	// #nosec G304 -- path is a resolved source image or installer-owned target disk.
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		resultErr = joinInstallCleanup(resultErr, file.Close, "close installer GPT image")
	}()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() < 0 {
		return nil, fmt.Errorf("%s reports a negative size", path)
	}
	// The shared parse is the one the build, the installer and the device
	// read the table with, so the harness judges the same table they do.
	table, err := gptdisk.Parse(file, uint64(info.Size()))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if table.RewriteInProgress {
		return nil, fmt.Errorf("%s: GPT rewrite is still in progress", path)
	}
	var tb textbuf.Buffer
	entries = make([]installGPTEntry, 0, len(table.Entries))
	for _, entry := range table.Entries {
		entries = append(entries, installGPTEntry{
			First: entry.FirstLBA,
			Last:  entry.LastLBA,
			Type:  tb.Hex(entry.Type[:]).String(),
		})
		tb.Reset()
	}
	return entries, nil
}

func assertInstallGPT(source, installed string) error {
	left, err := installGPTEntries(source)
	if err != nil {
		return err
	}
	right, err := installGPTEntries(installed)
	if err != nil {
		return err
	}
	if len(left) < 4 {
		return fmt.Errorf("source image has %d GPT entries, want at least 4", len(left))
	}
	if len(right) < 4 {
		return fmt.Errorf("installed disk has %d GPT entries, want at least 4", len(right))
	}
	for index := range 4 {
		if left[index] != right[index] {
			return fmt.Errorf("installed disk GPT entry %d does not match source image", index)
		}
	}
	return nil
}

func assertInstalledGrownDisk(source, installed string) (resultErr error) {
	// #nosec G304 -- source is a resolved appliance image.
	srcFile, err := os.Open(source)
	if err != nil {
		return err
	}
	defer func() {
		resultErr = joinInstallCleanup(resultErr, srcFile.Close, "close source GPT image")
	}()
	srcInfo, err := srcFile.Stat()
	if err != nil {
		return err
	}
	if srcInfo.Size() < 0 {
		return fmt.Errorf("%s reports a negative size", source)
	}
	srcTable, err := gptdisk.Parse(srcFile, uint64(srcInfo.Size()))
	if err != nil {
		return fmt.Errorf("%s: %w", source, err)
	}
	if srcTable.RewriteInProgress {
		return fmt.Errorf("%s: GPT rewrite is still in progress", source)
	}

	// #nosec G304 -- installed is an installer-owned target disk image.
	dstFile, err := os.Open(installed)
	if err != nil {
		return err
	}
	defer func() {
		resultErr = joinInstallCleanup(resultErr, dstFile.Close, "close installed GPT disk")
	}()
	dstInfo, err := dstFile.Stat()
	if err != nil {
		return err
	}
	if dstInfo.Size() < 0 {
		return fmt.Errorf("%s reports a negative size", installed)
	}
	dstTable, err := gptdisk.Parse(dstFile, uint64(dstInfo.Size()))
	if err != nil {
		return fmt.Errorf("%s: %w", installed, err)
	}
	if dstTable.RewriteInProgress {
		return fmt.Errorf("%s: GPT rewrite is still in progress", installed)
	}

	if dstTable.DiskSectors <= srcTable.DiskSectors {
		return fmt.Errorf("installed disk has %d sectors, want more than source image's %d sectors",
			dstTable.DiskSectors, srcTable.DiskSectors)
	}
	if dstTable.AlternateLBA != dstTable.DiskSectors-1 {
		return fmt.Errorf("installed disk alternate GPT header is at sector %d, want last sector %d",
			dstTable.AlternateLBA, dstTable.DiskSectors-1)
	}
	grown, err := gptdisk.IsPartitionGrown(dstTable, gptdisk.PersistentPartition)
	if err != nil {
		return fmt.Errorf("check installed persistent partition growth: %w", err)
	}
	if !grown {
		return fmt.Errorf("installed disk partition %d does not fill the disk", gptdisk.PersistentPartition)
	}

	for number := 1; number <= 3; number++ {
		srcEntry, ok := srcTable.Partition(number)
		if !ok {
			return fmt.Errorf("source image is missing GPT partition %d", number)
		}
		dstEntry, ok := dstTable.Partition(number)
		if !ok {
			return fmt.Errorf("installed disk is missing GPT partition %d", number)
		}
		if srcEntry.FirstLBA != dstEntry.FirstLBA {
			return fmt.Errorf("installed disk GPT partition %d start sector changed: got %d, want %d", number, dstEntry.FirstLBA, srcEntry.FirstLBA)
		}
		if srcEntry.LastLBA != dstEntry.LastLBA {
			return fmt.Errorf("installed disk GPT partition %d end sector changed: got %d, want %d", number, dstEntry.LastLBA, srcEntry.LastLBA)
		}
		if srcEntry.Type != dstEntry.Type {
			return fmt.Errorf("installed disk GPT partition %d type GUID changed", number)
		}
		if srcEntry.GUID != dstEntry.GUID {
			return fmt.Errorf("installed disk GPT partition %d unique GUID changed", number)
		}
	}

	srcPerm, ok := srcTable.Partition(gptdisk.PersistentPartition)
	if !ok {
		return fmt.Errorf("source image is missing GPT partition %d", gptdisk.PersistentPartition)
	}
	dstPerm, ok := dstTable.Partition(gptdisk.PersistentPartition)
	if !ok {
		return fmt.Errorf("installed disk is missing GPT partition %d", gptdisk.PersistentPartition)
	}
	if srcPerm.FirstLBA != dstPerm.FirstLBA {
		return fmt.Errorf("installed disk GPT partition %d start sector changed: got %d, want %d", gptdisk.PersistentPartition, dstPerm.FirstLBA, srcPerm.FirstLBA)
	}
	if srcPerm.Type != dstPerm.Type {
		return fmt.Errorf("installed disk GPT partition %d type GUID changed", gptdisk.PersistentPartition)
	}
	if srcPerm.GUID != dstPerm.GUID {
		return fmt.Errorf("installed disk GPT partition %d unique GUID changed", gptdisk.PersistentPartition)
	}
	if dstPerm.LastLBA <= srcPerm.LastLBA {
		return fmt.Errorf("installed disk GPT partition %d ends at sector %d, want after source image's %d",
			gptdisk.PersistentPartition, dstPerm.LastLBA, srcPerm.LastLBA)
	}

	permOffset := dstPerm.OffsetBytes()
	permSize := dstPerm.SizeBytes()
	if permOffset > math.MaxInt64 {
		return fmt.Errorf("installed disk GPT partition %d offset %d overflows int64", gptdisk.PersistentPartition, permOffset)
	}
	if permSize > math.MaxInt64 {
		return fmt.Errorf("installed disk GPT partition %d size %d overflows int64", gptdisk.PersistentPartition, permSize)
	}
	sb, err := ext4fs.ReadSuperblock(io.NewSectionReader(dstFile, int64(permOffset), int64(permSize)))
	if err != nil {
		return fmt.Errorf("read installed persistent ext4 superblock on %s: %w", installed, err)
	}
	if sb.BlockSize == 0 {
		return fmt.Errorf("installed persistent ext4 superblock on %s has zero block size", installed)
	}
	if sb.BlockCount > math.MaxUint64/uint64(sb.BlockSize) {
		return fmt.Errorf("installed persistent ext4 filesystem size overflows uint64 on %s", installed)
	}
	fsBytes := uint64(sb.BlockSize) * sb.BlockCount
	if fsBytes != permSize {
		return fmt.Errorf("installed persistent ext4 filesystem is %d bytes (%d blocks of %d bytes), want partition size %d bytes",
			fsBytes, sb.BlockCount, sb.BlockSize, permSize)
	}
	return nil
}

func (installer *Installer) executeISO(ctx context.Context, work string, report InstallReport) (InstallReport, error) {
	var tb textbuf.Buffer
	report.line(installer.prefix(), tb.Str("arch=").Str(installer.Options.Arch).
		Str(" accel=").Str(installer.accelerator()).Str(" kernel=").Str(installer.Options.Kernel).String())
	tb.Reset()
	initrd, err := installer.buildInitrd(ctx, work)
	if err != nil {
		return report, err
	}
	initrdInfo, err := installer.ops.FS.Stat(initrd)
	if err != nil {
		return report, err
	}
	report.artifact("initrd", initrd, initrdInfo.Size())
	report.line(installer.prefix(), tb.Str("initrd built (").Int(initrdInfo.Size()).Str(" bytes)").String())
	image, err := installer.prepareISOImage(ctx, work)
	if err != nil {
		return report, err
	}
	imageInfo, err := installer.ops.FS.Stat(image.Image)
	if err != nil {
		return report, err
	}
	report.artifact("image", image.Image, imageInfo.Size())
	tb.Reset()
	report.line(installer.prefix(), tb.Str("image ready ").Str(image.Image).String())
	iso, err := installer.createISO(ctx, image, installer.Options.Kernel, initrd, installTarget)
	if err != nil {
		return report, err
	}
	isoInfo, err := installer.ops.FS.Stat(iso)
	if err != nil {
		return report, err
	}
	report.artifact("iso", iso, isoInfo.Size())
	tb.Reset()
	report.line(installer.prefix(), tb.Str("iso ready ").Str(iso).String())
	extracted, err := installer.extractISOImage(ctx, iso, filepath.Base(image.Image)+".gz", work)
	if err != nil {
		return report, err
	}
	sourceSHA, err := installSHA256(image.Image)
	if err != nil {
		return report, err
	}
	extractedSHA, err := installSHA256(extracted)
	if err != nil {
		return report, err
	}
	if sourceSHA != extractedSHA {
		report.line(installer.prefix(), "FAIL ISO-contained image hash differs from source image")
		tb.Reset()
		report.lines = append(report.lines, tb.Str("source=").Str(sourceSHA).Str(" iso=").Str(extractedSHA).String())
		report.Verdict = InstallVerdictFail
		return report, nil
	}
	report.passed("iso-image-hash", sourceSHA)
	report.line(installer.prefix(), "ISO-contained image hash matches source")
	disk, extra := filepath.Join(work, "target.img"), filepath.Join(work, "untargeted.img")
	if err := truncateInstallFile(disk, imageInfo.Size()+installDiskExtraBytes); err != nil {
		return report, err
	}
	if err := truncateInstallFile(extra, imageInfo.Size()); err != nil {
		return report, err
	}
	extraSHA, err := installSHA256(extra)
	if err != nil {
		return report, err
	}
	firmware := installer.findUEFIFirmware()
	serial, err := installer.bootISO(ctx, iso, disk, extra, firmware)
	if err != nil {
		report.lines = append(report.lines, serial)
		return report, err
	}
	tb.Reset()
	targetMark := tb.Str("disk=").Str(installTarget).String()
	checks := []struct {
		ok     bool
		reason string
	}{
		{strings.Contains(serial, targetMark), "ISO installer did not consume explicit ze.target"},
		{strings.Contains(serial, InstallMarkWritten) && strings.Contains(serial, InstallMarkISODone), "ISO installer did not report safe poweroff completion on serial"},
		{!strings.Contains(serial, InstallMarkDone), "ISO path still reported reboot instead of safe poweroff"},
		{!strings.Contains(serial, "zefs database written"), "ISO path ran PXE zefs injection branch"},
	}
	for _, check := range checks {
		if !check.ok {
			report.lines = append(report.lines, serial)
			return installer.fail(report, check.reason)
		}
	}
	tb.Reset()
	report.line(installer.prefix(), tb.Str("installer consumed explicit ze.target=").Str(installTarget).String())
	report.line(installer.prefix(), "installer wrote embedded image + powered off safely")
	afterExtraSHA, err := installSHA256(extra)
	if err != nil {
		return report, err
	}
	if afterExtraSHA != extraSHA {
		return installer.fail(report, "ISO installer modified the untargeted disk")
	}
	report.passed("untargeted-disk", "all bytes unchanged")
	if err := assertInstalledGrownDisk(image.Image, disk); err != nil {
		return report, err
	}
	report.passed("gpt-grown", "partition table extended to target disk")
	report.passed("perm-fs-grown", "persistent ext4 filesystem fills partition 4")
	report.line(installer.prefix(), "installed disk GPT and persistent filesystem grown to target disk")
	ok, serialPath, err := installer.bootTargetSSHWithCheck(ctx, work, disk, nil, installer.checkPersistentStorageGrown)
	if err != nil {
		return report, err
	}
	if !ok {
		report.line(installer.prefix(), "FAIL second boot SSH login as power user failed")
		installer.appendSerialTail(&report, serialPath)
		report.Verdict = InstallVerdictFail
		return report, nil
	}
	report.passed("ssh-login", "embedded ZeFS power user authenticated")
	report.passed("storage-grown-live", "show host | storage | json reports grown persistent storage")
	report.passed("daemon-version", "authenticated show version returned Ze runtime identity")
	report.line(installer.prefix(), "SSH login as embedded-ZeFS power user succeeded")

	// Reinstall leg (AC-1): ISO built with --reformat refuse keeps GPT and /perm byte-for-byte.
	reinstallISO, err := installer.createISOWithReformat(ctx, image, installer.Options.Kernel, initrd, installTarget, "refuse", "ze-reinstall.iso")
	if err != nil {
		return report, err
	}
	const keepRel = "/ze/reinstall-keep.txt"
	const keepContent = "kept-across-iso-reinstall"
	if err := installer.writePermTestFile(ctx, work, disk, keepRel, keepContent); err != nil {
		return report, fmt.Errorf("write ISO reinstall sentinel: %w", err)
	}
	primaryBefore, backupBefore, permSHABefore, err := snapshotGPTAndPerm(disk)
	if err != nil {
		return report, fmt.Errorf("snapshot before ISO reinstall: %w", err)
	}
	reinstallSerial, err := installer.bootISO(ctx, reinstallISO, disk, extra, firmware)
	if err != nil {
		report.lines = append(report.lines, reinstallSerial)
		return report, err
	}
	for _, check := range []struct {
		ok     bool
		reason string
	}{
		{strings.Contains(reinstallSerial, "keeping the persistent partition"), "ISO reinstall did not report keeping persistent partition"},
		{strings.Contains(reinstallSerial, InstallMarkWritten) && strings.Contains(reinstallSerial, InstallMarkISODone), "ISO reinstall did not finish through finishISOWrite and power off"},
		{!strings.Contains(reinstallSerial, InstallMarkDone), "ISO reinstall reported reboot instead of poweroff"},
	} {
		if !check.ok {
			report.lines = append(report.lines, reinstallSerial)
			return installer.fail(report, check.reason)
		}
	}
	primaryAfter, backupAfter, permSHAAfter, err := snapshotGPTAndPerm(disk)
	if err != nil {
		return report, fmt.Errorf("snapshot after ISO reinstall: %w", err)
	}
	if !slices.Equal(primaryAfter, primaryBefore) {
		return installer.fail(report, "ISO reinstall modified primary GPT bytes before boot")
	}
	if !slices.Equal(backupAfter, backupBefore) {
		return installer.fail(report, "ISO reinstall modified backup GPT bytes before boot")
	}
	if permSHAAfter != permSHABefore {
		return installer.fail(report, "ISO reinstall modified persistent partition bytes before boot")
	}
	ok, serialPath, err = installer.bootTargetSSHWithCheck(ctx, work, disk, nil, installer.checkPersistentStorageGrown)
	if err != nil {
		return report, err
	}
	if !ok {
		installer.appendSerialTail(&report, serialPath)
		return installer.fail(report, "ISO reinstall SSH login failed")
	}
	if err := installer.assertPermTestFile(ctx, work, disk, keepRel, keepContent); err != nil {
		return report, fmt.Errorf("ISO reinstall lost sentinel file: %w", err)
	}
	report.passed("iso-reinstall-kept-perm", "ISO reinstall kept GPT and /perm byte-for-byte, powered off cleanly, and preserved sentinel file")
	report.line(installer.prefix(), "PASS")
	report.Verdict = InstallVerdictPass
	return report, nil
}
