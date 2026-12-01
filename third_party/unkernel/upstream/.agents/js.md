# The SDK (`js/`, npm `unkernel`)

The SDK is the host runtime, shared by the CLI, the page and npm users.
README.md documents its public API. This file covers the rules and the
parts that are easy to get wrong.

## Rules

- Node 24 runs the sources directly (`node js/cli.ts`,
  `node --test test/*.test.ts`). `pnpm install` is needed only for
  `pnpm typecheck` (`tsc`, TypeScript 7) and `pnpm build` (obuild).
- `test/api.test.ts` runs its tests concurrently (one per core,
  `UNKERNEL_TEST_CONCURRENCY=1` for one at a time). Boot with
  `boot(t, opts)`, so that each test stops only its own kernels. Tests that
  can share one kernel's boot options go in a `describe` with
  `{ concurrency: 1 }` and `sharedKernel()`. A test that changes a global
  (`crossOriginIsolated`) goes after the concurrent suite. The two 9p
  suites are the longest, since their tests run in order.
- Use TypeScript's erasable syntax only (no enums, namespaces or parameter
  properties), relative imports with `.ts`, `import type` for types, and
  tabs. Every file starts with the SPDX MIT header and a copyright line.
  There are no runtime dependencies.
- `js/core/` must stay universal: no `node:` imports and no DOM-only APIs
  without a guard. Node-only code goes in `js/node/`, browser-only code in
  `js/web/`.
- Nothing may import `js/node.ts` or `js/web.ts` (the CLI uses
  `js/node/platform.ts`). Rolldown moves an entry module that another
  entry imports into a shared chunk, which would break the kernel URL
  below.
- The page builds from these sources (`web/src/sdk.ts`), so SDK changes
  reach it without `pnpm build`.

## Build (`pnpm build`, `build.config.ts`)

- Entries `js/node.ts`, `js/web.ts` and `js/cli.ts` become `dist/*.mjs`
  and `.d.mts`, with shared code in `dist/_chunks/`. A copy of
  `vendor/build/bundle/unkernel.wasm` (the base bundle) goes along as
  `dist/unkernel.wasm` (export `unkernel/unkernel.wasm`), and the build
  fails if the bundle is missing. `js/unkernel.wasm` is a symlink to that
  bundle. No distro image is in the package (Distro images, below). The
  guest GL renderer, `vendor/build/gl-wasm/virgl.mjs` and `virgl.wasm`
  (`gl/wasm/build.sh`; `UNKERNEL_GL=dir` takes another build), goes along
  the same way as `dist/virgl.mjs` and `dist/virgl.wasm` (exports
  `unkernel/virgl.mjs`, `unkernel/virgl.wasm`; `js/virgl.mjs` and
  `js/virgl.wasm` are symlinks), and the build fails without it. Guest
  Vulkan's SPIR-V translator, `vendor/build/vk/kwvk-naga.wasm`
  (`vk/naga/build.sh`; `UNKERNEL_VK=file` takes another), goes along as
  `dist/kwvk-naga.wasm` (export `unkernel/kwvk-naga.wasm`), with a warning
  instead of a failure where it is missing; the web entry finds it with
  `new URL("./kwvk-naga.wasm", import.meta.url)` and imports the renderer
  (`vk-host.ts`, `vk-shader.ts`) dynamically, so they are chunks of their
  own that only `createKernel({ vk })` loads.
- The build checks that `dist/web.mjs` reaches no Node built-in, that
  each entry (not a shared chunk) computes
  `new URL("./unkernel.wasm", import.meta.url)`, and that `dist/node.mjs`
  and `dist/cli.mjs` compute the package root (`new URL("..",
  import.meta.url)`, for `fetchDistro()`) themselves. `dist/web.mjs` (not a
  chunk) computes `new URL("./virgl.mjs", import.meta.url)`, no entry
  imports `virgl.mjs` statically (only `createKernel({ gl })` imports it,
  by that URL), `dist/web.mjs` computes `new URL("./virgl.wasm",
  import.meta.url)` too, which it hands to virgl.mjs (`locateFile`) so
  that bundlers, which copy virgl.mjs as an asset without looking inside,
  emit virgl.wasm as well, and `dist/virgl.mjs` finds `virgl.wasm` next to
  itself (for `gl.module` without `gl.wasm`).
- It inlines the kernel workers (Packaging, below) and the CPU workers
  (`js/node/cpu-entry.ts`, started by `js/node/cpu.ts`, and
  `js/web/web-cpu-entry.ts`, started by `js/web/cpu.ts`; CPU threads,
  below) and checks that `dist/node.mjs` and `dist/cli.mjs` carry the
  Node kernel and CPU workers and `dist/web.mjs` the web ones (and not
  the others), and that no dist file mentions `worker-entry` or
  `cpu-entry`. Each CPU worker is inlined into its platform's kernel
  worker bundle too (`nested` in WORKERS), since in worker mode that
  worker starts the CPUs. The WASI program workers (`js/node/wasi-entry.ts`
  started by `js/node/wasi.ts`, `js/web/web-wasi-entry.ts` started by
  `js/web/wasi.ts`; WASI programs, below) are inlined the same way, into
  the Node entries and the web entry, and no dist file may mention
  `wasi-entry`.
- Test the built package with `node dist/cli.mjs` and
  `UNKERNEL_DIST=1 node --test test/api.test.ts`, which imports the package
  by its own name.

## Behaviour to keep

- `createKernel()` (`js/core/instance.ts`) wraps the `Kernel` class
  (`js/core/kernel.ts`: imports, JSPI, IRQs). With no `kernel` option it
  loads the bundle, with no `distro` it boots the base shell
  (busybox, the kw tools, kwtty; kernel/guest.md), and with no `net`
  option there is no network device. Nothing in `createKernel()` downloads
  a distro: the caller passes one (`fetchDistro()` on Node, a URL in
  browsers).
- Programs run in a running guest through `vm.spawn()` and `vm.exec()`
  (kwtty, below; over vsock, which is on unless `vsock: false`), on a pty
  or on pipes; `vm.connect()` and `vm.fetch()` reach TCP servers on the
  guest's loopback through kwtty too. The other channels are the hvc0
  console, vsock streams to guest programs that listen or connect
  themselves, host file systems mounted over 9p (`mounts`, `vm.mount()`;
  below), and guest shmem files (`shm` option). kwtty is the only guest
  service; there is no other guest agent (kw9p is a one-shot program that
  kwtty runs, and kwcmd, the process of a host command, `commands.ts`,
  connects to the host by itself). A one-shot program can be the init (`rdinit=`).
- `stop()` parks the kernel at its next suspension point (kernel.md,
  Tasks). The guest gets no shutdown, so prefer typing `poweroff`.
- `sync()` (`Kernel.requestSync()`) raises IRQ 4 and resolves true once
  every persistent disk has completed a flush issued after the call, or
  false after the timeout (3 s by default). It then clears the bit itself,
  because a kernel without IRQ 4 never does. Host file systems need no
  sync: each guest write(2) reaches the handler before it returns.
- Snapshots (`js/core/snapshot.ts`; kernel/parking.md), inline and in
  worker mode (Worker mode below). `KernelInstance.snapshot({ stop })`
  (`Kernel.snapshot()`) raises IRQ 8 and, when the kernel calls `wasm_snapshot_point` at its consistent
  point, copies the memory (without the pages the kernel reports free,
  `copySnapshotMemory()`: they stay zero, and `KernelSnapshot.freeBytes`
  says how much was left out) and seals every disk. It resolves with a
  `KernelSnapshot` (the whole memory, the kernel's `linux_banner` as its
  fingerprint, the guest's monotonic time, the console size, unread
  console input, the CPU count (`cpus`), each disk's `DiskSnapshotState`,
  the other devices' `DeviceSnapshots` and the host's detachable terminal
  sessions, `ttys`) once the disks are durable.
  With `dropCaches` (the default with `stop` or `commit`, so for every
  snapshot the machine stops at; false for one it runs on from) it raises
  IRQ 11 in the same write, and the kernel syncs and drops its file caches
  on the way, so they are not saved (parking.md, Caches).
  Without `stop` the guest keeps running; `stop: true` calls
  `Kernel.stop()` inside the import, so no task runs after the copy on
  CPU 0; with several CPUs the others run on until their threads end, but
  the exit has closed the console ring, so nothing they write comes out,
  and every device is CPU 0's. The copy of an SMP kernel's shared memory
  is an ordinary ArrayBuffer (transferable in worker mode), except that a
  snapshot memory of 2 GiB or more (copied or decoded) is on a growable
  SharedArrayBuffer where there is one (`newSnapshotMemory()`): Chrome
  neither allocates nor posts a plain ArrayBuffer that large, and a shared
  one crosses threads without a copy.
  `snapshot({ commit, commitTimeoutMs })` (`SnapshotOptions`) is the safe
  way to suspend: `wasm_snapshot_point` is a JSPI suspending import, and
  for a commit `Kernel.holdForCommit()` returns a promise, so the kernel
  stays at its consistent point (every task parked, on SMP every other CPU
  held) while the host waits for the disks to become durable and then for
  `commit(snapshot, signal)`. Resolved: the kernel stops there (the
  import's promise never settles; exit "stopped after a snapshot") and
  snapshot() resolves. Rejected, thrown, past `commitTimeoutMs` (default
  30 s of awake time, `awakeTimeout()` in snapshot.ts: steps of 1 s, each
  counting at most 2 s however late it fired, so a frozen page or worker
  does not use it up), or a disk that failed to become durable: the import
  answers 0 and every task resumes as after a snapshot without `stop`, and
  snapshot() rejects with `SnapshotCommitError` (`timedOut`); `signal`
  aborts, and a commit that stored something then should remove it.
  `hold(snapshot, signal)` (with `commit`) replaces the stop after a
  successful commit: the kernel stays at its consistent point, with no
  timeout, until the value it returns settles: "continue" goes on as after
  a snapshot without `stop` (the stored snapshot is stale from then on),
  "stop", anything else or a rejection stops there; snapshot() resolves
  with the snapshot once the hold ends, also when the kernel ends meanwhile
  (`signal` aborts; the snapshot is good). While it waits the guest runs
  nothing and the host only queues (frames, input, vsock packets; host
  terminal sessions stay connected); `sync()` answers at once with whether
  the seals became durable (`Kernel.heldDurable`), since nothing was
  written after them. When it goes on (a failed commit, a hold's
  "continue") its clocks have advanced by the wait, as for a virtual
  machine its hypervisor paused: the monotonic clock is the host's, so it
  jumps by the wait, timers that expired meanwhile fire, and the wall clock
  (which the kernel carries on from its monotonic clock) stays the host's;
  if the host's wall clock moved more than its monotonic clock over the
  wait (`HOLD_CLOCK_LAG_MS`: a device that slept), `Kernel.advanceClock()`
  moves the guest's monotonic clock on by the difference, on every CPU
  (`CpuInit.clock`, a shared copy of `epochMs`), so its wall clock stays
  right. Making the hold invisible to the monotonic clock, as a restore
  does, would leave the wall clock behind by the wait: the kernel reads the
  host's wall clock only at boot and in a restore's kwparkd work. No kernel
  warning comes of the jump (no RCU grace period is in flight at that
  point and every CPU is idle; the build has no soft-lockup, hung-task,
  workqueue or clocksource watchdog): `test/api.test.ts` holds for a
  simulated 6 h (a wall clock of the test's own, `Kernel.wallClock`) on 1
  and 2 CPUs and finds nothing in `dmesg` 25 s later; holds of 5.5 min on
  1 and 2 CPUs (`UNKERNEL_TEST_HOLD_MS`) and a 5 min hold on 4 busy CPUs
  (a scratch script, worker mode) likewise (2026-11-20). Held CPUs poll
  their round every 1 ms (`KW_PARK_POLL_NS`): that 4-CPU hold cost the
  Node process 2.4% of one core. A second
  snapshot meanwhile is refused ("one is in progress"). Host writes to shm exports during the
  wait are not in the snapshot. A snapshot asked for when the kernel ends
  before its consistent point rejects. It rejects when a disk cannot be in a
  snapshot, when a task does not park (the error names it), when block,
  net, vsock or shm queues are not empty at that point, or a 9p request
  is in flight (`VsockDevice.blocker()`), and while a mount or unmount
  runs (`MountTable.snapshotBlocker()`; in worker mode also while anything
  is mounted, unless the snapshot has `commit`: Host file systems below).
  `createKernel({ restore })` checks the CPU count
  (`snapshotCpuMismatch()`: every task resumes on the CPU it ran on, so a
  snapshot needs exactly its own count; `cpus` defaults to the
  snapshot's, which also picks the bundle's SMP kernel, and a platform
  that gives fewer CPUs rejects in `Kernel.boot()`), the disks
  (`snapshotDiskMismatch()`) and the devices (`snapshotDeviceMismatch()`:
  display, sound, soundIn, camera, vsock, shm, network and gpu each configured as when saved,
  the network with the same MAC, since the restored kernel has exactly the
  drivers it had); a mismatch rejects naming it, with no fallback. A UP
  snapshot on the SMP kernel or the reverse fails the fingerprint check.
  It then instantiates the same build (CPU 0 only), copies the memory in
  and enters `kw_resume`; the kernel starts the other CPUs again
  (`wasm_cpu_start`), and each CPU thread of a restored kernel enters
  `kw_secondary_resume` (`CpuInit.resume`; CPU threads, below).
  `WasiHost.monoOffset` keeps the guest's monotonic clock going from the
  saved value, on every CPU (`CpuInit.epochMs` is taken from it).
  `encodeSnapshot()`
  leaves out zero 64 KiB chunks (4 KiB pages would save another 6%,
  2026-11-15, so the format stays). Its JSON header has `cpus`; a file
  without it (from before SMP snapshots) decodes as one CPU. `snapshot()` is on `KernelHandle`.
  The CLI's `{save=FILE}`, `{suspend=FILE}` (`--input` tokens) and
  `--restore FILE` (whose `--cpus` defaults to the snapshot's, so an SMP
  snapshot runs in worker mode) are the test hooks; `test/api.test.ts`
  round-trips a shell through one, one with a data disk, and a machine
  busy on 4 CPUs (several snapshots while it runs, a restore, a snapshot
  of the restored one restored again), and `snapshot({ commit })` with a
  data disk inline and in worker mode (a rejected, a throwing and a
  timed-out commit leave it running with its tasks, clocks and disk; a
  committed one stops and restores; the held snapshot of a failed one is
  refused once the disk changed), and `snapshot({ commit, hold })` with a
  data disk and a detachable and a plain terminal session, inline and in
  worker mode (continued: the same tasks and sessions, input queued
  meanwhile, clocks as above, the disk written after; held then stopped,
  and held while the kernel ended, each restored in a new kernel).
- Disks in snapshots (core/block.ts, data-disk.md): disks are not copied.
  `BlockDevice.snapshotState()` gives a disk's identity, write generation
  and (files) a stamp; `snapshotSeal()`, called at the consistent point,
  makes the content durable and starts a new generation at the next
  write. The generation goes up before the first write after the disk is
  opened and after each seal, so a restore accepts a disk only if nothing
  wrote it since the snapshot: not the guest running on, not a later boot,
  not another program. CowDisk with a store saves the generation in the
  same transaction as the blocks (`OverlayStore.save()`'s `meta`;
  `StoreIndex.gen` and `uid`); its seal takes the dirty blocks
  synchronously (no flush can be queued: nothing is in flight) and saves
  them as the next save in the chain, so later guest writes go to later
  saves. OpfsDisk keeps it in its header, written and flushed before the
  first write of each generation; its seal flushes every written extent
  synchronously; its identity is a CowDisk store's of the same name
  (`store kwdisk:<name> <identity> uid=<uid>`), so a disk copied between
  them with its uid and generation (`migrateDataDisk()`) resumes the same
  snapshot. FileDisk keeps it in `<image>.kwsnap` (`{"uid", "gen"}`, created
  by the first snapshot that includes the image, then rewritten and
  synced before the first write of each generation); the image's size and
  mtime are the stamp. A CowDisk without a store can be in a snapshot only
  while unwritten and over a base with an identity (FileBase: path, size,
  mtime; HttpBase: URL, size, ETag). A disk without these methods (a
  custom BlockDevice) makes `snapshot()` reject. The distro image
  (Disks, below) is the snapshot's first disk; its identity is its
  content (`DistroDisk`), with the underlying disk's stamp.
- Devices in snapshots (`Kernel.saveDevices()`/`restoreDevices()`): each
  host class has `saveState()` and `restoreState()` for what the kernel
  told it once and does not tell a restored host again. A key in
  `DeviceSnapshots` means the device was configured; null means its
  driver had not started (it then starts after the restore, as at boot).
  Host-only, except vsock:
  - display: the attachment (address, mode, the size offered);
    `restoreState()` reports it to `onDisplay` again. The pixels are in
    the memory.
  - input: the open mask, unread events, and the keys and buttons the
    guest saw pressed; the restore releases those (the host's keys are
    not held in the new session) and reports the open state to `onInput`.
  - sound: the stream state; the restore replays open, prepare and start
    to the sink. The kernel's timer goes on on the guest's clock, which
    the restore continues.
  - soundIn: the capture stream's state, replayed to the source the same
    way (a page's microphone is asked for again if a program was
    recording).
  - camera: the running stream (format, size, rate; for H.264 its bitrate
    and key interval) and the compressed formats the kernel offers,
    replayed to the source as a start (a page's camera is asked for again
    if a program was streaming; an H.264 stream gets a new encoder, so the
    guest's next chunk is a key frame); the kernel's frame timer goes on
    on the guest's clock. A restore is refused when the source does not
    make a compressed format the snapshot's kernel offers
    (`CameraHost.restoreMismatch()`, in `Kernel.boot()`).
  - shm: the exports and their page runs (the kernel keeps the pages
    held), so `openId()` works again; exports the old host opened stay
    held in the kernel until closed by id.
  - gpu: kwvirtio's transport state (status, features, each queue's ring
    addresses and next available index); the device model has nothing to
    keep, since a snapshot is refused while it holds resources (virtio and
    virtio-gpu, below).
  - vsock: the guest CID and `rx_max`; the restore replays `onVsockInit`.
    Connections do not survive, except host file systems' (`mounts`,
    below): after a restore the kernel resets every connected socket the
    host does not keep (kwvsock's park restore notifier asks
    `wasm_driver_vsock_keep`, answered from `VsockDevice.keep`, kernel/parking.md),
    so kwtty's programs, `--forward` and `connect()` relays and guest
    clients end, and listeners stay; detachable terminal sessions are kept
    by kwtty for `attach()` (Programs on a pty, below). The CLI's `--forward` listeners and
    the SDK's `vsock.listen()` are the new host's own.
  - serial: the port count and which ports the guest had open, which the
    restore hangs up (no port state; not checked against the restoring
    machine; Serial ports, below).
  - network: the MAC kwnet got; the restore calls `NetDevice.attach()`
    again. The stack keeps no state across it: a guest TCP segment of an
    old flow gets an RST (`NetStack`, no such connection), so a flow ends
    at its next send; an idle one lingers until the guest's own timeouts.
    DHCP and ARP need nothing (fixed addresses and gateway MAC).
  `test/api.test.ts` restores glimmer mid-test (picture, open devices,
  stream, a key) and a machine with network and vsock (old sessions end;
  wget, exec() and fetch() work after).
- Host file systems in snapshots (mounts.ts, 9p.ts; in worker mode with
  `commit`, below): inline the 9p server runs on the kernel's thread, so
  `VsockDevice.saveState()` saves the mounts at the snapshot point
  (`VsockSnapshot.mounts`: `MountTable.save()`). Every guest task is
  parked and a 9p request holds its task (killable wait) until answered,
  so the sessions are quiet
  there; one that is not (`MountTable.snapshotBusy()`, through
  `VsockDevice.hostBusy`) makes the snapshot point busy. Per mount: its
  path, read-only flag, export name, the vsock connection's ports and
  credit counters (`Connection.saveState()`), msize and the fids (path,
  type, for an open file how it was opened and its qid.path, a directory
  listing being read). The files are not copied: `createKernel({
  restore, mounts })` must give a file system for each saved path,
  read-only as saved (`snapshotMountMismatch()`, checked before boot;
  `vsock.raw` refuses such a snapshot). Before the kernel
  runs, `MountTable.restore()` serves each under the saved name on the
  connection `VsockHost.adopt()` takes over, opens the open files again
  by path (`Session.restore()`) and sets `VsockDevice.keep` (in worker
  mode on the owner, before it posts "boot": `WorkerBootSpec.vsockKeep`
  reaches the worker's device through its `vsock.raw.keep`); other given
  mounts are mounted once the kernel runs. A file gone, another file now
  (another qid.path), unlinked or replaced by the guest while open
  (`Fid.orphan`; also when a hard link still names it, since the restore
  opens by the fid's path), or not opening within the request timeout
  leaves its fid stale: its reads, writes, getattr, setattr and fsync answer ESTALE
  ("Stale file handle" in the guest). A MemoryFs passed again keeps the
  guest's changes; a new one has its own content, which the guest sees
  within 1 s, as any host change. `test/9p.test.ts` saves and restores a
  session on a real VsockHost (GuestVsock: the guest's end of the vsock
  protocol), and `test/api.test.ts` a process with files open on a nodeFs
  mount, and a MemoryFs mount, across a restore.
- Any host that instantiates the kernel itself must provide the three
  `unkernel.kw_host_jit_*` imports (caps returning 0 is enough), and the
  display, input, sound, camera, vsock, shm, virtio and serial imports (kernel/devices.md;
  `_init` returning -1 is enough, `wasm_driver_virtio_init` 0, as `test/wasi-node.ts` does, which also answers
  `wasm_driver_vsock_keep` with 0). `Kernel.imports()`
  fills a missing import with a stub that throws when called, so an old
  host on a new kernel traps at that device's init.
- Display, input and sound (`js/core/display.ts`, `input.ts`, `sound.ts`)
  are off unless asked for; `display` also enables the evdev devices.
  Presses and motion are queued only while a program has the device open;
  a release always goes through if the guest saw the press, and keys still
  down when the device closes are released, so nothing sticks. Sound's
  `onChunk` returns the frames the sink has queued, which the guest sees
  as delay. The CLI's `--display`, `--sound`, `--sound-wav` and the
  `--input` tokens are the test hooks (`--help`).
- Capture (`soundIn`, a `SoundSource`, sound.ts; it implies the card):
  mono samples in [-1, 1] (a stereo stream gets each on both channels,
  U8 or S16_LE as the stream asks), pulled with `read(out, rate)` from inside the
  kernel's read import, or written by the source into the capture ring
  it gets with `onRing()` (`sound-in-ring.ts`, described at its top: mono
  Float32, one producer; the kernel's side sets its rate while a stream
  runs and paces what it delivers: it waits for `CAPTURE_TARGET_S` after
  a start and after running dry, and drops the oldest above
  `CAPTURE_MAX_S`). What the source does not have, the kernel fills with
  silence. Inline, a source with `onRing` gets a ring where shared memory
  works (Node, a cross-origin isolated page) and the import reads it
  there. The CLI's `--sound-in-wav FILE` and `--sound-in` (a 440 Hz
  tone) are the test hooks; `test/api.test.ts` records a known signal
  with kwrec (`guest/src/test/kwrec.c`, ALSA's ioctls) and `/dev/dsp`:
  sample for sample from a `read()` source inline; in worker mode (shared
  and messages) and from a producer on its own clock (`onRing`) as
  stretches of the signal in order (under the test's load the owner's
  thread, which pulls a `read()` source, runs late, which gives silence or
  skips; the `onRing` producer runs on a thread of its own, as a worklet
  does); and across a snapshot. A capture still open when the kernel ends
  closes at the source (`SoundHost.closeCapture()`, and the owner's
  `SoundInBridge` in worker mode), as the camera stops, so a page's
  microphone goes off at a Suspend or Reboot.
- `createAudioIn()` (`js/web/audio-in.ts`, described at its top; exported by
  `js/web.ts`, used by the page) is the microphone source: getUserMedia
  (`js/web/user-media.ts`, shared with other devices that read the user's
  media) at the guest's first capture start only, an AudioContext at the
  stream's rate and a capture worklet (`CAPTURE_WORKLET`, a string) that
  writes the ring, or posts chunks without shared memory; the tracks stop
  when the guest closes the device or the kernel ends. `test/audio-in.test.ts` (in `pnpm
  test:audio`) runs the worklet and the source on stand-ins;
  `node test/mic-check.mjs` records Chromium's fake microphone on the page.
- Camera (`camera`, a `CameraSource`, camera.ts; kernel/devices.md,
  kwcam): `onStream(format | null, chunks?)` at the guest's STREAMON and STREAMOFF
  (or close, or the kernel's end), and `read(out, format)`, pulled from
  inside the kernel's frame import at the stream's rate, which writes the
  current frame in the stream's format and size (`camera-pixels.ts`: I420,
  NV12 and YUYV, BT.601 limited range, the conversions from RGBA and 4:2:0, the
  test pattern) or returns false, and the kernel delivers a black frame.
  `true` gives black frames. Inline `out` is the guest's buffer in kernel
  memory. With the va option too, `CameraFrameStore` (camera.ts, on the
  source's thread, with the VA host) gives each frame an id (16 random
  bytes) that the frame import writes into the kernel's record of the
  buffer, and, once a VA-API driver has named a frame in the stream, keeps
  the NV12 frames given to the guest (its own copies, the 16 newest) and
  the newest one's VideoFrame from `lastFrame()` (optional on a source:
  the VideoFrame whose planes the last `read()` wrote exactly), so the
  encoder takes a camera buffer's frame without its pixels (va.md, Camera
  to encoder); a stream's start or stop forgets them. No va option, YUYV or
  I420, or a camera that is `true`: no ids, nothing kept. The CLI's `--camera` (`patternSource()`: scrolling bars and the
  frame number; `--camera=h264` also H.264, below) is the test hook; `test/api.test.ts` streams it with kwcap
  (`guest/src/test/kwcap.c`, V4L2 MMAP and read()) in YUYV, NV12 and I420,
  inline and in worker mode (shared and messages): every frame is one the
  source made, bit for bit (inline in order, one each; in a worker the
  owner's clock may give one twice or skip one), at no more than the
  stream's rate; black frames without a source; and a restore while
  streaming. `test/camera.test.ts` (`pnpm test:camera`) checks the
  conversions, the mailbox, the imports and `createCamera()` on
  stand-ins; `test/va-camera.test.ts` (in `pnpm test:va`) the store, the
  ids through the import and the mailbox, and the encoder's input.
- Compressed camera streams (H.264; camera.ts and camera-chunks.ts,
  described at their tops): a source that encodes says so in
  `compressed` (read at the kernel's camera init, after `prepare()`,
  which `createKernel()` awaits for at most 3 s before the boot, inline
  and on the owner in worker mode, so a page can probe its encoder), and
  only then does kwcam offer the format (the init's bits). At a
  compressed start `onStream()` gets a `CameraChunkSink`: the source
  pushes Annex B access units as its encoder gives them (`push(data, key,
  at?)`, `at` the capture time on `CHUNK_CLOCK`), a key frame with SPS and
  PPS first, no B-frames; `keyFrame()` asks it for a key frame (the
  guest's FORCE_KEY_FRAME, or chunks dropped), `onControls(format)` gives
  the guest's new bitrate or key interval. Every chunk reaches the guest
  once, in order: a CameraChunkQueue on the kernel's thread (inline), in
  worker mode the chunk ring (a SharedArrayBuffer of 4 MiB, records that
  never wrap, the stream's generation in each; made only for a source
  with `compressed`) or "camera-chunk" messages into a queue on the
  worker; "camera-key" and "camera-controls" go back as messages. The
  drop rules (ChunkGate): a stream starts at a key frame; more than 32
  chunks or 4 MiB waiting (a guest that does not take them), or a chunk
  larger than the guest's buffers, drops it and everything after it up
  to the next key frame, which is asked for (again when a key frame is
  dropped, at most every 200 ms); the newest are dropped, what waits is
  delivered. The frame import writes the chunk, its flags and age into
  the kernel's `struct kwcam_chunk`, or answers 0; stats: `camera.chunks`
  (pushed, key frames, delivered, dropped, too large). The CLI's
  `--camera=h264` is `patternSource({ h264: true })`: camera-h264.ts
  H264Pattern, a valid Constrained Baseline stream made without an
  encoder (grey, the frame number and a moving block in I_PCM macroblocks,
  the rest skipped; any size), frames by the clock (a late timer gives the
  ones it missed, each with its capture time), a key frame every key
  interval and when asked. `test/api.test.ts` streams it with `kwcap
  h264` inline and in worker mode (shared and messages): every chunk the
  source's, bit for bit, with its size and key flag, in order, once;
  key frames where the GOP control and a forced key frame put them;
  read(); a stall of the guest that drops chunks only up to a key frame;
  and a restore mid-stream that goes on at the new source's key frame
  (a source without H.264 refused). `test/camera-h264.test.ts` (in `pnpm
  test:camera`) checks the stream, the Annex B helpers, the queue and the
  ring, CameraHost's compressed import, the encoder driver and
  `createCamera()`'s H.264 on WebCodecs stand-ins.
- `createCamera()` (`js/web/camera.ts`, described at its top; exported by
  `js/web.ts`, used by the page) is the browser's camera: getUserMedia
  (`user-media.ts`) at the guest's STREAMON only, with the stream's size
  and rate as ideal constraints; frames from MediaStreamTrackProcessor
  where there is one (Chromium), else a `<video>` element with
  requestVideoFrameCallback (or a timer) and `new VideoFrame(video)` where
  WebCodecs exists. A 4:2:0 frame of the stream's size is copied out with
  `VideoFrame.copyTo()`: straight into the guest's layout where it is the
  stream's format (an I420 frame into I420, NV12 into NV12: no repack),
  else repacked (NV12's chroma split for I420, I420's interleaved for NV12,
  either to YUYV); anything else is drawn into a canvas
  of the stream's size (cropped from the centre to its aspect) and
  converted from RGBA. The planes are copied as they are, whatever the
  frame's colour space (a BT.709 camera's pixels reach the guest, which
  kwcam tells BT.601). At most one frame per interval is converted;
  `read()` copies the newest. The tracks stop at STREAMOFF. A refusal or
  no camera gives black frames (asked again at the next start). H.264
  (`camera-encoder.ts`, described at its top; `h264: false` turns it off):
  created, the camera probes `VideoEncoder.isConfigSupported` at kwcam's
  three sizes (Constrained Baseline, Main, High; prefer-hardware, then
  no-preference) and offers H.264 (`compressed`) only where every size
  has a configuration; an H.264 stream gets a `CameraEncoder` that the
  track's VideoFrames go to from either path, unconverted (wrapped with
  the stream's timestamps; one of another size drawn into the stream's,
  cropped from the centre), `latencyMode: "realtime"`, `avc: { format:
  "annexb" }`, the codec string at the level the size, rate and bitrate
  need; black frames through the same encoder at the stream's rate until
  the camera runs (asking, refused, none, the track ended or stalled for
  a second), the first camera frame then at once and a key frame; while it
  runs, a frame the camera is late with (none three quarters of an
  interval past its time: warming up, slower than the stream, a busy
  page) is its last frame again (`repeated`), so chunks come at the
  stream's rate from STREAMON on (the timer ticks four times an interval;
  a repeat waits 1.75 intervals after the frame before it at most). Black
  frames are tagged with the camera's colour space as last seen (any
  stream of this camera, or the `colorSpace` option; `onColorSpace` hears
  a new one, which the page keeps, web.md), BT.709 limited before any
  (`DEFAULT_COLOUR`), Y 0 for full range: Chromium's encoder writes each
  frame's colour space into the SPS's VUI and starts a new SPS (a key
  frame, asked for or not) where it changes (OpenH264 in Chromium 151,
  2026-11-29), which made a stream's SPS change when the camera started
  (smpte170m black, BT.709 on a Mac's camera: ffmpeg's `-c:v copy` took
  whichever came first, mpv reconfigured its VO mid-stream); a camera of
  another colour space than the one known changes it once, at its first
  frame; a key
  frame every key interval and when asked; a key frame without SPS and
  PPS gets the last ones; an encoder error or reclamation makes a new one
  (a failed configuration the next rung; after three failures in a row a
  second's pause), what it held lost and the stream going on at a key
  frame. Each chunk's capture time is its frame's timestamp.
  `currentFrame()` is the newest VideoFrame (the camera's: clone it to
  keep it). `lastFrame()` is the VideoFrame the last `read()`'s pixels
  were copied from plane for plane (a 4:2:0 frame of the stream's size),
  for the VA-API encoder's camera path (va.md); the camera keeps a clone of
  each converted frame for it only once it was asked for. `node test/camera-check.mjs` streams Chromium's
  fake camera on the page.
- `createAudioOut()` (`js/web/audio.ts`, described at its top; exported by
  `js/web.ts`, used by the page) is the Web Audio sink. It creates no
  AudioContext before the page may start sound, and holds what plays until
  then. The worklet is a string (`AUDIO_WORKLET`, a Blob URL module), so it
  needs nothing from a bundler and must not refer to the module around it.
  `test/audio.test.ts` (`pnpm test:audio`) runs the worklet and the sink on
  stand-ins for Web Audio.
- `KernelHandle` (instance.ts) is the surface shared by `KernelInstance`
  and `WorkerKernel`; a new device member goes there.
- `Kernel.boot()` retries with the other memory type if instantiation
  fails, so `jit.ts` and the imports read the memory and its type at call
  time.

## Worker mode (`createKernel({ worker: true })`)

- Works on Node and in browsers, with disks, network, display, evdev,
  sound, the camera, vsock, shm, serial ports and USB. Owner side `js/core/worker-host.ts`
  (`WorkerKernel`), worker side `js/core/worker-serve.ts` (`serveKernel()`,
  which calls `createKernelOn()`, so defaults, progress and errors match
  inline mode), messages `js/core/worker-protocol.ts`; all universal, no
  DOM. Bindings (`Platform.spawnWorker`): Node `js/node/worker.ts` and
  `worker-entry.ts`; browsers `js/web/worker.ts` (a module Web Worker) and
  `web-worker-entry.ts`, with `js/web/platform.ts` (shared by `js/web.ts`
  and `web/src/sdk.ts`). `autoMemoryMiB()` reads `navigator`, so it runs
  on the owner's thread and goes in the boot message.
- Types: `worker: true` gives `WorkerKernel`, none or false
  `KernelInstance`, a boolean `KernelHandle`. The option is its own
  interface, `WorkerOption`, not part of `CreateKernelOptions`, so code
  passing plain `CreateKernelOptions` (`web/src/sdk.ts`) still gets
  `KernelInstance`. `WorkerKernel` has no `kernel`; its `stats()` and
  `disks` (`DiskState`) are the worker's latest snapshot (every 500 ms and
  at exit), with `uptimeMs` brought up to date.
- Kernel loading: `createKernelInWorker()` spawns the worker and, while
  it starts, compiles the kernel on the owner's thread
  (`loadKernelModule()`: compileStreaming for URLs, a file read on Node)
  and posts the `WebAssembly.Module` in the boot message, so the
  `worker` progress stage may come before, during or after `compile`,
  `download` and `compiled`. If posting the Module throws and the source
  was a location or bytes, the worker gets those and loads the kernel
  itself (a `[host]` log line); this path has never run, since no such
  engine is known. `compileInWorker: true` always sends the location (an
  absolute URL via `Platform.absoluteUrl`) or transferred bytes; the
  initrd always goes that way. The worker never uses its own
  `import.meta.url`. `load.ts` tests for a URL or path before `instanceof
  Response`: on Node the first touch of `Response` loads undici (~23 ms).
- Messages (`worker-protocol.ts`) are objects tagged with `t`; each side
  ignores unknown tags. The worker's first message is `ready` (with
  whether it has JSPI; a missing JSPI is a `boot-error` of stage
  "support"). With the shared transport the owner sends no `input`,
  `resize`, `evdev` or (while a frame buffer exists) `frame-want`.
- Console output from a worker is posted once per microtask, so only when
  the kernel suspends. Posting every write made `seq 1 200000` take 38 s
  instead of 6 s; keep the batching. With more than one CPU and the shared
  transport it does not come this way: the owner reads the console ring
  (CPU threads, below).
- `ConsoleOutput` (`output.ts`, the `output` stream and `onOutput()` of
  both modes) keeps up to 1 MiB for a stream nobody has read yet. It
  drops old chunks by index: `Array.shift()` on that array (some 300k
  chunks of a line or less) copied it every time, so once 1 MiB was out
  every chunk cost about 100 µs. A UP kernel inline in the CLI (which
  only uses `onOutput`) took 95 s for `seq 1 300000` instead of 6.3 s
  (2026-11-17).
- Measuring console speed: keep a consumer's per-chunk cost constant.
  Appending each chunk to one string and slicing its end flattens the
  whole string every chunk, which made `seq 1 200000` on CPU 1 (one
  chunk per write then) look like 270 s.
- Device specs (`js/core/devices.ts`): disks and the network as plain,
  structured-cloneable data tagged with `kind` (`DEVICE_SPEC_VERSION` 1).
  A `DeviceRegistry` builds them (`Platform.devices`, passed to
  `serveKernel()` too): `coreDevices` has the universal kinds,
  `js/node/devices.ts` and `js/web/devices.ts` add the platform ones. A
  `data` store the page cannot use gives a fresh in-memory disk with a
  `notice`; nothing is cleared. An `http` spec with `readOnly` has no
  overlay (`BaseDisk` over a strict `HttpBase`). The `distro` option
  crosses as one more spec (`WorkerBootSpec.distro`), made on the owner
  (`Platform.distroSpec`, so a relative URL resolves against the page);
  the worker's disk indices skip it. Inline `createKernel` builds specs the
  same way, owns those disks and closes them at exit after their last
  save. Worker mode takes specs only: a `BlockDevice`, `NetDevice` or
  `NetBackend` object rejects with a `BootError` naming the spec to use.
- `sync()` in worker mode is a round trip to `Kernel.requestSync()`. A
  request open at exit is answered false; one left when the worker died
  resolves false if a persistent disk was attached, else true; after exit
  it resolves true at once. The worker reports the exit only after saves
  in flight settled (at most 10 s of awake time), because ending a worker aborts its
  IndexedDB transactions; `stop()` waits for that (12 s at most). A worker
  crash is a 255 "fatal" exit. `detachDisk(i)` stops disk `i`'s saves,
  waits for the one in flight and closes its store, so the owner may then
  write the store (an OpfsDisk: its requests in flight finish, its files are
  flushed and closed, later requests fail); `exportDisk(i)` returns
  `exportParts()` (CowDisk or OpfsDisk).
- Snapshots in worker mode: `WorkerKernel.snapshot()` checks the mounts
  here (the 9p servers run on the owner, which the worker's snapshot
  point cannot save, so it refuses while anything is mounted unless the
  snapshot has `commit`) and posts `snapshot`. With `commit` the owner
  saves the mounts in `#commitHeld()`, while the kernel waits at its
  consistent point: the guest's side is quiet there, and the owner's is
  unless a request is unanswered (`MountTable.snapshotBusy()`) or packets
  it sent have not reached the kernel yet (the worker counts those it
  delivered, `snapshot-held`'s `vsockIn`, against the owner's count);
  either fails the commit, and the kernel goes on (a SnapshotCommitError,
  as a busy snapshot point inline). `test/api.test.ts` saves a held open
  file and resumes it in a worker. The worker runs
  `KernelInstance.snapshot()` and answers `snapshot-result` with the
  memory transferred (no second copy; shared from 2 GiB). Every `snapshot` is answered before
  `exit`: the exit waits for the snapshots in progress (at most 60 s of
  awake time, `awakeTimeout()`), answers any still open as failed, then
  waits for saves in flight (at most 10 s of awake time). With a wall-clock
  bound a worker frozen in a background tab woke with its timer overdue,
  ahead of the IndexedDB seal it waited for, and the owner's exit rejected
  the snapshot (`test/api.test.ts` reproduces it with an in-process worker
  whose disk seal takes 11 s). A commit runs on the owner: the worker posts
  `snapshot-held` (memory transferred) and holds the kernel until the
  owner's `snapshot-commit` (or the timeout, in the worker), then answers
  `snapshot-result` (no snapshot: the owner has it). With `hold` the owner
  runs it after its `snapshot-commit` and posts `snapshot-release` (stop or
  go on) once it settles; the worker waits for that with no timer, so a
  page frozen for hours meanwhile changes nothing (a release that comes
  before the kernel asked is kept), and the CPU threads stay held. An owner whose commit
  succeeded resolves even if the worker ends before answering (it held the
  kernel until told to stop, so the kernel never ran past the snapshot). Every device
  state is the worker's `Kernel` (`saveDevices()`), including vsock's,
  because the worker's kwvsock holds the CID; the owner's `VsockHost`
  starts fresh on the `vsock-ready` the restore replays. `createKernel({
  worker: true, restore })` sends the snapshot in the boot spec and the
  worker restores as inline (disk and device checks there). The memory is
  copied with `slice()` and transferred (about 120-170 ms for 512 MiB on
  Node 24; a structured clone took about 340 ms, 2026-11-15), or with
  `transferRestore: true` (WorkerOption) the caller's buffer is handed
  over and detached, for a snapshot read for one boot (the CLI's
  `--restore`, the page); a shared memory (2 GiB or more) is posted as it
  is. A snapshot from either mode resumes in either
  (`test/api.test.ts`: a worker's snapshot resumed inline and in a worker,
  one with a data disk resumed in a worker, saved again there and resumed
  inline).
- Devices in a worker (`js/core/worker-devices.ts` owner side,
  `worker-serve.ts` worker side, both described at their top). The worker
  handles messages only while the kernel is suspended (idle, or its 20 ms
  yields), so everything the owner sends waits for that unless the shared
  transport carries it.
  - Display: frames are "latest frame", sent against credits (at most 2,
    each carrying a buffer to reuse). The worker copies packed XRGB rows;
    the owner converts to RGBA, off the kernel's thread. No OffscreenCanvas
    in the worker: it would make `frame()` platform-dependent and draw on
    the kernel's thread. The `display` size function stays on the owner.
  - `evdev` is `RemoteEvdev`: InputHost's methods forwarded in order to
    the worker's InputHost, which applies the queueing rules. Open state
    and held keys are mirrored, so return values are synchronous (possibly
    a yield stale). Do not merge consecutive moves: glimmer-check expects
    every tablet position.
  - Sound: without the sound ring (below), the owner's queued-frames
    answer goes back stamped on a clock both threads share
    (`performance.timeOrigin + now()`). kwsnd only reports it as delay, so
    a few ms of error changes no timing.
- Shared transport (`js/core/worker-shared.ts`, described at its top).
  Where a SharedArrayBuffer can be posted (`sharedMemoryAvailable()`:
  Node always, browsers when `crossOriginIsolated`) and `shared` is not
  false, the owner sends a control block in the boot spec and `transport`
  is `"shared"`. Console bytes and evdev calls go through two
  single-producer rings, in order. `SharedServer` is `Kernel.poller`: `wasi.ts` calls
  `poll()` in every monotonic `clock_time_get`, which the kernel reads at
  each slice end just before `wasm_poll_irqs` (kernel.md, IRQs and time),
  so input lands in the same slice. Idle: `poll_oneoff` calls `idle()`
  (sets IDLE, then checks the doorbell; the owner bumps the doorbell, then
  checks IDLE, both seq-cst) and the owner posts one `kick` per idle wait.
  Frames: a SharedArrayBuffer per display size, three XRGB slots as a
  triple buffer (the worker never touches the front slot). A failed
  allocation falls back to credits. shm reads go through a third ring
  (`SHM_HEAD`), answered by a "shm-read" message posted from the clock
  import. vsock packets for the guest go through a fourth (`VS_HEAD`,
  length-prefixed records; what does not fit waits on the owner's side),
  queued in the VsockDevice at the clock read. While the kernel waits idle
  a burst goes as one "vsock" message instead (transferred: the ring
  copies every byte twice), only with the ring empty, and until the worker
  has counted that message in `VS_ACK` the next bursts are messages too,
  which keeps the stream's order. Sound PCM goes through a shared SPSC ring
  (`sound-ring.ts`: `SoundRingWriter` -> one `SoundRingReader`) with coalesced
  "sound-wake" messages (or directly to `SoundSink.onRing` without wakes) and
  atomic queued-frame feedback; only `shared: false` falls back to
  "sound-chunk"/"sound-queued" messages. Each state change is a record in
  the ring as well as a "sound-state" message, with one number: the owner
  delivers `onState` where the record sits among the chunks, so a sink
  sees states and PCM in the kernel's order. A full ring drops the newest
  PCM and the owner logs it. Capture goes the other way through the
  capture ring (`sound-in-ring.ts`), read by the worker's kernel in its
  import and written by the owner's source (`onRing`: from a worklet) or
  by `SoundInBridge` (worker-devices.ts), which pulls a source's `read()`
  every 10 ms while the guest records, 100 ms ahead; `shared: false`
  posts "sound-in-pcm" messages paced by the owner's clock instead.
  Camera frames go through the frame mailbox (camera.ts CameraFrames: a
  triple buffer of three 1280x720 YUYV slots, 5.3 MiB, made only for a
  source with `read()`): `CameraBridge` (worker-devices.ts) pulls the
  source at the stream's rate on the owner and publishes each frame; the
  worker's frame import copies the newest one of the running stream
  ("camera-state" numbers the starts) into the guest's buffer; `shared:
  false` posts "camera-frame" messages (transferred) instead, of which the
  worker keeps the newest. Each slot (header words 16 to 27) and message
  carries the frame's id from the owner's CameraFrameStore, which the
  worker's import writes for the kernel. A compressed stream's chunks go
  through the chunk ring instead (camera-chunks.ts, made only for a
  source with `compressed`; written by `CameraBridge`'s sink with the drop
  rules, read in order by the worker's frame import), with `shared: false`
  as "camera-chunk" messages into the worker's queue. The guest's vsock
  packets and the other shm calls stay messages.
  With more than one CPU, console output comes through a SharedArrayBuffer
  of its own, the console ring (CPU threads, below), sent in the boot spec
  as `console`.
  - Sharing the UP kernel's own memory is ruled out: the module imports an
    unshared memory (a shared one is a LinkError), the posted compiled
    Module cannot be rewritten, kwemu's JIT modules import the same memory,
    the host's read-modify-write of `wasm_host_irqs` would race the
    kernel's plain stores, and browsers refuse shared views in
    `TextDecoder.decode` and `crypto.getRandomValues`. A seqlock over one
    frame buffer forces retries, since the owner converts while the worker
    copies the next frame. The SMP kernel's memory is shared anyway; the
    owner holds it only for shm reads in place (shm, below). Running the
    SMP kernel on one CPU to get that on the page's default was not taken:
    it would change what every one-CPU page runs, for a read the ring now
    serves in about 1 ms.
- vsock in a worker: the protocol (VsockHost) runs on the owner, so
  `WorkerKernel.vsock` is the same object as inline; the worker's kernel
  only passes packets (`createKernelOn` with `vsock: { raw }`), in order.
  Credit bounds what is in flight. The owner's packets reach the kernel
  through the shared transport's ring (at its next clock read; as
  messages they waited for its yield, up to 20 ms under load: 2026-11-22,
  12 ms on average of each frame of a Wayland app under load, web.md),
  or as a message while the kernel waits idle (a cold 26 MB read from a
  host mount: 125 ms through the ring alone, 103 ms so, 2026-11-24),
  else as messages; the worker posts the guest's per microtask (the
  kernel's next task switch or yield), or at once from inside the import
  past 64 KiB or 64 packets.
- Packaging: from source, `js/node/worker.ts` starts
  `new URL("./worker-entry.ts", import.meta.url)`. `pnpm build` bundles
  each entry with rolldown, and the `unkernel:inline-worker` plugin
  replaces that expression (it must occur once) with the code as a string
  (`new Worker(code, { eval: true })`), so the dist has no worker file and
  needs nothing from a downstream bundler. In browsers `js/web/worker.ts`
  uses `new Worker(new URL("./web-worker-entry.ts", import.meta.url), {
  type: "module" })`, which Vite bundles when the page builds from source
  (`worker.format: "es"`); for the dist the plugin replaces it with
  `inlineWorkerUrl(code)`, a Blob URL revoked at the first message. Each
  `WORKERS` entry has its own mark (`/*unkernel-worker:node*/`, `:web*/`,
  `:cpu*/`, `:webcpu*/`, `:wasi*/`, `:webwasi*/`).
  Vite's `?worker&inline` is not usable: plain Node cannot load it.
- A worker's WebSocket sends the page's origin, so the Wisp allow list
  works as inline; Node sends no Origin unless the spec has `headers`.

## CPU threads (SMP kernels, `js/core/cpu.ts`)

- An SMP kernel (kernel/smp.md) imports `wasm_init_flag`,
  `wasm_cpu_count` and `wasm_cpu_start`. `CreateKernelOptions.cpus` (CLI
  `--cpus N`, which implies `--worker` and warns above
  `os.availableParallelism()`; `WorkerBootSpec.cpus`) sets how many CPUs
  `Kernel` offers. A UP kernel ignores it with a log line, so does a
  platform without `Platform.spawnCpu` or one whose `Platform.whyNoCpus()`
  gives a reason for the kernel's thread (browsers: below);
  `stats().cpus` says how many it got. The memory is shared (the
  module's import says so).
- `Kernel` is CPU 0, in whatever thread runs it, with every device.
  `wasm_cpu_start(cpu, idle)` calls `KernelConfig.spawnCpu` (from
  `Platform.spawnCpu`: Node `js/node/cpu.ts`, a `worker_threads` Worker
  on `cpu-entry.ts`, unref'd) with a `CpuInit`: the compiled module, the
  shared memory, the idle task, the CPU count, the address of
  `__wasm_init_memory_flag` (the module's export) and `epochMs`, so that
  the CPU's monotonic clock, `performance.timeOrigin +
  performance.now() - epochMs`, is CPU 0's (one clock across Node's
  threads: a worker's value never ran ahead of the main thread's,
  2026-11-16). In worker mode the kernel worker starts the CPU threads
  itself (`ServeKernelOptions.spawnCpu`). Exit terminates them.
- Defaults: the SDK and the CLI boot one CPU on the calling thread (the
  kwtest and abitest runs of testing.md expect the UP kernel), except a
  restore, which takes the snapshot's CPU count. For a host that serves other work, `worker:
  true` costs nothing (same speed, the event loop free) and `cpus: 4` is
  where parallel work stops gaining: `node test/profile.ts` (testing.md,
  Profiling CPUs and worker mode; i7-10700K, 2026-11-19: 4 CPUs 2.9-3.3x,
  8 2.9-3.8x, 16 no better, boot 0.39 s on 1 CPU against 0.81 s on 4).
- `runCpu()` checks that the flag reads 2, instantiates the module with
  its own `wasm_switch_to` (its own resumers: JSPI stacks stay in their
  thread), clocks, `random_get`, `sched_yield`, kwemu's JIT imports and
  `fd_write`, and enters `kw_secondary_entry(idle)`, or in a restored
  kernel (`CpuInit.resume`, from `KernelConfig.restore`: such a kernel
  starts CPUs only to resume them) `kw_secondary_resume(idle)`. Panic text (fd 2,
  one CPU's) goes to CPU 0's host as a message; `log` lines are host
  messages, not console output. Its
  imports share one `Uint8Array` and one `DataView` made at start (the
  memory never grows): a new `DataView` per `clock_time_get` made
  `clock_gettime` on CPU 1 cost 500 ns against CPU 0's 365
  (2026-11-16; 358 with the shared view). Its
  `proc_exit` posts the exit; any device import is a kernel bug on that
  CPU and ends the session ("fatal", naming it). After an exit, a trap or
  a fatal error it also sets the stop IPI (bit 26) in CPU 0's word
  (`CpuInit.irqWord0`) and notifies it: CPU 0's host takes the message
  only once CPU 0 suspends, and CPU 0 may be spinning or blocked
  (`memory.atomic.wait32`, which the notify ends) waiting for this CPU; the
  kernel takes that bit even with interrupts off and parks CPU 0
  (kernel/smp.md). Its idle blocks in the kernel
  (`memory.atomic.wait32`), so it needs no event loop.
- Console output with more than one CPU (`js/core/console-ring.ts`,
  described at its top): every CPU's console writes, CPU 0's too, go into
  one shared ring of 256 KiB (`CpuInit.console`), each write a record
  whose space it reserves inside `fd_write`, while the kernel still holds
  the lock that orders the writes (hp->lock, the console lock), so the
  ring's order is the kernel's. A reader takes every committed record in
  one chunk.
  - Worker mode with the shared transport (the CLI's `--cpus`, the page):
    the owner reads it (`WorkerKernel`, `ConsoleRingReader`), woken by
    `Atomics.waitAsync` on any commit when it found nothing last time,
    else when an eighth of the ring is full or after 2 ms (a poll of 4 ms
    where a thread has no `Atomics.waitAsync`). It needs nothing from CPU
    0, so a full ring makes a writer wait (`Atomics.wait`, "wait"): the
    owner never waits for the kernel, so that cannot deadlock. At exit
    the owner takes what is left before it closes the output. CPU 0's
    host closes the ring at its exit too (later writes are dropped, what
    was committed can still be taken), so that after a snapshot with
    `stop` nothing the other CPUs write meanwhile comes out.
  - Inline and `--worker=messages`: CPU 0's host reads it (`Kernel`):
    the same loop while its thread is free, a take in its clock import
    (`Kernel.poller`, at most every 1 ms unless 16 KiB wait; the messages
    transport posts that at once, `KernelConfig.flushOutput`), and its own
    writes go out at once (directly while the ring is empty and no batch
    is on its way, else through the ring, which it then empties). A
    writer may not wait for CPU 0 there: CPU 0 may spin for a lock that
    writer holds. So another CPU that finds the ring full takes the
    records out and posts them as a batch ("post"); every take numbers its
    batch and `ConsoleOrder` (cpu.ts) writes batches by number. At most 16
    may be on their way; then the writer waits up to 50 ms for CPU 0's
    host to take one, and if it took none, drops (logged) without waiting
    until it takes one again.
  - Measured (2026-11-17, Node, 2 CPUs, riscv64 guest):
    `seq 1 200000` on CPU 1 as fast as on CPU 0 in every mode; output of
    a task on CPU 1 reaches the host about 0.1-0.3 ms after it was
    written also while CPU 0 runs user code (before: at CPU 0's next
    yield, 10 ms at the median).
- The JIT per CPU (kwemu.md, JIT on several CPUs): each CPU's thread
  has a `JitHost` of its own (`CpuInit.jit`, `memory64`), attached to
  its instance's `__indirect_function_table` before the kernel runs
  there, so a CPU compiles into its own table and never sees another's
  modules. It mirrors its counters into a `Float64Array` on a
  `SharedArrayBuffer` (`CpuInit.jitMirror`, `JIT_MIRROR_WORDS`) after
  every compile and free, and logs through a `log` message. CPU 0's
  `Kernel.jitStatsPerCpu()` reads them: `stats().jit` is the sum over
  CPUs, `stats().jitCpus` per CPU, `kwemuCpus` the -Dkwemu-stats
  counters per CPU (copied through CPU 0's emit buffer from the emit
  buffer address in the mirror); the CLI's `--stats` prints a line per
  CPU. `JitStats.maxCompileMs` is the longest `new Module` +
  `new Instance` + first call + `table.set`: with kwemu's `flags` bit 0
  the host calls the new `f` once with `cpu` = 0 (it returns at once), so
  that V8's lazy compile of it happens inside the import, in kwemu's
  compile window, where other CPUs do not wait for this one (kwemu.md,
  JIT on several CPUs).
- `JitHost.caps()` offers SIMD (bit 5, `CAP_SIMD`) when
  `WebAssembly.validate` accepts a small module with v128 code
  (`jitSimd()`, exported by the SDK, asked once per host). Every engine with JSPI has SIMD; V8
  on an x86-64 without SSE4.1 refuses it, and kwemu then keeps the i64
  register locals and calls its interpreter for AdvSIMD and crypto
  (a64/jit.md, AdvSIMD and crypto). The test host
  (`test/kwemu-jit-host.mjs`) offers it unless `KWEMU_JIT_SIMD=0`.
- `sched_yield` is a Suspending import here too (the kernel yields on
  every CPU, kernel/smp.md): it returns through `yieldToEventLoop()`.
  This thread otherwise never reaches its event loop (it idles in the
  kernel), and V8 runs FinalizationRegistry callbacks and the second
  pass of its collections (which frees a collected module's code) only
  as tasks there. Without it a secondary reported nothing collected, so
  after 256 frees every compile and free allocated a nudge of up to
  4 GiB (a shootdown once waited 0.58 s for that CPU), and at 2048 it
  would have refused every compile (2026-11-16, compile churn on CPU 1;
  kwemu.md, Numbers).
- A task the kernel moves to another CPU starts there on a fresh stack
  (`isNew`), and its old stack's CPU then calls `wasm_stack_drop(task)`
  (CPU 0's `Kernel` and `runCpu()` both answer it): the host forgets
  that resumer, whose stack never runs again (kernel/smp.md).
- Devices stay with CPU 0's `Kernel`: the kernel calls every device
  import there (kernel/smp.md, Devices), and the host reads and writes
  their memory (block data, pixels, shm pages, PCM) while other CPUs run.
  Every IRQ bit goes through `Kernel.setIrqBits` (`BlockHost.raise()`
  too): a plain read-modify-write of `wasm_host_irqs` would drop an IPI
  another CPU sets meanwhile. Copies already guard the APIs that refuse a
  shared view in browsers (`TextDecoder`, `getRandomValues`, the JIT's
  `WebAssembly.Module`); the device paths hand on copies too (block
  writes gather into a new buffer, PCM chunks and worker frames are
  copied, shm `read()` copies), except `ShmFile.views()` and
  `DisplayHost.pixels()`, which are views of the memory by design.
- CPU 0's host sets IRQ bits with `Atomics.or` (`Kernel.setIrqBits`),
  and its idle `poll_oneoff` also waits on `Atomics.waitAsync` of
  `wasm_host_irqs` (`Kernel.watchIrqWord`), which another CPU's
  `memory.atomic.notify` (an IPI) ends; the wait's `done` runs once.
- Both kernels in one bundle: a bundle made with `kernel/tools/bundle.mjs
  --smp <SMP vmlinux32.wasm>` (same tree; `kernel/build.sh` passes it once
  the SMP kernel is built, and bundle.mjs refuses kernels of two different
  builds: kernel.md, Two kernels) carries
  `unkernel.kernel.smp.kwpatch` last, a patch from its UP kernel to the
  SMP one (`kernel/tools/kwdiff.mjs --remap`: the base's function, global
  and type indices and data addresses renumbered to the target's by
  `js/core/kremap.ts`, then a bsdiff-style byte diff that takes a far match only when it is
  clearly longer; 2.14 MB raw, 0.93 MB gzip, 2026-11-30). With more than one CPU asked
  (`cpus`, CLI `--cpus N`), `loadKernelModule({ smp: true })` (and the
  CLI) reads the bundle's bytes (no streaming compile), applies the patch
  (`js/core/kpatch.ts` `smpKernelFromBundle()`: base length and SHA-256,
  result SHA-256 checked; about 0.2 s and +50 MiB transient in Node) and
  compiles the SMP kernel followed by the bundle's other `unkernel.*`
  sections, so `bundledBoot()` reads it as the bundle. Without the
  section, with one CPU, or with a compiled Module as `kernel`, nothing
  changes. A patch that does not fit the bundle's kernel (another length,
  another SHA-256, or a result whose SHA-256 is wrong) is an error, never a
  wrong kernel: `loadKernelModule()` rejects with a `BootError` at the
  `compile` stage ("Deriving the SMP kernel from the bundle failed: ..."),
  and the CLI says it cannot load the kernel and exits 1.
  `withoutSmpPatch()` gives the bundle without the section (the page's
  split, web.md). `pnpm test:kpatch` (`test/kpatch.test.ts`; with
  `KPATCH_UP` and `KPATCH_SMP` set, also on the real kernels and
  bundle.mjs's checks).
- Browsers (`js/web/cpu.ts`, `web-cpu-entry.ts`; `webPlatform` and the
  web kernel worker pass `spawnWebCpu` and `webCpuBlocker`): each CPU is
  a module Web Worker (`unkernel-cpu<n>`) running the same `runCpu()`,
  started by the kernel's own thread, so in worker mode the CPU workers
  are nested workers of the kernel worker (Chrome, Firefox and Safari
  15.5+ have nested dedicated workers). The init message carries the
  compiled Module and the shared `WebAssembly.Memory` (both
  structured-cloneable; the memory only where the page is cross-origin
  isolated). `webCpuBlocker()` is why a thread cannot run CPUs: no
  SharedArrayBuffer / cross-origin isolation, no `Worker` in that
  thread, no `Atomics.waitAsync` (CPU 0's idle wait on its IRQ word), or
  a thread that may not block: CPU 0 waits for another CPU in
  `memory.atomic.wait32` (step 6), which traps on a browser's main
  thread, so inline mode on a page gives the SMP kernel one CPU and SMP
  needs `worker: true` (or a worker of the caller's own).
  `webCpuBlocker({ worker: true })` is the page's view before it starts
  a kernel worker (no main-thread test). `runCpu()` checks JSPI in its
  thread and reports a missing one as fatal; `web-cpu-entry.ts` turns any
  rejection into a `fatal` message, because a browser worker reports no
  unhandled rejection to its owner. Clocks agree across a worker and its
  nested worker (`performance.timeOrigin + performance.now()`): in
  headless Chromium (2026-11-17) a nested worker that read its parent's
  latest clock value and then its own found its own later by 5 µs at the
  median and at the minimum (the timers' resolution in an isolated page),
  never earlier. From source, Vite bundles the nested worker
  (dev server and build); the dist inlines it as a Blob URL
  (`inlineCpuUrl()`, revoked at the first message). The page (web.md,
  Several CPUs) is the only browser user so far.

## WASI programs (prototype; `js/core/wasi-exec.ts`, `wasi-program.ts`)

- The guest's executable wasm32-wasi files run on the host's engine:
  binfmt_misc hands them to kwwasi (`guest/src/kwwasi.c`, whose top
  describes the protocol; a change goes in kwwasi.c and both files), which
  connects to vsock port 1021, sends argv, environment, the preopen and
  the module's identity (the module itself only when asked), and then does
  the program's file calls in the guest as that process. The program's
  argv[0] is the caller's, except one without a slash (found through
  $PATH): then it is the path exec ran (a symlink's own name), so CPython
  finds its stdlib from $PATH and a multicall program (uutils) still sees
  the name it was called by. `serveWasiPrograms(vm.vsock, opts)` (exported
  by `js/node.ts` from `js/node/wasi.ts`, by `js/web.ts` from
  `js/web/wasi.ts`; core's `serveWasiProgramsWith()` takes the spawner)
  listens there; the CLI's `--wasi` calls it, and the page always
  (web/src/boot.ts).
- The owner (`wasi-exec.ts`) is wherever `vm.vsock`'s VsockHost runs: the
  kernel's thread inline, the owner's thread in worker mode and with
  several CPUs. It parses START, gets the module (below), checks its
  imports (WASI preview 1 and 0; for wasi-threads `wasi.thread-spawn` and
  `env.memory`, nothing else) and gives each running program (each of its
  threads, below) a worker of its own, started by the owner, not by the
  kernel worker, since the connection is the owner's (one thread boundary
  per request, not two).
  The worker (`wasi-program.ts`, `serveWasiProgram()`) gets the compiled
  `WebAssembly.Module` in its "start" message, so V8 compiles once and its
  tiered-up code serves every later run.
- Modules (`ModuleCache`): compiled ones are kept by the SHA-256 of their
  bytes (16 and 512 MiB of module files at most by default,
  `moduleCache`, least recently used first; the newest stays even when
  larger), and START's identity of the file (size, dev, ino, mtime and
  ctime, from kwwasi's fstat of the file it opened) maps to one of them
  (256 identities at most). The host answers MODULE 0 (it has it) or 1:
  kwwasi then sends the file in 256 KiB DATA frames, reading it as it goes
  (it never holds it whole), and END with the identity after reading; the
  host maps the identity only if END's is START's. A START whose identity
  is being sent waits for that transfer, so simultaneous starts send it
  once. Identities belong to one machine (one `serveWasiPrograms()`, one
  VsockHost; a restored snapshot is another VsockHost and gets its own
  map). Timestamps are only as fine as the file system's (the initramfs's
  rootfs: a clock tick; three in-place rewrites of the same size in a row
  kept one ctime, 2026-11-18), so a file whose ctime is less than 2 s old
  when kwwasi opens it is UNSETTLED: sent, never mapped (as git treats
  racily clean files; this also covers a rewrite while kwwasi reads it).
  On a 9p mount a host-side edit shows once the attribute cache expires
  (1 s), as for reading the file. `stats.received` counts modules sent,
  `stats.cached` compiled modules kept.
- Calls kwwasi answers are a round trip to the owner, which writes the
  request frame to the connection and hands the REPLY body back. Two
  paths, one body of code (`#call()` returns a Reply or a promise of one):
  - Shared, chosen when `wasiSharedChannelAvailable()` (SharedArrayBuffer
    that can be posted, growable, and `Atomics.waitAsync`: Node; browsers
    only when cross-origin isolated): one growable SharedArrayBuffer per
    program thread (`CH_*` in wasi-program.ts; 256 KiB, grown up to kwwasi's
    64 MiB frame limit). The import writes the frame there and bumps
    `CH_REQ`, spins up to 200 µs (`SPIN_MS`), then sleeps in `Atomics.wait`;
    the owner wakes on `Atomics.waitAsync` (it never blocks), writes the
    body over the frame and sets `CH_REP`. The imports are plain functions,
    so no JSPI is needed in the worker; `_start` runs to its end inside the
    "start" message's handler. `terminate()` ends a worker that sleeps in
    `Atomics.wait` at once.
  - Messages, the fallback (`sharedMemory: false`): JSPI Suspending
    imports, the frame goes as a "request" message and the body comes back
    as "reply" (transferred). No cross-origin isolation needed.
  Args, environ, clocks, random and preopens are answered in the worker.
  Copies: a write's data is copied once on this side, from the program's
  memory into the channel or the request message (transferred); the owner
  writes request frames to the connection as they are (the connection
  copies what it is given, and a channel frame is overwritten only after
  kwwasi has read it all and replied), and reads a REPLY body straight
  into the channel, or hands the connection's own chunk on when it is
  exactly the body (messages).
- Clocks are answered in the worker, no request each. Realtime and
  monotonic are the guest's: START carries kwwasi's CLOCK_REALTIME and
  CLOCK_MONOTONIC, read just before it is sent, and the owner keeps them as
  offsets from the host's clock (`hostClockNs()`, timeOrigin + now, one
  clock across Node's threads) that every thread of the program gets.
  Each START arrives late by its delivery, and the guest's monotonic clock
  is the host's plus an offset that only grows, so the owner keeps the
  largest offset of the last 10 s per machine (`programClock()`); realtime
  is that plus the guest's realtime minus monotonic. A running program
  does not see a later `date -s`. Its monotonic clock lagged the guest's
  (`clock.wasm lag`: /proc/timer_list's time between two of the program's
  readings, so an upper bound up to 0.3 ms wide, 2026-11-27) by at most
  0.11-0.36 ms for a first start and 0.07-0.26 ms after 20, in every mode;
  up to 9 ms just after boot. CPU time (2, 3) is the worker
  thread's since the program or thread started, from
  `process.threadCpuUsage()` where the engine has it (Node; us), else the
  time since the program (2) or the thread (3) started (browsers). A
  threaded program's process clock adds its other threads': those that
  returned (each sends its total with "done", which the owner adds to the
  program's CPU words before it counts the thread out, so a join that
  wakes before "done" still finds the thread running), and those running,
  which the owner samples when a thread asks (H_CPU over its channel,
  answered by the owner, not kwwasi; its answer is reused for 5 ms,
  `CPU_ASK_MS`): `WasiProgramEndpoint.cpuUsage`, Node's
  `worker.cpuUsage()` (24.6 and later), read on the worker's thread by an
  interrupt, so also while it computes or waits (a wait counts nothing),
  counted from that thread's start (`CH_CPU0`; a reused worker's earlier
  programs do not count). A thread that is the only one running reads it
  without asking, as a program without threads does; thread CPU time (3)
  is always this thread's own. Without `cpuUsage` (Node before 24.6)
  running threads count once they returned. `clock_res_get`:
  the step performance.now() takes (sampled once per worker; browsers
  coarsen it), 1 us for CPU time from threadCpuUsage. Unknown clock ids
  give EINVAL in clock_time_get, clock_res_get and as poll_oneoff's event
  error.
- Files: `fd_allocate` is fallocate mode 0 in kwwasi (R_ALLOCATE);
  `fd_fdstat_set_flags` changes APPEND and NONBLOCK and fails NOTSUP for a
  DSYNC, RSYNC or SYNC state other than the descriptor's (Linux cannot
  change them after open; wasi-libc's F_SETFL passes F_GETFL's flags
  back, so `F_GETFL | O_NONBLOCK` works); `fd_advise` does nothing. Linux
  errors map to WASI's (`wasiErrno()`), EIO where WASI has none. New files
  and directories are 0666 and 0777 less the caller's umask (kwwasi's).
- Paths and the cwd (kwwasi.c's top, `resolve()`): a WASI program has no
  cwd. wasi-libc's starts as "/" (no PWD; upstream main and zig 0.16's
  copy alike), a relative path is made absolute against it, the leading
  "/" is stripped and the longest matching preopen name wins, so
  "/etc/x" and "etc/x" both reach path_open as (3, "etc/x"); only in a
  program without chdir() linked does "./x" arrive as "./x" (Rust's std and
  CPython 3.15 strip it too; all three traced 2026-11-18). So kwwasi
  preopens one directory, "/" at descriptor 3, and in a cwd other than "/"
  picks per path: "/x" absolute; ".", "./x", "../x" the cwd's; the first
  component where it exists (a new name in the cwd); in both, where the
  whole path (else its parent) exists in only one; else the cwd. Such a
  collision, and creating an entry whose name exists only in "/" ("mkdir
  lib": "/lib", EEXIST), warn once per run on stderr. `KWWASI_CWD`: `auto`
  (no warning), `root` (undecided collisions to "/"), `cwd` (no guessing: "/x" absolute,
  every other path the cwd's; for programs that keep the leading "/", as
  Zig's std does), `off` (descriptor 3
  is "/", every path from "/"). Known wrong cases: `ls /` lists the cwd
  (the program's "/" and "." are one), a relative "tmp/x" in a cwd without
  `tmp` is "/tmp/x" (ENOENT on Linux), and an inherited descriptor 3 is
  replaced (4 and up stay).
- Preview 0 (`wasi_unstable`, older toolchains such as wasienv): a module
  may import it (or both); it gets the preview 1 functions adapted where
  the preview 0 witx (wasmtime `crates/wasi/witx/p0`) differs: fd_seek's
  whence (CUR 0, END 1, SET 2), the 56-byte filestat with a u32 nlink, and
  poll_oneoff's 56-byte subscriptions (a u64 `identifier` before the clock
  id); events, dirents, fdstat and errno are the same, and preview 0 has
  no sock_accept. `test/wasi/p0.c` (no libc) checks those three.
- Sockets are kwwasi's descriptors like files (kwwasi.c's top): ones the
  program inherited (`nc -l -e` gives it a connection on 0 and 1) work with
  sock_accept (its fdflags NONBLOCK is the new socket's), sock_recv (PEEK,
  WAITALL, RECV_DATA_TRUNCATED), sock_send, sock_shutdown, fd_read,
  fd_write, fd_close, poll_oneoff, fd_fdstat_set_flags, and fd_fdstat_get
  (socket_stream or socket_dgram, from SO_TYPE, with socket rights).
  Preview 1 has no socket, bind, listen or connect; `KWWASI_TCPLISTEN=
  ADDR:PORT[,...]` makes kwwasi open listening TCP sockets at descriptors 4,
  5, ... (as wasmtime's `--tcplisten`; exit 126 when one of those is already
  open). A write to a socket whose peer went
  away is EPIPE, not SIGPIPE.
- Threads (wasi-threads: Rust `wasm32-wasip1-threads`, wasi-sdk
  `wasm32-wasi-threads`, Zig's std.Thread with a shared memory): a module
  importing `wasi.thread-spawn` must import a shared `env.memory` and export
  `wasi_thread_start`. The owner makes the memory from the limits in the
  module's import section (`importedMemory()`, read when it compiles: the
  JS API reports none) and posts it to each thread's worker, which
  instantiates the same compiled module on it; tids are kwwasi's pthreads'
  Linux tids. Each thread has a worker, a channel and a kwwasi connection
  of its own (`Link`; kwwasi serves each with a pthread sharing its
  descriptors), so a thread blocked reading stdin holds up no other's
  calls, and a program without threads pays nothing for them: thread-spawn
  is a request (R_SPAWN) on the spawning thread's connection, kwwasi's new
  pthread connects with THREAD (the program's token from MODULE), and the
  owner hands that connection to its `Program`. Threads need
  SharedArrayBuffer, so the shared path: on the message path such a module
  (or any with a shared memory) exits 126 at its start. zig 0.16's
  wasi-libc has only a thread stub (no C pthreads); `test/wasi/threads.zig`
  uses std.Thread, with the no_panic handler (the default one does not
  build for threaded wasm32-wasi) and a page-aligned allocator buffer
  (std.Thread aligns relative to its allocation's start).
- Ending: "exit" (proc_exit, return, trap 134, failed instantiation 126,
  from any thread) becomes kwwasi's EXIT; that worker is idle and is kept
  for the next program (`idleWorkers`, default 2; a worker is reused only
  after its program or thread ended by itself), and the program's other
  threads' workers are terminated. A thread that returned ("done") has its
  connection closed (its pthread ends) and its worker released the same
  way. When a connection ends first (kwwasi killed, the kernel exited or
  stopped) every worker of the program is terminated at once, mid
  computation or not. `stats`: `running` programs, `threads` running
  besides them, live `workers` (Node: until its exit event), `idle` ones,
  `channels` whose owner loop still runs (shared path; 0 a task turn after
  the program ended). `close()` stops listening and ends the idle workers.
- Snapshots: programs are not in them and do not hold the snapshot point
  up (no `hostBusy`, no `keep`), so the restored kernel resets kwwasi's
  connection and kwwasi exits 126 ("lost the connection to the host"); it
  watches the connection while it waits on a blocking read, write or poll,
  so a program waiting for its stdin ends too. Reads and writes that cannot
  block skip that watch (`may_block()`: directories, /dev/null, zero, full
  and urandom, regular files on tmpfs, ramfs, ext4, overlayfs, 9p and a few
  other disk file systems; cached per descriptor), as preads and pwrites
  always did. An EXIT that comes while a request is in flight (the
  program's worker failed) is still obeyed when the reply's send then fails.
- kwwasi's cost per request is system calls, each slow under emulation:
  one recv() for a frame that has arrived whole, one send() per frame (its
  header kept in front of the payload), buffers kept between requests and
  no copies of the program's data (kwwasi.c's top).
- `test/wasi-binfmt.ts` (`--messages` forces the fallback; state and
  numbers in status.md).

## vsock (`js/core/vsock.ts`)

- The host side of kwvsock (kernel/devices.md). `VsockDevice` (`Kernel.vsock`) is
  the kernel's packet pipe; `VsockHost` is the host's end of virtio-vsock
  at CID 2, behind `vm.vsock`.
- Credit: each connection advertises `bufferSize` (256 KiB default) and
  counts as consumed only what the reader took from `readable` (pull
  stream, highWaterMark 0). CREDIT_UPDATE goes out when the guest's view
  of free space falls below half of the guest's window, which is the
  smaller of `bufferSize` and the guest's `buf_alloc` (Linux caps sends to
  its own buffer and never asks; measuring against `bufferSize` alone
  stalls transfers with large buffers). Sending keeps exactly to
  `buf_alloc - (tx_cnt - fwd_cnt)` (Linux drops the excess), asks with
  CREDIT_REQUEST once when stalled and then every 500 ms (re-asking on
  every CREDIT_UPDATE ping-pongs and stalls), and splits payloads to the
  kernel's `rx_max` less the header. Data beyond the host's credit, or an
  unknown op, resets the connection (`stats.violations`).
- Closing follows Linux: SHUTDOWN with both flags is answered with RST.
  Once both directions are done the host sends SHUTDOWN with both flags
  and waits up to 8 s (`VSOCK_CLOSE_TIMEOUT`) for the guest's RST, then
  resets. The guest sees a host RST as EOF on reads and EPIPE on writes; a
  refused guest connect is ECONNRESET.
- User callbacks run from a microtask, never inside the kernel's import.
  Packets from the guest are copies.
- Do not feed a throughput test from busybox `head -c`: it copies a byte
  at a time (~22 MiB/s by itself).
- Test: `test/api.test.ts` (inline and worker) with
  `guest/src/kwvsock.c`; `VsockDevice.refuse` is the hook that refuses
  guest sends to exercise the kernel's retry path. Skipped when the kernel
  under test has no `wasm_driver_vsock_init` import;
  `UNKERNEL_TEST_KERNEL=path` runs the file against another bundle.

## Guest GL (`js/core/gl.ts`, `gl-stream.ts`)

- `createKernel({ gl })` (gl.md has the whole path): `prepareGl()`, before
  the boot, makes the renderer's `GlLoader` (the platform's `virgl.mjs`,
  web entry: `Platform.glModule`, `bundledGlUrl` with `bundledGlWasmUrl`;
  or `gl.module`, with `gl.wasm`) and, with
  `gpu`, virtio-gpu's `GpuRenderer`; after the boot `startGl()` makes a
  `GlHost` (`vm.gl`) on the thread that owns the VM, in both modes, since
  vsock is served there. It listens on vsock port 1019 (`GL_PORT`) and
  serves each connection with `StreamHost`, then runs the guest's
  forwarder (`GL_FORWARDER`, `kwbox vtest`, `--daemon`) through kwtty as root. The
  renderer (the module, a WebGL2 context on a 1x1 OffscreenCanvas, the
  module's `virgl.Renderer`) is loaded on the guest's first GL use: the
  first vtest client (`LazyVtestRenderer`) or virtio-gpu's first capset or
  3D command, not a 2D client's context (held until the load; gl.md,
  Loading on first use); before the boot only
  `probeWebGl2()` makes a WebGL2 context and drops it, and without one the
  loader is failed from the start (the device is 2D). `gl.eager` loads it
  before the boot instead. `gl.ready` resolves once the forwarder's LOG
  line "ready: vtest clients on ..." arrives (the guest's vtest socket
  exists then; lazily, the renderer is not loaded yet), and rejects
  (logged) when there can be no renderer (no WebGL2 context; with `eager`,
  a load that failed), the forwarder fails or the link does not come
  within 30 s. `vm.gl.status` (`GlRendererStatus`) says idle, loading,
  ready, lost or failed, when the load started, how long it took, the
  error, the WebGL2 implementation, and how often the context was lost and
  a new renderer made (`losses`, `renewals`); `vm.gl.loaded` settles once
  the first renderer is up or failed (never while the guest uses no GL);
  `vm.gl.load()` starts it. A lost WebGL2 context (the loader's listener
  calls `preventDefault()`, so the browser may restore it; a restored one
  is empty and released at once) makes the state "lost": `GlLoader.get()`,
  which the vtest link and virtio-gpu both use, makes a new renderer (a
  new instance of the module's factory, virgl.wasm fetched again, normally
  from the HTTP cache, on a new OffscreenCanvas; a context that comes lost
  may take 5 s to be restored) on the guest's next GL use, one try at a
  time, the next a second after a failure. `LazyVtestRenderer` closes
  every vtest client at the loss (the guest's Mesa sees its socket end)
  and makes a new `virgl.Renderer` for the next client; virtio-gpu:
  `GpuRenderer`, below (gl.md, Context loss).
- `vm.gl.stats` is `StreamHost.stats`, with the renderer's counters once
  it is loaded (`VtestRenderer.totals()`, `VirglTotals`: the wasm module's
  `KW_VIRGL_STAT_*`, which count virtio-gpu's commands too; gl.md, Stats)
  as `renderer`, and with `gpu` virtio-gpu's (`gpu`, `GpuRendererStats`).
  `gl.strictWaits` makes the wasm renderer answer busy waits as vtest does
  and virtio-gpu's fences as QEMU does (gl.md, Busy waits). With `gpu`,
  GlHost also serves virtio-gpu 3D (`vm.gl.gpu`; virtio-gpu 3D, below).
- Where there is no OffscreenCanvas (Node) or no module (an entry without
  one; the page's `web/src/sdk.ts` passes its `glUrl`, web.md, Guest GL),
  `gl` is ignored with a `[host]` log line
  and `vm.gl` is undefined; `gl.renderer` (any object of the renderer
  shape, `VtestRenderer`) works anywhere, which is how a Node run can
  serve the guest with the relay to a native server.
- `StreamHost` (the far end of vtest-bridge's stream link; `test/gl/stream-relay.js`
  uses it on Node) never holds up replies; it stops reading the link while
  the renderer is busy, so vsock credit holds the guest's forwarder.
  Renderer state is not in snapshots: a restore resets the link (the guest's
  GL clients end), the forwarder in the restored guest reconnects by itself,
  and the new host's forwarder start exits 0 (one already runs).
- The guest's environment is the caller's: with `kw.gl=1` on the command
  line the base's `/etc/profile.d/kw-gl.sh` sets `GALLIUM_DRIVER=virpipe
  LIBGL_ALWAYS_SOFTWARE=1` for the guest's shells where there is no DRM
  render node (with `gpu` Mesa finds `/dev/dri` itself; the page adds
  `kw.gl=1` with its GL option); `gl` alone does not add it.

## Guest Vulkan (`js/core/vk.ts`; vk.md)

- `createKernel({ vk })`: `prepareVk()` before the boot (ignored with a
  `[host]` log line without vsock, without `navigator.gpu` (Node) unless
  `vk.device` gives one, or on an entry without the renderer: only the web
  entry has `Platform.vk`), then `startVk()` makes a `VkHost` (`vm.vk`) on
  the thread that owns the VM, in both modes, listening on vsock port 1018
  (`VK_PORT`). The first connection requests the adapter and the device
  (every adapter feature, its maximum limits), imports the renderer and
  loads the translator; each connection gets its own `VkConnection`
  (`VkRenderer.connect()`), fed with what the guest sends. `vm.vk.status`
  (idle, loading, ready, lost, failed), `stats` (streams, bytes, `losses`,
  and `renderer`: the current renderer's counters, vk-host.ts `VkStats`,
  e.g. `presents` for a frame rate), `device` (the GPUDevice in use),
  `loaded`, `load()`. The renderer ends a stream itself on a device loss or
  a bad frame (`connect(send, close)`): the vsock stream is closed then. A
  lost device (`onLost`, once every program on it was cut off) drops the
  renderer; the next program's connection makes a new device and renderer
  (with `vk.device`, which cannot be replaced, the state stays failed).
  Renderer state is not in snapshots: a restore drops the connections.
- `vm.vk.externalImage(ref)`: a page compositor's resolver for the ICD's
  external buffers (wland's `gpu.resolveExternal`, the ref as wland gives
  it: `{ id: bigint, width, height, format, flags }`; `VkExternalRef`):
  the swapchain image's picture as an ImageBitmap of the caller's
  (close() it), copied GPU to GPU on the renderer's device (a WebGPU
  OffscreenCanvas, `transferToImageBitmap()`; premultiplied, or opaque for
  XRGB8888/XBGR8888), synchronous, on the owner's thread in both modes (the
  renderer is there, so nothing crosses to the worker). Null for no
  renderer (it never starts the load), a lost device, or an id no live
  program made (vk/PROTOCOL.md, Amendments, "External present"; vk.md,
  Presentation). The ICD uses external buffers only where wland offers
  the global, so a page routes wland's resolveExternal here. Before the
  renderer is made, `probeCanvas()` tries that canvas path on a device of
  its own (where it is broken, as in headless Chrome without
  `--use-angle`, Chrome destroys the device): if it fails the renderer
  offers no external present (`external: false`) and says why in a
  `[host] vk:` line.

## Programs on a pty or on pipes (`js/core/tty.ts`)

- The host client of kwtty (`guest/src/kwtty.c`, `/usr/bin/kwbox tty
  serve`, respawned by inittab), which gives each connection its own pty
  and runs a user's login shell, or a program, on it, or with PIPES runs it
  on stdin, stdout and stderr pipes. On a pty the API follows zigpty /
  node-pty (`spawn(file, args, options)`, `resize(cols, rows)`,
  `kill(signal)`, `pid`, `cols`, `rows`, `exitCode`); keep it that way.
  vsock port 1022 (`TTY_PORT` here, `KWTTY_PORT`
  there; each names the other): a privileged port, so no unprivileged
  guest program can take it. The server accepts only the host (CID 2).
- `Pty.close()` is `conn.close()`, not a half-close: the guest closes the
  master, so the session gets SIGHUP, and it closes its socket at once, so
  `close()` resolves without vsock's 8 s close timeout. A Subprocess's
  `close()` sends SIGHUP to the program's process group.
- Protocol: described at the top of tty.ts and kwtty.c; a change goes in
  both. Unknown frame types and options are skipped unless marked
  critical, and the host marks every option an old guest must not ignore
  critical, so a new feature can come within version 1 with a feature bit
  (as PIPES and CONNECT did).
- The user (USER, OPENED feature bit 2 `TTY_FEATURE_USER`;
  `SpawnOptions.user`, a name or uid): the host always sends USER, empty
  for the guest's default (`user`, uid 1000, on the distro images; root
  on the base shell), and marks it critical only for a user other than
  root, so a guest from before USER (whose sessions are root's) refuses
  only that; a guest that gets no USER (a host from before it) runs root's
  session, as before. The SDK's own programs run as root (`guestRun()`:
  `kwbox 9p`, umount, `kwbox cmd sync`, which links into `/run/kw/bin`), so do
  `guest/tools/vm-run.ts`'s build steps. The console is not a kwtty session:
  its user is `kw.user=` on the command line (the CLI's `--user`).
- Connections into the guest (CONNECT, OPENED feature bit 1
  `TTY_FEATURE_CONNECT`): `vm.connect(port, { timeout, signal, ttyPort })`
  on both handles (waits for createKernel's `mounts`, as spawn() does;
  ENODEV with `vsock: false`), or `connectGuest(vsock, port, opts)`. kwtty
  connects to TCP 127.0.0.1:port (IPv4 only: the kernel has no IPv6)
  before it sends OPENED, so the promise resolves connected. A refusal is
  `PtyError` ECONNREFUSED (the guest's ERROR message starts with the errno
  name), another connect error EREMOTE, and a guest from before CONNECT
  refuses the critical option: EREMOTE. After OPENED no frames: a
  `GuestSocket` (`port`, `readable`, `writable`, `close()`, `closed`,
  `[Symbol.asyncDispose]`), which is a `ByteDuplex` for `fetchOver()`.
  Bytes that came behind OPENED go out first (`TtyFrameParser.rest()`);
  `readable` is a pull stream of its own, also because the connection's
  has been read and `new Response()` refuses a disturbed stream. `writable`
  is the connection's: `close()` is a half-close, `abort()` a reset.
  `signal` only aborts connecting.
- The guest's relay (`relay()` in kwtty.c, apart from `session_loop()`,
  which is built around a program): one forked process per connection,
  64 KiB in flight per direction, EOF passed on as `shutdown(SHUT_WR)`
  once the bytes before it are written, both ways. It ends when both
  directions are done, or at the first POLLERR or failed send or recv
  (then it closes both sockets). POLLHUP only means both directions of
  that socket are shut, with data possibly still unread, so it ends
  nothing. Linux vsock shows no event when the host closes or resets after
  it shut down its sending side, so while nothing else is asked of the
  vsock socket the relay sends an empty message every second, which fails
  with EPIPE once the host no longer reads.
- Detachable sessions (DETACH, ATTACH, REPLAY; OPENED feature bit 3
  `TTY_FEATURE_DETACH`; kwtty.c and guest.md have the guest side):
  `spawn(file, args, { detachable: true, detachTimeout })` sends DETACH
  (not critical) with a random 128-bit id; `Pty.sessionId` is that id when
  OPENED has the feature bit, else undefined (an image from before it: an
  ordinary session). The guest keeps such a session through the reset a
  snapshot restore does to every vsock connection, detached for
  `detachTimeout` (default `TTY_DETACH_TIMEOUT`, 60 s of guest monotonic
  time, which a restore continues), and `vm.attach(idOrSaved, { cols,
  rows, replay })` (`attachPty()`, both handles, not gated on `mounts`)
  sends OPEN with ATTACH (critical) and gets a live Pty on the same
  program and pty. `close()` and the host's other ways of ending a session
  hang it up as before; only a reset detaches. Every snapshot lists the
  host's live detachable Ptys in `KernelSnapshot.ttys` (`{ id, pid, pts,
  cols, rows }`, `ttySessions()`; inline from `Kernel.onSnapshot` at the
  snapshot point, in worker mode added on the owner when the snapshot
  arrives), so the snapshot handed to `commit` has them; it is in the
  encoded header, and a snapshot without it decodes with none. A host that
  ignores them lets them time out. After a snapshot with `stop` the old
  host's Pty ends `lost` with the kernel. `attach()` with an unknown id, a
  session that ended or timed out, or a guest from before ATTACH (its
  ERROR "unknown critical OPEN option") rejects with `PtyError` ENOENT.
  REPLAY (default on) sends the session's last 64 KiB of output first,
  for a fresh terminal; ATTACH's size is set (SIGWINCH if it changed), and
  a program on the alternate screen gets a one-row-short size first so
  that it redraws. Another `attach()` takes the session over (the first
  Pty ends `lost`). Pipes and CONNECT have no DETACH: a restore ends them
  as before.
- CLI `--forward HOSTPORT:GUESTPORT` (repeatable): listens on the host's
  127.0.0.1 before booting (a taken port exits 1), each connection is
  `vm.connect()` (node:net with `allowHalfOpen`, so half-closes pass
  through), and a refused guest port resets the host connection.
- Credit: `output` is a pull stream (highWaterMark 0) over the
  connection's `readable`, so vsock credit follows the reader. If nobody
  reads `output`, the guest program blocks once the vsock window
  (`bufferSize`, 256 KiB by default) and the pty buffer are full, and
  `ended` does not settle: it settles when the reader asks past the last
  output (EXIT comes behind it). Cancelling `output` discards the rest and
  lets `ended` settle. Every frame goes out through one writer in call
  order, so RESIZE and DATA never interleave or reorder. A Subprocess's
  `stdout` and `stderr` share the connection: it is read while either has
  a read waiting, and the other's frames queue on the host until read
  (no limit), so read both or cancel one. The pump stops in the same turn
  it decides to, so a pull right after starts a new one (a stream whose
  pull resolves without data is not pulled again).
- On pipes the guest takes turns reading stdout and stderr, and ends the
  session as on a pty: EXIT once both pipes hit EOF after the exit, or
  after 50 ms without output, or after 1 MiB.
- Hangup: Linux signals only the session leader (the login shell); when
  it exits, the foreground process group gets SIGHUP. A HUP trap in busybox
  ash's own interactive shell does not run once its tty is hung up
  (2026-11-14), so the test sets the trap in a foreground `sh -c`.
- Test: `pnpm test:tty` (`test/tty.test.ts`, no kernel: the protocol
  against a fake `Vsock` and a JS stand-in for the server, CONNECT's
  handshake and raw bytes, DETACH and ATTACH's frames and errors included)
  and `test/api.test.ts` (inline and
  worker; for CONNECT a busybox `nc -lk -e` server in the guest: echo with
  half-close, 1 MiB each way, ECONNREFUSED, the relay's exit after an
  idle close, `vm.fetch()` from a shell HTTP server; detachable sessions
  across a snapshot with a commit and its restore, restored twice, with
  a program on the alternate screen, the timeout, `close()` and a plain
  session; with an older bundle as `UNKERNEL_TEST_KERNEL` it checks the
  fallback instead). Skipped when the
  kernel has no kwvsock.

## Host file systems (`js/core/fs.ts`, `9p.ts`, `memfs.ts`, `mounts.ts`, `js/node/nodefs.ts`)

- One 9P2000.L server per VM on vsock port 564, started at the first
  mount. Each mount is its own export with an attach name the server makes
  up (`fs1`, `fs2`, ...) and exactly one guest connection: the first
  connection that attaches to an export owns it for the export's life,
  and a Tattach naming it from any other connection fails with EBUSY,
  also after the owner ended (the mount is then gone anyway). The owner's
  own later Tattaches (the kernel attaches again for each uid it acts as)
  work. An unknown name fails Tattach with ENOENT, and so does a later
  Tattach on a bound connection that names another export. One backend
  mounted at two paths is two exports with a connection each. The guest's `kwbox 9p NAME DIR [ro]`
  (`guest/src/kw9p.c`) makes DIR (`mkdir -p`), refuses one that is
  already a mount point (EBUSY), connects to CID 2 and mounts 9p with
  `trans=fd` on the socket, source `kw9p:NAME`, and fixed options
  `cache=readahead,metatimeout=1000,noxattr,access=client,msize=131072`.
  It prints errors as `kw9p: what: text (errno N)` and the SDK maps N to a
  `MountError`. kwtty and kw9p are in the base's kw layer, so every
  distro and the base shell have them; a root without the base (a
  `--disk` root, `initrd: null`) does not.
- The server and the handlers run on the owner, as vsock does. A mount
  runs `kw9p` through `execSubprocess()`. `spawn()` and `exec()` wait
  until createKernel's mounts are done, so a first `exec()` sees them. An
  object is a `{ fs, ... }` spec only when it has `fs` (an object) and
  nothing but option names, so a tree may contain a file or directory
  called `fs`.
- The public types (`Fs`, `MemoryFs`, `FsError`, `MountError`, ...) carry
  no protocol names and their doc comments no protocol terms; the server,
  framing, the errno table and helpers are internal, and nothing with a
  `P9` prefix is exported.
- Lifetime: a guest `reboot` ends the kernel (exit 2) and its mounts with
  it; booting again with the same `mounts` mounts them again. A mount the
  guest unmounts by itself (its connection ends) becomes `mounted: false`
  and frees its path. A backend's `close()` runs once its last mount is
  gone (the same `fs` may be mounted at several paths), at the latest when
  the kernel exits.
- Connection (`Connection` in 9p.ts): framing with at most one copy
  (`P9FrameAssembler`), Tversion answered there (msize the smaller of the
  client's and 128 KiB), the first Tattach binds the export. At most 16
  requests run per connection, each holding its slot until its reply is
  sent (replies alive <= 16 x msize); 16 more wait parsed, then the
  connection stops reading, so vsock credit stops the guest. Tflush always
  goes through: a queued request is dropped, a running one answered Rflush
  at once (slot freed, the late reply dropped; a flushed walk or attach
  makes no fid, a flushed open closes its file). A read-only export gets
  EROFS for every change before the backend sees it (Tremove still drops
  the fid).
- Session (`Session`): path-based handlers, sync or async. Required
  `getattr`, `readdir`, `open(path, flags)` returning an `FsFile` (`read`,
  optional `write`, `getattr`, `setattr`, `fsync`, `close`), used for that
  fid's I/O until it is clunked, so it must keep working after the path is
  renamed or removed (MemoryFs holds the node, nodeFs the FileHandle).
  Optional `create` (returns the file open), `mkdir`, `symlink`,
  `readlink`, `remove`, `rename`, `link` (a hard link: a second name for a
  regular file), `setattr` (by path: chmod, utimes, truncate by name),
  `statfs`, `close`. An FsError or an error with a Node errno `code`
  answers that errno, anything else EIO plus one log line. Missing
  methods: EROFS for changes, EOPNOTSUPP for `symlink`, mknod and xattrs
  (kw9p mounts with `noxattr`); EPERM for `link`, and for a hard link to
  a fid walked as anything but a regular file (MemoryFs has no `link`).
  nodeFs's `link` checks the source again itself (Darwin's link(2)
  follows a symlink), and that every directory on both paths is one
  (ESTALE if not), and runs alone against renames, removes and symlinks in the
  same host directory, so the guest cannot swap a symlink in meanwhile;
  a wait for that lock, or a link holding it, past 10 s answers EAGAIN.
  A file without `write` is not opened for writing (EACCES); Tfsync
  without `fsync` (a directory) succeeds. Tlcreate without O_EXCL of a
  name that exists (the host made it after the guest's lookup) opens it,
  honouring O_TRUNC. Writes, truncation, fsync and clunk through one
  fid run in order; everything else concurrently. A rename moves the fids
  below it. Names are made only below directory fids,
  and walks never pass a non-directory, so no path goes through a symlink.
- Hung handlers: each request has a deadline (`requestTimeout`, 30 s by
  default, 0 for none). When it passes, the guest gets ETIMEDOUT and the
  log a line; whatever the handler returns later is dropped (a file it
  opens is closed), and the fid's ordered chain moves on. A guest process
  blocked on a request dies at once when killed (the client sends Tflush);
  one that waits gets the error after up to about three deadlines, because
  netfs retries a failed read-ahead with two synchronous reads (2026-11-15,
  `requestTimeout: 1000`: about 3 s). Poweroff completes with such a
  reader left.
- Names: names and link targets from the guest are decoded as strict
  UTF-8, and one that is not is answered EILSEQ (lookup, create, rename,
  unlink, symlink), never decoded lossily, so two byte names cannot alias
  one string. nodeFs leaves host names that are not UTF-8 out of listings
  and answers EILSEQ for such a link target.
- Inode numbers: qid.path is the backend's (dev, ino) (dev << 40 xor ino),
  else a 63-bit hash of the path with the top bit set, which a rename
  changes. Readdir entries carry the same numbers (nodeFs lstats each
  entry, so `ls -i` matches `stat`). qid.version is the backend's
  `FsAttr.version`, else from mtime and size; a revalidation that sees it (or
  the size or mtime) change drops the file's cached pages. 0 makes the
  guest open the file P9L_DIRECT (no page cache; `fs/9p/fid.h`), which
  MemoryFs uses for computed files, whose size can differ from the
  guest's cached i_size (a cached read stops there).
- MemoryFs: the Fs methods are the guest's side and report changes to
  `onChange()` listeners; the host API reports nothing and bumps
  `version`. A function in the tree is a computed file,
  evaluated once per open: `open()` calls it and the open file serves that
  one result for its life (reads slice it, its getattr reports its size),
  so a `cat` of a file whose content or length changes from call to call
  gets one whole value, and the next open a fresh one. A getattr by path
  evaluates it for the size. Computed files are read-only (EACCES) and
  have version 0, so the guest reads them uncached: its cached size can be
  up to 1 s old (metatimeout).
- nodeFs(dir) (Node only): `node:fs/promises`; lstat, never follows
  symlinks (they are listed and read as links; the guest resolves them in
  its own tree), opens with O_NOFOLLOW and O_NONBLOCK and only regular
  files, one FileHandle per open fid, owners shown as uid and gid 1000
  (`FS_DEFAULT_OWNER`, the server's answer for a backend that reports
  none, MemoryFs's too until chowned: the distro images' user may then
  write; root may anyway) and chown
  ignored, setattr on a symlink changes only its times. CLI: `--mount
  HOSTDIR:GUESTPATH[:ro]`, repeatable.
- Cache mode (the only one): `cache=readahead` (CACHE_FILE) with
  `metatimeout=1000` (the `9p: add metatimeout` patch, kernel/devices.md), which adds CACHE_META with
  a 1 s limit. A name or attribute the guest has looked up is reused for
  up to 1 s without asking the host; the next lookup or stat after that
  revalidates it with one getattr, which drops a name that is gone or now
  holds another file and the pages of a file that changed. Negative
  dentries expire after 1 s too, and listings always come from the host.
  So a host change (rewrite, shrink, grow, create, delete, rename) shows
  within 1 s, also for a file a guest process holds open (tested). Within
  the window the guest works from what it saw: `stat` shows the old
  attributes, a read stops at the old size, a name the host created or
  deleted is still missing or present (opening a deleted one fails with
  ENOENT from the host). Writes go unbuffered (P9L_NOWRITECACHE): each
  write(2) reaches the handler before it returns, so the guest sees its
  own changes at once, `sync()` has nothing to wait for and `stop()`
  loses nothing already written. Exec from a mount works (read-only
  mmap).
- Known limits of this mode:
  - Shared writable mmap fails with EINVAL (`v9fs_file_mmap_prepare`
    allows it only with CACHE_WRITEBACK), so sqlite in WAL mode and LMDB
    do not work on a mount.
  - Files the guest creates get the backend's gid, not the guest's.
- Benchmark: `node test/9p-bench.ts [--worker] [--no-jit] [--node]
  [--quick]` (MemoryFs or nodeFs, tmpfs as baseline, 16 MiB files, a
  workload of `find | wc`, `tar | wc` and `ls -lR` over 30 x 100 small
  files). 2026-11-15, x86 host, Node 24, JIT on, MemoryFs unless noted;
  RT = 9p round trips:

  | run | stat µs (RT) | open+close µs (RT) | cat µs (RT) | ls -l 1000, cold/warm ms | read bs=128k / 4k MB/s | write 1M MB/s | create µs | workload ms (RT) |
  | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
  | inline | 7 (0) | 120 (3) | 132 (3) | 190 / 102 | 739 / 1025 | 518 | 357 | 1791 (21.7k) |
  | worker | 13 (0) | 285 (3) | 287 (3) | 275 / 105 | 389 / 961 | 455 | 659 | 3185 (22.6k) |
  | inline, nodeFs | 2 (0) | 256 (3) | 262 (3) | 263 / 107 | 289 / 801 | 388 | 709 | 2890 (22.6k) |

  The same workload takes about 720 ms on tmpfs. One round trip is about
  50 µs inline and 100 µs in a worker; run to run the throughput columns
  vary by about 20 %. The 4k read is a cache hit. Plain `cache=readahead`
  without metatimeout took about twice the round trips and time.
- Rejected: `cache=mmap` with the `sync` mount flag (shared writable mmap
  through CACHE_WRITEBACK) cost as many round trips as plain readahead,
  wrote no faster, created files more slowly, and loses mapped writes on
  `stop()`.
- msize: 128 KiB. 64 KiB to 1 MiB were measured (2026-11-15): no
  consistent gain above 128 KiB inline or in a worker, and each request in
  flight costs the guest two msize buffers.
- Tests: `pnpm test:9p` (`test/9p.test.ts`, no kernel: the server against
  a fake Vsock and a 9P2000.L client written in the test) and
  `test/api.test.ts` (inline and worker; skipped when the kernel has no
  kwvsock or no 9p, found by the "9P2000.L" string in the module). Tests
  that need the window to pass wait 1.2 s; a guest program that must hold
  a file meanwhile waits on its stdin (`hold()`), not on a sleep.

## shm (`js/core/shm.ts`)

- The host side of kwshm (kernel/devices.md): guest shmem files read and written
  in place. `ShmDevice` (`Kernel.shm`) is the kernel's end (each live
  export's page list merged into runs of consecutive pages); `ShmClient`
  is the API (`vm.shm`) on a backend that runs `ShmCall`s: the ShmDevice
  itself inline (`inlineShm()`), messages in worker mode, plus an optional
  synchronous `ShmLocal`.
- In place (`Shm.inPlace`, `ShmFile.inPlace`, `readSync()`, `views()`;
  `read()`/`write()` then copy at once too): inline, and in worker mode
  where the kernel's memory is a SharedArrayBuffer (the SMP kernel; the UP
  kernel imports an unshared memory, below) and the shared transport is
  on. The worker then posts that memory and `ShmShareServer`'s slot table
  ("shm-share", before "started"), every info reply carries the export's
  page runs (`ShmPlace`), and `ShmInPlace` reads and writes on the owner's
  thread with no message. `views()` gives one `Uint8Array` per page run,
  no copy, valid until the caller awaits or returns to the event loop.
  Elsewhere `readSync()`/`views()` throw EOPNOTSUPP, and EAGAIN while the
  owner has no current page list (a refresh until its answer, a release on
  its way): `read()` then goes the other way and says what happened.
- Not in place: with the shared transport `read()` goes through its shm
  ring and is served at the kernel's next clock read (worker-shared.ts;
  1.1 ms median for 512 KiB with the guest busy, 2026-11-22), else every
  call is a round trip taken when the kernel next suspends (21 ms there).
  Writes, opens, refreshes and closes are always round trips; reads go as
  messages while a write is on its way, behind it.
- Lifetime: the kernel unpins an export's pages only after its detach
  import returned, and a refresh only after the new list's attach, so
  ShmDevice never copies from a freed page. Across threads the slot table
  keeps that (the protocol is at the top of shm.ts): the owner pins a slot
  for a copy (views(): until its microtasks run) and then checks the slot's
  token; inside those imports (`ShmDevice.onRetire`) the worker clears the
  token and waits for the pin (`Atomics.wait`, at most 1 s, then logs).
  The guest writes the pages meanwhile (other CPUs): pixels read in place
  can be mid-frame, as inline between two yields. Memory never grows, and
  a restore is a new instance with its own share. At exit everything is
  dropped and handles end with "exit".
- Test: `test/api.test.ts` (inline and worker; "shm in worker mode" for
  each read path: SMP in place, the ring, messages on UP and SMP, with a
  release while views are held and a snapshot and restore) with
  `guest/src/kwshm.c`. Skipped when the kernel has no kwshm.

## Serial ports (`js/core/serial.ts`, `js/web/serial.ts`)

- The host side of kwserial (`/dev/ttyACM0` to `ttyACM3`, serial_core;
  kernel/devices.md), described at the top of serial.ts. `serial: true`
  (4 ports), a count (1 to 4) or `{ ports, attach }`; without it
  `wasm_driver_serial_init` answers -ENODEV. `SerialDevice`
  (`Kernel.serial`) is the kernel's end: the imports (none suspends), IRQ
  12 for every port, and per port what they answer at once (attached, RX
  bytes, TX bytes in flight, input levels, event bits). `SerialHost` is the
  ports' end and the API (`vm.serial`, `Serial`: attach(), detach(),
  state(), onChange(), onWanted(): a guest open of a port with no
  backend, at most one a second for a port), each port a queue of ops (open, config, signals,
  write, close) run one at a time against a `SerialBackend`. The two talk
  in ordered `SerialDown` / `SerialUp` messages; `gen` numbers the guest's
  sessions, and the kernel's end drops what belongs to an older one.
- The physical open waits 30 ms after the guest's latest config (250 ms
  after its open at most), so a tty open's open, config and DTR|RTS, and a
  program's tcsetattr right after its open, are one physical open. Web
  Serial cannot change an open port: a config different from the open
  port's is a close and an open in the queue, after the writes before it
  and before those after it, and the guest's last signal state is set again
  after it. A config op carries its own settings and a sequence number:
  those the open took already do nothing. Signal changes are never merged.
- TX: 4096 bytes in flight per port (`SERIAL_TX_WINDOW`, kwserial's FIFO
  size: tcdrain without CRTSCTS waits at most twice that many characters'
  time), counted until the backend's write() resolved; "TX room" once half
  is free after a short write, "TX empty" (a level) at none. Consecutive
  writes go out as one chunk. RX: the reader stops while 64 KiB wait for
  the kernel's read, so a fast sender is held by the OS (and RTS/CTS)
  instead of dropped here. The input signals are polled every 75 ms (Web
  Serial has no change event) while the guest has the port open.
- Hangup: a lost device (the backend's `listen()`, or NetworkError from a
  read or write: the backend is detached), detach() while open, or a failed
  open or reopen. The session's writes are then taken and dropped until the
  kernel closes it. Other read errors are events and the reader goes on
  (BreakError, FramingError, ParityError, BufferOverrunError,
  BufferOverflowError).
- Worker mode: SerialDevice is in the worker, SerialHost on the owner
  (`WorkerKernel.serial`), where `navigator.serial.requestPort()` is and
  the backends are (a SerialPort cannot be posted, and opening the granted
  port in the worker through its own `getPorts()` could not tell two
  identical boards apart). The kernel's requests cross as "serial" batches
  (one per microtask, or at once past 64 or 64 KiB of writes; written
  bytes transferred), the answers as "serial" messages, which the worker
  takes when the kernel suspends. The windows bound what is in flight.
- Snapshots: `DeviceSnapshots.serial` is the port count and the ports the
  guest had open; a restore raises a hangup for those (the kernel hangs
  them up itself too) and opens nothing. It is not one of the checked
  device kinds: restored without the option, the kernel's opens get
  ENODEV.
- Backends: `WebSerialBackend` (`webSerialBackend(port)`, js/web/serial.ts:
  opens 7 or 8 data bits only, 5 and 6 as 8; close() cancels the reader and
  flushes or, with a write stuck, aborts the writer before port.close()),
  and `FakeSerialBackend`, a loopback with scriptable input signals, error
  injection, unplugging, held writes and a timed record of every open,
  close, setSignals and write. The CLI's `--serial` attaches one to
  ttyACM0. Node has no real serial port.
- Test: `pnpm test:serial-host` (`test/serial-host.test.ts`, no kernel: the
  imports on a memory of their own against the fake, inline and across a
  MessageChannel; in `pnpm test`), and `pnpm test:serial`, which adds the
  kernel end to end (`test/serial.test.ts` with `test/serial/ttyacm.c`).

## Bluetooth (`js/core/bluetooth*.ts`, `js/web/bluetooth.ts`)

- The host side of kwbt (hci0, an HCI transport; kernel/devices.md),
  described at the top of each file. `bluetooth: true` or `{ attach }`;
  without it `wasm_driver_bt_init` answers -ENODEV. The seam is raw HCI:
  a `BluetoothController` takes the guest's H4 packets (`send`), gives its
  own to a sink (`attach(sink)`: `packet()`, `lost()`), follows hdev open
  and close (`open`, `close`) and ends at `detach()`. `BluetoothDevice`
  (`Kernel.bluetooth`) is the kernel's end: the imports (none suspends),
  IRQ 14, the attached controller's id (a new one per attach, 1..65535;
  calls for another get -ENODEV), the packets received, the sends in flight
  (`BT_TX_WINDOW`, 64; then -EAGAIN and the room event at half) and the
  event bits. `BluetoothHost` is the controller's end and the API
  (`vm.bluetooth`, `Bluetooth`: attach() (detaching the one there first),
  detach(), state, onChange()); it hands the kernel's end at most
  `BT_RX_WINDOW` (256) packets before it holds the rest. The two talk in
  ordered `BtDown` / `BtUp` messages; `gen` numbers the host's attaches,
  and either end drops what belongs to an older one.
- `VirtualLeController` (bluetooth-le.ts): an emulated LE-only controller
  over a `GattCentral` (bluetooth-gatt.ts: known devices and their
  advertisements, connect, discover, read, write, subscribe, notifications,
  disconnects; attributes named by their place in the discovered tree).
  Bluetooth 4.2, LE supported and BR/EDR not, no LE features, the central
  role only, legacy scanning and connecting, an accept list of 16; the
  supported-commands bitmap lists exactly what it answers, and anything else
  (advertising included) gets Unknown HCI Command, logged once. While the
  guest scans, each known device is an ADV_IND report (and SCAN_RSP when
  active) at a static random address derived from its id
  (`deviceAddress()`), the first 100 ms after the enable (Linux drops
  reports before its discovery state leaves "starting"), then every second,
  or with duplicate filtering again when its data changes and after 3 s. A
  connection is the central's connect(), then LE Connection Complete; the
  remote's database is discovered in the background and ATT requests wait
  for it. It terminates L2CAP itself: ATT as a GATT server over a handle
  table of a synthesized GAP (the device's name) and GATT (Service Changed)
  service and the remote's services (their own GAP and GATT left out), with
  a CCCD wherever a value can notify or indicate (writes are subscribe();
  indications wait for the confirmation), MTU 517, Read Blob from the
  cached value, Prepare and Execute Write; LE signalling refuses
  credit-based channels; SMP answers Pairing Failed, Pairing Not
  Supported. Remote operations run one at a time per link. `GattError`
  kinds become ATT errors. Number of Completed Packets counts every ACL
  packet from the host, one event per microtask.
- `H4StreamController` (bluetooth.ts): a real controller's H4 over a
  duplex byte stream (`open()` gives `{ readable, writable }`, as a Web
  Serial port has), passed through as it is, bus "uart" unless told; no
  vendor setup. Tested only over an in-memory stream against
  VirtualLeController. A WebUSB or raw-socket controller is another
  `BluetoothController` of the same shape; the kernel side needs nothing
  new (SCO and ISO packets already pass).
- Worker mode: BluetoothDevice is in the worker, BluetoothHost and the
  controller on the owner (`WorkerKernel.bluetooth`), where
  `navigator.bluetooth` and its objects are. The kernel's packets cross as
  "bt" batches (one per microtask, or at once past 64; data transferred),
  the controller's as "bt" messages, which the worker takes when the kernel
  suspends.
- Snapshots: `DeviceSnapshots.bluetooth` is the last id handed out, so the
  restoring machine's controller is a new id; the kernel drops its stale
  hci0 itself (kernel/devices.md). Not one of the checked device kinds:
  restored without the option, the guest has no adapter.
- Centrals: `WebBluetoothCentral` (js/web/bluetooth.ts, described at its
  top: requestDevice() from a click with acceptAllDevices and the standard
  services minus Chrome's blocklist plus custom ones, getDevices() and
  watchAdvertisements() where the browser has them, errors as GattError
  kinds) and `FakeGattCentral` (peripherals with a GATT database, errors,
  delays, notifications, remote disconnects and a record of every call;
  `fakeDemoPeripheral()` is the CLI's `--bluetooth` device: battery, a
  heart rate that ticks while subscribed, a loopback characteristic).
  Node has no real Bluetooth.
- Test: `pnpm test:bluetooth-host` (`test/bluetooth-host.test.ts`, no
  kernel: the imports on a memory of their own, HCI, L2CAP, ATT and SMP
  bytes against the fake, inline, across a MessageChannel and through
  H4StreamController; in `pnpm test`), and `pnpm test:bluetooth`, which adds
  the kernel end to end (`test/bluetooth.test.ts` with
  `test/bluetooth/kwbt.c`).
## USB (`js/core/usb.ts`, `usb-fake.ts`, `js/web/usb.ts`)

- The host side of kwusb (a host controller with USB 2.0 and USB 3 root
  hubs; kernel/devices.md), described at the top of usb.ts. `usb: true`
  (4 ports), a count (1 to 8) or `{ ports, attach, hiddenClasses }`;
  without it `wasm_driver_usb_init` answers -ENODEV. `UsbDevice`
  (`Kernel.usb`) is the kernel's end: the imports (none suspends), IRQ 13,
  the port status words, and the URBs between submit and reap (their
  segment addresses). It copies OUT data at submit and writes IN data,
  isochronous results and the records at reap, never at another time,
  and a cancel drops a completion not yet reaped. `UsbHost` is the
  devices' end and the API (`vm.usb`, `Usb`: attach() (a promise: the
  device is opened and its descriptors read first), detach(), state(),
  onChange()), always on the kernel's thread; the two call each other
  directly.
- Translation (usb.ts header): SET_ADDRESS, GET_DESCRIPTOR of the device
  and configuration descriptors, GET_CONFIGURATION, GET_INTERFACE,
  SET_SEL and SET_ISOCH_DELAY are answered on the host;
  SET_CONFIGURATION is `selectConfiguration()` and claims of the shown
  interfaces, SET_INTERFACE `selectAlternateInterface()`,
  CLEAR_FEATURE(ENDPOINT_HALT) `clearHalt()`; the rest passes through
  `controlTransferIn/Out`. A port reset is answered at once until the
  guest configured the device (usbcore resets twice while enumerating, and
  the browser has enumerated it), later it is `reset()`. Control requests
  and those operations run one at a time per device; each endpoint's
  transfers run concurrently and complete in order.
- Protected classes (WebUSB's: audio, HID, mass storage, hub, smart card,
  video, audio/video, wireless controller; `USB_PROTECTED_CLASSES`) are
  hidden: `filterConfig()` drops their interface descriptors (every
  alternate setting) with what follows each up to the next interface or
  association descriptor, and association descriptors starting at one;
  interface numbers stay, bNumInterfaces counts what is left; requests
  to them stall. Hiding rather than failing their transfers: no guest
  driver binds to what no transfer could reach, and claim failures of a
  WebUSB device stay rare (an interface the OS holds).
- IN endpoints: URBs wait in order, results go to them in order, and a
  result no URB waits for is parked. A cancelled URB's transferIn stays
  pending (WebUSB cannot stop it) and counts as a spare read, so the next
  URB issues no new one; what it brings goes to that URB, and a result
  bigger than the URB that takes it is split, the rest parked
  (`test/usb-host.test.ts`). An epoch per endpoint drops what pending
  reads bring after selectConfiguration, selectAlternateInterface or
  reset (they abort them); clearHalt drops parked stalls only.
- Speed: `deriveSpeed()` (bcdUSB, bMaxPacketSize0, endpoint sizes and
  intervals; the heuristics are at the function); attach's `speed`
  overrides it. Status: stall -EPIPE, babble -EOVERFLOW, a rejection
  -EPROTO (logged, 20 per device), a device gone -ESHUTDOWN for
  everything in flight, a missing isochronous method -ENOSYS.
- Worker mode: UsbDevice and UsbHost are in the kernel's worker
  (`createKernelOn` with `usb.bridge`, `UsbWorkerSide`); the owner's API is
  `UsbRemote` (`WorkerKernel.usb`), "usb" messages both ways. attach() asks
  the backend's `workerKey()` (WebUsbBackend: its ids, when no other
  granted device has the same); with one, the worker opens the device
  through its own `navigator.usb.getDevices()` (`openWebUsbByKey`, the web
  worker entry's `openUsb`) and drives it there, no hop per transfer
  (`runs: "worker"`). Otherwise, or when that fails, the backend stays on
  the owner and the worker drives a `RemoteUsbBackend` whose every call is
  a "call" message answered by a "reply" (data transferred; `runs:
  "owner"`). The worker posts its state at each change and with the stats
  (every 500 ms). WebUSB in dedicated workers: the spec's `USB` is
  `[Exposed=(Worker,Window)]` and `requestDevice()` `[Exposed=Window]`;
  Chromium's blink (webusb/usb.cc, main, read 2026-11-29) allows
  `getDevices()` in a dedicated worker behind the runtime feature
  WebUSBOnDedicatedWorkers (its intent to ship is from 2018) and rejects
  `requestDevice()` outside a window. Whether stable Chrome has the
  feature on was not checked in a browser; where the worker has no
  `navigator.usb`, `openWebUsbByKey` finds nothing and the device runs on
  the owner.
- Snapshots: `DeviceSnapshots.usb` is the port count and the slots with a
  device; a restore raises a connection change for those (the kernel's
  restore notifier disconnects them and gives every URB back). Not a
  checked device kind.
- Backends: `WebUsbBackend` (`webUsbBackend(device)`, js/web/usb.ts: a thin
  adapter; selectConfiguration() skips the current configuration;
  listen() is navigator.usb's "disconnect" for this device), and
  `FakeUsbBackend` (usb-fake.ts: WebUSB's rules, a bulk loopback, interrupt
  and isochronous IN, a HID interface, vendor requests, stall, error
  injection, unplug, a record of every call; full, high or super speed).
  The CLI's `--usb` attaches one to port 1. Node has no real USB device.
- Throughput of the fake's bulk loopback (2026-11-29, i7-10700K, Node
  24.22, `usbtest bench 64`: 64 MiB, 4 URBs of 256 KiB each way, 4 runs):
  UP inline 267-431 MB/s, UP in a worker 102-149 MB/s, 2 CPUs in a
  worker 80-105 MB/s; in worker mode the fake runs on the owner (over
  messages), which a WebUSB device opened in the worker does not; a real
  device's limit is its bus (USB 2.0 bulk, 30-40 MB/s).
- Test: `pnpm test:usb-host` (`test/usb-host.test.ts`, no kernel: the
  imports on a memory of their own against the fake, inline and across a
  MessageChannel; in `pnpm test`), and `pnpm test:usb`, which adds the
  kernel end to end (`test/usb.test.ts` with `test/usb/usbtest.c`).

## virtio and virtio-gpu (`js/core/virtio.ts`, `virtio-gpu.ts`)

- `VirtioHost` (`Kernel.virtio`) is kwvirtio's host side
  (kernel/devices.md): the imports, each device's status, features,
  interrupt status and queues, and `Virtqueue`, a split ring in kernel
  memory (`pop()` a descriptor chain, `read()` its readable bytes as a copy,
  `write()` into its writable buffers, `push()` it to the used ring, which
  sets the interrupt status and raises IRQ 10 unless the driver set
  `VIRTQ_AVAIL_F_NO_INTERRUPT`). A queue the driver reset or took down is
  dead: `pop()` and `push()` do nothing, so a late completion never writes
  freed memory. A malformed chain stops the device (DEVICE_NEEDS_RESET).
  On a shared memory (SMP) the ring indices go through Atomics. A device
  model is a `VirtioDeviceModel`; devices are numbered in the order of
  `add()`.
- `VirtioGpu` (`Kernel.gpu`, the `gpu` option, CLI `--gpu`): the 2D
  model, one scanout; 3D through a `GpuBackend` (virtio-gpu 3D, below;
  never on the CLI: Node has no WebGL2). Display info and the EDID (`makeEdid()`, CVT-RB timings, the
  physical size from the display option's dpi) come from
  `DisplayHost.wantedSize()`, the size kwfb is offered too, fitted by
  `fitGpuSize()`: 64 to 4095 a side (an EDID detailed timing has 12 bits
  a side; Linux drops one under 64), shrunk with its aspect until the
  60 Hz pixel clock fits the EDID's 16 bits (about 3840x2400). The stock
  driver takes the EDID's one mode as the connector's only, preferred
  mode, odd sizes as they are (without an EDID it would use
  `drm_cvt_mode()`, which rounds the width down to a multiple of 8, plus
  standard modes). The `gpu` option implies `display` (and so the evdev
  devices) when that is not given.
- Display size changes: `updateDisplaySize(size?)` (KernelHandle, both
  modes; a size replaces the option, else a function is asked again: in
  worker mode on the owner's thread, sent as "display-size" with
  `hotplug`) calls `displayChanged()`, which raises a config interrupt with
  VIRTIO_GPU_EVENT_DISPLAY when the fitted size differs from the one the
  driver last read (GET_DISPLAY_INFO; nothing before the driver has read
  one). The driver asks for the EDID and display info again and sends a
  drm uevent with HOTPLUG=1; a client that probes the connector (the DRM
  master's GETCONNECTOR) finds the new preferred mode and sets it or not.
  The display, frames and `onDisplay` follow the mode set (the scanout),
  never the size asked. A restore raises the event once (`force`): the
  size the snapshot's driver read is not saved. worker-host's `resize()`
  sends a function's new size for kwfb only (no event).
- Pixels: a resource's backing is the guest's pages, read in place. The
  host keeps an XRGB8888 copy only of resources that have been scanned out:
  SET_SCANOUT fills it from the backing, TRANSFER_TO_HOST_2D copies the
  rectangle into it (converting the 8 formats virtio-gpu has), and
  RESOURCE_FLUSH counts frames (`stats.flushes`, `onFlush`). So the frame
  a reader gets never tears, and memory goes only to resources that were
  shown (a 1280x720 scanout costs 3.5 MiB of host memory).
- Coexistence with kwfb: `DisplayHost.setScanout()` lets the scanout take
  the display over: while one is set, `mode`, `pixels()`, `readRGBA()`,
  `frame()` and worker mode's frames show it, and `onDisplay` reports its
  mode; when it goes (a client's framebuffer removed, SET_SCANOUT 0, a
  reset), kwfb's picture is back. Both devices stay registered, so a
  program can still open `/dev/fb0`, but it is not shown while a KMS
  client has the scanout.
- Commands are taken in order. 2D ones are answered during the notify
  import, and the fence fields of a fenced request are copied into its
  answer. Everything else (3D, contexts, capsets, blobs, and resource
  commands for ids the 2D model did not create) goes to a `GpuBackend`
  (`VirglGpuBackend`, below, with `gl`) or is answered ERR_UNSPEC. The
  backend gets a copy of the command and a `GpuBackendContext` (the memory,
  a resource's backing pages) and answers with bytes or a promise: an
  unfenced command then holds the queue until it is answered, a fenced one
  does not, and fenced answers go back in the order the commands came (the
  driver signals every fence up to the one answered). A reset drops answers
  still to come. A backend's resource on the scanout (SET_SCANOUT of an id
  `backend.resource()` knows) gives the display its mode and no pixels
  (`DisplaySource.pixels()` null; GlHost presents it), and SET_SCANOUT,
  RESOURCE_FLUSH and RESOURCE_UNREF of it go to the backend too.
- `blocker()`: "virtio-gpu resources", "virtio-gpu contexts" (3D) or
  "virtio-gpu commands" refuse a snapshot; `held()` is the part that lasts
  while a program runs (resources and contexts), which `Kernel.snapshot()`
  refuses at once, before the guest parks (a task waiting on the device
  might not park in time, and the reason would be lost).
- Test: `node test/gpu/check.mjs` (testing.md).

### virtio-gpu 3D (`js/core/gl-gpu.ts`)

- The option rule: `gl` is the host renderer (one module, one WebGL2
  context) and the vtest link; `gpu` is the virtio-gpu device; with both,
  where `gl` gets the wasm module and WebGL2 (a browser), the device has
  3D on that same renderer, and the vtest link stays. `gpu` alone, `gl` with
  `renderer` (a vtest renderer), or no WebGL2 (Node, or no WebGL2 context
  when `probeWebGl2()` tries one before the boot): the 2D device, with a
  `[host] gpu: 2D only: ...` line. The device offers VIRTIO_GPU_F_VIRGL
  (not CONTEXT_INIT; gl.md, The DRM path) and the two capsets of
  `VIRGL_CAPSETS` (VIRGL, VIRGL2: ids, versions and sizes are
  virglrenderer's constants, so GET_CAPSET_INFO at probe needs no
  renderer); their contents are answered once the renderer is up, which
  the first GET_CAPSET or 3D command starts (`GpuLink.start()`; gl.md,
  Loading on first use), read from the real WebGL2 context, without
  VIRGL_CAP_TRANSFER and COPY_TRANSFER (gl.md, The DRM path). If it cannot
  load, every 3D command is answered ERR_UNSPEC.
- Two halves: `VirglGpuBackend` (the device side, where the kernel runs:
  this thread inline, the kernel's worker in worker mode) and `GpuRenderer`
  (the renderer side, `vm.gl.gpu`, on the thread with the WebGL2 context),
  joined by a `GpuLink`: `inlineGpuLink()` (direct calls, the gather writes
  into the module's heap), or worker messages (`gpu-start` on the first 3D
  use, `gpu` requests with a `rid` when they want an answer, `gpu-reply`,
  `gpu-init` with the capsets and the format table once the renderer is
  up, `gpu-reset`; WorkerKernel serves them with the
  GpuRenderer that createKernel made, spec `gpu: "virgl"`).
- The device side keeps each 3D resource's backing pages (ATTACH_BACKING
  never reaches the renderer) and layout (target, format, size), packs a
  transfer's bytes (each block row of the box, layer after layer; a
  buffer's range), using the renderer's format table, and rewrites the
  command to offset 0 with the packed strides; a readback's packed bytes
  are scattered back row by row, so bytes outside the box stay the
  guest's. Commands that answer only OK and carry no fence are answered at
  once and posted; fenced ones and readbacks wait for the renderer. Before
  the renderer is up, GET_CAPSET waits for its capsets and a 3D transfer
  for its format table, and every send after a waiting one goes behind it
  (resource bookkeeping stays synchronous, so SET_SCANOUT finds a 3D
  resource made meanwhile).
- `GpuRenderer`: loads the renderer on `start()` (or its first command;
  at once with `gl.eager`) and checks the module's capsets against
  `VIRGL_CAPSETS` (a mismatch is no 3D, logged); runs commands in order (queued until the module is up),
  tracks the guest's contexts and resources (a device reset destroys them),
  answers fences (`strictWaits`: when the GPU work is done; default: at
  once, or after a presented frame once that frame is done; readbacks at
  once), and presents: a RESOURCE_FLUSH of the scanout's resource sizes
  the renderer's OffscreenCanvas to the scanout, blits the texture into its
  drawing buffer (`kw_vgpu_present`, alpha 1) and keeps `transferToImageBitmap()`.
  The renderer's context has `alpha: true` (premultiplied, gl.ts
  `rendererAttrs()`) where the module has `kw_vgpu_blit`, for `image()`.
  `drawFrame(ctx, force?)` draws that bitmap into a 2D context (true: drew
  a new one; false: nothing new; null: no 3D resource on the scanout), and
  the page's Display.tsx does so per animation frame before frame().
  `frame()` reads the scanout back (KernelInstance.frame() and
  WorkerKernel.frame()/readFrame() use it while a 3D resource is on the
  scanout; for screenshots, not per frame). `onFrame` hears each present
  and scanout change; `stats` (also `vm.gl.stats.gpu`) counts commands,
  fenced answers, parks and time parked, presents, readbacks, errors and
  `glErrors` (WebGL errors of guests' commands: calls WebGL dropped, the
  context going on; gl.md, Patches, 19),
  with `lastError` (the latest failed command, its context and resource,
  the answer and why; failures are logged at most once a second) and
  `contextLost`, `losses`, `renewals`. A lost WebGL2 context
  (`webglcontextlost`, or `isContextLost()`; a GPU reset, memory pressure,
  the GPU process ended) is said once in the log; the guest's contexts
  and resources become stale (contexts that never submitted are kept to
  be made again), every 3D command is answered at once without a GL call
  (ERR_UNSPEC; OK for destroy, unref, detach, scanout and flush), waits
  for GPU work end, and `texture()` and `image()` give null. With
  `renew` (gl.ts passes `GlLoader.get()`), the guest's next CTX_CREATE of
  a context that is not stale asks for a new renderer; commands queue
  until it is up, where the idle contexts are made again and the queue
  runs, its capsets checked against the first's (a size or version
  change fails the renewal; other bytes are logged: the guest's kernel
  keeps the capsets it cached). Commands naming a stale context or
  resource then fail (or are dropped as above), so the programs running
  at the loss fail until restarted, and new ones work (gl.md, Context
  loss). A renewal that fails answers what queued as while lost; the next
  new context tries again after a second. Without `renew` a loss is
  final.
- `texture(resourceId)`: the resource's `WebGLTexture` in the renderer's
  context (`gl`), its size, virgl format, `alpha` (the format has alpha)
  and `yTop` (the texture's row k
  holds the picture's row k counted from the top, or with `yTop` its row
  height - 1 - k), or null. For host code that
  composes guest buffers: a guest client's dmabuf, through
  DRM_IOCTL_VIRTGPU_RESOURCE_INFO, gives the resource id. Use it on that
  thread and context; do not change its parameters or delete it (vrend
  caches texture state); sample it through a sampler object.
- `image(resourceId, { x, y, width, height, opaque, flipY })`: the
  resource's picture (a rectangle, default all, clamped) as an
  ImageBitmap of the caller's (close() it), for a compositor on the page
  (wland's `gpu.resolve()`; gl.md, Window images): row 0 at the top
  (`flipY`: at the bottom, for y_invert), alpha premultiplied as the
  client rendered it, or opaque (`opaque`; default for a format without
  alpha). A blit in the module and `transferToImageBitmap()`, no readback;
  the content is what the guest's commands before the call drew. Null for
  an unknown id, a buffer, an empty rectangle or no renderer; a promise
  while the renderer loads; it never starts the load. `stats.images`
  counts them.
- `write(resourceId, box, fill)`: host pixels into a guest 2D texture
  resource (rows from the top, tightly packed; `fill` writes them into the
  module's heap: one copy), as a TRANSFER_TO_HOST_3D in no guest context,
  after the commands before it; false for no renderer, an unknown resource
  or a buffer. Guest VA-API's zero-copy output (va.ts, `VaGpu`; createKernel
  passes the GpuRenderer to `startVa`) fills exported surfaces with it.
- `video(resourceId, frame, width, height)`: a VideoFrame drawn into a
  guest texture resource held as RGBA8 (B8G8R8X8/A8, R8G8B8X8/A8) with
  texSubImage2D in the renderer's context (top left, cropped; no colour
  management, no premultiply; a Y_0_TOP texture flipped), pixel store,
  unpack buffer and 2D binding restored, its GL error cleared; null when
  done, else why not. `read(resourceId, box)`: a texture's texels back in
  the guest's layout. Guest VA-API's video processing uses both (va.md,
  Zero-copy output).
- Snapshots (`blocker()`): refused while any 3D resource exists or a
  context submitted commands; a context that only had buffers attached
  (a Wayland relay's) passes, and after a restore the device side makes a
  context it did not see made again before the first command naming it
  (gl.md, The DRM path, Snapshots).
- Not shared with kwfb: dumb buffers stay 2D (the 2D model's host copies),
  so a 3D context cannot use one (CTX_ATTACH_RESOURCE of a dumb buffer is
  answered without the renderer, which has no such resource). Blobs, UUIDs and host-visible memory are not offered.
- Test: `node test/gl/unkernel-check.mjs --drm` (gl.md, The DRM path;
  `--snapshot` for the idle context across a restore), `pnpm test:gl-gpu`.

## Disks (`js/core/block.ts`)

- `BlockHost` serves kwblk. Backends: `FileDisk` (`js/node/disk.ts`,
  `readSync`/`writeSync` straight into kernel memory, flush =
  `fdatasync`, no discard), `OpfsDisk` (`js/core/opfs-disk.ts` over a
  small directory interface, `OpfsDiskDir`; OPFS in `js/web/opfs.ts`, a
  dedicated worker only: synchronous handles), a disk in 8 MiB extent files
  with a two-slot header, no write cache, flush = `flush()` of each extent
  written since the last, discard deletes a whole extent; data-disk.md,
  Persistence in the browser, has its layout and rules;
  `test/opfs-disk.test.ts` tests it over an in-memory directory, `HttpBase` (read-only HTTP Range base in
  256 KiB chunks, kept in memory; `open()` fetches the first chunk, then
  the `prefetch` below), `CowDisk` (a 4 KiB copy-on-write overlay
  over a base, in memory or in IndexedDB through `IdbStore` in
  `js/web/disk.ts`), `ZeroBase`, `SparseBase` and `BaseDisk` (a base read
  directly, read-only). `HttpBase` with `strict` refuses a range whose
  total size or ETag (or Last-Modified) differs from what `open()` saw,
  so a changed image fails reads instead of mixing two images.
- `HttpBase` `prefetch` (default: the image's distro header, distro.ts;
  a number overrides it, `false` turns it off; the `http` spec's and
  `openDistroDisk()`'s `prefetch`): `open()` starts one streaming request
  for `[0, prefetch)`, a plain GET without Range when it is the whole
  image. Each chunk is kept as its bytes arrive; a read inside the window
  waits for them, a read after it is a lazy range. The response is
  checked for size and validator, strict or not; a failure leaves the
  missing chunks to lazy ranges. `stats` (`HttpBaseStats`, also on
  `BaseDisk` and `DistroDisk`): requests, bytes, lazy requests, the
  prefetch's size, bytes and state.
- `HttpBase` `readAhead` (default 4 MiB; 0 or `false` turns it off; not
  in the `http` spec): a read that misses right after chunks already
  here or on their way also fetches the chunks after it in a separate
  request, 1 MiB first and doubling while the reader keeps up (the next
  window is asked for once the reader is halfway into the last one), up
  to `readAhead`. One stream is tracked; a window stops before a chunk
  that is here or on its way. Every range request (lazy, read-ahead) is
  streamed, so a read waits only for its own chunks; a failed read-ahead
  leaves its chunks to lazy ranges, which fail the read if they fail.
  Why: the guest's reads stop at 512 KiB (kwblk `max_hw_sectors`), so a
  sequentially read file (apt's 16 MiB `srcpkgcache.bin`) was one round
  trip per 256–512 KiB. Measured 2026-11-21, Node, Debian image without
  the warm-set layout, a local server adding 300 ms per request:
  `apt-cache show bash` 14.2 s, 73 requests, 29.8 MiB without it; 9.6 s,
  39 requests, 36.3 MiB with it. `stats`: read-ahead requests and bytes.
- `HttpBase` `background` (default: the distro header's, unless
  `prefetch` is false; `false` turns it off; not in the `http` spec):
  `[prefetch, background)`, the image's warm set, fetched once the
  prefetch has settled and the guest has first read a chunk in that
  range (it runs a command whose files are there: Debian's apt; a guest
  that never does fetches none of it), from its start, in
  sequential streamed pieces of `maxRequest` (4 MiB), one at a time; a
  read waits only for its own chunks of the piece in flight and fetches
  later ones itself, and a piece skips chunks that are already here or
  on their way. Not with Save-Data (`navigator.connection.saveData`).
  The chunks stay in memory like any other.
  `stats`: its end, bytes and state (`waiting` until that read).
  Why not once the boot is quiet: measured 2026-11-29 on unkernel.dev,
  that made Debian's warm set with apt's `srcpkgcache.bin` (4 to 27 MiB)
  23 MiB of a first visit's 31.5 MiB, for files most visitors never
  read; `srcpkgcache.bin` is now out of the warm set (Debian's build.sh).
- The distro image (`js/core/distro.ts`; `createKernel({ distro })`, the
  CLI's `--distro`): an erofs or ext4 file system labelled kwroot that the
  base initramfs of the bundle (`unkernel.wasm`) mounts under the root
  overlay (contract: guest/README.md, kernel/guest.md). It is attached as
  /dev/wda, before `disks`, whose indices (DiskState, `onDiskError`,
  `detachDisk()`) stay those of `disks`. A path or URL becomes a spec
  through `Platform.distroSpec`: Node a read-only `file` (or `http`),
  browsers a read-only `http` spec, read in 256 KiB chunks with no
  IndexedDB copy, after the prefetch its distro header asks for (written by
  guest/lib/image.sh: Alpine's whole image; Debian's first 3 MiB, its
  metadata and the data a boot reads, which the build lays out in front;
  a boot from a URL then makes one lazy request, for the device's last
  block, which is probed at boot; 2026-11-19). Without a header (lazy reads only), Alpine's erofs needed 8
  requests, 1.6 MiB, to a working `exec()`, Debian's 42 requests,
  13.5 MiB (local server, 2026-11-19). `DistroInfo` carries the header's
  distro, image id and prefetch.
  `DistroDisk` wraps any of them: writes fail, and `open()` reads the
  first 64 KiB for the file system, label, UUID and a hash (cyrb53, since
  `crypto.subtle` needs a secure context), the identity a snapshot
  records. `openDistroDisk()` (node.ts, web.ts) opens one ahead, for
  `snapshotDiskMismatch()`. Without an initramfs and `cmdline`,
  `createKernel` refuses a distro. `test/distro.test.ts`
  (`pnpm test:distro`) boots each built image.
- Distro images by name (`js/node/distro-fetch.ts`, `fetchDistro(name,
  opts)` in node.ts, the CLI's `--distro NAME`): in a source checkout
  (the package root has `kernel/build.sh`) `vendor/build/distro/NAME.erofs`
  (or `.ext4`), never a download; otherwise `distros.json` (guest/README.md)
  and `NAME.erofs` from the GitHub release `v<package.json version>`
  (`UNKERNEL_RELEASE_URL`: another release directory), into
  `$UNKERNEL_CACHE_DIR`, else `$XDG_CACHE_HOME/unkernel`, else
  `~/.cache/unkernel`, else `<tmpdir>/unkernel-cache`, under `v<version>/`
  (`url-<hash>/` for an overridden URL). The download goes to a part file,
  hashed on the way, and is renamed once size and SHA-256 match the index;
  a cached file is used after the same check, and the index from the cache
  when the network fails. Errors are `DistroFetchError` (`offline` when the
  network failed and nothing usable was cached). The package root and
  version come from the entry's `new URL("..", import.meta.url)`. The web
  entry has no downloader: GitHub release assets send no CORS headers, so a
  page hosts its images and passes their URLs.
- `CowDisk` with a store loads lazily: memory holds only the blocks written
  since their last committed save. Writes to one block apply in submission
  order, so a stale fetch never overwrites a newer write.
- Store reads read ahead (`#loadAhead`): each store read is one IndexedDB
  transaction, an IPC round trip in WebKit, and ext4 reads its orphan file
  block by block at mount. A fetched-ahead block must equal the store's
  record: every write drops it (`#dropAhead`), including one that lands
  while the fetch is in flight (`aheadPending`).
- The persistence rules for the data disk are in data-disk.md.
  `openDataDisk()`, `importDataDisk()`, `resetDataDisk()` and the `data`
  spec take `backend: "idb" | "opfs"` (default "idb"). With "opfs" an
  open or import outside a dedicated worker, or where OPFS is refused (no
  secure context, `navigator.storage.getDirectory` missing or throwing),
  rejects with an `OpfsUnavailableError`, a disk another worker holds with
  a `DiskInUseError`; there is no snapshot mode. `dir` puts the disk in
  another `OpfsDiskDir` (the tests' in-memory one). `dataDiskInfo()` reads
  either store without opening it; `migrateDataDisk()` copies IndexedDB to
  OPFS, one way (a fenced disk is refused); `fenceDataDisk()` sets the
  IndexedDB disk aside; `clearMovedDataDisk()` removes a fenced disk's
  blocks in batches, keeping its meta as a tombstone
  (`IdbStore.removeBlocks()`, which checks the fence in each transaction).
- kwsparse (`js/core/kwsparse.ts`, CLI `kernel/tools/kwsparse.mjs`):
  magic `KWSPARS1`, u64 LE size, u32 LE block size, u32 LE count, the
  sorted u64 LE block indices, then the blocks. Usually gzipped.

## HTTP into the guest (`js/core/http.ts`)

- `fetchOver(connect, input, init)` is an HTTP/1.1 client over any
  `GuestConnect` (`(port, { signal }) => Promise<{ readable, writable }>`);
  `vm.fetch()` is this over `vm.connect()`. It knows nothing about vsock or
  kwtty, so its tests (`test/http.test.ts`, `pnpm test:http`) need no
  kernel.
- http: only. The connection always goes to the guest's 127.0.0.1 at the
  URL's port (default 80); the hostname goes only into `Host` (`url.host`,
  so `localhost:8000`; Vite checks it). A caller's `Host` header wins where
  the platform lets one through.
- One connection per request, `Connection: close`, no redirects followed,
  `Accept-Encoding: identity` unless the caller set one (browsers drop a
  caller's, so it is always identity there). Hop-by-hop request headers
  are dropped and set by the client.
- Request bodies: an `init.body` of known length (string, buffer, view,
  Blob, URLSearchParams, FormData) and a Request's own body are read in
  full and sent with Content-Length; any other `init.body` (a
  ReadableStream, an async iterable) is sent chunked (`duplex: "half"` is
  added). The upload runs while the response is read, so an early response
  (413) is not stuck behind it.
- Never half-close before the response is in: a guest server, or kwtty's
  splice, may take EOF as the end of the connection. After a complete
  response the client closes the writable and cancels the readable; on an
  error, abort or body cancel it aborts the writable (a vsock reset).
- Response: 1xx are skipped (101 rejects), the head (all heads together)
  is capped at `HTTP_MAX_HEADER_BYTES` (64 KiB). No body for HEAD, 204,
  205 and 304; else chunked (trailers dropped), Content-Length, or until
  EOF. Connection, Keep-Alive, Transfer-Encoding, Trailer, Upgrade and
  headers named in Connection are dropped, Content-Length is kept only
  when it framed the body. A malformed head rejects a TypeError
  (`fetchOver: malformed response: ...`), a truncated or malformed body
  errors the body stream.
- The body stream has highWaterMark 0 and reads the connection only on a
  pull, so vsock credit follows the consumer. Keep it that way.
- Browsers drop `Set-Cookie` from a constructed Response (the "response"
  header guard), and `res.url` is empty; Node keeps `Set-Cookie`
  (`headers.getSetCookie()`).

## Network (`js/core/net.ts`, `net-wisp.ts`, `js/node/net.ts`)

- `NetStack` is a user-mode stack that terminates the guest's frames:
  guest 10.0.2.15/24, gateway 10.0.2.2, DNS 10.0.2.3. It handles ARP,
  DHCP, DNS A (AAAA gets an empty answer), ping, TCP (MSS, window
  scaling, flow control, go-back-N retransmit, FIN, RST) and UDP flows.
  Each TCP connection goes to a backend (any object with `connect` and
  `lookup`), each UDP flow to its optional `udp`. `net` may also be a spec
  (Worker mode).
- The stack answers pings to the gateway and DNS addresses itself; an echo
  request to another host (not one a tunnel routes: that goes to the
  tunnel, net-tunnel.ts) goes to the backend's optional `ping` (3 s, at
  most 64 in flight, more are dropped), and the reply carries the guest's
  id, sequence and data. Neither built-in backend has `ping` (it is a hook
  for other backends; `fetchRoutes` forwards it), and without it the
  gateway answers ICMP administratively prohibited.
- A UDP flow is a guest port and one remote address and port (replies
  from anywhere else are not delivered); it closes after `UDP_IDLE_MS`
  (60 s) idle, and past 256 flows the least recently used one goes. A
  backend's ECONNREFUSED reaches the guest as ICMP port unreachable, and
  so does UDP with no `udp` or to the subnet. Datagrams from the host may
  exceed the MTU (kwnet takes any frame); the guest's may not (no IP
  fragments, except to a tunnel).
- `directBackend()` (Node only, the CLI's default) uses host sockets (a
  connected `dgram` socket per UDP flow) and `dns.lookup`. With
  `hostLoopback`, 10.0.2.2 goes to the host's 127.0.0.1.
- `wispBackend()` multiplexes connections and UDP flows (stream type 2,
  one DATA packet per datagram, no credit; dropped while the WebSocket
  buffers more than 1 MiB) over one WebSocket to a Wisp v1 server. The
  SDK names no server: the caller passes one (the page's is
  `web/src/net.ts` DEFAULT_WISP_SERVERS, web.md). With several URLs, all
  are opened at once and the first handshake wins. Logs carry the URLs.
- `headers` are sent with the handshake where the WebSocket takes them
  (Node, Deno, Bun; browsers ignore it). Node's WebSocket sends no Origin
  of its own, and the SDK adds none.
- The project's Wisp server, `wss://wisp.unkernel.dev:6680/` (port 443
  does not answer), has an allow list of Origins (the page's, and
  `http://localhost` for the dev server) and answers anything else,
  including no Origin, with 404. It does not carry UDP, so the page's
  guest has none beyond DHCP and DNS (except through a tunnel: tailnet
  peers, and everything with a Tailscale exit node).
- Wisp has no DNS, so the guest gets stable fake addresses from
  198.18.0.0/15 and a bad name fails at connect time (with a Tailscale
  exit node chosen, NetStack forwards the guest's queries through the
  tunnel instead and refuses the fake addresses given before, net.ts).
  The table holds
  2^17 - 1 names and, when full, gives the least recently used name's
  address (by lookup or connect) to the new one. The `lookup` option
  replaces the fake table with a real resolver; connect() sends an address
  it did not hand out to the server as is. The option is a function, so
  the worker's `wisp` spec cannot carry it.
- Wisp v1 also has no connect acknowledgement (a refused connect becomes
  a reset; v2 has an extension for one), no half-close (in v2 neither;
  CLOSE ends both directions, so
  `end()` sends nothing: closing on the guest's FIN would lose the replies
  of clients that read after `shutdown(SHUT_WR)`), and flow control in one
  direction only.
- `fetchRoutes(inner, routes)` (`net-fetch.ts`) wraps a backend: the host
  names in `routes` resolve to reserved addresses in 198.51.100.0/24, and
  port 80 on them is a minimal HTTP/1.1 server (GET and HEAD, keep-alive,
  pipelined requests answered in order) that answers with `fetch()`: a
  string route rewrites the prefix (`http://HOST/p` to `BASE/p`) and
  forwards only Range, If-Range, If-Modified-Since and If-None-Match, a
  function route gets a `Request`. Other ports on those addresses (https)
  go to `inner` by the route's name (refused without an `inner`), UDP to
  them is refused, and everything else goes to `inner` (`udp` only when
  `inner` has it). In a browser the target's CORS must allow those
  four headers, and one that
  compresses must expose Content-Encoding (the answer is then chunked;
  unseen, the decoded body goes out with the encoded length). The wisp spec
  takes the string form as `routes` (`buildNet()`). The page routes
  `deb.debian.org` to a CORS mirror (`web/src/config.ts` DEFAULT_ROUTES,
  `?routes=0` turns it off).
- Not implemented: IPv6, IP fragments, ICMP other than echo, SACK,
  timestamps and inbound connections and datagrams (except from a
  tunnel's peers: `NetSpec.tailscale`; the guest then gets the tailnet
  address on a `tailscale0` from the host through kwtty, and without it
  10.0.2.15 is rewritten to the tailnet address). A raw-Ethernet
  relay backend is not useful: v86's relay gave DHCP but no upstream DNS
  or TCP.
