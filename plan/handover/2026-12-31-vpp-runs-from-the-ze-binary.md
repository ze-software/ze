# VPP starts straight from the ze binary

Thomas ordered on 2026-12-31 that VPP starts directly from the bytes in the ze
binary, for the first release ("right now"). He refused the design that mounts an
image. The direct start works in a side test. The port has not begun: no spec, no
code. His words are in `plan/records/ruling-vpp-runs-from-the-ze-binary.md`. How it
works is in `docs/architecture/vpp-direct-start.md`. Read both first.

## RESUME HERE

1. Get Thomas's answer to the one open choice: on a host that forbids programs in
   memory, does Ze refuse with a message, or unpack as today? The recommendation is
   to refuse, so that one way to start VPP remains and the unpacking code goes.
2. Write the spec with the `ze-spec` skill, in `plan/release/features/`. Present it to
   Thomas, then have it judged.
3. Implement, then prove it on a systemd guest.

Other sessions work in `internal/component/vpp` and on the VPP specs. Agree the order
with them before you edit that package.

## What the design must settle

1. **The VPP patch.** How Ze tells VPP which memory file is which plugin, crypto
   engine and driver. A new patch changes the bundle key, so both bundles are built
   again and the release pin is written again.
2. **What is loaded.** Only what the configuration enables, or everything. VPP plugins
   are chosen in `GenerateStartupConf`.
3. **The checks.** Hash each memory file once it is sealed, against the embedded
   manifest. The hash before each start stays, and moves from the folder to memory.
4. **What goes.** Unpacking, repair and removal of the folder, `ze vpp bundle unpack`,
   the `vpp-on-disk` field of `ze show version list`, `PackageVPPRuntimeDir` in the unit,
   the package scripts that remove old folders, and the doctor codes for a damaged or
   missing folder. The appliance and `ZE_FOLDER` keep VPP as files.
5. **The start record and adoption.** `/proc/<pid>/exe` no longer names a file. Ze does
   not read it today: it uses the pidfd inode.
6. **The decision of 2026-12-24** that it replaces: Ze writes VPP to disk, as the user it
   runs as, only when the configuration uses VPP
   (`docs/research/vpp-deployment-reference.md`, Design decisions).

## The side test

It ran on the Linux server and is removed from it. In Go, with `files` the unpacked
bytes of the bundle by name:

```go
// memory puts body in a memory file that nobody can change afterwards.
func memory(name string, body []byte) (int, error) {
	fd, err := unix.MemfdCreate(name, unix.MFD_ALLOW_SEALING|unix.MFD_EXEC) // no close-on-exec
	// ... write all of body ...
	_, err = unix.FcntlInt(uintptr(fd), unix.F_ADD_SEALS,
		unix.F_SEAL_SEAL|unix.F_SEAL_SHRINK|unix.F_SEAL_GROW|unix.F_SEAL_WRITE)
	return fd, err
}

// Follow elf.File.ImportedLibraries from bin/vpp and each chosen plugin, engine and
// driver, skip ld-linux, resolve the bundle's symbolic links, and preload each one:
syscall.Exec(fmt.Sprintf("/proc/self/fd/%d", loader), []string{
	"ld.so", "--argv0", "vpp", "--inhibit-cache", "--library-path", "/ze/lib",
	"--preload", "/proc/self/fd/4:/proc/self/fd/5:...",
	fmt.Sprintf("/proc/self/fd/%d", vpp), "-c", conf}, env)
```

`/ze/lib` does not exist: it only stops the loader from using a folder of the host.

The helper library that stood in for the VPP patch answered seven calls for the
virtual paths `/ze/lib/vpp_plugins/<name>`, `/ze/lib/vpp_crypto_engines/<name>` and
`/ze/lib/vpp_drivers/<name>`: `opendir`, `readdir` (with `d_type` set to `DT_REG`),
`closedir`, `stat`, `open` and `dlopen` went to `/proc/self/fd/<n>`, and `readlink` of
`/proc/self/exe` answered `/ze/bin/vpp`. The configuration held
`plugins { path /ze/lib/vpp_plugins ... }`.

## Not proven

VPP itself under the systemd unit (a stand-in passed there), DPDK, hugepages, arm64, a
Red Hat kernel with SELinux, and a packet through VPP.
