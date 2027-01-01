# Starting VPP straight from the ze binary

Ze carries VPP inside its own binary. On a Linux server it starts VPP from those
bytes, with nothing written to a drive, nothing mounted and no root. This page says
how, why it works, and what was proven.

**Status, 2027-01-01:** this is the only way a `ze` that carries VPP starts it, unless
`ZE_FOLDER` or `--bundle-dir` names a folder. Ze started real VPP this way on amd64, in
a container without systemd ("Ze itself, without systemd" below). The start under
systemd, with traffic, is not proven yet.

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

`execve` replaces the process, so VPP is a process of its own. A VPP
crash does not touch the ze daemon. The memory files belong to the process: when
VPP stops or crashes, the kernel frees them, and there is nothing to clean up.

## The four problems, and what solves each

| Problem | Solution |
|---------|----------|
| VPP is not one file. The program needs 12 libraries, and it loads plugins, crypto engines and drivers while it starts | One memory file for each file it needs |
| The loader looks for libraries by name in folders, and a memory file has no name there | `--preload` takes paths, so it takes `/proc/self/fd/<n>`. The loader then compares each name a program asks for with the `SONAME` written inside every library it already holds, and finds it. It opens no folder |
| VPP must see its own name, not the loader's | The bundled loader's `--argv0 vpp` |
| VPP lists folders to find its plugins, crypto engines and drivers | A library inside VPP answers those calls from the memory files. See "What VPP itself needs" |

### The libraries

Preload only the libraries that the program itself needs, found by following the
`DT_NEEDED` entries of each file. A library that only a plugin, an engine or a
driver needs goes into memory too, and is loaded when that file is opened ("The
library", below). Files behave the same way: the loader maps such a library when the
plugin that needs it is opened.

**Preloading a plugin's library ends VPP at its start.** A preloaded library runs its
constructors before the program's own, and `liblcp.so` registers init functions in
its constructor. VPP then ran them before its own were in place, and died with
SIGSEGV in `lcp_interface_init` (2027-01-01, with the Linux control plane on).

Never load a library that nothing needs: `libvcl_ldpreload.so` exists to take over
the socket calls of a program, and would do that to VPP. Ze frees its memory.

The bundle's own `libc.so.6` is one of the preloaded libraries, so VPP links to no
library of the host. One can still enter later: glibc loads `libgcc_s.so.1` by itself
when a thread is cancelled or a backtrace is taken with `backtrace()`, which the DPDK
plugin can do, and the bundle does not hold that library. This is the same when VPP
starts from files, and ends when a later bundle holds the library.

The loader does not enforce any of it: glibc 2.39 searches `/lib` and
`/usr/lib` last, whatever `--library-path` says, and takes a library from there without
a message. So Ze refuses to start when the bundle lacks a library that a chosen file
needs.

### What VPP itself needs

Four places in VPP v26.06 (commit `c3200b88dc`) look at the file system:

| Where | What it does |
|-------|--------------|
| `src/vlib/unix/plugin.c`, `vlib_load_new_plugins` | Lists each folder of the `plugins { path ... }` setting, keeps the regular files that end in `.so`, reads each one's ELF header for its load order, then opens it with `dlopen` |
| `src/vnet/crypto/crypto.c`, `vnet_crypto_load_engines` | Reads `/proc/self/exe`, drops the last two parts of the path, and lists `lib/vpp_crypto_engines` there |
| `src/vnet/dev/dev.c` | The same, for `lib/vpp_drivers` |
| `src/vppinfra/unix-misc.c`, `os_get_exec_path` | Reads `/proc/self/exe`, which the two rows above use |

From memory, `/proc/self/exe` is the memory file of the loader. Without help VPP then
finds no crypto engine **and says nothing**: `show crypto engines` is empty, and IPsec and WireGuard
have nothing to encrypt with. Any test of this path MUST check that list.

A small preloaded library, the wrapper, answers these calls (`opendir`, `readdir`,
`closedir`, `stat`, `open`, `dlopen`, `readlink`) from the memory files. It reads the
pairs of name and memory file that Ze gives it, and passes every other call on. VPP
itself is unchanged.

Thomas chose the wrapper over a patch to VPP, because another daemon that Ze carries
can start the same way. So the wrapper and the code that fills the memory files
know nothing of VPP. It works for a program that uses the C library for its file calls.
A program linked without shared libraries needs no wrapper: it is one file, and starts
from one memory file.

The wrapper is part of `ze`. Its library is embedded in the binary, goes into a memory
file of its own, and reaches the loader as the first `--preload` path. `ze` stays the
only file on the drive, and the command that fills the memory files is a `ze` command.

Only a build of `ze` that carries VPP holds the library. A build without VPP needs no C
compiler. The library is compiled with `zig cc`, the one C compiler Ze uses for this,
because it brings the C library and the target of both architectures.

**A call the wrapper misses gives no error.** The first version did not answer
`readlink`, and VPP ran with no crypto engine. So Ze asks VPP after each start which
plugins, engines and drivers it loaded ("The check after the start"), and a new version
of VPP needs that check before Ze carries it.

### The library

The wrapper is one C file, `internal/core/programbundle/memlib/memlib.c`, which
names no program. Two built files, for amd64 and arm64, are committed beside it
with their record, `memlib.json`. The Go package there embeds the file of its
architecture, so only a build that carries VPP may import it.

Ze tells the library what is in memory through one more sealed memory file, at
number 1000:

```text
ze-memory-table 2 5
/ze-memory/bin/example
27 /ze-memory/bin/example
30 32 31 /ze-memory/lib/plugins/one.so
31 32 /ze-memory/lib/example.so
32 /ze-memory/lib/inner.so
28
```

| Line | Holds |
|------|-------|
| First | The name of the format, its version, and how many memory files follow. The count finds a table that was cut at the end of a line |
| Second | The program's own path, which is the answer to a read of `/proc/self/exe`. It has to be one of the names |
| Each other | The number of a memory file and its name, or the number alone for a file that needs no name, such as the loader |

- The writer MUST leave the file offset of the table at 0. The library reads the
  table from where it stands, because it may import no call that moves the offset.
- Each named memory file MUST be created with `memfd_create` under its name below
  `/ze-memory`, for example `lib/example.so`. Linux takes 249 bytes there, and the
  library refuses a table with a longer name.
- The libraries that only the loader needs get names too. A crash report can then
  name their frames.
- Between the number and the name of a file stand the numbers of the libraries it
  needs that are not preloaded, each one after those it needs itself, 64 at most.
  Above, the plugin needs `example.so`, which needs `inner.so`.
- With no table, or with one that breaks a rule, the library says why and ends the
  process.
- A folder of the table can be listed, and `stat` and `access` answer for it. It
  cannot be opened by number: `open` and `dirfd` answer `ENOTSUP`.
- `dlopen` of a name that is not in the table goes on to the loader unchanged,
  because only the loader can write the message that `dlerror` answers.

**What `dlopen` does with a file that needs libraries.** It opens them in the order of
the line, then the file, and then closes its own hold on them. The loader finds each
one by its `DT_SONAME`, runs its constructor once, and unloads it with the last file
that needs it. They are opened with the file's own choice of `RTLD_LAZY` or
`RTLD_NOW`, and never as `RTLD_GLOBAL`: when the file asks for that, the loader gives
it to them too. `dlerror` names the file that failed under `/ze-memory` and not by its
link. Two limits:

- A library is bound before the file that needs it is there, so it cannot use a
  symbol that only that file has.
- A program that opens a library by a bare name, without a folder, finds it only once
  it is loaded. Otherwise the loader searches the host.

**What a crash report finds.** A program's crash handler asks which file each frame
lies in, and which function. Without help it gets `/proc/self/fd/31`, which nobody
can map to a file once the process is gone, and bare addresses. So the library
answers two more questions. Both answers are safe in a signal handler: they allocate
nothing, take no lock and set nothing up.

| Question | Answer |
|----------|--------|
| `dladdr`, for an address in a named memory file | The file's name under `/ze-memory` in place of its link. The text lives as long as the process |
| Opening `/proc/<pid>/root/memfd:<name> (deleted)`, which is how libunwind reaches the file of a mapping, where `<pid>` is `self` or the number of this process | The memory file `/ze-memory/<name>`. A path of that form without a match goes on to the kernel |

`dl_iterate_phdr` still answers the link, which the process itself can open.

`./le build memory-library update` compiles the library and `check` compares it
(`docs/guide/developer-setup.md`, "zig"). The linker script beside the source
leaves out the name of the compiler. Without it, Homebrew's zig 0.17.1 and the
official one give files that differ in that text alone.
`internal/le/build/memorylibrary/imports.go` lists each call that a bundled
program makes with a path, and `./le build vpp bundle` refuses a new bundle that
makes one which is not on the list.
<!-- source: internal/core/programbundle/memlib/memlib.c -- load, look_up, mapped_file, open_with_needs, dlopen, dlerror, dladdr -->
<!-- source: internal/le/build/memorylibrary/imports.go -- CheckBundleImports, answered, passedOn -->

### The code that prepares the start

`internal/core/programbundle` holds it, and names no program. A component calls it in
this order:

| Step | Call | What it does |
|------|------|--------------|
| 1 | `CheckMemoryStart` | Asks the kernel for one small executable memory file, and gives it back. It costs a few system calls, so it can run before a commit is accepted |
| 2 | `LoadMemory`, with a `MemoryRequest` | Reads the archive once. It keeps the program, the loader, the wanted modules and the libraries they need, compares every file of the archive with the manifest, and puts the table at number 1000 |
| 3 | `MemoryProgram.Size` | The number of files and their bytes, for the log |
| 4 | `MemoryProgram.Become` | Replaces the process with the program. `Close` gives the memory back when the start is given up |

- Each file is compared with the manifest twice: while it is written, and again when it
  is sealed. The second time reads the memory file back.
- A library is found by its `DT_SONAME`, as the loader does it, and not by its file
  name. With a file of the right name and another `DT_SONAME`, the loader would go on to
  the host's folders, so Ze refuses it.
- Every memory file is close-on-exec until `Become`, so no other child of Ze gets one.
  `Become` clears the flags while no other child can be started.
- `Become` takes `LD_PRELOAD`, `LD_LIBRARY_PATH` and `LD_AUDIT` out of the environment.
  Each of them makes the loader take a library from the host.
- The library itself is in the table as `libze-memory.so`, in the folder of the
  libraries.
- A program without a loader is one memory file. It gets no library and no table.

A component tells the refusals apart with `errors.Is`:

| Error | Cause |
|-------|-------|
| `ErrMemoryForbidden` | `vm.memfd_noexec` is 2. The setting is read, because a security policy answers the same `EACCES` |
| `ErrMemoryPolicy` | A security policy refused the memory file, the mapping of its code, or the start |
| `ErrMemoryUnsupported` | The kernel does not know `MFD_EXEC`, or it is not Linux |
| `ErrMemoryShort` | `ENOMEM` or `ENOSPC`. `MemoryRequest.NeedBytes` answers how much memory the load holds at most |
| `ErrBundleAltered` | The archive is damaged or differs from its manifest. The text names the file |
| `ErrBundleLacksFile` | The bundle has no such module, or lacks a library that a chosen file needs |

<!-- source: internal/core/programbundle/memory.go -- MemoryRequest, MemoryProgram, memoryTable -->
<!-- source: internal/core/programbundle/memory_load.go -- LoadMemory, store, chooseLibraries, neededBy -->
<!-- source: internal/core/programbundle/memory_linux.go -- CheckMemoryStart, Become, memoryRefusal, placeMemoryTable -->

## VPP's part of the start

`internal/component/vpp` decides what is loaded, calls the code above, and checks the
result. Both start methods run the same command, `ze vpp bundle exec`: systemd through
`ze-vpp@<release>.service`, and Ze as its own child where there is no systemd. The child
runs `/proc/self/exe`, so it also starts when an update deleted the `ze` file.
<!-- source: internal/component/vpp/register.go -- runConfiguredVPP -->
<!-- source: internal/plugins/systemd/vppunit.go -- BuildVPPUnitFile -->

### Where VPP comes from

`resolveVPPSource` answers it for the daemon, the start command, `ze doctor` and
`ze version --extended`:

| Case | VPP starts from |
|------|-----------------|
| `ZE_FOLDER` is set | The files of `vpp` in that folder, or a refusal. Never memory |
| `ze` carries VPP | Memory |
| Neither | The files of `vpp` beside `ze`, or a refusal |

The unit of VPP does not have the environment of `ze.service`, so the start command
cannot see `ZE_FOLDER`. It follows the `path` line of the `plugins` section of
`startup.conf`, which the daemon always writes:

| `path` line | What the start command does |
|-------------|-----------------------------|
| `/ze-memory/lib/vpp_plugins` | Starts from memory. A `ze` without VPP refuses |
| `<folder>/lib/vpp_plugins` | Checks the files of `<folder>` and starts them, or refuses |
| Any other path | Refuses |
| None, in a file that a person wrote for `--config` | Asks `resolveVPPSource` in its own process |

A folder typed as `--bundle-dir` wins over the line.
<!-- source: internal/component/vpp/bundle.go -- resolveVPPSource, vppBundleInFolder, checkVPPFiles -->
<!-- source: internal/component/vpp/startupchoice.go -- startCommandBundle, parseStartupChoice -->

### The steps

1. The daemon writes `startup.conf`. Just before a start, and not when it adopts a VPP
   that runs, it calls `CheckMemoryStart`. A commit that enables VPP calls it too, so a
   host that refuses programs in memory refuses the commit.
2. The start command loads the plugins that `startup.conf` enables, and every crypto
   engine and driver of the bundle. It writes the number of files and their size to
   standard error, which is the journal in the unit.
3. It stores what it gives VPP, then the start record, and calls `Become`.
4. The daemon connects, checks what VPP loaded, stores the result, and only then programs
   anything in VPP.

A refusal before the start record is written leaves none, so no record names a VPP that
was never tried.

- **`startup.conf` appears whole.** The daemon publishes it by an atomic rename. VPP reads
  the file again by itself after the start command became VPP. So the start command
  compares the bytes once more just before it writes its records, and refuses when they
  changed.
- **The file that Ze writes needs its `path` line.** Ze writes one file, at
  `/run/ze-vpp/startup.conf`, and the start command refuses it without the line. A file in
  another place, named with `--config`, is a person's, and may leave the line out.
- **The wait for the API socket ends after 30 seconds**, the load into memory included. It
  ends at once when the process of VPP is gone.
<!-- source: internal/component/vpp/lifecycle.go -- startVPPInstance, checkStartFromMemory -->
<!-- source: internal/component/vpp/memorystart.go -- checkMemoryStart, checkVPPMemoryStartForCommit -->
<!-- source: internal/component/vpp/startcommand.go -- startVPPCommand.run, loadVPP, writeRecords -->

### The files in `/run/ze-vpp`

The daemon, the start command and `ze doctor` are three processes, so they tell each
other through files. Each is written by an atomic rename:

| File | Writer | Content |
|------|--------|---------|
| `start-modules` | The start command | The plugins, engines and drivers it gives VPP |
| `start-record` | The start command, after `start-modules` | The identity of the process: its pidfd inode and the digest of the manifest |
| `start-check` | The daemon | The result of the check: VPP may be used, was refused, or was not checked |
| `start-refusal` | The start command and the daemon | Why the last start was refused: code, problem, why, fix. The daemon deletes it once a VPP is in use, and when VPP is disabled |

`start-modules` and `start-check` hold the pidfd inode of their VPP. A file with another
inode counts as absent.
<!-- source: internal/component/vpp/startfiles.go -- vppStartFiles, startModules, startCheck, startRefusal -->

### The check after the start

Ze asks VPP with `show plugins`, `show crypto engines` and `show device drivers`, and
compares the names with `start-modules`. It does so for a VPP from files too.

| Result | What Ze does |
|--------|--------------|
| Nothing is missing | It uses VPP |
| An engine is missing, and `show logging` says that its init failed | The engine refused this CPU. Ze logs the reason as a warning and uses VPP |
| Anything else is missing, or an answer cannot be read | It stops this VPP, reports `doctor-vpp-module-missing`, and tries again |
| The result cannot be stored | It stops this VPP, reports `doctor-vpp-process`, and tries again |
| The connection is lost during the check | The same, and no result is stored: it says nothing about what VPP loaded |

VPP loads these files only while it starts, so one check holds for the life of the
process. A daemon that restarts and finds VPP running in its unit reads the stored result
and asks nothing. When there is no result but `start-modules` is there, no daemon has
programmed this VPP yet, and the check runs now. When nobody can say what VPP was given,
Ze keeps it, because it may be forwarding, and reports `doctor-vpp-not-checked`.
<!-- source: internal/component/vpp/modulecheck.go -- settleModuleCheck, checkVPPModules, settleWithoutRecord -->
<!-- source: internal/component/vpp/startup_cli.go -- runManagedStartupSteps -->

### When Ze stops a VPP that runs

VPP reads its settings only while it starts. Under systemd it also outlives the manager
that started it. So the commit path, and nothing else, stops it for another
configuration:

| Event | The VPP that runs |
|-------|-------------------|
| The daemon stops or restarts, with systemd | Runs on, and the next daemon adopts it. Ze compares no settings then |
| A commit disables VPP, or changes a setting that VPP reads at its start | Ze stops its unit, waits until systemd reports it as ended, and only then starts the next VPP or drops the files of the last start. When the unit cannot be stopped, the commit is refused and that VPP stays in use |
| The VPP of a commit is refused | Ze stops that one too, and starts VPP with the settings of before. When the start at boot was refused as well, the manager of before goes on trying |
| `ze` died without systemd, and its VPP runs on | Nobody owns that VPP any more. When the start record proves that it is Ze's, the next `ze` ends it through its pidfd and then starts its own. Any other VPP on the socket is left alone and reported as `doctor-vpp-not-ours` |

After an upgrade that kept VPP, that VPP is in the unit of the release before. The commit
stops it there.
<!-- source: internal/component/vpp/startup_lifecycle.go -- vppLifecycle.Install, vppLifecycle.replace, vppStopFor -->
<!-- source: internal/component/vpp/stopforcommit.go -- prepareVPPStopForCommit, stopVPPUnitForCommit -->
<!-- source: internal/component/vpp/lifecycle.go -- settleOwnVPPProbe, endOwnerlessVPP, connectStartedVPP -->

### What `ze doctor` judges in its own process

`ze doctor` has not the environment of `ze.service`, so it can miss a `ZE_FOLDER` that the
daemon has. Without one it follows the `path` line of `startup.conf`, as the start command
does. A refusal beside a VPP that was accepted and still runs is of a start that somebody
tried by hand, and is not reported. A user who may not enter `/run/ze-vpp` gets one
warning.
<!-- source: internal/component/vpp/bundle.go -- nextVPPBundle, storedStartFindings, acceptedVPPRuns -->

### From an error to a doctor code

`memoryStartRefusal` is the one place that gives an error of the shared code its doctor
code and its fix:

| Error | Code |
|-------|------|
| `ErrMemoryForbidden`, `ErrMemoryPolicy`, `ErrMemoryUnsupported`, and an error of no kind | `doctor-vpp-memory-refused` |
| `ErrMemoryShort` | `doctor-vpp-memory-short` |
| `ErrBundleAltered` | `doctor-vpp-bundle-damaged` |
| `ErrBundleLacksFile` | `doctor-vpp-bundle-mismatch` |

The [VPP guide](../guide/vpp.md#when-vpp-does-not-start) says what an operator does for
each code.
<!-- source: internal/component/vpp/memorystart.go -- memoryStartRefusal -->

## Rules for the code

- **Copy, then seal.** After a memory file is written, add the seals
  `F_SEAL_WRITE`, `F_SEAL_GROW`, `F_SEAL_SHRINK` and `F_SEAL_SEAL`. Nobody can
  change it afterwards, the process included.
- **Check before the start.** Compare each file with the SHA-256 in the embedded
  manifest once it is in memory and sealed. What was checked is then what runs.
- **Ask for `MFD_EXEC`.** Where `vm.memfd_noexec` is 1, a memory file without that
  flag cannot be executed.
- **Clear close-on-exec** on these files just before `execve`, because VPP opens them by
  number after it. `Become` does that.
- **Load what the configuration enables.** Each file costs its size in memory while
  VPP runs. With DPDK, which Ze enables by default, that is about 79 MB on amd64 and
  65 MB on arm64. Without it, 54 and 47 MB.
- **Name the memory file of the loader `vpp`.** `/proc/<pid>/exe` then reads
  `/memfd:vpp (deleted)`. Linux adds "(deleted)" to every file that was never on a
  drive, and an operator will ask about it.
- **`/proc` must be mounted** in the place where VPP starts.

## What it does not need

- No root and no capability. The test process had none.
- No mount, no loop device and no user namespace.
- No writable folder for the VPP program. VPP still writes its sockets and its log
  where its configuration says.
- No other bundle format. The bytes come from `vpp-bundle.tar.zst`.

## Where it cannot work

| Host | Why |
|------|-----|
| `vm.memfd_noexec` is 2 | The kernel refuses every executable memory file |
| A security policy that forbids executing memory files, such as an SELinux policy | The policy refuses the memory file, the mapping or the `execve`. Not tested |
| A kernel older than 6.9 | Ze needs pidfs to manage VPP, whichever way VPP starts |

Ze refuses there and names the cause and its fix. It never writes VPP to a drive instead. A security tool that
watches for programs started from memory can also raise an alert or block VPP, and
must then be told to allow Ze.

The appliance does not use this. Its VPP is a set of files in a read-only image, and
`ZE_FOLDER` names them.

## Why not the other ways

| Way | Why not |
|-----|---------|
| Jump to the bytes where they lie in the ze file | Linux starts a program only from the start of a file, and the loader needs each library as a file. Doing the kernel's and the loader's work in Ze would also put VPP in a Go process that has threads of its own |
| A patch to VPP that takes the path of each plugin from `startup.conf` | It would fail loudly when VPP changes, but it helps VPP alone. Thomas chose the wrapper |
| A `ze` process beside the daemon that answers its file calls from outside, through seccomp user notification | It works, all in Go: the same day, real VPP started this way with its crypto engines, and `ze` answered 114 of its 146 file calls. It also needs no preloaded library, so it could serve a daemon that makes its system calls without the C library. But the process must stay for as long as the daemon runs (175 MB in that rough test). When it was killed, VPP ran on and answered its CLI, but every later `open` failed with `ENOSYS`, because Linux never removes the filter. Thomas chose the library inside `ze` |
| Mount a squashfs that lies inside the ze binary | It works, and was tested the same day (`plan/records/ruling-vpp-runs-from-the-ze-binary.md`). It needs root to mount, so it fits only installs where root owns the ze file. Thomas refused it |
| Unpack to a private tmpfs | Needs a user namespace, and holds the whole bundle in memory |
| Link VPP and its plugins into one program | A large change to how VPP is built, to carry through each new version |

## What was measured

### Ze itself, without systemd

On 2027-01-01 `ze` itself started VPP v26.06 from memory on the amd64 server `claude`, in
a container without systemd. Every other measurement below was made before Ze used this
start.

| Question | Answer |
|----------|--------|
| How long until VPP was ready and checked? | 4 seconds |
| What is in memory? | 23 files, 78 MB |
| What does `/proc/<pid>/exe` read? | `/memfd:vpp (deleted)` |
| Is a file of VPP on the disk? | No |
| What did VPP load by itself? | Three crypto engines and three drivers |
| What happened when `ze` was killed? | VPP ran on |

The start under systemd, with traffic, is not proven yet.

### The side test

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

### Both architectures, with a library built by zig

The same day, `zig cc` 0.17.1 on macOS compiled the wrapper library for amd64 and arm64
against glibc 2.39, with no container. Each file is about 7 KB, and two builds in two
folders gave the same bytes. Real VPP then started with each one, as uid 1000 with no
capability and with no file mapped from a drive:

| | amd64, on the server | arm64, in a container on the Mac |
|---|---|---|
| VPP opened its CLI socket after | 346 ms | 229 ms |
| Files in memory | 56.2 MB | 50.0 MB |
| Crypto engines | openssl, native, ipsecmb | openssl, native, which are all that the arm64 bundle holds |
| Plugins | the five asked for | the five asked for |

### With the code of the tree

The same evening `LoadMemory` and `Become` started real VPP from the published arm64
bundle `v26.06-arm64-71fc334917daac11`, in a container on the Mac, with the acl, nat,
tap and wireguard plugins and no DPDK. The time includes the decompression, which the
runs above left out:

| Measure | Value |
|---------|-------|
| Time to read, check and seal the files, from the compressed bundle | 142 ms |
| Files in memory | 24, 50.0 MB |
| Files of a drive mapped by the process | none, apart from VPP's own shared memory in `/dev/shm` |
| Crypto engines | openssl, native |
| Device drivers | atlantic, iavf, ige, each shown with its own file name |
| Stop on `SIGINT` | exit status 0 |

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

The short process name, which `ps -o comm` shows, is the number of the loader's memory
file (`8`) until the program sets its own. VPP names itself `vpp_main`.

**Not proven:** VPP itself under the unit, with its card steps and with traffic; DPDK with a
card, and hugepages; a physical network card; arm64 outside a container; a Red Hat kernel with SELinux; and the restart that
adopts a running VPP.

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| The glibc loader compares a requested library name with the `DT_SONAME` of every object it has already loaded, before it searches any path. | https://github.com/bminor/glibc glibc-2.39 elf/dl-load.c _dl_map_object | verified: read in the source, and VPP started with a library path that does not exist | 2026-12-31 |
| Where `vm.memfd_noexec` is 1, `memfd_create` without `MFD_EXEC` answers a file that cannot be executed. Where it is 2, `memfd_create` without `MFD_NOEXEC_SEAL` is rejected. The setting belongs to the pid namespace. | https://github.com/torvalds/linux v7.3 Documentation/userspace-api/mfd_noexec.rst | verified: read in the kernel's documentation | 2026-12-31 |
| VPP v26.06 finds its crypto engines and its drivers from the target of `/proc/self/exe`, not from the plugin path setting. | https://github.com/FDio/vpp c3200b88dc src/vnet/crypto/crypto.c vnet_crypto_load_engines, https://github.com/FDio/vpp c3200b88dc src/vnet/dev/dev.c | verified: read in the source, and `show crypto engines` was empty until the test answered that link | 2026-12-31 |
| VPP v26.06 leaves an engine out of `show crypto engines` when its init answers an error, and logs `<name> crypto engine init failed: <reason>`. The `ipsecmb` engine answers "AES ISA not available on this CPU" on a CPU without AES instructions. | https://github.com/FDio/vpp c3200b88dc src/vnet/crypto/crypto.c, https://github.com/FDio/vpp c3200b88dc src/crypto_engines/ipsecmb/ipsecmb.c | verified: read in the source | 2026-12-31 |
| VPP v26.06 keeps the last 512 log entries and overwrites the oldest. A line it wrote at its start is gone later. | https://github.com/FDio/vpp c3200b88dc src/vlib/log.c | verified: read in the source: `.size = 512`, and the next index is taken modulo that size | 2026-12-31 |
| No binary API message of VPP v26.06 lists its crypto engines or its device drivers. The CLI commands `show crypto engines` and `show device drivers` do. | https://github.com/FDio/vpp c3200b88dc src/vnet/crypto/crypto.api, https://github.com/FDio/vpp c3200b88dc src/vnet/dev/dev.api | verified: both API files read | 2026-12-31 |
| `show device drivers` of VPP v26.06 takes the shared object of a driver from `dladdr`, which for a memory file ends in the file number. | https://github.com/FDio/vpp c3200b88dc src/vnet/dev/cli.c show_device_drivers_cmd_fn | verified: read in the source | 2026-12-31 |
| VPP v26.06 opens its own program file, by the path it read from `/proc/self/exe`, to read its symbols. | https://github.com/FDio/vpp c3200b88dc src/vppinfra/elf_clib.c add_section | verified: read in the source, and VPP printed that open as failed in the side test and ran on | 2026-12-31 |
| The glibc loader searches its built-in folders `/lib` and `/usr/lib` last, whatever `--library-path` and `--inhibit-cache` say, and then takes a library from the host with no message. | https://github.com/bminor/glibc glibc-2.39 elf/dl-load.c _dl_map_object | verified: read in the source | 2026-12-31 |
| A kernel that does not know `MFD_EXEC` answers `EINVAL`. The flag dates from Linux 6.3, and pidfs from Linux 6.9. | https://github.com/torvalds/linux v7.3 mm/memfd.c, https://github.com/torvalds/linux v6.9 fs/pidfs.c | verified: read in the source of the named versions | 2026-12-31 |
| glibc loads `libgcc_s.so.1` by itself, by name, for `backtrace`, `pthread_cancel` and `pthread_exit`. No file of the VPP v26.06 bundle names it as needed, the bundle does not hold it, and `dpdk_plugin.so` imports `backtrace` and `pthread_cancel`. | https://github.com/bminor/glibc glibc-2.39 misc/unwind-link.c __libc_unwind_link_get, https://github.com/bminor/glibc glibc-2.39 nptl/pthread_cancel.c | verified: read in the source, and the imports read from the amd64 bundle | 2026-12-31 |
| The VPP v26.06 CLI command `restart` closes the open files of VPP, its CLI and API sockets among them, and then executes the first word of its command line. Ze gives VPP the first word `vpp`, which is no path, so nothing starts. | https://github.com/FDio/vpp c3200b88dc src/vlib/cli.c restart_cmd_fn | verified: read in the source, not run | 2026-12-31 |
| The glibc loader runs the constructors of a preloaded library before `main` of the program. `liblcp.so` of VPP v26.06 registers its init function `lcp_interface_init` in a constructor. Preloaded, it registers before VPP is ready for it, and VPP ends with SIGSEGV in `vlib_punt_register`, called from `lcp_interface_init`. Opened together with the plugin that needs it, it does not. | https://github.com/bminor/glibc glibc-2.39 elf/dl-init.c _dl_init, https://github.com/FDio/vpp c3200b88dc src/vlib/init.h VLIB_DECLARE_INIT_FUNCTION, https://github.com/FDio/vpp c3200b88dc src/plugins/linux-cp/lcp_interface.c lcp_interface_init | verified: the constructors read in the source, and the crash reproduced on amd64 in a Debian 13 systemd guest and on arm64 in a container. Why the earlier registration changes the order of the init functions was not traced | 2027-01-01 |
| `dlopen` of glibc 2.39 with `RTLD_GLOBAL` makes the opened file and every library in its search list global. That list holds the libraries the file needs, also one that an earlier `dlopen` loaded without `RTLD_GLOBAL`. | https://github.com/bminor/glibc glibc-2.39 elf/dl-open.c add_to_global_update | verified: read in the source: the function walks `l_searchlist` of the opened file and marks each object that is not global yet | 2027-01-01 |

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Ze starts VPP directly from the bytes in the ze binary. In Thomas's words (voice-transcribed), on the design that mounted an image from the ze file as root: "This is not the design I want. I want you to try to pass it through directly. And if you can't, you must explain you why you can't." | A design that mounts VPP, or that needs root to start it, while the direct start works | plan/records/ruling-vpp-runs-from-the-ze-binary.md | 2026-12-31 |
| A preloaded wrapper answers the file calls of a program that starts from memory, and the mechanism is not tied to VPP. In Thomas's words (voice-transcribed), offered a patch to VPP or the wrapper: "that way we can use it with other daemons" | A change to VPP for this purpose, and a wrapper or a start that names VPP in shared code | plan/records/ruling-vpp-runs-from-the-ze-binary.md | 2026-12-31 |
| A build of Ze without VPP needs no C compiler, and `zig cc` is the one C compiler for what VPP support needs. In Thomas's words (voice-transcribed): "if we do not compile with VPP no C compiler should be required"; "zig cc would be used to compile everything - so no need to install another C compiler - we only use one" | A C compiler or a container as a condition of building Ze without VPP, and a second C compiler beside zig for the wrapper | plan/records/ruling-vpp-runs-from-the-ze-binary.md | 2026-12-31 |
| One program is on the disk, `ze`. Two services may run it. In Thomas's words (voice-transcribed): "you can have two services but one binary, you can not have ze-vpp and ze on the disk you have only ze" | A second Ze program on the disk for VPP | plan/records/ruling-vpp-runs-from-the-ze-binary.md | 2026-12-31 |
