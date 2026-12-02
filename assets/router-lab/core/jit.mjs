// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// Host side of kwemu's JIT tier (src/emu/jitcore.zig; contract in
// include/kw_emu.h and .agents/kwemu.md).
//
// A kernel whose kwemu is built with the tier (kernel/build.sh does so by
// default) imports three functions from module "unkernel":
//
//   kw_host_jit_caps() -> u32        bit 0 available, bit 1 32-bit memory
//                                    (the lowered vmlinux32.wasm), bit 2 eager
//                                    (tests only; never set here), bit 3
//                                    shared memory, bit 4 the kernel's table
//                                    is offered as env.table
//                                    (always, here), bit 5 the engine
//                                    compiles fixed-width SIMD (v128)
//   kw_host_jit_compile(ptr, len, slot, flags) -> i32
//                                    compile the module at ptr (it imports
//                                    env.memory and maybe env.table, exports
//                                    "f") and install "f"
//                                    in table slot `slot`; 0 ok, -1 failed;
//                                    flags bit 0: f(cpu = 0) returns at once
//   kw_host_jit_free(slot)           put the slot's original function back
//
// kwemu owns the slots: a pool of stub functions that are already in the
// kernel's exported __indirect_function_table, so the table never grows.
// Compiling is synchronous (new WebAssembly.Module / Instance); the modules
// are a few KiB. V8 compiles a wasm function only at its first call, which
// would otherwise come from kwemu after the import returned; with flags bit
// 0 the host calls f(0, 0, 0, 0) once (it returns at once), so that this
// compile happens inside the import as well, where other CPUs need not wait
// for this one's TLB flushes (kw_emu.h, "Flushes during a JIT compile").
// A failure returns -1 (kwemu then interprets that block for good) and
// never throws into the kernel. The only reference to a compiled
// module is its table slot, so a free (or the kernel being dropped)
// releases it. A kernel built without the tier never calls these imports.
//
// Released is not collected, though. A compiled module costs the engine
// more memory than the garbage collector sees (JavaScriptCore: about 24 KiB
// per real kwemu module, V8: about 12 KiB), and JavaScriptCore schedules its
// next collection from a heap size that includes the kernel's wasm memory:
// with 512 MiB of RAM it waited for about 3 GB of further allocation, which
// compiling never reaches, so freed modules were never collected. The host
// therefore counts what the engine has collected (a FinalizationRegistry on
// every module) and, while RETAINED_NUDGE or more freed modules are still
// uncollected, allocates a 64 MiB ArrayBuffer on every compile (not on a
// free, which is outside that window) and detaches it at once (transfer(0);
// it is never touched, so it costs about 10-30 us). JavaScriptCore counts
// the allocation towards its next collection, which then reclaims the
// modules. V8 (Chromium) starts a collection only for an allocation about
// as large as the external memory it already has, which includes the
// kernel's wasm memory: with 512 MiB of
// RAM a quiet page reached the refusal limit with 64 and 256 MiB nudges and
// collected at once with 512 MiB. So while nudges see no collection for
// NUDGE_PATIENCE_MS, each one is twice as large (up to NUDGE_MAX; an
// allocation that fails halves it). If an engine still does not collect,
// compiles are refused (-1, kwemu interprets those blocks) while
// RETAINED_LIMIT freed modules are uncollected.

/** JIT counters of one kernel (Kernel.jit.stats). */
                           
	                                                                                            
	                 
	                                                                                                          
	                   
	                                     
	                 
	                                                              
	             
	                                                                   
	                
	                                                                        
	              
	                                                                                 
	               
	                                                                                                    
	                  
	                                                                                                                               
	                     
	                                                    
	              
	                                                                                                
	                  
	                                                                            
	                 
	                                                                
	                    
	                                                                                     
	                 
	                                                                                                
	                
 

/**
 * kwemu's own counters, from a kernel built with -Dkwemu-stats
 * (`kernel/build.sh stats`) that has compiled at least one block.
 */
                             
	                                                         
	               
	   
	                                                                      
	                                                                      
	                                                                       
	                                                  
	   
	                
 

/** JitStats fields in the order of a counter mirror (JitHost.mirror, a secondary CPU's). */
const MIRROR_KEYS = ["compiled", "live", "maxLive", "freed", "failed", "compileMs", "bytes", "collected", "retained",
	"maxRetained", "gcNudges", "refused", "maxCompileMs"]                                               ;
/** Float64 slots of one mirror: enabled, requested, the counters, the emit buffer (0: none yet). */
export const JIT_MIRROR_WORDS = 2 + MIRROR_KEYS.length + 1;

/** The counters a secondary CPU's host mirrored (JitHostOptions.mirror). */
export function jitStatsFromMirror(m              )           {
	const st = { enabled: m[0] === 1, requested: m[1] === 1 }            ;
	MIRROR_KEYS.forEach((k, i) => (st[k] = m[2 + i] ?? 0));
	return st;
}

/** The emit buffer address a mirror recorded (undefined before the first compile). */
export function jitBufFromMirror(m              )                     {
	return m[JIT_MIRROR_WORDS - 1] || undefined;
}

/** Sum of several CPUs' counters (maxima summed too: they are per CPU). */
export function sumJitStats(first          , rest            )           {
	const st = { ...first };
	for (const o of rest) {
		st.enabled ||= o.enabled;
		st.requested ||= o.requested;
		for (const k of MIRROR_KEYS) st[k] = k === "maxCompileMs" ? Math.max(st[k], o[k]) : (st[k] < 0 || o[k] < 0 ? -1 : st[k] + o[k]);
	}
	return st;
}

                                 
	                                                                         
	                  
	                                                                             
	                                 
	                                                                
	                        
	                            
	                                                                                                                    
	                       
	                                                                                                         
	                       
	   
	                                                                      
	                                                                     
	                                                
	   
	                      
 

const CAP_AVAILABLE = 1;
const CAP_MEM32 = 2;
const CAP_SHARED = 8;
/** The kernel's function table is offered to modules as env.table. */
const CAP_TABLE = 16;
/** The engine compiles fixed-width SIMD: kwemu may emit v128 code. */
const CAP_SIMD = 32;
/**
 * A module whose function returns i8x16.popcnt(i8x16.splat(0)): engines
 * without SIMD (V8 on an x86-64 without SSE4.1) do not validate it.
 */
const SIMD_PROBE = new Uint8Array([0, 97, 115, 109, 1, 0, 0, 0, 1, 5, 1, 96, 0, 1, 123, 3, 2, 1, 0, 10, 10, 1, 8, 0, 65, 0, 253, 15, 253, 98, 11]);
/** Whether this engine compiles fixed-width SIMD (cap bit 5). */
export function jitSimd()          {
	try {
		return WebAssembly.validate(SIMD_PROBE);
	} catch {
		return false;
	}
}
/** kw_host_jit_compile flags bit 0: f(x, 0, irqp, jl) returns 0 at once. */
const WARM = 1;
/** kwemu's emit buffer is 32 KiB; anything much larger is not from kwemu. */
const MAX_MODULE = 1 << 20;
/** Failure messages logged before going quiet. */
const MAX_LOGGED = 5;
/** Words in kwemu.Stats with -Dkwemu-stats (src/emu/kwemu.zig), and the offset of icount in struct kw_cpu. */
const KWEMU_STATS_WORDS = 11 + 192 + 2 + 192 + 40 + 64 + 3 * 256;
const KW_CPU_ICOUNT = 32;
/** Uncollected freed modules from which every compile and free prompts a collection. */
const RETAINED_NUDGE = 256;
/** Uncollected freed modules at which compiles are refused until the engine catches up. */
const RETAINED_LIMIT = 2048;
/** Size of one prompt. Untouched and detached at once, so it costs address space only briefly. */
const NUDGE_BYTES = 64 << 20;
/** Largest prompt (the size doubles while prompts do not lead to a collection). */
const NUDGE_MAX = 2 ** 32;
/** Prompts without a collection for this long double the prompt size. */
const NUDGE_PATIENCE_MS = 250;

/** Table index API shared by table64 (BigInt indices) and 32-bit tables. */
                    
	                                 
	                                     
	                                                  
 

                                                                            

export class JitHost {
	         stats          ;
	#opts                ;
	#table                      ;
	#big = false;
	/** slot -> the function it held before its first compile (kwemu's stub). */
	#saved = new Map                 ();
	#logged = 0;
	/** Collected-module counter, or undefined when the engine has no FinalizationRegistry. */
	#fin                                          ;
	#nudgeAt        ;
	#limit        ;
	#nudgeBytes = NUDGE_BYTES;
	/** When, and at which `collected` count, the prompt size was last reconsidered. */
	#nudgeCheckAt = 0;
	#nudgeCheckCollected = 0;
	/** -Dkwemu-stats kernels: the stats-only exports, and the emit buffer of the first compile. */
	#debugStats                                                  ;
	#cpuOfBuf                                       ;
	/** The engine compiles SIMD (asked once, at the first kw_host_jit_caps). */
	#simd                     ;
	#buf                    ;

	constructor(opts                ) {
		this.#opts = opts;
		const enabled = opts.enabled !== false && typeof WebAssembly === "object" &&
			typeof WebAssembly.Module === "function" && typeof WebAssembly.Instance === "function";
		const tracked = typeof FinalizationRegistry === "function";
		this.stats = {
			enabled, requested: false, compiled: 0, live: 0, maxLive: 0, freed: 0, failed: 0, compileMs: 0, maxCompileMs: 0, bytes: 0,
			collected: tracked ? 0 : -1, retained: tracked ? 0 : -1, maxRetained: tracked ? 0 : -1, gcNudges: 0, refused: 0,
		};
		if (tracked) this.#fin = new FinalizationRegistry(() => this.#collected());
		this.#nudgeAt = opts.retainedNudge ?? RETAINED_NUDGE;
		this.#limit = opts.retainedLimit ?? RETAINED_LIMIT;
		this.#publish();
	}

	/** Copy the counters to the mirror, if any. */
	#publish()       {
		const m = this.#opts.mirror;
		if (!m) return;
		const st = this.stats;
		m[0] = st.enabled ? 1 : 0;
		m[1] = st.requested ? 1 : 0;
		MIRROR_KEYS.forEach((k, i) => (m[2 + i] = st[k]));
		m[JIT_MIRROR_WORDS - 1] = this.#buf ?? 0;
	}

	/** Bind to the kernel instance's function table; call after instantiation, before _start. */
	attach(exports                     )       {
		const t = exports.__indirect_function_table;
		this.#table = t instanceof WebAssembly.Table ? (t                       ) : undefined;
		this.#big = typeof this.#table?.length === "bigint";
		const ds = exports.kw_debug_stats, cb = exports.kw_debug_cpu_of_jit_buf;
		this.#debugStats = typeof ds === "function" ? (ds                                      ) : undefined;
		this.#cpuOfBuf = typeof cb === "function" ? (cb                           ) : undefined;
		this.#buf = undefined;
	}

	/**
	 * kwemu's counters, if the kernel exports them (-Dkwemu-stats) and has
	 * compiled a block (that is how the cpu is found). It writes the emit
	 * buffer, which is free outside kw_host_jit_compile, so any call from
	 * JavaScript is safe.
	 */
	kwemuStats(of                     = this.#buf)                         {
		if (!this.#debugStats || !this.#cpuOfBuf || this.#buf === undefined || of === undefined) return undefined;
		// `of`: the emit buffer of another CPU (SMP, jitBufFromMirror): its
		// counters are copied through this CPU's buffer, which is free
		// while this host's JavaScript runs.
		const cpu = this.#cpuOfBuf(BigInt(of));
		// The emit buffer (32 KiB) is free between compiles: copy the
		// counters (10152 bytes) into it, then read them.
		this.#debugStats(cpu, BigInt(this.#buf));
		const v = new DataView(this.#opts.memory().buffer);
		const words           = [];
		for (let i = 0; i < KWEMU_STATS_WORDS; i++) words.push(Number(v.getBigUint64(this.#buf + 8 * i, true)));
		return { icount: Number(v.getBigUint64(Number(cpu) + KW_CPU_ICOUNT, true)), words };
	}

	/** The three `unkernel` imports. */
	imports()                          {
		return {
			kw_host_jit_caps: ()         => this.caps(),
			kw_host_jit_compile: (ptr                 , len                 , slot        , flags         )         =>
				this.compile(ptr, len, slot, flags ?? 0),
			kw_host_jit_free: (slot        )       => this.free(slot),
		};
	}

	caps()         {
		this.stats.requested = true;
		this.#publish();
		if (!this.stats.enabled) return 0;
		if (!this.#table) {
			this.#warn("the kernel exports no __indirect_function_table; JIT off");
			return 0;
		}
		const shared = typeof SharedArrayBuffer !== "undefined" && this.#opts.memory().buffer instanceof SharedArrayBuffer;
		this.#simd ??= jitSimd();
		return CAP_AVAILABLE | (this.#opts.memory64() ? 0 : CAP_MEM32) | (shared ? CAP_SHARED : 0) | CAP_TABLE | (this.#simd ? CAP_SIMD : 0);
	}

	compile(ptr                 , len                 , slot        , flags = 0)         {
		const st = this.stats;
		if (st.retained >= this.#nudgeAt) this.#nudge();
		if (st.retained >= this.#limit) {
			// Not a failure: the engine has not caught up with collecting yet.
			if (st.refused++ === 0) this.#opts.log?.(`[jit] ${st.retained} freed modules not collected by the engine yet; refusing compiles until it catches up`);
			this.#publish();
			return -1;
		}
		const t0 = performance.now();
		try {
			const table = this.#table;
			if (!st.enabled || !table) throw new Error("JIT not enabled");
			if (!this.#validSlot(slot)) throw new Error(`bad slot ${slot}`);
			const p = Number(ptr), n = Number(len);
			this.#buf ??= p;
			const mem = this.#opts.memory();
			if (!(n > 0 && n <= MAX_MODULE && p >= 0 && p + n <= mem.buffer.byteLength)) throw new Error(`bad module range ${p}+${n}`);
			// The Module constructor copies the bytes, so a view into the
			// kernel's memory is enough, unless the memory is shared (the JS
			// API takes no shared views; V8 accepts them, others need not).
			const view = new Uint8Array(mem.buffer, p, n);
			const module = new WebAssembly.Module(mem.buffer instanceof ArrayBuffer ? view : view.slice());
			const f = new WebAssembly.Instance(module, { env: { memory: mem, table: table                                 } }).exports.f;
			if (typeof f !== "function") throw new Error("the module exports no function f");
			// cpu = 0: f returns at once, after V8 has compiled it (flags bit 0).
			if (flags & WARM) (f                                                                )(0n, 0n, 0n, 0n);
			const idx = this.#big ? BigInt(slot) : slot;
			const prev = table.get(idx);
			table.set(idx, f);
			this.#fin?.register(module, 0);
			// A compile into an installed slot (after a second kw_cpu_init,
			// which forgets slots) replaces it and keeps the original stub.
			if (this.#saved.has(slot)) this.#freed();
			else this.#saved.set(slot, prev);
			st.compiled++;
			st.bytes += n;
			return 0;
		} catch (e) {
			st.failed++;
			this.#warn(`compile into slot ${slot} failed: ${(e         )?.message ?? e}`);
			return -1;
		} finally {
			const ms = performance.now() - t0;
			st.compileMs += ms;
			if (ms > st.maxCompileMs) st.maxCompileMs = ms;
			st.live = this.#saved.size;
			if (st.live > st.maxLive) st.maxLive = st.live;
			this.#publish();
		}
	}

	free(slot        )       {
		try {
			const orig = this.#saved.get(slot);
			if (!this.#saved.has(slot) || !this.#table) throw new Error(`free of slot ${slot}, which holds no compiled block`);
			this.#table.set(this.#big ? BigInt(slot) : slot, orig);
			this.#saved.delete(slot);
			this.#freed();
		} catch (e) {
			this.stats.failed++;
			this.#warn((e         )?.message ?? String(e));
		} finally {
			this.stats.live = this.#saved.size;
			this.#publish();
		}
	}

	#freed()       {
		const st = this.stats;
		st.freed++;
		if (!this.#fin) return;
		st.retained = st.freed - st.collected;
		if (st.retained > st.maxRetained) st.maxRetained = st.retained;
	}

	#collected()       {
		const st = this.stats;
		st.collected++;
		// A module replaced without a free is counted as freed, so this
		// never goes below 0; max() guards against the order of callbacks.
		st.retained = Math.max(0, st.freed - st.collected);
		this.#publish();
	}

	/** Make the engine count a large allocation towards its next garbage collection. */
	#nudge()       {
		// Collections are reported asynchronously (finalizers), so judge a
		// size only after a while, never within one burst of compiles.
		const now = performance.now();
		if (this.stats.collected !== this.#nudgeCheckCollected) {
			this.#nudgeCheckCollected = this.stats.collected;
			this.#nudgeCheckAt = now;
		} else if (now - this.#nudgeCheckAt >= NUDGE_PATIENCE_MS) {
			if (this.#nudgeCheckAt > 0 && this.#nudgeBytes < NUDGE_MAX) this.#nudgeBytes *= 2;
			this.#nudgeCheckAt = now;
		}
		try {
			const ab = new ArrayBuffer(this.#nudgeBytes)              ;
			// Detaching frees the backing store now (no mapping waits for
			// the collection); the engine has already counted it.
			ab.transfer?.(0);
			this.stats.gcNudges++;
		} catch {
			// Out of address space (phones): try smaller next time.
			if (this.#nudgeBytes > 1 << 20) this.#nudgeBytes >>= 1;
		}
	}

	/** An existing, non-null table entry that is not slot 0 (the null function). */
	#validSlot(slot        )          {
		const table = this.#table ;
		if (!Number.isInteger(slot) || slot <= 0 || slot >= Number(table.length)) return false;
		return this.#saved.has(slot) || typeof table.get(this.#big ? BigInt(slot) : slot) === "function";
	}

	#warn(msg        )       {
		if (this.#logged >= MAX_LOGGED) return;
		this.#logged++;
		this.#opts.log?.(`[jit] ${msg}${this.#logged === MAX_LOGGED ? " (further JIT messages suppressed)" : ""}`);
	}
}
