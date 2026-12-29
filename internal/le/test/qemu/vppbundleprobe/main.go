// Design: docs/architecture/testing/qemu-integration.md -- in-guest VPP bundle verification probe for vpp-bundle.
// Package main runs inside the booted QEMU appliance image for `./le test qemu vpp-bundle`.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	bundleRoot      = "/usr/lib/ze/vpp"
	runDir          = "/run/ze-vpp"
	logDir          = "/var/log/ze-vpp"
	cliSockPath     = "/run/ze-vpp/cli.sock"
	apiSockPath     = "/run/ze-vpp/api.sock"
	zeBinaryPath    = "/user/ze"
	zeAdminUser     = "admin"
	zeAdminPassEnv  = "ZE_SSH_PASSWORD=vpp-bundle-probe" //nolint:gosec // G101: isolated QEMU test credential
	zeFolderEnv     = "ZE_FOLDER=/usr/lib/ze"
	proofPrefix     = "ZE_VPP_BUNDLE_PROOF="
	dpdkPluginName  = "dpdk_plugin.so"
	gokExitNoRetry  = 125
	vppStartWait    = 60 * time.Second
	vppPollInterval = 250 * time.Millisecond
)

// probeReport is emitted on one console line for `./le test qemu vpp-bundle`.
type probeReport struct {
	Passed             bool     `json:"passed"`
	MachineIDPresent   bool     `json:"machine_id_present"`
	LinuxNoticePresent bool     `json:"linux_notice_present"`
	BundlePresent      bool     `json:"bundle_present"`
	ManifestVersion    string   `json:"manifest_version,omitempty"`
	ManifestCommit     string   `json:"manifest_commit,omitempty"`
	NoAutoStart        bool     `json:"no_auto_start"`
	RunDirWritable     bool     `json:"run_dir_writable"`
	LogDirWritable     bool     `json:"log_dir_writable"`
	ProcessComm        string   `json:"process_comm,omitempty"`
	ProcessArgv0       string   `json:"process_argv0,omitempty"`
	VPPVersion         string   `json:"vpp_version,omitempty"`
	LoadedPlugins      []string `json:"loaded_plugins,omitempty"`
	LoopbackCreated    bool     `json:"loopback_created"`
	ZeFolderEnvPresent bool     `json:"ze_folder_env_present"`
	ZeStartedVPP       bool     `json:"ze_started_vpp"`
	ZeConnected        bool     `json:"ze_connected"`
	FirewallACLApplied bool     `json:"firewall_acl_applied"`
	DoctorClean        bool     `json:"doctor_clean"`
	Error              string   `json:"error,omitempty"`
	StartupLogs        string   `json:"startup_logs,omitempty"`
}

func main() {
	report := runProbe()
	emitReport(report)
	os.Exit(gokExitNoRetry)
}

func emitReport(report probeReport) {
	payload, err := json.Marshal(report)
	if err != nil {
		payload = []byte(`{"passed":false,"error":"marshal probeReport failed"}`)
	}
	var line textbuf.Buffer
	line.Str(proofPrefix).Str(string(payload)).Byte('\n')
	msg := line.String()
	_, _ = os.Stdout.WriteString(msg)
	if console, err := os.OpenFile("/dev/console", os.O_WRONLY, 0); err == nil {
		_, _ = console.WriteString(msg)
		_ = console.Close()
	}
}

func runProbe() probeReport {
	var rep probeReport

	rep.MachineIDPresent = nonEmptyFile("/etc/machine-id")
	rep.LinuxNoticePresent = nonEmptyFile("/etc/linux-gpl-notice")
	if !rep.MachineIDPresent {
		rep.Error = "/etc/machine-id missing or empty"
		return rep
	}
	if !rep.LinuxNoticePresent {
		rep.Error = "/etc/linux-gpl-notice missing or empty"
		return rep
	}

	manifest, err := loadAndCheckBundle(&rep)
	if err != nil {
		rep.Error = err.Error()
		return rep
	}

	if err := checkNoPID1AutoStart(); err != nil {
		rep.Error = err.Error()
		return rep
	}
	rep.NoAutoStart = true

	zePID, vppPID, err := waitForZeStartedVPP(&rep)
	if err != nil {
		rep.Error = err.Error()
		rep.StartupLogs = readStartupLogs()
		return rep
	}

	if err := checkWritableDir(runDir); err != nil {
		rep.Error = err.Error()
		return rep
	}
	rep.RunDirWritable = true

	if err := checkWritableDir(logDir); err != nil {
		rep.Error = err.Error()
		return rep
	}
	rep.LogDirWritable = true

	if err := checkProcComm(vppPID, zePID, &rep); err != nil {
		rep.Error = err.Error()
		rep.StartupLogs = readStartupLogs()
		return rep
	}

	plugins, err := expectedCorePlugins(manifest)
	if err != nil {
		rep.Error = err.Error()
		return rep
	}
	if err := queryBundledVPP(manifest.Version, plugins, &rep); err != nil {
		rep.Error = err.Error()
		rep.StartupLogs = readStartupLogs()
		return rep
	}
	if err := checkFirewallACLApplied(&rep); err != nil {
		rep.Error = err.Error()
		rep.StartupLogs = readStartupLogs()
		return rep
	}
	if err := checkLiveDoctorClean(&rep); err != nil {
		rep.Error = err.Error()
		rep.StartupLogs = readStartupLogs()
		return rep
	}
	rep.Passed = true
	return rep
}

func nonEmptyFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

func loadAndCheckBundle(rep *probeReport) (*programbundle.Manifest, error) {
	manifestPath := filepath.Join(bundleRoot, programbundle.ManifestFileName)
	data, err := os.ReadFile(manifestPath) //nolint:gosec // G304: fixed appliance bundle manifest path
	if err != nil {
		return nil, errors.New("read " + manifestPath + ": " + err.Error())
	}
	manifest, err := programbundle.ParseManifest(data)
	if err != nil {
		return nil, err
	}
	entryPath := filepath.Join(bundleRoot, filepath.FromSlash(manifest.Entry))
	if !nonEmptyFile(entryPath) {
		return nil, errors.New("bundle entry missing: " + entryPath)
	}
	if manifest.Loader != "" {
		loaderPath := filepath.Join(bundleRoot, filepath.FromSlash(manifest.Loader))
		if !nonEmptyFile(loaderPath) {
			return nil, errors.New("bundle loader missing: " + loaderPath)
		}
	}
	rep.BundlePresent = true
	rep.ManifestVersion = manifest.Version
	rep.ManifestCommit = manifest.SourceCommit
	return manifest, nil
}

// checkNoPID1AutoStart proves gokrazy init never launched any file under
// /usr/lib/ze/vpp directly (PPid == 1); only ze may start VPP.
func checkNoPID1AutoStart() error {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return errors.New("read /proc: " + err.Error())
	}
	self := strconv.Itoa(os.Getpid())
	for _, entry := range entries {
		name := entry.Name()
		if name == self {
			continue
		}
		pid, ok := parsePID(name)
		if !ok {
			continue
		}
		ppid, ppidErr := readProcPPid(pid)
		if ppidErr != nil {
			continue
		}
		if ppid != 1 {
			continue
		}
		cmdline, err := os.ReadFile("/proc/" + name + "/cmdline") //nolint:gosec // G304: bounded /proc/<pid>/cmdline read
		if err != nil {
			continue
		}
		if bytes.Contains(cmdline, []byte(bundleRoot)) {
			cleaned := strings.ReplaceAll(string(cmdline), "\x00", " ")
			return errors.New("gokrazy PID 1 directly started process using " + bundleRoot + ": pid " + name + " (" + cleaned + ")")
		}
	}
	return nil
}

func waitForZeStartedVPP(rep *probeReport) (zePID, vppPID int, err error) {
	deadline := time.Now().Add(vppStartWait)
	lastErr := errors.New("timed out waiting for ze to start VPP")
	for time.Now().Before(deadline) {
		zpid, zerr := findZeProcessWithFolderEnv()
		if zerr != nil {
			lastErr = zerr
			time.Sleep(vppPollInterval)
			continue
		}
		rep.ZeFolderEnvPresent = true

		vpid, verr := findVPPChildProcess(zpid)
		if verr != nil {
			lastErr = verr
			time.Sleep(vppPollInterval)
			continue
		}
		rep.ZeStartedVPP = true

		if _, statErr := os.Stat(cliSockPath); statErr != nil {
			lastErr = statErr
			time.Sleep(vppPollInterval)
			continue
		}
		connOK, connErr := queryZeShowVPPConnected()
		if !connOK {
			lastErr = connErr
			time.Sleep(vppPollInterval)
			continue
		}
		rep.ZeConnected = true
		return zpid, vpid, nil
	}
	return 0, 0, lastErr
}

func findZeProcessWithFolderEnv() (int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, errors.New("read /proc: " + err.Error())
	}
	for _, entry := range entries {
		pid, ok := parsePID(entry.Name())
		if !ok {
			continue
		}
		cmdline, err := os.ReadFile("/proc/" + entry.Name() + "/cmdline") //nolint:gosec // G304: bounded procfs read
		if err != nil {
			continue
		}
		args := strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
		if len(args) < 2 {
			continue
		}
		if args[0] != zeBinaryPath {
			continue
		}
		if args[1] != "start" {
			continue
		}
		environ, err := os.ReadFile("/proc/" + entry.Name() + "/environ") //nolint:gosec // G304: bounded procfs read
		if err != nil {
			continue
		}
		if !slices.Contains(strings.Split(string(environ), "\x00"), zeFolderEnv) {
			return 0, errors.New("/user/ze pid " + entry.Name() + " missing " + zeFolderEnv + " in environ")
		}
		return pid, nil
	}
	return 0, errors.New("/user/ze start process not found yet")
}

func findVPPChildProcess(zePID int) (int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, errors.New("read /proc: " + err.Error())
	}
	for _, entry := range entries {
		pid, ok := parsePID(entry.Name())
		if !ok {
			continue
		}
		cmdline, err := os.ReadFile("/proc/" + entry.Name() + "/cmdline") //nolint:gosec // G304: bounded procfs read
		if err != nil {
			continue
		}
		if !bytes.Contains(cmdline, []byte(bundleRoot)) {
			continue
		}
		ppid, err := readProcPPid(pid)
		if err != nil {
			continue
		}
		if ppid == zePID {
			return pid, nil
		}
	}
	return 0, errors.New("VPP child process of /user/ze (pid " + strconv.Itoa(zePID) + ") not running yet")
}

func readProcPPid(pid int) (int, error) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status") //nolint:gosec // G304: bounded procfs status read
	if err != nil {
		return 0, err
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		if val, ok := strings.CutPrefix(line, "PPid:"); ok {
			return strconv.Atoi(strings.TrimSpace(val))
		}
	}
	return 0, errors.New("PPid missing from /proc status")
}

func parsePID(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for i := range len(s) {
		if s[i] < '0' {
			return 0, false
		}
		if s[i] > '9' {
			return 0, false
		}
	}
	pid, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	if pid <= 0 {
		return 0, false
	}
	return pid, true
}

func queryZeShowVPPConnected() (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, zeBinaryPath, "--user", zeAdminUser, "show", "vpp", "|", "json") //nolint:gosec // fixed diagnostic invocation
	cmd.Env = append(os.Environ(), zeAdminPassEnv)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false, errors.New("ze show vpp failed: " + err.Error() + " (" + strings.TrimSpace(string(out)) + ")")
	}
	var payload struct {
		Enabled     bool   `json:"enabled"`
		StartMethod string `json:"start-method"`
		Connected   bool   `json:"connected"`
		APISocket   string `json:"api-socket"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &payload); err != nil {
		return false, errors.New("decode ze show vpp JSON: " + err.Error() + " (" + strings.TrimSpace(string(out)) + ")")
	}
	if !payload.Enabled {
		return false, errors.New("ze show vpp enabled=false: " + strings.TrimSpace(string(out)))
	}
	if payload.StartMethod != "exec" {
		return false, errors.New("ze show vpp start-method=" + payload.StartMethod + ", want exec: " + strings.TrimSpace(string(out)))
	}
	if !payload.Connected {
		return false, errors.New("ze show vpp not connected: " + strings.TrimSpace(string(out)))
	}
	if payload.APISocket != apiSockPath {
		return false, errors.New("ze show vpp api-socket=" + payload.APISocket + ", want " + apiSockPath)
	}
	return true, nil
}

func checkWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return errors.New("mkdir " + dir + ": " + err.Error())
	}
	probe := filepath.Join(dir, ".probe-write")
	if err := os.WriteFile(probe, []byte("ok\n"), 0o600); err != nil {
		return errors.New("write " + probe + ": " + err.Error())
	}
	_ = os.Remove(probe)
	return nil
}

func expectedCorePlugins(manifest *programbundle.Manifest) ([]string, error) {
	prefix := manifest.PluginDir + "/"
	var plugins []string
	for _, f := range manifest.Files {
		if !strings.HasPrefix(f.Path, prefix) {
			continue
		}
		name := strings.TrimPrefix(f.Path, prefix)
		if name == dpdkPluginName {
			continue
		}
		plugins = append(plugins, name)
	}
	if len(plugins) == 0 {
		return nil, errors.New("bundle manifest lists no non-DPDK plugins")
	}
	slices.Sort(plugins)
	return plugins, nil
}

func checkProcComm(pid, wantPPID int, rep *probeReport) error {
	ppid, err := readProcPPid(pid)
	if err != nil {
		return err
	}
	if ppid != wantPPID {
		return errors.New("VPP pid " + strconv.Itoa(pid) + " PPid=" + strconv.Itoa(ppid) + ", want ze pid " + strconv.Itoa(wantPPID))
	}

	pidStr := strconv.Itoa(pid)
	commPath := "/proc/" + pidStr + "/comm"
	raw, err := os.ReadFile(commPath) //nolint:gosec // G304: fixed /proc/<pid>/comm read
	if err != nil {
		return errors.New("read " + commPath + ": " + err.Error())
	}
	comm := strings.TrimSpace(string(raw))
	rep.ProcessComm = comm
	if comm != "vpp_main" && comm != "vpp" {
		return errors.New("unexpected " + commPath + "=" + comm + ", want vpp_main or vpp")
	}

	cmdlinePath := "/proc/" + pidStr + "/cmdline"
	rawCmdline, err := os.ReadFile(cmdlinePath) //nolint:gosec // G304: fixed /proc/<pid>/cmdline read
	if err != nil {
		return errors.New("read " + cmdlinePath + ": " + err.Error())
	}
	args := strings.Split(string(rawCmdline), "\x00")
	argv0 := args[0]
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--argv0" {
			argv0 = args[i+1]
			break
		}
	}
	rep.ProcessArgv0 = argv0
	if argv0 != "vpp" {
		return errors.New("unexpected " + cmdlinePath + " --argv0=" + argv0 + ", want vpp")
	}
	return nil
}

func queryBundledVPP(wantVersion string, plugins []string, rep *probeReport) error {
	verOut, err := queryCLISock("show version")
	if err != nil {
		return errors.New("show version: " + err.Error())
	}
	if !strings.Contains(verOut, wantVersion) {
		return errors.New("show version output lacks " + wantVersion + ": " + strings.TrimSpace(verOut))
	}
	rep.VPPVersion = extractLine(verOut, wantVersion)

	plugOut, err := queryCLISock("show plugins")
	if err != nil {
		return errors.New("show plugins: " + err.Error())
	}
	for _, want := range []string{"linux_cp_plugin.so", "linux_nl_plugin.so", "tap_plugin.so", "acl_plugin.so"} {
		if !strings.Contains(plugOut, want) {
			return errors.New("required plugin " + want + " missing from show plugins")
		}
	}
	for _, plug := range plugins {
		if strings.Contains(plugOut, plug) {
			rep.LoadedPlugins = append(rep.LoadedPlugins, plug)
		}
	}
	if _, err := queryCLISock("create loopback interface"); err != nil {
		return errors.New("create loopback interface: " + err.Error())
	}
	ifOut, err := queryCLISock("show interface")
	if err != nil {
		return errors.New("show interface: " + err.Error())
	}
	if !strings.Contains(ifOut, "loop0") {
		return errors.New("loop0 missing from show interface: " + strings.TrimSpace(ifOut))
	}
	rep.LoopbackCreated = true
	return nil
}

func checkFirewallACLApplied(rep *probeReport) error {
	deadline := time.Now().Add(30 * time.Second)
	var lastOut string
	var lastErr error
	for time.Now().Before(deadline) {
		out, err := queryCLISock("show acl-plugin acl")
		if err != nil {
			lastErr = err
			time.Sleep(vppPollInterval)
			continue
		}
		lastOut = strings.TrimSpace(out)
		if strings.Contains(out, "198.51.100.0/24") {
			if strings.Contains(out, "deny") {
				rep.FirewallACLApplied = true
				return nil
			}
		}
		time.Sleep(vppPollInterval)
	}
	if lastErr != nil {
		return errors.New("show acl-plugin acl: " + lastErr.Error())
	}
	return errors.New("firewall ACL rule 198.51.100.0/24 deny missing from show acl-plugin acl: " + lastOut)
}

func checkLiveDoctorClean(rep *probeReport) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, zeBinaryPath, "--user", zeAdminUser, "show", "doctor", "|", "json") //nolint:gosec // fixed diagnostic invocation
	cmd.Env = append(os.Environ(), zeAdminPassEnv)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return errors.New("ze show doctor failed: " + err.Error() + " (" + strings.TrimSpace(string(out)) + ")")
	}
	var payload struct {
		Diagnostics []struct {
			Code     string `json:"code"`
			Severity string `json:"severity"`
			Message  string `json:"message"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &payload); err != nil {
		return errors.New("decode ze show doctor JSON: " + err.Error() + " (" + strings.TrimSpace(string(out)) + ")")
	}
	blocked := map[string]bool{
		"doctor-vpp-lcp-plugin":  true,
		"doctor-vpp-version":     true,
		"doctor-vpp-acl-plugin":  true,
		"doctor-vpp-unreachable": true,
		"doctor-vpp-bundle":      true,
	}
	for _, d := range payload.Diagnostics {
		if blocked[d.Code] {
			return errors.New("ze show doctor reported " + d.Code + " (" + d.Severity + "): " + d.Message)
		}
	}
	rep.DoctorClean = true
	return nil
}

func queryCLISock(command string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", cliSockPath)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(conn, command+"\nquit\n"); err != nil {
		return "", err
	}
	data, err := io.ReadAll(conn)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func readStartupLogs() string {
	var tb textbuf.Buffer
	for _, path := range []string{filepath.Join(logDir, "vpp.log"), filepath.Join(runDir, "startup.conf")} {
		data, err := os.ReadFile(path) //nolint:gosec // G304: bounded probe diagnostic log
		if err != nil {
			continue
		}
		trimmed := strings.TrimSpace(string(data))
		if trimmed == "" {
			continue
		}
		tb.Str(path).Str(": ").Str(trimmed).Byte('\n')
	}
	return strings.TrimSpace(tb.String())
}

func extractLine(out, substr string) string {
	for line := range strings.SplitSeq(out, "\n") {
		if strings.Contains(line, substr) {
			return strings.TrimSpace(line)
		}
	}
	return strings.TrimSpace(out)
}
