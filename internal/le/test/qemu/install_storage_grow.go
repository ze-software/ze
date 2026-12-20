// Design: docs/architecture/testing/qemu-integration.md -- the appliance storage growth proof
// Overview: actions.go -- the table that registers this action

package testqemu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	storageGrowReportPrefix    = "APPLIANCE-STORAGE-QEMU: "
	storageQueryCommand        = "show host | storage | json"
	storageDoctorQueryCommand  = "show doctor | json"
	storageGrowCommand         = "request system storage grow | json"
	storageKernelQueryCommand  = "show host | kernel | json"
	storageStatusQueryCommand  = "show host | status | json"
	storageCodeNotGrown        = "doctor-storage-not-grown"
	storageFixGrow             = "request system storage grow"
	storageAlreadyGrownMessage = "already uses the whole disk"
	storageGrowthGrown         = "grown"
	storageGrowthNotGrown      = "not-grown"
	storageQuotaUnknown        = "unknown"
	storageSeverityWarning     = "warning"
)

type persistentStorageJSON struct {
	Device          string `json:"device"`
	DiskBytes       uint64 `json:"disk-bytes"`
	PartitionBytes  uint64 `json:"partition-bytes"`
	FilesystemBytes uint64 `json:"filesystem-bytes"`
	Growth          string `json:"growth"`
	GrowthError     string `json:"growth-error"`
	ProjectQuota    string `json:"project-quota"`
}

type storageInfoJSON struct {
	Persistent *persistentStorageJSON `json:"persistent"`
}

type storageGrowResultJSON struct {
	Changed               bool   `json:"changed"`
	Message               string `json:"message"`
	Device                string `json:"device"`
	DiskBytes             uint64 `json:"disk-bytes"`
	PartitionBytesBefore  uint64 `json:"partition-bytes-before"`
	PartitionBytesAfter   uint64 `json:"partition-bytes-after"`
	FilesystemBytesBefore uint64 `json:"filesystem-bytes-before"`
	FilesystemBytesAfter  uint64 `json:"filesystem-bytes-after"`
	DurationMS            int64  `json:"duration-ms"`
}

type kernelBootTimeJSON struct {
	BootTimeUnix int64 `json:"boot-time-unix"`
}

type hostStatusUptimeJSON struct {
	UptimeSeconds uint64 `json:"uptime-seconds"`
}

// runApplianceStorageHere is the `./le test qemu appliance-storage` action:
// an appliance image copied to a larger disk boots, `ze doctor` reports the
// storage smaller than its disk, `request system storage grow` grows it
// idempotently, and the grown state survives a reboot.
func runApplianceStorageHere() (any, int) {
	options, err := DefaultInstallOptions(InstallKindHTTP)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"cannot configure the appliance storage growth proof",
			"a ZE_INSTALL setting is invalid; correct the named setting before retrying the storage growth proof",
			"./le test qemu appliance-storage"))
		return nil, 1
	}
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"cannot find the Ze checkout for the appliance storage growth proof",
			"the proof builds its image from the source checkout; set ZE_REPO_ROOT to that checkout before retrying",
			"ZE_REPO_ROOT=/path/to/ze ./le test qemu appliance-storage"))
		return nil, 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	report, err := NewInstaller(root, options).executeApplianceStorage(ctx)
	if err != nil {
		report.Verdict = InstallVerdictFail
		report.Reason = err.Error()
		report.line(storageGrowReportPrefix, "FAIL "+err.Error())
		leaction.ReportError(opererr.Wrap(err,
			"the appliance storage growth proof did not finish",
			"the image build, storage check, grow command or reboot check failed; correct the reported cause, then rerun while retaining the guest disk and serial log for diagnosis",
			"ZE_INSTALL_KEEP=1 ./le test qemu appliance-storage"))
		return &report, 1
	}
	return &report, installExitCode(&report)
}

func (installer *Installer) executeApplianceStorage(ctx context.Context) (report InstallReport, resultErr error) {
	report.Action, report.Arch = "appliance-storage", installer.Options.Arch
	report.Accelerator = installer.accelerator()
	report.Verdict = InstallVerdictFail
	if installer.Options.Arch != runtime.GOARCH {
		return report, errors.New("appliance storage growth proof requires a host of the image's architecture")
	}
	if installer.Options.Image != "" {
		return report, errors.New("appliance storage growth proof builds its own credentialed image; unset ZE_INSTALL_IMAGE")
	}
	if _, err := installer.ops.Look(installer.qemuBinary()); err != nil {
		report.Verdict = InstallVerdictSkip
		report.Reason = installer.qemuBinary() + " not found"
		report.line(storageGrowReportPrefix, "SKIP "+report.Reason)
		return report, nil
	}
	work, err := installer.ops.FS.MkdirTemp("", "ze-appliance-storage-")
	if err != nil {
		return report, err
	}
	if installer.Options.Keep {
		report.Retained = work
	} else {
		defer func() {
			resultErr = joinInstallCleanup(resultErr, func() error { return installer.ops.FS.RemoveAll(work) }, "remove appliance storage growth proof")
		}()
	}
	image, err := installer.prepareISOImage(ctx, work)
	if err != nil {
		return report, err
	}
	disk := filepath.Join(work, "target.img")
	if err := copyInstallFile(image.Image, disk); err != nil {
		return report, err
	}
	if err := extendInstallDisk(image.Image, disk); err != nil {
		return report, err
	}
	cert, err := os.ReadFile(filepath.Join(image.AppDir, "secrets", "tls", "cert.pem")) //nolint:gosec // Proof-owned named appliance.
	if err != nil {
		return report, err
	}
	token, err := os.ReadFile(filepath.Join(image.AppDir, "secrets", "update.token")) //nolint:gosec // Proof-owned updater identity.
	if err != nil {
		return report, err
	}
	defer clear(token)
	guest, err := installer.launchOTAGuest(ctx, work, disk, cert, string(token))
	if err != nil {
		return report, err
	}
	defer func() { resultErr = joinInstallCleanup(resultErr, guest.stop, "stop appliance storage growth guest") }()
	report.artifact("target-serial", guest.serial.Name(), 0)
	if _, err := guest.await(ctx, ""); err != nil {
		return report, err
	}

	doctorBefore, err := guest.ssh(ctx, storageDoctorQueryCommand)
	if err != nil {
		return report, err
	}
	if err := assertDoctorStorageNotGrown(doctorBefore); err != nil {
		return report, err
	}
	report.passed("doctor-not-grown", "show doctor reported warning doctor-storage-not-grown with grow fix")

	storageBefore, err := guest.ssh(ctx, storageQueryCommand)
	if err != nil {
		return report, err
	}
	if _, err := assertPersistentStorageNotGrown(storageBefore); err != nil {
		return report, err
	}
	report.passed("storage-not-grown", "show host | storage reported not-grown on larger disk")

	growRaw, err := guest.ssh(ctx, storageGrowCommand)
	if err != nil {
		return report, err
	}
	if err := assertStorageGrowChanged(growRaw); err != nil {
		return report, err
	}
	report.passed("storage-grow", "request system storage grow resized partition and filesystem")

	growSecondRaw, err := guest.ssh(ctx, storageGrowCommand)
	if err != nil {
		return report, err
	}
	if err := assertStorageGrowUnchanged(growSecondRaw); err != nil {
		return report, err
	}
	report.passed("storage-grow-idempotent", "second grow reported unchanged with already-grown message")

	storageAfter, err := guest.ssh(ctx, storageQueryCommand)
	if err != nil {
		return report, err
	}
	after, err := assertPersistentStorageGrown(storageAfter)
	if err != nil {
		return report, err
	}
	report.passed("storage-grown", "show host | storage reported grown after grow command")

	doctorAfter, err := guest.ssh(ctx, storageDoctorQueryCommand)
	if err != nil {
		return report, err
	}
	if err := assertDoctorStorageGrown(doctorAfter); err != nil {
		return report, err
	}
	report.passed("doctor-cleared", "show doctor no longer reported doctor-storage-not-grown")

	// AC-7's "enforced" assertion waits on
	// plan/post-release/features/spec-appliance-perm-format.md phase 3, which
	// formats /perm with prjquota. Until then, verify the kernel reported a
	// definite project-quota state rather than empty or unknown.
	if after.ProjectQuota == "" {
		return report, errors.New("show host | storage omitted project-quota state")
	}
	if after.ProjectQuota == storageQuotaUnknown {
		return report, errors.New("show host | storage reported project-quota as unknown")
	}
	report.passed("project-quota-reported", after.ProjectQuota)

	bootTimeBefore, uptimeBefore, err := guest.readBootMarker(ctx)
	if err != nil {
		return report, err
	}
	if err := guest.post(ctx, "/reboot"); err != nil {
		return report, err
	}
	if err := guest.awaitReboot(ctx, bootTimeBefore, uptimeBefore); err != nil {
		return report, err
	}

	storageReboot, err := guest.ssh(ctx, storageQueryCommand)
	if err != nil {
		return report, err
	}
	afterReboot, err := assertPersistentStorageGrown(storageReboot)
	if err != nil {
		return report, err
	}
	if err := assertPersistentSizesEqual(after, afterReboot, "after reboot"); err != nil {
		return report, err
	}
	doctorReboot, err := guest.ssh(ctx, storageDoctorQueryCommand)
	if err != nil {
		return report, err
	}
	if err := assertDoctorStorageGrown(doctorReboot); err != nil {
		return report, err
	}
	report.passed("storage-grown-after-reboot", "grown sizes and cleared doctor check survived reboot")
	report.line(storageGrowReportPrefix, "PASS doctor warned on larger disk, grow resized storage idempotently, doctor cleared, and grown sizes survived reboot")
	report.Verdict = InstallVerdictPass
	return report, nil
}

func extendInstallDisk(source, disk string) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if info.Size() > math.MaxInt64-installDiskExtraBytes {
		return fmt.Errorf("extended disk size for %s overflows int64", source)
	}
	return os.Truncate(disk, info.Size()+installDiskExtraBytes)
}

func (guest *otaGuest) readBootMarker(ctx context.Context) (bootTimeUnix int64, uptimeSeconds uint64, err error) {
	kernelRaw, err := guest.ssh(ctx, storageKernelQueryCommand)
	if err != nil {
		return 0, 0, err
	}
	bootTimeUnix, err = decodeKernelBootTime(kernelRaw)
	if err != nil {
		return 0, 0, err
	}
	if bootTimeUnix != 0 {
		return bootTimeUnix, 0, nil
	}
	statusRaw, err := guest.ssh(ctx, storageStatusQueryCommand)
	if err != nil {
		return 0, 0, err
	}
	uptimeSeconds, err = decodeHostUptime(statusRaw)
	if err != nil {
		return 0, 0, err
	}
	return 0, uptimeSeconds, nil
}

func (guest *otaGuest) awaitReboot(ctx context.Context, bootTimeBefore int64, uptimeBefore uint64) error {
	timeout := guest.installer.Options.BootTimeout
	if timeout == 0 {
		timeout = otaRebootTimeout
	}
	deadline, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var last error
	for deadline.Err() == nil {
		var done bool
		if bootTimeBefore == 0 {
			done, last = guest.pollRebootUptime(deadline, uptimeBefore)
		} else {
			done, last = guest.pollRebootBootTime(deadline, bootTimeBefore)
		}
		if done {
			return nil
		}
		// sleep(poll-interval): wait until SSH answers from a new boot, bounded by deadline.
		if err := guest.installer.ops.Sleep(deadline, time.Second); err != nil {
			return errors.Join(err, last)
		}
	}
	return errors.Join(deadline.Err(), last)
}

func (guest *otaGuest) pollRebootBootTime(ctx context.Context, bootTimeBefore int64) (bool, error) {
	raw, err := guest.ssh(ctx, storageKernelQueryCommand)
	if err != nil {
		return false, err
	}
	bootTime, err := decodeKernelBootTime(raw)
	if err != nil {
		return false, err
	}
	if bootTime == 0 {
		return false, errors.New("appliance reported zero boot-time-unix after reboot")
	}
	if bootTime == bootTimeBefore {
		return false, errors.New("appliance still reports the previous boot-time-unix")
	}
	return true, nil
}

func (guest *otaGuest) pollRebootUptime(ctx context.Context, uptimeBefore uint64) (bool, error) {
	raw, err := guest.ssh(ctx, storageStatusQueryCommand)
	if err != nil {
		return false, err
	}
	uptime, err := decodeHostUptime(raw)
	if err != nil {
		return false, err
	}
	if uptime < uptimeBefore {
		return true, nil
	}
	return false, errors.New("appliance uptime has not dropped after reboot")
}

func (installer *Installer) checkPersistentStorageGrown(ctx context.Context, sshPort int) error {
	raw, err := installer.sshRunCommand(ctx, sshPort, storageQueryCommand)
	if err != nil {
		return err
	}
	_, err = assertPersistentStorageGrown(raw)
	return err
}

func (installer *Installer) sshRunCommand(ctx context.Context, port int, command string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	config := &ssh.ClientConfig{
		User: installer.Options.SSHUser,
		Auth: []ssh.AuthMethod{ssh.Password(installer.Options.SSHPassword)},
		// #nosec G106 -- the client reaches only the installer-owned loopback forward for this private work tree's fresh appliance key.
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         5 * time.Second,
	}
	address := net.JoinHostPort(forwardHost, strconv.Itoa(port))
	connection, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", address)
	if err != nil {
		return "", err
	}
	deadline := time.Now().Add(10 * time.Second)
	if ctxDeadline, ok := ctx.Deadline(); ok {
		if ctxDeadline.Before(deadline) {
			deadline = ctxDeadline
		}
	}
	if err := connection.SetDeadline(deadline); err != nil {
		connection.Close() //nolint:errcheck // The deadline failure is the primary error.
		return "", err
	}
	transport, channels, requests, err := ssh.NewClientConn(connection, address, config)
	if err != nil {
		connection.Close() //nolint:errcheck // The authentication failure is the primary error.
		return "", fmt.Errorf("authenticate installer SSH at %s: %w", address, err)
	}
	client := ssh.NewClient(transport, channels, requests)
	session, err := client.NewSession()
	if err != nil {
		return "", errors.Join(fmt.Errorf("open installer SSH command %s: %w", command, err), client.Close())
	}
	// SSH stdout is the rendered answer. Every Ze exec session also writes
	// its answer frame to stderr, which must remain outside JSON payloads.
	var stderr textbuf.Buffer
	session.Stderr = &stderr
	output, runErr := session.Output(command)
	closeErr := session.Close()
	if errors.Is(closeErr, io.EOF) {
		closeErr = nil
	}
	if runErr != nil {
		return "", errors.Join(
			fmt.Errorf("installer SSH %s: %w: stdout: %s; stderr: %s", command, runErr, strings.TrimSpace(string(output)), strings.TrimSpace(stderr.String())),
			closeErr,
			client.Close(),
		)
	}
	if closeErr != nil {
		return "", errors.Join(fmt.Errorf("close installer SSH command %s: %w", command, closeErr), client.Close())
	}
	if err := client.Close(); err != nil {
		return "", fmt.Errorf("close installer SSH client: %w", err)
	}
	return string(output), nil
}

func decodeStorageInfo(raw string) (storageInfoJSON, error) {
	var info storageInfoJSON
	decoder := json.NewDecoder(strings.NewReader(raw))
	if err := decoder.Decode(&info); err != nil {
		return storageInfoJSON{}, fmt.Errorf("decode %s: %w", storageQueryCommand, err)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return storageInfoJSON{}, fmt.Errorf("%s returned trailing data", storageQueryCommand)
	}
	return info, nil
}

func assertPersistentStorageGrown(raw string) (persistentStorageJSON, error) {
	info, err := decodeStorageInfo(raw)
	if err != nil {
		return persistentStorageJSON{}, err
	}
	if info.Persistent == nil {
		return persistentStorageJSON{}, fmt.Errorf("%s omitted persistent storage", storageQueryCommand)
	}
	p := *info.Persistent
	if p.Growth != storageGrowthGrown {
		return persistentStorageJSON{}, fmt.Errorf("%s reported growth %q, want %q (error: %s)", storageQueryCommand, p.Growth, storageGrowthGrown, p.GrowthError)
	}
	if p.DiskBytes == 0 {
		return persistentStorageJSON{}, fmt.Errorf("%s reported zero disk-bytes", storageQueryCommand)
	}
	if p.PartitionBytes == 0 {
		return persistentStorageJSON{}, fmt.Errorf("%s reported zero partition-bytes", storageQueryCommand)
	}
	if p.FilesystemBytes == 0 {
		return persistentStorageJSON{}, fmt.Errorf("%s reported zero filesystem-bytes", storageQueryCommand)
	}
	if p.FilesystemBytes != p.PartitionBytes {
		return persistentStorageJSON{}, fmt.Errorf("%s reported filesystem-bytes %d, want partition-bytes %d", storageQueryCommand, p.FilesystemBytes, p.PartitionBytes)
	}
	if p.PartitionBytes >= p.DiskBytes {
		return persistentStorageJSON{}, fmt.Errorf("%s reported partition-bytes %d >= disk-bytes %d", storageQueryCommand, p.PartitionBytes, p.DiskBytes)
	}
	return p, nil
}

func assertPersistentStorageNotGrown(raw string) (persistentStorageJSON, error) {
	info, err := decodeStorageInfo(raw)
	if err != nil {
		return persistentStorageJSON{}, err
	}
	if info.Persistent == nil {
		return persistentStorageJSON{}, fmt.Errorf("%s omitted persistent storage", storageQueryCommand)
	}
	p := *info.Persistent
	if p.Growth != storageGrowthNotGrown {
		return persistentStorageJSON{}, fmt.Errorf("%s reported growth %q, want %q (error: %s)", storageQueryCommand, p.Growth, storageGrowthNotGrown, p.GrowthError)
	}
	if p.DiskBytes == 0 {
		return persistentStorageJSON{}, fmt.Errorf("%s reported zero disk-bytes", storageQueryCommand)
	}
	if p.PartitionBytes == 0 {
		return persistentStorageJSON{}, fmt.Errorf("%s reported zero partition-bytes", storageQueryCommand)
	}
	if p.FilesystemBytes == 0 {
		return persistentStorageJSON{}, fmt.Errorf("%s reported zero filesystem-bytes", storageQueryCommand)
	}
	if p.FilesystemBytes >= p.DiskBytes {
		return persistentStorageJSON{}, fmt.Errorf("%s reported filesystem-bytes %d >= disk-bytes %d", storageQueryCommand, p.FilesystemBytes, p.DiskBytes)
	}
	return p, nil
}

func decodeDoctorDocument(raw string) (doctorDocument, error) {
	var doc doctorDocument
	decoder := json.NewDecoder(strings.NewReader(raw))
	if err := decoder.Decode(&doc); err != nil {
		return doctorDocument{}, fmt.Errorf("decode %s: %w", storageDoctorQueryCommand, err)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return doctorDocument{}, fmt.Errorf("%s returned trailing data", storageDoctorQueryCommand)
	}
	if doc.Diagnostics == nil {
		return doctorDocument{}, fmt.Errorf("%s omitted a diagnostics array", storageDoctorQueryCommand)
	}
	return doc, nil
}

func assertDoctorStorageNotGrown(raw string) error {
	doc, err := decodeDoctorDocument(raw)
	if err != nil {
		return err
	}
	found := false
	for _, entry := range doc.Diagnostics {
		if entry.Code != storageCodeNotGrown {
			continue
		}
		if entry.Severity != storageSeverityWarning {
			return fmt.Errorf("%s reported %s with severity %q, want %q", storageDoctorQueryCommand, storageCodeNotGrown, entry.Severity, storageSeverityWarning)
		}
		if entry.Fix != storageFixGrow {
			return fmt.Errorf("%s reported %s with fix %q, want %q", storageDoctorQueryCommand, storageCodeNotGrown, entry.Fix, storageFixGrow)
		}
		found = true
	}
	if !found {
		return fmt.Errorf("%s did not report %s", storageDoctorQueryCommand, storageCodeNotGrown)
	}
	return nil
}

func assertDoctorStorageGrown(raw string) error {
	doc, err := decodeDoctorDocument(raw)
	if err != nil {
		return err
	}
	for _, entry := range doc.Diagnostics {
		if entry.Code != storageCodeNotGrown {
			continue
		}
		return fmt.Errorf("%s still reported %s (%s): %s", storageDoctorQueryCommand, entry.Code, entry.Severity, entry.Message)
	}
	return nil
}

func decodeStorageGrowResult(raw string) (storageGrowResultJSON, error) {
	var result storageGrowResultJSON
	decoder := json.NewDecoder(strings.NewReader(raw))
	if err := decoder.Decode(&result); err != nil {
		return storageGrowResultJSON{}, fmt.Errorf("decode %s: %w", storageGrowCommand, err)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return storageGrowResultJSON{}, fmt.Errorf("%s returned trailing data", storageGrowCommand)
	}
	return result, nil
}

func assertStorageGrowChanged(raw string) error {
	result, err := decodeStorageGrowResult(raw)
	if err != nil {
		return err
	}
	if !result.Changed {
		return fmt.Errorf("%s reported changed=false: %s", storageGrowCommand, result.Message)
	}
	if result.PartitionBytesAfter <= result.PartitionBytesBefore {
		return fmt.Errorf("%s partition-bytes-after %d <= before %d", storageGrowCommand, result.PartitionBytesAfter, result.PartitionBytesBefore)
	}
	if result.FilesystemBytesAfter <= result.FilesystemBytesBefore {
		return fmt.Errorf("%s filesystem-bytes-after %d <= before %d", storageGrowCommand, result.FilesystemBytesAfter, result.FilesystemBytesBefore)
	}
	return nil
}

func assertStorageGrowUnchanged(raw string) error {
	result, err := decodeStorageGrowResult(raw)
	if err != nil {
		return err
	}
	if result.Changed {
		return fmt.Errorf("%s reported changed=true on second run: %s", storageGrowCommand, result.Message)
	}
	if !strings.Contains(result.Message, storageAlreadyGrownMessage) {
		return fmt.Errorf("%s message %q does not contain %q", storageGrowCommand, result.Message, storageAlreadyGrownMessage)
	}
	return nil
}

func assertPersistentSizesEqual(want, got persistentStorageJSON, stage string) error {
	if got.DiskBytes != want.DiskBytes {
		return fmt.Errorf("%s disk-bytes = %d, want %d", stage, got.DiskBytes, want.DiskBytes)
	}
	if got.PartitionBytes != want.PartitionBytes {
		return fmt.Errorf("%s partition-bytes = %d, want %d", stage, got.PartitionBytes, want.PartitionBytes)
	}
	if got.FilesystemBytes != want.FilesystemBytes {
		return fmt.Errorf("%s filesystem-bytes = %d, want %d", stage, got.FilesystemBytes, want.FilesystemBytes)
	}
	return nil
}

func decodeKernelBootTime(raw string) (int64, error) {
	var info kernelBootTimeJSON
	decoder := json.NewDecoder(strings.NewReader(raw))
	if err := decoder.Decode(&info); err != nil {
		return 0, fmt.Errorf("decode %s: %w", storageKernelQueryCommand, err)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return 0, fmt.Errorf("%s returned trailing data", storageKernelQueryCommand)
	}
	return info.BootTimeUnix, nil
}

func decodeHostUptime(raw string) (uint64, error) {
	var status hostStatusUptimeJSON
	decoder := json.NewDecoder(strings.NewReader(raw))
	if err := decoder.Decode(&status); err != nil {
		return 0, fmt.Errorf("decode %s: %w", storageStatusQueryCommand, err)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return 0, fmt.Errorf("%s returned trailing data", storageStatusQueryCommand)
	}
	return status.UptimeSeconds, nil
}
