// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// A 9P2000.L file server on vsock: host-defined file systems in the guest.
//
// The guest's kw9p (guest/src/kw9p.c) connects to host CID 2, port 564,
// and mounts 9p with trans=fd on that socket and `aname=NAME`, so the
// kernel's 9p client talks to this server directly. One server listens per
// VM; each mount is its own export, with an attach name add() makes up, and
// its own connection: the first connection that attaches to an export owns
// it, and any other gets EBUSY. mounts.ts builds vm.mount() and
// createKernel({ mounts }) on this; the handler types (fs.ts) are public,
// nothing here is.
//
// - Framing: size u32 (whole message), type u8, tag u16, then the body;
//   integers little-endian, strings u16 length + UTF-8, a qid is u8 type,
//   u32 version, u64 path. A message within one received chunk is a view of
//   it; one spanning chunks is copied once.
// - Window: at most WINDOW requests run at once per connection; a request
//   holds its slot until its reply is sent, so replies alive at once stay
//   within WINDOW x msize. Up to QUEUE more wait parsed; beyond that the
//   connection stops reading, so vsock credit stops the guest's sends.
//   Tflush always goes through: a queued request is dropped, a running one
//   is answered Rflush at once and its late reply dropped.
// - Requests run concurrently and are answered as they finish (9P allows
//   any order), except that writes, truncation, fsync and clunk through one
//   fid run in order. A handler that does not settle within the export's
//   timeout (30 s by default) is answered ETIMEDOUT and logged, so a hung
//   handler cannot leave guest processes waiting forever; what it returns
//   later is dropped (an open file is closed).
// - Names are UTF-8: a name that is not (in a walk, create, rename, ...)
//   is answered EILSEQ, never decoded lossily, so two names cannot alias.
// - Inode numbers (qid.path) are the backend's (dev, ino), else a hash of
//   the path. qid.version is the backend's `version`, else from mtime and
//   size; 0 makes the guest read the file uncached (computed files).
// - A fid holds the path it was walked to, and the backend resolves that
//   path one name at a time. A name is only below the export while every
//   directory on it stays a directory, so once the guest removes a fid's
//   path or a directory above it (unlink, rmdir, rename), that fid is
//   marked (#invalidate) and its path operations answer ESTALE (#fresh):
//   the guest cannot then make the removed name a symlink and reach through
//   the kept fid out of the export. Reads and writes of an already-open
//   file keep working on its handle, which the unlink does not invalidate.
//   Fids are found by path and also by the directories on their path
//   (Fid.ids, the backend's inode numbers), since a backend may know one
//   directory by several names (a host that ignores case); a fid found
//   only that way is marked too when its directory is renamed.
//   A remove or rename runs alone among the requests that resolve a path
//   (PathGate), until its backend call has really returned, so none of
//   them resolves a name while it is being swapped; a snapshot keeps the
//   mark.
// - Snapshots (mounts.ts): at the snapshot point a quiet session (nothing
//   in flight) is saved as its fids (path, type, how a file was opened and
//   its inode number, a directory listing being read); a restore opens the
//   files again by path. One that is gone, is another file now, or was
//   unlinked or replaced by the guest while open answers ESTALE.

                                               
import { ERRNO, FS_DEFAULT_OWNER, FsError,                                                                                     } from "./fs.mjs";
                                              
import { saveVsockConnection,                                                                              } from "./vsock.mjs";
import { errorText } from "./output.mjs";

/** The 9p server's vsock port (the 9P well-known port; kw9p's). */
export const P9_PORT = 564;
/** The msize the server offers: the largest message, header included (kw9p asks for the same). */
const MSIZE = 128 * 1024;
/** How long a handler may take before the guest gets ETIMEDOUT, in ms (MountOptions.requestTimeout). */
const DEFAULT_TIMEOUT = 30000;
const P9_VERSION = "9P2000.L";
const HDR = 7;
/** Requests running at once per connection. */
const WINDOW = 16;
/** Requests parsed and waiting for a slot before the connection stops reading. */
const QUEUE = 16;

// Message types (9P2000.L); a reply is the request's type + 1.
const Rlerror = 7, Tstatfs = 8, Tlopen = 12, Tlcreate = 14, Tsymlink = 16, Tmknod = 18, Trename = 20,
	Treadlink = 22, Tgetattr = 24, Tsetattr = 26, Txattrwalk = 30, Txattrcreate = 32, Treaddir = 40,
	Tfsync = 50, Tlock = 52, Tgetlock = 54, Tlink = 70, Tmkdir = 72, Trenameat = 74, Tunlinkat = 76,
	Tversion = 100, Tauth = 102, Tattach = 104, Tflush = 108, Twalk = 110, Tread = 116, Twrite = 118,
	Tclunk = 120, Tremove = 122;

const QTDIR = 0x80, QTSYMLINK = 0x02, QTFILE = 0;
const S_IFDIR = 0o040000, S_IFREG = 0o100000, S_IFLNK = 0o120000;
const DT_DIR = 4, DT_REG = 8, DT_LNK = 10;
const AT_REMOVEDIR = 0x200;
const O_ACCMODE = 3, O_EXCL = 0o200, O_TRUNC = 0o1000, O_APPEND = 0o2000;
const P9_STATS_BASIC = 0x7ff;
const V9FS_MAGIC = 0x01021997;

/** The errno for a handler's error (an FsError, or an Error with a known `code` as Node's have), else 0. */
function knownErrno(e         )         {
	if (e instanceof FsError) return e.errno;
	const code = (e                             )?.code;
	return (typeof code === "string" && ERRNO[code]) || 0;
}

/** @internal A file system the server offers under a made-up attach name. */
                           
	                      
	                          
	                           
	                                    
	                            
	                                                                     
	                                                         
	                                                                                                   
	               
 

/** @internal A fid as a snapshot keeps it (JSON: inode numbers are decimal strings). */
                                
	            
	             
	                 
	                                                                      
	                                                                       
	                                                                            
	              
	                                                                                                         
	            
	                                                              
	                                                                            
 

/** @internal An export's session as a snapshot keeps it (P9Server.saveExport()). */
                                   
	             
	                                                              
	                        
	              
	                      
 

/** @internal */
                           
	                                                                                                            
	                                                                       
	                                                                    
	              
	                                                                                      
	             
	                                                                                                            
	                                            
	                                                                                      
	                                          
	   
	                                                                        
	                                                                      
	                                                                   
	              
	   
	                                                                                                                                         
 

/** @internal Listen on vsock port 564. Throws a VsockError EADDRINUSE if the port is taken. */
export function serve9p(vsock       , log                        = () => {})           {
	return new Server(vsock, log);
}

// --- Encoding -----------------------------------------------------------------

const enc = new TextEncoder();
const lenient = new TextDecoder();
const strict = new TextDecoder("utf-8", { fatal: true });

class Writer {
	buf            ;
	dv          ;
	n = HDR;
	constructor(size = 64) {
		this.buf = new Uint8Array(Math.max(size, HDR));
		this.dv = new DataView(this.buf.buffer);
	}
	room(k        )       {
		if (this.n + k <= this.buf.length) return;
		const b = new Uint8Array(Math.max(this.buf.length * 2, this.n + k));
		b.set(this.buf.subarray(0, this.n));
		this.buf = b;
		this.dv = new DataView(b.buffer);
	}
	u8(v        )       { this.room(1); this.dv.setUint8(this.n, v); this.n += 1; return this; }
	u16(v        )       { this.room(2); this.dv.setUint16(this.n, v, true); this.n += 2; return this; }
	u32(v        )       { this.room(4); this.dv.setUint32(this.n, v >>> 0, true); this.n += 4; return this; }
	u64(v                 )       {
		this.room(8);
		this.dv.setBigUint64(this.n, typeof v === "bigint" ? BigInt.asUintN(64, v) : BigInt(Math.max(0, Math.floor(v))), true);
		this.n += 8;
		return this;
	}
	str(s        )       { const b = enc.encode(s); this.u16(b.length); return this.bytes(b); }
	bytes(b            )       { this.room(b.length); this.buf.set(b, this.n); this.n += b.length; return this; }
	qid(q     )       { return this.u8(q.type).u32(q.version).u64(q.path); }
	finish(type        , tag        )             {
		this.dv.setUint32(0, this.n, true);
		this.dv.setUint8(4, type);
		this.dv.setUint16(5, tag, true);
		return this.buf.subarray(0, this.n);
	}
}

class Reader {
	at = HDR;
	         dv          ;
	         buf            ;
	constructor(buf            ) {
		this.buf = buf;
		this.dv = new DataView(buf.buffer, buf.byteOffset, buf.byteLength);
	}
	u8()         { const v = this.dv.getUint8(this.at); this.at += 1; return v; }
	u16()         { const v = this.dv.getUint16(this.at, true); this.at += 2; return v; }
	u32()         { const v = this.dv.getUint32(this.at, true); this.at += 4; return v; }
	u64()         { const v = this.dv.getBigUint64(this.at, true); this.at += 8; return Number(v); }
	/** A string where bad UTF-8 does no harm (user and attach names). */
	str()         { return lenient.decode(this.bytes(this.u16())); }
	/** A file name or link target: EILSEQ unless valid UTF-8. */
	name()         {
		try {
			return strict.decode(this.bytes(this.u16()));
		} catch (e) {
			if (e instanceof FsError) throw e;
			throw new FsError("EILSEQ", "a name that is not UTF-8");
		}
	}
	bytes(n        )             {
		if (this.at + n > this.buf.length) throw new FsError("EPROTO", "a message shorter than its fields");
		const b = this.buf.subarray(this.at, this.at + n);
		this.at += n;
		return b;
	}
}

const typeOf = (frame            ) => frame[4] ;
const tagOf = (frame            ) => frame[5]  | (frame[6]  << 8);
const errorReply = (tag        , errno        ) => new Writer(HDR + 4).u32(errno).finish(Rlerror, tag);

/** @internal Splits a byte stream into 9p messages however it is chunked. A message within one chunk is a view of it, else one copy. */
export class P9FrameAssembler {
	#chunks               = [];
	#head = 0;
	#len = 0;
	         maxSize        ;

	constructor(maxSize        ) {
		this.maxSize = maxSize;
	}

	/** Bytes received and not yet taken as messages. */
	get buffered()         {
		return this.#len;
	}

	push(chunk            )       {
		if (chunk.length) {
			this.#chunks.push(chunk);
			this.#len += chunk.length;
		}
	}

	/** The next whole message, or undefined. Throws on a size outside 7..maxSize. */
	next()                         {
		if (this.#len < 4) return undefined;
		let size = 0;
		for (let i = 0, c = 0, off = this.#head; i < 4;) {
			const chunk = this.#chunks[c] ;
			if (off >= chunk.length) {
				c++;
				off = 0;
				continue;
			}
			size |= chunk[off++]  << (8 * i++);
		}
		size >>>= 0;
		if (size < HDR || size > this.maxSize) throw new Error(`a 9p message of ${size} bytes (at most ${this.maxSize})`);
		if (this.#len < size) return undefined;
		const first = this.#chunks[0] ;
		let out            ;
		if (first.length - this.#head >= size) {
			out = first.subarray(this.#head, this.#head + size);
			this.#head += size;
		} else {
			out = new Uint8Array(size);
			for (let at = 0; at < size;) {
				const c = this.#chunks[0] ;
				const k = Math.min(size - at, c.length - this.#head);
				out.set(c.subarray(this.#head, this.#head + k), at);
				at += k;
				this.#head += k;
				if (this.#head === c.length) {
					this.#chunks.shift();
					this.#head = 0;
				}
			}
		}
		if (this.#chunks.length && this.#head === this.#chunks[0] .length) {
			this.#chunks.shift();
			this.#head = 0;
		}
		this.#len -= size;
		return out;
	}
}

               
	             
	                
	                      
 

function join(dir        , name        )         {
	return dir === "/" ? `/${name}` : `${dir}/${name}`;
}

function parent(path        )         {
	const i = path.lastIndexOf("/");
	return i <= 0 ? "/" : path.slice(0, i);
}

function checkName(name        )       {
	if (!name || name === "." || name === ".." || name.includes("/") || name.includes("\0")) throw new FsError("EINVAL", `bad name ${JSON.stringify(name)}`);
	if (enc.encode(name).length > 255) throw new FsError("ENAMETOOLONG");
}

/** `path` is `prefix` or inside it. */
function under(path        , prefix        )          {
	return prefix === "/" || path === prefix || (path.startsWith(prefix) && path[prefix.length] === "/");
}

/** qid.path: the backend's (dev, ino), else a 63-bit hash of the path with the top bit set (two FNV-1a). */
function inode(path        , ino                             , dev                             )                  {
	if (ino !== undefined) return dev !== undefined && dev !== 0 && dev !== 0n ? BigInt.asUintN(64, (BigInt(dev) << 40n) ^ BigInt(ino)) : ino;
	let a = 0x811c9dc5, b = 0x050c5d1f;
	for (let i = 0; i < path.length; i++) {
		const c = path.charCodeAt(i);
		a = Math.imul(a ^ c, 0x01000193);
		b = Math.imul(b ^ c, 0x01000193) ^ (b >>> 15);
	}
	return (1n << 63n) | (BigInt((a >>> 1) | 0x40000000) << 32n) | BigInt(b >>> 0);
}

const qidType = (t            ) => (t === "dir" ? QTDIR : t === "symlink" ? QTSYMLINK : QTFILE);

function qidOf(path        , a        )      {
	let version = a.version;
	if (version === undefined) {
		const t = Math.floor((a.mtimeMs ?? 0) * 1000) % 0x100000000;
		version = ((t ^ Math.imul((a.size ?? 0) % 0x100000000, 0x9e3779b1)) >>> 0) || 1;
	}
	return { type: qidType(a.type), version: version >>> 0, path: inode(path, a.ino, a.dev) };
}

const MSG_NAMES                         = {
	[Tstatfs]: "statfs", [Tlopen]: "lopen", [Tlcreate]: "lcreate", [Tsymlink]: "symlink", [Tmknod]: "mknod",
	[Trename]: "rename", [Treadlink]: "readlink", [Tgetattr]: "getattr", [Tsetattr]: "setattr",
	[Treaddir]: "readdir", [Tfsync]: "fsync", [Tlink]: "link", [Tmkdir]: "mkdir", [Trenameat]: "renameat",
	[Tunlinkat]: "unlinkat", [Tattach]: "attach", [Twalk]: "walk", [Tread]: "read", [Twrite]: "write",
	[Tclunk]: "clunk", [Tremove]: "remove",
};

/** Requests a read-only export answers with EROFS (Tlopen only with write or truncate flags; Tremove apart). */
const MUTATING = new Set([Tlcreate, Tsymlink, Tmknod, Trename, Tsetattr, Txattrcreate, Tlink, Tmkdir, Trenameat, Tunlinkat, Twrite]);

// --- Server and connections -----------------------------------------------------

class Export                     {
	         name        ;
	         fs    ;
	         readOnly         ;
	         timeout        ;
	         stats             = { requests: 0, errors: 0, bytesRead: 0, bytesWritten: 0 };
	/** The connection that attached first; it stays bound after it ends, so the export is never attached again. */
	conn                        ;
	connected = false;
	onConnection                                            ;
	         server        ;
	removed = false;

	constructor(server        , name        , fs    , readOnly         , timeout        ) {
		this.server = server;
		this.name = name;
		this.fs = fs;
		this.readOnly = readOnly;
		this.timeout = timeout;
	}

	/** Its connection attached (true) or ended (false). */
	opened(c            , open         )       {
		if (open) this.conn = c;
		else if (this.conn !== c || !this.connected) return;
		this.connected = open;
		try { this.onConnection?.(open); } catch (e) { this.server.log(`[9p] ${this.name}: onConnection threw: ${errorText(e)}`); }
	}

	remove()       {
		if (this.removed) return;
		this.removed = true;
		this.onConnection = undefined;
		this.server.forget(this);
		if (this.connected) this.conn .reset();
	}
}

class Server                     {
	         log                       ;
	#listener               ;
	#exports = new Map                ();
	/** Exports per backend: its close() runs when the last one goes. */
	#users = new Map            ();
	#conns = new Set            ();
	next = 1;
	#closed = false;

	constructor(vsock       , log                       ) {
		this.log = log;
		this.#listener = vsock.listen(P9_PORT, (conn) => {
			const c = new Connection(this, conn);
			this.#conns.add(c);
			void c.run().finally(() => this.#conns.delete(c));
		});
	}

	add(fs    , opts                                           = {})           {
		if (this.#closed) throw new FsError("ECONNABORTED", "the 9p server is closed");
		const e = new Export(this, `fs${this.next++}`, fs, !!opts.readOnly, opts.timeout ?? DEFAULT_TIMEOUT);
		this.#exports.set(e.name, e);
		this.#users.set(fs, (this.#users.get(fs) ?? 0) + 1);
		return e;
	}

	exportBusy(p          )                     {
		const e = p          ;
		if (e.removed || !e.connected || !e.conn) return "not attached";
		return e.conn.busy();
	}

	saveExport(p          )                   {
		const e = p          ;
		return { name: e.name, ...e.conn .save() };
	}

	async restoreExport(fs    , opts                                          , saved                  , conn                 )                    {
		if (this.#closed) throw new FsError("ECONNABORTED", "the 9p server is closed");
		if (this.#exports.has(saved.name)) throw new FsError("EEXIST", `export ${saved.name} exists`);
		const e = new Export(this, saved.name, fs, !!opts.readOnly, opts.timeout ?? DEFAULT_TIMEOUT);
		this.#exports.set(e.name, e);
		this.#users.set(fs, (this.#users.get(fs) ?? 0) + 1);
		const n = /^fs(\d+)$/.exec(saved.name);
		if (n) this.next = Math.max(this.next, Number(n[1]) + 1);
		const session = new Session(e, Math.max(4096, Math.min(saved.msize, MSIZE)));
		await session.restore(saved.fids);
		const c = new Connection(this, conn, session);
		this.#conns.add(c);
		e.opened(c, true);
		void c.run().finally(() => this.#conns.delete(c));
		return e;
	}

	get(name        )                     {
		return this.#exports.get(name);
	}

	forget(e        )       {
		if (this.#exports.get(e.name) !== e) return;
		this.#exports.delete(e.name);
		const n = (this.#users.get(e.fs) ?? 1) - 1;
		if (n > 0) {
			this.#users.set(e.fs, n);
			return;
		}
		this.#users.delete(e.fs);
		Promise.resolve().then(() => e.fs.close?.()).catch((err) => this.log(`[9p] close: ${(err         )?.message ?? err}`));
	}

	close()       {
		if (this.#closed) return;
		this.#closed = true;
		this.#listener.close();
		for (const e of [...this.#exports.values()]) e.remove();
		for (const c of [...this.#conns]) c.reset();
	}
}

/** One guest connection (one mount): framing, Tversion and the first Tattach, the window. */
class Connection {
	#server        ;
	#conn                 ;
	#writer                                                  ;
	#asm                  ;
	#msize        ;
	#session                     ;
	#queue                                            = [];
	#inFlight = 0;
	#wake                          ;
	#done = false;
	/** The vsock connection is gone (closed both ways, or reset). */
	#gone = false;

	/** `session`: a restored one (the connection is attached already). */
	constructor(server        , conn                 , session          ) {
		this.#server = server;
		this.#conn = conn;
		this.#writer = conn.writable.getWriter();
		this.#msize = session?.msize ?? MSIZE;
		this.#asm = new P9FrameAssembler(MSIZE);
		this.#session = session;
		void conn.closed.then(() => { this.#gone = true; });
	}

	/** At the snapshot point: why it cannot be saved now, or undefined (nothing in flight either way). */
	busy()                     {
		if (this.#done || this.#gone) return "its connection ended";
		if (this.#inFlight || this.#queue.length || this.#asm.buffered || this.#session?.busy) return "a request in flight";
		const v = saveVsockConnection(this.#conn);
		return typeof v === "string" ? `its connection: ${v}` : undefined;
	}

	/** At the snapshot point (busy() was undefined). */
	save()                                 {
		const conn = saveVsockConnection(this.#conn);
		if (typeof conn === "string" || !this.#session) throw new Error(`9p: cannot save the connection (${conn})`);
		return { conn, msize: this.#session.msize, fids: this.#session.save() };
	}

	reset()       {
		this.#conn.reset();
	}

	async run()                {
		const reader = this.#conn.readable.getReader();
		try {
			for (;;) {
				// Backpressure: stop reading while the window and the queue are full.
				while (this.#queue.length >= QUEUE && !this.#gone) await Promise.race([new Promise      ((r) => (this.#wake = r)), this.#conn.closed]);
				if (this.#gone) break;
				let chunk                                      ;
				try {
					chunk = await reader.read();
				} catch {
					break; // reset (by either side, or the kernel exited)
				}
				if (chunk.done || this.#done) break;
				this.#asm.push(chunk.value);
				for (let f = this.#asm.next(); f; f = this.#asm.next()) this.#frame(f);
			}
		} catch (e) {
			this.#server.log(`[9p] ${this.#session?.exp.name ?? "connection"}: ${(e         )?.message ?? e}; resetting`);
			this.#conn.reset();
		} finally {
			this.#done = true;
			try { reader.releaseLock(); } catch {}
			this.#conn.close();
			this.#queue = [];
			this.#session?.destroy();
			this.#session?.exp.opened(this, false);
		}
	}

	#send(frame            )       {
		if (this.#done) return;
		const s = this.#session?.exp.stats;
		if (s) {
			const t = typeOf(frame);
			if (t === Rlerror) s.errors++;
			else if (t === Tread + 1) s.bytesRead += frame.length - HDR - 4;
		}
		void this.#writer.write(frame).catch(() => {});
	}

	#frame(frame            )       {
		const type = typeOf(frame), tag = tagOf(frame);
		const session = this.#session;
		if (session) session.exp.stats.requests++;
		if (type === Tflush) {
			const old = frame.length >= HDR + 2 ? frame[HDR]  | (frame[HDR + 1]  << 8) : -1;
			const i = this.#queue.findIndex((q) => q.tag === old);
			if (i >= 0) this.#queue.splice(i, 1);
			if (i < 0 && session) session.flush(old);
			this.#send(new Writer(HDR).finish(Tflush + 1, tag));
			this.#pump();
			return;
		}
		if (!session && type === Tversion) {
			try {
				const r = new Reader(frame);
				this.#msize = Math.max(4096, Math.min(r.u32(), MSIZE));
				const version = r.str();
				this.#send(new Writer(32).u32(this.#msize).str(version.startsWith(P9_VERSION) ? P9_VERSION : "unknown").finish(Tversion + 1, tag));
			} catch {
				this.#send(errorReply(tag, ERRNO.EPROTO ));
			}
			return;
		}
		if (!session && type === Tattach) {
			// The first attach binds the connection to the file system it names.
			let exp                    ;
			try {
				const r = new Reader(frame);
				r.u32(), r.u32(), r.str();
				exp = this.#server.get(r.str());
			} catch {}
			if (!exp || exp.removed) {
				this.#server.log("[9p] attach to a file system that is not served");
				this.#send(errorReply(tag, ERRNO.ENOENT ));
				return;
			}
			if (exp.conn) {
				this.#server.log(`[9p] ${exp.name}: attach from a second connection refused`);
				this.#send(errorReply(tag, ERRNO.EBUSY ));
				return;
			}
			this.#session = new Session(exp, this.#msize);
			exp.opened(this, true);
			exp.stats.requests++;
		} else if (!session) {
			this.#send(errorReply(tag, type === Tauth ? ERRNO.EOPNOTSUPP  : ERRNO.EBADF ));
			return;
		}
		this.#queue.push({ frame, tag });
		this.#pump();
	}

	/** Start queued requests while the window has room. */
	#pump()       {
		while (this.#session && this.#inFlight < WINDOW && this.#queue.length) {
			const q = this.#queue.shift() ;
			this.#inFlight++;
			void this.#session.call(q.frame).then((reply) => {
				if (reply) this.#send(reply);
			}).finally(() => {
				this.#inFlight--;
				this.#pump();
			});
		}
		if (this.#queue.length < QUEUE) {
			const w = this.#wake;
			this.#wake = undefined;
			w?.();
		}
	}
}

// --- A protocol session over an Fs ------------------------------------------------

               
	             
	                 
	                                                         
	              
	                                                                                                                  
	                                                                                
	                                                                                           
	                 
	                                                                                                          
	                
	   
	                                                                                                       
	                                                                                                   
	                                                                                        
	   
	                   
	   
	                                                                                                           
	                                                                                                          
	                                                                                                  
	   
	              
	                                                                   
	                   
	                                                                         
	                        
 

/** What names a directory apart from its path: the backend's (dev, ino); "" without one (0 counts as none) or for anything else. */
function dirId(a                    )         {
	return a?.type === "dir" && a.ino !== undefined && a.ino !== 0 && a.ino !== 0n ? `${a.dev ?? 0}:${a.ino}` : "";
}

/** A restored fid's file operations: ESTALE once its file could not be opened again. */
function fileOf(f     )                     {
	if (f.stale) throw new FsError("ESTALE", `${f.path}: the file open before the snapshot is gone`);
	return f.file;
}

const big = (v                             ) => (v === undefined ? undefined : String(v));
const unbig = (v                    ) => (v === undefined ? undefined : BigInt(v));

/** A running request: `dead` once it was flushed or timed out (its result is dropped). */
                   
	              
	                                        
	                                      
	                                                                     
	                    
 

/** Requests that resolve a path through the backend, and of those the ones that remove or replace a name. */
const PATH_OPS = new Set([Twalk, Tlopen, Tlcreate, Tmkdir, Tsymlink, Tlink, Treadlink, Tgetattr, Tsetattr, Treaddir, Tremove, Tunlinkat, Trename, Trenameat]);
const SWAP_OPS = new Set([Tremove, Tunlinkat, Trename, Trenameat]);

/**
 * A session's path operations against its removes and renames: those run one at a time and alone,
 * the others together, in arrival order. A fid's check that its path is still there (#fresh) and the
 * backend's resolving of that path are then one step as far as the guest's own swaps go. The gate is
 * held until the handler has really finished, also past its timeout (a backend call that answers late
 * still resolves a name then), so a hung handler holds back the swaps, or a hung swap every path
 * operation; those wait at most their own timeout and answer ETIMEDOUT. Reads and writes of open
 * files do not pass here.
 */
class PathGate {
	#shared = 0;
	#alone = false;
	#waiting                                                            = [];

	/** True once entered (at once when nothing is in the way); false if `state` died while waiting. */
	enter(alone         , state         )                          {
		if (!this.#waiting.length && !this.#alone && !(alone && this.#shared)) {
			if (alone) this.#alone = true;
			else this.#shared++;
			return true;
		}
		return new Promise((go) => {
			const w = { alone, go };
			this.#waiting.push(w);
			state.cancel = () => {
				state.cancel = undefined;
				const i = this.#waiting.indexOf(w);
				if (i < 0) return;
				this.#waiting.splice(i, 1);
				go(false);
				this.#wake();
			};
		});
	}

	leave(alone         )       {
		if (alone) this.#alone = false;
		else this.#shared--;
		this.#wake();
	}

	#wake()       {
		for (let w = this.#waiting[0]; w && !this.#alone && !(w.alone && this.#shared); w = this.#waiting[0]) {
			this.#waiting.shift();
			if (w.alone) this.#alone = true;
			else this.#shared++;
			w.go(true);
		}
	}
}

class Session {
	         exp        ;
	#fs    ;
	#fids = new Map             ();
	#msize        ;
	#pending = new Map                 ();
	#gate = new PathGate();
	#destroyed = false;

	constructor(exp        , msize        ) {
		this.exp = exp;
		this.#fs = exp.fs;
		this.#msize = msize;
	}

	get msize()         {
		return this.#msize;
	}

	/** Requests running (a snapshot waits for none). */
	get busy()          {
		return this.#pending.size > 0;
	}

	/** The fids, as a snapshot keeps them (at the snapshot point: nothing in flight). */
	save()                  {
		return [...this.#fids].map(([fid, f])                => ({
			fid, path: f.path, type: f.type,
			...(f.file && f.open && !f.orphan ? { open: { read: f.open.read, write: f.open.write, append: f.open.append, ino: String(f.open.ino) } } : {}),
			...((f.file && (f.orphan || !f.open)) || f.stale ? { orphan: true          } : {}),
			...(f.pathGone ? { gone: true          } : {}),
			...(f.dir ? { dir: f.dir.map((e) => ({ name: e.name, type: e.type, ino: big(e.ino), dev: big(e.dev) })) } : {}),
		}));
	}

	/**
	 * A restore: the saved fids, with open files opened again by path. A
	 * file that is gone, is another file now (another inode number), was
	 * orphaned, or does not open within the timeout leaves its fid stale.
	 * A fid whose path the guest had removed stays so, and is not opened;
	 * so does one with a directory on its path that is none now.
	 */
	async restore(saved                 )                {
		// Each directory's dirId() as it is now; undefined when it is no longer a directory.
		const seen = new Map                                     ();
		const idAt = (p        )                              => {
			let id = seen.get(p);
			if (!id) seen.set(p, (id = (async () => this.#fs.getattr(p))().then((a) => (a.type === "dir" ? dirId(a) : undefined), () => undefined)));
			return id;
		};
		const idsOf = async (s               )                                => {
			const dirs = ["/"];
			const end = s.type === "dir" ? s.path.length : s.path.lastIndexOf("/");
			for (let at = s.path.indexOf("/", 1); at > 0 && at < end; at = s.path.indexOf("/", at + 1)) dirs.push(s.path.slice(0, at));
			if (end > 0 && s.path !== "/") dirs.push(s.path.slice(0, end));
			const ids = await Promise.all(dirs.map(idAt));
			return ids.every((id) => id !== undefined) ? (ids            ) : undefined;
		};
		await Promise.all(saved.map(async (s) => {
			const f      = {
				path: s.path, type: s.type, chain: Promise.resolve(), ids: [],
				...(s.dir ? { dir: s.dir.map((e) => ({ name: e.name, type: e.type, ino: unbig(e.ino), dev: unbig(e.dev) })) } : {}),
			};
			this.#fids.set(s.fid, f);
			if (s.orphan) f.stale = true;
			if (s.gone) f.pathGone = true;
			else {
				// The directories on its path, as they are now; one that is gone or no directory leaves the fid without its path.
				const t = this.exp.timeout;
				let timer                                           ;
				const ids = await (t > 0 ? Promise.race([idsOf(s), new Promise           ((r) => (timer = setTimeout(() => r(undefined), t)))]) : idsOf(s));
				clearTimeout(timer);
				if (ids) f.ids = ids;
				else f.pathGone = true;
			}
			if (s.open && f.pathGone) f.stale = true;
			if (!s.open || f.pathGone) return;
			const o = s.open;
			let file                    ;
			let late = false;
			let timer                                           ;
			try {
				const t = this.exp.timeout;
				const opening = (async () => {
					const opened = await this.#fs.open(s.path, { read: o.read, write: o.write, truncate: false, append: o.append });
					if (late) {
						await opened.close?.();
						return false;
					}
					file = opened;
					const a = opened.getattr ? await opened.getattr() : await this.#fs.getattr(s.path);
					return a.type === "file" && String(inode(s.path, a.ino, a.dev)) === o.ino && (!o.write || !!opened.write);
				})();
				const same = await (t > 0 ? Promise.race([opening, new Promise         ((r) => (timer = setTimeout(() => r(false), t)))]) : opening);
				if (same) {
					f.file = file;
					f.open = { read: o.read, write: o.write, append: o.append, ino: BigInt(o.ino) };
					return;
				}
			} catch {} finally {
				clearTimeout(timer);
			}
			late = true;
			f.stale = true;
			if (file) void Promise.resolve((file          ).close?.()).catch(() => {});
		}));
	}

	/** The guest unlinked `path` or put another file there: open fids of it can no longer be opened again by name. */
	#orphan(path        )       {
		for (const f of this.#fids.values()) if (f.file && f.path === path) f.orphan = true;
	}

	/**
	 * The guest removed `path` or put something else there (unlink, rmdir, or the target a rename replaced):
	 * every fid at that path or below it is marked, because the guest may now make `path` a symlink out of the
	 * tree, and a backend that resolves a fid's stored path one component at a time would follow it. Their path
	 * operations then answer ESTALE (#fresh); reads and writes through an already-open file keep working on its
	 * handle. Only called with the path gate held alone, so no request is resolving a path meanwhile.
	 */
	#invalidate(path        , id = "")       {
		for (const f of this.#fids.values()) if (under(f.path, path) || (id && f.ids.includes(id))) f.pathGone = true;
	}

	/** Remove `path`, then mark the fids there: by path, and by the directory it was (its other spellings). */
	async #remove(path        , isDir         )                {
		const remove = this.#need("remove");
		const id = dirId(await this.#fs.getattr(path));
		await remove(path, isDir);
		this.#orphan(path);
		this.#invalidate(path, id);
	}

	/** Throw ESTALE when the guest removed or replaced this fid's path or an ancestor since it was walked. */
	#fresh(f     )       {
		if (f.pathGone) throw new FsError("ESTALE", `${f.path}: the directory it named is gone`);
	}

	#log(msg        )       {
		this.exp.server.log(`[9p] ${this.exp.name}: ${msg}`);
	}

	destroy()       {
		if (this.#destroyed) return;
		this.#destroyed = true;
		for (const p of this.#pending.values()) {
			p.dead = true;
			clearTimeout(p.timer);
			p.cancel?.();
			p.resolve(null);
		}
		this.#pending.clear();
		for (const f of this.#fids.values()) this.#closeFile(f);
		this.#fids.clear();
	}

	/** Tflush of a running request: its reply is dropped and its slot freed. */
	flush(tag        )       {
		const p = this.#pending.get(tag);
		if (!p) return;
		p.dead = true;
		clearTimeout(p.timer);
		this.#pending.delete(tag);
		p.cancel?.();
		p.resolve(null);
	}


	#closeFile(f     )       {
		const file = f.file;
		f.file = undefined;
		f.open = undefined;
		if (file?.close) void this.#ordered(f, () => file.close ()).catch((e) => this.#failed("close", e));
	}

	#failed(what        , e         )         {
		const n = knownErrno(e);
		if (!n) this.#log(`${what}: ${errorText(e)}`);
		return n || ERRNO.EIO ;
	}

	call(frame            )                             {
		const type = typeOf(frame), tag = tagOf(frame);
		if (this.#destroyed) return Promise.resolve(null);
		return new Promise((resolve) => {
			const state          = { dead: false, resolve };
			this.#pending.set(tag, state);
			const timeout = this.exp.timeout;
			if (timeout > 0) state.timer = setTimeout(() => {
				if (state.dead) return;
				state.dead = true;
				this.#pending.delete(tag);
				state.cancel?.();
				this.#log(`${MSG_NAMES[type] ?? type}: the handler did not answer within ${timeout} ms; the guest gets ETIMEDOUT`);
				resolve(errorReply(tag, ERRNO.ETIMEDOUT ));
			}, timeout);
			let run                 ;
			try {
				run = this.#handle(type, new Reader(frame), state);
			} catch (e) {
				run = Promise.reject(e);
			}
			run.then((w) => w.finish(type + 1, tag), (e) => errorReply(tag, this.#failed(MSG_NAMES[type] ?? String(type), e))).then((reply) => {
				clearTimeout(state.timer);
				if (this.#pending.get(tag) === state) this.#pending.delete(tag);
				if (!state.dead) resolve(reply);
			});
		});
	}

	#fid(n        )      {
		const f = this.#fids.get(n);
		if (!f) throw new FsError("EBADF", `unknown fid ${n}`);
		return f;
	}

	/** A fid that must be a directory the guest has not since removed (names are made below it, so never below a symlink). */
	#dir(n        )      {
		const f = this.#fid(n);
		this.#fresh(f);
		if (f.type !== "dir") throw new FsError("ENOTDIR");
		return f;
	}

	/** Run `op` after the fid's earlier ordered operations; a hung one holds the next back for at most the timeout. */
	#ordered   (f     , op                       )             {
		const p = f.chain.then(op);
		const t = this.exp.timeout;
		let timer                                           ;
		f.chain = (t > 0 ? Promise.race([p, new Promise((r) => (timer = setTimeout(r, t)))]) : p).catch(() => {}).finally(() => clearTimeout(timer));
		return p;
	}

	#need                    (k   , code = "EROFS")                     {
		const fn = this.#fs[k];
		if (typeof fn !== "function") throw new FsError(code);
		return (fn                              ).bind(this.#fs)                      ;
	}

	/** Open a regular file for a fid; one opened after the request died is closed again. */
	async #open(f     , state         , file                      , write         )                  {
		const opened = await file;
		if (state.dead || (write && !opened.write)) {
			await opened.close?.();
			if (!state.dead) throw new FsError("EACCES", `${f.path}: not writable`);
		} else {
			if (f.file) this.#closeFile(f);
			f.file = opened;
		}
		return opened;
	}

	/**
	 * A rename in this tree: fids below `from` follow it, with the directories of the new parent (`above`)
	 * in place of the old one's. One that reached the renamed directory (`id`) under another spelling has a
	 * path this cannot follow, and is marked instead.
	 */
	#renamed(from        , to        , id        , above          )       {
		const depth = from.split("/").length - 1;
		for (const f of this.#fids.values()) {
			if (under(f.path, from)) {
				f.path = to + f.path.slice(from.length);
				f.ids = [...above, ...f.ids.slice(depth)];
			} else if (id && f.ids.includes(id)) f.pathGone = true;
		}
	}

	/** Run a request, the ones that resolve a path inside the path gate (a remove or rename alone). */
	async #handle(type        , r        , state         )                  {
		if (!PATH_OPS.has(type)) return this.#run(type, r, state);
		const alone = SWAP_OPS.has(type);
		const entered = this.#gate.enter(alone, state);
		// Flushed or timed out while waiting: it was answered already, and must not run now.
		if (entered !== true && !(await entered)) throw new FsError("EINTR");
		state.cancel = undefined;
		try {
			return await this.#run(type, r, state);
		} finally {
			this.#gate.leave(alone);
		}
	}

	async #run(type        , r        , state         )                  {
		const fs = this.#fs;
		if (this.exp.readOnly) {
			const flags = type === Tlopen ? new DataView(r.buf.buffer, r.buf.byteOffset).getUint32(HDR + 4, true) : 0;
			if (MUTATING.has(type) || (type === Tlopen && (flags & O_ACCMODE || flags & O_TRUNC))) throw new FsError("EROFS");
			if (type === Tremove) {
				// The fid goes away as Tremove's would, and the answer is EROFS.
				const n = r.u32();
				const f = this.#fid(n);
				this.#fids.delete(n);
				this.#closeFile(f);
				throw new FsError("EROFS");
			}
		}
		switch (type) {
		case Tversion: {
			// A second Tversion: a new session on this connection.
			const msize = r.u32();
			const version = r.str();
			this.#msize = Math.max(4096, Math.min(msize, this.#msize));
			for (const f of this.#fids.values()) this.#closeFile(f);
			this.#fids.clear();
			return new Writer(32).u32(this.#msize).str(version.startsWith(P9_VERSION) ? P9_VERSION : "unknown");
		}
		case Tauth:
			throw new FsError("EOPNOTSUPP");
		case Tattach: {
			// The guest attaches again for each uid it acts as (access=client), naming the same file system.
			const fid = r.u32();
			r.u32(), r.str();
			if (r.str() !== this.exp.name) throw new FsError("ENOENT", "an attach to another file system on this connection");
			const a = await fs.getattr("/");
			if (a.type !== "dir") throw new FsError("ENOTDIR", "the file system's root is not a directory");
			if (!state.dead) this.#fids.set(fid, { path: "/", type: "dir", chain: Promise.resolve(), ids: [dirId(a)] });
			return new Writer(HDR + 13).qid(qidOf("/", a));
		}
		case Twalk: {
			const fid = r.u32(), newfid = r.u32(), n = r.u16();
			const f = this.#fid(fid);
			this.#fresh(f);
			let path = f.path, ftype = f.type;
			const ids = [...f.ids];
			const qids        = [];
			for (let i = 0; i < n; i++) {
				let a        ;
				try {
					const name = r.name();
					if (ftype !== "dir") throw new FsError("ENOTDIR");
					const next = name === ".." ? parent(path) : (checkName(name), join(path, name));
					a = await fs.getattr(next);
					if (name !== "..") a.type === "dir" && ids.push(dirId(a));
					else if (path !== "/") ids.pop();
					path = next;
				} catch (e) {
					if (i === 0) throw e;
					break;
				}
				qids.push(qidOf(path, a));
				ftype = a.type;
			}
			if (qids.length === n && !state.dead) {
				// A fid replaced here (newfid in use, or walked in place) closes its open file.
				const old = this.#fids.get(newfid);
				if (old) this.#closeFile(old);
				this.#fids.set(newfid, { path, type: ftype, chain: old?.chain ?? Promise.resolve(), ids });
			}
			const w = new Writer(HDR + 2 + 13 * qids.length).u16(qids.length);
			for (const q of qids) w.qid(q);
			return w;
		}
		case Tclunk:
		case Tremove: {
			const n = r.u32();
			const f = this.#fid(n);
			this.#fids.delete(n);
			const file = f.file;
			f.file = undefined;
			await this.#ordered(f, () => file?.close?.());
			if (type === Tremove) {
				// The fid is already dropped above (Tremove clunks it either way); refuse only the name resolution.
				if (f.path === "/") throw new FsError("EBUSY");
				this.#fresh(f);
				await this.#remove(f.path, f.type === "dir");
			}
			return new Writer(HDR);
		}
		case Tstatfs: {
			this.#fid(r.u32());
			const s = (await fs.statfs?.()) ?? {};
			return new Writer(HDR + 60).u32(V9FS_MAGIC).u32(s.bsize ?? 4096).u64(s.blocks ?? 0).u64(s.bfree ?? 0).u64(s.bavail ?? s.bfree ?? 0)
				.u64(s.files ?? 0).u64(s.ffree ?? 0).u64(0).u32(s.namelen ?? 255);
		}
		case Tlopen: {
			const f = this.#fid(r.u32());
			this.#fresh(f);
			const flags = r.u32();
			const write = (flags & O_ACCMODE) !== 0;
			let a = await fs.getattr(f.path);
			// A fid is a directory from its walk on (Fid.ids has it), or never: a name that changed between the two
			// was changed on the host, or by the guest under another spelling of it.
			if ((a.type === "dir") !== (f.type === "dir")) throw new FsError("ESTALE", `${f.path}: ${a.type === "dir" ? "a directory now" : "no longer a directory"}`);
			f.type = a.type;
			if (a.type === "file") {
				const truncate = (flags & O_TRUNC) !== 0;
				const read = (flags & O_ACCMODE) !== 1, append = (flags & O_APPEND) !== 0;
				const file = await this.#open(f, state, fs.open(f.path, { read, write, truncate, append }), write);
				if (truncate) a = (await file.getattr?.()) ?? (await fs.getattr(f.path));
				if (!state.dead && f.file === file) f.open = { read, write, append, ino: inode(f.path, a.ino, a.dev) };
			}
			f.dir = undefined;
			return new Writer(HDR + 17).qid(qidOf(f.path, a)).u32(0);
		}
		case Tlcreate: {
			const f = this.#dir(r.u32());
			const name = r.name();
			const flags = r.u32(), mode = r.u32();
			checkName(name);
			const path = join(f.path, name);
			let file        ;
			let how = { read: true, write: true, append: false };
			try {
				file = await this.#open(f, state, this.#need("create")(path, mode & 0o7777), false);
			} catch (e) {
				// The guest sends Tlcreate for a name it believes missing; if it exists now (the host made
				// it meanwhile), open(O_CREAT) without O_EXCL opens it, as on a local file system.
				if (flags & O_EXCL || (e                             )?.code !== "EEXIST") throw e;
				const a = await fs.getattr(path);
				if (a.type !== "file") throw new FsError(a.type === "dir" ? "EISDIR" : "EEXIST");
				how = { read: (flags & O_ACCMODE) !== 1, write: true, append: (flags & O_APPEND) !== 0 };
				file = await this.#open(f, state, fs.open(path, { ...how, truncate: (flags & O_TRUNC) !== 0 }), true);
			}
			const a = (await file.getattr?.()) ?? (await fs.getattr(path));
			if (!state.dead) {
				f.path = path;
				f.type = "file";
				if (f.file === file) f.open = { ...how, ino: inode(path, a.ino, a.dev) };
			}
			return new Writer(HDR + 17).qid(qidOf(path, a)).u32(0);
		}
		case Tmkdir:
		case Tsymlink: {
			const f = this.#dir(r.u32());
			const name = r.name();
			checkName(name);
			const path = join(f.path, name);
			if (type === Tmkdir) await this.#need("mkdir")(path, r.u32() & 0o7777);
			else await this.#need("symlink", "EOPNOTSUPP")(path, r.name());
			return new Writer(HDR + 13).qid(qidOf(path, await fs.getattr(path)));
		}
		case Tlink: {
			// Tlink dfid fid name: a new name in the directory dfid for the file fid.
			const d = this.#dir(r.u32());
			const f = this.#fid(r.u32());
			const name = r.name();
			checkName(name);
			if (f.stale) throw new FsError("ESTALE", `${f.path}: the file open before the snapshot is gone`);
			this.#fresh(f);
			// Regular files only: a hard link to a symlink is one that some hosts' link(2) follows (Darwin's).
			if (f.type !== "file") throw new FsError("EPERM", `a hard link to a ${f.type}`);
			await this.#need("link", "EPERM")(f.path, join(d.path, name));
			return new Writer(HDR);
		}
		case Tmknod:
			throw new FsError("EOPNOTSUPP");
		case Tunlinkat: {
			const f = this.#dir(r.u32());
			const name = r.name();
			const flags = r.u32();
			checkName(name);
			await this.#remove(join(f.path, name), !!(flags & AT_REMOVEDIR));
			return new Writer(HDR);
		}
		case Trenameat:
		case Trename: {
			let from        , to        , above          ;
			if (type === Trenameat) {
				const od = this.#dir(r.u32()), oname = r.name(), nd = this.#dir(r.u32()), nname = r.name();
				checkName(oname);
				checkName(nname);
				from = join(od.path, oname);
				to = join(nd.path, nname);
				above = [...nd.ids];
			} else {
				const f = this.#fid(r.u32()), d = this.#dir(r.u32()), name = r.name();
				checkName(name);
				this.#fresh(f);
				from = f.path;
				to = join(d.path, name);
				above = [...d.ids];
			}
			if (from === "/" || (under(to, from) && to !== from)) throw new FsError(from === "/" ? "EBUSY" : "EINVAL");
			if (from !== to) {
				const rename = this.#need("rename");
				const was = await fs.getattr(from);
				const over = await (async () => fs.getattr(to))().catch(() => undefined);
				await rename(from, to);
				// Two names of one file or directory (a hard link, or another spelling of the name): nothing was replaced.
				const same = was.ino !== undefined && was.ino === over?.ino && was.dev === over.dev;
				if (!same) {
					this.#orphan(to);
					this.#invalidate(to, dirId(over));
				}
				this.#renamed(from, to, dirId(was), above);
			}
			return new Writer(HDR);
		}
		case Treadlink: {
			const f = this.#fid(r.u32());
			this.#fresh(f);
			return new Writer().str(await this.#need("readlink", "EINVAL")(f.path));
		}
		case Tgetattr: {
			const f = this.#fid(r.u32());
			const file = fileOf(f);
			if (!file?.getattr) this.#fresh(f);
			const a = file?.getattr ? await file.getattr() : await fs.getattr(f.path);
			const size = a.size ?? 0;
			const perm = a.mode ?? (a.type === "dir" ? 0o755 : a.type === "symlink" ? 0o777 : 0o644);
			const fmt = a.type === "dir" ? S_IFDIR : a.type === "symlink" ? S_IFLNK : S_IFREG;
			const w = new Writer(HDR + 153).u64(P9_STATS_BASIC).qid(qidOf(f.path, a)).u32(fmt | (perm & 0o7777))
				.u32(a.uid ?? FS_DEFAULT_OWNER).u32(a.gid ?? FS_DEFAULT_OWNER).u64(a.nlink ?? (a.type === "dir" ? 2 : 1)).u64(0).u64(size).u64(4096)
				.u64(Math.ceil(size / 512));
			const m = a.mtimeMs ?? Date.now();
			for (const t of [a.atimeMs ?? m, m, a.ctimeMs ?? m, 0]) {
				const s = Math.floor(t / 1000);
				w.u64(s).u64(Math.min(999999999, Math.round((t - s * 1000) * 1e6)));
			}
			return w.u64(0).u64(0);
		}
		case Tsetattr: {
			const f = this.#fid(r.u32());
			const valid = r.u32(), mode = r.u32(), uid = r.u32(), gid = r.u32(), size = r.u64();
			const as = r.u64(), an = r.u64(), ms = r.u64(), mn = r.u64();
			const attr            = {};
			if (valid & 1) attr.mode = mode & 0o7777;
			if (valid & 2) attr.uid = uid;
			if (valid & 4) attr.gid = gid;
			if (valid & 8) attr.size = size;
			if (valid & 16) attr.atimeMs = valid & 128 ? as * 1000 + an / 1e6 : Date.now();
			if (valid & 32) attr.mtimeMs = valid & 256 ? ms * 1000 + mn / 1e6 : Date.now();
			const file = fileOf(f);
			if (!file?.setattr) this.#fresh(f);
			if (Object.keys(attr).length) await this.#ordered(f, () => (file?.setattr ? file.setattr(attr) : this.#need("setattr")(f.path, attr)));
			return new Writer(HDR);
		}
		case Treaddir: {
			const f = this.#fid(r.u32());
			const offset = r.u64(), count = r.u32();
			if (f.type !== "dir") throw new FsError("ENOTDIR");
			this.#fresh(f);
			if (offset === 0 || !f.dir) f.dir = [{ name: ".", type: "dir" }, { name: "..", type: "dir" }, ...(await fs.readdir(f.path))];
			const max = Math.min(count, this.#msize - HDR - 4);
			const w = new Writer(Math.min(max, 65536) + HDR + 4);
			w.u32(0);
			const start = w.n;
			for (let i = offset; i < f.dir.length; i++) {
				const e = f.dir[i] ;
				const name = enc.encode(e.name);
				if (w.n - start + 24 + name.length > max) break;
				const path = e.name === "." ? f.path : e.name === ".." ? parent(f.path) : join(f.path, e.name);
				w.u8(qidType(e.type)).u32(0).u64(inode(path, e.ino, e.dev));
				w.u64(i + 1).u8(e.type === "dir" ? DT_DIR : e.type === "symlink" ? DT_LNK : DT_REG);
				w.u16(name.length).bytes(name);
			}
			w.dv.setUint32(HDR, w.n - start, true);
			return w;
		}
		case Tread: {
			const f = this.#fid(r.u32());
			const offset = r.u64(), count = Math.min(r.u32(), this.#msize - HDR - 4);
			const file = fileOf(f);
			if (!file) throw new FsError(f.type === "dir" ? "EISDIR" : "EBADF");
			const data = await file.read(offset, count);
			const n = Math.min(data.length, count);
			// The reply buffer is the one copy of the data on this side.
			return new Writer(HDR + 4 + n).u32(n).bytes(n === data.length ? data : data.subarray(0, n));
		}
		case Twrite: {
			const f = this.#fid(r.u32());
			const offset = r.u64(), count = r.u32();
			const data = r.bytes(count);
			const file = fileOf(f);
			if (!file?.write) throw new FsError(f.type === "dir" ? "EISDIR" : "EBADF");
			this.exp.stats.bytesWritten += count;
			return new Writer(HDR + 4).u32(await this.#ordered(f, () => file.write (offset, data)));
		}
		case Tfsync: {
			// A directory, or a file without fsync: nothing to do on this side.
			const f = this.#fid(r.u32());
			const file = fileOf(f);
			await this.#ordered(f, () => file?.fsync?.());
			return new Writer(HDR);
		}
		case Tlock:
			// Locks are the guest's own: its kernel checks conflicts before asking.
			this.#fid(r.u32());
			return new Writer(HDR + 1).u8(0);
		case Tgetlock: {
			this.#fid(r.u32());
			r.u8();
			const start = r.u64(), length = r.u64(), procId = r.u32(), client = r.str();
			return new Writer().u8(2).u64(start).u64(length).u32(procId).str(client);
		}
		case Txattrwalk:
		case Txattrcreate:
			// No extended attributes (kw9p mounts with noxattr, so the guest rarely asks).
			throw new FsError("EOPNOTSUPP");
		default:
			throw new FsError("EOPNOTSUPP", `unknown message type ${type}`);
		}
	}
}
