// Design: docs/architecture/vpp-direct-start.md -- VPP's request to the memory load, and what each refusal tells the operator.
// Related: startcommand.go -- loads VPP and becomes it
// Related: bundle.go -- where VPP comes from
package vpp

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

const (
	memoryRefusedFix = "ze show diagnostic " + doctorVPPMemoryRefusedCode
	// vppMemoryName is the name of the loader's memory file. Linux shows it as the
	// running program: /proc/<pid>/exe reads "/memfd:vpp (deleted)".
	vppMemoryName = "vpp"

	bytesPerMegabyte = 1_000_000
)

// memoryProgram is VPP, loaded into memory and checked. Its maker MUST call
// Become or Close.
type memoryProgram interface {
	Size() (files int, bytes int64)
	Become(environ []string, args ...string) error
	Close() error
}

var (
	checkMemoryStartFn = programbundle.CheckMemoryStart
	loadMemoryFn       = func(request programbundle.MemoryRequest) (memoryProgram, error) {
		program, err := programbundle.LoadMemory(request)
		if err != nil {
			return nil, err
		}
		return program, nil
	}
	dpkgListPath = "/var/lib/dpkg/info/ze.list"
)

// memoryRequest asks for bundle and the wanted files of it. archive is read only
// by the load itself.
func memoryRequest(bundle vppBundle, files []string, archive []byte) programbundle.MemoryRequest {
	return programbundle.MemoryRequest{
		Manifest:   bundle.manifest,
		Archive:    bytes.NewReader(archive),
		Modules:    files,
		LoaderName: vppMemoryName,
		Library:    compiledMemoryLibrary(),
	}
}

// checkMemoryStart asks the kernel whether it lets VPP start from memory. It
// answers nil for a VPP that starts from files. Every error is a
// *bundleRefusalError.
func checkMemoryStart(bundle vppBundle, settings *VPPSettings) error {
	if !bundle.fromMemory() {
		return nil
	}
	err := checkMemoryStartFn()
	if err == nil {
		return nil
	}
	choice, choiceErr := startupChoiceOf(settings)
	if choiceErr != nil {
		return memoryStartRefusal(errors.Join(err, choiceErr), bundle, startupChoice{cards: true})
	}
	return memoryStartRefusal(err, bundle, choice)
}

// archAMD64 is the GOARCH of a PC or server processor.
const archAMD64 = "amd64"

// checkVPPMemoryStartForCommit refuses a commit that enables VPP on a host that
// does not let VPP start from memory. Where VPP comes from is no question of the
// commit check: a ze without VPP is refused when the commit is applied.
func checkVPPMemoryStartForCommit(settings *VPPSettings) error {
	bundle, err := resolveVPPSource()
	// refuse-by-default: guards liveVPPConfigVerifyHandler -- a missing or damaged VPP is refused when the commit is applied, with its own code
	if err != nil {
		return nil //nolint:nilerr // the comment above says who refuses it
	}
	err = checkMemoryStart(bundle, settings)
	if refusal, ok := errors.AsType[*bundleRefusalError](err); ok {
		return opererr.New(refusal.Message, refusal.reason(), refusal.Fix)
	}
	return err
}

// memoryStartRefusal gives an error of the shared memory load its doctor code, its
// words and its fix. It is the one place that does, for the daemon, the start
// command, the doctor and the commit check.
func memoryStartRefusal(err error, bundle vppBundle, choice startupChoice) *bundleRefusalError {
	switch {
	case errors.Is(err, programbundle.ErrMemoryForbidden):
		return &bundleRefusalError{
			Code:    doctorVPPMemoryRefusedCode,
			Message: "VPP cannot start: this host does not let programs run from memory",
			Why:     "vm.memfd_noexec is 2, and Ze runs VPP from memory, not from a folder",
			Fix:     "sudo sysctl -w vm.memfd_noexec=1",
		}
	case errors.Is(err, programbundle.ErrMemoryPolicy):
		return &bundleRefusalError{
			Code:    doctorVPPMemoryRefusedCode,
			Message: "VPP cannot start: a security policy of this host does not let programs run from memory",
			Why:     "Ze runs VPP from memory, not from a folder, and a policy such as one of SELinux or AppArmor refused it (" + err.Error() + ")",
			Fix:     "sudo ausearch -m avc -ts recent",
		}
	case errors.Is(err, programbundle.ErrMemoryUnsupported):
		return &bundleRefusalError{
			Code:    doctorVPPMemoryRefusedCode,
			Message: "VPP cannot start: this kernel cannot make a memory file that holds a program",
			Why:     "Ze runs VPP from memory, not from a folder (" + err.Error() + ")",
			Fix:     processReportFix,
		}
	case errors.Is(err, programbundle.ErrMemoryShort):
		return memoryShortRefusal(bundle, choice)
	case errors.Is(err, programbundle.ErrBundleAltered):
		return &bundleRefusalError{
			Code:    doctorVPPBundleDamagedCode,
			Message: "VPP cannot start: the VPP inside this ze is damaged",
			Why:     err.Error(),
			Fix:     reinstallZeCommand(),
		}
	case errors.Is(err, programbundle.ErrBundleLacksFile):
		return &bundleRefusalError{
			Code:    doctorVPPBundleMismatchCode,
			Message: "VPP cannot start: its bundle lacks a file that VPP was told to load, or a library that such a file needs",
			Why:     err.Error(),
			Fix:     bundleMismatchFix,
		}
	}
	return &bundleRefusalError{
		Code:    doctorVPPMemoryRefusedCode,
		Message: "VPP cannot start from memory",
		Why:     err.Error(),
		Fix:     memoryRefusedFix,
	}
}

// memoryShortRefusal says how much memory VPP needs at most, and how to need less.
func memoryShortRefusal(bundle vppBundle, choice startupChoice) *bundleRefusalError {
	refusal := &bundleRefusalError{
		Code:    doctorVPPMemoryShortCode,
		Message: "VPP cannot start: the host has no memory left for VPP's files",
	}
	var why textbuf.Buffer
	if need, ok := memoryNeed(bundle, choice); ok {
		why.Str("They need up to ").Int(megabytesUp(need)).Str(" MB. ")
	}
	if choice.usesDPDK() && !choice.cards {
		why.Str("Free memory, or stop loading DPDK, which no configured card uses")
		if saved := bundleFileBytes(bundle, path.Join(vppPluginDir, pluginDPDK)); saved > 0 {
			why.Str(": that saves ").Int(int64(math.Round(float64(saved) / bytesPerMegabyte))).Str(" MB")
		}
		refusal.Why, refusal.Fix = why.String(), "set vpp plugins dpdk false"
		return refusal
	}
	refusal.Fix = "free -m"
	why.Str("Free memory")
	if vppUsesSystemdUnit() {
		if unit, err := resolveVPPUnitName(); err == nil {
			why.Str(", or raise the memory limit of the service")
			refusal.Fix = "systemctl show --property=MemoryMax " + unit
		}
	}
	refusal.Why = why.String()
	return refusal
}

// memoryNeed answers how many bytes the load holds at most, and false when the
// request itself is refused: the load then says why, and no figure is invented.
func memoryNeed(bundle vppBundle, choice startupChoice) (int64, bool) {
	_, files, err := bundle.modules(choice.plugins)
	if err != nil {
		return 0, false
	}
	need, err := memoryRequest(bundle, files, nil).NeedBytes()
	if err != nil {
		return 0, false
	}
	return need, true
}

func megabytesUp(size int64) int64 { return (size + bytesPerMegabyte - 1) / bytesPerMegabyte }

func bundleFileBytes(bundle vppBundle, name string) int64 {
	for _, file := range bundle.manifest.Files {
		if file.Path == name {
			return file.Size
		}
	}
	return 0
}

// reinstallZeCommand answers the command that puts a whole ze in place of a
// damaged one, for the way this ze was installed. The operator downloads the file
// that it names. A ze that is in no release folder gets the explanation instead.
func reinstallZeCommand() string {
	exe, err := vppExecutableFn()
	if err != nil {
		return bundleDoctorFixCommand
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return bundleDoctorFixCommand
	}
	prefix, release, ok := installlayout.PrefixFromBinary(resolved)
	if !ok {
		return bundleDoctorFixCommand
	}
	if !version.IsValidRelease(release) {
		return bundleDoctorFixCommand
	}
	if prefix != "/usr" {
		return "sudo ze install release ze_" + release + "_linux_" + runtime.GOARCH + ".tar.gz"
	}
	if _, err := os.Stat(dpkgListPath); err == nil {
		return "sudo apt install --reinstall ./ze_" + release + "_" + runtime.GOARCH + ".deb"
	}
	arch := map[string]string{archAMD64: "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	return "sudo dnf reinstall ./ze-" + release + "-1." + arch + ".rpm"
}
