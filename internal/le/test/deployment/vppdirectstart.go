// Design: docs/architecture/vpp-direct-start.md -- what systemd's VPP was started from, read on a real server.
// Overview: actions.go -- the `test deployment vpp-direct-start` row that reaches runVPPDirectStartAt.
// Related: vppbundle.go -- queryVPPCLISock and the run folder of VPP.

package testdeployment

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	vppDirectStartVerb  = "vpp-direct-start"
	vppDirectStartCheck = "vpp-from-memory"
	vppDirectStartUser  = "ze"
	// vppDirectStartExe is what Linux shows for the memory file of the loader.
	vppDirectStartExe = "/memfd:vpp (deleted)"
	// vppDirectStartCaps is CAP_NET_ADMIN (12), CAP_NET_RAW (13) and CAP_IPC_LOCK (14),
	// by number, because this package also compiles where Go has no names for them.
	vppDirectStartCaps = uint64(1<<12 | 1<<13 | 1<<14)
	// vppDirectStartHostLibrary is the one file of the host that glibc loads by
	// itself and the bundle lacks.
	vppDirectStartHostLibrary = "libgcc_s.so.1"
)

// VPPDirectStartReport says what the running VPP of one unit was started from.
type VPPDirectStartReport struct {
	Check         string   `json:"check"`
	Unit          string   `json:"unit,omitempty"`
	PID           int      `json:"pid,omitempty"`
	Program       string   `json:"program,omitempty"`
	HostLibraries []string `json:"host-libraries,omitempty"`
	CryptoEngines string   `json:"crypto-engines,omitempty"`
	Failures      []string `json:"failures,omitempty"`
	Passed        bool     `json:"passed"`
}

func (r *VPPDirectStartReport) fail(format string, args ...any) {
	r.Failures = append(r.Failures, fmt.Errorf(format, args...).Error())
}

func runVPPDirectStartAt(ctx context.Context, _ string) (any, int) {
	report, err := checkVPPFromMemory(ctx)
	if err != nil {
		leactionReport(opererr.Wrap(err, "the direct start of VPP could not be checked",
			"Run this as root on a Linux server where systemd runs Ze with VPP enabled.",
			"systemctl status ze.service"))
		return report, 1
	}
	report.Passed = len(report.Failures) == 0
	if !report.Passed {
		return report, 1
	}
	return report, 0
}

// checkVPPFromMemory only reads the host. An error says that the question could
// not be asked; a wrong answer is a failure of the report.
func checkVPPFromMemory(ctx context.Context) (VPPDirectStartReport, error) {
	report := VPPDirectStartReport{Check: vppDirectStartCheck}
	if runtime.GOOS != vppBundleGOOSLinux {
		return report, errors.New("this host does not run Linux")
	}
	if os.Geteuid() != 0 {
		return report, errors.New("only root may read what another user's process maps")
	}
	unit, err := runningVPPUnit(ctx)
	if err != nil {
		return report, err
	}
	report.Unit = unit
	if report.PID, err = unitMainPID(ctx, unit); err != nil {
		return report, err
	}
	process := "/proc/" + strconv.Itoa(report.PID)

	if report.Program, err = os.Readlink(filepath.Join(process, "exe")); err != nil {
		return report, fmt.Errorf("read the program of VPP: %w", err)
	}
	if report.Program != vppDirectStartExe {
		report.fail("VPP was started from %s, want %s", report.Program, vppDirectStartExe)
	}
	maps, err := os.ReadFile(filepath.Join(process, "maps")) //nolint:gosec // G304: the /proc folder of the VPP that systemd names
	if err != nil {
		return report, fmt.Errorf("read what VPP maps: %w", err)
	}
	for _, file := range mappedDriveFiles(string(maps)) {
		if path.Base(file) == vppDirectStartHostLibrary {
			report.HostLibraries = append(report.HostLibraries, file)
			continue
		}
		report.fail("VPP maps the file %s of a drive", file)
	}
	status, err := os.ReadFile(filepath.Join(process, "status")) //nolint:gosec // G304: the /proc folder of the VPP that systemd names
	if err != nil {
		return report, fmt.Errorf("read the rights of VPP: %w", err)
	}
	if err := report.judgeRights(string(status)); err != nil {
		return report, err
	}
	report.judgeReleaseFolder(strings.TrimSuffix(strings.TrimPrefix(unit, "ze-vpp@"), ".service"))

	// ze writes this file when its check of VPP ended, over VPP's own API.
	if _, err := os.Stat(filepath.Join(vppBundleRunDir, "start-check")); err != nil {
		report.fail("ze stored no result of its check of this VPP: %v", err)
	}
	engines, err := queryVPPCLISock(ctx, vppBundleCLISockPath, "show crypto engines")
	if err != nil {
		return report, fmt.Errorf("ask VPP for its crypto engines: %w", err)
	}
	report.CryptoEngines = engines
	for _, engine := range []string{"native", "openssl"} {
		if !strings.Contains(engines, engine) {
			report.fail("VPP does not list the crypto engine %s", engine)
		}
	}
	return report, nil
}

func runningVPPUnit(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "systemctl", "list-units", "--plain", "--no-legend", "--state=running", "ze-vpp@*.service").Output()
	if err != nil {
		return "", fmt.Errorf("ask systemd for the VPP unit: %w", err)
	}
	var units []string
	for line := range strings.Lines(string(out)) {
		if fields := strings.Fields(line); len(fields) > 0 {
			units = append(units, fields[0])
		}
	}
	if len(units) != 1 {
		return "", fmt.Errorf("systemd runs %d VPP units %q, want one", len(units), units)
	}
	return units[0], nil
}

func unitMainPID(ctx context.Context, unit string) (int, error) {
	out, err := exec.CommandContext(ctx, "systemctl", "show", "--property=MainPID", "--value", unit).Output() //nolint:gosec // G204: a unit name that systemd answered
	if err != nil {
		return 0, fmt.Errorf("ask systemd for the process of %s: %w", unit, err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, fmt.Errorf("read the process of %s from systemd: %w", unit, err)
	}
	if pid <= 0 {
		return 0, fmt.Errorf("systemd names no process of %s", unit)
	}
	return pid, nil
}

// mappedDriveFiles answers each file in /proc/<pid>/maps that is on a drive.
// Memory files, devices and hugepages are none.
func mappedDriveFiles(maps string) []string {
	var files []string
	seen := make(map[string]struct{})
	for line := range strings.Lines(maps) {
		slash := strings.IndexByte(line, '/')
		if slash < 0 {
			continue
		}
		file := strings.TrimSpace(line[slash:])
		if _, twice := seen[file]; twice {
			continue
		}
		seen[file] = struct{}{}
		notOnDrive := false
		for _, prefix := range []string{"/memfd:", "/dev/", "/anon_hugepage", "/SYSV"} {
			notOnDrive = notOnDrive || strings.HasPrefix(file, prefix)
		}
		if !notOnDrive {
			files = append(files, file)
		}
	}
	return files
}

func (r *VPPDirectStartReport) judgeRights(status string) error {
	fields := make(map[string]string)
	for line := range strings.Lines(status) {
		if name, value, found := strings.Cut(line, ":"); found {
			fields[name] = strings.TrimSpace(value)
		}
	}
	account, err := user.Lookup(vppDirectStartUser)
	if err != nil {
		return fmt.Errorf("find the user %s: %w", vppDirectStartUser, err)
	}
	for uid := range strings.FieldsSeq(fields["Uid"]) {
		if uid != account.Uid {
			r.fail("VPP runs with the user ids %s, want %s, which is %s", fields["Uid"], account.Uid, vppDirectStartUser)
			break
		}
	}
	caps, err := strconv.ParseUint(fields["CapEff"], 16, 64)
	if err != nil {
		return fmt.Errorf("read the capabilities of VPP: %w", err)
	}
	if caps != vppDirectStartCaps {
		r.fail("VPP has the capabilities %#x, want %#x: CAP_NET_ADMIN, CAP_NET_RAW and CAP_IPC_LOCK", caps, vppDirectStartCaps)
	}
	return nil
}

func (r *VPPDirectStartReport) judgeReleaseFolder(release string) {
	found := false
	for _, folder := range []string{"/usr/lib/ze", "/usr/local/lib/ze"} {
		folder = filepath.Join(folder, release)
		if _, err := os.Stat(filepath.Join(folder, "ze")); err != nil {
			continue
		}
		found = true
		if _, err := os.Lstat(filepath.Join(folder, "vpp")); !errors.Is(err, os.ErrNotExist) {
			r.fail("the release folder %s holds a vpp folder", folder)
		}
	}
	if !found {
		r.fail("no release folder of Ze %s holds a ze program", release)
	}
}
