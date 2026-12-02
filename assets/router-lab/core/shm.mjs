// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// Guest shmem files read and written in place: the host side of kwshm
// (drivers/misc/kwshm.c in the kernel tree).
//
// The kernel runs in the direct map, so the pages of a guest shmem file (a
// memfd, a file in /dev/shm) already lie in the kernel's memory; kwshm
// tells the host which pages a file occupies and holds them (pinned) while
// the host may look. An export is a file, or a page-aligned range of one,
// with an id; the kernel announces each one with its page list
// (wasm_driver_shm_attach, copied during the call), withdraws it with
// wasm_driver_shm_detach and only then lets the pages go. Exports come from
// two places:
//  - the host: open or create a file in /dev/shm by name, refresh it, check
//    whether it went stale, close it. These are requests: queued here,
//    signalled with IRQ 7, taken by a kernel work item
//    (wasm_driver_shm_request) and answered (wasm_driver_shm_reply), so
//    each is a round trip through the kernel;
//  - the guest: ioctl KWSHM_IOC_EXPORT on /dev/kwshm exports a shmem fd and
//    returns its id, which a guest program sends to the host however it
//    likes; openId() picks it up (the page list is already here). It lives
//    until the guest releases it or closes /dev/kwshm.
// Holes are allocated on export, so every page is the file's. Pages a
// truncation removes stay held, so the host's view may go stale but never
// points at freed memory; isStale() asks the kernel, refresh() takes the
// file's current pages.
//
// Layers: ShmDevice is the kernel's end on the kernel's thread (the five
// imports, the request queue, the page lists, and the copies). ShmClient is
// the API (`vm.shm`), built on a backend that runs ShmCalls: inline it calls
// ShmDevice directly; in worker mode the calls cross as messages and run in
// the worker (worker-serve.ts), where the kernel's memory is, and read()
// returns the bytes transferred back. Either way read() and write() copy
// once across the page list. No import suspends.
//
// In place (readSync(), views(); ShmFile.inPlace): inline always. In worker
// mode where the kernel's memory is a SharedArrayBuffer (an SMP kernel) and
// the shared transport is on, the worker posts that memory and a slot table
// (ShmShareServer, ShmInPlace below); each info reply then carries the
// export's page runs, and reads and views run on the owner's thread with no
// message. The slot table keeps that safe without the kernel's help: a slot
// per export holds a token while its page list is current, and a pin the
// owner sets while it touches the pages. The kernel frees an export's pages
// only after its detach (or, for a refresh, the new list's attach) import
// returned; in that import the worker clears the token and, if the owner
// has the slot pinned, waits (Atomics.wait, at most PIN_WAIT_MS) for the
// unpin. The owner pins, then checks the token (both sequentially
// consistent), so either it sees the token gone (EAGAIN: take the message
// path, which says what happened) or the worker sees the pin and waits. A
// read pins for its copy; views() pins until the current task's microtasks
// run. Elsewhere (the UP kernel's memory is not shared) the worker's
// shared transport serves read() at the kernel's next clock read
// (worker-shared.ts), and without the shared transport it is a message.

/** kwshm's page size. */
export const SHM_PAGE_SIZE = 4096;
/** sizeof(struct kwshm_req) in the kernel: op, tag, id, flags (u32), size (u64), name[256]. */
const REQ_SIZE = 280;
const NAME_MAX = 255;
const OP_OPEN = 1;
const OP_CREATE = 2;
const OP_REFRESH = 3;
const OP_CHECK = 4;
const OP_CLOSE = 5;
const REFRESH_FORCE = 1;
/** wasm_driver_shm_attach() flags. */
const FLAG_WRITABLE = 1;
const FLAG_GUEST = 2;
const DEFAULT_TIMEOUT_MS = 10000;

const ERRNO_NAMES                         = {
	1: "EPERM", 2: "ENOENT", 5: "EIO", 9: "EBADF", 11: "EAGAIN", 12: "ENOMEM", 13: "EACCES", 16: "EBUSY",
	17: "EEXIST", 19: "ENODEV", 20: "ENOTDIR", 21: "EISDIR", 22: "EINVAL", 27: "EFBIG", 28: "ENOSPC",
	30: "EROFS", 36: "ENAMETOOLONG", 40: "ELOOP", 95: "EOPNOTSUPP",
};

/** Why a shm operation failed: `code` is the errno name (ENOENT, EINVAL, ...). */
export class ShmError extends Error {
	         code        ;
	constructor(code        , message        ) {
		super(message);
		this.name = "ShmError";
		this.code = code;
	}
}

function errnoError(errno        , what        )           {
	const code = ERRNO_NAMES[errno] ?? `E${errno}`;
	return new ShmError(code, `${what}: ${code}`);
}

/** An export, as the kernel last described it. */
                          
	           
	                      
	             
	                                                   
	              
	                                                                                                                                    
	                  
	                                                                                      
	               
	                                                                                                                   
	                   
 

/** What a machine snapshot keeps of kwshm (ShmDevice.saveState()): the exports and their pages. */
                              
	                                                                                    
	                
 

/** One request the API runs: inline on ShmDevice, in worker mode in the worker. */
                     
	                                                
	                                                                               
	                              
	                                                                  
	                                               
	                                               
	                                                            
	                                                                

/** What a ShmCall gives: an export's info (open, create, openId, refresh), a flag (check), bytes (read) or nothing. */
                                                                       

/** Runs of consecutive pages: start offset in the export, linear address, length (bytes). */
                
	                     
	                     
	                     
 

                            
	              
 

/**
 * An export's page runs for the owner's thread (worker mode with a shared
 * memory): its slot in ShmShareServer's table and the token the slot holds
 * while these runs are current, and the bytes they cover.
 */
                                        
	             
	              
	             
	                  
 

/** Visit the runs under [offset, offset + length): fn(linear address, position in the range, bytes). */
function eachRun(r      , offset        , length        , fn                                                )       {
	const off = r.runOff;
	let lo = 0, hi = off.length - 1;
	while (lo < hi) {
		const mid = (lo + hi + 1) >> 1;
		if (off[mid]  <= offset) lo = mid;
		else hi = mid - 1;
	}
	for (let i = lo, pos = 0; pos < length; i++) {
		const inRun = offset + pos - off[i] ;
		const n = Math.min(r.runLen[i]  - inRun, length - pos);
		fn(r.runAddr[i]  + inRun, pos, n);
		pos += n;
	}
}

function checkRange(id        , size        , offset        , length        , what        )       {
	if (!Number.isInteger(offset) || !Number.isInteger(length) || offset < 0 || length < 0 || offset + length > size)
		throw new ShmError("EINVAL", `${what}: ${offset}+${length} is outside export ${id} (${size} bytes)`);
}

/** Copy [offset, offset + length) of runs `r` out of `mem` into `out` (or a new array). */
function copyOut(mem            , r      , offset        , length        , out                        , what        )             {
	const dst = out ?? new Uint8Array(length);
	if (dst.length < length) throw new ShmError("EINVAL", `${what}: the buffer is smaller than ${length} bytes`);
	eachRun(r, offset, length, (a, pos, n) => dst.set(mem.subarray(a, a + n), pos));
	return dst;
}

/** Merge a page list into runs of consecutive pages. */
function toRuns(pages             )                                             {
	let n = 0;
	for (let i = 0; i < pages.length; i++) if (!i || pages[i] !== pages[i - 1]  + SHM_PAGE_SIZE) n++;
	const runOff = new Float64Array(n), runAddr = new Uint32Array(n), runLen = new Float64Array(n);
	let r = -1;
	for (let i = 0; i < pages.length; i++) {
		if (!i || pages[i] !== pages[i - 1]  + SHM_PAGE_SIZE) {
			r++;
			runOff[r] = i * SHM_PAGE_SIZE;
			runAddr[r] = pages[i] ;
		}
		runLen[r] = runLen[r]  + SHM_PAGE_SIZE;
	}
	return { runOff, runAddr, runLen };
}

                                   
	                                                                              
	                  
	                                                                                                              
	                 
	                                              
	                                 
	                                       
	                  
 

                                 
	                                                            
	                 
	               
	                                                                          
	                 
	                 
	                         
	                
	                                                   
	                  
	                     
 

                   
	                             
	                           
	                                                 
	             
 

/**
 * The kernel's end of kwshm, on the kernel's thread: the imports, the
 * request queue and the page lists of every live export.
 */
export class ShmDevice {
	         enabled         ;
	         driver         ;
	/** Did the kernel ask (wasm_driver_shm_init)? */
	probed = false;
	/** An export's page list arrived or changed (inside the import: do not call into the kernel). */
	onAttach                                       ;
	/** An export is gone (inside the import). */
	onDetach                                    ;
	/**
	 * Export `id`'s current page list stops being current: inside its detach
	 * import, or the attach of a refreshed list, before the kernel may free
	 * the old pages (they are still held while this runs); also for every
	 * export at close(). ShmShareServer hooks it.
	 */
	onRetire                                    ;
	stats                 = { requests: 0, failed: 0, attaches: 0, detaches: 0, exports: 0, bytesRead: 0, bytesWritten: 0 };
	#recs = new Map             ();
	#queue               = [];
	#pending = new Map                 ();
	#nextTag = 1;
	#memory                          ;
	#raise            ;
	#closed = false;
	#encoder = new TextEncoder();

	constructor(opts                  ) {
		this.enabled = !!opts.enabled;
		this.driver = opts.driver ?? true;
		this.#memory = opts.memory;
		this.#raise = opts.raise;
	}

	imports()                          {
		return {
			wasm_driver_shm_init: (reqSize        )         => {
				this.probed = true;
				if (!this.enabled) return -19; // ENODEV
				if (reqSize >>> 0 !== REQ_SIZE) return -22;
				return 0;
			},
			wasm_driver_shm_request: (buf        , max        )         => {
				const req = this.#queue.shift();
				if (!req) return 0;
				const n = Math.min(req.length, max >>> 0);
				new Uint8Array(this.#memory().buffer).set(req.subarray(0, n), Number(buf));
				return n;
			},
			wasm_driver_shm_attach: (id        , flags        , gen        , size        , pages        , npages        )       => {
				const n = npages >>> 0;
				const list = n ? new Uint32Array(this.#memory().buffer, Number(pages), n).slice() : new Uint32Array(0);
				const info          = {
					id: id >>> 0, size: Number(size), pages: n, generation: gen >>> 0,
					writable: !!(flags & FLAG_WRITABLE), guest: !!(flags & FLAG_GUEST),
				};
				if (!this.#recs.has(info.id)) this.stats.exports++;
				else this.#retire(info.id);
				this.#recs.set(info.id, { info, ...toRuns(list) });
				this.stats.attaches++;
				try { this.onAttach?.({ ...info }); } catch {}
			},
			wasm_driver_shm_detach: (id        )       => {
				if (!this.#recs.has(id >>> 0)) return;
				this.#retire(id >>> 0);
				this.#recs.delete(id >>> 0);
				this.stats.exports--;
				this.stats.detaches++;
				try { this.onDetach?.(id >>> 0); } catch {}
			},
			wasm_driver_shm_reply: (tag        , result        )       => {
				const p = this.#pending.get(tag >>> 0);
				if (!p) return;
				this.#pending.delete(tag >>> 0);
				clearTimeout(p.timer);
				if (result < 0) {
					this.stats.failed++;
					p.reject(errnoError(-result, p.what));
				} else p.resolve(result);
			},
		};
	}

	#retire(id        )       {
		try { this.onRetire?.(id); } catch {}
	}

	/** Is there an export `id`? */
	has(id        )          {
		return this.#recs.has(id);
	}

	/** Export `id`'s page runs and size (ShmShareServer), or undefined if there is no such export. */
	runs(id        )                                                           {
		const r = this.#recs.get(id);
		return r && { runOff: r.runOff, runAddr: r.runAddr, runLen: r.runLen, size: r.info.size, writable: r.info.writable };
	}

	/** Requests queued or waiting for the kernel's answer (a snapshot refuses then). */
	get busy()         {
		return this.#queue.length + this.#pending.size;
	}

	/** The state a snapshot keeps (the pages stay held by the kernel). */
	saveState()              {
		return {
			exports: [...this.#recs.values()].map((r) => ({
				info: { ...r.info }, runOff: [...r.runOff], runAddr: [...r.runAddr], runLen: [...r.runLen],
			})),
			nextTag: this.#nextTag,
		};
	}

	/**
	 * A restored snapshot: the kernel does not announce its exports again,
	 * so take their page lists from the snapshot. Guest exports can be
	 * opened by id again (openId()); exports the old host opened stay held
	 * in the kernel until closed by id.
	 */
	restoreState(s             )       {
		this.probed = true;
		for (const id of this.#recs.keys()) this.#retire(id);
		this.#recs.clear();
		for (const e of s.exports)
			this.#recs.set(e.info.id, {
				info: { ...e.info }, runOff: Float64Array.from(e.runOff), runAddr: Uint32Array.from(e.runAddr), runLen: Float64Array.from(e.runLen),
			});
		this.stats.exports = this.#recs.size;
		this.#nextTag = s.nextTag || 1;
	}

	/** The export's current description, or undefined if there is no such export. */
	info(id        )                      {
		const r = this.#recs.get(id);
		return r && { ...r.info };
	}

	/** Send a request to the kernel; resolves with its answer (>= 0) or rejects with a ShmError. */
	request(op        , what        , f                                                                                 )                  {
		if (this.#closed) return Promise.reject(new ShmError("ECONNABORTED", `${what}: the kernel exited`));
		if (!this.enabled || !this.driver) return Promise.reject(new ShmError("ENODEV", `${what}: the kernel has no kwshm`));
		const req = new Uint8Array(REQ_SIZE);
		const dv = new DataView(req.buffer);
		if (f.name !== undefined) {
			const name = this.#encoder.encode(f.name);
			if (name.length > NAME_MAX) return Promise.reject(new ShmError("ENAMETOOLONG", `${what}: name longer than ${NAME_MAX} bytes`));
			if (name.includes(0)) return Promise.reject(new ShmError("EINVAL", `${what}: name contains NUL`));
			req.set(name, 24);
		}
		const tag = this.#nextTag;
		this.#nextTag = (this.#nextTag % 0xffffffff) + 1;
		dv.setUint32(0, op, true);
		dv.setUint32(4, tag, true);
		dv.setUint32(8, f.id ?? 0, true);
		dv.setUint32(12, f.flags ?? 0, true);
		dv.setBigUint64(16, BigInt(f.size ?? 0), true);
		this.stats.requests++;
		return new Promise        ((resolve, reject) => {
			const timeout = f.timeout ?? DEFAULT_TIMEOUT_MS;
			const timer = timeout > 0 && Number.isFinite(timeout) ? setTimeout(() => {
				this.#pending.delete(tag);
				const i = this.#queue.indexOf(req);
				if (i >= 0) this.#queue.splice(i, 1);
				reject(new ShmError("ETIMEDOUT", `${what}: no answer from the kernel within ${timeout} ms`));
			}, timeout) : undefined;
			this.#pending.set(tag, { resolve, reject, timer, what });
			this.#queue.push(req);
			this.#raise();
		});
	}

	#rec(id        , what        )      {
		const r = this.#recs.get(id);
		if (!r) throw new ShmError("ENOENT", `${what}: no export ${id}`);
		return r;
	}

	/** Copy bytes out of export `id` (into `out` at 0 if given). Synchronous: call it on the kernel's thread. */
	read(id        , offset        , length        , out             )             {
		const r = this.#rec(id, "read");
		checkRange(id, r.info.size, offset, length, "read");
		const dst = copyOut(new Uint8Array(this.#memory().buffer), r, offset, length, out, "read");
		this.stats.bytesRead += length;
		return dst;
	}

	/** Copy `data` into export `id` at `offset`. Synchronous: call it on the kernel's thread. */
	write(id        , offset        , data            )       {
		const r = this.#rec(id, "write");
		if (!r.info.writable) throw new ShmError("EACCES", `write: export ${id} is read-only for the host`);
		checkRange(id, r.info.size, offset, data.length, "write");
		const mem = new Uint8Array(this.#memory().buffer);
		eachRun(r, offset, data.length, (a, pos, n) => mem.set(data.subarray(pos, pos + n), a));
		this.stats.bytesWritten += data.length;
	}

	/**
	 * Views of the kernel's memory covering [offset, offset + length) of
	 * export `id`, one per run of consecutive pages, in order. No copy. They
	 * are valid only until the kernel runs again (the guest may release or
	 * refresh the export then): use them synchronously and ask again later.
	 */
	views(id        , offset        , length        )               {
		const r = this.#rec(id, "views");
		checkRange(id, r.info.size, offset, length, "views");
		const buf = this.#memory().buffer;
		const out               = [];
		eachRun(r, offset, length, (a, _pos, n) => out.push(new Uint8Array(buf, a, n)));
		return out;
	}

	/** Run one API call (the inline backend, and the worker's side of worker mode). */
	async run(call         )                         {
		switch (call.op) {
		case "open":
		case "create": {
			const create = call.op === "create";
			if (create && (!Number.isSafeInteger(call.size) || call.size < 0))
				throw new ShmError("EINVAL", `create: bad size ${call.size}`);
			const id = await this.request(create ? OP_CREATE : OP_OPEN, `${call.op} ${JSON.stringify(call.name)}`, {
				name: call.name, timeout: call.timeout,
				size: create ? call.size : 0, flags: create ? (call.mode ?? 0o600) & 0o777 : 0,
			});
			return this.#infoOr(id, call.op);
		}
		case "openId":
			return this.#infoOr(call.id, "openId");
		case "refresh":
			this.#rec(call.id, "refresh");
			await this.request(OP_REFRESH, `refresh ${call.id}`, { id: call.id, flags: call.force ? REFRESH_FORCE : 0, timeout: call.timeout });
			return this.#infoOr(call.id, "refresh");
		case "check":
			this.#rec(call.id, "isStale");
			return (await this.request(OP_CHECK, `isStale ${call.id}`, { id: call.id, timeout: call.timeout })) === 1;
		case "close":
			if (!this.#recs.has(call.id)) return undefined; // already gone
			await this.request(OP_CLOSE, `close ${call.id}`, { id: call.id, timeout: call.timeout });
			return undefined;
		case "read":
			return this.read(call.id, call.offset, call.length);
		case "write":
			this.write(call.id, call.offset, call.data);
			return undefined;
		}
	}

	#infoOr(id        , what        )          {
		const info = this.info(id);
		if (!info) throw new ShmError("ENOENT", `${what}: no export ${id}`);
		return info;
	}

	/** The kernel exited: fail what is pending and forget every export (the memory stays readable, but nothing in it is held any more). */
	close()       {
		if (this.#closed) return;
		this.#closed = true;
		for (const p of this.#pending.values()) {
			clearTimeout(p.timer);
			p.reject(new ShmError("ECONNABORTED", `${p.what}: the kernel exited`));
		}
		this.#pending.clear();
		this.#queue = [];
		// No detach events: the API ends its handles with "exit" itself (ShmClient.shutdown).
		for (const id of this.#recs.keys()) this.#retire(id);
		this.#recs.clear();
		this.stats.exports = 0;
	}
}

// ---------------------------------------------------------------------------
// In place across threads (worker mode with a shared memory; see the top).

/** Slots in the table: exports the owner has opened at once (more: those read by message). */
const SHARE_SLOTS = 4096;
/** How long a retiring export waits for the owner's pin (it pins only for a synchronous run of its own). */
const PIN_WAIT_MS = 1000;

/** The worker's side: the slot table, and the waits in the imports (ShmDevice.onRetire). */
export class ShmShareServer {
	/** TOKEN[SHARE_SLOTS], then PIN[SHARE_SLOTS] (Int32), for the owner. */
	         table = new SharedArrayBuffer(SHARE_SLOTS * 8);
	/** Retires that found the owner's pin and waited, and those that gave up waiting. */
	         stats = { waits: 0, timeouts: 0 };
	#tok = new Int32Array(this.table, 0, SHARE_SLOTS);
	#pin = new Int32Array(this.table, SHARE_SLOTS * 4, SHARE_SLOTS);
	#slots = new Map                ();
	#free           = [];
	#next = 0;
	#token = 0;
	#dev           ;
	#log                       ;

	constructor(dev           , log                       ) {
		this.#dev = dev;
		this.#log = log;
		dev.onRetire = (id) => this.#retire(id);
	}

	/** Export `id`'s runs for the owner, with a slot holding a token while they are current; undefined: no such export, or no slot free. */
	place(id        )                       {
		const r = this.#dev.runs(id);
		if (!r) return undefined;
		let slot = this.#slots.get(id);
		if (slot === undefined) {
			slot = this.#free.pop() ?? (this.#next < SHARE_SLOTS ? this.#next++ : undefined);
			if (slot === undefined) return undefined;
			this.#token = (this.#token % 0x7fffffff) + 1;
			Atomics.store(this.#tok, slot, this.#token);
			this.#slots.set(id, slot);
		}
		return { slot, token: Atomics.load(this.#tok, slot), size: r.size, writable: r.writable, runOff: r.runOff, runAddr: r.runAddr, runLen: r.runLen };
	}

	/** Inside the import, before the kernel may free the pages: end the token, then wait out the owner's pin. */
	#retire(id        )       {
		const slot = this.#slots.get(id);
		if (slot === undefined) return;
		this.#slots.delete(id);
		Atomics.store(this.#tok, slot, 0);
		if (Atomics.load(this.#pin, slot)) {
			this.stats.waits++;
			const end = performance.now() + PIN_WAIT_MS;
			for (let left = PIN_WAIT_MS; Atomics.load(this.#pin, slot) && left > 0; left = end - performance.now())
				Atomics.wait(this.#pin, slot, 1, left);
			if (Atomics.load(this.#pin, slot)) {
				this.stats.timeouts++;
				this.#log(`[host] shm: export ${id} retired while the owner still had it pinned after ${PIN_WAIT_MS} ms`);
			}
		}
		this.#free.push(slot);
	}
}

/**
 * The owner's side: the kernel's memory and the slot table from the worker,
 * and the places of the exports it opened. read() and views() pin the slot
 * and check its token (see the top); EAGAIN when the export has no current
 * place here (never opened by id, refreshed or withdrawn since): the message
 * path then answers.
 */
export class ShmInPlace {
	#mem            ;
	#tok            ;
	#pin            ;
	#places = new Map                  ();
	/** Slots views() pinned in this task, unpinned by a microtask. */
	#held = new Set        ();
	#closed = false;

	constructor(memory                   , table                   ) {
		this.#mem = new Uint8Array(memory);
		this.#tok = new Int32Array(table, 0, SHARE_SLOTS);
		this.#pin = new Int32Array(table, SHARE_SLOTS * 4, SHARE_SLOTS);
	}

	/** An info reply's place for export `id`. */
	set(id        , place          )       {
		if (!this.#closed) this.#places.set(id, place);
	}

	/** The export is gone. */
	drop(id        )       {
		this.#places.delete(id);
	}

	/** Whether export `id` has a current place here (a later call may still find it gone). */
	ready(id        )          {
		const p = this.#places.get(id);
		return !!p && Atomics.load(this.#tok, p.slot) === p.token;
	}

	read(id        , offset        , length        , out             )             {
		const p = this.#place(id, offset, length, "read");
		const held = this.#held.has(p.slot);
		if (!held) Atomics.store(this.#pin, p.slot, 1);
		try {
			this.#current(id, p, "read");
			return copyOut(this.#mem, p, offset, length, out, "read");
		} finally {
			if (!held) this.#unpin(p.slot);
		}
	}

	write(id        , offset        , data            )       {
		const p = this.#place(id, offset, data.length, "write");
		if (!p.writable) throw new ShmError("EACCES", `write: export ${id} is read-only for the host`);
		const held = this.#held.has(p.slot);
		if (!held) Atomics.store(this.#pin, p.slot, 1);
		try {
			this.#current(id, p, "write");
			eachRun(p, offset, data.length, (a, pos, n) => this.#mem.set(data.subarray(pos, pos + n), a));
		} finally {
			if (!held) this.#unpin(p.slot);
		}
	}

	views(id        , offset        , length        )               {
		const p = this.#place(id, offset, length, "views");
		if (!this.#held.has(p.slot)) {
			Atomics.store(this.#pin, p.slot, 1);
			if (!this.#held.size) queueMicrotask(() => this.#release());
			this.#held.add(p.slot);
		}
		this.#current(id, p, "views");
		const out               = [];
		eachRun(p, offset, length, (a, _pos, n) => out.push(this.#mem.subarray(a, a + n)));
		return out;
	}

	/** The kernel exited: forget every place (the memory stays readable, but nothing in it is held). */
	close()       {
		this.#closed = true;
		this.#places.clear();
		this.#release();
	}

	#place(id        , offset        , length        , what        )           {
		const p = this.#places.get(id);
		if (!p) throw new ShmError("EAGAIN", `${what}: export ${id} has no page list on this thread`);
		checkRange(id, p.size, offset, length, what);
		return p;
	}

	/** After the pin: is the token still the one of these runs? */
	#current(id        , p          , what        )       {
		if (Atomics.load(this.#tok, p.slot) === p.token) return;
		if (this.#places.get(id) === p) this.#places.delete(id);
		throw new ShmError("EAGAIN", `${what}: export ${id}'s page list changed or went away`);
	}

	#unpin(slot        )       {
		Atomics.store(this.#pin, slot, 0);
		Atomics.notify(this.#pin, slot);
	}

	#release()       {
		for (const s of this.#held) this.#unpin(s);
		this.#held.clear();
	}
}

// ---------------------------------------------------------------------------
// The API.

/** Why a ShmFile handle ended: close() on it, the export went away (the guest released it, or another handle closed it), or the kernel exited. */
                                                            

                           
	                        
	             
	                                                 
	              
	                  
	                                                                                                 
	                     
	               
	                     
 

/** One export, seen from the host. Calls on a closed handle reject with ShmError EBADF. */
                          
	                                                                                             
	                    
	                                                                  
	                                  
	                                                       
	                                  
	                                                                         
	                      
	                       
	                           
	                                                                                             
	                            
	   
	                                                                       
	                                                                        
	                                                                        
	                                                                        
	                                                                        
	                                  
	   
	                                                            
	   
	                                                                         
	                                                                       
	                                                                        
	                                                                      
	                                                                         
	                                               
	   
	                          
	   
	                                                                         
	                                                                          
	                                                                    
	                                                                      
	   
	                                                                         
	   
	                                                                          
	                                                                          
	                                                                          
	                                                                          
	                                                                       
	                                                                         
	                                                                           
	                                                                        
	                                                                   
	                                        
	   
	                                                      
	                                                                                                    
	                                                       
	   
	                                                                         
	                                                                        
	                                                                
	   
	                                                                        
	                                                                                                                            
	                                                       
	   
	                                                                       
	                                                                       
	                                     
	   
	                       
	                                         
	                                         
 

/** @deprecated Every ShmFile has views() now (ShmFile.inPlace says where it works). */
                                    

/** The surface both inline and worker mode give as `vm.shm`. */
                                                   
	   
	                                                                     
	                                                                        
	                                                                         
	                                                                      
	                                                                         
	                                                
	   
	                                                            
	   
	                                                                      
	                                                                        
	                                             
	   
	                                                                                           
	                                                                                                       
	                               
	   
	                                                                  
	                                                                   
	                                                                        
	   
	                          
	                         
 

/** Synchronous access to the kernel's memory from this thread: ShmDevice inline, ShmInPlace in worker mode. */
                           
	                                                    
	                           
	                                                                               
	                                                          
	                                                                
 

/** How a ShmClient runs calls: on ShmDevice (inline) or across to the worker. */
                             
	                                           
	                                                                                                        
	                          
 

class Handle                    {
	         id        ;
	         name                    ;
	         origin                  ;
	         closed                         ;
	info         ;
	done                            ;
	/** close() asked the kernel to release it: its detach ends this handle as "closed". */
	closing = false;
	#client                    ;
	#resolve                              ;

	constructor(client                    , info         , name                    ) {
		this.#client = client;
		this.id = info.id;
		this.info = info;
		this.name = name;
		this.origin = info.guest ? "guest" : "host";
		this.closed = new Promise((r) => (this.#resolve = r));
	}

	get size()         { return this.info.size; }
	get pages()         { return this.info.pages; }
	get writable()          { return this.info.writable; }
	get generation()         { return this.info.generation; }

	end(reason                )       {
		if (this.done) return;
		this.done = reason;
		this.#client.forget(this);
		this.#resolve(reason);
	}

	#live(what        )       {
		if (this.done) throw new ShmError("EBADF", `${what}: the handle is closed (${this.done})`);
	}

	async read(offset = 0, length         )                      {
		this.#live("read");
		const n = length ?? Math.max(0, this.info.size - offset);
		const local = this.#client.backend.local;
		if (local?.ready(this.id)) {
			try {
				const data = local.read(this.id, offset, n);
				this.#client.count(true, data.length, true);
				return data;
			} catch (e) {
				if ((e            ).code !== "EAGAIN") throw e;
			}
		}
		const data = await this.#client.backend.run({ op: "read", id: this.id, offset, length: n })              ;
		this.#client.count(true, data.length);
		return data;
	}

	get inPlace()          {
		return !this.done && !!this.#client.backend.local?.ready(this.id);
	}

	#local(what        )           {
		this.#live(what);
		const local = this.#client.backend.local;
		if (!local) throw new ShmError("EOPNOTSUPP", `${what}: this thread cannot see the kernel's memory (worker mode without a shared memory: use read())`);
		return local;
	}

	readSync(offset = 0, length         , out             )             {
		const local = this.#local("readSync");
		const n = length ?? Math.max(0, this.info.size - offset);
		const data = local.read(this.id, offset, n, out);
		this.#client.count(true, n, true);
		return data;
	}

	async write(offset        , data            )                {
		this.#live("write");
		const local = this.#client.backend.local;
		if (local?.ready(this.id)) {
			try {
				local.write(this.id, offset, data);
				this.#client.count(false, data.length);
				return;
			} catch (e) {
				if ((e            ).code !== "EAGAIN") throw e;
			}
		}
		await this.#client.backend.run({ op: "write", id: this.id, offset, data });
		this.#client.count(false, data.length);
	}

	async refresh(opts                                        = {})                   {
		this.#live("refresh");
		const gen = this.info.generation;
		const info = await this.#client.backend.run({ op: "refresh", id: this.id, force: opts.force, timeout: opts.timeout })           ;
		this.#client.update(info);
		return info.generation !== gen;
	}

	async isStale(opts                       = {})                   {
		this.#live("isStale");
		return await this.#client.backend.run({ op: "check", id: this.id, timeout: opts.timeout })           ;
	}

	async close()                {
		if (this.done) return;
		if (this.origin === "host") {
			this.closing = true;
			try {
				await this.#client.backend.run({ op: "close", id: this.id });
			} finally {
				this.closing = false;
			}
		}
		this.end("closed");
	}

	views(offset = 0, length         )               {
		return this.#local("views").views(this.id, offset, length ?? Math.max(0, this.info.size - offset));
	}
}

/**
 * `vm.shm`: handles to exports, on a backend (ShmDevice inline, messages
 * in worker mode). Feed it the kernel's announcements with attached(),
 * detached() and shutdown().
 */
export class ShmClient                                                {
	         backend            ;
	#handles = new Map                     ();
	#exited = false;
	#stats           = { open: 0, reads: 0, bytesRead: 0, inPlaceReads: 0, writes: 0, bytesWritten: 0 };

	constructor(backend            ) {
		this.backend = backend;
	}

	get stats()           {
		return { ...this.#stats };
	}

	get inPlace()          {
		return !this.#exited && !!this.backend.local;
	}

	async open(name        , opts                       = {})             {
		return this.#add(await this.backend.run({ op: "open", name, timeout: opts.timeout })           , name);
	}

	async create(name        , size        , opts                                      = {})             {
		return this.#add(await this.backend.run({ op: "create", name, size, mode: opts.mode, timeout: opts.timeout })           , name);
	}

	async openId(id        )             {
		return this.#add(await this.backend.run({ op: "openId", id })           , undefined);
	}

	#add(info         , name                    )    {
		if (this.#exited) throw new ShmError("ECONNABORTED", "the kernel exited");
		const h = new Handle(this                                 , info, name);
		let set = this.#handles.get(info.id);
		if (!set) this.#handles.set(info.id, (set = new Set()));
		set.add(h);
		this.#stats.open++;
		return h                ;
	}

	/** @internal */
	forget(h        )       {
		const set = this.#handles.get(h.id);
		if (set?.delete(h)) this.#stats.open--;
		if (set && !set.size) this.#handles.delete(h.id);
	}

	/** @internal */
	count(read         , bytes        , inPlace = false)       {
		if (read) {
			this.#stats.reads++;
			this.#stats.bytesRead += bytes;
			if (inPlace) this.#stats.inPlaceReads++;
		} else {
			this.#stats.writes++;
			this.#stats.bytesWritten += bytes;
		}
	}

	/** An export's page list changed (or arrived): handles to it take the new size and generation. */
	update(info         )       {
		for (const h of this.#handles.get(info.id) ?? []) if (info.generation >= h.info.generation) h.info = { ...info };
	}

	/** The export is gone: its handles end with "released". */
	detached(id        )       {
		for (const h of [...(this.#handles.get(id) ?? [])]) h.end(h.closing ? "closed" : "released");
	}

	/** The kernel exited: every handle ends with "exit". */
	shutdown()       {
		this.#exited = true;
		for (const set of [...this.#handles.values()]) for (const h of [...set]) h.end("exit");
	}
}

/** The inline `vm.shm`: ShmClient straight on the kernel's ShmDevice. */
export function inlineShm(dev           )            {
	const client = new ShmClient({
		run: (call) => dev.run(call),
		local: {
			ready: (id) => dev.has(id),
			read: (id, offset, length, out) => dev.read(id, offset, length, out),
			write: (id, offset, data) => dev.write(id, offset, data),
			views: (id, offset, length) => dev.views(id, offset, length),
		},
	});
	dev.onAttach = (info) => client.update(info);
	dev.onDetach = (id) => client.detached(id);
	return client;
}
