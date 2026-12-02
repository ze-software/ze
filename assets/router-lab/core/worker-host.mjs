// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// createKernel({ worker: true }), the owner's side: start a worker that
// runs serveKernel() (worker-serve.ts), tell it where the kernel is, and
// proxy the console, sync, stop, stats, the disks' state, the display,
// evdev and sound over messages (worker-protocol.ts; the devices' owner
// side is worker-devices.ts). Disks and the network cross as specs
// (devices.ts) and are built in the worker. The kernel's memory is not shared;
// everything is copied or transferred, except that where SharedArrayBuffer can
// be posted (Node; cross-origin isolated pages) console and evdev input,
// frames, shm reads and vsock packets for the guest use the shared transport
// (worker-shared.ts) unless `shared: false`.
// The platform starts the worker (Platform.spawnWorker: node/worker.ts,
// web/worker.ts).

import { isDiskSpec, isNetSpec, startTailscale,                                                               } from "./devices.mjs";
                                                             
import { distroSpecOf, readOnlySpec,                 } from "./distro.mjs";
                                                                                          
                                                    
                                                                         
import { cameraSourceCodecs, createCameraFrames,                                                             } from "./camera.mjs";
import { createChunkRing } from "./camera-chunks.mjs";
import { VsockHost,                 } from "./vsock.mjs";
import { ShmClient, ShmError, ShmInPlace,                                                 } from "./shm.mjs";
import { SerialHost, serialPorts,                   } from "./serial.mjs";
import { BluetoothHost,                      } from "./bluetooth.mjs";
import { UsbRemote, usbPorts, usbTransfer,                } from "./usb.mjs";
import { attachOn, connectOn, execOn, spawnOn, ttySessions,                                                                                                                                                                                     } from "./tty.mjs";
import { fetchOver } from "./http.mjs";
import { CommandTable,                                      } from "./commands.mjs";
import { MountTable,                                                                } from "./mounts.mjs";
                                      
                                      
                                      
                                               
import { CameraBridge, FrameClient, RemoteEvdev, SoundBridge, SoundInBridge } from "./worker-devices.mjs";
import { SharedOwner, newSharedControl, sharedMemoryAvailable,                      } from "./worker-shared.mjs";
                                                                                                                           
                                              
                                                  
import { moduleIsMemory64 } from "./kernel.mjs";
import { BootError, loadBytes, loadKernelModule,                                       } from "./load.mjs";
import { ConsoleRing, ConsoleRingReader, newConsoleRing } from "./console-ring.mjs";
import { createSoundRing } from "./sound-ring.mjs";
import { createSoundInRing } from "./sound-in-ring.mjs";
import { ConsoleOutput, errorText } from "./output.mjs";
import { SHARED_SNAPSHOT_BYTES, SnapshotCommitError, newSnapshotMemory, receivedSnapshot, restoreSnapshotMemory, sentSnapshot, snapshotTransfer,                                           } from "./snapshot.mjs";
                                                                                                                           

/** How long stop() waits for the worker to confirm (it first lets saves in flight commit, up to 10 s) before it ends the worker anyway. */
const STOP_GRACE_MS = 12000;
const SPEC_HINT = 'pass a spec instead: { kind: "file", path } on Node, { kind: "data", template: "bundled" } or { kind: "http", url } in browsers';
const NET_HINT = 'pass a spec instead: { kind: "net", backend: { kind: "direct" } } on Node, or { kind: "net", backend: { kind: "wisp", servers } }';
const STATS_INTERVAL_MS = 500;

/** Throws (BootError "support") if worker mode cannot run with these options on this platform. */
export function checkWorkerOptions(platform          , opts                     )       {
	if (!platform.spawnWorker)
		throw new BootError("support", "createKernel({ worker: true }) is not supported on this platform");
	const objects = (opts.disks ?? []).map((d, i) => (isDiskSpec(d) ? -1 : i)).filter((i) => i >= 0);
	if (objects.length)
		throw new BootError("support", `createKernel({ worker: true }): disks[${objects.join("], disks[")}] ${objects.length > 1 ? "are BlockDevice objects, which" : "is a BlockDevice object, which"} cannot cross to the worker; ${SPEC_HINT}`);
	const d = opts.distro;
	if (d !== undefined && typeof d !== "string" && !(d instanceof URL) && !isDiskSpec(d))
		throw new BootError("support", `createKernel({ worker: true }): distro is a BlockDevice object, which cannot cross to the worker; pass its path or URL, or a spec ({ kind: "file", path } on Node, { kind: "http", url })`);
	if (opts.net && !isNetSpec(opts.net))
		throw new BootError("support", `createKernel({ worker: true }): net is a NetDevice or NetBackend object, which cannot cross to the worker; ${NET_HINT}`);
	if (typeof opts.vsock === "object" && opts.vsock.raw)
		throw new BootError("support", "createKernel({ worker: true }): vsock.raw (the guest's packets in a callback) is inline only; use vm.vsock, which works in worker mode");
}

/** Disk specs as they cross: template bytes copied into buffers to transfer, relative URLs made absolute. */
function toWorkerDisks(specs            , platform          )                              {
	const transfer                = [];
	const out = specs.map((s)           => {
		if (s.kind === "data" && s.template instanceof Uint8Array) {
			const copy = s.template.slice();
			transfer.push(copy.buffer);
			return { ...s, template: copy };
		}
		if (s.kind === "http" && !hasScheme(s.url)) {
			const url = platform.absoluteUrl?.(s.url);
			if (!url) throw new BootError("download", `cannot resolve the relative disk URL ${s.url} for the worker`);
			return { ...s, url };
		}
		return { ...s };
	});
	return [out, transfer];
}

/**
 * A snapshot as it crosses to the worker: its memory in a buffer to
 * transfer. Copied (slice, then transferred: about 120-170 ms for 512 MiB,
 * where a structured clone took about 340 ms; Node 24, 2026-11-15), unless
 * `transfer`, which hands over the caller's buffer (it is detached then).
 * A shared memory (newSnapshotMemory) is posted as it is, never copied or
 * detached.
 */
function toWorkerRestore(s                            , transfer         )                                              {
	if (!s) return [undefined, []];
	const m = s.memory;
	if (!(m.buffer instanceof ArrayBuffer)) return [sentSnapshot(s), []];
	const whole = m.byteOffset === 0 && m.byteLength === m.buffer.byteLength;
	if (transfer && whole && m.byteLength < SHARED_SNAPSHOT_BYTES) return [sentSnapshot(s), [m.buffer]];
	// A sparse copy (shared from 2 GiB): the snapshot's zero pages stay untouched in it.
	const memory = newSnapshotMemory(m.byteLength);
	restoreSnapshotMemory(memory, m, 0);
	return [sentSnapshot({ ...s, memory }), snapshotTransfer(memory)];
}

function hasScheme(s        )          {
	return /^[a-z][a-z0-9+.-]+:/i.test(s);
}

/** A kernel or initrd source as something that crosses to the worker, and what to transfer. */
async function toWorkerSource(src              , platform          , what                     ,
	onProgress                           , signal              )                                                              {
	if (src instanceof WebAssembly.Module) return [src, []];
	if (src instanceof URL) return [src.href, []];
	if (typeof src === "string") {
		if (hasScheme(src)) return [src, []];
		const abs = platform.absoluteUrl?.(src) ?? (typeof location === "object" && location?.href ? new URL(src, location.href).href : undefined);
		if (!abs) throw new BootError("download", `cannot resolve the relative ${what} location ${src} for the worker`);
		return [abs, []];
	}
	// Bytes (copied into a buffer of their own, so the caller's stays usable) or a Response (read here).
	const view = src instanceof Response ? await loadBytes(src, { what, onProgress, signal })
		: src instanceof ArrayBuffer ? new Uint8Array(src) : new Uint8Array(src.buffer, src.byteOffset, src.byteLength);
	const copy = view.slice();
	return [copy, [copy.buffer]];
}

/** The display size a `display` option asks for now (a function is called; errors are logged). */
function displayNow(opt                           , log                       )                        {
	if (typeof opt !== "function") return opt ?? false;
	try {
		const s = opt();
		return { width: s.width, height: s.height, dpi: s.dpi };
	} catch (e) {
		log(`[display] size callback failed: ${e}`);
		return true;
	}
}

/** The options WorkerKernel takes over from createKernel(). */
                                      
	                                       
	                                      
	                           
	                                                      
	                        
	                                               
	                                      
	                    
	                                                                                            
	                        
	                                                                                                         
	                                
	                                                                                               
	                      
	                                                                              
	                                 
	                                                                                                          
	                               
	                                                                                            
	                                 
	                                                                                         
	                              
	                                                                         
	              
	                                                                                                  
	                                         
	                                                                                                                
	                                      
	                                                                                                              
	                                   
	                                                                                                             
	                           
	                                                                                 
	                            
	                                                                                               
	                              
	                                                                                              
	                  
 

/**
 * A kernel running in a worker: the surface of KernelInstance, proxied over
 * messages. There is no low-level `kernel` object (it lives in the worker).
 * stats() returns the latest snapshot the worker sent (every 500 ms while
 * running, and a final one at exit) with uptimeMs brought up to date. The
 * display, evdev and sound work as inline, with the differences that a
 * thread boundary makes (worker-devices.ts): frame() returns the latest
 * frame the worker sent (readFrame() waits for a fresh one), evdev's open
 * state and return values are this thread's mirror, and a `display`
 * function is asked here, at boot, on resize() and on updateDisplaySize().
 */
export class WorkerKernel                         {
	/** The command line it booted with. */
	cmdline = "";
	/** The distro image (the `distro` option) as the worker read it, or undefined. */
	distro                         = undefined;
	/** Memory actually allocated, in MiB. */
	memoryMiB = 0;
	memory64 = false;
	/** Settles when the kernel exits (see KernelInstance.exited), or 255 "fatal" if the worker dies. */
	         exited                     ;
	/** @internal Resolves once the kernel has started; rejects with a BootError. */
	         started               ;
	#endpoint                ;
	#out = new ConsoleOutput();
	#input                                                 ;
	#onOutput                                           ;
	#onProgress                           ;
	#log                       ;
	#stats                           ;
	#statsAt = 0;
	#result                        ;
	#isStarted = false;
	#resolveExit                            ;
	#resolveStarted             ;
	#rejectStarted                     ;
	#syncs = new Map                               ();
	#nextSync = 1;
	#disks              = [];
	#skipped                = [];
	#diskOps = new Map                                                                       ();
	#onDiskError                                                     ;
	#stopTimer                                           ;
	#displayOpt                           ;
	#displaySize        ;
	#onDisplay                                                  ;
	#onInput                                           ;
	#evdev                         ;
	#frames                         ;
	#sound                         ;
	#soundState                        ;
	#soundIn                           ;
	#soundInState                        ;
	#camera                          ;
	/** With the camera option: the stream as the worker last reported it. */
	#cameraFormat                                 ;
	#shared                         ;
	#console                               ;
	#encoder                         ;
	#vsock                       ;
	#vsockOut               = [];
	/** Packets sent to the guest (vsockIn of "snapshot-held" counts those the worker had delivered). */
	#vsockSent = 0;
	/** createKernel's mounts that a restore did not serve again (restoreMounts()). */
	#mountsLeft                                            ;
	#mounts            ;
	#commands              ;
	#gl                    ;
	#vk                    ;
	#va                    ;
	#tailscale                             ;
	#tunnelOut               = [];
	#gpu                         ;
	#shm                       ;
	#serial                        ;
	#bluetooth                           ;
	#usb                       ;
	#shmCalls = new Map                                                                             ();
	#nextShm = 1;
	/** shm writes on their way: reads go as messages meanwhile, behind them. */
	#shmWrites = 0;
	/** The kernel's memory, when the worker shared it ("shm-share"): reads in place. */
	#shmInPlace                        ;
	/** It as the ShmClient's local backend. */
	#shmLocal                      ;
	/** profile() calls waiting for "profile-result", by id; the last report, from "exit". */
	#profiles = new Map                                                ();
	#nextProfile = 1;
	#profile                           ;
	/**
	 * Snapshots asked of the worker, by id. With a commit: the snapshot the
	 * worker holds the kernel for ("snapshot-held"), the commit's signal, and
	 * whether it succeeded (the worker was told to stop).
	 */
	#snapshots = new Map          
		                                                                 
		                                                                   
		                                                                                                                  
	  ();

	/** @internal Use createKernel({ worker: true }). */
	constructor(endpoint                , opts                     ) {
		this.#endpoint = endpoint;
		this.#onDiskError = opts.onDiskError;
		this.#onOutput = opts.onOutput;
		this.#onProgress = opts.onProgress;
		this.#log = opts.log;
		this.#displayOpt = opts.display;
		this.#displaySize = JSON.stringify(displayNow(opts.display, opts.log));
		this.#onDisplay = opts.onDisplay;
		this.#onInput = opts.onInput;
		const post = (m          , transfer                ) => { if (!this.#result) endpoint.post(m, transfer); };
		if (opts.shared) this.#shared = new SharedOwner(opts.shared, post);
		if (opts.console) {
			// Every CPU's console output, read here as it is written (console-ring.ts).
			this.#console = new ConsoleRingReader(new ConsoleRing(opts.console), (b) => this.#emit(b.bytes));
			this.#console.start();
		}
		if (opts.display) {
			this.#evdev = new RemoteEvdev(post, this.#shared);
			this.#frames = new FrameClient(post, this.#shared);
		}
		const sound = opts.sound;
		if (sound) {
			this.#soundState = { open: false, playing: false, format: null };
			if (typeof sound === "object") this.#sound = new SoundBridge(sound, post, opts.log, opts.soundRing);
		}
		if (opts.soundIn) {
			this.#soundInState = { open: false, playing: false, format: null };
			if (typeof opts.soundIn === "object") this.#soundIn = new SoundInBridge(opts.soundIn, post, opts.log, opts.soundInRing);
		}
		if (opts.camera) {
			this.#cameraFormat = null;
			if (typeof opts.camera === "object") this.#camera = new CameraBridge(opts.camera, post, opts.log, opts.cameraFrames, opts.cameraStore, opts.cameraChunks);
		}
		if (opts.vsock) {
			// Packets for the guest, per burst: through the shared transport's
			// ring (read at the kernel's next clock read; as a message while
			// the kernel waits idle), else one message (transferred), which
			// the worker takes at the kernel's next yield.
			const flush = () => {
				const packets = this.#vsockOut;
				this.#vsockOut = [];
				if (!packets.length) return;
				if (this.#shared) this.#shared.vsock(packets);
				else post({ t: "vsock", packets }, packets.map((p) => p.buffer               ));
			};
			this.#vsock = new VsockHost({
				send: (pkt) => {
					this.#vsockSent++;
					if (this.#vsockOut.push(pkt) === 1) queueMicrotask(flush);
				},
				bufferSize: typeof opts.vsock === "object" ? opts.vsock.bufferSize : undefined,
				log: opts.log,
			});
		}
		this.#mounts = new MountTable(this.#vsock, opts.log);
		this.#commands = new CommandTable(this.#vsock, opts.log);
		if (opts.gpu) {
			const gpu = opts.gpu;
			this.#gpu = gpu;
			gpu.init.then((init) => post({ t: "gpu-init", init }),
				(e         ) => post({ t: "gpu-init", error: (e         )?.message ?? String(e) }));
		}
		if (opts.shm) {
			// Reads in place where the worker shared the kernel's memory ("shm-share"); other
			// reads through the shared transport's ring (served at the kernel's next clock read);
			// everything else, and every call without the shared transport, is a round trip the
			// worker runs on its ShmDevice when the kernel next suspends (bytes transferred back).
			const message = (call         ) => new Promise               ((resolve, reject) => {
				if (this.#result) {
					reject(new ShmError("ECONNABORTED", `${call.op}: the kernel exited`));
					return;
				}
				const rid = this.#nextShm++;
				this.#shmCalls.set(rid, { resolve, reject });
				post({ t: "shm", rid, call });
			});
			const inPlace = () => this.#shmLocal;
			this.#shm = new ShmClient({
				run: (call) => {
					if (call.op === "read" && !this.#shmWrites && !this.#result) {
						const ring = this.#shared?.shmRead(call.id, call.offset, call.length);
						if (ring) return ring;
					}
					if (call.op !== "write") return message(call);
					this.#shmWrites++;
					const done = message(call);
					void done.then(() => this.#shmWrites--, () => this.#shmWrites--);
					return done;
				},
				get local()                       {
					return inPlace();
				},
			});
		}
		const nSerial = serialPorts(opts.serial);
		if (nSerial) {
			// The ports run here (a page's SerialPort objects cannot be posted); the worker's
			// kernel keeps what its imports answer at once, and the rest crosses as "serial" batches.
			this.#serial = new SerialHost({ ports: nSerial, log: opts.log, send: (ops) => post({ t: "serial", ops }) });
		}
		// The controller runs here (Web Bluetooth's objects cannot be posted); its packets cross as "bt" batches.
		if (opts.bluetooth) this.#bluetooth = new BluetoothHost({ log: opts.log, send: (ops) => post({ t: "bt", ops }) });
		const nUsb = usbPorts(opts.usb);
		if (nUsb) this.#usb = new UsbRemote(nUsb, (m, transfer) => post({ t: "usb", m }, transfer ?? usbTransfer(m)), opts.log);
		this.exited = new Promise((r) => (this.#resolveExit = r));
		this.started = new Promise((resolve, reject) => {
			this.#resolveStarted = resolve;
			this.#rejectStarted = reject;
		});
		endpoint.listen({
			message: (m) => this.#message(m),
			error: (e) => {
				const msg = errorText(e);
				this.#log(`[host] kernel worker error: ${msg}`);
				this.#finish({ code: 255, reason: `kernel worker error: ${(e         )?.message ?? e}`, kind: "fatal", error: e });
			},
			exit: () => this.#finish({ code: 255, reason: "the kernel worker exited unexpectedly", kind: "fatal" }),
		});
	}

	#message(m            )       {
		switch (m.t) {
		case "ready":
			this.#onProgress({ stage: "worker", jspi: m.jspi });
			break;
		case "output":
			this.#emit(m.bytes);
			break;
		case "log":
			this.#log(m.msg);
			break;
		case "progress":
			this.#onProgress(m.p);
			break;
		case "started":
			this.cmdline = m.cmdline;
			this.distro = m.distro;
			this.memoryMiB = m.memoryMiB;
			this.memory64 = m.memory64;
			this.#setStats(m.stats);
			this.#disks = m.disks;
			this.#skipped = m.skipped;
			this.#isStarted = true;
			this.#sound?.startRing();
			this.#soundIn?.startRing();
			this.#resolveStarted();
			break;
		case "boot-error":
			this.#rejectStarted(new BootError(m.stage                 , m.message));
			this.#finish({ code: 1, reason: m.message, kind: "fatal" });
			break;
		case "stats":
			this.#setStats(m.stats);
			this.#disks = m.disks;
			break;
		case "disk-error": {
			const e = Object.assign(new Error(m.error.message), { name: m.error.name, stack: m.error.stack });
			try { this.#onDiskError?.(m.index, e); } catch {}
			break;
		}
		case "disk-result": {
			const op = this.#diskOps.get(m.id);
			this.#diskOps.delete(m.id);
			if (m.ok) op?.resolve(m.value);
			else op?.reject(new Error(m.error));
			break;
		}
		case "synced":
			this.#syncs.get(m.id)?.(m.ok);
			this.#syncs.delete(m.id);
			break;
		case "display":
			this.#frames?.setMode(m.mode);
			try { this.#onDisplay?.(m.mode); } catch {}
			break;
		case "input-state":
			this.#evdev?.setMask(m.mask);
			if (this.#evdev) try { this.#onInput?.(this.#evdev.state); } catch {}
			break;
		case "frame":
			this.#frames?.receive(m.id, m.mode, m.data);
			break;
		case "frame-buffer":
			this.#frames?.adoptBuffer(m.buffer, m.cap);
			break;
		case "frame-ready":
			this.#frames?.ready(m.id);
			break;
		case "sound-state":
			this.#soundState = m.state;
			this.#sound?.onState(m.state, m.event, m.n);
			break;
		case "sound-chunk":
			this.#sound?.onChunk(m.seq, m.format, m.data);
			break;
		case "sound-wake":
			this.#sound?.onWake();
			break;
		case "sound-in-state":
			this.#soundInState = m.state;
			this.#soundIn?.onState(m.state, m.event);
			break;
		case "camera-state":
			this.#cameraFormat = m.format;
			this.#camera?.onState(m.format, m.gen);
			break;
		case "camera-key":
			this.#camera?.onKey(m.gen);
			break;
		case "camera-controls":
			this.#cameraFormat = m.format;
			this.#camera?.onControls(m.format, m.gen);
			break;
		case "vsock":
			if (this.#vsock) for (const p of m.packets) this.#vsock.receive(p);
			break;
		case "vsock-ready":
			this.#vsock?.deviceReady(m.guestCid, m.rxMax);
			break;
		case "tunnel":
			if (this.#tailscale) for (const p of m.packets) this.#tailscale.sendPacket(p);
			break;
		case "tunnel-reset":
			this.#tailscale?.guestReset();
			break;
		case "serial":
			if (this.#serial) for (const op of m.ops) this.#serial.receive(op);
			break;
		case "bt":
			if (this.#bluetooth) for (const op of m.ops) this.#bluetooth.receive(op);
			break;
		case "usb":
			this.#usb?.receive(m.m);
			break;
		case "gpu": {
			const gpu = this.#gpu;
			if (!gpu) break;
			if (m.rid === undefined) {
				gpu.post(m.req);
				break;
			}
			const rid = m.rid;
			void Promise.resolve(gpu.call(m.req)).then((reply) => {
				if (!this.#result) this.#endpoint.post({ t: "gpu-reply", rid, reply }, reply.data ? [reply.data.buffer               ] : undefined);
			});
			break;
		}
		case "gpu-start":
			this.#gpu?.start();
			break;
		case "gpu-reset":
			this.#gpu?.reset();
			break;
		case "shm-result": {
			const c = this.#shmCalls.get(m.rid);
			if (!c) break;
			this.#shmCalls.delete(m.rid);
			if (m.ok && m.place) this.#shmInPlace?.set((m.value                  ).id, m.place);
			if (m.ok) c.resolve(m.value);
			else c.reject(new ShmError(m.code, m.message));
			break;
		}
		case "shm-read":
			this.#shared?.shmAnswer(m.seq, m.ok ? m.data : null, m.ok ? null : new ShmError(m.code, m.message));
			break;
		case "shm-share":
			if (this.#shm && !this.#result) {
				const ip = this.#shmInPlace = new ShmInPlace(m.memory, m.table);
				// While a write goes as a message (no current place here) nothing is read in place, so reads stay behind it.
				this.#shmLocal = {
					ready: (id) => !this.#shmWrites && ip.ready(id),
					read: (id, offset, length, out) => ip.read(id, offset, length, out),
					write: (id, offset, data) => ip.write(id, offset, data),
					views: (id, offset, length) => ip.views(id, offset, length),
				};
			}
			break;
		case "shm-attach":
			this.#shm?.update(m.info);
			break;
		case "shm-detach":
			this.#shmInPlace?.drop(m.id);
			this.#shm?.detached(m.id);
			break;
		case "snapshot-held":
			this.#commitHeld(m.id, this.#withTtys(m.snapshot), m.vsockIn);
			break;
		case "snapshot-result": {
			const w = this.#snapshots.get(m.id);
			this.#snapshots.delete(m.id);
			if (!w) break;
			// A hold not decided here ended in the worker (its kernel ended): as inline, its signal aborts.
			if (w.holding && !w.decided) w.holding.abort(new Error("the kernel has ended"));
			if (m.ok) {
				const snap = m.snapshot ? this.#withTtys(m.snapshot) : w.held;
				if (snap) w.resolve(snap);
				else w.reject(new Error("snapshot: the worker sent no snapshot"));
				break;
			}
			w.abort?.abort(new Error(m.error));
			w.reject(m.commitFailed ? new SnapshotCommitError(m.error, { timedOut: m.timedOut }) : new Error(m.error));
			break;
		}
		case "profile-result":
			this.#profiles.get(m.id)?.(m.report);
			this.#profiles.delete(m.id);
			break;
		case "exit":
			this.#setStats(m.stats);
			this.#disks = m.disks;
			this.#profile = m.profile;
			this.#finish(m.result              );
			break;
		}
	}

	/**
	 * @internal The node of `net.tailscale`, after the boot message: its
	 * packets for the guest go to the worker's RemoteTunnel per microtask
	 * (copied and transferred; taken at the kernel's next yield, as vsock's
	 * without the shared transport), and its routes and names whenever they
	 * change. Closed at exit.
	 */
	attachTailscale(ts                 , guest         )       {
		this.#tailscale = ts;
		if (this.#result) {
			void ts.close();
			return;
		}
		// The tailnet address in the guest: scripts through kwtty from here; the worker hears the mode in "tunnel-config".
		if (guest && this.#vsock) ts.attachGuest((script, signal) => this.exec("sh", ["-c", script], { signal, user: "root" })                                                                        );
		const post = (m          , transfer                ) => { if (!this.#result) this.#endpoint.post(m, transfer); };
		const flush = () => {
			const packets = this.#tunnelOut;
			this.#tunnelOut = [];
			if (packets.length) post({ t: "tunnel", packets }, packets.map((p) => p.buffer               ));
		};
		ts.onPacket = (ip) => {
			if (this.#tunnelOut.push(ip.slice()) === 1) queueMicrotask(flush);
		};
		let last = "";
		const config = () => {
			const c = ts.tunnelConfig();
			const json = JSON.stringify(c);
			if (json === last) return;
			last = json;
			post({ t: "tunnel-config", config: c });
		};
		ts.on("status", config);
		config();
	}

	/** With `net.tailscale`: the guest's Tailscale node, on this thread as inline. */
	get tailscale()                              {
		return this.#tailscale;
	}

	/** @internal Loading the kernel failed before the boot message was sent: end the worker. */
	abandon(reason        )       {
		this.started.catch(() => {});
		this.#finish({ code: 1, reason, kind: "fatal" });
	}

	#setStats(stats               )       {
		this.#stats = stats;
		this.#statsAt = performance.now();
	}

	#emit(bytes            )       {
		this.#onOutput?.(bytes);
		this.#out.emit(bytes);
	}

	#finish(res            )       {
		if (this.#result) return;
		// What the CPUs wrote before the exit, which the worker reported after it.
		const con = this.#console;
		if (con) {
			con.take();
			con.stop();
			con.ring.close();
		}
		this.#result = res;
		clearTimeout(this.#stopTimer);
		this.#evdev?.close();
		this.#frames?.close();
		this.#soundIn?.close();
		this.#camera?.close();
		this.#shared?.close(() => new ShmError("ECONNABORTED", "read: the kernel exited"));
		this.#shmInPlace?.close();
		this.#shmLocal = undefined;
		this.#gl?.shutdown();
		this.#vk?.shutdown();
		this.#va?.shutdown();
		void this.#tailscale?.close();
		this.#commands.shutdown();
		this.#mounts.shutdown();
		this.#vsock?.shutdown();
		for (const resolve of this.#profiles.values()) resolve(this.#profile);
		this.#profiles.clear();
		for (const c of this.#shmCalls.values()) c.reject(new ShmError("ECONNABORTED", "the kernel exited"));
		this.#shmCalls.clear();
		this.#shm?.shutdown();
		this.#serial?.shutdown();
		this.#bluetooth?.shutdown();
		this.#usb?.shutdown();
		if (!this.#isStarted) this.#rejectStarted(new BootError("boot", res.reason, { cause: res.error }));
		this.#out.close();
		// A sync still unanswered was not confirmed by a flush (the worker answers its own
		// pending ones before "exit"; these are left when it died or did not answer).
		const persistent = this.#disks.some((d) => d.persistent);
		for (const resolve of this.#syncs.values()) resolve(!persistent);
		this.#syncs.clear();
		for (const op of this.#diskOps.values()) op.reject(new Error(`the kernel worker has ended (${res.reason})`));
		this.#diskOps.clear();
		// The worker answers every snapshot before "exit"; these are left when it died, did not
		// answer, or was ended here. One whose commit succeeded is good: the worker held the
		// kernel at the snapshot until told to stop, so it never ran past it.
		for (const w of this.#snapshots.values()) {
			if (w.committed && w.held) {
				w.holding?.abort(new Error(`the kernel worker has ended (${res.reason})`));
				w.resolve(w.held);
				continue;
			}
			const why = `the kernel worker has ended (${res.reason})`;
			w.abort?.abort(new Error(why));
			w.reject(w.held ? new SnapshotCommitError(`snapshot: not committed (${why})`) : new Error(`snapshot: ${why}`));
		}
		this.#snapshots.clear();
		this.#endpoint.terminate();
		this.#resolveExit(res);
	}

	/** Console output as a stream (see KernelInstance.output). */
	get output()                             {
		return this.#out.stream;
	}

	/** Call `listener` with console output from now on. Returns the unsubscribe function. */
	onOutput(listener                             )             {
		return this.#out.listen(listener);
	}

	/** Type into the console (bytes, or text encoded as UTF-8); "\n" or "\r" is Enter. */
	write(data                     )       {
		if (this.#result) return;
		if (typeof data !== "string" && !data.length) return;
		if (this.#shared) this.#shared.writeConsole(typeof data === "string" ? (this.#encoder ??= new TextEncoder()).encode(data) : data.slice());
		else this.#endpoint.post({ t: "input", data });
	}

	/**
	 * How console and evdev input, frames, shm reads and vsock packets for
	 * the guest reach the worker: "shared" (SharedArrayBuffers, read by the
	 * worker while the kernel runs, within about a millisecond) or "messages"
	 * (handled when the kernel yields, up to 20 ms while the guest is busy).
	 * Everything else is messages either way.
	 */
	get transport()                  {
		return this.#shared ? "shared" : "messages";
	}

	/** Console input as a stream. */
	get input()                                      {
		return (this.#input ??= new WritableStream                     ({
			write: (chunk) => this.write(chunk),
		}));
	}

	/** Set the console window size; the guest's foreground process gets SIGWINCH. */
	resize(cols        , rows        )       {
		if (this.#result) return;
		// Shared: with the console input, so that what is typed after a resize sees it.
		if (this.#shared) this.#shared.resize(cols, rows);
		else this.#endpoint.post({ t: "resize", cols, rows });
		if (typeof this.#displayOpt === "function") this.#sendDisplaySize(false);
	}

	/**
	 * See KernelHandle.updateDisplaySize(): a `display` function is asked
	 * here (inline the kernel calls it itself when it needs a size; the
	 * worker cannot), and the size goes to the worker, which answers kwfb's
	 * next first open with it and lets virtio-gpu offer it. resize() sends a
	 * function's new size too, for kwfb only.
	 */
	updateDisplaySize(size              )       {
		if (this.#result || !this.#displayOpt) return;
		if (size) this.#displayOpt = { width: size.width, height: size.height, dpi: size.dpi };
		this.#sendDisplaySize(true);
	}

	/** Send the size wanted now when it changed, or with `hotplug` always (the device compares it with what its driver read). */
	#sendDisplaySize(hotplug         )       {
		const size = displayNow(this.#displayOpt, this.#log);
		if (typeof size !== "object") return;
		const key = JSON.stringify(size);
		if (key === this.#displaySize && !hotplug) return;
		this.#displaySize = key;
		this.#endpoint.post({ t: "display-size", size, hotplug });
	}

	/** @internal The display option as it goes in the boot message. */
	get bootDisplay()                        {
		return this.#displayOpt ? JSON.parse(this.#displaySize)                          : false;
	}

	/**
	 * The keyboard, mouse and tablet (with the display option): InputHost's
	 * methods, forwarded to the worker in order. The open state is a mirror
	 * of the worker's (reported with onInput), so it may lag by a yield.
	 */
	get evdev()                    {
		return this.#evdev;
	}

	/** With the display option: the mode while a program has /dev/fb0 open (as last reported), else null. */
	get display()                                                    {
		const f = this.#frames;
		return f ? { get mode() { return f.mode; } } : undefined;
	}

	/**
	 * The latest frame the worker sent, as RGBA (see KernelInstance.frame()),
	 * or null with no display, while no program has it open, or before the
	 * first frame arrived. Each call also asks for a newer one (at most two
	 * requests are outstanding; the worker answers once the picture may have
	 * changed). Compare frameSeq to skip repainting an unchanged frame.
	 */
	frame(out                    )                      {
		// A 3D resource on virtio-gpu's scanout: read back from the renderer, which is here.
		if (this.#gpu?.scanout) return this.#gpu.frame(out);
		return this.#frames?.frame(out) ?? null;
	}

	/** Ask for a newer frame without converting the current one (see frame()). */
	requestFrame()       {
		this.#frames?.request();
	}

	/** Counts frames received with new pixels: frame() has something new when it changed. */
	get frameSeq()         {
		return this.#frames?.seq ?? 0;
	}

	/** A fresh frame: a round trip to the worker (with messages at most about 20 ms while the guest is busy; shared, about a millisecond). */
	readFrame(out                    )                               {
		if (this.#gpu?.scanout) return Promise.resolve(this.#gpu.frame(out));
		return this.#frames?.read(out) ?? Promise.resolve(null);
	}

	/**
	 * With the vsock option: listen() and connect() as inline (VsockHost).
	 * The protocol runs on this thread; the packets for the guest cross to
	 * the worker through the shared transport's ring (taken at the kernel's
	 * next clock read, about a millisecond) or, without it, as messages,
	 * which it takes while the kernel is suspended (up to 20 ms while the
	 * guest is busy); the guest's come back as messages, posted at the
	 * kernel's next task switch or yield.
	 */
	get vsock()                        {
		return this.#vsock;
	}

	/** A program on its own pty or on pipes, and exec(), as inline (tty.ts; the protocol runs on this thread). */
	                                                                                                             
	                                                                                
	spawn(file         , args                    , opts                           )                            {
		return this.#mounts.gate(() => this.#commands.gate(() => spawnOn(this.#vsock, file, args, opts)));
	}

	/** Take over a detachable session, as inline (tty.ts attachPty(); the protocol runs on this thread). */
	attach(session                             , opts                )               {
		return attachOn(this.#vsock, session, opts);
	}

	/**
	 * The detachable sessions open here, added to a snapshot from the worker
	 * (whose kernel only passes the packets). The kernel is at its snapshot
	 * point or stopped there, and the exit that ends these Ptys comes after
	 * the snapshot's answer, so they are the ones it has.
	 */
	#withTtys(received                )                 {
		const snap = receivedSnapshot(received);
		const ttys = ttySessions(this.#vsock);
		if (ttys.length) snap.ttys = ttys;
		return snap;
	}

	                                                                                                                      
	                                                                                                                                     
	exec(file        , args                    , opts              )                                           {
		return this.#mounts.gate(() => this.#commands.gate(() => execOn(this.#vsock, file, args, opts)));
	}

	/** A raw byte stream to a TCP server on the guest's loopback, as inline (kwtty's CONNECT; the protocol runs on this thread). */
	connect(port        , opts                 )                       {
		return this.#mounts.gate(() => this.#commands.gate(() => connectOn(this.#vsock, port, opts)));
	}

	/** HTTP/1.1 to a server on the guest's loopback, as inline (http.ts over connect()). */
	fetch(input                        , init              )                    {
		return fetchOver((port, o) => this.connect(port, o), input, init);
	}

	/** Host file systems in the guest, as inline (mounts.ts): the 9p server and the handlers run on this thread. */
	mount(path        , fs          , opts               )                 {
		return this.#mounts.mount(path, fs, opts);
	}

	get mounts()                             {
		return this.#mounts.mounts;
	}

	/** @internal createKernel's `mounts`, once the kernel runs. */
	startMounts(list                                )       {
		this.#mounts.mountAll(this.#mountsLeft ?? list);
	}

	/**
	 * @internal createKernel({ worker, restore, mounts }), before the worker
	 * boots: serve the snapshot's mounts again here (their 9p servers run on
	 * this thread). Returns the connections the restored kernel keeps.
	 */
	async restoreMounts(snap                , list                                )                    {
		const { keep, rest } = await this.#mounts.restore(snap.devices?.vsock?.mounts, list);
		this.#mountsLeft = rest;
		return [...keep];
	}

	/** Host commands, as inline (commands.ts): the handlers run on this thread. */
	addCommand(name        , handler             , opts                       )                {
		return this.#commands.add(name, handler, opts);
	}

	removeCommand(name        , opts                       )                {
		return this.#commands.remove(name, opts);
	}

	get commands()                                   {
		return this.#commands.commands;
	}

	/** @internal createKernel's `commands`, once the kernel runs. */
	startCommands(list                                  )       {
		this.#commands.addAll(list);
	}

	/** @internal createKernel's `gl`, once the kernel runs: served on this thread, as vsock is. */
	attachGl(gl                    )       {
		this.#gl = gl;
		if (gl && this.#result) gl.shutdown();
	}

	/** With the gl option: the GL renderer's host side (gl.ts), on this thread as inline. */
	get gl()                     {
		return this.#gl;
	}

	/** @internal createKernel's `vk`, once the kernel runs: served on this thread, as vsock is. */
	attachVk(vk                    )       {
		this.#vk = vk;
		if (vk && this.#result) vk.shutdown();
	}

	/** With the vk option: the Vulkan renderer's host side (vk.ts), on this thread as inline. */
	get vk()                     {
		return this.#vk;
	}

	/** @internal createKernel's `va`, once the kernel runs: served on this thread, as vsock is. */
	attachVa(va                    )       {
		this.#va = va;
		if (va && this.#result) va.shutdown();
	}

	/** With the va option: the VA-API decoder's host side (va.ts), on this thread as inline. */
	get va()                     {
		return this.#va;
	}

	/**
	 * With the shm option: open(), create() and openId() as inline. Each call
	 * is a round trip to the worker, which runs it when the kernel next
	 * suspends (up to 20 ms while the guest is busy), except reads: in place
	 * on this thread where the worker shared the kernel's memory (an SMP
	 * kernel with the shared transport: inPlace, readSync() and views() as
	 * inline), else with the shared transport at the kernel's next clock read
	 * (worker-shared.ts), else as a round trip; the worker copies and
	 * transfers the bytes.
	 */
	get shm()                        {
		return this.#shm;
	}

	/**
	 * With the serial option: the guest's serial ports, as inline
	 * (SerialHost). The ports and their backends run on this thread; the
	 * kernel's requests come from the worker in batches (at its next
	 * suspension) and the answers go back as messages, which the worker takes
	 * while the kernel is suspended (up to 20 ms while the guest is busy).
	 */
	get serial()                         {
		return this.#serial;
	}

	/**
	 * With the bluetooth option: the guest's Bluetooth controller, as inline
	 * (BluetoothHost). The controller runs on this thread; the kernel's
	 * packets come from the worker in batches (at its next suspension) and
	 * the controller's go back as messages.
	 */
	get bluetooth()                            {
		return this.#bluetooth;
	}

	/**
	 * With the usb option: the guest's USB devices. The devices' end runs in
	 * the worker, next to the kernel; a WebUSB device the worker can open
	 * itself is driven there, any other backend on this thread over messages
	 * (usb.ts UsbRemote).
	 */
	get usb()                        {
		return this.#usb;
	}

	/** With the sound option: the playback state, as the worker last reported it. */
	get sound()                                                                        {
		const s = this.#soundState;
		return s ? { state: s, playing: s.playing } : undefined;
	}

	/** With the soundIn option: the capture state, as the worker last reported it. */
	get soundIn()                                                                          {
		const s = this.#soundInState;
		return s ? { state: s, capturing: s.playing } : undefined;
	}

	/** With the camera option: the stream, as the worker last reported it. */
	get camera()                                                       {
		return this.#cameraFormat === undefined ? undefined : { format: this.#cameraFormat };
	}

	/**
	 * See KernelInstance.sync(): a round trip to the worker, which raises
	 * the sync IRQ and waits for every persistent disk to complete a flush
	 * issued after it (true), or `timeout` ms (false). A request still
	 * open when the kernel exits or the worker dies resolves false if a
	 * persistent disk was attached (nothing confirmed it), else true. After
	 * the exit it resolves true at once: the worker reported the exit only
	 * after the saves in flight had settled.
	 */
	sync(opts                       = {})                   {
		if (this.#result) return Promise.resolve(true);
		const id = this.#nextSync++;
		return new Promise((resolve) => {
			this.#syncs.set(id, resolve);
			this.#endpoint.post({ t: "sync", id, timeout: opts.timeout });
		});
	}

	/**
	 * Save the machine, as KernelInstance.snapshot(): the worker takes the
	 * snapshot and transfers it here (its memory is not copied again).
	 * Resume it with createKernel({ restore }), in worker mode or inline.
	 * Host file systems are kept only with `commit`, while the kernel waits
	 * at its consistent point (#commitHeld()); otherwise it rejects while
	 * they are mounted.
	 */
	snapshot(opts                  = {})                          {
		if (this.#result) return Promise.reject(new Error(`snapshot: the kernel has exited (${this.#result.reason})`));
		const { commit, hold } = opts;
		const why = this.#mounts.snapshotBlocker(!!commit);
		if (why) return Promise.reject(new Error(`snapshot: ${why}`));
		if (commit !== undefined && typeof commit !== "function") return Promise.reject(new TypeError("snapshot: commit must be a function"));
		if (hold !== undefined && (typeof hold !== "function" || !commit)) return Promise.reject(new TypeError("snapshot: hold must be a function, and needs commit"));
		const id = this.#nextSync++;
		return new Promise((resolve, reject) => {
			this.#snapshots.set(id, { resolve, reject, commit, hold });
			const drop = opts.dropCaches === undefined ? {} : { dropCaches: opts.dropCaches };
			this.#endpoint.post(commit ? { t: "snapshot", id, commit: true, commitTimeoutMs: opts.commitTimeoutMs, ...(hold ? { hold: true } : {}), ...drop } : { t: "snapshot", id, stop: opts.stop, ...drop });
		});
	}

	/**
	 * snapshot({ commit }): the worker holds the kernel at its consistent
	 * point with `snap`; run the commit here and tell the worker how it went.
	 * The worker's timeout (commitTimeoutMs) may give the snapshot up first:
	 * its "snapshot-result" then aborts the signal.
	 *
	 * Host file systems are saved here, as VsockDevice.saveState() does inline:
	 * their 9p servers run on this thread. The guest's side is at the
	 * consistent point; this side is too unless a request is unanswered
	 * (snapshotBusy()) or packets for the guest are still on the way to the
	 * worker (vsockIn: those it had delivered). Then the commit fails and the
	 * kernel goes on, as with a busy snapshot point inline.
	 */
	#commitHeld(id        , snap                , vsockIn        )       {
		const w = this.#snapshots.get(id);
		if (!w?.commit) return;
		if (this.#mounts.mounts.size) {
			const busy = vsockIn !== this.#vsockSent ? `${this.#vsockSent - vsockIn} vsock packets are on the way to the guest` : this.#mounts.snapshotBusy();
			if (busy) {
				if (!this.#result) this.#endpoint.post({ t: "snapshot-commit", id, ok: false, error: `host file systems: ${busy}` });
				return;
			}
			const mounts = this.#mounts.save();
			if (mounts && snap.devices.vsock) snap.devices.vsock = { ...snap.devices.vsock, mounts };
		}
		w.held = snap;
		const abort = (w.abort = new AbortController());
		void Promise.resolve().then(() => w.commit (snap, abort.signal)).then(() => {
			if (abort.signal.aborted || this.#result) return; // given up meanwhile (the worker's timeout, the exit)
			w.committed = true;
			this.#endpoint.post({ t: "snapshot-commit", id, ok: true });
			if (!w.hold) return;
			// The worker holds the kernel (no timeout) until told; the exit aborts `holding`.
			const holding = (w.holding = new AbortController());
			void Promise.resolve().then(() => w.hold (snap, holding.signal)).then((how)         => how, (e         ) => {
				this.#log(`[host] snapshot: the hold failed (${(e         )?.message ?? e}); stopping at the snapshot`);
				return "stop";
			}).then((how) => {
				w.decided = true;
				if (!this.#result && !holding.signal.aborted) this.#endpoint.post({ t: "snapshot-release", id, stop: how !== "continue" });
			});
		}, (e         ) => {
			if (!this.#result) this.#endpoint.post({ t: "snapshot-commit", id, ok: false, error: (e         )?.message ?? String(e) });
		});
	}

	/**
	 * Stop the kernel now (see KernelInstance.stop()). The worker confirms
	 * and is then ended; if it does not answer within 2 s it is ended anyway.
	 */
	stop(res                                     = {})                      {
		if (!this.#result && this.#stopTimer === undefined) {
			this.#endpoint.post({ t: "stop", code: res.code, reason: res.reason });
			this.#stopTimer = setTimeout(() => this.#finish({ code: res.code ?? 0, reason: res.reason ?? "stopped by the host", kind: "stopped" }), STOP_GRACE_MS);
		}
		return this.exited;
	}

	/**
	 * The disks' state as of the latest snapshot (every 500 ms, and final at
	 * exit): flags, flush count, and for a CowDisk its overlay, store and
	 * counters. Indexed as the `disks` option; see skippedDisks for the
	 * optional ones left out.
	 */
	get disks()                       {
		return this.#disks;
	}

	/** Disks whose spec was optional and could not be built, and why. */
	get skippedDisks()                         {
		return this.#skipped;
	}

	#diskOp(index        , op                     )                   {
		if (this.#result) return Promise.reject(new Error(`the kernel has exited (${this.#result.reason})`));
		const id = this.#nextSync++;
		return new Promise((resolve, reject) => {
			this.#diskOps.set(id, { resolve, reject });
			this.#endpoint.post({ t: "disk", id, index, op });
		});
	}

	/**
	 * Stop disk `index` (a CowDisk with a store, or an OpfsDisk) saving: the
	 * worker detaches it, waits for the save in flight and closes its store,
	 * so this thread may then replace or clear the store (the guest's later
	 * writes stay in the worker's memory; on an OpfsDisk they fail). Rejects
	 * if the kernel has exited.
	 */
	async detachDisk(index        )                {
		await this.#diskOp(index, "detach");
	}

	/** Disk `index`'s current content as a kwsparse image in parts (CowDisk or OpfsDisk exportParts(); gzipBlob() compresses them). */
	exportDisk(index        )                                                               {
		return this.#diskOp(index, "export")                                                                ;
	}

	/** With the profile option: the samples so far (a round trip), or after the exit the worker's last report. */
	profile()                                     {
		if (this.#result) return Promise.resolve(this.#profile);
		const id = this.#nextProfile++;
		return new Promise((resolve) => {
			this.#profiles.set(id, resolve);
			this.#endpoint.post({ t: "profile", id });
		});
	}

	/** The latest snapshot from the worker, with uptimeMs brought up to date while it runs. */
	stats()                {
		const s = this.#stats ;
		const vsock                         = this.#vsock ? { ...this.#vsock.stats } : undefined;
		return { ...s, vsock, shm: this.#shm?.stats, serial: this.#serial?.stats, bluetooth: this.#bluetooth?.stats, usb: this.#usb?.stats, uptimeMs: this.#result || !s.uptimeMs ? s.uptimeMs : s.uptimeMs + performance.now() - this.#statsAt };
	}
}

/**
 * createKernelOn() with opts.worker: checkWorkerOptions() has passed.
 * The worker starts first, so its startup overlaps loading the kernel
 * here: by default this thread downloads (or reads) and compiles it, the
 * engine compiling off-thread while it streams, and posts the
 * WebAssembly.Module; with `compileInWorker` the worker loads it. Measured
 * on 2026-11-14 (.agents/js.md, Worker mode), compiling here started the
 * kernel about 20 ms sooner on Node.
 */
export async function createKernelInWorker(platform          , opts                                                                                                  , progress                           , gpu              , mounts                                 = [], cameraStore                   )                        {
	const { signal } = opts;
	const src = opts.kernel ?? platform.defaultKernel();
	const compileHere = !opts.compileInWorker && !(src instanceof WebAssembly.Module);
	const log = opts.log ?? ((m        ) => console.error(m));
	const canShare = opts.shared !== false && sharedMemoryAvailable();
	if (opts.shared === true && !canShare)
		throw new BootError("support", "createKernel({ worker: true, shared: true }): SharedArrayBuffer cannot be used here (a browser page must be cross-origin isolated: COOP same-origin and COEP require-corp)");
	const shared = canShare ? newSharedControl() : undefined;
	// More than one CPU: their console output comes here through a shared ring (unused if the kernel gets one CPU).
	const consoleRing = shared && (opts.cpus ?? 1) > 1 ? newConsoleRing() : undefined;
	const soundObj = typeof opts.sound === "object" ? opts.sound : undefined;
	const soundRing = shared && soundObj && (soundObj.onChunk || soundObj.onRing) ? createSoundRing() : undefined;
	if (soundObj?.onRing && !soundObj.onChunk && !soundRing) log("[sound] onRing needs shared memory, and the sink has no onChunk: no PCM is delivered");
	const soundInObj = typeof opts.soundIn === "object" ? opts.soundIn : undefined;
	const soundInRing = shared && soundInObj && (soundInObj.read || soundInObj.onRing) ? createSoundInRing() : undefined;
	if (soundInObj?.onRing && !soundInObj.read && !soundInRing) log("[sound] the capture source has only onRing, which needs shared memory: the guest records silence");
	const cameraFrames = shared && typeof opts.camera === "object" && opts.camera.read ? createCameraFrames() : undefined;
	// (the source's compressed formats, read after createKernel awaited its prepare(); the worker's kernel offers them)
	const cameraCodecs = typeof opts.camera === "object" ? cameraSourceCodecs(opts.camera) : [];
	const cameraChunks = shared && cameraCodecs.length ? createChunkRing() : undefined;
	const endpoint = platform.spawnWorker ();
	const vm = new WorkerKernel(endpoint, {
		onOutput: opts.onOutput, onProgress: progress, log, onDiskError: opts.onDiskError,
		display: opts.display ?? (opts.gpu ? true : undefined), onDisplay: opts.onDisplay, onInput: opts.onInput, sound: opts.sound, soundRing, soundIn: opts.soundIn, soundInRing, camera: opts.camera, cameraFrames, cameraStore, cameraChunks, vsock: opts.vsock ?? true, shm: opts.shm, serial: opts.serial, bluetooth: opts.bluetooth, usb: opts.usb, shared,
		console: consoleRing, gpu,
	});
	// A snapshot's host file systems are served here again before the worker resumes the kernel.
	let vsockKeep                      ;
	if (opts.restore?.devices?.vsock?.mounts?.mounts.length) {
		try {
			vsockKeep = await vm.restoreMounts(opts.restore, mounts);
		} catch (e) {
			vm.abandon((e         )?.message ?? String(e));
			throw new BootError("boot", `snapshot: host file systems: ${(e         )?.message ?? e}`, { cause: e });
		}
	}
	let spec                , transfer               ;
	let tailscale                             ;
	try {
		let kernel                                   , kernelTransfer                = [], compileMs                    ;
		if (compileHere) {
			const t0 = performance.now();
			progress({ stage: "compile" });
			kernel = await loadKernelModule(src, { what: "kernel", readFile: platform.readFile, onProgress: progress, signal, smp: (opts.cpus ?? 1) > 1 });
			compileMs = performance.now() - t0;
			progress({ stage: "compiled", ms: compileMs, memory64: moduleIsMemory64(kernel) });
		} else [kernel, kernelTransfer] = await toWorkerSource(src, platform, "kernel", progress, signal);
		const [initrd, initrdTransfer] = opts.initrd == null ? [opts.initrd, []]
			: await toWorkerSource(opts.initrd, platform, "initrd", progress, signal);
		if (initrd instanceof WebAssembly.Module) throw new BootError("download", "initrd: a WebAssembly.Module is not an initramfs");
		if (signal?.aborted) throw new BootError("download", "aborted", { cause: signal.reason });
		const [disks, diskTransfer] = toWorkerDisks((opts.disks ?? [])              , platform);
		// The distro as a spec, made here (a relative URL against this page) and read-only.
		const distro = opts.distro === undefined ? undefined
			: toWorkerDisks([typeof opts.distro === "string" || opts.distro instanceof URL
				? distroSpecOf(opts.distro, platform.distroSpec) : readOnlySpec(opts.distro            )], platform)[0][0];
		const [restore, restoreTransfer] = toWorkerRestore(opts.restore, !!opts.transferRestore);
		// net.tailscale: the node runs here; the worker's NetStack passes its packets (attachTailscale()).
		let net = opts.net                       ;
		if (net?.tailscale) {
			tailscale = await startTailscale(platform.tailscale, net.tailscale, opts.onTailscale, log);
			net = { ...net };
			delete net.tailscale;
		}
		spec = {
			kernel, initrd, disks, distro, net, netTunnel: tailscale?.tunnelConfig(),
			cmdline: opts.cmdline,
			memoryMiB: opts.memoryMiB ?? platform.defaultMemoryMiB?.() ?? 2048,
			memoryFallbackMiB: opts.memoryFallbackMiB ?? platform.defaultMemoryFallbackMiB,
			memory64: opts.memory64,
			jit: opts.jit,
			cpus: opts.cpus,
			consoleSize: opts.consoleSize,
			statsIntervalMs: STATS_INTERVAL_MS,
			compileMs,
			display: vm.bootDisplay,
			sound: opts.sound ? { rate: soundObj?.rate, chunks: Boolean(soundObj?.onChunk && !(soundRing && soundObj?.onRing)), ...(soundRing && { ring: soundRing }) } : false,
			soundIn: opts.soundIn ? { ...(soundInRing && { ring: soundInRing }) } : false,
			camera: opts.camera ? { ...(cameraFrames && { frames: cameraFrames }), ...(cameraCodecs.length && { compressed: cameraCodecs }), ...(cameraChunks && { chunks: cameraChunks }) } : false,
			vsock: !!(opts.vsock ?? true),
			shm: !!opts.shm,
			serial: serialPorts(opts.serial) || undefined,
			bluetooth: !!opts.bluetooth || undefined,
			usb: usbPorts(opts.usb) || undefined,
			gpu: gpu ? "virgl" : !!opts.gpu,
			shared,
			console: consoleRing,
			restore,
			vsockKeep,
			profile: opts.profile === true ? {} : opts.profile || undefined,
		};
		transfer = [...kernelTransfer, ...initrdTransfer, ...diskTransfer, ...restoreTransfer];
	} catch (e) {
		void tailscale?.close();
		vm.abandon((e         )?.message ?? String(e));
		throw e;
	}
	if (signal) {
		const onAbort = () => endpoint.post({ t: "abort" });
		signal.addEventListener("abort", onAbort, { once: true });
		void vm.exited.then(() => signal.removeEventListener("abort", onAbort));
	}
	try {
		endpoint.post({ t: "boot", spec }, transfer);
	} catch (e) {
		// An engine that cannot post a WebAssembly.Module to a worker: let the worker load the kernel.
		const retry = compileHere && (typeof src === "string" || src instanceof URL || src instanceof ArrayBuffer || ArrayBuffer.isView(src));
		if (!retry) {
			void tailscale?.close();
			vm.abandon((e         )?.message ?? String(e));
			throw new BootError("support", `cannot send the kernel to the worker: ${(e         )?.message ?? e}`, { cause: e });
		}
		log(`[host] the compiled kernel could not be posted to the worker (${(e         )?.message ?? e}); the worker loads it itself`);
		try {
			const [kernel, kernelTransfer] = await toWorkerSource(src, platform, "kernel", progress, signal);
			endpoint.post({ t: "boot", spec: { ...spec, kernel, compileMs: undefined } }, [...transfer, ...kernelTransfer]);
		} catch (e2) {
			void tailscale?.close();
			vm.abandon((e2         )?.message ?? String(e2));
			throw e2;
		}
	}
	if (tailscale) vm.attachTailscale(tailscale, (opts.net           ).tailscale?.guestAddress !== false);
	await vm.started;
	return vm;
}
