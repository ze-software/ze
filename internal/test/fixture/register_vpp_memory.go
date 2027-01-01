// Design: docs/architecture/vpp-direct-start.md -- the start of VPP from memory, driven through ze with a stub bundle.
// Related: register_vpp_bundle.go -- the fixtures for VPP from files, whose helpers this uses.
// Related: vpp_stub_bundle_helper.go -- the plugin names and the manifest writer.
// Detail: vpp_memory_pidns_linux.go -- the pid namespace that holds vm.memfd_noexec.

package fixture

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// vppMemoryOrigin is what Linux shows for the memory file of bin/vpp.
	vppMemoryOrigin = "/memfd:bin/vpp (deleted)"
	// vppMemoryRoot is the folder name that means "VPP from memory" in startup.conf.
	vppMemoryRoot = "/ze-memory/"

	vppCodeMemoryRefused = "doctor-vpp-memory-refused"
	vppCodeMemoryShort   = "doctor-vpp-memory-short"
	vppCodeModuleMissing = "doctor-vpp-module-missing"

	vppMemoryHiddenEngine = "native"
)

var (
	vppMemoryEngines = []string{"ipsecmb", vppMemoryHiddenEngine, "openssl"}
	vppMemoryDrivers = []string{"atlantic", "iavf", "ige"}
)

func init() {
	Register("vpp/bundle-memory-start", vppMemoryStartDriver)
	Register("vpp/bundle-memory-damaged", vppMemoryDamagedDriver)
	Register("vpp/bundle-memory-forbidden", vppMemoryForbiddenDriver)
	Register("vpp/bundle-memory-short", vppMemoryShortDriver)
	Register("vpp/bundle-module-missing", vppModuleMissingDriver)
}

// vppMemoryRig is a ze that carries a stub VPP, alone in a release folder.
type vppMemoryRig struct {
	*vppBundleFixturePaths
	release string
	starts  string
	env     []string
}

// vppMemoryStart is one start of the stub, as its entry file recorded it.
type vppMemoryStart struct {
	pid    int
	origin string
}

// newVPPMemoryRig writes the stub bundle that ze carries. ZE_FOLDER stays unset,
// because it means VPP from files. ze then looks for VPP beside its own program,
// so the program gets a folder of its own: beside the ze of the suite, an
// unpacked VPP would reach other tests.
//
// The caller MUST remove rig.root.
func newVPPMemoryRig(prefix string, stubArgs ...string) (*vppMemoryRig, error) {
	paths, err := newVPPBundleFixturePaths(prefix)
	if err != nil {
		return nil, err
	}
	rig := &vppMemoryRig{
		vppBundleFixturePaths: paths,
		release:               filepath.Join(paths.root, "release"),
		starts:                filepath.Join(paths.root, "stub-starts"),
	}
	if err := rig.fill(stubArgs); err != nil {
		return nil, errors.Join(err, os.RemoveAll(paths.root))
	}
	return rig, nil
}

func (r *vppMemoryRig) fill(stubArgs []string) error {
	if err := r.placeZe(); err != nil {
		return err
	}
	if err := r.writeBundle(stubArgs); err != nil {
		return err
	}
	r.env = slices.DeleteFunc(r.vppBundleFixturePaths.env(true), func(variable string) bool {
		return strings.HasPrefix(variable, vppEnvZeFolder+"=")
	})
	return nil
}

// placeZe puts the ze under test alone in the release folder, and that folder
// first in PATH, so every "ze" of this fixture is that file.
func (r *vppMemoryRig) placeZe() error {
	found, err := exec.LookPath("ze")
	if err != nil {
		return fmt.Errorf("find the ze under test: %w", err)
	}
	source, err := filepath.EvalSymlinks(found)
	if err != nil {
		return fmt.Errorf("find the file of the ze under test: %w", err)
	}
	if source, err = filepath.Abs(source); err != nil {
		return err
	}
	if err := os.MkdirAll(r.release, 0o750); err != nil {
		return err
	}
	target := filepath.Join(r.release, "ze")
	if err := os.Link(source, target); err != nil {
		// Another file system, or a host that protects links: a copy is the same program.
		if err := copyVPPMemoryProgram(source, target); err != nil {
			return fmt.Errorf("place ze in its release folder: %w", err)
		}
	}
	return os.Setenv("PATH", r.release+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func copyVPPMemoryProgram(source, target string) (failure error) {
	from, err := os.Open(source) //nolint:gosec // G304: the ze under test, found on PATH
	if err != nil {
		return err
	}
	defer from.Close() //nolint:errcheck // read only

	to, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700) //nolint:gosec // G302: ze has to be executable
	if err != nil {
		return err
	}
	defer func() { failure = errors.Join(failure, to.Close()) }()
	_, err = io.Copy(to, from)
	return err
}

// writeBundle writes the manifest and the archive that ze reads as the VPP it
// carries. The program is a file with no loader, so ze starts it from one memory
// file and needs no interception library.
func (r *vppMemoryRig) writeBundle(stubArgs []string) error {
	entry, err := r.stubEntry(stubArgs)
	if err != nil {
		return err
	}
	files := vppStubBundleFiles(entry, vppMemoryEngines, vppMemoryDrivers)
	manifestJSON, err := buildVPPStubBundleManifest(vppcomp.PinnedBundleIdentity(), files)
	if err != nil {
		return err
	}
	archive, err := vppMemoryArchive(manifestJSON, files)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(r.embedDir, programbundle.ManifestFileName), manifestJSON, 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(r.embedDir, "vpp-bundle.tar.zst"), archive, 0o600)
}

// vppMemoryArchive answers a plain tar. ze tells it from a compressed one by the
// first bytes.
func vppMemoryArchive(manifestJSON []byte, files map[string][]byte) ([]byte, error) {
	files = maps.Clone(files)
	files[programbundle.ManifestFileName] = manifestJSON
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		mode := int64(0o600)
		if name == vppBundleStubEntryRel {
			mode = 0o700
		}
		header := &tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: mode, Size: int64(len(files[name]))}
		if err := writer.WriteHeader(header); err != nil {
			return nil, err
		}
		if _, err := writer.Write(files[name]); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return archive.Bytes(), nil
}

// stubEntry answers the file bin/vpp of the bundle. It records its PID and the
// file it was started from, and then becomes the VPP stub, with that PID.
//
// A program that starts from memory gets /proc/self/fd/<n> as its own path. Its
// PID stands in place of "self" here, because readlink is another process.
func (r *vppMemoryRig) stubEntry(stubArgs []string) ([]byte, error) {
	le, err := exec.LookPath("le")
	if err != nil {
		return nil, fmt.Errorf("find le for the VPP stub: %w", err)
	}
	if le, err = filepath.Abs(le); err != nil {
		return nil, err
	}
	var text textbuf.Buffer
	text.Str("#!/bin/sh\n").
		Str("origin=$0\n").
		Str("case \"$0\" in\n").
		Str("/proc/self/fd/*) origin=$(readlink \"/proc/$$/fd/${0##*/}\") ;;\n").
		Str("esac\n").
		Str("printf '%s %s\\n' \"$$\" \"$origin\" >> ").Str(shellSingleQuote(r.starts)).Byte('\n').
		Str("rm -f ").Str(shellSingleQuote(r.apiSock)).Byte(' ').Str(shellSingleQuote(r.statsSock)).Byte('\n').
		Str("exec ").Str(shellSingleQuote(le)).Str(" test vpp stub --deadline 60 -v").
		Str(" --socket ").Str(shellSingleQuote(r.apiSock)).
		Str(" --stats-socket ").Str(shellSingleQuote(r.statsSock)).
		Str(" --log ").Str(shellSingleQuote(r.stubLog)).
		Str(vppStubModuleArgs(vppMemoryEngines, vppMemoryDrivers))
	for _, arg := range stubArgs {
		text.Byte(' ').Str(shellSingleQuote(arg))
	}
	text.Byte('\n')
	return []byte(text.String()), nil
}

func (r *vppMemoryRig) config(enabled bool) string {
	return vppBundleConfigText(enabled, r.apiSock, r.statsSock, "")
}

// readStarts answers each start of the stub, the first one first.
func (r *vppMemoryRig) readStarts() ([]vppMemoryStart, error) {
	data, err := os.ReadFile(r.starts)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var starts []vppMemoryStart
	for line := range strings.Lines(string(data)) {
		pidText, origin, found := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		pid, err := strconv.Atoi(pidText)
		if err != nil {
			return nil, fmt.Errorf("the stub recorded the start %q, which has no PID: %w", line, err)
		}
		if !found {
			return nil, fmt.Errorf("the stub recorded the start %q, which names no file", line)
		}
		starts = append(starts, vppMemoryStart{pid: pid, origin: origin})
	}
	return starts, nil
}

// checkNoStart reports a VPP that was started although ze had to refuse.
func (r *vppMemoryRig) checkNoStart() error {
	starts, err := r.readStarts()
	if err != nil {
		return err
	}
	if len(starts) != 0 {
		return fmt.Errorf("VPP was started from %s, and ze had to refuse the start", starts[0].origin)
	}
	return nil
}

// checkMemoryStart reports a running VPP that did not come from memory.
func (r *vppMemoryRig) checkMemoryStart() error {
	starts, err := r.readStarts()
	if err != nil {
		return err
	}
	if len(starts) == 0 {
		return errors.New("VPP answers, and its entry file recorded no start")
	}
	last := starts[len(starts)-1]
	if last.origin != vppMemoryOrigin {
		return fmt.Errorf("VPP was started from %s, want the memory file %s", last.origin, vppMemoryOrigin)
	}
	data, err := os.ReadFile(filepath.Join(r.runDir, "start-record"))
	if err != nil {
		return fmt.Errorf("the start command left no start record: %w", err)
	}
	var record vppcomp.StartRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return fmt.Errorf("decode the start record: %w", err)
	}
	if record.PID != last.pid {
		return fmt.Errorf("the start record names PID %d, and VPP has PID %d: the start command did not become VPP", record.PID, last.pid)
	}
	return r.checkReleaseFolder()
}

// checkReleaseFolder reports anything that ze wrote beside its own program.
func (r *vppMemoryRig) checkReleaseFolder() error {
	entries, err := os.ReadDir(r.release)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, []string{"ze"}) {
		return fmt.Errorf("the release folder holds %q, want ze alone", names)
	}
	return nil
}

// checkDoctor runs `ze doctor config` and wants code, with every text of
// message in its message and fix in its fix.
func (r *vppMemoryRig) checkDoctor(ctx context.Context, code, fix string, message ...string) error {
	diags, raw, err := runVPPBundleDoctorConfig(ctx, r.confPath, r.env)
	if err != nil {
		return err
	}
	found, ok := findDiagnosticByCode(diags, code)
	if !ok {
		return fmt.Errorf("ze doctor did not report %s:\n%s", code, raw)
	}
	gotMessage, _ := found["message"].(string)
	for _, want := range message {
		if !strings.Contains(gotMessage, want) {
			return fmt.Errorf("the message of %s is %q, want %q in it", code, gotMessage, want)
		}
	}
	gotFix, _ := found["fix"].(string)
	if !strings.Contains(gotFix, fix) {
		return fmt.Errorf("the fix of %s is %q, want %q in it", code, gotFix, fix)
	}
	return nil
}

// checkDoctorQuiet wants no report about how VPP is started.
func (r *vppMemoryRig) checkDoctorQuiet(ctx context.Context) error {
	diags, raw, err := runVPPBundleDoctorConfig(ctx, r.confPath, r.env)
	if err != nil {
		return err
	}
	for _, code := range []string{
		vppBundleCodeMissing, vppBundleCodeMismatch, vppBundleCodeDamaged,
		vppCodeMemoryRefused, vppCodeMemoryShort, vppCodeModuleMissing,
	} {
		if _, found := findDiagnosticByCode(diags, code); found {
			return fmt.Errorf("ze doctor reports %s about a VPP that runs:\n%s", code, raw)
		}
	}
	return nil
}

func vppMemoryWait(ctx context.Context, predicate func() bool) bool {
	const delay = 100 * time.Millisecond
	return Poll(ctx, WaitAttempts(30, delay, 150), delay, predicate)
}

func vppMemoryStartDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/bundle-memory-start takes no arguments")
	}
	rig, err := newVPPMemoryRig("vpp-mstart-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(rig.root) //nolint:errcheck // fixture cleanup

	ze, err := startVPPBundleZe(ctx, rig.confPath, rig.config(true), rig.env)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)
	if err := vppWaitConnected(ctx, ze, rig.stubLog); err != nil {
		return err
	}
	if err := rig.checkMemoryStart(); err != nil {
		return err
	}
	conf, err := os.ReadFile(filepath.Join(rig.runDir, "startup.conf"))
	if err != nil {
		return err
	}
	if want := "path " + vppMemoryRoot + vppStubPluginDir; !strings.Contains(string(conf), want) {
		return fmt.Errorf("startup.conf does not hold %q:\n%s", want, conf)
	}

	// ze stores the result of its check before it uses VPP, so the file is the
	// state that says this VPP was accepted.
	resultPath := filepath.Join(rig.runDir, "start-check")
	var result []byte
	var resultErr error
	vppMemoryWait(ctx, func() bool {
		result, resultErr = os.ReadFile(resultPath) //nolint:gosec // G304: a file of the run folder this fixture made
		return !errors.Is(resultErr, os.ErrNotExist)
	})
	if resultErr != nil {
		return fmt.Errorf("ze stored no result of its check: %w\n%s", resultErr, ze.output.String())
	}
	if !strings.Contains(string(result), `"verdict":"usable"`) {
		return fmt.Errorf("ze did not accept the VPP that it uses:\n%s", result)
	}
	if err := rig.checkDoctorQuiet(ctx); err != nil {
		return err
	}
	if err := assertZeStillRunning(ze); err != nil {
		return err
	}
	starts, err := rig.readStarts()
	if err != nil {
		return err
	}
	if len(starts) != 1 {
		return fmt.Errorf("VPP was started %d times, want once: ze did not keep the VPP that it checked", len(starts))
	}
	if err := rig.checkReplacement(ctx, ze, starts[0].pid); err != nil {
		return fmt.Errorf("a commit that changes startup.conf: %w", err)
	}
	if err := rig.checkDisable(ctx, ze); err != nil {
		return fmt.Errorf("a commit that disables VPP: %w", err)
	}
	_, _ = os.Stderr.WriteString("OK: VPP started and restarted from a memory file, left with its configuration, and the release folder holds ze alone\n")
	return nil
}

// checkReplacement commits another poll-sleep, which only a new VPP can take. That
// VPP comes from memory too, and the one before it, firstPID, is gone.
func (r *vppMemoryRig) checkReplacement(ctx context.Context, ze *fixtureProcess, firstPID int) error {
	changed := vppBundleConfigText(true, r.apiSock, r.statsSock, "2ms")
	if err := vppReloadConfig(ctx, ze, r.confDir, changed, false); err != nil {
		return err
	}
	var starts []vppMemoryStart
	var readErr error
	vppMemoryWait(ctx, func() bool {
		starts, readErr = r.readStarts()
		return readErr != nil || len(starts) > 1
	})
	if readErr != nil {
		return readErr
	}
	if len(starts) != 2 {
		return fmt.Errorf("VPP was started %d times, want twice:\n%s", len(starts), ze.output.String())
	}
	// ze answers the reload when the new VPP is in use, so its start record is there.
	if err := r.checkMemoryStart(); err != nil {
		return err
	}
	return waitVPPMemoryGone(ctx, firstPID)
}

// checkDisable commits a configuration without VPP. The VPP of the last start is
// gone, and so is what ze stored about it.
func (r *vppMemoryRig) checkDisable(ctx context.Context, ze *fixtureProcess) error {
	before, err := r.readStarts()
	if err != nil {
		return err
	}
	if err := vppReloadConfig(ctx, ze, r.confDir, r.config(false), false); err != nil {
		return err
	}
	if err := waitVPPMemoryGone(ctx, before[len(before)-1].pid); err != nil {
		return err
	}
	for _, name := range []string{"start-modules", "start-check", "start-refusal"} {
		path := filepath.Join(r.runDir, name)
		var statErr error
		if !vppMemoryWait(ctx, func() bool {
			_, statErr = os.Stat(path)
			return errors.Is(statErr, os.ErrNotExist)
		}) {
			return fmt.Errorf("ze left %s behind (stat: %w)", path, statErr)
		}
	}
	if err := assertZeStillRunning(ze); err != nil {
		return err
	}
	if err := r.checkReleaseFolder(); err != nil {
		return err
	}
	after, err := r.readStarts()
	if err != nil {
		return err
	}
	if len(after) != len(before) {
		return fmt.Errorf("VPP was started %d times, want %d: ze started a VPP that is disabled", len(after), len(before))
	}
	return nil
}

// waitVPPMemoryGone waits until no process has pid.
func waitVPPMemoryGone(ctx context.Context, pid int) error {
	if vppMemoryWait(ctx, func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }) {
		return nil
	}
	return fmt.Errorf("the VPP with PID %d still runs", pid)
}

// alterPlugin changes one byte of plugin in the archive that ze carries, and leaves
// the manifest as it was. The archive is a plain tar, so no checksum of its own
// finds the change.
func (r *vppMemoryRig) alterPlugin(plugin string) error {
	path := filepath.Join(r.embedDir, "vpp-bundle.tar.zst")
	archive, err := os.ReadFile(path) //nolint:gosec // G304: the archive that this fixture wrote
	if err != nil {
		return err
	}
	content := []byte("stub-" + plugin)
	if count := bytes.Count(archive, content); count != 1 {
		return fmt.Errorf("test setup: the archive holds the content of %s %d times, want once", plugin, count)
	}
	altered := slices.Clone(content)
	altered[0] = 'S'
	return os.WriteFile(path, bytes.Replace(archive, content, altered, 1), 0o600)
}

func vppMemoryDamagedDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/bundle-memory-damaged takes no arguments")
	}
	rig, err := newVPPMemoryRig("vpp-mdmg-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(rig.root) //nolint:errcheck // fixture cleanup

	// Every configuration loads this plugin.
	const plugin = "urpf_plugin.so"
	if err := rig.alterPlugin(plugin); err != nil {
		return err
	}
	ze, err := startVPPBundleZe(ctx, rig.confPath, rig.config(true), rig.env)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)
	if !vppMemoryWait(ctx, func() bool {
		out := ze.output.String()
		return strings.Contains(out, "Ze running.") && strings.Contains(out, vppBundleCodeDamaged)
	}) {
		return fmt.Errorf("ze did not stay up and report %s:\n%s", vppBundleCodeDamaged, ze.output.String())
	}
	if err := rig.checkDoctor(ctx, vppBundleCodeDamaged, "ze", vppStubPluginDir+"/"+plugin); err != nil {
		return err
	}
	if err := rig.checkNoStart(); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(rig.runDir, "start-record")); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("a refused start left a start record (stat: %w)", err)
	}
	if err := assertZeStillRunning(ze); err != nil {
		return err
	}
	_, _ = os.Stderr.WriteString("OK: an altered archive was refused before VPP started and ze doctor named the file\n")
	return nil
}

func vppMemoryForbiddenDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/bundle-memory-forbidden takes no arguments")
	}
	inside, err := enterVPPMemoryPIDNamespace(ctx)
	if err != nil {
		return err
	}
	if !inside {
		// The copy of this fixture in the namespace ran the test and passed.
		return nil
	}
	if err := setVPPMemfdNoexec("2"); err != nil {
		return err
	}
	rig, err := newVPPMemoryRig("vpp-mforbid-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(rig.root) //nolint:errcheck // fixture cleanup

	const (
		headline = "VPP cannot start: this host does not let programs run from memory"
		setting  = "vm.memfd_noexec"
		fix      = "sudo sysctl -w vm.memfd_noexec=1"
	)
	// Before any start: nothing has tried yet, and the doctor asks the kernel itself.
	if err := os.WriteFile(rig.confPath, []byte(rig.config(true)), 0o600); err != nil {
		return err
	}
	if err := rig.checkDoctor(ctx, vppCodeMemoryRefused, fix, headline); err != nil {
		return err
	}

	// At boot ze runs, and VPP does not.
	ze, err := startVPPBundleZe(ctx, rig.confPath, rig.config(true), rig.env)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)
	if !vppMemoryWait(ctx, func() bool {
		out := ze.output.String()
		return strings.Contains(out, "Ze running.") && strings.Contains(out, vppCodeMemoryRefused)
	}) {
		return fmt.Errorf("ze did not stay up and report %s:\n%s", vppCodeMemoryRefused, ze.output.String())
	}

	// A commit that enables VPP is refused, with the setting and the command.
	if err := vppReloadConfig(ctx, ze, rig.confDir, rig.config(false), false); err != nil {
		return err
	}
	before := len(ze.output.String())
	if err := vppReloadConfig(ctx, ze, rig.confDir, rig.config(true), true); err != nil {
		return err
	}
	refusal := ze.output.String()[before:]
	for _, want := range []string{headline, setting, fix} {
		if !strings.Contains(refusal, want) {
			return fmt.Errorf("the refused commit does not say %q:\n%s", want, refusal)
		}
	}
	if err := assertZeStillRunning(ze); err != nil {
		return err
	}
	if err := rig.checkNoStart(); err != nil {
		return err
	}

	// The operator runs the printed command and commits again.
	if err := setVPPMemfdNoexec("1"); err != nil {
		return err
	}
	if err := vppReloadConfig(ctx, ze, rig.confDir, rig.config(true), false); err != nil {
		return err
	}
	if err := vppWaitConnected(ctx, ze, rig.stubLog); err != nil {
		return err
	}
	if err := rig.checkMemoryStart(); err != nil {
		return err
	}
	if err := rig.checkDoctorQuiet(ctx); err != nil {
		return err
	}
	_, _ = os.Stderr.WriteString("OK: VPP refused while vm.memfd_noexec was 2 and started from memory after the printed command\n")
	return nil
}

// setVPPMemfdNoexec writes the setting of this pid namespace and reads it back,
// so a kernel that ignored the write fails the test here and not later as a
// refusal that ze did not give.
func setVPPMemfdNoexec(value string) error {
	const setting = "/proc/sys/vm/memfd_noexec"
	if err := os.WriteFile(setting, []byte(value), 0o600); err != nil {
		return fmt.Errorf("test setup: set vm.memfd_noexec to %s: %w", value, err)
	}
	got, err := os.ReadFile(setting)
	if err != nil {
		return fmt.Errorf("test setup: read vm.memfd_noexec: %w", err)
	}
	if strings.TrimSpace(string(got)) != value {
		return fmt.Errorf("test setup: vm.memfd_noexec is %s after %s was written", strings.TrimSpace(string(got)), value)
	}
	return nil
}

func vppMemoryShortDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/bundle-memory-short takes no arguments")
	}
	rig, err := newVPPMemoryRig("vpp-mshort-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(rig.root) //nolint:errcheck // fixture cleanup
	if err := os.WriteFile(rig.confPath, []byte(rig.config(true)), 0o600); err != nil {
		return err
	}
	// The form that GenerateStartupConf writes: DPDK is loaded, and no card uses it.
	startupConf := filepath.Join(rig.runDir, "startup.conf")
	const startup = "unix {\n  nodaemon\n}\n\nplugins {\n  path " + vppMemoryRoot + vppStubPluginDir + "\n" +
		"  plugin default {\n    disable\n  }\n  plugin dpdk_plugin.so {\n    enable\n  }\n  plugin urpf_plugin.so {\n    enable\n  }\n}\n"
	if err := os.WriteFile(startupConf, []byte(startup), 0o600); err != nil {
		return err
	}

	code, stdout, stderr, err := runCaptured(ctx, rig.env, "",
		"le", "test", "fail-syscall", "syscall", "memfd_create", "errno", "ENOMEM", "--",
		"ze", actionVPPTest, "bundle", "exec", "--config", startupConf)
	if err != nil {
		return err
	}
	output := stdout + stderr
	if strings.Contains(output, "fail-syscall: ") {
		return fmt.Errorf("test setup: le test fail-syscall did not take the memory away:\n%s", output)
	}
	if code == 0 {
		return fmt.Errorf("ze vpp bundle exec answered 0 on a host with no memory left:\n%s", output)
	}
	const (
		headline = "VPP cannot start: the host has no memory left for VPP's files"
		need     = "They need up to "
		fix      = "set vpp plugins dpdk false"
	)
	for _, want := range []string{headline, need, fix} {
		if !strings.Contains(stderr, want) {
			return fmt.Errorf("the refusal of ze vpp bundle exec does not say %q:\n%s", want, output)
		}
	}
	if err := rig.checkNoStart(); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(rig.runDir, "start-record")); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("a refused start left a start record (stat: %w)", err)
	}
	refusal, err := os.ReadFile(filepath.Join(rig.runDir, "start-refusal"))
	if err != nil {
		return fmt.Errorf("the start command left no refusal for the daemon and the doctor: %w", err)
	}
	if !strings.Contains(string(refusal), vppCodeMemoryShort) {
		return fmt.Errorf("start-refusal does not hold %s:\n%s", vppCodeMemoryShort, refusal)
	}

	// The doctor is another process, on a host that has memory again. It can know
	// of the refusal through that file alone.
	if err := rig.checkDoctor(ctx, vppCodeMemoryShort, fix, headline); err != nil {
		return err
	}
	_, _ = os.Stderr.WriteString("OK: a start with no memory left was refused and ze doctor reported it\n")
	return nil
}

func vppModuleMissingDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/bundle-module-missing takes no arguments")
	}
	rig, err := newVPPMemoryRig("vpp-mmiss-", "--missing-module", vppMemoryHiddenEngine)
	if err != nil {
		return err
	}
	defer os.RemoveAll(rig.root) //nolint:errcheck // fixture cleanup

	ze, err := startVPPBundleZe(ctx, rig.confPath, rig.config(true), rig.env)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)
	// VPP answers its API, so what follows is not a VPP that never came up.
	if err := vppWaitConnected(ctx, ze, rig.stubLog); err != nil {
		return err
	}
	if !vppMemoryWait(ctx, func() bool { return strings.Contains(ze.output.String(), vppCodeModuleMissing) }) {
		return fmt.Errorf("ze uses a VPP that did not load the crypto engine %s, and does not report %s:\n%s",
			vppMemoryHiddenEngine, vppCodeModuleMissing, ze.output.String())
	}
	if err := rig.checkDoctor(ctx, vppCodeModuleMissing, "ze show diagnostic "+vppCodeModuleMissing,
		"VPP is not used", "crypto engine "+vppMemoryHiddenEngine); err != nil {
		return err
	}

	// ze stops the VPP that it refused, and tries again as after any failed start.
	var starts []vppMemoryStart
	var readErr error
	if !vppMemoryWait(ctx, func() bool {
		starts, readErr = rig.readStarts()
		return readErr != nil || len(starts) > 1
	}) {
		return fmt.Errorf("ze did not try again after it refused VPP:\n%s", ze.output.String())
	}
	if readErr != nil {
		return readErr
	}
	if err := waitVPPMemoryGone(ctx, starts[0].pid); err != nil {
		return fmt.Errorf("ze refused VPP and did not stop it: %w", err)
	}
	if err := rig.checkNothingProgrammed(); err != nil {
		return err
	}
	if err := assertZeStillRunning(ze); err != nil {
		return err
	}
	_, _ = os.Stderr.WriteString("OK: a VPP without its native crypto engine was refused, stopped and reported\n")
	return nil
}

// checkNothingProgrammed wants only the messages of a connection and of the
// check in the log of the stub.
func (r *vppMemoryRig) checkNothingProgrammed() error {
	entries, err := plugin16ReadVPPLog(r.stubLog)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		switch entry.Message {
		case vppMsgConnect, "sockclnt_delete", "control_ping", "cli_inband":
		default: // Open set: any other message is use of a VPP that ze refused.
			return fmt.Errorf("ze sent %s to a VPP that it refused", entry.Message)
		}
	}
	return nil
}
