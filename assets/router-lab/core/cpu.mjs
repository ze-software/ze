// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// A secondary CPU of an SMP kernel (CONFIG_SMP; kernel.md, SMP): another
// instance of the same module on the same shared memory, in its own thread
// (a worker the platform starts: Platform.spawnCpu, js/node/cpu.ts and
// js/web/cpu.ts). CPU 0
// (Kernel, kernel.ts) keeps every device; this side serves only what any
// CPU needs: task switching (its own JSPI stacks: a task's stack lives in
// the thread that started it; a task the kernel moves starts on a fresh
// stack on its new CPU, and wasm_stack_drop then tells the old one's host),
// the clocks, randomness, console output (into the console ring that every
// CPU shares, console-ring.ts), panic text (posted to CPU 0's host), and
// kwemu's JIT tier: this CPU's kwemu compiles what it
// finds hot into this instance's own function table (jit.ts), whose
// counters it mirrors for CPU 0's stats(). Its idle blocks the thread in
// the kernel itself (memory.atomic.wait32 on its word of pending
// interrupts), so nothing here waits. Any other import is a kernel bug on
// this CPU: it ends the session.
// Universal: no node: imports, no DOM.

import { ConsoleRing,                                     } from "./console-ring.mjs";
import { JitHost } from "./jit.mjs";
import { ERRNO, STACK_DROPPED, dropStack, never, stackDropped, yieldToEventLoop } from "./wasi.mjs";
import { errorText } from "./output.mjs";

/** What CPU 0's host sends to start a CPU (structured-cloneable). */
                          
	                            
	            
	                                                     
	             
	   
	                                                                      
	                                                                   
	                                                                    
	                                                   
	   
	                 
	                           
	                                  
	                           
	                                                             
	             
	                                                                                                                   
	                 
	   
	                                                                       
	                                                                        
	                                                                       
	                       
	   
	                 
	   
	                                                              
	                                                                    
	   
	                
	   
	                                                                        
	                                                                      
	                                           
	   
	                     
	                                                             
	             
	                                                                          
	                  
	                                                                                                                     
	                         
	                                                                                   
	                           
	                                                                                                    
	                         
 

/** Messages from a CPU to CPU 0's host. */
                        
	                  
	                                                                                              
	                                              
	                                 
	                                            
	                           
	                             
	                             
	                               

/** CPU 0's handle on a started CPU (Platform.spawnCpu). */
                              
	                                                                                     
	                  
 

/** This CPU's way to CPU 0's host. */
                          
	                                                      
 

/**
 * Console batches by number, for CPU 0's host where it reads the console
 * ring itself (inline and the messages transport; console-ring.ts). It takes
 * batches out of the ring on its own thread, and another CPU that finds the
 * ring full takes one out and posts it, which CPU 0's host gets only once
 * CPU 0 suspends. Every take numbers its batch under the ring's lock, so
 * batches are written by number: one that comes early waits here for those
 * before it. At exit, what waits goes out in order without the numbers that
 * never came. Panic text (fd 2) is one CPU's (panic_cpu) and is not
 * ordered.
 */
export class ConsoleOrder {
	/** The next number to write (wraps as an int32, as the ring's counter does). */
	        next = 0;
	        held = new Map                    ();
	        emit                             ;

	constructor(emit                             ) {
		this.emit = emit;
	}

	/** Nothing waits for an earlier batch. */
	get empty()          {
		return this.held.size === 0;
	}

	/** Write batch `seq` once every earlier one is written. */
	put(seq        , bytes            )       {
		if (seq !== this.next) {
			// One that flush() gave up on: write it now rather than never.
			if (((seq - this.next) | 0) < 0) this.emit(bytes);
			else this.held.set(seq, bytes);
			return;
		}
		this.next = (seq + 1) | 0;
		this.emit(bytes);
		if (!this.held.size) return;
		for (let b = this.held.get(this.next); b; b = this.held.get(this.next)) {
			this.held.delete(this.next);
			this.next = (this.next + 1) | 0;
			this.emit(b);
		}
	}

	/** At exit: write everything held, in order, skipping the numbers still on the way. */
	flush()       {
		if (!this.held.size) return;
		const base = this.next;
		const seqs = [...this.held.keys()].sort((a, b) => ((a - base) | 0) - ((b - base) | 0));
		for (const s of seqs) {
			const b = this.held.get(s) ;
			this.held.delete(s);
			this.next = (s + 1) | 0;
			this.emit(b);
		}
	}
}

const CLOCK_REALTIME = 0;
const CLOCK_THREAD_CPUTIME = 3;
/** KW_IPI_STOP (kernel asm/irq.h). */
const IPI_STOP = 1 << 26;

/** Run CPU `init.cpu` on this thread until the session ends (the owner terminates the thread). */
export async function runCpu(init         , port         )                {
	const { cpu, memory, module, clock } = init;
	const i32 = new Int32Array(memory.buffer);
	// The session ends here: stop CPU 0 (the stop IPI, which the kernel
	// takes even while spinning with interrupts off), which may wait for
	// this CPU and then never take the message.
	const stopCpu0 = () => {
		if (!init.irqWord0) return;
		Atomics.or(i32, init.irqWord0 >> 2, IPI_STOP);
		Atomics.notify(i32, init.irqWord0 >> 2);
	};
	const fatal = (msg        ) => {
		port.post({ t: "fatal", msg: `CPU ${cpu}: ${msg}` });
		stopCpu0();
	};
	// JSPI is per thread in principle (a browser's worker may lack what its page has).
	if (typeof WebAssembly.Suspending !== "function" || typeof WebAssembly.promising !== "function") {
		fatal("this thread has no JSPI (WebAssembly.Suspending / WebAssembly.promising)");
		return;
	}
	// The start function initialises the data only while this reads 0
	// (CPU 0's instance did, and the kernel keeps the word reserved).
	if (!init.initFlag || Atomics.load(i32, init.initFlag >> 2) !== 2) {
		fatal(`the data-segment flag at ${init.initFlag} is not 2: a new instance would initialise the memory again`);
		return;
	}
	// The memory never grows (initial == maximum), so one view of each kind
	// serves every call: a new DataView per clock read cost about 150 ns.
	const u8View = new Uint8Array(memory.buffer);
	const dvView = new DataView(memory.buffer);
	const u8 = () => u8View;
	const dv = () => dvView;
	const resumers = new Map                                ();
	const ring = new ConsoleRing(init.console);
	// "post": a batch out of the full ring, for CPU 0's host (transferred).
	const postBatch = (b              ) => port.post({ t: "out", seq: b.seq, bytes: b.bytes }, [b.bytes.buffer               ]);
	let exited = false;
	let retFromFork                                                   ;
	const trap = (e         ) => {
		if (exited || e === STACK_DROPPED) return;
		exited = true;
		port.post({ t: "trap", error: `CPU ${cpu}: ${errorText(e)}` });
		stopCpu0();
	};

	const wasi                          = {
		clock_time_get(id        , _precision        , time        )         {
			if (id === CLOCK_REALTIME) {
				dv().setBigUint64(time, BigInt(Date.now()) * 1000000n, true);
				return ERRNO.SUCCESS;
			}
			if (id > CLOCK_THREAD_CPUTIME) return ERRNO.INVAL;
			const ns = Math.round((performance.timeOrigin + performance.now() - (clock ? clock[0]  : init.epochMs)) * 1e6);
			const v = dv();
			v.setUint32(time, ns >>> 0, true);
			v.setUint32(time + 4, Math.floor(ns / 4294967296), true);
			return ERRNO.SUCCESS;
		},
		random_get(buf        , len        )         {
			const m = u8();
			// Through a copy: getRandomValues refuses a shared memory's view in browsers.
			for (let off = 0; off < len; off += 65536) {
				const n = Math.min(len - off, 65536);
				m.set(crypto.getRandomValues(new Uint8Array(n)), buf + off);
			}
			return ERRNO.SUCCESS;
		},
		// The console (1) into the shared ring, in the kernel's order; panic text (2) to CPU 0's host.
		fd_write(fd        , iovs        , n        , nwritten        )         {
			if (fd !== 1 && fd !== 2) return ERRNO.BADF;
			const v = dv(), m = u8();
			let total = 0;
			for (let i = 0; i < n; i++) {
				const p = v.getUint32(iovs + 8 * i, true), len = v.getUint32(iovs + 8 * i + 4, true);
				if (!len) continue;
				if (fd === 1) ring.write(m, p, len, init.consoleFull, postBatch);
				else port.post({ t: "err", bytes: m.slice(p, p + len) });
				total += len;
			}
			v.setUint32(nwritten, total, true);
			return ERRNO.SUCCESS;
		},
		// (JSPI) Every CPU yields to its host now and then (traps.c, every
		// 20 ms of user code): this thread's event loop runs the engine's
		// housekeeping there, which nothing else would let it do (the
		// thread idles in the kernel itself). V8 collects the JIT's freed
		// modules only then: finalizers and the collector's last pass
		// are tasks, and without them the JIT host saw nothing collected,
		// prompted collections with ever larger allocations (one stalled
		// this CPU for 0.58 s) and would have refused to compile.
		sched_yield: new WebAssembly.Suspending(() => {
			if (exited) return never();
			return yieldToEventLoop().then(() => (exited ? never() : ERRNO.SUCCESS));
		}),
		proc_exit: new WebAssembly.Suspending((code        ) => {
			if (!exited) {
				exited = true;
				port.post({ t: "exit", code });
				stopCpu0();
			}
			return never();
		}),
	};
	// This instance's own table (attached below, before the kernel runs
	// here) and its own modules: kwemu's state for this CPU is used only
	// by this instance.
	const jit = new JitHost({
		enabled: init.jit, memory: () => memory, memory64: () => init.memory64, mirror: init.jitMirror,
		log: (msg) => port.post({ t: "log", msg: `CPU ${cpu}: ${msg}` }),
	});
	const unkernel                          = {
		wasm_init_flag: ()         => BigInt(init.initFlag),
		wasm_cpu_count: ()         => init.cpus,
		wasm_cpu_start: ()         => -38, // ENOSYS: only CPU 0 starts CPUs
		...jit.imports(),
		// A task started on a fresh stack on another CPU: its old one here never runs again.
		wasm_stack_drop(task        )       {
			dropStack(resumers, task);
		},
		wasm_dump_stacktrace(buf        , max        )       {
			const s = new TextEncoder().encode(new Error().stack ?? "");
			const n = Math.min(s.length, Number(max) - 1);
			u8().set(s.subarray(0, n), Number(buf));
			u8()[Number(buf) + n] = 0;
		},
		// (JSPI) Park prev, run next, as on CPU 0 (kernel.ts), with this thread's stacks.
		wasm_switch_to: new WebAssembly.Suspending((prev        , next        , isNew         , prevDead         ) => {
			if (exited) return never();
			const parked = prevDead ? stackDropped() : new Promise        ((r) => resumers.set(prev, r));
			if (isNew) {
				dropStack(resumers, next);
				queueMicrotask(() => {
					retFromFork(prev, next).then(() => trap(new Error("task returned from ret_from_fork")), trap);
				});
			} else {
				const resume = resumers.get(next);
				if (!resume) {
					trap(new Error(`switch to unknown task 0x${next.toString(16)}`));
					return never();
				}
				resumers.delete(next);
				resume(prev);
			}
			return parked;
		}),
	};
	const imports                                          = { env: { memory }, unkernel, wasi_snapshot_preview1: wasi };
	for (const imp of WebAssembly.Module.imports(module)) {
		const mod = (imports[imp.module] ??= {});
		if (imp.name in mod) continue;
		const name = `${imp.module}.${imp.name}`;
		mod[imp.name] = () => {
			fatal(`the kernel called ${name}, which only CPU 0's host serves`);
			throw new Error(`${name} called on CPU ${cpu}`);
		};
	}

	let instance                      ;
	try {
		instance = await WebAssembly.instantiate(module, imports                       );
	} catch (e) {
		fatal(`instantiation failed: ${(e         )?.message ?? e}`);
		return;
	}
	const ex = instance.exports;
	const entryName = init.resume ? "kw_secondary_resume" : "kw_secondary_entry";
	if (typeof ex[entryName] !== "function") {
		fatal(`this kernel has no ${entryName} export`);
		return;
	}
	jit.attach(ex);
	retFromFork = WebAssembly.promising(ex.ret_from_fork                                   )                      ;
	const entry = WebAssembly.promising(ex[entryName]                             );
	port.post({ t: "running" });
	entry(init.idle).then(() => trap(new Error(`${entryName} returned`)), trap);
}
