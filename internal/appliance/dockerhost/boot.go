// Design: docs/architecture/appliance/docker-host.md -- the boot sequence before Lima's boot.sh
// Related: cidata.go -- the parsed cidata this sequence applies
// Related: accounts.go -- passwd, group, sudoers and keys
// Related: supervise.go -- the services the boot starts

package dockerhost

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// MountRequest is one mount the boot asks the System for. The fields are the
// mount(2) arguments in a form a test can compare, with the flags the boot
// uses spelled as booleans.
type MountRequest struct {
	Source   string
	Target   string
	FSType   string
	Data     string
	ReadOnly bool
	Bind     bool
	// Remount changes the flags of the mount already at Target.
	Remount bool
}

// System is what the boot needs from the kernel. The guest passes the Linux
// implementation (system_linux.go); a test passes a recorder.
type System interface {
	// Mount performs one mount request.
	Mount(m MountRequest) error
	// Sethostname sets the kernel host name.
	Sethostname(name string) error
	// Chown sets the owner of a guest path.
	Chown(path string, uid, gid int) error
	// FindCidata answers the block device that holds the volume labeled
	// cidata.
	FindCidata() (string, error)
}

const (
	// etcData is the tmpfs mounted over /etc. gokrazy's /etc is part of the
	// read-only squashfs root (its tmpfs /etc is only for old FAT roots,
	// gokrazy mount.go mountCompat), and Colima and Lima write there:
	// accounts, containerd and docker configs, unit files, ssh keys.
	etcData = "mode=0755,size=64M"

	// fsTmpfs is both the source and the type of every tmpfs mount the guest
	// makes.
	fsTmpfs = "tmpfs"

	// machineIDName is the guest's persistent identity on /perm, which gokrazy
	// init's MachineID reads first.
	machineIDName = "/perm/machine-id"

	// homeStore is the persistent backing of /home.
	homeStore = "/perm/home"

	// bootPath is the PATH boot.sh and the services run with: the busybox
	// applets and the shipped binaries live in these directories.
	bootPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
)

// guest answers the host path of a guest path under root ("/" in the guest).
func guest(root, guestPath string) string {
	return filepath.Join(root, filepath.FromSlash(guestPath))
}

// consoleBanner answers the first line the guest prints on its console: the
// kernel's own banner from /proc/version. Under vz the serial log starts
// about one second into the boot, after the kernel printed "Linux version",
// so without this line the log never names the kernel that booted.
func consoleBanner(root string) (string, error) {
	version, err := os.ReadFile(guest(root, "/proc/version")) //nolint:gosec // fixed path under the guest root
	if err != nil {
		return "", fmt.Errorf("read /proc/version: %w", err)
	}
	return "ze-docker-host: kernel " + strings.TrimSpace(string(version)), nil
}

// Boot runs the boot sequence over root: /etc made writable at a usable
// size, /mnt and /Users covered for Lima's mount points (sealed read-only
// once the shares are mounted), binfmt_misc
// mounted for Rosetta, the cidata volume mounted and parsed, the machine id persisted,
// /home and /usr/local made writable, the accounts and keys written, the
// host name set, the cidata's nameservers written to /etc/resolv.conf and
// systemd's per-user marker created. It answers the parsed
// cidata, whose BootScript runs Lima's boot.sh.
//
// Boot MUST run before the supervisor starts sshd: sshd reads the accounts
// and keys Boot writes.
func Boot(sys System, root string) (*Cidata, error) {
	if err := mountWritableEtc(sys, root); err != nil {
		return nil, err
	}

	if err := mountShareRoots(sys); err != nil {
		return nil, err
	}
	if err := mountBinfmtMisc(sys); err != nil {
		return nil, err
	}

	device, err := sys.FindCidata()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(guest(root, CidataMount), 0o700); err != nil {
		return nil, fmt.Errorf("create %s: %w", CidataMount, err)
	}
	// The options are the ones Lima's own cloud-init boot hook uses
	// (cidata.TEMPLATE.d/user-data): root-only, executable.
	if err := sys.Mount(MountRequest{Source: device, Target: CidataMount, FSType: "iso9660", ReadOnly: true,
		Data: "mode=0700,dmode=0700,overriderockperm,uid=0"}); err != nil {
		return nil, fmt.Errorf("mount cidata %s at %s: %w", device, CidataMount, err)
	}
	c, err := ParseCidata(guest(root, CidataMount))
	if err != nil {
		return nil, err
	}

	if err := persistMachineID(root); err != nil {
		return nil, err
	}
	if err := mountWritableTrees(sys, root); err != nil {
		return nil, err
	}
	if err := writeAccounts(sys, root, c); err != nil {
		return nil, err
	}
	if err := sys.Sethostname(c.Hostname); err != nil {
		return nil, fmt.Errorf("set host name %s: %w", c.Hostname, err)
	}
	if err := os.WriteFile(guest(root, "/etc/hostname"), []byte(c.Hostname+"\n"), 0o644); err != nil { //nolint:gosec // /etc/hostname is world-readable
		return nil, fmt.Errorf("write /etc/hostname: %w", err)
	}
	if err := writeResolvConf(root, c); err != nil {
		return nil, err
	}
	if err := mountShares(sys, root, c); err != nil {
		return nil, err
	}
	if err := sealShareRoots(sys); err != nil {
		return nil, err
	}
	if err := writeUserRuntime(sys, root, c); err != nil {
		return nil, err
	}
	if err := seedContainerdConfig(root); err != nil {
		return nil, err
	}
	return c, nil
}

// writableOverlays are the read-only squashfs trees the guest writes into,
// each covered by an overlay whose upper layer lives on the /run tmpfs, so
// the writes last for one boot.
var writableOverlays = []struct{ dir, runtime string }{
	// Lima's 25-guestagent-base.sh installs lima-guestagent under
	// /usr/local/bin (spec R-3).
	{dir: "/usr/local", runtime: "/run/ze-docker-host/usr-local"},
	// busybox modprobe (modprobe-small) scans every module under
	// /lib/modules/<release> unless it finds its modules.dep.bb index, which
	// its first call writes there. On the read-only tree each call scanned
	// again: Lima's 00-modprobe.sh makes 21 calls, 64 to 89 s of boot before
	// the guest agent (spec R-1). Busybox ash runs its own modprobe applet
	// in-process, so the index is what makes every caller fast.
	{dir: "/lib/modules", runtime: "/run/ze-docker-host/lib-modules"},
}

// mountWritableTrees backs homeRoot (/home) with homeStore (/perm/home) and puts a tmpfs upper
// layer over each writableOverlays tree.
func mountWritableTrees(sys System, root string) error {
	if err := os.MkdirAll(guest(root, homeStore), 0o755); err != nil { //nolint:gosec // every account reads its home through /home
		return fmt.Errorf("create %s: %w", homeStore, err)
	}
	// gokrazy init creates /perm/home 0700 for its programs' own homes
	// (/perm/home/dhcp, /perm/home/randomd), which keeps every account from
	// reaching its home through /home: sshd then cannot read authorized_keys.
	if err := os.Chmod(guest(root, homeStore), 0o755); err != nil { //nolint:gosec // every account reads its home through /home
		return fmt.Errorf("chmod %s: %w", homeStore, err)
	}
	// The bind lands on homeRoot, the one declaration of where a Linux host's
	// shares go: ShareMountRoots tells the host that root is writable, and
	// this bind is what makes it so.
	if err := sys.Mount(MountRequest{Source: homeStore, Target: homeRoot, Bind: true}); err != nil {
		return fmt.Errorf("bind %s on %s: %w", homeStore, homeRoot, err)
	}
	for _, overlay := range writableOverlays {
		upper := overlay.runtime + "/upper"
		work := overlay.runtime + "/work"
		for _, dir := range []string{upper, work} {
			if err := os.MkdirAll(guest(root, dir), 0o755); err != nil { //nolint:gosec // the overlay serves every account
				return fmt.Errorf("create %s: %w", dir, err)
			}
		}
		data := "lowerdir=" + overlay.dir + ",upperdir=" + upper + ",workdir=" + work
		if err := sys.Mount(MountRequest{Source: "overlay", Target: overlay.dir, FSType: "overlay", Data: data}); err != nil {
			return fmt.Errorf("mount the %s overlay: %w", overlay.dir, err)
		}
	}
	return nil
}

// shareRoots are the read-only squashfs directories Lima's shares are mounted
// under, each covered by an empty tmpfs so the mount points can be created:
// /mnt holds the cidata and Rosetta mounts, /Users a macOS host's home. A
// Linux host's home lands under /home, which /perm/home backs. The image
// carries both directories (le's extra files).
var shareRoots = []string{"/mnt", "/Users"}

// homeRoot is where a Linux host's shares land, backed by /perm/home.
const homeRoot = "/home"

// ShareMountRoots answers every directory under which the guest can create a
// share's mount point: the shareRoots tmpfs directories and homeRoot. The
// rest of the root is the read-only squashfs, so a host that names a share
// MUST place it strictly under one of these, and the guest MUST keep each
// one writable until the shares are mounted.
func ShareMountRoots() []string {
	return append(slices.Clone(shareRoots), homeRoot)
}

// binfmtMiscDir is where the kernel's binfmt_misc file system is mounted.
// systemd mounts it on a distribution; nothing does on gokrazy.
const binfmtMiscDir = "/proc/sys/fs/binfmt_misc"

// mountBinfmtMisc mounts binfmt_misc, so Lima's 05-lima-mounts.sh can
// register Rosetta through its register file: without it Colima's start
// warns "unable to enable rosetta" and amd64 images do not run (spec R-6).
func mountBinfmtMisc(sys System) error {
	if err := sys.Mount(MountRequest{Source: "binfmt_misc", Target: binfmtMiscDir, FSType: "binfmt_misc"}); err != nil {
		return fmt.Errorf("mount binfmt_misc on %s for Rosetta: %w", binfmtMiscDir, err)
	}
	return nil
}

// mountShareRoots covers each shareRoots directory with a tmpfs.
func mountShareRoots(sys System) error {
	for _, dir := range shareRoots {
		if err := sys.Mount(MountRequest{Source: fsTmpfs, Target: dir, FSType: fsTmpfs, Data: "mode=0755"}); err != nil {
			return fmt.Errorf("mount a tmpfs on %s for Lima's mount points: %w", dir, err)
		}
	}
	return nil
}

// mountShares mounts each cloud-init `mounts` entry Lima wrote: the host's
// home over virtiofs at the host's own path (spec R-7) and Rosetta's share.
// cloud-init passes the options to mount(8), so the fstab-only words are
// dropped here and `ro` becomes a read-only mount. A share marked `nofail`
// that fails is reported on the console and the boot goes on, as mount(8)
// would; any other failure stops the boot.
func mountShares(sys System, root string, c *Cidata) error {
	for _, share := range c.Mounts {
		if err := os.MkdirAll(guest(root, share.Point), 0o755); err != nil { //nolint:gosec // a mount point every account reads through
			return fmt.Errorf("create the mount point %s for %s: %w", share.Point, share.Tag, err)
		}
		request, nofail := shareRequest(share)
		err := sys.Mount(request)
		if err == nil {
			continue
		}
		if !nofail {
			return fmt.Errorf("mount %s %s at %s: %w", share.FSType, share.Tag, share.Point, err)
		}
		_, _ = os.Stderr.WriteString("ze-docker-host: nofail share " + share.Tag + " at " + share.Point + " not mounted: " + err.Error() + "\n") //nolint:errcheck // console line
	}
	return nil
}

// sealShareRoots remounts each shareRoots tmpfs read-only once Lima's shares
// are mounted under it, so nothing else can create a directory there. This is
// a guard Colima relies on: its provisioning bind-mounts
// /mnt/lima-colima-<profile>/docker over /var/lib/docker when that directory
// exists, and Lima's 05-lima-disks.sh creates it before the data disk mount
// that fails on this image (no sfdisk, no mkfs.ext4). On a writable /mnt the
// docker, containerd, cni, rancher and ramalama trees then land on the tmpfs
// and every pulled image is lost at the next stop; sealed, they stay on /perm
// (spec A-11).
func sealShareRoots(sys System) error {
	for _, dir := range shareRoots {
		if err := sys.Mount(MountRequest{Source: fsTmpfs, Target: dir, FSType: fsTmpfs, Data: "mode=0755", ReadOnly: true, Remount: true}); err != nil {
			return fmt.Errorf("remount the tmpfs on %s read-only, which keeps Colima's data trees on /perm: %w", dir, err)
		}
	}
	return nil
}

// shareRequest turns one cloud-init mount entry into a mount request, and
// answers whether the entry carries `nofail`.
func shareRequest(share Mount) (MountRequest, bool) {
	request := MountRequest{Source: share.Tag, Target: share.Point, FSType: share.FSType}
	nofail := false
	var data []string
	for option := range strings.SplitSeq(share.Options, ",") {
		switch {
		case option == "nofail":
			nofail = true
		case option == "ro":
			request.ReadOnly = true
		case option == "", option == "defaults", option == "rw", option == "auto", option == "_netdev":
		case strings.HasPrefix(option, "comment="), strings.HasPrefix(option, "x-"):
		default:
			data = append(data, option)
		}
	}
	request.Data = strings.Join(data, ",")
	return request, nofail
}

// persistMachineID keeps one machine id per guest disk: generated on the
// first boot into /perm/machine-id, and copied to /etc/machine-id on every
// boot. The image carries none, so two guests never share one (spec AC-6).
func persistMachineID(root string) error {
	stored := guest(root, machineIDName)
	id, err := os.ReadFile(stored) //nolint:gosec // fixed path on the guest's own /perm
	if errors.Is(err, fs.ErrNotExist) {
		id, err = newMachineID()
		if err != nil {
			return err
		}
		if err := os.WriteFile(stored, id, 0o444); err != nil { //nolint:gosec // the machine id is world-readable, as systemd's is
			return fmt.Errorf("write %s: %w", machineIDName, err)
		}
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", machineIDName, err)
	}
	// 0644, not 0444: a restarted program rewrites it within the same boot.
	if err := os.WriteFile(guest(root, "/etc/machine-id"), id, 0o644); err != nil { //nolint:gosec // world-readable by design
		return fmt.Errorf("write /etc/machine-id: %w", err)
	}
	return nil
}

// resolvConfName is the resolver file every program in the guest reads.
// dockerd copies it into each container it starts, build steps included.
const resolvConfName = "/etc/resolv.conf"

// writeResolvConf does cloud-init's resolv_conf: when the cidata names
// nameservers, it replaces the /etc/resolv.conf link gokrazy ships (to
// /tmp/resolv.conf, which gokrazy's dhcp writes from the lease) with a file
// listing them, so `colima start --dns` reaches the guest. gokrazy's dhcp
// writes only /tmp/resolv.conf, so a renewed lease leaves this file alone.
// The file is staged beside the link and renamed over it. /etc is a tmpfs,
// so nothing is synced: the next boot writes it again.
func writeResolvConf(root string, c *Cidata) error {
	// refuse-by-default: guards Boot -- a cidata that manages no resolv.conf
	// keeps the lease's resolver, as cloud-init leaves resolv.conf alone then.
	if len(c.Nameservers) == 0 {
		return nil
	}
	var lines strings.Builder
	for _, server := range c.Nameservers {
		lines.WriteString("nameserver " + server.String() + "\n")
	}
	target := guest(root, resolvConfName)
	staged := target + ".ze-docker-host"
	if err := os.WriteFile(staged, []byte(lines.String()), 0o644); err != nil { //nolint:gosec // resolv.conf is world-readable
		return fmt.Errorf("write %s: %w", staged, err)
	}
	if err := os.Rename(staged, target); err != nil {
		return fmt.Errorf("replace %s with the cidata's nameservers: %w", resolvConfName, err)
	}
	return nil
}

// newMachineID answers 32 lowercase hex digits and a newline, the
// machine-id(5) format.
func newMachineID() ([]byte, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, fmt.Errorf("generate a machine id: %w", err)
	}
	return []byte(hex.EncodeToString(raw[:]) + "\n"), nil
}

// writeUserRuntime creates /run/user/<uid> and the systemd/private marker
// boot.sh waits for before it runs provision.user scripts: boot.sh loops
// until the file exists unless /sbin/openrc-run does (spec R-2).
func writeUserRuntime(sys System, root string, c *Cidata) error {
	runtimeDir := "/run/user/" + strconv.Itoa(int(c.UID))
	if err := os.MkdirAll(guest(root, runtimeDir+"/systemd"), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", runtimeDir, err)
	}
	marker := runtimeDir + "/systemd/private"
	if err := os.WriteFile(guest(root, marker), nil, 0o600); err != nil {
		return fmt.Errorf("create %s: %w", marker, err)
	}
	for _, p := range []string{runtimeDir, runtimeDir + "/systemd", marker} {
		if err := sys.Chown(p, int(c.UID), int(c.UID)); err != nil {
			return fmt.Errorf("chown %s: %w", p, err)
		}
	}
	return nil
}

// BootScript answers Lima's boot.sh run the way Lima's cloud-init hook runs
// it: from the cidata mount, with LIMA_CIDATA_MNT exported. A method of the
// parsed cidata, so it cannot run before Boot mounted and checked the
// volume. boot.sh writes /run/lima-boot-done itself; this program never does.
func (c *Cidata) BootScript(ctx context.Context) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "/bin/sh", CidataMount+"/boot.sh")
	cmd.Dir = "/"
	cmd.Env = []string{
		"LIMA_CIDATA_MNT=" + CidataMount,
		"PATH=" + bootPath,
		"HOME=/",
		"TERM=dumb",
	}
	return cmd
}
