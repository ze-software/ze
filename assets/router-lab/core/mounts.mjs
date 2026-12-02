// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// Host file systems mounted in the guest: createKernel({ mounts }) and
// vm.mount(). Built on the 9p server (9p.ts) and kwtty (tty.ts): the server
// listens on vsock port 564, and a mount runs `kw9p NAME PATH [ro]` in the
// guest through exec(), which retries its connect while kwtty is not up
// yet. Both run on the thread that owns the VM, so the API and the handlers
// are the same inline and in worker mode.
//
//   const vm = await createKernel({ mounts: { "/mnt/host": { "hello.txt": "hi\n" } } });
//   await vm.exec("cat", ["/mnt/host/hello.txt"]);    // spawn() and exec() wait for these mounts
//   const m = await vm.mount("/work", nodeFs("."), { readOnly: true });
//   await m.unmount();
//
// Every mount uses the 9p client's cache=readahead with metatimeout=1000
// (kw9p's fixed options): the guest reuses names and attributes it has
// looked up for up to 1 s, then asks the host again, so a host change shows
// within 1 s; each guest write(2) reaches the host before it returns, and
// nothing waits in the guest to be written back (.agents/js.md has numbers).
//
// Snapshots (inline mode): a mount survives a restore with its open files.
// At the snapshot point each 9p session is quiet (every guest task is
// parked, and a 9p request holds its task until answered), so its fids and
// its vsock connection's counters are saved (MountTable.save(), carried in
// the vsock device's snapshot). createKernel({ restore, mounts }) must be
// given a file system for each saved mount path, read-only as it was; it
// serves it under the same export name on the connection it takes over,
// opens the files again by path, and tells the kernel to keep exactly these
// connections (VsockDevice.keep). The files are the given file system's:
// nothing of them is copied (a MemoryFs passed again keeps the guest's
// changes; a new one has its own content, which the guest sees within 1 s,
// as any host change).

import { P9_PORT, serve9p,                                                     } from "./9p.mjs";
                                  
import { MemoryFs,             } from "./memfs.mjs";
import { PtyError, execSubprocess,                 } from "./tty.mjs";
import { VsockHost,            } from "./vsock.mjs";

/** A file system to mount: an Fs (MemoryFs, nodeFs(), your own) or a plain object tree (made a MemoryFs). */
                                   

                               
	                                                                                                  
	                   
	                                                                                                                                  
	                 
	                                                                                                                                       
	                        
 

                                                 
	             
 

/** createKernel's `mounts`: guest paths to a file system, or to { fs, ...MountOptions }. */
                                                                

                            
	                                                                                        
	          
	                                                      
	          
	                                                                                            
	         
	                                                    
	           
	                                 
	          
	                                                                                          
	             
	                         
	                
	                                                              
	            

export class MountError extends Error {
	         code                ;
	constructor(code                , message        , cause          ) {
		super(message, cause === undefined ? undefined : { cause });
		this.name = "MountError";
		this.code = code;
	}
}

/** What the guest asked of a mount (Mount.stats). */
                             
	                 
	                                       
	               
	                                              
	                  
	                     
 

/** A host file system mounted in the guest (vm.mount(), createKernel({ mounts })). */
                        
	                      
	                      
	                                                                                                            
	                          
	                                                                    
	                           
	                                                                                                                  
	                                                    
 

/** @internal Host file systems as a snapshot keeps them (in VsockSnapshot.mounts). */
                                 
	                                          
	             
	                                                                             
 

/**
 * @internal Why createKernel's `mounts` cannot resume a snapshot with
 * `saved`, or null: each saved mount path must be given, read-only as it
 * was (the restored guest has it mounted so). Mounts not in the snapshot
 * are mounted after the restore, as at boot.
 */
export function snapshotMountMismatch(saved                            , given          )                {
	for (const m of saved?.mounts ?? []) {
		const g = given.find((x) => x.path === m.path);
		if (!g) return `the snapshot has a host file system at ${m.path}, which this machine is not given (mounts)`;
		if (!!g.opts.readOnly !== m.readOnly) return `the host file system at ${m.path} is ${m.readOnly ? "" : "not "}read-only in the snapshot`;
	}
	return null;
}

const BOOT_TIMEOUT_MS = 120000;
const DEFAULT_TIMEOUT_MS = 30000;
const SPEC_KEYS = new Set(["fs", "readOnly", "timeout", "requestTimeout"]);

const isFs = (v         )          => !!v && typeof v === "object" && typeof (v      ).getattr === "function";

/** An object is a { fs, ... } spec only when it has `fs` (an object) and nothing but option names, so a tree may hold a file called `fs`. */
function isSpec(v         )                 {
	if (!v || typeof v !== "object" || isFs(v) || !("fs" in v)) return false;
	const fs = (v                   ).fs;
	return !!fs && typeof fs === "object" && Object.keys(v).every((k) => SPEC_KEYS.has(k));
}

/** @internal An FsSource as an Fs (a tree becomes a MemoryFs). */
export function toFs(src          )     {
	if (isFs(src)) return src;
	if (src && typeof src === "object" && !(src instanceof Uint8Array)) return new MemoryFs(src          );
	throw new MountError("EINVAL", "a file system is an Fs (MemoryFs, nodeFs(), your own) or an object tree of files");
}

/** @internal "/a//b/" -> "/a/b"; EINVAL for a relative path, "..", "/", a NUL or a comma. */
export function normalizeMountPath(path        )         {
	if (typeof path !== "string" || !path.startsWith("/") || /[\0,]/.test(path)) throw new MountError("EINVAL", `mount path ${JSON.stringify(path)}: an absolute guest path`);
	const parts = path.split("/").filter((p) => p && p !== ".");
	if (parts.includes("..")) throw new MountError("EINVAL", `mount path ${JSON.stringify(path)}: no ".." parts`);
	if (!parts.length) throw new MountError("EINVAL", "mount path \"/\": not over the root");
	return `/${parts.join("/")}`;
}

/** @internal */
                                                                        

/** @internal createKernel's `mounts`, checked before boot. */
export function parseMounts(mounts                          , vsock         )           {
	if (!mounts) return [];
	const list = Object.entries(mounts).map(([path, v])         => {
		const { fs, ...opts } = isSpec(v) ? v : { fs: v             };
		toFs(fs); // checks it
		return { path: normalizeMountPath(path), fs, opts };
	});
	if (list.length && !vsock) throw new MountError("ENODEV", "createKernel({ mounts }) needs the vsock device (the 9p server and kwtty run over it); it was turned off (vsock: false)");
	return list;
}

class MountHandle                  {
	         path        ;
	         exp          ;
	         readOnly         ;
	state                                                 = "mounting";
	#table            ;

	constructor(table            , exp          , path        , readOnly         ) {
		this.#table = table;
		this.exp = exp;
		this.path = path;
		this.readOnly = readOnly;
	}

	get mounted()          {
		return this.state === "mounted" || this.state === "unmounting";
	}

	get stats()             {
		return { ...this.exp.stats };
	}

	/** Gone (unmounted, failed, or the kernel exited): free the path and stop serving. */
	gone()       {
		this.state = "gone";
		this.#table.release(this);
		this.exp.remove();
	}

	unmount(opts                       = {})                {
		return this.#table.unmount(this, opts);
	}
}

/** @internal The guest's tools as one program (guest/src/kwbox.c): `kwbox TOOL ARGS`, in the base's kw layer. */
export const KWBOX = "/usr/bin/kwbox";

/** @internal A guest without KWBOX: a base from before it (kwtty refused the exec). */
export const noKwbox = (msg        ) => msg.includes(`exec ${KWBOX}: No such file`);

/** @internal Run `cmd` in the guest as root (mount, umount, kwbox cmd sync: /run/kw/bin) with a deadline over the whole run (exec()'s own covers only reaching kwtty); it is killed when it runs out. */
export async function guestRun(vsock       , file        , args          , timeout        )                              {
	const ac = new AbortController();
	let timer                                           ;
	try {
		return await Promise.race([
			execSubprocess(vsock, file, args, { timeout, signal: ac.signal, user: "root" }),
			new Promise       ((_, rej) => (timer = setTimeout(() => {
				ac.abort();
				rej(new PtyError("ETIMEDOUT", `${file} did not finish within ${timeout} ms (it was killed)`));
			}, timeout))),
		]);
	} finally {
		clearTimeout(timer);
	}
}

/** @internal The mounts of one instance (KernelInstance and WorkerKernel each have one). */
export class MountTable {
	#vsock                   ;
	#log                       ;
	#server                      ;
	#mounts = new Map                     ();
	/** createKernel's mounts while they run: rejects with the first failure. */
	#boot                              ;
	#down = false;

	constructor(vsock                   , log                       ) {
		this.#vsock = vsock;
		this.#log = log;
	}

	get mounts()                             {
		return this.#mounts;
	}

	/**
	 * Why a snapshot cannot be started now, or undefined. `keep`: the
	 * snapshot can keep mounts (inline: the 9p server runs on the kernel's
	 * thread, so it is saved at the snapshot point; in worker mode only with
	 * commit, saved while the worker holds the kernel); without it any mount
	 * refuses, since a restored machine would not get its 9p session back.
	 */
	snapshotBlocker(keep = false)                     {
		if (this.#boot) return "createKernel's mounts are still being mounted";
		if (!keep && this.#mounts.size) return `host file systems are mounted (${[...this.#mounts.keys()].join(", ")}); unmount them first, or take it with commit (a worker's snapshot keeps them only then)`;
		for (const h of this.#mounts.values()) if (h.state !== "mounted") return `${h.path} is being ${h.state === "mounting" ? "mounted" : "unmounted"}`;
		return undefined;
	}

	/** At the snapshot point: why the mounts cannot be saved now (a request in flight), or "". */
	snapshotBusy()         {
		const why = this.snapshotBlocker(true);
		if (why) return why;
		for (const h of this.#mounts.values()) {
			const b = this.#server .exportBusy(h.exp);
			if (b) return `host file system ${h.path}: ${b}`;
		}
		return "";
	}

	/** At the snapshot point (snapshotBusy() was ""): the mounts, or undefined without any. */
	save()                             {
		if (!this.#mounts.size || !this.#server) return undefined;
		return {
			next: this.#server.next,
			mounts: [...this.#mounts.values()].map((h) => ({ path: h.path, readOnly: h.readOnly, export: this.#server .saveExport(h.exp) })),
		};
	}

	/**
	 * A restore, before the kernel runs (snapshotMountMismatch() was null):
	 * serve each saved mount from the given file system on the connection
	 * the snapshot kept. Returns the connections to keep
	 * (VsockDevice.keep) and the given mounts that were not in the
	 * snapshot, which mountAll() mounts once the kernel runs.
	 */
	async restore(saved                            , given          )                                                 {
		const keep = new Set        ();
		if (!saved?.mounts.length) return { keep, rest: given };
		const vsock = this.#vsock;
		if (!(vsock instanceof VsockHost)) throw new MountError("ENODEV", "host file systems in a snapshot need this instance's vsock host");
		this.#server ??= serve9p(vsock, this.#log);
		this.#server.next = Math.max(this.#server.next, saved.next);
		for (const m of saved.mounts) {
			const g = given.find((x) => x.path === m.path) ;
			const conn = vsock.adopt(m.export.conn);
			// The kernel's socket: guest port (the connection's remote end) : host port.
			keep.add(`${m.export.conn.remotePort}:${m.export.conn.localPort}`);
			const exp = await this.#server.restoreExport(toFs(g.fs), { readOnly: m.readOnly, timeout: g.opts.requestTimeout }, m.export, conn);
			const h = new MountHandle(this, exp, m.path, m.readOnly);
			h.state = "mounted";
			this.#mounts.set(m.path, h);
			this.#watch(h);
		}
		return { keep, rest: given.filter((g) => !saved.mounts.some((m) => m.path === g.path)) };
	}

	/** Unmounted in the guest (umount by hand, or the connection failed): the handle is gone. */
	#watch(h             )       {
		h.exp.onConnection = (connected) => {
			if (!connected && h.state === "mounted") {
				this.#log(`[host] ${h.path} was unmounted in the guest`);
				h.gone();
			}
		};
	}

	/** Run fn once createKernel's mounts are done; rejects with the first MountError if one failed (spawn() and exec() go through here). */
	gate   (fn                  )             {
		return this.#boot ? this.#boot.then(fn) : fn();
	}

	/** Mount createKernel's `mounts` (already parsed) once kwtty answers. */
	mountAll(list          )       {
		if (!list.length) return;
		const boot = Promise.allSettled(list.map((m) => this.mount(m.path, m.fs, { timeout: BOOT_TIMEOUT_MS, ...m.opts }))).then((rs) => {
			if (this.#boot === boot) this.#boot = undefined;
			const failed = rs.flatMap((r) => (r.status === "rejected" ? [r.reason         ] : []));
			for (const e of failed) this.#log(`[host] ${e?.message ?? e}`);
			if (failed.length) throw failed[0];
		});
		boot.catch(() => {}); // reported in the log and to the spawn() and exec() calls that waited
		this.#boot = boot;
	}

	async mount(path        , src          , opts               = {})                 {
		const vsock = this.#vsock;
		if (!vsock) throw new MountError("ENODEV", "host file systems need the vsock device, which this instance has not: it was created with vsock: false");
		if (this.#down) throw new MountError("ECONNABORTED", "the kernel exited");
		const p = normalizeMountPath(path);
		const fs = toFs(src);
		if (this.#mounts.has(p)) throw new MountError("EBUSY", `${p}: already mounted by this SDK`);
		if (!this.#server) {
			try {
				this.#server = serve9p(vsock, this.#log);
			} catch (e) {
				throw new MountError("EBUSY", `cannot serve 9p on vsock port ${P9_PORT}: ${(e         )?.message ?? e}`, e);
			}
		}
		const exp = this.#server.add(fs, { readOnly: opts.readOnly, timeout: opts.requestTimeout });
		const h = new MountHandle(this, exp, p, !!opts.readOnly);
		this.#mounts.set(p, h);
		this.#watch(h);
		const fail = (e            )        => {
			h.gone();
			throw e;
		};
		const timeout = opts.timeout ?? DEFAULT_TIMEOUT_MS;
		let r                    ;
		try {
			r = await guestRun(vsock, KWBOX, ["9p", exp.name, p, ...(opts.readOnly ? ["ro"] : [])], timeout);
		} catch (e) {
			const code = e instanceof PtyError ? e.code : "";
			const msg = (e         )?.message ?? String(e);
			if (this.#down || code === "ECONNABORTED" || code === "ECONNRESET") fail(new MountError("ECONNABORTED", `mount ${p}: the kernel exited`, e));
			if (code === "ETIMEDOUT") fail(new MountError("ETIMEDOUT", `mount ${p}: ${/killed/.test(msg) ? msg : `no answer from the guest's kwtty within ${timeout} ms (an image without kwtty, or still booting?)`}`, e));
			if (code === "EREMOTE" && noKwbox(msg)) fail(new MountError("ENOENT", `mount ${p}: the guest has no ${KWBOX} (a base from before kwbox)`, e));
			fail(new MountError("EREMOTE", `mount ${p}: ${msg}`, e));
		}
		if (r .exitCode !== 0) {
			// kw9p's last line is "kw9p: what: text (errno N)".
			const text = (r .stderr || r .stdout).trim().split("\n").pop() ?? "";
			const errno = Number(/\(errno (\d+)\)\s*$/.exec(text)?.[1] ?? 0);
			const why = `mount ${p}: ${text.replace(/^kw9p: /, "").replace(/\s*\(errno \d+\)\s*$/, "") || `kw9p exited with ${r .exitCode ?? `signal ${r .signal}`}`}`;
			if (errno === 19) fail(new MountError("ENODEV", `${why} (the guest's kernel has no 9p file system, CONFIG_9P_FS)`));
			if (errno === 16) fail(new MountError("EBUSY", why));
			if (errno === 20) fail(new MountError("ENOTDIR", why));
			fail(new MountError("EREMOTE", why));
		}
		if (this.#down) fail(new MountError("ECONNABORTED", `mount ${p}: the kernel exited`));
		if (h.state === "mounting") h.state = "mounted";
		return h;
	}

	/** @internal A handle is gone: free its path. */
	release(h             )       {
		if (this.#mounts.get(h.path) === h) this.#mounts.delete(h.path);
	}

	async unmount(h             , opts                      )                {
		const vsock = this.#vsock;
		if (h.state === "gone" || h.state === "mounting" || !vsock || this.#down) return h.gone();
		if (h.state === "unmounting") throw new MountError("EBUSY", `${h.path}: an unmount is already running`);
		h.state = "unmounting";
		let r                    ;
		try {
			r = await guestRun(vsock, "umount", [h.path], opts.timeout ?? DEFAULT_TIMEOUT_MS);
		} catch (e) {
			if (this.#down || (e            ).code === "ECONNABORTED") return h.gone();
			h.state = "mounted";
			throw new MountError((e            ).code === "ETIMEDOUT" ? "ETIMEDOUT" : "EREMOTE", `unmount ${h.path}: ${(e         )?.message ?? e}`, e);
		}
		const text = (r.stderr || r.stdout).trim();
		if (r.exitCode !== 0 && !/not mounted|Invalid argument|No such file/i.test(text)) {
			h.state = "mounted";
			throw new MountError(/busy/i.test(text) ? "EBUSY" : "EREMOTE", `unmount ${h.path}: ${text || `umount exited with ${r.exitCode}`}`);
		}
		// The guest closes the connection as it drops the mount; give it a moment before resetting.
		const end = performance.now() + 2000;
		while (h.exp.connected && performance.now() < end && !this.#down) await new Promise((res) => setTimeout(res, 10));
		h.gone();
	}

	/** The kernel exited: every mount is gone. */
	shutdown()       {
		if (this.#down) return;
		this.#down = true;
		for (const h of [...this.#mounts.values()]) h.state = "gone";
		this.#mounts.clear();
		this.#server?.close();
	}
}
