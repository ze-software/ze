# Spec: vpp-runs-from-the-ze-binary -- VPP starts straight from the bytes in the ze binary, and Ze unpacks nothing

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P2 |
| Subsystem | vpp |
| Release reason | Thomas ordered it for the first release on 31 December 2026 ("right now") |
| RFC gaps | - |
| Depends | - |
| Phase | 4/5 (phases 1 to 3 are landed: `c66dde080a`, `271c7d60b2`, `7407cee41f`, and the five wiring tests in `0e1e6273cc`, each green in 80 of 80 runs under load. Phase 4 runs. Its code is landed in `b0369a363d`: the adoption, the refusal beside a VPP outside its unit, and the replacement of a VPP that lacks a plugin of the firewall. To do: the proofs with real VPP of "Proofs with real VPP") |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A `ze` that carries VPP unpacks it into a folder beside itself, checks and repairs that folder, and starts VPP from it. Thomas ordered that VPP starts directly from the bytes in the ze binary, with no mount and no root (`plan/records/ruling-vpp-runs-from-the-ze-binary.md`). How that works is `docs/architecture/vpp-direct-start.md`, which this spec does not repeat.

The goal: `ze vpp bundle exec` puts the files VPP needs into sealed memory files, checks them, and becomes VPP. VPP is not patched. A small library, embedded in `ze` and loaded from memory with VPP, answers VPP's file calls from those memory files. After the start Ze checks that VPP loaded each plugin, crypto engine and driver it was given. The unpacking goes, with everything that served it. The appliance and `ZE_FOLDER` keep VPP as files and start it as today.

The mechanism is generic: `internal/core/programbundle` starts a program from memory and names none.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/vpp-direct-start.md` - the design, its rules and its measurements
  → Decision: memory files, then the bundled loader with `--preload`, then VPP. No mount, no root, no user namespace
  → Decision: a preloaded library inside `ze` answers the file calls, and is not tied to VPP
  → Constraint: seal, then hash the sealed file; ask for `MFD_EXEC`; no close-on-exec after `Become`; preload only what VPP itself needs
- [ ] `docs/research/vpp-deployment-reference.md` - bundle, unit and start rulings
  → Constraint: no setting chooses the start method; an unproven VPP is never used; one `ze` program everywhere
- [ ] `docs/architecture/cli/plugin-modes.md` - install layout and the package unit
  → Constraint: `ze.service` of a package runs a root step only while user `ze` cannot write the release folder
- [ ] `docs/architecture/appliance/release-build.md` - the VPP pin
  → Constraint: a pin whose bundle key differs from the tree refuses every Linux target. So nothing under `third_party/vpp-patches-v26.06` changes, and the bundles of the pre-release `vpp-26.06-20261231` stay valid
  → Constraint: `ze` is compiled with `CGO_ENABLED=0`, and CI's rebuild gives the maintainer's bytes
- [ ] `docs/architecture/appliance/build-artifacts.md` - the bundle cache
  → Constraint: each architecture builds on a host of that architecture, with no emulation
- [ ] `docs/architecture/doctor-and-health-checks.md` - doctor checks and codes
  → Constraint: each refusal carries a registered code, reported by a check of the owning package

**Key insights:**
- The daemon writes `startup.conf`; another process, `ze vpp bundle exec`, makes the memory files. The names are fixed, so the daemon can write them. Only the second process knows the file numbers, and it gives them to the library.
- A library call can only be answered inside the process that makes it. That is why half of the wrapper is a library in VPP and not a `ze` process.
- A call the library misses gives no error, so what VPP loaded must be asked.
- With DPDK on, which is the default, the choice of plugins saves little memory.

## Current Behavior (MANDATORY)

This section, "Existing Mechanisms", the census and "What is deleted" say "today" for the code before phase 3, which landed as `c66dde080a` on 1 January 2027. The functions they name as deleted are gone. What the code does now is in `docs/architecture/vpp-direct-start.md`.

**Source files read:**
- [ ] `internal/component/vpp/bundle.go` - `resolveEmbeddedVPPBundle` unpacks through a child process, repairs once, and `removeVPPBundleRuntime` deletes the folder when VPP is disabled. `resolveStaticVPPBundle` serves a `ze` without VPP inside
- [ ] `internal/component/vpp/startcommand.go` - `executeVerifiedVPP` checks the folder, writes the start record, and becomes VPP through `programbundle.Command`
- [ ] `internal/component/vpp/register.go` - `runConfiguredVPPWithRepair` resolves the bundle, sets `PluginDir`, and hands the command and the manifest digest to the manager
- [ ] `internal/component/vpp/vpp.go`, `internal/component/vpp/lifecycle.go` - without systemd (`runOnce`, `startExecVPPInstance`) Ze runs the loader itself and adds `-c <startup.conf>`
- [ ] `internal/component/vpp/process_identity.go` - `classifyPeerIdentity` compares the pidfd inode and the manifest digest of the start record. It never reads `/proc/<pid>/exe`
- [ ] `internal/core/programbundle/unpack.go`, `internal/core/programbundle/registry.go`, `internal/core/programbundle/verify.go`, `internal/core/programbundle/command.go` - unpacking, the `<name>/runtime` layout, folder checks, the loader command
- [ ] `internal/plugins/systemd/unit.go`, `internal/plugins/systemd/native_unit.go`, `internal/plugins/systemd/vppunit.go` - `PackageVPPRuntimeDir` and its `ReadWritePaths`; `isValidPackageVPPRuntimePath`; the VPP unit
- [ ] `internal/component/config/system/selfupdate_archive.go` - `defaultUnpackStagedVPP` runs `ze vpp bundle unpack` in the staged release
- [ ] `internal/component/cmd/show/version_list.go`, `internal/plugins/local/versions.go`, `internal/plugins/local/native.go` - `vpp-on-disk`, and `removeVersionVPPRuntimes`
- [ ] `internal/le/build/release/scripts/preinstall.sh`, `internal/le/build/release/scripts/postinstall.sh`, `internal/le/build/release/scripts/postremove.sh`, `internal/le/build/release/packages.go` - make, own, keep and delete `<release>/vpp`
- [ ] `internal/le/build/release/vpppin_write.go`, `internal/le/build/release/vpppin.go` - write the pin; `checkPinMatchesTree` refuses a stale one. `addLicenses` still needs `programbundle.UnpackFile`
- [ ] `internal/component/vpp/unit_doctor.go` - `checkVPPStartMethodForCommit` refuses a commit when this host cannot start VPP
- [ ] VPP v26.06 at `c3200b88dc`: `src/vlib/unix/plugin.c`, `src/vlib/unix/main.c`, `src/vpp/vnet/main.c`, `src/vnet/crypto/crypto.c`, `src/vnet/dev/dev.c`

The facts of VPP, glibc and Linux on which this spec rests are in `docs/architecture/vpp-direct-start.md`, "Facts". "Design documents" has a row for each.

Also proven by the side test on 31 December 2026, after the design page was written. Both libraries, built by zig 0.17.1 on macOS, started real VPP v26.06 from memory:

| Architecture | Where | Result |
|--------------|-------|--------|
| amd64 | The Linux server `claude` | VPP ran as uid 1000 with no capability and mapped no file of a drive. It created a WireGuard interface and an AES-GCM IPsec SA, and stopped with status 0 |
| arm64 | A container | The same, with the crypto engines `native` and `openssl`. Memory (Rss) 109 MB |

These were the libraries of the side test, not the one this spec writes, with no DPDK and no systemd unit, and no packet was sent. AC-1 to AC-3 still prove the product on amd64. For arm64 this start and the unit tests are the evidence (C-6).

**Behavior to preserve:**
- The appliance and `ZE_FOLDER`: VPP as files, checked before each start.
- The unit's user, its three capabilities, its card steps, `Restart=no`, and `/run/ze-vpp/startup.conf` as the file an operator reads.
- The start record's fields, adoption after a daemon restart under systemd, and one replacement of an older release's VPP.
- `ze vpp bundle exec` and `ze vpp bundle info`.

**Behavior to change:**
- Where VPP comes from when `ze` carries it, and everything that served the unpacked folder ("What is deleted").
- A `ze` without systemd that died and came back adopts its own VPP, as a `ze` under systemd does ("When a ze finds its VPP running").
- A commit that needs another VPP stops the one that runs, or is refused ("When Ze stops a VPP that runs").
- A VPP that Ze finds running and that lacks a plugin which the configuration enables stays in use, or is replaced when the firewall needs that plugin ("An adopted VPP that lacks a plugin").

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Start command | `internal/component/vpp/startcommand.go`, `executeVerifiedVPP` | Checks files, writes the start record, becomes VPP | Extends: the same command, record and order. Only the source of the files changes |
| Loader command | `internal/core/programbundle/command.go`, `Command` | Builds the loader line from a folder | Extends: a second builder for memory files beside it. Files keep the first |
| Unpacking | `internal/core/programbundle/unpack.go`, `Unpack`; `internal/component/vpp/bundle.go`, `resolveEmbeddedVPPBundle` | Writes, repairs and removes a folder | Replaces, for the product. `UnpackFile` stays for its one build tool, the pin writer |
| Manifest check | `internal/core/programbundle/verify.go`, `VerifyDir` | Hashes each file of a folder | Extends: the same manifest judges the sealed files. `VerifyDir` stays for files |
| Plugin choice | `internal/component/vpp/startupconf.go`, `GenerateStartupConf` | Writes one `enable` per plugin | Extends: that list is what is loaded. No second list |
| Start identity | `StartRecord`, `classifyPeerIdentity` | Pidfd inode and manifest digest | Extends: unchanged fields and reader |
| VPP patch series and pin | `third_party/vpp-patches-v26.06`, `deploy/release/vpp-bundle.json` | Patches VPP, and pins the published bundles | Does not apply: VPP and its bundles do not change |
| Request to VPP's command line | `internal/component/vpp/startup_cli.go`, `executeCLI` | Sends one command over the API and reads the result code | Extends: a form that returns the text |
| Steps before VPP is used | `internal/component/vpp/startup_cli.go`, `runManagedStartupSteps` | Startup file and LCP protocols, before the ready event | Extends: the check after the start comes first |
| Check of a commit | `internal/component/vpp/unit_doctor.go`, `checkVPPStartMethodForCommit`, called from `liveVPPConfigVerifyHandler` | Refuses a commit that enables VPP on a host whose unit, rights or capabilities cannot start it | Extends: it also asks for one executable memory file when VPP comes from memory (AC-7) |
| Commit path | `internal/component/vpp/startup_lifecycle.go`, `vppLifecycle.Install` and `vppLifecycle.replace` | `Install` keeps the manager when the new settings start the same VPP, and else calls `replace`, which ends the manager and starts the next one. A refused candidate gives back the settings of before. Before `7407cee41f` a VPP in its unit ran on with its old settings | Extends: `replace` stops that VPP between the two managers, and the refusal beside a VPP outside its unit comes before the manager ends (AC-27) |
| Question whether a commit needs another VPP | `internal/component/vpp/startup_requirements.go`, `startsSameVPP` | Compares the settings and the plugins that feed `startup.conf`, and leaves out the timers and the statistics that Ze changes live | Extends: the same answer now also decides whether the VPP that runs is stopped. No second comparison |
| Stop of the unit, and its state | `internal/component/vpp/stopforcommit.go`, `prepareVPPStopForCommit`, `stopVPPUnitForCommit` and `vppUnitEnded`, over `Stop` and `Show` of `internal/core/systemdunit` | Finds the unit of the connected VPP, stops it, and asks systemd for `ActiveState` until the unit is inactive or failed. A VPP outside every unit stays, with its old settings | Extends: the process is also found through the start record, and a VPP outside every `ze-vpp@` unit refuses the commit |
| Look at a VPP that runs already | `internal/component/vpp/lifecycle.go`, `probeExistingVPPSocket` and `settleOwnVPPProbe` | Looks at the API socket alone. Without systemd it ends a VPP that is Ze's own, since `7407cee41f` | Replaces that ending by the adoption, and extends the look with the process of the start record, or of the start lock (AC-26) |
| Question whether VPP has what the features need | `startupRequirements.check` and `startupRequirements.adopt` in `internal/component/vpp/startup_requirements.go` | Asks VPP for the messages of each enabled feature, and fails the start or the commit when one is missing | Extends: a plugin that is known to be absent from an adopted VPP is skipped and reported, or VPP is replaced when the firewall needs the plugin (AC-30) |
| Features that declare the VPP plugin they need | `internal/component/vpp/startup_feature.go`, `RegisterStartupFeature`; `internal/plugins/firewall/vpp/register_startup.go`, `init` | Each feature registers its plugin, when the configuration needs it, and the messages it uses | Extends: a feature can also declare that VPP must not run without its plugin. The three features of the firewall do (AC-30) |
| Links that wait for firewall rules | `internal/component/vpp/link_hold.go`, `LinkHold.RequestUp` | Holds a new link back until the VPP firewall has bound its rules | Does not apply: a VPP that lacks a plugin of the firewall is ended before any link of it is used |
| LCP settings of the running VPP | `internal/component/vpp/vpp.go`, `GetActiveLCPSettings` | Tells the interface backend whether to send the LCP commands | Extends: it says "off" for an adopted VPP that has no LCP plugin |
| Presence checks | `internal/component/vpp/process_exit.go`, `runPresenceChecks` | On a reconnect, asks whether VPP still holds Ze's data | Does not apply: they judge a process that already passed |
| C source in the tree | `test/interop-ipsec/rawprobe.c` | One C file that the Go build leaves out, compiled in its lab image | Extends the pattern to a file `ze` ships, compiled with zig |
| Optional setup tools | `internal/le/setup/tools.go`, `optionalTools`; `internal/le/setup/vppbundle.go` | Reports and forgives an absent tool. The first installs through Homebrew or apt, the second downloads and checks a file | Extends the second: zig is a checked download into the Ze cache, and gets no entry in `optionalTools` |
| Doctor check `vpp-bundle` | `internal/component/vpp/bundle.go`, `vppBundleDoctorCheck` | Reports a missing or damaged bundle | Extends: gains the memory test, loses what the folder needed |
| Guest proof | `internal/le/test/qemu/vppunit.go`, `./le test qemu vpp-unit` | Proves the unit with loose VPP files on Ubuntu and Debian | Extends: VPP comes from `ze`. Its Debian guest already has an emulated IOMMU and card, which AC-3 reuses. The other proofs run on the server `claude` (C-6), and no guest is added |
| Image mounted from the binary | `plan/records/ruling-vpp-runs-from-the-ze-binary.md` | A side test | Does not apply: Thomas refused it |

## Design documents

`internal/test/fixture`, `internal/le/test/deployment`, `internal/le/workflowcheck` and `test/vpp` also change. They hold tests, so the TDD Test Plan names them. The decision sections that the fixture directory derives were read on 31 December 2026: none is about starting a bundled program.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/vpp-direct-start.md` | Design decisions | vpp | "Ze starts VPP directly from the bytes in" | agrees | This is the design |
| `docs/architecture/vpp-direct-start.md` | Rules for the code | vpp | "Compare each file with the SHA-256 in the embedded" | agrees | The hash is read from the sealed file |
| `docs/architecture/vpp-direct-start.md` | Rules for the code | vpp | "Load what the configuration enables." | agrees | The list is the `enable` lines of `startup.conf` |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "The glibc loader compares a requested library name with the `DT_SONAME` of every object it has already loaded, before it searches any path." | agrees | Preloading rests on it, and so does the order in which the library opens what a plugin needs |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "Where `vm.memfd_noexec` is 1, `memfd_create` without `MFD_EXEC` answers a file that cannot be executed. Where it is 2, `memfd_create` without `MFD_NOEXEC_SEAL` is rejected. The setting belongs to the pid namespace." | agrees | The refusal and its test rest on it |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "VPP v26.06 finds its crypto engines and its drivers from the target of `/proc/self/exe`, not from the plugin path setting." | agrees | The library answers that link with a path whose folders it also answers |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "VPP v26.06 leaves an engine out of `show crypto engines` when its init answers an error, and logs `<name> crypto engine init failed: <reason>`. The `ipsecmb` engine answers "AES ISA not available on this CPU" on a CPU without AES instructions." | agrees | The check after the start tells a refused engine from a missing one by that line |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "VPP v26.06 keeps the last 512 log entries and overwrites the oldest. A line it wrote at its start is gone later." | agrees | The check runs once, at the start, and its result is stored. An adoption never reads the log of a checked VPP |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "No binary API message of VPP v26.06 lists its crypto engines or its device drivers. The CLI commands `show crypto engines` and `show device drivers` do." | agrees | The check uses VPP's command line over `cli_inband` |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "`show device drivers` of VPP v26.06 takes the shared object of a driver from `dladdr`, which for a memory file ends in the file number." | agrees | The library now answers `dladdr` with the file's name, so the column shows that name. The check compares driver names and not that column |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "VPP v26.06 opens its own program file, by the path it read from `/proc/self/exe`, to read its symbols." | agrees | `/ze-memory/bin/vpp` is in the table, so the open succeeds |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "The glibc loader searches its built-in folders `/lib` and `/usr/lib` last, whatever `--library-path` and `--inhibit-cache` say, and then takes a library from the host with no message." | agrees | A needed library that the bundle lacks is a refusal. `libgcc_s.so.1` is the one exception, because glibc loads it by itself and no file names it as needed (Known Limitations) |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "A kernel that does not know `MFD_EXEC` answers `EINVAL`. The flag dates from Linux 6.3, and pidfs from Linux 6.9." | agrees | Every kernel with pidfs knows the flag, so there is no second call without it |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "glibc loads `libgcc_s.so.1` by itself, by name, for `backtrace`, `pthread_cancel` and `pthread_exit`. No file of the VPP v26.06 bundle names it as needed, the bundle does not hold it, and `dpdk_plugin.so` imports `backtrace` and `pthread_cancel`." | agrees | No check of needed names can see it, so it is the one library of the host that AC-1 and AC-6 permit. R-2 and Known Limitations rest on this row |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "The VPP v26.06 CLI command `restart` closes the open files of VPP, its CLI and API sockets among them, and then executes the first word of its command line. Ze gives VPP the first word `vpp`, which is no path, so nothing starts." | agrees | The same with VPP from files and from memory. The VPP guide says to restart VPP through its unit (Known Limitations) |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "The glibc loader runs the constructors of a preloaded library before `main` of the program. `liblcp.so` of VPP v26.06 registers its init function `lcp_interface_init` in a constructor. Preloaded, it registers before VPP is ready for it, and VPP ends with SIGSEGV in `vlib_punt_register`, called from `lcp_interface_init`. Opened together with the plugin that needs it, it does not." | agrees | Only what VPP itself needs is preloaded. Step 5, AC-24 and R-3 rest on this row |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "`dlopen` of glibc 2.39 with `RTLD_GLOBAL` makes the opened file and every library in its search list global. That list holds the libraries the file needs, also one that an earlier `dlopen` loaded without `RTLD_GLOBAL`." | agrees | So the library opens the needed libraries without that flag, and the loader adds it when the file asks for it (AC-24) |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "A POSIX record lock (`fcntl` with `F_SETLK`) belongs to the process and not to the descriptor. It stays over `execve`. When the process closes any descriptor of the file, all its locks on that file are gone, also by a close-on-exec flag. `F_GETLK` answers the PID of the process that holds a lock in the way." | agrees | The start command takes the lock, and VPP holds it until it ends. The start command opens the file once, without close-on-exec, and neither the loader nor the library opens it. By the PID Ze finds a VPP without a record (AC-26) |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "A program with more than one thread keeps its POSIX record locks over `execve` since Linux 5.11. Before, `execve` copied the shared table of open files while the other threads still ran. The lock belonged to the old table, so it was lost." | agrees | The start command is a Go program and has threads. VPP under Ze needs Linux 6.9 for pidfs, so every kernel that it runs on keeps the lock |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "VPP v26.06 refuses some CLI commands a second time. `create loopback interface instance 5` fails with "vnet_create_loopback_interface failed" when instance 5 is there already." | agrees | `startup-cli-file` runs once in each VPP process (AC-22) |
| `docs/architecture/vpp-direct-start.md` | Facts | vpp | "VPP v26.06 takes one IPsec SPD (the list of IPsec policies) for each interface. While one is bound, the API message `ipsec_interface_add_del_spd` refuses to add any SPD, also the same one, and answers -12 (`VNET_API_ERROR_SYSCALL_ERROR_2`)." | agrees | This design does not change IPsec. An adopted VPP still holds the SPD of the `ze` before, so IPsec does not come up in it. Known Limitations names the spec that owns this |
| `docs/architecture/vpp-direct-start.md` | Design decisions | vpp | "A preloaded wrapper answers the file calls of" | agrees | VPP is not patched, and the shared code and the library name no program |
| `docs/architecture/vpp-direct-start.md` | Design decisions | vpp | "A build of Ze without VPP needs no" | agrees | AC-20 proves it, and zig is the only C compiler this spec adds |
| `docs/architecture/vpp-direct-start.md` | Design decisions | vpp | "One program is on the disk" | agrees | The library is inside `ze` and goes into a memory file |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | vpp | "When Ze does not believe the host has" | agrees | Ze refuses on a kernel answer, never on a memory estimate |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "Ze refuses to run VPP unmanaged. When VPP" | agrees | Ze starts and stops it as today |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "Ze knows how to manage and restart an" | agrees | Both methods stay |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "After a failure, when the VPP process is alive, forwarding continued" | agrees | The check runs once for each start, before that VPP is used. Neither a reconnect nor a restarted daemon runs it again on a VPP that has a result. A `ze` that comes back adopts its own VPP when it answers, with and without systemd (AC-9, AC-26). One that gives no answer within the limits of "Two limits" cannot be reconnected to, so the row does not keep it. Nor does it keep one that lacks a plugin of the firewall: without its rules the links would have to go down, so there is no forwarding to keep (AC-30) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "Ze reflects it in its own model" | agrees | Recovery unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "One timer: the alive test and the loss" | agrees | Recovery unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "As soon as a loss is declared, Ze" | agrees | The pidfd survives `execve` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "Inside the single timer Ze reconnects to the same pidfd-proven process" | agrees | Recovery unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "Blackholing during the restart is accepted." | agrees | Recovery unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "systemd configuration: Ze cannot be sure that an" | agrees | No unit setting becomes a condition |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "Two limits. The alive test and the loss" | agrees | Recovery unchanged. A `ze` that starts holds the VPP of the start record to the same two limits: with no answer inside them, it ends that process through the pidfd, waits for the exit proof, and starts VPP (AC-26) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "adopts on the presence of data" | agrees | Unchanged for form (1). A restarted daemon reads the stored result of the check and compares nothing. Only a VPP that no daemon has checked yet, and so none has programmed, is checked then |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "A recovery deadline and a crash-loop limit" | agrees | Each start loads the files again, inside the same limits |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "After a withdrawal Ze keeps retrying recovery with" | agrees | A VPP refused by the check after the start is retried the same way. A VPP of an earlier `ze` that is silent, or that lacks a plugin of the firewall, waits for no operator: Ze ends it and starts VPP. Two cases need a person, and Ze reports them and goes on trying meanwhile. The first is a process that Linux does not let Ze end. The second is a VPP that holds the start lock, answers, and has no start record that can be read. Two rows allow it. Ze proves through the start record that a VPP is its own (the row "Ze's own VPP started outside `ze-vpp@<release>.service`"). And the row of 28 December 2026 on the VPP of an older release forbids stopping one that Ze did not prove to be of another release. So Ze neither uses nor stops that VPP, and names the command that restarts it (AC-26, AC-30) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "The VPP loss itself triggers no withdrawal: no" | agrees | Recovery unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "Ze's own VPP started outside `ze-vpp@<release>.service` (proven via" | agrees | The start record proves it as today, and it is used while it works. A commit that needs another VPP is refused beside it, and never ends it (AC-27) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "starts VPP from those bytes in memory only when VPP is configured" | agrees | The row as `271c7d60b2` corrected it for this design ("Documents departed from") |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "Ze starts only its own VPP, the one" | agrees | `/usr/bin/vpp` stays unused |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "Every Ze patch is ported to VPP version" | agrees | No patch is added |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "asked whether every image carries VPP, test images included" | agrees | Appliance unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "nFPM stays the tool that assembles the package" | agrees | Only script content changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "VPP is post-release. The first release ships the" | agrees | Superseded on 2026-12-30, as the page says |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "Ze starts VPP only in a way that" | agrees | Both methods run `ze vpp bundle exec` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "Who starts VPP and which VPP runs are" | agrees | systemd still starts it |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "Ze starts VPP from those bytes, in memory, and writes no VPP file to disk." | agrees | The row as `271c7d60b2` corrected it for this design ("Documents departed from"). One file, the hashes and the right to control the service stay |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "Without Ze's own VPP, Ze refuses to run" | agrees | Refused as today |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "A DEB, an RPM and every other package" | agrees | One program, and no VPP file beside it |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "Ze does not work with a VPP that" | agrees | Identity check unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "The time between two tries to start VPP" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "After a withdrawal for repeated crashes, the VPP-backed" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "Ze detects how to start VPP, and no" | agrees | No setting is added |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "When a new Ze finds the VPP that" | agrees | Same proof, same single replacement, now also on a host without systemd. There the start record is the proof, because only `ze vpp bundle exec` writes it (AC-26) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | vpp | "Every appliance image carries Ze's VPP unless its" | agrees | Unchanged |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | systemd | "with its VPP inside the program, and the entry in the bin directory is a launcher script" | agrees | The row as `271c7d60b2` corrected it for this design ("Documents departed from"). The layout and the launcher stay |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | systemd | "The launcher runs the latest installed version, unless" | agrees | Unchanged |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | systemd | "The systemd unit that ze install systemd writes" | agrees | Both units run the launcher |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | local | "Old versions are kept: installing a version removes" | agrees | Removing a release folder removes its VPP, which is in `ze` |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | local | "The version commands take the spelling the CLI" | agrees | One field goes, no command changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | local | "There is no install.sh. The Linux tarball holds" | agrees | Unchanged |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | systemd | "Ze does not require root to run. It" | agrees | The start needs no root and no new right |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | local | "A first-release version directory holds ze alone: the" | agrees | It now holds `ze` alone in each release |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | systemd | "On vendor Linux kernels, the generated ze.service unit" | agrees | A package folder is now wholly root's |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | systemd | "VPP is supported in the first release alongside" | agrees | This is first-release work |
| `docs/architecture/appliance/self-update.md` | Design decisions | system | "The automatic update is for Linux only. The" | agrees | Appliance unchanged |
| `docs/architecture/appliance/ota-push.md` | Design decisions | system | "An appliance that has accepted an update refuses" | agrees | Appliance unchanged |
| `docs/architecture/config/system-update.md` | Design decisions | system | "A Ze release is named YY.WW.DR: the two-digit" | agrees | No name changes |
| `docs/architecture/config/system-update.md` | Design decisions | system | "R in YY.WW.DR is the build's number within" | agrees | No name changes |
| `docs/architecture/container/runtime.md` | Design decisions | qemu | "Container workloads ship in the first release" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | release | "Publish development documentation under" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | release | "Use the feature catalogue for discovery, a primary" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | release | "Validate rendered examples using the checkout's daemon and" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | release | "For Codex CLI, use the in-process adapter and" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | release | "are separate programs, and" | agrees | Proofs drive a built `ze` |
| `docs/architecture/le-tooling.md` | Design decisions | release | "hands the building of an appliance image" | agrees | No image builder changes |
| `docs/architecture/le-tooling.md` | Design decisions | release | "When a child spec closes, a page corrected" | agrees | Not a child spec |
| `docs/architecture/appliance/docker-host.md` | Design decisions | setup | "The QEMU test guest carries Python and ExaBGP," | agrees | That image does not change. Zig goes on a developer's machine, and the trace of AC-19 runs on the server `claude` |
| `docs/architecture/testing/interop.md` | Design decisions | qemu | "Each Docker interop suite and scenario checks only" | agrees | No Docker suite changes |
| `docs/architecture/testing/interop.md` | Design decisions | qemu | "End the historical 4.2 api-flow comparison when the" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | qemu | "Repair the scoped VPN helper startup race in" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | vpp | "A commit fails when it configures a feature" | agrees | No backend rule changes |
| `docs/architecture/core-design.md` | Design decisions | vpp | "A configuration that holds such a mismatch is" | agrees | No backend rule changes |
| `docs/architecture/core-design.md` | Design decisions | vpp | "The VPP firewall verifier, not a YANG annotation," | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | vpp | "Every data-plane selector names the plane it programs," | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | vpp | "BGP egress next-hop rewriting belongs exclusively in the" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | vpp | "Egress export chains configure next-hop rewriting through one" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | vpp | "are BGP engine steps compiled into" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | vpp | "Within an export chain, explicit next-hop sets" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | vpp | "Explicit next-hop addresses in" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | vpp | "applies only to forwarded routes and preserves" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | vpp | "Every automatic filter-chain member Ze inserts" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | vpp | "Ze always starts. The configuration of one service" | agrees | A refused VPP stays down and reported; `ze` runs |
| `docs/architecture/core-design.md` | Design decisions | vpp | "The rule of 2026-11-23 above, that a configuration" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | vpp | "The two rows of 2026-11-26 above hold for" | agrees | A refused VPP is handled as a missing bundle is today. "Interface and firewall must always run": Ze does not go into service on a VPP that lacks a plugin of the firewall. It ends that VPP and starts one with the plugin (AC-30) |
| `docs/architecture/core-design.md` | Design decisions | vpp | "Each plugin registers its own implied entry in" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | vpp | "When a plugin whose" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | vpp | "Keep existing plugin failure handling. This supersedes both" | agrees | Kept |
| `docs/architecture/core-design.md` | Design decisions | vpp | "reaches the peers without the reactor lock" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | vpp | "The two reactor commands that write to a" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | vpp | "An incomplete BGP peer definition, an undecodable peer" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | vpp | "An accepted configuration commit retries every BGP neighbour" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | vpp | "are leaf-lists, so the config editor adds" | agrees | No setting changes |
| `docs/architecture/core-design.md` | Design decisions | vpp | "Table-0 MPLS ingress pushes flow through" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | vpp | "Ze provides the built-in" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | vpp | "A BGP prefix-list entry may name an address" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | vpp | "Ze accepts by default a second BGP session" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | vpp | "Ze never starts with a policy route" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | vpp | "The two 2026-11-26 and 2026-11-29 rows above stand" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | vpp | "By default a long-lived stale route is to" | agrees | No BGP change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | vpp | "Static policy groups hold values without per-entry expiry." | agrees | No firewall rule changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | vpp | "All firewall tables referencing a dynamic policy group" | agrees | No firewall rule changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | vpp | "Refresh the shared expiry of a learned address" | agrees | No firewall rule changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | vpp | "The 2026-12-13 cross-table row above is narrowed under" | agrees | No firewall rule changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | vpp | "group entries and remaining timeouts across unrelated firewall reloads" | agrees | No firewall rule changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | vpp | "Every engine operation names the message it carries" | agrees | No message changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | vpp | "Engine-to-plugin event delivery never drops events on queue" | agrees | No message changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | vpp | "At boot, a plugin that only an optional" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | vpp | "Narrow exception to the 2026-11-23 bus-filter profile rule:" | agrees | Not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | vpp | "With no daemon running, a command that parses" | agrees | Not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | vpp | "runs as one VRF-aware process serving all network instances" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | vpp | "D-1, a VPP API loss with the process" | agrees | Exit proof unchanged. A live VPP that a starting `ze` cannot adopt, because it does not answer or lacks a plugin of the firewall, is ended and restarted too (AC-26, AC-30). One that answers and has no start record that can be read is not ended, because the row of 28 December 2026 on the VPP of an older release forbids that. Ze does not use it, and its exit proof comes when a person restarts it |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | vpp | "When Ze adopts the VPP, retained owners are" | agrees | Identity unchanged |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | vpp | "a reconnect to the same pidfd-proven process whose full readback matches" | agrees | Identity unchanged |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | vpp | "D-1 (a VPP API loss with the process" | agrees | Identity unchanged |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | vpp | "E-1 (unknown-outcome PPPoE session creation during a Form" | agrees | Identity unchanged |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | vpp | "C-1 (configured subscriber rate for PPPoE on VPP" | agrees | Not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | show | "Proactive dataplane drift sweep interval is configured by" | agrees | Not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | show | "drift checks compare" | agrees | Not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | show | "Dataplane drift checks use one subsystem name per" | agrees | Not touched |
| `docs/architecture/diagnostics/procfs-diagnostics.md` | Design decisions | show | "The kernel log is" | agrees | Not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | system | "The token-position rule for operational commands stays unchanged." | agrees | No daemon command changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | system | "The BGP Egress Peer Engineering and link-state exporter" | agrees | No BGP change |
| `docs/architecture/hub-architecture.md` | Design decisions | system | "Start interfaces first, then configured SSH independently of" | agrees | Order unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | system | "Start eligible routing protocols in ascending order of" | agrees | Order unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | system | "Start configured SSH without waiting for VPP firewall" | agrees | Order unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | system | "Stagger eligible routing protocol starts by one second," | agrees | Order unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | system | "The three ordering decisions of 2026-12-13 govern configuration" | agrees | Order unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | system | "Order BGP in the routing configuration apply sequence" | agrees | Order unchanged |
| `docs/architecture/aaa-tacacs.md` | Design decisions | system | "A RADIUS or TACACS+ server that stops answering" | agrees | Not touched |
| `docs/architecture/aaa-tacacs.md` | Design decisions | system | "Nothing goes to a TACACS+ server for a" | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | system | "Ze itself never reads or uses" | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | system | "Ze CLI commands obtain their DNS servers from" | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | system | "Local CLI DNS configuration lives in the standard" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | system | "The short form at the edge of the" | agrees | No config syntax changes |
| `docs/architecture/config/syntax.md` | Design decisions | system | "A list the printer groups into one multi-entry" | agrees | No config syntax changes |
| `docs/architecture/config/syntax.md` | Design decisions | system | "A validation hint whose line is the line" | agrees | No config syntax changes |
| `docs/architecture/config/syntax.md` | Design decisions | system | "A deactivated list entry never shares its key" | agrees | No config syntax changes |
| `docs/architecture/config/syntax.md` | Design decisions | system | "refuses a config name the folder's store holds" | agrees | No config syntax changes |
| `docs/architecture/config/syntax.md` | Design decisions | system | "of a BGP peer, a group and a dynamic group holds" | agrees | No config syntax changes |
| `docs/architecture/config/syntax.md` | Design decisions | system | "A BGP configuration where the address of a" | agrees | No config syntax changes |
| `docs/architecture/config/syntax.md` | Design decisions | system | "A duplicate watchdog route, or a watchdog route" | agrees | No config syntax changes |
| `docs/architecture/api/commands.md` | Design decisions | show | "The pipe wins: a command path names the" | agrees | No command path changes |
| `docs/architecture/api/commands.md` | Design decisions | show | "It may narrow that answer, extend it, transform it" | agrees | No pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | show | "When BGP graceful restart is enabled, reserve storage" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "a record holding scalar keys beside a nested list" | agrees | Rendering unchanged |
| `docs/architecture/api/commands.md` | Design decisions | show | "are retired into" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "MTU, MAC address, and interface/IP migration are declarative" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "The shell commands" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "Each operational subject owns one rich, logically nested" | agrees | One field leaves a flat row |
| `docs/architecture/api/commands.md` | Design decisions | show | "are standard pipe commands across subjects" | agrees | No pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | show | "fits the terminal horizontally" | agrees | Rendering unchanged |
| `docs/architecture/api/commands.md` | Design decisions | show | "Identity-keyed maps no longer exist in" | agrees | The answer stays a list |
| `docs/architecture/api/commands.md` | Design decisions | show | "field names across all five" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "Uniform route payload shape and pipe lookup: every" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "keys declares one default selector" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "When the one word typed after a command" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "A word left over after a command's declared" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "Every command declares, for each of its" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "key has the BGP address family as its type" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "Before the first release Ze owes no backward" | agrees | `unpack` gets the ordinary refusal of an unknown word |
| `docs/architecture/api/commands.md` | Design decisions | show | "A command may not register a view" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "A configured object whose name is the word" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "The one word typed after" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "is pre-processing: it narrows the command's own data" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "The BGP peers are their own subject" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "answers the peer rows themselves" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "answers the BGP summary as the summary command" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "the state cell of each peer of" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "A transition row of" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "Every operational JSON key and every displayed CLI" | agrees | No key is added or renamed |
| `docs/architecture/api/commands.md` | Design decisions | show | "the default key is" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "we also want to be able to filter per the destination ip" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "selects peers in remote AS 65001" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "selects a configured name only" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | show | "A named commit holds announcements through its own" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "we should use/store the hash of the yang" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "A fresh download generates the built-in YANG cache" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "The interactive CLI and config editor follow shell" | agrees | Editor not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "The settings a client gives feature X" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "Move them together with BGP BFD into" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "BFD client grammar across BGP" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "A session editor (SSH, attached console) offers adoption" | agrees | Editor not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "The adoption offer is by identity" | agrees | Editor not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "Adopting requires the" | agrees | Editor not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "Only the sessions of the same user and" | agrees | Editor not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "The config editor's session verbs are verb first:" | agrees | Editor not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "The allow and deny source lists of a" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "WireGuard, whose socket the kernel holds, offers the" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "is Ze's one named list of addresses" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "Refuse the commit: a deny, drop or reject" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "may stand alone in any address list" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "A deny, drop or reject rule whose own" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "is superseded where it refuses a blocking rule" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "Every named definition a config references by" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "An address group names each source of its" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "A list may name a defined empty group" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "Keep `address-group` with" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "A nonempty group with no address of the" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "The longest matching prefix wins across service" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "Equal-length matches on both service lists deny access." | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "A management access change that would lock out" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "root against data-plane pruning" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "Investigate chained set lookups and XFRM marks before" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "An address group has at most one membership" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "accepts HTTP and HTTPS without a scheme warning" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "Use the group-level" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "Refuse inversion on an empty placeholder" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "The 2026-12-12 row above is narrowed under the" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "2-tuples stay separate from unary" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "as a 6th mutually exclusive firewall-augmented" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "The two 2026-12-18 rows above are superseded where" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "When the same YANG structure or type is" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "for the fixed MSS in firewall" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "Every service that contacts a configured server states" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "The source address of the row above is" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "Ze has no built-in server. It contacts no" | agrees | Nothing is contacted |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "An IPsec peer that Ze connects to follows" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "Completion lists the well-known public DNS servers" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "On a service that binds its own listeners" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "root protection row above stands" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "The shared draft of the session editor keeps" | agrees | Editor not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "Pending changes carry no numbers: a change is" | agrees | Editor not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "When Ze cannot tell what the operator meant," | agrees | Editor not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "An entry renamed, saved, and renamed again shows" | agrees | Editor not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "When you delete an entry in which a" | agrees | Editor not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "clears a shared draft that" | agrees | Editor not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "confirms a discard that Ze" | agrees | Editor not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | system | "Resuming a session that clashes with the current" | agrees | Editor not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration enables VPP. The daemon writes `/run/ze-vpp/startup.conf` and starts VPP, through `ze-vpp@<release>.service` or as its own child.

### Where VPP comes from

One function answers it, for the daemon, the start command, the doctor and `ze version --extended`:

| Case | Answer |
|------|--------|
| `ZE_FOLDER` is set, or `ze vpp bundle exec` got `--bundle-dir`, which stays | The files of that folder, or a refusal. Never memory |
| `ze` carries VPP | Memory |
| Neither | The files in `vpp` beside `ze`, or a refusal |

**The start command follows the daemon's choice.** The VPP unit has no `ZE_FOLDER` (`BuildVPPUnitFile`), so the start command in the unit cannot see a variable that only `ze.service` has. The daemon's choice is already in the file that the start command reads: the `path` line of `plugins` in `startup.conf`, which the daemon always writes.

| The `path` line of `startup.conf` | What the start command does |
|-----------------------------------|-----------------------------|
| `/ze-memory/lib/vpp_plugins` | Memory. A `ze` that carries no VPP refuses |
| `<folder>/lib/vpp_plugins` | The files of `<folder>`, checked as today, or a refusal that names the folder. Never memory |
| Any other path | A refusal that names the line |
| No such line in `/run/ze-vpp/startup.conf`, which Ze writes with one | A refusal under `doctor-vpp-process` that names the file |
| No such line, in a file that a person wrote elsewhere for `--config` | The table above, asked in its own process |

`--bundle-dir` wins over the line, because a person typed it. No variable, no unit setting and no second file carries the choice.

**`ze doctor` follows the same line.** In its own process it does not have the environment of `ze.service`. When `ZE_FOLDER` is not set there, it judges what the `path` line names, and the table above only when there is no `startup.conf` or no line in it.

**The file is read twice, so it must not change in between.** The daemon publishes `startup.conf` by atomic rename. The start command reads it before the load, and VPP reads it again by itself after the start command became VPP. So the start command compares the bytes once more just before it writes its records, and refuses under `doctor-vpp-process` when they differ.

### Transformation Path
1. **Daemon, before the start.** When it is about to start VPP, and not when it adopts a running one, it asks the kernel for one small executable memory file (`CheckMemoryStart`). That file can have any number, because a router with many sessions has many files open. A refusal ends here, with its code and fix. It writes `startup.conf`, by atomic rename. When VPP comes from memory, the `path` line names `/ze-memory/lib/vpp_plugins`, a folder that exists only in the library's answers.
2. **Start.** The unit runs the launcher's `vpp bundle exec`, as today. Without systemd, the daemon runs its own program, `/proc/self/exe`, with `vpp bundle exec`, so a `ze` that an update deleted still starts VPP. There the start command and VPP print into `/run/ze-vpp/vpp-output`, and not into the pipe that `ze` reads, because that pipe breaks when `ze` is killed. The file of the start before is kept as `vpp-output.before`. `/run` is memory, so the file has a limit: when it passes 1 MiB, Ze cuts it to its last 256 KiB, as long as `ze` is connected and VPP answers. An adopted VPP has the limit too.
3. **Lock, then read once.** The start command takes a record lock on `/run/ze-vpp/start.lock`, and starts nothing when another process holds it. The lock belongs to the process, so it lives across the `execve` and ends with VPP. Nobody deletes the file. Then the command reads the embedded archive from start to end. It puts into memory the loader, `bin/vpp`, each library, each crypto engine, each driver, and the plugins that `startup.conf` enables. It keeps no other file. The memory file of the loader is named `vpp`, because Linux shows that name as the running program: `/proc/<pid>/exe` reads `/memfd:vpp (deleted)`. Each other memory file has its name from the bundle.
4. **Seal, then check.** Each file gets the four seals. The start command then hashes the sealed file and compares it with the embedded manifest. A file it does not keep is hashed as it is read, so an altered `ze` is refused whichever file changed.
5. **Choose the libraries.** It follows the `DT_NEEDED` entries from VPP, the plugins, the engines and the drivers, and sorts the libraries into three sets. What VPP itself and the interception library need is preloaded. What only a plugin, an engine or a driver needs stays in memory, and the table names it for that file, each library after those it needs itself. The library opens it together with the file, as the loader does with files of a folder. What nothing needs is closed, and the kernel frees it. A needed name that the bundle does not hold is a refusal, because the loader would take that library from the host without a word. So are two libraries that need each other, and a file that needs more than 64. Preloading a plugin's library is not an option: its constructor then runs before VPP's own. On 1 January 2027 a systemd guest showed it with the default configuration, where a preloaded `liblcp` ended VPP with `SIGSEGV` (`docs/architecture/vpp-direct-start.md`, "Facts", the row on `lcp_interface_init`).
6. **Write the table.** One more sealed memory file lists the names and the memory files ("The contract"). The library goes into a sealed memory file too, and is hashed like the others.
7. **Policy test.** It maps one page of the loader as executable, so a security policy that forbids it is reported by Ze and not by the loader.
8. **Become VPP.** It compares `startup.conf` with what it read before the load. It writes the list of plugins, engines and drivers it gives VPP to `/run/ze-vpp/start-modules`, then the start record, then calls `Become`. That is an `execve` of the loader with `--argv0 vpp`, `--inhibit-cache`, `--preload` and VPP's own `-c /run/ze-vpp/startup.conf`. The interception library is the first `--preload` path, so its answers come before those of the C library. After it come only the libraries that VPP itself needs. `Become` takes `LD_PRELOAD`, `LD_LIBRARY_PATH` and `LD_AUDIT` out of the environment and goes through `crashlog.Exec`, which writes out the last log lines first. The start of VPP from files uses `crashlog.Exec` too, and the direct `syscall.Exec` of `startcommand.go` goes.
9. **Daemon, after the start.** It tries to connect once a second, for 30 seconds at most, the load into memory included, and stops at once when the process of VPP ended. It checks what VPP loaded ("The check after the start") and stores the result before it programs anything.

A refusal by `Become` comes after the start record. That record names a process that then ends, so no VPP matches it. It also comes after `crashlog.Exec` flushed the log. The flush closes the pipe behind `os.Stderr` and puts the real standard error back, so the writer that the start command got when it began is a closed pipe, and a message written to it is lost without a word. So after a failed `Become` the start command takes `os.Stderr` again and prints the refusal there, which in the unit is the journal, and `vpp-output` without systemd. The start from files does the same.

**A refusal of the start command** happens in another process than the daemon, which today sees only that the unit failed. So the start command also writes the refusal (code, problem, why, fix) to `/run/ze-vpp/start-refusal`, by atomic rename, and exits. The daemon reads it when a start fails and raises it through `raiseBundleRefusalReport`. `ze doctor` reads it too, in its own process. The daemon writes its own refusal of step 9 to the same file. Only the daemon deletes it: once VPP passed step 9, when it adopts a running VPP (one with a stored pass, or one that was not checked), and when VPP is disabled. `ze doctor` does not report a refusal beside a VPP that was accepted and still runs, because that refusal is of a start that somebody tried by hand. A user who may not enter `/run/ze-vpp` gets one warning from it.

**From an error of the shared part to a doctor code.** `programbundle` names no code, because it names no program. VPP's side maps each kind with `errors.Is`, in one function that the daemon, the start command and the commit check use:

| Error | Doctor code | What the message says, and its fix |
|-------|-------------|------------------------------------|
| `ErrMemoryForbidden` | `doctor-vpp-memory-refused` | Example 3: the setting, and the `sysctl` command |
| `ErrMemoryPolicy` | `doctor-vpp-memory-refused` | A security policy refused it, and the command that shows the denial (AC-8) |
| `ErrMemoryUnsupported` | `doctor-vpp-memory-refused` | This kernel cannot make a memory file that holds a program. The fix is the one that `doctor-vpp-process` gives for a kernel without pidfs |
| `ErrMemoryShort` | `doctor-vpp-memory-short` | Example 8. The need is the answer of `NeedBytes` |
| `ErrBundleAltered` | `doctor-vpp-bundle-damaged` | The file, and the reinstall command (AC-5) |
| `ErrBundleLacksFile` | `doctor-vpp-bundle-mismatch` | The plugin or the library (AC-6). A new install of the same release does not help, so the fix is `ze show diagnostic doctor-vpp-bundle-mismatch`. That text explains both causes of the code, each with its fix: a folder that holds the wrong bundle, where the bundle that matches this `ze` has to be installed, and a `ze` whose VPP lacks a file, which is a defect of the Ze release, with how to go back to the previous one |
| An error without a kind, such as too many open files, or number 1000 already in use | `doctor-vpp-memory-refused` | "VPP cannot start from memory", then the error's own words. It claims neither the setting nor a policy. The fix is `ze show diagnostic doctor-vpp-memory-refused` |

### The shared part and VPP's part

| Part | Owner | What it does |
|------|-------|--------------|
| Shared | `internal/core/programbundle` | Fills, seals and checks the memory files, chooses the libraries, writes the table, builds the loader's command. It takes the library's bytes from its caller. Landed. What it exports: `CheckMemoryStart`, `LoadMemory` with `MemoryRequest`, `Size`, `Become`, `Close`, and the six kinds of error above |
| Shared | `internal/core/programbundle/memlib` | The C source of the library and its linker script, the two built files with their record, and their embedding. Landed |
| VPP | `internal/component/vpp` | Says which plugins, engines and drivers it wants, which are the paths in the bundle, what the program's own path is (`bin/vpp`), and the name of the loader's memory file (`vpp`). Runs the check after the start |

The shared part names neither VPP nor a VPP folder. A bundle file at `lib/x.so` has the name `/ze-memory/lib/x.so`, for any program. The build tag stays on VPP's side: only `internal/component/vpp/bundle_embed.go`, under `ze_vpp_runtime`, imports `memlib`. So a `ze` without VPP does not link the library (AC-20). No second user and no option for one is added.

The shared part cannot serve a daemon that makes its system calls without the C library, such as a Go program, or one that is linked statically. A program whose manifest names no loader needs no library: it starts from one memory file, with no library and no table. The stub bundle of the wiring tests is one. It also cannot serve a program that starts itself again with `execve`, because the new process has no library.

### The library

| Question | Answer |
|----------|--------|
| Where is the source? | Two files in `internal/core/programbundle/memlib`, under Ze's licence: `memlib.c`, and the linker script `memlib.ld`. The script leaves out the text in which each zig build names itself. Without it, the zig of Homebrew and the official one give files that differ in that text alone. The first line of the C file keeps it out of the Go build, as in `test/interop-ipsec/rawprobe.c`. It is not under `third_party/vpp-patches-v26.06`: the bundle key covers the patches, `Dockerfile.bundle`, `bundle-plugins.txt` and `LICENSE` there |
| How is it built? | `./le build memory-library update`, a new Go action, runs `zig cc` once for `x86_64-linux-gnu.2.39` and once for `aarch64-linux-gnu.2.39`. Zig brings the C library's headers and symbol versions for each target, so any host builds both files with one compiler and no container. The two files built with zig 0.17.1 have about 20 KB each |
| Where does zig come from? | One pinned version. `./le setup install` downloads the official archive for the host from ziglang.org, checks it against the SHA-256 that the tree records for each host platform, and keeps it in the Ze cache. Nothing else downloads it. A failed or skipped download never fails the setup. There is no Homebrew or apt entry, because their versions move. A zig on `PATH` of the same version is accepted, because the check compares the bytes of the library anyway. The action refuses any other version and names `./le setup install` |
| Who needs zig? | Only someone who compiles the library. A build without VPP needs no C compiler and holds no library. A build with the ready-built VPP needs none either, because the library is committed ready-built |
| What is committed? | The two built files, and a list with the version of zig, the options it got, and the SHA-256 of both sources and of each file. `ze` embeds the file of its architecture |
| Why committed and not published with a pin? | It is the smaller of the two: 41 KB for both files, no publication, no download, no second pin. The published bundles and their pin stay valid either way |
| Why are CI's rebuild and the maintainer's release identical? | Both embed the same committed bytes, and neither compiles C |
| Who finds a stale or foreign file? | A unit test compares the list with the files, with no zig. `./le build memory-library check` compiles again with zig and compares the bytes. The `evidence-nightly` workflow runs it, with the zig that `./le setup install` put there. A change to the C source also runs it by hand before its commit, as an owed command |
| How is the library itself tested? | By C programs, which `./le build memory-library check` compiles with the pinned zig. On Linux it runs those of the host's architecture. On another host it compiles them, compares the bytes, and says that the programs did not run. With no zig, or another version, it refuses and skips nothing. The ordinary unit tests need no C compiler: they compare the committed hashes and read the built files |
| Does it fit "tooling is Go"? | Yes. The rule is about tools (`docs/contributing/go-style/simplicity.md`), and the contract test (`internal/le/contract_test.go`, `TestNoPythonLeRemains`) refuses Python, shell and Make files, not C. This C is part of the product, and the tool that builds it is Go. `rawprobe.c` and the VPP patches are the precedents |
| Which C library? | The one in the bundle, glibc 2.39. The library may import only `dlsym` and `pthread_once` (version `GLIBC_2.34`), and `__errno_location`, `strlen`, `strcmp`, `strncmp`, `memcpy`, `read`, `write`, `fcntl` and `_exit` (at most `GLIBC_2.14` on amd64, `GLIBC_2.17` on arm64). The unit test reads the imports of both files with Go's ELF reader and refuses any other name or version |

### The contract between Ze and the library

| Point | Rule |
|-------|------|
| Where the table is | Memory file number 1000, sealed. The start command puts it there last. Number 1000 is below the usual limit of 1024 and above every file the start command opens. If the kernel refuses the number, that is a refusal under `doctor-vpp-memory-refused`, in the kernel's words |
| Why not the environment | A variable passes to each program VPP starts, and shows in `/proc/<pid>/environ` |
| What it holds | A first line with the format's name, its version and the number of memory files, which shows a table that was cut. Then a line with the program's own path, then one line for each memory file: its number, the numbers of the libraries it needs that are not preloaded, and its name under `/ze-memory`. Those numbers stand in the order in which to open them, each library after the ones it needs itself, 64 at most. Every library has a name too, so that a crash report can name its frames. Only the loader has none. This is version 2 of the format. Version 1, without the needs, ran in no release |
| Which numbers a memory file can have | 3 to 999, below the table. The load refuses any other and names the file. The bound is the load's alone: `CheckMemoryStart` in the daemon puts nothing into a table and accepts every number |
| `dlopen` of a file that needs libraries | The library opens them in the order of the line, then the file, and then gives up its own hold on them. It opens them with the file's choice of `RTLD_LAZY` or `RTLD_NOW`, and never with `RTLD_GLOBAL`: the loader extends that to them when the file asks for it (the page's "Facts", the row on `RTLD_GLOBAL`). `dlerror` names what failed by its name under `/ze-memory` |
| How the library reads it | From where the file offset stands, so the writer leaves the offset at 0 |
| What the kernel calls a memory file | Each named one is made under its path below `/ze-memory`, such as `lib/x.so`, of at most 249 bytes. `/proc/<pid>/maps` then shows `/memfd:lib/x.so (deleted)`, and a crash handler can find the file from that line |
| No table, or one it cannot read | The library writes why to standard error and ends the process. It is loaded by Ze alone, so this is a defect, and it must not start VPP half blind |
| A name in the table | The call goes on with `/proc/self/fd/<n>` in place of the name |
| A folder above a name in the table | It is listed from the table: regular files, no `.` and no `..`. `open` and `dirfd` answer `ENOTSUP` for it |
| `dladdr`, for an address in a named memory file | The file's name under `/ze-memory`, and not its number. Safe in a signal handler |
| Opening `/proc/<own pid>/root/memfd:<name> (deleted)`, also with `self` for the number | The memory file of that name. A stack unwinder makes this path from `/proc/<pid>/maps`. Safe in a signal handler |
| A path under `/ze-memory` that is not in the table | `ENOENT`, as for any file that does not exist |
| `/proc/self/exe` | The program's own path, `/ze-memory/bin/vpp`. That name is in the table, because VPP opens it to read its own symbols |
| Any other path, and a relative path | Passed on unchanged, with the same arguments, result and `errno` |
| Threads | The table is read once, before the program's `main`, and never written again. An open folder belongs to its caller, as in the C library. The library keeps 16 places for open folders, taken and given back with atomic operations, and knows its own by their address. With all 16 in use, `opendir` answers `EMFILE`. It allocates no memory of its own. Only an answer of `realpath` that the caller frees comes from the program's `malloc` |
| Child processes | The library marks the table and each file of it close-on-exec before the program's `main`. A program that VPP starts gets neither the files nor the library, because `--preload` is an argument and not a variable |

### The calls the library answers

Taken from the imports of every file in both published bundles (`nm -D -u`, 31 December 2026), and not from the side test, which answered fewer:

| Kind | Calls |
|------|-------|
| Folders | `opendir`, `readdir`, `readdir64`, `rewinddir`, `closedir`; `dirfd` answers `ENOTSUP` for a folder of the table |
| Facts about a file | `stat`, `stat64`, `lstat`, `lstat64`, `access`, `faccessat`. `lstat` answers as `stat`, or VPP would see a link |
| Opening | `open`, `open64`, `openat`, `openat64`, `fopen`, `fopen64` |
| Links | `readlink`, `readlinkat`, `realpath`, `__realpath_chk` |
| Loading, and naming what is loaded | `dlopen`, which opens the needed libraries of a file first, `dlerror`, `dladdr` |

| Passed on, although it takes or answers a path | Why |
|------------------------------------------------|-----|
| `chdir`, `execve`, `execvp`, and each call that creates, changes or removes a file, such as `creat`, `mkdir` and `unlink` | Nothing is created, changed, entered or executed under `/ze-memory`. The kernel answers `ENOENT` |
| `glob64`, `statfs64`, `inotify_add_watch`, `mount`, `umount2`, `setmntent` | They are used for folders of the host alone, such as `/sys` |
| `dl_iterate_phdr` | It answers the link `/proc/self/fd/<n>`, which the program itself can open |
| `syscall` | The program speaks to the kernel itself, so no library can answer. The trace of AC-19 shows whether one of these calls names a memory file |

Both lists, whole, are in `internal/le/build/memorylibrary/imports.go`. So is a third: the calls that take a path and that no file of either bundle imports, such as `statx`, `fstatat`, `scandir`, `nftw`, `freopen`, `readdir_r`, `dlmopen` and the old `__xstat` names. The library does not answer them.

How a missed call is found:

| When | How |
|------|-----|
| A new bundle, before it is used | `./le build vpp bundle` reads the imports of each file of the bundle it made, and refuses one that calls a function of the third list. A unit test does the same with the bundles in the cache |
| Real VPP, on the server `claude` | The trace of AC-19. A missed call reaches the kernel with a path under `/ze-memory`, which exists nowhere else, so one search of the trace finds it. This also finds a plugin that asks for the C library ahead of the preloaded one (`RTLD_DEEPBIND`) |
| Every start, at every operator | "The check after the start" |

### The check after the start

A missed call gives no error: in the side test VPP once ran with no crypto engine and said nothing. So the daemon asks VPP, before it programs anything.

| Set | Ze asked for | VPP's answer | Compared by |
|-----|--------------|--------------|-------------|
| Plugins | The `enable` lines that `startup.conf` had at the start | `show plugins` | File name |
| Crypto engines | The files of `lib/vpp_crypto_engines` in the manifest: `native`, `openssl`, and `ipsecmb` on amd64 | `show crypto engines` | The file name without `_crypto_engine.so` |
| Drivers | The files of `lib/vpp_drivers` in the manifest: `atlantic`, `iavf`, `ige` | `show device drivers` | The file name without `_driver.so`. Its "shared object" column shows the driver's file name, from memory as from files. The check does not need it: the name of the driver is what VPP registered |

VPP v26.06 has no binary API message that lists crypto engines or drivers (`crypto.api`, `dev.api`), so all three go through `cli_inband`, the request Ze already sends at the start. `executeCLI` throws the text of the answer away today; it gains a form that returns it.

| Result | What Ze does |
|--------|--------------|
| Nothing is missing | It goes on: startup steps, ready event, configuration |
| An engine is missing, and `show logging` holds `<name> crypto engine init failed` | The file was loaded and the engine refused this CPU. Ze logs a warning with VPP's reason and goes on |
| Anything else is missing, or an answer of VPP cannot be read | VPP is not used. Ze stops it through the retained pidfd, raises `doctor-vpp-module-missing` with the names, and tries again as after any failed start |
| The connection to VPP is lost during the check | An ordinary failed start, under `doctor-vpp-process`: Ze stops this VPP and tries again. It stores no result, because a lost connection says nothing about what VPP loaded |

**The check runs once for each start.** VPP loads these files only while it starts, so one answer holds for the life of the process. A second check could also be wrong: VPP's log keeps 512 entries, so the reason of a refused engine is gone later, and the daemon rewrites `startup.conf` before it looks for a running VPP, so the file no longer says what that VPP was given. Two files beside the start record hold what is needed. Each is written by atomic rename and tied to the process by its pidfd inode:

| File | Writer | Content |
|------|--------|---------|
| `/run/ze-vpp/start-modules` | The start command, before the start record | The plugins, engines and drivers it gives VPP |
| `/run/ze-vpp/start-check` | The daemon, as soon as the check ends and before it acts on it | What was asked for, what was accepted with a warning and why, what was missing, and the verdict: VPP may be used, VPP was refused, or VPP was not checked. Later also that Ze began to run the `startup-cli-file` in this VPP, and the SHA-256 of the file that ran to its end |

**Ze programs nothing in VPP until the result is stored in `start-check`.** When that write fails, the start counts as failed: Ze stops this VPP, reports the error of the write under `doctor-vpp-process`, the code that a failed start has today, and tries again as after any failed start. The log and the report bus of the daemon carry that report. `ze doctor` in its own process sees nothing when `/run` is full, because `start-refusal` cannot be written there either. The text of `ze show diagnostic doctor-vpp-process` gains this cause and the command that shows the space, `df -h /run`. So a VPP that has no `start-check` was never programmed by Ze, unless somebody deleted the file.

**`startup-cli-file` runs once in each VPP process**, because VPP refuses some commands a second time. Ze stores that the file starts before it sends the first command. When it cannot, it runs none, and the start failed as above. A VPP that stays in use does not run the file again in three cases, each with a warning that gives the command to restart VPP: the file changed since, it failed half way, or this VPP was not checked. An adopted VPP that ran no file yet runs it now.

The next table is the adoption table. It holds with and without systemd, for a VPP that answers and runs the files of this `ze` ("When a ze finds its VPP running").

| A restarted daemon finds such a VPP, and | What it does |
|-------------------------------------------|--------------|
| a `start-check` of that process says that VPP may be used | It adopts VPP and compares nothing. It repeats the stored warnings in the log |
| a `start-check` of that process says that VPP was refused | It stops that VPP, as the earlier daemon was about to do |
| no `start-check` of that process, and its `start-modules` is there: the daemon died between the start and the check | It runs the check now, against `start-modules` and not against `startup.conf`. No daemon has programmed this VPP yet |
| a `start-check` that cannot be read, or no `start-check` and no `start-modules` of that process that can be read | It adopts VPP, runs no check, and logs a warning. `ze doctor` reports `doctor-vpp-not-checked`: this VPP was not checked, and a restart of VPP checks it |

A file with another inode belongs to another process and counts as absent. **Because of this check, a restarted daemon stops a running VPP only for a stored refusal of that same process.** The one replacement of the VPP of another release, the end of a VPP that does not answer, and the replacement of one that lacks a plugin of the firewall are other rules. The check it runs itself follows the same rule, because it stores its result before it acts on it. When that result cannot be stored, the start failed as above, and VPP is stopped: no daemon has programmed it. When nobody can say what this VPP was given, it may be forwarding, so Ze keeps it. The daemon then stores "not checked" in `start-check`. `ze doctor` reads that file in its own process. A failure of that write stops nothing: the warning is in the log and on the report bus, under `doctor-vpp-not-checked`, and names the failed write. `ze doctor` in its own process then sees nothing. A later daemon adopts the same VPP and repeats the warning. The report ends when VPP is restarted, because the new process is checked. The daemon deletes both files when VPP is disabled. A reconnect inside one daemon runs no check. The check runs for a VPP from files too, because an engine that fails there is as silent.

**The traffic.** At boot no VPP-backed interface comes up in Ze's model, so Ze announces no route through one, and neighbours use another way if they have one. After an upgrade or a crash, traffic through VPP stops, as in every restart, until VPP is back or the recovery deadline passes. Then Ze withdraws the routes, by the rules that exist. The refused VPP is stopped, so it sends nothing out unencrypted, and Ze does not move the traffic to the Linux kernel by itself.

### When a ze finds its VPP running

VPP outlives a `ze` that died, on every host, and under systemd also a `ze` that stopped. The next `ze` looks for it through the start record, and not through the API socket, because a VPP that still loads, or that hangs, answers on no socket. It opens a pidfd for the PID of the record and compares the inode with the one in the record. Without a record that names a running process, it asks Linux who holds the start lock. Adoption is then the same with and without systemd:

| What `ze` finds | What it does |
|-----------------|--------------|
| No record, or a record whose process is gone, and nobody holds the start lock | It starts VPP. Another VPP on the socket is `doctor-vpp-not-ours`, as today |
| A process that holds the start lock and has no record yet: a VPP that still loads | It starts no second one. It waits for the record, within the limits of a VPP that does not answer, and then decides by the rows below, with the limits counted again |
| A process that holds the start lock, whose record is gone or cannot be read, and that gives no answer within those limits | It ends that process through the pidfd, as the silent VPP below, and starts VPP. The start lock proves that it is Ze's own, and a silent VPP is ended whichever release it is of |
| A process that holds the start lock and answers, and whose record is gone or cannot be read | That VPP is Ze's own, but nobody can say of which release. Ze neither uses nor ends it, reports `doctor-vpp-process` with the command that restarts VPP, which writes a new record, and tries again. This VPP waits for a person |
| The process runs, and the record has another manifest digest: `ze` was upgraded in between | It ends that VPP once and starts its own, as the systemd path does today for the VPP of another release. With systemd it stops the unit of that VPP. Without, it ends the process through the pidfd and waits for its end. When the process cannot be ended, that is a failed start under `doctor-vpp-process`, and no second VPP is started beside it. On a host with systemd, such a VPP outside every `ze-vpp@` unit stays `doctor-vpp-not-ours`, as today |
| The process runs, with the same digest, and it answers on the configured socket | It adopts that VPP by the adoption table of "The check after the start", unless it lacks a plugin of the firewall. Ze asks that first ("An adopted VPP that lacks a plugin") |
| The process runs, with the same digest, and it does not answer within the limits that hold for a running `ze`: `alive-time` and then `verify-time` of `vpp recovery`, 10 and 20 seconds by default | It ends that process through the pidfd, as the recovery does, waits for its end, and starts VPP. With systemd it also waits until the unit reports its end, so that the card steps of the unit are done. A VPP that answers inside the limits is adopted. One try may take `alive-time`. It counts as no answer only when every try failed in a way that comes from VPP: a timeout, a refused or absent socket, or a closed connection |
| A try fails in `ze` itself, for example because too many files are open, or Ze cannot tell what that process is | It ends nothing and starts nothing. It reports `doctor-vpp-process` and tries again |
| That process cannot be ended, for example because another user started it | A failed start under `doctor-vpp-process`, with the command that ends it (example 13 of "Before and after"). Ze starts no second VPP beside it and tries again, as after any failed start |

The time that Ze spends on an old VPP is no part of the start of the new one: the 45 seconds in which a start has to get ready begin when Ze starts VPP. Otherwise a silent VPP alone would use up 30 of them, and the start of the VPP plugin would fail. At boot the plugin waits 60 seconds at most for old VPPs, in all. Then `ze` starts without VPP, and the manager goes on alone.

**After the adoption** Ze treats this VPP as one that it started. It is no child of this `ze`, so Ze learns of its end through the retained pidfd. After a crash the recovery starts VPP again, and the loss of an adopted VPP follows the recovery rules that exist. Without systemd, a normal stop of `ze` ends the adopted VPP through the pidfd, as it ends a child, and so does a commit that disables VPP or changes a setting that VPP reads at its start.

### An adopted VPP that lacks a plugin

Ze compares no settings when it adopts. So the configuration can enable a plugin that this VPP was not given, because it changed while no `ze` ran. That VPP stays in use, unless the firewall needs the plugin: then Ze replaces it. Today `startupRequirements.check` fails the start in that case, under systemd too, and the interface backend sends LCP commands to a VPP that has no LCP.

| Question | Answer |
|----------|--------|
| When is a plugin known to be absent? | When `start-modules` of this process does not name it. For a VPP without a list that can be read, when VPP knows none of the messages that the feature needs, which is what the requirement check asks it already |
| What is skipped? | The requirement check of a feature whose plugin is absent, when Ze adopts this VPP and at each later commit that VPP can take live (`startupRequirements.adopt`). `GetActiveLCPSettings` says that LCP is off, so nobody sends this VPP an LCP command. A plugin that is there with other messages is no absent plugin: that still fails |
| Which plugins must VPP not run without? | Those of the firewall: `acl_plugin.so` for every firewall on VPP, `nat_plugin.so` for a chain of type `nat`, and `policer_plugin.so` for a term with `limit-rate`. The VPP backend applies its rules whole or not at all (`reconcileWithOps`), so without any one of them no term that drops or translates works, also when the absent plugin only limits a rate. Each feature declares this where it registers its plugin, so no shared code names one |
| What does Ze do when such a plugin is absent? | It ends that VPP before it runs the check, programs anything or publishes the ready event, and starts VPP with the plugins that the configuration enables. The stop is the one of a commit: the unit under systemd, and the pidfd where no unit holds that VPP. Ze waits for its end, so from then on no link forwards without its rules. It counts as no crash. When the process cannot be ended, the start fails as for a silent VPP |
| Why does that VPP not stay? | Without the firewall its links would have to go down, so there is no forwarding to keep. The configuration asks for a setting that VPP reads only at its start, as in a commit that changes one. The firewall must always run, and no operator has to bring VPP back (the rows of 29 November 2026 and 23 November 2026 in "Design documents") |
| And a later commit that VPP can take live? | One that makes the firewall need the absent plugin needs another VPP, also when another feature enabled the same plugin before. An example is a first term with `limit-rate` on a VPP that lacks the policer which traffic control already asks for |
| And the part of Ze that programs any other absent plugin, such as the policer of traffic control or of PPPoE, which only limits a rate? | It meets a VPP that does not know its messages, refuses its own part and reports it under its own code, as it does today |
| What does Ze say? | For a VPP that stays, a warning under `doctor-vpp-module-missing` that names the plugins and says that the setting takes effect at the next restart of VPP. The command is `sudo systemctl restart ze-vpp@<release>.service`, or `ze request restart` without systemd. For one that is replaced, a warning in the log alone, because nobody has to do anything (example 15) |
| Where does the warning stand? | In the log, and on the report bus under a subject of its own, `adopted-vpp`. The report of a refused start has the same code, and Ze clears that one as soon as a VPP is in use. `ze doctor` in its own process compares `start-modules` of the VPP that runs with the `enable` lines of `startup.conf` |
| When does it end? | When a VPP that was given every enabled plugin is in use, when the configuration no longer enables the plugin, or when VPP is disabled |
| And a VPP that Ze starts itself? | Nothing changes: a plugin that it did not load is a refusal (AC-16) |

### When Ze stops a VPP that runs

VPP reads its settings only while it starts, and it can outlive the daemon that started it. So a commit has to stop it. Beside the four cases above, another release, no answer, a stored refusal and an absent plugin of the firewall, and the recovery rules that exist, nothing else may:

| Event | The VPP that runs |
|-------|-------------------|
| The daemon stops or restarts, on a host with systemd | It runs on, and the next daemon adopts it, but for the four cases. Ze compares no settings then, also when the configuration changed in between. It looks only at which plugins VPP has |
| The daemon stops as it should, on a host without systemd | Ze ends it: a child, an adopted VPP, and one that Ze was still waiting for |
| The daemon is killed or crashes, on any host | It runs on, and the next daemon adopts it |
| A commit disables VPP, or changes a setting that VPP reads at its start | Ze stops its unit and waits up to 45 seconds until systemd reports it as ended. Only then does it start the next VPP, or drop the files of the last start. When the unit cannot be stopped, the commit is refused and that VPP stays in use. After an upgrade that kept VPP, the unit is the one of the release before. Without systemd, the end of the manager ends VPP, an adopted one included |
| Such a commit, on a host with systemd, while Ze's VPP runs outside every `ze-vpp@` unit | The commit is refused before anything is disturbed: the manager goes on, VPP forwards on, and the settings of before stay. Ze finds that VPP through the start record too, so a connection that is lost at that moment hides nothing. The refusal gives the reason and a command that works: end that VPP by its PID, then start the unit (example 14) |
| The VPP of a commit is refused | Ze stops that one too and starts VPP with the settings of before. When the start at boot was refused as well, the commit fails and the manager of before goes on trying |

**The fix of `doctor-vpp-outside-unit` changes.** Today it is `sudo systemctl restart ze-vpp@<release>.service`, which leaves the VPP outside the unit running beside the new one. It becomes the command of example 14. For a VPP that an upgrade left in the unit of the release before, it is the stop of that unit and then the start of the new one.

A commit that needs another VPP can hold two stops of 45 seconds and two starts of 45 seconds, for the candidate and for the way back. So the plugin declares an `ApplyBudget` of 210 seconds.

### What goes into memory

Sizes in MB, summed from the manifests of `v26.06-amd64-ca8024715abcc3a0` and `v26.06-arm64-71fc334917daac11`. The library part is an upper limit: all libraries except those of VPP's client tools.

| Load | amd64 | arm64 |
|------|-------|-------|
| VPP itself, loader, libraries, engines, drivers, and the plugins of a router with LCP and without DPDK | 54.4 | 46.9 |
| The same with DPDK, the default | 79.3 | 65.1 |
| Every plugin | 86.7 | 75.5 |

Chosen: what the configuration enables. It saves 7 to 10 MB with DPDK and 29 to 32 MB without, and it lets Ze refuse a plugin that the bundle lacks, which VPP ignores. Engines and drivers have no setting in Ze, so all are loaded, as VPP does today. This memory is held while VPP runs. Files on a drive could be dropped from the cache and read again.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Daemon to start command | `/run/ze-vpp/startup.conf` | No |
| Start command to the library in VPP | The table, memory file number 1000, across `execve` | No |
| VPP to daemon | API socket, pidfd, start record, and the three lists over `cli_inband` | No |
| Start command to daemon and doctor | `/run/ze-vpp/start-refusal` | No |
| Start command to daemon, and one daemon to the next | `/run/ze-vpp/start-modules`, `/run/ze-vpp/start-check`, and the lock on `/run/ze-vpp/start.lock` | No |

### Changed-Wire Census

**Search evidence:** `rg` over `internal`, `cmd`, `pkg`, `test`, `deploy`, `docs`, `features`, `website`, `ai` and `launcher-lib`, Go, shell and YAML, for `vpp-on-disk`, `VPPOnDisk`, `RuntimeSubdir`, `bundle unpack`, `PackageVPPRuntimeDir`, `prior-vpp-unit`, `PluginDir`, `start-record`, and for both spellings of the folder: `vpp/runtime`, and the joined `"vpp", "runtime"`. Positive control: `postinstall.sh` (shell) and `vppunit.go` (Go) both appear as readers of the unpacked folder.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `startup.conf`, `plugins` | writer | `internal/component/vpp/startupconf.go`, `GenerateStartupConf` | Writes `path` and one `enable` per plugin | Preserve. `path` names `/ze-memory/lib/vpp_plugins` for memory |
| `startup.conf`, `plugins` | reader | `internal/component/vpp/startcommand.go`, `executeVerifiedVPP` | Passes the path on and does not open the file, today | Reads the `path` line, which is the daemon's choice between memory and files, and the `enable` lines that `GenerateStartupConf` wrote |
| `startup.conf`, `plugins` | reader | VPP `src/vlib/unix/plugin.c`, `vlib_plugin_config` | Lists the folder of `path` | Preserve. VPP is unchanged |
| The table, memory file 1000 | writer | `internal/core/programbundle/memory.go`, `memoryTable`; `internal/core/programbundle/memory_linux.go`, `placeMemoryTable` | Landed, with no caller in the product yet | New |
| The table, memory file 1000 | reader | `internal/core/programbundle/memlib/memlib.c`, `load` | Landed, with no caller in the product yet | New. The first line carries a version, and one commit always holds both sides |
| `cli_inband` reply | writer | VPP `src/vlibmemory/vlib_api.c` | Returns the text of the command | Preserve |
| `cli_inband` reply | reader | `internal/component/vpp/startup_cli.go`, `executeCLI` | Reads the result code only | Gains a form that returns the text |
| Start record | writer | `internal/component/vpp/startcommand.go`, `writeStartRecordAtomic` | JSON, six fields | Preserve. The digest is of the embedded manifest |
| Start record | reader | `internal/component/vpp/process_identity.go`, `classifyPeerIdentity` | Inode and digest | Preserve. The expected digest comes from the same bytes. A starting daemon also takes the PID of the record, to find a VPP that does not answer on the socket |
| `/run/ze-vpp/start-refusal` | writer | `internal/component/vpp/startcommand.go`, `runVPPRuntimeExec` | Prints the refusal to standard error only, today | New file: code, problem, why, fix |
| `/run/ze-vpp/start-refusal` | writer | `internal/component/vpp/startup_cli.go`, `runManagedStartupSteps` | Does not check what VPP loaded, today | New: the refusal of the check after the start |
| `/run/ze-vpp/start-refusal` | reader | `internal/component/vpp/lifecycle.go`, `startVPPInstance`; `internal/component/vpp/bundle.go`, `vppBundleDoctorCheck` | Neither learns why a start in the unit was refused, today | New readers |
| `/run/ze-vpp/start-modules` | writer | `internal/component/vpp/startcommand.go`, `executeVerifiedVPP` | None today | New |
| `/run/ze-vpp/start-modules` | reader | `internal/component/vpp/startup_cli.go`, `runManagedStartupSteps` | None today | New: the list of the check |
| `/run/ze-vpp/start-modules` | reader | The requirement check and `GetActiveLCPSettings`, for an adopted VPP; `internal/component/vpp/bundle.go`, `vppBundleDoctorCheck` | None today | New: says which enabled plugin this VPP was not given |
| `/run/ze-vpp/start-check` | writer | `internal/component/vpp/startup_cli.go`, `runManagedStartupSteps` | None today | New: the result of the check, or "not checked" for a VPP adopted without one |
| `/run/ze-vpp/start-check` | reader | `internal/component/vpp/lifecycle.go`, where a restarted daemon adopts a running VPP | Compares the start record only, today | New reader |
| `/run/ze-vpp/start-check` | reader | `internal/component/vpp/bundle.go`, `vppBundleDoctorCheck` | None today | New: reports a VPP that was adopted without a check |
| `/run/ze-vpp/start-check` | writer, reader | `internal/component/vpp/startupclionce.go`, `runStartupCLIOnce` | None today | New: that the `startup-cli-file` began, and the hash of the one that ran to its end |
| `/run/ze-vpp/start.lock` | writer | `internal/component/vpp/startlock_unix.go`, `takeStartLock` | None today | New: a record lock that VPP holds while it runs. The file is empty |
| `/run/ze-vpp/start.lock` | reader | `internal/component/vpp/startlock.go`, `lockedVPP` | None today | New: finds a VPP without a start record |
| `/run/ze-vpp/vpp-output` | writer | `internal/component/vpp/lifecycle.go`, `openVPPOutput` | VPP prints into the pipe of `ze`, today | New, without systemd alone |
| `/run/ze-vpp/vpp-output` | reader, writer | `internal/component/vpp/vppoutput.go`, `limitVPPOutput` | None today | New: cuts the file to its last part when it passed the limit |
| `/run/ze-vpp/vpp-output` | reader | `internal/component/vpp/lifecycle.go`, `startExecVPPInstance` | None today | No program interprets it. The refusal of a failed start names the file to the operator |
| The folder `vpp/runtime` | reader | `internal/core/programbundle/registry.go`, `FindIn` | Looks there first, then in `vpp` | The place goes. `vpp` stays |
| The folder `vpp/runtime` | writer | Labs that set `ZE_FOLDER`: `internal/le/test/deployment/vppiface.go` (which `vppifacebgp.go` uses), `internal/le/test/deployment/vpppppoe/product_bundle.go`, `internal/le/test/deployment/vpplifecycle/docker_lab.go`, `internal/le/test/deployment/vpplifecycle/frr_scenarios_recovery.go` | Put VPP's files there, or name them there | Moved to `vpp`, in the phase that removes the place |
| The folder `vpp/runtime` | writer | Proofs with files beside `ze`: `internal/le/test/deployment/vppbundle.go`, `internal/le/test/deployment/vpplifecycle/systemd_guest.go`, `internal/le/test/deployment/vpplifecycle/systemd_scenarios.go`, `internal/le/test/qemu/vppunit.go` | The same | Moved to `vpp` in that phase too, then to the start from `ze` in phases 4 and 5 |
| `vpp-on-disk` | writer | `internal/plugins/local/versions.go`, `defaultProbeVPPBundle`; `internal/component/cmd/show/version_list.go`, `vppRuntimeOnDisk` | Look for `vpp/runtime/manifest.json` | Deleted |
| `vpp-on-disk` | reader | `internal/component/cmd/show/version_list.go`, column order; `docs/guide/command-catalogue.md`; API clients | Column and JSON key | Deleted. Nothing is released |
| `/var/lib/ze-package/prior-vpp-unit` | writer | `internal/le/build/release/scripts/preinstall.sh` | Saves the active VPP unit | Deleted |
| `/var/lib/ze-package/prior-vpp-unit` | reader | `internal/le/build/release/scripts/postinstall.sh`, `internal/le/build/release/scripts/postremove.sh` | Waits, then removes old folders | Deleted |

### Integration Points
- `classifyPeerIdentity` - unchanged; receives the digest of the embedded manifest.
- `raiseBundleRefusalReport` - carries the new refusal to the log, the report bus and the doctor.
- `VPPManager` - its command holds the configuration option itself, because VPP takes `-c` and the start command takes `--config`.
- `runManagedStartupSteps` - both start methods pass it before the ready event, so the check after the start goes first there.

### What is deleted

| Where | What goes |
|-------|-----------|
| `internal/component/vpp` | `resolveEmbeddedVPPBundle`, the repair count, `defaultRunUnpackChild`, `classifyUnpackRefusal`, `removeVPPBundleRuntime` and its caller, `ze vpp bundle unpack`, `unpackEmbeddedVPPTo`, the doctor's "not yet unpacked" warning |
| `internal/component/vpp` | The code `doctor-vpp-files-write`. `doctor-vpp-bundle-missing`, `-mismatch` and `-damaged` stay for files. `-damaged` also reports an altered `ze`, and `-mismatch` a `ze` whose VPP lacks a plugin or a library. The direct `syscall.Exec` of `startcommand.go` goes too |
| `internal/core/programbundle` | The `<name>/runtime` place in `FindIn`. `UnpackFile` stays for the pin writer |
| `internal/plugins/systemd` | `PackageVPPRuntimeDir`, its `ReadWritePaths`, `isValidPackageVPPRuntimePath`, and `checkSafeBundleSymlink`, which let the links of an unpacked bundle through |
| `internal/component/config/system` | `defaultUnpackStagedVPP`, `activeConfigUsesVPP`, `errVPPUnpackFailed` |
| `internal/component/cmd/show`, `internal/plugins/local` | `vpp-on-disk`, `removeVersionVPPRuntimes` |
| `internal/le/build/release` | `prior-vpp-unit`, the creation and `chown` of `<release>/vpp`, `cleanup_orphaned_vpp_dirs`, `wait_for_new_vpp_active`, the removal of `<release>/vpp` |
| `test/vpp`, `internal/test/fixture`, `internal/le/test` | `bundle-unpack.ci` and its fixture, the unpack steps of the guest and container proofs, and `vpp/runtime` in the labs and proofs that the census names, which use `vpp` |

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every start from memory goes through `ze vpp bundle exec`, the child of a host without systemd included |
| No unintended coupling (components stay isolated) | Yes | `programbundle` and its library learn memory files and nothing of VPP. The names of VPP's folders stay in `internal/component/vpp` and the manifest. A test searches the shared folder for `vpp` |
| No duplicated functionality (extends existing, does not recreate) | Yes | One source function, one manifest, one plugin list |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No packet path. The archive is read as a stream |
| Registration over hardcoding, outbound | Yes | The doctor code registers in its package. Plugins come from the registered startup features, through `startup.conf` |
| Registration over hardcoding, inbound | Yes | No list learns a plugin's name |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The pinned zig gives the same bytes for both targets on Linux and on macOS | The official zig 0.17.1 gave the same bytes on macOS arm64 and on Linux arm64, for the library as it was before `dladdr` was added. Not tried: the present source, and a build host with amd64 | The committed files are built on Linux, and the check runs only there. It stays a check of `evidence-nightly` | AC-17: the check of the present source on the Mac and on a Linux host with amd64 | unvalidated |
| A-2 | An enabled plugin whose `load_after` names an absent plugin still loads, with one error line in the VPP log | `plugin_load_order`, read in source: it logs and goes on | Load every plugin, 7 MB more | AC-4 | unvalidated |
| A-3 | The DPDK plugin needs no file beside itself | DPDK is linked into `dpdk_plugin.so` (`Dockerfile.bundle`) | Name what it needs in the bundle | AC-3 | unvalidated |
| A-5 | Every kernel on which Ze can manage VPP knows `MFD_EXEC` | Ze needs pidfs (`internal/component/vpp/process_peer_linux.go`). Linux has `fs/pidfs.c` from 6.9, and `MFD_EXEC` in `mm/memfd.c` from 6.3 | A second call without the flag | Read in the Linux source at 6.2, 6.3, 6.8 and 6.9 on 2026-12-31 | confirmed |
| A-6 | VPP uses its own path only to find its plugins, engines and drivers, and to open itself for its symbols (`clib_elf_main_init`) | Four callers of `os_get_exec_path` read in the v26.06 source: `src/vpp/vnet/main.c`, `src/vlib/unix/main.c`, `src/vnet/crypto/crypto.c`, `src/vnet/dev/dev.c`. The rest of the tree was then searched by a research agent, which found nothing that stops VPP from starting | The library answers the path the other use needs | The search of the v26.06 source on 2026-12-31. AC-19 still traces a real start | confirmed |
| A-7 | Reading the archive adds well under a second to a start | 251 ms for unpacking to a tmpfs in the side test | Write an uncompressed bundle into `ze`, 70 MB more | AC-1 records the time on the server, as a bound and not as a published figure | unvalidated |
| A-8 | The registered name of each engine and driver is its file name without the ending | The engines register as `native`, `openssl` and `ipsecmb`, the drivers as `atlantic`, `iavf` and `ige` | VPP's component lists the names | The registered names, read on 2026-12-31. AC-16 runs with nothing hidden for the layout of the answers | confirmed |
| A-9 | At the check after the start, seconds after VPP began, `show logging` still holds the line of a failed engine | VPP keeps its last 512 log entries, and the check runs once, right after the start. How many entries a start writes was not counted | Ze reads VPP's log file | The server run: when Ze asks, `show logging` still holds the first line that VPP logged. The CPU there has AES, so no engine refuses it, and the line of a refused engine is covered by `TestModuleCheckAcceptsRefusedEngine` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The library misses a call, now or in a new VPP version, and VPP starts with no crypto engine and says nothing | `show crypto engines` is empty | The three ways of "How a missed call is found". AC-16 hides an engine, and AC-2 fails when `readlink` is not answered |
| R-2 | A library is taken from the host | A drive file in `/proc/<pid>/maps` | Step 5 refuses; AC-1 reads the maps. `libgcc_s.so.1` is the known exception, as today (Known Limitations) |
| R-3 | Preloading changes which library answers a symbol, and a preloaded library runs its constructor before VPP's own | A plugin fails, or VPP ends at its start, only under the new start. It happened: `liblcp`, preloaded, ended VPP in `lcp_interface_init` | Only what VPP itself needs is preloaded, the libraries of a plugin are opened with it, and `libvcl_ldpreload.so` and all unneeded libraries are closed (AC-24). AC-1 to AC-3 run VPP's real plugins |
| R-4 | A small host loses 80 MB it could reclaim before | The unit is killed for memory | The guide states the figure. Without DPDK it is 25 MB less |
| R-5 | The check after the start refuses a VPP that works, for example because VPP changed the layout of an answer | VPP is never used, on every host | The check reads names only. AC-16 also runs with nothing hidden, on the server, and a new VPP version runs it before Ze carries it |
| R-13 | A VPP that lacks an engine runs on unchecked, because a restarted daemon could not read what it was given | `ze doctor` reports `doctor-vpp-not-checked` | Accepted: the check never stops a VPP that may be forwarding. The report names the restart that checks it (AC-22) |
| R-12 | A host that was not tried refuses the start or behaves in another way: SELinux enforcing, another distribution, arm64 under systemd | A user reports it | Accepted by Thomas (C-6). A refusal names its cause and its fix (AC-8), and the VPP guide says where the start was proven |
| R-6 | Another session edits `internal/component/vpp` | Uncommitted files there | The two specs that shared the package are closed. Another edit is agreed first (`./le coord`) |
| R-14 | A commit that changes a start setting stops the traffic through VPP, which a commit under systemd did not do before | An outage at a commit | VPP reads these settings only at its start, so without the stop the commit would succeed and VPP would go on with the old ones. The VPP guide names these commits (AC-27) |
| R-15 | An adopted VPP lacks a plugin that the configuration enables, so what the plugin does is not there. When the firewall needs the plugin, a restart of `ze` stops the traffic through VPP until the new VPP is ready | The warning under `doctor-vpp-module-missing`, or the one in the log | Accepted: forwarding without the firewall is worse than one outage, which a commit of the same change costs too (AC-30). The VPP guide says both |
| R-16 | A starting `ze` ends a VPP that forwards and is only slow to answer | The log names the process that Ze ended, and why | Accepted: these are the limits by which a running `ze` ends its VPP, and an operator can raise both under `vpp recovery`. One try may take `alive-time`, and a failure of `ze` itself, such as too many open files, ends no VPP (AC-26) |
| R-10 | The library changes a call that has nothing to do with memory files | A plugin fails only under the new start | Any path outside `/ze-memory` goes on unchanged: a unit test runs a small C-library program with and without the library and compares each result and `errno` |
| R-11 | A committed binary file hides a change nobody reviewed | The bytes differ from a rebuild | AC-17, in `evidence-nightly` and by hand before a commit that changes the C source. The commit gates were not tried with such a file |
| R-7 | A crash is harder to debug: a core file names files that no longer exist | A debugger finds no VPP | VPP's own backtrace still names its functions and libraries (AC-23). For a core file, the guide names the published bundle that holds the same files |
| R-8 | A security tool that watches for programs started from memory blocks VPP or raises an alert, or an operator takes `/memfd:vpp (deleted)` for a deleted or hostile program | VPP is killed or refused with no fault in Ze, or an operator reports the name | The name says `vpp` (step 3). The VPP guide says that `(deleted)` is how Linux names a file that was never on a drive, that such a tool must allow Ze, and how much memory VPP's files hold |
| R-9 | A stale `/run/ze-vpp/start-refusal` reports a cause that is gone | The doctor reports a refusal while VPP runs | The daemon deletes it when VPP passed the check after the start, when it adopts a running VPP, and when VPP is disabled; `TestStartRefusalEndsWithItsCause` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | VPP does not start on Linux hosts, or starts without encryption. The appliance keeps today's start |
| How is it reverted? | One revert of the code commit. VPP, its bundles and their pin do not change, so nothing else goes back |
| Who else touches this path? | `spec-vpp-failure-lifecycle` (`lifecycle.go`, `process_identity.go`, its systemd guest), `spec-doctor-coverage-10-forwarding-vpp` (doctor codes), `spec-vpp-embedded-runtime-deferred-proofs` (bundles, `vpp-deferred`). `internal/le/build/preview` checks a package against `PackageServiceFilesWithVPP`, and on 2026-12-31 another session works on the nightly. No VPP image, bundle or cache entry has to be built again |

Order with those three:

| Spec | Order |
|------|-------|
| `spec-vpp-failure-lifecycle` | Closed on 1 January 2027 (`5e9be61317`). Its guest scenarios place loose files; phase 5 moves them to the new start. Adoption and restart on the new start are proven here on the server (AC-9, AC-10) |
| `spec-doctor-coverage-10-forwarding-vpp` | Closed (`97cfd85d44`). Phase 3 removed `doctor-vpp-files-write` and added the new codes after it |
| `spec-vpp-embedded-runtime-deferred-proofs` | Independent. Its bundles keep their keys |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `vpp { enabled true; }`, no systemd | → | child `ze vpp bundle exec`, memory load, `execve` | `test/vpp/bundle-memory-start.ci` |
| `vpp { enabled true; }`, systemd | → | `ze-vpp@<release>.service`, real VPP | `./le test deployment vpp-direct-start` on the server `claude`, check `vpp-from-memory` |
| `ze doctor` on a host that forbids it | → | `vppBundleDoctorCheck`, memory test | `test/vpp/bundle-memory-forbidden.ci` |
| `ze vpp bundle exec` with no memory left, then `ze doctor` | → | memory load, `/run/ze-vpp/start-refusal`, `vppBundleDoctorCheck` | `test/vpp/bundle-memory-short.ci` |
| VPP answers with one engine missing, then `ze doctor` | → | the check after the start, `/run/ze-vpp/start-refusal`, `vppBundleDoctorCheck` | `test/vpp/bundle-module-missing.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The Linux server `claude` (Ubuntu 24.04, Ze's kernel 7.4, amd64) under its own systemd, a `ze` that carries VPP, VPP enabled | VPP itself answers Ze's API from `ze-vpp@<release>.service`, as user `ze` with exactly `CAP_NET_ADMIN`, `CAP_NET_RAW` and `CAP_IPC_LOCK`. `/proc/<pid>/maps` names no file of a drive, and the release folder holds no `vpp`. The run records the time from the start of `ze` to the API and the memory used | Memory files, `/dev` devices, hugepages and VPP's own shared memory in the maps: they are not files of a drive. The host's `libgcc_s.so.1`, once glibc loaded it for `backtrace`, `pthread_cancel` or `pthread_exit`: the bundle lacks it, today too (Known Limitations). Any other file of the host fails the run |
| AC-2 | The same server, an IPsec tunnel with AES-GCM and a WireGuard tunnel from VPP to a Linux peer in another network namespace | `show crypto engines` lists the engines of the bundle, packets cross both tunnels both ways, and the peer's own decryption counters rise. The same test fails when the library does not answer `readlink`: VPP then starts and lists no engine, and Ze does not use it (AC-16) | An engine that the CPU cannot use is named as failed in the VPP log: VPP decides that |
| AC-3 | The Debian guest that `./le test qemu vpp-unit` already has, amd64, with its emulated IOMMU, a card on `vfio-pci`, 2 MB hugepages reserved | VPP started from memory by the unit drives the card through DPDK, holds its buffers in hugepages and forwards packets. Its card steps run before and after, as today | Emulated hardware: a physical card is not claimed |
| AC-4 | `startup.conf` enables a set of plugins | VPP loads exactly that set, all engines and all drivers. The start command logs the number of files and their total size | Lines in VPP's log about an absent `load_after` plugin: VPP goes on |
| AC-5 | An embedded archive whose content differs from the manifest in one byte, or that holds a file the manifest does not list | The start command refuses, names the file, writes no start record and starts nothing. `ze` runs on, and `ze doctor` reports `doctor-vpp-bundle-damaged` with the reinstall command | None: a VPP that was not checked never runs |
| AC-6 | `startup.conf` enables a plugin the bundle lacks, or a chosen file needs a library the bundle lacks | The start command refuses under `doctor-vpp-bundle-mismatch` and names the plugin or the library | `libgcc_s.so.1`, which no file names as needed, so no refusal can see it. For any other, VPP would ignore the plugin, and take the library from the host |
| AC-7 | `vm.memfd_noexec` is 2 | `ze doctor` reports `doctor-vpp-memory-refused` before any start. A commit that enables VPP is refused with the text of "Before and after", example 3. At boot `ze` runs without VPP and tries again by itself. A commit during that time which is refused too leaves the manager that tries again, with the configuration of before (`TestRefusedCommitKeepsTheManagerThatTriesAgain`). After the printed command, the next try or the next commit starts VPP | `vm.memfd_noexec` at 0 and 1: VPP starts, because the files ask for `MFD_EXEC` |
| AC-8 | The kernel forbids the executable mapping of step 7 while `vm.memfd_noexec` allows it, as a security policy such as SELinux does | The start command refuses under `doctor-vpp-memory-refused`, says that a security policy refused it, and prints the command that shows the denial. Proven by `TestPolicyRefusalNamesPolicyAndCommand` | A host with a real SELinux policy: not tried, see Known Limitations |
| AC-9 | `ze.service` restarts while VPP runs from memory | Ze adopts the same process through the start record and the stored result of the check. It does not run the check again, also when the configuration now enables other plugins, and packets keep flowing. The same holds on a host without systemd for a `ze` that was killed and comes back: the same PID, the stored result, and no second VPP (`TestOwnerlessVPPIsAdopted`) | An enabled plugin that this VPP was not given: VPP stays in use without it, or is replaced when the firewall needs it (AC-30) |
| AC-10 | VPP crashes, or gets `SIGTERM` | The unit reports `core-dump` or `success`. No process and no memory file is left, and Ze's recovery starts VPP again from memory | The core file, where the host keeps core files |
| AC-11 | A self-update, a replaced `ze` file, and two releases side by side, while VPP runs | The new release folder holds `ze` and no `vpp`, and nothing was unpacked. A VPP whose `ze` file was replaced runs on. VPP of each of two releases can start from its own `ze`. With the same bundle VPP keeps its PID. With another bundle Ze replaces VPP once | The one outage of the 2026-12-28 ruling |
| AC-12 | A DEB upgrade on the server while VPP runs. For an RPM, its scripts in `TestPackageUpgradeTouchesNoVPPFolder` | VPP runs on after the old `ze` is deleted, until the new Ze adopts or replaces it. The scripts create, own and delete no `<release>/vpp`. `ze.service` has no `ReadWritePaths` for VPP and still loads kernel modules as root | The files of `/run/ze-vpp` and `/var/log/ze-vpp`: VPP's own |
| AC-13 | The appliance image; and the server, with `ZE_FOLDER` set for `ze.service` alone, a `ze` that carries VPP, and the VPP unit as Ze writes it, without that variable | VPP starts from the checked files, and its maps name them. The start command in the unit learned the folder from the `path` line of `startup.conf`. `ze doctor`, typed in a shell without `ZE_FOLDER`, judges that same folder and not memory (`TestDoctorFollowsTheChoiceOfTheDaemon`). A damaged file refuses, and memory is not used in its place | VPP as files in both, as ruled |
| AC-14 | No systemd | Ze starts VPP from memory as its own child, also after its `ze` file was deleted. `show vpp` reports the same method as today. What VPP prints stands in `/run/ze-vpp/vpp-output` (`TestVPPPrintsIntoAFile`), which Ze keeps within its limit (`TestVPPOutputIsCutWhileVPPWrites`, `TestOutputOfAnAdoptedVPPIsLimited`). When Ze may not raise `net.core.rmem_max`, as in a container, the refusal names the value that is there, the one VPP needs, and the command for the host, `sudo sysctl -w net.core.rmem_max=67108864`. Once the host has that value, VPP starts (`TestRefusedRmemMaxWriteSaysWhatToDo`) | None: no second way to start VPP from `ze` exists |
| AC-15 | `show version list`, `ze vpp bundle unpack` | The list has `vpp-bundle` and no `vpp-on-disk`. `unpack` gets the refusal of any unknown action, which names `exec` and `info` | `ze vpp bundle info`: it reads what `ze` carries |
| AC-16 | VPP answers its API, and one crypto engine that Ze gave it is not loaded. The test hides `native`: a test build of `ze` leaves that one name out of the table and still expects it | Ze names the engine that is missing, programs nothing in VPP, publishes no ready event and stops that VPP. `ze doctor` reports `doctor-vpp-module-missing` with the text of "Before and after", example 10. The same holds for a missing plugin and a missing driver. Ze then tries again as after any failed start. With nothing hidden, the same test gives a VPP in use | An engine whose own initialisation failed, with VPP's reason in VPP's log: Ze logs a warning with that reason and uses VPP, because an older CPU cannot run each engine |
| AC-17 | `./le build memory-library check`, on Linux and on macOS, with the pinned zig and no container | It compiles the library for both architectures and finds the committed bytes. On Linux it also runs the C test programs of the library. After one changed byte in the C source or in a committed library, it fails and names the file, and so does the ordinary unit test, which needs no zig. With no zig, or another version, the action refuses and names the command that installs the pinned one, and `./le setup` without zig still succeeds | None: a library that nobody can rebuild is not shipped |
| AC-18 | The kernel answers `ENOMEM` or `ENOSPC` when the start command makes or fills the memory file of a file of VPP | The start command refuses with the text of "Before and after", example 8: how much memory VPP's files need, and how to need less or have more. It frees what it took, writes no start record and starts no VPP. `ze` runs on, tries again as after any failed start, and `ze doctor` reports `doctor-vpp-memory-short` with the same text | A host that kills the unit for memory instead: systemd reports it in the unit's result, as for any program, and Ze cannot refuse what it is not told |
| AC-19 | The files of both bundles, and a start of real VPP from memory with every plugin enabled, traced with `strace` | Each function of the C library that takes a path, and that a file of a bundle imports, is in one of the two lists of "The calls the library answers". In the trace no system call names a path under `/ze-memory`, and no `readlink` asks the kernel for `/proc/self/exe` | Calls of `ze` itself before it becomes VPP: the library is not loaded yet |
| AC-20 | `ze` compiled without VPP, on a host with no C compiler, no zig and no Docker, with `CGO_ENABLED=0`; then a Linux `ze` with the ready-built bundle on the same kind of host | Both compile. The first holds no interception library: its package is not linked. The second holds the committed library of its own architecture | Zig for someone who compiles the library, and Docker for someone who compiles VPP: C-5 |
| AC-21 | A tag that starts with `vpp-` is pushed, which is how VPP's files are published | The `verify` workflow does not start. Today `.github/workflows/verify.yml` has a bare `push:`, so each publication runs hours of checks on code that was checked already. It happened on 31 December 2026: the run of tag `vpp-26.06-20261231` went on for two hours until it was cancelled | A push to any branch, any other tag, a pull request and a manual start: each still starts `verify`. GitHub starts no run for branches when a workflow filters only tags, so the filter must name both |
| AC-23 | On the server, VPP started from memory gets `SIGSEGV`, and so does the same VPP started from files | Both write a backtrace. The one from memory names the functions and the real library files, such as `libvlib.so.26.06`, wherever the one from files does. No frame of it shows a file number in place of a name | The folder and the addresses differ: `/ze-memory/lib` stands in place of the folder on the drive. A function that has no name in the start from files has none here either |
| AC-22 | With systemd and without. An engine refused this CPU at the start and was accepted with a warning. Its line has left VPP's log, the configuration now enables another set of plugins, in which the firewall needs none that VPP lacks, and the daemon restarts | Ze keeps that VPP, with the same PID, and repeats the stored warning. When the daemon died before the check, so that no result exists, the next daemon checks VPP against the list the start command stored, and not against the present `startup.conf`. When `start-check` is there and cannot be read, or when that process has no `start-check` and no `start-modules` that can be read, Ze runs no check, keeps VPP with the same PID, logs a warning, and `ze doctor` reports `doctor-vpp-not-checked` with the text of "Before and after", example 11. After the printed command VPP is checked and the report is gone. An adopted VPP that ran the `startup-cli-file` does not run it again, and one that was not checked does not run it at all (`TestStartupCLIRunsOnceInAVPP`, `TestStartupCLIIsNotRunInAnUncheckedVPP`). The server run proves this last case: it removes both files, restarts `ze.service`, and expects the same PID and the report. The unit tests prove the others, because the server's CPU refuses no engine | A VPP that was not checked and runs on: stopping a VPP that may be forwarding would be an outage with no proven cause. Because of this check, only a stored refusal of that same process stops it. A silent VPP and one that lacks a plugin of the firewall are ended by other rules (AC-26, AC-30) |
| AC-24 | VPP starts from memory with the default configuration, the Linux control plane on, whose plugins need `liblcp`, which VPP itself does not | VPP starts and loads those plugins. The `--preload` of its command line names the interception library and the libraries VPP itself needs, and no other. The table names the other libraries for each file that needs them, each after its own needs. `dlopen` opens them before the file, never with `RTLD_GLOBAL`, and a failure of one is named by `dlerror` under `/ze-memory`. A file that needs 64 is loaded, and one that needs 65 is refused. Proven by `TestModuleLibrariesAreNotPreloaded`, `TestModuleNeedsAreLimited` and `TestLibraryOpensNeedsWithTheFile`, and with real VPP by the run of AC-1 | A library cannot use a symbol that only the file which needs it has, because it is opened first. Two libraries that need each other are refused |
| AC-25 | The daemon holds more than 1000 open files, as on a router with many sessions | `CheckMemoryStart` accepts the host, so VPP starts and a commit that enables VPP is not refused. The load, in a process that holds as many files, refuses, says that too many files are open, and leaves nothing open. Proven by `TestManyOpenFilesStopOnlyTheLoad`. A VPP that runs in its unit is adopted without the question (`TestOnlyAStartAsksTheHostForMemory`) | The refusal of the load itself: the start command is a process of its own with few files open |
| AC-26 | No systemd. `ze` is killed, its VPP runs on, and `ze` starts again. The VPP answers; or its manifest digest is another one; or it does not answer; or it still loads; or its start record cannot be read. Then the adopted VPP crashes, or `ze` stops as it should | The start record proves that the VPP is Ze's, also when its socket is not there (`TestRecordedVPPIsFoundWithoutItsSocket`). Without a record the start lock proves it: Ze waits for the record of a VPP that loads and starts no second one (`TestLoadingVPPIsNoSecondStart`, `TestStartLockLivesAcrossExec`). One that gets no record and gives no answer within the limits is ended, and then Ze starts VPP (the case "never ready" of `TestLoadingVPPIsNoSecondStart`). One that answers and whose record cannot be read is neither used nor ended, and is `doctor-vpp-process` with the command that restarts it (`TestVPPWithoutAReadableRecordIsStillOurs`). With the same digest and an answer, Ze adopts it by the adoption table (`TestOwnerlessVPPIsAdopted`). With another digest, Ze ends it once through the pidfd, waits for its end, and only then starts its own (`TestOwnerlessVPPOfAnotherReleaseIsReplacedOnce`). With the same digest and no answer within `alive-time` and `verify-time`, Ze ends it through the pidfd, waits for its end, and then starts VPP; one that answers just inside the limits is adopted (`TestSilentVPPIsEndedAfterTheLimits`, with systemd too, where Ze also waits for the unit). One try may take `alive-time` (`TestSlowVPPIsUsed`). Only failures that come from VPP count as no answer: a timeout, a refused or absent socket, a closed connection. One try that failed in `ze` itself, as with too many open files, ends no VPP (`TestFailureOfZeEndsNoVPP`, `TestOneFailureOfZeEndsNoVPP`). The time for the old VPP does not count against the start of the new one (`TestOldVPPTakesNoTimeFromTheStart`). When a process of either kind cannot be ended, the start fails under `doctor-vpp-process` with the text of "Before and after", example 13, Ze tries again, and no second VPP runs beside it (`TestOwnerlessVPPThatStaysStopsTheStart`). Ze learns of the crash of the adopted VPP through the pidfd and starts VPP again. A normal stop of `ze`, and a commit that disables VPP or changes a start setting, end it (`TestAdoptedVPPIsSupervisedWithoutSystemd`, `TestCommitEndsTheRecordedVPPWithoutSystemd`). A normal stop also ends one that Ze was still waiting for (`TestNormalStopEndsTheVPPThatWasNotUsedYet`) | A VPP on the socket that neither the record nor the start lock proves to be Ze's: it is reported as `doctor-vpp-not-ours` and never signalled. A process that Linux does not let Ze end, with the command that ends it. A VPP that holds the start lock, answers, and has no record that can be read, with the command that restarts it |
| AC-27 | A host with systemd. A commit changes a setting that VPP reads at its start, then one disables VPP. Another commit changes a timer of Ze alone. The daemon stops and starts | The first commit stops the unit, waits for its end up to 45 seconds, and gives a VPP that read the new settings. The one that disables VPP ends it, and only then drops the files of its start. A commit that cannot stop the unit is refused, and that VPP stays (`TestCommitStopsTheVPPInItsUnit`). A refused candidate gives back a VPP with the settings of before (`TestRefusedCommitRestoresTheVPPOfBefore`). A VPP that an upgrade kept is stopped in the unit of the release before (`TestCommitStopsTheVPPOfTheReleaseBefore`). While Ze's VPP runs outside every `ze-vpp@` unit, the first two commits are refused with the text of "Before and after", example 14, before the manager ends: the PID of VPP, its settings and its traffic stay as they were, also when the connection to VPP is lost at that moment. After the printed command the same commit succeeds (`TestCommitIsRefusedBesideAVPPOutsideItsUnit`). `doctor-vpp-outside-unit` prints the same command (`TestOutsideUnitFixEndsThatVPP`). The commit of a timer, and a stop or a restart of the daemon, keep the same process (`TestDaemonRestartKeepsTheVPPInItsUnit`) | The outage of a commit that needs another VPP |
| AC-28 | `startup.conf` is replaced while the start command loads VPP; or `/run/ze-vpp/startup.conf` has no `path` line | The start command refuses under `doctor-vpp-process`, names the file, and writes no record (`TestChangedStartupConfEndsTheStart`, `TestOwnStartupConfNeedsItsPathLine`). A reader of the file never sees a part of it (`TestStartupConfIsPublishedWhole`) | A file in another place that a person named with `--config`, without the line: it is started |
| AC-29 | A VPP was just started. Its load is slow; or its process ends before it answers; or the connection is lost during the check | Ze waits for the API socket for 30 seconds, the load included, and stops waiting at once when the process ended (`TestStartWaitsForASlowLoad`). A connection lost during the check is a failed start under `doctor-vpp-process`: Ze stops that VPP, stores no result and no refusal, and tries again (`TestLostConnectionIsNoMissingModule`) | A VPP that answers and refuses a command of the check: that is `doctor-vpp-module-missing`, as in AC-16 |
| AC-30 | With systemd and without. The configuration enables a plugin while no `ze` runs, and the next `ze` finds its VPP, which was not given that plugin. Then a commit that VPP can take live. Then VPP is restarted | When the firewall needs the absent plugin (`acl_plugin.so`, `nat_plugin.so` for a NAT chain, `policer_plugin.so` for `limit-rate`), Ze ends that VPP, waits for its end, and only then starts one that has the plugin. It programs nothing in the old one and publishes no ready event for it, also when one of its links is up, and no link of the new one forwards before its rules are bound (`TestAdoptedVPPWithoutTheFirewallPluginIsReplaced`). For any other absent plugin, the policer that only traffic control or PPPoE needs included, Ze adopts that VPP with the same PID, does not ask it for the messages of the absent plugin, sends it no LCP command when the LCP plugin is the absent one, and accepts the commit, unless that commit makes the firewall need the plugin: then VPP is replaced as for a start setting. It warns under `doctor-vpp-module-missing` with the text of "Before and after", example 15, and `ze doctor` in its own process reports the same. The report of a refused start and this warning do not clear each other. After the printed command VPP has the plugin and the warning is gone (`TestAdoptedVPPMayLackAPlugin`, `TestLiveCommitSkipsAnAbsentPlugin`, `TestAbsentPluginWarningEndsWithTheRestart`) | What an absent plugin does that the firewall does not need is not there until the restart: the warning says so. Until Ze has ended it, the old VPP forwards as it did while no `ze` ran. A VPP that Linux does not let Ze end, as in AC-26. A plugin that is there with messages of another layout still fails |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Installs the DEB, enables VPP, sends encrypted traffic | package, `ze.service`, unit, memory load, VPP, IPsec | `./le test deployment vpp-direct-start` |
| 2 | Enables VPP on a hardened host, runs the printed command, commits again | refusal, sysctl, start | `test/vpp/bundle-memory-forbidden.ci` |
| 3 | Lets Ze update itself while VPP forwards | self-update, restart, adoption or one replacement | `./le test deployment vpp-direct-start` |

## 🧪 TDD Test Plan

### Unit Tests

Status: "landed" is committed before phase 3, an empty cell landed with phase 3 (`c66dde080a`), and a commit names the one that the test landed with. "Uncommitted" is in the working tree alone.

| Test | Validates | Status |
|------|-----------|--------|
| `TestMemoryLoadSealsEachFile` | A loaded file cannot be written, grown or shrunk | landed |
| `TestMemoryLoadRefusesAlteredFile` | One changed byte is refused by name | landed |
| `TestMemoryLoadRefusesUnlistedFile` | A file outside the manifest is refused | landed |
| `TestMemoryLoadKeepsOnlyNeededLibraries` | The real load preloads the interception library and what the program needs, in that order. A library that only a module needs is in memory and named for that module alone. A library such as `libvcl_ldpreload.so`, which nothing needs, is closed | landed, changed by 7407cee41f |
| `TestModuleLibrariesAreNotPreloaded` | AC-24: what a module needs besides is named for it, each library after its own needs, and a library has its own list. Two libraries that need each other are refused | 7407cee41f |
| `TestModuleNeedsAreLimited` | AC-24: 64 needed libraries are accepted, and 65 are refused | 7407cee41f |
| `TestManyOpenFilesStopOnlyTheLoad` | AC-25 | 7407cee41f |
| `TestMemoryLoadRefusesMissingLibrary` | A `DT_NEEDED` name absent from the bundle is refused by name | landed |
| `TestMemoryLoadClosesFilesOnRefusal` | A refused load leaves no open file | landed |
| `TestMemoryLoadPlacesTheTable`, `TestTableNamesEachFile` | Number 1000, and what the table holds: the count, the program's path and one line per memory file, with the numbers of what it needs | landed, changed by 7407cee41f |
| `TestMemoryLoadOfOneFile` | A program without a loader is one memory file, with no library and no table | landed |
| `TestMemoryRefusalKinds`, `TestCheckMemoryStartFollowsTheSetting` | The kinds of a host's refusal | landed |
| `TestMemoryStartsRealProgram` | A program starts through `LoadMemory` and `Become` with the library | landed |
| `TestSharedStartNamesNoProgram` | No file of `programbundle` outside its tests holds the word `vpp` | landed |
| `TestLibraryMatchesItsRecord` | The recorded SHA-256 of both sources and both built files | landed |
| `TestSetupWithoutZigSucceeds` | `./le setup` with no zig, and with a failed install of it, reports zig as skipped and does not fail | landed |
| `TestSetupChecksZigArchive` | An archive whose SHA-256 differs from the recorded one is refused by name and not kept. `./le setup check` downloads nothing. A zig on `PATH` of the pinned version is accepted | landed |
| `TestLibraryBuildRefusesOtherZig` | `./le build memory-library update` and `check` with no zig, or with another version, refuse, compile nothing, and name the command that installs the pinned one | landed |
| `TestVPPTagStartsNoVerifyRun` | AC-21, read from `.github/workflows/verify.yml`, beside the other tests of `internal/le/workflowcheck` | landed |
| `TestLibraryImportsOnlyListedSymbols`, `TestLibraryExportsWhatItAnswers` | Names and versions of "The library", and that it exports the calls it answers and no other | landed |
| `TestLibraryAnswersEachCall` | Run by `./le build memory-library check` on Linux, as are the five tests below, and never by the ordinary unit tests: a small C-library program, started from memory with the library, makes each call of the list on a name of the table, on a missing name under `/ze-memory` and on a file outside. `dlerror` is one of the calls | landed, changed by 7407cee41f |
| `TestLibraryOpensNeedsWithTheFile` | AC-24: `dlopen` opens the needed libraries of a file in their order, before the file | 7407cee41f |
| `TestLibraryNamesItsFrames` | `dladdr`, the path of a stack unwinder, and a real crash name the files of the table | landed |
| `TestLibraryPassesOnUnchanged` | The same program with and without the library gets the same result and `errno` outside `/ze-memory` | landed |
| `TestLibraryFoldersInThreads` | Many threads list folders at once, and a 17th open folder gets `EMFILE` | landed |
| `TestLibraryRefusesMissingTable` | No table, a cut table and a foreign version each end the process with a message | landed |
| `TestBundleImportsAreAllClassified` | No file of a bundle imports a call that nobody decided about. Runs where the bundles are in the cache. The build of a bundle makes the same check | landed |
| `TestBuildWithoutVPPLinksNoLibrary` | AC-20: `memlib` is not among the packages of an untagged `ze` | landed |
| `TestFailedCheckWriteIsAFailedStart` | When `start-check` cannot be written, Ze programs nothing in VPP, publishes no ready event, stops that VPP and tries again. The log and the report bus carry `doctor-vpp-process` with the error of the write. The same for the check of a restarted daemon | |
| `TestStartCommandFollowsTheDaemonsChoice` | AC-13: with no `ZE_FOLDER` in its environment, the start command takes the folder of the `path` line, or memory for `/ze-memory`, and refuses any other path. A folder that holds no VPP is a refusal, and never memory | |
| `TestMemoryErrorsHaveTheirCodes` | Each of the six kinds, and an error without a kind, gives the code and the fix of the table under "Transformation Path" | |
| `TestModuleCheckNamesWhatIsMissing` | Plugin, engine and driver answers of real VPP, with one name removed from each | |
| `TestModuleCheckAcceptsRefusedEngine` | An engine with an `init failed` line gives a warning and no refusal | |
| `TestAdoptionKeepsCheckedVPP` | AC-22: a refused engine, an empty log and a changed `startup.conf`, then a new daemon keeps VPP and asks it nothing | |
| `TestAdoptionWithoutResultUsesStoredList` | AC-22: no `start-check`, so the check runs against `start-modules` | |
| `TestAdoptionWithoutListKeepsVPP` | AC-22: with both files absent, with both of another process, with an unreadable `start-modules` and no `start-check`, and with an unreadable `start-check`, the new daemon keeps VPP, asks it nothing, logs the warning and stores "not checked" | |
| `TestUncheckedVPPIsReportedUntilItRestarts` | AC-22: the doctor reports `doctor-vpp-not-checked` for a stored "not checked" of the running process, a second daemon keeps that VPP and warns again, and the report is gone once a new process was checked | |
| `TestStoredCheckOfAnotherProcessIsAbsent` | A `start-check` or `start-modules` with another pidfd inode is not used. A stored refusal stops VPP when its inode is that of the running process, and only then | |
| `TestModuleCheckRefusesUnreadableAnswer` | An empty or cut answer of VPP is a refusal and not "nothing missing", in a check that runs | |
| `TestStartRefusesPluginOutsideBundle` | An enabled plugin the bundle lacks is refused | |
| `TestVPPSourceOrder` | The three cases of "Where VPP comes from" | |
| `TestMemoryRefusalNamesSettingAndCommand` | `EACCES` gives the message of example 3 | |
| `TestPolicyRefusalNamesPolicyAndCommand` | AC-8: a refused executable mapping gives the policy text and the command that shows the denial | |
| `TestMemoryShortNamesNeedAndFix` | `ENOMEM` and `ENOSPC`, from the create and from the write, give the message of example 8, with the fix for a configuration with and without DPDK cards | |
| `TestMemoryFileNames` | The loader's memory file is named `vpp`, the others as in the bundle | |
| `TestStartRefusalReachesReport` | The daemon raises the code and text the start command wrote | |
| `TestFailedBecomeReachesJournal` | A child process with `crashlog` on, whose `execve` is refused, writes the refusal to its real standard error, which is the journal in the unit. For the start from memory and from files | |
| `TestStartRefusalEndsWithItsCause` | The refusal file is gone after VPP passed the check, after a VPP with a stored pass or one that was not checked is adopted, and after VPP is disabled | |
| `TestBundleDoctorReportsMemoryRefusal` | The doctor check, its two memory codes, the missing-module code and the not-checked code | |
| `TestExpectedDigestIsEmbeddedManifest` | A start record of a memory start is adopted | |
| `TestStartupConfFromMemoryNamesTheTablePath` | `path /ze-memory/lib/vpp_plugins` for memory, the folder for files | |
| `TestPackageHoldsNoVPPFile`, `TestPackageUnitPreservesKernelModulePreStep` | `ze.service` of a package has no `ReadWritePaths` and still loads kernel modules as root | |
| `TestStagedUpdateHoldsNoVPPFolder` | Self-update; replaces `TestStagedUpdateWritesVPPFirst` | |
| `TestPackageUpgradeTouchesNoVPPFolder` | The scripts; replaces `TestFailedUpgradeKeepsOldVPPRuntime` | |
| `TestChangedStartupConfEndsTheStart`, `TestOwnStartupConfNeedsItsPathLine`, `TestStartupConfIsPublishedWhole` | AC-28 | 7407cee41f |
| `TestDoctorFollowsTheChoiceOfTheDaemon` | AC-13: the doctor follows the `path` line when its own process has no `ZE_FOLDER` | 7407cee41f |
| `TestDoctorWarnsOnceAboutAClosedRunFolder`, `TestDoctorIgnoresTheRefusalBesideAVPPInUse` | One warning for a user who may not enter `/run/ze-vpp`. A refusal beside an accepted VPP that runs is no finding | 7407cee41f |
| `TestRefusedCommitKeepsTheManagerThatTriesAgain` | AC-7: a commit during a refused boot | 7407cee41f |
| `TestOwnerlessVPPIsAdopted`, `TestVPPThatZeDidNotSpawnIsNotMarkedSpawned` | AC-9, AC-26 | b0369a363d |
| `TestOwnerlessVPPIsEndedBeforeTheStart` | AC-26: the manager ends a VPP of another release and goes on to its start | 7407cee41f, changed by b0369a363d |
| `TestOwnerlessVPPThatStaysStopsTheStart` | AC-26: a VPP of another digest and a silent one, the two that Ze ends. In the "tried again" cases the manager goes on trying, and starts no VPP beside it | 7407cee41f, changed by b0369a363d and 5e5fae5236 |
| `TestOwnerlessVPPOfAnotherReleaseIsReplacedOnce`, `TestRecordedVPPIsFoundWithoutItsSocket`, `TestSilentVPPIsEndedAfterTheLimits`, `TestOldVPPTakesNoTimeFromTheStart`, `TestAdoptedVPPIsSupervisedWithoutSystemd`, `TestCommitEndsTheRecordedVPPWithoutSystemd`, `TestNormalStopEndsTheVPPThatWasNotUsedYet`, `TestUnitThatDoesNotStopIsARefusal`, `TestOldVPPWaitHasOneEnd` | AC-26 | b0369a363d |
| `TestStartLockLivesAcrossExec`, `TestLockHolderIsProvenTwice`, `TestThreadNumberIsNoProcess`, `TestLoadingVPPIsNoSecondStart`, `TestVPPWithoutAReadableRecordIsStillOurs` | AC-26: the start lock, and a VPP without a record | b0369a363d |
| `TestStartLockOfAnotherUserNamesItsFix`, `TestStartCommandMayNotWriteTheLock` | A lock file of another user, as after a start by hand with `sudo`, is a refusal with the command that gives the file to the user of Ze. It never says to delete the file | b0369a363d |
| `TestSlowVPPIsUsed`, `TestFailureOfZeEndsNoVPP`, `TestOneFailureOfZeEndsNoVPP`, `TestAbsentSocketIsNamed`, `TestSilentVPPLogNamesTheSocket` | AC-26, R-16: what counts as no answer | b0369a363d |
| `TestStartupCLIRunsOnceInAVPP`, `TestStartupCLIIsNotRunInAnUncheckedVPP`, `TestStartupCLIThatFailedRunsNoMoreInThatVPP`, `TestStartupCLINeedsItsMark`, `TestFailedStartupCLIIsNotStored` | AC-22: `startup-cli-file` runs once in each VPP process | b0369a363d |
| `TestOwnerlessVPPWithoutListIsKept` | AC-22 without systemd: neither the list nor the result is there | 5e5fae5236 |
| `TestVPPPrintsIntoAFile`, `TestRefusedRmemMaxWriteSaysWhatToDo` | AC-14 | b0369a363d |
| `TestVPPOutputIsCutWhileVPPWrites`, `TestOutputOfAnAdoptedVPPIsLimited`, `TestOutputThatCannotBeCutIsReportedOnce` | AC-14: the limit of `vpp-output`, for a VPP that Ze started and for an adopted one. A file that Ze cannot cut is one warning | baab3fdd1d |
| `TestSilentVPPLogNamesTheLockHolder` | AC-26: the warning before Ze ends a silent VPP without a record names the process that holds the start lock | baab3fdd1d |
| `TestAdoptedVPPWithoutTheFirewallPluginIsReplaced`, `TestFirewallNeedsItsPlugins` | AC-30: with systemd and without, for each of the three plugins. The old VPP has ended, with nothing programmed in it, before the new one starts | b0369a363d |
| `TestCommitIsRefusedBesideAVPPOutsideItsUnit`, `TestOutsideUnitFixEndsThatVPP`, `TestCommitStopsTheVPPThatFollowsACrash` | AC-27 | b0369a363d |
| `TestAdoptedVPPMayLackAPlugin`, `TestAdoptedVPPWithoutLCPGetsNoLCPCommand`, `TestLCPIsOffBeforeOthersUseTheVPP`, `TestNoAnswerIsNoAbsentPlugin`, `TestLiveCommitSkipsAnAbsentPlugin`, `TestAbsentPluginWarningEndsWithTheRestart`, `TestStartupFeatureKeepsWhoNeedsIt` | AC-30 | b0369a363d |
| `TestOnlyAStartAsksTheHostForMemory` | AC-25: a VPP that runs is adopted on a host that would refuse a start now | 7407cee41f |
| `TestCommitStopsTheVPPInItsUnit`, `TestRefusedCommitRestoresTheVPPOfBefore`, `TestDaemonRestartKeepsTheVPPInItsUnit`, `TestCommitStopsTheVPPOfTheReleaseBefore` | AC-27 | 7407cee41f |
| `TestStartWaitsForASlowLoad`, `TestLostConnectionIsNoMissingModule` | AC-29 | 7407cee41f |

Tests of deleted behavior go with it. `ze-test-judge` judges each one that is removed or changed.

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Size of a bundle file | the manifest's size | exact size | one byte less | one byte more |
| Open folders of the table | 0-16 | 16 | N/A | 17 |
| Libraries that one file needs | 0-64 | 64 | N/A | 65 |
| Number of a memory file, in the load alone | 3-999 | 999 | 2 | 1000 |
| `vm.memfd_noexec` | 0-2 | 1 | N/A | 2 |

### Functional Tests

The drivers of the first five landed with phase 3 (`internal/test/fixture/register_vpp_memory.go`). Their `.ci` files landed in `0e1e6273cc`, which also removed `test/vpp/bundle-unpack.ci`. Each passed 80 of 80 runs under load.

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `bundle-memory-start` | `test/vpp/bundle-memory-start.ci` | VPP stub starts from the binary, connects, and no folder appears. Replaces `bundle-unpack.ci` | 0e1e6273cc |
| `bundle-memory-damaged` | `test/vpp/bundle-memory-damaged.ci` | An altered archive: VPP stays down, `ze` runs, the doctor names the file | 0e1e6273cc |
| `bundle-memory-forbidden` | `test/vpp/bundle-memory-forbidden.ci` | AC-7, in a pid namespace of its own, because the setting belongs to it | 0e1e6273cc |
| `bundle-memory-short` | `test/vpp/bundle-memory-short.ci` | AC-18: `ze vpp bundle exec` runs under the helper of `internal/test/failsyscall`, which answers `ENOMEM`. Then `ze doctor` reports it | 0e1e6273cc |
| `bundle-module-missing` | `test/vpp/bundle-module-missing.ci` | AC-16 with the VPP stub, which leaves `native` out of its answer: VPP is not used and is stopped, `ze` runs, the doctor names the engine | 0e1e6273cc |
| `bundle-start`, `bundle-damaged`, `bundle-mismatch`, `bundle-missing` | `test/vpp/*.ci` | `ZE_FOLDER` and no bundle, unchanged questions | |

### Proofs with real VPP
| Run | Proves |
|-----|--------|
| `./le test deployment vpp-direct-start` (new), on the Linux server `claude` | AC-1, AC-2, AC-4, AC-7 in a pid namespace of its own, AC-9 to AC-12, AC-13 with `ZE_FOLDER` for `ze.service` alone, AC-16, AC-19, AC-22 with both files removed, AC-23, and AC-24 with the Linux control plane on. It needs `strace`. What phase 3 landed of it reads a VPP that already runs in its unit: its program, its mapped files, its rights, the release folder, and its crypto engines. The rest is phase 4 |
| `./le test deployment vpp scenario ipsec-wireguard-vpp-memory` and `vpp-memory-without-readlink` (exist), containers without systemd, amd64 | Parts of AC-1 and AC-2. Proven with VPP v26.06 from memory: the crypto engines in use are the fast ones, 5 of 5 echoes cross an IPsec tunnel both ways, and a VPP without its engines is refused. Not proven yet: WireGuard, and that VPP forwards on after `ze` is killed |
| `./le test qemu vpp-unit guest debian` (exists), amd64 | AC-3 only, with the emulated IOMMU and card the guest has today |
| `./le test qemu vpp-bundle` (exists) | AC-13 on the appliance, and the check after the start for a VPP from files |
| `./le test deployment vpp-bundle` (exists), one container image, on the server | AC-14. AC-9 and AC-26 without systemd: `ze` is killed and started again, and VPP keeps its PID. AC-30 in the same run, with a VXLAN tunnel and then a firewall added to the configuration while `ze` is down: VPP keeps its PID for the first, and is replaced for the second |

The server is shared, so its run holds the machine alone (`./le coord host`, `exclusive`). Its folders, release names, network namespaces and units are named for the test. Some paths of a package are fixed: `/usr/bin/ze`, `/usr/lib/ze`, `ze.service`, `ze-vpp@.service` and `/run/ze-vpp`. When one of them exists before the run, the run refuses and changes nothing. It removes all that it made afterwards, also after a failure, and checks that nothing is left.

## Subsystems changed
- `internal/core/programbundle` - bundle files into sealed memory files, the table, the loader command for them, and the interception library with its source and built files; the `runtime` folder layout goes
- `internal/component/vpp` - where VPP comes from, the start command, the check after the start, doctor; unpacking, repair and removal go
- `internal/le/build` - the new action that builds and checks the library
- `internal/le/setup` - zig, at one pinned version, as an optional tool that never fails the setup
- `internal/component/config/system` - self-update stops unpacking VPP
- `internal/component/cmd/show` - `vpp-on-disk` goes
- `internal/plugins/local` - `vpp-on-disk` and the purge of unpacked folders go
- `internal/plugins/firewall/vpp` - its three VPP plugins are registered as plugins that VPP must not run without
- `internal/plugins/systemd` - the writable VPP folder of `ze.service` goes
- `internal/le/build/release` - the package scripts and the package unit lose the VPP folder
- `internal/le/test/qemu` - the existing guest proofs start VPP from `ze`
- `.github/workflows` - a `vpp-` tag no longer starts `verify`, and `evidence-nightly` installs zig and checks the library

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No setting: the start is detected (ruling of 2026-12-28) |
| YANG validation constraints | N-A | No leaf |
| YANG custom validators | N-A | No leaf |
| CLI commands/flags | Yes | `internal/component/vpp/startcommand.go`, `internal/component/vpp/register_cmd.go`: `unpack` goes |
| CLI grammar (keyword before value) | Yes | No `ze` command is added. `./le build memory-library` has the actions `update` and `check`, which take no value |
| Editor autocomplete | N-A | No leaf |
| Functional test for new RPC/API | Yes | `test/vpp/bundle-memory-start.ci` and its four siblings |
| Pipe completeness | N-A | `show version list` keeps its renderer |
| Env var registration | Yes | Private test keys, only in a test build: one that hides one module (AC-16), and the two that name another embedded VPP and another run folder, which a shipped `ze` no longer reads. They are built as `internal/component/vpp/systemd_test_override_zetest.go` does. The names go through the table, not the environment |
| Doctor check for runtime dependencies | Yes | Executable memory files: `vppBundleDoctorCheck`, code in `internal/component/vpp/register_doctor_codes.go` |
| Doctor code per problem class | Yes | `doctor-vpp-memory-refused` (setting, policy, kernel, or an error without a kind), `doctor-vpp-bundle-mismatch` (a wrong bundle in a folder, or a `ze` whose VPP lacks a file: its text explains both), `doctor-vpp-process` (exists: also a `start-check` that cannot be written, a `startup.conf` that changed or lacks its `path` line, a connection lost during the check, a VPP of an earlier `ze` that has to be ended and cannot be, or whose start record cannot be read, and a start lock that Ze may not write), `doctor-vpp-outside-unit` (exists: its fix changes, and it is also the reason of a refused commit), `doctor-vpp-memory-short` (no memory for VPP's files), `doctor-vpp-module-missing` (VPP did not load what Ze gave it, and, as a warning, an adopted VPP that was not given an enabled plugin: its text explains both), `doctor-vpp-not-checked` (a warning: Ze adopted a running VPP and cannot tell what it was given), `doctor-vpp-bundle-damaged` (altered `ze`), `doctor-vpp-bundle-missing` (no VPP). Post-config phase |
| Prometheus counters/metrics | No | No new running state |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

Discovery: `ai/INDEX.md` gets a row for the direct start that names the design page and `ze vpp bundle exec`. The check after the start and AC-2 with its failing run keep the empty engine list from returning. The record of the library keeps its source and its built files together.

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/installation.md`, `features/self-update.md`, `features/vpp-failure-lifecycle.md` |
| 2 | Config syntax changed? | No | - |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-catalogue.md` |
| 4 | API/RPC added/changed? | Yes | The same page: one field of `show version list` goes |
| 5 | Plugin added/changed? | No | - |
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md`, `docs/guide/ze-install.md`, `docs/guide/self-update.md` |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior implemented, changed, or newly proven? | No | - |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/qemu-integration.md`: `vpp-unit` starts VPP from `ze`. `docs/architecture/le-tooling.md`: the server proof |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | No comparison page names the unpacking (searched) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/vpp-direct-start.md`, `docs/research/vpp-deployment-reference.md`, `docs/architecture/cli/plugin-modes.md`, `docs/architecture/appliance/self-update.md`, `docs/architecture/appliance/release-build.md` (the committed library and its check), `docs/architecture/le-tooling.md` (the new action), `docs/guide/developer-setup.md` (the page of `./le setup`: zig, its one version, and who needs it; corrected in phase 2), `internal/core/README.md`, `ai/digests/vpp-dataplane.md`, `ai/INDEX.md`. In phase 4, `docs/architecture/vpp-direct-start.md` once more, and `docs/architecture/firewall/fw-6-firewall-vpp.md`, "The VPP plugins the firewall loads": both landed in `b0369a363d` |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | No | - |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | - |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | The pages of rows 6 and 12 name deleted functions; phase 3 corrects them |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/architecture/doctor-and-health-checks.md`, rows `vpp-bundle` and `vpp-unit`, whose fix changes |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/installation.md`, `features/self-update.md` | They describe the unpacked folder and the staged unpacking | 3 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/vpp.md`, `docs/guide/ze-install.md`, `docs/guide/self-update.md`, `docs/guide/command-catalogue.md` | Unpacking and repair, `vpp-on-disk`, the package's 30 second wait. Missing in the VPP guide: on which hosts the start was proven, and how to report a host where it fails; how much memory VPP's files hold, the three refusals (memory forbidden, memory short, a module that did not load), the warning for a VPP that was not checked, that VPP's own CLI command `restart` closes its sockets and starts nothing (today too), so that VPP is restarted through its unit, that `show plugins` prints a path under `/ze-memory`, which is no folder of the host, core files, that `/memfd:vpp (deleted)` is how Linux names a file that was never on a drive, and that a security tool which watches for programs started from memory must allow Ze | 3 |
| User documentation, for the adoption | `docs/guide/vpp.md` | Landed in `b0369a363d`. Four statements became wrong. "Ze does not use a VPP that lacks a plugin the config needs, and `ze doctor` names the plugin and the feature": an adopted VPP stays in use, with a warning, unless the firewall needs the plugin. "When `ze` died and left its VPP running there, the next `ze` ends that VPP before it starts its own": it adopts it. Turning `vpp` off with a VPP outside its unit: the commit is refused. "Restart fix" for `doctor-vpp-outside-unit`: another command. Missing: that a starting `ze` ends its VPP when it does not answer within the two recovery limits; that it replaces a VPP that lacks a plugin of the firewall, which stops the traffic until the new one is ready; and that `startup-cli-file` runs once in each VPP process | 4 |
| User documentation, for the codes | `docs/guide/health-checks.md` | `doctor-vpp-module-missing` has a second meaning, a warning | 4 |
| Feature declaration, for the adoption | `features/vpp-failure-lifecycle.md`, and its row in `docs/features.md` | They describe the adoption and the outside-unit VPP of a host with systemd | 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: `rg -i` for `unpack` beside `vpp`, and for `vpp/runtime`, over `website` without `blog/` and `changes/` | - | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: the same search | - | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `install.md`, `self-update.md`, `vpp.md`, `health-checks.md` | They follow the guides | wiki sync |

## Design presentation

### What changes

On a Linux host, VPP runs straight from the `ze` program. Ze copies the parts it needs into memory, checks them against the hashes in `ze`, and starts VPP from there. Nothing is written to the drive, and the start needs no root. There is no folder to repair, to remove or to run out of space.

VPP is not changed. It still looks for its plugins in folders, so something must answer "what is in this folder?" from memory. That is what Thomas calls the wrapper, and it has two halves:

| Half | What it is | Where it runs |
|------|------------|---------------|
| The start command | `ze vpp bundle exec`. It fills the memory files, checks them, and becomes VPP | In the process that turns into VPP. Nothing of `ze` stays behind |
| The interception library | A small C library, embedded in `ze` and loaded from a memory file too. It answers VPP's questions about files | Inside VPP, because a library call can only be answered inside the process that makes it |

Another daemon that Ze carries can start the same way: the shared code and the library name no program. Ze adds no second user now.

One program is on the disk, `ze`, and two services run it: `ze.service` runs the router, and `ze-vpp@<release>.service` runs `ze vpp bundle exec`. The card helper stays a small script of its own that root owns, because root runs it, and user `ze` may change the `ze` file of a `/usr/local` install.

| Step | Who | What |
|------|-----|------|
| 1 | `ze` daemon | Writes `/run/ze-vpp/startup.conf`, starts `ze-vpp@26.53.41.service` |
| 2 | `ze vpp bundle exec` in that unit | Copies VPP and the library into sealed memory, checks each file, writes the table of names |
| 3 | The same process | Becomes VPP, with the library loaded first |
| 4 | The library, inside VPP | Answers "what is in `/ze-memory/lib/vpp_plugins`?" from the table. Every other question goes to Linux unchanged |
| 5 | `ze` daemon | Connects to VPP, asks which plugins, crypto engines and drivers it loaded, and uses VPP only when none is missing |

The operator writes nothing new: `vpp { enabled true; }`.

```text
ze (one file on the drive)
 |-- ze.service                 the router
 |     5. asks VPP what it loaded, then uses it
 |                 ^
 |                 | API socket
 |                 v
 `-- ze-vpp@26.53.41.service    ze vpp bundle exec, which becomes VPP
       memory files:  loader, vpp, libraries, plugins, engines, drivers
                      interception library  <-- table: name -> memory file
```

### Before and after

1. The release folder, with VPP running.

| Before | After |
|--------|-------|
| `/usr/lib/ze/26.53.41/ze` and `/usr/lib/ze/26.53.41/vpp/runtime/...`, 84 MB, owned by `ze` | `/usr/lib/ze/26.53.41/ze` alone, owned by root |

2. Memory held while VPP runs, for VPP's own files.

| Before | After |
|--------|-------|
| File cache, which Linux can drop and read again | About 79 MB on amd64 and 65 MB on arm64 with DPDK; 54 and 47 MB without |

3. A host with `vm.memfd_noexec` at 2, on commit, in the log and in `ze doctor`.

| Before | After |
|--------|-------|
| VPP starts from the folder | `error: VPP cannot start: this host does not let programs run from memory` / `vm.memfd_noexec is 2, and Ze runs VPP from memory, not from a folder` / `fix: sudo sysctl -w vm.memfd_noexec=1` |

`ze show diagnostic doctor-vpp-memory-refused` also says how to keep the setting after a reboot.

4. `ze doctor`, when VPP is configured and was never started.

| Before | After |
|--------|-------|
| A warning: "VPP runtime bundle is not yet unpacked into the Ze folder" | Nothing to report |

5. `show version list`.

| Before | After |
|--------|-------|
| `release latest selected daemon-running owner path vpp-bundle vpp-on-disk` | `release latest selected daemon-running owner path vpp-bundle` |

6. `ze vpp bundle unpack`.

| Before | After |
|--------|-------|
| Unpacks VPP and prints the folder | `error: unknown vpp bundle action "unpack"` / `only 'exec' and 'info' are supported under 'ze vpp bundle'` / `fix: ze vpp bundle info` |

7. A package upgrade while VPP runs.

| Before | After |
|--------|-------|
| The package waits up to 30 seconds for the new VPP before it deletes the old folder, and the upgrade fails if VPP does not start | The package waits for nothing and deletes nothing of VPP. `ze doctor` reports a VPP that did not start |

8. A host with no memory left for VPP's files, on amd64 with DPDK on and no DPDK card configured, in the log and in `ze doctor`.

| Before | After |
|--------|-------|
| VPP starts from the folder, or fails later in VPP's own words | `error: VPP cannot start: the host has no memory left for VPP's files` / `They need up to 79 MB. Free memory, or stop loading DPDK, which no configured card uses: that saves 25 MB` / `fix: set vpp plugins dpdk false` |

With a DPDK card configured, the second line says to free memory or to raise the limit of the service, and the fix is the command that shows that limit: `systemctl show --property=MemoryMax ze-vpp@26.53.41.service`.

9. The running program, in `/proc/<pid>/exe`.

| Before | After |
|--------|-------|
| `/usr/lib/ze/26.53.41/vpp/runtime/lib/ld-linux-x86-64.so.2` | `/memfd:vpp (deleted)` |

10. VPP runs and answers, but one crypto engine did not load, in the log and in `ze doctor`.

| Before | After |
|--------|-------|
| Nothing. VPP is used, and IPsec or WireGuard may have nothing to encrypt with | `error: VPP is not used: its crypto engine native did not load` / `Ze gave VPP 3 crypto engines, and VPP lists only ipsecmb and openssl` / `fix: ze show diagnostic doctor-vpp-module-missing` |

`ze show diagnostic doctor-vpp-module-missing` says that this is a defect of the Ze release, how to go back to the previous one, and where VPP's own log is.

11. `ze` restarts while VPP runs, and the record of what VPP was given is gone or cannot be read, in the log and in `ze doctor`.

| Before | After |
|--------|-------|
| Nothing. VPP is used | VPP is used and runs on. `warning: VPP was not checked: Ze cannot tell which plugins, crypto engines and drivers it was given` / `Ze keeps this VPP, because it may be forwarding. A restart of VPP checks it, and stops its traffic until VPP is back` / `fix: sudo systemctl restart ze-vpp@26.53.41.service` |

Without systemd the fix is `ze request restart`. It ends VPP with `ze`, and whoever started `ze` starts it again.

12. A commit changes a setting that VPP reads at its start, on a host with systemd: `set vpp plugins dpdk false`, then `commit`. "Before" is before `7407cee41f`.

| Before | After |
|--------|-------|
| The commit succeeds. VPP (PID 4711) runs on with the old setting, and nothing says so | The commit stops `ze-vpp@26.53.41.service`, waits for its end and starts VPP with the new setting, as another process. Traffic through VPP stops until it is back. When the new VPP is refused, the commit fails and VPP comes back with the setting of before |

13. `ze` is killed on a host without systemd and comes back. Its VPP (PID 4711) ran on.

| Before | After |
|--------|-------|
| Ze ends PID 4711 and starts VPP again, which stops the traffic. Before `7407cee41f` it started a second VPP beside the first | Ze uses PID 4711 and the packets keep flowing |

When PID 4711 does not answer, nobody has to do anything. In the log:

| Before | After |
|--------|-------|
| With a socket that is gone, Ze starts a second VPP beside PID 4711. With systemd, Ze tries again without end and leaves PID 4711 running | `warning: the VPP that an earlier ze started (process 4711) did not answer on /run/ze-vpp/api.sock within 30 seconds` / `Ze ends it and starts VPP again, as it does with a running VPP that stops answering. Traffic through VPP stops until it is back` / `to follow it: ze show vpp` |

Only when Ze cannot end that process, in the log and in `ze doctor`:

| Before | After |
|--------|-------|
| `error: VPP cannot start: Ze cannot stop the VPP that an earlier ze left running`, with no process number and no command that ends it | `error: VPP cannot start: Ze cannot end the VPP that an earlier ze left running (process 4711)` / `Linux refused the signal: operation not permitted. Ze starts no second VPP beside it, and goes on trying` / `fix: sudo kill -KILL 4711` |

After that command Ze starts VPP by itself.

14. The commit of example 12, while Ze's VPP (PID 4711) runs outside every `ze-vpp@` unit.

| Before | After |
|--------|-------|
| The commit succeeds, and PID 4711 runs on with the old setting. `ze doctor` says `fix: sudo systemctl restart ze-vpp@26.53.41.service`, which leaves PID 4711 running | `error: VPP cannot take this commit: it runs outside ze-vpp@26.53.41.service` / `VPP reads these settings only when it starts, and Ze does not end a VPP that no unit holds (process 4711). Nothing was changed. Run the command, which stops the traffic until VPP is back, and commit again` / `fix: sudo kill 4711 && tail --pid=4711 -f /dev/null && sudo systemctl start ze-vpp@26.53.41.service` |

The second part of that command waits until the process is gone. `doctor-vpp-outside-unit` prints the same command.

15. `ze` comes back to a VPP (PID 4711) that was started before the firewall was configured. In the log:

| Before | After |
|--------|-------|
| `error: VPP plugin acl_plugin.so, needed by firewall-acl, does not provide its required binary APIs`. Ze does not use VPP, and tries again without end | `warning: the VPP that an earlier ze started (process 4711) runs without acl_plugin.so, which the firewall needs` / `VPP loads a plugin only when it starts, and Ze does not run VPP without this one. Ze ends this VPP and starts it again with the plugin. Traffic through VPP stops until it is back` / `to follow it: ze show vpp` |

For a plugin that the firewall does not need, in the log and in `ze doctor`:

| Before | After |
|--------|-------|
| The same error, with `vxlan_plugin.so` and `vxlan-tunnel` | VPP is used and runs on. `warning: VPP runs without vxlan_plugin.so, which the configuration enables` / `VPP loads a plugin only when it starts, and this VPP was started before. The setting takes effect at the next restart of VPP, which stops its traffic until VPP is back` / `fix: sudo systemctl restart ze-vpp@26.53.41.service` |

Without systemd the fix is `ze request restart`, as in example 11.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A patch to VPP that takes the path of each plugin from `startup.conf` | Thomas chose the wrapper: "if it can work with an unmodified VPP why did you do it that way?", then "that way we can use it with other daemons" and "yes it would allow us to start other daemons with virtual FS unmodified". The patch would fail loudly when VPP changes, and the check after the start replaces that. It would also need new bundles, a new publication and a new pin |
| The interception as a `ze` process of its own, which answers VPP's system calls from outside through seccomp user notification | Built and measured on 31 December 2026: real VPP started with its crypto engines, all in Go, with no C and no library. `ze` answered 114 of its 146 file calls, and the CLI answered after 623 ms. It could also serve a daemon that does not use the C library. But the process must stay for as long as VPP runs (175 MB in that rough test). When it was killed VPP forwarded on, and every later `open` failed with `ENOSYS`, because Linux never removes the filter. Shown both, with the library recommended, Thomas said "lgtm" to the library |
| Give the names to the library in an environment variable, as the side test did | It passes to every program VPP starts and shows in `/proc/<pid>/environ`. A sealed memory file does neither |
| Publish the built library beside the bundle, with a pin of its own | A second pin, a second publication and a second download, for two files of about 20 KB. Committed files need none of them |
| Compile the library with GCC in a pinned container | It needs Docker, and one compiler for each architecture. `zig cc` builds both files on any host, and Thomas chose it |
| Build the library inside the VPP bundle | The bundle key would change, so the published bundles and their pin would no longer be valid. The library would also belong to VPP, and it must not |
| A folder of links to the memory files | User `ze` can change a link after the check, so what was checked is not what runs. It also leaves a folder to clean up |
| Load every plugin | Simpler by one step and 7 MB larger with DPDK. A plugin missing from the bundle would stay unnoticed |
| Unpack where memory files are forbidden | Two ways to start VPP, and all the deleted code stays for hosts that chose the restriction |
| Mount an image from the binary | Thomas refused it |

### Documents departed from

These three rows were presented as departures on 31 December 2026 and corrected by `271c7d60b2`. The design now agrees with them as they stand.

`docs/research/vpp-deployment-reference.md`, Design decisions, the two rows of 2026-12-24 that unpack VPP:

| | Text |
|---|------|
| Before | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files, so one file is deployed. Ze writes VPP to disk, as the user it runs as, only when the configuration uses VPP, and checks the hashes." and "unpacks it into `<prefix>/lib/ze/<release>/vpp` as user `ze` only when VPP is configured" |
| After | On a Linux server the `ze` program carries Ze's VPP and the hashes of its files, so one file is deployed. Ze starts VPP from those bytes, in memory, and writes no VPP file to disk. It checks the hashes at every start. The appliance and `ZE_FOLDER` keep VPP as files |

`docs/architecture/cli/plugin-modes.md`, Design decisions, the row of 2026-11-28 on the install layout:

| | Text |
|---|------|
| Before | "The real ze program lives inside the Ze folder of its version, with its VPP beside it" and "/usr/lib/ze/<release>/ze with /usr/lib/ze/<release>/vpp/ beside it" |
| After | The real ze program lives inside the Ze folder of its version, with its VPP inside the program. The layout and the launcher are unchanged |

His words of 2026-12-31 settle both ("the idea would be to not have to unpack it for some usages", "I want you to try to pass it through directly"). His record names the decision of 2026-12-24. The row of 2026-11-28 follows from it and was not put to him.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | A host that forbids programs in memory (`vm.memfd_noexec` at 2, or a security policy) | (a) Ze refuses, names the setting and the command, and unpacks nothing; (b) Ze unpacks there as today | (a), 2026-12-31. Shown the design with the refusal, he answered: "that's good and what I wanted". Its cost: VPP does not start on such a host until its administrator allows it, and today it does |
| C-2 | A package upgrade while VPP runs (example 7) | (a) The package no longer waits for the new VPP, because the wait only protected the old folder; (b) keep the wait as a check, so a VPP that does not start fails the upgrade | (a), 2026-12-31. Asked with the design whether to go ahead and drop the 30 second wait, he gave the same answer |
| C-3 | How many programs and services | (a) One program on the disk, `ze`, and two services that run it; (b) a second program, `ze-vpp`, beside `ze` | (a), 2026-12-31. In his words: "I want ONE ze not two"; "you can have two services but one binary, you can not have ze-vpp and ze on the disk you have only ze". The main session's reading: the card helper script stays, because root runs it and it cannot live in a file that user `ze` may change |
| C-4 | How VPP finds files that exist only in memory | (a) A wrapper: a library embedded in `ze`, loaded from memory into VPP, which is not patched; (b) a patch to VPP; (c) a `ze` process that answers from outside | (a), 2026-12-31. In his words: "I would have probably tried to write an LD_PRELOAD wrapper intercepting the calls to the file myself"; "if it can work with an unmodified VPP why did you do it that way?"; "that way we can use it with other daemons"; "yes it would allow us to start other daemons with virtual FS unmodified"; "the wrapper can be another ze ... command correct?"; "I want the interceptor to be ze". Told that the interceptor is a library: "what would stop you to have this library in the binary open it and use the fd trick for the ld file again?". Shown (a) beside (c), with (a) recommended: "lgtm" |
| C-5 | Who needs a C compiler, and which | (a) Only a person who compiles the library or VPP, and the library is compiled with `zig cc`; (b) the same, with a compiler in a container; (c) every build of `ze` | (a), 2026-12-31. In his words: "as we require a C compiler for vpp, requiring it for the feature which allows this trick is fine but if we do not compile with VPP no C compiler should be required - right?", which the main session confirmed to him. On the compiler: "can we use/require zig-cc to have cross compilation and not require a container ?"; "zig cc would be used to compile everything - so no need to install another C compiler - we only use one"; "zig-cc provide libc and target". Building VPP itself with zig is a separate experiment, not in this spec. So a `ze` without VPP needs no C compiler and holds no library, and a `ze` with the ready-built VPP gets the library ready-built too |
| C-6 | How much proof the first version needs | (a) The Linux server `claude`; (b) also a RHEL-family guest with SELinux, an arm64 guest with systemd and a second distribution | (a), 2026-12-31. In his words: "if it works on the Claude server, we will accept that it work and users will have to report the issue for other OS if required". What that leaves out is under Known Limitations. The main session's reading: AC-3 reuses the guest with an emulated card that the tree has, and arm64 stays a build target |

No choice is open.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the five wiring tests, drafted outside `test/`, and the stub bundle they need. These tests keep today's VPP stub, a script with no loader, so they need no C compiler. The bundle of such a stub becomes one memory file, with no library and no table, so these tests prove the path through Ze and not the library. The program that exercises the library is in C: `./le build memory-library check` compiles and runs it from phase 2 on
   - Tests: the Wiring Test table
   - Verify: each one fails because VPP starts from a folder or because the doctor says nothing
   - State: landed on 1 January 2027 (`0e1e6273cc`), with the drivers in phase 3
2. **Phase: The library (LANDED 2026-12-31: `3a1f509b85`, `79814ff29e` for crash reports, `d96199e128` for AC-21)** -- the pinned zig in `./le setup`, the C source, `./le build memory-library`, the two built files with their record, and the embedding. A commit of its own: nothing uses it yet. Search the v26.06 source for each other use of VPP's own path (A-6). The `verify` workflow stops starting on `vpp-` tags (AC-21), in a commit of its own
   - Tests: the `TestLibrary` tests, `TestSetupWithoutZigSucceeds`, `TestBundleImportsAreAllClassified`, `TestVPPTagStartsNoVerifyRun`, AC-17
   - Verify: with one call taken out of the source, the test of that call fails. A build on macOS and one on Linux give the same bytes (A-1)
3. **Phase: The start and the deletions (LANDED 2027-01-01)** -- in two halves.
   - **The shared half (`320fcfe140`)**: the memory load, the table and `Become` in `internal/core/programbundle`.
   - **VPP's half, the switch (`c66dde080a`, and `271c7d60b2` for the decision rows)**: one commit, because a part of it alone leaves VPP with no start or with two.
   - **What a systemd guest and an independent review found afterwards (`7407cee41f`)**: AC-24 to AC-29, and the additions to AC-7 and AC-13. AC-26 landed there in another form, which ended a VPP that was alive and forwarding. Phase 4 changed it.

   For the switch, delete first, then write (`ai/rules/no-layering.md`): "What is deleted", then the source function, the `path` line as the daemon's choice, the call of the memory load with its error table, the start command, the child start, the check after the start, the doctor. The shared VPP stub of `test/vpp` and of the reload test learns to answer the three `show` commands, or the check refuses it in every VPP test. Move every lab and proof that the census names from `vpp/runtime` to `vpp` in the same commit, because `FindIn` no longer looks in the first. Other sessions edit these labs, so agree with them first (`./le coord`). The unit tests that hold `vpp/runtime` change in this commit too, as the table below says. Correct every page of the Public Pages table and rows 12, 16 and 17
   - Tests: the Unit Tests and Functional Tests tables, and the table "Unit tests that hold `vpp/runtime`"
   - Verify: each new test fails before its code; the wiring tests pass; the search of the census finds no reader of the folder
4. **Phase: The adoption, then the server proof (RUNNING)** -- the code of "When a ze finds its VPP running", "An adopted VPP that lacks a plugin" and the refusal beside a VPP outside its unit is landed (`b0369a363d`), with the pages that changed in it. Still owed are the pages of this phase that the Public Pages table does not mark as landed. Then complete `./le test deployment vpp-direct-start` and run it on the server `claude`. The existing `vpp-unit` guests install `ze` alone, and the Debian one runs for AC-3
   - Tests: the unit tests of AC-22, AC-26, AC-27 and AC-30, and the table "Proofs with real VPP"
   - Verify: each of those unit tests fails without its code. AC-2 fails when the library does not answer `readlink`. The trace of AC-19 is searched, and a path under `/ze-memory` put into it on purpose is found
5. **Phase: The neighbours** -- move the guest scenarios of `spec-vpp-failure-lifecycle` and the container proof to the new start. That spec is closed, so its guests run here. The server proves adoption, restart and crash
   - Tests: AC-9, AC-10, AC-14, and AC-26 and AC-30 with real VPP in the container without systemd
   - Verify: green, with no unpack step left in any test

Unit tests that hold `vpp/runtime`, all for phase 3. Found on 31 December 2026 by a search of the `_test.go` files of `internal`, `cmd` and `test` for `vpp/runtime`, for the joined `"vpp", "runtime"`, and for the constant `RuntimeSubdir`. Run it again when the phase starts:

| Test | File | What phase 3 does |
|------|------|-------------------|
| `TestVersionDeleteRemovesBundle` | `internal/core/installlayout/launcher_test.go` | Moves to `vpp`: the launcher still removes a whole release folder |
| `TestVersionListNamesBundle`, `TestVersionDeleteRemovesBundle` | `internal/plugins/local/versions_test.go` | The first loses `vpp-on-disk` and its folder. The second moves to `vpp`: removing a release still removes its whole folder and no other |
| `TestUninstallAllRemovesVPPSetupAndReturnsCards` | `internal/plugins/local/native_test.go` | Loses the folder and the assertion that it is gone, because `removeVersionVPPRuntimes` goes. The order of the service calls and the purge stay proven |
| `TestPackageHoldsNoVPPFile` | `internal/le/build/release/packages_test.go` | Moves to `vpp`: a package with a VPP file is still refused |
| `TestStartupConfNamesBundlePluginDirectory` | `internal/component/vpp/managed_startup_test.go` | Moves to `vpp`: the case of VPP from files |
| `TestPackageUpgradeRemovesOldRuntime`, `TestFailedUpgradeKeepsOldVPPRuntime`, through `seedVPPPackageSandbox` | `internal/le/build/release/scripts_test.go` | Their upgrade steps go with the scripts' work on that folder, and `TestPackageUpgradeTouchesNoVPPFolder` replaces them. What the first proves of a removal stays: the VPP unit is stopped, the card helper runs, VPP's run and log folders go, and `/etc/ze` is kept |
| `TestStagedUpdateWritesVPPFirst` | `internal/component/config/system/selfupdate_archive_test.go` | Goes. `TestStagedUpdateHoldsNoVPPFolder` replaces it |
| `TestChownTreeAllowsBundleSymlinksAndRefusesEscapes`, which `c66dde080a` replaced by `TestChownTreeRefusesEverySymlink` | `internal/plugins/systemd/vppunit_test.go` | The new test calls `chownTree` and no longer `checkSafeBundleSymlink`, which went. It proves that every link is refused, those inside `vpp` included, and that a Ze home without a link is accepted |
| `TestLeavingVPPRemovesItsFiles`, `TestUnpackCommandExtractsEmbeddedBundle`, `TestUnpackLeavesNothingLocked`, through `RuntimeSubdir` | `internal/component/vpp/bundle_test.go`, `internal/component/vpp/startcommand_test.go`, `internal/component/vpp/unpack_integration_linux_test.go` | Go with the unpacking, the removal and `ze vpp bundle unpack` |
| `TestRegistryFindsRegisteredProgram`, through `RuntimeSubdir` | `internal/core/programbundle/registry_test.go` | Expects `<name>` as the only place |

The tests of `UnpackFile` in `internal/core/programbundle/unpack_test.go` stay with it, and name no VPP folder.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | The hash is read back from the sealed file, never from the bytes that were written to it |
| Correctness | Each refusal comes before the start record is written, except one by `Become` itself, which is printed to the `os.Stderr` taken again after the flush |
| Correctness | Nothing is programmed in VPP before `start-check` is stored, and a failed write is a failed start |
| Correctness | The start command takes the choice between memory and files from the `path` line, and never from its own environment when the line is there |
| Correctness | Every refusal of the start command reaches the daemon and the doctor through `/run/ze-vpp/start-refusal` |
| Correctness | The check after the start runs before anything is programmed in VPP, and an answer of VPP that it cannot read is a refusal |
| Correctness | Because of the check, a restarted daemon stops a running VPP only for a stored refusal with the pidfd inode of that process |
| Correctness | Only the commit path stops a VPP in its unit for other settings. No stop, restart or adoption of the daemon does |
| Correctness | A starting `ze` ends a VPP with its own digest in three cases alone, with systemd or without: a stored refusal, which the check that this `ze` runs itself stores too, no answer within `alive-time` and `verify-time`, and an absent plugin of the firewall. A VPP that only the start lock proves, without a record that can be read, is ended in one case alone: no answer within those limits. No second VPP starts before the exit proof |
| Correctness | The absent plugin of the firewall is looked for before the check, the startup file and the ready event, and no shared code names the firewall or its plugins |
| Correctness | The refusal beside a VPP outside its unit comes before the manager is told to end |
| Correctness | The warning on an absent plugin and the report of a refused start have different subjects, so neither clears the other |
| Correctness | No library that only a plugin, an engine or a driver needs is preloaded |
| Naming | The codes `doctor-vpp-memory-refused`, `doctor-vpp-memory-short`, `doctor-vpp-module-missing`, `doctor-vpp-not-checked` and `doctor-vpp-bundle-mismatch` are the same in the log, the report and the doctor |
| Naming | The text of `doctor-vpp-bundle-mismatch` explains both of its causes, each with its own fix |
| Generic part | Nothing in `internal/core/programbundle` or in the library names VPP, and there is no option for a second program |
| Data flow | One function answers where VPP comes from. No caller asks `HasEmbeddedBundle` to decide it |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line, and each doctor check carries `Fix` at the phase that holds its state (`ai/rules/user-facing-errors.md`) |
| Rule: no-layering | No path unpacks VPP, and no setting brings it back |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The library for both architectures | `./le build memory-library check` |
| VPP, its bundles and their pin unchanged | The spec's commits name no file under `third_party`, and not `deploy/release/vpp-bundle.json` |
| No unpacking in the product | A search of `internal`, `cmd` and `test` for `bundle unpack`, `vpp-on-disk`, `PackageVPPRuntimeDir`, `prior-vpp-unit`, `files-write`, `vpp/runtime` and the joined `"vpp", "runtime"` finds nothing |
| VPP from memory on amd64 | The report of `./le test deployment vpp-direct-start` from the server |
| The decision rows replaced | `./le doc consistency` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | A size, a path or a name outside the manifest is refused before a byte is used |
| Checked is what runs | All four seals are on before the hash. The library and the table are sealed too |
| The library | It checks the length of each path it copies, and a cut or foreign table ends the process. It writes to no file and opens none by itself |
| Host libraries | No library from the host can enter, except `libgcc_s.so.1` (Known Limitations): AC-1 and AC-6 |
| Privilege | No new capability, no root step. No folder under `/usr/lib/ze` is writable by user `ze` any more |
| Leaked files | The only files VPP inherits are the ones it is told about, and standard input, output and error |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- The daemon that writes `startup.conf` and the process that makes the memory files are two. Fixed names under `/ze-memory` let the daemon write the plugin folder without knowing one file number.
- Because `/ze-memory` exists nowhere, a missed call names a path that no other program uses. One search of a trace finds it.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| One table with a fixed number, and free numbers for all other files | An environment variable; a fixed number for each file | Only one number is agreed, between two files of one commit, and the table's first line proves that it is the table |
| The library's list comes from what the bundles import, checked by a test | Answer every file call of the C library | Each answered call is code that can be wrong for the whole of VPP |
| The check compares names over VPP's command line | Read `/proc/<pid>/maps` for the memory files | A file that is mapped is not yet an engine that VPP registered |
| `ZE_FOLDER` wins over the VPP inside `ze` | The VPP inside `ze` always wins | An operator who names a folder means it, and today that folder is what runs |
| A host without systemd also uses `ze vpp bundle exec` | The daemon builds the memory files itself | One start path, and the memory belongs to the process that becomes VPP |

## Known Limitations
- Building VPP itself with zig is a separate experiment and not part of this spec. VPP is still compiled in its container.
- glibc loads `libgcc_s.so.1` from the host when a program calls `backtrace`, `pthread_cancel` or `pthread_exit`, and `dpdk_plugin.so` imports the first two. The bundle lacks that library, and no file names it as needed. VPP started from files does the same today. So "no file of the host" has this one exception until a later bundle holds the library. The bundles and the pin of today stay valid.
- VPP's own CLI command `restart` closes its sockets and starts nothing, before and after this work.
- `startup-cli-file` runs once in each VPP process. A file that changed waits for the next restart of VPP. One that failed half way is not run again in a VPP that stays in use, so that VPP may lack some of its commands. Ze warns in both cases.
- Without systemd, only the `ze` that bound a card to `vfio-pci` knows its driver of before. A `ze` that came back leaves the card on `vfio-pci` when it stops, today and after this work.
- After a `ze` that was killed, IPsec does not come up in the VPP that the next `ze` takes over. The SPD that the first one made still holds the WAN interface, and VPP takes one SPD for each interface (`docs/architecture/vpp-direct-start.md`, "Facts"). IPsec comes up after a restart of VPP. This is so today with systemd too. Its owner is `plan/release/fixes/spec-ipsec-rules-outlive-ze-in-vpp.md`.
- A VPP core file refers to memory files. To debug one, take the files from the published bundle of that version.
- A kernel older than Linux 6.9 has no pidfs and cannot run VPP under Ze, before and after this work. That leaves out the stock kernels of Ubuntu 24.04 (6.8) and of the RHEL 9 family (5.14).
- Not proven, by Thomas's decision of 31 December 2026 (C-6): "if it works on the Claude server, we will accept that it work and users will have to report the issue for other OS if required".

| Not proven | What there is instead |
|------------|-----------------------|
| A RHEL-family host, and SELinux enforcing | The refusal text and its unit test (AC-8) |
| An RPM installed or upgraded on a real host | The unit test of its scripts (AC-12) |
| Another distribution than Ubuntu 24.04 under systemd, and a distribution's own kernel, except what the Debian guest shows for AC-3 | The server runs Ze's kernel 7.4 |
| arm64 under systemd, with encrypted packets or with DPDK | The build, the unit tests, and the container start of 31 December 2026 |
| A physical network card | The emulated card of AC-3 |
| A CPU without AES, on which `ipsecmb` refuses to start | `TestModuleCheckAcceptsRefusedEngine` |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-30 all demonstrated, on the hosts of "Proofs with real VPP" (C-6), and every host left out is still named under Known Limitations
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread. No agent runs any `./le verify` command
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: no protocol changes; AC-2 uses the Linux kernel as the tunnel peer)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script
