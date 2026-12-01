// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// H.264 for the guest's camera (kwcam's compressed format, camera.ts):
// the levels and codec strings an encoder is configured with, Annex B NAL
// helpers, and a synthetic stream. Universal.
//
// - h264Level() / h264Codec(): the lowest level whose limits (frame size,
//   macroblocks a second, bitrate) take a stream, and the WebCodecs codec
//   string ("avc1.PPCCLL") for a profile at it.
// - nalTypes() lists an Annex B chunk's NAL unit types; withParameterSets()
//   puts the SPS and PPS a key frame needs in front of it where the encoder
//   left them out (from an earlier key frame, or from an avcC record), so a
//   copied stream always starts decodable.
// - H264Pattern: a valid Constrained Baseline stream (CAVLC, POC type 2, one
//   slice a picture, no B-frames, no deblocking) made frame by frame without
//   an encoder, for the CLI's --camera=h264 and tests: what a camera that
//   encodes gives, bit-exact and the same for the same frame number. Key
//   frames are SPS, PPS and an IDR of mid-grey macroblocks (Intra 16x16, DC
//   prediction, nothing coded) with I_PCM ones for the picture's marks; a
//   P frame skips every macroblock but those, which it codes as I_PCM again:
//   the frame number in black on white in the top left corner (as
//   camera-pixels.ts testPattern()) and a white block that moves one
//   macroblock a frame along the second macroblock row. The marks keep a
//   grey right column and bottom row, so the DC prediction of the grey
//   macroblocks beside them stays 128 exactly. Any size, cropped where it
//   is not a multiple of 16.

// ---- levels and codec strings ----

/** H.264 levels (A.3.1, Table A-1): level_idc, macroblocks a second, frame size in macroblocks, bitrate (kbit/s, Baseline and Main). */
const LEVELS: readonly (readonly [number, number, number, number])[] = [
	[10, 1485, 99, 64], [11, 3000, 396, 192], [12, 6000, 396, 384], [13, 11880, 396, 768],
	[20, 11880, 396, 2000], [21, 19800, 792, 4000], [22, 20250, 1620, 4000],
	[30, 40500, 1620, 10000], [31, 108000, 3600, 14000], [32, 216000, 5120, 20000],
	[40, 245760, 8192, 20000], [41, 245760, 8192, 50000], [42, 522240, 8704, 50000],
	[50, 589824, 22080, 135000], [51, 983040, 36864, 240000], [52, 2073600, 36864, 240000],
];

/** The lowest level_idc that takes width x height at fps and bitrate (bits a second); High's bitrate limits are 1.25 times. */
export function h264Level(width: number, height: number, fps: number, bitrate: number, high = false): number {
	const mbs = Math.ceil(width / 16) * Math.ceil(height / 16);
	const side = Math.max(Math.ceil(width / 16), Math.ceil(height / 16));
	for (const [idc, mbps, fs, br] of LEVELS) {
		if (mbs <= fs && side * side <= 8 * fs && mbs * fps <= mbps && bitrate <= br * (high ? 1250 : 1000)) return idc;
	}
	return 52;
}

/** H.264 profiles a camera encoder is asked for, in order: Constrained Baseline, Main, High (profile_idc and constraint flags). */
export const H264_PROFILES = [
	{ name: "constrained baseline", idc: 0x42, flags: 0xe0 },
	{ name: "main", idc: 0x4d, flags: 0x40 },
	{ name: "high", idc: 0x64, flags: 0x00 },
] as const;
export type H264Profile = (typeof H264_PROFILES)[number];

const hex2 = (n: number) => n.toString(16).toUpperCase().padStart(2, "0");

/** The codec string (RFC 6381 avc1.PPCCLL) for a profile at the level the stream needs. */
export function h264Codec(profile: H264Profile, width: number, height: number, fps: number, bitrate: number): string {
	return `avc1.${hex2(profile.idc)}${hex2(profile.flags)}${hex2(h264Level(width, height, fps, bitrate, profile.idc === 0x64))}`;
}

// ---- Annex B ----

/** The NAL units of an Annex B chunk: where each one's header byte is, and its type. */
export function nalUnits(b: Uint8Array): { at: number; type: number }[] {
	const out: { at: number; type: number }[] = [];
	for (let i = 0; i + 3 < b.length; i++) {
		if (b[i] !== 0 || b[i + 1] !== 0) continue;
		if (b[i + 2] === 1) {
			out.push({ at: i + 3, type: b[i + 3]! & 31 });
			i += 2;
		} else if (b[i + 2] === 0 && b[i + 3] === 1 && i + 4 < b.length) {
			out.push({ at: i + 4, type: b[i + 4]! & 31 });
			i += 3;
		}
	}
	return out;
}

export const nalTypes = (b: Uint8Array): number[] => nalUnits(b).map((n) => n.type);

const START = Uint8Array.of(0, 0, 0, 1);

function concat(parts: Uint8Array[]): Uint8Array {
	const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
	let o = 0;
	for (const p of parts) {
		out.set(p, o);
		o += p.length;
	}
	return out;
}

/** An avcC record's SPS and PPS (ISO/IEC 14496-15 AVCDecoderConfigurationRecord) as Annex B, or null when it is not one. */
export function avccToAnnexB(avcc: Uint8Array): Uint8Array | null {
	if (avcc.length < 7 || avcc[0] !== 1) return null;
	const parts: Uint8Array[] = [];
	let o = 5;
	for (let set = 0; set < 2; set++) {
		if (o >= avcc.length) return null;
		const n = set === 0 ? avcc[o]! & 31 : avcc[o]!;
		o++;
		for (let i = 0; i < n; i++) {
			if (o + 2 > avcc.length) return null;
			const len = (avcc[o]! << 8) | avcc[o + 1]!;
			o += 2;
			if (o + len > avcc.length) return null;
			parts.push(START, avcc.subarray(o, o + len));
			o += len;
		}
	}
	return parts.length ? concat(parts) : null;
}

/** The SPS and PPS NAL units of an Annex B chunk (with start codes), or null when it has not both. */
export function parameterSets(b: Uint8Array): Uint8Array | null {
	const units = nalUnits(b);
	const parts: Uint8Array[] = [];
	let sps = false, pps = false;
	for (let i = 0; i < units.length; i++) {
		const u = units[i]!;
		if (u.type !== 7 && u.type !== 8) continue;
		// up to the next start code (or the end)
		let end = i + 1 < units.length ? units[i + 1]!.at - 3 : b.length;
		if (end > u.at && b[end - 1] === 0 && i + 1 < units.length) end--;
		parts.push(START, b.subarray(u.at, end));
		if (u.type === 7) sps = true;
		else pps = true;
	}
	return sps && pps ? concat(parts) : null;
}

/**
 * A key frame's chunk with an SPS and a PPS: as it is when it has them,
 * else with `sets` (Annex B, from an earlier key frame or an avcC record)
 * in front, or null when there are none to add.
 */
export function withParameterSets(chunk: Uint8Array, sets: Uint8Array | null): Uint8Array | null {
	const t = nalTypes(chunk);
	if (t.includes(7) && t.includes(8)) return chunk;
	return sets ? concat([sets, chunk]) : null;
}

/**
 * Marks a Baseline SPS (profile_idc 66) in an Annex B chunk as Constrained
 * Baseline (constraint_set1_flag), in place; the number of SPS changed. Some
 * encoders (VideoToolbox behind WebCodecs) leave the flag clear in a stream
 * asked for as avc1.42E0xx, and VA-API decoders (ffmpeg's hwaccel) then
 * refuse it as plain Baseline. WebCodecs encoders use none of the tools the
 * flag rules out (FMO, ASO, redundant slices). The two bytes after the NAL
 * header are never emulation-prevention bytes (profile_idc is not 0), and
 * setting a bit cannot make a start code.
 */
export function constrainBaseline(b: Uint8Array): number {
	let n = 0;
	for (const u of nalUnits(b)) {
		if (u.type !== 7 || u.at + 2 >= b.length) continue;
		if (b[u.at + 1] !== 66 || b[u.at + 2]! & 0x40) continue;
		b[u.at + 2] = b[u.at + 2]! | 0x40;
		n++;
	}
	return n;
}

// ---- a synthetic stream ----

class Bits {
	#buf = new Uint8Array(4096);
	#len = 0;
	#cur = 0;
	#n = 0;

	#push(byte: number): void {
		if (this.#len === this.#buf.length) {
			const b = new Uint8Array(this.#buf.length * 2);
			b.set(this.#buf);
			this.#buf = b;
		}
		this.#buf[this.#len++] = byte;
	}

	u(n: number, v: number): void {
		for (let i = n - 1; i >= 0; i--) {
			this.#cur = (this.#cur << 1) | (Math.floor(v / 2 ** i) & 1);
			if (++this.#n === 8) {
				this.#push(this.#cur);
				this.#cur = this.#n = 0;
			}
		}
	}

	ue(v: number): void {
		const x = v + 1, len = Math.floor(Math.log2(x));
		this.u(len, 0);
		this.u(len + 1, x);
	}

	se(v: number): void {
		this.ue(v <= 0 ? -2 * v : 2 * v - 1);
	}

	get aligned(): boolean {
		return this.#n === 0;
	}

	/** zero bits up to the next byte (pcm_alignment_zero_bit) */
	align(): void {
		while (this.#n) this.u(1, 0);
	}

	bytes(b: ArrayLike<number>): void {
		for (let i = 0; i < b.length; i++) this.#push(b[i]!);
	}

	/** rbsp_trailing_bits, and the RBSP */
	trailing(): Uint8Array {
		this.u(1, 1);
		this.align();
		return this.#buf.slice(0, this.#len);
	}
}

/** A NAL unit with its start code, the RBSP escaped (emulation prevention). */
function nal(refIdc: number, type: number, rbsp: Uint8Array): Uint8Array {
	const out = new Uint8Array(5 + rbsp.length + (rbsp.length >> 1) + 1);
	out.set(START);
	out[4] = (refIdc << 5) | type;
	let o = 5, zeros = 0;
	for (const b of rbsp) {
		if (zeros >= 2 && b <= 3) {
			out[o++] = 3;
			zeros = 0;
		}
		out[o++] = b;
		zeros = b === 0 ? zeros + 1 : 0;
	}
	return out.slice(0, o);
}

// Digits 0-9, 3x5 (as camera-pixels.ts), one row of three bits per number (MSB left).
const DIGITS = [
	[7, 5, 5, 5, 7], [2, 6, 2, 2, 7], [7, 1, 7, 4, 7], [7, 1, 7, 1, 7], [5, 5, 7, 1, 1],
	[7, 4, 7, 1, 7], [7, 4, 7, 5, 7], [7, 1, 1, 1, 1], [7, 5, 7, 5, 7], [7, 5, 7, 1, 7],
];

const GREY = 128, BLACK = 16, WHITE = 235;
/** The counter's box: 4 x 2 macroblocks (64 x 32 pixels), up to 7 digits at scale 2. */
const BOX_W = 4, BOX_H = 2;
const LOG2_MAX_FRAME_NUM = 8;

export interface H264PatternOptions {
	width: number;
	height: number;
	/** Frames a second (the VUI's timing). */
	fps?: number;
	/** Frames from one key frame to the next (default: one a second). */
	keyInterval?: number;
}

/** The synthetic H.264 camera (see the top of this file). */
export class H264Pattern {
	readonly width: number;
	readonly height: number;
	readonly fps: number;
	keyInterval: number;
	readonly #mbw: number;
	readonly #mbh: number;
	readonly #level: number;
	#sinceKey = 0;
	#idr = 0;
	#wantKey = true;
	/** the moving block's macroblock column in the last picture (-1: none) */
	#block = -1;

	constructor(opts: H264PatternOptions) {
		this.width = Math.max(16, Math.floor(opts.width / 2) * 2);
		this.height = Math.max(16, Math.floor(opts.height / 2) * 2);
		this.fps = opts.fps && opts.fps > 0 ? opts.fps : 30;
		this.keyInterval = Math.max(1, Math.round(opts.keyInterval ?? this.fps));
		this.#mbw = Math.ceil(this.width / 16);
		this.#mbh = Math.ceil(this.height / 16);
		this.#level = h264Level(this.width, this.height, this.fps, 4_000_000);
	}

	/** The next frame is a key frame. */
	keyFrame(): void {
		this.#wantKey = true;
	}

	/** Frame `n` (its number in the picture): a key frame where one is due or asked for, else a P frame on the last one. */
	frame(n: number): { data: Uint8Array; key: boolean } {
		const key = this.#wantKey || this.#sinceKey >= this.keyInterval;
		this.#wantKey = false;
		if (key) this.#sinceKey = 0;
		const frameNum = this.#sinceKey % (1 << LOG2_MAX_FRAME_NUM);
		this.#sinceKey++;
		const data = key ? this.#keyFrame(n) : this.#pFrame(n, frameNum);
		return { data, key };
	}

	#sps(): Uint8Array {
		const b = new Bits();
		b.u(8, 66); // profile_idc: Baseline
		b.u(8, 0xe0); // constraint_set0, 1 (Constrained Baseline) and 2
		b.u(8, this.#level);
		b.ue(0); // seq_parameter_set_id
		b.ue(LOG2_MAX_FRAME_NUM - 4);
		b.ue(2); // pic_order_cnt_type: output order is decode order
		b.ue(1); // max_num_ref_frames
		b.u(1, 0); // gaps_in_frame_num_value_allowed_flag
		b.ue(this.#mbw - 1);
		b.ue(this.#mbh - 1);
		b.u(1, 1); // frame_mbs_only_flag
		b.u(1, 1); // direct_8x8_inference_flag
		const cropR = (this.#mbw * 16 - this.width) / 2, cropB = (this.#mbh * 16 - this.height) / 2;
		b.u(1, cropR || cropB ? 1 : 0);
		if (cropR || cropB) {
			b.ue(0);
			b.ue(cropR);
			b.ue(0);
			b.ue(cropB);
		}
		b.u(1, 1); // vui_parameters_present_flag
		b.u(1, 0); // aspect_ratio_info_present_flag
		b.u(1, 0); // overscan_info_present_flag
		b.u(1, 1); // video_signal_type_present_flag
		b.u(3, 5); // video_format: unspecified
		b.u(1, 0); // video_full_range_flag: limited, as the raw formats
		b.u(1, 1); // colour_description_present_flag
		b.u(8, 6); // colour_primaries, transfer and matrix: BT.601 (SMPTE 170M)
		b.u(8, 6);
		b.u(8, 6);
		b.u(1, 0); // chroma_loc_info_present_flag
		b.u(1, 1); // timing_info_present_flag
		b.u(32, 1000); // num_units_in_tick
		b.u(32, Math.round(this.fps * 2000)); // time_scale (two ticks a frame)
		b.u(1, 0); // fixed_frame_rate_flag
		b.u(1, 0); // nal_hrd_parameters_present_flag
		b.u(1, 0); // vcl_hrd_parameters_present_flag
		b.u(1, 0); // pic_struct_present_flag
		b.u(1, 1); // bitstream_restriction_flag
		b.u(1, 1); // motion_vectors_over_pic_boundaries_flag
		b.ue(0); // max_bytes_per_pic_denom
		b.ue(0); // max_bits_per_mb_denom
		b.ue(16); // log2_max_mv_length_horizontal
		b.ue(16); // log2_max_mv_length_vertical
		b.ue(0); // max_num_reorder_frames
		b.ue(1); // max_dec_frame_buffering
		return nal(3, 7, b.trailing());
	}

	#pps(): Uint8Array {
		const b = new Bits();
		b.ue(0); // pic_parameter_set_id
		b.ue(0); // seq_parameter_set_id
		b.u(1, 0); // entropy_coding_mode_flag: CAVLC
		b.u(1, 0); // bottom_field_pic_order_in_frame_present_flag
		b.ue(0); // num_slice_groups_minus1
		b.ue(0); // num_ref_idx_l0_default_active_minus1
		b.ue(0); // num_ref_idx_l1_default_active_minus1
		b.u(1, 0); // weighted_pred_flag
		b.u(2, 0); // weighted_bipred_idc
		b.se(0); // pic_init_qp_minus26
		b.se(0); // pic_init_qs_minus26
		b.se(0); // chroma_qp_index_offset
		b.u(1, 1); // deblocking_filter_control_present_flag (the slices turn it off)
		b.u(1, 0); // constrained_intra_pred_flag
		b.u(1, 0); // redundant_pic_cnt_present_flag
		return nal(3, 8, b.trailing());
	}

	/** The marked macroblocks of frame n and their samples: the counter's box and the moving block. */
	#marks(n: number): Map<number, Uint8Array> {
		const out = new Map<number, Uint8Array>();
		const text = String(Math.floor(n) % 1e7);
		const s = 2;
		const boxW = Math.min(BOX_W, this.#mbw), boxH = Math.min(BOX_H, this.#mbh);
		const luma = (px: number, py: number): number => {
			// a grey right column and bottom row of the box: its neighbours' DC prediction stays 128
			if (px >= boxW * 16 - 1 || py >= boxH * 16 - 1) return GREY;
			const cx = Math.floor(px / s) - 1, cy = Math.floor(py / s) - 1;
			if (cx < 0 || cy < 0 || cy >= 5) return WHITE;
			const d = Math.floor(cx / 4), col = cx % 4;
			if (d >= text.length || col === 3) return WHITE;
			return ((DIGITS[text.charCodeAt(d) - 48]![cy]! >> (2 - col)) & 1) === 1 ? BLACK : WHITE;
		};
		for (let my = 0; my < boxH; my++) {
			for (let mx = 0; mx < boxW; mx++) {
				const m = pcm((x, y) => luma(mx * 16 + x, my * 16 + y));
				out.set(my * this.#mbw + mx, m);
			}
		}
		// the moving block: on the row below the box, one macroblock a frame (where the picture has that row)
		if (this.#mbh > boxH) {
			const col = Math.floor(n) % this.#mbw;
			out.set(boxH * this.#mbw + col, pcm((x, y) => (x === 15 || y === 15 ? GREY : WHITE)));
		}
		return out;
	}

	#keyFrame(n: number): Uint8Array {
		const marks = this.#marks(n);
		this.#block = this.#mbh > Math.min(BOX_H, this.#mbh) ? Math.floor(n) % this.#mbw : -1;
		const b = new Bits();
		b.ue(0); // first_mb_in_slice
		b.ue(7); // slice_type: I (all slices)
		b.ue(0); // pic_parameter_set_id
		b.u(LOG2_MAX_FRAME_NUM, 0); // frame_num
		b.ue(this.#idr++ & 1); // idr_pic_id: another than the last IDR's
		b.u(1, 0); // no_output_of_prior_pics_flag
		b.u(1, 0); // long_term_reference_flag
		b.se(0); // slice_qp_delta
		b.ue(1); // disable_deblocking_filter_idc
		const count = this.#mbw * this.#mbh;
		// each macroblock's total_coeff for its neighbours' nC: 16 for I_PCM, 0 for the others
		const pcmAt = (i: number) => marks.has(i);
		for (let i = 0; i < count; i++) {
			const m = marks.get(i);
			if (m) {
				b.ue(25); // mb_type: I_PCM
				b.align();
				b.bytes(m);
				continue;
			}
			b.ue(3); // mb_type: I_16x16_2_0_0 (DC prediction, no coded block)
			b.ue(0); // intra_chroma_pred_mode: DC
			b.se(0); // mb_qp_delta
			// Intra16x16DCLevel: coeff_token for TotalCoeff 0, by nC
			const x = i % this.#mbw, y = Math.floor(i / this.#mbw);
			const a = x > 0 ? (pcmAt(i - 1) ? 16 : 0) : -1, t = y > 0 ? (pcmAt(i - this.#mbw) ? 16 : 0) : -1;
			const nc = a >= 0 && t >= 0 ? (a + t + 1) >> 1 : a >= 0 ? a : t >= 0 ? t : 0;
			if (nc < 2) b.u(1, 1);
			else if (nc < 4) b.u(2, 3);
			else if (nc < 8) b.u(4, 15);
			else b.u(6, 3);
		}
		return concat([this.#sps(), this.#pps(), nal(3, 5, b.trailing())]);
	}

	#pFrame(n: number, frameNum: number): Uint8Array {
		const marks = this.#marks(n);
		// the block's last place, painted grey again
		if (this.#block >= 0) {
			const at = Math.min(BOX_H, this.#mbh) * this.#mbw + this.#block;
			if (!marks.has(at)) marks.set(at, pcm(() => GREY));
		}
		this.#block = this.#mbh > Math.min(BOX_H, this.#mbh) ? Math.floor(n) % this.#mbw : -1;
		const b = new Bits();
		b.ue(0); // first_mb_in_slice
		b.ue(5); // slice_type: P (all slices)
		b.ue(0); // pic_parameter_set_id
		b.u(LOG2_MAX_FRAME_NUM, frameNum);
		b.u(1, 0); // num_ref_idx_active_override_flag
		b.u(1, 0); // ref_pic_list_modification_flag_l0
		b.u(1, 0); // adaptive_ref_pic_marking_mode_flag: sliding window
		b.se(0); // slice_qp_delta
		b.ue(1); // disable_deblocking_filter_idc
		const count = this.#mbw * this.#mbh;
		let skip = 0;
		for (let i = 0; i < count; i++) {
			const m = marks.get(i);
			if (!m) {
				skip++;
				continue;
			}
			b.ue(skip); // mb_skip_run
			skip = 0;
			b.ue(30); // mb_type: I_PCM (5 + 25 in a P slice)
			b.align();
			b.bytes(m);
		}
		if (skip) b.ue(skip);
		return nal(2, 1, b.trailing());
	}
}

/** A macroblock's I_PCM samples: 256 luma (`luma(x, y)`), then 64 Cb and 64 Cr at 128 (grey, black and white have none). */
function pcm(luma: (x: number, y: number) => number): Uint8Array {
	const m = new Uint8Array(384);
	for (let y = 0; y < 16; y++) for (let x = 0; x < 16; x++) m[y * 16 + x] = luma(x, y);
	m.fill(128, 256);
	return m;
}
