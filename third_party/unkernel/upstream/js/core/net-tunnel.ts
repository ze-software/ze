// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The packet work between NetStack and a layer-3 tunnel (NetTunnel, e.g.
// the Tailscale client): a 1:1 rewrite of the guest's address (10.0.2.15)
// to the tunnel's and back while the guest does not own the tunnel address
// itself (and, through RewrittenFlows, for the flows that began that way),
// passing packets as they are once it does (tunnelPass), and keeping
// packets within the tunnel's MTU either way.
//
// Guest -> tunnel (egress): the source becomes the tunnel address. kwnet
// offloads checksums and TSO, so the guest's TCP and UDP checksums are
// partial and its TCP segments up to 64 KiB: whole TCP and UDP packets
// get their checksum computed here, and a TCP packet larger than the MTU
// is cut into segments (PSH and FIN on the last, CWR on the first) that
// fit. SYNs have their MSS clamped to MTU - 40. Another packet larger
// than the MTU is fragmented, or, with DF, refused (the caller answers
// ICMP fragmentation needed with the MTU, so the guest's path MTU drops
// to it). A first fragment from the guest carries a complete checksum
// (Linux completes it before fragmenting), adjusted for the new source;
// later fragments carry none. In an ICMP error the guest sends, the
// quoted packet's destination is rewritten too.
//
// Tunnel -> guest (ingress): the destination becomes the guest's, with
// incremental checksum updates (RFC 1624; the guest checks none, as kwnet
// marks frames CHECKSUM_UNNECESSARY, but they stay right), SYN and
// SYN-ACK MSS clamped, and the quoted source of an ICMP error rewritten,
// so the guest matches it to its socket.
//
// RemoteTunnel is a NetTunnel for a NetStack in a kernel worker whose
// tunnel runs on the owner's thread: packets cross as messages, and the
// routes (with an exit node selected, 0.0.0.0/0), names, the DNS servers
// of an exit node and whether the guest owns the address (all it needs to
// answer synchronously) come as a NetTunnelConfig whenever they change; a
// DHCP discover from the guest drops the last at once and is passed on.

import type { NetTunnel, NetTunnelResolver } from "./net.ts";

/** Tailscale's (and the default) tunnel MTU. */
export const TUNNEL_MTU = 1280;

const PROTO_ICMP = 1, PROTO_TCP = 6, PROTO_UDP = 17;
const DF = 0x4000, MF = 0x2000;

/** What a RemoteTunnel needs to act like the tunnel it stands for (structured-cloneable). */
export interface NetTunnelConfig {
	/** The tunnel's IPv4 address, "" before it has one. */
	ipv4: string;
	/** Prefixes ("a.b.c.d/n") whose destinations belong to the tunnel. */
	claims: string[];
	/** Prefixes the tunnel can reach; a claimed destination outside them has no route. */
	routes: string[];
	/** Names it answers (lower case, no trailing dot) -> IPv4 addresses. */
	names: Record<string, string[]>;
	/** Domains whose names it alone answers (an unknown one does not exist), as it does single labels. */
	suffixes: string[];
	/** It knows its names (else names under `suffixes` and single labels cannot be answered yet). */
	known: boolean;
	/** The address the guest owns itself (NetTunnel.guestAddress), "" when none: packets for it then pass unrewritten. */
	guest?: string;
	mtu: number;
	/** NetTunnel.exitDNS: with an exit node selected, the DNS servers to ask through the tunnel ([] while it cannot); null or absent without one. */
	exitDNS?: NetTunnelResolver[] | null;
}

/**
 * A tunnel's answer for a name (NetTunnel.resolve): its addresses; [] for
 * a single label or a name under `suffixes` it does not have; null for
 * those while it does not know its names yet; undefined for other names.
 */
export function resolveTunnelName(names: ReadonlyMap<string, string[]>, suffixes: readonly string[], known: boolean, name: string): string[] | null | undefined {
	const n = name.toLowerCase().replace(/\.$/, "");
	if (!n) return undefined;
	const a = known ? names.get(n) : undefined;
	if (a) return a;
	if (!n.includes(".") || suffixes.some((s) => n === s || n.endsWith(`.${s}`))) return known ? [] : null;
	return undefined;
}

/** Counters of the tunnel path (NetStats.tunnel). */
export interface NetTunnelStats {
	/** Packets to the tunnel (after segmentation) and their bytes. */
	tx: number;
	txBytes: number;
	/** Packets from the tunnel to the guest and their bytes. */
	rx: number;
	rxBytes: number;
	/** Guest packets the tunnel had no route for (answered ICMP host unreachable). */
	noRoute: number;
	/** Oversized DF packets answered with ICMP fragmentation needed. */
	fragNeeded: number;
	/** TCP packets cut into MTU-sized segments, and non-DF packets fragmented. */
	segmented: number;
	fragmented: number;
	/** Tunnel packets not for the tunnel address, or malformed. */
	dropped: number;
	/** "address" while the guest owns the tunnel address (packets pass unrewritten), else "rewrite" (10.0.2.15 is mapped). */
	mode: "address" | "rewrite";
	/** Packets that went either way unrewritten (from or to the guest's own tunnel address). */
	passed: number;
	/** Guest packets for the tunnel from neither 10.0.2.15 nor the tunnel address (dropped). */
	badSource: number;
	/** Guest DNS queries forwarded through the tunnel (an exit node: NetTunnel.exitDNS) and answered, and those that were not (SERVFAIL). */
	dnsForwarded: number;
	dnsFailed: number;
}

export const newTunnelStats = (): NetTunnelStats => ({ tx: 0, txBytes: 0, rx: 0, rxBytes: 0, noRoute: 0, fragNeeded: 0, segmented: 0, fragmented: 0, dropped: 0, mode: "rewrite", passed: 0, badSource: 0, dnsForwarded: 0, dnsFailed: 0 });

// ---- checksums ----

function sum16(b: Uint8Array, off: number, len: number, s = 0): number {
	const end = off + len;
	let i = off;
	for (; i + 1 < end; i += 2) s += (b[i]! << 8) | b[i + 1]!;
	if (i < end) s += b[i]! << 8;
	return s;
}

function fold(s: number): number {
	while (s > 0xffff) s = (s & 0xffff) + Math.floor(s / 65536);
	return ~s & 0xffff;
}

const u16 = (b: Uint8Array, o: number) => (b[o]! << 8) | b[o + 1]!;
const put16 = (b: Uint8Array, o: number, v: number) => { b[o] = v >> 8; b[o + 1] = v & 255; };
const u32 = (b: Uint8Array, o: number) => ((b[o]! << 24) | (b[o + 1]! << 16) | (b[o + 2]! << 8) | b[o + 3]!) >>> 0;
const put32 = (b: Uint8Array, o: number, v: number) => { b[o] = v >>> 24; b[o + 1] = (v >>> 16) & 255; b[o + 2] = (v >>> 8) & 255; b[o + 3] = v & 255; };

/** RFC 1624 incremental update of the checksum at `off` for a 16-bit word changing from `from` to `to`. */
function adjust16(b: Uint8Array, off: number, from: number, to: number): void {
	let s = (~u16(b, off) & 0xffff) + (~from & 0xffff) + to;
	while (s > 0xffff) s = (s & 0xffff) + (s >>> 16);
	put16(b, off, ~s & 0xffff);
}

/** The same for a 32-bit address. */
function adjust32(b: Uint8Array, off: number, from: number, to: number): void {
	adjust16(b, off, from >>> 16, to >>> 16);
	adjust16(b, off, from & 0xffff, to & 0xffff);
}

function ipChecksum(ip: Uint8Array): void {
	const ihl = (ip[0]! & 15) * 4;
	put16(ip, 10, 0);
	put16(ip, 10, fold(sum16(ip, 0, ihl)));
}

/** Computes the whole TCP or UDP checksum of an unfragmented packet. */
function l4Checksum(ip: Uint8Array): void {
	const ihl = (ip[0]! & 15) * 4, proto = ip[9]!, len = ip.length - ihl;
	const at = ihl + (proto === PROTO_TCP ? 16 : 6);
	if (len < (proto === PROTO_TCP ? 20 : 8)) return;
	put16(ip, at, 0);
	const pseudo = u16(ip, 12) + u16(ip, 14) + u16(ip, 16) + u16(ip, 18) + proto + len;
	const c = fold(sum16(ip, ihl, len, pseudo));
	put16(ip, at, proto === PROTO_UDP && c === 0 ? 0xffff : c);
}

/** Lowers a SYN's MSS option to at most `mss`; `adjust` keeps the checksum right (else the caller recomputes it). */
function clampMss(ip: Uint8Array, mss: number, adjust: boolean): void {
	const ihl = (ip[0]! & 15) * 4;
	if (ip.length < ihl + 20 || !(ip[ihl + 13]! & 0x02)) return;
	const end = Math.min(ip.length, ihl + (ip[ihl + 12]! >> 4) * 4);
	for (let i = ihl + 20; i < end;) {
		const kind = ip[i]!;
		if (kind === 0) break;
		if (kind === 1) { i++; continue; }
		const len = ip[i + 1]!;
		if (len < 2 || i + len > end) break;
		if (kind === 2 && len === 4) {
			const cur = u16(ip, i + 2);
			if (cur > mss) {
				if (adjust) adjust16(ip, ihl + 16, cur, mss);
				put16(ip, i + 2, mss);
			}
			return;
		}
		i += len;
	}
}

/** In an ICMP error, the quoted packet's address at `which` (12: source, 16: destination) from `from` to `to`; the ICMP checksum is recomputed. */
function rewriteQuote(ip: Uint8Array, which: 12 | 16, from: number, to: number): void {
	const ihl = (ip[0]! & 15) * 4;
	const type = ip[ihl]!;
	if (ip.length < ihl + 8 + 20 || !(type === 3 || type === 4 || type === 5 || type === 11 || type === 12)) return;
	const q = ihl + 8;
	if (ip[q]! >> 4 !== 4 || u32(ip, q + which) !== from) return;
	const qihl = (ip[q]! & 15) * 4;
	put32(ip, q + which, to);
	if (ip.length >= q + 12) adjust32(ip, q + 10, from, to);
	// The quoted TCP or UDP checksum, when the quote reaches it (it covers the pseudo-header).
	const qproto = ip[q + 9]!, first = (u16(ip, q + 6) & 0x1fff) === 0;
	const at = q + qihl + (qproto === PROTO_TCP ? 16 : 6);
	if (first && (qproto === PROTO_TCP || qproto === PROTO_UDP) && ip.length >= at + 2 && !(qproto === PROTO_UDP && u16(ip, at) === 0)) adjust32(ip, at, from, to);
	put16(ip, ihl + 2, 0);
	put16(ip, ihl + 2, fold(sum16(ip, ihl, ip.length - ihl)));
}

// ---- egress ----

/** tunnelEgress's answer for a DF packet larger than the MTU. */
export const FRAG_NEEDED = "frag-needed";

/**
 * A guest packet (an IPv4 packet the caller owns, trimmed to its total
 * length) for the tunnel: its source rewritten to `tun`, as packets
 * within `mtu`. FRAG_NEEDED for a DF packet that must not be cut, null
 * for one that is malformed.
 */
export function tunnelEgress(ip: Uint8Array, tun: number, mtu: number, stats?: NetTunnelStats): Uint8Array[] | typeof FRAG_NEEDED | null {
	if (ip.length < 20) return null;
	const ihl = (ip[0]! & 15) * 4;
	if (ihl < 20 || ip.length < ihl) return null;
	const from = u32(ip, 12);
	const flags = u16(ip, 6), proto = ip[9]!;
	const fragment = (flags & 0x1fff) !== 0 || (flags & MF) !== 0;
	put32(ip, 12, tun);
	if (fragment) {
		// Only a first fragment holds the L4 header, and its checksum is complete.
		if ((flags & 0x1fff) === 0) {
			const at = ihl + (proto === PROTO_TCP ? 16 : proto === PROTO_UDP ? 6 : -1);
			if (at > ihl && ip.length >= at + 2 && !(proto === PROTO_UDP && u16(ip, at) === 0)) adjust32(ip, at, from, tun);
		}
	} else if (proto === PROTO_TCP) {
		clampMss(ip, mtu - 40, false);
		if (ip.length > mtu) return segmentTcp(ip, mtu, stats);
		l4Checksum(ip);
	} else if (proto === PROTO_UDP) {
		l4Checksum(ip);
	} else if (proto === PROTO_ICMP) {
		rewriteQuote(ip, 16, from, tun);
	}
	if (ip.length <= mtu) {
		ipChecksum(ip);
		return [ip];
	}
	if (flags & DF) return FRAG_NEEDED;
	return fragment4(ip, mtu, stats);
}

/** A TCP packet (checksum not yet computed) as segments of at most `mtu`, each with its checksums. */
function segmentTcp(ip: Uint8Array, mtu: number, stats?: NetTunnelStats): Uint8Array[] | null {
	const ihl = (ip[0]! & 15) * 4;
	if (ip.length < ihl + 20) return null;
	const hdr = ihl + (ip[ihl + 12]! >> 4) * 4;
	const room = mtu - hdr;
	if (room <= 0 || ip.length < hdr) return null;
	const data = ip.subarray(hdr);
	const seq = u32(ip, ihl + 4), id = u16(ip, 4), flags = ip[ihl + 13]!;
	const out: Uint8Array[] = [];
	for (let off = 0, i = 0; off < data.length; off += room, i++) {
		const n = Math.min(room, data.length - off);
		const s = new Uint8Array(hdr + n);
		s.set(ip.subarray(0, hdr));
		s.set(data.subarray(off, off + n), hdr);
		put16(s, 2, s.length);
		put16(s, 4, (id + i) & 0xffff);
		put32(s, ihl + 4, (seq + off) >>> 0);
		let f = flags;
		if (off + n < data.length) f &= ~0x09; // FIN, PSH: the last segment's
		if (i > 0) f &= ~0x80; // CWR: the first's
		s[ihl + 13] = f;
		l4Checksum(s);
		ipChecksum(s);
		out.push(s);
	}
	if (stats) stats.segmented++;
	return out;
}

/** Fragments an IPv4 packet (or fragment) without DF into pieces of at most `mtu`. */
function fragment4(ip: Uint8Array, mtu: number, stats?: NetTunnelStats): Uint8Array[] | null {
	const ihl = (ip[0]! & 15) * 4;
	const step = Math.floor((mtu - ihl) / 8) * 8;
	if (step <= 0) return null;
	const flags = u16(ip, 6);
	const base = (flags & 0x1fff) * 8, more = flags & MF;
	const data = ip.subarray(ihl);
	const out: Uint8Array[] = [];
	for (let off = 0; off < data.length; off += step) {
		const n = Math.min(step, data.length - off);
		const f = new Uint8Array(ihl + n);
		f.set(ip.subarray(0, ihl));
		f.set(data.subarray(off, off + n), ihl);
		put16(f, 2, f.length);
		put16(f, 6, (flags & DF) | ((off + n < data.length || more) ? MF : 0) | ((base + off) >> 3));
		ipChecksum(f);
		out.push(f);
	}
	if (stats) stats.fragmented++;
	return out;
}

// ---- ingress ----

/**
 * A tunnel packet for the guest, rewritten in place (`ip` is the caller's
 * copy, trimmed to its total length): destination `tun` -> `guest`. False
 * if it is not for `tun` or malformed.
 */
export function tunnelIngress(ip: Uint8Array, tun: number, guest: number, mtu: number): boolean {
	if (ip.length < 20 || ip[0]! >> 4 !== 4) return false;
	const ihl = (ip[0]! & 15) * 4;
	if (ihl < 20 || ip.length < ihl || u32(ip, 16) !== tun) return false;
	put32(ip, 16, guest);
	adjust32(ip, 10, tun, guest);
	const proto = ip[9]!;
	if ((u16(ip, 6) & 0x1fff) !== 0) return true; // a later fragment: no L4 header
	if (proto === PROTO_TCP && ip.length >= ihl + 20) {
		adjust32(ip, ihl + 16, tun, guest);
		clampMss(ip, mtu - 40, true);
	} else if (proto === PROTO_UDP && ip.length >= ihl + 8) {
		if (u16(ip, ihl + 6) !== 0) adjust32(ip, ihl + 6, tun, guest);
	} else if (proto === PROTO_ICMP) {
		rewriteQuote(ip, 12, tun, guest);
	}
	return true;
}

/**
 * A tunnel packet for a guest that owns the tunnel address: as it is, but
 * for a SYN's MSS (clamped, checksum kept right). False if it is not for
 * `tun` or malformed.
 */
export function tunnelPass(ip: Uint8Array, tun: number, mtu: number): boolean {
	if (ip.length < 20 || ip[0]! >> 4 !== 4) return false;
	const ihl = (ip[0]! & 15) * 4;
	if (ihl < 20 || ip.length < ihl || u32(ip, 16) !== tun) return false;
	if (ip[9] === PROTO_TCP && (u16(ip, 6) & 0x1fff) === 0 && ip.length >= ihl + 20) clampMss(ip, mtu - 40, true);
	return true;
}

/**
 * The flows NetStack rewrote (10.0.2.15 on the guest's side), so that
 * once the guest owns the tunnel address their packets are still
 * rewritten while new flows pass as they are. Keyed by protocol, remote
 * address and port, and the guest's port (an ICMP echo's identifier);
 * least recently used out past 4096, and dropped after 10 minutes idle.
 */
export class RewrittenFlows {
	#flows = new Map<string, number>();

	/** A rewritten guest packet (its source already the tunnel address). */
	note(ip: Uint8Array): void {
		const k = flowKey(ip, false);
		if (!k) return;
		this.#flows.delete(k);
		this.#flows.set(k, performance.now());
		if (this.#flows.size > 4096) this.#flows.delete(this.#flows.keys().next().value!);
	}

	/** Whether a tunnel packet belongs to a rewritten flow (an ICMP error: by the packet it quotes). */
	has(ip: Uint8Array): boolean {
		if (!this.#flows.size) return false;
		const k = flowKey(ip, true);
		if (!k) return false;
		const at = this.#flows.get(k);
		if (at === undefined) return false;
		if (performance.now() - at > 600_000) {
			this.#flows.delete(k);
			return false;
		}
		return true;
	}

	clear(): void {
		this.#flows.clear();
	}
}

/** protocol/remote/remote port/guest port of a guest packet (`inbound` false) or a tunnel packet. */
function flowKey(ip: Uint8Array, inbound: boolean): string | null {
	if (ip.length < 20 || (u16(ip, 6) & 0x1fff) !== 0) return null;
	const ihl = (ip[0]! & 15) * 4, proto = ip[9]!;
	if (ip.length < ihl + 8) return null;
	if (proto === PROTO_TCP || proto === PROTO_UDP) {
		const sport = u16(ip, ihl), dport = u16(ip, ihl + 2);
		return inbound ? `${proto}/${u32(ip, 12)}/${sport}/${dport}` : `${proto}/${u32(ip, 16)}/${dport}/${sport}`;
	}
	if (proto !== PROTO_ICMP) return null;
	const type = ip[ihl]!;
	if (type === 0 || type === 8) return `1/${u32(ip, inbound ? 12 : 16)}/0/${u16(ip, ihl + 4)}`;
	// An error about a guest packet: the key of the packet it quotes (sent by the guest, so outbound).
	if (inbound && (type === 3 || type === 11 || type === 12) && ip.length >= ihl + 8 + 28) return flowKey(ip.subarray(ihl + 8), false);
	return null;
}

// ---- a tunnel on the other side of a message channel ----

interface Range4 { lo: number; hi: number }

function parsePrefix(p: string): Range4 | null {
	const [a, b] = p.split("/");
	const parts = a!.split(".").map(Number);
	if (parts.length !== 4 || parts.some((x) => !(x >= 0 && x <= 255))) return null;
	const n = b === undefined ? 32 : Number(b);
	const ip = ((parts[0]! << 24) | (parts[1]! << 16) | (parts[2]! << 8) | parts[3]!) >>> 0;
	const mask = n === 0 ? 0 : (0xffffffff << (32 - n)) >>> 0;
	return { lo: (ip & mask) >>> 0, hi: (ip | ~mask) >>> 0 };
}

const inRanges = (rs: Range4[], ip: number) => rs.some((r) => ip >= r.lo && ip <= r.hi);

/**
 * A NetTunnel whose real tunnel is elsewhere (the owner of a kernel
 * worker): sendPacket() queues packets for `post` (one call per
 * microtask, the packets' buffers transferable), deliver() hands the
 * other side's packets to the NetStack, configure() takes its routes and
 * names.
 */
export class RemoteTunnel implements NetTunnel {
	ipv4 = 0;
	/** The address the guest owns, from the config; 0 also from a guestReset() until the next config says otherwise. */
	guestAddress = 0;
	mtu = TUNNEL_MTU;
	onPacket: ((ip: Uint8Array) => void) | null = null;
	#post: (packets: Uint8Array[]) => void;
	#onReset: (() => void) | undefined;
	#out: Uint8Array[] = [];
	#bytes = 0;
	#claims: Range4[] = [];
	#routes: Range4[] = [];
	#names = new Map<string, string[]>();
	#suffixes: string[] = [];
	#known = false;
	/** NetTunnel.exitDNS, from the config. */
	exitDNS: NetTunnelResolver[] | null = null;

	/** `config`: the tunnel as it was when the worker started (it claims its ranges from the first packet on). */
	constructor(post: (packets: Uint8Array[]) => void, config?: NetTunnelConfig, onReset?: () => void) {
		this.#post = post;
		this.#onReset = onReset;
		if (config) this.configure(config);
	}

	/** The guest set its network up again: rewrite at once, and tell the other side (which configures the guest). */
	guestReset(): void {
		this.guestAddress = 0;
		this.#onReset?.();
	}

	configure(c: NetTunnelConfig): void {
		this.guestAddress = c.guest ? parsePrefix(c.guest)!.lo : 0;
		this.#suffixes = c.suffixes ?? [];
		this.#known = !!c.known;
		this.ipv4 = c.ipv4 ? parsePrefix(c.ipv4)!.lo : 0;
		this.mtu = c.mtu || TUNNEL_MTU;
		this.#claims = c.claims.map(parsePrefix).filter((r): r is Range4 => !!r);
		this.#routes = c.routes.map(parsePrefix).filter((r): r is Range4 => !!r);
		this.#names = new Map(Object.entries(c.names));
		this.exitDNS = c.exitDNS ? c.exitDNS.map((r) => ({ ip: r.ip >>> 0, port: r.port })) : null;
	}

	routesIPv4(dst: number): boolean {
		return inRanges(this.#claims, dst) || inRanges(this.#routes, dst);
	}

	sendPacket(ip: Uint8Array): boolean {
		if (!this.ipv4 || ip.length < 20 || !inRanges(this.#routes, u32(ip, 16))) return false;
		const own = ip.byteOffset === 0 && ip.byteLength === ip.buffer.byteLength ? ip : ip.slice();
		this.#bytes += own.length;
		if (this.#out.push(own) === 1) queueMicrotask(() => this.flush());
		if (this.#bytes >= 65536 || this.#out.length >= 64) this.flush();
		return true;
	}

	/** Posts what is queued now (also done once per microtask). */
	flush(): void {
		const packets = this.#out;
		this.#out = [];
		this.#bytes = 0;
		if (packets.length) this.#post(packets);
	}

	/** Packets from the other side, for the guest. */
	deliver(packets: Uint8Array[]): void {
		const to = this.onPacket;
		if (to) for (const p of packets) to(p);
	}

	resolve(name: string): string[] | null | undefined {
		return resolveTunnelName(this.#names, this.#suffixes, this.#known, name);
	}
}
