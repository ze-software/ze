// Design: docs/architecture/appliance/iso-installer.md -- bootable appliance ISO installer

package appliance

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/installarg"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/thirdparty/fat"
)

const (
	defaultISOInitrd = "build/initrd/initrd.img.gz"
	isoInitrdOption  = "initrd"
	isoMediaIDBytes  = 16
)

// isoBuildTimeout is the limit Ze gives the two ISO tools together (GRUB's
// EFI builder, then xorriso). A variable only so a test can expire it.
var isoBuildTimeout = 10 * time.Minute

var isoTargetRe = regexp.MustCompile(`^/dev/(sd[a-z]+|vd[a-z]+|xvd[a-z]+|hd[a-z]+|nvme[0-9]+n[0-9]+|mmcblk[0-9]+)$`)

var isoImageNameRe = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

const (
	isoGRUBTargetAMD64 = "x86_64-efi"
	isoGRUBTargetARM64 = "arm64-efi"
)

var (
	isoLookPathFn    = exec.LookPath
	isoBuilderFn     = runISOBuilder
	isoModuleCheckFn = checkISOGRUBModules
)

type isoOptions struct {
	appliance   string
	arch        string
	imageFile   string
	outputPath  string
	kernelPath  string
	initrdPath  string
	target      string
	reformat    string
	builderPath string
	keepStaging bool

	// given are the options as the operator typed them, for a refusal that
	// repeats the command (operatorCommand).
	given []string
}

type isoBuildInput struct {
	appliance   string
	arch        string
	appDir      string
	imagePath   string
	imageName   string
	imageSHA    string
	mediaID     string
	outputPath  string
	kernelPath  string
	initrdPath  string
	target      string
	reformat    installarg.Mode
	grubPath    string
	grubModules string
	xorrisoPath string
}

type isoManifest struct {
	Appliance        string `json:"appliance"`
	Arch             string `json:"arch"`
	Image            string `json:"image"`
	ImageSHA256      string `json:"image-sha256"`
	ImageCompression string `json:"image-compression,omitempty"`
	Kernel           string `json:"kernel"`
	Initrd           string `json:"initrd"`
	Target           string `json:"target,omitempty"`
	Reformat         string `json:"reformat,omitempty"`
	MediaID          string `json:"media-id"`
	CreatedAt        string `json:"created-at"`
}

type isoBuilderCall struct {
	GRUBPath    string
	GRUBModules string
	XorrisoPath string
	OutputPath  string
	StagingDir  string
	GRUBTarget  string
	EFIBootFile string
}

func init() {
	cmdIso = runIso
}

func runIso(args []string) int {
	opts := isoOptions{}
	var checkOnly bool
	fs := flag.NewFlagSet("appliance iso", flag.ContinueOnError)
	fs.StringVar(&opts.imageFile, "image", "", "Specific image file inside the appliance directory (default: most recent)")
	fs.StringVar(&opts.outputPath, "output", "", "ISO output path (default: selected image name with .iso in appliance directory)")
	fs.StringVar(&opts.kernelPath, "kernel", "", "Installer kernel path (default: build/kernel/Image)")
	fs.StringVar(&opts.initrdPath, isoInitrdOption, defaultISOInitrd, "Installer initrd path")
	fs.StringVar(&opts.target, "target", "", "Optional explicit installer target disk, for example /dev/vda")
	fs.StringVar(&opts.reformat, installarg.Flag, "", "Answer when installing would erase a disk that holds other data or an unusable persistent partition: accept, refuse, or ask (default: ask)")
	fs.StringVar(&opts.builderPath, "builder", "", "GRUB standalone builder binary (default: grub-mkstandalone or grub2-mkstandalone from PATH)")
	fs.BoolVar(&opts.keepStaging, "keep-staging", false, "Keep temporary ISO staging directory for inspection")
	fs.BoolVar(&checkOnly, "check", false, "Check prerequisites without building")

	fs.Usage = func() {
		textbuf.New().Str("Usage: ").Str(kernelbuilder.HostDriver).Str(" appliance iso [options] <name>\n\n").StdErr() //nolint:errcheck // usage text
		fmt.Fprintf(os.Stderr, "Build a bootable installer ISO around an existing appliance image.\n")
		fmt.Fprintf(os.Stderr, "The selected image must stay inside the appliance directory and must have a matching .sha256 sidecar.\n\n")
		fmt.Fprintf(os.Stderr, "Options:\n")
		fs.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nExamples:\n")
		var examples textbuf.Buffer
		for _, example := range []string{
			exampleApplianceName,
			"--image ze-20260601-120000.img " + exampleApplianceName,
			"--target /dev/vda " + exampleApplianceName,
		} {
			examples.Str("  ").Str(kernelbuilder.HostDriver).Str(" appliance iso ").Str(example).Byte('\n')
		}
		examples.StdErr() //nolint:errcheck // usage text
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitError
	}
	if checkOnly {
		if fs.NArg() > 1 {
			fmt.Fprintln(os.Stderr, opererr.New("ISO prerequisite check accepts at most one appliance name",
				"one check can select only one appliance target; omit the name to check this host instead",
				kernelbuilder.HostDriver+" appliance iso --help"))
			return exitError
		}
		if fs.NArg() == 1 {
			if !validNameRe.MatchString(fs.Arg(0)) {
				fmt.Fprintln(os.Stderr, isoNameError(fs.Arg(0)))
				return exitError
			}
			cfg, err := LoadConfig(ConfigPath(getBaseDir(), fs.Arg(0)))
			if err != nil {
				var problem, repair textbuf.Buffer
				fmt.Fprintln(os.Stderr, opererr.Wrap(err,
					problem.Str("cannot check ISO prerequisites for appliance ").Quoted(fs.Arg(0)).String(),
					"the appliance configuration could not be read, so its target architecture is unknown; select an initialized appliance from this directory",
					repair.Str(kernelbuilder.HostDriver+" appliance --dir ").Str(shellArg(getBaseDir())).Str(" list").String()))
				return exitError
			}
			opts.arch = cfg.Image.Arch
			opts.appliance = fs.Arg(0)
		}
		return checkISOPrerequisites(opts)
	}
	if fs.NArg() < 1 {
		fmt.Fprintf(os.Stderr, "error: requires <name>\n")
		fs.Usage()
		return exitError
	}
	if fs.NArg() > 1 {
		fmt.Fprintf(os.Stderr, "error: unexpected argument %q\n", fs.Arg(1))
		fs.Usage()
		return exitError
	}

	files := []string{"kernel", isoInitrdOption, "output"}
	// A builder with no slash is looked up on PATH.
	if strings.Contains(opts.builderPath, "/") {
		files = append(files, "builder")
	}
	opts.given = givenOptions(fs, files...)

	out, err := buildISO(fs.Arg(0), opts)
	if err != nil {
		selected := isoGRUBSelectionError(err, fs.Arg(0), getBaseDir())
		var actionable *opererr.Error
		if !errors.As(selected, &actionable) {
			var problem, repair textbuf.Buffer
			actionable = opererr.Wrap(selected,
				problem.Str("cannot build installer ISO for appliance ").Quoted(fs.Arg(0)).String(),
				"Correct the image, filesystem, or builder failure reported above; check this appliance's prerequisites before retrying the ISO build",
				repair.Str(kernelbuilder.HostDriver+" appliance --dir ").Str(shellArg(getBaseDir())).Str(" iso --check ").Str(shellArg(fs.Arg(0))).String())
		}
		fmt.Fprintln(os.Stderr, actionable)
		return exitError
	}
	fmt.Fprintf(os.Stdout, "iso ready: %s\n", out) //nolint:errcheck // CLI output
	return exitOK
}

// isoNameError preserves the chosen appliance directory when selection fails.
func isoNameError(name string) *opererr.Error {
	var problem, repair textbuf.Buffer
	return opererr.New(problem.Str("invalid appliance name ").Quoted(name).
		Str(": must match ").Str(validNameRe.String()).String(),
		"the appliance name selects the image configuration and target architecture; choose an initialized appliance in this directory",
		repair.Str(kernelbuilder.HostDriver+" appliance --dir ").Str(shellArg(getBaseDir())).Str(" list").String())
}

func checkISOPrerequisites(opts isoOptions) int {
	allReady := true

	kernelPath := opts.kernelPath
	if kernelPath == "" {
		found, err := defaultISOKernelPath()
		if err != nil {
			fmt.Fprintln(os.Stdout, "kernel:   cannot check: "+err.Error()) //nolint:errcheck // CLI output
			return exitError
		}
		kernelPath = found
	}
	if _, err := resolveISOArtifact(kernelPath, "installer kernel", ""); err != nil {
		textbuf.New().Str("kernel:   missing (run ").Str(kernelbuilder.HostDriver).Str(" appliance kernel)\n").StdOut() //nolint:errcheck // CLI output
		allReady = false
	} else {
		fmt.Fprintf(os.Stdout, "kernel:   ready (%s)\n", kernelPath) //nolint:errcheck // CLI output
	}

	initrdPath := opts.initrdPath
	if _, err := resolveISOArtifact(initrdPath, "installer initrd", ""); err != nil {
		textbuf.New().Str("initrd:   missing (run ").Str(kernelbuilder.HostDriver).Str(" appliance initrd)\n").StdOut() //nolint:errcheck // CLI output
		allReady = false
	} else {
		fmt.Fprintf(os.Stdout, "initrd:   ready (%s)\n", initrdPath) //nolint:errcheck // CLI output
	}

	grubPath, grubErr := resolveISOGRUBBuilder(opts.builderPath)
	if grubErr != nil {
		if opts.builderPath == "" {
			fmt.Fprintf(os.Stdout, "grub:     missing (install grub-mkstandalone)\n") //nolint:errcheck // CLI output
		} else {
			fmt.Fprintln(os.Stdout, isoGRUBSelectionError(grubErr, opts.appliance, getBaseDir())) //nolint:errcheck // CLI output retains the producer's complete repair line.
		}
		allReady = false
	} else {
		arch := opts.arch
		if arch == "" {
			arch = runtime.GOARCH
		}
		target, _, err := isoGRUBTarget(arch)
		modules := ""
		if err == nil {
			modules, err = isoModuleCheckFn(grubPath, target)
		}
		if err != nil {
			fmt.Fprintln(os.Stdout, isoGRUBSelectionError(err, opts.appliance, getBaseDir())) //nolint:errcheck // CLI output retains the producer's complete repair line.
			allReady = false
		} else {
			fmt.Fprintf(os.Stdout, "grub:     ready (%s, modules %s)\n", grubPath, modules) //nolint:errcheck // CLI output
		}
	}

	xorrisoPath, xorrisoErr := isoLookPathFn("xorriso")
	if xorrisoErr != nil {
		fmt.Fprintf(os.Stdout, "xorriso:  missing (install xorriso)\n") //nolint:errcheck // CLI output
		allReady = false
	} else {
		fmt.Fprintf(os.Stdout, "xorriso:  ready (%s)\n", xorrisoPath) //nolint:errcheck // CLI output
	}

	if !allReady {
		return exitError
	}
	return exitOK
}

func buildISO(name string, opts isoOptions) (string, error) {
	input, err := resolveISOInput(name, opts)
	if err != nil {
		return "", err
	}

	img, err := os.Open(input.imagePath) //nolint:gosec // path validated by resolveImagePath
	if err != nil {
		return "", fmt.Errorf("open image: %w", err)
	}
	defer img.Close() //nolint:errcheck // read-only
	if err := verifyImageChecksumRequired(img, input.imagePath, input.imageSHA); err != nil {
		return "", err
	}

	staging, err := os.MkdirTemp(input.appDir, ".iso-staging-*")
	if err != nil {
		return "", fmt.Errorf("create ISO staging: %w", err)
	}
	cleanup := !opts.keepStaging
	defer func() {
		if cleanup {
			os.RemoveAll(staging) //nolint:errcheck // cleanup best effort
		}
	}()

	if err := stageISO(input, img, staging); err != nil {
		return "", err
	}

	builderOutput, err := allocateISOBuilderOutput(input.outputPath)
	if err != nil {
		return "", err
	}
	defer os.Remove(builderOutput) //nolint:errcheck // remove abandoned temp output

	grubTarget, efiBootFile, err := isoGRUBTarget(input.arch)
	if err != nil {
		return "", err
	}
	call := isoBuilderCall{
		GRUBPath:    input.grubPath,
		GRUBModules: input.grubModules,
		XorrisoPath: input.xorrisoPath,
		OutputPath:  builderOutput,
		StagingDir:  staging,
		GRUBTarget:  grubTarget,
		EFIBootFile: efiBootFile,
	}
	if err := isoBuilderFn(call); err != nil {
		return "", fmt.Errorf("build ISO: %w", err)
	}
	if err := os.Rename(builderOutput, input.outputPath); err != nil {
		return "", fmt.Errorf("move ISO into place: %w", err)
	}
	return input.outputPath, nil
}

func resolveISOInput(name string, opts isoOptions) (isoBuildInput, error) {
	if !validNameRe.MatchString(name) {
		return isoBuildInput{}, isoNameError(name)
	}
	if opts.imageFile != "" && filepath.Base(opts.imageFile) != opts.imageFile {
		return isoBuildInput{}, fmt.Errorf("image %q must be a file name inside the appliance directory", opts.imageFile)
	}
	if opts.imageFile != "" && !isoImageNameRe.MatchString(opts.imageFile) {
		return isoBuildInput{}, fmt.Errorf("image %q must use only [a-zA-Z0-9._-] to remain bootable from ISO media", opts.imageFile)
	}
	if err := validateISOTarget(opts.target); err != nil {
		return isoBuildInput{}, err
	}
	reformatMode, err := installarg.ParseFlag(opts.reformat, installarg.DefaultISO)
	if err != nil {
		return isoBuildInput{}, fmt.Errorf("--%s: %w", installarg.Flag, err)
	}

	dir := getBaseDir()
	cfgPath := ConfigPath(dir, name)
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		return isoBuildInput{}, err
	}
	// Validate names the field; the file it lives in is added here, as
	// buildOne and runKernel do, so the refusal says which file to edit.
	use := modelUse{
		configPath: cfgPath,
		command:    operatorCommand("iso", append(slices.Clone(opts.given), name)...),
		outcome:    buildYieldsNothing,
	}
	if err := cfg.Validate(); err != nil {
		if refusal, isModel := modelRefusal(err, use); isModel {
			return isoBuildInput{}, refusal
		}
		return isoBuildInput{}, fmt.Errorf("%s: %w", cfgPath, err)
	}
	cfg.reportOtherModels()

	imgPath, err := resolveImagePath(dir, name, opts.imageFile)
	if err != nil {
		return isoBuildInput{}, err
	}
	if !isoImageNameRe.MatchString(filepath.Base(imgPath)) {
		return isoBuildInput{}, fmt.Errorf("image %q must use only [a-zA-Z0-9._-] to remain bootable from ISO media", filepath.Base(imgPath))
	}
	sha, err := readRequiredImageChecksum(imgPath)
	if err != nil {
		return isoBuildInput{}, err
	}

	kernelPath := opts.kernelPath
	if kernelPath == "" {
		profile, err := cfg.installerKernelProfile()
		if err != nil {
			if refusal, isModel := modelRefusal(err, use); isModel {
				return isoBuildInput{}, refusal
			}
			return isoBuildInput{}, err
		}
		p, err := isoKernelCachePath(cfg.Image.Arch, profile)
		if err != nil {
			return isoBuildInput{}, err
		}
		if p == "" {
			root, err := os.Getwd()
			if err != nil {
				return isoBuildInput{}, fmt.Errorf("resolve installer kernel source root: %w", err)
			}
			if _, err := resolveKernelProfile(root, kernelInstallerConfigDir, profile); err != nil {
				return isoBuildInput{}, err
			}
			if !installerKernelBuildMatches(cfg.Image.Arch, profile) {
				return isoBuildInput{}, fmt.Errorf("installer kernel for profile %q not found; run %s or pass --kernel", profile, operatorCommand("kernel", name))
			}
			kernelPath = filepath.Join("build", "kernel", "Image")
		} else {
			kernelPath = p
		}
	}
	kernel, err := resolveISOArtifact(kernelPath, "installer kernel", "build the installer kernel or pass --kernel")
	if err != nil {
		return isoBuildInput{}, err
	}
	if err := verifyKernelArch(kernel, cfg.Image.Arch); err != nil {
		return isoBuildInput{}, err
	}
	initrd, err := resolveISOArtifact(opts.initrdPath, "installer initrd", "run "+kernelbuilder.HostDriver+" appliance initrd or pass --initrd")
	if err != nil {
		return isoBuildInput{}, err
	}
	grubPath, xorrisoPath, err := resolveISOBuilder(opts.builderPath)
	if err != nil {
		return isoBuildInput{}, err
	}
	grubTarget, _, err := isoGRUBTarget(cfg.Image.Arch)
	if err != nil {
		return isoBuildInput{}, err
	}
	grubModules, err := isoModuleCheckFn(grubPath, grubTarget)
	if err != nil {
		return isoBuildInput{}, err
	}
	mediaID, err := generateISOMediaID()
	if err != nil {
		return isoBuildInput{}, err
	}

	appDir := AppliancePath(dir, name)
	out, err := resolveISOOutput(appDir, imgPath, opts.outputPath)
	if err != nil {
		return isoBuildInput{}, err
	}

	return isoBuildInput{
		appliance:   name,
		arch:        cfg.Image.Arch,
		appDir:      appDir,
		imagePath:   imgPath,
		imageName:   filepath.Base(imgPath),
		imageSHA:    sha,
		mediaID:     mediaID,
		outputPath:  out,
		kernelPath:  kernel,
		initrdPath:  initrd,
		target:      opts.target,
		reformat:    reformatMode,
		grubPath:    grubPath,
		grubModules: grubModules,
		xorrisoPath: xorrisoPath,
	}, nil
}

func validateISOTarget(target string) error {
	if target == "" {
		return nil
	}
	if !isoTargetRe.MatchString(target) {
		return fmt.Errorf("target %q must be a whole disk path such as /dev/sda, /dev/vda, /dev/nvme0n1, or /dev/mmcblk0", target)
	}
	return nil
}

func resolveISOArtifact(path, label, hint string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("%s path is required", label)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", label, err)
	}
	st, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("%s not found at %s; %s", label, path, hint)
	}
	if st.IsDir() {
		return "", fmt.Errorf("%s %s is a directory", label, path)
	}
	return abs, nil
}

// isoKernelCachePath answers the cached installer kernel for arch and profile,
// or "" when the cache holds none. An error means the cache key could not be
// computed, so whether a kernel is cached is unknown.
func isoKernelCachePath(arch, profile string) (string, error) {
	root, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("resolve installer kernel cache source root: %w", err)
	}
	variant, err := kernelCacheVariant(root, arch, profile)
	if err != nil {
		return "", err
	}
	cached := kernelCachePath(defaultKernelVersion, variant)
	if _, err := os.Stat(cached); err == nil {
		return cached, nil
	}
	return "", nil
}

func installerKernelBuildMatches(arch, profile string) bool {
	data, err := os.ReadFile(filepath.Join(kernelInstallerOutputDir, ".variant")) //nolint:gosec // local build metadata
	if err != nil {
		return false
	}
	var tb textbuf.Buffer
	prefix := tb.Str(arch).Byte('-').Str(profile).Byte('-').Str(defaultKernelVersion).Byte('-').String()
	return strings.HasPrefix(strings.TrimSpace(string(data)), prefix)
}

func installerKernelFallbackPath(arch string, profiles []string) string {
	path := filepath.Join("build", "kernel", "Image")
	for _, profile := range profiles {
		if installerKernelBuildMatches(arch, profile) {
			if _, err := os.Stat(path); err == nil {
				return path
			}
			return ""
		}
	}
	return ""
}

// defaultISOKernelPath answers the installer kernel for this host's arch (the
// one arch a kernel build here produces), or "" when none is cached or built,
// and an error when the kernel profile registry cannot be read.
func defaultISOKernelPath() (string, error) {
	profiles, err := registeredKernelProfiles(kernelInstallerConfigDir)
	if err != nil {
		// Not a missing kernel: the advised kernel build reads the same directory.
		return "", fmt.Errorf("%w (run it from the root of the Ze source checkout)", err)
	}
	arch := kernelbuilder.HostArch()
	for _, profile := range profiles {
		p, err := isoKernelCachePath(arch, profile)
		if err != nil {
			return "", err
		}
		if p != "" {
			return p, nil
		}
	}
	return installerKernelFallbackPath(arch, profiles), nil
}

// arm64 Image: magic 0x644d5241 at offset 56 ("ARM\x64" little-endian).
// x86 bzImage: magic 0x53726448 at offset 0x202 ("HdrS" little-endian).
func verifyKernelArch(path, arch string) error {
	f, err := os.Open(path) //nolint:gosec // path already validated
	if err != nil {
		return fmt.Errorf("open kernel: %w", err)
	}
	defer f.Close() //nolint:errcheck // read-only

	var buf [0x206]byte
	if _, err := io.ReadFull(f, buf[:]); err != nil {
		return fmt.Errorf("kernel too small to identify architecture: %w", err)
	}

	arm64Magic := binary.LittleEndian.Uint32(buf[56:60]) == 0x644d5241
	x86Magic := binary.LittleEndian.Uint32(buf[0x202:0x206]) == 0x53726448

	switch arch {
	case archAMD64:
		if !x86Magic {
			if arm64Magic {
				return fmt.Errorf("kernel %s is arm64 but appliance arch is %s; rebuild with: "+kernelbuilder.HostDriver+" appliance kernel --target installer --arch amd64", path, arch)
			}
			return fmt.Errorf("kernel %s does not look like an x86 bzImage", path)
		}
	case archARM64:
		if !arm64Magic {
			if x86Magic {
				return fmt.Errorf("kernel %s is x86 but appliance arch is %s; rebuild with: "+kernelbuilder.HostDriver+" appliance kernel --target installer --arch arm64", path, arch)
			}
			return fmt.Errorf("kernel %s does not look like an arm64 Image", path)
		}
	}
	return nil
}

func resolveISOBuilder(builder string) (grubPath, xorrisoPath string, err error) {
	grubPath, err = resolveISOGRUBBuilder(builder)
	if err != nil {
		return "", "", err
	}
	xorrisoPath, err = resolveExecutable("xorriso")
	if err != nil {
		return "", "", errors.New("xorriso not found; install xorriso to build installer ISOs")
	}
	return grubPath, xorrisoPath, nil
}

// resolveISOGRUBBuilder gives prerequisite checks and builds the same executable
// admission, while leaving their independent xorriso checks to their callers.
func resolveISOGRUBBuilder(builder string) (grubPath string, err error) {
	if builder == "" {
		var firstErr error
		for _, candidate := range []string{grubStandalone, grubStandalone2} {
			grubPath, err = isoLookPathFn(candidate)
			if err == nil {
				break
			}
			if firstErr == nil {
				firstErr = err
			}
		}
		if grubPath == "" {
			if firstErr != nil {
				return "", errors.New("grub-mkstandalone not found; install GRUB EFI tooling or pass --builder")
			}
			return "", errors.New("grub-mkstandalone not found")
		}
		return grubPath, nil
	}
	grubPath, err = resolveExecutable(builder)
	if err != nil {
		return "", opererr.Wrap(err, "cannot use GRUB standalone builder "+builder,
			"the ISO needs an executable GRUB standalone builder and matching EFI modules. Select a complete GRUB installation",
			isoGRUBOverride)
	}
	return grubPath, nil
}

func resolveExecutable(name string) (string, error) {
	if strings.ContainsRune(name, filepath.Separator) {
		abs, err := filepath.Abs(name)
		if err != nil {
			return "", fmt.Errorf("resolve executable: %w", err)
		}
		st, statErr := os.Stat(abs)
		if statErr != nil {
			return "", fmt.Errorf("executable %s not found", name)
		}
		if st.IsDir() || st.Mode()&0o111 == 0 {
			return "", fmt.Errorf("executable %s is not executable", name)
		}
		return abs, nil
	}
	resolved, err := isoLookPathFn(name)
	if err != nil {
		return "", fmt.Errorf("executable %s not found", name)
	}
	return resolved, nil
}

func isoGRUBTarget(arch string) (target, efiBootFile string, err error) {
	switch arch {
	case archAMD64:
		return isoGRUBTargetAMD64, "BOOTX64.EFI", nil
	case archARM64:
		return isoGRUBTargetARM64, "BOOTAA64.EFI", nil
	default:
		return "", "", fmt.Errorf("unsupported appliance ISO architecture %q", arch)
	}
}

func resolveISOOutput(appDir, imgPath, output string) (string, error) {
	if output == "" {
		stem := strings.TrimSuffix(filepath.Base(imgPath), filepath.Ext(imgPath))
		output = filepath.Join(appDir, stem+".iso")
	}
	abs, err := filepath.Abs(output)
	if err != nil {
		return "", fmt.Errorf("resolve output path: %w", err)
	}
	parent := filepath.Dir(abs)
	st, statErr := os.Stat(parent)
	if statErr != nil {
		return "", fmt.Errorf("output directory %s not found", parent)
	}
	if !st.IsDir() {
		return "", fmt.Errorf("output parent %s is not a directory", parent)
	}
	realParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", fmt.Errorf("resolve output directory %s: %w", parent, err)
	}
	realOutput := filepath.Join(realParent, filepath.Base(abs))
	if realOutput == imgPath {
		return "", errors.New("output path must not overwrite the selected image")
	}
	if outInfo, err := os.Stat(abs); err == nil {
		if outInfo.IsDir() {
			return "", fmt.Errorf("output path %s is a directory", abs)
		}
		imgInfo, imgErr := os.Stat(imgPath)
		if imgErr == nil && os.SameFile(outInfo, imgInfo) {
			return "", errors.New("output path must not overwrite the selected image")
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("stat output path %s: %w", abs, err)
	}
	return abs, nil
}

func generateISOMediaID() (string, error) {
	var raw [isoMediaIDBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate ISO media id: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

func allocateISOBuilderOutput(finalPath string) (string, error) {
	tmp, err := os.CreateTemp(filepath.Dir(finalPath), "."+filepath.Base(finalPath)+".tmp-*")
	if err != nil {
		return "", fmt.Errorf("create temporary ISO output: %w", err)
	}
	tmpPath := tmp.Name()
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close temporary ISO output: %w", err)
	}
	if err := os.Remove(tmpPath); err != nil {
		return "", fmt.Errorf("prepare temporary ISO output: %w", err)
	}
	return tmpPath, nil
}

func readRequiredImageChecksum(imgPath string) (string, error) {
	var tb textbuf.Buffer
	checksumPath := tb.Str(imgPath).Str(".sha256").String()
	data, err := os.ReadFile(checksumPath) //nolint:gosec // appliance sidecar
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("checksum sidecar %s is required; run `"+kernelbuilder.HostDriver+" appliance build <name>` to create it", filepath.Base(checksumPath))
		}
		return "", fmt.Errorf("read checksum sidecar: %w", err)
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 || !isSHA256Hex(fields[0]) {
		return "", fmt.Errorf("checksum sidecar %s does not contain a valid SHA-256", filepath.Base(checksumPath))
	}
	return strings.ToLower(fields[0]), nil
}

func isSHA256Hex(s string) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func verifyImageChecksumRequired(f *os.File, imgPath, expectedHex string) error {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("seek image for checksum: %w", err)
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("read image for checksum: %w", err)
	}
	actualHex := hex.EncodeToString(h.Sum(nil))
	if actualHex != expectedHex {
		return fmt.Errorf("checksum mismatch for %s (expected %s..., got %s...)", filepath.Base(imgPath), expectedHex[:12], actualHex[:12])
	}
	return nil
}

func stageISO(input isoBuildInput, img *os.File, staging string) error {
	for _, dir := range []string{
		filepath.Join(staging, "boot", "grub"),
		filepath.Join(staging, "ze-install", "images"),
	} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return fmt.Errorf("create staging directory: %w", err)
		}
	}
	if err := copyFile(input.kernelPath, filepath.Join(staging, "boot", "kernel")); err != nil {
		return err
	}
	if err := copyFile(input.initrdPath, filepath.Join(staging, "boot", "initrd.img.gz")); err != nil {
		return err
	}
	var tb2 textbuf.Buffer
	compressedName := tb2.Str(input.imageName).Str(".gz").String()
	imageDest := filepath.Join(staging, "ze-install", "images", compressedName)
	compressedSHA, err := compressOpenFileGzip(img, imageDest)
	if err != nil {
		return err
	}
	checksumLine := tb2.Reset().Str(compressedSHA).Str("  ").Str(compressedName).Byte('\n').String()
	if err := os.WriteFile(tb2.Reset().Str(imageDest).Str(".sha256").String(), []byte(checksumLine), 0o644); err != nil { //nolint:gosec // checksum metadata
		return fmt.Errorf("write staged checksum: %w", err)
	}
	manifest := isoManifest{
		Appliance:        input.appliance,
		Arch:             input.arch,
		Image:            compressedName,
		ImageSHA256:      input.imageSHA,
		ImageCompression: "gzip",
		Kernel:           "boot/kernel",
		Initrd:           "boot/initrd.img.gz",
		Target:           input.target,
		Reformat:         input.reformat.String(),
		MediaID:          input.mediaID,
		CreatedAt:        time.Now().UTC().Format(time.RFC3339),
	}
	manifestData, err := json.MarshalIndent(&manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal ISO manifest: %w", err)
	}
	manifestData = append(manifestData, '\n')
	if err := os.WriteFile(filepath.Join(staging, "ze-install", "manifest.json"), manifestData, 0o644); err != nil { //nolint:gosec // metadata
		return fmt.Errorf("write ISO manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(staging, "ze-install", "media-id"), []byte(input.mediaID+"\n"), 0o644); err != nil { //nolint:gosec // metadata
		return fmt.Errorf("write ISO media id: %w", err)
	}
	input.imageName = compressedName
	return writeGrubConfig(filepath.Join(staging, "boot", "grub", "grub.cfg"), input)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src) //nolint:gosec // controlled source artifact
	if err != nil {
		return fmt.Errorf("open %s: %w", src, err)
	}
	defer in.Close() //nolint:errcheck // read-only
	return copyOpenFile(in, dst)
}

func copyOpenFile(src *os.File, dst string) error {
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("seek %s: %w", src.Name(), err)
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644) //nolint:gosec // staged artifact
	if err != nil {
		return fmt.Errorf("create %s: %w", dst, err)
	}
	defer out.Close() //nolint:errcheck // close after copy
	if _, err := io.Copy(out, src); err != nil {
		return fmt.Errorf("copy %s: %w", dst, err)
	}
	return nil
}

func compressOpenFileGzip(src *os.File, dst string) (string, error) {
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("seek %s: %w", src.Name(), err)
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644) //nolint:gosec // staged artifact
	if err != nil {
		return "", fmt.Errorf("create %s: %w", dst, err)
	}
	closeOut := true
	defer func() {
		if closeOut {
			_ = out.Close()
		}
	}()
	h := sha256.New()
	w := io.MultiWriter(out, h)
	gz, err := gzip.NewWriterLevel(w, gzip.DefaultCompression)
	if err != nil {
		return "", fmt.Errorf("create gzip writer: %w", err)
	}
	if _, err := io.Copy(gz, src); err != nil {
		return "", fmt.Errorf("compress %s: %w", src.Name(), err)
	}
	if err := gz.Close(); err != nil {
		return "", fmt.Errorf("finalize gzip: %w", err)
	}
	if err := out.Close(); err != nil {
		return "", fmt.Errorf("close %s: %w", dst, err)
	}
	closeOut = false
	return hex.EncodeToString(h.Sum(nil)), nil
}

func writeGrubConfig(path string, input isoBuildInput) error {
	consoleArgs, err := isoKernelConsoleArgs(input.arch)
	if err != nil {
		return err
	}
	var b textbuf.Buffer
	b.Str("set timeout=5\n")
	b.Str("set default=0\n")
	b.Str("search --no-floppy --file /ze-install/media-id --set=root\n")
	b.Str("menuentry 'Install Ze appliance ").Str(input.appliance).Str("' {\n")
	b.Str("    linux /boot/kernel ").Str(consoleArgs)
	b.Str(" ze.source=iso ze.image=").Str(input.imageName)
	b.Str(" ze.media-id=").Str(input.mediaID)
	reformatMode := input.reformat
	if reformatMode == installarg.ModeUnspecified {
		reformatMode = installarg.DefaultISO
	}
	b.Byte(' ').Str(installarg.FormatCmdline(reformatMode))
	if input.target != "" {
		b.Str(" ze.target=").Str(input.target)
	}
	b.Byte('\n')
	b.Str("    initrd /boot/initrd.img.gz\n")
	b.Str("}\n")
	return os.WriteFile(path, b.Bytes(), 0o644) //nolint:gosec // boot config
}

func isoKernelConsoleArgs(arch string) (string, error) {
	switch arch {
	case archAMD64:
		return "console=ttyS0,115200n8 console=tty0", nil
	case archARM64:
		return "console=ttyAMA0,115200n8 console=tty0", nil
	default:
		return "", fmt.Errorf("unsupported appliance ISO architecture %q", arch)
	}
}

func runISOBuilder(call isoBuilderCall) error {
	ctx, cancel := context.WithTimeout(context.Background(), isoBuildTimeout)
	defer cancel()

	cfgPath := filepath.Join(call.StagingDir, "boot", "grub", "grub.cfg")
	efiDir := filepath.Join(call.StagingDir, "EFI", "BOOT")
	if err := os.MkdirAll(efiDir, 0o750); err != nil {
		return fmt.Errorf("create EFI staging: %w", err)
	}
	efiBinaryPath := filepath.Join(efiDir, call.EFIBootFile)
	grubArgs := []string{"--directory", call.GRUBModules, "-O", call.GRUBTarget, "-o", efiBinaryPath, "boot/grub/grub.cfg=" + cfgPath}
	grubCmd := exec.CommandContext(ctx, call.GRUBPath, grubArgs...) //nolint:gosec // controlled argv
	grubCmd.Stdout = os.Stderr
	grubCmd.Stderr = os.Stderr
	if err := grubCmd.Run(); err != nil {
		return isoToolFailed(ctx, "the GRUB EFI builder", call.GRUBPath, grubArgs, err)
	}

	efiImagePath := filepath.Join(efiDir, "efiboot.img")
	if err := createEFIBootImage(efiImagePath, call.EFIBootFile, efiBinaryPath); err != nil {
		return err
	}

	xorrisoArgs := []string{"-as", "mkisofs", "-R", "-J", "-o", call.OutputPath, "-eltorito-alt-boot", "-e", "EFI/BOOT/efiboot.img", "-no-emul-boot", call.StagingDir}
	xorrisoCmd := exec.CommandContext(ctx, call.XorrisoPath, xorrisoArgs...) //nolint:gosec // controlled argv
	xorrisoCmd.Stdout = os.Stderr
	xorrisoCmd.Stderr = os.Stderr
	if err := xorrisoCmd.Run(); err != nil {
		return isoToolFailed(ctx, "xorriso", call.XorrisoPath, xorrisoArgs, err)
	}
	return nil
}

// isoToolFailed names an ISO tool that failed or ran out of isoBuildTimeout,
// with its command line, the tool path and every argument quoted for a shell
// (shellArg) so the line runs as written: exec's own error ("signal: killed",
// "exit status 1") says neither which tool nor what to do. The command reads
// files in the staging directory, which the build removes unless
// --keep-staging keeps it.
func isoToolFailed(ctx context.Context, tool, path string, args []string, err error) error {
	var cmd textbuf.Buffer
	cmd.Str(shellArg(path))
	for _, arg := range args {
		cmd.Byte(' ').Str(shellArg(arg))
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%s did not finish within the %s limit Ze gives the ISO tools (%w); its output above shows how far it got. "+
			"Run "+kernelbuilder.HostDriver+" appliance iso again with --keep-staging, then run the same command by hand with that run's staging directory:\n%s",
			tool, kernelbuilder.LimitWords(isoBuildTimeout), ctx.Err(), cmd.String())
	}
	return fmt.Errorf("%s failed (%w); its output above says why. "+
		"Run "+kernelbuilder.HostDriver+" appliance iso again with --keep-staging, then run the same command by hand with that run's staging directory:\n%s",
		tool, err, cmd.String())
}

func createEFIBootImage(imagePath, efiBootFile, efiBinaryPath string) error {
	out, err := os.OpenFile(imagePath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644) //nolint:gosec // staged artifact
	if err != nil {
		return fmt.Errorf("create EFI boot image: %w", err)
	}
	closeOut := true
	defer func() {
		if closeOut {
			_ = out.Close()
		}
	}()

	fw, err := fat.NewWriter(out)
	if err != nil {
		return fmt.Errorf("create FAT writer: %w", err)
	}
	modTime := time.Now().UTC()
	if err := fw.Mkdir(filepath.Join("EFI", "BOOT"), modTime); err != nil {
		return fmt.Errorf("create EFI boot directories: %w", err)
	}
	entry, err := fw.File(filepath.Join("EFI", "BOOT", efiBootFile), modTime)
	if err != nil {
		return fmt.Errorf("add EFI boot file: %w", err)
	}
	in, err := os.Open(efiBinaryPath) //nolint:gosec // staged artifact
	if err != nil {
		return fmt.Errorf("open EFI binary: %w", err)
	}
	defer in.Close() //nolint:errcheck // read-only
	if _, err := io.Copy(entry, in); err != nil {
		return fmt.Errorf("write EFI boot file: %w", err)
	}
	if err := fw.Flush(); err != nil {
		return fmt.Errorf("finalize EFI boot image: %w", err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("close EFI boot image: %w", err)
	}
	closeOut = false

	img, err := os.Open(imagePath) //nolint:gosec // staged artifact
	if err != nil {
		return fmt.Errorf("reopen EFI boot image: %w", err)
	}
	defer img.Close() //nolint:errcheck // read-only
	rd, err := fat.NewReader(img)
	if err != nil {
		return fmt.Errorf("verify EFI boot image: %w", err)
	}
	var tbEfi textbuf.Buffer
	if _, _, err := rd.Extents(tbEfi.Byte('/').Str(filepath.ToSlash(filepath.Join("EFI", "BOOT", efiBootFile))).String()); err != nil {
		return fmt.Errorf("verify EFI boot file in image: %w", err)
	}
	return nil
}
