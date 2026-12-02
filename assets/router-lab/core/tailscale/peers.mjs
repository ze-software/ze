// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The peers of a netmap as WireGuard and the route table see them. Every
// prefix goes to exactly one peer: the one with the lowest node ID among
// those that list it (a subnet router taking over from another shows up
// as both listing it for a while). The whole assignment is recomputed on
// every netmap and each peer whose share changed is set again, so a
// prefix comes back to the remaining peer when the other one drops it or
// leaves.
//
// A peer's prefixes are its own addresses, plus with acceptRoutes the
// rest of its AllowedIPs (subnet routes). The IPv4 default route
// (0.0.0.0/0) is taken only from the exit node (`exitNode`, a node ID the
// client chose), and only if its AllowedIPs list it (advertised and
// approved): WireGuard then takes any source from it, and as a route it
// comes after every longer prefix. ::/0 is never taken (no IPv6), nor is
// a default route from any other peer. Destinations in `reserved` (the
// local stack's own ranges: see DEFAULT_RESERVED) are never routed to a
// peer, and prefixes that lie wholly inside them are dropped.

                                                   
import { keyFromText } from "./control-types.mjs";
import { parseRange4 } from "./filter.mjs";
import { parseCidr,               } from "./wireguard.mjs";

/**
 * IPv4 ranges never routed to a peer: this network (0/8), loopback,
 * multicast and above (224/3, the broadcast address included), link-local,
 * Tailscale's resolver address, and the ranges NetStack serves itself:
 * its subnet (10.0.2.0/24: gateway, DNS, the guest), the Wisp backend's
 * name addresses (198.18.0.0/15) and fetchRoutes' (198.51.100.0/24).
 */
export const DEFAULT_RESERVED = [
	"0.0.0.0/8", "127.0.0.0/8", "224.0.0.0/3", "169.254.0.0/16", "100.100.100.100/32",
	"10.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24",
];

                                                  

                            
	               
	                
	                         
	                                                                       
	                  
	                                                                            
	              
	                   
 

                                                                        

const isDefaultRoute = (p        ) => p === "0.0.0.0/0" || p === "::/0" || prefixKey(p)?.endsWith("/0") === true;
const DEFAULT4 = "4:00000000/0";

/** Whether a peer offers itself as an exit node: its AllowedIPs hold 0.0.0.0/0 (advertised, and approved by control). */
export const offersExit = (n          )          => n.AllowedIPs.some((p) => prefixKey(p) === DEFAULT4);

/**
 * The peer an exit node choice names (case and a trailing dot do not
 * matter): by a tailnet address, else its MagicDNS name, else that name's
 * first label, else its host name. Among several, one that offers itself
 * as an exit node, then the lowest node ID. Undefined if none.
 */
export function findExitNode(nodes                     , choice        )                       {
	const c = choice.trim().toLowerCase().replace(/\.$/, "");
	if (!c) return undefined;
	const rank = (n          ) => {
		if (n.Addresses.some((a) => a.replace(/\/\d+$/, "").toLowerCase() === c)) return 0;
		const name = (n.Name ?? "").toLowerCase().replace(/\.$/, "");
		if (name && name === c) return 1;
		if ((name && name.split(".")[0] === c) || (n.ComputedName ?? "").toLowerCase() === c) return 2;
		if ((n.Hostinfo?.Hostname ?? "").toLowerCase() === c) return 3;
		return 4;
	};
	let best                      , bestRank = 4;
	for (const n of nodes) {
		const r = rank(n);
		if (r > bestRank || r === 4) continue;
		if (best && r === bestRank && (offersExit(best) !== offersExit(n) ? offersExit(best) : best.ID < n.ID)) continue;
		best = n;
		bestRank = r;
	}
	return best;
}

/** A prefix normalised (host bits cleared), so that equal prefixes compare equal; null if it does not parse. */
function prefixKey(p        )                {
	try {
		const c = parseCidr(p);
		return `${c.v6 ? 6 : 4}:${hex(c.addr)}/${c.bits}`;
	} catch {
		return null;
	}
}

export class PeerTable {
	/** Peers by node key (hex). */
	peers = new Map                   ();
	/** IPv4 routes, longest prefix first. */
	routes           = [];
	/** The exit node's node ID (taken at the next sync()), null for none: its 0.0.0.0/0 is the default route. */
	exitNode                = null;
	         #acceptRoutes         ;
	         #reserved          ;
	#cache = new Map                       ();

	constructor(opts                                                  = {}) {
		this.#acceptRoutes = opts.acceptRoutes ?? false;
		this.#reserved = (opts.reserved ?? DEFAULT_RESERVED).map((r) => parseRange4(r)).filter((r)              => !!r);
	}

	/** Whether an IPv4 address lies in a reserved range. */
	reserved(ip        )          {
		return this.#reserved.some((r) => ip >= r.lo && ip <= r.hi);
	}

	/**
	 * Takes the netmap's peers: WireGuard gets every new peer, every peer
	 * whose share of the prefixes changed, and loses the ones that left.
	 */
	sync(nodes                     , wg          , log                        = () => {})       {
		const next = new Map                   ();
		const owner = new Map                (); // prefix key -> peer id
		const wanted = new Map                  ();
		for (const node of [...nodes].sort((a, b) => a.ID - b.ID)) {
			if (!node.Key || node.Expired) continue;
			let key            , disco                    = null;
			try {
				key = keyFromText(node.Key, "nodekey");
				if (node.DiscoKey) disco = keyFromText(node.DiscoKey, "discokey");
			} catch {
				continue;
			}
			const id = hex(key);
			if (next.has(id)) continue;
			const old = this.peers.get(id);
			next.set(id, { node, key, disco, allowed: old?.allowed ?? [], pongs: old?.pongs ?? 0, pongWindow: old?.pongWindow ?? 0 });
			const own = new Set(node.Addresses);
			const list           = [];
			for (const p of this.#acceptRoutes ? [...node.Addresses, ...node.AllowedIPs] : node.Addresses) {
				if (isDefaultRoute(p)) continue;
				if (!this.#acceptRoutes && !own.has(p)) continue;
				const k = prefixKey(p);
				if (!k || owner.has(k)) continue; // a lower node ID has it
				owner.set(k, id);
				list.push(p);
			}
			if (node.ID === this.exitNode && offersExit(node) && !owner.has(DEFAULT4)) {
				owner.set(DEFAULT4, id);
				list.push("0.0.0.0/0");
			}
			wanted.set(id, list);
		}
		for (const [id, old] of this.peers) if (!next.has(id)) wg.removePeer(old.key);
		for (const [id, p] of next) {
			const list = wanted.get(id) ;
			const fresh = !this.peers.has(id);
			if (!fresh && p.allowed.join() === list.join()) continue;
			try {
				wg.setPeer(p.key, { allowedIPs: list });
				p.allowed = list;
			} catch (e) {
				log(`[tailscale] peer ${p.node.Name ?? p.node.ID}: ${(e         )?.message ?? e}`);
				next.delete(id);
			}
		}
		this.peers = next;
		const routes           = [];
		for (const p of next.values()) {
			for (const pre of p.allowed) {
				if (pre.includes(":")) continue;
				const r = parseRange4(pre);
				if (!r || this.#reserved.some((x) => r.lo >= x.lo && r.hi <= x.hi)) continue;
				routes.push({ ...r, bits: prefixBits(pre), peer: p });
			}
		}
		this.routes = routes.sort((a, b) => b.bits - a.bits);
		this.#cache.clear();
	}

	/** The route for an IPv4 destination; none for a reserved one. */
	lookup(dst        )                {
		const hit = this.#cache.get(dst);
		if (hit !== undefined) return hit;
		let found                = null;
		if (!this.reserved(dst)) for (const r of this.routes) if (dst >= r.lo && dst <= r.hi) { found = r; break; }
		if (this.#cache.size >= 4096) this.#cache.clear();
		this.#cache.set(dst, found);
		return found;
	}

	clear()       {
		this.peers.clear();
		this.routes = [];
		this.#cache.clear();
	}
}

function prefixBits(p        )         {
	const i = p.indexOf("/");
	return i < 0 ? 32 : Number(p.slice(i + 1));
}

const HEX = Array.from({ length: 256 }, (_, i) => i.toString(16).padStart(2, "0"));
export function hex(b            )         {
	let s = "";
	for (let i = 0; i < b.length; i++) s += HEX[b[i] ];
	return s;
}
