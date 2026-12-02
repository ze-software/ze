// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// A minimal HTTP/2 client (RFC 9113) over any reliable byte stream, for the
// Tailscale control protocol (control.ts), which speaks HTTP/2 inside its
// Noise channel. It covers what a client sending requests needs: SETTINGS,
// flow control both ways, concurrent streams, streaming response bodies,
// PING, GOAWAY and RST_STREAM. No server push, priorities or upgrades.

import { HpackDecoder, HpackEncoder, HpackError,                  } from "./control-hpack.mjs";

                                                      

/** The byte stream under the connection. */
                              
	                                           
	                              
	                                                                        
	              
 

/** One request. */
                                
	                                                     
	                
	                                           
	             
	                                                  
	                  
	                       
	                
	                                              
	                                                          
	                           
	                                                                                          
	                     
 

/** A response whose body streams as it arrives. */
                             
	               
	                       
	                                                        
	                                         
	                                                                              
	                                 
	                            
	                             
	                        
	                                
 

                            
	                                                                               
	                      
	                                                        
	                          
	                    
	                               
 

/** HTTP/2 error codes (RFC 9113 7). */
export const H2_ERRORS = {
	NO_ERROR: 0,
	PROTOCOL_ERROR: 1,
	INTERNAL_ERROR: 2,
	FLOW_CONTROL_ERROR: 3,
	SETTINGS_TIMEOUT: 4,
	STREAM_CLOSED: 5,
	FRAME_SIZE_ERROR: 6,
	REFUSED_STREAM: 7,
	CANCEL: 8,
	COMPRESSION_ERROR: 9,
	CONNECT_ERROR: 10,
	ENHANCE_YOUR_CALM: 11,
	INADEQUATE_SECURITY: 12,
	HTTP_1_1_REQUIRED: 13,
}         ;

/** A connection or stream error. */
export class H2Error extends Error {
	         name = "H2Error";
	/** HTTP/2 error code (H2_ERRORS). */
	         code        ;
	/** The request never reached the server's application and may be sent again (GOAWAY, REFUSED_STREAM, a connection closed before it was sent). */
	         retryable         ;

	constructor(message        , code         = H2_ERRORS.INTERNAL_ERROR, retryable = false) {
		super(message);
		this.code = code;
		this.retryable = retryable;
	}
}

const PREFACE = new TextEncoder().encode("PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n");
const textDecoder = new TextDecoder();
const textEncoder = new TextEncoder();

// Frame types
const DATA = 0x0;
const HEADERS = 0x1;
const PRIORITY = 0x2;
const RST_STREAM = 0x3;
const SETTINGS = 0x4;
const PUSH_PROMISE = 0x5;
const PING = 0x6;
const GOAWAY = 0x7;
const WINDOW_UPDATE = 0x8;
const CONTINUATION = 0x9;

// Flags
const END_STREAM = 0x1;
const ACK = 0x1;
const END_HEADERS = 0x4;
const PADDED = 0x8;
const PRIORITY_FLAG = 0x20;

// Settings
const S_HEADER_TABLE_SIZE = 0x1;
const S_ENABLE_PUSH = 0x2;
const S_MAX_CONCURRENT_STREAMS = 0x3;
const S_INITIAL_WINDOW_SIZE = 0x4;
const S_MAX_FRAME_SIZE = 0x5;

const DEFAULT_WINDOW = 65535;
const MAX_WINDOW = 0x7fffffff;
const OUR_MAX_FRAME = 16384;
/** The largest header block (HEADERS and its CONTINUATION frames) accepted; real ones are well under 1 KiB. */
export const MAX_HEADER_BLOCK = 64 << 10;

                  
	           
	                                                         
	                   
	                                       
	                   
	                                                                 
	                    
	                 
	                   
	                 
	                     
	                                     
	                                
	                   
	                     
	              
	                    
	                          
	                    
	                                 
	                           
	                             
	                                
 

/** One HTTP/2 client connection. Feed it the server's bytes with receive(). */
export class H2Connection {
	         #t             ;
	         #log                       ;
	         #enc = new HpackEncoder();
	         #dec = new HpackDecoder();
	         #streams = new Map                ();
	         #streamWindow        ;
	         #connWindowTarget        ;
	#buf             = new Uint8Array(0);
	#nextId = 1;
	#peerInitialWindow = DEFAULT_WINDOW;
	#peerMaxFrame = 16384;
	#peerMaxStreams = Infinity;
	#connSendWindow = DEFAULT_WINDOW;
	#connRecvWindow        ;
	#connRecvUnacked = 0;
	/** Header block being collected across CONTINUATION frames. */
	#hdrStream = 0;
	#hdrEndStream = false;
	#hdrChunks               = [];
	/** Bytes in #hdrChunks: a block may not grow past MAX_HEADER_BLOCK. */
	#hdrBytes = 0;
	#goaway = false;
	#closed = false;
	#closeError               = null;
	#waiting                 = [];
	#pings = new Map                                                             ();
	#readyResolve             ;

	/** Resolves when the server's first SETTINGS frame has arrived. */
	         ready               ;
	/** Called once when the connection ends; err is unset for an orderly close. */
	onclose                                 = null;

	constructor(transport             , opts            = {}) {
		this.#t = transport;
		this.#log = opts.logger ?? (() => {});
		this.#streamWindow = Math.min(opts.streamWindow ?? 4 << 20, MAX_WINDOW);
		this.#connWindowTarget = Math.min(opts.connectionWindow ?? 16 << 20, MAX_WINDOW);
		this.#connRecvWindow = this.#connWindowTarget;
		this.ready = new Promise((r) => (this.#readyResolve = r));
		// Preface, SETTINGS and the connection window in one write.
		const settings = this.#frame(SETTINGS, 0, 0, settingsPayload([
			[S_ENABLE_PUSH, 0],
			[S_INITIAL_WINDOW_SIZE, this.#streamWindow],
			[S_MAX_FRAME_SIZE, OUR_MAX_FRAME],
		]));
		const parts = [PREFACE, settings];
		if (this.#connWindowTarget > DEFAULT_WINDOW) parts.push(this.#windowUpdateFrame(0, this.#connWindowTarget - DEFAULT_WINDOW));
		this.#t.write(concat(parts));
	}

	/** The connection is closed or closing (no new requests). */
	get closed()          {
		return this.#closed || this.#goaway;
	}

	/** Number of open streams. */
	get activeStreams()         {
		return this.#streams.size;
	}

	/** Sends a request; resolves when the response headers arrive. */
	request(init               )                      {
		if (this.#closed || this.#goaway) {
			return Promise.reject(this.#closeError ?? new H2Error("h2: connection closed", H2_ERRORS.NO_ERROR, true));
		}
		if (init.signal?.aborted) return Promise.reject(init.signal.reason);
		const body = typeof init.body === "string" ? textEncoder.encode(init.body) : init.body ?? new Uint8Array(0);
		const headers                = [
			[":method", init.method ?? (init.body !== undefined ? "POST" : "GET")],
			[":scheme", init.scheme ?? "https"],
			[":authority", init.authority],
			[":path", init.path],
		];
		const extra = init.headers ?? {};
		const list                         = Array.isArray(extra) ? extra : Object.entries(extra);
		for (const [n, v] of list) {
			const name = n.toLowerCase();
			if (name === "connection" || name === "host" || name === "transfer-encoding" || name === "keep-alive") continue;
			headers.push([name, v]);
		}
		if (body.length && !headers.some(([n]) => n === "content-length")) headers.push(["content-length", String(body.length)]);
		return new Promise            ((resolve, reject) => {
			const s         = {
				id: 0,
				sendWindow: 0,
				recvWindow: this.#streamWindow,
				recvUnacked: 0,
				body,
				bodyOffset: 0,
				endSent: false,
				headersSent: false,
				pendingHeaders: headers,
				responded: false,
				remoteEnded: false,
				done: false,
				queue: [],
				wake: null,
				error: null,
				resolve,
				reject,
				onAbort: null,
				signal: init.signal,
			};
			if (init.signal) {
				s.onAbort = () => this.#cancel(s, init.signal .reason ?? new H2Error("h2: aborted", H2_ERRORS.CANCEL));
				init.signal.addEventListener("abort", s.onAbort, { once: true });
			}
			this.#open(s);
		});
	}

	/** Sends a PING and resolves with the round trip in milliseconds. */
	ping()                  {
		if (this.#closed) return Promise.reject(this.#closeError ?? new H2Error("h2: connection closed", H2_ERRORS.NO_ERROR));
		const data = new Uint8Array(8);
		crypto.getRandomValues(data);
		const key = hex(data);
		const t0 = Date.now();
		return new Promise((resolve, reject) => {
			this.#pings.set(key, { resolve: () => resolve(Date.now() - t0), reject });
			this.#send(PING, 0, 0, data);
		});
	}

	/** Sends GOAWAY and closes the transport; open streams fail. */
	close()       {
		if (this.#closed) return;
		this.#sendGoaway(H2_ERRORS.NO_ERROR, "");
		this.#shutdown(new H2Error("h2: connection closed", H2_ERRORS.NO_ERROR, false), false);
	}

	/** Tells the connection the transport has ended (err: why). */
	transportClosed(err        )       {
		if (this.#closed) return;
		this.#shutdown(err ?? new H2Error("h2: connection lost", H2_ERRORS.CONNECT_ERROR));
	}

	/** Feeds bytes read from the transport. */
	receive(chunk            )       {
		if (this.#closed) return;
		this.#buf = this.#buf.length ? concat([this.#buf, chunk]) : chunk;
		let p = 0;
		try {
			while (this.#buf.length - p >= 9) {
				const b = this.#buf;
				const len = (b[p]  << 16) | (b[p + 1]  << 8) | b[p + 2] ;
				if (len > OUR_MAX_FRAME) throw new H2Error(`h2: frame of ${len} bytes`, H2_ERRORS.FRAME_SIZE_ERROR);
				if (b.length - p < 9 + len) break;
				const type = b[p + 3] ;
				const flags = b[p + 4] ;
				const id = ((b[p + 5]  & 0x7f) << 24 | b[p + 6]  << 16 | b[p + 7]  << 8 | b[p + 8] ) >>> 0;
				const payload = b.subarray(p + 9, p + 9 + len);
				p += 9 + len;
				this.#onFrame(type, flags, id, payload);
				if (this.#closed) return;
			}
		} catch (e) {
			const err = e instanceof H2Error ? e : e instanceof HpackError
				? new H2Error(e.message, H2_ERRORS.COMPRESSION_ERROR)
				: new H2Error(String((e         )?.message ?? e), H2_ERRORS.INTERNAL_ERROR);
			this.#log(`h2: connection error: ${err.message}`);
			this.#sendGoaway(err.code, err.message);
			this.#shutdown(err);
			return;
		}
		this.#buf = p === this.#buf.length ? new Uint8Array(0) : this.#buf.slice(p);
	}

	// ---- Frames in ----

	#onFrame(type        , flags        , id        , payload            )       {
		if (this.#hdrStream && type !== CONTINUATION) throw new H2Error("h2: expected CONTINUATION", H2_ERRORS.PROTOCOL_ERROR);
		switch (type) {
			case DATA: return this.#onData(flags, id, payload);
			case HEADERS: return this.#onHeaders(flags, id, payload);
			case PRIORITY: return;
			case RST_STREAM: {
				if (!id || payload.length !== 4) throw new H2Error("h2: bad RST_STREAM", H2_ERRORS.PROTOCOL_ERROR);
				const code = u32(payload, 0);
				const s = this.#streams.get(id);
				if (s) {
					this.#fail(s, new H2Error(`h2: stream ${id} reset by server (code ${code})`, code, code === H2_ERRORS.REFUSED_STREAM && !s.responded), false);
				}
				return;
			}
			case SETTINGS: return this.#onSettings(flags, id, payload);
			case PUSH_PROMISE: throw new H2Error("h2: PUSH_PROMISE with push disabled", H2_ERRORS.PROTOCOL_ERROR);
			case PING: {
				if (id || payload.length !== 8) throw new H2Error("h2: bad PING", H2_ERRORS.PROTOCOL_ERROR);
				if (flags & ACK) {
					const cb = this.#pings.get(hex(payload));
					if (cb) {
						this.#pings.delete(hex(payload));
						cb.resolve();
					}
				} else {
					this.#send(PING, ACK, 0, payload.slice());
				}
				return;
			}
			case GOAWAY: {
				if (id || payload.length < 8) throw new H2Error("h2: bad GOAWAY", H2_ERRORS.PROTOCOL_ERROR);
				const last = u32(payload, 0) & 0x7fffffff;
				const code = u32(payload, 4);
				const debug = textDecoder.decode(payload.subarray(8));
				this.#log(`h2: GOAWAY last=${last} code=${code}${debug ? " " + debug : ""}`);
				this.#goaway = true;
				for (const s of [...this.#streams.values()]) {
					if (s.id > last || !s.headersSent) {
						this.#fail(s, new H2Error(`h2: server going away (code ${code})`, code, true), false);
					}
				}
				if (code !== H2_ERRORS.NO_ERROR) this.#closeError = new H2Error(`h2: GOAWAY code ${code}${debug ? ": " + debug : ""}`, code, true);
				this.#runWaiting();
				this.#maybeFinish();
				return;
			}
			case WINDOW_UPDATE: {
				if (payload.length !== 4) throw new H2Error("h2: bad WINDOW_UPDATE", H2_ERRORS.FRAME_SIZE_ERROR);
				const inc = u32(payload, 0) & 0x7fffffff;
				if (!id) {
					if (!inc) throw new H2Error("h2: zero WINDOW_UPDATE", H2_ERRORS.PROTOCOL_ERROR);
					this.#connSendWindow += inc;
					if (this.#connSendWindow > MAX_WINDOW) throw new H2Error("h2: connection window overflow", H2_ERRORS.FLOW_CONTROL_ERROR);
				} else {
					const s = this.#streams.get(id);
					if (!s) return;
					if (!inc) {
						this.#resetStream(s, H2_ERRORS.PROTOCOL_ERROR, new H2Error("h2: zero WINDOW_UPDATE", H2_ERRORS.PROTOCOL_ERROR));
						return;
					}
					s.sendWindow += inc;
					if (s.sendWindow > MAX_WINDOW) {
						this.#resetStream(s, H2_ERRORS.FLOW_CONTROL_ERROR, new H2Error("h2: stream window overflow", H2_ERRORS.FLOW_CONTROL_ERROR));
						return;
					}
				}
				this.#flush();
				return;
			}
			case CONTINUATION: {
				if (!this.#hdrStream || id !== this.#hdrStream) throw new H2Error("h2: unexpected CONTINUATION", H2_ERRORS.PROTOCOL_ERROR);
				this.#hdrChunks.push(payload.slice());
				this.#hdrBytes += payload.length;
				if (this.#hdrBytes > MAX_HEADER_BLOCK) throw new H2Error(`h2: header block over ${MAX_HEADER_BLOCK} bytes`, H2_ERRORS.ENHANCE_YOUR_CALM);
				if (flags & END_HEADERS) this.#endHeaderBlock();
				return;
			}
			default:
				return; // unknown frame types are ignored
		}
	}

	#onSettings(flags        , id        , payload            )       {
		if (id) throw new H2Error("h2: SETTINGS on a stream", H2_ERRORS.PROTOCOL_ERROR);
		if (flags & ACK) {
			if (payload.length) throw new H2Error("h2: SETTINGS ACK with payload", H2_ERRORS.FRAME_SIZE_ERROR);
			return;
		}
		if (payload.length % 6) throw new H2Error("h2: bad SETTINGS length", H2_ERRORS.FRAME_SIZE_ERROR);
		for (let i = 0; i < payload.length; i += 6) {
			const key = (payload[i]  << 8) | payload[i + 1] ;
			const value = u32(payload, i + 2);
			switch (key) {
				case S_HEADER_TABLE_SIZE:
					this.#enc.setMaxTableSize(value);
					break;
				case S_MAX_CONCURRENT_STREAMS:
					this.#peerMaxStreams = value;
					break;
				case S_INITIAL_WINDOW_SIZE: {
					if (value > MAX_WINDOW) throw new H2Error("h2: INITIAL_WINDOW_SIZE too large", H2_ERRORS.FLOW_CONTROL_ERROR);
					const delta = value - this.#peerInitialWindow;
					this.#peerInitialWindow = value;
					for (const s of this.#streams.values()) {
						if (!s.headersSent) continue;
						s.sendWindow += delta;
						if (s.sendWindow > MAX_WINDOW) throw new H2Error("h2: stream window overflow", H2_ERRORS.FLOW_CONTROL_ERROR);
					}
					break;
				}
				case S_MAX_FRAME_SIZE:
					if (value < 16384 || value > 0xffffff) throw new H2Error("h2: bad MAX_FRAME_SIZE", H2_ERRORS.PROTOCOL_ERROR);
					this.#peerMaxFrame = value;
					break;
				default:
					break;
			}
		}
		this.#send(SETTINGS, ACK, 0, new Uint8Array(0));
		this.#readyResolve();
		this.#flush();
	}

	#onHeaders(flags        , id        , payload            )       {
		if (!id) throw new H2Error("h2: HEADERS on stream 0", H2_ERRORS.PROTOCOL_ERROR);
		let p = 0;
		let end = payload.length;
		if (flags & PADDED) {
			const pad = payload[0] ?? 0;
			p = 1;
			end -= pad;
		}
		if (flags & PRIORITY_FLAG) p += 5;
		if (p > end) throw new H2Error("h2: bad HEADERS padding", H2_ERRORS.PROTOCOL_ERROR);
		this.#hdrStream = id;
		this.#hdrEndStream = (flags & END_STREAM) !== 0;
		this.#hdrChunks = [payload.slice(p, end)];
		this.#hdrBytes = end - p;
		if (flags & END_HEADERS) this.#endHeaderBlock();
	}

	#endHeaderBlock()       {
		const id = this.#hdrStream;
		const endStream = this.#hdrEndStream;
		const block = concat(this.#hdrChunks);
		this.#hdrStream = 0;
		this.#hdrChunks = [];
		// Decode even for streams we forgot, to keep the HPACK state in step.
		const fields = this.#dec.decode(block);
		const s = this.#streams.get(id);
		if (!s) {
			if (id >= this.#nextId || !(id & 1)) throw new H2Error(`h2: HEADERS on idle stream ${id}`, H2_ERRORS.PROTOCOL_ERROR);
			return;
		}
		if (!s.responded) {
			const status = Number(fields.find(([n]) => n === ":status")?.[1]);
			if (!Number.isInteger(status)) {
				this.#resetStream(s, H2_ERRORS.PROTOCOL_ERROR, new H2Error("h2: response without :status", H2_ERRORS.PROTOCOL_ERROR));
				return;
			}
			if (status >= 100 && status < 200) return; // interim response
			s.responded = true;
			s.resolve(this.#response(s, status, fields.filter(([n]) => !n.startsWith(":"))));
		}
		// Later blocks are trailers, which nothing here needs.
		if (endStream) this.#remoteEnd(s);
	}

	#onData(flags        , id        , payload            )       {
		if (!id) throw new H2Error("h2: DATA on stream 0", H2_ERRORS.PROTOCOL_ERROR);
		// Flow control counts the whole frame, padding included.
		this.#connRecvWindow -= payload.length;
		if (this.#connRecvWindow < 0) throw new H2Error("h2: connection window exceeded", H2_ERRORS.FLOW_CONTROL_ERROR);
		this.#creditConnection(payload.length);
		let p = 0;
		let end = payload.length;
		if (flags & PADDED) {
			const pad = payload[0] ?? 0;
			p = 1;
			end -= pad;
			if (end < p) throw new H2Error("h2: bad DATA padding", H2_ERRORS.PROTOCOL_ERROR);
		}
		const s = this.#streams.get(id);
		if (!s) {
			if (id >= this.#nextId || !(id & 1)) throw new H2Error(`h2: DATA on idle stream ${id}`, H2_ERRORS.PROTOCOL_ERROR);
			return;
		}
		if (!s.responded || s.remoteEnded) {
			this.#resetStream(s, H2_ERRORS.PROTOCOL_ERROR, new H2Error("h2: DATA before headers or after end", H2_ERRORS.PROTOCOL_ERROR));
			return;
		}
		s.recvWindow -= payload.length;
		if (s.recvWindow < 0) {
			this.#resetStream(s, H2_ERRORS.FLOW_CONTROL_ERROR, new H2Error("h2: stream window exceeded", H2_ERRORS.FLOW_CONTROL_ERROR));
			return;
		}
		// Padding is credited back at once, the data as the consumer reads it.
		this.#creditStream(s, payload.length - (end - p));
		if (end > p) {
			s.queue.push(payload.slice(p, end));
			s.wake?.();
		}
		if (flags & END_STREAM) this.#remoteEnd(s);
	}

	// ---- Streams ----

	#open(s        )       {
		if (s.done) return;
		if (this.#closed || this.#goaway) {
			this.#fail(s, this.#closeError ?? new H2Error("h2: connection closed", H2_ERRORS.NO_ERROR, true), false);
			return;
		}
		if (this.#activeOpened() >= this.#peerMaxStreams) {
			this.#waiting.push(() => this.#open(s));
			return;
		}
		if (this.#nextId > MAX_WINDOW) {
			this.#goaway = true;
			this.#fail(s, new H2Error("h2: stream ids exhausted", H2_ERRORS.NO_ERROR, true), false);
			return;
		}
		s.id = this.#nextId;
		this.#nextId += 2;
		s.sendWindow = this.#peerInitialWindow;
		this.#streams.set(s.id, s);
		const block = this.#enc.encode(s.pendingHeaders );
		s.pendingHeaders = null;
		s.headersSent = true;
		const endStream = s.body.length === 0;
		if (endStream) s.endSent = true;
		const max = this.#peerMaxFrame;
		const frames               = [];
		for (let off = 0; off < block.length || off === 0; off += max) {
			const part = block.subarray(off, off + max);
			const last = off + max >= block.length;
			const type = off === 0 ? HEADERS : CONTINUATION;
			const fl = (last ? END_HEADERS : 0) | (off === 0 && endStream ? END_STREAM : 0);
			frames.push(this.#frame(type, fl, s.id, part));
			if (last) break;
		}
		this.#t.write(concat(frames));
		this.#flush();
	}

	#activeOpened()         {
		let n = 0;
		for (const s of this.#streams.values()) if (s.headersSent) n++;
		return n;
	}

	/** Sends queued request bodies as far as the windows allow. */
	#flush()       {
		if (this.#closed) return;
		const frames               = [];
		for (const s of this.#streams.values()) {
			if (!s.headersSent || s.endSent) continue;
			while (s.bodyOffset < s.body.length) {
				const n = Math.min(s.body.length - s.bodyOffset, this.#peerMaxFrame, this.#connSendWindow, s.sendWindow);
				if (n <= 0) break;
				const chunk = s.body.subarray(s.bodyOffset, s.bodyOffset + n);
				s.bodyOffset += n;
				s.sendWindow -= n;
				this.#connSendWindow -= n;
				const last = s.bodyOffset === s.body.length;
				frames.push(this.#frame(DATA, last ? END_STREAM : 0, s.id, chunk));
				if (last) s.endSent = true;
			}
		}
		if (frames.length) this.#t.write(concat(frames));
	}

	#response(s        , status        , headers               )             {
		const body = new ReadableStream            ({
			pull: (controller)                       => {
				if (s.queue.length || s.error || s.remoteEnded) return this.#pullAgain(s, controller);
				return new Promise      ((wake) => (s.wake = () => {
					s.wake = null;
					wake();
				})).then(() => this.#pullAgain(s, controller));
			},
			cancel: (reason) => {
				if (!s.done) this.#cancel(s, reason instanceof Error ? reason : new H2Error("h2: body cancelled", H2_ERRORS.CANCEL));
			},
		}, { highWaterMark: 0 });
		const res             = {
			status,
			headers,
			header: (name) => headers.find(([n]) => n === name.toLowerCase())?.[1],
			body,
			bytes: async () => {
				const parts               = [];
				const reader = body.getReader();
				for (;;) {
					const { value, done } = await reader.read();
					if (done) break;
					parts.push(value);
				}
				return concat(parts);
			},
			text: async () => textDecoder.decode(await res.bytes()),
			json: async    () => JSON.parse(await res.text())     ,
		};
		return res;
	}

	#pullAgain(s        , controller                                             )       {
		const chunk = s.queue.shift();
		if (chunk) {
			controller.enqueue(chunk);
			this.#creditStream(s, chunk.length);
		} else if (s.error) {
			controller.error(s.error);
		} else if (s.remoteEnded) {
			controller.close();
			this.#finish(s);
		}
	}

	#creditStream(s        , n        )       {
		if (!n || s.remoteEnded || s.done) return;
		s.recvUnacked += n;
		if (s.recvUnacked >= this.#streamWindow / 2) {
			this.#send(WINDOW_UPDATE, 0, s.id, u32bytes(s.recvUnacked));
			s.recvWindow += s.recvUnacked;
			s.recvUnacked = 0;
		}
	}

	#creditConnection(n        )       {
		if (!n) return;
		this.#connRecvUnacked += n;
		if (this.#connRecvUnacked >= this.#connWindowTarget / 2) {
			this.#send(WINDOW_UPDATE, 0, 0, u32bytes(this.#connRecvUnacked));
			this.#connRecvWindow += this.#connRecvUnacked;
			this.#connRecvUnacked = 0;
		}
	}

	#remoteEnd(s        )       {
		s.remoteEnded = true;
		s.wake?.();
		if (!s.endSent) {
			// The server answered before taking the whole body: stop sending it.
			this.#send(RST_STREAM, 0, s.id, u32bytes(H2_ERRORS.NO_ERROR));
			s.endSent = true;
		}
		if (!s.queue.length) this.#finish(s);
	}

	/** The stream is over on both sides; forget it once the body is drained. */
	#finish(s        )       {
		if (s.done) return;
		if (s.queue.length && !s.error) return;
		s.done = true;
		this.#streams.delete(s.id);
		if (s.onAbort) s.signal?.removeEventListener("abort", s.onAbort);
		this.#runWaiting();
		this.#maybeFinish();
	}

	#fail(s        , err       , sendReset         , code         = H2_ERRORS.CANCEL)       {
		if (s.done) return;
		if (sendReset && s.headersSent && !this.#closed) this.#send(RST_STREAM, 0, s.id, u32bytes(code));
		s.error = err;
		s.queue.length = 0;
		if (!s.responded) s.reject(err);
		s.wake?.();
		s.done = true;
		if (s.id) this.#streams.delete(s.id);
		if (s.onAbort) s.signal?.removeEventListener("abort", s.onAbort);
		this.#runWaiting();
		this.#maybeFinish();
	}

	#resetStream(s        , code        , err       )       {
		this.#fail(s, err, true, code);
	}

	#cancel(s        , reason       )       {
		this.#fail(s, reason, true, H2_ERRORS.CANCEL);
	}

	#runWaiting()       {
		const w = this.#waiting;
		this.#waiting = [];
		for (const f of w) f();
	}

	/** After GOAWAY, closes the transport once the last stream ends. */
	#maybeFinish()       {
		if (this.#goaway && !this.#closed && this.#streams.size === 0) {
			this.#shutdown(this.#closeError ?? new H2Error("h2: server closed the connection", H2_ERRORS.NO_ERROR, true), this.#closeError !== null);
		}
	}

	#shutdown(err       , reportError = true)       {
		if (this.#closed) return;
		this.#closed = true;
		this.#closeError = err;
		for (const s of [...this.#streams.values()]) {
			const e = s.headersSent ? err : new H2Error(err.message, H2_ERRORS.NO_ERROR, true);
			this.#fail(s, e, false);
		}
		this.#runWaiting();
		for (const p of this.#pings.values()) p.reject(err);
		this.#pings.clear();
		try {
			this.#t.close();
		} catch {
			// already closed
		}
		this.#readyResolve();
		this.onclose?.(reportError ? err : undefined);
	}

	// ---- Frames out ----

	#sendGoaway(code        , debug        )       {
		if (this.#closed) return;
		const msg = textEncoder.encode(debug.slice(0, 200));
		const p = new Uint8Array(8 + msg.length);
		p.set(u32bytes(0), 0);
		p.set(u32bytes(code), 4);
		p.set(msg, 8);
		try {
			this.#send(GOAWAY, 0, 0, p);
		} catch {
			// transport gone
		}
	}

	#windowUpdateFrame(id        , inc        )             {
		return this.#frame(WINDOW_UPDATE, 0, id, u32bytes(inc));
	}

	#send(type        , flags        , id        , payload            )       {
		if (this.#closed) return;
		this.#t.write(this.#frame(type, flags, id, payload));
	}

	#frame(type        , flags        , id        , payload            )             {
		const f = new Uint8Array(9 + payload.length);
		f[0] = (payload.length >> 16) & 0xff;
		f[1] = (payload.length >> 8) & 0xff;
		f[2] = payload.length & 0xff;
		f[3] = type;
		f[4] = flags;
		f[5] = (id >>> 24) & 0x7f;
		f[6] = (id >>> 16) & 0xff;
		f[7] = (id >>> 8) & 0xff;
		f[8] = id & 0xff;
		f.set(payload, 9);
		return f;
	}
}

function settingsPayload(list                    )             {
	const p = new Uint8Array(list.length * 6);
	list.forEach(([k, v], i) => {
		p[i * 6] = k >> 8;
		p[i * 6 + 1] = k & 0xff;
		p.set(u32bytes(v), i * 6 + 2);
	});
	return p;
}

function u32(b            , p        )         {
	return ((b[p]  << 24) | (b[p + 1]  << 16) | (b[p + 2]  << 8) | b[p + 3] ) >>> 0;
}

function u32bytes(v        )             {
	return Uint8Array.of((v >>> 24) & 0xff, (v >>> 16) & 0xff, (v >>> 8) & 0xff, v & 0xff);
}

function hex(b            )         {
	let s = "";
	for (let i = 0; i < b.length; i++) s += b[i] .toString(16).padStart(2, "0");
	return s;
}

function concat(parts                       )             {
	if (parts.length === 1) return parts[0] ;
	let n = 0;
	for (const p of parts) n += p.length;
	const out = new Uint8Array(n);
	let o = 0;
	for (const p of parts) {
		out.set(p, o);
		o += p.length;
	}
	return out;
}
