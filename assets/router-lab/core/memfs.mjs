// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// MemoryFs: an in-memory file system to mount in the guest (fs.ts), filled
// from a plain object tree and changed by both sides.
//
//   const fs = new MemoryFs({ "hello.txt": "hi\n", dir: { "a.bin": bytes }, "now.txt": () => new Date().toISOString() });
//   fs.writeFile("/dir/b.txt", "from the host");   // host side
//   fs.onChange((c) => console.log(c.type, c.path)); // what the guest changed
//
// The Fs methods (getattr, open, create, ...) are what the server calls
// for the guest, and changes through them are reported to onChange()
// listeners; the host's own API (writeFile, readFile, rm, ...) has other
// names and reports nothing. A function in the tree is a computed file,
// evaluated once per open: the open file serves that one result (reads and
// its getattr), and the next open evaluates it again; a getattr by path
// evaluates it for the size. It is read-only for the guest, and its
// version is 0 so the guest reads it uncached (its size can change
// between the guest's getattr and its open, and a cached read stops at the
// old size). An open file keeps its node after the path is renamed or
// removed.

import { FS_DEFAULT_OWNER, FsError,                                                                                                     } from "./fs.mjs";

/** A file's content in a tree: text (UTF-8), bytes, or a function evaluated once per open. */
                                                                           
/** A directory as a plain object: names to files or subdirectories. */
                         
	                                    
 

/** What the guest changed (MemoryFs.onChange). */
                                 
	                                                                                              
	             
	                                                 
	            
 

const enc = new TextEncoder();
const dec = new TextDecoder();
const EMPTY = new Uint8Array(0);

                   
	            
	                                 
	             
	            
	            
	                
	                
	                
	                                                    
	                
	                                               
	              
	                  
	                                                    
	              
	                                    
	                                
	                
 

function parts(path        )           {
	return path.split("/").filter((p) => p && p !== ".");
}

function checkName(name        , path        )       {
	if (!name || name === ".." || name.includes("\0")) throw new FsError("EINVAL", `bad name in ${JSON.stringify(path)}`);
}

/** An in-memory Fs: a tree the host fills and reads, and the guest reads and writes. */
export class MemoryFs               {
	#root         ;
	#nextIno = 2;
	#listeners = new Set                             ();

	/** A file system with `tree`'s files (see FsTree), or empty. */
	constructor(tree         ) {
		const now = Date.now();
		this.#root = { ino: 1, type: "dir", mode: 0o755, uid: FS_DEFAULT_OWNER, gid: FS_DEFAULT_OWNER, atimeMs: now, mtimeMs: now, ctimeMs: now, version: 1, nlink: 2, children: new Map() };
		if (tree) this.#fill("", tree);
	}

	#fill(dir        , tree        )       {
		for (const [name, v] of Object.entries(tree)) {
			const path = `${dir}/${name}`;
			if (typeof v === "string" || v instanceof Uint8Array || typeof v === "function") this.writeFile(path, v);
			else if (v && typeof v === "object") {
				this.mkdirp(path);
				this.#fill(path, v);
			} else throw new TypeError(`MemoryFs: ${path}: a file is a string, a Uint8Array or a function, a directory an object`);
		}
	}

	/** Call `listener` for every change the guest makes. Returns the unsubscribe function. */
	onChange(listener                                  )             {
		this.#listeners.add(listener);
		return () => this.#listeners.delete(listener);
	}

	#emit(type                        , path        , to         )       {
		for (const l of this.#listeners) {
			try { l(to === undefined ? { type, path } : { type, path, to }); } catch {}
		}
	}

	#lookup(path        )          {
		let n = this.#root;
		for (const part of parts(path)) {
			if (!n.children) throw new FsError("ENOTDIR", path);
			const c = n.children.get(part);
			if (!c) throw new FsError("ENOENT", path);
			n = c;
		}
		return n;
	}

	#find(path        )                      {
		try {
			return this.#lookup(path);
		} catch {
			return undefined;
		}
	}

	#dirOf(path        )                                 {
		const p = parts(path);
		const name = p.pop();
		if (name === undefined) throw new FsError("EBUSY", "the root");
		checkName(name, path);
		const dir = this.#lookup(p.join("/"));
		if (!dir.children) throw new FsError("ENOTDIR", path);
		return { dir, name };
	}

	#node(type                 , mode        , extra                   = {})          {
		const now = Date.now();
		return { ino: this.#nextIno++, type, mode, uid: FS_DEFAULT_OWNER, gid: FS_DEFAULT_OWNER, atimeMs: now, mtimeMs: now, ctimeMs: now, version: 1, nlink: type === "dir" ? 2 : 1, ...extra };
	}

	#touchDir(dir         )       {
		dir.mtimeMs = dir.ctimeMs = Date.now();
		dir.version++;
	}

	#bytes(n         )             {
		if (n.dynamic) {
			const v = n.dynamic();
			return typeof v === "string" ? enc.encode(v) : v;
		}
		return n.data ? n.data.subarray(0, n.size ?? n.data.length) : EMPTY;
	}

	#changed(n         )       {
		n.mtimeMs = n.ctimeMs = Date.now();
		n.version++;
	}

	#ensure(n         , size        )       {
		const cur = n.data ?? EMPTY;
		if (size <= cur.length) return;
		const b = new Uint8Array(Math.max(size, cur.length * 2, 4096));
		b.set(cur.subarray(0, n.size ?? cur.length));
		n.data = b;
	}

	#writeNode(n         , offset        , data            )         {
		if (n.type !== "file") throw new FsError("EISDIR");
		if (n.dynamic) throw new FsError("EACCES");
		this.#ensure(n, offset + data.length);
		n.data .set(data, offset);
		const size = n.size ?? 0;
		if (offset > size) n.data .fill(0, size, offset);
		n.size = Math.max(size, offset + data.length);
		this.#changed(n);
		return data.length;
	}

	#truncate(n         , size        )       {
		if (n.type !== "file") throw new FsError(n.type === "dir" ? "EISDIR" : "EINVAL");
		if (n.dynamic) throw new FsError("EACCES");
		const old = n.size ?? 0;
		if (size > old) {
			this.#ensure(n, size);
			n.data .fill(0, old, size);
		}
		n.size = size;
		this.#changed(n);
	}

	/** `size` for a computed file (else it is evaluated for it). */
	#attr(n         , size         )         {
		size ??= n.type === "file" ? (n.dynamic ? this.#bytes(n).length : n.size ?? 0) : n.type === "symlink" ? enc.encode(n.target ).length : 4096;
		return {
			type: n.type, mode: n.mode, size, uid: n.uid, gid: n.gid, nlink: n.nlink, ino: n.ino,
			atimeMs: n.atimeMs, mtimeMs: n.mtimeMs, ctimeMs: n.ctimeMs, version: n.dynamic ? 0 : n.version,
		};
	}

	#setattr(n         , attr           )       {
		if (attr.size !== undefined) this.#truncate(n, attr.size);
		if (attr.mode !== undefined) n.mode = attr.mode & 0o7777;
		if (attr.uid !== undefined) n.uid = attr.uid;
		if (attr.gid !== undefined) n.gid = attr.gid;
		if (attr.atimeMs !== undefined) n.atimeMs = attr.atimeMs;
		if (attr.mtimeMs !== undefined) {
			n.mtimeMs = attr.mtimeMs;
			n.version++;
		}
		n.ctimeMs = Date.now();
	}

	#unlinkNode(dir         , name        , n         )       {
		dir.children .delete(name);
		if (n.type === "dir") dir.nlink--;
		n.nlink--;
		n.ctimeMs = Date.now();
		this.#touchDir(dir);
	}

	// --- Host side ---------------------------------------------------------------

	/** Create or replace a file (parent directories are created). A function is evaluated once per open (and by readFile). */
	writeFile(path        , content            , opts                    = {})       {
		const p = parts(path);
		if (p.length > 1) this.mkdirp(p.slice(0, -1).join("/"));
		const { dir, name } = this.#dirOf(path);
		const old = dir.children .get(name);
		if (old?.type === "dir") throw new FsError("EISDIR", path);
		const mode = opts.mode ?? old?.mode ?? 0o644;
		if (old && old.type === "file") {
			// Keep the node (inode number, links, open files): the host changed its data.
			old.mode = mode;
			if (typeof content === "function") {
				old.dynamic = content;
				old.data = undefined;
				old.size = 0;
			} else {
				const data = typeof content === "string" ? enc.encode(content) : content.slice();
				old.dynamic = undefined;
				old.data = data;
				old.size = data.length;
			}
			this.#changed(old);
			return;
		}
		const n = typeof content === "function" ? this.#node("file", mode, { dynamic: content })
			: (() => { const data = typeof content === "string" ? enc.encode(content) : content.slice(); return this.#node("file", mode, { data, size: data.length }); })();
		if (old) this.#unlinkNode(dir, name, old);
		dir.children .set(name, n);
		this.#touchDir(dir);
	}

	/** A file's bytes (a copy). */
	readFile(path        )             {
		const n = this.#lookup(path);
		if (n.type !== "file") throw new FsError(n.type === "dir" ? "EISDIR" : "EINVAL", path);
		return this.#bytes(n).slice();
	}

	/** A file's text (UTF-8). */
	readText(path        )         {
		return dec.decode(this.readFile(path));
	}

	/** Create a directory and its parents (no error if it exists). */
	mkdirp(path        , opts                    = {})       {
		let n = this.#root;
		let cur = "";
		for (const part of parts(path)) {
			checkName(part, path);
			cur += `/${part}`;
			let c = n.children .get(part);
			if (!c) {
				c = this.#node("dir", opts.mode ?? 0o755, { children: new Map() });
				n.children .set(part, c);
				n.nlink++;
				this.#touchDir(n);
			} else if (c.type !== "dir") throw new FsError("ENOTDIR", cur);
			n = c;
		}
	}

	/** Create a symbolic link at `path` to `target` (parents are created). */
	writeLink(path        , target        )       {
		const p = parts(path);
		if (p.length > 1) this.mkdirp(p.slice(0, -1).join("/"));
		const { dir, name } = this.#dirOf(path);
		const old = dir.children .get(name);
		if (old?.type === "dir") throw new FsError("EISDIR", path);
		if (old) this.#unlinkNode(dir, name, old);
		dir.children .set(name, this.#node("symlink", 0o777, { target }));
		this.#touchDir(dir);
	}

	/** Remove a file, link or directory (a non-empty directory only with `recursive`; a missing path only with `force`). */
	rm(path        , opts                                           = {})       {
		let d                                ;
		try {
			d = this.#dirOf(path);
		} catch (e) {
			if (opts.force && (e           ).code === "ENOENT") return;
			throw e;
		}
		const n = d.dir.children .get(d.name);
		if (!n) {
			if (opts.force) return;
			throw new FsError("ENOENT", path);
		}
		if (n.children?.size && !opts.recursive) throw new FsError("ENOTEMPTY", path);
		this.#unlinkNode(d.dir, d.name, n);
	}

	/** Move (rename) a file or directory, replacing a file at `to`. */
	move(from        , to        )       {
		this.#rename(from, to);
	}

	/** The names in a directory. */
	list(path = "/")           {
		const n = this.#lookup(path);
		if (!n.children) throw new FsError("ENOTDIR", path);
		return [...n.children.keys()];
	}

	/** Attributes of a path (getattr), or undefined if it does not exist. */
	stat(path        )                     {
		const n = this.#find(path);
		return n && this.#attr(n);
	}

	exists(path        )          {
		return this.#find(path) !== undefined;
	}

	// --- Fs (the guest's side) -----------------------------------------------------

	getattr(path        )         {
		return this.#attr(this.#lookup(path));
	}

	readdir(path        )               {
		const n = this.#lookup(path);
		if (!n.children) throw new FsError("ENOTDIR", path);
		return [...n.children].map(([name, c]) => ({ name, type: c.type, ino: c.ino }));
	}

	readlink(path        )         {
		const n = this.#lookup(path);
		if (n.type !== "symlink") throw new FsError("EINVAL", path);
		return n.target ;
	}

	open(path        , flags             )         {
		const n = this.#lookup(path);
		if (n.type !== "file") throw new FsError("EISDIR", path);
		if (flags.write && n.dynamic) throw new FsError("EACCES", path);
		if (flags.truncate) {
			this.#truncate(n, 0);
			this.#emit("truncate", path);
		}
		return this.#file(n, path);
	}

	/** An open file on a node: keeps working after renames and removal. `path` is only for the change reports. */
	#file(n         , path        )         {
		if (n.dynamic) {
			// A computed file: one evaluation for the life of the open file.
			const b = this.#bytes(n);
			return {
				read: (offset, length) => b.subarray(Math.min(offset, b.length), Math.min(offset + length, b.length)),
				getattr: () => this.#attr(n, b.length),
				setattr: (attr) => {
					this.#setattr(n, attr);
					this.#emit("setattr", path);
				},
			};
		}
		return {
			read: (offset, length) => {
				const b = this.#bytes(n);
				return b.subarray(Math.min(offset, b.length), Math.min(offset + length, b.length));
			},
			write: (offset, data) => {
				const r = this.#writeNode(n, offset, data);
				this.#emit("write", path);
				return r;
			},
			getattr: () => this.#attr(n),
			setattr: (attr) => {
				this.#setattr(n, attr);
				this.#emit(attr.size !== undefined ? "truncate" : "setattr", path);
			},
		};
	}

	create(path        , mode        )         {
		const { dir, name } = this.#dirOf(path);
		if (dir.children .has(name)) throw new FsError("EEXIST", path);
		const n = this.#node("file", mode & 0o7777, { data: EMPTY, size: 0 });
		dir.children .set(name, n);
		this.#touchDir(dir);
		this.#emit("create", path);
		return this.#file(n, path);
	}

	mkdir(path        , mode        )       {
		const { dir, name } = this.#dirOf(path);
		if (dir.children .has(name)) throw new FsError("EEXIST", path);
		dir.children .set(name, this.#node("dir", mode & 0o7777, { children: new Map() }));
		dir.nlink++;
		this.#touchDir(dir);
		this.#emit("mkdir", path);
	}

	symlink(path        , target        )       {
		const { dir, name } = this.#dirOf(path);
		if (dir.children .has(name)) throw new FsError("EEXIST", path);
		dir.children .set(name, this.#node("symlink", 0o777, { target }));
		this.#touchDir(dir);
		this.#emit("symlink", path, target);
	}

	remove(path        , dir         )       {
		const d = this.#dirOf(path);
		const n = d.dir.children .get(d.name);
		if (!n) throw new FsError("ENOENT", path);
		if (dir && n.type !== "dir") throw new FsError("ENOTDIR", path);
		if (!dir && n.type === "dir") throw new FsError("EISDIR", path);
		if (n.children?.size) throw new FsError("ENOTEMPTY", path);
		this.#unlinkNode(d.dir, d.name, n);
		this.#emit("remove", path);
	}

	rename(from        , to        )       {
		this.#rename(from, to);
		this.#emit("rename", from, to);
	}

	#rename(from        , to        )       {
		const a = this.#dirOf(from), b = this.#dirOf(to);
		const n = a.dir.children .get(a.name);
		if (!n) throw new FsError("ENOENT", from);
		if (n.type === "dir") {
			// Not into itself: no directory on the way to `to` may be `n`.
			let p          = this.#root;
			for (const part of parts(to).slice(0, -1)) {
				if (p === n) break;
				p = p.children .get(part) ;
			}
			if (p === n) throw new FsError("EINVAL", `${from} into itself`);
		}
		const old = b.dir.children .get(b.name);
		if (old === n) return;
		if (old) {
			if (old.type === "dir" && n.type !== "dir") throw new FsError("EISDIR", to);
			if (old.type !== "dir" && n.type === "dir") throw new FsError("ENOTDIR", to);
			if (old.children?.size) throw new FsError("ENOTEMPTY", to);
			this.#unlinkNode(b.dir, b.name, old);
		}
		a.dir.children .delete(a.name);
		b.dir.children .set(b.name, n);
		if (n.type === "dir" && a.dir !== b.dir) {
			a.dir.nlink--;
			b.dir.nlink++;
		}
		n.ctimeMs = Date.now();
		this.#touchDir(a.dir);
		if (b.dir !== a.dir) this.#touchDir(b.dir);
	}

	setattr(path        , attr           )       {
		this.#setattr(this.#lookup(path), attr);
		this.#emit(attr.size !== undefined ? "truncate" : "setattr", path);
	}

	statfs()           {
		let files = 0, bytes = 0;
		const walk = (n         ) => {
			files++;
			bytes += n.data?.length ?? 0;
			if (n.children) for (const c of n.children.values()) walk(c);
		};
		walk(this.#root);
		const blocks = Math.max(1 << 18, Math.ceil(bytes / 4096) * 2);
		return { bsize: 4096, blocks, bfree: blocks - Math.ceil(bytes / 4096), files: Math.max(1 << 16, files * 2), ffree: Math.max(1 << 16, files * 2) - files };
	}
}
