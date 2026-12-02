// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The Tailscale control protocol's Noise channel (ts2021, controlbase in
// tailscale.com): a Noise_IK_25519_ChaChaPoly_BLAKE2s handshake whose first
// message rides in the WebSocket URL (?X-Tailscale-Handshake=, since a
// browser cannot set request headers), then records [4][u16be len][sealed]
// both ways. Decrypted, the server's stream may start with an "early
// payload" (ff ff ff 'T' 'S', u32be length, JSON tailcfg.EarlyNoise) before
// HTTP/2 (h2.ts) begins.

import {
	blake2s,
	chacha20poly1305Open,
	chacha20poly1305Seal,
	concatBytes,
	hkdfBlake2s,
	randomBytes,
	x25519,
	x25519Public,
} from "./crypto.mjs";

export const NOISE_PROTOCOL_NAME = "Noise_IK_25519_ChaChaPoly_BLAKE2s";
export const NOISE_PROLOGUE_PREFIX = "Tailscale Control Protocol v";
/** The WebSocket subprotocol of /ts2021. */
export const CONTROL_SUBPROTOCOL = "tailscale-control-protocol";
/** The query parameter (and HTTP header) carrying the initiation. */
export const HANDSHAKE_PARAM = "X-Tailscale-Handshake";

export const MSG_INITIATION = 1;
export const MSG_RESPONSE = 2;
export const MSG_ERROR = 3;
export const MSG_RECORD = 4;
/** Largest message on the wire, header included. */
export const MAX_MESSAGE_SIZE = 4096;
/** Largest plaintext in one record. */
export const MAX_PLAINTEXT_SIZE = MAX_MESSAGE_SIZE - 3 - 16;
/** Size of the initiation message. */
export const INITIATION_SIZE = 101;
/** Size of the response message. */
export const RESPONSE_SIZE = 51;

const EARLY_MAGIC = [0xff, 0xff, 0xff, 0x54, 0x53]; // "\xff\xff\xffTS"
const textEncoder = new TextEncoder();
const textDecoder = new TextDecoder();
const EMPTY = new Uint8Array(0);

/** Thrown when the handshake or a record fails. */
export class NoiseError extends Error {
	         name = "NoiseError";
}

/** One direction's transport cipher: ChaCha20-Poly1305 with a counter nonce. */
export class NoiseCipher {
	         #key            ;
	#n = 0;

	constructor(key            ) {
		this.#key = key;
	}

	/** Messages sealed or opened so far. */
	get counter()         {
		return this.#n;
	}

	#nonce()             {
		// 4 zero bytes, then the counter as u64be (well below 2^53 in practice).
		const nonce = new Uint8Array(12);
		let n = this.#n++;
		for (let i = 11; i >= 4 && n > 0; i--) {
			nonce[i] = n % 256;
			n = Math.floor(n / 256);
		}
		return nonce;
	}

	seal(plaintext            )             {
		return chacha20poly1305Seal(this.#key, this.#nonce(), plaintext);
	}

	/** Opens the next record; throws on a bad tag. */
	open(ciphertext            )             {
		const pt = chacha20poly1305Open(this.#key, this.#nonce(), ciphertext);
		if (!pt) throw new NoiseError("noise: record failed to decrypt");
		return pt;
	}
}

/** The keys a completed handshake yields. */
                            
	                        
	                
	                        
	                
	                                                  
	                          
 

/** The client side of the handshake, between its two messages. */
                                       
	                                                                                                    
	                                
	                                                                              
	                                        
 

/** Noise symmetric state (h, ck) as controlbase keeps it. */
class SymmetricState {
	h            ;
	ck            ;

	constructor() {
		this.h = blake2s(textEncoder.encode(NOISE_PROTOCOL_NAME));
		this.ck = this.h;
	}

	mixHash(data            )       {
		this.h = blake2s([this.h, data]);
	}

	/** MixKey(DH(priv, pub)); returns the single-use key. */
	mixDH(priv            , pub            )             {
		const dh = x25519(priv, pub);
		// A low-order public key gives all zeros; Go's curve25519.X25519 refuses it.
		if (dh.every((b) => b === 0)) throw new NoiseError("noise: low-order public key");
		const [ck, k] = hkdfBlake2s(this.ck, dh, 2);
		this.ck = ck ;
		return k ;
	}

	encryptAndHash(key            , plaintext            )             {
		const ct = chacha20poly1305Seal(key, new Uint8Array(12), plaintext, this.h);
		this.mixHash(ct);
		return ct;
	}

	decryptAndHash(key            , ciphertext            )             {
		const pt = chacha20poly1305Open(key, new Uint8Array(12), ciphertext, this.h);
		if (!pt) throw new NoiseError("noise: handshake response failed to decrypt");
		this.mixHash(ciphertext);
		return pt;
	}

	split()                           {
		const [k1, k2] = hkdfBlake2s(this.ck, EMPTY, 2);
		return [k1 , k2 ];
	}
}

/**
 * Starts the client handshake (IK: -> e, es, s, ss; <- e, ee, se).
 * machinePrivateKey and controlPublicKey are raw 32-byte X25519 keys.
 */
export function noiseClientHandshake(
	machinePrivateKey            ,
	controlPublicKey            ,
	protocolVersion        ,
	ephemeralPrivateKey             = randomBytes(32),
)                       {
	const s = new SymmetricState();
	s.mixHash(textEncoder.encode(NOISE_PROLOGUE_PREFIX + protocolVersion));
	s.mixHash(controlPublicKey);
	const init = new Uint8Array(INITIATION_SIZE);
	init[0] = (protocolVersion >> 8) & 0xff;
	init[1] = protocolVersion & 0xff;
	init[2] = MSG_INITIATION;
	init[3] = 0;
	init[4] = INITIATION_SIZE - 5;
	const ephPub = x25519Public(ephemeralPrivateKey);
	init.set(ephPub, 5);
	s.mixHash(ephPub);
	let k = s.mixDH(ephemeralPrivateKey, controlPublicKey);
	init.set(s.encryptAndHash(k, x25519Public(machinePrivateKey)), 37);
	k = s.mixDH(machinePrivateKey, controlPublicKey);
	init.set(s.encryptAndHash(k, EMPTY), 85);
	let used = false;
	return {
		initiation: init,
		finish(resp            )            {
			if (used) throw new NoiseError("noise: handshake already finished");
			used = true;
			if (resp.length < 3) throw new NoiseError("noise: short handshake response");
			if (resp[0] === MSG_ERROR) {
				const len = (resp[1]  << 8) | resp[2] ;
				throw new NoiseError(`noise: server error: ${textDecoder.decode(resp.subarray(3, 3 + len))}`);
			}
			if (resp[0] !== MSG_RESPONSE) throw new NoiseError(`noise: unexpected handshake message type ${resp[0]}`);
			const len = (resp[1]  << 8) | resp[2] ;
			if (len !== RESPONSE_SIZE - 3 || resp.length < RESPONSE_SIZE) throw new NoiseError(`noise: wrong response length ${len}`);
			const re = resp.subarray(3, 35);
			s.mixHash(re);
			s.mixDH(ephemeralPrivateKey, re);
			const k2 = s.mixDH(machinePrivateKey, re);
			s.decryptAndHash(k2, resp.subarray(35, 51));
			const [tx, rx] = s.split();
			return { tx: new NoiseCipher(tx), rx: new NoiseCipher(rx), handshakeHash: s.h };
		},
	};
}

/** Seals data into records, split at MAX_PLAINTEXT_SIZE, concatenated. */
export function sealRecords(tx             , data            )             {
	const parts               = [];
	for (let off = 0; off < data.length; off += MAX_PLAINTEXT_SIZE) {
		const ct = tx.seal(data.subarray(off, off + MAX_PLAINTEXT_SIZE));
		const hdr = Uint8Array.of(MSG_RECORD, ct.length >> 8, ct.length & 0xff);
		parts.push(hdr, ct);
	}
	return parts.length === 2 ? concatBytes(parts[0] , parts[1] ) : concatBytes(...parts);
}

/** Splits a byte stream into messages [type][u16be len][body]. */
export class NoiseFrameReader {
	#buf             = EMPTY;

	push(chunk            )       {
		this.#buf = this.#buf.length ? concatBytes(this.#buf, chunk) : chunk;
	}

	/** Bytes waiting. */
	get buffered()         {
		return this.#buf.length;
	}

	/** The next whole message (header included), or null. Throws on an oversized one. */
	next()                    {
		const b = this.#buf;
		if (b.length < 3) return null;
		const total = 3 + ((b[1]  << 8) | b[2] );
		if (total > MAX_MESSAGE_SIZE) throw new NoiseError(`noise: message of ${total} bytes`);
		if (b.length < total) return null;
		const msg = b.subarray(0, total);
		this.#buf = b.length === total ? EMPTY : b.subarray(total);
		return msg;
	}
}

/** tailcfg.EarlyNoise. */
                             
	                                                                                   
	                          
	                       
 

/** A WebSocket constructor: the global one, or e.g. undici's in Node. */
                                                                                                 

                                   
	                                                                       
	            
	                                       
	                              
	                                                      
	                             
	                                                              
	                        
	                                                           
	                                 
	                                              
	                 
	                     
 

/**
 * An established control channel: a reliable, ordered byte stream under
 * HTTP/2. Assign ondata/onclose right after dialNoise() resolves; bytes are
 * queued until ondata is set.
 */
export class NoiseConn {
	         #ws           ;
	         #tx             ;
	         #rx             ;
	         #reader                  ;
	#ondata                                      = null;
	#pending               = [];
	#closed = false;
	/** Plaintext held while looking for the early payload. */
	#head                    = EMPTY;
	#earlyResolve                                 ;
	#earlyReject                     ;

	/** Resolves with the early payload, or null when the server starts HTTP/2 without one. */
	         earlyPayload                            ;
	         handshakeHash            ;
	         protocolVersion        ;
	/** Called once when the channel ends; err unset after close(). */
	onclose                                 = null;

	/** @internal Use dialNoise(). */
	constructor(ws           , keys           , reader                  , protocolVersion        ) {
		this.#ws = ws;
		this.#tx = keys.tx;
		this.#rx = keys.rx;
		this.#reader = reader;
		this.handshakeHash = keys.handshakeHash;
		this.protocolVersion = protocolVersion;
		this.earlyPayload = new Promise((resolve, reject) => {
			this.#earlyResolve = resolve;
			this.#earlyReject = reject;
		});
		this.earlyPayload.catch(() => {});
		ws.onmessage = (ev              ) => this.#onMessage(ev.data);
		ws.onclose = (ev            ) => this.#end(new NoiseError(`noise: WebSocket closed (${ev.code}${ev.reason ? " " + ev.reason : ""})`));
		ws.onerror = () => this.#end(new NoiseError("noise: WebSocket error"));
	}

	set ondata(fn                                     ) {
		this.#ondata = fn;
		if (fn && this.#pending.length) {
			const p = this.#pending;
			this.#pending = [];
			for (const d of p) fn(d);
		}
	}

	get ondata()                                      {
		return this.#ondata;
	}

	get closed()          {
		return this.#closed;
	}

	/** Called by dialNoise() with bytes that arrived with the handshake response. */
	drain()       {
		this.#process();
	}

	/** Sends bytes (sealed into records, one WebSocket message per call). */
	write(data            )       {
		if (this.#closed) return;
		if (!data.length) return;
		this.#ws.send(sealRecords(this.#tx, data)                           );
	}

	close()       {
		if (this.#closed) return;
		this.#closed = true;
		this.#earlyReject(new NoiseError("noise: closed"));
		try {
			this.#ws.close(1000);
		} catch {
			// already closing
		}
		this.onclose?.();
	}

	#onMessage(data         )       {
		if (this.#closed) return;
		const bytes = toBytes(data);
		if (!bytes) return;
		this.#reader.push(bytes);
		this.#process();
	}

	#process()       {
		try {
			for (let msg = this.#reader.next(); msg && !this.#closed; msg = this.#reader.next()) {
				if (msg[0] !== MSG_RECORD) throw new NoiseError(`noise: unexpected message type ${msg[0]}`);
				this.#plaintext(this.#rx.open(msg.subarray(3)));
			}
		} catch (e) {
			this.#end(e         );
		}
	}

	#plaintext(pt            )       {
		if (this.#head) {
			const head = this.#head.length ? concatBytes(this.#head, pt) : pt;
			if (head.length < 9) {
				this.#head = head;
				return;
			}
			const early = EARLY_MAGIC.every((b, i) => head[i] === b);
			if (!early) {
				this.#head = null;
				this.#earlyResolve(null);
				this.#deliver(head);
				return;
			}
			const len = ((head[5]  << 24) | (head[6]  << 16) | (head[7]  << 8) | head[8] ) >>> 0;
			if (len > 10 << 20) throw new NoiseError("noise: early payload too large");
			if (head.length < 9 + len) {
				this.#head = head;
				return;
			}
			this.#head = null;
			let payload            ;
			try {
				payload = JSON.parse(textDecoder.decode(head.subarray(9, 9 + len)))              ;
			} catch {
				throw new NoiseError("noise: bad early payload");
			}
			this.#earlyResolve(payload);
			if (head.length > 9 + len) this.#deliver(head.subarray(9 + len));
			return;
		}
		this.#deliver(pt);
	}

	#deliver(data            )       {
		if (this.#ondata) this.#ondata(data);
		else this.#pending.push(data);
	}

	#end(err       )       {
		if (this.#closed) return;
		this.#closed = true;
		this.#earlyReject(err);
		try {
			this.#ws.close();
		} catch {
			// already closed
		}
		this.onclose?.(err);
	}
}

/** Opens the WebSocket, runs the handshake and returns the channel. */
export function dialNoise(opts                  )                     {
	const WS = opts.WebSocket ?? (globalThis.WebSocket                                    );
	if (!WS) return Promise.reject(new NoiseError("noise: no WebSocket implementation"));
	if (opts.signal?.aborted) return Promise.reject(opts.signal.reason);
	const hs = noiseClientHandshake(opts.machinePrivateKey, opts.controlPublicKey, opts.protocolVersion);
	const url = new URL(opts.url);
	url.searchParams.set(HANDSHAKE_PARAM, base64(hs.initiation));
	return new Promise           ((resolve, reject) => {
		let ws           ;
		try {
			ws = new WS(url.toString(), [CONTROL_SUBPROTOCOL]);
		} catch (e) {
			reject(e);
			return;
		}
		ws.binaryType = "arraybuffer";
		const reader = new NoiseFrameReader();
		let settled = false;
		const fail = (err       ) => {
			if (settled) return;
			settled = true;
			clearTimeout(timer);
			opts.signal?.removeEventListener("abort", onAbort);
			ws.onopen = ws.onmessage = ws.onclose = ws.onerror = null;
			try {
				ws.close();
			} catch {
				// not open
			}
			reject(err);
		};
		const onAbort = () => fail(opts.signal .reason ?? new NoiseError("noise: aborted"));
		opts.signal?.addEventListener("abort", onAbort, { once: true });
		const timer = setTimeout(() => fail(new NoiseError("noise: handshake timed out")), opts.timeout ?? 30000);
		ws.onerror = () => fail(new NoiseError(`noise: WebSocket to ${opts.url} failed`));
		ws.onclose = (ev            ) => fail(new NoiseError(`noise: WebSocket closed during handshake (${ev.code}${ev.reason ? " " + ev.reason : ""})`));
		ws.onmessage = (ev              ) => {
			const bytes = toBytes(ev.data);
			if (!bytes || settled) return;
			reader.push(bytes);
			let msg                   ;
			try {
				msg = reader.next();
				if (!msg) return;
				if (msg[0] === MSG_RESPONSE || msg[0] === MSG_ERROR) {
					const keys = hs.finish(msg);
					settled = true;
					clearTimeout(timer);
					opts.signal?.removeEventListener("abort", onAbort);
					const conn = new NoiseConn(ws, keys, reader, opts.protocolVersion);
					resolve(conn);
					// Records that came with the response are processed once the
					// caller has had a chance to attach handlers (they queue anyway).
					queueMicrotask(() => conn.drain());
					return;
				}
				throw new NoiseError(`noise: unexpected handshake message type ${msg[0]}`);
			} catch (e) {
				fail(e         );
			}
		};
	});
}

function toBytes(data         )                    {
	if (data instanceof ArrayBuffer) return new Uint8Array(data);
	if (ArrayBuffer.isView(data)) return new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
	return null; // text frames and Blobs are not part of the protocol
}

/** Standard base64 with padding. */
export function base64(b            )         {
	let s = "";
	for (let i = 0; i < b.length; i++) s += String.fromCharCode(b[i] );
	return btoa(s);
}
