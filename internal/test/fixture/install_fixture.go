package fixture

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// versionKernelPinned is the release internal/appliance/kernel.version pins,
// the version kernelbuilder holds a tracked SHA-256 for
// (TestKernelVersionHasDigestPin). A driver build writes provenance only for
// such a version, so every fixture that runs the driver to completion names it.
var versionKernelPinned = appliance.KernelVersion()

func init() {
	switch filepath.Base(os.Args[0]) {
	case builderDocker:
		os.Exit(installDockerStub(os.Args[1:]))
	case "go":
		os.Exit(installGoStub(os.Args[1:]))
	case "grub-mkstandalone":
		os.Exit(installGRUBStub(os.Args[1:]))
	case "xorriso":
		os.Exit(installXorrisoStub(os.Args[1:]))
	case "tar":
		os.Exit(installWorkerTarStub(os.Args[1:]))
	case "make":
		os.Exit(installWorkerMakeStub(os.Args[1:]))
	case "merge_config.sh":
		os.Exit(installWorkerMergeStub(os.Args[1:]))
	}

	Register("appliance/appliance-iso-arm64/prepare", isoARM64Prepare)
	Register("appliance/appliance-iso-default-paths/prepare", isoAMD64Prepare)
	Register("appliance/appliance-iso-default-paths/check-image", isoCheckImage)
	registerPassed("appliance/appliance-build-arm64-goarch", applianceBuildARM64Fixture)
	registerPassed("appliance/appliance-kernel-cache-arch-identity", applianceKernelCacheArchFixture)
	registerPassed("appliance/appliance-iso-arm64", applianceISOARM64Fixture)
	registerPassed("appliance/appliance-iso-default-paths", applianceISOAMD64Fixture)
	Register("appliance/appliance-push-image-escape", appliancePushEscapeFixture)
	Register("appliance/appliance-replace-cert", applianceReplaceCertFixture)
	registerPassed("appliance/serial-login", applianceSerialLoginFixture)
	registerPassed("install/appliance-kernel-auto-qemu", kernelAutoBuilderFixture)
	registerPassed("install/appliance-kernel-auto-docker", kernelAutoBuilderFixture)
	registerPassed("install/appliance-kernel-docker", kernelBuilderSingleDriverFixture)
	registerPassed("install/appliance-kernel-registry", kernelSharedFragmentFixture)
	registerPassed("install/appliance-kernel-runtime", kernelBuildOwnershipFixture)
	registerPassed("install/appliance-kernel-qemu", kernelQEMUFixture)
	registerPassed("install/kernel-build-output-ownership", kernelBuildOwnershipFixture)
	registerPassed("install/kernel-builder-no-shell", kernelBuilderNativeFixture)
	registerPassed("install/kernel-builder-packages", kernelBuilderPackagesFixture)
	registerPassed("install/kernel-builder-single-driver", kernelBuilderSingleDriverFixture)
	registerPassed("install/kernel-qemu-arch-alias", kernelQEMUArchAliasFixture)
	registerPassed("install/kernel-runtime-deps", kernelRuntimeDepsFixture)
	registerPassed("install/kernel-shared-fragment", kernelSharedFragmentFixture)
	registerPassed("install/kernel-version-provenance", kernelVersionProvenanceFixture)
	registerPassed("install/kernel-arch-mapping-single", kernelAutoBuilderFixture)
	registerPassed("install/kernel-compose", kernelSharedFragmentFixture)
	registerPassed("install/kernel-tarball-dedup", kernelBuilderPackagesFixture)
	registerPassed("install/kernel-version-single-reader", kernelVersionProvenanceFixture)
	registerPassed("install/kernel-wiring", kernelBuilderSingleDriverFixture)
	registerPassed("install/ze-kernel-no-modcache-mutation", kernelBuilderPackagesFixture)
	registerPassed("install/ze-kernel-overlay", kernelBuildOwnershipFixture)
}

// registerPassed registers driver under name, printing OK once it passes. It
// hands properties on to Register, so a caller declares what its driver does
// (TestEveryDaemonStoppingRegistrationDeclaresStopsDaemon).
func registerPassed(name string, driver Driver, properties ...Property) { //nolint:unparam // TestEveryDaemonStoppingRegistrationDeclaresStopsDaemon requires a registering helper to carry properties so a caller can declare StopsDaemon
	Register(name, func(ctx context.Context, args []string) error {
		if err := driver(ctx, args); err != nil {
			return err
		}
		fmt.Println("OK")
		return nil
	}, properties...)
}

// dockerVerbStart is the docker subcommand that starts a created container,
// as the fake Docker receives it and the kernel-build check expects it.
const dockerVerbStart = "start"

// fixtureKernelRelease is the synthetic release string written by fake kernel
// build stubs for worker manifest extraction and stub module trees.
const fixtureKernelRelease = "7.1.1-fixture"

// fakeDockerID reports whether id has the shape the fake's create prints: the
// 64 lowercase hex characters of a SHA-256, so it names no other path.
func fakeDockerID(id string) bool {
	if len(id) != 2*sha256.Size {
		return false
	}
	for _, ch := range id {
		if !strings.ContainsRune("0123456789abcdef", ch) {
			return false
		}
	}
	return true
}

func installDockerStub(args []string) int {
	logPath := os.Getenv("ZE_INSTALL_DOCKER_LOG")
	if logPath != "" {
		record, err := json.Marshal(args)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		file, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // the path is the fixture's own scratch file
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		_, writeErr := fmt.Fprintln(file, string(record))
		if err := errors.Join(writeErr, file.Close()); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
	}
	if len(args) == 0 {
		return 0
	}
	if args[0] == "create" {
		name := argumentValue(args, "--name")
		if name == "" {
			fmt.Fprintln(os.Stderr, "fake Docker creation requires an exact name")
			return 2
		}
		if logPath == "" {
			fmt.Fprintln(os.Stderr, "fake Docker creation requires fixture-owned state")
			return 2
		}
		id := fmt.Sprintf("%x", sha256.Sum256([]byte(name)))
		record, err := json.Marshal(args)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		if err := os.WriteFile(logPath+"."+id, record, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		fmt.Println(id)
		return 0
	}
	if args[0] == "rm" {
		if len(args) != 3 {
			fmt.Fprintln(os.Stderr, "fake Docker removal requires --force and a full ID")
			return 2
		}
		if args[1] != "--force" {
			fmt.Fprintln(os.Stderr, "fake Docker removal requires --force")
			return 2
		}
		if !fakeDockerID(args[2]) {
			fmt.Fprintln(os.Stderr, "fake Docker removal got container ID \""+args[2]+"\"; it accepts only the 64 lowercase hex characters its create printed")
			return 2
		}
		if err := os.Remove(logPath + "." + args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		return 0
	}
	if args[0] != dockerVerbStart {
		return 0
	}
	if len(args) != 3 {
		fmt.Fprintln(os.Stderr, "fake Docker start requires --attach and a full ID")
		return 2
	}
	if args[1] != "--attach" {
		fmt.Fprintln(os.Stderr, "fake Docker start requires --attach")
		return 2
	}
	if !fakeDockerID(args[2]) {
		fmt.Fprintln(os.Stderr, "fake Docker start got container ID \""+args[2]+"\"; it accepts only the 64 lowercase hex characters its create printed")
		return 2
	}
	record, err := os.ReadFile(logPath + "." + args[2]) //nolint:gosec // the ID shape is checked, so the path names a record this fake's create wrote
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if err := json.Unmarshal(record, &args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if containsArg(args, "ze-kernel-builder") {
		output := dockerOutputMount(args)
		if output == "" {
			fmt.Fprintln(os.Stderr, "fake kernel worker has no /out mount")
			return 2
		}
		if err := os.MkdirAll(output, 0o750); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		artifactContent := []byte("fixture kernel\n")
		configContent := []byte("CONFIG_FIXTURE=y\n")
		artifact := filepath.Join(output, "Image")
		withModules := argumentValue(args, "--modules") == valueYes
		if withModules {
			artifact = filepath.Join(output, "vmlinuz")
			if err := os.MkdirAll(filepath.Join(output, "lib", "modules", fixtureKernelRelease), 0o750); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 2
			}
		}
		if err := os.WriteFile(artifact, artifactContent, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		if err := os.WriteFile(filepath.Join(output, "config"), configContent, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		if withModules {
			configSum := sha256.Sum256(configContent)
			vmlinuzSum := sha256.Sum256(artifactContent)
			staged, err := json.Marshal(struct {
				KernelRelease     string                                 `json:"kernel-release"`
				ConfigSHA256      string                                 `json:"config-sha256"`
				VmlinuzSHA256     string                                 `json:"vmlinuz-sha256"`
				Patches           []kernelbuilder.KernelPatch            `json:"patches"`
				SecurityBackports []kernelbuilder.KernelSecurityBackport `json:"security-backports"`
			}{
				KernelRelease:     fixtureKernelRelease,
				ConfigSHA256:      textbuf.StringHex(configSum[:]),
				VmlinuzSHA256:     textbuf.StringHex(vmlinuzSum[:]),
				Patches:           []kernelbuilder.KernelPatch{},
				SecurityBackports: []kernelbuilder.KernelSecurityBackport{},
			})
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 2
			}
			if err := os.WriteFile(filepath.Join(output, ".kernel-manifest-worker.json"), staged, 0o600); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 2
			}
		}
	}
	if os.Getenv("ZE_INSTALL_DOCKER_FAIL_BUILD") != "" && containsArg(args, "ze-kernel-builder") {
		fmt.Fprintln(os.Stderr, "fake kernel build failure")
		return 1
	}
	return 0
}
func installGoStub(args []string) int {
	// `go env GOVERSION` is the build preflight asking which go the host has
	// (hostGoVersion in internal/appliance/gokpreflight.go). It compiles
	// nothing, so its GOARCH is not the build's and the arch check below is
	// for the build's go subprocesses only. The answer is the go this binary
	// was built with, which built Ze, so it meets go.mod's go directive.
	if slices.Equal(args, []string{"env", "GOVERSION"}) {
		fmt.Println(runtime.Version())
		return 0
	}
	arch := os.Getenv("GOARCH")
	if logPath := os.Getenv("ZE_INSTALL_GOARCH_LOG"); logPath != "" {
		file, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // the path is the fixture's own scratch file
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		_, writeErr := fmt.Fprintln(file, arch)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
	}
	if want := os.Getenv("ZE_INSTALL_GOARCH"); want != "" && arch != want {
		fmt.Fprintf(os.Stderr, "fake go saw GOARCH=%s, want %s\n", arch, want)
		return 42
	}
	if containsArg(args, "-json") {
		importPath := ""
		if len(args) != 0 {
			importPath = args[len(args)-1]
		}
		encoded, err := json.Marshal(map[string]string{"Name": "main", "ImportPath": importPath})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		fmt.Println(string(encoded))
		return 0
	}
	if containsArg(args, "-f") {
		fmt.Println(os.Getenv("ZE_INSTALL_FAKE_PKGDIR"))
		return 0
	}
	if output := argumentValue(args, "-o"); output != "" {
		if err := os.MkdirAll(filepath.Dir(output), 0o750); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		if err := os.WriteFile(output, []byte("fake binary\n"), 0o755); err != nil { //nolint:gosec // the fixture writes an executable stand-in, so it needs the execute bit
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
	}
	return 0
}

func installGRUBStub(args []string) int {
	target, output := argumentValue(args, "-O"), argumentValue(args, "-o")
	if target == "" || output == "" {
		fmt.Fprintln(os.Stderr, "grub fixture requires -O TARGET and -o OUTPUT")
		return 2
	}
	if want := os.Getenv("ZE_INSTALL_GRUB_TARGET"); want != "" && target != want {
		fmt.Fprintf(os.Stderr, "grub target %s, want %s\n", target, want)
		return 2
	}
	if logPath := os.Getenv("ZE_INSTALL_GRUB_LOG"); logPath != "" {
		if err := os.WriteFile(logPath, []byte(target+"\n"), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o750); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if err := os.WriteFile(output, []byte("efi-"+target+"\n"), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	return 0
}

func installXorrisoStub(args []string) int {
	output, image := argumentValue(args, "-o"), argumentValue(args, "-e")
	stage := ""
	for index := 0; index < len(args); index++ {
		switch args[index] {
		case "-as":
			index++
		case "-o", "-e":
			index++
		case "-R", "-J", "-eltorito-alt-boot", "-no-emul-boot":
		default:
			stage = args[index]
		}
	}
	if output == "" || image == "" || stage == "" {
		fmt.Fprintln(os.Stderr, "xorriso fixture did not receive output, EFI image, and staging directory")
		return 2
	}
	if err := requireRegularFile(filepath.Join(stage, filepath.FromSlash(image))); err != nil {
		fmt.Fprintf(os.Stderr, "xorriso EFI image missing: %v\n", err)
		return 2
	}
	if err := os.WriteFile(output, []byte("fixture iso\n"), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	return 0
}

func argumentValue(args []string, name string) string {
	for index, arg := range args {
		if arg == name && index+1 < len(args) {
			return args[index+1]
		}
	}
	return ""
}

func containsArg(args []string, want string) bool {
	return slices.Contains(args, want)
}
func dockerOutputMount(args []string) string {
	for _, arg := range args {
		if before, ok := strings.CutSuffix(arg, ":/out"); ok {
			return before
		}
	}
	return ""
}

// applianceKernelCacheArchFixture proves arm64 and amd64 kernel requests get
// distinct native cache identities that name their arch. It only queries the
// cache and builds nothing, so it runs on every host, unlike the GOARCH build
// in applianceBuildARM64Fixture.
func applianceKernelCacheArchFixture(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("appliance-kernel-cache-arch-identity requires REPOSITORY")
	}
	ze, err := exec.LookPath("ze")
	if err != nil {
		return err
	}
	scratch, err := copyKernelFixtureTree(args[0])
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	arm, err := queryKernelCache(ctx, ze, scratch, "installer", "arm64", "qemu")
	if err != nil {
		return err
	}
	amd, err := queryKernelCache(ctx, ze, scratch, "installer", "amd64", "qemu")
	if err != nil {
		return err
	}
	if arm == amd || !strings.Contains(arm, "arm64") || !strings.Contains(amd, "amd64") {
		return fmt.Errorf("arm64 cache identity = %q, amd64 = %q", arm, amd)
	}
	return nil
}

// applianceBuildARM64Fixture proves an arm64 appliance build hands GOARCH=arm64
// to gok's go subprocess. The build needs the arm64 runtime kernel, which Ze
// builds only on an arm64 host, so its .ci carries option=needs-arch:value=arm64.
func applianceBuildARM64Fixture(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("appliance-build-arm64-goarch requires REPOSITORY")
	}
	ze, err := exec.LookPath("ze")
	if err != nil {
		return err
	}
	work, err := os.Getwd()
	if err != nil {
		return err
	}
	appliances := filepath.Join(work, "appliances")
	if err := os.Mkdir(appliances, 0o750); err != nil {
		return err
	}
	config := filepath.Join(work, "build-config.json")
	if output, err := runApplianceCapture(ctx, ze, "--dir", appliances, "init", "--config", config, "lab"); err != nil {
		return fmt.Errorf("appliance init: %w: %s", err, output)
	}
	fakebin, err := os.MkdirTemp("", "install-goarch-bin-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(fakebin) }()
	self, err := os.Executable()
	if err != nil {
		return err
	}
	// The build refuses unless the go on PATH is $GOROOT/bin/go of a GOROOT
	// holding the stdpatch marker, under GOTOOLCHAIN=local (requirePatchedTree,
	// internal/appliance/cmd_build.go). So the stand-in go is the bin/go of a
	// stand-in GOROOT that carries the marker, and the build reaches it.
	goroot := filepath.Join(fakebin, "goroot")
	if err := os.MkdirAll(filepath.Join(goroot, "bin"), 0o750); err != nil {
		return err
	}
	if err := os.Symlink(self, filepath.Join(goroot, "bin", "go")); err != nil {
		return err
	}
	marker := filepath.Join(goroot, filepath.FromSlash(appliance.StdpatchMarker))
	if err := os.MkdirAll(filepath.Dir(marker), 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(marker, []byte("package tls\n"), 0o600); err != nil {
		return err
	}
	logPath := filepath.Join(fakebin, "goarch.log")
	fakePackage := filepath.Join(fakebin, "package")
	if err := os.Mkdir(fakePackage, 0o750); err != nil {
		return err
	}
	restores := []func(){
		setFixtureEnv("PATH", filepath.Join(goroot, "bin")+string(os.PathListSeparator)+os.Getenv("PATH")),
		setFixtureEnv("GOROOT", goroot),
		setFixtureEnv("GOTOOLCHAIN", "local"),
		setFixtureEnv("GOARCH", "amd64"),
		setFixtureEnv("ZE_INSTALL_GOARCH", "arm64"),
		setFixtureEnv("ZE_INSTALL_GOARCH_LOG", logPath),
		setFixtureEnv("ZE_INSTALL_FAKE_PKGDIR", fakePackage),
	}
	defer func() {
		for _, restore := range slices.Backward(restores) {
			restore()
		}
	}()
	cmd := exec.CommandContext(ctx, ze, "appliance", "--dir", appliances, "build", "lab") //nolint:gosec // the fixture chooses the program and its arguments
	cmd.Dir = args[0]
	output, buildErr := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if strings.Contains(string(output), "fake go saw GOARCH=") {
		return fmt.Errorf("arm64 build request: %s", output)
	}
	data, err := os.ReadFile(logPath) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return fmt.Errorf("appliance build did not reach go (build error %s, output %s): %w", fmt.Sprint(buildErr), output, err)
	}
	lines := strings.Fields(string(data))
	if len(lines) == 0 {
		return fmt.Errorf("appliance build did not invoke go (build error %s, output %s)", fmt.Sprint(buildErr), output)
	}
	for _, arch := range lines {
		if arch != archARM64 {
			return fmt.Errorf("gok go subprocess used GOARCH=%s, want arm64 (build error %s, output %s)", arch, fmt.Sprint(buildErr), output)
		}
	}
	return nil
}

func applianceISOARM64Fixture(ctx context.Context, _ []string) error {
	return applianceISOFixture(ctx, "arm64", 56, 0x644d5241, "arm64-efi")
}

func applianceISOAMD64Fixture(ctx context.Context, _ []string) error {
	return applianceISOFixture(ctx, "amd64", 0x202, 0x53726448, "x86_64-efi")
}

func applianceISOFixture(ctx context.Context, arch string, magicOffset int, magic uint32, grubTarget string) error {
	repo := os.Getenv("ZE_REPO_ROOT")
	if repo == "" {
		return errors.New("ZE_REPO_ROOT is not set")
	}
	version, err := os.ReadFile(filepath.Join(repo, dirInternal, "appliance", "kernel.version")) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return fmt.Errorf("read kernel version: %w", err)
	}
	for _, dir := range []string{
		"appliances",
		filepath.Join("deploy", dirKernel, "installer"),
		filepath.Join("build", dirKernel),
		filepath.Join("build", "initrd"),
	} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	for _, name := range []string{"kernel.config", "kernel.require", "qemu.config", "qemu.require"} {
		if err := os.WriteFile(filepath.Join("deploy", dirKernel, "installer", name), nil, 0o600); err != nil {
			return err
		}
	}
	// `ze appliance iso` keys the installer kernel cache from the builder
	// sources, read relative to this directory as from the top of a source tree.
	// The builder trees are copied, not linked: the key walks deploy/kernel/builder,
	// and a walk does not descend a symlinked root, so a link would hand the key
	// the directory itself as a file it cannot read.
	for _, rel := range []string{pathKernelBuilder, pathKernelBuilderPackage} {
		if err := copyFixtureTree(filepath.Join(repo, filepath.FromSlash(rel)), filepath.FromSlash(rel)); err != nil {
			return err
		}
	}
	if err := linkKernelKeyImports(repo, "."); err != nil {
		return err
	}
	ze, err := exec.LookPath("ze")
	if err != nil {
		return err
	}
	if output, err := runApplianceCapture(ctx, ze, "--dir", "appliances", "init", "--config", "iso-config.json", "lab"); err != nil {
		return fmt.Errorf("appliance init: %w: %s", err, output)
	}
	image := filepath.Join("appliances", "lab", "ze-20260101-000000.img")
	kernel := filepath.Join("build", dirKernel, "Image")
	if err := os.WriteFile(image, []byte("image-bytes\n"), 0o600); err != nil {
		return err
	}
	if err := prepareISOInputs([]string{kernel, image}, magicOffset, magic); err != nil {
		return err
	}
	variant := fmt.Sprintf("%s-qemu-%s-test\n", arch, strings.TrimSpace(string(version)))
	if err := os.WriteFile(filepath.Join("build", dirKernel, ".variant"), []byte(variant), 0o600); err != nil {
		return err
	}
	initrd := "initrd-" + arch + "\n"
	if arch == archAMD64 {
		initrd = "initrd-default\n"
	}
	if err := os.WriteFile(filepath.Join("build", "initrd", "initrd.img.gz"), []byte(initrd), 0o600); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	fakeRoot, err := os.MkdirTemp("", "install-iso-bin-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(fakeRoot) }()
	// Keep the selected EFI metadata beside the fake builder so admission
	// reaches the fixture's GRUB installation on every host architecture.
	fakebin := filepath.Join(fakeRoot, "bin")
	modules := filepath.Join(fakeRoot, "lib", "grub", grubTarget)
	for _, dir := range []string{fakebin, modules} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(modules, "modinfo.sh"), []byte("fixture modules\n"), 0o600); err != nil {
		return err
	}
	for _, name := range []string{"grub-mkstandalone", "xorriso"} {
		if err := os.Symlink(self, filepath.Join(fakebin, name)); err != nil {
			return err
		}
	}
	restorePath := setFixtureEnv("PATH", fakebin+string(os.PathListSeparator)+os.Getenv("PATH"))
	defer restorePath()
	restoreTarget := setFixtureEnv("ZE_INSTALL_GRUB_TARGET", grubTarget)
	defer restoreTarget()
	grubLog := filepath.Join(fakebin, "grub.target")
	restoreLog := setFixtureEnv("ZE_INSTALL_GRUB_LOG", grubLog)
	defer restoreLog()

	if output, err := runApplianceCapture(ctx, ze, "--dir", "appliances", "iso", "--keep-staging", "lab"); err != nil {
		return fmt.Errorf("appliance iso: %w: %s", err, output)
	}
	stages, err := filepath.Glob(filepath.Join("appliances", "lab", ".iso-staging-*"))
	if err != nil {
		return err
	}
	if len(stages) != 1 {
		return fmt.Errorf("ISO staging directories = %v, want exactly one", stages)
	}
	stage := stages[0]
	grub, err := os.ReadFile(filepath.Join(stage, "boot", "grub", "grub.cfg")) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return err
	}
	console := "console=ttyAMA0,115200n8 console=tty0"
	bootEFI := "BOOTAA64.EFI"
	if arch == archAMD64 {
		console = "console=ttyS0,115200n8 console=tty0"
		bootEFI = "BOOTX64.EFI"
	}
	for _, text := range []string{console, "ze.image=ze-20260101-000000.img.gz"} {
		if !bytes.Contains(grub, []byte(text)) {
			return fmt.Errorf("grub.cfg missing %q", text)
		}
	}
	if arch == archARM64 && !bytes.Contains(grub, []byte("search --no-floppy --file /ze-install/media-id --set=root")) {
		return errors.New("arm64 grub.cfg missing media root search")
	}
	for _, path := range []string{
		filepath.Join(stage, "EFI", "BOOT", bootEFI),
		filepath.Join(stage, "EFI", "BOOT", "efiboot.img"),
		filepath.Join(stage, "ze-install", "images", "ze-20260101-000000.img.gz"),
	} {
		if err := requireRegularFile(path); err != nil {
			return fmt.Errorf("ISO staging artifact: %w", err)
		}
	}
	target, err := os.ReadFile(grubLog) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(target)) != grubTarget {
		return fmt.Errorf("grub target = %q, want %q", strings.TrimSpace(string(target)), grubTarget)
	}
	if arch == archAMD64 {
		kernelData, err := os.ReadFile(filepath.Join(stage, "boot", "kernel")) //nolint:gosec // the path is the fixture's own scratch file
		if err != nil {
			return err
		}
		if len(kernelData) != 0x206 {
			return fmt.Errorf("staged amd64 kernel length = %d, want %d", len(kernelData), 0x206)
		}
		initrdData, err := os.ReadFile(filepath.Join(stage, "boot", "initrd.img.gz")) //nolint:gosec // the path is the fixture's own scratch file
		if err != nil {
			return err
		}
		if string(initrdData) != "initrd-default\n" {
			return fmt.Errorf("staged initrd = %q", initrdData)
		}
		if err := requireRegularFile(filepath.Join(stage, "ze-install", "images", "ze-20260101-000000.img.gz.sha256")); err != nil {
			return fmt.Errorf("staged compressed image checksum: %w", err)
		}
	}
	return isoCheckImage(ctx, []string{filepath.Join(stage, "ze-install", "images", "ze-20260101-000000.img.gz")})
}

func runApplianceCapture(ctx context.Context, ze string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, ze, append([]string{"appliance"}, args...)...) //nolint:gosec // the fixture chooses the program and its arguments
	output, err := cmd.CombinedOutput()
	return string(output), err
}
func requireRegularFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	return nil
}

func appliancePushEscapeFixture(ctx context.Context, _ []string) error {
	if err := os.Mkdir("appliances", 0o750); err != nil {
		return err
	}
	if code := applianceCommand(ctx, "--dir", "appliances", "init", "--config", "push-config.json", "lab"); code != 0 {
		return fmt.Errorf("appliance init exited %d", code)
	}
	if err := os.WriteFile("outside.img", []byte("outside image\n"), 0o600); err != nil {
		return err
	}
	if err := os.Symlink("../../outside.img", filepath.Join("appliances", "lab", "ze-20260101-000000.img")); err != nil {
		return err
	}
	if code := applianceCommand(ctx, "--dir", "appliances", "push", "lab"); code == 0 {
		return errors.New("push unexpectedly accepted an escaping image")
	}
	return nil
}

func applianceReplaceCertFixture(ctx context.Context, _ []string) error {
	const otherAppliance = "other"
	if err := os.Mkdir("appliances", 0o750); err != nil {
		return err
	}
	for _, item := range [][2]string{{"lab-config.json", "lab"}, {"other-config.json", otherAppliance}} {
		if code := applianceCommand(ctx, "--dir", "appliances", "init", "--config", item[0], item[1]); code != 0 {
			return fmt.Errorf("appliance init %s exited %d", item[1], code)
		}
	}
	lab := filepath.Join("appliances", "lab", "secrets", "tls")
	other := filepath.Join("appliances", otherAppliance, "secrets", "tls")
	cert, err := os.ReadFile(filepath.Join(lab, "cert.pem")) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return err
	}
	key, err := os.ReadFile(filepath.Join(lab, "key.pem")) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return err
	}
	otherKey, err := os.ReadFile(filepath.Join(other, "key.pem")) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return err
	}
	for path, data := range map[string][]byte{"good.pem": cert, "good.key": key, "other.key": otherKey} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return err
		}
	}
	if code := applianceCommand(ctx, "--dir", "appliances", "replace-cert", "--cert", "good.pem", "--key", "good.key", "lab"); code != 0 {
		return fmt.Errorf("valid replacement exited %d", code)
	}
	storedCert, err := os.ReadFile(filepath.Join(lab, "cert.pem")) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return err
	}
	storedKey, err := os.ReadFile(filepath.Join(lab, "key.pem")) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return err
	}
	if !bytes.Equal(storedCert, cert) || !bytes.Equal(storedKey, key) {
		return errors.New("valid replacement did not store both requested files")
	}
	if code := applianceCommand(ctx, "--dir", "appliances", "replace-cert", "--cert", "good.pem", "--key", "other.key", "lab"); code == 0 {
		return errors.New("mismatched certificate and key were accepted")
	}
	afterCert, err := os.ReadFile(filepath.Join(lab, "cert.pem")) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return err
	}
	afterKey, err := os.ReadFile(filepath.Join(lab, "key.pem")) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return err
	}
	if !bytes.Equal(afterCert, cert) || !bytes.Equal(afterKey, key) {
		return errors.New("stored material changed after the refusal")
	}
	entries, err := os.ReadDir(lab)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			return fmt.Errorf("temporary certificate file left behind: %s", entry.Name())
		}
	}
	fmt.Fprintln(os.Stderr, "stored material unchanged after the refusal")
	return nil
}

func applianceCommand(ctx context.Context, args ...string) int {
	cmd := exec.CommandContext(ctx, "ze", append([]string{"appliance"}, args...)...) //nolint:gosec // the fixture chooses the program and its arguments
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			return exitErr.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "cannot run ze appliance: %v\n", err)
		return 127
	}
	return 0
}

func applianceSerialLoginFixture(ctx context.Context, _ []string) error {
	ze, err := exec.LookPath("ze")
	if err != nil {
		return err
	}
	root, err := os.MkdirTemp("", "serial-login-fixture-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(root) }()
	ash := filepath.Join(root, "ash")
	if err := os.Symlink(ze, ash); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, ash) //nolint:gosec // the fixture chooses the program and its arguments
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stderr = bytes.NewReader(nil), &stderr
	if err := cmd.Run(); err == nil {
		return errors.New("ash invocation with non-terminal stdin was not rejected")
	}
	if strings.Contains(stderr.String(), "granting access without authentication") {
		return errors.New("serial login reached authentication before terminal rejection")
	}
	if err := exec.CommandContext(ctx, ze, "show", "version").Run(); err != nil { //nolint:gosec // the fixture chooses the program and its arguments
		return fmt.Errorf("normal ze dispatch: %w", err)
	}
	return nil
}

func isoARM64Prepare(_ context.Context, args []string) error {
	return prepareISOInputs(args, 56, 0x644d5241)
}

func isoAMD64Prepare(_ context.Context, args []string) error {
	return prepareISOInputs(args, 0x202, 0x53726448)
}

func prepareISOInputs(args []string, magicOffset int, magic uint32) error {
	if len(args) != 2 {
		return errors.New("prepare requires KERNEL IMAGE")
	}
	kernel := make([]byte, 0x206)
	binary.LittleEndian.PutUint32(kernel[magicOffset:], magic)
	if err := os.WriteFile(args[0], kernel, 0o600); err != nil {
		return fmt.Errorf("write kernel image: %w", err)
	}
	data, err := os.ReadFile(args[1])
	if err != nil {
		return fmt.Errorf("read appliance image: %w", err)
	}
	sum := sha256.Sum256(data)
	sidecar := fmt.Sprintf("%x  %s\n", sum, filepath.Base(args[1]))
	if err := os.WriteFile(args[1]+".sha256", []byte(sidecar), 0o600); err != nil {
		return fmt.Errorf("write appliance checksum: %w", err)
	}
	return nil
}

func isoCheckImage(_ context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("check-image requires GZIP-PATH")
	}
	file, err := os.Open(args[0])
	if err != nil {
		return err
	}
	decompressed, err := gzip.NewReader(file)
	if err != nil {
		_ = file.Close()
		return err
	}
	data, readErr := io.ReadAll(decompressed)
	return errors.Join(readErr, decompressed.Close(), file.Close(), expectBytes("decompressed image", data, []byte("image-bytes\n")))
}

// hostKernelArch answers the host's kernel arch and its QEMU program. Every
// kernel builds on a host of its own arch (AC-13), so a fixture that drives a
// build asks for this arch; a fixed arch is refused on the other host.
func hostKernelArch() (arch, qemuProgram string) {
	if runtime.GOARCH == archAMD64 {
		return archAMD64, programQEMUX8664
	}
	return archARM64, programQEMUAArch64
}

func kernelAutoBuilderFixture(ctx context.Context, _ []string) error {
	root, req, cleanup, err := syntheticBuildRequest()
	if err != nil {
		return err
	}
	defer cleanup()

	// Every kernel builds on a host of its own arch (AC-13), so the selection
	// is exercised for the host's arch, and the other arch is the refusal.
	native, qemuProgram := hostKernelArch()
	foreign := archAMD64
	if native == archAMD64 {
		foreign = archARM64
	}
	req.Arch = native

	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o750); err != nil {
		return err
	}
	noop, err := noopBinary()
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.Symlink(self, filepath.Join(bin, builderDocker)); err != nil {
		return err
	}
	restoreLog := setFixtureEnv("ZE_INSTALL_DOCKER_LOG", filepath.Join(root, "docker.log"))
	defer restoreLog()
	for _, name := range []string{qemuProgram, "go"} {
		if err := os.Symlink(noop, filepath.Join(bin, name)); err != nil {
			return err
		}
	}
	restore := setFixtureEnv("PATH", bin)
	defer restore()

	out, err := runBuildCapture(ctx, &req)
	if err != nil {
		return fmt.Errorf("docker-first selection: %w", err)
	}
	if !strings.Contains(out, "builder=docker") || !strings.Contains(out, "arch="+native) {
		return fmt.Errorf("auto selection did not prefer docker for %s: %s", native, out)
	}

	req.Arch = foreign
	req.OutputDir = "out-docker-" + foreign
	_, err = runBuildCapture(ctx, &req)
	if err == nil || !strings.Contains(err.Error(), "kernel for "+foreign+" cannot be built here") {
		return fmt.Errorf("a %s kernel on a %s host was not refused: %s", foreign, native, fmt.Sprint(err))
	}
	req.Arch = native

	// With docker gone, auto selection takes QEMU, and since 6aa76ad8a0 the
	// selection itself asks QEMU for its accelerators (`-accel help`). A
	// canceled context stops that first QEMU run, so the error names QEMU's
	// accelerator listing: the no-QEMU branch below names neither.
	if err := os.Remove(filepath.Join(bin, "docker")); err != nil {
		return err
	}
	req.OutputDir = "out-qemu"
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = runBuildCapture(canceled, &req)
	if err == nil || !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), qemuProgram+" -accel help") {
		return fmt.Errorf("auto selection did not enter and cancel qemu: error=%s", fmt.Sprint(err))
	}

	if err := os.Remove(filepath.Join(bin, qemuProgram)); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(bin, "go")); err != nil {
		return err
	}
	req.OutputDir = "out-none"
	_, err = runBuildCapture(ctx, &req)
	if err == nil || !strings.Contains(err.Error(), "no builder available") {
		return fmt.Errorf("no-builder selection returned %s", fmt.Sprint(err))
	}
	return nil
}

func kernelQEMUFixture(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("appliance-kernel-qemu requires REPOSITORY")
	}
	root, err := filepath.Abs(args[0])
	if err != nil {
		return err
	}
	tmpRoot := filepath.Join(root, "tmp")
	if err := os.MkdirAll(tmpRoot, 0o750); err != nil {
		return err
	}
	out, err := os.MkdirTemp(tmpRoot, "install-fixture-qemu-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(out) }()
	cache, err := os.MkdirTemp("", "install-fixture-qemu-cache-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(cache) }()
	bin := filepath.Join(cache, "bin")
	if err := os.MkdirAll(bin, 0o750); err != nil {
		return err
	}
	noop, err := noopBinary()
	if err != nil {
		return err
	}
	arch, qemuProgram := hostKernelArch()
	for _, name := range []string{qemuProgram, "go"} {
		if err := os.Symlink(noop, filepath.Join(bin, name)); err != nil {
			return err
		}
	}
	restorePath := setFixtureEnv("PATH", bin)
	defer restorePath()
	restoreCache := setFixtureEnv("XDG_CACHE_HOME", cache)
	defer restoreCache()
	relOut, err := filepath.Rel(root, out)
	if err != nil {
		return err
	}
	fragments := []string{
		pathInstallerKernelConfig,
		"deploy/kernel/installer/hardware.config",
		pathEFIConsoleConfig,
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	req := kernelbuilder.Request{
		Root: root, Version: versionKernelPinned, Arch: arch, Profile: "hardware", Builder: builderQEMU,
		Target: targetInstaller, SourceDir: pathInstallerKernel, OutputDir: relOut,
		BuilderDir: pathKernelBuilder, CommonDir: pathKernelBuilderCommon,
		Modules: "no", Fragments: fragments,
	}
	// Since 6aa76ad8a0 selecting the QEMU backend asks QEMU for its
	// accelerators (`-accel help`), so the canceled context stops that first
	// QEMU run, and the error names it.
	_, err = runBuildCapture(canceled, &req)
	if err == nil || !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), qemuProgram+" -accel help") {
		return fmt.Errorf("native QEMU backend was not selected and canceled: error=%s", fmt.Sprint(err))
	}
	return nil
}

func kernelBuildOwnershipFixture(ctx context.Context, args []string) error {
	if len(args) == 0 {
		root, req, cleanup, err := syntheticBuildRequest()
		if err != nil {
			return err
		}
		defer cleanup()
		bin := filepath.Join(root, "bin")
		if err := os.MkdirAll(bin, 0o750); err != nil {
			return err
		}
		self, err := os.Executable()
		if err != nil {
			return err
		}
		if err := os.Symlink(self, filepath.Join(bin, "docker")); err != nil {
			return err
		}
		restorePath := setFixtureEnv("PATH", bin)
		defer restorePath()
		logPath := filepath.Join(root, "docker.log")
		restoreLog := setFixtureEnv("ZE_INSTALL_DOCKER_LOG", logPath)
		defer restoreLog()

		req.Builder = builderDocker
		req.OutputDir = filepath.Join(root, "isolated-output")
		if err := buildKernel(ctx, req); err != nil {
			return fmt.Errorf("successful ownership build: %w", err)
		}
		calls, err := readDockerCalls(logPath)
		if err != nil {
			return err
		}
		if err := assertOwnershipRepairCalls(calls, req.Arch, req.OutputDir); err != nil {
			return fmt.Errorf("successful build: %w", err)
		}
		if err := requireRegularFile(filepath.Join(req.OutputDir, "vmlinuz")); err != nil {
			return fmt.Errorf("successful runtime output: %w", err)
		}
		provenance, err := os.ReadFile(filepath.Join(req.OutputDir, "kernel.version"))
		if err != nil {
			return err
		}
		wantProvenance := "version=" + versionKernelPinned + "\ntarget=runtime\nprofile=runtime\narch=" + req.Arch + "\nmodules=yes\nbuilder=docker\n" +
			provenanceSource(versionKernelPinned)
		if string(provenance) != wantProvenance {
			return fmt.Errorf("runtime provenance = %q, want %q", provenance, wantProvenance)
		}

		if err := os.WriteFile(logPath, nil, 0o600); err != nil {
			return err
		}
		req.OutputDir = filepath.Join(root, "failed-output")
		restoreFailure := setFixtureEnv("ZE_INSTALL_DOCKER_FAIL_BUILD", "1")
		buildErr := buildKernel(ctx, req)
		restoreFailure()
		if buildErr == nil {
			return errors.New("failed container was reported as successful")
		}
		calls, err = readDockerCalls(logPath)
		if err != nil {
			return err
		}
		if err := assertOwnershipRepairCalls(calls, req.Arch, req.OutputDir); err != nil {
			return fmt.Errorf("failed build: %w", err)
		}
		if _, err := os.Stat(filepath.Join(req.OutputDir, "kernel.version")); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("failed build provenance exists or cannot be checked: %s", fmt.Sprint(err))
		}
		return nil
	}
	if len(args) != 2 {
		return errors.New("kernel-build-output-ownership requires REPOSITORY OUTPUT")
	}
	return buildKernel(ctx, kernelbuilder.Request{
		Root: args[0], Version: versionKernelPinned, Arch: runtime.GOARCH, Profile: targetRuntime, Builder: builderDocker,
		Target: targetRuntime, SourceDir: pathGokrazyKernel, OutputDir: args[1],
		BuilderDir: pathKernelBuilder, CommonDir: pathKernelBuilderCommon,
		Modules: valueYes, PatchesDir: "deploy/kernel/runtime/patches",
		Fragments: []string{
			pathGokrazyKernelConfig,
			pathGokrazyRuntimeConfig,
			pathEFIConsoleConfig,
		},
	})
}
func readDockerCalls(path string) ([][]string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return nil, nil
	}
	calls := make([][]string, 0, len(lines))
	for _, line := range lines {
		var args []string
		if err := json.Unmarshal([]byte(line), &args); err != nil {
			return nil, fmt.Errorf("decode docker call %q: %w", line, err)
		}
		calls = append(calls, args)
	}
	return calls, nil
}

func assertOwnershipRepairCalls(calls [][]string, arch, outputDir string) error {
	platform := "linux/" + arch
	if err := assertDockerContainerLifetimes(calls); err != nil {
		return err
	}
	if !containsArgSequence(calls[0], "build", "--platform", platform) {
		return fmt.Errorf("builder image argv = %v", calls[0])
	}
	if !containsArgSequence(calls[1], "--platform", platform) {
		return fmt.Errorf("kernel worker argv = %v", calls[1])
	}
	if !containsArg(calls[1], "ze-kernel-builder") {
		return fmt.Errorf("kernel worker argv = %v", calls[1])
	}
	if !containsArg(calls[1], outputDir+":/out") {
		return fmt.Errorf("kernel worker argv = %v", calls[1])
	}
	owner := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	if !containsArgSequence(calls[4], "--platform", platform) {
		return fmt.Errorf("ownership repair argv = %v", calls[4])
	}
	if !containsArgSequence(calls[4], "chown", "-R", owner, "/out") {
		return fmt.Errorf("ownership repair argv = %v", calls[4])
	}
	if !containsArg(calls[4], outputDir+":/out") {
		return fmt.Errorf("ownership repair argv = %v", calls[4])
	}
	return nil
}

// assertDockerContainerLifetimes proves acquisition, attach and exact removal
// order for both workers, without replacing their argv or output assertions.
func assertDockerContainerLifetimes(calls [][]string) error {
	if len(calls) != 7 {
		return fmt.Errorf("docker calls = %v, want build, create/start/remove worker, create/start/remove repair", calls)
	}
	for _, create := range []int{1, 4} {
		if len(calls[create]) < 3 {
			return fmt.Errorf("container creation has no identity: %v", calls[create])
		}
		if !slices.Equal(calls[create][:2], []string{"create", "--name"}) {
			return fmt.Errorf("container was not acquired before starting: %v", calls[create])
		}
		name := calls[create][2]
		if !strings.HasPrefix(name, "ze-kernel-") {
			return fmt.Errorf("container has no per-run name: %v", calls[create])
		}
		id := fmt.Sprintf("%x", sha256.Sum256([]byte(name)))
		if !slices.Equal(calls[create+1], []string{dockerVerbStart, "--attach", id}) {
			return fmt.Errorf("attachment did not use the acquired full ID: %v", calls[create+1])
		}
		if !slices.Equal(calls[create+2], []string{"rm", "--force", id}) {
			return fmt.Errorf("owned container removal did not precede repair or return: %v", calls[create+2])
		}
	}
	if calls[1][2] == calls[4][2] {
		return errors.New("build and ownership repair reused a container identity")
	}
	return nil
}

func containsArgSequence(args []string, sequence ...string) bool {
	if len(sequence) == 0 {
		return true
	}
	for start := range len(args) - len(sequence) + 1 {
		match := true
		for offset := range sequence {
			if args[start+offset] != sequence[offset] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func kernelVersionProvenanceFixture(ctx context.Context, args []string) error {
	if len(args) == 0 {
		root, req, cleanup, err := syntheticBuildRequest()
		if err != nil {
			return err
		}
		defer cleanup()
		bin := filepath.Join(root, "bin")
		if err := os.MkdirAll(bin, 0o750); err != nil {
			return err
		}
		self, err := os.Executable()
		if err != nil {
			return err
		}
		if err := os.Symlink(self, filepath.Join(bin, "docker")); err != nil {
			return err
		}
		restorePath := setFixtureEnv("PATH", bin)
		defer restorePath()
		logPath := filepath.Join(root, "docker.log")
		restoreLog := setFixtureEnv("ZE_INSTALL_DOCKER_LOG", logPath)
		defer restoreLog()
		req.Builder = builderDocker
		req.Target, req.Profile, req.Modules = targetInstaller, profileQEMU, "no"
		req.OutputDir = filepath.Join(root, "provenance")
		if err := buildKernel(ctx, req); err != nil {
			return err
		}
		data, err := os.ReadFile(filepath.Join(req.OutputDir, "kernel.version"))
		if err != nil {
			return err
		}
		want := "version=" + versionKernelPinned + "\ntarget=installer\nprofile=qemu\narch=" + req.Arch + "\nmodules=no\nbuilder=docker\n" +
			provenanceSource(versionKernelPinned)
		if string(data) != want {
			return fmt.Errorf("provenance = %q, want %q", data, want)
		}
		if err := os.WriteFile(logPath, nil, 0o600); err != nil {
			return err
		}
		for _, badVersion := range []string{"not-a-version", "6.12.9"} {
			req.Version = badVersion
			if err := buildKernel(ctx, req); err == nil {
				return fmt.Errorf("invalid kernel version %q was accepted", badVersion)
			}
		}
		calls, err := readDockerCalls(logPath)
		if err != nil {
			return err
		}
		if len(calls) != 0 {
			return fmt.Errorf("invalid kernel version reached docker: %v", calls)
		}
		return nil
	}
	if len(args) != 3 {
		return errors.New("kernel-version-provenance requires REPOSITORY OUTPUT VERSION")
	}
	return buildKernel(ctx, kernelbuilder.Request{
		Root: args[0], Version: args[2], Arch: runtime.GOARCH, Profile: profileQEMU, Builder: builderDocker,
		Target: targetInstaller, SourceDir: pathInstallerKernel, OutputDir: args[1],
		BuilderDir: pathKernelBuilder, CommonDir: pathKernelBuilderCommon,
		Modules: "no",
		Fragments: []string{
			pathInstallerKernelConfig,
			"deploy/kernel/installer/qemu.config",
		},
	})
}
func kernelBuilderNativeFixture(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("kernel-builder-no-shell requires REPOSITORY")
	}

	entries, err := os.ReadDir(filepath.Join(args[0], "deploy", dirKernel, "builder"))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sh") {
			return fmt.Errorf("unexpected command script in native builder: %s", entry.Name())
		}
	}
	if err := requireRegularFile(filepath.Join(args[0], "deploy", dirKernel, "builder", "main.go")); err != nil {
		return fmt.Errorf("native builder entrypoint: %w", err)
	}

	if output, err := runSyntheticWorker(ctx, "CONFIG_REQUIRED=y\nCONFIG_EQUALS=y\n", "runtime", "yes"); err != nil {
		return fmt.Errorf("valid required symbols: %w: %s", err, output)
	}
	_, err = runSyntheticWorker(ctx, "CONFIG_REQUIRED=m\nCONFIG_EQUALS=y\n", "runtime", "yes")
	if err == nil || !strings.Contains(err.Error(), "CONFIG_REQUIRED did not resolve to =y") {
		return fmt.Errorf("missing required symbol returned %s", fmt.Sprint(err))
	}
	_, err = runSyntheticWorker(ctx, "CONFIG_REQUIRED=y\nCONFIG_EQUALS=y\n", "hardware-kms", "yes")
	if err == nil {
		return errors.New("hardware-kms without firmware returned <nil>")
	}
	if !strings.Contains(err.Error(), "requires --firmware-dir") {
		return fmt.Errorf("hardware-kms without firmware returned %w", err)
	}
	return nil
}

func kernelBuilderPackagesFixture(ctx context.Context, _ []string) error {
	output, err := runSyntheticWorker(ctx, "CONFIG_REQUIRED=y\nCONFIG_EQUALS=y\n", "runtime", "yes")
	if err != nil {
		return err
	}
	if !strings.Contains(output, "INSTALL_MOD_PATH=") || !strings.Contains(output, "modules_install") {
		return fmt.Errorf("runtime worker did not install modules: %s", output)
	}
	if !strings.Contains(output, "bzImage modules") {
		return fmt.Errorf("runtime worker did not build the compressed kernel and modules: %s", output)
	}
	installer, err := runSyntheticWorker(ctx, "CONFIG_REQUIRED=y\nCONFIG_EQUALS=y\n", "qemu", "no")
	if err != nil {
		return err
	}
	if !strings.Contains(installer, "bzImage") ||
		strings.Contains(installer, "modules_install") ||
		strings.Contains(installer, "bzImage modules") {
		return fmt.Errorf("installer worker did not use the shared module-free kernel path: %s", installer)
	}
	return nil
}

func runSyntheticWorker(ctx context.Context, config, profile, modules string) (string, error) {
	root, err := os.MkdirTemp("", "install-worker-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(root) //nolint:errcheck // fixture cleanup
	work := filepath.Join(root, "work")
	build := filepath.Join(root, "build")
	out := filepath.Join(root, "out")
	// The worker owns a fresh private workspace. The synthetic tar producer
	// must extract into the destination it requests, rather than pre-seeding
	// a shared build tree that the worker must never reuse.
	tree := filepath.Join(root, "source", "linux-7.1.1")
	fragment := filepath.Join(root, "custom.config")
	for _, dir := range []string{work, filepath.Join(tree, "scripts", "kconfig"), filepath.Join(tree, "scripts"), filepath.Join(tree, "arch", "x86", "boot"), filepath.Join(tree, "include", "config"), out} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return "", err
		}
	}
	files := map[string]string{
		filepath.Join(work, "linux-7.1.1.tar.xz"):                  fixtureSourceTarball,
		filepath.Join(tree, "scripts", "Kbuild.include"):           "present",
		filepath.Join(tree, ".config"):                             config,
		filepath.Join(tree, "arch", "x86", "boot", "bzImage"):      contentKernelImage,
		filepath.Join(tree, "include", "config", "kernel.release"): fixtureKernelRelease + "\n",
		fragment: "CONFIG_REQUIRED=y\n",
		strings.TrimSuffix(fragment, filepath.Ext(fragment)) + ".require": "CONFIG_REQUIRED\nCONFIG_EQUALS=y\n",
	}
	for path, data := range files {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			return "", err
		}
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if err := os.Symlink(self, filepath.Join(tree, "scripts", "kconfig", "merge_config.sh")); err != nil {
		return "", err
	}
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o750); err != nil {
		return "", err
	}
	if err := os.Symlink(self, filepath.Join(bin, "make")); err != nil {
		return "", err
	}
	if err := os.Symlink(self, filepath.Join(bin, "tar")); err != nil {
		return "", err
	}
	restore := setFixtureEnv("PATH", bin)
	defer restore()
	var output bytes.Buffer
	err = kernelbuilder.RunWorker(ctx, kernelbuilder.WorkerRequest{
		Version: versionKernel711, SourceSHA256: fixtureSourceSHA256, Arch: archAMD64, Profile: profile, Modules: modules, Jobs: "1",
		SourceDir: root, OutputDir: out, WorkDir: work, BuildDir: build,
		Fragments: []string{fragment}, Stdout: &output, Stderr: &output,
	})
	return output.String(), err
}

// installWorkerTarStub realizes the synthetic source in the worker's actual
// extraction destination. It accepts only the archive operations RunWorker
// uses; the worker still owns extraction, rename, configuration and cleanup.
func installWorkerTarStub(args []string) int {
	if len(args) == 2 {
		if args[0] == "-tJf" {
			fmt.Println("linux-7.1.1/")
			return 0
		}
	}
	if len(args) == 4 {
		if args[0] == "-xJf" {
			if args[2] == "-C" {
				source := filepath.Join(filepath.Dir(filepath.Dir(args[1])), "source")
				if err := copyTree(source, args[3]); err != nil {
					fmt.Fprintln(os.Stderr, err)
					return 1
				}
				return 0
			}
		}
	}
	if len(args) == 3 {
		if args[0] == "-cf" {
			if err := os.WriteFile(args[1], nil, 0o600); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			return 0
		}
	}
	fmt.Fprintf(os.Stderr, "unexpected synthetic worker tar arguments: %q\n", args)
	return 2
}

// fixtureSourceTarball stands in for the worker fixture's pre-downloaded kernel
// tarball, and fixtureSourceSHA256 is its SHA-256, which the worker verifies
// before it uses the file.
const (
	fixtureSourceTarball = "cached"
	fixtureSourceSHA256  = "3673014e72b67383be302485694555a57ad393afdebaed6ded110a775bd0556d"
)

func kernelBuilderSingleDriverFixture(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("kernel-builder-single-driver requires REPOSITORY")
	}
	root, err := filepath.Abs(args[0])
	if err != nil {
		return err
	}
	if err := requireRegularFile(filepath.Join(root, "deploy", dirKernel, "builder", "main.go")); err != nil {
		return fmt.Errorf("shared native entrypoint: %w", err)
	}
	versionData, err := os.ReadFile(filepath.Join(root, dirInternal, "appliance", "kernel.version")) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return err
	}
	version := strings.TrimSpace(string(versionData))
	work, err := os.MkdirTemp("", "install-single-driver-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work) //nolint:errcheck // fixture cleanup
	bin := filepath.Join(work, "bin")
	if err := os.MkdirAll(bin, 0o750); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.Symlink(self, filepath.Join(bin, "docker")); err != nil {
		return err
	}
	restorePath := setFixtureEnv("PATH", bin)
	defer restorePath()
	logPath := filepath.Join(work, "docker.log")
	restoreLog := setFixtureEnv("ZE_INSTALL_DOCKER_LOG", logPath)
	defer restoreLog()

	// The driver builds only for the host's own arch (AC-13 refuses a foreign
	// one), so the requests name the arch of the host the fixture runs on.
	arch := runtime.GOARCH

	requests := []struct {
		name     string
		request  kernelbuilder.Request
		worker   []string
		wantProv string
	}{
		{
			name: targetInstaller,
			request: kernelbuilder.Request{
				Root: root, Version: version, Arch: arch, Profile: profileQEMU, Builder: builderDocker,
				Target: targetInstaller, SourceDir: pathInstallerKernel, OutputDir: filepath.Join(work, "installer"),
				BuilderDir: pathKernelBuilder, CommonDir: pathKernelBuilderCommon, Modules: "no",
				Fragments: []string{pathInstallerKernelConfig, "deploy/kernel/installer/qemu.config"},
			},
			worker:   []string{"--modules", "no", flagFragment, "/src/kernel.config", flagFragment, "/src/qemu.config"},
			wantProv: fmt.Sprintf("version=%s\ntarget=installer\nprofile=qemu\narch=%s\nmodules=no\nbuilder=docker\n", version, arch) + provenanceSource(version),
		},
		{
			name: targetRuntime,
			request: kernelbuilder.Request{
				Root: root, Version: version, Arch: arch, Profile: targetRuntime, Builder: builderDocker,
				Target: targetRuntime, SourceDir: pathGokrazyKernel, OutputDir: filepath.Join(work, "runtime"),
				BuilderDir: pathKernelBuilder, CommonDir: pathKernelBuilderCommon, Modules: valueYes,
				PatchesDir: "deploy/kernel/runtime/patches",
				Fragments: []string{
					pathGokrazyKernelConfig,
					pathGokrazyRuntimeConfig,
					pathEFIConsoleConfig,
				},
			},
			worker: []string{
				"--modules", valueYes, "--patches-dir", "/src/patches",
				flagFragment, "/src/kernel.config", flagFragment, "/src/runtime.config",
				flagFragment, "/builder/common/efi-console.config",
			},
			wantProv: fmt.Sprintf("version=%s\ntarget=runtime\nprofile=runtime\narch=%s\nmodules=yes\nbuilder=docker\n", version, arch) + provenanceSource(version),
		},
	}
	for index := range requests {
		test := &requests[index]
		if err := os.WriteFile(logPath, nil, 0o600); err != nil {
			return err
		}
		output, err := runBuildCapture(ctx, &test.request)
		if err != nil {
			return fmt.Errorf("%s shared driver: %w", test.name, err)
		}
		if !strings.Contains(output, "builder=docker") || !strings.Contains(output, test.request.Target+" kernel ready") {
			return fmt.Errorf("%s progress output = %q", test.name, output)
		}
		calls, err := readDockerCalls(logPath)
		if err != nil {
			return err
		}
		if err := assertKernelBuildCalls(calls, arch, test.request.OutputDir, test.worker); err != nil {
			return fmt.Errorf("%s request: %w", test.name, err)
		}
		provenance, err := os.ReadFile(filepath.Join(test.request.OutputDir, "kernel.version"))
		if err != nil {
			return err
		}
		if string(provenance) != test.wantProv {
			return fmt.Errorf("%s provenance = %q, want %q", test.name, provenance, test.wantProv)
		}
		artifact := "Image"
		if test.request.Target == targetRuntime {
			artifact = "vmlinuz"
		}
		if err := requireRegularFile(filepath.Join(test.request.OutputDir, artifact)); err != nil {
			return fmt.Errorf("%s output artifact: %w", test.name, err)
		}
		if test.request.Target == targetRuntime {
			if info, err := os.Stat(filepath.Join(test.request.OutputDir, "lib", "modules")); err != nil || !info.IsDir() {
				if err == nil {
					err = errors.New("not a directory")
				}
				return fmt.Errorf("runtime module tree: %w", err)
			}
		}
	}
	return nil
}

func assertKernelBuildCalls(calls [][]string, arch, outputDir string, workerSequence []string) error {
	if err := assertOwnershipRepairCalls(calls, arch, outputDir); err != nil {
		return err
	}
	for index := 0; index < len(workerSequence); index += 2 {
		if !containsArgSequence(calls[1], workerSequence[index:index+2]...) {
			return fmt.Errorf("worker argv missing %v: %v", workerSequence[index:index+2], calls[1])
		}
	}
	if !containsArgSequence(calls[4], "chown", "-R", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()), "/out") {
		return fmt.Errorf("repair argv = %v", calls[4])
	}
	return nil
}

func kernelQEMUArchAliasFixture(_ context.Context, _ []string) error {
	root, err := os.MkdirTemp("", "install-arch-alias-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root) //nolint:errcheck // fixture cleanup
	err = buildKernel(context.Background(), kernelbuilder.Request{
		Root: root, Version: versionKernelPinned, Arch: "aarch64", Profile: targetRuntime, Builder: builderQEMU,
		Target: targetRuntime, SourceDir: "../bad", OutputDir: dirOut, BuilderDir: dirBuilder,
		CommonDir: dirCommon, Modules: valueYes, Fragments: []string{"fragment.config"},
	})
	if err == nil {
		return errors.New("expected repository-path validation failure")
	}
	if strings.Contains(err.Error(), "unsupported ARCH") {
		return fmt.Errorf("aarch64 alias was rejected: %w", err)
	}
	// Every kernel builds on a host of its own arch. On another host the arch
	// check refuses before path validation, and a refusal that names arm64 is
	// itself the proof that aarch64 was read as arm64.
	if runtime.GOARCH != archARM64 {
		if !strings.Contains(err.Error(), "kernel for "+archARM64+" cannot be built here") {
			return fmt.Errorf("aarch64 was not read as arm64 by the host-arch check: %w", err)
		}
		return nil
	}
	if !strings.Contains(err.Error(), "path escapes repository") {
		return fmt.Errorf("aarch64 did not continue to path validation: %w", err)
	}
	return nil
}

func kernelRuntimeDepsFixture(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("kernel-runtime-deps requires REPOSITORY")
	}
	ze, err := exec.LookPath("ze")
	if err != nil {
		return err
	}
	scratch, err := copyKernelFixtureTree(args[0])
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch) //nolint:errcheck // fixture cleanup
	query := func(target, arch, profile string) (string, error) {
		return queryKernelCache(ctx, ze, scratch, target, arch, profile)
	}
	baseline, err := query("runtime", "amd64", "runtime")
	if err != nil {
		return err
	}
	arm, err := query("runtime", "arm64", "runtime")
	if err != nil {
		return err
	}
	installer, err := query("installer", "amd64", "qemu")
	if err != nil {
		return err
	}
	if baseline == arm || baseline == installer {
		return fmt.Errorf("architecture or target did not change cache identity: runtime=%s arm=%s installer=%s", baseline, arm, installer)
	}
	buildPaths, hostSidePaths, err := kernelCacheMutationPaths(scratch)
	if err != nil {
		return err
	}
	for _, rel := range buildPaths {
		if err := assertCacheMutation(ctx, ze, scratch, rel, baseline); err != nil {
			return err
		}
	}
	for _, rel := range hostSidePaths {
		if err := assertCacheHeld(ctx, ze, scratch, rel, baseline); err != nil {
			return err
		}
	}
	// A new file under deploy/kernel/builder is a new builder input: the key
	// walks that tree whole, so the file moves the identity before any code
	// names it.
	probe := filepath.Join(scratch, filepath.FromSlash(pathKernelBuilder), "zz_runtime_deps_probe.go")
	if err := os.WriteFile(probe, []byte("package main\nconst fixtureProbe = true\n"), 0o600); err != nil {
		return err
	}
	changed, err := query("runtime", "amd64", "runtime")
	if err != nil {
		return err
	}
	if changed == baseline {
		return errors.New("new native builder source did not invalidate cache identity")
	}
	if err := os.Remove(probe); err != nil {
		return err
	}
	restored, err := query("runtime", "amd64", "runtime")
	if err != nil {
		return err
	}
	if restored != baseline {
		return fmt.Errorf("cache identity did not return to steady state: got %s want %s", restored, baseline)
	}
	return nil
}

// kernelCacheMutationPaths answers the files whose edit MUST move the runtime
// kernel's cache identity, and the host-side kernelbuilder files whose edit
// MUST NOT. The build inputs are the profile config and require files, every
// file under deploy/kernel/builder (the key walks it whole, shared fragments
// included), and the kernelbuilder files kernelbuilder.BuildSources names. The
// other kernelbuilder Go files probe, measure and word refusals, so an edit
// there keeps every cached kernel (kernelBuilderSources in
// internal/appliance/cache.go).
func kernelCacheMutationPaths(root string) (build, hostSide []string, err error) {
	build = []string{
		pathGokrazyKernelConfig,
		"deploy/kernel/runtime/kernel.require",
		pathGokrazyRuntimeConfig,
		"deploy/kernel/runtime/runtime.require",
	}
	err = filepath.WalkDir(filepath.Join(root, filepath.FromSlash(pathKernelBuilder)), func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if strings.HasSuffix(path, "_test.go") {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		build = append(build, filepath.ToSlash(relative))
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(pathKernelBuilderPackage)))
	if err != nil {
		return nil, nil, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			continue
		}
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		rel := filepath.ToSlash(filepath.Join(pathKernelBuilderPackage, name))
		if slices.Contains(kernelbuilder.BuildSources, name) {
			build = append(build, rel)
			continue
		}
		hostSide = append(hostSide, rel)
	}
	// Without a host-side file the exclusion half proves nothing.
	if len(hostSide) == 0 {
		return nil, nil, fmt.Errorf("%s holds no host-side file, so the fixture cannot show an edit there keeps the cache", pathKernelBuilderPackage)
	}
	return build, hostSide, nil
}

// assertCacheMutation edits rel and requires the runtime kernel's cache
// identity to move, then to return to baseline once the edit is undone.
func assertCacheMutation(ctx context.Context, ze, root, rel, baseline string) error {
	changed, err := queryMutatedKernelCache(ctx, ze, root, rel)
	if err != nil {
		return err
	}
	if changed == baseline {
		return fmt.Errorf("%s did not invalidate cache identity", rel)
	}
	restored, err := queryKernelCache(ctx, ze, root, "runtime", "amd64", "runtime")
	if err != nil {
		return err
	}
	if restored != baseline {
		return fmt.Errorf("%s did not restore cache identity", rel)
	}
	return nil
}

// assertCacheHeld edits a host-side rel and requires the runtime kernel's
// cache identity to stay at baseline.
func assertCacheHeld(ctx context.Context, ze, root, rel, baseline string) error {
	changed, err := queryMutatedKernelCache(ctx, ze, root, rel)
	if err != nil {
		return err
	}
	if changed != baseline {
		return fmt.Errorf("%s is host-side, yet editing it changed the cache identity from %s to %s", rel, baseline, changed)
	}
	return nil
}

// queryMutatedKernelCache appends a comment line to rel, queries the runtime
// kernel's cache identity, and restores rel's original bytes.
func queryMutatedKernelCache(ctx context.Context, ze, root, rel string) (string, error) {
	path := filepath.Join(root, filepath.FromSlash(rel))
	original, err := os.ReadFile(path) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, append(original, []byte("\n// fixture mutation\n")...), info.Mode().Perm()); err != nil {
		return "", err
	}
	changed, queryErr := queryKernelCache(ctx, ze, root, "runtime", "amd64", "runtime")
	restoreErr := os.WriteFile(path, original, info.Mode().Perm())
	if queryErr != nil {
		return "", errors.Join(queryErr, restoreErr)
	}
	if restoreErr != nil {
		return "", errors.Join(queryErr, restoreErr)
	}
	return changed, nil
}

func kernelSharedFragmentFixture(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("kernel-shared-fragment requires REPOSITORY")
	}
	ze, err := exec.LookPath("ze")
	if err != nil {
		return err
	}
	scratch, err := copyKernelFixtureTree(args[0])
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch) //nolint:errcheck // fixture cleanup
	common := filepath.Join(scratch, "deploy", dirKernel, "builder", "common", "efi-console.config")
	data, err := os.ReadFile(common) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return err
	}
	symbols := []string{"CONFIG_SERIAL_8250_FINTEK", "CONFIG_DRM_SIMPLEDRM", "CONFIG_X86_SYSFB", "CONFIG_FB", "CONFIG_FB_EFI", "CONFIG_FRAMEBUFFER_CONSOLE"}
	for _, symbol := range symbols {
		if !hasExactLine(data, symbol+"=y") {
			return fmt.Errorf("%s missing from shared console fragment", symbol)
		}
		for _, rel := range []string{pathGokrazyKernelConfig, "deploy/kernel/installer/hardware.config"} {
			profile, err := os.ReadFile(filepath.Join(scratch, filepath.FromSlash(rel))) //nolint:gosec // the path is the fixture's own scratch file
			if err != nil {
				return err
			}
			if hasLinePrefix(profile, symbol+"=") {
				return fmt.Errorf("shared symbol %s remains inline in %s", symbol, rel)
			}
		}
	}
	if err := assertRuntimeKernelComposition(scratch); err != nil {
		return err
	}
	profiles := [][3]string{{targetRuntime, archAMD64, targetRuntime}, {targetInstaller, archAMD64, "hardware"}, {targetInstaller, archAMD64, "hardware-kms"}, {targetInstaller, archAMD64, profileQEMU}}
	before := make([]string, len(profiles))
	for i, profile := range profiles {
		before[i], err = queryKernelCache(ctx, ze, scratch, profile[0], profile[1], profile[2])
		if err != nil {
			return err
		}
	}
	if err := os.WriteFile(common, append(data, []byte("\n# fixture mutation\n")...), 0o600); err != nil {
		return err
	}
	// The identity ends in the config hash, over the fragments the profile
	// resolves, then the builder hash, over every file under
	// deploy/kernel/builder (kernelCacheVariantFor in internal/appliance/cache.go).
	// The shared fragment lives under that tree, so its edit moves every
	// profile's builder hash, and membership shows in the config hash alone.
	for i, profile := range profiles {
		after, err := queryKernelCache(ctx, ze, scratch, profile[0], profile[1], profile[2])
		if err != nil {
			return err
		}
		if after == before[i] {
			return fmt.Errorf("shared fragment edit kept the %s cache identity %s, though the key hashes every builder file", profile[2], after)
		}
		configBefore, err := kernelCacheConfigHash(before[i])
		if err != nil {
			return err
		}
		configAfter, err := kernelCacheConfigHash(after)
		if err != nil {
			return err
		}
		included := profile[2] != profileQEMU
		if included == (configAfter == configBefore) {
			return fmt.Errorf("shared fragment membership wrong for %s: before=%s after=%s", profile[2], before[i], after)
		}
	}
	return nil
}

// kernelCacheConfigHash answers the config-hash field of a kernel cache
// directory: the second field from the end of its base name, counted from the
// end because a profile name can itself hold a dash.
func kernelCacheConfigHash(dir string) (string, error) {
	fields := strings.Split(filepath.Base(dir), "-")
	if len(fields) < 3 {
		return "", fmt.Errorf("kernel cache directory %s does not end in a config hash and a builder hash", dir)
	}
	return fields[len(fields)-2], nil
}
func assertRuntimeKernelComposition(root string) error {
	var combined []byte
	for _, rel := range []string{
		pathGokrazyKernelConfig,
		pathGokrazyRuntimeConfig,
		pathEFIConsoleConfig,
	} {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) //nolint:gosec // the path is the fixture's own scratch file
		if err != nil {
			return err
		}
		combined = append(combined, data...)
		combined = append(combined, '\n')
	}
	required := []string{
		"CONFIG_MODULES", "CONFIG_PPP", "CONFIG_PPPOL2TP", "CONFIG_L2TP", "CONFIG_L2TP_V3",
		"CONFIG_DEVTMPFS_MOUNT", "CONFIG_BLK_DEV_INITRD", "CONFIG_VIRTIO_NET",
		"CONFIG_DRM_SIMPLEDRM", "CONFIG_X86_SYSFB", "CONFIG_NF_TABLES",
		"CONFIG_WIREGUARD", "CONFIG_BRIDGE", "CONFIG_TUN", "CONFIG_MACVLAN", "CONFIG_IPV6",
		"CONFIG_SQUASHFS", "CONFIG_FUSE_FS", "CONFIG_BPF_SYSCALL", "CONFIG_BPF_JIT", "CONFIG_VETH",
	}
	for _, symbol := range required {
		if !hasExactLine(combined, symbol+"=y") {
			return fmt.Errorf("runtime kernel composition missing %s=y", symbol)
		}
	}
	// Physical NIC drivers are loadable in the runtime kernel
	// (deploy/kernel/runtime/runtime.config): the composition must still carry each
	// one, as a module.
	loadable := []string{
		"CONFIG_I40E", "CONFIG_ICE", "CONFIG_BNXT", "CONFIG_MLX5_CORE", "CONFIG_IGB", "CONFIG_IGC",
	}
	for _, symbol := range loadable {
		if !hasExactLine(combined, symbol+"=m") {
			return fmt.Errorf("runtime kernel composition missing %s=m", symbol)
		}
	}
	configs := [][]byte{combined}
	installerConfigs, err := filepath.Glob(filepath.Join(root, "deploy", dirKernel, "installer", "*.config"))
	if err != nil {
		return err
	}
	for _, path := range installerConfigs {
		data, err := os.ReadFile(path) //nolint:gosec // the path is the fixture's own scratch file
		if err != nil {
			return err
		}
		configs = append(configs, data)
	}
	removed := []string{
		"CONFIG_NF_NAT_IPV4", "CONFIG_NF_NAT_MASQUERADE_IPV4", "CONFIG_NFT_MASQ_IPV4",
		"CONFIG_NFT_CHAIN_NAT_IPV4", "CONFIG_NFT_CHAIN_ROUTE_IPV4", "CONFIG_NFT_CHAIN_ROUTE_IPV6",
		"CONFIG_USB_DEVICEFS", "CONFIG_FB_SIMPLE", "CONFIG_L2TP_NETLINK",
	}
	for _, symbol := range removed {
		for _, data := range configs {
			if hasLinePrefix(data, symbol+"=") || hasLinePrefix(data, symbol+" ") {
				return fmt.Errorf("removed kernel option remains configured: %s", symbol)
			}
		}
	}
	return nil
}

func hasExactLine(data []byte, want string) bool {
	for line := range strings.SplitSeq(string(data), "\n") {
		if line == want {
			return true
		}
	}
	return false
}

func hasLinePrefix(data []byte, prefix string) bool {
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

func queryKernelCache(ctx context.Context, ze, root, target, arch, profile string) (string, error) {
	cmd := exec.CommandContext(ctx, ze, "appliance", "kernel", "--print-cache-dir", "--target", target, "--arch", arch, "--profile", profile) //nolint:gosec // the fixture chooses the program and its arguments
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "XDG_CACHE_HOME="+filepath.Join(root, "cache"))
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("query %s/%s/%s cache: %w: %s", target, arch, profile, err, output)
	}
	return strings.TrimSpace(string(output)), nil
}

func copyKernelFixtureTree(repo string) (string, error) {
	root, err := os.MkdirTemp("", "install-kernel-tree-")
	if err != nil {
		return "", err
	}
	for _, rel := range []string{pathGokrazyKernel, pathInstallerKernel, pathKernelBuilder, pathKernelBuilderPackage} {
		if err := copyFixtureTree(filepath.Join(repo, filepath.FromSlash(rel)), filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			os.RemoveAll(root) //nolint:errcheck // fixture cleanup
			return "", err
		}
	}
	if err := linkKernelKeyImports(repo, root); err != nil {
		os.RemoveAll(root) //nolint:errcheck // fixture cleanup
		return "", err
	}
	return root, nil
}

// kernelKeyImports are the source-tree inputs the kernel cache key reads
// besides the builder directories a fixture copies: go.mod, which names the
// module, and the Ze packages internal/appliance/kernelbuilder imports, all
// under internal/core (kernelBuilderSources, zeImportClosure in
// internal/appliance/cache.go). Without them `ze appliance` refuses to key the
// cache and every kernel and ISO fixture fails before its own assertion. They
// are read, never written, so a symlink to the repository serves them.
var kernelKeyImports = []string{fileGoMod, "internal/core"}

// linkKernelKeyImports symlinks kernelKeyImports from repo into root.
func linkKernelKeyImports(repo, root string) error {
	for _, rel := range kernelKeyImports {
		if err := linkFixtureSource(repo, root, rel); err != nil {
			return err
		}
	}
	return nil
}

// linkFixtureSource symlinks repo/rel to root/rel, creating root/rel's parent.
func linkFixtureSource(repo, root, rel string) error {
	target := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return err
	}
	return os.Symlink(filepath.Join(repo, filepath.FromSlash(rel)), target)
}

func copyFixtureTree(source, dest string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o750)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		in, err := os.Open(path) //nolint:gosec // the path is the fixture's own scratch file
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			in.Close() //nolint:errcheck // fixture teardown
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm()) //nolint:gosec // the path is the fixture's own scratch file
		if err != nil {
			in.Close() //nolint:errcheck // fixture teardown
			return err
		}
		_, copyErr := io.Copy(out, in)
		return errors.Join(copyErr, in.Close(), out.Close())
	})
}

func syntheticBuildRequest() (string, kernelbuilder.Request, func(), error) {
	root, err := os.MkdirTemp("", "install-build-")
	if err != nil {
		return "", kernelbuilder.Request{}, func() {}, err
	}
	cleanup := func() { os.RemoveAll(root) } //nolint:errcheck // fixture cleanup
	for _, dir := range []string{dirSource, dirCommon, dirBuilder} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o750); err != nil {
			cleanup()
			return "", kernelbuilder.Request{}, func() {}, err
		}
	}
	if err := os.WriteFile(filepath.Join(root, "src", "runtime.config"), []byte("CONFIG_TEST=y\n"), 0o600); err != nil {
		cleanup()
		return "", kernelbuilder.Request{}, func() {}, err
	}
	if err := os.WriteFile(filepath.Join(root, "builder", "Dockerfile"), []byte("FROM scratch\n"), 0o600); err != nil {
		cleanup()
		return "", kernelbuilder.Request{}, func() {}, err
	}
	// The request is for the host's arch: every kernel builds on a host of its
	// own arch, so a fixed arch is refused on the other host (hostKernelArch).
	arch, _ := hostKernelArch()
	req := kernelbuilder.Request{
		Root: root, Version: versionKernelPinned, Arch: arch, Profile: targetRuntime, Target: targetRuntime,
		SourceDir: dirSource, OutputDir: dirOut, BuilderDir: dirBuilder, CommonDir: dirCommon,
		Modules: valueYes, Fragments: []string{"src/runtime.config"}, Image: "fixture-builder",
	}
	return root, req, cleanup, nil
}

func runBuildCapture(ctx context.Context, req *kernelbuilder.Request) (string, error) {
	file, err := os.CreateTemp("", "install-build-output-")
	if err != nil {
		return "", err
	}
	path := file.Name()
	defer os.Remove(path) //nolint:errcheck // fixture cleanup
	req.Stdout, req.Stderr = file, file
	buildErr := buildKernel(ctx, *req)
	closeErr := file.Close()
	data, readErr := os.ReadFile(path) //nolint:gosec // the path is the fixture's own scratch file
	return string(data), errors.Join(buildErr, closeErr, readErr)
}

// buildKernel runs one kernel build for a fixture, with the container store
// guard pinned off for its duration.
//
// Every Docker build these fixtures run reaches a stateful fake on their own
// PATH, so it writes no image layer and needs none of the
// 40G a real build needs. Left live, that guard read the free space of whatever
// machine ran the fixture and decided the verdict from it
// (plan/journal/gate-verdict-depends-on-the-machine.md, 2026-09-07). The guard
// itself is proven at both polarities by its own unit tests in
// internal/appliance/kernelbuilder/space_test.go.
func buildKernel(ctx context.Context, req kernelbuilder.Request) error {
	restore := kernelbuilder.PinNoContainerStore()
	defer restore()
	return kernelbuilder.Build(ctx, req)
}

// noopBinary resolves the no-op command these fixtures symlink their stub
// executables to. It is looked up on PATH rather than hardcoded at /bin/true:
// recent macOS releases ship the binary at /usr/bin/true only, and a symlink to
// an absent target is created without error, so every stub then reads as an
// unavailable command and the fixture fails as though the tool were missing.
func noopBinary() (string, error) {
	path, err := exec.LookPath("true")
	if err != nil {
		return "", fmt.Errorf("resolve the no-op stub target: %w", err)
	}
	return path, nil
}

func setFixtureEnv(key, value string) func() {
	old, present := os.LookupEnv(key)
	_ = os.Setenv(key, value)
	return func() {
		if present {
			_ = os.Setenv(key, old)
		} else {
			_ = os.Unsetenv(key)
		}
	}
}

func expectBytes(label string, got, want []byte) error {
	if bytes.Equal(got, want) {
		return nil
	}
	return fmt.Errorf("%s: got %q, want %q", label, got, want)
}

// provenanceSource is the source half of the kernel provenance a driver build
// writes for version: the kernel.org tarball URL and the tracked SHA-256 the
// worker verifies. An untracked version yields a line no provenance carries, so
// the comparison fails and prints it.
func provenanceSource(version string) string {
	digest, tracked := kernelbuilder.SourceDigest(version)
	if !tracked {
		digest = "<no tracked digest for " + version + ">"
	}
	major, _, _ := strings.Cut(version, ".")
	return "source-url=https://cdn.kernel.org/pub/linux/kernel/v" + major + ".x/linux-" + version + ".tar.xz\n" +
		"source-sha256=" + digest + "\n"
}
