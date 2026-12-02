// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// Guest GL: createKernel({ gl: true }). The guest's Mesa (virgl driver over
// vtest, GALLIUM_DRIVER=virpipe) renders through virglrenderer compiled to
// wasm (gl/wasm) on one WebGL2 context of this thread, by readback: no
// window system. The pieces (.agents/gl.md):
//
//   guest: GL program -> Mesa virpipe -> /tmp/.virgl_test
//          -> kwbox vtest (the forwarder, in the base's kw layer)
//          -> AF_VSOCK, host CID 2, port GL_PORT (1019)
//   host:  this thread's VsockHost -> StreamHost (gl-stream.ts) -> renderer
//          (Module.virgl.Renderer of virgl.mjs, gl/wasm/post.js) -> WebGL2
//
// GlHost serves vsock port 1019 and starts the guest's forwarder through
// kwtty as root (`kwbox vtest bridge --link vsock:2:1019 --daemon`, which
// exits at once when one already runs, as after a restore) right after the
// boot. The renderer (GlLoader: the module, fetched only with `gl`, and a
// WebGL2 context on an OffscreenCanvas, 1x1: every frame goes to the
// renderer's own framebuffers and back by readback) is loaded on the
// guest's first GL use: the first vtest client (an OPEN on the forwarder's
// link; LazyVtestRenderer holds its bytes meanwhile) or virtio-gpu's first
// GET_CAPSET or 3D command (gl-gpu.ts). So a guest that never runs a GL
// program costs nothing but the forwarder. `gl.eager` loads it before the
// kernel boots instead, and a failure then rejects `ready` up front. The
// forwarder reconnects every second while the link is down, so a restored
// guest finds the new host by itself. Renderer state (the clients' GL
// contexts) is not in a snapshot: a restore resets the link, which ends the
// guest's GL clients. Nor does it survive the browser dropping the WebGL2
// context: the GL clients running then end (vtest) or fail (virtio-gpu),
// and the guest's next GL use gets a new renderer (GlLoader.get()).
//
// Both modes: vsock is served on the thread that owns the VM (worker mode
// too), so GL runs there, which must have OffscreenCanvas and WebGL2 (a
// page's main thread or a worker of the caller's). Where it has not (Node),
// `gl: true` is ignored with a log line, unless `renderer` gives one.
//
// With `gpu` too (createKernel({ gl, gpu })), the same module and WebGL2
// context also serve the guest's virtio-gpu device in 3D (gl-gpu.ts): one
// renderer for both paths. The device offers virgl and its capsets'
// sizes when the driver probes, which needs no renderer (VIRGL_CAPSETS);
// before boot only a WebGL2 context is tried and dropped (probeWebGl2(): a
// few ms), so that a browser without one gets the 2D device rather than a
// 3D one that fails at first use. `gpu` without `gl`, or where there is no
// WebGL2, is the 2D device. GlHost.gpu is that side: the scanout's frames
// (drawFrame()) and resources' textures.

import { PtyError } from "./tty.mjs";
import { StreamHost,                                                            } from "./gl-stream.mjs";
import { GpuRenderer,                                                               } from "./gl-gpu.mjs";
import { guestRun, KWBOX, noKwbox } from "./mounts.mjs";
                                                                        

/** The vsock port the host's renderer listens on (the guest's forwarder connects to CID 2 there). */
export const GL_PORT = 1019;
/** The guest's forwarder (gl/bridge/vtest-bridge.c, stream link only) as a command: a tool of the base's kwbox. */
export const GL_FORWARDER                    = [KWBOX, "vtest"];

const FORWARDER_TIMEOUT_MS = 120000;
const LINK_TIMEOUT_MS = 30000;

                            
	   
	                                                                       
	                                                      
	                         
	   
	                      
	   
	                                                                       
	                                                                    
	                                                                       
	                                                                   
	   
	                    
	   
	                                                                         
	                                                                    
	            
	   
	                         
	   
	                                                                    
	                                                                 
	                                               
	   
	                    
	   
	                                                                   
	                                                                       
	                                                                        
	                                                                         
	                                                                      
	                
	   
	                
	   
	                                                                        
	                                                                      
	                                                                     
	                                                                   
	                                                                
	                                                                  
	                                                                         
	                                                                   
	                                
	   
	                      
 

/** createKernel's `gl`: true, or options. */
                                           

/**
 * KernelHandle.gl.stats: bridges and clients, the renderer's counters
 * (`renderer`, VirglTotals, once it is loaded; virtio-gpu's commands count
 * there too) and, with `gpu`, the virtio-gpu side's (`gpu`).
 */
                                                  
	                       
 

                            

/** Where the renderer is (KernelHandle.gl.status). */
                                   
	   
	                                                                          
	                                                                   
	                                                                         
	                                                                      
	                                                                          
	                                                                         
	                                                            
	   
	                                                        
	                                                                        
	               
	                 
	                                                                    
	               
	                                                        
	                         
	                                                                                                                         
	                      
	                              
	                     
	                                                                                                                                    
	                    
	                     
 

/** The host side of guest GL (KernelHandle.gl). */
export class GlHost {
	/**
	 * Resolves with the renderer's description once guest GL programs can
	 * run: the host listens and (unless `forwarder: false`) the guest's
	 * forwarder is linked and has made its vtest socket. With the default
	 * lazy loading the renderer itself is not loaded then (`status`,
	 * `loaded`); with `eager` it is, and its description is in the string.
	 * Rejects if that cannot happen (also logged).
	 */
	         ready                 ;
	/**
	 * Settles once the renderer is loaded ("<renderer>; <WebGL2
	 * implementation>"), on the guest's first GL use, or at once with
	 * `eager` or load(); rejects if it cannot be (logged). Never settles
	 * while the guest uses no GL.
	 */
	         loaded                 ;
	#vsock                   ;
	#gpu                         ;
	#loader                      ;
	#custom                           ;
	#log                       ;
	#host                        ;
	#listener                           ;
	#conns = new Set                 ();
	#down = false;
	#linked             ;

	/** @internal Use createKernel({ gl }). */
	constructor(vsock                   , prep        , log                       ) {
		this.#vsock = vsock;
		this.#gpu = prep.gpu;
		this.#loader = prep.loader;
		this.#custom = prep.opts.renderer;
		this.#log = log;
		this.loaded = this.#loader ? this.#loader.loaded.then((c) => describe(c)) : this.#custom ? Promise.resolve("custom renderer") : Promise.reject(new Error("no renderer"));
		this.loaded.catch(() => {});
		this.ready = this.#start(prep.opts);
		this.ready.catch((e) => log(`[host] gl: ${(e         )?.message ?? e}; the guest gets no GL renderer`));
	}

	/** Bridges and clients being served, the renderer's counters, and virtio-gpu's (with `gpu`). */
	get stats()          {
		const s          = this.#host?.stats ?? { streams: 0, clients: 0, opened: 0 };
		return this.#gpu ? { ...s, gpu: { ...this.#gpu.stats } } : s;
	}

	/** Where the wasm renderer is: not loaded yet, loading, ready (with how long the load took), failed. */
	get status()                   {
		if (this.#loader) return { ...this.#loader.status };
		return { state: "ready", eager: true, startedAt: null, loadMs: null, error: null, what: "custom renderer (gl.renderer)", webgl: null, losses: 0, renewals: 0 };
	}

	/** Load the renderer now, as the guest's first GL use would (nothing if it is loaded or loading); resolves as `loaded`. */
	load()                  {
		this.#loader?.load().catch(() => {});
		return this.loaded;
	}

	/**
	 * With `gpu`: virtio-gpu's renderer side (gl-gpu.ts), on this thread:
	 * `scanout`, `drawFrame(ctx)` (the scanout's latest frame into a 2D
	 * canvas, no readback), `frame()` (a readback, for screenshots),
	 * `texture(resourceId)` (a guest resource's WebGLTexture), `stats`,
	 * `onFrame`. Undefined without `gpu` or without WebGL2 (the 2D device).
	 */
	get gpu()                          {
		return this.#gpu;
	}

	async #start(opts           )                  {
		const loader = this.#loader;
		if (loader?.status.state === "failed") throw new Error(loader.status.error ?? "no renderer");
		// Eager: up now, or the reason it is not (the loader may have started before the kernel booted).
		const core = loader && (opts.eager ? await loader.load() : null);
		if (!this.#vsock) {
			// virtio-gpu alone (no vsock: no vtest link).
			return core ? `${describe(core)}; virtio-gpu only` : "virglrenderer (wasm), loaded on first use; virtio-gpu only";
		}
		let renderer               ;
		let what        ;
		if (this.#custom) {
			renderer = this.#custom;
			what = await renderer.init();
		} else {
			renderer = new LazyVtestRenderer(loader , opts.strictWaits ?? false);
			what = core ? describe(core) : "virglrenderer (wasm), loaded on the guest's first GL use";
			await renderer.init();
		}
		if (this.#gpu) what += "; virtio-gpu 3D";
		if (this.#down) throw new Error("the kernel exited");
		this.#host = new StreamHost(renderer);
		this.#listener = this.#vsock.listen(GL_PORT, (conn) => this.#serve(conn));
		this.#log(`[host] gl: ${what}, on vsock port ${GL_PORT}`);
		if (opts.forwarder ?? true) {
			// The forwarder logs this over the link once it has its vtest socket.
			const linked = new Promise      ((r) => (this.#linked = r));
			await this.#startForwarder();
			let timer                                           ;
			await Promise.race([linked, new Promise       ((_, rej) => (timer = setTimeout(() =>
				rej(new Error(`the guest's forwarder did not link within ${LINK_TIMEOUT_MS / 1000} s`)), LINK_TIMEOUT_MS)))])
				.finally(() => clearTimeout(timer));
		}
		return what;
	}

	#serve(conn                 )       {
		this.#conns.add(conn);
		const log = (s        ) => {
			this.#log(`[gl] ${s}`);
			if (s.startsWith("ready: vtest clients on ")) this.#linked?.();
		};
		this.#host .serve(conn.readable, conn.writable                              , { log })
			.catch((e) => {
				if (!this.#down) this.#log(`[host] gl: the forwarder's link broke: ${(e         )?.message ?? e}`);
				conn.reset();
			})
			.finally(() => this.#conns.delete(conn));
	}

	/** Runs the forwarder (it exits at once, in the background or because one runs); throws why it failed. */
	async #startForwarder()                {
		let r;
		try {
			r = await guestRun(this.#vsock , GL_FORWARDER[0] , [...GL_FORWARDER.slice(1), "bridge", "--link", `vsock:2:${GL_PORT}`, "--daemon"], FORWARDER_TIMEOUT_MS);
		} catch (e) {
			const msg = (e         )?.message ?? String(e);
			if (e instanceof PtyError && e.code === "EREMOTE" && noKwbox(msg))
				throw new Error(`the guest has no ${KWBOX} (a base from before kwbox); start a forwarder yourself`, { cause: e });
			throw new Error(`cannot start the guest's forwarder: ${msg}`, { cause: e });
		}
		if (r.exitCode !== 0)
			throw new Error(`the guest's forwarder failed: ${r.stderr.trim() || `exit ${r.exitCode ?? `signal ${r.signal}`}`}`);
	}

	/** @internal The kernel exited. */
	shutdown()       {
		this.#down = true;
		this.#listener?.close();
		for (const c of this.#conns) c.reset();
		this.#gpu?.reset();
	}
}

/**
 * @internal A platform's wasm renderer: virgl.mjs, and its virgl.wasm where
 * the platform names it (else the module finds the one next to itself).
 */
                                 
	            
	           
 

/** The module's JS helpers (gl/wasm/post.js) that GlHost uses. */
                       
	        
		                                         
		                                                                                              
		                 
	  
 

/** One module instance and its WebGL2 context, which the vtest link and virtio-gpu share. */
                                          
	                    
 

/** The renderer and the WebGL2 implementation, for the log and `loaded`. */
function describe(c        )         {
	return `virglrenderer (wasm) on ${c.gl.getParameter(c.gl.VERSION)}; ${webglName(c.gl)}`;
}

/**
 * The WebGL2 context's attributes (the probe's; the renderer's add alpha).
 * vrend draws into its own framebuffers; the drawing buffer only takes
 * blits to become ImageBitmaps (transferToImageBitmap, which takes the
 * buffer whatever preserveDrawingBuffer says).
 */
const WEBGL_ATTRS                         = { alpha: false, depth: false, stencil: false, antialias: false, powerPreference: "high-performance" };

/**
 * The renderer's: with alpha, premultiplied, where the module has
 * kw_vgpu_blit (GpuRenderer.image(): a client's translucent ARGB buffer as
 * a translucent ImageBitmap; without alpha in the drawing buffer every
 * image would be opaque). The scanout stays opaque: kw_vgpu_present writes
 * alpha 1 after its blit. A module without blit keeps alpha: false, as
 * its present copies an X format's undefined fourth byte.
 */
function rendererAttrs(module             )                         {
	return module.virgl.gpu.blit ? { ...WEBGL_ATTRS, alpha: true, premultipliedAlpha: true, preserveDrawingBuffer: false } : WEBGL_ATTRS;
}

/**
 * Load the module and start its renderer on a WebGL2 context of an
 * OffscreenCanvas (1x1: vrend draws into its own framebuffers; virtio-gpu
 * sizes it to the scanout to present).
 */
async function loadGlCore(url        , wasm                    , log                       )                  {
	if (typeof OffscreenCanvas !== "function") throw new Error("no OffscreenCanvas here, so no WebGL2");
	// A second load (a new renderer after a loss) imports nothing again; the
	// module's factory makes a new instance (its own heap and GL tables),
	// fetching virgl.wasm again (from the HTTP cache, normally).
	const mod = await import(/* @vite-ignore */ url)                                                    ;
	const say = (s        ) => log(`[gl] virgl: ${s}`);
	// `wasm`: virgl.wasm where the entry named it (a bundler moves and renames
	// it), in place of the module's own new URL("virgl.wasm", import.meta.url).
	const Module = await mod.default({ print: say, printErr: say, ...(wasm ? { locateFile: (p        ) => p.endsWith(".wasm") ? wasm : p } : {}) });
	const gl = new OffscreenCanvas(1, 1).getContext("webgl2", rendererAttrs(Module));
	if (!gl) throw new Error("no WebGL2 context (OffscreenCanvas.getContext(\"webgl2\") gave none)");
	// Made while the GPU is away (its process restarting after a crash): the
	// context comes lost, and the browser restores it once the GPU is back.
	if (gl.isContextLost() && !await restored(gl, RESTORE_WAIT_MS))
		throw new Error(`the new WebGL2 context was lost from the start and not restored within ${RESTORE_WAIT_MS / 1000} s`);
	Module.virgl.init(gl);
	return { module: Module, gl, gpu: Module.virgl.gpu };
}

/** How long a context that comes lost may take to be restored (loadGlCore). */
const RESTORE_WAIT_MS = 5000;

/** Whether a lost context is restored within `ms` (asks for it: preventDefault() on its loss). */
function restored(gl                        , ms        )                   {
	const canvas = gl.canvas                   ;
	return new Promise((resolve) => {
		const ac = new AbortController();
		const end = (ok         ) => {
			ac.abort();
			clearTimeout(timer);
			resolve(ok);
		};
		const timer = setTimeout(() => end(!gl.isContextLost()), ms);
		canvas.addEventListener("webglcontextlost", (e) => e.preventDefault(), { signal: ac.signal });
		canvas.addEventListener("webglcontextrestored", () => end(true), { signal: ac.signal });
	});
}

/**
 * Whether this thread gives a WebGL2 context: "" if it does, else why not.
 * The context is dropped at once (WEBGL_lose_context): a WebGL context
 * that is merely made costs the GPU process a context, not the renderer.
 */
export function probeWebGl2()         {
	if (typeof OffscreenCanvas !== "function") return "no WebGL2 on this thread (no OffscreenCanvas)";
	try {
		const gl = new OffscreenCanvas(1, 1).getContext("webgl2", WEBGL_ATTRS);
		if (!gl) return "no WebGL2 context (OffscreenCanvas.getContext(\"webgl2\") gave none: WebGL is off or the GPU is blocklisted)";
		gl.getExtension("WEBGL_lose_context")?.loseContext();
		return "";
	} catch (e) {
		return `no WebGL2 context (${(e         )?.message ?? e})`;
	}
}

/**
 * @internal The wasm renderer, loaded on the first load(): the guest's
 * first GL use (a vtest client, virtio-gpu's first capset or 3D command),
 * GlHost.load(), or before boot with `eager`. When the browser drops its
 * WebGL2 context, get() makes a new one (a new module instance on a new
 * WebGL2 context) on the guest's next GL use; the vtest link and virtio-gpu
 * share whichever is current.
 */
export class GlLoader {
	         status                  ;
	/** The first renderer (the first load). */
	         loaded                 ;
	#url        ;
	#wasm                    ;
	#log                       ;
	#settle                                                               ;
	#started = false;
	/** The current renderer once one is up. */
	#core                = null;
	/** Renderers whose context was lost (webglcontextlost, or isContextLost() seen first). */
	#lost = new WeakSet        ();
	#renewing                         = null;
	#renewFailedAt = -Infinity;
	#onLost = new Set                     ();

	/** `wasm`: the module's virgl.wasm, if not the one next to it. `failed`: it cannot be had at all (no WebGL2 context when probed), so load() rejects with that. */
	constructor(url        , wasm                    , log                       , eager         , failed         ) {
		this.#url = url;
		this.#wasm = wasm;
		this.#log = log;
		this.status = { state: failed ? "failed" : "idle", eager, startedAt: null, loadMs: null, error: failed || null, what: null, webgl: null, losses: 0, renewals: 0 };
		this.loaded = new Promise        ((resolve, reject) => (this.#settle = { resolve, reject }));
		this.loaded.catch(() => {});
		if (failed) {
			this.#started = true;
			this.#settle.reject(new Error(failed));
		}
	}

	load()                  {
		if (this.#started) return this.loaded;
		this.#started = true;
		const st = this.status, t0 = performance.now();
		st.state = "loading";
		st.startedAt = t0;
		if (!st.eager) this.#log("[host] gl: the guest's first GL use: loading the renderer (virgl.mjs, virgl.wasm, a WebGL2 context)");
		loadGlCore(this.#url, this.#wasm, this.#log).then((c) => {
			st.loadMs = performance.now() - t0;
			this.#up(c);
			this.#log(`[host] gl: renderer loaded in ${(st.loadMs / 1000).toFixed(2)} s: ${st.what}; ${st.webgl}`);
			this.#settle.resolve(c);
		}, (e         ) => {
			st.loadMs = performance.now() - t0;
			st.state = "failed";
			st.error = (e         )?.message ?? String(e);
			this.#log(`[host] gl: the renderer did not load: ${st.error}`);
			this.#settle.reject(e instanceof Error ? e : new Error(st.error));
		});
		return this.loaded;
	}

	/**
	 * The renderer to use now: the first load (started if need be), the
	 * current renderer, or, when its context was lost, a new one (one try at
	 * a time; after a failure the next try waits a second). Rejects if there
	 * is none.
	 */
	get()                  {
		if (!this.#started) return this.load();
		const c = this.#core;
		if (!c) return this.loaded;
		if (c.gl.isContextLost()) this.#lose(c);
		if (!this.#lost.has(c)) return Promise.resolve(c);
		if (this.#renewing) return this.#renewing;
		if (performance.now() - this.#renewFailedAt < 1000) return Promise.reject(new Error(this.status.error ?? "no renderer"));
		const st = this.status, t0 = performance.now();
		st.state = "loading";
		st.startedAt = t0;
		this.#log("[host] gl: a GL program after the WebGL2 context was lost: making a new renderer (a new module instance on a new WebGL2 context)");
		const p = loadGlCore(this.#url, this.#wasm, this.#log).then((n) => {
			st.loadMs = performance.now() - t0;
			st.renewals++;
			this.#up(n);
			this.#log(`[host] gl: a new renderer in ${(st.loadMs / 1000).toFixed(2)} s (${st.renewals} after ${st.losses} losses): ${st.what}; ${st.webgl}`);
			return n;
		}, (e         ) => {
			this.#renewFailedAt = performance.now();
			st.state = "lost";
			st.error = (e         )?.message ?? String(e);
			this.#log(`[host] gl: no new renderer after the loss: ${st.error}; the guest's next GL use tries again`);
			throw e instanceof Error ? e : new Error(st.error);
		}).finally(() => {
			if (this.#renewing === p) this.#renewing = null;
		});
		this.#renewing = p;
		return p;
	}

	/** Hear when the current renderer's context is lost (with the renderer). */
	onLost(fn                     )       {
		this.#onLost.add(fn);
	}

	/** A renderer is up: the current one; its context's loss and restore are watched. */
	#up(c        )       {
		const st = this.status;
		this.#core = c;
		st.state = "ready";
		st.error = null;
		st.webgl = webglName(c.gl);
		st.what = `virglrenderer (wasm) on ${c.gl.getParameter(c.gl.VERSION)}`;
		const canvas = c.gl.canvas                   ;
		const ac = new AbortController();
		canvas.addEventListener("webglcontextlost", (e) => {
			// Ask for the restore: it tells that the GPU is back, and is released then.
			e.preventDefault();
			this.#lose(c);
		}, { signal: ac.signal });
		canvas.addEventListener("webglcontextrestored", () => {
			// An empty context: everything of the module that used it is gone,
			// and a new module instance takes a new context (get()), so let the
			// browser have this one back.
			ac.abort();
			this.#log("[host] gl: the browser restored the lost WebGL2 context: released (a new renderer is made on the guest's next GL use)");
			try {
				c.gl.getExtension("WEBGL_lose_context")?.loseContext();
			} catch {}
		}, { signal: ac.signal });
	}

	#lose(c        )       {
		if (this.#lost.has(c)) return;
		this.#lost.add(c);
		const st = this.status;
		st.losses++;
		if (c === this.#core) {
			st.state = "lost";
			this.#log("[host] gl: the WebGL2 context was lost (the browser dropped it: memory pressure, a GPU reset, the GPU process ended): " +
				"GL programs that were running fail and must be restarted; the guest's next GL use makes a new renderer");
		}
		for (const fn of this.#onLost) {
			try {
				fn(c);
			} catch {}
		}
	}
}

/**
 * The vtest link's renderer, made from the loaded module on the first
 * client (an OPEN on the forwarder's link), which starts the load. Until
 * then clients are only noted, and their bytes wait (feed() returns a
 * promise, so StreamHost reads no more from the link and vsock credit holds
 * the forwarder). If the renderer cannot be had, each client is closed
 * (the guest's Mesa sees its vtest socket end). When the renderer's WebGL2
 * context is lost, every client is closed (its GL state is gone) and the
 * next one gets a new renderer (GlLoader.get()).
 */
class LazyVtestRenderer                          {
	onreply                                          = () => {};
	onclose                                    = () => {};
	#loader          ;
	#strict         ;
	#real                       = null;
	/** The renderer #real runs on, and the clients opened on it. */
	#core                = null;
	#ids = new Set        ();
	#ready                                = null;
	/** Clients waiting for the renderer. */
	#opened = new Set        ();

	constructor(loader          , strictWaits         ) {
		this.#loader = loader;
		this.#strict = strictWaits;
		// Loaded for virtio-gpu (or eagerly): made now too, so that totals() counts from then on.
		loader.loaded.then(() => void this.#start().catch(() => {}), () => {});
		loader.onLost((c) => {
			if (c !== this.#core) return;
			// Every client's contexts and resources were in it: end them (the
			// guest's Mesa sees its vtest socket end), and leave the old module
			// (closing them there first stops its polls of parked clients).
			const r = this.#real , ids = [...this.#ids];
			this.#real = this.#core = this.#ready = null;
			this.#ids.clear();
			for (const id of ids) {
				try {
					r.close(id);
				} catch {}
				this.onclose(id, "the WebGL2 context was lost");
			}
		});
	}

	async init()                  {
		return "virglrenderer (wasm), loaded on first use";
	}

	#start()                         {
		const p = this.#ready ??= this.#loader.get().then(async (c) => {
			const r = new c.module.virgl.Renderer(c.gl, { strictWaits: this.#strict });
			await r.init();
			r.onreply = (id, b) => this.onreply(id, b);
			r.onclose = (id, why) => {
				this.#ids.delete(id);
				this.onclose(id, why);
			};
			this.#real = r;
			this.#core = c;
			for (const id of this.#opened) {
				r.open(id);
				this.#ids.add(id);
			}
			this.#opened.clear();
			return r;
		}, (e         ) => {
			// The next client tries again (GlLoader.get(): a renderer that failed to load stays failed).
			if (this.#ready === p) this.#ready = null;
			const why = (e         )?.message ?? String(e);
			const ids = [...this.#opened];
			this.#opened.clear();
			for (const id of ids) this.onclose(id, `no renderer: ${why}`);
			throw e;
		});
		return p;
	}

	open(id        )       {
		if (this.#real) {
			this.#ids.add(id);
			return this.#real.open(id);
		}
		this.#opened.add(id);
		this.#start().catch(() => {});
	}

	feed(id        , bytes            )          {
		if (this.#real) return this.#real.feed(id, bytes);
		if (!this.#ready || !this.#opened.has(id)) return undefined;
		// Busy until the renderer is up; then these bytes go first.
		return this.#ready.then((r) => r.feed(id, bytes), () => {});
	}

	close(id        )       {
		this.#opened.delete(id);
		if (this.#ids.delete(id)) this.#real?.close(id);
	}

	stats(id        )                                                  {
		return this.#real?.stats?.(id);
	}

	totals()                          {
		return this.#real?.totals?.();
	}
}

/** @internal What createKernel({ gl }) prepared before the kernel boots: the options, the renderer's loader, virtio-gpu's side. */
                         
	                
	                  
	                  
 

/** The WebGL2 implementation's name (WEBGL_debug_renderer_info), for the log. */
function webglName(gl                        )         {
	const info = gl.getExtension("WEBGL_debug_renderer_info");
	return info ? String(gl.getParameter(info.UNMASKED_RENDERER_WEBGL)) : String(gl.getParameter(gl.RENDERER));
}

/**
 * @internal createKernel's `gl` (both modes, on the thread that owns the
 * VM), before the kernel boots: the renderer's loader (started now with
 * `eager`; else only a WebGL2 context is tried, probeWebGl2()) and, with
 * `gpu`, virtio-gpu's renderer side, or undefined with a log line where GL
 * cannot be had. `defaultModule` is the platform's virgl.mjs and
 * virgl.wasm (web entry only). `restoring`: a snapshot resumes, whose device offered 3D if it
 * was made where this could load; then the probe is skipped, so the device
 * offers 3D again (a failure shows at the guest's next 3D use).
 */
export function prepareGl(opt                      , gpu         , vsock         , defaultModule                            , log                       , restoring = false)                     {
	if (!opt) return undefined;
	const opts            = opt === true ? {} : opt;
	const module = opts.module ?? defaultModule?.module;
	// The platform's virgl.wasm goes with its own module only.
	const wasm = opts.wasm ?? (opts.module ? undefined : defaultModule?.wasm);
	if (opts.renderer) {
		if (gpu) log("[host] gpu: 2D only: gl.renderer is a vtest renderer, which virtio-gpu cannot use");
		if (!vsock) {
			log("[host] gl: needs the vsock device (vsock: false was given, or vsock.raw); the guest gets no GL renderer");
			return undefined;
		}
		return { opts };
	}
	const why = typeof OffscreenCanvas !== "function" ? "no WebGL2 on this thread (no OffscreenCanvas; Node has none)"
		: !module ? "no renderer module (this entry bundles none; pass gl.module, the URL of virgl.mjs)" : "";
	if (why) {
		if (gpu) log(`[host] gpu: 2D only: ${why}`);
		log(`[host] gl: ${why}, so it is ignored${typeof OffscreenCanvas !== "function" ? "; pass gl.renderer to use a renderer of your own" : ""}`);
		return undefined;
	}
	if (!vsock && !gpu) {
		log("[host] gl: needs the vsock device (vsock: false was given, or vsock.raw); the guest gets no GL renderer");
		return undefined;
	}
	const eager = !!opts.eager;
	let failed = "";
	if (!eager && !restoring) {
		const t0 = performance.now();
		failed = probeWebGl2();
		const ms = (performance.now() - t0).toFixed(1);
		log(failed ? `[host] gl: ${failed} (probed in ${ms} ms): no renderer` : `[host] gl: WebGL2 is there (probed in ${ms} ms); the renderer loads on the guest's first GL use`);
	}
	const loader = new GlLoader(String(module), wasm === undefined ? undefined : String(wasm), log, eager, failed || undefined);
	if (eager) loader.load().catch(() => {});
	if (!gpu) return { opts, loader };
	if (failed) {
		log(`[host] gpu: 2D only: ${failed}`);
		return { opts, loader };
	}
	const renderer = new GpuRenderer(() => loader.load(), { strictWaits: opts.strictWaits, log, renew: () => loader.get() });
	if (eager) renderer.start();
	return { opts, loader, gpu: renderer };
}

/**
 * @internal createKernel's `gl` once the kernel runs: a GlHost, or
 * undefined where prepareGl() found GL could not be had.
 */
export function startGl(prep                    , vsock                   , log                       )                     {
	if (!prep) return undefined;
	return new GlHost(vsock, prep, log);
}
