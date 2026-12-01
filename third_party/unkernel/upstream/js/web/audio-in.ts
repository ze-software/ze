// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The guest's capture in a browser: a SoundSource (core/sound.ts) that
// records the user's microphone. createKernel({ sound, soundIn: createAudioIn() })
//
// - Nothing is asked for until a guest program starts recording: the first
//   "start" of the capture stream calls getUserMedia (user-media.ts), which
//   is when the browser shows its permission prompt. Until it is granted
//   (and after a refusal, or without media devices) the guest records
//   silence: the kernel fills what the source does not have. The tracks
//   are stopped when the guest closes the device (the browser's
//   microphone indicator goes off); a stop without a close (an overrun, a
//   pause) keeps them. A refusal is asked again at the next open, or at
//   retry() (from a click: a page's Allow button) while the device is open.
// - The microphone goes into an AudioContext created at the stream's rate,
//   so the browser resamples; where it cannot connect a microphone to a
//   context at another rate than the device's (Firefox), the context runs
//   at its default rate and the worklet resamples (linear). A stream at
//   another rate later gets a new context.
// - A capture AudioWorklet (CAPTURE_WORKLET, a string, as audio.ts's) mixes
//   the input to mono and resamples it to the rate the guest wants. With
//   shared memory (onRing: worker mode's shared transport, or inline on a
//   cross-origin isolated page) it writes the capture ring
//   (core/sound-in-ring.ts) from the audio thread, which the kernel's side
//   reads in its import whatever the page's thread is doing; it writes only
//   while the ring says a stream runs. Without it, it posts 10 ms chunks to
//   this thread, which queues them for read() (SoundInQueue: it waits for
//   CAPTURE_TARGET_S and keeps at most CAPTURE_MAX_S).
// - The context, like any, may need a gesture to run: a page where the user
//   has typed the command has one; otherwise it runs at the next tap, click
//   or key press.
import type { SoundEvent, SoundSource, SoundState } from "../core/sound.ts";
import { SOUND_IN_DROPPED, SOUND_IN_GEN, SOUND_IN_HEAD, SOUND_IN_HEADER_BYTES, SOUND_IN_RATE, SOUND_IN_TAIL, SoundInQueue } from "../core/sound-in-ring.ts";
import { requestUserMedia, stopUserMedia } from "./user-media.ts";

const GESTURES = ["keydown", "mousedown", "pointerup", "touchend", "click"] as const;

/**
 * Runs in the AudioWorkletGlobalScope. processorOptions: {ring}
 * (SharedArrayBuffer, the capture ring) or nothing (posts {d: Float32Array,
 * rate} every 10 ms). Messages in: {t: "rate", rate} (the rate wanted
 * without a ring; 0 stops). Exported for test/audio.test.ts.
 * @internal
 */
export const CAPTURE_WORKLET = `
const HEAD = ${SOUND_IN_HEAD}, TAIL = ${SOUND_IN_TAIL}, RATE = ${SOUND_IN_RATE}, GEN = ${SOUND_IN_GEN}, DROPPED = ${SOUND_IN_DROPPED}, HDR = ${SOUND_IN_HEADER_BYTES};
class KwCapture extends AudioWorkletProcessor {
	constructor(o) {
		super();
		const ring = o && o.processorOptions && o.processorOptions.ring;
		if (ring) {
			this.ctrl = new Int32Array(ring, 0, HDR >> 2);
			this.data = new Float32Array(ring, HDR);
			this.mask = this.data.length - 1;
		}
		this.want = 0; this.gen = -1; this.x = 0; this.prev = 0;
		this.batch = null; this.n = 0; this.mono = new Float32Array(128); this.out = new Float32Array(1024);
		this.port.onmessage = (e) => { if (e.data.t === "rate") this.want = e.data.rate; };
	}
	emit(v, rate) {
		if (this.ctrl) {
			const head = Atomics.load(this.ctrl, HEAD);
			if (((head - Atomics.load(this.ctrl, TAIL)) | 0) > this.mask) { Atomics.add(this.ctrl, DROPPED, 1); return; }
			this.data[head & this.mask] = v;
			Atomics.store(this.ctrl, HEAD, (head + 1) | 0);
			return;
		}
		const size = Math.max(32, Math.round(rate / 100));
		if (!this.batch || this.batch.length !== size) { this.batch = new Float32Array(size); this.n = 0; }
		this.batch[this.n++] = v;
		if (this.n === size) {
			this.port.postMessage({ d: this.batch, rate }, [this.batch.buffer]);
			this.batch = null;
		}
	}
	process(inputs) {
		const rate = this.ctrl ? Atomics.load(this.ctrl, RATE) : this.want;
		const gen = this.ctrl ? Atomics.load(this.ctrl, GEN) : rate;
		if (gen !== this.gen) { this.gen = gen; this.x = 0; this.prev = 0; this.batch = null; }
		const inp = inputs[0];
		if (!rate || !inp || !inp.length) return true;
		const n = inp[0].length, ch = inp.length, m = this.mono.length === n ? this.mono : (this.mono = new Float32Array(n));
		for (let i = 0; i < n; i++) {
			let v = 0;
			for (let c = 0; c < ch; c++) v += inp[c][i];
			m[i] = v / ch;
		}
		// Linear from sampleRate to rate; x is the next output's position, -1 being the last block's last sample.
		const step = sampleRate / rate;
		let x = this.x;
		for (; x <= n - 1; x += step) {
			const f = Math.floor(x), t = x - f;
			const a = f < 0 ? this.prev : m[f], b = m[f + 1 < n ? f + 1 : n - 1];
			this.emit(f + 1 < n ? a + (b - a) * t : a, rate);
		}
		this.x = x - n;
		this.prev = m[n - 1];
		return true;
	}
}
registerProcessor("kw-capture", KwCapture);
`;

/**
 * What an AudioIn does:
 * - "idle": no program records, or the microphone was released;
 * - "asking": waiting for the user to allow the microphone;
 * - "waiting": allowed, and the microphone starts at the next tap, click or key press;
 * - "running": the guest records the microphone;
 * - "denied": the user or a policy refused (the guest records silence; asked again at the next open);
 * - "unavailable": no microphone, no media devices here, or no AudioWorklet;
 * - "closed": after close().
 */
export type AudioInState = "idle" | "asking" | "waiting" | "running" | "denied" | "unavailable" | "closed";

export interface AudioInOptions {
	log?: (msg: string) => void;
	/** The audio track's constraints (default: one channel; the browser's echo cancellation, noise suppression and gain control). */
	constraints?: MediaTrackConstraints;
	/** `state` changed (called from a microtask). */
	onChange?: (state: AudioInState) => void;
}

export interface AudioInStats {
	/** "ring" (the worklet writes the capture ring), "messages", or null before the first capture. */
	mode: "ring" | "messages" | null;
	/** The AudioContext's rate, or 0 before there is one. */
	sampleRate: number;
	/** The rate the guest records at, or 0. */
	rate: number;
	/** Without the ring: samples queued for read(). */
	queued: number;
	/** The microphone's name as the browser gives it (its track's label), or "" while there is none. */
	device: string;
}

/** A capture source for one kernel at a time; pass it to the next one, or close() it. */
export interface AudioIn extends SoundSource {
	readonly state: AudioInState;
	stats(): AudioInStats;
	/**
	 * Ask for the microphone again now, while a program has the device open
	 * and it was refused or unavailable ("denied", "unavailable"): call it
	 * from a click (a browser may only ask again then). Otherwise nothing.
	 */
	retry(): void;
	/** Stop for good: releases the microphone and the AudioContext. */
	close(): Promise<void>;
}

const audioContextClass = (): typeof AudioContext | undefined =>
	globalThis.AudioContext ?? (globalThis as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;

/** A SoundSource that records the user's microphone (see the top of this file). */
export function createAudioIn(opts: AudioInOptions = {}): AudioIn {
	const log = opts.log ?? (() => {});
	let state: AudioInState = "idle", told: AudioInState = "idle";
	let ring: SharedArrayBuffer | null = null;
	const queue = new SoundInQueue();
	let stream: MediaStream | null = null;
	let ctx: AudioContext | null = null;
	let node: AudioWorkletNode | null = null;
	let src: MediaStreamAudioSourceNode | null = null;
	/** The guest has the device open, and the rate its running stream wants (0: none runs). */
	let open = false, rate = 0;
	/** Bumped by every release: a setup that finds it changed was overtaken. */
	let epoch = 0;
	let asking = false, refused = false, closed = false, armed = false;
	/** The rate the context was made for (it runs at another where the browser refused it). */
	let rateBuilt = 0;

	const set = (next: AudioInState): void => {
		if (state === "closed" || next === state) return;
		state = next;
		queueMicrotask(() => {
			if (told === state) return;
			told = state;
			try { opts.onChange?.(state); } catch (e) { log(`[audio in] onChange failed: ${e}`); }
		});
	};
	const onGesture = (): void => {
		if (ctx && ctx.state !== "running") void ctx.resume().catch(() => {});
	};
	const arm = (on: boolean): void => {
		if (on === armed || typeof document === "undefined") return;
		armed = on;
		for (const ev of GESTURES) {
			if (on) document.addEventListener(ev, onGesture, { capture: true, passive: true });
			else document.removeEventListener(ev, onGesture, { capture: true });
		}
	};
	const onContextState = (): void => {
		const running = ctx?.state === "running";
		arm(!!ctx && !running && !closed);
		if (stream && ctx) set(running ? "running" : "waiting");
	};

	const dropContext = (): void => {
		arm(false);
		try { src?.disconnect(); node?.disconnect(); } catch {}
		node?.port.close();
		src = null;
		node = null;
		const c = ctx;
		ctx = null;
		c?.removeEventListener("statechange", onContextState);
		if (c && c.state !== "closed") void c.close().catch(() => {});
	};
	const release = (): void => {
		epoch++;
		dropContext();
		if (stream) log("[audio in] microphone released");
		stopUserMedia(stream);
		stream = null;
		asking = false;
		refused = false;
		set("idle");
	};

	/** A context at the guest's rate (else the default one) with the worklet reading the microphone. */
	const build = async (s: MediaStream, want: number, my: number): Promise<void> => {
		const AC = audioContextClass();
		if (!AC) throw new Error("no Web Audio in this browser");
		let c: AudioContext | undefined;
		let input: MediaStreamAudioSourceNode;
		try {
			c = new AC({ sampleRate: want, latencyHint: "interactive" });
			input = c.createMediaStreamSource(s);
		} catch {
			// Firefox: a microphone only joins a context at the device's rate; the worklet resamples.
			if (c) void c.close().catch(() => {});
			c = new AC({ latencyHint: "interactive" });
			input = c.createMediaStreamSource(s);
		}
		if (!c.audioWorklet) {
			void c.close().catch(() => {});
			throw new Error("no AudioWorklet here (it needs a secure context)");
		}
		const url = URL.createObjectURL(new Blob([CAPTURE_WORKLET], { type: "text/javascript" }));
		try {
			await c.audioWorklet.addModule(url);
		} finally {
			URL.revokeObjectURL(url);
		}
		if (my !== epoch || closed) {
			void c.close().catch(() => {});
			return;
		}
		const n = new AudioWorkletNode(c, "kw-capture", {
			numberOfInputs: 1, numberOfOutputs: 1, outputChannelCount: [1],
			processorOptions: ring ? { ring } : {},
		});
		n.port.onmessage = (e: MessageEvent<{ d: Float32Array; rate: number }>) => queue.push(e.data.d, e.data.rate);
		if (!ring) n.port.postMessage({ t: "rate", rate });
		input.connect(n);
		n.connect(c.destination); // silent: it only keeps the node rendering
		ctx = c;
		rateBuilt = want;
		src = input;
		node = n;
		c.addEventListener("statechange", onContextState);
		log(`[audio in] recording the microphone: ${c.sampleRate} Hz context for a ${want} Hz stream, ${ring ? "through the capture ring" : "as messages"}`);
		if (c.state !== "running") void c.resume().catch(() => {});
		onContextState();
		if (c.state !== "running") log("[audio in] the microphone starts at the next tap, click or key press");
	};

	/** The guest records at `want`: ask for the microphone, or adapt the context to the rate. */
	const capture = (want: number): void => {
		if (closed || state === "unavailable" || refused) return;
		if (stream) {
			if (!ring) node?.port.postMessage({ t: "rate", rate: want });
			// A context made for another rate: make it again (where the browser took the rate before).
			if (ctx && ctx.sampleRate !== want && ctx.sampleRate === rateBuilt && !asking) {
				const s = stream, my = ++epoch;
				dropContext();
				asking = true;
				build(s, want, my).catch((e) => fail(`${e?.message ?? e}`)).finally(() => { if (my === epoch) asking = false; });
			}
			return;
		}
		if (asking) return;
		asking = true;
		set("asking");
		const my = ++epoch;
		log("[audio in] a guest program records: asking for the microphone");
		const audio: MediaTrackConstraints = opts.constraints ?? { channelCount: { ideal: 1 } };
		void requestUserMedia({ audio, video: false }, "microphone").then(async (r) => {
			if (my !== epoch || closed || !open) {
				if ("stream" in r) stopUserMedia(r.stream);
				return;
			}
			if (!("stream" in r)) {
				asking = false;
				log(`[audio in] ${r.message}; the guest records silence`);
				if (r.error === "denied") {
					refused = true;
					set("denied");
				} else set("unavailable");
				return;
			}
			stream = r.stream;
			try {
				await build(r.stream, rate || want, my);
			} catch (e) {
				fail(`${(e as Error)?.message ?? e}`);
			} finally {
				if (my === epoch) asking = false;
			}
		});
	};
	const fail = (why: string): void => {
		log(`[audio in] ${why}: the guest records silence`);
		release();
		set("unavailable");
	};

	return {
		onRing(r: SharedArrayBuffer): void {
			ring = r;
		},
		onState(s: SoundState, ev: SoundEvent): void {
			if (closed) return;
			open = s.open;
			rate = s.playing && s.format ? s.format.rate : 0;
			if (ev === "start" && s.format) {
				queue.start(s.format.rate);
				capture(s.format.rate);
			} else if (ev === "close") {
				queue.stop();
				release();
			} else if (ev === "stop" || ev === "drain") {
				queue.stop();
				if (!ring) node?.port.postMessage({ t: "rate", rate: 0 });
			}
		},
		read(out: Float32Array, want: number): number {
			return queue.read(out, want);
		},
		get state() { return state; },
		stats: () => ({ mode: node ? (ring ? "ring" : "messages") : null, sampleRate: ctx?.sampleRate ?? 0, rate, queued: queue.queued, device: stream?.getAudioTracks?.()[0]?.label ?? "" }),
		retry(): void {
			if (closed || !open || stream || asking || (state !== "denied" && state !== "unavailable")) return;
			refused = false;
			state = "idle"; // capture() gives up while "unavailable"
			capture(rate || 48000);
		},
		async close(): Promise<void> {
			if (closed) return;
			release();
			closed = true;
			set("closed");
			state = "closed";
		},
	};
}
