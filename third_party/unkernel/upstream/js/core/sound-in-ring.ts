// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The guest's capture (kwsnd's capture stream, sound.ts) from a source that
// produces on its own clock: a microphone's AudioWorklet, or the owner's
// side of worker mode (SoundInBridge, worker-devices.ts). Universal.
//
// - SoundInRing: a shared-memory SPSC ring of mono Float32 samples from
//   one producer (SoundInRingWriter, or a capture AudioWorklet that writes
//   the same layout: js/web/audio-in.ts) to the kernel's side
//   (SoundInRingReader, read in wasm_driver_sound_read). The reader owns
//   the stream words: RATE is the running stream's rate (0: none runs, and
//   the producer then writes nothing), GEN counts starts. A full ring drops
//   the newest samples (DROPPED); the reader keeps the latency bounded by
//   skipping the oldest (below), so a full ring means a reader that stopped.
// - SoundInQueue: the same reader over chunks that come as messages (worker
//   mode without shared memory, or a page that is not cross-origin
//   isolated).
// - Both pace what they deliver (CapturePacer): after a start, and after
//   running dry, they deliver nothing until CAPTURE_TARGET_S is queued (the
//   kernel fills silence meanwhile), so a producer that writes in bursts
//   (messages land at the kernel's yields) gives no gaps between them; and
//   more than CAPTURE_MAX_S queued (the producer's clock runs ahead of the
//   guest's, or the guest read nothing for a while) drops the oldest down
//   to the target.

/** What a reader waits for before it delivers, and keeps queued. */
export const CAPTURE_TARGET_S = 0.05;
/** Most queued before the oldest samples are dropped. */
export const CAPTURE_MAX_S = 0.2;

export const SOUND_IN_HEAD = 0;
export const SOUND_IN_TAIL = 1;
export const SOUND_IN_RATE = 2;
export const SOUND_IN_GEN = 3;
export const SOUND_IN_DROPPED = 4;
export const SOUND_IN_SKIPPED = 5;
export const SOUND_IN_UNDERRUNS = 6;
export const SOUND_IN_HEADER_BYTES = 64;
/** Samples (a power of two): 0.68 s at 48 kHz. */
export const SOUND_IN_DEFAULT_SAMPLES = 1 << 15;

/** Allocate a capture ring of `samples` (a power of two >= 1024) mono samples. */
export function createSoundInRing(samples: number = SOUND_IN_DEFAULT_SAMPLES): SharedArrayBuffer {
	if (!Number.isInteger(samples) || samples < 1024 || (samples & (samples - 1)) !== 0) {
		throw new RangeError(`capture ring size must be a power of two >= 1024 samples, got ${samples}`);
	}
	return new SharedArrayBuffer(SOUND_IN_HEADER_BYTES + samples * 4);
}

function views(buffer: SharedArrayBuffer): { ctrl: Int32Array; data: Float32Array; mask: number } {
	const n = (buffer.byteLength - SOUND_IN_HEADER_BYTES) >> 2;
	if (n < 1024 || (n & (n - 1)) !== 0) throw new RangeError(`invalid capture ring byteLength ${buffer.byteLength}`);
	return { ctrl: new Int32Array(buffer, 0, SOUND_IN_HEADER_BYTES >> 2), data: new Float32Array(buffer, SOUND_IN_HEADER_BYTES, n), mask: n - 1 };
}

/** The latency rules of a capture reader (see the top). */
export class CapturePacer {
	#primed = false;
	underruns = 0;
	skipped = 0;

	reset(): void {
		this.#primed = false;
	}

	/** Of `avail` samples queued, how many to drop first and how many to deliver for a read of `want` at `rate`. */
	plan(avail: number, want: number, rate: number): { skip: number; take: number } {
		const target = Math.ceil(CAPTURE_TARGET_S * rate), max = Math.ceil(CAPTURE_MAX_S * rate);
		let skip = 0;
		if (avail > max) {
			skip = avail - target;
			avail = target;
			this.skipped += skip;
		}
		if (!this.#primed) {
			if (avail < target) return { skip, take: 0 };
			this.#primed = true;
		}
		const take = Math.min(avail, want);
		if (take < want) {
			this.#primed = false;
			this.underruns++;
		}
		return { skip, take };
	}
}

/** The producer's side: a capture source's thread (one writer per ring). */
export class SoundInRingWriter {
	readonly buffer: SharedArrayBuffer;
	readonly #ctrl: Int32Array;
	readonly #data: Float32Array;
	readonly #mask: number;

	constructor(buffer: SharedArrayBuffer) {
		this.buffer = buffer;
		const v = views(buffer);
		this.#ctrl = v.ctrl;
		this.#data = v.data;
		this.#mask = v.mask;
	}

	/** The rate the guest's stream wants, or 0 while none runs (write nothing then). */
	rate(): number {
		return Atomics.load(this.#ctrl, SOUND_IN_RATE);
	}

	/** Bumped at each start of the guest's stream. */
	gen(): number {
		return Atomics.load(this.#ctrl, SOUND_IN_GEN);
	}

	/** Samples written and not read yet. */
	level(): number {
		return (Atomics.load(this.#ctrl, SOUND_IN_HEAD) - Atomics.load(this.#ctrl, SOUND_IN_TAIL)) | 0;
	}

	/** Append the first `n` samples of `samples` (at rate()); returns how many fit (the rest are dropped). */
	write(samples: Float32Array, n = samples.length): number {
		const head = Atomics.load(this.#ctrl, SOUND_IN_HEAD);
		const free = this.#data.length - ((head - Atomics.load(this.#ctrl, SOUND_IN_TAIL)) | 0);
		const k = Math.max(0, Math.min(n, free));
		for (let i = 0; i < k; i++) this.#data[(head + i) & this.#mask] = samples[i]!;
		if (k < n) Atomics.add(this.#ctrl, SOUND_IN_DROPPED, n - k);
		Atomics.store(this.#ctrl, SOUND_IN_HEAD, (head + k) | 0);
		return k;
	}
}

/** The kernel's side of a capture ring (exactly one). */
export class SoundInRingReader {
	readonly buffer: SharedArrayBuffer;
	readonly #ctrl: Int32Array;
	readonly #data: Float32Array;
	readonly #mask: number;
	readonly #pacer = new CapturePacer();

	constructor(buffer: SharedArrayBuffer) {
		this.buffer = buffer;
		const v = views(buffer);
		this.#ctrl = v.ctrl;
		this.#data = v.data;
		this.#mask = v.mask;
	}

	/** A stream starts at `rate`: what is queued is stale. */
	start(rate: number): void {
		Atomics.store(this.#ctrl, SOUND_IN_TAIL, Atomics.load(this.#ctrl, SOUND_IN_HEAD));
		Atomics.add(this.#ctrl, SOUND_IN_GEN, 1);
		Atomics.store(this.#ctrl, SOUND_IN_RATE, rate | 0);
		this.#pacer.reset();
	}

	/** The stream stopped or closed: the producer writes nothing until the next start. */
	stop(): void {
		Atomics.store(this.#ctrl, SOUND_IN_RATE, 0);
	}

	/** Up to out.length samples for a stream at `rate`; returns how many (see the top). */
	read(out: Float32Array, rate: number): number {
		const head = Atomics.load(this.#ctrl, SOUND_IN_HEAD);
		let tail = Atomics.load(this.#ctrl, SOUND_IN_TAIL);
		const { skip, take } = this.#pacer.plan((head - tail) | 0, out.length, rate);
		if (skip) Atomics.add(this.#ctrl, SOUND_IN_SKIPPED, skip);
		tail = (tail + skip) | 0;
		for (let i = 0; i < take; i++) out[i] = this.#data[(tail + i) & this.#mask]!;
		Atomics.store(this.#ctrl, SOUND_IN_UNDERRUNS, this.#pacer.underruns);
		Atomics.store(this.#ctrl, SOUND_IN_TAIL, (tail + take) | 0);
		return take;
	}

	/** Samples the producer dropped (a full ring), the reader skipped (too much queued), and reads that came short. */
	counts(): { dropped: number; skipped: number; underruns: number } {
		return { dropped: Atomics.load(this.#ctrl, SOUND_IN_DROPPED), skipped: Atomics.load(this.#ctrl, SOUND_IN_SKIPPED), underruns: Atomics.load(this.#ctrl, SOUND_IN_UNDERRUNS) };
	}
}

/** A capture reader over chunks pushed as they arrive (messages), with the ring reader's rules. */
export class SoundInQueue {
	#chunks: Float32Array[] = [];
	#off = 0;
	#queued = 0;
	#rate = 0;
	readonly #pacer = new CapturePacer();

	/** A stream starts at `rate` (0: stopped): what is queued is stale. */
	start(rate: number): void {
		this.#chunks = [];
		this.#off = this.#queued = 0;
		this.#rate = rate;
		this.#pacer.reset();
	}

	stop(): void {
		this.start(0);
	}

	/** The running stream's rate, or 0. */
	get rate(): number {
		return this.#rate;
	}

	/** Samples queued. */
	get queued(): number {
		return this.#queued;
	}

	/** Samples captured at `rate`; ignored unless a stream runs at that rate. */
	push(samples: Float32Array, rate: number): void {
		if (!this.#rate || rate !== this.#rate || !samples.length) return;
		this.#chunks.push(samples);
		this.#queued += samples.length;
		// Bound what waits for a reader that does not come (MAX is enforced again at read).
		const cap = Math.ceil(2 * CAPTURE_MAX_S * rate);
		while (this.#queued > cap && this.#chunks.length > 1) this.#drop(this.#chunks[0]!.length - this.#off);
	}

	#drop(n: number): void {
		while (n > 0 && this.#chunks.length) {
			const c = this.#chunks[0]!, k = Math.min(n, c.length - this.#off);
			this.#off += k;
			this.#queued -= k;
			n -= k;
			if (this.#off >= c.length) {
				this.#chunks.shift();
				this.#off = 0;
			}
		}
	}

	read(out: Float32Array, rate: number): number {
		if (!this.#rate || rate !== this.#rate) return 0;
		const { skip, take } = this.#pacer.plan(this.#queued, out.length, rate);
		this.#drop(skip);
		let i = 0;
		while (i < take) {
			const c = this.#chunks[0]!, k = Math.min(take - i, c.length - this.#off);
			out.set(c.subarray(this.#off, this.#off + k), i);
			i += k;
			this.#drop(k);
		}
		return take;
	}

	counts(): { skipped: number; underruns: number } {
		return { skipped: this.#pacer.skipped, underruns: this.#pacer.underruns };
	}
}
