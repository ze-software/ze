# Spec: lab-cleanup-survives-a-kill

| Field | Value |
|-------|-------|
| Status | design |
| Scope | tooling |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Release-independent lab tooling: a killed lab run or test binary leaves Docker resources on the shared daemon until a person runs the cleanup; no shipped behavior changes |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-04 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Owner decisions that start this work:

| Id | Date | Decision | Thomas's words |
|----|------|----------|----------------|
| O-1 | 2026-12-04 | Write a post-release spec for a lab cleanup that still happens when the run is killed; do not implement it in the session that writes it | Transcribed from voice, read for meaning: "Make a post-release spec about the idea of a cleanup that survives a kill test." |
| O-2 | 2026-12-04 | Build it in Ze's own lab layer, on the owner labels Ze already writes. Do not adopt testcontainers-go | Relayed by the main session without a quote: he approved a Ze-native design after the answer that the library would add the Docker SDK dependency tree and duplicate `internal/le/interoplab` |

The design in this spec has not been presented to Thomas. Status stays
`design` until he approves it (`ai/rules/planning.md`, "Spec Lifecycle").

**The problem.** A lab run removes its own Docker resources in a `defer`, and
a Ctrl-C or SIGTERM cancels the run so that the `defer` still runs. A SIGKILL,
a panic, a `go test -timeout` and a lost machine run no teardown. The
containers, networks and run-owned image tags of that run stay on the shared
daemon. Since commit `76bf9c345b` (2026-11-06) the next lab start only reports
them, so they stay until a person runs `./le test integration clean`.

**The idea.** testcontainers has a reaper named Ryuk: a helper that outlives
the test process and removes that process's resources when the process is
gone. Ze copies the idea and nothing else. Each process that creates lab
resources starts one small helper, the run watcher. The watcher waits for the
death of that process, then removes exactly the resources that process
created.

| ID | Goal |
|----|------|
| G-1 | When a process that created lab resources ends without its teardown (SIGKILL, panic, test timeout), the containers, networks and run-owned image tags it created are removed within a stated bound, with no later command |
| G-2 | A run that is alive never loses a resource to this mechanism, however slow, stopped or starved the run is, and no other run's resource is ever touched |
| G-3 | One mechanism covers every create path of the lab client: suite labs, `labtest` package tests, the benchmark and deployment containers, one-shot containers and Compose projects |
| G-4 | What the watcher cannot do (a machine that lost power, a watcher killed with its owner) keeps the route it has today: the leftovers stay labeled, the next lab start reports them, and `./le test integration clean` removes them |
| G-5 | The mechanism the watcher makes redundant is deleted, not kept beside it |

**Why a new spec.** The search the planning rule requires found two open
specs near this work, and neither can take it:

| Spec | Why it does not fit |
|------|---------------------|
| `plan/post-release/engineering/spec-le-lab-storage-trim.md` | Status `ready`. Its O-2 records Thomas's ruling "Storage only, new spec", which keeps orphaned containers, networks and run-owned tags out of it. An edit to its Task or acceptance criteria also ends the design approval it holds |
| `plan/post-release/engineering/spec-test-sandbox.md` | Its AC-5 is about processes a run started. A lab container is a child of the Docker daemon, not of the run, and that spec's Required Reading leaves orphaned lab resources to the lab cleanup. It already owns over sixty journal rows and its own open design question |

The spec that delivered the labels and the sweep,
`spec-lab-docker-cleanup-and-go-test-containers`, is closed and removed
(`091c33f079`).

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/testing/interop.md` - "How It Works", "Crash-safe teardown", "The Docker probe", "A package test's own server container (labtest)"
  → Constraint: every owner fact is read on the client, the machine that runs `le`, never from the daemon. On a Mac the daemon runs in a VM with its own pids.
  → Constraint: a removal is allowed only for a labeled resource whose kind label names the object it is. An unlabeled resource, a volume and the shared cache tag that `NO_BUILD=1` reuses are never candidates.
  → Decision (2026-11-06, `76bf9c345b`): a lab start reports leftovers and removes none, because an exited owner does not make its resources the next run's. This spec keeps that.
  → Constraint: a create the daemon accepted can land after its client was killed (`createSettleWindow`), so one listing after a death is not enough.
  → Constraint: under load `docker info` has taken over 15 s on a live daemon. A deadline can never stand for "dead".
- [ ] `docs/architecture/testing/runner-architecture.md` - "How a suite's child processes end"
  → Constraint: three routes end what a suite started: a `defer` beside the start, context cancellation, and `Pdeathsig` for a runner that dies outright. A lab container is the child `Pdeathsig` cannot reach. The page names the owner labels as its stand-in. The watcher becomes the stand-in that acts at the death.
  → Constraint: a process that is exiting can still read as running for a short time, so a first "alive" answer after a death is not final.
- [ ] `docs/architecture/testing/qemu-integration.md` - "A VM never outlives its le"
  → Constraint: a VM that `Run` or docker-lab starts dies with `le` on Linux (`childProcAttr`), and on every host a VM record lets the next run stop it. The page says the VMs started outside `Run` carry neither.
- [ ] `docs/architecture/appliance/docker-host.md` - "The `ze` Colima profile"
  → Constraint: on macOS the daemon is reached through the socket of the `ze` Colima profile, resolved by `dockerhost.Environment`. A helper process reaches the same daemon only with the same client environment.
- [ ] `ai/META-DECISIONS.md` - "How agents work"
  → Constraint: many sessions share one Docker daemon. No host-wide destructive Docker command. A run removes only what it created.
  → Constraint: a session never touches another session's process, file or lock.
- [ ] `ai/rules/no-layering.md`
  → Constraint: where the watcher replaces a mechanism, that mechanism is deleted in the same work.

**Key insights:**
- The closed predecessor weighed a Ryuk-style reaper container and set it aside: it needs the Docker socket mounted into a container, a privileged sidecar and a new image per run, and it removes a live run's resources when a connection flaps. It recorded what its own choice gave up: "cleanup at the moment of death". This spec takes that item back with a design that has none of those three costs.
- The 2026-11-06 ruling narrows the design to one shape. The watcher is part of the run that created the resources, so its removals are that run's own deferred teardown. It never judges another run.
- Death must be a kernel fact, not a silence. A dropped connection and a missed heartbeat are silences, and a busy machine produces both.
- The detached store trim already shows how `le` starts a helper that outlives it: the same executable, in its own session, with no stream of its parent.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/interoplab/orphans.go` - `processIdentity` builds one owner identity per process, with a random run id. `ownerIdentity.labelArguments` and `labelPairs` put the labels on every create. `ownerIdentity.created` answers whether a resource carries exactly this process's labels. `ownerJudge.judge` answers gone, alive or unknown from the client's process table. `Docker.cleanupOrphans` lists by the marker label, or by the launch label, and `Docker.sweepOne` removes a resource only on a gone verdict. `removeResource` refuses a volume
- [ ] `internal/le/interoplab/run_identity.go` - `Docker.ChildEnvironment` hands the launch id to a child in `ZE_LAB_LAUNCH`
- [ ] `internal/le/interoplab/lab.go` - `Suite.Run` calls `CleanupOrphans` with dry set, prints the result and removes nothing. Image release is a `defer` on a context the cancel does not reach
- [ ] `internal/le/interoplab/process.go` - `systemProcessRunner.Run` starts every docker command in a process group of its own (`Setpgid`) unless it shares a terminal, so the command outlives a killed `le`
- [ ] `internal/le/interoplab/docker.go` - `Docker.oneShotArguments`, `Docker.CreateNetwork` and the lab peer create each append `d.owner.labelArguments`
- [ ] `internal/le/interoplab/compose.go` - `Docker.ComposeOverrideFile` writes the owner labels on the service's containers (kind container), on the project's default network (kind network) and on the named volume (kind volume). `Docker.ComposeProofVolumes` judges a leftover proof volume and removes nothing
- [ ] `internal/le/interoplab/startsettle.go` - `createSettleWindow` is 5 s and `createSettleInterval` is 250 ms
- [ ] `internal/le/interoplab/labtest/labtest.go` - `start` registers the container removal in `t.Cleanup` before `RunDetached`
- [ ] `internal/le/test/integration/dockerpeers.go` - `runRequiringDocker` passes the launch environment to `go test`. Only when the verb's context was canceled does `sweepAfterSignal` wait for the killed group and run `CleanupOwnedOrphans`. Its comment says a child that ends by itself already ran its cleanups and gets no sweep
- [ ] `internal/le/test/integration/cleanup.go` - `labCleanup`, the explicit `./le test integration clean`
- [ ] `internal/le/scratch/storetrim.go` - `detachedTrim` starts this same executable in its own session, stdin from the null device, output to a log file, released and not waited for
- [ ] `internal/le/procscan/procscan.go` - `Process`, with the start token that changes when a pid is reused
- [ ] `internal/le/test/qemu/run_exec.go`, `internal/le/test/qemu/dockerlab.go` - `Run` and `dockerLabBoot` start QEMU with `childProcAttr` and call `reapOrphanVMs` first
- [ ] `internal/le/test/qemu/boot.go` - `Hugepages.boot` starts its VM through `runner.StartServerProcess`
- [ ] `internal/le/test/qemu/mplsboot.go`, `internal/le/test/qemu/crashcapture.go`, `internal/le/test/qemu/hostname.go` - `MPLSBoot.boot`, `CrashCapture.bootAndAssert` and `Hostname.launch` each start QEMU with a plain start: no process group, no parent-death signal, no VM record

Found by search and not read in full: `dockerLabLeftoverListing`, a guest
shell line that lists by the marker label, and the create of `RunDetached`,
which appends the owner labels.

**What a kill leaves today:**

| Kill | What stays | Until |
|------|------------|-------|
| SIGKILL or panic of a lab verb | every running peer, the scenario network, each `ze-interop-retained` tag | a person runs `./le test integration clean` |
| SIGKILL of a `go test` binary under a signaled `docker-peers` or `live-rpki` | nothing: the verb's launch sweep removes it | - |
| `go test -timeout` panic of a test binary, under `docker-peers` or ad hoc | the `labtest` container: no `t.Cleanup` runs, and the verb sweeps only after a signal | the explicit cleanup |
| SIGKILL of the `docker-peers` verb itself | every container of its test binaries | the explicit cleanup |
| SIGKILL of a process running a one-shot (`RunOneShot`) | the docker client lives on in its own group, and the container runs to its end before `--rm` removes it. The predecessor spec set a four-hour bound for the evidence build (its D-1; not read again at the producer here) | the command ends |
| SIGKILL of a benchmark or deployment verb | its DUT, sender or proof containers and network | the explicit cleanup |
| SIGKILL of `le` running the MPLS boot, crash capture or hostname proof | the QEMU process, on every host | a person stops it |

**Behavior to preserve:**
- Every label key but `ze.lab.launch`, the three-valued verdict of `ownerJudge.judge`, and the rules of `./le test integration clean` and `clean dry`
- The lab start inspection stays a report that removes nothing
- `Lab.cleanup`, `createdResources`, the `labtest` `t.Cleanup`, the signal roots, and the name claim of `Lab.preClean`
- Volumes, shared cache tags and pulled images are never removed
- A docker command still runs in its own process group

**Behavior to change:**
- A process that creates a lab resource starts one run watcher before its first create
- At that process's exit, however it happens, the watcher removes what the process created and still exists
- The launch attribution (`ChildEnvironment`, `CleanupOwnedOrphans`, `ZE_LAB_LAUNCH`, the `ze.lab.launch` label, `sweepAfterSignal`) is deleted
- The MPLS boot, crash capture and hostname proof VMs get the lifetime mechanisms the other VMs have (choice C-5)

## Existing Mechanisms (MANDATORY)

Read for this section on 2026-12-04: `ai/doors/system.md`,
`ai/doors/le-tooling.md`, the pages under Required Reading, the producers
under Current Behavior, and `plan/learned/DESIGN-HISTORY.md` (no entry on lab
owner labels or the orphan cleanup; the rulings are in the removed predecessor
spec and in `76bf9c345b`).

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Owner labels | `internal/le/interoplab/orphans.go` `ownerIdentity.labelArguments`, `processIdentity`; `interop.md`, "Crash-safe teardown" | Every create carries the run id, pid, pid start token, boot id, machine id, uid, OS, pid namespace, start time and kind | Extends: the watcher selects by the run id the labels already carry. No label is added |
| Exact-owner predicate | `orphans.go` `ownerIdentity.created`, used by `Docker.claimName` | Answers whether a resource carries exactly this process's labels for its kind | Extends: it is the watcher's removal test, applied with the identity the watcher was started for. No second test |
| Gone, alive, unknown verdict | `orphans.go` `ownerJudge.judge`; `internal/le/procscan` `Lookup` | Proves an owner gone from the client's process table; a zombie counts as absent | Extends: the watcher asks it about its own owner before any removal. No second liveness rule |
| Removal and settlement | `orphans.go` `Docker.removeResource`, `Docker.sweepOne`; `docker.go` `Docker.confirmRemoval`; `startsettle.go` `createSettleWindow`, `Docker.awaitRemoval` | Removes a container or network by id and a retained tag by name, re-observes a removal that failed, and waits out a create that lands late | Extends: the watcher removes through the same path and the same order |
| Explicit cleanup and start inspection | `orphans.go` `Docker.CleanupOrphans`; `internal/le/test/integration/cleanup.go` `labCleanup`; `lab.go` `Suite.Run` | `clean` removes resources whose owner is proven gone; a lab start reports them | Does not apply a change: both stay as they are, for what no watcher can reach (G-4) |
| Launch attribution | `run_identity.go` `Docker.ChildEnvironment`, `launchIdentity`; `orphans.go` `Docker.CleanupOwnedOrphans`; `dockerpeers.go` `sweepAfterSignal` | A launcher removes the leftovers of the children it killed on a signal | Replaces: each killed child's own watcher removes that child's resources, so the launcher's sweep has nothing left to remove. Deleted in this work (`ai/rules/no-layering.md`) |
| Normal teardown | `lab.go` `Lab.cleanup`, `createdResources`; `labtest.go` `host.release`; the signal roots (`internal/le/test/integration/actions.go` `signalContext`) | The `defer` and cancellation routes | Does not apply a change: they stay the first two routes. The watcher is the third |
| Detached helper start | `internal/le/scratch/storetrim.go` `detachedTrim` | Starts this same executable in its own session, with no stream of its parent, and does not wait | Extends: the watcher starts the same way, and adds one inherited descriptor |
| Docker client environment | `internal/le/dockerhost` `Environment`; `docker-host.md`, "The `ze` Colima profile" | Resolves the Colima socket for the client | Extends: the watcher inherits the owner's client environment, so it reaches the same daemon |
| Process lifetime of a suite child | `runner-architecture.md`, "How a suite's child processes end"; `internal/test/runner` `StartServerProcess` | One owner per child, a process group, and the parent-death signal on Linux | Extends for the three VM starters that use a plain start (C-5). Does not apply to containers, which the daemon parents |
| VM record and reap | `internal/le/test/qemu/vmrecord.go` `recordVM`, `reapOrphanVMs`; `run_procattr_linux.go` `childProcAttr` | A VM of `Run` dies with `le` on Linux, and the next run stops a recorded VM whose `le` is gone | Extends to the MPLS boot, crash capture and hostname proof VMs (C-5). The watcher does not handle VMs |
| Private bootstrap variable | `run_identity.go` `env.MustRegister` of the launch key | Declares a private variable that only tooling sets | Extends: the watcher's start variable is declared the same way. The launch variable's declaration is deleted with its mechanism |

## Design documents

Derived with `./le spec design documents spec
plan/post-release/engineering/spec-lab-cleanup-survives-a-kill.md` on
2026-12-04. The three subsystem directories expand to every lab under them, so
the derivation reaches pages on daemon behavior. Their decision rows each get
a verdict, and none of them is changed by lab tooling.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/interoplab` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The scoped kernel capabilities row: the watcher starts no kernel check and adds no capability to any suite |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/interoplab` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | The 4.2 api-flow row: no checker and no verdict changes |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/interoplab` | "Repair the scoped VPN helper startup race in spec #4." | agrees | The VPN helper row: no helper startup changes |
| `docs/architecture/testing/interop.md` | Crash-safe teardown | `internal/le/interoplab` | "Automatic startup only inspects leftovers and reports a dry cleanup preview." | agrees | The start inspection stays a report. The watcher is part of the run that created the resources, so it is not an automatic removal of another run's leftovers |
| `docs/architecture/testing/interop.md` | Crash-safe teardown | `internal/le/interoplab` | "the daemon: on a Mac the daemon runs in a VM whose pids are not the Mac's." | agrees | The watcher runs on the client and reads every owner fact there |
| `docs/architecture/testing/interop.md` | Crash-safe teardown | `internal/le/interoplab` | "that `NO_BUILD=1` reuses are never candidates." | agrees | The watcher removes through the cleanup's own path, so the same objects are never candidates |
| `docs/architecture/testing/interop.md` | How It Works | `internal/le/interoplab` | "machine or a panic runs no teardown. The next lab start reports the leftovers." | departs | After this work a SIGKILL or a panic is followed by the run watcher's removal. Only a lost machine, or a watcher killed with its owner, leaves leftovers for the report |
| `docs/architecture/testing/interop.md` | Crash-safe teardown | `internal/le/interoplab` | "A parent that launches test children passes `Docker.ChildEnvironment` to each" | departs | The launch attribution is deleted: each child's watcher removes that child's resources |
| `docs/architecture/testing/interop.md` | A package test's own server container (labtest) | `internal/le/interoplab` | "`Docker.RunDetached` (so a sweep removes it when the test binary is killed)," | departs | The test binary's own watcher removes the container when the binary is killed. No sweep is needed |
| `docs/architecture/testing/runner-architecture.md` | How a suite's child processes end | `internal/le/interoplab` | "stand-in for `Pdeathsig` is the owner labels every lab resource carries." | departs | The stand-in becomes the run watcher, which acts at the death. The labels stay as what it selects by |
| `docs/architecture/testing/runner-architecture.md` | How a suite's child processes end | `internal/le/interoplab` | "only its attributed children's leftovers through `Docker.CleanupOwnedOrphans`." | departs | `Docker.CleanupOwnedOrphans` is deleted with the launch attribution |
| `docs/architecture/testing/qemu-integration.md` | A VM never outlives its le | `internal/le/test/qemu` | "crash capture, the MPLS boot and the hostname proof start outside `Run` carry neither mechanism." | departs | Under C-5 (a) the MPLS boot, crash capture and hostname proof VMs get the process owner and the VM record |
| `docs/architecture/testing/qemu-integration.md` | The docker population | `internal/le/test/integration` | "so a signaled run calls `Docker.CleanupOwnedOrphans` on that same client." | departs | The verb passes no launch id and runs no sweep. Each killed test binary's watcher removes that binary's containers. The wait for the killed group goes too: a binary that is still exiting is handled by its own watcher's Proving state |
| `docs/architecture/route-selection.md` | Design decisions | `internal/le/interoplab` | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | The implied connected source row: no RIB code and no lab checker changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/le/interoplab` | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | The refusal accounting row: no forwarding code changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The kernel-only feature on VPP row: daemon commit behavior, untouched by lab tooling |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | The one-verdict row: daemon behavior, untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | The VPP firewall verifier row: daemon behavior, untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | The plane selector row: no config changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | The export chain next-hop row: no BGP code changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | The two authoring forms row: no policy code changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | The built-in next-hop steps row: no BGP engine changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "Within an export chain, explicit next-hop sets" | agrees | The last-write-wins row: no chain folding changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | The explicit next-hop address row: no policy code changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | The trailing auto on forwarded routes row: no BGP code changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "is published through one queryable implied-filter seam" | agrees | The implied-filter seam row: no display code changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | The Ze always starts row is about the daemon. The refusal of AC-10 is the lab client refusing one create in a test tool, not a daemon start |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix." | agrees | The superseded start refusal row: daemon behavior, untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | The essential services row: daemon behavior, untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "ze keeps only the management plane running" | agrees | The management plane row: daemon behavior, untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "reaches the peers without the reactor lock `r.mu`." | agrees | The published peer list row: no reactor code changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | The peer failure reporting row: no BGP code changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | The neighbour retry row: no BGP code changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/integration` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | The firewall address leaf-list row: no config changes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Any process that holds an `interoplab.Docker` client and issues a create: a lab verb (`./le test integration <lab>`), a `go test` binary through `labtest`, `./le perf`, a deployment proof, a one-shot caller, a Compose proof
- The format at entry is the docker argv the client already builds. No operator input is added

### Transformation Path
1. First create of the process: before the client issues its first create argv, it starts the run watcher, once for the process. The start is part of the create: when the watcher cannot start, the create is refused (C-6).
2. The watcher is the owner's own executable, started the way `detachedTrim` starts the store trim: its own session, stdin from the null device, output to a log file of its own. It receives the owner identity (the values the labels carry) and one inherited descriptor: the read end of a pipe whose write end only the owner holds. It inherits the owner's Docker client environment.
3. The watcher blocks on that descriptor. End-of-file arrives when the owner process has exited, by any route, because the kernel closes the write end and no other process holds it. Nothing in this step is a timer.
4. After end-of-file the watcher asks `ownerJudge.judge` about the identity it was started for, and asks again at a short interval while the answer is "alive", because an exiting process can still read as running. It goes on only on "gone".
5. On "gone" it lists containers, networks and image tags filtered on its own `ze.lab.run` value. For each row it reads the labels again and requires `ownerIdentity.created` to hold for the identity it was started for. It removes the rows that pass, containers first, then networks, then retained tags, through `Docker.removeResource`. It lists again until the settle window after the death has ended and a listing is empty.
6. It writes each removal to its log when that removal completes, so the log shows a removal before the settle window ends. At the end it writes what it kept and why, and what it could not confirm, and exits. At its bound after the death it exits whatever is left, naming `./le test integration clean`.

### Watcher states

| State | Leaves it on | Next state | Removals allowed |
|-------|--------------|------------|------------------|
| Waiting | End-of-file on the inherited descriptor | Proving | None |
| Proving | The judge answers "gone" | Removing | None |
| Proving | The judge still answers "alive" or "unknown" at the bound | Ended, the log names the owner as still running or not judged | None |
| Removing | A listing is empty after the settle window | Ended, the log holds the report | Rows whose labels equal the started identity |
| Removing | The bound after the death ends | Ended, the log names what is left and the cleanup command | None after the bound |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Owner process ↔ run watcher | One inherited descriptor for the death, and the owner identity at start | No |
| Run watcher ↔ Docker daemon | The docker CLI through `interoplab.Docker`, with the owner's client environment | No |
| Client host ↔ daemon host (Colima VM, forwarded `DOCKER_HOST`) | Owner facts stay on the client; the daemon only stores labels | No |
| `go test` or `./le job run` parent ↔ owner's output | The watcher holds no stream of the owner, so the parent sees end-of-file when the owner dies | No |

### Changed-Wire Census

**Search evidence:** searched the repository outside `.git`, `vendor`, `tmp`
and `bin` for `ze.lab` and `ZE_LAB_LAUNCH` in every file type, and
`internal`, `cmd` and `pkg` for `labelLaunch`, `labelRun` and
`runIdentityKey`. Positive control: the search finds the known writer
`ownerIdentity.labelPairs` and the known reader `ownerJudge.judge`. Outside
Go it finds one shell reader (`dockerLabLeftoverListing`, a guest shell line
of the docker-lab action), the label table in `interop.md`, a mention in
`qemu-integration.md` and `ai/INDEX.md`, and plan records. No workflow, script
or `.ci` file reads a label.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Owner labels on Docker objects | writer | `ownerIdentity.labelPairs`, reached from the image build, peer create, network create, one-shot run and `RunDetached` through `labelArguments`, and from `Docker.ComposeOverrideFile`, which writes the pairs as Compose labels on the service's containers, the default network and the named volume | Each create site appends `d.owner.labelArguments(kind)`; the override calls `d.owner.labelPairs(kind)` for each of its three objects | Preserved for every key but `ze.lab.launch`, which stops being written. A Compose container and network carry their own kind, so `ownerIdentity.created` matches them as it matches any other |
| Owner labels on Docker objects | reader | `Docker.resourceLabels` feeding `ownerJudge.judge`, `parseOwnerLabels`, `ownerIdentity.created`; the listing filters in `Docker.cleanupOrphans` and `Docker.claimName` | Read at the producer | Preserved. New reader: the watcher's listing filtered on `ze.lab.run` and its `created` check. The launch filter and the launch comparison are deleted |
| Owner labels on Docker objects | reader | `dockerLabLeftoverListing` (guest shell line of the docker-lab action) | Lists by the marker `ze.lab` only | Preserved: the marker does not change |
| Owner labels on Docker objects | reader | `Docker.ComposeProofVolumes`, which lists volumes by the marker and judges each with `ownerJudge.judge` | Read at the producer | Preserved: it reports a leftover volume and removes nothing |
| Launch variable `ZE_LAB_LAUNCH` | writer | `Docker.ChildEnvironment`, called from `runRequiringDocker` | The only caller, by search | Deleted with its reader |
| Launch variable `ZE_LAB_LAUNCH` | reader | `processIdentity` through `env.Get(runIdentityKey)` | Read at the producer | Deleted with its writer; the `env.MustRegister` entry goes too |
| Watcher start record | writer | The lab client's watcher start in `internal/le/interoplab` | New in this work: the owner identity and the inherited descriptor | New. Writer and reader are the same executable, so the two ends cannot be of different versions |
| Watcher start record | reader | The watcher mode of the same executable in `internal/le/interoplab` | New in this work | New |
| Watcher log | writer | The run watcher | New in this work | New. One file per run under the scratch root the tooling resolves, never in the repository tree outside `tmp/` |
| Watcher log | reader | An operator, and the kill proofs in the test plan | New in this work | New. No tool parses it to decide a removal |

### Integration Points
- `interoplab.Docker` create paths - each one makes sure the watcher runs before its first create
- `ownerIdentity.created`, `ownerJudge.judge`, `Docker.removeResource` - reused as they are
- `detachedTrim` - the start shape the watcher copies
- `runRequiringDocker` - loses the launch environment and the sweep after a signal
- `StartServerProcess` and the VM record - the three plain VM starters join them (C-5)

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The watcher talks to the daemon only through `interoplab.Docker`, which `./le arch tier check` already requires of every docker call |
| No unintended coupling (components stay isolated) | Yes | Callers of the client change nothing: the watcher starts inside the client's create paths |
| No duplicated functionality (extends existing, does not recreate) | Yes | One removal path, one exact-owner predicate, one verdict; the launch attribution is deleted |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Tooling, no wire path |
| Registration over hardcoding, outbound | Yes | No new command, switch or list: the watcher is a mode of the executable that owns the resources |
| Registration over hardcoding, inbound | Yes | The watcher selects by a label value, never by a lab name or a name pattern. Searched `internal/le/interoplab` for the lists that hold lab names: `declaredCleanupPeers` and the `containerName` helpers of the bgp, rsvpte and pppoe labs. By their signatures they build names from a role and a suffix, and the watcher reads no name, so none has to learn it |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No child of the owner inherits the write end of the death pipe, so end-of-file arrives at the owner's own exit even while a docker client it started still runs | Go opens descriptors close-on-exec and hands a child only the descriptors named for it; not checked at the Go source for this spec | The watcher is late, never early: end-of-file waits for the last holder | `TestKilledOwnerWithALiveDockerClientIsStillReaped` | unvalidated |
| A-2 | A killed process's descriptors close no later than the moment the process table stops showing it as running, give or take the short window step 4 covers | `runner-architecture.md` records that an exiting process can read as running on Linux and macOS | The watcher would wait in Proving up to its bound and remove nothing; the leftovers fall to the explicit cleanup | The kill proofs on Linux and on the Mac | unvalidated |
| A-3 | A `go test` binary stays runnable as the watcher after `go test` deletes its work directory | A running image stays mapped after its file is unlinked; not proven here for macOS | The watcher of a test binary cannot be that binary; the fallback is the checkout's `le`, which the Alternatives table sets aside | `TestKilledTestBinaryContainerIsRemoved` run through `go test`, on Linux and on the Mac | unvalidated |
| A-4 | No caller of the lab client means a labeled container, network or retained tag to outlive its own process | A search of `internal/le/interoplab`, `labtest`, the benchmark runner and the deployment proofs finds no keep option; the 25 files that call `NewDocker` were listed, not each read | A caller that keeps a resource on purpose loses it at its exit; it would need a declared exemption, which is a design change to bring back | Read each `NewDocker` caller in the wiring phase, before the removal phase | unvalidated |
| A-5 | A watcher in its own session is outside the process group that `gaterun` and `./le job run` kill | `detachedTrim` uses the same start and outlives its parent | A signaled `docker-peers` kills the watchers with the tests, and nothing removes their containers | `TestDockerPeersSignalLeavesTheWatchersRunning` | unvalidated |
| A-6 | No cleaner of the tooling kills a live watcher (the session cleanup, the store trim's liveness rows) | The producers were not read. A search of the non-test files of `internal/le/session` and `internal/le/scratch` for `Kill(` and `Signal(` finds no call | The watcher dies and the run falls back to today's behavior (G-4) | Read both at the producer in the wiring phase; `plan/post-release/engineering/spec-le-session-clean-preserves-active-harnesses.md` works the same area | unvalidated |
| A-7 | What the main session told Thomas about Ryuk is accurate: a helper container, a held connection, removal by session labels after a grace period | The main session's summary; the testcontainers source was not read for this spec | Nothing in the design depends on it: Ze copies the idea of cleanup at owner death, not the protocol | Read the Ryuk README before the design is presented, only if the presentation describes Ryuk beyond that one sentence | unvalidated |
| A-8 | The installer's VM starters (`installer.ops.Start`) and the hugepages VM (`StartServerProcess`) already end with a killed `le` on Linux | The runner page says `StartServerProcess` forks with the parent-death attributes; `installer.ops.Start` was not read | The installer starters join the three plain starters under C-5 | Read `installer.ops.Start` and `StartServerProcess`'s fork attributes in the phase that does C-5 | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The watcher removes a resource of a live run. This is the one failure that cannot be forgiven | Another session's scenario fails with "No such container" | Three conditions, all required: end-of-file on a descriptor only the owner holds, a "gone" verdict from the existing judge, and full label equality with the started identity for each resource. No timer is among them. AC-4, AC-5 and AC-6 test each direction |
| R-2 | The watcher is killed with its owner (a kill of every process of a user, an out-of-memory kill, a lost machine) | Leftovers appear in the next start report | G-4: the resources stay labeled and `./le test integration clean` removes them. AC-9 |
| R-3 | The watcher holds a stream of its owner, so a `go test` or `./le job run` parent waits for the watcher instead of returning | A killed test hangs its parent | The start gives the watcher the null device and its own log. AC-13 |
| R-4 | The start variable reaches a process that should not become a watcher | A lab verb or test binary exits at once with the watcher's refusal | The mode needs the variable, the inherited descriptor and a well-formed identity, or it refuses with an error. The client strips the variable from every child it starts |
| R-5 | A create the daemon accepted lands after the watcher's last listing (a `docker build` whose client outlived the owner) | A retained tag appears after the watcher's log says it ended | It still carries the owner labels, so the explicit cleanup removes it. `interop.md` already states the same limit for `createSettleWindow` |
| R-6 | The daemon does not answer after the death (a stopped Colima VM, a dropped forward) | The log names a listing that got no answer | The watcher retries to its bound, then ends and names the cleanup command. AC-12 |
| R-7 | One more process per run costs start time on short runs such as the kernel probe | Measured start time of a one-shot rises | The watcher starts once per process and then blocks on one read. Measure it in the wiring phase; if a probe-only process pays too much, bring the number back before changing the rule |
| R-8 | A mode chosen at process start inside a library package is unusual in `le` | The design judge or a reviewer refuses it | The Alternatives table names the other route (the checkout's `le`) and why it is set aside |
| R-9 | Watcher logs pile up | The scratch root grows | One short file per run under the scratch root, which the store trim already bounds |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Another session's lab loses a container mid-run (R-1), or a create is refused because a watcher did not start, or leftovers stay as they do today. Tooling only: no shipped behavior |
| How is it reverted? | One commit per phase. Reverting the deletion phase restores the launch attribution |
| Who else touches this path? | `plan/post-release/engineering/spec-le-lab-storage-trim.md` (reads `ownerJudge.judge` and `listResources`), `plan/post-release/engineering/spec-test-sandbox.md` (lab subnets in `internal/le/interoplab`), `plan/post-release/engineering/spec-lab-kernel-features-in-setup.md` (`RunDetached` devices), `plan/post-release/engineering/spec-le-session-clean-preserves-active-harnesses.md` (A-6). The launch attribution this spec deletes came from the tooling one-off work of 2026-11-06 (`76bf9c345b`); its record is `plan/post-release/engineering/tooling-one-off-evidence.md`, and no open spec owns that code today |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `labtest.Start` in a `go test` binary that is then SIGKILLed | → | the client's watcher start, then the watcher's removal | `TestKilledTestBinaryContainerIsRemoved` (tag `docker`, real daemon) |
| `./le test integration <lab>`: a suite scenario whose process is SIGKILLed | → | `Suite.Run` creates, then the watcher's removal of containers, network and retained tag | `TestKilledLabRunIsRemovedByItsWatcher` (tag `docker`, real daemon) |
| Every create path of `interoplab.Docker` | → | the watcher start before the first create argv | `TestEveryCreatePathStartsTheWatcherFirst` (recorded argv, one row per create path) |
| `./le test integration docker-peers` stopped by SIGINT | → | the killed test binaries' watchers; no launcher sweep | `TestDockerPeersSignalLeavesTheWatchersRunning` |
| `./le test qemu` MPLS boot, crash capture, hostname proof with `le` killed | → | the shared process owner and the VM record | `TestPlainVMStartersDieWithLe` (Linux), `TestPlainVMStartersAreRecorded` |

## Acceptance Criteria

The proof bound is two minutes from the kill, on a daemon that answers. The
watcher's own bound is five minutes after the death (C-4).

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A `go test` binary holds a container started through `labtest.Start`, and is SIGKILLed | Within the proof bound the run's watcher log records that container as removed, by id, and a listing filtered on that run's `ze.lab.run` value answers no row | The image the container ran: a pulled image or a shared tag is never run-owned |
| AC-2 | A lab verb is SIGKILLed while a scenario runs | The watcher log records each container, then the network, then each `ze-interop-retained` tag of that run as removed, and the listings for that run id answer no row within the proof bound | The shared cache tag and the image under it, which `NO_BUILD=1` reuses, and every volume: the cleanup never removes them |
| AC-3 | A process is SIGKILLed while a one-shot container of its own runs (`RunOneShot`) | The watcher log records the one-shot container as removed by id within the proof bound | The docker client of the one-shot, which ends by itself once its container is gone |
| AC-4 | Two runs A and B hold containers on one daemon; A is SIGKILLed | After A's watcher log reports A's resources removed, B's container still runs and answers a command, B's test passes, and B's own teardown removes its container | Every resource of B until B ends: it carries another run id |
| AC-5 | An owner is stopped with SIGSTOP while it holds a container, and another run is killed and removed in the meantime | The stopped owner's container still runs after the other run's removal is complete; after SIGCONT the owner finishes and its own teardown removes the container; its watcher log holds no removal before the owner's exit | The stopped owner's resources, for as long as the process exists: a process that has not exited is never treated as dead, whatever the delay |
| AC-6 | The watcher meets a resource that carries its run id while another owner label differs or is missing (a copied label set, another pid start token, a kind label that names another object) | The resource is kept, and the log names it and the label that differs | That resource: only full equality with the started identity proves this run created it |
| AC-7 | An owner exits normally after its own teardown removed everything | The watcher lists, finds no row, logs that nothing was left, issues no removal command, and exits | None of the run's; shared tags and volumes as in AC-2 |
| AC-8 | An owner exits normally while one of its removals had failed or outlasted its bound | The watcher removes the resource and logs it | None of the run's |
| AC-9 | An owner and its watcher are both SIGKILLed | The resources stay and keep their labels; the next lab start lists them as to remove and removes none; `./le test integration clean` removes them and exits 0 | Those resources until the explicit cleanup: no automatic path acts for a dead watcher, which keeps the 2026-11-06 rule |
| AC-10 | The watcher cannot be started at the first create | The create is refused before any docker create runs, and the error names the cause and the fix (C-6) | A process that creates nothing (`clean`, `clean dry`, a listing) needs no watcher and runs |
| AC-11 | Each create path of `interoplab.Docker`: lab peer create, `RunDetached`, `RunOneShot` (the kernel probe and the start probe included), network create, image build, Compose up and run | The watcher is running before the first create argv of the process is issued, and one process starts exactly one watcher | None: a create path that starts no watcher is the defect |
| AC-12 | After the owner's death the daemon gives no answer | The watcher retries until its bound, then exits, and its log names each resource it could not confirm removed, or the listing that got no answer, with `./le test integration clean` | Those resources, still labeled, for the explicit cleanup |
| AC-13 | A `go test` binary with a live watcher is SIGKILLed while its parent reads its output | The parent sees end-of-file and returns as soon as the binary is dead, while the watcher still runs in its own session | The watcher process, until its removal work ends or its bound |
| AC-14 | `./le test integration docker-peers` is stopped by SIGINT | The verb exits non-zero at once and says that each killed test's watcher removes its containers and that `./le test integration clean dry` shows what is left; each killed binary's container is recorded removed by that binary's watcher | None of the launch attribution: `ChildEnvironment`, `CleanupOwnedOrphans`, `sweepAfterSignal`, `ZE_LAB_LAUNCH` and the `ze.lab.launch` label are gone from the tree, because the watcher does their job |
| AC-15 | An owner is killed during a create the daemon had accepted | A container that appears inside the settle window after the death is removed and logged | A create that lands after the watcher's last listing: it stays labeled for the explicit cleanup, the limit `interop.md` already states |
| AC-16 | AC-1 and AC-4 on the Mac, against the `ze` Colima profile | Both hold, and every owner fact the watcher used was read on the Mac | As in AC-1 and AC-4 |
| AC-17 | `le` is killed outright while the MPLS boot, crash capture or hostname proof VM runs | On Linux the QEMU process ends with `le`. On every host a VM record names it, and the next QEMU run stops it and prints the reap line | On macOS the VM until the next QEMU run: the same limit a `Run` VM has there today |
| AC-18 | The pages that describe the old behavior | `interop.md`, `runner-architecture.md` and `qemu-integration.md` state the new behavior in the phase that changes it | None |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestEveryCreatePathStartsTheWatcherFirst` | AC-11: over a recorded argv, each create path starts the watcher before its first create, and a second create starts none | |
| `TestCreateRefusedWhenTheWatcherCannotStart` | AC-10 | |
| `TestWatcherStartHoldsNoOwnerStream` | AC-13, R-3: own session, null stdin, own log, one inherited descriptor | |
| `TestWatcherWaitsForAProvedExit` | AC-5, R-1: end-of-file with an "alive" verdict removes nothing; "gone" after a second ask removes | |
| `TestWatcherRemovesOnlyItsStartedIdentity` | AC-6: a row per differing or missing label, and a kind mismatch, each kept and named | |
| `TestWatcherOrderAndKinds` | AC-2: containers, networks, retained tags; never a volume, never a cache tag | |
| `TestWatcherFindsNothingAfterACleanExit` | AC-7 | |
| `TestWatcherFinishesAFailedTeardown` | AC-8 | |
| `TestWatcherCatchesACreateThatLandsLate` | AC-15 | |
| `TestWatcherEndsAtItsBound` | AC-12 | |
| `TestWatcherModeRefusesAMalformedStart` | R-4 | |
| `TestPlainVMStartersAreRecorded` | AC-17 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Watcher bound after the death | fixed, 5 minutes (C-4) | 5 minutes | N-A | N-A |
| Settle window after the death | the existing `createSettleWindow`, 5 s, far inside the two-minute proof bound | 5 s | N-A | N-A |
| Owner pid in the start record | 1 to 2147483647, as `pidLabelMax` | 2147483647 | 0 | 2147483648 |

### Functional Tests
These need a Docker daemon, so they carry the `docker` build tag and run
through `./le test integration docker-peers`
(`docs/contributing/testing.md`). A `.ci` file cannot start a daemon.

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `TestKilledTestBinaryContainerIsRemoved` | `internal/le/interoplab/labtest` | A developer's `go test` is killed; the server container it started is gone without any command (AC-1, AC-13) | |
| `TestKilledLabRunIsRemovedByItsWatcher` | `internal/le/interoplab` | A lab run is killed; its containers, network and retained tag are gone (AC-2) | |
| `TestKilledOwnerOneShotIsRemoved` | `internal/le/interoplab` | A killed verb's one-shot container stops instead of running to its end (AC-3) | |
| `TestLiveRunSurvivesAnotherRunsDeath` | `internal/le/interoplab/labtest` | Two sessions share the daemon; one is killed; the other is untouched (AC-4) | |
| `TestStoppedOwnerKeepsItsContainer` | `internal/le/interoplab/labtest` | A run frozen by SIGSTOP keeps its container while another run's removal completes, which is the clock the test waits on; no sleep decides it (AC-5) | |
| `TestKilledOwnerWithALiveDockerClientIsStillReaped` | `internal/le/interoplab` | A-1 | |
| `TestOwnerAndWatcherKilledFallBackToTheCleanup` | `internal/le/interoplab` | AC-9. This is the existing `TestKilledLabRunIsCleanedByNextStart` with the child's watcher killed too, so it keeps proving the explicit cleanup. Its change goes to the `ze-test-judge` agent | |
| `TestDockerPeersSignalLeavesTheWatchersRunning` | `internal/le/test/integration` | AC-14, A-5 | |
| `TestPlainVMStartersDieWithLe` | `internal/le/test/qemu` (Linux) | AC-17 | |

Each kill proof is shown red first: with the watcher start turned off, the
container is still present at the proof bound. The red is recorded in the
spec before the green.

The launch attribution has tests of its own, and deleting it removes their
subject: `TestSignalSweepPreservesOtherRunsResources`,
`TestSignalSweepRemovesItsLaunchedChildsResources`,
`TestSignalSweepPreservesResourcesWithoutLaunch`,
`TestDockerChildInheritsOwnedRunIdentity`,
`TestDockerChildEnvironmentRefusalPreventsLaunch`, the sweep cases of
`dockerpeers_signal_test.go`, `TestOwnedCleanupRechecksInspectedLabels`,
`TestOwnedCleanupRemovesAllOwnedKindsKeepsCache`,
`TestChildEnvironmentReplacesEveryInheritedIdentity`,
`TestMissingRunIdentityRefusesOwnedCleanup` and `TestNameClaimRequiresExactLaunch`.
What they prove must not be lost: another run's resources are preserved, the
labels are read again after the listing, and every owned kind is removed while
the cache tag stays. `TestWatcherRemovesOnlyItsStartedIdentity`,
`TestWatcherOrderAndKinds` and `TestLiveRunSurvivesAnotherRunsDeath` carry
those claims for the watcher. The `ze-test-judge` agent judges the replacement
before the old tests go (`ai/META-DECISIONS.md`, "Test changes").

AC-16 is run on the Mac against `colima-ze` and recorded in the spec.

### Interop Tests (Scope: protocol)
N-A: tooling, no protocol peer and no wire-visible change.

## Subsystems changed
- `internal/le/interoplab` - the watcher start in the client's create paths, the watcher mode and its removal by started identity, and the deletion of the launch attribution
- `internal/le/test/integration` - `docker-peers` and `live-rpki` lose the launch environment and the sweep after a signal, and say what the watchers do
- `internal/le/test/qemu` - the MPLS boot, crash capture and hostname proof VMs start through the shared process owner and write a VM record (C-5)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | le tooling |
| YANG validation constraints | N-A | no YANG |
| YANG custom validators | N-A | no YANG |
| CLI commands/flags | No | No new command: the watcher is a mode chosen by a private variable, not an action |
| CLI grammar (keyword before value) | N-A | no new command |
| Editor autocomplete | N-A | no new command |
| Functional test for new RPC/API | N-A | no RPC; the `docker`-tagged proofs above are the end-to-end tests |
| Pipe completeness | N-A | no new report on a command surface |
| Env var registration | Yes | The watcher's private start variable is declared with `env.MustRegister`, as the launch variable is today; the launch variable's entry is deleted |
| Doctor check for runtime dependencies | N-A | le tooling, not the daemon |
| Doctor code per problem class | N-A | le tooling; the refusal of AC-10 follows `ai/rules/user-facing-errors.md` |
| Prometheus counters/metrics | N-A | tooling |
| BGP family surface (new SAFI / capability / attribute) | N-A | not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | developer tooling |
| 2 | Config syntax changed? | No | none |
| 3 | CLI command added/changed? | Yes | `docs/architecture/testing/interop.md`: what `docker-peers` prints after a signal |
| 4 | API/RPC added/changed? | No | none |
| 5 | Plugin added/changed? | No | none |
| 6 | Has a user guide page? | No | contributor docs only |
| 7 | Wire format changed? | No | none |
| 8 | Plugin SDK/protocol changed? | No | none |
| 9 | RFC behavior implemented, changed, or newly proven? | No | none |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md`: "How It Works" step 5, "Crash-safe teardown" (the label table loses `ze.lab.launch`, the launch paragraphs go, a run watcher paragraph and its limits arrive), the labtest section. `docs/architecture/testing/runner-architecture.md`: the last paragraph of "How a suite's child processes end". `docs/architecture/testing/qemu-integration.md`: "A VM never outlives its le" and the passage that cites `Docker.CleanupOwnedOrphans` |
| 11 | Affects daemon comparison? | No | tooling |
| 12 | Internal architecture changed? | No | inside the lab client |
| 13 | Route metadata keys added/changed? | No | none |
| 14 | Prometheus counters added/changed? | No | none |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | none |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | DERIVED at implementation: `./le spec citation anchors spec plan/post-release/engineering/spec-lab-cleanup-survives-a-kill.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | the cleanup summary lines in `interop.md`; `ai/INDEX.md` where it names the labels |

## Design presentation

### What changes

A killed lab run or test binary no longer leaves containers on the shared
Docker daemon. Every process that creates lab resources starts one helper, the
run watcher, before its first create. The watcher is the same executable, in
its own session. It waits for the exit of its owner, proves that exit, then
removes exactly what that owner created: containers, networks and run-owned
image tags that carry the owner's full label set. It removes nothing of any
other run and nothing of a run that is still alive. A lost machine, and a
watcher killed with its owner, keep today's route: the next lab start reports
the leftovers and `./le test integration clean` removes them.

### Before and after

1. A `go test -tags docker` run is killed with SIGKILL while a `labtest` server runs.
   - Before: the container runs on until a person runs `./le test integration clean`.
   - After: within two minutes the container is gone. The run's watcher log holds one line that names the container as removed.
2. A lab verb is killed with SIGKILL in the middle of a scenario.
   - Before: the peers, the network and the retained image tag stay. The next lab start prints them as "to remove" and removes none.
   - After: the watcher removes all of them. The next lab start prints `interop: cleanup: no Ze lab resource on this Docker daemon`, unless another run is live.
3. `./le test integration docker-peers` is stopped with Ctrl-C.
   - Before: the verb waits for the killed tests, sweeps their containers by launch id, and prints the sweep.
   - After: the verb exits at once and says that each killed test's watcher removes its containers, and that `./le test integration clean dry` shows what is left.
4. A second session runs a lab on the same daemon while the first session's run is killed.
   - Before and after: the second session's resources are untouched.
5. The machine loses power during a lab.
   - Before and after: after the reboot the next lab start reports the leftovers, and `./le test integration clean` removes them.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Adopt testcontainers-go | O-2. It is a second Docker orchestrator beside `internal/le/interoplab` and brings the Docker SDK dependency tree |
| A reaper container on the daemon that holds a connection from the run (Ryuk's shape) | The predecessor's reasons still hold: the Docker socket mounted into a container, a privileged sidecar and an image per run. Its verdict is a silence: a connection that drops under load or when a forward flaps reads as a death, and a live run loses its resources. Its one gain is the client machine that is lost while a remote daemon lives (C-1) |
| A watcher that polls the owner's pid and start token | It works, and it is what the watcher does after end-of-file. As the only signal it needs a timer for every owner for the owner's whole life, and it finds the death one interval late |
| The checkout's `le` as the watcher of a test binary | A first call can start a launcher build, the installed `le` is built from HEAD while the test binary is built from the working tree, and an ad hoc `go test` has no `le` it can count on |
| Remove a dead run's leftovers at the next lab start | The 2026-11-06 ruling: an exited owner does not make its resources the next run's (C-2) |
| A sweep by the launcher after every child exit, not only after a signal | It covers the test timeout and nothing else: a killed launcher still leaves everything. The watcher covers both, so the launcher sweep is deleted instead of widened |
| Stop the watcher from acting on a clean exit | It needs a stand-down message and a second rule. Acting on every exit costs three empty listings and finishes a teardown that failed |

### Documents departed from

- `docs/architecture/testing/interop.md`, "How It Works", step 5: "a panic runs no teardown. The next lab start reports the leftovers." After this work: a SIGKILL or a panic is followed by the run watcher's removal; a lost machine or a watcher killed with its owner leaves leftovers that the next lab start reports.
- `docs/architecture/testing/interop.md`, "Crash-safe teardown": the two paragraphs on `Docker.ChildEnvironment`, `ZE_LAB_LAUNCH` and `Docker.CleanupOwnedOrphans`, and the `ze.lab.launch` row of the label table. After this work they are gone, and a paragraph describes the run watcher, its three conditions and its limits.
- `docs/architecture/testing/interop.md`, "A package test's own server container (labtest)": "so a sweep removes it when the test binary is killed". After this work: the binary's own watcher removes it.
- `docs/architecture/testing/runner-architecture.md`, "How a suite's child processes end": the stand-in for `Pdeathsig` is the run watcher, and the sentence on `Docker.CleanupOwnedOrphans` is gone.
- `docs/architecture/testing/qemu-integration.md`, "A VM never outlives its le": the MPLS boot, crash capture and hostname proof VMs carry the mechanisms (C-5).
- `docs/architecture/testing/qemu-integration.md`, "The docker population": the sentences on `Docker.ChildEnvironment`, the launch sweep after a signal and its wait for the killed group. After this work: the verb exits at once, and each killed test binary's watcher removes that binary's containers.

### Choices for Thomas

The spec text is written under each recommended answer.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Where the cleanup runs | (a) recommended: a helper process on the machine that runs `le`, with no container. It covers SIGKILL, panic and test timeout on Linux and on the Mac with Colima. It does not cover a client machine lost while a remote daemon lives. (b) a reaper container on the daemon: covers that case, at the costs in the Alternatives table. (c) both | |
| C-2 | Leftovers after a reboot or a lost machine | (a) recommended: as today, the start reports and `./le test integration clean` removes. (b) the first lab start after a reboot removes leftovers from before the boot by itself, which changes the 2026-11-06 ruling and the shared-daemon rule | |
| C-3 | The launcher's sweep after a signal (`docker-peers`, `live-rpki`) | (a) recommended: delete it and the launch label, since the watchers do its job. The verb then returns before the containers are gone, and no longer waits up to 10 s for the killed tests to finish exiting. The tests of the launch attribution, added on 2026-11-06, are replaced by watcher tests that carry the same claims. (b) keep it, which keeps two mechanisms for one case | |
| C-4 | The bounds | (a) recommended: proofs wait up to two minutes for the removal; the watcher gives up five minutes after the death. (b) other values | |
| C-5 | QEMU VMs that survive a killed `le` (MPLS boot, crash capture, hostname proof) | (a) recommended: this spec gives them the existing process owner and VM record, with no watcher involved. (b) move that to `spec-test-sandbox` AC-5. (c) also let the watcher stop VMs at the death on macOS | |
| C-6 | A watcher that cannot start | (a) recommended: refuse the create and name the fix, so no resource exists without its watcher. (b) warn and continue | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- every create path asks for the watcher; the watcher mode exists and only waits and logs
   - Tests: `TestEveryCreatePathStartsTheWatcherFirst`, `TestCreateRefusedWhenTheWatcherCannotStart`, `TestWatcherStartHoldsNoOwnerStream`; `TestKilledTestBinaryContainerIsRemoved` written and red
   - Verify: the watcher process is seen for each create path; A-4 and A-6 are read at the producer and their rows updated; the start cost of R-7 is measured
2. **Phase: Death proof** -- end-of-file, then the judge, with the Proving state
   - Tests: `TestWatcherWaitsForAProvedExit`, `TestWatcherModeRefusesAMalformedStart`, `TestKilledOwnerWithALiveDockerClientIsStillReaped`
   - Verify: tests fail, then pass; A-1 and A-2 confirmed or broken
3. **Phase: Removal** -- listing by run id, the `created` check, the order, the settle window, the bound, the log
   - Tests: the remaining unit tests; `TestKilledTestBinaryContainerIsRemoved`, `TestKilledLabRunIsRemovedByItsWatcher`, `TestKilledOwnerOneShotIsRemoved`, `TestLiveRunSurvivesAnotherRunsDeath`, `TestStoppedOwnerKeepsItsContainer`
   - Verify: each kill proof red with the watcher start off, then green; the `interop.md` sections change in this phase
4. **Phase: Delete the launch attribution** -- AC-14, and the reshaped `TestOwnerAndWatcherKilledFallBackToTheCleanup` after the `ze-test-judge` verdict
   - Tests: `TestDockerPeersSignalLeavesTheWatchersRunning`; the launch tests go only after the `ze-test-judge` verdict on their replacement (Functional Tests)
   - Verify: a search finds no `ChildEnvironment`, `CleanupOwnedOrphans`, `ZE_LAB_LAUNCH` or `ze.lab.launch` outside plan records; `runner-architecture.md` and `qemu-integration.md` change here
5. **Phase: VM starters** -- C-5 (a), after A-8 is read
   - Tests: `TestPlainVMStartersDieWithLe`, `TestPlainVMStartersAreRecorded`
6. **Phase: Mac proof** -- AC-16 on `colima-ze`, A-3 on the Mac, recorded in the spec

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Correctness | No removal is reachable from a timer, a failed read or an "unknown" verdict |
| Correctness | Every removal re-reads the labels of the object it removes; none acts on a listing row alone or on a name |
| Correctness | The watcher issues no `prune` and no removal of a volume, a cache tag or an unlabeled object |
| Data flow | The watcher reaches the daemon only through `interoplab.Docker` |
| Rule: no-layering | The launch attribution is gone, not disabled; one removal path, one verdict, one exact-owner predicate |
| Rule: user-facing errors | The AC-10 refusal and each log line name the problem, why, and the exact command |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| The watcher starts on every create path | `TestEveryCreatePathStartsTheWatcherFirst` |
| A killed test binary's container is removed | `./le test integration docker-peers`, with the red recorded first |
| A live run is untouched | `TestLiveRunSurvivesAnotherRunsDeath`, `TestStoppedOwnerKeepsItsContainer` |
| The launch attribution is deleted | A search of `internal` and `docs` for `CleanupOwnedOrphans`, `ChildEnvironment` and `ZE_LAB_LAUNCH` finds nothing |
| The Mac proof | The recorded AC-16 run |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Removal scope | Every removal argv carries an id the daemon gave for an object whose labels equal the started identity |
| Start record | The watcher mode refuses a start with a missing descriptor, a malformed identity or an identity that is not its parent's |
| Variable leak | The start variable is stripped from every child the lab client starts |
| Shared daemon | No command acts on an object of another run id, whatever its owner's state |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| A kill proof stays red | Check the assumption it rests on (A-1 to A-3): a broken assumption → DESIGN, with the evidence |
| A-4 finds a caller that keeps a resource on purpose | STOP. Bring the caller and the choice back before the removal phase |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The report-only start and the watcher answer one question the same way: whose resources are these. A later run may not remove an exited run's resources; the exited run's own helper may.
- A cleanup that infers a death from a deadline is the design the load on this daemon makes unsafe. The inherited descriptor turns the death into an event, so the only timers left run after the death.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The watcher is a process on the client, started by the run | A reaper container on the daemon | Owner facts exist only on the client, and a container needs the socket, an image and a connection whose loss it must read as a death |
| The death is end-of-file on a descriptor only the owner holds, confirmed by the existing judge | A heartbeat; a connection; pid polling alone | A kernel fact cannot be late in the wrong direction. The judge stays the one liveness rule |
| The removal test is full label equality with the started identity | A filter on the run id alone; a "gone" verdict on each resource | A copied or partial label set never passes, and the watcher never judges a run it was not started for |
| The watcher acts on every exit | Only on an abnormal exit | One rule, no stand-down message, and a failed teardown gets finished |
| The watcher is the owner's own executable | The checkout's `le`; a dedicated binary | Same code version as the creates it undoes, no build, and it exists wherever the owner runs |
| The launch attribution is deleted | Keep it as a second route | It has nothing left to remove once each child has a watcher |
| The start inspection and the explicit cleanup stay | Replace them too | They cover what dies with the machine or with the watcher |

## Known Limitations
- A client machine that is lost for good while a remote daemon lives leaves resources that other machines report and never remove. C-1 (b) is the only design that covers it.
- After a power loss or a reboot the leftovers wait for `./le test integration clean` (C-2).
- A create that lands after the watcher's last listing waits for the explicit cleanup (R-5).
- Volumes are outside the watcher as they are outside the cleanup. A killed Compose proof's containers and network are removed; its named volume stays, and a later proof run names it with its removal command (`Docker.ComposeProofVolumes`).
- On macOS a VM that outlives a killed `le` is stopped by the next QEMU run, not at the death (C-5).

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
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test (N-A: Scope is tooling)
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests and `./le test integration docker-peers`. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit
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
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/engineering/spec-lab-cleanup-survives-a-kill.md` only, in the same `./le commit create` script (commit A preserves the spec in history)
