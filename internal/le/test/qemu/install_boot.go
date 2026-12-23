// Design: docs/architecture/testing/qemu-integration.md -- installer VM lifecycle
// Overview: install.go -- the shared installer runner
// Related: install_build.go -- artifacts this lifecycle boots
package testqemu

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/gptfixture"
)

type installHTTPServer struct {
	server *http.Server
	done   chan error
}

func startInstallHTTP(ctx context.Context, served string) (*installHTTPServer, int, error) {
	listenConfig := net.ListenConfig{}
	// #nosec G102 -- QEMU's slirp guest reaches this ephemeral host listener through 10.0.2.2.
	listener, err := listenConfig.Listen(ctx, "tcp", "0.0.0.0:0")
	if err != nil {
		return nil, 0, fmt.Errorf("listen for installer HTTP service: %w", err)
	}
	address, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		closeErr := listener.Close()
		return nil, 0, errors.Join(errors.New("installer HTTP listener has non-TCP address"), closeErr)
	}
	mapping := map[string]string{
		"/install/image/" + InstallImageName:             filepath.Join(served, InstallImageName),
		"/install/image/" + InstallImageName + ".sha256": filepath.Join(served, InstallImageName+".sha256"),
		"/install/database.zefs":                         filepath.Join(served, "database.zefs"),
	}
	handler := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		path, ok := mapping[request.URL.Path]
		if !ok {
			http.NotFound(writer, request)
			return
		}
		// #nosec G304 -- path comes only from the closed installer route-to-artifact mapping above.
		file, openErr := os.Open(path)
		if openErr != nil {
			http.NotFound(writer, request)
			return
		}
		info, statErr := file.Stat()
		if statErr != nil {
			// The stat error is primary. Record a read-only cleanup error separately.
			if closeErr := file.Close(); closeErr != nil {
				fmt.Fprintf(os.Stderr, "close installer HTTP artifact after stat failure: %v\n", closeErr) //nolint:errcheck // cleanup diagnostics
			}
			http.Error(writer, statErr.Error(), http.StatusInternalServerError)
			return
		}
		writer.Header().Set("Content-Type", "application/octet-stream")
		writer.Header().Set("Content-Length", textbuf.StringInt(info.Size()))
		writer.WriteHeader(http.StatusOK)
		if _, copyErr := io.Copy(writer, file); copyErr != nil {
			// A guest disconnect is the primary response outcome. Record cleanup separately.
			if closeErr := file.Close(); closeErr != nil {
				fmt.Fprintf(os.Stderr, "close installer HTTP artifact after guest disconnect: %v\n", closeErr) //nolint:errcheck // cleanup diagnostics
			}
			return
		}
		if closeErr := file.Close(); closeErr != nil {
			// The response is already committed, so only diagnostics can report this cleanup error.
			fmt.Fprintf(os.Stderr, "close installer HTTP artifact: %v\n", closeErr) //nolint:errcheck // cleanup diagnostics
		}
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	result := &installHTTPServer{server: server, done: make(chan error, 1)}
	go func() {
		result.done <- server.Serve(listener)
	}()
	return result, address.Port, nil
}

// Stop MUST be called for every server returned by startInstallHTTP.
func (server *installHTTPServer) Stop() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.server.Shutdown(ctx); err != nil {
		return err
	}
	select {
	case serveErr := <-server.done:
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			return serveErr
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("stop installer HTTP server: %w", ctx.Err())
	}
}

type installSerial struct {
	mu sync.Mutex
	// text stays a strings.Builder. snapshot() reads it while the reader
	// goroutine keeps appending, and textbuf.Buffer.String() detaches the heap
	// slice above 128 bytes: every poll after the first would then answer with
	// the bytes read since the previous poll rather than the whole serial log,
	// so expect() would miss a needle that arrived earlier.
	text    strings.Builder
	changed chan struct{}
	failure chan error
}

func newInstallSerial(reader io.Reader) *installSerial {
	serial := &installSerial{changed: make(chan struct{}, 1), failure: make(chan error, 1)}
	go func() {
		buffer := make([]byte, serialReadSize)
		for {
			count, err := reader.Read(buffer)
			if count != 0 {
				_, _ = serial.Write(buffer[:count])
			}
			if err != nil {
				serial.failure <- err
				return
			}
		}
	}()
	return serial
}

// Write retains bounded serial output and notifies a reader when one exists.
func (serial *installSerial) Write(data []byte) (int, error) {
	serial.mu.Lock()
	serial.text.Write(data)
	if serial.text.Len() > installSerialMax {
		text := serial.text.String()
		serial.text.Reset()
		serial.text.WriteString(text[len(text)-installSerialMax:])
	}
	serial.mu.Unlock()
	select {
	case serial.changed <- struct{}{}:
	default:
	}
	return len(data), nil
}

func (serial *installSerial) snapshot() string {
	serial.mu.Lock()
	defer serial.mu.Unlock()
	return serial.text.String()
}

func (serial *installSerial) expect(ctx context.Context, needle string, timeout time.Duration) (bool, error) {
	deadline, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		if strings.Contains(serial.snapshot(), needle) {
			return true, nil
		}
		select {
		case <-deadline.Done():
			if errors.Is(deadline.Err(), context.DeadlineExceeded) {
				return false, nil
			}
			return false, deadline.Err()
		case err := <-serial.failure:
			if errors.Is(err, io.EOF) {
				return strings.Contains(serial.snapshot(), needle), nil
			}
			return false, fmt.Errorf("read installer QEMU serial output: %w", err)
		case <-serial.changed:
		}
	}
}

func (installer *Installer) qemuBase(needsBIOS bool) []string {
	argv := []string{installer.qemuBinary(), "-smp", "2", "-m", "1024", "-nographic", "-serial", "mon:stdio"}
	var tb textbuf.Buffer
	if installer.Options.Arch == ArchARM64 {
		machine := tb.Str("virt,highmem=off,accel=").Str(installer.accelerator()).String()
		argv = append(argv, "-machine", machine, "-cpu", "max")
		if needsBIOS {
			bios := installer.Options.AArch64BIOS
			if bios == "" {
				found := (&Run{ops: installer.ops.runOps}).brewFiles("share/qemu/edk2-aarch64-code.fd")
				if len(found) == 0 {
					bios = InstallAArch64BIOSFallback
				} else {
					bios = found[0]
				}
			}
			argv = append(argv, "-bios", bios)
		}
		return argv
	}
	return append(argv, "-machine", tb.Str("accel=").Str(installer.accelerator()).String())
}

func (installer *Installer) runCapture(ctx context.Context, argv []string, timeout time.Duration) (string, error) {
	return installer.runCaptureUntil(ctx, argv, timeout, []string{InstallMarkDone, InstallMarkISODone})
}

func (installer *Installer) runCaptureUntil(ctx context.Context, argv []string, timeout time.Duration, stopNeedles []string) (output string, resultErr error) {
	// #nosec G204 -- argv is assembled exclusively by the installer's closed QEMU argument builders.
	command := exec.CommandContext(ctx, argv[0], argv[1:]...)
	// stopVMWaiting owns the interrupt-then-kill bound; CommandContext must not kill QEMU first.
	command.Cancel = func() error { return nil }
	command.Env = installer.ops.Environ()
	reader, writer := io.Pipe()
	command.Stdout, command.Stderr = writer, writer
	if err := installer.ops.Start(command); err != nil {
		return "", errors.Join(
			fmt.Errorf("start %s: %w", argv[0], err),
			writer.Close(),
			reader.Close(),
		)
	}
	defer func() {
		resultErr = joinInstallCleanup(resultErr, reader.Close, "close installer QEMU serial reader")
	}()
	done := waitVM(command)
	defer stopVMWaiting(command, done)
	serial := newInstallSerial(reader)
	ended := make(chan error, 1)
	go func() {
		<-done
		ended <- writer.Close()
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		text := serial.snapshot()
		for _, needle := range stopNeedles {
			if strings.Contains(text, needle) {
				return text, nil
			}
		}
		select {
		case <-ctx.Done():
			return serial.snapshot(), ctx.Err()
		case <-timer.C:
			return serial.snapshot(), nil
		case closeErr := <-ended:
			if closeErr != nil {
				return serial.snapshot(), fmt.Errorf("close installer QEMU serial writer: %w", closeErr)
			}
			return serial.snapshot(), nil
		case <-serial.changed:
		}
	}
}

// runCaptureUntilExit proves poweroff through process exit, not a message the
// guest writes before asking the kernel to power off. The process MUST exit
// cleanly before the deadline; CommandContext MUST stop it on cancellation.
func (installer *Installer) runCaptureUntilExit(ctx context.Context, argv []string, timeout time.Duration) (string, error) {
	bounded, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// #nosec G204 -- argv is produced by the installer's closed ISO argument builder.
	command := exec.CommandContext(bounded, argv[0], argv[1:]...)
	command.Env = installer.ops.Environ()
	serial := &installSerial{}
	command.Stdout, command.Stderr = serial, serial
	if err := installer.ops.Start(command); err != nil {
		return "", fmt.Errorf("start ISO installer QEMU: %w", err)
	}
	waitErr := command.Wait()
	output := serial.snapshot()
	if err := bounded.Err(); err != nil {
		return output, fmt.Errorf("ISO installer did not power off before its deadline: %w", err)
	}
	if waitErr != nil {
		return output, fmt.Errorf("ISO installer QEMU did not exit cleanly: %w", waitErr)
	}
	return output, nil
}

// HTTPArgv returns the complete direct-kernel HTTP installer invocation.
func (installer *Installer) HTTPArgv(kernel, initrd, disk string, port int) ([]string, error) {
	return installer.httpArgvWithReformat(kernel, initrd, disk, port, "")
}

// httpArgvWithReformat returns the direct-kernel HTTP installer invocation with
// an optional ze.reformat parameter on the kernel command line.
func (installer *Installer) httpArgvWithReformat(kernel, initrd, disk string, port int, reformat string) ([]string, error) {
	base := installer.qemuBase(false)
	console := installConsoleAMD64
	if installer.Options.Arch == ArchARM64 {
		console = installConsoleARM64
	}
	var b textbuf.Buffer
	b.Str("console=").Str(console).Str(" ze.server=").Str(InstallGuestServerIP).
		Str(" ze.port=").Int(int64(port)).Str(" ze.image=").Str(InstallImageName)
	if reformat != "" {
		b.Str(" ze.reformat=").Str(reformat)
	}
	appendLine := b.Str(" ip=dhcp panic=-1").String()
	b.Reset()
	drive := b.Str("file=").Str(disk).Str(",format=raw,if=virtio").String()
	b.Reset()
	device := b.Str(installer.Options.NIC).Str(",netdev=net0").String()
	return append(base, "-kernel", kernel, "-initrd", initrd, "-append", appendLine,
		"-drive", drive, "-netdev", "user,id=net0", "-device", device), nil
}

func (installer *Installer) bootInstaller(ctx context.Context, kernel, initrd, disk string, port int) (string, error) {
	return installer.bootInstallerWithReformat(ctx, kernel, initrd, disk, port, "", false)
}

func (installer *Installer) bootInstallerWithReformat(ctx context.Context, kernel, initrd, disk string, port int, reformat string, stopOnRefusal bool) (string, error) {
	argv, err := installer.httpArgvWithReformat(kernel, initrd, disk, port, reformat)
	if err != nil {
		return "", err
	}
	needles := []string{InstallMarkDone, InstallMarkISODone}
	if stopOnRefusal {
		needles = []string{InstallMarkDone, InstallMarkISODone, "FATAL"}
	}
	return installer.runCaptureUntil(ctx, argv, installer.Options.BootTimeout, needles)
}

func (installer *Installer) sshLoginOK(ctx context.Context, port int) (bool, error) {
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	default:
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
		return false, err
	}
	if err := connection.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		connection.Close() //nolint:errcheck // The deadline failure is the primary error.
		return false, err
	}
	transport, channels, requests, err := ssh.NewClientConn(connection, address, config)
	if err != nil {
		connection.Close() //nolint:errcheck // The authentication failure is the primary error.
		return false, fmt.Errorf("authenticate installer SSH at %s: %w", address, err)
	}
	client := ssh.NewClient(transport, channels, requests)
	session, err := client.NewSession()
	if err != nil {
		return false, errors.Join(fmt.Errorf("open installer management command: %w", err), client.Close())
	}
	output, runErr := session.CombinedOutput("show version")
	closeErr := session.Close()
	if errors.Is(closeErr, io.EOF) {
		closeErr = nil
	}
	if runErr != nil {
		return false, errors.Join(fmt.Errorf("query installed daemon version: %w", runErr), closeErr, client.Close())
	}
	if !strings.Contains(string(output), "ze ") {
		return false, errors.Join(fmt.Errorf("installed daemon did not return its Ze version: %s", output), closeErr, client.Close())
	}
	if closeErr != nil {
		return false, errors.Join(fmt.Errorf("close installer management command: %w", closeErr), client.Close())
	}
	if err := client.Close(); err != nil {
		return false, fmt.Errorf("close installer SSH client: %w", err)
	}
	return true, nil
}

// targetPorts are the host ports of the installed appliance's forwards. web is
// zero when the boot forwards no web listener.
type targetPorts struct {
	ssh int
	web int
}

// targetForwards answers the -netdev value of the installed appliance's boot
// and the host ports it forwards: SSH on the fixed ssh-port or a reserved one,
// and with withWeb the web listener on another reserved port.
func (installer *Installer) targetForwards(withWeb bool) (string, targetPorts, error) {
	var ports targetPorts
	ports.ssh = installer.Options.SSHPort
	if ports.ssh == 0 {
		var err error
		ports.ssh, err = installer.ops.Port()
		if err != nil {
			return "", ports, err
		}
	}
	var b textbuf.Buffer
	b.Str("user,id=net0,hostfwd=tcp:").Str(forwardHost).Byte(':').Int(int64(ports.ssh)).Str("-:22")
	if !withWeb {
		return b.String(), ports, nil
	}
	var err error
	ports.web, err = installer.ops.Port()
	if err != nil {
		return "", ports, err
	}
	// A fixed ssh-port holds no reservation, so the web port can land on it.
	// The answer just taken stays reserved, so asking again moves on.
	if ports.web == ports.ssh {
		ports.web, err = installer.ops.Port()
		if err != nil {
			return "", ports, err
		}
	}
	b.Str(",hostfwd=tcp:").Str(forwardHost).Byte(':').Int(int64(ports.web)).Str("-:8080")
	return b.String(), ports, nil
}

func (installer *Installer) bootTargetSSHWithCheck(
	ctx context.Context,
	work, disk string,
	certificate []byte,
	postLogin func(context.Context, int) error,
) (ok bool, serialPath string, resultErr error) {
	forward, ports, err := installer.targetForwards(certificate != nil)
	if err != nil {
		return false, "", err
	}
	base := installer.qemuBase(installer.Options.Kind != InstallKindISO)
	if installer.Options.Kind == InstallKindISO {
		firmwareArgs, err := installer.isoFirmwareArgs(installer.findUEFIFirmware())
		if err != nil {
			return false, "", err
		}
		base = append(base, firmwareArgs...)
	}
	argv := slices.Clone(base)
	var b textbuf.Buffer
	drive := b.Str("file=").Str(disk).Str(",format=raw,if=virtio").String()
	argv = append(argv,
		"-drive", drive,
		"-netdev", forward,
		"-device", "virtio-net-pci,netdev=net0",
	)
	serialPath = filepath.Join(work, "target-serial.log")
	// #nosec G304 -- serialPath is constructed beneath the installer-owned work directory.
	serial, err := os.Create(serialPath)
	if err != nil {
		return false, serialPath, err
	}
	// #nosec G204 -- argv is assembled exclusively by the installer's closed QEMU argument builders.
	command := exec.CommandContext(ctx, argv[0], argv[1:]...)
	// stopVMWaiting owns the interrupt-then-kill bound; CommandContext must not kill QEMU first.
	command.Cancel = func() error { return nil }
	command.Env = installer.ops.Environ()
	command.Stdout, command.Stderr = serial, serial
	if err := installer.ops.Start(command); err != nil {
		return false, serialPath, errors.Join(
			fmt.Errorf("start installed appliance QEMU: %w", err),
			serial.Close(),
		)
	}
	defer func() {
		resultErr = joinInstallCleanup(resultErr, serial.Close, "close installed appliance serial log")
	}()
	done := waitVM(command)
	defer stopVMWaiting(command, done)
	const targetSSHTimeout = 120 * time.Second
	deadline := time.Now().Add(targetSSHTimeout)
	var loginErr error
	for time.Now().Before(deadline) {
		ok, attemptErr := installer.sshLoginOK(ctx, ports.ssh)
		if ok {
			if certificate != nil {
				attemptErr = installSeedTLS(ctx, ports.web, certificate)
			}
			if attemptErr == nil {
				if postLogin != nil {
					attemptErr = postLogin(ctx, ports.ssh)
				}
			}
			if attemptErr == nil {
				return true, serialPath, nil
			}
		}
		if attemptErr != nil {
			loginErr = attemptErr
		}
		if err := installer.ops.Sleep(ctx, 3*time.Second); err != nil {
			return false, serialPath, err
		}
	}
	if loginErr != nil {
		return false, serialPath, fmt.Errorf("installer SSH login deadline expired: %w", loginErr)
	}
	return false, serialPath, errors.New("installer SSH login deadline expired without an attempt result")
}

func (installer *Installer) executeHTTP(ctx context.Context, work string, report InstallReport) (result InstallReport, resultErr error) {
	var b textbuf.Buffer
	report.line(installer.prefix(), b.Str("arch=").Str(installer.Options.Arch).
		Str(" accel=").Str(installer.accelerator()).Str(" kernel=").Str(installer.Options.Kernel).String())
	b.Reset()
	initrd, err := installer.buildInitrd(ctx, work)
	if err != nil {
		return report, err
	}
	initrdInfo, err := installer.ops.FS.Stat(initrd)
	if err != nil {
		return report, err
	}
	report.artifact("initrd", initrd, initrdInfo.Size())
	report.line(installer.prefix(), b.Str("initrd built (").Int(initrdInfo.Size()).Str(" bytes)").String())
	b.Reset()
	image, err := installer.buildImage(ctx, work)
	if err != nil {
		return report, err
	}
	imageInfo, err := installer.ops.FS.Stat(image.Path)
	if err != nil {
		return report, err
	}
	report.artifact("image", image.Path, imageInfo.Size())
	b.Reset()
	report.line(installer.prefix(), b.Str("image built ").Str(image.Path).String())
	served := filepath.Join(work, "served")
	if err := installer.ops.FS.MkdirAll(served, 0o750); err != nil {
		return report, err
	}
	if _, err := installer.writeChecksum(image.Path, served); err != nil {
		return report, err
	}
	if image.ZeFS == "" {
		return installer.fail(report, "no database.zefs produced by appliance assemble")
	}
	zefsInfo, err := installer.ops.FS.Stat(image.ZeFS)
	if err != nil {
		return installer.fail(report, "no database.zefs produced by appliance assemble")
	}
	if err := copyInstallFile(image.ZeFS, filepath.Join(served, "database.zefs")); err != nil {
		return report, err
	}
	report.artifact("database.zefs", image.ZeFS, zefsInfo.Size())
	b.Reset()
	report.line(installer.prefix(), b.Str("serving zefs ").Str(filepath.Base(image.ZeFS)).
		Str(" (").Int(zefsInfo.Size()).Str(" bytes)").String())
	server, port, err := startInstallHTTP(ctx, served)
	if err != nil {
		return report, err
	}
	defer func() {
		resultErr = joinInstallCleanup(resultErr, server.Stop, "stop installer HTTP server")
	}()
	b.Reset()
	report.line(installer.prefix(), b.Str("serving install artifacts on :").Int(int64(port)).String())
	disk := filepath.Join(work, "target.img")
	if err := truncateInstallFile(disk, imageInfo.Size()+installDiskExtraBytes); err != nil {
		return report, err
	}
	serial, err := installer.bootInstaller(ctx, installer.Options.Kernel, initrd, disk, port)
	if err != nil {
		return report, err
	}
	if !strings.Contains(serial, InstallMarkWritten) || !strings.Contains(serial, InstallMarkDone) {
		report.lines = append(report.lines, serial)
		return installer.fail(report, "installer did not report success on serial")
	}
	report.passed("installer-serial", "installer wrote disk and completed")
	report.line(installer.prefix(), "installer wrote disk + completed")
	if err := assertInstalledGrownDisk(image.Path, disk); err != nil {
		return report, err
	}
	report.passed("gpt-grown", "partition table extended to target disk")
	report.passed("perm-fs-grown", "persistent ext4 filesystem fills partition 4")
	report.line(installer.prefix(), "installed disk GPT and persistent filesystem grown to target disk")
	if err := installer.seedInterruptedImport(ctx, work, disk); err != nil {
		return report, err
	}
	certificate, err := installSeedCertificate(image.ZeFS)
	if err != nil {
		return report, err
	}
	ok, serialPath, err := installer.bootTargetSSHWithCheck(ctx, work, disk, certificate, installer.checkPersistentStorageGrown)
	if err != nil {
		return report, err
	}
	if !ok {
		report.line(installer.prefix(), "FAIL second boot SSH login as power user failed (AC-10)")
		installer.appendSerialTail(&report, serialPath)
		report.Verdict, report.Reason = InstallVerdictFail, "second boot SSH login as power user failed (AC-10)"
		return report, nil
	}
	report.passed("ssh-login", "power user authenticated")
	report.passed("storage-grown-live", "show host | storage | json reports grown persistent storage")
	report.line(installer.prefix(), "AC-10 SSH login as power user succeeded")
	if err := installer.assertImportedSeed(ctx, work, disk, image.ZeFS, serialPath); err != nil {
		return report, err
	}
	report.passed("seed-import", "first boot logged import, retired seed and preserved every seed key")
	report.passed("seed-config", "seeded SSH credentials work and web listener serves the seeded TLS certificate")
	report.passed("interrupted-import", "first boot ignored incomplete staging and imported the intact seed")

	if err := installer.runHTTPReinstallAndGuardLegs(ctx, work, initrd, disk, image.Path, imageInfo.Size(), port, certificate, &report); err != nil {
		return report, err
	}

	report.line(installer.prefix(), "PASS")
	report.Verdict = InstallVerdictPass
	return report, nil
}

func (installer *Installer) runHTTPReinstallAndGuardLegs(
	ctx context.Context,
	work, initrd, disk, imagePath string,
	imageSize int64,
	port int,
	certificate []byte,
	report *InstallReport,
) error {
	const keepRel = "/ze/reinstall-keep.txt"
	const keepContent = "kept-across-reinstall"
	if err := installer.writePermTestFile(ctx, work, disk, keepRel, keepContent); err != nil {
		return fmt.Errorf("write reinstall sentinel: %w", err)
	}

	// Leg 1: Reinstall over finished Ze install with ze.reformat=refuse keeps /perm and tables byte-for-byte.
	primaryBefore, backupBefore, permSHABefore, err := snapshotGPTAndPerm(disk)
	if err != nil {
		return fmt.Errorf("snapshot before reinstall: %w", err)
	}
	serial, err := installer.bootInstallerWithReformat(ctx, installer.Options.Kernel, initrd, disk, port, "refuse", false)
	if err != nil {
		return err
	}
	if !strings.Contains(serial, "keeping the persistent partition") {
		report.lines = append(report.lines, serial)
		return errors.New("reinstall leg did not announce keeping /perm")
	}
	if !strings.Contains(serial, InstallMarkDone) {
		report.lines = append(report.lines, serial)
		return errors.New("reinstall leg did not complete")
	}
	primaryAfter, backupAfter, permSHAAfter, err := snapshotGPTAndPerm(disk)
	if err != nil {
		return fmt.Errorf("snapshot after reinstall: %w", err)
	}
	if !slices.Equal(primaryAfter, primaryBefore) {
		return errors.New("reinstall leg modified primary GPT bytes before boot")
	}
	if !slices.Equal(backupAfter, backupBefore) {
		return errors.New("reinstall leg modified backup GPT bytes before boot")
	}
	if permSHAAfter != permSHABefore {
		return errors.New("reinstall leg modified persistent partition bytes before boot")
	}
	ok, serialPath, err := installer.bootTargetSSHWithCheck(ctx, work, disk, certificate, installer.checkPersistentStorageGrown)
	if err != nil {
		return err
	}
	if !ok {
		installer.appendSerialTail(report, serialPath)
		return errors.New("reinstall leg SSH login failed")
	}
	if err := installer.assertPermTestFile(ctx, work, disk, keepRel, keepContent); err != nil {
		return fmt.Errorf("reinstall leg lost sentinel file: %w", err)
	}
	report.passed("reinstall-kept-perm", "reinstall kept GPT and /perm byte-for-byte and preserved sentinel file across boot")

	// Leg 2: Torn primary header beside valid backup is repaired and updated in place without touching /perm or backup.
	_, tornBackupBefore, tornPermBefore, err := snapshotGPTAndPerm(disk)
	if err != nil {
		return fmt.Errorf("snapshot before torn-primary: %w", err)
	}
	if err := flipByteAt(disk, gptdisk.SectorBytes+16); err != nil {
		return fmt.Errorf("corrupt primary GPT header: %w", err)
	}
	serial, err = installer.bootInstallerWithReformat(ctx, installer.Options.Kernel, initrd, disk, port, "refuse", false)
	if err != nil {
		return err
	}
	if !strings.Contains(serial, "writing the primary table again from the backup") {
		report.lines = append(report.lines, serial)
		return errors.New("torn-primary leg did not repair primary table from backup")
	}
	if !strings.Contains(serial, "keeping the persistent partition") {
		report.lines = append(report.lines, serial)
		return errors.New("torn-primary leg did not announce keeping /perm")
	}
	if !strings.Contains(serial, InstallMarkDone) {
		report.lines = append(report.lines, serial)
		return errors.New("torn-primary leg did not complete")
	}
	_, tornBackupAfter, tornPermAfter, err := snapshotGPTAndPerm(disk)
	if err != nil {
		return fmt.Errorf("snapshot after torn-primary: %w", err)
	}
	if !slices.Equal(tornBackupAfter, tornBackupBefore) {
		return errors.New("torn-primary leg modified backup GPT")
	}
	if tornPermAfter != tornPermBefore {
		return errors.New("torn-primary leg modified /perm")
	}
	if _, err := installGPTEntries(disk); err != nil {
		return fmt.Errorf("torn-primary leg left invalid primary GPT: %w", err)
	}
	ok, serialPath, err = installer.bootTargetSSHWithCheck(ctx, work, disk, certificate, installer.checkPersistentStorageGrown)
	if err != nil {
		return err
	}
	if !ok {
		installer.appendSerialTail(report, serialPath)
		return errors.New("torn-primary leg SSH login failed")
	}
	if err := installer.assertPermTestFile(ctx, work, disk, keepRel, keepContent); err != nil {
		return fmt.Errorf("torn-primary leg lost sentinel file: %w", err)
	}
	report.passed("torn-primary-repaired", "torn primary repaired from backup, /perm and backup untouched, sentinel preserved")

	// Leg 3: Unusable /perm refused under ze.reformat=refuse (0 bytes changed), then reformatted under accept.
	entries, err := installGPTEntries(disk)
	if err != nil {
		return err
	}
	if len(entries) < 4 {
		return errors.New("disk missing partition 4 before unusable leg")
	}
	if err := zeroRangeAt(disk, int64(entries[3].First)*gptdisk.SectorBytes+1024, gptdisk.SectorBytes); err != nil {
		return fmt.Errorf("zero persistent superblock: %w", err)
	}
	beforeRefuseSHA, err := installSHA256(disk)
	if err != nil {
		return err
	}
	serial, err = installer.bootInstallerWithReformat(ctx, installer.Options.Kernel, initrd, disk, port, "refuse", true)
	if err != nil {
		return err
	}
	if !strings.Contains(serial, "cannot be used") {
		report.lines = append(report.lines, serial)
		return errors.New("unusable-refuse leg did not report unusable /perm")
	}
	if !strings.Contains(serial, "set service image-server reformat accept") {
		report.lines = append(report.lines, serial)
		return errors.New("unusable-refuse leg did not print expected fix line")
	}
	afterRefuseSHA, err := installSHA256(disk)
	if err != nil {
		return err
	}
	if afterRefuseSHA != beforeRefuseSHA {
		return errors.New("unusable-refuse leg modified target disk")
	}
	serial, err = installer.bootInstallerWithReformat(ctx, installer.Options.Kernel, initrd, disk, port, "accept", false)
	if err != nil {
		return err
	}
	if !strings.Contains(serial, "reformatting") {
		report.lines = append(report.lines, serial)
		return errors.New("unusable-accept leg did not announce reformatting")
	}
	if !strings.Contains(serial, InstallMarkDone) {
		report.lines = append(report.lines, serial)
		return errors.New("unusable-accept leg did not complete")
	}
	if err := assertInstalledGrownDisk(imagePath, disk); err != nil {
		return fmt.Errorf("unusable-accept leg disk check failed: %w", err)
	}
	report.passed("unusable-refused-and-accepted", "unusable /perm refused untouched under refuse and reformatted cleanly under accept")

	// Leg 4: ONIE BIOS disk refused under ze.reformat=accept with 0 bytes changed.
	onieDisk := filepath.Join(work, "onie-target.img")
	onieLayout := gptfixture.ONIEBIOS(uint64(imageSize/gptdisk.SectorBytes) + 2048) //nolint:gosec // positive imageSize
	if err := truncateInstallFile(onieDisk, int64(onieLayout.DiskSectors)*gptdisk.SectorBytes); err != nil {
		return err
	}
	// #nosec G304 -- onieDisk is created beneath the installer-owned work directory.
	onieFile, err := os.OpenFile(onieDisk, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	writeErr := onieLayout.Write(onieFile)
	syncErr := onieFile.Sync()
	closeErr := onieFile.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return fmt.Errorf("write ONIE BIOS fixture: %w", err)
	}
	onieBeforeSHA, err := installSHA256(onieDisk)
	if err != nil {
		return err
	}
	serial, err = installer.bootInstallerWithReformat(ctx, installer.Options.Kernel, initrd, onieDisk, port, "accept", true)
	if err != nil {
		return err
	}
	if !strings.Contains(serial, "ONIE-BOOT") {
		report.lines = append(report.lines, serial)
		return errors.New("ONIE leg did not name ONIE-BOOT")
	}
	const onieFix = "Ze has no installer for a disk that holds ONIE yet"
	if !strings.Contains(serial, onieFix) {
		report.lines = append(report.lines, serial)
		return fmt.Errorf("ONIE leg did not say %q", onieFix)
	}
	onieAfterSHA, err := installSHA256(onieDisk)
	if err != nil {
		return err
	}
	if onieAfterSHA != onieBeforeSHA {
		return errors.New("ONIE leg modified target disk")
	}
	report.passed("onie-refused", "ONIE BIOS disk refused under ze.reformat=accept with all bytes unchanged")
	return installer.runOtherSystemLeg(ctx, work, initrd, imagePath, imageSize, port, report)
}

// runOtherSystemLeg boots the installer against a disk that holds another
// system's GPT partitions: refused with no byte changed when no answer is
// given, then erased and installed when ze.reformat=accept is.
func (installer *Installer) runOtherSystemLeg(
	ctx context.Context,
	work, initrd, imagePath string,
	imageSize int64,
	port int,
	report *InstallReport,
) error {
	disk := filepath.Join(work, "other-system-target.img")
	size := imageSize + installDiskExtraBytes
	if err := truncateInstallFile(disk, size); err != nil {
		return err
	}
	layout := gptfixture.WithForeign([]gptfixture.Partition{
		{Type: gptfixture.TypeEFISystem, GUID: [16]byte{0x31, 15: 1}, First: 2048, Last: 4095, Name: "EFI"},
		{Type: gptfixture.TypeLinuxFilesystem, GUID: [16]byte{0x32, 15: 2}, First: 4096, Last: 65535, Name: "debian-root"},
	}, 0)
	layout.DiskSectors = uint64(size) / gptdisk.SectorBytes //nolint:gosec // a positive file size
	// #nosec G304 -- disk is created beneath the installer-owned work directory.
	file, err := os.OpenFile(disk, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := errors.Join(layout.Write(file), file.Sync(), file.Close()); err != nil {
		return fmt.Errorf("write the other system's partition table: %w", err)
	}
	before, err := installSHA256(disk)
	if err != nil {
		return err
	}
	serial, err := installer.bootInstallerWithReformat(ctx, installer.Options.Kernel, initrd, disk, port, "", true)
	if err != nil {
		return err
	}
	for _, want := range []string{"debian-root", "everything on it is lost", "ze.reformat=accept"} {
		if !strings.Contains(serial, want) {
			report.lines = append(report.lines, serial)
			return fmt.Errorf("other-system leg did not print %q when it refused", want)
		}
	}
	after, err := installSHA256(disk)
	if err != nil {
		return err
	}
	if after != before {
		return errors.New("other-system leg modified a disk it had no answer to erase")
	}
	serial, err = installer.bootInstallerWithReformat(ctx, installer.Options.Kernel, initrd, disk, port, "accept", false)
	if err != nil {
		return err
	}
	if !strings.Contains(serial, InstallMarkDone) {
		report.lines = append(report.lines, serial)
		return errors.New("other-system leg did not complete under accept")
	}
	if err := assertInstalledGrownDisk(imagePath, disk); err != nil {
		return fmt.Errorf("other-system leg disk check failed: %w", err)
	}
	report.passed("other-system-refused-and-accepted", "another system's disk refused untouched without an answer and installed under accept")
	return nil
}

func truncateInstallFile(name string, size int64) error {
	// #nosec G304 -- name is constructed beneath the installer-owned work directory.
	file, err := os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := file.Truncate(size); err != nil {
		return errors.Join(err, file.Close())
	}
	return file.Close()
}

func (installer *Installer) appendSerialTail(report *InstallReport, path string) {
	data, err := installer.ops.FS.ReadFile(path)
	if err != nil {
		return
	}
	report.line(installer.prefix(), "--- target boot serial (tail) ---")
	if len(data) > installSerialTailBytes {
		data = data[len(data)-installSerialTailBytes:]
	}
	report.lines = append(report.lines, string(data))
}
