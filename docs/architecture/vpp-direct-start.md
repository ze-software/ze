# Starting VPP straight from the ze binary

Ze carries VPP inside its own binary. This page says how VPP can start from those
bytes with nothing written to a drive, nothing mounted and no root, why it works,
and what was proven.

**Status, 2026-12-31: proven by a side test, not in Ze yet.** Today
`ze vpp bundle exec` starts VPP from a folder it unpacked
(`docs/research/vpp-deployment-reference.md`). "What the code does today" below
names the functions this replaces. When the code lands, this section goes and the
source anchors name the new functions.

## The idea

Linux starts a program from a file, and from the start of that file. The file does
not have to be on a drive: `memfd_create` answers a file that exists only in
memory, and `/proc/self/fd/<n>` is a path to it.

```text
ze binary                          the process that becomes VPP
+------------------+
| ze program       |
| VPP bundle       | --- each file ---> memfd 27  bin/vpp
|  bin/vpp         |                    memfd 28  ld-linux (the bundled loader)
|  lib/*.so        |                    memfd 4.. the libraries it needs
|  lib/vpp_plugins |                    memfd ..  the plugins it is told to load
+------------------+
                                        execve /proc/self/fd/28   (the loader)
                                          --argv0 vpp             (its name)
                                          --preload fd:fd:fd...   (the libraries)
                                          /proc/self/fd/27        (the program)
                                          -c startup.conf
```

`execve` replaces the process, so VPP is a process of its own, as today. A VPP
crash does not touch the ze daemon. The memory files belong to the process: when
VPP stops or crashes, the kernel frees them, and there is nothing to clean up.

## The four problems, and what solves each

| Problem | Solution |
|---------|----------|
| VPP is not one file. The program needs 12 libraries, and it loads plugins, crypto engines and drivers while it starts | One memory file for each file it needs |
| The loader looks for libraries by name in folders, and a memory file has no name there | `--preload` takes paths, so it takes `/proc/self/fd/<n>`. The loader then compares each name a program asks for with the `SONAME` written inside every library it already holds, and finds it. It opens no folder |
| VPP must see its own name, not the loader's | The bundled loader's `--argv0 vpp`, which Ze already passes |
| VPP lists folders to find its plugins, crypto engines and drivers | VPP must be told which memory file is which plugin. See "What VPP itself needs" |

### The libraries

Preload only the libraries that the program and the chosen plugins need, found by
following the `DT_NEEDED` entries of each file. Never preload every library of the
bundle: `libvcl_ldpreload.so` exists to take over the socket calls of a program,
and preloading it would do that to VPP.

The bundle's own `libc.so.6` is one of the preloaded libraries, so VPP uses no
library of the host.

### What VPP itself needs

Four places in VPP v26.06 (commit `c3200b88dc`) look at the file system:

| Where | What it does |
|-------|--------------|
| `src/vlib/unix/plugin.c`, `vlib_load_new_plugins` | Lists each folder of the `plugins { path ... }` setting, keeps the regular files that end in `.so`, reads each one's ELF header for its load order, then opens it with `dlopen` |
| `src/vnet/crypto/crypto.c`, `vnet_crypto_load_engines` | Reads `/proc/self/exe`, drops the last two parts of the path, and lists `lib/vpp_crypto_engines` there |
| `src/vnet/dev/dev.c` | The same, for `lib/vpp_drivers` |
| `src/vppinfra/unix-misc.c`, `os_get_exec_path` | Reads `/proc/self/exe`, which the two rows above use |

From memory, `/proc/self/exe` is `/memfd:ld.so (deleted)`. VPP then finds no crypto
engine **and says nothing**: `show crypto engines` is empty, and IPsec and WireGuard
have nothing to encrypt with. Any test of this path MUST check that list.

The side test answered these calls (`opendir`, `readdir`, `stat`, `open`, `dlopen`,
`readlink`) from a small preloaded library, which read the pairs of name and memory
file from an environment variable. That proves the method with VPP unchanged. The
place for it in Ze is a patch in `third_party/vpp-patches-v26.06/`, because a
library that replaces `open` for the whole of VPP hides what it does from a reader.

## Rules for the code

- **Copy, then seal.** After a memory file is written, add the seals
  `F_SEAL_WRITE`, `F_SEAL_GROW`, `F_SEAL_SHRINK` and `F_SEAL_SEAL`. Nobody can
  change it afterwards, the process included.
- **Check before the start.** Compare each file with the SHA-256 in the embedded
  manifest once it is in memory and sealed. What was checked is then what runs.
- **Ask for `MFD_EXEC`.** Where `vm.memfd_noexec` is 1, a memory file without that
  flag cannot be executed.
- **Do not set close-on-exec** on these files. VPP opens them by number after
  `execve`.
- **Load what the configuration enables.** Each file costs its size in memory while
  VPP runs. The test's choice was 56 MB, and the whole bundle is 84 MB.
- **`/proc` must be mounted** in the place where VPP starts.

## What it does not need

- No root and no capability. The test process had none.
- No mount, no loop device and no user namespace.
- No writable folder for the VPP program. VPP still writes its sockets and its log
  where its configuration says.
- No other bundle format. The bytes come from today's `vpp-bundle.tar.zst`.

## Where it cannot work

| Host | Why |
|------|-----|
| `vm.memfd_noexec` is 2 | The kernel refuses every executable memory file |
| A security policy that forbids executing memory files, such as an SELinux policy | The policy refuses the `execve` or the mapping. Not tested |

What Ze does there, refuse or unpack to a drive, is open.

The appliance does not need this: its VPP is a set of files in a read-only image.

## Why not the other ways

| Way | Why not |
|-----|---------|
| Jump to the bytes where they lie in the ze file | Linux starts a program only from the start of a file, and the loader needs each library as a file. Doing the kernel's and the loader's work in Ze would also put VPP in a Go process that has threads of its own |
| Mount a squashfs that lies inside the ze binary | It works, and was tested the same day (`plan/records/ruling-vpp-runs-from-the-ze-binary.md`). It needs root to mount, so it fits only installs where root owns the ze file. Thomas refused it |
| Unpack to a private tmpfs | Needs a user namespace, and holds the whole bundle in memory |
| Link VPP and its plugins into one program | A large change to how VPP is built, to carry through each new version |

## What was measured

On 2026-12-31, on the Linux server `claude` (Ubuntu 24.04, kernel 7.4.0-ze, amd64),
with bundle `v26.06-amd64-ca8024715abcc3a0`, 4 KB pages and no DPDK:

| Measure | Value |
|---------|-------|
| Time to fill the memory files, from an uncompressed copy of the bundle | 112 ms |
| Time until VPP opened its CLI socket | 255 ms |
| User and capabilities | uid 1000, `CapEff` 0 |
| Files of a drive mapped by the process | none |
| Memory (Rss) | 106 MB |
| Files in memory | 12 libraries, 11 plugins, engines and drivers, 56.2 MB |

What VPP did there: loaded the acl, nat, tap, urpf and wireguard plugins; listed the
crypto engines openssl, native and ipsecmb; created a loopback, gave it an address
and showed its route; created a WireGuard interface; added an AES-GCM IPsec SA. It
stopped with exit status 0. No packet was sent.

### Under systemd, with a stand-in for VPP

A second test on the same server and day used a small program in place of VPP: a
program, a library of its own and two plugins, all started from memory by a Go
program behind a launcher script. Its unit held the settings `BuildVPPUnitFile`
writes, without the two network card steps. All of these held:

| Question | Answer |
|----------|--------|
| Does it start as user `ze` with `NoNewPrivileges=true`? | Yes, with exactly `CAP_NET_ADMIN`, `CAP_NET_RAW` and `CAP_IPC_LOCK`, read from `/proc` |
| Do those rights work after the start from memory? | Yes: it locked 256 MB, opened a raw socket and created a TAP interface |
| Do plugins load, and call the preloaded library? | Yes |
| Does systemd follow the process? | Yes. The PID is the one that ze had before `execve`, so the start record stays right |
| Can two releases run side by side? | Yes |
| Does it survive an upgrade? | Yes: it ran on after its ze file and its launcher were deleted |
| Does it stop on `SIGTERM`? | Yes, with the result `success` |
| Is a crash reported as a crash, and is anything left? | `core-dump`, signal 11. No process and no interface was left |
| `vm.memfd_noexec` 1 | It starts, because the memory files ask for `MFD_EXEC` |
| `vm.memfd_noexec` 2 | `memfd_create` answers `EACCES` ("permission denied") before anything starts, so Ze can say why |

The process name that `ps` shows is the number of the loader's memory file (`8`),
until the program sets its own. VPP names itself `vpp_main`.

**Not proven:** VPP itself under the unit, with its card steps; DPDK and hugepages;
arm64; a Red Hat kernel with SELinux; the restart that adopts a running VPP; and the
time to decompress the bundle, which the 255 ms leaves out.

## What the code does today

The functions a change starts from:

| Function | Today |
|----------|-------|
| `resolveEmbeddedVPPBundle` | Unpacks the embedded bundle to the release's `vpp` folder, and repairs it |
| `executeVerifiedVPP` | Hashes every file of that folder, writes the start record, and replaces the process with VPP |
| `programbundle.Command` | Builds the loader's command line from the folder |
| `GenerateStartupConf` | Writes the plugin folder into `startup.conf` |
| `BuildVPPUnitFile` | Runs `ze vpp bundle exec` as user `ze` |

<!-- source: internal/component/vpp/bundle.go -- resolveEmbeddedVPPBundle, resolveVPPBundle -->
<!-- source: internal/component/vpp/startcommand.go -- executeVerifiedVPP, StartRecord -->
<!-- source: internal/component/vpp/bundle_embed.go -- compiledEmbeddedBundleArchive -->
<!-- source: internal/component/vpp/startupconf.go -- GenerateStartupConf -->
<!-- source: internal/core/programbundle/command.go -- Command -->
<!-- source: internal/plugins/systemd/vppunit.go -- BuildVPPUnitFile -->

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| The glibc loader compares a requested library name with the `DT_SONAME` of every object it has already loaded, before it searches any path. | https://github.com/bminor/glibc glibc-2.39 elf/dl-load.c _dl_map_object | verified: read in the source, and VPP started with a library path that does not exist | 2026-12-31 |
| Where `vm.memfd_noexec` is 1, `memfd_create` without `MFD_EXEC` answers a file that cannot be executed. Where it is 2, `memfd_create` without `MFD_NOEXEC_SEAL` is rejected. The setting belongs to the pid namespace. | https://github.com/torvalds/linux v7.3 Documentation/userspace-api/mfd_noexec.rst | verified: read in the kernel's documentation | 2026-12-31 |
| VPP v26.06 finds its crypto engines and its drivers from the target of `/proc/self/exe`, not from the plugin path setting. | https://github.com/FDio/vpp c3200b88dc src/vnet/crypto/crypto.c vnet_crypto_load_engines, https://github.com/FDio/vpp c3200b88dc src/vnet/dev/dev.c | verified: read in the source, and `show crypto engines` was empty until the test answered that link | 2026-12-31 |

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Ze starts VPP directly from the bytes in the ze binary. In Thomas's words (voice-transcribed), on the design that mounted an image from the ze file as root: "This is not the design I want. I want you to try to pass it through directly. And if you can't, you must explain you why you can't." | A design that mounts VPP, or that needs root to start it, while the direct start works | plan/records/ruling-vpp-runs-from-the-ze-binary.md | 2026-12-31 |
