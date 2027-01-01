// Design: docs/architecture/testing/interop.md -- shared warm Debian 13 systemd KVM guest pool for Stage 8C scenarios.
// Related: systemd_scenarios.go -- Stage 8C systemd and A-19 scenario implementations.

package vpplifecycle

import (
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/linuxle"
)

const (
	systemdRelease       = "26.50.31"
	systemdOtherRelease  = "26.50.30"
	systemdGuestHostname = "vpp-lifecycle-guest"
	systemdUnitName      = "ze-vpp@" + systemdRelease + ".service"
	systemdOtherUnitName = "ze-vpp@" + systemdOtherRelease + ".service"
	systemdZeUnit        = "ze.service"
	systemdGuestUser     = "cloudadmin"
	systemdZeUser        = "ze"
	systemdRunDir        = "/run/ze-vpp"
	systemdPrefix        = "/usr/local"
	systemdLauncherPath  = systemdPrefix + "/bin/ze"
	systemdLeObserverBin = systemdPrefix + "/bin/le"
	systemdCardHelper    = systemdPrefix + "/libexec/ze-vpp-cards"
	systemdPolkitRule    = "/etc/polkit-1/rules.d/50-ze-vpp.rules"
	systemdObsDir        = "/var/tmp/ze-obs"
	systemdObsEvents     = systemdObsDir + "/vpp-events.jsonl"
	systemdObsReady      = systemdObsDir + "/obs.ready"
	systemdGuestSSHAddr  = "/run/ze/ssh.addr"
	systemdPeerMAC       = "52:54:00:12:34:01"
	systemdDPDKMAC       = "52:54:00:12:34:02"
	systemdMemoryMiB     = "6144"
	systemdCPUs          = "4"
	systemdSSHWait       = 4 * time.Minute
	systemdZeConnectWait = 90 * time.Second
	systemdSystemdDir    = "/etc/systemd/system"
	systemdBashArg       = "bash"

	isoSectorSize   = 2048
	isoPVDSector    = 16
	isoTermSector   = 17
	isoPathLSector  = 18
	isoPathMSector  = 19
	isoRootSector   = 20
	isoFirstDataSec = 21
	isoMaxFileBytes = 64 * 1024
	isoMaxNameBytes = 31

	debianNobleDir = "https://cloud.debian.org/images/cloud/trixie/20261217-2695/"
	debianAMD64Img = "debian-13-generic-amd64-20261217-2695.qcow2"
	debianARM64Img = "debian-13-generic-arm64-20261217-2695.qcow2"
	debianAMD64SHA = "9f1a8c1fbca490070086a4c815400a9e6da6815aabe14cc855f295177feb51b4" +
		"d24eb88beeafcd8979231f7b0571b03cea264aa4a1c4eb8e18fcbcf8fb953c96"
	debianARM64SHA = "659b0c994ed75fc74aeeb1b199b25c584caac2128726546343165e9b5bf5598f" +
		"838cd6ed72c0a8114498722b796bb5cb3b39fce2a7c435f7f431b3ba03b10a9d"
	systemdDiskSize = "6G"

	guestArchARM64 = "arm64"
	guestArchAMD64 = "amd64"

	capBitKill    = 5
	capBitIPCLock = 14
)

type systemdGuestPool struct {
	ctx          context.Context
	root         string
	arch         string
	work         string
	sshKey       string
	sshPort      int
	console      string
	pluginDir    string
	bundleLoader string
	bundleLibDir string
	bundleEntry  string
	storeCfgName string
	nonDPDK      []string
	loginCfg     string
	vmCmd        *exec.Cmd
	vmDone       chan struct{}
}

type guestCmdResult struct {
	Code   int
	Stdout string
	Stderr string
}

type cidataEntry struct {
	name string
	body []byte
}

func startSystemdGuestPool(ctx context.Context, root string, progress func(string)) (*systemdGuestPool, error) {
	arch, entry, manifest, err := resolveHostVPPBundle(root)
	if err != nil {
		return nil, err
	}
	qemuBin := qemuBinaryForArch(arch)
	if _, err := exec.LookPath(qemuBin); err != nil {
		return nil, opererr.Wrap(err,
			"QEMU binary "+qemuBin+" is unavailable",
			"Run vpp-systemd-* scenarios on a Linux KVM host with QEMU installed.",
			"./le setup check")
	}
	if _, err := exec.LookPath("qemu-img"); err != nil {
		return nil, opererr.Wrap(err,
			"qemu-img binary is unavailable",
			"Install qemu-utils so the Debian 13 COW guest overlay can be sized.",
			"./le setup check")
	}
	imagePath, err := ensureDebianCloudImage(ctx, arch, progress)
	if err != nil {
		return nil, err
	}

	scratchBase := filepath.Join(root, "tmp")
	if err := os.MkdirAll(scratchBase, 0o750); err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp(scratchBase, "vpplifecycle-systemd-")
	if err != nil {
		return nil, err
	}
	cleanupOnErr := true
	defer func() {
		if cleanupOnErr {
			_ = os.RemoveAll(work)
		}
	}()

	diskPath := filepath.Join(work, "disk.qcow2")
	imgCmd := exec.CommandContext(ctx, "qemu-img", "create", "-f", "qcow2", "-F", "qcow2", "-b", imagePath, diskPath, systemdDiskSize) //nolint:gosec // ephemeral COW overlay on pinned read-only cloud image
	if out, imgErr := imgCmd.CombinedOutput(); imgErr != nil {
		return nil, fmt.Errorf("create debian COW disk: %w (%s)", imgErr, strings.TrimSpace(string(out)))
	}

	zeRel := filepath.Join("tmp", "evidence", "bin", "ze-linux-"+arch)
	if err := buildLinuxZeBinary(ctx, root, arch, zeRel, progress); err != nil {
		return nil, err
	}
	leRel := filepath.Join("tmp", "evidence", "bin", "linux-"+arch, linuxle.Name)
	if err := buildLinuxLeBinary(ctx, root, arch, leRel, progress); err != nil {
		return nil, err
	}

	zeBytes, err := os.ReadFile(filepath.Clean(filepath.Join(root, zeRel))) //nolint:gosec // freshly built ze binary
	if err != nil {
		return nil, err
	}
	leBytes, err := os.ReadFile(filepath.Clean(filepath.Join(root, leRel))) //nolint:gosec // freshly built le binary
	if err != nil {
		return nil, err
	}
	bundleTarPath := filepath.Join(work, "vpp-bundle.tar")
	if err := decompressZstdTar(entry.ArchivePath, bundleTarPath); err != nil {
		return nil, err
	}
	bundleTarBytes, err := os.ReadFile(filepath.Clean(bundleTarPath)) //nolint:gosec // scratch decompressed bundle tar
	if err != nil {
		return nil, err
	}

	sshKey := filepath.Join(work, "id_ed25519")
	keyCmd := exec.CommandContext(ctx, "ssh-keygen", "-t", "ed25519", "-N", "", "-q", "-f", sshKey) //nolint:gosec // ephemeral guest SSH key
	if out, keyErr := keyCmd.CombinedOutput(); keyErr != nil {
		return nil, fmt.Errorf("generate guest ssh key: %w (%s)", keyErr, strings.TrimSpace(string(out)))
	}
	pubBytes, err := os.ReadFile(filepath.Clean(sshKey + ".pub")) //nolint:gosec // ephemeral public key
	if err != nil {
		return nil, err
	}
	cidataPath := filepath.Join(work, "cidata.iso")
	instanceID := "ze-vpplife-" + strconv.Itoa(os.Getpid())
	if err := writeSystemdCidataISO(cidataPath, instanceID, strings.TrimSpace(string(pubBytes))); err != nil {
		return nil, err
	}

	sshPort, err := reserveLocalTCPPort()
	if err != nil {
		return nil, err
	}

	consolePath := filepath.Join(work, "console.log")
	argv := qemuGuestArgv(arch, diskPath, cidataPath, consolePath, sshPort)
	vmCmd := exec.CommandContext(ctx, qemuBin, argv[1:]...) //nolint:gosec // fixed QEMU guest invocation
	if err := vmCmd.Start(); err != nil {
		return nil, fmt.Errorf("start qemu %s: %w", qemuBin, err)
	}
	vmDone := make(chan struct{})
	go waitVMExit(vmCmd, vmDone)

	pool := &systemdGuestPool{
		ctx:          ctx,
		root:         root,
		arch:         arch,
		work:         work,
		sshKey:       sshKey,
		sshPort:      sshPort,
		console:      consolePath,
		pluginDir:    manifest.PluginDir,
		bundleLoader: manifest.Loader,
		bundleLibDir: manifest.LibDir,
		bundleEntry:  manifest.Entry,
		nonDPDK:      guestNonDPDKPlugins(manifest),
		vmCmd:        vmCmd,
		vmDone:       vmDone,
	}
	defer func() {
		if cleanupOnErr {
			_ = pool.close()
		}
	}()

	if progress != nil {
		progress("vpplifecycle systemd guest: booting Debian 13 KVM VM...")
	}
	if err := pool.waitSSH(systemdSSHWait); err != nil {
		return nil, fmt.Errorf("debian guest boot wait: %w\n%s", err, pool.tailConsole(60))
	}
	if progress != nil {
		progress("vpplifecycle systemd guest: provisioning ze, VPP bundle, polkit, hugepages, IOMMU...")
	}
	if err := pool.provisionGuest(zeBytes, leBytes, bundleTarBytes); err != nil {
		return nil, err
	}
	cleanupOnErr = false
	return pool, nil
}

func waitVMExit(cmd *exec.Cmd, done chan<- struct{}) {
	_ = cmd.Wait()
	close(done)
}

func (p *systemdGuestPool) close() error {
	var errs []string
	if p.vmCmd != nil && p.vmCmd.Process != nil {
		_ = p.vmCmd.Process.Kill()
		select {
		case <-p.vmDone:
		case <-time.After(10 * time.Second):
			errs = append(errs, "qemu process did not exit within 10s after SIGKILL")
		}
		p.vmCmd = nil
	}
	if p.work != "" {
		if rmErr := os.RemoveAll(p.work); rmErr != nil {
			errs = append(errs, "remove work "+p.work+": "+rmErr.Error())
		}
		p.work = ""
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

func qemuBinaryForArch(arch string) string {
	if arch == guestArchARM64 {
		return "qemu-system-aarch64"
	}
	return "qemu-system-x86_64"
}

func qemuGuestArgv(arch, diskPath, cidataPath, consolePath string, sshPort int) []string {
	argv := []string{qemuBinaryForArch(arch)}
	if arch == guestArchARM64 {
		argv = append(argv, "-machine", "virt,highmem=on,accel=kvm,iommu=smmuv3", "-cpu", "max")
	} else {
		argv = append(argv, "-machine", "q35,kernel-irqchip=split,accel=kvm", "-cpu", "max")
	}
	argv = append(argv,
		"-smp", systemdCPUs, "-m", systemdMemoryMiB,
		"-drive", "file="+diskPath+",format=qcow2,if=virtio",
		"-drive", "file="+cidataPath+",format=raw,if=virtio,readonly=on",
		"-netdev", "user,id=net0,hostfwd=tcp:127.0.0.1:"+strconv.Itoa(sshPort)+"-:22",
		"-device", "virtio-net-pci,netdev=net0",
		"-display", "none", "-monitor", "none",
		"-chardev", "file,id=console0,path="+consolePath,
		"-serial", "chardev:console0",
	)
	if arch != guestArchARM64 {
		argv = append(argv,
			"-device", "intel-iommu,intremap=on,device-iotlb=on",
			"-device", "pcie-root-port,id=rp1,chassis=1,slot=1",
			"-device", "pcie-root-port,id=rp2,chassis=2,slot=2",
			"-netdev", "hubport,id=hp0,hubid=1",
			"-device", "virtio-net-pci,netdev=hp0,mac="+systemdPeerMAC+",bus=rp1,iommu_platform=on,disable-legacy=on",
			"-netdev", "hubport,id=hp1,hubid=1",
			"-device", "virtio-net-pci,netdev=hp1,mac="+systemdDPDKMAC+",bus=rp2,iommu_platform=on,disable-legacy=on",
		)
	}
	return argv
}

func (p *systemdGuestPool) sshArgs(cmd string) []string {
	return []string{
		"-i", p.sshKey,
		"-p", strconv.Itoa(p.sshPort),
		"-o", "StrictHostKeyChecking=no",
		"-o", "UserKnownHostsFile=/dev/null",
		"-o", "LogLevel=ERROR",
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=5",
		systemdGuestUser + "@127.0.0.1",
		cmd,
	}
}

func (p *systemdGuestPool) ssh(ctx context.Context, cmd string, stdin io.Reader) (guestCmdResult, error) {
	runCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	c := exec.CommandContext(runCtx, "ssh", p.sshArgs(cmd)...) //nolint:gosec // controlled ssh client invocation against ephemeral VM
	c.Stdin = stdin
	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	c.Stderr = &stderr
	err := c.Run()
	res := guestCmdResult{
		Stdout: stdout.String(),
		Stderr: stderr.String(),
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		res.Code = exitErr.ExitCode()
		return res, nil
	}
	if err != nil {
		return res, err
	}
	return res, nil
}

func (p *systemdGuestPool) mustSSH(ctx context.Context, desc, script string) (string, error) {
	res, err := p.ssh(ctx, "sudo "+systemdBashArg+" -euo pipefail -s", strings.NewReader(script))
	if err != nil {
		return res.Stdout + "\n" + res.Stderr, fmt.Errorf("%s ssh error: %w", desc, err)
	}
	if res.Code != 0 {
		return res.Stdout + "\n" + res.Stderr, fmt.Errorf("%s exited %d:\nstdout:\n%s\nstderr:\n%s",
			desc, res.Code, strings.TrimSpace(res.Stdout), strings.TrimSpace(res.Stderr))
	}
	return res.Stdout, nil
}

func (p *systemdGuestPool) waitSSH(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		if p.ctx.Err() != nil {
			return p.ctx.Err()
		}
		res, err := p.ssh(p.ctx, "true", nil)
		if err == nil && res.Code == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("SSH did not become ready within %s (last err=%w code=%d stderr=%s)",
				timeout, err, res.Code, strings.TrimSpace(res.Stderr))
		}
		if err := waitDuration(p.ctx, 500*time.Millisecond); err != nil {
			return err
		}
	}
}

func (p *systemdGuestPool) provisionGuest(zeBytes, leBytes, bundleTar []byte) error {
	relDir := systemdPrefix + "/lib/ze/" + systemdRelease
	otherDir := systemdPrefix + "/lib/ze/" + systemdOtherRelease

	if _, err := p.mustSSH(p.ctx, "prepare dirs",
		"mkdir -p "+systemdPrefix+"/bin "+systemdPrefix+"/libexec "+relDir+"/vpp "+otherDir+"/vpp "+systemdObsDir+"\n"+
			"chmod 0777 "+systemdObsDir); err != nil {
		return err
	}

	streamFile := func(remotePath, mode string, body []byte) error {
		cmd := "sudo tee " + remotePath + " >/dev/null && sudo chmod " + mode + " " + remotePath
		res, err := p.ssh(p.ctx, cmd, bytes.NewReader(body))
		if err != nil {
			return err
		}
		if res.Code != 0 {
			return fmt.Errorf("stream %s exited %d: %s", remotePath, res.Code, strings.TrimSpace(res.Stderr))
		}
		return nil
	}

	if err := streamFile(relDir+"/ze", "0755", zeBytes); err != nil {
		return err
	}
	if err := streamFile(systemdLauncherPath, "0755", installlayout.LauncherScript); err != nil {
		return err
	}
	if err := streamFile(systemdLeObserverBin, "0755", leBytes); err != nil {
		return err
	}
	tarRes, err := p.ssh(p.ctx, "sudo tar -xf - -C "+relDir+"/vpp", bytes.NewReader(bundleTar))
	if err != nil {
		return fmt.Errorf("extract VPP bundle in guest: %w", err)
	}
	if tarRes.Code != 0 {
		return fmt.Errorf("extract VPP bundle in guest exited %d: %s", tarRes.Code, tarRes.Stderr)
	}

	setup := `
if ! command -v pkcheck >/dev/null 2>&1 || ! command -v fuser >/dev/null 2>&1; then
  DEBIAN_FRONTEND=noninteractive apt-get update -qq
  DEBIAN_FRONTEND=noninteractive apt-get install -y -qq polkitd acl psmisc
  apt-get clean
  rm -rf /var/lib/apt/lists/*
fi
modprobe vhost_net
printf 'vhost_net\n' > /etc/modules-load.d/ze-vpp-test.conf
chown -R root:root /usr/local/lib/ze /usr/local/bin/ze /usr/local/bin/le
chmod 0755 /usr/local/lib/ze ` + relDir + ` ` + relDir + `/vpp
/usr/local/bin/ze init --automatic
# The installation refuses a release folder that holds links, and the loose files
# of VPP hold some. They come back once user ze has the folder.
mv ` + relDir + `/vpp /var/tmp/ze-vpp-files
/usr/local/bin/ze install systemd
mv /var/tmp/ze-vpp-files ` + relDir + `/vpp
chown -hR ze:ze ` + relDir + `/vpp
systemctl restart polkit.service || true
cp -al ` + relDir + `/. ` + otherDir + `/
rm -f ` + otherDir + `/vpp/manifest.json
cp ` + relDir + `/vpp/manifest.json ` + otherDir + `/vpp/manifest.json
python3 - <<'PY'
p = "` + otherDir + `/vpp/manifest.json"
data = open(p, "rb").read()
open(p, "wb").write(data + b"\n")
PY
mkdir -p ` + systemdSystemdDir + `/ze.service.d
cat >` + systemdSystemdDir + `/ze.service.d/99-test-env.conf <<'DROPIN'
[Service]
Environment=ZE_SSH_EPHEMERAL=` + systemdGuestSSHAddr + `
Environment=ZE_LOG_VPP=info
Environment=ZE_LOG_INTERFACE=info
Environment=ZE_LOG_FIB=info
DROPIN
if [ "$(uname -m)" = "x86_64" ] && command -v update-grub >/dev/null 2>&1; then
  mkdir -p /etc/default/grub.d
  printf 'GRUB_CMDLINE_LINUX_DEFAULT="$GRUB_CMDLINE_LINUX_DEFAULT intel_iommu=on iommu=pt"\n' > /etc/default/grub.d/99-ze-iommu.cfg
  update-grub
fi
printf 'vm.nr_hugepages = 512\n' > /etc/sysctl.d/99-ze-vpp-hugepages.conf
echo 512 > /sys/kernel/mm/hugepages/hugepages-2048kB/nr_hugepages
systemctl daemon-reload
echo "PASSWD_HASH=$(printf '%s\n' "` + zeSSHPass + `" | "` + systemdLauncherPath + `" passwd)"
cfg_list=$(cd /etc/ze && sudo -u ze env ZE_CONFIG_DIR=/etc/ze HOME=/etc/ze "` + systemdLauncherPath + `" config list 2>&1 || true)
echo "CFG_LIST<<'EOF'"
printf '%s\n' "$cfg_list"
echo "EOF"
echo "STORE_CFG_NAME=$(printf '%s\n' "$cfg_list" | awk '/^\[data\] / { sub(/^.*file\/active\//, "", $2); if ($2 ~ /\.conf$/) { print $2; exit } }')"
`
	setupOut, err := p.mustSSH(p.ctx, "provision guest systemd", setup)
	if err != nil {
		return err
	}
	hash := ""
	storeCfgName := ""
	for line := range strings.SplitSeq(setupOut, "\n") {
		trimmed := strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(trimmed, "PASSWD_HASH="); ok {
			hash = v
		} else if v, ok := strings.CutPrefix(trimmed, "STORE_CFG_NAME="); ok {
			storeCfgName = v
		}
	}
	if hash == "" {
		return errors.New("guest ze passwd returned empty hash")
	}
	if storeCfgName == "" {
		return fmt.Errorf("guest ze config list returned no active .conf name (setupOut=%q)", setupOut)
	}
	p.storeCfgName = storeCfgName
	p.loginCfg = buildLoginConfig(hash)

	_, _ = p.ssh(p.ctx, "sudo systemctl reboot", nil)
	if err := waitDuration(p.ctx, 4*time.Second); err != nil {
		return err
	}
	if err := p.waitSSH(systemdSSHWait); err != nil {
		return fmt.Errorf("guest did not return after IOMMU reboot: %w\n%s", err, p.tailConsole(60))
	}
	if p.arch != guestArchARM64 {
		if _, err := p.mustSSH(p.ctx, "verify IOMMU cmdline", "grep -q 'intel_iommu=on' /proc/cmdline && modprobe vhost_net"); err != nil {
			return err
		}
	}
	return nil
}

func (p *systemdGuestPool) resetState() error {
	script := `
systemctl stop ze.service ` + systemdUnitName + ` ` + systemdOtherUnitName + ` ze-outside-manual.service ze-outside-root.service foreign-vpp.service ze-exec-a19-hp.service ze-exec-a19-card.service 2>/dev/null || true
for u in $(systemctl list-units --all --no-legend --plain 'ze-vpp@*.service' | awk '{print $1}'); do
  systemctl stop "$u" 2>/dev/null || true
done
pkill -9 -x vpp 2>/dev/null || true
pkill -9 -x vpp_main 2>/dev/null || true
pkill -9 -f '/usr/local/lib/ze/' 2>/dev/null || true
pkill -9 -x ze 2>/dev/null || true
for _i in $(seq 1 25); do
  if ! pgrep -x vpp_main >/dev/null 2>&1 && ! pgrep -f '/usr/local/lib/ze/' >/dev/null 2>&1; then break; fi
  sleep 0.2
done
rm -rf ` + systemdSystemdDir + `/ze-vpp@*.service.d
rm -f ` + systemdSystemdDir + `/ze.service.d/80-*.conf
if [ -x ` + systemdCardHelper + ` ]; then
  ` + systemdCardHelper + ` stop >/dev/null 2>&1 || true
fi
ip netns del ze-dpdk-peer 2>/dev/null || true
rm -rf /run/ze-vpp/* /var/log/ze-vpp/* /run/ze/* ` + systemdObsDir + `/* /var/tmp/foreign-vpp* /var/tmp/foreign-* /var/tmp/full-table.cli /var/tmp/ze-stage.conf /etc/ze/*.conf
mkdir -p /run/ze-vpp /var/log/ze-vpp /run/ze /var/lib/ze ` + systemdObsDir + `
chown -R ze:ze /run/ze-vpp /var/log/ze-vpp /run/ze /etc/ze /var/lib/ze 2>/dev/null || true
chmod 0750 /run/ze-vpp /var/log/ze-vpp /run/ze
chmod 0777 ` + systemdObsDir + `
echo 512 > /sys/kernel/mm/hugepages/hugepages-2048kB/nr_hugepages
systemctl reset-failed >/dev/null 2>&1 || true
systemctl daemon-reload
`
	_, err := p.mustSSH(p.ctx, "reset guest state", script)
	return err
}

func (p *systemdGuestPool) buildZeConf(vppBlock, extraTop string) string {
	var tb textbuf.Buffer
	tb.Str("environment {\n}\n").
		Str("bgp { router-id 198.18.10.1; session { asn { local 65501; } } }\n").
		Str("bus {\n    endpoint vpp-event-obs {\n        external { run \"").
		Str(systemdLeObserverBin).Str(" test fixture vpp/vpp-event-sub-observer ").
		Str(systemdObsEvents).Byte(' ').Str(systemdObsReady).
		Str("\"; }\n        encoding json;\n    }\n}\n").
		Str(vppBlock).Byte('\n').
		Str(extraTop).
		Str(p.loginCfg)
	return tb.String()
}

func (p *systemdGuestPool) installZeConf(ctx context.Context, conf string) error {
	stagePath := "/var/tmp/ze-stage.conf"
	cmd := "sudo tee " + stagePath + " >/dev/null && sudo cp " + stagePath + " /etc/ze/ze.conf && " +
		"sudo chmod 0644 " + stagePath + " && sudo chown ze:ze /etc/ze/ze.conf && sudo chmod 0640 /etc/ze/ze.conf && " +
		"sudo -u ze env ZE_CONFIG_DIR=/etc/ze XDG_RUNTIME_DIR=/run/ze HOME=/etc/ze sh -c 'cd /etc/ze && exec " + systemdLauncherPath + " config import --dir /etc/ze --yes --name " + p.storeCfgName + " " + stagePath + "' && " +
		"sudo rm -f " + stagePath
	res, err := p.ssh(ctx, cmd, strings.NewReader(conf))
	if err != nil {
		return err
	}
	if res.Code != 0 {
		return fmt.Errorf("import /etc/ze/%s exited %d: %s\n%s", p.storeCfgName, res.Code, strings.TrimSpace(res.Stderr), strings.TrimSpace(res.Stdout))
	}
	return nil
}

func (p *systemdGuestPool) clearEventLog(ctx context.Context) error {
	_, err := p.mustSSH(ctx, "clear event log", "rm -f "+systemdObsEvents+" "+systemdObsReady+" && touch "+systemdObsEvents+" && chmod 0666 "+systemdObsEvents)
	return err
}

func (p *systemdGuestPool) readEvents(ctx context.Context) ([]vppEventEntry, error) {
	res, err := p.ssh(ctx, "sudo cat "+systemdObsEvents+" 2>/dev/null || true", nil)
	if err != nil {
		return nil, err
	}
	var out []vppEventEntry
	for line := range strings.SplitSeq(res.Stdout, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		var item vppEventEntry
		if jsonErr := json.Unmarshal([]byte(trimmed), &item); jsonErr != nil {
			return nil, fmt.Errorf("decode guest event %q: %w", trimmed, jsonErr)
		}
		out = append(out, item)
	}
	return out, nil
}

func (p *systemdGuestPool) zeShowVPPJSON(ctx context.Context) (string, error) {
	script := `
cd /etc/ze
addr=$(cat ` + systemdGuestSSHAddr + `)
host="${addr%:*}"
port="${addr##*:}"
exec sudo -u ze env ZE_CONFIG_DIR=/etc/ze XDG_RUNTIME_DIR=/run/ze HOME=/etc/ze ZE_SSH_HOST="$host" ZE_SSH_PORT="$port" ZE_SSH_USERNAME=` + zeSSHUser + ` ZE_SSH_PASSWORD=` + zeSSHPass + ` ` + systemdLauncherPath + ` cli -c "show vpp | json"`
	res, err := p.ssh(ctx, "sudo "+systemdBashArg+" -euo pipefail -s", strings.NewReader(script))
	if err != nil {
		return "", err
	}
	if res.Code != 0 {
		return "", fmt.Errorf("guest ze show vpp exited %d: %s\n%s", res.Code, strings.TrimSpace(res.Stderr), strings.TrimSpace(res.Stdout))
	}
	return res.Stdout, nil
}

func (p *systemdGuestPool) zeDoctor(ctx context.Context) (string, error) {
	script := `
cd /etc/ze
if [ -s ` + systemdGuestSSHAddr + ` ]; then
  addr=$(cat ` + systemdGuestSSHAddr + `)
  host="${addr%:*}"
  port="${addr##*:}"
  exec sudo -u ze env ZE_CONFIG_DIR=/etc/ze XDG_RUNTIME_DIR=/run/ze HOME=/etc/ze ZE_SSH_HOST="$host" ZE_SSH_PORT="$port" ZE_SSH_USERNAME=` + zeSSHUser + ` ZE_SSH_PASSWORD=` + zeSSHPass + ` ` + systemdLauncherPath + ` doctor || true
fi
exec sudo -u ze env ZE_CONFIG_DIR=/etc/ze XDG_RUNTIME_DIR=/run/ze HOME=/etc/ze ` + systemdLauncherPath + ` doctor || true`
	res, err := p.ssh(ctx, "sudo "+systemdBashArg+" -euo pipefail -s", strings.NewReader(script))
	if err != nil {
		return "", err
	}
	return res.Stdout + "\n" + res.Stderr, nil
}

func (p *systemdGuestPool) zeSSHCommit(ctx context.Context, lines ...string) (string, error) {
	var cmdList textbuf.Buffer
	for i, l := range lines {
		if i > 0 {
			cmdList.Str(", ")
		}
		cmdList.Str(strconv.Quote(l))
	}
	script := `
python3 - <<'PY'
import fcntl, os, pty, re, select, struct, subprocess, termios, time
addr = open("` + systemdGuestSSHAddr + `").read().strip()
host, port = addr.rsplit(":", 1)
env = os.environ.copy()
env.update({
    "ZE_CONFIG_DIR": "/etc/ze",
    "XDG_RUNTIME_DIR": "/run/ze",
    "ZE_SSH_HOST": host,
    "ZE_SSH_PORT": port,
    "ZE_SSH_USERNAME": "` + zeSSHUser + `",
    "ZE_SSH_PASSWORD": "` + zeSSHPass + `",
    "COLUMNS": "220",
    "LINES": "40",
})
master, slave = pty.openpty()
fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack("HHHH", 40, 220, 0, 0))
def setup_ctty():
    os.setsid()
    fcntl.ioctl(slave, termios.TIOCSCTTY, 0)
proc = subprocess.Popen(
    ["sudo", "-u", "` + systemdZeUser + `", "-E", "sh", "-c", "cd /etc/ze && exec ` + systemdLauncherPath + ` cli"],
    stdin=slave, stdout=slave, stderr=slave, env=env, close_fds=True, preexec_fn=setup_ctty,
)
os.close(slave)
cmds = [` + cmdList.String() + `, "show | errors", "discard all", "exit", "exit"]
buf = bytearray()
ansi_re = re.compile(r'\x1b(?:\[[0-9;?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[PX^_][^\x1b]*\x1b\\|[@-Z\\-_])')
def strip_ansi(b):
    return ansi_re.sub("", b.decode(errors="replace"))
def drain(dur, offset=0, wait_tokens=None, idle_after_token=0.4):
    start = time.time()
    end = start + dur
    last_rx = start
    while time.time() < end:
        r, _, _ = select.select([master], [], [], 0.1)
        if not r:
            if proc.poll() is not None:
                break
            if wait_tokens and (time.time() - start) >= 0.4 and (time.time() - last_rx) >= idle_after_token:
                clean_new = strip_ansi(buf[offset:])
                if any(tok in clean_new for tok in wait_tokens):
                    break
            continue
        try:
            d = os.read(master, 4096)
        except OSError:
            break
        if not d:
            break
        buf.extend(d)
        last_rx = time.time()
drain(5.0, 0, ["ze>"])
for c in cmds:
    if proc.poll() is not None:
        break
    off = len(buf)
    os.write(master, c.encode())
    time.sleep(0.05)
    os.write(master, b"\r")
    if c == "commit" or c.startswith("commit "):
        drain(25.0, off, ["commit failed:", "Session committed:", "Configuration committed", "Nothing to commit", "polkit", "User=root"], idle_after_token=1.0)
    elif c == "configure":
        drain(5.0, off, ["ze#"])
    elif c == "show | errors":
        drain(3.0, off, ["Reload errors", "No errors", "error"], idle_after_token=0.5)
    elif c == "discard all":
        drain(2.0, off, ["discarded", "No pending", "nothing"], idle_after_token=0.3)
    else:
        drain(1.5, off, ["[modified]", "ze#", "ze>"], idle_after_token=0.3)
drain(1.0)
os.close(master)
try:
    proc.wait(timeout=5)
except subprocess.TimeoutExpired:
    proc.terminate()
    proc.wait(timeout=5)
print("\n".join(line.strip() for line in strip_ansi(buf).splitlines() if line.strip()))
PY`
	return p.mustSSH(ctx, "guest ze cli commit", script)
}

func (p *systemdGuestPool) vppctl(ctx context.Context, command string) (string, error) {
	return p.vppCLIAt(ctx, systemdRunDir+"/cli.sock", command)
}

func (p *systemdGuestPool) vppCLIAt(ctx context.Context, cliSock, command string) (string, error) {
	const py = `import base64, socket, sys
sock_path, cmd = sys.argv[1], base64.b64decode(sys.argv[2]).decode("utf-8")
s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
s.settimeout(120)
s.connect(sock_path)
s.sendall(("set terminal pager off\n" + cmd + "\nquit\n").encode())
chunks = []
while True:
    d = s.recv(65536)
    if not d:
        break
    chunks.append(d)
s.close()
sys.stdout.write(b"".join(chunks).decode(errors="replace"))
`
	b64 := base64.StdEncoding.EncodeToString([]byte(command))
	cmd := "sudo python3 - " + strconv.Quote(cliSock) + " " + b64
	res, err := p.ssh(ctx, cmd, strings.NewReader(py))
	if err != nil {
		return "", err
	}
	if res.Code != 0 {
		return res.Stdout, fmt.Errorf("guest vpp CLI (%s) %q exited %d: %s %s",
			cliSock, command, res.Code, strings.TrimSpace(res.Stdout), strings.TrimSpace(res.Stderr))
	}
	return res.Stdout, nil
}

func (p *systemdGuestPool) systemctlShow(ctx context.Context, unit, prop string) (string, error) {
	res, err := p.ssh(ctx, "systemctl show -p "+prop+" --value "+unit, nil)
	if err != nil {
		return "", err
	}
	if res.Code != 0 {
		return "", fmt.Errorf("systemctl show %s %s exited %d: %s", prop, unit, res.Code, res.Stderr)
	}
	return strings.TrimSpace(res.Stdout), nil
}

func (p *systemdGuestPool) await(ctx context.Context, desc string, timeout time.Duration, check func() (bool, string)) error {
	deadline := time.Now().Add(timeout)
	var lastReason string
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		ok, reason := check()
		if ok {
			return nil
		}
		lastReason = reason
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for %s after %s: %s", desc, timeout, lastReason)
		}
		if err := waitDuration(ctx, 250*time.Millisecond); err != nil {
			return err
		}
	}
}

func (p *systemdGuestPool) awaitZeConnected(ctx context.Context) error {
	err := p.await(ctx, "guest ze GoVPP connected + CLI SSH ready", systemdZeConnectWait, func() (bool, string) {
		out, cliErr := p.zeShowVPPJSON(ctx)
		if cliErr != nil {
			return false, cliErr.Error()
		}
		if !strings.Contains(out, `"connected": true`) && !strings.Contains(out, `"connected":true`) {
			return false, "show vpp not yet connected: " + strings.TrimSpace(out)
		}
		return true, ""
	})
	if err == nil {
		return nil
	}
	diagScript := `
echo "---ssh.addr---"
cat ` + systemdGuestSSHAddr + ` 2>&1 || true
echo "---ze doctor---"
if [ -s ` + systemdGuestSSHAddr + ` ]; then
  addr=$(cat ` + systemdGuestSSHAddr + `)
  (cd /etc/ze && sudo -u ze env ZE_CONFIG_DIR=/etc/ze XDG_RUNTIME_DIR=/run/ze HOME=/etc/ze ZE_SSH_HOST="${addr%:*}" ZE_SSH_PORT="${addr##*:}" ZE_SSH_USERNAME=` + zeSSHUser + ` ZE_SSH_PASSWORD=` + zeSSHPass + ` ` + systemdLauncherPath + ` doctor) 2>&1 || true
else
  (cd /etc/ze && sudo -u ze env ZE_CONFIG_DIR=/etc/ze XDG_RUNTIME_DIR=/run/ze HOME=/etc/ze ` + systemdLauncherPath + ` doctor) 2>&1 || true
fi
echo "---ze warnings---"
if [ -s ` + systemdGuestSSHAddr + ` ]; then
  addr=$(cat ` + systemdGuestSSHAddr + `)
  (cd /etc/ze && sudo -u ze env ZE_CONFIG_DIR=/etc/ze XDG_RUNTIME_DIR=/run/ze HOME=/etc/ze ZE_SSH_HOST="${addr%:*}" ZE_SSH_PORT="${addr##*:}" ZE_SSH_USERNAME=` + zeSSHUser + ` ZE_SSH_PASSWORD=` + zeSSHPass + ` ` + systemdLauncherPath + ` show warnings) 2>&1 || true
fi
echo "---systemctl status ze-vpp---"
systemctl status "ze-vpp@*" --no-pager -l 2>&1 || true
echo "---journalctl ze non-ssh---"
journalctl -u ` + systemdZeUnit + ` --no-pager 2>&1 | grep -v "INFO SSH " | tail -n 80 || true
echo "---journalctl ze-vpp---"
journalctl -u "ze-vpp@*" -n 60 --no-pager 2>&1 || true
echo "---vpp.log---"
tail -n 40 /var/log/ze-vpp/vpp.log 2>&1 || true`
	diagRes, _ := p.ssh(ctx, "sudo "+systemdBashArg+" -euo pipefail -s", strings.NewReader(diagScript))
	return fmt.Errorf("%w\n%s", err, strings.TrimSpace(diagRes.Stdout+"\n"+diagRes.Stderr))
}

func (p *systemdGuestPool) tailConsole(lines int) string {
	raw, err := os.ReadFile(filepath.Clean(p.console)) //nolint:gosec // guest serial console inside scratch work dir
	if err != nil {
		return "(console unreadable: " + err.Error() + ")"
	}
	all := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return strings.Join(all, "\n")
}

func (p *systemdGuestPool) manualStartupConf(cliSock, apiSock string) string {
	relRuntime := systemdPrefix + "/lib/ze/" + systemdRelease + "/vpp"
	var tb textbuf.Buffer
	tb.Str("unix {\n  nodaemon\n  cli-listen ").Str(cliSock).Str("\n  runtime-dir /run/ze-vpp\n  full-coredump\n}\n").
		Str("api-segment { prefix ze-vpp }\n").
		Str("socksvr { socket-name ").Str(apiSock).Str(" }\n").
		Str("buffers { buffers-per-numa 1024 default data-size 2048 page-size default }\n").
		Str("memory { main-heap-size 64M }\n").
		Str("statseg { size 32M page-size default socket-name ").Str(vppStatsSocket).Str(" }\n").
		Str("plugins {\n  path ").Str(relRuntime).Byte('/').Str(p.pluginDir).Str("\n  plugin default { disable }\n")
	for _, plug := range p.nonDPDK {
		tb.Str("  plugin ").Str(plug).Str(" { enable }\n")
	}
	tb.Str("}\n")
	return tb.String()
}

func buildLoginConfig(hash string) string {
	var tb textbuf.Buffer
	tb.Str("\nsystem {\n    authentication {\n        user ").Str(zeSSHUser).
		Str(" {\n            password ").Quoted(hash).
		Str("\n            profile [ admin ]\n        }\n    }\n").
		Str("    authorization {\n        profile admin { run { default-action allow; } edit { default-action allow; } }\n    }\n}\n")
	return tb.String()
}

func ensureDebianCloudImage(ctx context.Context, arch string, progress func(string)) (string, error) {
	var url, wantSHA, filename string
	switch arch {
	case guestArchAMD64:
		filename = debianAMD64Img
		wantSHA = debianAMD64SHA
	case guestArchARM64:
		filename = debianARM64Img
		wantSHA = debianARM64SHA
	default:
		return "", fmt.Errorf("unsupported guest arch %q", arch)
	}
	url = debianNobleDir + filename

	cacheRoot, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cacheRoot, "ze", "debian-image")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, filename)
	if _, statErr := os.Stat(dst); statErr == nil {
		got, sumErr := sha512File(dst)
		if sumErr == nil && got == wantSHA {
			return dst, nil
		}
	}

	if progress != nil {
		progress("downloading " + url + "...")
	}
	part, err := os.CreateTemp(dir, filename+".part-*")
	if err != nil {
		return "", err
	}
	partPath := part.Name()
	_ = part.Close()
	defer func() { _ = os.Remove(partPath) }()

	cmd := exec.CommandContext(ctx, "curl", "-fL", "-o", partPath, url) //nolint:gosec // pinned cloud image URL
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("download Debian cloud image %s: %w", url, err)
	}
	got, err := sha512File(partPath)
	if err != nil {
		return "", err
	}
	if got != wantSHA {
		return "", fmt.Errorf("downloaded Debian image SHA-512 %s != %s", got, wantSHA)
	}
	if err := os.Rename(partPath, dst); err != nil {
		return "", err
	}
	return dst, nil
}

func sha512File(path string) (string, error) {
	f, err := os.Open(filepath.Clean(path)) //nolint:gosec // cache verification of pinned image
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha512.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func reserveLocalTCPPort() (int, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	_ = ln.Close()
	if !ok {
		return 0, fmt.Errorf("unexpected listener addr %T", ln.Addr())
	}
	return tcpAddr.Port, nil
}

func guestNonDPDKPlugins(manifest *programbundle.Manifest) []string {
	prefix := manifest.PluginDir + "/"
	plugins := make([]string, 0, len(manifest.Files))
	for _, f := range manifest.Files {
		rest, ok := strings.CutPrefix(f.Path, prefix)
		if !ok {
			continue
		}
		if strings.Contains(rest, "/") {
			continue
		}
		if !strings.HasSuffix(rest, ".so") {
			continue
		}
		if rest == "dpdk_plugin.so" {
			continue
		}
		plugins = append(plugins, rest)
	}
	slices.Sort(plugins)
	return plugins
}

// parseCapEffBit checks whether bitIdx (e.g., 5 for CAP_KILL, 14 for CAP_IPC_LOCK)
// is set in /proc/<pid>/status CapEff output.
func parseCapEffBit(procStatus string, bitIdx uint) (set bool, hexVal string, err error) {
	for line := range strings.SplitSeq(procStatus, "\n") {
		raw, ok := strings.CutPrefix(line, "CapEff:")
		if !ok {
			continue
		}
		hexVal = strings.TrimSpace(raw)
		mask, parseErr := strconv.ParseUint(hexVal, 16, 64)
		if parseErr != nil {
			return false, hexVal, fmt.Errorf("parse CapEff %q: %w", hexVal, parseErr)
		}
		return (mask & (uint64(1) << bitIdx)) != 0, hexVal, nil
	}
	return false, "", errors.New("proc status omitted CapEff line")
}

func writeSystemdCidataISO(path, instanceID, publicKey string) error {
	var meta, user textbuf.Buffer
	meta.Str("instance-id: ").Str(instanceID).Str("\nlocal-hostname: " + systemdGuestHostname + "\n")
	user.Str("#cloud-config\nssh_pwauth: false\ndisable_root: true\nusers:\n  - name: ").Str(systemdGuestUser).
		Str("\n    lock_passwd: true\n    shell: /bin/bash\n    sudo: \"ALL=(ALL) NOPASSWD:ALL\"\n    ssh_authorized_keys:\n      - ").
		Str(strconv.Quote(publicKey)).Byte('\n')

	entries := []cidataEntry{
		{name: "meta-data", body: []byte(meta.String())},
		{name: "user-data", body: []byte(user.String())},
	}
	image, err := buildISO9660(entries)
	if err != nil {
		return err
	}
	return os.WriteFile(path, image, 0o600)
}

func buildISO9660(entries []cidataEntry) ([]byte, error) {
	recorded := make([][]byte, len(entries))
	rootOctets := 2 * 34
	for i, e := range entries {
		if e.name == "" {
			return nil, fmt.Errorf("invalid cidata name %q", e.name)
		}
		if len(e.name) > isoMaxNameBytes {
			return nil, fmt.Errorf("invalid cidata name %q", e.name)
		}
		if len(e.body) > isoMaxFileBytes {
			return nil, fmt.Errorf("cidata file %s exceeds %d bytes", e.name, isoMaxFileBytes)
		}
		var b textbuf.Buffer
		b.Str(strings.ToUpper(e.name))
		if !strings.Contains(e.name, ".") {
			b.Byte('.')
		}
		b.Str(";1")
		recorded[i] = []byte(b.String())
		recLen := 33 + len(recorded[i])
		if recLen%2 == 1 {
			recLen++
		}
		rootOctets += recLen
	}
	if rootOctets > isoSectorSize {
		return nil, fmt.Errorf("cidata root exceeds %d bytes", isoSectorSize)
	}

	extents := make([]uint32, len(entries))
	sector := uint32(isoFirstDataSec)
	for i := range entries {
		extents[i] = sector
		sector += uint32((len(entries[i].body) + isoSectorSize - 1) / isoSectorSize) //nolint:gosec // bounded by isoMaxFileBytes
	}
	img := make([]byte, int(sector)*isoSectorSize)

	pvd := img[isoPVDSector*isoSectorSize:]
	pvd[0] = 1
	copy(pvd[1:6], "CD001")
	pvd[6] = 1
	copy(pvd[8:40], isoPadded("LINUX", 32))
	copy(pvd[40:72], isoPadded("CIDATA", 32))
	putBoth32(pvd[80:], sector)
	putBoth16(pvd[120:], 1)
	putBoth16(pvd[124:], 1)
	putBoth16(pvd[128:], isoSectorSize)
	putBoth32(pvd[132:], 10)
	binary.LittleEndian.PutUint32(pvd[140:], isoPathLSector)
	binary.BigEndian.PutUint32(pvd[148:], isoPathMSector)
	putISODirRecord(pvd[156:], isoRootSector, isoSectorSize, true, []byte{0})
	pvd[881] = 1

	term := img[isoTermSector*isoSectorSize:]
	term[0] = 255
	copy(term[1:6], "CD001")
	term[6] = 1

	putISOPathTable(img[isoPathLSector*isoSectorSize:], binary.LittleEndian)
	putISOPathTable(img[isoPathMSector*isoSectorSize:], binary.BigEndian)

	root := img[isoRootSector*isoSectorSize:]
	off := putISODirRecord(root, isoRootSector, isoSectorSize, true, []byte{0})
	off += putISODirRecord(root[off:], isoRootSector, isoSectorSize, true, []byte{1})
	for i, e := range entries {
		off += putISODirRecord(root[off:], extents[i], uint32(len(e.body)), false, recorded[i]) //nolint:gosec // bounded size
		copy(img[int(extents[i])*isoSectorSize:], e.body)
	}
	return img, nil
}

func isoPadded(s string, width int) []byte {
	out := bytes.Repeat([]byte{' '}, width)
	copy(out, s)
	return out
}

func putBoth16(dst []byte, v uint16) {
	binary.LittleEndian.PutUint16(dst[0:2], v)
	binary.BigEndian.PutUint16(dst[2:4], v)
}

func putBoth32(dst []byte, v uint32) {
	binary.LittleEndian.PutUint32(dst[0:4], v)
	binary.BigEndian.PutUint32(dst[4:8], v)
}

func putISOPathTable(dst []byte, order binary.ByteOrder) {
	dst[0] = 1
	order.PutUint32(dst[2:6], isoRootSector)
	order.PutUint16(dst[6:8], 1)
}

func putISODirRecord(dst []byte, extent, size uint32, isDir bool, id []byte) int {
	recLen := 33 + len(id)
	if recLen%2 == 1 {
		recLen++
	}
	dst[0] = byte(recLen)
	putBoth32(dst[2:], extent)
	putBoth32(dst[10:], size)
	if isDir {
		dst[25] = 2
	}
	putBoth16(dst[28:], 1)
	dst[32] = byte(len(id))
	copy(dst[33:], id)
	return recLen
}
