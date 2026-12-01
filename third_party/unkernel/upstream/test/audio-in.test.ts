// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The browser's capture source (js/web/audio-in.ts) without a browser: the
// capture worklet's source in a stand-in AudioWorkletGlobalScope, the
// capture ring and queue (js/core/sound-in-ring.ts), and createAudioIn() on
// stand-ins for getUserMedia, AudioContext and AudioWorkletNode.
//
//   node --test test/audio-in.test.ts
import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, test } from "node:test";
import { SOUND_FORMAT_S16_LE, type SoundEvent, type SoundFormat } from "../js/core/sound.ts";
import { CAPTURE_MAX_S, CAPTURE_TARGET_S, SoundInQueue, SoundInRingReader, SoundInRingWriter, createSoundInRing } from "../js/core/sound-in-ring.ts";
import { CAPTURE_WORKLET, createAudioIn, type AudioIn } from "../js/web/audio-in.ts";

const QUANTUM = 128;

interface Processor {
	port: { onmessage: ((e: { data: unknown }) => void) | null; postMessage: (m: unknown, t?: unknown[]) => void };
	process(inputs: Float32Array[][]): boolean;
}

function worklet(sampleRate: number, ring?: SharedArrayBuffer): { p: Processor; posted: Array<{ d: Float32Array; rate: number }>; feed: (fn: (i: number) => number, quanta: number, channels?: number) => void } {
	const posted: Array<{ d: Float32Array; rate: number }> = [];
	let Cls: (new (o: unknown) => Processor) | undefined;
	class Base {
		port = { onmessage: null, postMessage: (m: { d: Float32Array; rate: number }) => { posted.push(m); } };
	}
	new Function("AudioWorkletProcessor", "registerProcessor", "sampleRate", CAPTURE_WORKLET)(
		Base, (_: string, c: new (o: unknown) => Processor) => { Cls = c; }, sampleRate);
	const p = new Cls!({ processorOptions: ring ? { ring } : {} });
	let at = 0;
	return {
		p, posted,
		feed(fn, quanta, channels = 1) {
			for (let q = 0; q < quanta; q++) {
				const chans = Array.from({ length: channels }, (_, c) => Float32Array.from({ length: QUANTUM }, (_, i) => fn(at + i) * (c === 0 ? 1 : -1) + (c === 0 ? 0 : 2 * fn(at + i))));
				p.process([chans]);
				at += QUANTUM;
			}
		},
	};
}

describe("capture worklet", () => {
	test("writes nothing while no stream runs, then the samples as they are at the same rate", () => {
		const ring = createSoundInRing();
		const reader = new SoundInRingReader(ring), writer = new SoundInRingWriter(ring);
		const w = worklet(48000, ring);
		w.feed((i) => i / 1e5, 4);
		assert.equal(writer.level(), 0);
		reader.start(48000);
		w.feed((i) => i / 1e5, 20);
		assert.equal(writer.level(), 20 * QUANTUM);
		const out = new Float32Array(20 * QUANTUM);
		assert.equal(reader.read(out, 48000), out.length, "50 ms are there: it delivers");
		assert.ok(Math.abs(out[1]! - out[0]! - 1e-5) < 1e-9 && out.every((v, k) => k === 0 || v > out[k - 1]!), "in order, no gaps");
		reader.stop();
		w.feed((i) => i, 2);
		assert.equal(writer.level(), 0);
	});

	test("mixes channels to mono", () => {
		const ring = createSoundInRing();
		const reader = new SoundInRingReader(ring);
		reader.start(48000);
		const w = worklet(48000, ring);
		// Left v, right v too (feed's second channel is -v + 2v): the mix is v.
		w.feed(() => 0.25, 20, 2);
		const out = new Float32Array(QUANTUM);
		assert.equal(reader.read(out, 48000), QUANTUM);
		assert.ok(out.every((v) => Math.abs(v - 0.25) < 1e-6));
	});

	test("resamples a 48 kHz context to the stream's 16 kHz (linear)", () => {
		const ring = createSoundInRing();
		const reader = new SoundInRingReader(ring), writer = new SoundInRingWriter(ring);
		reader.start(16000);
		const w = worklet(48000, ring);
		w.feed((i) => i / 48000, 30);
		assert.equal(writer.level(), 30 * QUANTUM / 3);
		const out = new Float32Array(writer.level());
		reader.read(out, 16000);
		assert.ok(out.every((v, k) => Math.abs(v - k * 3 / 48000) < 1e-6), "every third input sample");
	});

	test("without a ring, posts 10 ms chunks at the rate it was told", () => {
		const w = worklet(48000);
		w.feed(() => 0.5, 10);
		assert.equal(w.posted.length, 0, "no rate: nothing");
		w.p.port.onmessage!({ data: { t: "rate", rate: 8000 } });
		w.feed(() => 0.5, 30); // 80 ms at 48 kHz: 640 samples at 8 kHz
		assert.equal(w.posted.length, 8);
		assert.ok(w.posted.every((m) => m.rate === 8000 && m.d.length === 80 && m.d.every((v) => v === 0.5)));
	});
});

describe("capture ring and queue", () => {
	test("wait for the target after a start and after running dry, and drop the oldest above the most", () => {
		const rate = 10000, target = CAPTURE_TARGET_S * rate, max = CAPTURE_MAX_S * rate;
		const ring = createSoundInRing(4096);
		const reader = new SoundInRingReader(ring), writer = new SoundInRingWriter(ring);
		reader.start(rate);
		let next = 0;
		const put = (n: number) => writer.write(Float32Array.from({ length: n }, () => next++));
		const out = new Float32Array(100);
		put(target - 1);
		assert.equal(reader.read(out, rate), 0, "short of the target: silence");
		put(1);
		assert.equal(reader.read(out, rate), 100);
		assert.equal(out[0], 0);
		assert.equal(reader.read(new Float32Array(target), rate), target - 100, "running dry delivers the rest");
		assert.equal(reader.counts().underruns, 1);
		put(10);
		assert.equal(reader.read(out, rate), 0, "then waits for the target again");
		put(max + 100);
		assert.equal(reader.read(out, rate), 100);
		assert.equal(out[0], next - target, "the oldest were dropped down to the target");
		assert.ok(reader.counts().skipped > 0);
		// A full ring drops the newest; a start forgets what is queued.
		put(5000);
		assert.ok(reader.counts().dropped > 0);
		reader.start(rate);
		assert.equal(writer.level(), 0);
	});

	test("the message queue has the same rules and ignores another rate", () => {
		const rate = 10000, target = CAPTURE_TARGET_S * rate;
		const q = new SoundInQueue();
		q.push(new Float32Array(target).fill(1), rate);
		assert.equal(q.queued, 0, "no stream: dropped");
		q.start(rate);
		q.push(new Float32Array(target).fill(1), 8000);
		assert.equal(q.queued, 0, "another rate: dropped");
		q.push(new Float32Array(target / 2).fill(1), rate);
		const out = new Float32Array(50);
		assert.equal(q.read(out, rate), 0);
		q.push(Float32Array.from({ length: target / 2 }, (_, i) => i), rate);
		assert.equal(q.read(out, rate), 50);
		assert.equal(q.queued, target - 50);
	});
});

// createAudioIn() on stand-ins.
const FMT: SoundFormat = { rate: 16000, channels: 1, format: SOUND_FORMAT_S16_LE, frameBytes: 2 };

class Track {
	stopped = false;
	stop(): void { this.stopped = true; }
}

class Env {
	asks: MediaStreamConstraints[] = [];
	tracks: Track[] = [];
	contexts: FakeContext[] = [];
	nodes: FakeNode[] = [];
	answer: "grant" | "deny" | "none" | "wait" = "grant";
	pending: (() => void) | null = null;
	/** A context refuses a microphone at another rate than its default (Firefox). */
	strictRate = false;
	mediaDevices = true;
}
let env: Env;

class FakeContext extends EventTarget {
	state = "suspended";
	sampleRate: number;
	destination = {};
	audioWorklet = { addModule: () => Promise.resolve() };
	constructor(o: { sampleRate?: number } = {}) {
		super();
		this.sampleRate = o.sampleRate ?? 48000;
		env.contexts.push(this);
	}
	createMediaStreamSource(): { connect(): void; disconnect(): void } {
		if (env.strictRate && this.sampleRate !== 48000) throw Object.assign(new Error("different sample-rate"), { name: "NotSupportedError" });
		return { connect() {}, disconnect() {} };
	}
	resume(): Promise<void> {
		queueMicrotask(() => { this.state = "running"; this.dispatchEvent(new Event("statechange")); });
		return Promise.resolve();
	}
	close(): Promise<void> {
		this.state = "closed";
		return Promise.resolve();
	}
}

class FakeNode {
	options: { processorOptions?: { ring?: SharedArrayBuffer } };
	posted: unknown[] = [];
	port = { onmessage: null as ((e: { data: unknown }) => void) | null, postMessage: (m: unknown) => { this.posted.push(m); }, close() {} };
	constructor(_c: unknown, _name: string, options: FakeNode["options"]) {
		this.options = options;
		env.nodes.push(this);
	}
	connect(): void {}
	disconnect(): void {}
}

const saved = new Map<string, PropertyDescriptor | undefined>();
function define(name: string, get: () => unknown): void {
	if (!saved.has(name)) saved.set(name, Object.getOwnPropertyDescriptor(globalThis, name));
	Object.defineProperty(globalThis, name, { configurable: true, get });
}
const settle = async (): Promise<void> => {
	for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r));
};

describe("createAudioIn", { concurrency: 1 }, () => {
	let src: AudioIn;
	let logs: string[];
	const ev = (event: SoundEvent, format: SoundFormat = FMT): void =>
		src.onState!({ open: event !== "close", playing: event === "start", format: event === "open" || event === "close" ? null : format }, event);

	beforeEach(() => {
		env = new Env();
		logs = [];
		define("navigator", () => ({
			mediaDevices: env.mediaDevices ? {
				getUserMedia: (c: MediaStreamConstraints) => {
					env.asks.push(c);
					const answer = () => {
						if (env.answer === "deny") return Promise.reject(Object.assign(new Error("Permission denied"), { name: "NotAllowedError" }));
						if (env.answer === "none") return Promise.reject(Object.assign(new Error("Requested device not found"), { name: "NotFoundError" }));
						const t = new Track();
						env.tracks.push(t);
						return Promise.resolve({ getTracks: () => [t] });
					};
					if (env.answer !== "wait") return answer();
					return new Promise((res, rej) => { env.pending = () => { env.answer = "grant"; answer().then(res, rej); }; });
				},
			} : undefined,
		}));
		define("AudioContext", () => FakeContext);
		define("AudioWorkletNode", () => FakeNode);
		src = createAudioIn({ log: (m) => logs.push(m) });
	});
	afterEach(async () => {
		await src.close();
		for (const [name, d] of saved) {
			if (d) Object.defineProperty(globalThis, name, d);
			else delete (globalThis as Record<string, unknown>)[name];
		}
		saved.clear();
	});

	test("asks for the microphone at the first start only, at the stream's rate, and lets it go at close", async () => {
		const ring = createSoundInRing();
		src.onRing!(ring);
		ev("open");
		ev("prepare");
		await settle();
		assert.equal(env.asks.length, 0, "no prompt before a program records");
		ev("start");
		await settle();
		assert.equal(env.asks.length, 1);
		assert.equal(env.contexts.length, 1);
		assert.equal(env.contexts[0]!.sampleRate, 16000, "the browser resamples to the guest's rate");
		assert.equal(env.nodes[0]!.options.processorOptions?.ring, ring, "the worklet writes the ring");
		assert.equal(src.state, "running");
		ev("stop");
		ev("prepare");
		ev("start");
		await settle();
		assert.equal(env.asks.length, 1, "a stop without a close keeps the microphone");
		assert.ok(!env.tracks[0]!.stopped);
		ev("close");
		await settle();
		assert.ok(env.tracks[0]!.stopped, "the tracks stop at close");
		assert.equal(env.contexts[0]!.state, "closed");
		assert.equal(src.state, "idle");
	});

	test("a refusal records silence and is asked again at the next open", async () => {
		env.answer = "deny";
		ev("open");
		ev("prepare");
		ev("start");
		await settle();
		assert.equal(src.state, "denied");
		assert.match(logs.join("\n"), /permission denied.*records silence/);
		assert.equal(src.read!(new Float32Array(100), 16000), 0);
		ev("stop");
		ev("prepare");
		ev("start");
		await settle();
		assert.equal(env.asks.length, 1, "not asked again while the device stays open");
		ev("close");
		env.answer = "grant";
		ev("open");
		ev("prepare");
		ev("start");
		await settle();
		assert.equal(env.asks.length, 2);
		assert.equal(src.state, "running");
	});

	test("no media devices, or no microphone: unavailable, silence", async () => {
		env.mediaDevices = false;
		ev("open");
		ev("prepare");
		ev("start");
		await settle();
		assert.equal(src.state, "unavailable");
		assert.match(logs.join("\n"), /secure context/);
		ev("close");
		env.mediaDevices = true;
		env.answer = "none";
		ev("open");
		ev("prepare");
		ev("start");
		await settle();
		assert.equal(src.state, "unavailable");
		assert.match(logs.join("\n"), /none found/);
	});

	test("a grant after the guest closed the device stops the tracks at once", async () => {
		env.answer = "wait";
		ev("open");
		ev("prepare");
		ev("start");
		await settle();
		assert.equal(src.state, "asking");
		ev("close");
		env.pending!();
		await settle();
		assert.equal(env.tracks.length, 1);
		assert.ok(env.tracks[0]!.stopped);
		assert.equal(env.contexts.length, 0);
	});

	test("without a ring the worklet's chunks are queued for read(); Firefox's rate rule falls back to the default context", async () => {
		env.strictRate = true;
		ev("open");
		ev("prepare");
		ev("start");
		await settle();
		assert.equal(env.contexts.length, 2);
		assert.equal(env.contexts[1]!.sampleRate, 48000);
		const node = env.nodes[0]!;
		assert.deepEqual(node.posted, [{ t: "rate", rate: 16000 }], "the worklet resamples to the stream's rate");
		const n = CAPTURE_TARGET_S * 16000;
		node.port.onmessage!({ data: { d: Float32Array.from({ length: n }, (_, i) => i / n), rate: 16000 } });
		const out = new Float32Array(160);
		assert.equal(src.read!(out, 16000), 160);
		assert.equal(out[1], Math.fround(1 / n));
		assert.equal(src.stats().mode, "messages");
	});
});
