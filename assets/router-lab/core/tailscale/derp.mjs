// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// DERP client over WebSocket (Tailscale's relay; derp/derp_client.go):
// wss://<host>/derp with subprotocol "derp", binary messages carrying
// [type u8][len u32be][payload] frames that may span or share messages.
// Login is ServerKey (magic + server key) -> ClientInfo (our node key +
// nonce + naclbox(JSON)) -> ServerInfo (nonce + naclbox(JSON)); then
// SendPacket / RecvPacket (v2: source key + packet), KeepAlive, Ping/Pong,
// NotePreferred, PeerGone, PeerPresent, Health and Restarting. Reconnects
// with jittered exponential backoff until close().

import { ChunkQueue, widenConnectAttempts } from "./bytes.mjs";
import { naclBoxBeforeNm, naclBoxOpenAfterNm, naclBoxSealAfterNm, randomBytes, x25519Public } from "./crypto.mjs";

export const DERP_MAGIC = new Uint8Array([0x44, 0x45, 0x52, 0x50, 0xf0, 0x9f, 0x94, 0x91]); // "DERP🔑"
export const DERP_PROTOCOL_VERSION = 2;
export const DERP_MAX_PACKET_SIZE = 64 << 10;

export const FRAME_SERVER_KEY = 0x01;
export const FRAME_CLIENT_INFO = 0x02;
export const FRAME_SERVER_INFO = 0x03;
export const FRAME_SEND_PACKET = 0x04;
export const FRAME_RECV_PACKET = 0x05;
export const FRAME_KEEP_ALIVE = 0x06;
export const FRAME_NOTE_PREFERRED = 0x07;
export const FRAME_PEER_GONE = 0x08;
export const FRAME_PEER_PRESENT = 0x09;
export const FRAME_FORWARD_PACKET = 0x0a;
export const FRAME_WATCH_CONNS = 0x10;
export const FRAME_CLOSE_PEER = 0x11;
export const FRAME_PING = 0x12;
export const FRAME_PONG = 0x13;
export const FRAME_HEALTH = 0x14;
export const FRAME_RESTARTING = 0x15;

export const PEER_GONE_DISCONNECTED = 0x00;
export const PEER_GONE_NOT_HERE = 0x01;

const HEADER = 5;
const KEY_LEN = 32;
const NONCE_LEN = 24;
const MAX_FRAME = 1 << 20;
/** The longest "restarting" delay taken from a server, ms. */
const MAX_RESTART_DELAY = 60_000;
const MAX_MESSAGE = 16 << 10;

                                                                                        

// The part of the WHATWG WebSocket the client uses.
                                
	                   
	                            
	                                
	                             
	                                            
	                                       
	                                                    
	                                                                   
	                                        
 

                                                                                                         

                                 
	                 
	                                   
	                               
	                     
 

                                    
	                                                      
	            
	                                                                 
	                                                             
	                        
	                                     
	                       
	                                     
	                            
	                                                            
	                                                       
	                                                      
	                                                        
	                                           
	                                                           
	                                     
	                                                                       
	                    
	                
	                    
	                                       
	                                        
	                                                                       
	                                                    
	                     
	                                                                         
	                           
	                                       
	                 
 

export class DerpClient {
	         publicKey            ;
	         #urls          ;
	#urlIndex = 0;
	#priv            ;
	#opts                   ;
	#WS                          ;
	#ws                       = null;
	#state            = "idle";
	#serverKey                    = null;
	#serverInfo                        = null;
	#shared                    = null;
	#loggedIn = false; // ClientInfo sent
	#preferred         ;
	#closed = false;
	#attempt = 0;
	#nextDelay = -1;
	#reconnectTimer                                           ;
	#watchdog                                           ;
	#lastRecv = 0;
	// Partial frame carried over between messages.
	#rest = new ChunkQueue();
	// Blob messages (a WebSocket that ignores binaryType) are read in order.
	#blobChain                = Promise.resolve();
	#pings = new Map                                                                                       ();
	#waiters                                                        = [];

	constructor(opts                   ) {
		if (opts.privateKey.length !== 32) throw new Error("derp: private key must be 32 bytes");
		const WS = opts.WebSocket ?? (globalThis                                            ).WebSocket;
		if (!WS) throw new Error("derp: no WebSocket implementation");
		this.#WS = WS;
		this.#opts = opts;
		this.#urls = [opts.url, ...(opts.fallbackURLs ?? [])];
		this.#priv = opts.privateKey.slice();
		this.publicKey = x25519Public(this.#priv);
		this.#preferred = !!opts.preferred;
		widenConnectAttempts();
	}

	get state()            {
		return this.#state;
	}

	// The server it connects to (or last tried).
	get url()         {
		return this.#urls[this.#urlIndex] ;
	}

	// The server's key, from the last ServerKey frame.
	get serverKey()                    {
		return this.#serverKey;
	}

	get serverInfo()                        {
		return this.#serverInfo;
	}

	// Starts connecting (once); reconnects on its own after that.
	start()       {
		if (this.#closed || this.#ws || this.#reconnectTimer !== undefined) return;
		this.#open();
	}

	// Resolves once logged in (ServerInfo received); rejects on close() or
	// after timeoutMs.
	ready(timeoutMs = 0)                {
		if (this.#state === "connected") return Promise.resolve();
		if (this.#closed) return Promise.reject(new Error("derp: closed"));
		this.start();
		return new Promise((resolve, reject) => {
			let timer                                           ;
			// The timer goes as soon as the wait ends (it kept a process alive for the whole timeout).
			const w = {
				resolve: () => { clearTimeout(timer); resolve(); },
				reject: (e       ) => { clearTimeout(timer); reject(e); },
			};
			this.#waiters.push(w);
			if (timeoutMs > 0) {
				timer = setTimeout(() => {
					const i = this.#waiters.indexOf(w);
					if (i >= 0) {
						this.#waiters.splice(i, 1);
						reject(new Error(`derp: not connected after ${timeoutMs} ms`));
					}
				}, timeoutMs);
			}
		});
	}

	// Sends a packet to the node with key dst. Returns false when it was
	// dropped (not logged in, too large, or too much buffered).
	send(dst            , packet            )          {
		const ws = this.#ws;
		if (!ws || !this.#loggedIn || ws.readyState !== 1) return false;
		if (dst.length !== KEY_LEN || packet.length > DERP_MAX_PACKET_SIZE) return false;
		if (ws.bufferedAmount > (this.#opts.maxBufferedAmount ?? 4 << 20)) return false;
		const len = KEY_LEN + packet.length;
		const f = new Uint8Array(HEADER + len);
		f[0] = FRAME_SEND_PACKET;
		putU32BE(f, 1, len);
		f.set(dst, HEADER);
		f.set(packet, HEADER + KEY_LEN);
		if (f.length <= MAX_MESSAGE) return this.#write(f);
		// Servers read messages with a 32 KiB limit (coder/websocket's
		// default); frames may span messages, so split.
		for (let o = 0; o < f.length; o += MAX_MESSAGE) {
			if (!this.#write(f.subarray(o, o + MAX_MESSAGE))) return false;
		}
		return true;
	}

	// Whether this is our home DERP; sent now and on every login.
	notePreferred(preferred         )       {
		this.#preferred = preferred;
		if (this.#loggedIn) this.#sendNotePreferred();
	}

	// Round trip to the server (Ping/Pong), in ms.
	ping(timeoutMs = 5000)                  {
		if (!this.#loggedIn) return Promise.reject(new Error("derp: not connected"));
		const data = randomBytes(8);
		const key = hex(data);
		return new Promise((resolve, reject) => {
			const timer = setTimeout(() => {
				this.#pings.delete(key);
				reject(new Error("derp: ping timeout"));
			}, timeoutMs);
			this.#pings.set(key, {
				start: Date.now(),
				resolve: (rtt) => {
					clearTimeout(timer);
					resolve(rtt);
				},
				reject: (e) => {
					clearTimeout(timer);
					reject(e);
				},
			});
			this.#write(frame(FRAME_PING, data));
		});
	}

	close()       {
		if (this.#closed) return;
		this.#closed = true;
		if (this.#reconnectTimer !== undefined) clearTimeout(this.#reconnectTimer);
		this.#reconnectTimer = undefined;
		this.#teardown("closed");
		this.#setState("closed");
		const err = new Error("derp: closed");
		for (const w of this.#waiters.splice(0)) w.reject(err);
		this.#priv.fill(0);
	}

	// --- connection ---

	#open()       {
		this.#setState("connecting", this.url);
		let ws               ;
		try {
			ws = new this.#WS(this.url, ["derp"]);
		} catch (err) {
			this.#lost(`connect failed: ${String(err)}`);
			return;
		}
		ws.binaryType = "arraybuffer";
		this.#ws = ws;
		this.#rest.clear();
		this.#loggedIn = false;
		this.#serverKey = null;
		this.#shared = null;
		this.#lastRecv = Date.now();
		this.#armWatchdog();
		ws.onopen = () => {
			if (this.#ws === ws) this.#log("websocket open");
		};
		ws.onmessage = (ev) => {
			if (this.#ws !== ws) return;
			const d = ev.data;
			if (d instanceof ArrayBuffer) this.#feed(new Uint8Array(d));
			else if (ArrayBuffer.isView(d)) this.#feed(new Uint8Array(d.buffer, d.byteOffset, d.byteLength));
			else if (typeof Blob !== "undefined" && d instanceof Blob) {
				this.#blobChain = this.#blobChain.then(async () => {
					const b = new Uint8Array(await d.arrayBuffer());
					if (this.#ws === ws) this.#feed(b);
				});
			} else this.#lost("non-binary message");
		};
		ws.onerror = () => {
			if (this.#ws === ws) this.#log("websocket error");
		};
		ws.onclose = (ev) => {
			if (this.#ws !== ws) return;
			this.#ws = null;
			this.#lost(`websocket closed${ev?.code ? ` (${ev.code}${ev.reason ? ` ${ev.reason}` : ""})` : ""}`);
		};
	}

	#teardown(reason        )       {
		const ws = this.#ws;
		this.#ws = null;
		this.#loggedIn = false;
		this.#rest.clear();
		if (this.#watchdog !== undefined) clearTimeout(this.#watchdog);
		this.#watchdog = undefined;
		if (ws) {
			ws.onopen = ws.onmessage = ws.onerror = ws.onclose = null;
			try {
				ws.close(1000, reason.slice(0, 100));
			} catch {
				// already closed
			}
		}
		const err = new Error(`derp: ${reason}`);
		for (const p of this.#pings.values()) p.reject(err);
		this.#pings.clear();
	}

	// The connection failed or dropped: back off and reconnect.
	#lost(reason        )       {
		if (this.#closed) return;
		const wasUp = this.#state === "connected";
		this.#teardown(reason);
		this.#log(reason);
		// A server that would not log us in: the region's next one.
		if (!wasUp && this.#urls.length > 1) this.#urlIndex = (this.#urlIndex + 1) % this.#urls.length;
		this.#setState("disconnected", reason);
		if (this.#opts.reconnect === false) return;
		let delay = this.#nextDelay;
		this.#nextDelay = -1;
		if (delay < 0) {
			const min = this.#opts.minBackoff ?? 500;
			const max = this.#opts.maxBackoff ?? 30_000;
			const base = Math.min(max, min * 2 ** Math.min(this.#attempt, 16));
			delay = base / 2 + Math.random() * (base / 2);
		}
		this.#attempt++;
		this.#reconnectTimer = setTimeout(() => {
			this.#reconnectTimer = undefined;
			if (!this.#closed) this.#open();
		}, delay);
	}

	#armWatchdog()       {
		const timeout = this.#opts.readTimeout ?? 120_000;
		if (timeout <= 0) return;
		const check = () => {
			this.#watchdog = undefined;
			if (!this.#ws) return;
			const idle = Date.now() - this.#lastRecv;
			if (idle >= timeout) this.#lost(`no data for ${Math.round(idle / 1000)} s`);
			else this.#watchdog = setTimeout(check, timeout - idle);
		};
		this.#watchdog = setTimeout(check, timeout);
	}

	#write(f            )          {
		try {
			this.#ws .send(f);
			return true;
		} catch (err) {
			this.#lost(`send failed: ${String(err)}`);
			return false;
		}
	}

	#setState(s           , detail         )       {
		if (this.#state === s && s !== "disconnected") return;
		this.#state = s;
		try {
			this.#opts.onState?.(s, detail);
		} catch (err) {
			this.#log(`onState threw: ${String(err)}`);
		}
	}

	#log(msg        )       {
		this.#opts.log?.(`derp ${this.url}: ${msg}`);
	}

	// --- frames ---

	#feed(chunk            )       {
		this.#lastRecv = Date.now();
		const ws = this.#ws;
		const q = this.#rest;
		if (!q.length) {
			// Whole frames in this message are handled in place; a partial one waits in the queue.
			let p = 0;
			while (chunk.length - p >= HEADER) {
				const len = u32BE(chunk, p + 1);
				if (len > MAX_FRAME) return this.#lost(`frame of ${len} bytes`);
				if (chunk.length - p - HEADER < len) break;
				const type = chunk[p] ;
				const payload = chunk.subarray(p + HEADER, p + HEADER + len);
				p += HEADER + len;
				this.#frame(type, payload);
				if (this.#ws !== ws || !ws) return; // dropped while handling
			}
			if (p < chunk.length) q.push(chunk.subarray(p));
			return;
		}
		// A frame spread over messages is copied once, when it is complete.
		q.push(chunk);
		while (q.length >= HEADER) {
			const len = u32BE(q.peek(HEADER), 1);
			if (len > MAX_FRAME) return this.#lost(`frame of ${len} bytes`);
			if (q.length - HEADER < len) break;
			const f = q.take(HEADER + len);
			this.#frame(f[0] , f.subarray(HEADER));
			if (this.#ws !== ws || !ws) return;
		}
	}

	#frame(type        , b            )       {
		if (!this.#serverKey) {
			if (type !== FRAME_SERVER_KEY || b.length < DERP_MAGIC.length + KEY_LEN || !prefixEq(b, DERP_MAGIC)) {
				this.#lost("invalid server greeting");
				return;
			}
			this.#serverKey = b.slice(DERP_MAGIC.length, DERP_MAGIC.length + KEY_LEN);
			this.#shared = naclBoxBeforeNm(this.#serverKey, this.#priv);
			this.#sendClientInfo();
			return;
		}
		switch (type) {
			case FRAME_RECV_PACKET: {
				if (b.length < KEY_LEN) return;
				try {
					this.#opts.onPacket?.(b.subarray(0, KEY_LEN), b.subarray(KEY_LEN));
				} catch (err) {
					this.#log(`onPacket threw: ${String(err)}`);
				}
				return;
			}
			case FRAME_KEEP_ALIVE:
				return;
			case FRAME_PING:
				if (b.length >= 8) this.#write(frame(FRAME_PONG, b.subarray(0, 8)));
				return;
			case FRAME_PONG: {
				if (b.length < 8) return;
				const key = hex(b.subarray(0, 8));
				const p = this.#pings.get(key);
				if (p) {
					this.#pings.delete(key);
					p.resolve(Date.now() - p.start);
				}
				return;
			}
			case FRAME_SERVER_INFO:
				this.#serverInfoFrame(b);
				return;
			case FRAME_PEER_GONE:
				if (b.length >= KEY_LEN) this.#opts.onPeerGone?.(b.slice(0, KEY_LEN), b.length > KEY_LEN ? b[KEY_LEN]  : PEER_GONE_DISCONNECTED);
				return;
			case FRAME_PEER_PRESENT:
				if (b.length >= KEY_LEN) this.#opts.onPeerPresent?.(b.slice(0, KEY_LEN));
				return;
			case FRAME_HEALTH: {
				const problem = new TextDecoder().decode(b);
				this.#log(problem ? `health: ${problem}` : "healthy");
				this.#opts.onHealth?.(problem);
				return;
			}
			case FRAME_RESTARTING: {
				if (b.length < 8) return;
				// The server's hint, within reason (a bad one must not park the client for days).
				const reconnectIn = Math.min(u32BE(b, 0), MAX_RESTART_DELAY);
				this.#log(`server restarting, reconnect in ${reconnectIn} ms (try for ${u32BE(b, 4)} ms)`);
				this.#nextDelay = reconnectIn;
				this.#attempt = 0;
				return;
			}
			default:
				return;
		}
	}

	#sendClientInfo()       {
		const info                          = { version: DERP_PROTOCOL_VERSION, CanAckPings: true };
		if (this.#opts.appName) info.AppName = this.#opts.appName;
		const json = new TextEncoder().encode(JSON.stringify(info));
		const nonce = randomBytes(NONCE_LEN);
		const box = naclBoxSealAfterNm(this.#shared , nonce, json);
		const payload = new Uint8Array(KEY_LEN + NONCE_LEN + box.length);
		payload.set(this.publicKey);
		payload.set(nonce, KEY_LEN);
		payload.set(box, KEY_LEN + NONCE_LEN);
		if (this.#write(frame(FRAME_CLIENT_INFO, payload))) this.#loggedIn = true;
	}

	#serverInfoFrame(b            )       {
		if (b.length < NONCE_LEN) {
			this.#lost("short server info");
			return;
		}
		const msg = naclBoxOpenAfterNm(this.#shared , b.subarray(0, NONCE_LEN), b.subarray(NONCE_LEN));
		if (!msg) {
			this.#lost("server info does not open");
			return;
		}
		try {
			this.#serverInfo = JSON.parse(new TextDecoder().decode(msg))                  ;
		} catch {
			this.#serverInfo = {};
		}
		this.#attempt = 0;
		if (this.#preferred) this.#sendNotePreferred();
		this.#log(`connected, server key ${hex(this.#serverKey ).slice(0, 16)}`);
		this.#setState("connected");
		for (const w of this.#waiters.splice(0)) w.resolve();
	}

	#sendNotePreferred()       {
		this.#write(frame(FRAME_NOTE_PREFERRED, new Uint8Array([this.#preferred ? 1 : 0])));
	}
}

function frame(type        , payload            )             {
	const f = new Uint8Array(HEADER + payload.length);
	f[0] = type;
	putU32BE(f, 1, payload.length);
	f.set(payload, HEADER);
	return f;
}

function u32BE(b            , o        )         {
	return ((b[o]  << 24) | (b[o + 1]  << 16) | (b[o + 2]  << 8) | b[o + 3] ) >>> 0;
}

function putU32BE(b            , o        , v        )       {
	b[o] = (v >>> 24) & 0xff;
	b[o + 1] = (v >>> 16) & 0xff;
	b[o + 2] = (v >>> 8) & 0xff;
	b[o + 3] = v & 0xff;
}

function prefixEq(b            , p            )          {
	for (let i = 0; i < p.length; i++) if (b[i] !== p[i]) return false;
	return true;
}

function hex(b            )         {
	let s = "";
	for (let i = 0; i < b.length; i++) s += b[i] .toString(16).padStart(2, "0");
	return s;
}
