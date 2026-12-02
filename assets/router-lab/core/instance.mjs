// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// createKernel(): load, compile and boot a kernel, and attach to its console.
//
// The entries (node.ts, web.ts) bind it to their platform: where the bundled
// kernel is, how to read local files and how to start a worker. With
// `worker: true` the kernel runs in a worker (worker-host.ts) instead.

                                                          
                                                     
                                                                                                                     
                                                                           
                                                     
                                                                                              
                                                                                                              
import { CameraFrameStore, prepareCamera,                                                        } from "./camera.mjs";
import { VsockHost,                             } from "./vsock.mjs";
import { inlineShm,                                         } from "./shm.mjs";
import { SerialHost, serialPorts,                                                  } from "./serial.mjs";
import { BluetoothHost,                                                           } from "./bluetooth.mjs";
import { UsbHost, UsbWorkerSide, attachUsbBackends, usbPorts,                                         } from "./usb.mjs";
                                                                  
import { attachOn, connectOn, execOn, spawnOn, ttySessions,                                                                                                                                                                                     } from "./tty.mjs";
import { fetchOver } from "./http.mjs";
import { CommandTable, parseCommands,                                       } from "./commands.mjs";
import { MountTable, parseMounts, snapshotMountMismatch,                                                                 } from "./mounts.mjs";
import { prepareGl, startGl,                                                 } from "./gl.mjs";
import { prepareVk, startVk,                                             } from "./vk.mjs";
import { prepareVa, startVa,                            } from "./va.mjs";
import { inlineGpuLink, VirglGpuBackend } from "./gl-gpu.mjs";
import { Kernel, bundledBoot, moduleIsMemory64,                                                                     } from "./kernel.mjs";
import { BootError, loadBytes, loadKernelModule,                                                            } from "./load.mjs";
import { NetStack,                                                } from "./net.mjs";
                                                                             
import { buildDisks, buildNet, isNetSpec, startTailscale,                                                                    } from "./devices.mjs";
import { openDistro,                                    } from "./distro.mjs";
import { ConsoleOutput } from "./output.mjs";
import { snapshotCpuMismatch,                                           } from "./snapshot.mjs";
import { checkWorkerOptions, createKernelInWorker,                   } from "./worker-host.mjs";
                                                           
                                                          

/**
 * Boot progress, in order: downloads (with compile overlapping them when
 * streaming), memory, instantiate, start. Worker mode adds "worker" (the
 * worker runs, and whether it has JSPI) before "memory": it may come
 * before, during or after the download and compile, which run on the
 * owner's thread while the worker starts (unless compileInWorker).
 */
                          
	                                    
	                  
	                      
	                                                      
	                                     
	                          
	                                      

                                      
	   
	                                                                        
	                                                                   
	                                                      
	                                                                       
	                                                                                            
	                                                                      
	                                                                                      
	                                                                       
	                                                                   
	                                                                      
	                                                                     
	                                                                      
	                                                                       
	                                                                       
	                                                                     
	                                                                      
	                                                                      
	                                                                
	                                                                       
	                                                                   
	   
	                         
	   
	                                                                        
	                                                             
	                                                                       
	                                                        
	   
	                      
	   
	                                                                       
	                                                               
	   
	                            
	   
	                                                                        
	                                                                         
	                                                  
	   
	                 
	                                                                                            
	                   
	                                                                                                                                    
	                             
	                                                      
	                   
	   
	                                                                   
	                                                                    
	                                                                       
	                                                                      
	                                                    
	   
	                                      
	   
	                                                              
	                                                                        
	                                                                    
	                                                                                                     
	                                                                   
	                                                                       
	                                                                      
	                                                                      
	                                                                    
	                                                                       
	                                                                       
	                                                                        
	                                                                     
	                                                                      
	                                                                        
	                                
	   
	                      
	   
	                                                                 
	                                                                        
	                                                                       
	                                                                         
	                                                                      
	                                                                    
	   
	                                       
	   
	                                                                    
	                                                                   
	                                                                  
	   
	                                              
	                                                                                                                    
	                      
	                                                                                                            
	                                                      
	   
	                                                                         
	                                                                         
	                    
	   
	              
	   
	                                                                         
	                                                                      
	                                                                          
	                                                                        
	                                                                          
	                                                                       
	                                                                       
	          
	   
	              
	   
	                                                                     
	                                                                       
	                                                                       
	                                                                       
	                                                                       
	                                                                   
	                                           
	   
	                        
	                                                                                                           
	                                               
	   
	                                                                    
	                                                                    
	                                                                  
	                                                     
	   
	                                      
	   
	                                                                   
	                                                                        
	                                                          
	   
	                    
	   
	                                                         
	                                                                 
	                                                                   
	                                                             
	                                                                   
	                                 
	   
	                        
	   
	                                                                     
	                                                                   
	                                                                  
	                                                                      
	                                                                     
	                                                                   
	                                               
	   
	                      
	   
	                                                                       
	                                                                      
	                                                                       
	                                                                       
	                                    
	   
	                              
	   
	                                                                   
	                                                                        
	                                                                      
	   
	              
	   
	                                                                     
	                                                                        
	                                                                        
	                                                                         
	                                                                          
	                                                                        
	                                                                      
	                                                                          
	                                                                       
	            
	   
	                                         
	   
	                                                                      
	                                                                         
	                                                                     
	                                                                        
	                                                                       
	                                                                       
	                                                                       
	                                                                       
	                                                         
	   
	                                      
	   
	                                                                    
	                                                                     
	                                                                   
	                                                                         
	                                                                      
	                                                                   
	                                                                      
	                                                                        
	                                                                       
	                                                      
	   
	                                   
	   
	                                                                
	                                                                        
	                                                                    
	                                                                  
	                                                                    
	                                                                        
	                                                                   
	                                                                      
	                                                                     
	                 
	   
	              
	                                                                                                                                
	                        
	   
	                                                                        
	                                                                     
	                                                                         
	                                                                       
	                                                                         
	                                                                         
	                                                                            
	   
	                      
	   
	                                                                       
	                                                                   
	                                                                           
	                                        
	                                                                        
	                                                                        
	                                                                     
	                                                                      
	                                                                   
	                                                         
	   
	                          
	   
	                                                                    
	                                                                      
	                                                                       
	                                                                          
	                                                                          
	                                                                    
	                                                          
	                                                                   
	                                                                     
	                                                                   
	                                                                          
	                                      
	   
	              
	   
	                                                        
	                                                                   
	                                                                         
	                                                                        
	                                                                  
	                                                                    
	                                                                        
	                                                                         
	                                 
	   
	              
	   
	                                                                 
	                                                                   
	                                                                        
	                                                                  
	                                                                        
	                                                               
	                                                              
	                                                                    
	                       
	   
	              
	                                                                     
	                                             
	                                           
	                                       
	                                                                           
	                            
	                                           
	                                       
	                                                                    
	                     
	   
	                                                              
	                                                                        
	                                                                   
	                                                                      
	                                   
	   
	                                   
	   
	                                                                        
	                                                           
	   
	                                
	                                                                                   
	                         
 

                              
	                                                                                            
	                    
	   
	                                                                       
	                                                                       
	                                                                  
	   
	       
		                                    
		                                                   
		                                                                                                                             
		                         
	  
 

/**
 * The worker option, kept out of CreateKernelOptions so that plain
 * options still type createKernel() as a KernelInstance.
 */
                               
	   
	                                                                        
	                                                               
	                                                                  
	                                                                     
	                                                                        
	                                                                      
	                                                                       
	                                             
	                                                                         
	                                                                     
	                                                               
	                                           
	   
	                 
	   
	                                                                       
	                                                                  
	                                                                     
	                             
	   
	                          
	   
	                                                          
	                                                                          
	                                                                   
	                                                                     
	                                                                       
	                                                                   
	                                                                       
	                                             
	   
	                 
	   
	                                                                       
	                                                                 
	                                                                    
	                                                                   
	   
	                          
 

                                                    
	                                       
	                 
	                                                                                                                      
	             
	                                                                                 
	                  
	                  
	               
	                                          
	              
	                                                                      
	                     
	                                                                                             
	                   
	                                                                                
	                                       
	                       
	                   
	                   
	                                                              
	                       
	                                                     
	                     
	                   
	               
	                     
	                           
	               
	                                                             
	                     
 

/** What the entry points supply. */
                           
	                          
	                              
	                                                                  
	                                
	                                    
	                                                                                                  
	                                   
	                                                                                                                      
	                                          
	                                                                                                                          
	                                     
	                                                                                                           
	                                                  
	                                                                     
	                         
	                                                                                                                         
	                                             
	                                                                                                   
	                                                    
	                                                                                                                          
	                                
	                                                                                                                           
	                      
	                                                                                                                                                          
	                                                                  
 

/**
 * A running kernel, wherever it runs: KernelInstance (on this thread) and
 * WorkerKernel (in a worker) both have this surface.
 */
                               
	                                       
	                         
	                                                                                
	                                        
	                                                                                                                       
	                                     
	                                                                                                                
	                                            
	                                                                                         
	                                                            
	                                                                                      
	                                       
	                                 
	                                                    
	                                                                                 
	                                         
	                                                                                                 
	                                                    
	                                                                       
	                                                                    
	                                                                                                  
	                                                          
	                                                                                           
	                       
	                                                                                                                            
	                                              
	                                         
	                           
	                           
	                                                                                      
	                                                                    
	   
	                                                                     
	                                                                    
	                                                                     
	                                                                     
	                                                                   
	                                                                     
	                                                                       
	                                                                   
	                                                                    
	                                                                     
	                                                                 
	                                                                       
	                                                  
	   
	                                            
	                                                                                     
	                                  
	                                                                                
	                                                    
	                                                                  
	                                                                 
	                                                 
	                                                                                      
	                                                                                          
	                                                                                          
	                                                                        
	                                                                      
	   
	                                                                    
	                                                                       
	                                                                  
	   
	                                  
	   
	                                                                     
	                                                                         
	                                                                       
	                                                                      
	                                                            
	                                                                    
	                                                                      
	                  
	   
	                                                                                                             
	                                                                                
	   
	                                                                    
	                                                                  
	                                                                    
	                                                                        
	                                                                       
	                                                                    
	                                                                      
	                                             
	   
	                                                                                 
	   
	                                                                     
	                                                                      
	                                                           
	   
	                                                                                                                      
	                                                                                                                                     
	   
	                                                                        
	                                                                      
	                                                                      
	                                                                       
	   
	                                                                   
	   
	                                                                   
	                                                                   
	                                                         
	   
	                                                                            
	   
	                                                                        
	                                                                    
	                                                                  
	                                                                         
	                                        
	   
	                                                                       
	                                                   
	                                            
	   
	                                                                     
	                                                                         
	                                                                     
	                                                                    
	                                               
	   
	                                                                                           
	                                                                                           
	                                                                        
	                                                    
	                                                    
	   
	                                                                   
	                                                                           
	                                                                       
	                                                                        
	                                                                
	                 
	   
	                              
	   
	                                                                        
	                                                                    
	                                                                       
	   
	                                    
	   
	                                                                     
	                                                                         
	                                                                            
	   
	                                          
	   
	                                                                    
	                                                 
	   
	                              
	   
	                                                                 
	                                                                 
	   
	                                    
	                                                                                                                               
	                                
	                                                                                                                               
	                                
	                                                                                                                              
	                                
	                                                                                                                                      
	                                                
 

/** The serial option's `attach`: backend i to slot i (one that cannot be attached is logged). */
export function attachSerialBackends(host            , list                        , log                       )       {
	(list ?? []).forEach((b, i) => {
		if (!b) return;
		try {
			host.attach(b, i);
		} catch (e) {
			log(`[serial] ${(e         ).message}`);
		}
	});
}

/** The bluetooth option's `attach` (one that cannot be attached is logged). */
export function attachBluetoothController(host           , controller                                        , log                       )       {
	host.attach(controller).catch((e) => log(`[bluetooth] ${(e         )?.message ?? e}`));
}

function isBackend(n                        )                  {
	return typeof (n              ).connect === "function" && typeof (n             ).send !== "function";
}

/** A booted kernel: its console, its exit, and the low-level Kernel. */
export class KernelInstance                         {
	/** The low-level runtime object (imports, memory, IRQ bits). */
	         kernel        ;
	         module                    ;
	/** The command line it booted with. */
	         cmdline        ;
	/** The network device, if any. */
	         net                       ;
	/** The distro image (the `distro` option) as the host read it, or undefined. */
	distro                         = undefined;
	/** Disks whose spec was optional and could not be built, and why. */
	skippedDisks                = [];
	/** Disks built from specs: the instance closes them at exit. */
	#owned                = [];
	/** Settles when the kernel exits: halt (power off 0, halt 1, restart 2), panic 253, trap 254, fatal 255, or stop(). */
	         exited                     ;
	#out               ;
	#input                                                 ;
	#compileMs        ;
	#vsock                       ;
	#shm                       ;
	#serial                        ;
	#bluetooth                           ;
	#usb                     ;
	/** @internal Worker mode, in the worker: the bridge to the owner's UsbRemote. */
	usbWorker                           ;
	#mounts = new MountTable(undefined, () => {});
	#commands = new CommandTable(undefined, () => {});
	#gl                    ;
	#vk                    ;
	#va                    ;
	#tailscale                             ;

	/** @internal Use createKernel(). */
	constructor(kernel        , module                    , cmdline        , net                       , compileMs        ) {
		this.kernel = kernel;
		this.module = module;
		this.cmdline = cmdline;
		this.net = net;
		this.#compileMs = compileMs;
		this.#out = new ConsoleOutput(() => !!kernel.result);
		if (kernel.shm.enabled) this.#shm = inlineShm(kernel.shm);
		this.exited = kernel.exited.then((res) => {
			this.#gl?.shutdown();
			this.#vk?.shutdown();
			this.#va?.shutdown();
			this.#commands.shutdown();
			this.#mounts.shutdown();
			this.#vsock?.shutdown();
			this.#shm?.shutdown();
			this.#serial?.shutdown();
			this.#bluetooth?.shutdown();
			if (this.usbWorker) this.usbWorker.shutdown();
			else this.#usb?.shutdown();
			this.#closeNet();
			void this.#tailscale?.close();
			this.#out.close();
			void this.#closeDisks();
			return res;
		});
	}

	/** @internal The vsock protocol's host end, when the vsock option is set (and not raw). */
	attachVsock(host           )       {
		this.#vsock = host;
		const mounts = this.#mounts = new MountTable(host, host.log);
		this.#commands = new CommandTable(host, host.log);
		// The 9p server runs here, on the kernel's thread: its sessions are
		// saved at the snapshot point, with the vsock device.
		this.kernel.vsock.onSave = () => mounts.save();
		this.kernel.vsock.hostBusy = () => mounts.snapshotBusy();
		// The detachable sessions open at the snapshot point (their Ptys end with a stopped kernel).
		this.kernel.onSnapshot = (snap) => {
			const ttys = ttySessions(host);
			if (ttys.length) snap.ttys = ttys;
		};
	}

	/**
	 * @internal createKernel({ restore, mounts }), before the kernel runs:
	 * serve the snapshot's mounts again and tell the kernel to keep their
	 * connections. Returns the mounts to mount once it runs.
	 */
	async restoreMounts(snap                , list                                )                                          {
		const { keep, rest } = await this.#mounts.restore(snap.devices?.vsock?.mounts, list);
		this.kernel.vsock.keep = keep;
		return rest;
	}

	/** @internal createKernel's `mounts`, once the kernel runs. */
	startMounts(list                                )       {
		this.#mounts.mountAll(list);
	}

	/** @internal createKernel's `commands`, once the kernel runs. */
	startCommands(list                                  )       {
		this.#commands.addAll(list);
	}

	/** @internal createKernel's `gl`, once the kernel runs. */
	attachGl(gl                    )       {
		this.#gl = gl;
		if (gl && this.kernel.result) gl.shutdown();
	}

	/** With the gl option: the GL renderer's host side (gl.ts), or undefined. */
	get gl()                     {
		return this.#gl;
	}

	/** @internal The node of `net.tailscale`, closed at exit. */
	attachTailscale(ts                             )       {
		this.#tailscale = ts;
		if (ts && this.kernel.result) void ts.close();
	}

	/** With `net.tailscale`: the guest's Tailscale node, or undefined. */
	get tailscale()                              {
		return this.#tailscale;
	}

	/** @internal createKernel's `vk`, once the kernel runs. */
	attachVk(vk                    )       {
		this.#vk = vk;
		if (vk && this.kernel.result) vk.shutdown();
	}

	/** With the vk option: the Vulkan renderer's host side (vk.ts), or undefined. */
	get vk()                     {
		return this.#vk;
	}

	/** @internal createKernel's `va`, once the kernel runs. */
	attachVa(va                    )       {
		this.#va = va;
		if (va && this.kernel.result) va.shutdown();
	}

	/** With the va option: the VA-API decoder's host side (va.ts), or undefined. */
	get va()                     {
		return this.#va;
	}

	/** createKernel's `mounts` and `commands` first (see KernelHandle.spawn()). */
	#gate   (fn                  )             {
		return this.#mounts.gate(() => this.#commands.gate(fn));
	}

	/**
	 * With the vsock option: listen() for guest connections to the host
	 * (CID 2, any port) and connect() to guest listeners (CID 3), each a
	 * byte stream with half-close and reset (VsockHost, vsock.ts).
	 */
	get vsock()                        {
		return this.#vsock;
	}

	/**
	 * A program on its own pty, or on pipes (`pty: false`), served by the
	 * guest's kwtty on vsock port 1022 (tty.ts).
	 */
	                                                                                                             
	                                                                                
	spawn(file         , args                    , opts                           )                            {
		return this.#gate(() => spawnOn(this.#vsock, file, args, opts));
	}

	/** Take over a detachable session (see KernelHandle.attach()). */
	attach(session                             , opts                )               {
		return attachOn(this.#vsock, session, opts);
	}

	                                                                                                                      
	                                                                                                                                     
	exec(file        , args                    , opts              )                                           {
		return this.#gate(() => execOn(this.#vsock, file, args, opts));
	}

	/** A raw byte stream to a TCP server on the guest's loopback (see KernelHandle.connect()). */
	connect(port        , opts                 )                       {
		return this.#gate(() => connectOn(this.#vsock, port, opts));
	}

	/** HTTP/1.1 to a server on the guest's loopback (see KernelHandle.fetch()). */
	fetch(input                        , init              )                    {
		return fetchOver((port, o) => this.connect(port, o), input, init);
	}

	/** Mount a host file system in the guest (mounts.ts; see KernelHandle.mount()). */
	mount(path        , fs          , opts               )                 {
		return this.#mounts.mount(path, fs, opts);
	}

	get mounts()                             {
		return this.#mounts.mounts;
	}

	/** Add a host command (commands.ts; see KernelHandle.addCommand()). */
	addCommand(name        , handler             , opts                       )                {
		return this.#commands.add(name, handler, opts);
	}

	removeCommand(name        , opts                       )                {
		return this.#commands.remove(name, opts);
	}

	get commands()                                   {
		return this.#commands.commands;
	}

	/**
	 * With the shm option: open guest shmem files by name or by a guest
	 * export's id and read and write their pages in place (shm.ts). Handles
	 * read in place here (readSync(), views(): zero-copy views of the
	 * kernel's memory, valid until the kernel runs again).
	 */
	get shm()                        {
		return this.#shm;
	}

	/** @internal The serial ports' end, when the serial option is set. */
	attachSerial(host                        )       {
		this.#serial = host;
	}

	/** @internal The USB devices' end, when the usb option is set. */
	attachUsb(host                     )       {
		this.#usb = host;
	}

	/** With the usb option: the guest's USB devices (usb.ts UsbHost). */
	get usb()                      {
		return this.#usb;
	}

	/** With the serial option: the guest's serial ports (serial.ts SerialHost). */
	get serial()                         {
		return this.#serial;
	}

	/** @internal The Bluetooth controller's end, when the bluetooth option is set. */
	attachBluetooth(host                           )       {
		this.#bluetooth = host;
	}

	/** With the bluetooth option: the guest's Bluetooth controller (bluetooth.ts BluetoothHost). */
	get bluetooth()                            {
		return this.#bluetooth;
	}

	/** @internal Disks built from specs, closed (after their last save) when the kernel exits. */
	own(disks               )       {
		this.#owned.push(...disks);
	}

	/** Resolves once every save in flight on the disks has settled (a no-op for disks without saves). */
	async settled()                {
		await Promise.all(this.kernel.block.disks.map((d) => d.saving?.catch(() => {})));
	}

	async #closeDisks()                {
		await this.settled();
		for (const d of this.#owned) {
			try {
				const c = d                                                                                        ;
				if (typeof c.close === "function") c.close();
				else await c.store?.close?.();
			} catch {}
		}
	}

	/** @internal Console output from the kernel. */
	emit(bytes            )       {
		this.#out.emit(bytes);
	}

	/**
	 * Console output as a stream. The first access gets everything since
	 * boot (the last 1 MiB); later chunks are queued without limit, so keep
	 * reading it (or use onOutput()). Closes when the kernel exits. There is
	 * one such stream; tee() it for more readers.
	 */
	get output()                             {
		return this.#out.stream;
	}

	/** Call `listener` with console output from now on. Returns the unsubscribe function. */
	onOutput(listener                             )             {
		return this.#out.listen(listener);
	}

	/** Type into the console (bytes, or text encoded as UTF-8); "\n" or "\r" is Enter. */
	write(data                     )       {
		this.kernel.sendInput(data);
	}

	/** Console input as a stream (e.g. pipe a terminal into it). */
	get input()                                      {
		return (this.#input ??= new WritableStream                     ({
			write: (chunk) => this.write(chunk),
		}));
	}

	/** Set the console window size; the guest's foreground process gets SIGWINCH. */
	resize(cols        , rows        )       {
		this.kernel.setConsoleSize(cols, rows);
	}

	/**
	 * Ask the guest to write back all file systems and flush its disks (the
	 * sync IRQ), e.g. before a page goes away. Resolves true once every
	 * persistent disk (FileDisk, a CowDisk saved in IndexedDB) has completed
	 * a flush issued after the call, false after `timeout` ms (default 3000).
	 * True at once without persistent disks.
	 */
	sync(opts                       = {})                   {
		return this.kernel.requestSync(opts);
	}

	/**
	 * Save the machine (Kernel.snapshot()); resume it with createKernel({
	 * restore }). Disks are not copied: the snapshot stays restorable only
	 * while they are unchanged. Without `stop` the guest keeps running, and
	 * its next disk write ends that; `stop: true` stops the kernel right
	 * after the copy (no clean shutdown), the usual way to suspend a machine
	 * with disks. The devices' host state is saved (display, input, sound,
	 * shm exports, the network's MAC); vsock sessions and TCP connections
	 * are not (a restored guest's ends are reset), but detachable terminal
	 * sessions survive in the guest and are listed in `ttys` for attach(). Host file systems are:
	 * each mount's 9p session and the guest's open files on it (not the
	 * files themselves; restore with the same `mounts`). Rejects while a
	 * mount or unmount runs, or when a 9p request is in flight at the
	 * snapshot point. `commit` stores the snapshot while the kernel waits
	 * at that point, and the kernel stops only once it succeeded (with
	 * `hold`, or waits on there until told to stop or go on); if it fails
	 * the guest goes on (SnapshotOptions, SnapshotCommitError).
	 */
	snapshot(opts                  = {})                          {
		const why = this.#mounts.snapshotBlocker(true);
		if (why) return Promise.reject(new Error(`snapshot: ${why}`));
		return this.kernel.snapshot(opts);
	}

	/**
	 * Stop the kernel now (no clean shutdown: the guest is not told and
	 * unflushed disk writes are lost; prefer typing `poweroff` or call
	 * sync() first). Resolves
	 * with the exit, which is the stop unless the kernel had already exited.
	 */
	stop(res                                     = {})                      {
		this.kernel.stop(res);
		return this.exited;
	}

	stats()                {
		const k = this.kernel;
		return {
			...k.stats,
			uptimeMs: k.bootTime ? performance.now() - k.bootTime : 0,
			cpus: k.cpus,
			compileMs: this.#compileMs,
			block: { ...k.block.stats },
			jit: k.jitStatsAll(),
			jitCpus: k.cpus > 1 ? k.jitStatsPerCpu() : undefined,
			kwemu: k.jit.kwemuStats(),
			kwemuCpus: k.cpus > 1 ? k.kwemuStatsPerCpu() : undefined,
			net: this.net instanceof NetStack ? { ...this.net.stats, ...(this.net.stats.tunnel && { tunnel: { ...this.net.stats.tunnel } }) } : undefined,
			display: k.display.enabled ? { ...k.display.stats } : undefined,
			evdev: k.evdev.enabled ? { ...k.evdev.stats } : undefined,
			sound: k.sound.enabled ? { ...k.sound.stats } : undefined,
			soundIn: k.sound.captureEnabled ? { ...k.sound.captureStats } : undefined,
			camera: k.camera.enabled ? k.camera.statsNow() : undefined,
			vsock: this.#vsock ? { ...this.#vsock.stats } : undefined,
			shm: this.#shm?.stats,
			serial: this.#serial?.stats,
			bluetooth: this.#bluetooth?.stats,
			usb: this.#usb?.stats,
			gpu: k.gpu ? { ...k.gpu.stats } : undefined,
		};
	}

	/** With the profile option: the samples so far (profile.ts), else undefined. */
	profile()                                     {
		return Promise.resolve(this.kernel.profiler?.report());
	}

	/** The kernel runs on this thread. */
	get transport()                  {
		return "inline";
	}

	/** The sound card's host side, if the sound option was set: `playing`, `state`, `stats`. */
	get sound()                        {
		return this.kernel.sound.enabled ? this.kernel.sound : undefined;
	}

	/** With the soundIn option: the capture stream's state. */
	get soundIn()                                                                          {
		const h = this.kernel.sound;
		return h.captureEnabled ? { get state() { return h.captureState; }, get capturing() { return h.capturing; } } : undefined;
	}

	/** With the camera option: the running stream. */
	get camera()                                                       {
		const c = this.kernel.camera;
		return c.enabled ? { get format() { return c.format; } } : undefined;
	}

	/** Memory actually allocated, in MiB. */
	get memoryMiB()         {
		return this.kernel.memory.buffer.byteLength / 1048576;
	}

	get memory64()          {
		return this.kernel.memory64;
	}

	/**
	 * The display's host side, if the display option was set: its mode and
	 * the address of the pixels while a guest program has /dev/fb0 open.
	 */
	get display()                          {
		return this.kernel.display.enabled ? this.kernel.display : undefined;
	}

	/** See KernelHandle.updateDisplaySize(). */
	updateDisplaySize(size              )       {
		const k = this.kernel;
		if (k.result || !k.display.enabled) return;
		if (size) k.display.setSize({ width: size.width, height: size.height, dpi: size.dpi });
		k.gpu?.displayChanged();
	}

	/**
	 * The current frame as RGBA (canvas ImageData layout), or null when there
	 * is no display or no program has it open. The guest is suspended
	 * whenever this can run, but a program may be in the middle of drawing;
	 * call it once per animation frame at most. `out` is reused when it has
	 * the right size.
	 */
	/**
	 * The keyboard and mouse (with the display option): key(), button(),
	 * move(), wheel(), and their open state (keyboardOpen, mouseOpen).
	 */
	get evdev()                        {
		return this.kernel.evdev.enabled ? this.kernel.evdev : undefined;
	}

	frame(out                    )                      {
		// A 3D resource on virtio-gpu's scanout: read back from the renderer.
		if (this.#gl?.gpu?.scanout) return this.#gl.gpu.frame(out);
		return this.kernel.display.enabled ? this.kernel.display.readRGBA(out) : null;
	}

	/** frame(), as a promise (the same call as WorkerKernel.readFrame(), which needs a round trip). */
	readFrame(out                    )                               {
		return Promise.resolve(this.frame(out));
	}

	#closeNet()       {
		const n = this.net;
		try {
			n?.close?.();
			if (n instanceof NetStack) n.backend.close?.();
		} catch {}
	}
}

/**
 * createKernel() for a platform (the entries export it bound): a
 * KernelInstance, or with `worker: true` a WorkerKernel.
 */
                                                                                                                        
                                                                                                                             
                                                                                                                     
export async function createKernelOn(platform          , opts                                     = {})                        {
	if (typeof WebAssembly !== "object" || typeof WebAssembly.Suspending !== "function" || typeof WebAssembly.promising !== "function")
		throw new BootError("support", "This engine has no JSPI (WebAssembly.Suspending / WebAssembly.promising), which the kernel needs");
	const restoring = opts.restore;
	if (restoring) {
		// A snapshot of an SMP machine boots the SMP kernel with its CPUs, unless told otherwise.
		if (opts.cpus === undefined) opts = { ...opts, cpus: restoring.cpus ?? 1 };
		const why = snapshotCpuMismatch(restoring, Math.max(1, Math.floor(opts.cpus ?? 1)));
		if (why) throw new BootError("boot", `snapshot: ${why}`);
	}
	const { signal, onProgress } = opts;
	const progress = (p              ) => { try { onProgress?.(p); } catch {} };
	const vopt = opts.vsock ?? true;
	const raw = typeof vopt === "object" ? vopt.raw : undefined;
	const mounts = parseMounts(opts.mounts, !!vopt && !raw);
	const commands = parseCommands(opts.commands, !!vopt && !raw);
	const savedMounts = opts.restore?.devices?.vsock?.mounts;
	// The worker's kernel (raw) resumes them with the connections its owner serves them on (keep).
	if (savedMounts?.mounts.length && raw && !raw.keep)
		throw new BootError("boot", `snapshot: it has host file systems (${savedMounts.mounts.map((m) => m.path).join(", ")}), which do not resume with vsock.raw`);
	const mountsWhy = opts.restore && !raw && snapshotMountMismatch(savedMounts, mounts);
	if (mountsWhy) throw new BootError("boot", `snapshot: ${mountsWhy}`);
	// gl (and gpu): before the boot, as the device offers virgl when the driver probes; the renderer
	// itself loads on the guest's first GL use unless gl.eager (gl.ts).
	const glPrep = prepareGl(opts.gl, !!opts.gpu, !!vopt && !raw, platform.glModule?.(), opts.log ?? ((m        ) => console.error(m)), !!opts.restore);
	// vk: nothing loads before the guest's first Vulkan instance (vk.ts).
	const vkPrep = prepareVk(opts.vk, !!vopt && !raw, platform.vk?.(), opts.log ?? ((m        ) => console.error(m)));
	// va: nothing is asked of WebCodecs before the guest's first VA-API connection (va.ts).
	const vaPrep = prepareVa(opts.va, !!vopt && !raw, opts.log ?? ((m        ) => console.error(m)));
	// a camera source that probes an encoder (js/web/camera.ts) says what it makes before the kernel asks (camera.ts)
	await prepareCamera(opts.camera, opts.log ?? ((m        ) => console.error(m)));
	// the camera's frames, kept for the VA encoder on the thread of the VA host and the camera's source (camera.ts CameraFrameStore)
	const cameraStore = vaPrep && vaPrep.opts.camera !== false && typeof opts.camera === "object" && opts.camera.read ? new CameraFrameStore() : undefined;
	if (opts.worker) {
		checkWorkerOptions(platform, opts);
		const vm = await createKernelInWorker(platform, opts, progress, glPrep?.gpu, mounts, cameraStore);
		if (vm.serial) attachSerialBackends(vm.serial, typeof opts.serial === "object" ? opts.serial.attach : undefined, opts.log ?? ((m        ) => console.error(m)));
		if (vm.bluetooth && typeof opts.bluetooth === "object" && opts.bluetooth.attach) attachBluetoothController(vm.bluetooth, opts.bluetooth.attach, opts.log ?? ((m        ) => console.error(m)));
		if (vm.usb) attachUsbBackends(vm.usb, typeof opts.usb === "object" ? opts.usb.attach : undefined, opts.log ?? ((m        ) => console.error(m)));
		vm.startMounts(mounts);
		vm.startCommands(commands);
		vm.attachGl(startGl(glPrep, vm.vsock, opts.log ?? ((m        ) => console.error(m))));
		vm.attachVk(startVk(vkPrep, vm.vsock, opts.log ?? ((m        ) => console.error(m))));
		vm.attachVa(startVa(vaPrep, vm.vsock, opts.log ?? ((m        ) => console.error(m)), glPrep?.gpu, cameraStore));
		return vm;
	}
	const loadOpts = { signal, readFile: platform.readFile, onProgress: progress };

	const t0 = performance.now();
	const kernelSource = opts.kernel ?? platform.defaultKernel();
	if (!(kernelSource instanceof WebAssembly.Module)) progress({ stage: "compile" });
	const [module, initrdBytes] = await Promise.all([
		loadKernelModule(kernelSource, { ...loadOpts, what: "kernel", smp: (opts.cpus ?? 1) > 1 }),
		opts.initrd == null ? opts.initrd : loadBytes(opts.initrd, { ...loadOpts, what: "initrd" }),
	]);
	const compileMs = kernelSource instanceof WebAssembly.Module ? 0 : performance.now() - t0;
	if (!(kernelSource instanceof WebAssembly.Module)) progress({ stage: "compiled", ms: compileMs, memory64: moduleIsMemory64(module) });
	if (signal?.aborted) throw new BootError("download", "aborted", { cause: signal.reason });

	const bundled = bundledBoot(module);
	const initrd = initrdBytes === undefined ? bundled.initrd ?? null : initrdBytes;
	const log = opts.log ?? ((m        ) => console.error(m));
	const devCtx = { module, log, onDiskError: (i        , e         ) => { try { opts.onDiskError?.(i, e); } catch {} } };
	if (opts.distro !== undefined && !initrd && opts.cmdline === undefined && !opts.restore)
		throw new BootError("boot", "distro: the kernel has no initramfs to mount it (use the bundled kernel, unkernel.wasm, or pass initrd or cmdline)");
	const distro = opts.distro === undefined ? undefined : await openDistro(opts.distro, platform.devices, devCtx, platform.distroSpec);
	const items = opts.disks ?? [];
	let built                                        ;
	try {
		built = await buildDisks(items, platform.devices, devCtx);
	} catch (e) {
		if (distro?.owned) distro.disk.close();
		throw e;
	}
	const { skipped } = built;
	const owned = built.disks.filter((d) => !items.includes(d));
	if (distro?.owned) owned.push(distro.disk);
	const disks = distro ? [distro.disk, ...built.disks] : built.disks;
	const cmdline = opts.cmdline ?? (initrdBytes === undefined && bundled.initrd && bundled.cmdline ? bundled.cmdline
		: disks.length && !initrd ? "console=hvc0 root=/dev/wda rw" : "console=hvc0 rdinit=/init");

	let tailscale                             ;
	let net                       ;
	try {
		if (isNetSpec(opts.net) && opts.net.tailscale && !opts.netTunnel) tailscale = await startTailscale(platform.tailscale, opts.net.tailscale, opts.onTailscale, log);
		net = !opts.net ? undefined : isNetSpec(opts.net) ? buildNet(opts.net, platform.devices, devCtx, opts.netTunnel ?? tailscale)
			: isBackend(opts.net) ? new NetStack({ backend: opts.net, log: opts.log }) : opts.net;
	} catch (e) {
		void tailscale?.close();
		throw e;
	}

	let kernelRef                    ;
	// kwserial: the ports here (SerialHost), or with serial.raw (the kernel worker) on its owner.
	const nSerial = serialPorts(opts.serial);
	const serialOpt = typeof opts.serial === "object" ? opts.serial : undefined;
	const serialHost = nSerial && !serialOpt?.raw ? new SerialHost({
		ports: nSerial, log,
		send: (ops) => { for (const m of ops) kernelRef?.serial.receive(m); },
	}) : undefined;
	// kwbt: the controller here (BluetoothHost), or with bluetooth.raw (the kernel worker) on its owner.
	const btOpt = typeof opts.bluetooth === "object" ? opts.bluetooth : undefined;
	const btHost = opts.bluetooth && !btOpt?.raw ? new BluetoothHost({
		log,
		send: (ops) => { for (const m of ops) kernelRef?.bluetooth.receive(m); },
	}) : undefined;
	// kwusb: the devices next to the kernel, on this thread (in worker mode too: the worker's side of
	// the bridge drives this UsbHost for the owner).
	const nUsb = usbPorts(opts.usb);
	const usbOpt = typeof opts.usb === "object" ? opts.usb : undefined;
	const usbHost = nUsb ? new UsbHost({ ports: nUsb, log, hiddenClasses: usbOpt?.hiddenClasses }) : undefined;
	const vsock = vopt && !raw ? new VsockHost({
		send: (pkt) => kernelRef?.vsock.deliver(pkt),
		bufferSize: typeof vopt === "object" ? vopt.bufferSize : undefined,
		log,
	}) : undefined;

	let instance                            ;
	let started             ;
	const startedP = new Promise      ((r) => (started = r));
	let kernel         ;
	// From here a failure ends the Tailscale node too: before the instance exists through this catch, after it through its exit.
	try {
		kernel = new Kernel({
			module, initrd, cmdline, disks, net,
			memoryMiB: opts.memoryMiB ?? platform.defaultMemoryMiB?.() ?? 2048,
			memoryFallbackMiB: opts.memoryFallbackMiB ?? platform.defaultMemoryFallbackMiB,
			memory64: opts.memory64,
			jit: opts.jit,
			cpus: opts.cpus,
			spawnCpu: platform.spawnCpu,
			whyNoCpus: platform.whyNoCpus,
			consoleRing: opts.consoleRing,
			flushOutput: opts.flushOutput,
			profile: opts.profile === true ? {} : opts.profile || undefined,
			spawnSampler: platform.spawnSampler,
			restore: opts.restore,
			display: opts.display ?? (opts.gpu ? true : undefined),
			onDisplay: opts.onDisplay,
			onInput: opts.onInput,
			sound: opts.sound,
			soundIn: opts.soundIn,
			camera: opts.camera,
			cameraStore,
			gpu: !!opts.gpu,
			gpuBackend: opts.gpuBackend ?? (glPrep?.gpu && new VirglGpuBackend(inlineGpuLink(glPrep.gpu), log)),
			vsock: !!vopt,
			onVsockPacket: raw ? raw.onPacket : vsock && ((pkt) => vsock.receive(pkt)),
			onVsockInit: raw ? raw.onInit : vsock && ((cid, rxMax) => vsock.deviceReady(cid, rxMax)),
			shm: !!opts.shm,
			serialPorts: nSerial,
			onSerial: serialOpt?.raw ? serialOpt.raw.send : serialHost && ((m) => serialHost.receive(m)),
			bluetooth: !!opts.bluetooth,
			onBluetooth: btOpt?.raw ? btOpt.raw.send : btHost && ((m) => btHost.receive(m)),
			usbPorts: nUsb,
			log: opts.log,
			write: (bytes) => {
				opts.onOutput?.(bytes);
				instance?.emit(bytes);
			},
			onStage: (stage, detail) => {
				if (stage === "memory") progress({ stage, ...(detail               ) });
				else if (stage === "instantiate") progress({ stage });
				else if (stage === "start") {
					progress({ stage, cmdline });
					started();
				}
			},
		});
		kernelRef = kernel;
		instance = new KernelInstance(kernel, module, cmdline, net, compileMs);
	} catch (e) {
		void tailscale?.close();
		throw e;
	}
	instance.attachTailscale(tailscale);
	if (vsock) instance.attachVsock(vsock);
	instance.attachSerial(serialHost);
	if (serialHost) attachSerialBackends(serialHost, serialOpt?.attach, log);
	instance.attachBluetooth(btHost);
	if (btHost && btOpt?.attach) attachBluetoothController(btHost, btOpt.attach, log);
	if (usbHost) {
		usbHost.device = kernel.usb;
		instance.attachUsb(usbHost);
		if (usbOpt?.bridge) instance.usbWorker = new UsbWorkerSide(usbHost, usbOpt.bridge);
		attachUsbBackends(usbHost, usbOpt?.attach, log);
	}
	instance.skippedDisks = skipped;
	instance.distro = distro?.disk.info;
	instance.own(owned);
	if (opts.consoleSize) kernel.setConsoleSize(opts.consoleSize.cols, opts.consoleSize.rows);
	if (raw?.keep) kernel.vsock.keep = new Set(raw.keep);
	let rest = mounts;
	if (opts.restore && vsock) {
		try {
			rest = await instance.restoreMounts(opts.restore, mounts);
		} catch (e) {
			instance.stop({ code: 1, reason: (e         ).message });
			throw new BootError("boot", `snapshot: host file systems: ${(e         ).message}`, { cause: e });
		}
	}

	const booting = kernel.boot();
	try {
		await Promise.race([startedP, booting]);
	} catch (e) {
		const err = e         ;
		instance.stop({ code: 1, reason: err.message });
		throw new BootError(err.name === "MemoryAllocationError" ? "memory" : "boot", err.message, { cause: e });
	}
	booting.catch(() => {});
	// A restored guest's virtio-gpu driver read a display size this host does not know: offer the current one.
	if (opts.restore) kernel.gpu?.displayChanged(true);
	instance.startMounts(rest);
	instance.startCommands(commands);
	// The tailnet address in the guest (tailscale0), unless net.tailscale.guestAddress is false or there is no kwtty to set it up.
	const tsSpec = isNetSpec(opts.net) ? opts.net.tailscale : undefined;
	if (tailscale && vsock && tsSpec?.guestAddress !== false)
		tailscale.attachGuest((script, sig) => instance.exec("sh", ["-c", script], { signal: sig, user: "root" })                                                                        );
	instance.attachGl(startGl(glPrep, vsock, log));
	instance.attachVk(startVk(vkPrep, vsock, log));
	instance.attachVa(startVa(vaPrep, vsock, log, glPrep?.gpu, cameraStore));
	if (signal) {
		const onAbort = () => instance.stop({ code: 130, reason: "aborted" });
		if (signal.aborted) onAbort();
		else {
			signal.addEventListener("abort", onAbort, { once: true });
			void instance.exited.then(() => signal.removeEventListener("abort", onAbort));
		}
	}
	return instance;
}
