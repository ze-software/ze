// Design: docs/research/vpp-deployment-reference.md -- managed VPP stub bundle helper for functional fixtures.
// Related: register_vpp_bundle.go -- shared bundle manifest constants and writer.

package fixture

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	vppEnvZeFolder     = "ZE_FOLDER"
	vppEnvTestRunDir   = "ZE_TEST_VPP_RUN_DIR"
	vppEnvTestSystemd  = "ZE_TEST_VPP_SYSTEMD"
	vppEnvTestExecCaps = "ZE_TEST_VPP_EXEC_CAPS"
	vppSystemdModeOn   = "on"

	// The folders of a real bundle. Ze gives VPP every engine and every driver that
	// it finds there, and then asks VPP whether it loaded them.
	vppStubPluginDir = "lib/vpp_plugins"
	vppStubEngineDir = "lib/vpp_crypto_engines"
	vppStubDriverDir = "lib/vpp_drivers"

	vppStubEngine = "native"
	vppStubDriver = "ige"
)

type vppStubBundle struct {
	folder    string
	runDir    string
	hostRoot  string
	pidFile   string
	argsFile  string
	logFile   string
	holdFile  string
	apiSock   string
	statsSock string
}

var vppStubPluginNames = []string{
	"acl_plugin.so",
	"af_packet_plugin.so",
	"dpdk_plugin.so",
	"gre_plugin.so",
	"ipsec_plugin.so",
	"lacp_plugin.so",
	"linux_cp_plugin.so",
	"linux_nl_plugin.so",
	"nat_plugin.so",
	"osi_plugin.so",
	"policer_plugin.so",
	"ppp_plugin.so",
	"pppoe_plugin.so",
	"tap_plugin.so",
	"urpf_plugin.so",
	"vrrp_plugin.so",
	"vxlan_plugin.so",
	"wireguard_plugin.so",
}

// vppStubBundleFiles answers the files of a bundle whose program is entry. ze only
// hashes the plugins, engines and drivers, and the stub names them in its answers.
func vppStubBundleFiles(entry []byte, engines, drivers []string) map[string][]byte {
	files := map[string][]byte{vppBundleStubEntryRel: entry}
	for _, plugin := range vppStubPluginNames {
		files[vppStubPluginDir+"/"+plugin] = []byte("stub-" + plugin)
	}
	for _, engine := range engines {
		files[vppStubEngineDir+"/"+engine+"_crypto_engine.so"] = []byte("stub-" + engine)
	}
	for _, driver := range drivers {
		files[vppStubDriverDir+"/"+driver+"_driver.so"] = []byte("stub-" + driver)
	}
	return files
}

// vppStubModuleArgs answers the shell words that tell the stub what it loaded: the
// startup.conf, the engines and the drivers. ze starts VPP with "-c <startup.conf>",
// so the file is the second argument of the entry script.
func vppStubModuleArgs(engines, drivers []string) string {
	var tb textbuf.Buffer
	tb.Str(" --startup-conf \"$2\"")
	for _, engine := range engines {
		tb.Str(" --crypto-engine ").Str(shellSingleQuote(engine))
	}
	for _, driver := range drivers {
		tb.Str(" --device-driver ").Str(shellSingleQuote(driver))
	}
	return tb.String()
}

func installVPPStubBundle(dir, apiSock, statsSock, stubLog string, deadline int, strict bool, extraArgs ...string) (*vppStubBundle, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("vpp stub bundle directory is empty")
	}
	if strings.TrimSpace(apiSock) == "" {
		return nil, errors.New("vpp stub bundle apiSock is empty")
	}
	if strings.TrimSpace(stubLog) == "" {
		return nil, errors.New("vpp stub bundle stubLog is empty")
	}
	if deadline <= 0 {
		return nil, fmt.Errorf("vpp stub bundle deadline must be positive, got %d", deadline)
	}

	folder := filepath.Join(dir, "bundle")
	bundleDir := filepath.Join(folder, actionVPPTest)
	runDir := filepath.Join(dir, "vpp-run")
	hostRoot := filepath.Join(dir, "host-root")
	procNetCore := filepath.Join(hostRoot, "proc", "sys", "net", "core")
	for _, sub := range []string{folder, bundleDir, runDir, procNetCore} {
		if err := os.MkdirAll(sub, 0o750); err != nil {
			return nil, fmt.Errorf("create vpp stub bundle directory %s: %w", sub, err)
		}
	}
	if err := os.WriteFile(filepath.Join(procNetCore, "rmem_max"), []byte("67108864\n"), 0o600); err != nil {
		return nil, fmt.Errorf("seed vpp stub rmem_max: %w", err)
	}

	b := &vppStubBundle{
		folder:    folder,
		runDir:    runDir,
		hostRoot:  hostRoot,
		pidFile:   filepath.Join(dir, "vpp-stub.pid"),
		argsFile:  filepath.Join(dir, "vpp-stub.args"),
		logFile:   filepath.Join(dir, "vpp-stub.logpath"),
		holdFile:  filepath.Join(dir, "vpp-stub.hold"),
		apiSock:   apiSock,
		statsSock: statsSock,
	}

	wrapper, err := b.wrapperScript(stubLog, deadline, strict, extraArgs...)
	if err != nil {
		return nil, err
	}

	filesData := vppStubBundleFiles(wrapper, []string{vppStubEngine}, []string{vppStubDriver})

	manifestJSON, err := buildVPPStubBundleManifest(vppcomp.PinnedBundleIdentity(), filesData)
	if err != nil {
		return nil, err
	}
	if err := writeStubBundleToDir(bundleDir, manifestJSON, filesData); err != nil {
		return nil, err
	}
	return b, nil
}

func (b *vppStubBundle) wrapperScript(stubLog string, deadline int, strict bool, extraArgs ...string) ([]byte, error) {
	leExe, err := exec.LookPath("le")
	if err != nil {
		return nil, fmt.Errorf("locate le executable for VPP stub wrapper: %w", err)
	}
	absLE, err := filepath.Abs(leExe)
	if err != nil {
		return nil, err
	}

	var tb textbuf.Buffer
	tb.Str("#!/bin/sh\n").
		Str("trap 'exit 0' TERM INT\n").
		Str("while [ -e ").Str(shellSingleQuote(b.holdFile)).Str(" ]; do\n").
		Str("  sleep 0.1\n").
		Str("done\n").
		Str("printf '%s\\n' \"$$\" > ").Str(shellSingleQuote(b.pidFile)).Byte('\n').
		Str("LOG_PATH=").Str(shellSingleQuote(stubLog)).Byte('\n').
		Str("if [ -s ").Str(shellSingleQuote(b.logFile)).Str(" ]; then\n").
		Str("  LOG_PATH=$(tr -d '\\r\\n' < ").Str(shellSingleQuote(b.logFile)).Str(")\n").
		Str("fi\n").
		Str("rm -f ").Str(shellSingleQuote(b.apiSock))
	if b.statsSock != "" {
		tb.Byte(' ').Str(shellSingleQuote(b.statsSock))
	}
	tb.Byte('\n').
		Str("set -- test vpp stub --socket ").Str(shellSingleQuote(b.apiSock)).
		Str(" --log \"$LOG_PATH\" --deadline ").Int(int64(deadline)).Str(" -v").
		Str(vppStubModuleArgs([]string{vppStubEngine}, []string{vppStubDriver}))
	if b.statsSock != "" {
		tb.Str(" --stats-socket ").Str(shellSingleQuote(b.statsSock))
	}
	if strict {
		tb.Str(" --strict")
	}
	for _, arg := range extraArgs {
		tb.Byte(' ').Str(shellSingleQuote(arg))
	}
	tb.Byte('\n').
		Str("if [ -f ").Str(shellSingleQuote(b.argsFile)).Str(" ]; then\n").
		Str("  while IFS= read -r _arg || [ -n \"$_arg\" ]; do\n").
		Str("    if [ -n \"$_arg\" ]; then\n").
		Str("      set -- \"$@\" \"$_arg\"\n").
		Str("    fi\n").
		Str("  done < ").Str(shellSingleQuote(b.argsFile)).Byte('\n').
		Str("fi\n").
		Str("exec ").Str(shellSingleQuote(absLE)).Str(" \"$@\"\n")
	return []byte(tb.String()), nil
}

func buildVPPStubBundleManifest(pin vppcomp.BundlePin, filesData map[string][]byte) ([]byte, error) {
	manifest := &programbundle.Manifest{
		SchemaVersion: programbundle.ManifestSchemaVersion,
		Name:          actionVPPTest,
		Version:       pin.Version,
		SourceCommit:  pin.SourceCommit,
		PatchDigest:   pin.PatchDigest,
		Arch:          "amd64",
		Platform:      vppTelPoolDefault,
		Entry:         vppBundleStubEntryRel,
		PluginDir:     vppStubPluginDir,
	}

	rels := make([]string, 0, len(filesData))
	for rel := range filesData {
		rels = append(rels, rel)
	}
	slices.Sort(rels)
	for _, rel := range rels {
		content := filesData[rel]
		mode := uint32(0o600)
		if rel == vppBundleStubEntryRel {
			mode = 0o700
		}
		sum := sha256.Sum256(content)
		manifest.Files = append(manifest.Files, programbundle.ManifestFile{
			Path:   rel,
			Type:   programbundle.EntryTypeFile,
			Mode:   mode,
			Size:   int64(len(content)),
			SHA256: hex.EncodeToString(sum[:]),
		})
	}
	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(manifestJSON, '\n'), nil
}

func (b *vppStubBundle) envValues() map[string]string {
	sysctlRoot := filepath.Join(b.hostRoot, "proc", "sys")
	return map[string]string{
		vppEnvZeFolder:            b.folder,
		vppEnvTestRunDir:          b.runDir,
		vppEnvTestSystemd:         vppSystemdModeOff,
		vppEnvTestExecCaps:        "ok",
		"ZE_TEST_SYSCTL_ROOT":     sysctlRoot,
		"ZE_TEST_VPP_SYSCTL_ROOT": sysctlRoot,
	}
}

func (b *vppStubBundle) stopRunningStub(hold bool) {
	if b == nil {
		return
	}
	if hold {
		_ = os.WriteFile(b.holdFile, nil, 0o600)
	}
	stopStubPID(b.pidFile)
	_ = os.Remove(b.pidFile)
	_ = os.Remove(b.apiSock)
	if b.statsSock != "" {
		_ = os.Remove(b.statsSock)
	}
}

func stopStubPID(pidFile string) {
	data, err := os.ReadFile(pidFile) //nolint:gosec // fixture-owned pid file inside temp dir
	if err != nil {
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return
	}
	if pid <= 0 {
		return
	}
	_ = syscall.Kill(pid, syscall.SIGTERM)
	for range 40 {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
}

func (b *vppStubBundle) setLogAndArgs(stubLog string, args ...string) error {
	if err := writeStubControlFile(b.logFile, []byte(stubLog+"\n")); err != nil {
		return err
	}
	return b.setExtraArgs(args...)
}

func (b *vppStubBundle) setExtraArgs(args ...string) error {
	if len(args) == 0 {
		err := os.Remove(b.argsFile)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var tb textbuf.Buffer
	for _, arg := range args {
		tb.Str(arg).Byte('\n')
	}
	return writeStubControlFile(b.argsFile, []byte(tb.String()))
}

func (b *vppStubBundle) releaseHold() error {
	err := os.Remove(b.holdFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func writeStubControlFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
