// Design: docs/architecture/core-design.md -- putting a tool on the machine
//
// install.go contains one route per tool and vendors the Go dependencies at
// the end of an install run.
//
// USE ONE Installer PER RUN instead of package-level state. The replaced shell
// version kept a global apt-updated flag. That flag describes one run, but all
// runs shared it. A test that installed a tool left the flag set for the next
// test.

package setup

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/appliance/instance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/vendorpatch"
)

// detectPackageManager returns the package manager that this host uses to
// install system packages.
//
// SELECT IT BY PLATFORM, not by the contents of PATH. macOS uses Homebrew, and
// Linux uses apt. An earlier version checked only PATH and selected brew first
// on every platform. Thus, a Linux box with Linuxbrew installed system packages
// through it instead of apt. This silently changed which package manager owned
// the machine.
//
// ManagerNone means that neither route exists. This is not a failure of this
// tool. The platform is not supported for installation, so the caller gives
// the manual list.
func (s *Setup) detectPackageManager() PackageManager {
	switch s.goos() {
	case osDarwin:
		if s.Shell.Present(brewBin) {
			return ManagerBrew
		}
	case osLinux:
		if s.Shell.Present(aptBin) {
			return ManagerApt
		}
	}
	return ManagerNone
}

// cgoOff builds a pure Go tool: no C compiler is needed on the machine.
const cgoOff = "CGO_ENABLED=0"

// The two system package managers, and the subcommand every install route
// takes.
const (
	brewBin           = "brew"
	aptBin            = "apt-get"
	installSubcommand = installVerb
)

// vendorFlag makes the go command build a pinned tool from the root vendor
// tree, so the build never reaches the network.
const vendorFlag = "-mod=vendor"

// Installer puts tools on the machine and records what it did during the
// current run.
//
// Manager is the system package manager. The `go install` and pipx routes do
// not use it and operate on either platform.
type Installer struct {
	Manager PackageManager

	setup      *Setup
	report     *Report
	aptUpdated bool
}

// NewInstaller builds the installer one run uses.
func (s *Setup) NewInstaller(manager PackageManager, report *Report) *Installer {
	return &Installer{Manager: manager, setup: s, report: report}
}

// Install puts tool on the machine by whichever route it declares, and answers
// whether that worked.
//
// Go-installed tools take precedence over the system package manager.
func (i *Installer) Install(tool Tool) bool {
	if tool.GoInstall != "" {
		return i.goInstall(tool, tool.GoInstall)
	}

	name := tool.packageFor(i.Manager)
	if name == "" {
		if tool.Note != "" {
			var tb textbuf.Buffer
			i.report.Note(tb.Str("  SKIP ").Str(tool.Name).Str(": ").Str(tool.Note).String())
		}
		return false
	}

	if i.Manager == ManagerBrew {
		return i.brewInstall(tool, name)
	}
	return i.aptInstall(tool, name)
}

// skip records that a route exists on paper and not on this machine yet.
func (i *Installer) skip(tool Tool, why string) bool {
	var tb textbuf.Buffer
	i.report.Note(tb.Str("  SKIP ").Str(tool.Name).Str(": ").Str(why).String())
	return false
}

// fail records a command that ran and did not work.
func (i *Installer) fail(tool Tool, result Result) bool {
	var tb textbuf.Buffer
	i.report.Note(tb.Str("  FAIL ").Str(tool.Name).Str(": ").Str(result.complaint()).String())
	return false
}

// goInstall builds and installs a Go tool. A row that declares Vendored
// (golangci-lint, gopls, govulncheck, staticcheck) is built from the root
// vendor tree; a versioned standalone tool retains its explicit module target.
func (i *Installer) goInstall(tool Tool, target string) bool {
	if !i.setup.Shell.Present(toolGo) {
		return i.skip(tool, "go not available yet")
	}
	argv := []string{toolGo, installSubcommand, target}
	dir := i.setup.Root
	if tool.Vendored {
		argv = []string{toolGo, installSubcommand, vendorFlag, target}
	}
	var tb textbuf.Buffer
	i.report.Note(tb.Str("  "+cgoOff+" ").Join(argv, " ").String())
	result := i.setup.Shell.Run(Cmd{
		Argv: argv,
		Dir:  dir,
		Env:  append(os.Environ(), cgoOff),
	})
	if !result.OK() {
		return i.fail(tool, result)
	}
	return true
}

// brewInstall installs one Homebrew formula.
func (i *Installer) brewInstall(tool Tool, name string) bool {
	var tb textbuf.Buffer
	i.report.Note(tb.Str("  brew install ").Str(name).String())

	result := i.setup.Shell.Run(Cmd{Argv: []string{brewBin, installSubcommand, name}})
	if !result.OK() {
		return i.fail(tool, result)
	}
	return true
}

// aptInstall installs one Debian package, or names the command when root is out
// of reach.
//
// DEBIAN_FRONTEND=noninteractive rides in the argv rather than in the
// environment because sudo resets it (env_reset is the sudoers default), so an
// exported value does not reach apt-get. Without it a package carrying a
// debconf prompt stops the run dead.
func (i *Installer) aptInstall(tool Tool, name string) bool {
	// The recorded line must be usable on the box that printed it. Some root
	// containers do not contain sudo. If the line names sudo, the reader receives
	// a command that cannot run in those containers.
	mode := i.setup.Shell.Privilege()
	var tb textbuf.Buffer
	manual := tb.Str(mode.Prefix()).Str("apt-get install -y ").Str(name).String()

	if mode == PrivilegeNone {
		var line textbuf.Buffer
		i.report.Note(line.Str("  Run: ").Str(manual).String())
		return false
	}

	i.aptUpdate()

	ok, detail := i.setup.Shell.runPrivileged(i.report,
		[]string{envBin, "DEBIAN_FRONTEND=noninteractive", aptBin, installSubcommand, "-y", name}, nil, "")
	if !ok {
		var why textbuf.Buffer
		i.report.Note(why.Str("  FAIL ").Str(tool.Name).Str(": ").Str(detail).String())
		var line textbuf.Buffer
		i.report.Note(line.Str("  Run: ").Str(manual).String())
		return false
	}
	return true
}

// aptUpdate refreshes the package lists once per run before the first install.
//
// Container images can contain no package lists. An install with an empty list
// fails with "Unable to locate package <x>". This message suggests an incorrect
// package name instead of a missing index. An update for each tool would use
// approximately 20 seconds of network time, although the index does not change
// during one run.
//
// Make one attempt, whether it succeeds or fails. A stale index can still
// install most packages. Repeating the same failed update before each tool only
// adds more failed operations.
func (i *Installer) aptUpdate() {
	if i.aptUpdated {
		return
	}
	i.aptUpdated = true
	if ok, detail := i.setup.Shell.runPrivileged(i.report, []string{aptBin, updateSubcommand}, nil, ""); !ok {
		var tb textbuf.Buffer
		i.report.Note(tb.Str("  WARN apt-get update: ").Str(detail).String())
	}
}

// vendorGoDeps validates a replacement vendor tree before publishing it, then
// populates the offline gokrazy module cache. A refusal preserves live vendor/.
func (s *Setup) vendorGoDeps(report *Report) (succeeded bool) {
	if !s.Shell.Present(toolGo) {
		report.Note("  SKIP vendoring: go not available")
		return false
	}
	stage, err := os.MkdirTemp(s.Root, ".le-vendor-")
	if err != nil {
		report.Note("  FAIL create vendor staging directory: " + err.Error())
		return false
	}
	keepStage := false
	defer func() {
		if keepStage {
			report.Note("  Preserved vendor publication evidence: " + stage)
			return
		}
		if err := os.RemoveAll(stage); err != nil {
			report.Note("  FAIL remove owned vendor staging directory: " + err.Error())
			succeeded = false
		}
	}()
	report.Note("  go mod tidy && go mod vendor -o " + filepath.Join(stage, "vendor"))
	for _, argv := range [][]string{
		{toolGo, goModSubcommand, "tidy"},
		{toolGo, goModSubcommand, "vendor", "-o", filepath.Join(stage, "vendor")},
	} {
		result := s.Shell.Run(Cmd{Argv: argv, Dir: s.Root})
		if !result.OK() {
			var tb textbuf.Buffer
			report.Note(tb.Str("  FAIL ").Join(argv, " ").Str(": ").Str(result.complaint()).String())
			return false
		}
	}
	if !s.applyVendorPatches(report, stage) {
		return false
	}
	replacement := patchedVendor{root: s.Root, stage: stage}
	// This caller MUST retain stage on a publication error: it may contain
	// the original tree if restoring it also failed.
	if err := publishVendor(replacement); err != nil {
		keepStage = true
		report.Note("  FAIL publish patched vendor tree: " + err.Error())
		return false
	}
	return s.downloadApplianceDeps(report)
}

// applyVendorPatches applies every patch of the vendorpatch set, the
// patches/ directory read once. Each patch's review stamp is checked first,
// before the already-applied probe: an applied patch with a stale stamp is
// still a patch nobody reviewed against the vendored version.
func (s *Setup) applyVendorPatches(report *Report, vendorRoot string) bool {
	paths, err := vendorpatch.Patches(s.Root)
	if err != nil {
		report.Note("  FAIL " + err.Error())
		return false
	}
	vendored, err := vendorpatch.Vendored(vendorRoot)
	if err != nil {
		var tb textbuf.Buffer
		report.Note(tb.Str("  FAIL read vendored module versions for patches ").Join(paths, ", ").Str(": ").Err(err).String())
		return false
	}
	directory, err := filepath.Rel(s.Root, vendorRoot)
	if err != nil {
		report.Note("  FAIL locate staged vendor tree: " + err.Error())
		return false
	}
	for _, relative := range paths {
		if err := vendorpatch.CheckStamp(s.Root, relative, vendored); err != nil {
			report.Note("  FAIL " + err.Error())
			return false
		}
		if !s.Shell.Present(toolGit) {
			report.Note("  FAIL apply vendor patch " + relative + ": git not available")
			return false
		}
		reverse := s.Shell.Run(Cmd{Argv: vendorPatchArgv(directory, "--reverse", "--check", relative), Dir: s.Root})
		if reverse.OK() {
			report.Note("  vendor patch already applied: " + relative)
			continue
		}
		check := s.Shell.Run(Cmd{Argv: vendorPatchArgv(directory, "--check", relative), Dir: s.Root})
		if !check.OK() {
			report.Note("  FAIL check vendor patch " + relative + ": " + check.complaint())
			return false
		}
		apply := s.Shell.Run(Cmd{Argv: vendorPatchArgv(directory, relative), Dir: s.Root})
		if !apply.OK() {
			report.Note("  FAIL apply vendor patch " + relative + ": " + apply.complaint())
			return false
		}
		report.Note("  applied vendor patch: " + relative)
	}
	return true
}

// downloadApplianceDeps fills third_party/gokrazy/modcache with the module downloads every
// gokrazy instance's builddir requires. An image build runs with GOPROXY=off
// over that cache (SetGokGoEnv), and git holds only the module source there,
// so an instance whose modules were never downloaded fails its build with
// "module lookup disabled by GOPROXY=off". Every deploy/appliance/<instance>/builddir is
// walked, the appliance's and the docker host's alike, so no instance depends
// on another having been built first.
func (s *Setup) downloadApplianceDeps(report *Report) bool {
	builddirs, err := filepath.Glob(filepath.Join(s.Root, "deploy", "appliance", "*", "builddir"))
	// refuse-by-default: guards FillApplianceModules -- false is this step's failure, and the report carries the error
	if err != nil {
		report.Note("  FAIL discover gokrazy instances: " + err.Error())
		return false
	}
	cache := filepath.Join(s.Root, "third_party", "gokrazy", "modcache")
	environment := applianceDownloadEnvironment(cache)
	for _, builddir := range builddirs {
		if !s.downloadInstanceDeps(report, builddir, environment) {
			return false
		}
	}
	return true
}

// downloadInstanceDeps runs `go mod download all` in every module of one
// instance's builddir.
func (s *Setup) downloadInstanceDeps(report *Report, builddir string, environment []string) bool {
	var modules []string
	err := filepath.WalkDir(builddir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() && entry.Name() == "go.mod" {
			modules = append(modules, filepath.Dir(path))
		}
		return nil
	})
	if err != nil {
		report.Note("  FAIL discover the modules of " + builddir + ": " + err.Error())
		return false
	}
	// The kernel module requires ze's runtime kernel, which each image build
	// assembles and replaces in; nothing of it exists to download, and its path
	// is reserved so a download could only fail.
	kernel := filepath.Join(builddir, filepath.FromSlash(instance.KernelModule))
	for _, module := range modules {
		if module == kernel {
			continue
		}
		argv := []string{toolGo, goModSubcommand, "download", "all"}
		report.Note("  " + module + ": go mod download all")
		result := s.Shell.Run(Cmd{Argv: argv, Dir: module, Env: environment})
		if !result.OK() {
			report.Note("  FAIL " + module + ": " + result.complaint())
			return false
		}
	}
	return true
}

// FillApplianceModules is `le setup appliance-modules`: the module-cache fill
// `setup install` ends with, on its own, for a machine (a CI runner) that
// builds a gokrazy image and installs nothing else.
func (s *Setup) FillApplianceModules() (*Report, int) {
	s.prepare()
	report := &Report{}
	if !s.downloadApplianceDeps(report) {
		return report, 1
	}
	return report, 0
}

func applianceDownloadEnvironment(cache string) []string {
	environment := make([]string, 0, len(os.Environ())+2)
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "GOMODCACHE=") || strings.HasPrefix(entry, "GOFLAGS=") {
			continue
		}
		environment = append(environment, entry)
	}
	return append(environment, "GOMODCACHE="+cache, "GOFLAGS=-modcacherw")
}
