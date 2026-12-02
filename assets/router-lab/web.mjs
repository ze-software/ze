// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// unkernel for browsers: the universal SDK plus HTTP disks with an
// IndexedDB overlay, Web Audio output, memory sizing for the device, and
// the bundled kernel fetched (and compiled while it downloads) from next to
// this module.
// Distro images are not downloaded here (GitHub release assets cannot be
// fetched cross-origin): host alpine.erofs (from a release, with its
// distros.json) yourself and pass its URL, read lazily with Range requests.
//
//   import { createKernel, wispBackend } from "unkernel";
//   const vm = await createKernel({ distro: "/distros/alpine.erofs",
//     net: wispBackend("wss://wisp.example/"), onProgress: (p) => console.log(p) });
//   vm.onOutput((b) => term.write(b));
//   term.onData((d) => vm.write(d));
//
// Needs JSPI (WebAssembly.Suspending/promising); checkSupport() tells.
// `gl: true` gives the guest GL through WebGL2 (virgl.mjs, loaded only then).

import { createKernelOn,                                                                                     } from "./core/instance.mjs";
                                                          
import { webPlatform } from "./web/platform.mjs";

export * from "./core/index.mjs";
export { DATA_DISK_FENCE, DATA_DISK_NAME, DATA_DISK_VERSION, DataDiskSpaceError, IdbStore, clearMovedDataDisk, dataDiskInfo, dataDiskStore, fenceDataDisk, importDataDisk, migrateDataDisk, openDataDisk, openDistroDisk, openHttpDisk, resetDataDisk, resetHttpDisk } from "./web/disk.mjs";
                                                                                                                                                                                                  
export { OpfsUnavailableError, opfsAvailable, opfsBlocker, opfsDiskBlocker } from "./web/opfs.mjs";
export { DEFAULT_MEMORY_FALLBACK_MIB, autoMemoryMiB, isMobile } from "./web/memory.mjs";
export { createAudioOut } from "./web/audio.mjs";
                                                                                              
export { createAudioIn } from "./web/audio-in.mjs";
                                                                                             
export { createCamera } from "./web/camera.mjs";
                                                                                         
                                                                                
export { requestUserMedia, stopUserMedia } from "./web/user-media.mjs";
                                                           
export { webCpuBlocker } from "./web/cpu.mjs";
export { serveWasiPrograms } from "./web/wasi.mjs";
export { WebSerialBackend, serialPortLabel, webSerial, webSerialBackend, webSerialBlocker } from "./web/serial.mjs";
                                                                                         
export { WEB_BLUETOOTH_BLOCKLIST, WEB_BLUETOOTH_SERVICES, WebBluetoothCentral, gattErrorFromDom, webBluetooth, webBluetoothAvailable, webBluetoothBlocker } from "./web/bluetooth.mjs";
                                                                                                       
export { WebUsbBackend, openWebUsbByKey, usbDeviceLabel, webUsb, webUsbBackend, webUsbBlocker, webUsbKey } from "./web/usb.mjs";
                                                         

/**
 * The bundled kernel: vmlinux32.wasm with the base initramfs, its command
 * line, the data disk template and the patch to the SMP kernel in custom
 * sections, next to this module (bundlers that understand
 * `new URL(..., import.meta.url)` emit it as an asset).
 */
export const bundledKernelUrl      = new URL("./unkernel.wasm", import.meta.url);

/**
 * The guest GL renderer (createKernel({ gl: true })): virglrenderer compiled
 * to wasm, an emscripten module next to this module. Imported only when
 * `gl` asks for it.
 */
export const bundledGlUrl      = new URL("./virgl.mjs", import.meta.url);

/**
 * The GL renderer's wasm (virgl.wasm), next to this module. Named here, not
 * only by virgl.mjs, so that bundlers emit it too (they copy virgl.mjs as an
 * asset and do not look inside it); the SDK hands it to the module.
 */
export const bundledGlWasmUrl      = new URL("./virgl.wasm", import.meta.url);

/**
 * The guest Vulkan renderer's SPIR-V to WGSL translator
 * (createKernel({ vk: true })), next to this module. Fetched only at the
 * guest's first Vulkan instance.
 */
export const bundledVkShaderUrl      = new URL("./kwvk-naga.wasm", import.meta.url);

const platform = webPlatform(bundledKernelUrl, { module: bundledGlUrl, wasm: bundledGlWasmUrl }, {
	shaderWasm: bundledVkShaderUrl,
	load: async () => {
		const [host, shader] = await Promise.all([import("./core/vk-host.mjs"), import("./core/vk-shader.mjs")]);
		return { VkRenderer: host.VkRenderer, loadVkShader: shader.loadVkShader                                      };
	},
});

/**
 * Load, compile and boot a kernel (default: the bundled one, which boots
 * `distro`, or without one the base shell) and return the running
 * instance. Rejects with a BootError if it cannot start.
 * Memory defaults to autoMemoryMiB() with DEFAULT_MEMORY_FALLBACK_MIB. With
 * `worker: true` the kernel is loaded, compiled and run in a Web Worker and
 * the result is a WorkerKernel (experimental; disks and the network as
 * specs, see WorkerOption).
 */
                                                                                                  
                                                                                                       
                                                                                               
export function createKernel(opts                                     = {})                        {
	return createKernelOn(platform, opts);
}
