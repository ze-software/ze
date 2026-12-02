// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// Guest Vulkan (vk/PROTOCOL.md): the host side of createKernel({ vk }).
//
//   guest app -> Vulkan loader -> libvulkan_kw.so (the guest's ICD)
//          -> AF_VSOCK, host CID 2, port VK_PORT (1018), one stream per VkInstance
//          -> VkHost (this file, on the thread that owns the VM, in both modes)
//          -> VkRenderer (vk-host.ts) on this thread's WebGPU device, with
//             the SPIR-V to WGSL translator (vk-shader.ts, kwvk-naga.wasm)
//
// Nothing loads before the guest's first Vulkan instance: the first
// connection requests the adapter and the device (the adapter's features
// and its maximum limits), imports the renderer and loads the translator's
// wasm (the web entry's kwvk-naga.wasm, or `vk.shaderWasm`). Only the web
// entry reaches the renderer's modules (Platform.vk, js/web.ts: dynamic
// imports, so they are chunks of their own), never a kernel worker's
// bundle. Where there is no `navigator.gpu` (Node, or a browser without
// WebGPU) `vk` is ignored with a log line, unless `vk.device` gives a
// device and the entry has the renderer. Renderer
// state is not in snapshots: a restore drops the connections (the guest's
// Vulkan programs see their link reset).

                                                                        

/** The vsock port the host's renderer listens on (the guest's ICD connects to CID 2 there). */
export const VK_PORT = 1018;

/** The parts of WebGPU this file uses (the SDK's TypeScript has no WebGPU types). */
                               
	                                                                     
	                        
	                                                                                                  
	                                                                                                                     
 
                              
	                                                              
	                                    
	                
 

                            
	                                                                                                          
	                                         
	                                                                                                         
	                     
	                                                                      
	                       
	                                                                 
	                                                   
	                                                            
	              
 
                                           

/** What vm.vk.status says about the renderer. */
                                   
	   
	                                                                         
	                                                                 
	                               
	   
	                                                        
	                                                                
	                         
	                                       
	                      
	                     
	                                                                          
	                       
 

                          
	                                                                   
	                    
	               
	                                   
	                
	                 
	                                                                                                        
	               
	   
	                                                                        
	                                                                        
	                                                                        
	                
	   
	                                        
 

/** The renderer's shape (vk-host.ts, vk/PROTOCOL.md "Host API"). */
                            
	                              
	              
 
                          
	                                                                               
	                                                                                 
	                        
	                                                                              
	                                                  
 

/**
 * An external buffer the guest's ICD made for a swapchain image (wland's
 * ExternalRef: wland_external_buffer_manager_v1.create_buffer's arguments,
 * the id as (id_hi << 32) | id_lo). vk/PROTOCOL.md, Amendments, "External present".
 */
                                
	           
	              
	               
	                                                                                           
	               
	                                         
	              
 

/** The renderer's modules (vk-host.ts, vk-shader.ts), as the entry that bundles them loads them. */
                            
	                    
	                                                
 

/** @internal An entry's Vulkan renderer (Platform.vk): the translator's wasm and the modules, imported on first use. */
                             
	                
	                           
 

/** @internal What createKernel({ vk }) prepared before the boot. */
                         
	                
	                                        
	                               
 

/**
 * @internal createKernel's `vk` before the boot (both modes, on the thread
 * that owns the VM): the options, or undefined with a log line where
 * WebGPU or the translator cannot be had.
 */
export function prepareVk(opt                      , vsock         , platform                        , log                       )                     {
	if (!opt) return undefined;
	const opts            = opt === true ? {} : opt;
	if (!vsock) {
		log("[host] vk: needs the vsock device (vsock: false was given, or vsock.raw); the guest gets no Vulkan renderer");
		return undefined;
	}
	const gpu = (globalThis.navigator                                 )?.gpu;
	if (!opts.device && !gpu) {
		log("[host] vk: no WebGPU on this thread (no navigator.gpu), so it is ignored");
		return undefined;
	}
	if (!platform) {
		log("[host] vk: this entry bundles no Vulkan renderer (the web entry does), so it is ignored");
		return undefined;
	}
	return { opts, shaderWasm: opts.shaderWasm ?? platform.shaderWasm, load: () => platform.load() };
}

/**
 * @internal Whether a WebGPU OffscreenCanvas can turn a texture into an
 * ImageBitmap here (external present, VkRenderer.external()), tried on a
 * device of its own: where that path is broken (headless Chrome without a GL
 * backend for canvases: no --use-angle) Chrome destroys the device, which on
 * the renderer's would cut off every Vulkan program. null when it works (or
 * there is no OffscreenCanvas, where the renderer offers none), else why
 * not; at most 2 s, in parallel with the renderer's own device request.
 */
export async function probeCanvas(gpu                                                              )                         {
	const OC = (globalThis                                                           ).OffscreenCanvas;
	if (!OC) return null; // the renderer offers no external present without one anyway
	let dev     ;
	try {
		const adapter = await gpu.requestAdapter();
		if (!adapter) return "no adapter for the probe";
		dev = await adapter.requestDevice();
		let lost                = null;
		dev.lost.then((i                                       ) => (lost = `${i?.reason ?? "?"}: ${i?.message ?? ""}`));
		const tex = dev.createTexture({ size: [4, 4], format: "bgra8unorm", usage: 1 | 4 }); // COPY_SRC | TEXTURE_BINDING
		const cv = new OC(4, 4);
		const ctx = cv.getContext("webgpu");
		if (!ctx) return "no WebGPU context for an OffscreenCanvas";
		ctx.configure({ device: dev, format: "bgra8unorm", usage: 2 | 16, alphaMode: "premultiplied" }); // COPY_DST | RENDER_ATTACHMENT
		const e = dev.createCommandEncoder();
		e.copyTextureToTexture({ texture: tex }, { texture: ctx.getCurrentTexture() }, [4, 4, 1]);
		dev.queue.submit([e.finish()]);
		cv.transferToImageBitmap().close();
		const timeout = new Promise((r) => setTimeout(() => r("timeout"), 2000));
		const done = await Promise.race([dev.queue.onSubmittedWorkDone().then(() => "done"), timeout]).catch((err         ) => `failed (${(err         )?.message ?? err})`);
		await new Promise((r) => setTimeout(r, 20));
		if (lost) return `the WebGPU canvas path destroyed its device (${lost})`;
		return done === "done" ? null : `the WebGPU canvas path ${done}`;
	} catch (err) {
		return `the WebGPU canvas path threw (${(err         )?.message ?? err})`;
	} finally {
		try {
			dev?.destroy();
		} catch {}
	}
}

/** @internal createKernel's `vk` once the kernel runs: a VkHost, or undefined. */
export function startVk(prep                    , vsock                   , log                       )                     {
	if (!prep || !vsock) return undefined;
	return new VkHost(vsock, prep, log);
}

/** The guest's Vulkan renderer: vsock port 1018 served on this thread (vm.vk). */
export class VkHost {
	/** Resolves once the host listens (the renderer itself loads on the guest's first Vulkan instance). */
	         ready                 ;
	/** Settles once the renderer is loaded (the adapter's description) or failed; never while the guest uses no Vulkan. */
	         loaded                 ;
	#prep        ;
	#log                       ;
	#listener                           ;
	#conns = new Set                 ();
	#renderer                                     ;
	#current                            ;
	#device                         ;
	#loadedResolve                      ;
	#loadedReject                     ;
	#status                   = { state: "idle", startedAt: null, loadMs: null, error: null, adapter: null };
	#stats                            = { connections: 0, opened: 0, bytesIn: 0, bytesOut: 0, losses: 0 };
	#down = false;

	/** @internal Use createKernel({ vk }). */
	constructor(vsock       , prep        , log                       ) {
		this.#prep = prep;
		this.#log = log;
		this.loaded = new Promise        ((res, rej) => ((this.#loadedResolve = res), (this.#loadedReject = rej)));
		this.loaded.catch(() => {});
		this.#listener = vsock.listen(VK_PORT, (conn) => this.#serve(conn));
		const what = `WebGPU renderer, loaded on the guest's first Vulkan instance, on vsock port ${VK_PORT}`;
		log(`[host] vk: ${what}`);
		this.ready = Promise.resolve(what);
	}

	/** Where the renderer is: idle (no guest Vulkan yet), loading, ready, lost, failed. */
	get status()                   {
		return { ...this.#status };
	}

	/** Streams served, bytes carried, device losses, and the current renderer's counters. */
	get stats()          {
		const r = this.#current?.stats;
		return { ...this.#stats, renderer: r ? { ...(r                          ) } : null };
	}

	/** The WebGPU device the renderer runs on, once there is one (undefined before the first program and after a loss). */
	get device()                          {
		return this.#current ? this.#device : undefined;
	}

	/**
	 * A page compositor's resolver for the ICD's external buffers (wland's
	 * `gpu.resolveExternal`: give it the ref as wland does): the swapchain
	 * image's current picture as an ImageBitmap of the caller's (close() it),
	 * copied GPU to GPU on the renderer's device (no readback), row 0 at the
	 * top, premultiplied alpha or opaque as the format says. Synchronous, on
	 * this thread (the renderer's, in both modes). null keeps the surface's
	 * last content: no renderer (not loaded, or lost), an id no live program
	 * made (a wrong token, a destroyed image, an image not yet presented) or
	 * a size, format or flags that are not the image's. It never starts the
	 * load. The ICD uses external buffers only where wland offers its
	 * wland_external_buffer_manager_v1, i.e. where the page passes this as
	 * resolveExternal.
	 */
	externalImage(ref               )                     {
		const r = this.#current;
		if (!r?.external) return null;
		try {
			return r.external(ref);
		} catch (e) {
			this.#log(`[host] vk: externalImage: ${(e         )?.message ?? e}`);
			return null;
		}
	}

	/** Load the renderer now, as the guest's first Vulkan instance would; resolves as `loaded`. */
	load()                  {
		this.#load().catch(() => {});
		return this.loaded;
	}

	#load()                          {
		if (!this.#renderer) {
			this.#renderer = this.#make();
			this.#renderer.catch(() => {});
		}
		return this.#renderer;
	}

	async #make()                          {
		const t0 = performance.now();
		this.#status = { ...this.#status, state: "loading", startedAt: t0 };
		try {
			const { opts } = this.#prep;
			let adapter = opts.adapter, device = opts.device;
			// external present (pictures through a WebGPU OffscreenCanvas) only where that path works (probeCanvas)
			let canvas                         = Promise.resolve(null);
			if (!device) {
				const gpu = (globalThis.navigator                                                                                     ).gpu;
				if (!gpu) throw new Error("no navigator.gpu");
				canvas = probeCanvas(gpu);
				adapter = (await gpu.requestAdapter(opts.powerPreference ? { powerPreference: opts.powerPreference } : undefined)) ?? undefined;
				if (!adapter) throw new Error("navigator.gpu.requestAdapter() gave no adapter");
				// Every feature the adapter has and its maximum limits: the ICD derives Vulkan's from them.
				const requiredLimits                         = {};
				const limits = adapter.limits                           ;
				for (const k in limits) if (typeof limits[k] === "number") requiredLimits[k] = limits[k]          ;
				device = await adapter.requestDevice({ requiredFeatures: [...adapter.features], requiredLimits });
			}
			const { VkRenderer, loadVkShader } = await this.#prep.load();
			const shaders = await loadVkShader(this.#prep.shaderWasm         );
			const verbose = opts.log ?? true;
			const fixed = !!opts.device;
			let renderer                            ;
			// The renderer fails and closes its connections when the device is lost, then calls this
			// once: drop it, so that the next program gets a new device and renderer (with vk.device,
			// which cannot be replaced, the state stays failed).
			const onLost = (info                                                   ) => {
				if (this.#down || !renderer || this.#current !== renderer) return;
				this.#stats.losses++;
				this.#current = undefined;
				this.#renderer = fixed ? Promise.reject(new Error("the WebGPU device (vk.device) was lost")) : undefined;
				this.#renderer?.catch(() => {});
				const why = `${info?.reason ?? "?"}: ${info?.message ?? ""}`;
				this.#status = { ...this.#status, state: fixed ? "failed" : "lost", error: `device lost (${why})` };
				this.#log(`[host] vk: the WebGPU device was lost (${why}); its programs were cut off${fixed ? "; vk.device cannot be replaced" : ", the next one gets a new device"}`);
			};
			const broken = await canvas;
			if (broken) this.#log(`[host] vk: no external present (Wayland windows by readback): ${broken}`);
			renderer = new (VkRenderer                                                )({
				device, adapter, shaders, onLost, ...(broken ? { external: false } : {}),
				log: (line        ) => verbose && this.#log(`[vk] ${line}`),
			});
			this.#current = renderer;
			this.#device = device;
			const info = adapter?.info;
			const name = info ? [info.vendor, info.architecture, info.description || info.device].filter(Boolean).join(" ") || "WebGPU" : "WebGPU (vk.device)";
			const loadMs = performance.now() - t0;
			this.#status = { ...this.#status, state: "ready", loadMs, adapter: name };
			this.#log(`[host] vk: renderer ready on ${name} (${loadMs.toFixed(0)} ms)`);
			this.#loadedResolve(name);
			return renderer;
		} catch (e) {
			const msg = (e         )?.message ?? String(e);
			this.#status = { ...this.#status, state: "failed", error: msg, loadMs: performance.now() - t0 };
			this.#log(`[host] vk: no renderer: ${msg}`);
			this.#loadedReject(new Error(msg));
			throw e;
		}
	}

	#serve(conn                 )       {
		if (this.#down) {
			conn.reset();
			return;
		}
		this.#conns.add(conn);
		this.#stats.connections++;
		this.#stats.opened++;
		const writer = conn.writable.getWriter();
		const stats = this.#stats;
		let link                              ;
		let broken = false;
		const fail = (what        , e         ) => {
			if (broken) return;
			broken = true;
			if (!this.#down) this.#log(`[host] vk: ${what}: ${(e         )?.message ?? e}`);
			conn.reset();
		};
		// writes not yet taken by the stream: a close waits for them (the
		// renderer's last frame before it ends a stream says why: {"lost"})
		let inflight = 0;
		let drained                          ;
		const send = (bytes            ) => {
			stats.bytesOut += bytes.length;
			inflight++;
			writer
				.write(bytes)
				.catch((e) => fail("a write to the guest failed", e))
				.finally(() => {
					if (--inflight === 0) drained?.();
				});
		};
		const closeAfterWrites = () => {
			if (!inflight) conn.close();
			else drained = () => conn.close();
		};
		const run = async () => {
			const reader = conn.readable.getReader();
			// Bytes that arrive while the renderer loads wait in the stream (vsock credit holds the guest).
			let renderer                ;
			try {
				renderer = await this.#load();
			} catch (e) {
				fail("the guest's Vulkan instance gets no renderer", e);
				return;
			}
			// The renderer ends a stream itself on a device loss or a bad frame: close it towards the guest.
			link = renderer.connect(send, closeAfterWrites);
			for (;;) {
				const { value, done } = await reader.read();
				if (done) break;
				stats.bytesIn += value.length;
				link.feed(value);
			}
		};
		run()
			.catch((e) => fail("the link broke", e))
			.finally(() => {
				try {
					link?.close();
				} catch (e) {
					this.#log(`[host] vk: closing a connection threw: ${(e         )?.message ?? e}`);
				}
				if (!broken) writer.close().catch(() => {});
				this.#conns.delete(conn);
				this.#stats.connections--;
			});
	}

	/** @internal The kernel exited. */
	shutdown()       {
		this.#down = true;
		this.#listener?.close();
		for (const c of this.#conns) c.reset();
	}
}
