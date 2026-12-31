// Design: docs/architecture/appliance/builder.md -- full image build (assemble + gok + ext4)

package appliance

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/appliance/instance"
	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/appliance/permformat"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var errNoPartitionsFoundInGpt = errors.New("no partitions found in GPT")

func init() {
	cmdBuild = runBuild
}

const (
	// gptSectorSize is the sector the boot partition's FAT header is checked
	// against before a push (readPushBoot): the table's sector.
	gptSectorSize   = gptdisk.SectorBytes
	buildTimeout    = 10 * time.Minute
	e2fsDebugfsTool = "debugfs"
	e2fsInstallFix  = "install e2fsprogs 1.43 or later (e2fsprogs-extra on Alpine, brew install e2fsprogs on macOS)"
)

var (
	// Each e2fsprogs tool is resolved on its own; see ResolveE2FSTool for why a
	// single shared directory was the wrong assumption.
	e2fsMkfs             = ResolveE2FSTool(permformat.FormatTool)
	e2fsDebugfs          = ResolveE2FSTool(e2fsDebugfsTool)
	e2fsTune2fs          = ResolveE2FSTool(permformat.QuotaTool)
	e2fsE2fsck           = ResolveE2FSTool(permformat.CheckTool)
	runExternalFn        = runExternal
	gokBuildFn           = runGokInProcess
	gokExecuteFn         = ExecuteGok
	vppBundleReachableFn = func(root, arch string) (VPPBundleEntry, error) {
		return CachedVPPBundle(root, arch, VPPBundlePlatformDefault)
	}
	checkApplianceRootSizeFn = CheckApplianceRootSize
)

func missingE2FSTools() []string {
	var missing []string
	for _, tool := range []struct {
		name string
		path string
	}{
		{name: permformat.FormatTool, path: e2fsMkfs},
		{name: e2fsDebugfsTool, path: e2fsDebugfs},
		{name: permformat.QuotaTool, path: e2fsTune2fs},
		{name: permformat.CheckTool, path: e2fsE2fsck},
	} {
		if tool.path == "" {
			missing = append(missing, tool.name)
		}
	}
	return missing
}

func missingE2FSToolsError() error {
	missing := missingE2FSTools()
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("e2fsprogs tools not found (%s); %s", strings.Join(missing, ", "), e2fsInstallFix)
}

// buildOutcome preserves the builders' established 0/1 success/failure
// contract while carrying helper completion without claiming an image exists.
// Only runBuild may map the helper outcome to process exit success.
type buildOutcome int

const (
	buildImageReady     buildOutcome = exitOK
	buildImageFailed    buildOutcome = exitError
	buildHelperComplete buildOutcome = 2
)

func buildCommandExit(result buildOutcome) int {
	switch result {
	case buildImageReady, buildHelperComplete:
		return exitOK
	case buildImageFailed:
		return exitError
	}
	return exitError
}

// e2fsSearchDirs are the directories searched for each e2fsprogs tool, in order.
//
// The Homebrew directories come first and are resolved from the running host
// (brewPrefixes), never written as a literal: e2fsprogs is keg-only, so it is
// absent from <prefix>/bin, and the prefix itself differs between an Apple
// Silicon and an Intel Mac.
func e2fsSearchDirs() []string {
	dirs := brewKegDirs("e2fsprogs", "sbin")
	for _, prefix := range brewPrefixes() {
		dirs = append(dirs, filepath.Join(prefix, "sbin"))
	}
	// /usr/local/sbin is in the tail because internal/appliance/cmd_build.go searches it for the
	// same two tools, and leaving it out here let `./ze appliance build` and `ze
	// appliance build` pick different mkfs.ext4 binaries on one host.
	//
	// On macOS it has usually arrived already: /usr/local is one of the two
	// Homebrew defaults, so the prefix loop above contributes <prefix>/sbin for
	// it. Hence the dedup, which keeps the FIRST occurrence and leaves the
	// order the loops produced.
	dirs = append(dirs, "/usr/sbin", "/sbin", "/usr/local/sbin")

	seen := make(map[string]bool, len(dirs))
	unique := dirs[:0]
	for _, d := range dirs {
		if seen[d] {
			continue
		}
		seen[d] = true
		unique = append(unique, d)
	}
	return unique
}

// ResolveE2FSTool returns the absolute path of one e2fsprogs tool, or "" when it
// is not installed.
//
// Each tool is resolved INDEPENDENTLY. Requiring them all in one directory was
// wrong on any distribution that splits the package: Alpine ships debugfs in
// e2fsprogs-extra, so with both packages installed no single directory held both
// mkfs.ext4 and debugfs, the whole lookup returned "", and every tool read as
// absent -- injectZeFS logged "e2fsck not found" and "debugfs write silently
// failed" while the binaries sat on disk. PATH is consulted last so a tool
// installed anywhere else is still found.
func ResolveE2FSTool(name string) string {
	for _, dir := range e2fsSearchDirs() {
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

func runExternal(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // controlled invocation
	cmd.Stderr = os.Stderr
	return cmd.Output()
}

func runBuild(args []string) int {
	fs := flag.NewFlagSet("appliance build", flag.ContinueOnError)
	allFlag := fs.Bool("all", false, "Build all appliances in the directory")

	fs.Usage = func() {
		textbuf.New().Str("Usage: ").Str(kernelbuilder.HostDriver).Str(" appliance build [options] <name>\n\n").StdErr() //nolint:errcheck // usage text
		fmt.Fprintf(os.Stderr, "Options:\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		return exitError
	}

	if *allFlag {
		return buildCommandExit(buildAll())
	}

	if fs.NArg() < 1 {
		fmt.Fprintf(os.Stderr, "error: requires <name> or --all\n")
		fs.Usage()
		return exitError
	}

	return buildCommandExit(buildOne(fs.Arg(0)))
}

func buildOne(name string) buildOutcome {
	return buildAppliance(name, operatorCommand("build", name))
}

// buildAppliance builds one appliance for command, the operator's own command,
// which a refusal tells the operator to run again.
func buildAppliance(name, command string) buildOutcome {
	dir := getBaseDir()

	// Validate the appliance name before it flows into filesystem paths and,
	// via dbPath, into debugfs -R command arguments (a space or metacharacter
	// would inject an extra debugfs command). init enforces this, but build is
	// reachable on a directory created by other means, so re-check here.
	if !validNameRe.MatchString(name) {
		fmt.Fprintf(os.Stderr, "error: invalid appliance name %q: must match %s\n", name, validNameRe.String())
		return exitError
	}

	cfg, err := LoadConfig(ConfigPath(dir, name))
	if err == nil {
		// Validate before building so an out-of-range hugepage reservation (or
		// any other invalid field) is rejected here rather than baked into an
		// image or silently clamped at boot (AC-4, AC-7). init validates too,
		// but build is reachable on directories created by other means.
		// Validate names the field; the file it lives in is added here,
		// as runKernel does, so the refusal says which file to edit.
		if verr := cfg.Validate(); verr != nil {
			use := modelUse{configPath: ConfigPath(dir, name), command: command, outcome: buildYieldsNothing}
			if refusal, isModel := modelRefusal(verr, use); isModel {
				return buildOutcome(refuseModel(refusal))
			}
			err = fmt.Errorf("%s: %w", ConfigPath(dir, name), verr)
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitError
	}
	cfg.reportOtherModels()

	// The host go and the offline module cache are checked before anything
	// long starts: the runtime kernel resolves inside runGokBuild, and a cold
	// cache builds for about 30 minutes before gok first runs go.
	root, err := os.Getwd()
	if err == nil {
		err = checkGokHost(root)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err) //nolint:errcheck // CLI output
		return exitError
	}

	// A runtime kernel this host cannot build, and the cache does not hold,
	// is refused before anything is written, naming this appliance's file.
	if err := runtimeKernelReachable(root, cfg.Image.Arch); err != nil {
		if foreign, ok := errors.AsType[*foreignArchKernelError](err); ok {
			if cfg.model != nil {
				err = foreign.forModel(dir, name, cfg)
			} else {
				err = foreign.forInstance(dir, name)
			}
		}
		fmt.Fprintln(os.Stderr, "error:", err) //nolint:errcheck // CLI output
		return exitError
	}
	if cfg.Image.carriesVPP() {
		if _, err := vppBundleReachableFn(root, cfg.Image.Arch); err != nil {
			fmt.Fprintln(os.Stderr, "error:", missingVPPBundle(err, name, ConfigPath(dir, name), cfg.Image.Arch)) //nolint:errcheck // CLI output
			return exitError
		}
	} else {
		fmt.Println(noVPPNotice(name, ConfigPath(dir, name)))
	}

	var passphrase []byte
	if isEncrypted(dir, name) {
		var resolveErr error
		passphrase, _, resolveErr = ResolvePassphrase(nil)
		if resolveErr != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", resolveErr)
			return exitError
		}
		defer ZeroBytes(passphrase)
	}

	// Name every missing tool: split-package distributions ship some tools in
	// separate packages (Alpine keeps debugfs in e2fsprogs-extra), and the
	// persistent partition format requires tune2fs and e2fsck from e2fsprogs 1.43+.
	if err := missingE2FSToolsError(); err != nil {
		var errBuf textbuf.Buffer
		errBuf.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	dbPath := databasePath(dir, name)
	if code := assembleZeFS(dir, name, cfg, passphrase, dbPath, ""); code != exitOK {
		return buildOutcome(code)
	}
	defer os.Remove(dbPath) //nolint:errcheck // cleanup after build

	ts := imageTimestamp()
	imgName := imageFileName(ts)
	imgPath := filepath.Join(AppliancePath(dir, name), imgName)

	update, err := readGokUpdate(dir, name, cfg, passphrase)
	if err != nil {
		fmt.Fprintln(os.Stderr, opererr.Wrap(err,
			"cannot read updater credentials for appliance "+name,
			"the image needs its existing update token, certificate and private key; restore the missing or unreadable identity files from this appliance's backup, then retry the build",
			kernelbuilder.HostDriver+" appliance --dir "+shellArg(dir)+" build "+shellArg(name))) //nolint:errcheck // CLI diagnostic.
		return exitError
	}
	// readGokUpdate transfers this key to the build; clear it on every return.
	defer ZeroBytes(update.key)
	if code := runGokBuild(cfg, imgPath, update); code != exitOK {
		return code
	}
	if err := checkApplianceRootSizeFn(imgPath); err != nil {
		_ = os.Remove(imgPath) //nolint:errcheck // remove oversized image on refusal
		printApplianceOperErr(err,
			"appliance root file system exceeds partition size",
			"the root squashfs image is larger than the appliance root partition budget",
			kernelbuilder.HostDriver+" appliance --dir "+shellArg(dir)+" build "+shellArg(name))
		return exitError
	}

	// Bake an identity manifest into the image so `ze version` on the installed
	// box can report which build it is running. It omits image-sha256, which
	// would be self-referential (baking changes the image); the external
	// build.json below carries the full checksum for integrity.
	seedConfig, _ := resolveSeedConfig(dir, name, cfg)
	bakedPath := filepath.Join(AppliancePath(dir, name), ".build.json.baked")
	if writeErr := writeManifest(bakedPath, &BuildManifest{
		Appliance:  name,
		Timestamp:  ts,
		ZeVersion:  defaultZeVersion,
		Arch:       cfg.Image.Arch,
		ConfigHash: configHash(seedConfig),
		Image:      imgName,
	}); writeErr != nil {
		slog.Warn("prepare baked build manifest failed (non-fatal)", "error", writeErr)
		bakedPath = ""
	} else {
		defer os.Remove(bakedPath) //nolint:errcheck // temp cleanup
	}

	if code := injectZeFS(context.Background(), imgPath, dbPath, bakedPath, runExternalFn); code != exitOK {
		os.Remove(imgPath) //nolint:errcheck // cleanup failed image
		return buildOutcome(code)
	}

	var tbChk textbuf.Buffer
	checksumPath := tbChk.Str(imgPath).Str(".sha256").String()
	imgHash, hashErr := writeImageChecksum(imgPath, checksumPath)
	if hashErr != nil {
		fmt.Fprintf(os.Stderr, "warning: checksum: %v\n", hashErr)
	}

	signer, cleanupSigner, signerErr := loadInstanceSigner(dir, name, passphrase)
	if signerErr != nil {
		os.Remove(imgPath) //nolint:errcheck // cleanup unsigned image
		var errBuf textbuf.Buffer
		errBuf.Str("error: ").Err(signerErr).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}
	defer cleanupSigner()

	binaries, zeVersion, kernelVersion, inspectErr := inspectImageForSBOM(imgPath)
	if inspectErr != nil {
		os.Remove(imgPath) //nolint:errcheck // cleanup unsigned image
		var errBuf textbuf.Buffer
		errBuf.Str("error: inspect image for SBOM: ").Err(inspectErr).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}
	if zeVersion == "" {
		zeVersion = defaultZeVersion
	}

	sbomPath := imgPath + sbomSuffix
	sbomDigest, sbomErr := writeImageSBOM(sbomPath, imgName, cfg.Image.Arch, binaries, kernelVersion)
	if sbomErr != nil {
		os.Remove(imgPath) //nolint:errcheck // cleanup unsigned image
		var errBuf textbuf.Buffer
		errBuf.Str("error: write image SBOM: ").Err(sbomErr).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	if _, stmtErr := writeImageStatement(AppliancePath(dir, name), name, cfg.Image.Arch, imgPath, zeVersion, sbomDigest, signer); stmtErr != nil {
		os.Remove(imgPath)  //nolint:errcheck // cleanup unsigned image
		os.Remove(sbomPath) //nolint:errcheck // cleanup orphan SBOM
		var errBuf textbuf.Buffer
		errBuf.Str("error: ").Err(stmtErr).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	manifest := &BuildManifest{
		Appliance:   name,
		Timestamp:   ts,
		ZeVersion:   zeVersion,
		Arch:        cfg.Image.Arch,
		ConfigHash:  configHash(seedConfig),
		Image:       imgName,
		ImageSHA256: imgHash,
	}

	manifestPath := filepath.Join(AppliancePath(dir, name), "build.json")
	if writeErr := writeManifest(manifestPath, manifest); writeErr != nil {
		fmt.Fprintf(os.Stderr, "error: write manifest: %v\n", writeErr)
	}

	fmt.Printf("image ready: %s\n", imgPath)
	return exitOK
}

func gokSizeArg(n int64) string {
	var buf []byte
	buf = strconv.AppendInt(buf, n, 10)
	return string(buf)
}

// ensureModcacheRW appends -modcacherw to GOFLAGS (preserving existing
// flags) so go subprocesses that download into the checked-in
// third_party/gokrazy/modcache leave it user-writable. Go's default read-only cache
// permissions break later git checkouts/rebases that must delete or
// overwrite modcache files (git cannot unlink inside r-x directories).
func ensureModcacheRW() error {
	goflags := os.Getenv("GOFLAGS")
	if strings.Contains(goflags, "-modcacherw") {
		return nil
	}
	if goflags == "" {
		return os.Setenv("GOFLAGS", "-modcacherw")
	}
	var tb textbuf.Buffer
	tb.Str(goflags).Byte(' ').Str("-modcacherw")
	return os.Setenv("GOFLAGS", tb.String())
}

// SetGokGoEnv sets, in this process's environment, what the go build and list
// subprocesses gok spawns inherit. The settings outlive the call, so the
// caller MUST either run one gok build and exit, or restore the environment
// afterwards (dockerhost.runGokWith). Both gok entry points use it:
// runGokInProcess here and buildgokrazy.Run (internal/le/build/gokrazy).
//
//   - GOMODCACHE is the checked-in third_party/gokrazy/modcache at modcache.
//   - GOFLAGS gains -modcacherw (ensureModcacheRW).
//   - GODEBUG disables the immutable-module index: the tracked runtime source
//     in this module cache changes when a reviewed patch changes.
//   - GOPROXY is off unless set explicitly. gok reads the ambient GOPROXY and
//     does not force offline, so a module missing from the builddir/modcache
//     would silently resolve to a NEWER version than the pins choose. off makes
//     that a loud failure instead. ze-gokrazy-deps-download is a separate,
//     network-using target, so an explicit GOPROXY wins.
//   - Nothing is set until the process runs under the patched GOROOT
//     (requirePatchedTree): the image links ze's EAP-TLS authenticator, which
//     compiles only against it. GOTOOLCHAIN=local is part of that environment,
//     so it is checked rather than set: a toolchain switch overwrites GOROOT.
//     The image builds with the go of that tree, so a go older than go.mod's
//     go directive cannot switch up: CheckGoToolchain refuses it before the
//     build starts, naming both versions and where to install a newer go.
func SetGokGoEnv(modcache string) error {
	if err := requirePatchedTree(); err != nil {
		return err
	}
	if err := os.Setenv("GOMODCACHE", modcache); err != nil {
		return fmt.Errorf("set GOMODCACHE: %w", err)
	}
	if err := ensureModcacheRW(); err != nil {
		return fmt.Errorf("set GOFLAGS: %w", err)
	}
	var debug textbuf.Buffer
	for setting := range strings.SplitSeq(os.Getenv("GODEBUG"), ",") {
		if strings.HasPrefix(setting, "goindex=") {
			continue
		}
		if setting == "" {
			continue
		}
		debug.Str(setting).Byte(',')
	}
	debug.Str("goindex=0")
	if err := os.Setenv("GODEBUG", debug.String()); err != nil {
		return fmt.Errorf("set GODEBUG for mutable runtime sources: %w", err)
	}
	if os.Getenv("GOPROXY") == "" {
		if err := os.Setenv("GOPROXY", "off"); err != nil {
			return fmt.Errorf("set GOPROXY: %w", err)
		}
	}
	return nil
}

// StdpatchMarker is the GOROOT-relative file the patched crypto/tls adds
// (internal/le/go/stdpatch/patches). Its presence is how ze-setup, which links
// no le package, tells the patched GOROOT from a plain one. RFC 5216 Section
// 2.1.1: "If the peer's sessionId is null or unrecognized by the server, the
// server MUST choose the sessionId to establish a new session." The patch is
// what makes the authenticator do it on TLS 1.2
// (docs/contributing/patching-the-standard-library.md).
const StdpatchMarker = "src/crypto/tls/zz_ze_server_session_id.go"

// patchedTreeCommand is the command line a requirePatchedTree refusal ends with.
const patchedTreeCommand = `GOROOT="$(./le go stdpatch goroot)" && export GOROOT GOTOOLCHAIN=local PATH="$GOROOT/bin:$PATH" && ` + kernelbuilder.HostDriver + ` appliance build <name>`

// requirePatchedTree refuses unless this process runs under the patched
// GOROOT: GOROOT set, GOTOOLCHAIN=local, the go on PATH being $GOROOT/bin/go,
// and the GOROOT holding StdpatchMarker. gok's go subprocesses inherit this
// environment, and ze's EAP-TLS authenticator does not compile under any
// other. le's process carries all four already (./le build gokrazy).
func requirePatchedTree() error {
	goroot := os.Getenv("GOROOT")
	problem := ""
	if goroot == "" {
		problem = "GOROOT is not set"
	} else if toolchain := os.Getenv("GOTOOLCHAIN"); toolchain != "local" {
		problem = fmt.Sprintf("GOTOOLCHAIN is %q, not local, so the go command may switch to a toolchain outside GOROOT %s", toolchain, goroot)
	} else if path, err := exec.LookPath("go"); err != nil {
		problem = fmt.Sprintf("no go on PATH: %v", err)
	} else if filepath.Clean(path) != filepath.Clean(filepath.Join(goroot, "bin", "go")) {
		problem = fmt.Sprintf("the go on PATH is %s, not $GOROOT/bin/go of GOROOT %s", path, goroot)
	} else if _, err := os.Stat(filepath.Join(goroot, filepath.FromSlash(StdpatchMarker))); err != nil {
		problem = fmt.Sprintf("GOROOT %s holds no %s, so it is not the patched GOROOT", goroot, StdpatchMarker)
	}
	if problem == "" {
		return nil
	}
	return fmt.Errorf("appliance build: %s. The image links ze's EAP-TLS authenticator, which compiles only against the patched GOROOT "+
		"(docs/contributing/patching-the-standard-library.md). Under le, run ./le build gokrazy. Otherwise run: %s", problem, patchedTreeCommand)
}

// runGokInProcess runs the gokrazy builder (gok) embedded in-process rather
// than shelling out to a separate gok binary. gok still spawns its own
// `go build`/`go list` subprocesses for the target packages. runGokBuild sets
// their target architecture and CGO-free environment before this function.
// The subprocesses resolve modules from the repo-local third_party/gokrazy/modcache, so
// GOMODCACHE is pointed there. Must run from the ze source tree root.
func runGokInProcess(args []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
	defer cancel()

	wd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("getwd: %w", err)
	}
	modcache := filepath.Join(wd, "third_party", "gokrazy", "modcache")
	if _, statErr := os.Stat(modcache); statErr != nil {
		return fmt.Errorf("gokrazy module cache not found at %s; run from the ze source tree root: %w", modcache, statErr)
	}
	if setErr := SetGokGoEnv(modcache); setErr != nil {
		return setErr
	}

	// The patched packer returns errors, so our callers can restore their
	// working directory and remove prepared credentials. Flush still sends
	// upstream progress and diagnostics directly to the real stderr before
	// the enclosing CLI exits, as crashlog.Exec does before an execve.
	crashlog.Flush()
	return gokExecuteFn(ctx, args)
}

func runGokBuild(cfg *applianceConfig, imgPath string, update *gokUpdate) buildOutcome {
	fmt.Fprintf(os.Stderr, "building gokrazy image...\n")
	retry := kernelbuilder.HostDriver + " appliance --dir " + shellArg(filepath.Dir(filepath.Dir(imgPath))) + " build " + shellArg(filepath.Base(filepath.Dir(imgPath)))

	// gok resolves modules from the repo-local third_party/gokrazy/modcache, so relative
	// paths would resolve against the wrong root. Pass absolute paths.
	parentDir, cleanup, err := resolveBuildParentDir(cfg)
	defer cleanup()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: resolve gokrazy parent dir: %v\n", err)
		return exitError
	}
	if update != nil {
		if err := writeGokUpdate(parentDir, update); err != nil {
			fmt.Fprintln(os.Stderr, opererr.Wrap(errors.New(gokBuildFailure(err, update)),
				"cannot prepare updater credentials for the appliance image",
				"the temporary build instance could not receive its authenticated updater identity; correct the reported file or configuration failure, then retry the build",
				retry)) //nolint:errcheck // CLI diagnostic.
			return exitError
		}
	}
	absImg, err := filepath.Abs(imgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: resolve image path: %v\n", err)
		return exitError
	}

	oldArch, hadArch := os.LookupEnv("GOARCH")
	if err := os.Setenv("GOARCH", cfg.Image.Arch); err != nil {
		fmt.Fprintf(os.Stderr, "error: set GOARCH: %v\n", err)
		return exitError
	}
	defer func() {
		if hadArch {
			_ = os.Setenv("GOARCH", oldArch)
			return
		}
		_ = os.Unsetenv("GOARCH")
	}()

	oldCGO, hadCGO := os.LookupEnv("CGO_ENABLED")
	if err := os.Setenv("CGO_ENABLED", "0"); err != nil {
		fmt.Fprintf(os.Stderr, "error: set CGO_ENABLED: %v\n", err)
		return exitError
	}
	defer func() {
		if hadCGO {
			_ = os.Setenv("CGO_ENABLED", oldCGO)
			return
		}
		_ = os.Unsetenv("CGO_ENABLED")
	}()

	if err := gokBuildFn([]string{
		"--parent_dir", parentDir,
		"-i", instance.Name,
		"overwrite",
		"--full", absImg,
		"--target_storage_bytes", gokSizeArg(cfg.Image.SizeBytes),
	}); err != nil {
		if IsGokHelperCompletion(err) {
			return buildHelperComplete
		}
		fmt.Fprintln(os.Stderr, opererr.Wrap(errors.New(gokBuildFailure(err, update)),
			"cannot build the appliance image",
			"gokrazy did not finish producing the image; correct the reported build failure, then retry the same appliance build",
			retry)) //nolint:errcheck // CLI diagnostic.
		return exitError
	}

	return exitOK
}

// injectZeFS writes the credential database into the image /perm partition and,
// when manifestPath is non-empty, also bakes the build manifest at
// ze/build.json so an installed box can report its build identity via
// `ze version`. The manifest write is non-fatal: it is a diagnostic aid, not
// required for the image to boot or for credentials to load.
func injectZeFS(
	ctx context.Context,
	imgPath, dbPath, manifestPath string,
	execute func(context.Context, string, ...string) ([]byte, error),
) int {
	if ctx.Err() != nil {
		return exitError
	}
	permOff, permSize, err := findLastPartition(imgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: find /perm partition: %v\n", err)
		return exitError
	}

	if err := missingE2FSToolsError(); err != nil {
		var errBuf textbuf.Buffer
		errBuf.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	// Filesystem size in permformat.BlockSize-byte blocks. FormatArgs sets the
	// matching block size, so the block count must use the same unit.
	permBlocks := permSize / permformat.BlockSize

	mkfs := e2fsMkfs
	debugfs := e2fsDebugfs
	tune2fs := e2fsTune2fs

	fmt.Fprintf(os.Stderr, "formatting /perm partition...\n")
	var tbOff, tbBlocks textbuf.Buffer
	offsetOpt := tbOff.Str("offset=").Int(permOff).String()
	blocksArg := tbBlocks.Int(permBlocks).String()
	mkfsArgs := append(permformat.FormatArgs(offsetOpt), imgPath, blocksArg)
	if err := runInjectionCommand(ctx, execute, mkfs, mkfsArgs...); err != nil {
		var errBuf textbuf.Buffer
		errBuf.Str("error: ").Str(permformat.FormatTool).Str(": ").Err(err).Str(" (").Str(e2fsInstallFix).Str(")\n").StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	var tbPerm textbuf.Buffer
	permImg := tbPerm.Str(imgPath).Str(".perm.tmp").String()
	defer os.Remove(permImg) //nolint:errcheck // temp file cleanup

	fmt.Fprintf(os.Stderr, "injecting credentials into /perm...\n")
	permData, extractErr := extractPartition(imgPath, permOff, permSize)
	if extractErr != nil {
		slog.Error("extract /perm partition", "error", extractErr)
		return exitError
	}
	if ctx.Err() != nil {
		return exitError
	}
	if writeErr := os.WriteFile(permImg, permData, 0o600); writeErr != nil {
		slog.Error("write perm temp file", "error", writeErr)
		return exitError
	}

	if err := runInjectionCommand(ctx, execute, debugfs, "-w", "-R", "mkdir ze", permImg); err != nil {
		fmt.Fprintf(os.Stderr, "error: debugfs mkdir: %v\n", err)
		return exitError
	}

	writeCmd := fmt.Sprintf("write %s ze/database.zefs", dbPath)
	if err := runInjectionCommand(ctx, execute, debugfs, "-w", "-R", writeCmd, permImg); err != nil {
		fmt.Fprintf(os.Stderr, "error: debugfs write: %v\n", err)
		return exitError
	}

	// The image is assembled by a host user, but gokrazy runs Ze as root.
	// Explicit metadata avoids importing host ownership or debugfs defaults
	// into the strict on-device storage boundary.
	for _, command := range []string{
		"set_inode_field ze mode 040700",
		"set_inode_field ze uid 0",
		"set_inode_field ze gid 0",
		"set_inode_field ze/database.zefs mode 0100600",
		"set_inode_field ze/database.zefs uid 0",
		"set_inode_field ze/database.zefs gid 0",
	} {
		if err := runInjectionCommand(ctx, execute, debugfs, "-w", "-R", command, permImg); err != nil {
			fmt.Fprintf(os.Stderr, "error: debugfs seed permissions: %v\n", err)
			return exitError
		}
	}

	if manifestPath != "" {
		var tb textbuf.Buffer
		manifestCmd := tb.Str("write ").Str(manifestPath).Str(" ze/build.json").String()
		if err := runInjectionCommand(ctx, execute, debugfs, "-w", "-R", manifestCmd, permImg); err != nil {
			if errors.Is(err, context.Canceled) {
				return exitError
			}
			if errors.Is(err, context.DeadlineExceeded) {
				return exitError
			}
			slog.Warn("bake build.json into image failed (non-fatal)", "error", err)
		}
	}

	quotaArgs := append(permformat.QuotaStepArgs(), permImg)
	if err := runInjectionCommand(ctx, execute, tune2fs, quotaArgs...); err != nil {
		var errBuf textbuf.Buffer
		errBuf.Str("error: ").Str(permformat.QuotaTool).Str(": ").Err(err).Str(" (").Str(e2fsInstallFix).Str(")\n").StdErr() //nolint:errcheck // CLI error
		return exitError
	}

	if err := verifyInject(ctx, permImg, dbPath, execute); err != nil {
		return exitError
	}

	if ctx.Err() != nil {
		return exitError
	}
	updatedPerm, readErr := os.ReadFile(permImg) //nolint:gosec // build-controlled temp file
	if readErr != nil {
		slog.Error("read perm temp file", "error", readErr)
		return exitError
	}
	if ctx.Err() != nil {
		return exitError
	}
	if wbErr := writePartition(imgPath, updatedPerm, permOff); wbErr != nil {
		slog.Error("write /perm back", "error", wbErr)
		return exitError
	}

	return exitOK
}

// InjectDatabase formats an image's /perm partition and writes the ZeFS
// database into it. Image builders outside this package use the same checked
// GPT and read-back path as `ze appliance build`. The caller MUST supply its
// originating context and executor; execute MUST honor that context and join
// every command it starts before returning. There is no default executor.
func InjectDatabase(
	ctx context.Context,
	imgPath, dbPath string,
	execute func(context.Context, string, ...string) ([]byte, error),
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	code := injectZeFS(ctx, imgPath, dbPath, "", execute)
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("inject database into appliance image: %w", err)
	}
	if code != exitOK {
		return errors.New("inject database into appliance image")
	}
	return nil
}

// findLastPartition answers the offset and size of the partition that starts
// highest on the image, the persistent partition, read through the shared
// parse that the installer and the device read the table with. A table the
// parse refuses (a checksum, a reversed or overlapping entry, an entry past
// the disk) stops the build.
func findLastPartition(imgPath string) (offsetBytes, sizeBytes int64, err error) {
	f, err := os.Open(imgPath) //nolint:gosec // user-controlled image path
	if err != nil {
		return 0, 0, fmt.Errorf("open image: %w", err)
	}
	defer f.Close() //nolint:errcheck // read-only
	info, err := f.Stat()
	if err != nil {
		return 0, 0, fmt.Errorf("stat image: %w", err)
	}
	if info.Size() < 0 {
		return 0, 0, errors.New("image reports a negative size")
	}
	table, err := gptdisk.Parse(f, uint64(info.Size()))
	if err != nil {
		return 0, 0, fmt.Errorf("image partition table: %w", err)
	}
	if len(table.Entries) == 0 {
		return 0, 0, errNoPartitionsFoundInGpt
	}
	last := table.Entries[0]
	for _, entry := range table.Entries[1:] {
		if entry.FirstLBA > last.FirstLBA {
			last = entry
		}
	}
	return int64(last.OffsetBytes()), int64(last.SizeBytes()), nil //nolint:gosec // bounded by the image's size, which fits int64
}

// uniformArch returns the single image architecture shared by every named
// appliance, or an error naming the first appliance that differs.
//
// This is a fail-closed guard on a process-wide memoization in the vendored
// builder. packer.Env() computes the target build environment once behind a
// sync.Once (vendor/github.com/gokrazy/tools/packer/gotool.go), and that
// memoized slice is handed to every target compile. buildAll runs in a single
// process and sets GOARCH per appliance, so appliance two onwards would compile
// for appliance one's architecture, while packer.TargetArch() reads GOARCH fresh
// and lays their images out for their own. Nothing fails: the result is an image
// whose partition layout and binaries disagree.
//
// Refusing is the honest option. Building each appliance in its own process
// would also work, but that is a larger change than this guard, and a wrong
// image shipped silently is worse than a run that stops and says why.
func uniformArch(dir string, names []string) (string, error) {
	var arch, archOwner string
	for _, name := range names {
		cfg, err := LoadConfig(ConfigPath(dir, name))
		if err != nil {
			return "", fmt.Errorf("read config for %s: %w", name, err)
		}
		if arch == "" {
			arch, archOwner = cfg.Image.Arch, name
			continue
		}
		if cfg.Image.Arch != arch {
			return "", fmt.Errorf(
				"build --all cannot mix architectures in one run: %s is %s but %s is %s; "+
					"build each architecture separately ("+kernelbuilder.HostDriver+" appliance build <name>)",
				archOwner, arch, name, cfg.Image.Arch)
		}
	}
	return arch, nil
}

func buildAll() buildOutcome {
	dir := getBaseDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: read %s: %v\n", dir, err)
		return exitError
	}

	var names []string
	for _, e := range entries {
		if !e.IsDir() || e.Name() == sharedDirName || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if _, loadErr := LoadConfig(ConfigPath(dir, e.Name())); loadErr == nil {
			names = append(names, e.Name())
		}
	}

	if len(names) == 0 {
		fmt.Fprintf(os.Stderr, "no appliances found in %s\n", dir)
		return exitError
	}

	// Refuse a mixed-architecture set BEFORE writing anything: every appliance in
	// this run would compile for the first one's arch. See uniformArch.
	if _, err := uniformArch(dir, names); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitError
	}

	succeeded, failed := 0, 0
	for _, name := range names {
		fmt.Fprintf(os.Stderr, "building %s...\n", name)
		code := buildAppliance(name, operatorCommand("build", "--all"))
		if code == buildHelperComplete {
			return code
		}
		if code == exitOK {
			succeeded++
		} else {
			fmt.Fprintf(os.Stderr, "FAILED: %s\n", name)
			failed++
		}
	}

	fmt.Printf("%d succeeded, %d failed\n", succeeded, failed)
	if failed > 0 {
		return exitError
	}
	return exitOK
}

// missingVPPBundle adds to err, the refusal of CachedVPPBundle, which
// appliance it stops and how to build its image without VPP.
func missingVPPBundle(err error, name, configPath, arch string) *opererr.Error {
	optOut := "An appliance image carries Ze's VPP by default. To build this one without VPP, set \"vpp\": false under \"image\" in " + configPath
	problem := "appliance " + name + " cannot be built"
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		return opererr.Wrap(refusal.Unwrap(), problem+": "+refusal.Problem(), optOut+"; "+refusal.Why(), refusal.Fix())
	}
	return opererr.Wrap(err, problem+": its VPP bundle cannot be checked", optOut, VPPBundleBuildCommand(arch, ""))
}

// noVPPNotice is what a build prints for an appliance that opts out of VPP.
func noVPPNotice(name, configPath string) string {
	return "appliance " + name + ": this image has no VPP, because \"vpp\" is false under \"image\" in " + configPath +
		". The device forwards packets with the Linux kernel only, and a configuration that enables VPP does not start it."
}

func printApplianceOperErr(err error, problem, why, fix string) {
	if opErr, ok := errors.AsType[*opererr.Error](err); ok {
		fmt.Fprintln(os.Stderr, opErr) //nolint:errcheck // CLI output
		return
	}
	fmt.Fprintln(os.Stderr, opererr.Wrap(err, problem, why, fix)) //nolint:errcheck // CLI output
}
