// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The netmap's packet filter (tailcfg.FilterRule) on inbound IPv4, with
// the semantics of tailscale.com's wgengine/filter (runIn4):
//
//   - the destination must be one of this node's addresses;
//   - TCP: packets other than a bare SYN pass (replies and the rest of a
//     connection; a new inbound connection needs a SYN, which a rule must
//     allow: protocol, source in SrcIPs, destination IP and port in
//     DstPorts);
//   - UDP and SCTP: a datagram answering a flow this node started passes
//     (a small LRU table, filled by noteOutbound()); anything else needs
//     a rule (ports as for TCP);
//   - ICMP: echo replies and errors pass; other ICMP needs a rule whose
//     sources and destination IPs match (ports and protocols ignored);
//   - TSMP (99) passes; other protocols need a rule that names them and
//     opens every port of the destination;
//   - fragments after the first pass, unless they start within the first
//     80 bytes (where they could overwrite the transport header); a first
//     fragment too short for its transport header, multicast and
//     link-local destinations, and truncated packets are dropped.
//
// IPv6 entries in the rules are ignored (this filter sees IPv4 only), as
// are capability grants and "cap:" sources.

import type { FilterRule } from "./control-types.ts";

const PROTO_ICMP = 1, PROTO_IGMP = 2, PROTO_TCP = 6, PROTO_UDP = 17, PROTO_ICMP6 = 58, PROTO_TSMP = 99, PROTO_SCTP = 132;
/** A later fragment must start past the largest IPv4 header plus a TCP header (net/packet minFragBlks), in 8-byte blocks. */
const MIN_FRAG_BLOCKS = (60 + 20) / 8;
/** net/packet minTSMPSize. */
const MIN_TSMP = 7;
/** tailcfg: an empty IPProto means these. */
const DEFAULT_PROTOS = [PROTO_TCP, PROTO_UDP, PROTO_ICMP, PROTO_ICMP6];
/** UDP flows remembered for replies (Tailscale's LRU holds 512). */
const UDP_FLOWS = 512;
const UDP_FLOW_MS = 5 * 60_000;

/** An inclusive IPv4 range. */
interface Range4 { lo: number; hi: number }
interface Dst4 extends Range4 { first: number; last: number }
interface Rule4 {
	srcs: Range4[];
	dsts: Dst4[];
	protos: Set<number>;
	/** The rule named its protocols (other protocols match only then). */
	explicit: boolean;
}

/** Parses "1.2.3.4", "1.2.3.0/24", "1.2.3.4-1.2.3.9" or "*" (all of IPv4); null for IPv6 and anything else. */
export function parseRange4(s: string, bits?: number | null): Range4 | null {
	if (s === "*") return { lo: 0, hi: 0xffffffff };
	const dash = s.indexOf("-");
	if (dash > 0) {
		const lo = parseIp4(s.slice(0, dash)), hi = parseIp4(s.slice(dash + 1));
		return lo === null || hi === null || hi < lo ? null : { lo, hi };
	}
	const slash = s.indexOf("/");
	const ip = parseIp4(slash < 0 ? s : s.slice(0, slash));
	if (ip === null) return null;
	const n = slash < 0 ? (bits ?? 32) : Number(s.slice(slash + 1));
	if (!Number.isInteger(n) || n < 0 || n > 32) return null;
	const mask = n === 0 ? 0 : (0xffffffff << (32 - n)) >>> 0;
	const lo = (ip & mask) >>> 0;
	return { lo, hi: (lo | ~mask) >>> 0 };
}

export function parseIp4(s: string): number | null {
	const p = s.split(".");
	if (p.length !== 4) return null;
	let n = 0;
	for (const x of p) {
		if (!/^\d{1,3}$/.test(x) || Number(x) > 255) return null;
		n = n * 256 + Number(x);
	}
	return n;
}

const inRanges = (rs: Range4[], ip: number) => rs.some((r) => ip >= r.lo && ip <= r.hi);

export interface FilterStats {
	accepted: number;
	dropped: number;
	/** The reason of the last drop. */
	lastDrop: string;
}

/** The inbound filter for one node; rebuilt from each netmap with setRules(). */
export class PacketFilter {
	#rules: Rule4[] = [];
	#local = new Set<number>();
	/** Reversed outbound UDP flows ("src:sport>dst:dport" of the expected reply) -> last use. */
	#udp = new Map<string, number>();
	readonly stats: FilterStats = { accepted: 0, dropped: 0, lastDrop: "" };

	constructor(rules: FilterRule[] = [], local: number[] = []) {
		this.setRules(rules);
		this.setLocal(local);
	}

	setRules(rules: FilterRule[]): void {
		const out: Rule4[] = [];
		for (const r of rules ?? []) {
			const srcs: Range4[] = [];
			(r.SrcIPs ?? []).forEach((s, i) => {
				const x = parseRange4(s, r.SrcBits?.[i]);
				if (x) srcs.push(x);
			});
			const dsts: Dst4[] = [];
			for (const d of r.DstPorts ?? []) {
				const x = parseRange4(d.IP, d.Bits);
				if (x) dsts.push({ ...x, first: d.Ports?.First ?? 0, last: d.Ports?.Last ?? 65535 });
			}
			if (!srcs.length || !dsts.length) continue;
			const explicit = !!r.IPProto?.length;
			out.push({ srcs, dsts, protos: new Set(explicit ? r.IPProto : DEFAULT_PROTOS), explicit });
		}
		this.#rules = out;
	}

	/** This node's IPv4 addresses (u32): the only destinations let in. */
	setLocal(addrs: number[]): void {
		this.#local = new Set(addrs);
	}

	/** Remember an outbound IPv4 packet's UDP flow, so its replies pass. */
	noteOutbound(ip: Uint8Array): void {
		if (ip.length < 28 || ip[0]! >> 4 !== 4 || (ip[9] !== PROTO_UDP && ip[9] !== PROTO_SCTP)) return;
		if (((ip[6]! << 8) | ip[7]!) & 0x1fff) return; // not the first fragment
		const ihl = (ip[0]! & 15) * 4;
		if (ip.length < ihl + 4) return;
		// The reply's key: from the destination's address and port to the source's.
		const rkey = `${ip[9]}:${u32(ip, 16)}:${(ip[ihl + 2]! << 8) | ip[ihl + 3]!}>${u32(ip, 12)}:${(ip[ihl]! << 8) | ip[ihl + 1]!}`;
		this.#udp.delete(rkey);
		this.#udp.set(rkey, Date.now());
		if (this.#udp.size > UDP_FLOWS) this.#udp.delete(this.#udp.keys().next().value!);
	}

	/** Whether an inbound IPv4 packet may pass; counts the verdict. */
	allowIn(ip: Uint8Array): boolean {
		const why = this.check(ip);
		if (why === null) {
			this.stats.accepted++;
			return true;
		}
		this.stats.dropped++;
		this.stats.lastDrop = why;
		return false;
	}

	/** null when an inbound IPv4 packet may pass, else why not. */
	check(ip: Uint8Array): string | null {
		// pre() and decode4() in tailscale.com's wgengine/filter and net/packet.
		if (ip.length < 20 || ip[0]! >> 4 !== 4) return "not IPv4";
		const ihl = (ip[0]! & 15) * 4, total = (ip[2]! << 8) | ip[3]!;
		if (ip.length < total || ihl < 20 || ihl > total) return "malformed";
		const src = u32(ip, 12), dst = u32(ip, 16);
		if (dst >>> 28 === 14) return "multicast";
		if (dst >>> 16 === 0xa9fe) return "link-local";
		const proto = ip[9]!;
		const frag = (ip[6]! << 8) | ip[7]!, offset = frag & 0x1fff, more = (frag & 0x2000) !== 0;
		const sub = total - ihl;
		if (offset) {
			// A later fragment carries no header: it passes unless it could overlap the first one's (RFC 1858).
			return offset < MIN_FRAG_BLOCKS ? "fragment offset inside the transport header" : null;
		}
		const need = proto === PROTO_TCP ? 20 : proto === PROTO_UDP || proto === PROTO_ICMP || proto === PROTO_IGMP ? 8
			: proto === PROTO_SCTP ? 12 : proto === PROTO_TSMP ? MIN_TSMP : 0;
		if (sub < need || (proto === PROTO_TSMP && more) || proto === 0xff) return "malformed";
		// runIn4.
		if (!this.#local.has(dst)) return "destination not allowed";
		if (proto === PROTO_TSMP) return null;
		if (proto === PROTO_ICMP) {
			const type = ip[ihl]!;
			if ((type === 0 && ip[ihl + 1] === 0) || type === 3 || type === 11 || type === 12) return null; // echo reply, errors
			return this.#rules.some((r) => inRanges(r.srcs, src) && r.dsts.some((d) => dst >= d.lo && dst <= d.hi)) ? null : "no rule for ICMP";
		}
		if (proto === PROTO_TCP || proto === PROTO_UDP || proto === PROTO_SCTP) {
			const sport = (ip[ihl]! << 8) | ip[ihl + 1]!, dport = (ip[ihl + 2]! << 8) | ip[ihl + 3]!;
			if (proto === PROTO_TCP) {
				if ((ip[ihl + 13]! & 0x12) !== 0x02) return null; // not a bare SYN
			} else {
				const key = `${proto}:${src}:${sport}>${dst}:${dport}`;
				const seen = this.#udp.get(key);
				if (seen !== undefined && Date.now() - seen < UDP_FLOW_MS) {
					this.#udp.delete(key);
					this.#udp.set(key, Date.now());
					return null;
				}
			}
			for (const r of this.#rules) {
				if (!r.protos.has(proto) || !inRanges(r.srcs, src)) continue;
				for (const d of r.dsts) if (dst >= d.lo && dst <= d.hi && dport >= d.first && dport <= d.last) return null;
			}
			return proto === PROTO_TCP ? "no rule for TCP SYN" : proto === PROTO_UDP ? "no rule for UDP" : "no rule for SCTP";
		}
		// Other protocols: a rule naming the protocol whose destination has every port open.
		for (const r of this.#rules) {
			if (!r.protos.has(proto) || !inRanges(r.srcs, src)) continue;
			if (r.dsts.some((d) => d.first === 0 && d.last === 65535 && dst >= d.lo && dst <= d.hi)) return null;
		}
		return `no rule for protocol ${proto}`;
	}
}

function u32(b: Uint8Array, o: number): number {
	return ((b[o]! << 24) | (b[o + 1]! << 16) | (b[o + 2]! << 8) | b[o + 3]!) >>> 0;
}
