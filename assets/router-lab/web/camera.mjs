// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The guest's camera in a browser: a CameraSource (core/camera.ts) that
// gives the user's camera to kwcam (/dev/video0). createKernel({ camera: createCamera() })
//
// - Nothing is asked for until a guest program starts streaming: the
//   stream's start calls getUserMedia (user-media.ts) with the stream's
//   size and rate as ideal constraints, which is when the browser shows its
//   permission prompt. Until it is granted (and after a refusal, without
//   media devices, or once the track ends) the guest gets black frames,
//   which the kernel fills where the source has none, at its rate. The
//   tracks are stopped when the guest stops streaming (STREAMOFF, or it
//   closed the device), so the browser's camera indicator goes off. A
//   refusal is asked again at the next start, or at retry() (from a click:
//   a page's Allow button) while the guest streams.
// - Frames: with MediaStreamTrackProcessor (Chromium) the track's
//   VideoFrames are read as they come; otherwise a <video> element plays
//   the stream and each new frame (requestVideoFrameCallback, else a timer
//   at the stream's rate) is taken from it, as a VideoFrame where WebCodecs
//   exists. At most one frame per frame interval of the guest's stream is
//   converted, into the stream's format and size (camera-pixels.ts): a
//   4:2:0 frame (NV12, I420: what camera tracks give) of the stream's size
//   is copied out with VideoFrame.copyTo(), straight into the stream's
//   layout where it is the stream's format (I420 or NV12), else repacked
//   (NV12's chroma split for I420, or to YUYV); anything else (another
//   size, RGB, a <video> without WebCodecs) is drawn into a canvas of the
//   stream's size, cropped to its aspect ratio from the centre, and
//   converted from RGBA. read() copies the newest converted frame.
// - currentFrame() is the newest VideoFrame itself (null without
//   WebCodecs): it belongs to the camera and is closed when the next one
//   comes, so clone() it to keep it. lastFrame() (CameraSource) is the
//   VideoFrame whose planes the last read() copied, where they were copied
//   plane for plane (a 4:2:0 frame of the stream's size), for the VA-API
//   encoder's camera path (core/camera.ts CameraFrameStore): the camera
//   keeps a clone of the converted frame for that only once lastFrame() was
//   asked for (one more frame held while a consumer takes them).
// - H.264 (kwcam's compressed format, camera-encoder.ts): created, the
//   camera probes the browser's H.264 encoder at kwcam's sizes (prepare(),
//   which the SDK awaits before the kernel boots) and, where it takes them
//   all, says it makes H.264 (`compressed`), so the guest is offered it. A
//   guest stream of H.264 gets a CameraEncoder: the track's VideoFrames go
//   to it as they come, from either path (MediaStreamTrackProcessor or
//   the <video> element's frames), with no pixel copy; one of another size
//   is drawn into the stream's size first, cropped from the centre. Until
//   the camera runs it encodes black frames at the stream's rate, tagged
//   with the colour space of the camera's frames as last seen (in any
//   stream, or `colorSpace`; `onColorSpace` hears a new one, for a page to
//   keep it across loads), so the stream's VUI stays the same when the
//   camera starts.
                                                                                     
import { camera420, camera420Layout, cameraCompressed, rgbaTo, yuv420To,                                                            } from "../core/camera-pixels.mjs";
import { CameraEncoder, colourOf, probeH264,                                                                                                } from "./camera-encoder.mjs";
import { requestUserMedia, stopUserMedia } from "./user-media.mjs";

/**
 * What a Camera does:
 * - "idle": no program streams, or the camera was released;
 * - "asking": waiting for the user to allow the camera;
 * - "running": the guest gets the camera's frames;
 * - "denied": the user or a policy refused (black frames; asked again at the next start);
 * - "unavailable": no camera, no media devices here, or the track ended;
 * - "closed": after close().
 */
                                                                                              

                                
	                            
	                                                                                                    
	                                    
	                                                 
	                                        
	                                                                                          
	               
	                                                                                                                                         
	                                 
	                                                                        
	                                         
	                                                                                                   
	                         
 

                                
	                                                                                                             
	                                   
	                                               
	                   
	                    
	                                                                                            
	                  
	               
	                                                                                                            
	              
	                                                                                     
	                                
	                             
	                                                                                                
	               
 

/** A camera source for one kernel at a time; pass it to the next one, or close() it. */
                                              
	                            
	                       
	   
	                                                                   
	                                                                         
	                                                                          
	   
	              
	                                                                                   
	                                  
	                                          
	                       
 

/** Chromium's MediaStreamTrackProcessor, which lib.dom does not have. */
                                                                                                          

                                                                             

/** A CameraSource that gives the user's camera to the guest (see the top of this file). */
export function createCamera(opts                = {})         {
	const log = opts.log ?? (() => {});
	let state              = "idle", told              = "idle";
	/** The guest's stream, or null. */
	let want                      = null;
	let stream                     = null;
	let mode                               = null;
	/** Bumped by every release: a pipeline that finds it changed stops. */
	let epoch = 0;
	let asking = false, refused = false, closed = false;
	/** The newest converted frame, for which format, and a spare buffer to convert into. */
	let latest                    = null, latestKey = "", spare                    = null;
	let current                    = null;
	/** the frame `latest` was copied from plane for plane (kept only once lastFrame() was asked for), and the one the last read() gave */
	let latestFrame                    = null, readFrame                    = null, wantFrames = false;
	let busy = false, lastAt = 0;
	let canvas                                             = null, ctx                  = null;
	let planar                    = null;
	let video                          = null, timer                                            ;
	const stats                = { mode: null, trackWidth: 0, trackHeight: 0, converted: 0, scaled: 0, h264: false, colorSpace: opts.colorSpace ? { ...opts.colorSpace } : null, device: "" };
	/** A camera frame's colour space: kept for the next H.264 stream's black frames. */
	const learn = (c                     )       => {
		const k = stats.colorSpace;
		if (!c || (k && k.primaries === c.primaries && k.transfer === c.transfer && k.matrix === c.matrix && k.fullRange === c.fullRange)) return;
		stats.colorSpace = { ...c };
		try { opts.onColorSpace?.({ ...c }); } catch (e) { log(`[camera] onColorSpace failed: ${e}`); }
	};
	/** H.264: the probe's configurations per size, and the running stream's encoder */
	const wc                           = opts.webCodecs ?? ((globalThis                              ).VideoEncoder ? (globalThis                           ) : undefined);
	let ladders                     = null;
	let encoder                       = null;
	const probe                = opts.h264 === false || !wc ? Promise.resolve() : probeH264(wc).then((l) => {
		ladders = l;
		stats.h264 = !!l;
		log(l ? `[camera] H.264 offered (${[...l.values()][0] .map((r) => `${r.profile.name} ${r.acc}`).join(", ")} at 640x480)` : "[camera] the browser's encoder does not make H.264 at every size: not offered");
	}, (e) => log(`[camera] H.264 probe failed: ${(e         )?.message ?? e}`));

	const keyOf = (f              ) => `${f.pixelFormat} ${f.width}x${f.height}`;
	const set = (next             )       => {
		if (state === "closed" || next === state) return;
		state = next;
		queueMicrotask(() => {
			if (told === state) return;
			told = state;
			try { opts.onChange?.(state); } catch (e) { log(`[camera] onChange failed: ${e}`); }
		});
	};

	const release = ()       => {
		epoch++;
		if (timer !== undefined) clearInterval(timer);
		timer = undefined;
		if (video) {
			video.pause();
			video.srcObject = null;
			video = null;
		}
		if (stream) log("[camera] camera released");
		if (encoder) stats.encoder = encoder.stats();
		encoder?.close();
		encoder = null;
		stopUserMedia(stream);
		stream = null;
		current?.close();
		current = null;
		latestFrame?.close();
		latestFrame = readFrame = null;
		wantFrames = false;
		latest = spare = null;
		latestKey = "";
		asking = refused = busy = false;
		set("idle");
	};

	const context2d = (w        , h        )           => {
		if (!canvas) {
			canvas = typeof OffscreenCanvas === "function" ? new OffscreenCanvas(w, h) : document.createElement("canvas");
			ctx = canvas.getContext("2d", { willReadFrequently: true })                   ;
			if (!ctx) throw new Error("no 2D canvas here");
		}
		if (canvas.width !== w || canvas.height !== h) {
			canvas.width = w;
			canvas.height = h;
		}
		return ctx ;
	};

	/** Draw `src` (sw x sh) into a canvas of w x h, cropped from the centre to its aspect ratio. */
	const drawFit = (src                   , sw        , sh        , w        , h        )           => {
		const c = context2d(w, h);
		const scale = Math.max(w / sw, h / sh);
		const cw = w / scale, ch = h / scale;
		c.drawImage(src, (sw - cw) / 2, (sh - ch) / 2, cw, ch, 0, 0, w, h);
		return c;
	};

	/** Draw `src` (sw x sh) into the stream's size, cropped from the centre to its aspect ratio, and convert. */
	const drawConvert = (src                   , sw        , sh        , f              , out            )       => {
		const c = drawFit(src, sw, sh, f.width, f.height);
		const px = c.getImageData(0, 0, f.width, f.height).data;
		rgbaTo(f.pixelFormat                     , px, f.width, f.height, out);
		stats.scaled++;
	};

	/** H.264: a camera frame of another size as a new frame of the stream's (the encoder closes it). */
	const fitFrame = (frame          , w        , h        , timestamp        )                  => {
		drawFit(frame                                , frame.displayWidth, frame.displayHeight, w, h);
		stats.scaled++;
		return new wc .VideoFrame(canvas, { timestamp });
	};

	/** H.264: a camera frame to the running stream's encoder (it stays the camera's). */
	const encodeFrame = (frame            )       => {
		const enc = encoder;
		if (!enc) return;
		enc.live(true);
		enc.frame(frame);
		stats.converted++;
		if (state !== "running") {
			set("running");
			log(`[camera] the guest gets the camera: ${stats.trackWidth}x${stats.trackHeight} as H.264 ${want?.width}x${want?.height} at ${want?.fps} fps (${mode})`);
		}
	};

	/** Convert one frame for the guest's stream (at most one at a time, one per frame interval). */
	const take = async (frame                   , el                         , my        )                => {
		const f = want;
		const now = performance.now();
		if (!f || cameraCompressed(f.pixelFormat) || busy || now - lastAt < 1000 / f.fps / 2) return;
		busy = true;
		lastAt = now;
		let exact                    = null;
		try {
			const out = spare && spare.length === f.bytes ? spare : new Uint8Array(f.bytes);
			const fmt = frame?.format;
			const vr = frame?.visibleRect;
			if (frame && vr && (fmt === "NV12" || fmt === "I420") && vr.width === f.width && vr.height === f.height) {
				// (cloned first: the frame is the camera's, closed when the next one comes)
				if (wantFrames && f.pixelFormat === "NV12") try { exact = frame.clone(); } catch {}
				if (fmt === f.pixelFormat && camera420(fmt)) {
					// the stream's own format: the planes straight into the guest's layout, no repack
					await frame.copyTo(out, { rect: vr, layout: camera420Layout(fmt, f.width, f.height) });
				} else {
					const size = frame.allocationSize({ rect: vr });
					if (!planar || planar.length < size) planar = new Uint8Array(size);
					const layout = await frame.copyTo(planar, { rect: vr })                 ;
					yuv420To(planar, layout, fmt, f.width, f.height, f.pixelFormat                     , out);
				}
			} else if (frame) {
				drawConvert(frame, frame.displayWidth, frame.displayHeight, f, out);
			} else if (el) {
				drawConvert(el, el.videoWidth, el.videoHeight, f, out);
			} else return;
			if (my !== epoch || want !== f) return;
			spare = latest && latest.length === f.bytes ? latest : null;
			latest = out;
			latestKey = keyOf(f);
			latestFrame?.close();
			latestFrame = exact;
			exact = null;
			stats.converted++;
			if (state !== "running") {
				set("running");
				log(`[camera] the guest gets the camera: ${stats.trackWidth}x${stats.trackHeight} as ${keyOf(f)} at ${f.fps} fps (${mode})`);
			}
		} catch (e) {
			log(`[camera] a frame failed: ${(e         )?.message ?? e}`);
		} finally {
			exact?.close();
			busy = false;
		}
	};

	/** The newest VideoFrame (the seam for consumers without a copy). */
	const keep = (frame            )       => {
		current?.close();
		current = frame;
		stats.trackWidth = frame.displayWidth;
		stats.trackHeight = frame.displayHeight;
		learn(colourOf(frame));
	};

	const runProcessor = async (track                  , my        )                => {
		const P = (globalThis                                                  ).MediaStreamTrackProcessor ;
		const reader = new P({ track }).readable.getReader();
		try {
			while (my === epoch && !closed) {
				const { value, done } = await reader.read();
				if (done || !value) break;
				if (my !== epoch) {
					value.close();
					break;
				}
				keep(value);
				if (encoder) encodeFrame(value);
				else await take(value, null, my);
			}
		} finally {
			reader.cancel().catch(() => {});
		}
	};

	const runVideo = async (s             , my        )                => {
		const v = document.createElement("video");
		v.muted = true;
		v.playsInline = true;
		v.srcObject = s;
		video = v;
		await v.play();
		const VF = (globalThis                                      ).VideoFrame;
		const step = ()       => {
			if (my !== epoch || !v.videoWidth) return;
			stats.trackWidth = v.videoWidth;
			stats.trackHeight = v.videoHeight;
			let frame                    = null;
			try { if (VF) frame = new VF(v, { timestamp: Math.round(performance.now() * 1000) }); } catch {}
			if (frame) keep(frame);
			if (encoder) {
				if (frame) encodeFrame(frame);
			} else void take(frame, frame ? null : v, my);
		};
		const rvfc = (v                                                                                 ).requestVideoFrameCallback;
		if (rvfc) {
			const loop = ()       => {
				if (my !== epoch) return;
				step();
				rvfc.call(v, loop);
			};
			rvfc.call(v, loop);
		} else {
			timer = setInterval(step, 1000 / (want?.fps ?? 30));
		}
	};

	/** The guest streams `f`: ask for the camera, or go on with the one there is (the conversion follows `want`). */
	const start = (f              )       => {
		if (closed || refused || stream || asking) return;
		asking = true;
		set("asking");
		const my = ++epoch;
		log(`[camera] a guest program streams ${keyOf(f)} at ${f.fps} fps: asking for the camera`);
		const constraints                        = {
			width: { ideal: f.width }, height: { ideal: f.height }, frameRate: { ideal: f.fps },
			...opts.constraints,
		};
		void requestUserMedia({ video: constraints, audio: false }, "camera").then(async (r) => {
			asking = false;
			if (my !== epoch || closed || !want) {
				if ("stream" in r) stopUserMedia(r.stream);
				return;
			}
			if (!("stream" in r)) {
				log(`[camera] ${r.message}; the guest gets black frames`);
				if (r.error === "denied") {
					refused = true;
					set("denied");
				} else set("unavailable");
				return;
			}
			stream = r.stream;
			const track = r.stream.getVideoTracks()[0];
			if (!track) {
				log("[camera] the stream has no video track; the guest gets black frames");
				set("unavailable");
				return;
			}
			track.addEventListener("ended", () => {
				if (my !== epoch) return;
				log("[camera] the camera's track ended; the guest gets black frames");
				latest = null;
				encoder?.live(false);
				set("unavailable");
			});
			const s = track.getSettings();
			stats.trackWidth = s.width ?? 0;
			stats.trackHeight = s.height ?? 0;
			const hasProcessor = typeof (globalThis                                           ).MediaStreamTrackProcessor === "function";
			mode = stats.mode = hasProcessor ? "processor" : "video";
			log(`[camera] the camera runs at ${s.width}x${s.height}, ${s.frameRate} fps; frames through ${hasProcessor ? "MediaStreamTrackProcessor" : "a video element"}`);
			try {
				await (hasProcessor ? runProcessor(track, my) : runVideo(r.stream, my));
			} catch (e) {
				if (my === epoch) {
					log(`[camera] ${(e         )?.message ?? e}; the guest gets black frames`);
					set("unavailable");
				}
			}
		});
	};

	return {
		get compressed()                         {
			return ladders ? ["H264"] : [];
		},
		prepare: () => probe,
		onStream(f                     , chunks                  )       {
			if (closed) return;
			if (encoder) stats.encoder = encoder.stats();
			encoder?.close();
			encoder = null;
			if (!f) {
				want = null;
				release();
				return;
			}
			want = { ...f };
			lastAt = 0;
			if (cameraCompressed(f.pixelFormat)) {
				const ladder = ladders?.get(`${f.width}x${f.height}`);
				if (!chunks || !wc || !ladder?.length) log(`[camera] an H.264 stream of ${f.width}x${f.height} without an encoder for it: the guest gets nothing`);
				else encoder = new CameraEncoder(want, chunks, { wc, ladder, log, fit: fitFrame, colorSpace: stats.colorSpace, onColorSpace: learn });
				// the camera, if it runs already, goes on into the encoder
				if (encoder && stream && state === "running") encoder.live(true);
			}
			start(want);
		},
		keyFrame()       {
			encoder?.keyFrame();
		},
		onControls(f              )       {
			if (want && f.bitrate) want.bitrate = f.bitrate;
			if (want && f.keyInterval) want.keyInterval = f.keyInterval;
			encoder?.controls(f);
		},
		read(out            , f              )          {
			if (cameraCompressed(f.pixelFormat)) return false;
			if (!latest || latestKey !== keyOf(f) || latest.length !== out.length) return false;
			out.set(latest);
			readFrame = latestFrame;
			return true;
		},
		lastFrame()                    {
			wantFrames = true;
			return readFrame && readFrame === latestFrame ? readFrame : null;
		},
		currentFrame: () => current,
		get state() { return state; },
		stats: () => ({ ...stats, colorSpace: stats.colorSpace && { ...stats.colorSpace }, ...(encoder ? { encoder: encoder.stats() } : {}), device: stream?.getVideoTracks()[0]?.label ?? "" }),
		retry()       {
			if (closed || !want || stream || asking || (state !== "denied" && state !== "unavailable")) return;
			refused = false;
			start(want);
		},
		async close()                {
			if (closed) return;
			want = null;
			release();
			closed = true;
			set("closed");
			state = "closed";
		},
	};
}
