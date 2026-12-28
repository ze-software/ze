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
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	bundleRoot      = "/usr/lib/ze/vpp"
	runDir          = "/run/ze-vpp"
	logDir          = "/var/log/ze-vpp"
	startupConfPath = "/run/ze-vpp/startup.conf"
	cliSockPath     = "/run/ze-vpp/cli.sock"
	apiSockPath     = "/run/ze-vpp/api.sock"
	statsSockPath   = "/run/ze-vpp/stats.sock"
	vppStderrPath   = "/var/log/ze-vpp/vpp-stderr.log"
	proofPrefix     = "ZE_VPP_BUNDLE_PROOF="
	dpdkPluginName  = "dpdk_plugin.so"
	gokExitNoRetry  = 125
	vppStartWait    = 30 * time.Second
	vppStopWait     = 5 * time.Second
	sockPollWait    = 100 * time.Millisecond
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
	StoppedCleanly     bool     `json:"stopped_cleanly"`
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

	if err := checkNoAutoStart(); err != nil {
		rep.Error = err.Error()
		return rep
	}
	rep.NoAutoStart = true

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

	plugins, err := nonDPDKPlugins(manifest)
	if err != nil {
		rep.Error = err.Error()
		return rep
	}
	conf := buildStartupConf(manifest.PluginDir, plugins)
	if err := os.WriteFile(startupConfPath, []byte(conf), 0o640); err != nil { //nolint:gosec // G306: runtime config in /run/ze-vpp
		rep.Error = "write startup.conf: " + err.Error()
		return rep
	}

	if err := runBundledVPP(manifest, plugins, &rep); err != nil {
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

func checkNoAutoStart() error {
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
		if !isDigits(name) {
			continue
		}
		cmdline, err := os.ReadFile("/proc/" + name + "/cmdline") //nolint:gosec // G304: bounded /proc/<pid>/cmdline read
		if err != nil {
			continue
		}
		if bytes.Contains(cmdline, []byte(bundleRoot)) {
			cleaned := strings.ReplaceAll(string(cmdline), "\x00", " ")
			return errors.New("unexpected process using " + bundleRoot + " before start: pid " + name + " (" + cleaned + ")")
		}
	}
	return nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' {
			return false
		}
		if s[i] > '9' {
			return false
		}
	}
	return true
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

func nonDPDKPlugins(manifest *programbundle.Manifest) ([]string, error) {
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

func buildStartupConf(pluginDir string, plugins []string) string {
	var tb textbuf.Buffer
	tb.Str("unix {\n")
	tb.Str("  nodaemon\n")
	tb.Str("  cli-no-pager\n")
	tb.Str("  log ").Str(logDir).Str("/vpp.log\n")
	tb.Str("  cli-listen ").Str(cliSockPath).Str("\n")
	tb.Str("  runtime-dir ").Str(runDir).Str("\n")
	tb.Str("}\n")
	tb.Str("api-segment {\n")
	tb.Str("  prefix ze-vpp\n")
	tb.Str("}\n")
	tb.Str("socksvr {\n")
	tb.Str("  socket-name ").Str(apiSockPath).Str("\n")
	tb.Str("}\n")
	tb.Str("statseg {\n")
	tb.Str("  size 32M\n")
	tb.Str("  page-size 4K\n")
	tb.Str("  socket-name ").Str(statsSockPath).Str("\n")
	tb.Str("}\n")
	tb.Str("buffers {\n")
	tb.Str("  buffers-per-numa 16384\n")
	tb.Str("  default data-size 2048\n")
	tb.Str("  page-size 4K\n")
	tb.Str("}\n")
	tb.Str("memory {\n")
	tb.Str("  main-heap-size 128M\n")
	tb.Str("}\n")
	tb.Str("plugins {\n")
	tb.Str("  path ").Str(filepath.ToSlash(filepath.Join(bundleRoot, pluginDir))).Str("\n")
	tb.Str("  plugin default { disable }\n")
	for _, plug := range plugins {
		tb.Str("  plugin ").Str(plug).Str(" { enable }\n")
	}
	tb.Str("}\n")
	return tb.String()
}

func buildLaunchArgs(manifest *programbundle.Manifest) (bin string, args []string) {
	entryPath := filepath.ToSlash(filepath.Join(bundleRoot, manifest.Entry))
	if manifest.Loader == "" {
		return entryPath, []string{"-c", startupConfPath}
	}
	loaderPath := filepath.ToSlash(filepath.Join(bundleRoot, manifest.Loader))
	argv := []string{
		"--library-path",
		filepath.ToSlash(filepath.Join(bundleRoot, manifest.LibDir)),
	}
	if manifest.LoaderArgv0 != "" {
		argv = append(argv, manifest.LoaderArgv0, "vpp")
	}
	return loaderPath, append(argv, entryPath, "-c", startupConfPath)
}

func waitVPPProcessExit(cmd *exec.Cmd, done chan<- error) {
	done <- cmd.Wait()
}

func runBundledVPP(manifest *programbundle.Manifest, plugins []string, rep *probeReport) (retErr error) {
	bin, argv := buildLaunchArgs(manifest)
	logFile, err := os.OpenFile(vppStderrPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640) //nolint:gosec // G304: fixed log path under /var/log/ze-vpp
	if err != nil {
		return errors.New("open " + vppStderrPath + ": " + err.Error())
	}
	defer func() { _ = logFile.Close() }()

	vppCtx, vppCancel := context.WithTimeout(context.Background(), vppStartWait+vppStopWait+15*time.Second)
	defer vppCancel()
	cmd := exec.CommandContext(vppCtx, bin, argv...) //nolint:gosec // G204: fixed validated bundle entry and startup.conf
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		return errors.New("start VPP: " + err.Error())
	}
	done := make(chan error, 1)
	go waitVPPProcessExit(cmd, done)
	defer func() {
		if stopErr := stopVPPProcess(cmd, done); stopErr != nil {
			if retErr == nil {
				retErr = stopErr
			}
			return
		}
		rep.StoppedCleanly = true
	}()

	if err := waitCLISock(done); err != nil {
		return err
	}
	if err := checkProcComm(cmd.Process.Pid, rep); err != nil {
		return err
	}
	return queryBundledVPP(manifest.Version, plugins, rep)
}

func waitCLISock(done <-chan error) error {
	deadline := time.Now().Add(vppStartWait)
	for time.Now().Before(deadline) {
		select {
		case waitErr := <-done:
			if waitErr == nil {
				return errors.New("VPP exited before cli.sock appeared")
			}
			return errors.New("VPP exited before cli.sock appeared: " + waitErr.Error())
		default:
		}
		if _, err := os.Stat(cliSockPath); err == nil {
			return nil
		}
		time.Sleep(sockPollWait)
	}
	return errors.New("timed out waiting for " + cliSockPath)
}

func checkProcComm(pid int, rep *probeReport) error {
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
	for _, want := range []string{"linux_cp_plugin.so", "linux_nl_plugin.so", "acl_plugin.so", "nat_plugin.so", "vxlan_plugin.so", "gre_plugin.so", "policer_plugin.so"} {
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

func stopVPPProcess(cmd *exec.Cmd, done <-chan error) error {
	if cmd.Process == nil {
		return errors.New("VPP process handle is nil")
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case err := <-done:
		if err != nil {
			return errors.New("VPP exited with error on SIGTERM: " + err.Error())
		}
		return nil
	case <-time.After(vppStopWait):
	}
	if killErr := cmd.Process.Kill(); killErr != nil {
		if waitErr := <-done; waitErr != nil {
			return errors.New("VPP ignored SIGTERM and SIGKILL failed: " + killErr.Error() + "; wait: " + waitErr.Error())
		}
		return errors.New("VPP ignored SIGTERM and SIGKILL failed: " + killErr.Error())
	}
	if waitErr := <-done; waitErr != nil {
		return errors.New("VPP ignored SIGTERM and required SIGKILL (" + waitErr.Error() + ")")
	}
	return errors.New("VPP ignored SIGTERM and required SIGKILL")
}

func readStartupLogs() string {
	var tb textbuf.Buffer
	for _, path := range []string{vppStderrPath, filepath.Join(logDir, "vpp.log")} {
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
