// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// NetStack backend for Wisp v1 servers (https://github.com/MercuryWorkshop/wisp-protocol):
// the guest's TCP connections and UDP flows, multiplexed over one
// WebSocket. Works wherever there is a global WebSocket (browsers, Node >= 22).
//
// Packets: [type u8][stream id u32 LE][payload], all integers little-endian.
//   0x01 CONNECT  type u8 (1 = TCP, 2 = UDP), port u16, hostname   client -> server
//   0x02 DATA     bytes (one datagram on a UDP stream)            both
//   0x03 CONTINUE buffer remaining u32 (packets)                   server -> client
//   0x04 CLOSE    reason u8                                        both
// The server opens with CONTINUE on stream 0 (the per-stream packet credit
// of TCP streams; UDP streams have none).
//
// What the guest can see, compared with real sockets:
//   * Wisp has no DNS. lookup() hands out stable fake addresses from
//     198.18.0.0/15 and connect() maps them back to the name, so the server
//     resolves it. Every name "resolves"; a bad one fails at connect time.
//     The table keeps the most recently used names. The `lookup` option
//     replaces all this with a real resolver (connect() sends an address
//     it did not hand out as is).
//   * There is no connect acknowledgement, so the guest's connect succeeds
//     at once and a refused or unreachable host shows up as a reset.
//   * There is no half-close: the guest's FIN is not forwarded (the stream
//     stays open until the server closes it).
//   * Only the client -> server direction is flow-controlled; pause() is
//     a no-op and NetStack buffers what the server sends.
//   * A UDP flow is a stream to one host and port. A server without UDP
//     closes it (reason 0x41 or 0x48), and the guest's datagrams are lost.

import { UDP_QUEUE,                                                                                       } from "./net.mjs";

                                     
	                            
	   
	                                                                       
	                                                                      
	                                                                         
	   
	                                 
	   
	                                                                          
	                                                                       
	                                                                       
	              
	   
	                                             
 

/** Browsers (window or worker) cannot set WebSocket handshake headers. */
const isBrowser = () => typeof (globalThis                          ).document !== "undefined" ||
	typeof (globalThis                                   ).WorkerGlobalScope !== "undefined";

/** A Wisp backend; close() drops the WebSocket (and with it every stream). */
                                                 
	                                    
	              
 

const RETRY_MS = 5000;
const HANDSHAKE_TIMEOUT_MS = 10000;
const MAX_PACKET = 64 * 1024;          // coalesce guest segments up to this size
const UDP_WS_HIGH = 1 << 20;           // WebSocket bytes buffered past which UDP datagrams are dropped
const TYPE_TCP = 0x01, TYPE_UDP = 0x02;
const FAKE_BASE = (198 << 24 | 18 << 16) >>> 0, FAKE_SIZE = 1 << 17;
const enc = new TextEncoder();

const CLOSE_REASONS                         = {
	0x01: "unspecified", 0x03: "network error", 0x41: "invalid info", 0x42: "host unreachable",
	0x43: "connect timed out", 0x44: "connection refused", 0x47: "transfer timed out",
	0x48: "blocked by the proxy", 0x49: "throttled",
};

function packet(type        , id        , payload             )                          {
	const b = new Uint8Array(5 + (payload?.length ?? 0));
	b[0] = type;
	new DataView(b.buffer).setUint32(1, id, true);
	if (payload) b.set(payload, 5);
	return b;
}

const ip4 = (s        ) => s.split(".").reduce((a, b) => ((a << 8) | Number(b)) >>> 0, 0);
const isIPv4 = (s        ) => /^\d{1,3}(\.\d{1,3}){3}$/.test(s);

                  
	                        
	                                                             
	             
	               
	                  
	                 
	              
	                   
	              
	                                
	             
 

/**
 * @param url  Wisp endpoint(s), e.g. "wss://wisp.example/" (trailing slash
 *   per the spec). Several are raced; the fastest handshake wins. The server
 *   sees the host names and ports the guest connects to, and plain-HTTP
 *   content (the guest's TLS is end to end). A ws:// server is blocked as
 *   mixed content on an https page.
 */
export function wispBackend(url                            , opts                     = {})              {
	const urls = typeof url === "string" ? [url] : [...url];
	const log = opts.log ?? (() => {});
	// Node's WebSocket takes { protocols, headers } as its second argument.
	const wsInit = opts.headers && !isBrowser() ? ({ headers: opts.headers }                       ) : undefined;
	let ws                   = null, ready                            = null, failedAt = -Infinity, warned = false;
	let initialCredit = 0;
	let nextId = 1;
	const streams = new Map                ();
	const nameToIp = new Map                (), ipToName = new Map                ();
	let nextFake = 1;
	let udpWarned = false;
	// nameToIp is kept in order of last use (lookup or connect), oldest first.
	const touch = (name        , ip        ) => { nameToIp.delete(name); nameToIp.set(name, ip); };
	let connecting              = [];   // sockets racing for the handshake

	// With several URLs, all are tried at once and the first to complete the
	// handshake (the stream 0 CONTINUE) wins; the others are closed.
	function connectWs()                     {
		if (ready) return ready;
		if (performance.now() - failedAt < RETRY_MS) return Promise.reject(new Error("wisp server unavailable"));
		ready = new Promise           ((resolve, reject) => {
			const t0 = performance.now();
			const sockets              = (connecting = []);
			let settled = false, pending = urls.length;
			const fail = () => {
				if (settled) return;
				settled = true;
				clearTimeout(timer);
				for (const s of sockets) s.close();
				ready = null; failedAt = performance.now();
				if (!warned) log(`[net] wisp ${urls.length > 1 ? "servers" : "server"} ${urls.join(", ")} unavailable; guest network offline`);
				warned = true;
				reject(new Error("wisp server unavailable"));
			};
			const timer = setTimeout(fail, HANDSHAKE_TIMEOUT_MS);
			for (const u of urls) {
				let s           ;
				try { s = new WebSocket(u, wsInit); } catch { if (--pending === 0) fail(); continue; }
				sockets.push(s);
				s.binaryType = "arraybuffer";
				s.onerror = () => {};
				s.onclose = () => {
					if (ws === s) {
						ws = null; ready = null;
						log("[net] wisp connection closed");
						for (const st of [...streams.values()]) st.closed(new Error("wisp connection closed"));
					} else if (--pending === 0) fail();
				};
				s.onmessage = (e) => {
					const m = new Uint8Array(e.data               );
					if (ws === s) return onPacket(m);
					// The first packet must be CONTINUE on stream 0.
					if (settled || m.length < 9 || m[0] !== 0x03) return;
					settled = true;
					clearTimeout(timer);
					initialCredit = new DataView(m.buffer).getUint32(5, true);
					ws = s; warned = false;
					for (const o of sockets) if (o !== s) o.close();
					log(`[net] wisp connected: ${u} (handshake ${Math.round(performance.now() - t0)} ms, buffer ${initialCredit} packets)`);
					resolve(s);
				};
			}
		});
		ready.catch(() => {});
		return ready;
	}

	function onPacket(m            )       {
		if (m.length < 5) return;
		const dv = new DataView(m.buffer, m.byteOffset, m.byteLength);
		const st = streams.get(dv.getUint32(1, true));
		if (!st) return;
		switch (m[0]) {
		case 0x02: st.ev.onData(m.subarray(5)); break;
		case 0x03:
			if (m.length >= 9) { st.credit = dv.getUint32(5, true); st.pump(); }
			break;
		case 0x04: {
			const r = m.length > 5 ? m[5]  : 0x01;
			if (r === 0x02) { st.closed(null); break; }
			const err = new Error(`wisp: ${CLOSE_REASONS[r] ?? `close reason 0x${r.toString(16)}`}`);
			if (r === 0x44) (err                            ).code = "ECONNREFUSED";
			if (st.udp && (r === 0x41 || r === 0x48) && !udpWarned) {
				udpWarned = true;
				log("[net] the wisp server refused a UDP stream; it may not carry UDP");
			}
			st.closed(err);
			break;
		}
		}
	}

	/** Open a stream (CONNECT once the WebSocket is up). */
	function open(type        , host        , port        , ev                     )                             {
		const id = nextId++;
		const udp = type === TYPE_UDP;
		const name = isIPv4(host) ? ipToName.get(ip4(host)) ?? host : host;
		if (name !== host) touch(name, ip4(host));
		const st         = {
			ev, udp, credit: 0, out: [], outBytes: 0, done: false, scheduled: false, open: false,
			closed(err) {
				if (st.done) return;
				st.done = true;
				streams.delete(id);
				ev.onClose(err);
			},
			// Send queued guest data as DATA packets while credit lasts.
			pump() {
				st.scheduled = false;
				if (!st.open || st.done || !ws) return;
				if (udp) { for (const d of st.out.splice(0)) ws.send(packet(0x02, id, d)); return; }
				const before = st.outBytes;
				while (st.out.length && st.credit > 0) {
					let n = 0, k = 0;
					while (k < st.out.length && n + st.out[k] .length <= MAX_PACKET) n += st.out[k++] .length;
					if (k === 0) { n = st.out[0] .length; k = 1; }
					const p = new Uint8Array(5 + n);
					p[0] = 0x02;
					new DataView(p.buffer).setUint32(1, id, true);
					let o = 5;
					for (const c of st.out.splice(0, k)) { p.set(c, o); o += c.length; }
					ws.send(p);
					st.credit--;
					st.outBytes -= n;
				}
				if (st.outBytes < before) ev.onDrain();
			},
		};
		streams.set(id, st);
		connectWs().then((s) => {
			if (st.done) return;
			const host = enc.encode(name);
			const req = new Uint8Array(3 + host.length);
			req[0] = type;
			new DataView(req.buffer).setUint16(1, port, true);
			req.set(host, 3);
			s.send(packet(0x01, id, req));
			st.credit = initialCredit;
			st.open = true;
			ev.onConnect();
			st.pump();
		}, (e) => queueMicrotask(() => st.closed(e)));
		return { id, st };
	}

	/** Drop a stream from this side (CLOSE, reason 0x02); no events follow. */
	function drop(id        , st        )       {
		if (st.done) return;
		st.done = true;
		streams.delete(id);
		if (st.open) ws?.send(packet(0x04, id, Uint8Array.of(0x02)));
	}

	return {
		connect({ host, port }, ev)                {
			const { id, st } = open(TYPE_TCP, host, port, ev);
			return {
				write(u8) {
					if (st.done) return;
					st.out.push(u8.slice());
					st.outBytes += u8.length;
					if (!st.scheduled) { st.scheduled = true; queueMicrotask(st.pump); }
				},
				end() {},
				destroy() { drop(id, st); },
				pause() {},
				resume() {},
				get buffered() { return st.outBytes; },
			};
		},
		udp({ host, port }, ev)                    {
			const { id, st } = open(TYPE_UDP, host, port, {
				onConnect() {}, onEnd() {}, onDrain() {},
				onData: (u8) => ev.onMessage(u8),
				onClose: (err) => ev.onClose(err),
			});
			return {
				send(data) {
					if (st.done) return;
					// No credit on UDP streams: drop when the WebSocket is backed up, as a NAT would.
					if (st.open && ws) { if (ws.bufferedAmount < UDP_WS_HIGH) ws.send(packet(0x02, id, data)); }
					else if (st.out.length < UDP_QUEUE) st.out.push(data);
				},
				close() { drop(id, st); },
			};
		},
		lookup(name) {
			if (isIPv4(name)) return Promise.resolve([name]);
			if (opts.lookup) return opts.lookup(name);
			let ip = nameToIp.get(name);
			if (ip !== undefined) touch(name, ip);
			else {
				// When the table is full, the least recently used name gives up its address.
				if (nextFake < FAKE_SIZE) ip = (FAKE_BASE + nextFake++) >>> 0;
				else {
					const [old, oldIp] = nameToIp.entries().next().value ;
					nameToIp.delete(old);
					ip = oldIp;
				}
				nameToIp.set(name, ip);
				ipToName.set(ip, name);
			}
			return Promise.resolve([`${ip >>> 24}.${(ip >>> 16) & 255}.${(ip >>> 8) & 255}.${ip & 255}`]);
		},
		/** Drop the WebSocket (and with it every stream), or abandon a handshake in progress. */
		close() {
			ws?.close();
			if (!ws) for (const s of connecting) s.close();
		},
	};
}
