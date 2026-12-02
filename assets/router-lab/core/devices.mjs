// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// Device specs: disks and the network device described as plain data, so
// they can cross to a kernel worker (createKernel({ worker: true })) and
// be built there, next to the kernel. Inline, createKernel() builds them
// the same way, on this thread.
//
// A spec is a structured-cloneable object tagged with `kind`. Each kind is
// built by a factory in a DeviceRegistry: the universal ones are below,
// and each platform binding adds its own (js/node/devices.ts: file disks,
// direct networking; js/web/devices.ts: the IndexedDB or OPFS data disk and
// HTTP disks with a saved overlay). js/core imports neither.
//
// Only kinds somebody uses exist:
//   disks  "file"  a disk image file (Node: FileDisk, or with snapshot an
//                  in-memory overlay over it; the CLI's --disk, --data)
//          "http"  an image served with HTTP Range support under an
//                  overlay (in memory; in browsers saved in IndexedDB
//                  under `persist`; the CLI's --disk URL, openHttpDisk()),
//                  or with readOnly read straight from the server (a
//                  distro image)
//          "data"  the persistent data disk (browsers: IndexedDB, or with
//                  backend "opfs" OPFS extent files in a dedicated worker;
//                  from the kernel bundle's unkernel.datadisk template or
//                  bytes; the page's /data, openDataDisk())
//   net    a NetStack over a backend: "direct" (Node: host sockets, the
//          CLI's default) or "wisp" (a Wisp server; everywhere, with
//          `routes` answered by fetch(), net-fetch.ts), optionally with
//          `tailscale`: a Tailscale node as a layer-3 tunnel beside the
//          backend (tailscale/client.ts, imported only then, on the
//          caller's thread: in worker mode the worker's NetStack passes the
//          tunnel's packets to the owner, net-tunnel.ts RemoteTunnel)

import { BaseDisk, CowDisk, F_RO, HttpBase,                                     } from "./block.mjs";
import { OpfsDisk,                    } from "./opfs-disk.mjs";
import { BootError } from "./load.mjs";
import { NetStack,                                 } from "./net.mjs";
                                                           
                                                                             
import { fetchRoutes } from "./net-fetch.mjs";
import { wispBackend } from "./net-wisp.mjs";

/** The spec format. A spec may carry `v`; a factory refuses other versions. */
export const DEVICE_SPEC_VERSION = 1;

                      
	                                                   
	           
	                                                                                                                   
	                   
 

/** A disk image file on the host (Node). */
                                                  
	             
	                                                                               
	             
	                     
	                   
	                                                                                     
	                   
 

/** An image served over HTTP with Range support, read lazily, under a copy-on-write overlay. */
                                                  
	             
	                                                                                                   
	            
	                   
	                                                                                                             
	                 
	                                                                                                                                                
	                   
	                                                                                                                                                    
	                          
 

/** The persistent data disk (browsers: IndexedDB or OPFS; see js/web/disk.ts openDataDisk()). */
                                                  
	             
	                                                                                                      
	                                 
	                                                                                                                                       
	                                 
	                                                                                                                                                
	                         
	                                                              
	              
	                 
	                       
	                                                                                                                                 
	              
 

                                                                  

/** The network device: a NetStack over a backend. */
                                             
	            
	        
		                    
		   
			                                                                           
			                                                                                                                 
			                                
		  
	                                                                                      
	                       
	             
	             
	   
	                                                                       
	                                                                                       
	                                                                      
	                                                  
	                                                                                                       
	                                
	   
	                          
 

/** A Tailscale node for the guest (NetSpec.tailscale; tailscale/client.ts TailscaleClientOptions). */
                                
	                                                                                                   
	                    
	                                                                            
	                 
	                                                
	                  
	                                                                                                      
	                     
	                                                                                                                     
	                          
	                                     
	                    
	                           
	                
	                                                                                           
	                       
	   
	                                                                    
	                                                                    
	                                                                   
	                                                                      
	                                                               
	                                                        
	   
	                  
	   
	                                                                 
	                                                                  
	                                                                   
	                                                                        
	                                             
	   
	                       
 

                                                

/** What a factory gets besides its spec. */
                                
	                                                   
	                           
	                           
	                                                                                                  
	                                                     
	                                                            
	              
 

                                 
	                                                                                               
	                                                                          
 

/** The universal kinds: "http" disks with the overlay in memory, and Wisp. */
export const coreDevices                 = {
	disks: {
		async http(spec              , ctx               ) {
			const opts = { chunkSize: spec.chunkSize, prefetch: spec.prefetch, log: ctx.log };
			if (spec.readOnly) return new BaseDisk(await HttpBase.open(spec.url, { ...opts, strict: true }));
			return new CowDisk(await HttpBase.open(spec.url, opts), { log: ctx.log });
		},
	},
	backends: {
		wisp: (spec                                           , ctx               ) =>
			wispBackend(spec.servers, { headers: spec.headers, log: ctx.log }),
	},
};

/** A registry with `more`'s kinds added to (or replacing) `base`'s. */
export function extendDevices(base                , more                         )                 {
	return { disks: { ...base.disks, ...more.disks }, backends: { ...base.backends, ...more.backends } };
}

const isPlain = (x         )                               =>
	typeof x === "object" && x !== null && (Object.getPrototypeOf(x) === Object.prototype || Object.getPrototypeOf(x) === null);

/** A disk spec (plain data), not a BlockDevice object. */
export function isDiskSpec(x         )                {
	return isPlain(x) && typeof x.kind === "string" && typeof x.read !== "function";
}

/** A network spec, not a NetDevice or NetBackend object. */
export function isNetSpec(x         )               {
	return isPlain(x) && x.kind === "net" && isPlain(x.backend);
}

function checkVersion(spec                               , what        )       {
	if (spec.v !== undefined && spec.v !== DEVICE_SPEC_VERSION)
		throw new BootError("support", `${what} "${spec.kind}": spec version ${spec.v}, this SDK reads ${DEVICE_SPEC_VERSION}`);
}

/** A disk that a spec marked optional could not be built: why. */
                              
	              
	             
	               
 

/**
 * Build the disks: objects are passed through, specs built by `registry`
 * in order. Returns the devices and the optional specs left out.
 */
export async function buildDisks(items                                       , registry                            ,
	ctx                              )                                                            {
	const disks                = [], skipped                = [];
	for (let index = 0; index < items.length; index++) {
		const item = items[index] ;
		if (!isDiskSpec(item)) {
			disks.push(item);
			continue;
		}
		const make = registry?.disks[item.kind]                                                                                       ;
		try {
			checkVersion(item, "disk kind");
			if (!make) throw new BootError("support", `disk kind "${item.kind}" is not available on this platform`);
			disks.push(await make(item, { ...ctx, index }));
		} catch (e) {
			const reason = (e         )?.message ?? String(e);
			if (!item.optional) throw e instanceof BootError ? e : new BootError("boot", `disk ${index} (${item.kind}): ${reason}`, { cause: e });
			ctx.log(`[host] disk ${index} (${item.kind}) left out: ${reason}`);
			skipped.push({ index, kind: item.kind, reason });
		}
	}
	return { disks, skipped };
}

/** Build the network device of a spec; `tunnel` is the spec's `tailscale` (or a worker's RemoteTunnel), built by the caller. */
export function buildNet(spec         , registry                            , ctx                              , tunnel            )                       {
	checkVersion(spec, "net");
	const make = registry?.backends[spec.backend.kind]                                                                     ;
	try {
		if (!make) throw new BootError("support", `network backend "${spec.backend.kind}" is not available on this platform`);
		if (spec.tailscale && !tunnel) throw new BootError("support", "net.tailscale: this platform cannot load the Tailscale client (Platform.tailscale)");
		const inner = make(spec.backend, { ...ctx, index: 0 });
		const routes = spec.backend.kind === "wisp" ? spec.backend.routes : undefined;
		const backend = routes && Object.keys(routes).length ? fetchRoutes(inner, routes, { log: ctx.log }) : inner;
		return new NetStack({ backend, tunnel, hostLoopback: spec.hostLoopback, mtu: spec.mtu, mac: spec.mac, log: ctx.log });
	} catch (e) {
		if (!spec.optional) throw e;
		ctx.log(`[host] network left out: ${(e         )?.message ?? e}`);
		return undefined;
	}
}

/**
 * The node of a `net.tailscale` spec, its module imported now by `load`
 * (Platform.tailscale: the entries' tailscale-load.ts; nothing else
 * imports the client), started, with its events going to `onEvent`. It
 * runs on the caller's thread in both modes (worker-host.ts bridges it to
 * the worker's NetStack).
 */
export async function startTailscale(load                                                                     , spec               ,
	onEvent                                           , log                       )                           {
	if (!load) throw new BootError("support", "net.tailscale: this platform cannot load the Tailscale client");
	let mod                                        ;
	try {
		mod = await load();
	} catch (e) {
		throw new BootError("download", `net.tailscale: loading the Tailscale client: ${(e         )?.message ?? e}`, { cause: e });
	}
	return mod.tailscaleFromSpec(spec, { onEvent, log });
}

/**
 * What can be read off a disk from another thread (a WorkerKernel's
 * disks): the BlockDevice's flags and flush count, and for a CowDisk its
 * overlay, store and counters.
 */
                            
	                                                                                                                
	              
	             
	             
	                  
	                                                                        
	                    
	                 
	                           
	                
	                                                                       
	                       
	                                                   
	                  
	                                                                                                           
	                      
	               
	                 
	                  
	                                                                                                     
	                
	                                                                                                                     
	                   
	                   
	                                                                                           
	                         
	                                                                                                                          
	                 
	                     
	                     
 

/** A snapshot of disk `d` (structured-cloneable). */
export function diskState(d             , index        , kind        )            {
	const s            = {
		index, kind, size: d.size, readOnly: !!d.readOnly || !!((d.flags ?? 0) & F_RO),
		persistent: !!d.persistent, flushSeq: d.flushSeq ?? 0, saving: !!d.saving,
	};
	if (d instanceof OpfsDisk) {
		// overlayBlocks and storedBlocks: the bytes the files hold, in blocks (zeros inside them counted too).
		s.storedBytes = d.storedBytes;
		s.overlayBlocks = s.storedBlocks = Math.ceil(d.storedBytes / 4096);
		s.extents = d.extents;
		s.store = d.name;
		s.seeded = d.seeded;
		s.identity = d.identity;
		s.detached = d.detached;
		s.backend = "opfs";
		if (d.notice) s.notice = d.notice;
		s.opfs = { ...d.stats };
	}
	if (d instanceof CowDisk) {
		s.overlayBlocks = d.overlayBlocks;
		s.memBytes = d.memBytes;
		if (d.store) {
			s.storedBlocks = d.stored.size;
			s.store = d.store.name;
			s.seeded = d.seeded;
			s.identity = d.identity;
			s.detached = !d.persistent;
			s.backend = "idb";
		}
		if (d.notice) s.notice = d.notice;
		s.cow = { ...d.stats };
	}
	return s;
}
