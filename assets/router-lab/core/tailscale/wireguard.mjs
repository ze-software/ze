// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// WireGuard (Noise_IKpsk2_25519_ChaChaPoly_BLAKE2s, no PSK) as a
// transport-agnostic device: datagrams go out through send(peerKey, dg)
// and come in through receive(peerKey | null, dg); decrypted IP packets go
// to onPacket(peerKey, ip). Follows the whitepaper and wireguard-go:
// mac1/mac2 and cookie replies, initiator and responder handshakes,
// previous/current/next keypairs, a 4064-message replay window, and the
// wireguard-go timer set (retransmit with jitter, passive keepalive, new
// handshake, zero key material, persistent keepalive, rekey after time and
// messages, reject after time). Timers run on an injectable clock.

import {
	blake2s,
	chacha20poly1305Open,
	chacha20poly1305Seal,
	equalBytes,
	hkdfBlake2s,
	randomBytes,
	x25519,
	x25519Public,
	xchacha20poly1305Open,
	xchacha20poly1305Seal,
} from "./crypto.mjs";

// Clock and timers. now() is in milliseconds and also feeds the TAI64N
// handshake timestamp, so it should be wall-clock time (Date.now()).
                          
	              
	                                                
	                                    
 

                                  
	                       
	                                                            
	                                                                
	                         
	                   
	                
	                            
	                                                                     
	                                 
	                          
	                                                         
	             
 

                               
	                                                                        
	                      
	                                    
	                             
 

                               
	                      
	                     
	                            
	                                                    
	                      
	                   
	                    
	                
	                
 

// Protocol constants (ms where a time).
export const REKEY_AFTER_MESSAGES = 2 ** 60;
export const REJECT_AFTER_MESSAGES = Number.MAX_SAFE_INTEGER; // 2^64-2^13-1 on the wire
export const REKEY_AFTER_TIME = 120_000;
export const REJECT_AFTER_TIME = 180_000;
export const REKEY_ATTEMPT_TIME = 90_000;
export const REKEY_TIMEOUT = 5_000;
export const KEEPALIVE_TIMEOUT = 10_000;
export const COOKIE_REFRESH_TIME = 120_000;
const HANDSHAKE_INITIATION_RATE = 20; // 1 s / 50
const MAX_TIMER_HANDSHAKES = REKEY_ATTEMPT_TIME / REKEY_TIMEOUT;
const REKEY_TIMEOUT_JITTER_MAX = 334;
const MAX_STAGED = 128;
const UNDER_LOAD_PER_SECOND = 64;

const MSG_INITIATION = 1;
const MSG_RESPONSE = 2;
const MSG_COOKIE = 3;
const MSG_TRANSPORT = 4;
const INITIATION_SIZE = 148;
const RESPONSE_SIZE = 92;
const COOKIE_SIZE = 64;
const TRANSPORT_HEADER = 16;
const TRANSPORT_MIN = TRANSPORT_HEADER + 16;

const enc = new TextEncoder();
const CONSTRUCTION = enc.encode("Noise_IKpsk2_25519_ChaChaPoly_BLAKE2s");
const IDENTIFIER = enc.encode("WireGuard v1 zx2c4 Jason@zx2c4.com");
const LABEL_MAC1 = enc.encode("mac1----");
const LABEL_COOKIE = enc.encode("cookie--");
const INITIAL_CHAIN_KEY = blake2s(CONSTRUCTION);
const INITIAL_HASH = blake2s([INITIAL_CHAIN_KEY, IDENTIFIER]);
const ZERO_NONCE = new Uint8Array(12);
const ZERO32 = new Uint8Array(32);
const EMPTY = new Uint8Array(0);

const HS_NONE = 0;
const HS_INIT_CREATED = 1;
const HS_INIT_CONSUMED = 2;
const HS_RESP_CREATED = 3;
const HS_RESP_CONSUMED = 4;

const defaultClock          = {
	now: () => Date.now(),
	setTimeout: (fn, ms) => setTimeout(fn, ms),
	clearTimeout: (h) => clearTimeout(h                                 ),
};

// A timer whose deadline can move later without touching the underlying
// timer: per-packet mod() calls only store a number.
class Timer {
	pending = false;
	deadline = 0;
	#clock         ;
	#fn            ;
	#handle          = undefined;
	#armedAt = 0;
	constructor(clock         , fn            ) {
		this.#clock = clock;
		this.#fn = fn;
	}
	mod(ms        )       {
		const d = this.#clock.now() + ms;
		this.deadline = d;
		this.pending = true;
		if (this.#handle === undefined) this.#arm(d);
		else if (this.#armedAt > d) {
			this.#clock.clearTimeout(this.#handle);
			this.#arm(d);
		}
	}
	del()       {
		this.pending = false;
		if (this.#handle !== undefined) {
			this.#clock.clearTimeout(this.#handle);
			this.#handle = undefined;
		}
	}
	#arm(d        )       {
		this.#armedAt = d;
		this.#handle = this.#clock.setTimeout(() => this.#fire(), Math.max(0, d - this.#clock.now()));
	}
	#fire()       {
		this.#handle = undefined;
		if (!this.pending) return;
		if (this.#clock.now() < this.deadline) {
			this.#arm(this.deadline);
			return;
		}
		this.pending = false;
		this.#fn();
	}
}

// Sliding-window replay filter (RFC 6479 style, as in wireguard-go):
// 128 blocks of 32 bits, a window of 127 * 32 = 4064 messages.
const RING_BLOCKS = 128;
const BLOCK_BITS = 32;
const WINDOW_SIZE = (RING_BLOCKS - 1) * BLOCK_BITS;

export class ReplayFilter {
	#last = 0;
	#ring = new Uint32Array(RING_BLOCKS);
	reset()       {
		this.#last = 0;
		this.#ring.fill(0);
	}
	// Whether counter is new; records it.
	check(counter        )          {
		if (counter >= REJECT_AFTER_MESSAGES) return false;
		const block = Math.floor(counter / BLOCK_BITS);
		if (counter > this.#last) {
			const current = Math.floor(this.#last / BLOCK_BITS);
			const diff = Math.min(block - current, RING_BLOCKS);
			for (let i = current + 1; i <= current + diff; i++) this.#ring[i % RING_BLOCKS] = 0;
			this.#last = counter;
		} else if (this.#last - counter > WINDOW_SIZE) return false;
		const idx = block % RING_BLOCKS;
		const old = this.#ring[idx] ;
		const nw = (old | (1 << counter % BLOCK_BITS)) >>> 0;
		this.#ring[idx] = nw;
		return old !== nw;
	}
}

                   
	                 
	                 
	                    
	                     
	                
	                   
	                   
	                    
 

                      
	           
	                        
 

class Handshake {
	state = HS_NONE;
	hash             = EMPTY;
	chainKey             = EMPTY;
	ephPriv             = EMPTY;
	remoteEph             = EMPTY;
	localIndex = 0;
	remoteIndex = 0;
	lastTimestamp             = new Uint8Array(12);
	lastInitiationConsumption = -Infinity;
	lastSentHandshake = -Infinity;
}

                   
	            
	             
	             
	           
 

                   
	                 
	             
	           
 

class Peer {
	publicKey            ;
	id        ;
	staticShared            ;
	mac1Key            ;
	cookieKey            ;
	allowedIPs           = [];
	allowed4            = [];
	allowed6            = [];
	keepaliveInterval = 0;
	hs = new Handshake();
	current                 = null;
	previous                 = null;
	next                 = null;
	staged               = [];
	cookie                    = null;
	cookieTime = 0;
	lastMac1                    = null;
	attempts = 0;
	needAnotherKeepalive = false;
	sentLastMinuteHandshake = false;
	lastHandshake = 0;
	handshakes = 0;
	txBytes = 0;
	rxBytes = 0;
	retransmitHandshake       ;
	sendKeepalive       ;
	newHandshake       ;
	zeroKeyMaterial       ;
	persistentKeepalive       ;
	constructor(
		clock         ,
		publicKey            ,
		staticShared            ,
		handlers   
			                          
			                         
			                            
			                    
			                          
		 ,
	) {
		this.publicKey = publicKey;
		this.id = hex(publicKey);
		this.staticShared = staticShared;
		this.mac1Key = blake2s([LABEL_MAC1, publicKey]);
		this.cookieKey = blake2s([LABEL_COOKIE, publicKey]);
		this.retransmitHandshake = new Timer(clock, () => handlers.retransmit(this));
		this.sendKeepalive = new Timer(clock, () => handlers.keepalive(this));
		this.newHandshake = new Timer(clock, () => handlers.newHandshake(this));
		this.zeroKeyMaterial = new Timer(clock, () => handlers.zero(this));
		this.persistentKeepalive = new Timer(clock, () => handlers.persistent(this));
	}
	stopTimers()       {
		this.retransmitHandshake.del();
		this.sendKeepalive.del();
		this.newHandshake.del();
		this.zeroKeyMaterial.del();
		this.persistentKeepalive.del();
	}
}

export class WgDevice {
	         publicKey            ;
	#priv            ;
	#send                         ;
	#onPacket                             ;
	#clock         ;
	#log                                     ;
	#underLoadFn                             ;
	#mtu        ;
	#mac1Key            ;
	#cookieKey            ;
	#initialHash            ;
	#peers = new Map              ();
	#indices = new Map                    ();
	#routes4            = [];
	#routes6            = [];
	#routeCache = new Map                     ();
	#cookieSecret = randomBytes(32);
	#cookieSecretTime        ;
	#loadWindow = 0;
	#loadCount = 0;
	#lastTsSec = 0;
	#lastTsNsec = 0;
	#nonce = new Uint8Array(12);
	#pad = new Uint8Array(2048);
	#closed = false;
	#handlers = {
		retransmit: (p      ) => this.#onRetransmit(p),
		keepalive: (p      ) => this.#onSendKeepalive(p),
		newHandshake: (p      ) => this.#onNewHandshake(p),
		zero: (p      ) => this.#onZeroKeyMaterial(p),
		persistent: (p      ) => this.#onPersistentKeepalive(p),
	};

	constructor(opts                 ) {
		if (opts.privateKey.length !== 32) throw new Error("wireguard: private key must be 32 bytes");
		this.#priv = opts.privateKey.slice();
		this.publicKey = x25519Public(this.#priv);
		this.#send = opts.send;
		this.#onPacket = opts.onPacket;
		const base = opts.clock ?? defaultClock;
		this.#clock = opts.now ? { now: opts.now, setTimeout: base.setTimeout, clearTimeout: base.clearTimeout } : base;
		this.#log = opts.log;
		this.#underLoadFn = opts.underLoad;
		this.#mtu = opts.mtu ?? 1420;
		this.#mac1Key = blake2s([LABEL_MAC1, this.publicKey]);
		this.#cookieKey = blake2s([LABEL_COOKIE, this.publicKey]);
		this.#initialHash = blake2s([INITIAL_HASH, this.publicKey]);
		this.#cookieSecretTime = this.#clock.now();
	}

	get closed()          {
		return this.#closed;
	}

	// Adds a peer or updates its configuration (fields left out keep their
	// value). A prefix given to this peer is taken away from any other.
	setPeer(publicKey            , config               = {})       {
		if (this.#closed) throw new Error("wireguard: device closed");
		if (publicKey.length !== 32) throw new Error("wireguard: public key must be 32 bytes");
		const id = hex(publicKey);
		let peer = this.#peers.get(id);
		if (!peer) {
			const ss = x25519(this.#priv, publicKey);
			if (isZero(ss)) throw new Error("wireguard: invalid peer public key");
			peer = new Peer(this.#clock, publicKey.slice(), ss, this.#handlers);
			this.#peers.set(id, peer);
		}
		if (config.allowedIPs) this.#setAllowedIPs(peer, config.allowedIPs);
		if (config.persistentKeepalive !== undefined) {
			const was = peer.keepaliveInterval;
			peer.keepaliveInterval = Math.max(0, config.persistentKeepalive) * 1000;
			if (peer.keepaliveInterval === 0) peer.persistentKeepalive.del();
			else if (was === 0) this.#sendKeepalive(peer);
		}
	}

	removePeer(publicKey            )          {
		const peer = this.#peers.get(hex(publicKey));
		if (!peer) return false;
		this.#peers.delete(peer.id);
		peer.stopTimers();
		this.#clearSession(peer);
		this.#routes4 = this.#routes4.filter((r) => r.peer !== peer);
		this.#routes6 = this.#routes6.filter((r) => r.peer !== peer);
		this.#routeCache.clear();
		return true;
	}

	hasPeer(publicKey            )          {
		return this.#peers.has(hex(publicKey));
	}

	peer(publicKey            )                           {
		const p = this.#peers.get(hex(publicKey));
		return p && this.#status(p);
	}

	peers()                 {
		return [...this.#peers.values()].map((p) => this.#status(p));
	}

	// Starts a handshake with the peer now (rate limited like any other).
	initiateHandshake(publicKey            )       {
		const p = this.#peers.get(hex(publicKey));
		if (p && !this.#closed) this.#sendInitiation(p, false);
	}

	// Routes an IPv4/IPv6 packet to the peer whose AllowedIPs hold its
	// destination (longest prefix). Returns false when no peer matches.
	// Without a session the packet is queued (and copied) while a
	// handshake runs.
	sendPacket(ip            )          {
		if (this.#closed || ip.length < 1) return false;
		const peer = this.#route(ip);
		if (!peer) return false;
		const kp = peer.current;
		if (peer.staged.length === 0 && kp && this.#usable(kp)) {
			this.#encryptAndSend(peer, kp, ip);
			this.#keepKeyFreshSending(peer, kp);
			return true;
		}
		this.#stage(peer, ip.slice());
		this.#sendStaged(peer);
		return true;
	}

	// One datagram from the transport. sender is the node key it arrived
	// from (DERP) or null; it is the cookie's source address and where
	// cookie replies go.
	receive(sender                   , dg            )       {
		if (this.#closed || dg.length < 4) return;
		const type = dg[0] ;
		if (dg[1] !== 0 || dg[2] !== 0 || dg[3] !== 0) return;
		if (type === MSG_TRANSPORT && dg.length >= TRANSPORT_MIN) this.#receiveTransport(dg);
		else if (type === MSG_INITIATION && dg.length === INITIATION_SIZE) {
			if (this.#checkMacs(sender, dg)) this.#receiveInitiation(dg);
		} else if (type === MSG_RESPONSE && dg.length === RESPONSE_SIZE) {
			if (this.#checkMacs(sender, dg)) this.#receiveResponse(dg);
		} else if (type === MSG_COOKIE && dg.length === COOKIE_SIZE) this.#receiveCookie(dg);
	}

	close()       {
		if (this.#closed) return;
		this.#closed = true;
		for (const p of this.#peers.values()) {
			p.stopTimers();
			this.#clearSession(p);
		}
		this.#peers.clear();
		this.#indices.clear();
		this.#routes4 = [];
		this.#routes6 = [];
		this.#routeCache.clear();
		this.#priv.fill(0);
	}

	// --- peers and routes ---

	#status(p      )               {
		return {
			publicKey: p.publicKey.slice(),
			allowedIPs: p.allowedIPs.slice(),
			persistentKeepalive: p.keepaliveInterval / 1000,
			lastHandshake: p.lastHandshake,
			handshakes: p.handshakes,
			hasSession: !!p.current && this.#usable(p.current),
			txBytes: p.txBytes,
			rxBytes: p.rxBytes,
		};
	}

	#setAllowedIPs(peer      , cidrs          )       {
		const v4            = [];
		const v6            = [];
		for (const c of cidrs) {
			const p = parseCidr(c);
			if (p.v6) v6.push({ addr: p.addr, bits: p.bits, peer });
			else {
				const mask = p.bits === 0 ? 0 : (0xffffffff << (32 - p.bits)) >>> 0;
				v4.push({ net: (bytesToU32BE(p.addr) & mask) >>> 0, mask, bits: p.bits, peer });
			}
		}
		const taken4 = (r         ) => r.peer === peer || v4.some((n) => n.net === r.net && n.bits === r.bits);
		const taken6 = (r         ) => r.peer === peer || v6.some((n) => n.bits === r.bits && equalBytes(n.addr, r.addr));
		for (const other of this.#peers.values()) {
			if (other === peer) continue;
			const n4 = other.allowed4.filter((r) => !taken4(r));
			const n6 = other.allowed6.filter((r) => !taken6(r));
			if (n4.length !== other.allowed4.length || n6.length !== other.allowed6.length) {
				other.allowed4 = n4;
				other.allowed6 = n6;
				other.allowedIPs = [...n4.map(fmt4), ...n6.map(fmt6)];
			}
		}
		peer.allowed4 = v4;
		peer.allowed6 = v6;
		peer.allowedIPs = [...v4.map(fmt4), ...v6.map(fmt6)];
		this.#routes4 = [...this.#routes4.filter((r) => !taken4(r)), ...v4].sort((a, b) => b.bits - a.bits);
		this.#routes6 = [...this.#routes6.filter((r) => !taken6(r)), ...v6].sort((a, b) => b.bits - a.bits);
		this.#routeCache.clear();
	}

	#route(ip            )              {
		const v = ip[0]  >> 4;
		if (v === 4) {
			if (ip.length < 20) return null;
			const dst = u32BE(ip, 16);
			const cached = this.#routeCache.get(dst);
			if (cached !== undefined) return cached;
			let found              = null;
			for (const r of this.#routes4) {
				if (((dst & r.mask) >>> 0) === r.net) {
					found = r.peer;
					break;
				}
			}
			if (this.#routeCache.size >= 4096) this.#routeCache.clear();
			this.#routeCache.set(dst, found);
			return found;
		}
		if (v === 6 && ip.length >= 40) {
			for (const r of this.#routes6) if (prefixMatch(ip, 24, r.addr, r.bits)) return r.peer;
		}
		return null;
	}

	// The source's route (longest prefix, over every peer) must be this peer,
	// as in wireguard-go: a peer with a wider prefix (0.0.0.0/0, an exit
	// node) does not get the addresses that a longer one gives another peer.
	#allowedSource(peer      , ip            )          {
		const v = ip[0]  >> 4;
		if (v === 4) {
			const src = u32BE(ip, 12);
			for (const r of this.#routes4) if (((src & r.mask) >>> 0) === r.net) return r.peer === peer;
			return false;
		}
		for (const r of this.#routes6) if (prefixMatch(ip, 8, r.addr, r.bits)) return r.peer === peer;
		return false;
	}

	// --- indices and keypairs ---

	#newIndex(peer      )         {
		for (;;) {
			const b = randomBytes(4);
			const i = u32(b, 0);
			if (i !== 0 && !this.#indices.has(i)) {
				this.#indices.set(i, { peer, keypair: null });
				return i;
			}
		}
	}

	#dropHandshakeIndex(hs           )       {
		if (hs.localIndex !== 0) {
			const e = this.#indices.get(hs.localIndex);
			if (e && !e.keypair) this.#indices.delete(hs.localIndex);
			hs.localIndex = 0;
		}
	}

	#deleteKeypair(kp                )       {
		if (!kp) return;
		this.#indices.delete(kp.localIndex);
		kp.send.fill(0);
		kp.recv.fill(0);
	}

	#clearHandshake(hs           )       {
		this.#dropHandshakeIndex(hs);
		hs.state = HS_NONE;
		hs.ephPriv.fill(0);
		hs.ephPriv = EMPTY;
		hs.chainKey = EMPTY;
		hs.hash = EMPTY;
		hs.remoteEph = EMPTY;
	}

	#clearSession(p      )       {
		this.#deleteKeypair(p.previous);
		this.#deleteKeypair(p.current);
		this.#deleteKeypair(p.next);
		p.previous = p.current = p.next = null;
		this.#clearHandshake(p.hs);
		p.staged.length = 0;
	}

	#usable(kp         )          {
		return kp.sendCounter < REJECT_AFTER_MESSAGES && this.#clock.now() - kp.created < REJECT_AFTER_TIME;
	}

	#beginSession(peer      , initiator         )       {
		const hs = peer.hs;
		const [k1, k2] = hkdfBlake2s(hs.chainKey, EMPTY, 2);
		const kp          = {
			send: initiator ? k1  : k2 ,
			recv: initiator ? k2  : k1 ,
			sendCounter: 0,
			replay: new ReplayFilter(),
			created: this.#clock.now(),
			initiator,
			localIndex: hs.localIndex,
			remoteIndex: hs.remoteIndex,
		};
		this.#indices.set(kp.localIndex, { peer, keypair: kp });
		hs.localIndex = 0; // owned by the keypair now
		this.#clearHandshake(hs);
		if (initiator) {
			if (peer.next) {
				this.#deleteKeypair(peer.previous);
				peer.previous = peer.next;
				peer.next = null;
				this.#deleteKeypair(peer.current);
			} else {
				this.#deleteKeypair(peer.previous);
				peer.previous = peer.current;
			}
			peer.current = kp;
		} else {
			this.#deleteKeypair(peer.next);
			peer.next = kp;
			this.#deleteKeypair(peer.previous);
			peer.previous = null;
		}
		// Timers: session derived.
		peer.sentLastMinuteHandshake = false;
		peer.zeroKeyMaterial.mod(REJECT_AFTER_TIME * 3);
	}

	// --- handshake messages ---

	#timestamp()             {
		const ms = this.#clock.now();
		let sec = Math.floor(ms / 1000);
		let nsec = Math.floor((ms - sec * 1000) * 1e6);
		nsec -= nsec % 0x1000000; // whiten to 2^24 ns, like wireguard-go
		if (sec < this.#lastTsSec || (sec === this.#lastTsSec && nsec <= this.#lastTsNsec)) {
			sec = this.#lastTsSec;
			nsec = this.#lastTsNsec + 0x1000000;
			if (nsec >= 1e9) {
				sec++;
				nsec = 0;
			}
		}
		this.#lastTsSec = sec;
		this.#lastTsNsec = nsec;
		const t = new Uint8Array(12);
		const s = sec + 10; // TAI64 label: 2^62 + TAI seconds
		putU32BE(t, 0, (0x40000000 + Math.floor(s / 0x100000000)) >>> 0);
		putU32BE(t, 4, s >>> 0);
		putU32BE(t, 8, nsec);
		return t;
	}

	#addMacs(peer      , msg            )       {
		const mac1Off = msg.length - 32;
		const mac1 = blake2s(msg.subarray(0, mac1Off), 16, peer.mac1Key);
		msg.set(mac1, mac1Off);
		peer.lastMac1 = mac1;
		if (peer.cookie && this.#clock.now() - peer.cookieTime < COOKIE_REFRESH_TIME) {
			msg.set(blake2s(msg.subarray(0, mac1Off + 16), 16, peer.cookie), mac1Off + 16);
		}
	}

	#currentCookieSecret()             {
		const now = this.#clock.now();
		if (now - this.#cookieSecretTime >= COOKIE_REFRESH_TIME) {
			this.#cookieSecret = randomBytes(32);
			this.#cookieSecretTime = now;
		}
		return this.#cookieSecret;
	}

	#underLoad()          {
		if (this.#underLoadFn) return this.#underLoadFn();
		const sec = Math.floor(this.#clock.now() / 1000);
		if (sec !== this.#loadWindow) {
			this.#loadWindow = sec;
			this.#loadCount = 0;
		}
		return ++this.#loadCount > UNDER_LOAD_PER_SECOND;
	}

	// mac1 always; under load also mac2, answering a cookie reply when it
	// is missing or stale.
	#checkMacs(sender                   , msg            )          {
		const mac1Off = msg.length - 32;
		const mac1 = msg.subarray(mac1Off, mac1Off + 16);
		if (!equalBytes(blake2s(msg.subarray(0, mac1Off), 16, this.#mac1Key), mac1)) return false;
		if (!this.#underLoad()) return true;
		const source = sender ?? EMPTY;
		const cookie = blake2s(source, 16, this.#currentCookieSecret());
		const mac2 = blake2s(msg.subarray(0, mac1Off + 16), 16, cookie);
		if (equalBytes(mac2, msg.subarray(mac1Off + 16))) return true;
		if (!sender) return false;
		const reply = new Uint8Array(COOKIE_SIZE);
		reply[0] = MSG_COOKIE;
		reply.set(msg.subarray(4, 8), 4); // their sender index
		const nonce = randomBytes(24);
		reply.set(nonce, 8);
		reply.set(xchacha20poly1305Seal(this.#cookieKey, nonce, cookie, mac1), 32);
		this.#log?.("wireguard: under load, sending cookie reply");
		this.#transmit(sender, reply);
		return false;
	}

	#createInitiation(peer      )             {
		const hs = peer.hs;
		this.#clearHandshake(hs);
		hs.localIndex = this.#newIndex(peer);
		let h = blake2s([INITIAL_HASH, peer.publicKey]);
		let ck = INITIAL_CHAIN_KEY;
		const ephPriv = randomBytes(32);
		const ephPub = x25519Public(ephPriv);
		ck = hkdfBlake2s(ck, ephPub, 1)[0] ;
		h = blake2s([h, ephPub]);
		let k            ;
		[ck, k] = hkdfBlake2s(ck, x25519(ephPriv, peer.publicKey), 2)                            ;
		const encStatic = chacha20poly1305Seal(k, ZERO_NONCE, this.publicKey, h);
		h = blake2s([h, encStatic]);
		[ck, k] = hkdfBlake2s(ck, peer.staticShared, 2)                            ;
		const encTs = chacha20poly1305Seal(k, ZERO_NONCE, this.#timestamp(), h);
		h = blake2s([h, encTs]);
		const msg = new Uint8Array(INITIATION_SIZE);
		msg[0] = MSG_INITIATION;
		putU32(msg, 4, hs.localIndex);
		msg.set(ephPub, 8);
		msg.set(encStatic, 40);
		msg.set(encTs, 88);
		this.#addMacs(peer, msg);
		hs.state = HS_INIT_CREATED;
		hs.hash = h;
		hs.chainKey = ck;
		hs.ephPriv = ephPriv;
		return msg;
	}

	#receiveInitiation(msg            )       {
		const e = msg.subarray(8, 40);
		let h = blake2s([this.#initialHash, e]);
		let ck = hkdfBlake2s(INITIAL_CHAIN_KEY, e, 1)[0] ;
		const es = x25519(this.#priv, e);
		if (isZero(es)) return;
		let k            ;
		[ck, k] = hkdfBlake2s(ck, es, 2)                            ;
		const encStatic = msg.subarray(40, 88);
		const peerPub = chacha20poly1305Open(k, ZERO_NONCE, encStatic, h);
		if (!peerPub) return;
		const peer = this.#peers.get(hex(peerPub));
		if (!peer) {
			this.#log?.(`wireguard: initiation from unknown peer ${hex(peerPub).slice(0, 16)}`);
			return;
		}
		h = blake2s([h, encStatic]);
		[ck, k] = hkdfBlake2s(ck, peer.staticShared, 2)                            ;
		const encTs = msg.subarray(88, 116);
		const ts = chacha20poly1305Open(k, ZERO_NONCE, encTs, h);
		if (!ts) return;
		h = blake2s([h, encTs]);
		const hs = peer.hs;
		const now = this.#clock.now();
		if (compareBytes(ts, hs.lastTimestamp) <= 0) {
			this.#log?.(`wireguard: ${peer.id.slice(0, 16)}: replayed initiation`);
			return;
		}
		if (now - hs.lastInitiationConsumption < HANDSHAKE_INITIATION_RATE) {
			this.#log?.(`wireguard: ${peer.id.slice(0, 16)}: initiation flood`);
			return;
		}
		// This replaces a handshake we were initiating (simultaneous
		// initiation): the response to ours will no longer match.
		this.#clearHandshake(hs);
		hs.state = HS_INIT_CONSUMED;
		hs.hash = h;
		hs.chainKey = ck;
		hs.remoteEph = e.slice();
		hs.remoteIndex = u32(msg, 4);
		hs.lastTimestamp = ts;
		hs.lastInitiationConsumption = now;
		this.#authenticatedReceived(peer);
		this.#sendResponse(peer);
	}

	#sendResponse(peer      )       {
		const hs = peer.hs;
		if (hs.state !== HS_INIT_CONSUMED) return;
		this.#dropHandshakeIndex(hs);
		hs.localIndex = this.#newIndex(peer);
		const ephPriv = randomBytes(32);
		const ephPub = x25519Public(ephPriv);
		let h = blake2s([hs.hash, ephPub]);
		let ck = hkdfBlake2s(hs.chainKey, ephPub, 1)[0] ;
		ck = hkdfBlake2s(ck, x25519(ephPriv, hs.remoteEph), 1)[0] ;
		ck = hkdfBlake2s(ck, x25519(ephPriv, peer.publicKey), 1)[0] ;
		const [ck2, tau, k] = hkdfBlake2s(ck, ZERO32, 3)                                        ;
		h = blake2s([h, tau]);
		const empty = chacha20poly1305Seal(k, ZERO_NONCE, EMPTY, h);
		h = blake2s([h, empty]);
		ephPriv.fill(0);
		const msg = new Uint8Array(RESPONSE_SIZE);
		msg[0] = MSG_RESPONSE;
		putU32(msg, 4, hs.localIndex);
		putU32(msg, 8, hs.remoteIndex);
		msg.set(ephPub, 12);
		msg.set(empty, 44);
		this.#addMacs(peer, msg);
		hs.state = HS_RESP_CREATED;
		hs.hash = h;
		hs.chainKey = ck2;
		hs.lastSentHandshake = this.#clock.now();
		this.#beginSession(peer, false);
		this.#authenticatedSent(peer);
		this.#log?.(`wireguard: ${peer.id.slice(0, 16)}: sending handshake response`);
		this.#transmit(peer.publicKey, msg);
	}

	#receiveResponse(msg            )       {
		const idx = u32(msg, 8);
		const entry = this.#indices.get(idx);
		if (!entry || entry.keypair) return;
		const peer = entry.peer;
		const hs = peer.hs;
		if (hs.state !== HS_INIT_CREATED || hs.localIndex !== idx) return;
		const e = msg.subarray(12, 44);
		let h = blake2s([hs.hash, e]);
		let ck = hkdfBlake2s(hs.chainKey, e, 1)[0] ;
		const ee = x25519(hs.ephPriv, e);
		if (isZero(ee)) return;
		ck = hkdfBlake2s(ck, ee, 1)[0] ;
		ck = hkdfBlake2s(ck, x25519(this.#priv, e), 1)[0] ;
		const [ck2, tau, k] = hkdfBlake2s(ck, ZERO32, 3)                                        ;
		h = blake2s([h, tau]);
		const empty = msg.subarray(44, 60);
		if (!chacha20poly1305Open(k, ZERO_NONCE, empty, h)) return;
		h = blake2s([h, empty]);
		hs.state = HS_RESP_CONSUMED;
		hs.hash = h;
		hs.chainKey = ck2;
		hs.remoteIndex = u32(msg, 4);
		this.#authenticatedReceived(peer);
		this.#beginSession(peer, true);
		this.#handshakeComplete(peer);
		this.#log?.(`wireguard: ${peer.id.slice(0, 16)}: handshake complete (initiator)`);
		this.#sendKeepalive(peer);
	}

	#receiveCookie(msg            )       {
		const entry = this.#indices.get(u32(msg, 4));
		if (!entry) return;
		const peer = entry.peer;
		if (!peer.lastMac1) return;
		const cookie = xchacha20poly1305Open(peer.cookieKey, msg.subarray(8, 32), msg.subarray(32, 64), peer.lastMac1);
		if (!cookie) return;
		peer.cookie = cookie;
		peer.cookieTime = this.#clock.now();
		peer.lastMac1 = null;
		this.#log?.(`wireguard: ${peer.id.slice(0, 16)}: got cookie`);
	}

	#sendInitiation(peer      , isRetry         )       {
		if (!isRetry) peer.attempts = 0;
		const now = this.#clock.now();
		if (now - peer.hs.lastSentHandshake < REKEY_TIMEOUT) return;
		peer.hs.lastSentHandshake = now;
		const msg = this.#createInitiation(peer);
		this.#authenticatedSent(peer);
		peer.retransmitHandshake.mod(REKEY_TIMEOUT + Math.floor(Math.random() * REKEY_TIMEOUT_JITTER_MAX));
		this.#log?.(`wireguard: ${peer.id.slice(0, 16)}: sending handshake initiation${isRetry ? ` (retry ${peer.attempts})` : ""}`);
		this.#transmit(peer.publicKey, msg);
	}

	// --- transport ---

	#receiveTransport(dg            )       {
		const entry = this.#indices.get(u32(dg, 4));
		const kp = entry?.keypair;
		if (!entry || !kp) return;
		const peer = entry.peer;
		const now = this.#clock.now();
		if (now - kp.created >= REJECT_AFTER_TIME) return;
		const lo = u32(dg, 8);
		const hi = u32(dg, 12);
		if (hi >= 0x200000) return;
		const counter = hi * 0x100000000 + lo;
		const nonce = this.#nonce;
		nonce.set(dg.subarray(8, 16), 4);
		const pt = chacha20poly1305Open(kp.recv, nonce, dg.subarray(TRANSPORT_HEADER));
		if (!pt || !kp.replay.check(counter)) return;
		if (kp === peer.next) {
			this.#deleteKeypair(peer.previous);
			peer.previous = peer.current;
			peer.current = kp;
			peer.next = null;
			this.#handshakeComplete(peer);
			this.#log?.(`wireguard: ${peer.id.slice(0, 16)}: handshake complete (responder)`);
			if (peer.staged.length) this.#sendStaged(peer);
		}
		this.#keepKeyFreshReceiving(peer);
		this.#authenticatedReceived(peer);
		peer.rxBytes += dg.length;
		if (pt.length === 0) return; // keepalive
		const len = ipLength(pt);
		if (len === 0 || len > pt.length) return;
		const ip = len === pt.length ? pt : pt.subarray(0, len);
		if (!this.#allowedSource(peer, ip)) return;
		// Timers: data received.
		if (!peer.sendKeepalive.pending) peer.sendKeepalive.mod(KEEPALIVE_TIMEOUT);
		else peer.needAnotherKeepalive = true;
		try {
			this.#onPacket(peer.publicKey, ip);
		} catch (err) {
			this.#log?.(`wireguard: onPacket threw: ${String(err)}`);
		}
	}

	#stage(peer      , pkt            )       {
		if (peer.staged.length >= MAX_STAGED) peer.staged.shift();
		peer.staged.push(pkt);
	}

	#sendStaged(peer      )       {
		const kp = peer.current;
		if (!kp || !this.#usable(kp)) {
			this.#sendInitiation(peer, false);
			return;
		}
		const staged = peer.staged;
		peer.staged = [];
		for (const pkt of staged) this.#encryptAndSend(peer, kp, pkt);
		this.#keepKeyFreshSending(peer, kp);
	}

	#encryptAndSend(peer      , kp         , pt            )       {
		const counter = kp.sendCounter++;
		const len = pt.length;
		let padded = (len + 15) & ~15;
		if (padded > this.#mtu) padded = Math.max(len, this.#mtu);
		let input = pt;
		if (padded !== len) {
			if (this.#pad.length < padded) this.#pad = new Uint8Array(padded * 2);
			input = this.#pad.subarray(0, padded);
			input.set(pt);
			input.fill(0, len);
		}
		const nonce = this.#nonce;
		const lo = counter >>> 0;
		const hi = Math.floor(counter / 0x100000000);
		nonce[0] = nonce[1] = nonce[2] = nonce[3] = 0;
		putU32(nonce, 4, lo);
		putU32(nonce, 8, hi);
		const ct = chacha20poly1305Seal(kp.send, nonce, input);
		const out = new Uint8Array(TRANSPORT_HEADER + ct.length);
		out[0] = MSG_TRANSPORT;
		putU32(out, 4, kp.remoteIndex);
		putU32(out, 8, lo);
		putU32(out, 12, hi);
		out.set(ct, TRANSPORT_HEADER);
		this.#authenticatedSent(peer);
		if (len > 0 && !peer.newHandshake.pending) {
			// Timers: data sent.
			peer.newHandshake.mod(KEEPALIVE_TIMEOUT + REKEY_TIMEOUT + Math.floor(Math.random() * REKEY_TIMEOUT_JITTER_MAX));
		}
		peer.txBytes += out.length;
		this.#transmit(peer.publicKey, out);
	}

	#sendKeepalive(peer      )       {
		if (peer.staged.length === 0) peer.staged.push(EMPTY);
		this.#sendStaged(peer);
	}

	#keepKeyFreshSending(peer      , kp         )       {
		if (kp.sendCounter > REKEY_AFTER_MESSAGES || (kp.initiator && this.#clock.now() - kp.created > REKEY_AFTER_TIME)) {
			this.#sendInitiation(peer, false);
		}
	}

	#keepKeyFreshReceiving(peer      )       {
		if (peer.sentLastMinuteHandshake) return;
		const kp = peer.current;
		if (kp && kp.initiator && this.#clock.now() - kp.created > REJECT_AFTER_TIME - KEEPALIVE_TIMEOUT - REKEY_TIMEOUT) {
			peer.sentLastMinuteHandshake = true;
			this.#sendInitiation(peer, false);
		}
	}

	#transmit(to            , dg            )       {
		try {
			this.#send(to, dg);
		} catch (err) {
			this.#log?.(`wireguard: send threw: ${String(err)}`);
		}
	}

	// --- timer events (wireguard-go timers.go) ---

	#authenticatedSent(peer      )       {
		// Any authenticated packet sent, and traversal.
		peer.sendKeepalive.del();
		if (peer.keepaliveInterval > 0) peer.persistentKeepalive.mod(peer.keepaliveInterval);
	}

	#authenticatedReceived(peer      )       {
		peer.newHandshake.del();
		if (peer.keepaliveInterval > 0) peer.persistentKeepalive.mod(peer.keepaliveInterval);
	}

	#handshakeComplete(peer      )       {
		peer.retransmitHandshake.del();
		peer.attempts = 0;
		peer.lastHandshake = this.#clock.now();
		peer.handshakes++;
	}

	#onRetransmit(peer      )       {
		if (this.#closed) return;
		if (peer.attempts > MAX_TIMER_HANDSHAKES) {
			this.#log?.(`wireguard: ${peer.id.slice(0, 16)}: handshake did not complete after ${peer.attempts + 2} attempts, giving up`);
			peer.sendKeepalive.del();
			peer.staged.length = 0;
			if (!peer.zeroKeyMaterial.pending) peer.zeroKeyMaterial.mod(REJECT_AFTER_TIME * 3);
			return;
		}
		peer.attempts++;
		this.#sendInitiation(peer, true);
	}

	#onSendKeepalive(peer      )       {
		if (this.#closed) return;
		this.#sendKeepalive(peer);
		if (peer.needAnotherKeepalive) {
			peer.needAnotherKeepalive = false;
			peer.sendKeepalive.mod(KEEPALIVE_TIMEOUT);
		}
	}

	#onNewHandshake(peer      )       {
		if (this.#closed) return;
		this.#log?.(`wireguard: ${peer.id.slice(0, 16)}: no reply to data, retrying handshake`);
		this.#sendInitiation(peer, false);
	}

	#onZeroKeyMaterial(peer      )       {
		if (this.#closed) return;
		this.#log?.(`wireguard: ${peer.id.slice(0, 16)}: zeroing key material`);
		this.#clearSession(peer);
	}

	#onPersistentKeepalive(peer      )       {
		if (this.#closed || peer.keepaliveInterval === 0) return;
		this.#sendKeepalive(peer);
	}
}

// --- helpers ---

function u32(b            , o        )         {
	return (b[o]  | (b[o + 1]  << 8) | (b[o + 2]  << 16) | (b[o + 3]  << 24)) >>> 0;
}

function putU32(b            , o        , v        )       {
	b[o] = v & 0xff;
	b[o + 1] = (v >>> 8) & 0xff;
	b[o + 2] = (v >>> 16) & 0xff;
	b[o + 3] = (v >>> 24) & 0xff;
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

function bytesToU32BE(b            )         {
	return u32BE(b, 0);
}

function isZero(b            )          {
	let acc = 0;
	for (let i = 0; i < b.length; i++) acc |= b[i] ;
	return acc === 0;
}

function compareBytes(a            , b            )         {
	for (let i = 0; i < a.length && i < b.length; i++) {
		if (a[i] !== b[i]) return a[i]  - b[i] ;
	}
	return a.length - b.length;
}

const HEX = Array.from({ length: 256 }, (_, i) => i.toString(16).padStart(2, "0"));

function hex(b            )         {
	let s = "";
	for (let i = 0; i < b.length; i++) s += HEX[b[i] ];
	return s;
}

// Length of the IP packet at the start of buf (its header's total
// length), 0 if it is not one.
function ipLength(buf            )         {
	const v = buf[0]  >> 4;
	if (v === 4) return buf.length >= 20 ? (buf[2]  << 8) | buf[3]  : 0;
	if (v === 6) return buf.length >= 40 ? ((buf[4]  << 8) | buf[5] ) + 40 : 0;
	return 0;
}

function prefixMatch(ip            , off        , addr            , bits        )          {
	const full = bits >> 3;
	for (let i = 0; i < full; i++) if (ip[off + i] !== addr[i]) return false;
	const rem = bits & 7;
	if (rem === 0) return true;
	const mask = (0xff << (8 - rem)) & 0xff;
	return (ip[off + full]  & mask) === (addr[full]  & mask);
}

                       
	            
	                 
	             
 

export function parseCidr(s        )       {
	const slash = s.indexOf("/");
	const a = slash < 0 ? s : s.slice(0, slash);
	const addr = a.includes(":") ? parseIPv6(a) : parseIPv4(a);
	if (!addr) throw new Error(`wireguard: bad address ${s}`);
	const max = addr.length * 8;
	const bits = slash < 0 ? max : Number(s.slice(slash + 1));
	if (!Number.isInteger(bits) || bits < 0 || bits > max) throw new Error(`wireguard: bad prefix ${s}`);
	// Zero the host bits.
	for (let i = 0; i < addr.length; i++) {
		const keep = Math.max(0, Math.min(8, bits - i * 8));
		addr[i] = addr[i]  & (0xff << (8 - keep)) & 0xff;
	}
	return { v6: addr.length === 16, addr, bits };
}

export function parseIPv4(s        )                    {
	const parts = s.split(".");
	if (parts.length !== 4) return null;
	const out = new Uint8Array(4);
	for (let i = 0; i < 4; i++) {
		const p = parts[i] ;
		if (!/^\d{1,3}$/.test(p) || Number(p) > 255) return null;
		out[i] = Number(p);
	}
	return out;
}

export function parseIPv6(s        )                    {
	const dbl = s.indexOf("::");
	if (dbl !== s.lastIndexOf("::")) return null;
	const words = (part        )                  => {
		if (part === "") return [];
		const out           = [];
		for (const w of part.split(":")) {
			if (w.includes(".")) {
				const v4 = parseIPv4(w);
				if (!v4) return null;
				out.push((v4[0]  << 8) | v4[1] , (v4[2]  << 8) | v4[3] );
			} else if (/^[0-9a-fA-F]{1,4}$/.test(w)) out.push(parseInt(w, 16));
			else return null;
		}
		return out;
	};
	let all          ;
	if (dbl < 0) {
		const w = words(s);
		if (!w || w.length !== 8) return null;
		all = w;
	} else {
		const head = words(s.slice(0, dbl));
		const tail = words(s.slice(dbl + 2));
		if (!head || !tail || head.length + tail.length > 7) return null;
		all = [...head, ...new Array        (8 - head.length - tail.length).fill(0), ...tail];
	}
	const out = new Uint8Array(16);
	for (let i = 0; i < 8; i++) {
		out[i * 2] = all[i]  >> 8;
		out[i * 2 + 1] = all[i]  & 0xff;
	}
	return out;
}

function fmt4(r         )         {
	return `${r.net >>> 24}.${(r.net >>> 16) & 255}.${(r.net >>> 8) & 255}.${r.net & 255}/${r.bits}`;
}

function fmt6(r         )         {
	const w           = [];
	for (let i = 0; i < 16; i += 2) w.push(((r.addr[i]  << 8) | r.addr[i + 1] ).toString(16));
	return `${w.join(":")}/${r.bits}`;
}
