// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The CLI's camera (--camera): the synthetic source of core/camera.ts (a
// test pattern with a frame counter), with each stream logged; with
// --camera=h264 it also offers H.264 (core/camera-h264.ts H264Pattern: a
// stream made without an encoder, which Node does not have).
import { patternSource, type CameraFormat, type CameraSource, type CameraStats } from "../core/camera.ts";

/**
 * --camera: a synthetic camera (scrolling colour bars and a frame counter);
 * "h264" also H.264; without it, no camera. Logs each start and stop;
 * close() prints the stats it is given (--stats).
 */
export function cliCamera(mode: boolean | "h264", log: (msg: string) => void): {
	option: false | CameraSource;
	close: (stats?: CameraStats) => void;
} {
	if (!mode) return { option: false, close: () => {} };
	const src = patternSource(undefined, { h264: mode === "h264" });
	const describe = (f: CameraFormat) => `${f.pixelFormat} ${f.width}x${f.height} at ${f.fps} fps${f.bitrate ? `, ${f.bitrate} bit/s, a key frame every ${f.keyInterval} frames` : ""}`;
	return {
		option: {
			...src,
			onStream: (f, chunks) => {
				log(f ? `[host] camera: ${describe(f)}` : "[host] camera: stopped");
				src.onStream?.(f, chunks);
			},
			onControls: (f) => {
				log(`[host] camera: controls: ${describe(f)}`);
				src.onControls?.(f);
			},
		},
		close: (stats) => {
			if (!stats) return;
			const c = stats.chunks;
			log(`[host] camera: ${stats.starts} starts, ${stats.stops} stops, ${stats.frames} frames, ${stats.blackFrames} of them black${c ? `; H.264: ${c.delivered} chunks delivered, ${c.dropped} dropped` : ""}`);
		},
	};
}
