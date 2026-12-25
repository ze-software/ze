// Design: docs/architecture/testing/qemu-integration.md -- a proof that boots an image
// Overview: actions.go -- the area table that reaches this run
// Related: containerboot.go -- the container boot proof whose structure and self-skip contract this mirrors
// Related: hugepages.go -- the proof whose settings and machinery this run reuses
// Related: boot.go -- the virtual machine helpers (startConsole, qemuArgs, stopVM, consoleTail)
// Related: install_storage_grow.go -- direct Go SSH client pattern for appliance commands
//
// container_store.go proves end-to-end ext4 project-quota storage enforcement
// for container writable layers and persistent volumes on a booted appliance
// image (spec-container-8-capped-storage AC-1, AC-3, AC-4, AC-5; A-3).
//
// This run builds a host ze, cross-compiles the target-arch static
// ze-containerprobe binary, serves it as library/probe:latest from an
// in-process ociregistry on 127.0.0.1:0 (AuthNone, because ociregistry's
// default bearer realm advertises 127.0.0.1 which inside QEMU points at the
// guest rather than host 10.0.2.2), and boots a seeded appliance image twice
// on the same disk:
//
// Boot 1:
//   1. Fetches `probe` from the host mirror at 10.0.2.2:<port>.
//   2. Waits until `app` reaches state `running`.
//   3. Verifies `show container store | json` reports `caps-enforced: true`
//      and a writable layer entry for `app` with `size == 2097152` (2 MiB).
//   4. Verifies `show container volume list | json` reports `app`/`data` with
//      `size == 1048576` (1 MiB) and `state == "in-use"`.
//   5. Verifies `show doctor | json` reports none of
//      `doctor-container-kernel-quota-unavailable`,
//      `doctor-container-kernel-quota-unknown`,
//      `doctor-container-storage-quota-unavailable`, or
//      `doctor-container-storage-quota-unknown`.
//   6. Runs `ze-containerprobe fill /big 4194304` inside `app` and verifies a
//      non-zero exit mentioning quota exceeded or EDQUOT.
//   7. Runs `ze-containerprobe fill /data/big 2097152` inside `app` and
//      verifies a non-zero exit mentioning quota exceeded or EDQUOT.
//   8. Verifies `show doctor | json` reports a `doctor-container-storage-full`
//      warning.
//   9. Clears the writable layer (`clear container layer name app | json`) and
//      verifies `cleared: true` and `restarted: true`.
//
// Boot 2 (same disk image after clean VM 1 shutdown):
//  10. Verifies `show container store | json` still reports
//      `caps-enforced: true`.
//  11. Waits until `app` reaches state `running`.
//  12. Verifies `show container volume list | json` still reports `app`/`data`
//      with `size == 1048576` and `state == "in-use"`.

package testqemu

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/ociregistry"
	"github.com/ze-software/ze/internal/test/runner"
)

// ContainerStoreReportPrefix opens every line the container store proof
// prints. It is the prefix test/appliance/container-store-qemu.ci matches.
const ContainerStoreReportPrefix = "APPLIANCE-CONTAINER-STORE-QEMU: "

const (
	containerStoreInstance       = "app"
	containerStoreVolume         = "data"
	containerStoreVolumeStateUse = "in-use"
	containerStoreLayerMiB       = 2
	containerStoreVolumeMiB      = 1
	containerStoreLayerCapBytes  = uint64(containerStoreLayerMiB) << 20
	containerStoreVolumeCapBytes = uint64(containerStoreVolumeMiB) << 20

	containerStoreQueryStore   = "show container store | json"
	containerStoreQueryList    = "show container list | json"
	containerStoreQueryVolumes = "show container volume list | json"
	containerStoreQueryDoctor  = "show doctor | json"
	containerStoreCreateImage  = "create container image reference probe | json"
	containerStoreClearLayer   = "clear container layer name app | json"
	containerStoreFillLayer    = `request container shell name app command "/ze-containerprobe fill /big 4194304"`
	containerStoreFillVolume   = `request container shell name app command "/ze-containerprobe fill /data/big 2097152"`

	containerStoreProbeBinary     = "ze-containerprobe"
	containerStoreProbeRepository = "library/probe"
	containerStoreProbeTag        = "latest"
	containerStoreRegistryHost    = "10.0.2.2"
	containerStoreStateRunning    = "running"
	containerStoreSeverityWarning = "warning"
	containerStorePhaseBoot1      = "boot 1"
	containerStorePhaseBoot2      = "boot 2"
	containerStoreFetchTimeout    = 2 * time.Minute
	containerStoreCmdTimeout      = 45 * time.Second
)

// The container plugin's doctor codes this proof reads.
//
// enumeration: exempt (this proof reads the five codes its capped store must clear or raise; the plugin's other codes report conditions the proof never sets up, and le does not link the plugin, whose code table is unexported)
const (
	codeContainerKernelQuotaUnavailable  = "doctor-container-kernel-quota-unavailable"
	codeContainerKernelQuotaUnknown      = "doctor-container-kernel-quota-unknown"
	codeContainerStorageQuotaUnavailable = "doctor-container-storage-quota-unavailable"
	codeContainerStorageQuotaUnknown     = "doctor-container-storage-quota-unknown"
	codeContainerStorageFull             = "doctor-container-storage-full"
)

// containerStoreLayerTime fixes the probe tar entry timestamp so repeated runs
// build an identical layer digest.
var containerStoreLayerTime = time.Date(2026, time.November, 17, 0, 0, 0, 0, time.UTC)

// ContainerStoreReport is one run of the appliance container capped-storage
// proof.
type ContainerStoreReport struct {
	Verdict     Verdict  `json:"verdict"`
	Reason      string   `json:"reason,omitempty"`
	Arch        string   `json:"arch"`
	Accelerator string   `json:"accelerator"`
	Seed        string   `json:"seed"`
	ConsoleTail []string `json:"console-tail,omitempty"`
}

// Text renders the run for a person: one prefixed verdict line, then the
// serial console tail when the appliance failed to answer under hardware
// acceleration.
func (r ContainerStoreReport) Text() string {
	var tb textbuf.Buffer
	tb.Str(ContainerStoreReportPrefix)

	switch r.Verdict {
	case VerdictPass:
		tb.Str("PASS appliance enforces container layer and volume project quotas across writes, doctor, layer clear, and reboot\n")
		return tb.String()
	case VerdictSkip:
		tb.Str("SKIP ").Str(r.Reason).Byte('\n')
		return tb.String()
	case VerdictFail, VerdictUnspecified:
		tb.Str("FAIL ").Str(r.Reason).Byte('\n')
	default:
		panic("BUG: invalid container store verdict")
	}

	if len(r.ConsoleTail) > 0 {
		tb.Str("  serial console tail:\n")
		for _, line := range r.ConsoleTail {
			tb.Str("    ").Str(line).Byte('\n')
		}
	}
	return tb.String()
}

// ContainerStore is one run of the appliance container capped-storage proof.
// It reuses Hugepages for settings, prerequisites, host ze build, seeded image
// build, and QEMU arguments.
type ContainerStore struct {
	run *Hugepages
}

// newContainerStore builds a container-store proof configured over tree from
// the environment or defaults.
func newContainerStore(tree string) *ContainerStore {
	return &ContainerStore{run: newHugepages(tree)}
}

// Run performs the two-boot capped-storage proof. A missing prerequisite
// answers SKIP with exit 0; an operational setup fault answers an error.
func (c *ContainerStore) Run() (ContainerStoreReport, error) {
	report := ContainerStoreReport{Arch: c.run.Arch, Accelerator: accelerator()}
	if reason := c.run.missingPrerequisite(); reason != "" {
		report.Verdict = VerdictSkip
		report.Reason = reason
		return report, nil
	}
	if c.run.Arch == ArchARM64 {
		if !isFile(c.run.Bios) {
			report.Verdict = VerdictSkip
			report.Reason = firmwareSkipReason(c.run.Bios)
			return report, nil
		}
	}
	return c.execute(report)
}

func (c *ContainerStore) execute(report ContainerStoreReport) (ContainerStoreReport, error) {
	work, err := c.workDir()
	if err != nil {
		return report, err
	}
	if !c.run.Keep {
		defer os.RemoveAll(work) //nolint:errcheck // the run's verdict is what the caller reads
	}

	c.run.note("building the host ze...")
	host, err := c.run.buildHostZe(context.Background(), work)
	if err != nil {
		return report, err
	}

	c.run.note("cross-building ze-containerprobe...")
	probePath, err := c.buildProbeBinary(context.Background(), work)
	if err != nil {
		return report, err
	}

	c.run.note("starting in-process OCI registry...")
	reg, regPort, err := startContainerStoreRegistry(probePath, c.run.Arch)
	if err != nil {
		return report, err
	}
	defer reg.Close()

	base, err := os.ReadFile(filepath.Join(c.run.Tree, defaultSeedPath)) //nolint:gosec // a fixed path in the checkout
	if err != nil {
		return report, err
	}
	seed := containerStoreSeed(string(base), regPort)
	report.Seed = seed

	c.run.note("building the appliance image with a capped container seed...")
	image, err := buildSeededImage(c.run, host, filepath.Join(work, "appliances"), seed)
	if err != nil {
		return report, err
	}

	return c.runTwoBoots(report, image)
}

func (c *ContainerStore) workDir() (string, error) {
	parent := filepath.Join(c.run.Tree, "tmp", "appliance-container-store-qemu")
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return "", err
	}
	return os.MkdirTemp(parent, "run-")
}

// buildProbeBinary cross-compiles the standalone static Linux probe binary
// packaged as /ze-containerprobe inside library/probe:latest.
func (c *ContainerStore) buildProbeBinary(ctx context.Context, work string) (outPath string, err error) {
	outPath = filepath.Join(work, containerStoreProbeBinary)
	ctx, cancel := context.WithTimeout(ctx, hostBuildTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "go", goCommandBuild, "-o", outPath, "./internal/test/containerprobe") //nolint:gosec // path under this run's work directory
	cmd.Dir = c.run.Tree
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+guestOS, "GOARCH="+c.run.Arch)
	var out textbuf.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	owner, err := runner.StartServerProcess(cmd)
	if err != nil {
		return "", err
	}
	defer func() {
		err = errors.Join(owner.Close(), ctx.Err())
		if err != nil {
			outPath = ""
			var tb textbuf.Buffer
			err = errors.New(tb.Str("containerprobe build failed (").Err(err).Str("):\n").Str(out.String()).String())
		}
	}()
	<-owner.Done()
	return outPath, nil
}

// startContainerStoreRegistry launches an anonymous in-process OCI registry
// on 127.0.0.1:0 and publishes library/probe:latest carrying probePath.
// AuthNone is used because ociregistry's default bearer realm advertises
// 127.0.0.1:<port>, which inside QEMU points at the guest instead of 10.0.2.2.
func startContainerStoreRegistry(probePath, arch string) (*ociregistry.Registry, int, error) {
	server, err := ociregistry.Start(ociregistry.Options{
		Auth:   ociregistry.AuthNone,
		Listen: "127.0.0.1:0",
	})
	if err != nil {
		return nil, 0, err
	}
	if err := putContainerStoreProbeImage(server, probePath, arch); err != nil {
		server.Close()
		return nil, 0, err
	}
	_, portText, err := net.SplitHostPort(server.Host())
	if err != nil {
		server.Close()
		return nil, 0, err
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		server.Close()
		return nil, 0, err
	}
	return server, port, nil
}

// putContainerStoreProbeImage packs probePath as /ze-containerprobe inside
// library/probe:latest using the same PAX tar and OCI config shape as
// containerRegistryProbeImage in internal/test/fixture.
func putContainerStoreProbeImage(server *ociregistry.Registry, probePath, arch string) error {
	program, err := os.ReadFile(probePath) //nolint:gosec // probe binary built by this run
	if err != nil {
		return err
	}
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	header := &tar.Header{
		Name:     containerStoreProbeBinary,
		Typeflag: tar.TypeReg,
		Mode:     0o755,
		Size:     int64(len(program)),
		Uid:      0,
		Gid:      0,
		ModTime:  containerStoreLayerTime,
		Format:   tar.FormatPAX,
	}
	if err := writer.WriteHeader(header); err != nil {
		return err
	}
	if _, err := writer.Write(program); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	sum := sha256.Sum256(archive.Bytes())
	config, err := json.Marshal(map[string]any{
		"architecture": arch,
		"os":           guestOS,
		"config": map[string]any{
			"Entrypoint": []string{"/" + containerStoreProbeBinary},
			"Cmd":        []string{"run"},
			"Env":        []string{"PATH=/"},
			"WorkingDir": "/",
		},
		"rootfs": map[string]any{
			"type":     "layers",
			"diff_ids": []string{"sha256:" + hex.EncodeToString(sum[:])},
		},
	})
	if err != nil {
		return err
	}
	_, err = server.PutImage(containerStoreProbeRepository, containerStoreProbeTag, ociregistry.Image{
		Architecture: arch,
		Layers:       []ociregistry.Layer{{MediaType: ociregistry.MediaOCILayerTar, Content: archive.Bytes()}},
		Config:       config,
	})
	return err
}

// containerStoreSeed appends the registry mirror and capped container
// configuration to the default appliance seed.
func containerStoreSeed(base string, registryPort int) string {
	var tb textbuf.Buffer
	tb.Str(base).Byte('\n')
	tb.Str("set container registry docker.io transport http\n")
	tb.Str("set container registry docker.io source-address auto\n")
	tb.Str("set container registry docker.io mirror address ").Str(containerStoreRegistryHost).Byte('\n')
	tb.Str("set container registry docker.io mirror port ").Int(int64(registryPort)).Byte('\n')
	tb.Str("set container registry docker.io mirror source-address auto\n")
	tb.Str("set container instance ").Str(containerStoreInstance).Str(" image probe\n")
	tb.Str("set container instance ").Str(containerStoreInstance).Str(" storage ").Int(containerStoreLayerMiB).Byte('\n')
	tb.Str("set container instance ").Str(containerStoreInstance).Str(" volume ").Str(containerStoreVolume).Str(" destination /data\n")
	tb.Str("set container instance ").Str(containerStoreInstance).Str(" volume ").Str(containerStoreVolume).Str(" size ").Int(containerStoreVolumeMiB).Byte('\n')
	return tb.String()
}

func (c *ContainerStore) runTwoBoots(report ContainerStoreReport, image string) (ContainerStoreReport, error) {
	plan, err := c.run.plan()
	if err != nil {
		return report, err
	}
	port := c.run.SSHPort
	if port == 0 {
		picked, pickErr := reserveForwardPort()
		if pickErr != nil {
			return report, pickErr
		}
		port = picked
	}
	argv := c.run.qemuArgs(image, port, plan)

	c.run.note("booting appliance (boot 1)...")
	console1, err := c.run.startConsole(image, port)
	if err != nil {
		return report, err
	}
	noAnswer, failReason, err := c.runBoot1(port, argv, console1)
	console1.Close() //nolint:errcheck // VM 1 has stopped writing to it
	if err != nil {
		return report, err
	}
	if noAnswer != "" {
		return containerStoreNoAnswer(report, console1.Name(), noAnswer), nil
	}
	if failReason != "" {
		report.Verdict = VerdictFail
		report.Reason = failReason
		report.ConsoleTail = consoleTail(console1.Name())
		return report, nil
	}

	c.run.note("rebooting appliance on the same disk (boot 2)...")
	console2, err := os.Create(filepath.Join(filepath.Dir(image), "ze-container-store-boot2-"+strconv.Itoa(port)+".log")) //nolint:gosec // path under this run's work directory
	if err != nil {
		return report, err
	}
	noAnswer, failReason, err = c.runBoot2(port, argv, console2)
	console2.Close() //nolint:errcheck // VM 2 has stopped writing to it
	if err != nil {
		return report, err
	}
	if noAnswer != "" {
		return containerStoreNoAnswer(report, console2.Name(), noAnswer), nil
	}
	if failReason != "" {
		report.Verdict = VerdictFail
		report.Reason = failReason
		report.ConsoleTail = consoleTail(console2.Name())
		return report, nil
	}

	report.Verdict = VerdictPass
	return report, nil
}

func (c *ContainerStore) startVM(argv []string, console *os.File) (*exec.Cmd, error) {
	vm := exec.CommandContext(context.Background(), qemuBinary(c.run.Arch), argv...) //nolint:gosec // argv built by this package
	vm.Stdout = console
	vm.Stderr = console
	if err := vm.Start(); err != nil {
		return nil, err
	}
	return vm, nil
}

// runBoot1 executes steps 1 through 9 on the initial boot and stops VM 1
// before returning so Boot 2 has exclusive access to the disk image.
func (c *ContainerStore) runBoot1(port int, argv []string, console *os.File) (noAnswer, failReason string, err error) {
	vm, err := c.startVM(argv, console)
	if err != nil {
		return "", "", err
	}
	defer stopVM(vm)

	_, lastErr := c.askJSON(port, containerStoreQueryStore)
	if lastErr != "" {
		return lastErr, "", nil
	}

	out, stderr, code, err := c.sshExec(context.Background(), port, containerStoreFetchTimeout, containerStoreCreateImage)
	if err != nil {
		return "", "boot 1: image fetch SSH failed: " + err.Error(), nil
	}
	if code != 0 {
		return "", "boot 1: image fetch exited " + strconv.Itoa(code) + ": " + combinedOutput(out, stderr), nil
	}
	if !json.Valid([]byte(out)) {
		return "", "boot 1: image fetch returned non-JSON: " + strings.TrimSpace(out), nil
	}

	if reason := c.waitContainerRunning(port, containerStorePhaseBoot1); reason != "" {
		return "", reason, nil
	}
	if reason := c.checkJSON(port, containerStoreQueryStore, judgeContainerStoreTotals, containerStorePhaseBoot1); reason != "" {
		return "", reason, nil
	}
	if reason := c.checkJSON(port, containerStoreQueryVolumes, judgeContainerVolume, containerStorePhaseBoot1); reason != "" {
		return "", reason, nil
	}
	if reason := c.checkJSON(port, containerStoreQueryDoctor, judgeQuotaDoctor, containerStorePhaseBoot1); reason != "" {
		return "", reason, nil
	}

	out, stderr, code, err = c.sshExec(context.Background(), port, containerStoreCmdTimeout, containerStoreFillLayer)
	if err != nil {
		return "", "boot 1: layer fill SSH failed: " + err.Error(), nil
	}
	if reason := judgeQuotaExceededOutput(out, stderr, code); reason != "" {
		return "", "boot 1: writable layer cap check: " + reason, nil
	}

	out, stderr, code, err = c.sshExec(context.Background(), port, containerStoreCmdTimeout, containerStoreFillVolume)
	if err != nil {
		return "", "boot 1: volume fill SSH failed: " + err.Error(), nil
	}
	if reason := judgeQuotaExceededOutput(out, stderr, code); reason != "" {
		return "", "boot 1: volume cap check: " + reason, nil
	}

	if reason := c.checkJSON(port, containerStoreQueryDoctor, judgeQuotaDoctorHasStorageFull, containerStorePhaseBoot1); reason != "" {
		return "", reason, nil
	}
	if reason := c.checkJSON(port, containerStoreClearLayer, func(raw string) string {
		return judgeClearLayerAnswer(raw, containerStoreInstance)
	}, containerStorePhaseBoot1); reason != "" {
		return "", reason, nil
	}
	return "", "", nil
}

// runBoot2 executes steps 10 through 12 on the same disk image after VM 1
// stopped cleanly.
func (c *ContainerStore) runBoot2(port int, argv []string, console *os.File) (noAnswer, failReason string, err error) {
	vm, err := c.startVM(argv, console)
	if err != nil {
		return "", "", err
	}
	defer stopVM(vm)

	storeRaw, lastErr := c.askJSON(port, containerStoreQueryStore)
	if lastErr != "" {
		return lastErr, "", nil
	}
	if reason := judgeContainerStoreCapsEnforced(storeRaw); reason != "" {
		return "", "boot 2: " + reason, nil
	}
	if reason := c.waitContainerRunning(port, containerStorePhaseBoot2); reason != "" {
		return "", reason, nil
	}
	if reason := c.checkJSON(port, containerStoreQueryVolumes, judgeContainerVolume, containerStorePhaseBoot2); reason != "" {
		return "", reason, nil
	}
	return "", "", nil
}

func (c *ContainerStore) checkJSON(port int, query string, judge func(string) string, phase string) string {
	out, stderr, code, err := c.sshExec(context.Background(), port, containerStoreCmdTimeout, query)
	if err != nil {
		return phase + ": `" + query + "` SSH failed: " + err.Error()
	}
	if code != 0 {
		return phase + ": `" + query + "` exited " + strconv.Itoa(code) + ": " + combinedOutput(out, stderr)
	}
	if reason := judge(out); reason != "" {
		return phase + ": " + reason
	}
	return ""
}

func (c *ContainerStore) askJSON(port int, query string) (string, string) {
	end := time.Now().Add(c.run.Deadline)
	var lastError string
	for {
		out, stderr, code, err := c.sshExec(context.Background(), port, sshAttemptMax, query)
		switch {
		case err != nil:
			lastError = err.Error()
		case code != 0:
			lastError = "exit " + strconv.Itoa(code) + ": " + combinedOutput(out, stderr)
		case json.Valid([]byte(out)):
			return out, ""
		default:
			lastError = "answered, not JSON: " + strings.TrimSpace(out)
		}
		if !time.Now().Before(end) {
			return "", lastError
		}
		time.Sleep(sshRetryPause)
	}
}

func (c *ContainerStore) waitContainerRunning(port int, phase string) string {
	end := time.Now().Add(c.run.Deadline)
	var lastReason string
	for {
		out, stderr, code, err := c.sshExec(context.Background(), port, sshAttemptMax, containerStoreQueryList)
		switch {
		case err != nil:
			lastReason = err.Error()
		case code != 0:
			lastReason = "exit " + strconv.Itoa(code) + ": " + combinedOutput(out, stderr)
		default:
			reason := judgeContainerRunning(out, containerStoreInstance)
			if reason == "" {
				return ""
			}
			lastReason = reason
		}
		if !time.Now().Before(end) {
			return phase + ": container " + containerStoreInstance + " did not reach running: " + lastReason
		}
		time.Sleep(sshRetryPause)
	}
}

// sshExec executes one CLI command on the booted appliance over SSH and
// distinguishes transport/auth errors (err != nil) from remote non-zero exit
// statuses (exitCode != 0, err == nil).
func (c *ContainerStore) sshExec(ctx context.Context, port int, timeout time.Duration, command string) (stdout, stderr string, exitCode int, err error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	address := net.JoinHostPort(forwardHost, strconv.Itoa(port))
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", address)
	if err != nil {
		return "", "", 0, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		if setErr := conn.SetDeadline(deadline); setErr != nil {
			conn.Close() //nolint:errcheck // deadline error is primary
			return "", "", 0, setErr
		}
	}
	config := &ssh.ClientConfig{
		User: SSHUser,
		Auth: []ssh.AuthMethod{ssh.Password(c.run.SSHPass)},
		// #nosec G106 -- connects only to this run's loopback forward for a fresh appliance image key.
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         5 * time.Second,
	}
	transport, channels, requests, err := ssh.NewClientConn(conn, address, config)
	if err != nil {
		conn.Close() //nolint:errcheck // auth error is primary
		return "", "", 0, err
	}
	client := ssh.NewClient(transport, channels, requests)
	defer client.Close() //nolint:errcheck // best-effort close after command completion

	session, err := client.NewSession()
	if err != nil {
		return "", "", 0, err
	}
	defer session.Close() //nolint:errcheck // best-effort close after command completion

	var outBuf, errBuf textbuf.Buffer
	session.Stdout = &outBuf
	session.Stderr = &errBuf
	runErr := session.Run(command)
	if runErr == nil {
		return outBuf.String(), errBuf.String(), 0, nil
	}
	if exitErr, ok := errors.AsType[*ssh.ExitError](runErr); ok {
		return outBuf.String(), errBuf.String(), exitErr.ExitStatus(), nil
	}
	return outBuf.String(), errBuf.String(), 0, runErr
}

func combinedOutput(out, stderr string) string {
	trimmedOut := strings.TrimSpace(out)
	trimmedErr := strings.TrimSpace(stderr)
	if trimmedOut == "" {
		return trimmedErr
	}
	if trimmedErr == "" {
		return trimmedOut
	}
	var tb textbuf.Buffer
	return tb.Str(trimmedOut).Str(" | stderr: ").Str(trimmedErr).String()
}

type storeLayerEntry struct {
	Instance string `json:"instance"`
	Digest   string `json:"digest"`
	Size     uint64 `json:"size"`
	Used     uint64 `json:"used"`
}

type storeTotalsDoc struct {
	CapsEnforced bool              `json:"caps-enforced"`
	Layers       []storeLayerEntry `json:"layers"`
}

type volumeListEntry struct {
	Instance string `json:"instance"`
	Name     string `json:"name"`
	Size     uint64 `json:"size"`
	Used     uint64 `json:"used"`
	State    string `json:"state"`
}

type containerListEntry struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

type clearLayerDoc struct {
	Name      string `json:"name"`
	Cleared   bool   `json:"cleared"`
	Restarted bool   `json:"restarted"`
}

func invalidJSONReason(query string, err error) string {
	var tb textbuf.Buffer
	return tb.Str("`").Str(query).Str("` returned invalid JSON: ").Str(err.Error()).String()
}

func judgeContainerStoreCapsEnforced(raw string) string {
	var doc storeTotalsDoc
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return invalidJSONReason(containerStoreQueryStore, err)
	}
	if !doc.CapsEnforced {
		return "`" + containerStoreQueryStore + "` reported caps-enforced=false"
	}
	return ""
}

func judgeContainerStoreTotals(raw string) string {
	var doc storeTotalsDoc
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return invalidJSONReason(containerStoreQueryStore, err)
	}
	if !doc.CapsEnforced {
		return "`" + containerStoreQueryStore + "` reported caps-enforced=false"
	}
	for _, layer := range doc.Layers {
		if layer.Instance != containerStoreInstance {
			continue
		}
		if layer.Size != containerStoreLayerCapBytes {
			var tb textbuf.Buffer
			return tb.Str("layer for ").Str(containerStoreInstance).Str(" has size=").Uint(layer.Size).Str(", want ").Uint(containerStoreLayerCapBytes).String()
		}
		return ""
	}
	var tb textbuf.Buffer
	return tb.Str("`").Str(containerStoreQueryStore).Str("` omitted a layer entry for ").Str(containerStoreInstance).String()
}

func judgeContainerVolume(raw string) string {
	var volumes []volumeListEntry
	if err := json.Unmarshal([]byte(raw), &volumes); err != nil {
		return invalidJSONReason(containerStoreQueryVolumes, err)
	}
	for _, vol := range volumes {
		if vol.Instance != containerStoreInstance {
			continue
		}
		if vol.Name != containerStoreVolume {
			continue
		}
		if vol.Size != containerStoreVolumeCapBytes {
			var tb textbuf.Buffer
			return tb.Str("volume ").Str(containerStoreInstance).Byte('/').Str(containerStoreVolume).Str(" has size=").Uint(vol.Size).Str(", want ").Uint(containerStoreVolumeCapBytes).String()
		}
		if vol.State != containerStoreVolumeStateUse {
			var tb textbuf.Buffer
			return tb.Str("volume ").Str(containerStoreInstance).Byte('/').Str(containerStoreVolume).Str(" has state=").Quoted(vol.State).Str(", want ").Quoted(containerStoreVolumeStateUse).String()
		}
		return ""
	}
	var tb textbuf.Buffer
	return tb.Str("`").Str(containerStoreQueryVolumes).Str("` omitted volume ").Str(containerStoreInstance).Byte('/').Str(containerStoreVolume).String()
}

func judgeContainerRunning(raw, wantName string) string {
	var rows []containerListEntry
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		return "invalid JSON: " + err.Error()
	}
	for _, row := range rows {
		if row.Name != wantName {
			continue
		}
		if row.State == containerStoreStateRunning {
			return ""
		}
		var tb textbuf.Buffer
		tb.Str("state=").Quoted(row.State)
		if row.Reason != "" {
			tb.Str(" reason=").Quoted(row.Reason)
		}
		return tb.String()
	}
	return "container " + wantName + " absent from list"
}

func judgeQuotaDoctor(raw string) string {
	var doc doctorDocument
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return invalidJSONReason(containerStoreQueryDoctor, err)
	}
	if doc.Diagnostics == nil {
		return "`" + containerStoreQueryDoctor + "` omitted a diagnostics array"
	}
	var found []string
	for _, entry := range doc.Diagnostics {
		switch entry.Code {
		case codeContainerKernelQuotaUnavailable,
			codeContainerKernelQuotaUnknown,
			codeContainerStorageQuotaUnavailable,
			codeContainerStorageQuotaUnknown:
			found = append(found, entry.Code+": "+entry.Message)
		}
	}
	if len(found) > 0 {
		return "unexpected container quota doctor finding(s): " + strings.Join(found, "; ")
	}
	return ""
}

func judgeQuotaDoctorHasStorageFull(raw string) string {
	var doc doctorDocument
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return invalidJSONReason(containerStoreQueryDoctor, err)
	}
	if doc.Diagnostics == nil {
		return "`" + containerStoreQueryDoctor + "` omitted a diagnostics array"
	}
	for _, entry := range doc.Diagnostics {
		if entry.Code != codeContainerStorageFull {
			continue
		}
		if entry.Severity != containerStoreSeverityWarning {
			var tb textbuf.Buffer
			return tb.Str(codeContainerStorageFull).Str(" had severity ").Quoted(entry.Severity).Str(", want ").Quoted(containerStoreSeverityWarning).String()
		}
		return ""
	}
	return "`" + containerStoreQueryDoctor + "` did not report " + codeContainerStorageFull
}

func judgeQuotaExceededOutput(stdout, stderr string, exitCode int) string {
	if exitCode == 0 {
		return "expected non-zero exit status, got 0 (output: " + combinedOutput(stdout, stderr) + ")"
	}
	combined := combinedOutput(stdout, stderr)
	lower := strings.ToLower(combined)
	if strings.Contains(lower, "quota exceeded") {
		return ""
	}
	if strings.Contains(lower, "edquot") {
		return ""
	}
	return "exited " + strconv.Itoa(exitCode) + " without quota exceeded or EDQUOT: " + combined
}

func judgeClearLayerAnswer(raw, wantName string) string {
	var doc clearLayerDoc
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return invalidJSONReason(containerStoreClearLayer, err)
	}
	if doc.Name != wantName {
		return "clear layer returned name=" + strconv.Quote(doc.Name) + ", want " + strconv.Quote(wantName)
	}
	if !doc.Cleared {
		return "clear layer returned cleared=false"
	}
	if !doc.Restarted {
		return "clear layer returned restarted=false"
	}
	return ""
}

func containerStoreNoAnswer(report ContainerStoreReport, consolePath, lastError string) ContainerStoreReport {
	detail := "no container-store ssh error captured"
	if lastError != "" {
		detail = "last ssh error: " + lastError
	}

	var tb textbuf.Buffer
	if Hardware(report.Accelerator) {
		report.Verdict = VerdictFail
		report.Reason = tb.Str("`").Str(containerStoreQueryStore).Str("` never answered (accel=").
			Str(report.Accelerator).Str("); ").Str(detail).String()
		report.ConsoleTail = consoleTail(consolePath)
		return report
	}

	report.Verdict = VerdictSkip
	report.Reason = tb.Str("appliance did not answer within the timeout (accel=").
		Str(report.Accelerator).Str(", software emulation); ").Str(detail).String()
	return report
}
