# Starting VPP straight from the ze binary

Ze carries VPP inside its own binary. On a Linux server it starts VPP from those
bytes, with nothing written to a drive, nothing mounted and no root. This page says
how, why it works, and what was proven.

**Status, 2027-01-01:** this is the only way a `ze` that carries VPP starts it, unless
`ZE_FOLDER` or `--bundle-dir` names a folder. Ze started real VPP this way on amd64, in
a container without systemd ("Ze itself, without systemd" below), and IPsec and WireGuard
crossed it both ways, also while `ze` was killed. The start under systemd, with traffic, is
not proven yet.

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
2. The start command takes the start lock ("The start lock", below), and starts nothing
   when another process holds it. Then it loads the plugins that `startup.conf` enables,
   and every crypto engine and driver of the bundle. It writes the number of files and
   their size to standard error, which is the journal in the unit, and the file
   `vpp-output` without systemd.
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
other through files. The first four are written by an atomic rename:

| File | Writer | Content |
|------|--------|---------|
| `start-modules` | The start command | The plugins, engines and drivers it gives VPP |
| `start-record` | The start command, after `start-modules` | The identity of the process: its pidfd inode and the digest of the manifest |
| `start-check` | The daemon | The result of the check: VPP may be used, was refused, or was not checked. Also that Ze began to run the `startup-cli-file` in this VPP, and the SHA-256 of the file once it ran to its end |
| `start-refusal` | The start command and the daemon | Why the last start was refused: code, problem, why, fix. The daemon deletes it once a VPP is in use, and when VPP is disabled |
| `start.lock` | The start command makes it, and nobody deletes it | Nothing. Who holds its lock is what counts |
| `vpp-output`, `vpp-output.before` | The start command and VPP, without systemd alone | What they print, of this start and of the one before. At most about 1 MiB each while `ze` is connected |

`start-modules` and `start-check` hold the pidfd inode of their VPP. A file with another
inode counts as absent.
<!-- source: internal/component/vpp/startfiles.go -- vppStartFiles, startModules, startCheck, startRefusal -->

**The start lock.** VPP needs seconds to load, and has no start record until then. So the
start command takes a POSIX record lock (`F_SETLK`, for writing) on `start.lock` before it
loads anything. The lock belongs to the process and not to the program, so it lives across
`execve` and ends with VPP. `F_GETLK` names the PID of the holder. Ze opens a pidfd for
that PID and asks again: the same answer, while that process still runs, proves it.

- Linux drops such a lock when its process closes any descriptor of the file. So the
  start command opens the file once, keeps that descriptor without close-on-exec, and
  never opens the file again. Neither the loader nor the library of this page opens it.
- The descriptor gets the lowest free number, far below 1000, because it is opened before
  the memory files. The library reads only the numbers in its table.
- Linux keeps the lock over the `execve` of a program with threads since version 5.11.
- A start by hand as root can leave a lock file that the user of Ze may not write. The
  refusal then gives the `chown` command for it, which a running VPP does not notice. It
  never advises to delete the file: a lock on a new file would not meet the one that a
  running VPP holds.
<!-- source: internal/component/vpp/startlock_unix.go -- takeStartLock, startLockHolder -->
<!-- source: internal/component/vpp/startlock.go -- lockedVPP -->
<!-- source: internal/component/vpp/startcommand.go -- startVPPCommand.run, lockRefusal -->
<!-- test: internal/component/vpp/startlock_linux_test.go TestStartLockLivesAcrossExec -->
<!-- test: internal/component/vpp/startlock_owner_test.go TestStartLockOfAnotherUserNamesItsFix, TestStartCommandMayNotWriteTheLock -->

**What VPP prints, without systemd.** Standard error of `ze` is a pipe that `ze` reads
itself (`crashlog.Init`). A VPP that outlives `ze` would write into a pipe that nobody
reads, which gives `EPIPE` and `SIGPIPE`. So the start command and VPP print into
`vpp-output`, and the log of `ze` does not show it. Each start begins a new file and keeps
the one before, which holds the last words of a VPP that crashed.
<!-- source: internal/component/vpp/vppoutput.go -- openVPPOutput -->
<!-- source: internal/component/vpp/lifecycle.go -- startExecVPPInstance -->
<!-- test: internal/component/vpp/startlock_linux_test.go TestVPPPrintsIntoAFile -->

`/run` is memory, so the file has a limit. When it passes 1 MiB, Ze cuts it to its last
256 KiB. The worker that asks VPP each second whether it is alive does this after an answer,
so an adopted VPP has the limit too, and the output of a VPP that died or hangs is not
touched. VPP holds the file open, so Ze cuts the file itself and VPP appends to what stays. A
line printed during the cut can be lost. While no `ze` is connected to VPP, nothing limits
the file.
<!-- source: internal/component/vpp/vppoutput.go -- limitVPPOutput, cutVPPOutput -->
<!-- test: internal/component/vpp/vppoutput_test.go TestVPPOutputIsCutWhileVPPWrites, TestOutputOfAnAdoptedVPPIsLimited, TestOutputThatCannotBeCutIsReportedOnce -->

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
process. A daemon that comes back and finds its VPP running, with systemd or without,
reads the stored result and asks nothing. When there is no result but `start-modules` is
there, no daemon has programmed this VPP yet, and the check runs now. When nobody can say
what VPP was given, Ze keeps it, because it may be forwarding, and reports
`doctor-vpp-not-checked`. A VPP that Ze started as its own child just now forwards nothing
yet, so without its list it is stopped instead.
<!-- source: internal/component/vpp/modulecheck.go -- settleModuleCheck, checkVPPModules, settleWithoutRecord -->
<!-- source: internal/component/vpp/startup_cli.go -- runManagedStartupSteps -->

### When a ze finds its VPP running

VPP outlives a `ze` that died, on every host, and with systemd also one that announced a
planned restart. It never outlives a `ze` that stopped.
Before each start the next `ze` looks for that VPP through the start record. It does not
use the API socket for this, because a VPP that loads or hangs answers on no socket. It
opens a pidfd for the PID of the record and compares the inode with the one in the record,
so it never signals a process that got the same PID later. Without a record that names a
running process, it asks who holds the start lock.

| What `ze` finds | What it does |
|-----------------|--------------|
| No record, or one whose process is gone, and nobody holds the start lock | Starts VPP. Any other VPP on the socket is `doctor-vpp-not-ours`, and is left alone |
| A holder of the start lock without a record: a VPP that loads | Waits for its record, with the limits of a VPP that does not answer, and then decides by the rows below. The limits count again from the record |
| A holder of the start lock that has no record that can be read, and that gives no answer within those limits | Ends it, and starts VPP. The lock proves that it is Ze's own, and a silent VPP is ended whichever release it is of |
| A holder of the start lock that has no record that can be read, and that answers | Neither uses nor ends it. It is Ze's own by the lock, but nobody can say of which release. Ze reports `doctor-vpp-process` with the command that restarts it, which writes a new record, and tries again. This VPP waits for a person |
| The VPP of another Ze release (another manifest digest) | Ends it once and starts its own. With systemd, one that no `ze-vpp@` unit holds is `doctor-vpp-not-ours` and stays |
| A VPP of this release without a plugin that it must not run without | Ends it before it programs anything in it or publishes the ready event, and starts VPP with the plugin (next section) |
| A VPP of this release that answers | Adopts it, with the same process |
| A VPP of this release that does not answer within `alive-time` and then `verify-time` of `vpp recovery`, 30 seconds by default | Ends it, as the recovery does with a running VPP, and starts VPP |
| A VPP that it has to end and cannot | Starts nothing beside it, reports `doctor-vpp-process` with the command that ends it, and tries again |
| A process about which it cannot tell | The same, without that command. Ze never takes "cannot tell" for "is not there" |

Ze ends a VPP through its unit when one holds it, and else with `SIGKILL` through the
pidfd. It starts the next one only after the kernel proved the end of that process, and
after systemd reported the end of the unit, so that its network card steps are over.

**What counts as no answer.** One try to connect has `alive-time`, as long as a running
VPP has for one answer. Ze ends the VPP only when VPP caused the failure of every try: the
try ran out of time, found nobody listening or no socket, or VPP closed the connection
before it answered. Any other failure, such as too many open files in `ze`, says nothing
about VPP. One such try is enough: Ze then leaves that VPP running, reports
`doctor-vpp-process` and tries again.

**An adopted VPP is treated as one that Ze started.** Without systemd it is no child of
this `ze`, so only the pidfd tells that it ended. Ze then starts VPP again. A normal stop
of `ze` ends it, also when `ze` still waited for it, and so does a commit that needs
another VPP.

**A VPP process runs `vpp startup-cli-file` once.** VPP refuses some commands a second
time. So Ze stores in `start-check` that the file ran to its end, with the SHA-256 of its
content, and an adopted VPP runs it no more. When the content changed since, Ze does not
run it either and logs a warning: the file is for the start of VPP, so a change takes
effect at the next restart of VPP, like every setting that VPP reads at its start. The
same holds for a VPP that was not checked, because nobody can say what it ran. An adopted
VPP that ran no file yet runs it now.

Before the first command, Ze stores in `start-check` that the file starts. When it cannot,
it runs no command, refuses that start and tries again. A file that fails half way leaves
this mark without the SHA-256. Without systemd, Ze ends a VPP that it started itself, and the
next one runs the file from the top. A VPP that stays, in its unit or adopted, does not run
it again, because the commands before the failed one are in VPP already. The next try, of
this `ze` or of the next one, uses that VPP and warns that it may lack some of the commands
until the file is corrected and VPP restarts.
<!-- source: internal/component/vpp/startupclionce.go -- runStartupCLIOnce -->
<!-- test: internal/component/vpp/startupclionce_test.go TestStartupCLIRunsOnceInAVPP, TestStartupCLIIsNotRunInAnUncheckedVPP, TestStartupCLIThatFailedRunsNoMoreInThatVPP, TestStartupCLINeedsItsMark -->

**The time for an old VPP is not taken from the new one.** A start has 45 seconds to get
ready, and they begin when the old VPP is settled. At boot the VPP plugin waits at most 60
seconds for old VPPs (`oldVPPWaitMax`), counted once from the first look at one. Then `ze` starts without VPP, and the manager
goes on alone. The default limits fit in that time. Raised ones may not, because they can
add up to 599 seconds. A unit of another release that does not stop is a refused start: it
ends the wait, and the manager tries again with a growing pause.
<!-- source: internal/component/vpp/runningvpp.go -- recordedVPP, runningOwnVPP, settleOldVPP, awaitStartRecord, reachOldVPP, provesSilence, comesFromVPP, unrecordedVPP, stopOldVPP, endVPPProcess, endAdoptedVPP, endVPPLeftByManager, holdStartClock -->
<!-- source: internal/component/vpp/process_identity.go -- classifyPeerIdentity, classifyWithoutRecord -->
<!-- test: internal/component/vpp/runningvpp_limits_test.go TestLoadingVPPIsNoSecondStart, TestSlowVPPIsUsed, TestFailureOfZeEndsNoVPP, TestOneFailureOfZeEndsNoVPP, TestOldVPPWaitHasOneEnd, TestUnitThatDoesNotStopIsARefusal, TestNormalStopEndsTheVPPThatWasNotUsedYet -->
<!-- source: internal/component/vpp/lifecycle.go -- startVPPInstance, adoptVPPWithoutUnit, useConnectedVPP -->
<!-- source: internal/component/vpp/startup_lifecycle.go -- oldVPPWaitMax, vppLifecycle.replace -->
<!-- test: internal/component/vpp/runningvpp_test.go TestOwnerlessVPPIsAdopted, TestVPPWithoutAReadableRecordIsStillOurs, TestRecordedVPPIsFoundWithoutItsSocket, TestOwnerlessVPPOfAnotherReleaseIsReplacedOnce, TestSilentVPPIsEndedAfterTheLimits, TestAdoptedVPPIsSupervisedWithoutSystemd, TestOldVPPTakesNoTimeFromTheStart -->
<!-- test: internal/component/vpp/startwait_test.go TestOwnerlessVPPThatStaysStopsTheStart -->

### An adopted VPP that lacks a plugin

Ze compares no settings when it adopts, and VPP loads plugins only while it starts. So the
configuration can enable a plugin that this VPP was not given, because it changed while no
`ze` ran.

| Question | Answer |
|----------|--------|
| When is a plugin known to be absent? | When `start-modules` of this process does not name it. Without a list that can be read, when VPP knows none of the messages that Ze needs from the plugin. A timeout or a lost connection is no answer, and neither is a plugin whose messages have another layout |
| Which plugins must VPP not run without? | Those whose startup feature sets `NeededBy`. Today these are the plugins of the [VPP firewall](firewall/fw-6-firewall-vpp.md#the-vpp-plugins-the-firewall-loads). Ze replaces a VPP that lacks one |
| What happens without any other plugin? | Ze adopts that VPP. It does not ask for the messages of the absent plugin, then or at a later commit, and says that LCP is off when the LCP plugin is the absent one. What programs that plugin refuses its own part and reports it |
| What does Ze say then? | A warning under `doctor-vpp-module-missing`, with the subject `adopted-vpp` on the report bus, so that the end of a refused start does not end it. `ze doctor` compares `start-modules` with the `enable` lines of `startup.conf` |
| When does the warning end? | When a VPP with every enabled plugin is in use, or when VPP is disabled |
| And a later commit? | One that makes the firewall need the absent plugin gets another VPP, also when `startup.conf` enabled that plugin before for another feature |
<!-- source: internal/component/vpp/absentplugins.go -- neededPlugins, withoutPlugins, pluginsNotGiven, pluginsNotAnswering, reportAbsentPlugins, publishLCP, absentPluginFindings -->
<!-- source: internal/component/vpp/startup_feature.go -- StartupFeature -->
<!-- source: internal/component/vpp/startup_requirements.go -- startupRequirements.needsAnotherVPP, startupRequirements.adopt -->
<!-- test: internal/component/vpp/absentplugins_test.go TestAdoptedVPPWithoutTheFirewallPluginIsReplaced, TestNoAnswerIsNoAbsentPlugin, TestAdoptedVPPMayLackAPlugin, TestAdoptedVPPWithoutLCPGetsNoLCPCommand, TestLiveCommitSkipsAnAbsentPlugin, TestAbsentPluginWarningEndsWithTheRestart -->

### When the first start of VPP fails

At boot `ze` comes up without VPP, whatever the reason, and its manager goes on trying with
growing pauses. So SSH is there to correct the cause. Each failed try is reported under its
own doctor code. A commit whose VPP does not start is refused, and Ze goes back to the
settings before it.
<!-- source: internal/component/vpp/startup_lifecycle.go -- vppLifecycle.replace -->
<!-- test: internal/component/vpp/stopforcommit_test.go TestBootGoesOnWhenVPPDoesNotStart -->

### When Ze stops a VPP that runs

VPP reads its settings only while it starts, and it can outlive the daemon that started
it. So a commit has to stop it. Beside the cases above, a stored refusal and the recovery
of a VPP that stops answering, nothing else does:

| Event | The VPP that runs |
|-------|-------------------|
| The daemon stops, with systemd | Ze stops its unit, which after an upgrade can be the one of the release before. A VPP of Ze's own outside every unit is ended by its process |
| The daemon announces a planned restart, with systemd | Runs on, and the next daemon adopts it. Ze compares no settings then, only which plugins VPP has |
| The daemon stops or restarts, without systemd | Ze ends it: a child, an adopted VPP, and one that it still waited for |
| The daemon is killed or crashes, on any host | Runs on, and the next daemon adopts it |
| A commit disables VPP, or changes a setting that VPP reads at its start | Ze stops its unit, waits until systemd reports it as ended, and only then starts the next VPP or drops the files of the last start. When the unit cannot be stopped, the commit is refused and that VPP stays in use. Without systemd, VPP ends with its manager |
| Such a commit, with systemd, while Ze's VPP runs outside every `ze-vpp@` unit | The commit is refused before it disturbs anything. Ze finds that VPP through the start record too, so a connection that is lost at that moment hides nothing. The refusal prints the command that ends that VPP and then starts the unit, and `doctor-vpp-outside-unit` prints the same one |
| The VPP of a commit is refused | Ze stops that one too, and starts VPP with the settings of before. When the start at boot was refused as well, the manager of before goes on trying |

**How Ze tells a stop from a planned restart.** The stop drain names it: the `vpp` plugin
registers a drain handler only to read the kind. `ze request restart` sends `restart`, and
`SIGTERM`, `ze request shutdown` and a fatal plugin send `stop`. When no drain arrived,
because a second signal skipped it, Ze stops VPP: a VPP that nobody controls is worse than
a pause. systemd sends the same `SIGTERM` for `systemctl restart ze` as for a stop, so that
stops VPP too. A self-update replaces the `ze` process without a stop, so VPP runs on.
<!-- source: internal/component/vpp/runningvpp.go -- endVPPLeftByManager, endVPPOfUnit -->
<!-- source: internal/component/vpp/register.go -- runVPPEngineWithOptions -->
<!-- source: cmd/ze/hub/drain.go -- stopDrainInput -->

After an upgrade that kept VPP, that VPP is in the unit of the release before. The commit
stops it there.
<!-- source: internal/component/vpp/startup_lifecycle.go -- vppLifecycle.Install, vppLifecycle.replace, vppStopFor, CheckStop -->
<!-- source: internal/component/vpp/register.go -- refuseUnstoppableVPP -->
<!-- source: internal/component/vpp/stopforcommit.go -- prepareVPPStopForCommit, runningVPP, stopVPPUnit -->
<!-- source: internal/component/vpp/runningvpp.go -- endRecordedVPP, moveIntoUnitCommand -->
<!-- source: internal/component/vpp/lifecycle.go -- connectStartedVPP, stopAndCleanupActive -->
<!-- test: internal/component/vpp/stopforcommit_test.go TestCommitStopsTheVPPInItsUnit, TestCommitIsRefusedBesideAVPPOutsideItsUnit, TestCommitStopsTheVPPThatFollowsACrash -->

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
| Does it start as user `ze` with `NoNewPrivileges=true`? | Yes, with exactly `CAP_NET_ADMIN`, `CAP_NET_RAW` and `CAP_IPC_LOCK`, read from `/proc`. Since 2027-01-02 the unit gives the first two alone |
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
| A POSIX record lock (`fcntl` with `F_SETLK`) belongs to the process and not to the descriptor. It stays over `execve`. When the process closes any descriptor of the file, all its locks on that file are gone, also by a close-on-exec flag. `F_GETLK` answers the PID of the process that holds a lock in the way. | https://pubs.opengroup.org/onlinepubs/9799919799/functions/fcntl.html 2027-01-01 fcntl, https://pubs.opengroup.org/onlinepubs/9799919799/functions/exec.html 2027-01-01 exec, https://man7.org/linux/man-pages/man2/fcntl_locking.2.html 2027-01-01 fcntl_locking(2), https://github.com/torvalds/linux v7.3 fs/locks.c locks_remove_posix | verified: read in POSIX.1-2024, in the Linux manual page, and in the kernel source, where each close of a descriptor calls `locks_remove_posix` | 2027-01-01 |
| A program with more than one thread keeps its POSIX record locks over `execve` since Linux 5.11. Before, `execve` copied the shared table of open files while the other threads still ran. The lock belonged to the old table, so it was lost. | https://github.com/torvalds/linux b6043501289e fs/exec.c begin_new_exec, https://github.com/torvalds/linux v5.10 fs/exec.c bprm_execve | verified: read in the source, not run on an older kernel. In v5.10 `unshare_files` comes before `de_thread`, and in v5.11 and v7.3 after it. The commit that moved it, "exec: Move unshare_files to fix posix file locking during exec", is in v5.11 and not in v5.10 | 2027-01-01 |
| VPP v26.06 refuses some CLI commands a second time. `create loopback interface instance 5` fails with "vnet_create_loopback_interface failed" when instance 5 is there already. | https://github.com/FDio/vpp c3200b88dc src/vnet/ethernet/interface.c loopback_instance_alloc | verified: read in the source, not run. The function answers no instance for a number in use, and the CLI command turns that into the error | 2027-01-01 |
| VPP v26.06 takes one IPsec SPD (the list of IPsec policies) for each interface. While one is bound, the API message `ipsec_interface_add_del_spd` refuses to add any SPD, also the same one, and answers -12 (`VNET_API_ERROR_SYSCALL_ERROR_2`). | https://github.com/FDio/vpp c3200b88dc src/vnet/ipsec/ipsec_spd.c ipsec_set_interface_spd, https://github.com/FDio/vpp c3200b88dc src/vnet/ipsec/ipsec_api.c vl_api_ipsec_interface_add_del_spd_t_handler | verified: read in the source | 2027-01-01 |

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Ze starts VPP directly from the bytes in the ze binary. In Thomas's words (voice-transcribed), on the design that mounted an image from the ze file as root: "This is not the design I want. I want you to try to pass it through directly. And if you can't, you must explain you why you can't." | A design that mounts VPP, or that needs root to start it, while the direct start works | plan/records/ruling-vpp-runs-from-the-ze-binary.md | 2026-12-31 |
| A preloaded wrapper answers the file calls of a program that starts from memory, and the mechanism is not tied to VPP. In Thomas's words (voice-transcribed), offered a patch to VPP or the wrapper: "that way we can use it with other daemons" | A change to VPP for this purpose, and a wrapper or a start that names VPP in shared code | plan/records/ruling-vpp-runs-from-the-ze-binary.md | 2026-12-31 |
| A build of Ze without VPP needs no C compiler, and `zig cc` is the one C compiler for what VPP support needs. In Thomas's words (voice-transcribed): "if we do not compile with VPP no C compiler should be required"; "zig cc would be used to compile everything - so no need to install another C compiler - we only use one" | A C compiler or a container as a condition of building Ze without VPP, and a second C compiler beside zig for the wrapper | plan/records/ruling-vpp-runs-from-the-ze-binary.md | 2026-12-31 |
| VPP stops when Ze stops, with systemd too. In Thomas's words, asked whether the rules of IPsec may stay in a VPP that runs on: "no, if ze stops VPP should stop" | A stop of Ze that leaves VPP forwarding | plan/records/ruling-vpp-stops-with-ze.md | 2027-01-01 |
| One program is on the disk, `ze`. Two services may run it. In Thomas's words (voice-transcribed): "you can have two services but one binary, you can not have ze-vpp and ze on the disk you have only ze" | A second Ze program on the disk for VPP | plan/records/ruling-vpp-runs-from-the-ze-binary.md | 2026-12-31 |
