# VPP runs from the ze binary without being unpacked

Thomas ordered on 2026-12-31: "can you make a small test on the side and if it work
then port what is learned to ze". The side test works. The port has not begun: no
spec, no code. His words and the measurements are in
`plan/records/ruling-vpp-runs-from-the-ze-binary.md`. Read that first.

## RESUME HERE

1. Write the design in a spec with the `ze-spec` skill. `plan/README.md` says which
   folder: the change replaces how a working mechanism works, so it is after the
   first release unless the design finds otherwise.
2. Show Thomas the design before code: what an operator sees before and after, and
   the decisions of his that it changes.
3. Then the independent design judge, the implementation, and the proof on a systemd
   guest.

Other sessions work in `internal/component/vpp` and on the VPP specs. Agree the order
with them (Rex windows 1, 7 and 8 on 2026-12-31) before you edit that package.

## What is wanted

`systemctl start ze-vpp@<release>` starts VPP from the image inside the ze binary. No
VPP file is written to the drive, the mount is private to VPP, and VPP runs as user
`ze`. The operator configures nothing new.

## What the design must settle

1. **Who mounts, and on which installs.** A mount needs root, and
   `ze-vpp@.service` runs as user `ze` with `NoNewPrivileges` and three capabilities.
   `docs/architecture/cli/plugin-modes.md` already draws the line. On a package
   install, `/usr/lib/ze/<release>/ze` is owned by root, and a root step may run it
   (the kernel-module step does). On a `/usr/local` install, user `ze` owns the version
   folders so that it can update itself, and Thomas ruled on 2026-12-06 that no root
   step runs a program from there. A root mount of an image that `ze` can write is the
   same problem, with the kernel's squashfs reader as the target. So the likely answer
   is the mount on package installs and today's unpacking on `/usr/local`, or an image
   that root verifies first.
2. **The private mount.** In the side test, the process that mounted became VPP, so
   the mount and the loop device went away with it. A separate root step cannot do
   that, and needs a removal of its own.
3. **One payload.** Whether a squashfs replaces the `tar.zst` for unpacking too, what
   it does to the size of the binary, and which compression Ze's kernel and the stock
   Debian, Ubuntu and RHEL kernels all read. Ze's kernel reads gzip and xz, not zstd.
4. **Hosts that cannot mount.** Fall back to the unpacking of today, or refuse.
5. **The checks.** Every file is hashed before each start today. Say whether that
   stays, and its cost.
6. **What reads the unpacked folder:** bundle resolution, repair, removal, the doctor
   codes, the start record, the direct start, the labs. The appliance keeps VPP as
   files in its read-only image.
7. **The decision of 2026-12-24** that it changes: Ze writes VPP to disk, as the user
   it runs as, only when the configuration uses VPP
   (`docs/research/vpp-deployment-reference.md`, Design decisions).

## What was learned

- The current start is `executeVerifiedVPP` in `internal/component/vpp/startcommand.go`,
  with `Command` in `internal/core/programbundle/command.go`. It already runs the bundled
  loader with `--argv0 vpp`, and the startup configuration already carries the plugin
  path. Both work unchanged from a mount.
- The unpacking is `resolveEmbeddedVPPBundle` in `internal/component/vpp/bundle.go`.
  The embed is `bundle_embed.go`, built with `ze_vpp_runtime`. The unit is
  `BuildVPPUnitFile` in `internal/plugins/systemd/vppunit.go`.
- The bundle has 73 entries, 84 MB unpacked.
- `/run` is mounted `noexec` on Ubuntu. A mount under it has flags of its own.
- VPP as one static file, started from memory, was not tried. It needs a VPP patch,
  because VPP loads its plugins by file name from a folder.
- Unpacking to a private tmpfs in a user namespace works with no root and nothing on
  the drive. It is a candidate for `/usr/local` installs and for containers that refuse
  a mount.

## The side test

Its files on the server are removed. This is the part that matters, in Go, with
`image` the `go:embed` of a gzip squashfs. It ran as root in a privileged container
with the host's `/dev`, then dropped to uid 1000.

```go
// fileOffset answers where the embedded bytes sit in /proc/self/exe.
func fileOffset(b []byte) (uint64, error) {
	at := uint64(uintptr(unsafe.Pointer(&b[0])))
	f, err := os.Open("/proc/self/maps")
	if err != nil {
		return 0, err
	}
	defer f.Close()
	for s := bufio.NewScanner(f); s.Scan(); {
		p := strings.Fields(s.Text())
		r := strings.Split(p[0], "-")
		lo, _ := strconv.ParseUint(r[0], 16, 64)
		hi, _ := strconv.ParseUint(r[1], 16, 64)
		if at >= lo && at < hi {
			off, _ := strconv.ParseUint(p[2], 16, 64)
			return at - lo + off, nil
		}
	}
	return 0, fmt.Errorf("address not mapped")
}

// After runtime.LockOSThread, Unshare(CLONE_NEWNS), and "/" made MS_REC|MS_PRIVATE:
self, _ := os.Open("/proc/self/exe")
ctl, _ := os.OpenFile("/dev/loop-control", os.O_RDWR, 0)
n, _, _ := syscall.Syscall(syscall.SYS_IOCTL, ctl.Fd(), 0x4C82, 0) // LOOP_CTL_GET_FREE
name := fmt.Sprintf("/dev/loop%d", n)
loop, _ := os.OpenFile(name, os.O_RDONLY, 0)
cfg := make([]byte, 8+232+64) // struct loop_config: fd, block_size, loop_info64, reserved
binary.LittleEndian.PutUint32(cfg[0:], uint32(self.Fd()))
binary.LittleEndian.PutUint64(cfg[8+24:], off)                            // lo_offset
binary.LittleEndian.PutUint64(cfg[8+32:], uint64(len(image)+511)/512*512) // lo_sizelimit
binary.LittleEndian.PutUint32(cfg[8+52:], 1|4)                            // read-only, autoclear
syscall.Syscall(syscall.SYS_IOCTL, loop.Fd(), 0x4C0A, uintptr(unsafe.Pointer(&cfg[0]))) // LOOP_CONFIGURE
syscall.Mount(name, dir, "squashfs", syscall.MS_RDONLY|syscall.MS_NOSUID|syscall.MS_NODEV, "")
// Then Setgroups, Setresgid, Setresuid, and:
syscall.Exec(ld, []string{ld, "--library-path", dir + "/lib", "--argv0", "vpp", dir + "/bin/vpp", "-c", conf}, os.Environ())
```

The errors are dropped here to keep it short, and must not be in Ze.

## Not proven

A run under a systemd unit, DPDK, hugepages, arm64, a stock distribution kernel, a
second VPP started beside the first, and a host that forbids loop devices.
