// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The universal part of the SDK, re-exported by both entries (node.ts, web.ts).

export { IRQ_SYNC, Kernel, bundledBoot, moduleIsMemory64 } from "./kernel.mjs";
                                                                                                                      
export { HOLD_CLOCK_LAG_MS, SNAPSHOT_COMMIT_TIMEOUT_MS, SnapshotCommitError, decodeSnapshot, encodeSnapshot, snapshotCpuMismatch, snapshotDeviceMismatch, snapshotDiskMismatch } from "./snapshot.mjs";
                                                                                                                        
export { BaseDisk, CowDisk, F_DISCARD, F_FLUSH, F_RO, F_WRITE_ZEROES, FlushTracker, HttpBase, readDistroHeader, SparseBase, ZERO_BLOCK, ZeroBase } from "./block.mjs";
                                                                                                                                                                                                           
export { DiskInUseError, OPFS_EXTENT, OpfsDisk } from "./opfs-disk.mjs";
                                                                                                                        
export { KWSPARSE_MAGIC, decodeKwsparse, encodeKwsparse, gunzipIfNeeded, gzipBlob, isZeroBlock, kwsparseHeader, readKwsparse } from "./kwsparse.mjs";
                                                   
export { NetStack, ip4, ip4str } from "./net.mjs";
                                                                                                                                        
export { RemoteTunnel, TUNNEL_MTU } from "./net-tunnel.mjs";
                                                                       
// Tailscale: types only here; the client is imported on demand (its own chunk).
export { createTailscaleClient, loadTailscale } from "./tailscale-load.mjs";
                                                                                                                                                                                                                                                                                       
export { wispBackend } from "./net-wisp.mjs";
                                                                     
export { fetchRoutes } from "./net-fetch.mjs";
                                                                                         
export { ANSI, ConsoleRouter, IMPORTANT, KSTAMP } from "./console.mjs";
                                                                         
export { checkJspi, checkSupport } from "./support.mjs";
                                                  
export { BootError, download, loadBytes, loadKernelModule } from "./load.mjs";
                                                                                                         
export { JitHost, jitSimd } from "./jit.mjs";
export { DEFAULT_DISPLAY_SIZE, DisplayHost, FOURCC_XRGB8888, frameToPpm, xrgbToRgba } from "./display.mjs";
                                                                                                                            
export { ABS_MAX, ABS_X, ABS_Y, BTN_LEFT, BTN_MIDDLE, BTN_RIGHT, DOM_CODE_TO_LINUX, EV_ABS, EV_KEY, EV_REL, EV_SYN, INPUT_KEYBOARD, INPUT_MOUSE, INPUT_TABLET, InputHost, REL_WHEEL, REL_X, REL_Y, domButtonToLinux, domCodeToLinux } from "./input.mjs";
                                                                                  
export { SOUND_FORMAT_S16_LE, SOUND_FORMAT_U8, SoundHost, convertPcm, floatToPcm, pcmToFloat32, wavHeader } from "./sound.mjs";
                                                                                                                                                                                  
export { CAPTURE_MAX_S, CAPTURE_TARGET_S, SoundInQueue, SoundInRingReader, SoundInRingWriter, createSoundInRing } from "./sound-in-ring.mjs";
export { SoundRingReader, SoundRingWriter, createSoundRing } from "./sound-ring.mjs";
export { CAMERA_MAX_FRAME_BYTES, CameraFrameStore, CameraFramesReader, CameraFramesWriter, CameraHost, cameraInitBits, createCameraFrames, patternSource } from "./camera.mjs";
                                                                                                                                                                                                                          
export { CAMERA_CODECS, CAMERA_FOURCC_H264, CAMERA_FOURCC_I420, CAMERA_FOURCC_NV12, CAMERA_FOURCC_YUYV, blackFrame, cameraCompressed, cameraFourcc, cameraFrameBytes, cameraPixelFormat, rgbaToI420, rgbaToNv12, rgbaToYuyv, testPattern, yuv420To } from "./camera-pixels.mjs";
                                                                                                          
export { CHUNK_CLOCK, CHUNK_QUEUE_BYTES, CHUNK_QUEUE_MAX, CameraChunkQueue, ChunkGate, ChunkRingReader, ChunkRingWriter, createChunkRing } from "./camera-chunks.mjs";
                                                                 
export { H264Pattern, H264_PROFILES, avccToAnnexB, h264Codec, h264Level, nalTypes, nalUnits, parameterSets, withParameterSets } from "./camera-h264.mjs";
                                                                        
                                                       
                                                                     
export { PROFILE_ANON, PROFILE_UNKNOWN, formatProfile, symbolizeProfile } from "./profile.mjs";
                                                                                                                                                                                                                             
export { KernelInstance } from "./instance.mjs";
                                                                                                                               
export { VSOCK_GUEST_CID, VSOCK_HEADER_SIZE, VSOCK_HOST_CID, VsockDevice, VsockError, VsockHost, decodeVsockHeader, encodeVsockPacket } from "./vsock.mjs";
                                                                                                                                                         
export { PtyError, TTY_DETACH_TIMEOUT, TTY_FEATURE_CONNECT, TTY_FEATURE_DETACH, TTY_FEATURE_PIPES, TTY_FEATURE_USER, TTY_PORT, TTY_SIGNALS, TTY_VERSION, TtyFrameParser, attachPty, connectGuest, encodeTtyAttach, encodeTtyFrame, encodeTtyOpen, encodeTtyResize, execSubprocess, spawnPty, spawnSubprocess } from "./tty.mjs";
                                                                                                                                                                                                                         
export { HTTP_MAX_HEADER_BYTES, fetchOver } from "./http.mjs";
                                                          
export { FS_DEFAULT_OWNER, FsError } from "./fs.mjs";
                                                                                                            
export { MemoryFs } from "./memfs.mjs";
                                                                     
export { MountError } from "./mounts.mjs";
                                                                                                                      
export { CMD_PORT, CommandError } from "./commands.mjs";
export { GL_FORWARDER, GL_PORT, GlHost } from "./gl.mjs";
                                                                                           
export { VK_PORT, VkHost } from "./vk.mjs";
                                                                                                                        
export { VA_PORT, VaHost } from "./va.mjs";
                                                                                      
export { Deframer, MUX, StreamHost, frame } from "./gl-stream.mjs";
                                                                     
                                                                                                                          
export { SHM_PAGE_SIZE, ShmClient, ShmDevice, ShmError, ShmInPlace, ShmShareServer, inlineShm } from "./shm.mjs";
                                                                                                                                                                                         
export { FakeSerialBackend, IRQ_SERIAL, SERIAL_MAX_PORTS, SerialDevice, SerialHost, decodeSerialConfig, encodeSerialConfig } from "./serial.mjs";
                                                                                                                                                                                                                                                                                       
export { BT_RX_WINDOW, BT_TX_WINDOW, BluetoothDevice, BluetoothHost, H4Framer, H4StreamController, IRQ_BT, h4Length } from "./bluetooth.mjs";
                                                                                                                                                                                                                                                           
export { ATT_MTU, SCAN_REPEAT_MS, VirtualLeController, advertisingData, randomControllerAddress } from "./bluetooth-le.mjs";
                                                                                             
export { FAKE_LOOPBACK_CHAR, FAKE_LOOPBACK_SERVICE, FakeGattCentral, GATT_PROP_BROADCAST, GATT_PROP_EXTENDED, GATT_PROP_INDICATE, GATT_PROP_NOTIFY, GATT_PROP_READ, GATT_PROP_SIGNED_WRITE, GATT_PROP_WRITE, GATT_PROP_WRITE_NO_RESPONSE, GattError, canonicalUuid, deviceAddress, fakeDemoPeripheral, formatAddress, parseAddress, shortUuid } from "./bluetooth-gatt.mjs";
                                                                                                                                                                                                                                                            
export { IRQ_USB, USB_DEFAULT_PORTS, USB_MAX_PORTS, USB_PROTECTED_CLASSES, UsbDevice, UsbHost, deriveSpeed, filterConfig, parseConfig } from "./usb.mjs";
                                                                                                                                                                                                                                                                                                                    
export { FakeUsbBackend } from "./usb-fake.mjs";
                                                                 
export { WorkerKernel } from "./worker-host.mjs";
                                                            
export { sharedMemoryAvailable } from "./worker-shared.mjs";
                                                          
export { WASI_EXEC_PORT } from "./wasi-exec.mjs";
                                                                                     
export { DistroDisk, probeDistro } from "./distro.mjs";
                                                                                           
export { DEVICE_SPEC_VERSION, isDiskSpec, isNetSpec } from "./devices.mjs";
                                                                                                                                                       
