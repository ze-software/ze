// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The guest's listening TCP servers, as the top bar's Ports applet
// (components/applets/Ports.tsx) shows them: pure functions of what
// stats.ts's snippet prints (its @tcp and @own sections), so they work
// outside the browser too.
// - @tcp: the LISTEN lines (state 0A) of /proc/net/tcp and /proc/net/tcp6
//   as the kernel prints them (the wasm kernel has no IPv6, so tcp6 is
//   usually missing). Addresses are hex of the address as a native u32 (per
//   32-bit word for IPv6): little-endian here, as wasm is. Ports are hex.
// - @own: `inode pid comm` for the listening sockets whose owner was looked
//   up (a scan of /proc/<pid>/fd as the sampler's user, so only that user's
//   processes, or every one on the base shell, which runs as root), and
//   `x pid path`, the executables, whose name stands in for a vague comm
//   (Node's "MainThread").
// - groupPorts(): one entry per port (a server may listen on several
//   addresses, on IPv4 and IPv6), sorted by port, with its scope (all
//   interfaces, loopback only, or particular addresses), whether the
//   page's Browser reaches it (preview.ts: vm.fetch() connects to the
//   guest's 127.0.0.1, so 0.0.0.0, 127.0.0.1 and their IPv6 forms do; ::1
//   and a particular address do not), the owner when known, and a protocol
//   label for well-known services that do not speak HTTP (SSH, PostgreSQL,
//   ...), by port or by process name.

/** One listening socket. */
export interface Listener {
	port: number;
	/** The bound address, printed (0.0.0.0, 127.0.0.1, ::, ::1, ::ffff:127.0.0.1, ...). */
	addr: string;
	v6: boolean;
	/** The socket's owner, as the kernel lists it. */
	uid: number;
	inode: number;
}

/** Who holds a listening socket (the first process found with it open). */
export interface Owner { inode: number; pid: number; comm: string }

/** An IPv4 address from the kernel's hex (a native u32, little-endian). */
function v4(hex: string): string {
	const n = Number.parseInt(hex, 16);
	return [n & 255, (n >>> 8) & 255, (n >>> 16) & 255, n >>> 24].join(".");
}

/** An IPv6 address from the kernel's hex (four native u32 words), in its usual short form. */
function v6(hex: string): string {
	const bytes: number[] = [];
	for (let w = 0; w < 4; w++) {
		const n = Number.parseInt(hex.slice(w * 8, w * 8 + 8), 16);
		bytes.push(n & 255, (n >>> 8) & 255, (n >>> 16) & 255, n >>> 24);
	}
	if (bytes.slice(0, 10).every((b) => b === 0) && bytes[10] === 255 && bytes[11] === 255) return `::ffff:${bytes.slice(12).join(".")}`;
	const groups = Array.from({ length: 8 }, (_, i) => ((bytes[i * 2]! << 8) | bytes[i * 2 + 1]!).toString(16));
	// The longest run of two or more zero groups becomes ::.
	let best = -1, len = 0;
	for (let i = 0; i < 8;) {
		if (groups[i] !== "0") { i++; continue; }
		let j = i;
		while (j < 8 && groups[j] === "0") j++;
		if (j - i > len && j - i > 1) { best = i; len = j - i; }
		i = j;
	}
	if (best < 0) return groups.join(":");
	return `${groups.slice(0, best).join(":")}::${groups.slice(best + len).join(":")}`;
}

/** The @tcp section: LISTEN sockets (other states and malformed lines are left out). */
export function parseTcp(lines: string[]): Listener[] {
	const out: Listener[] = [];
	for (const l of lines) {
		const f = l.trim().split(/\s+/);
		// sl local rem st tx:rx tr:when retrnsmt uid timeout inode ...
		if (f.length < 10 || f[3] !== "0A") continue;
		const m = /^([0-9A-Fa-f]{8}|[0-9A-Fa-f]{32}):([0-9A-Fa-f]{4})$/.exec(f[1]!);
		const uid = Number(f[7]), inode = Number(f[9]);
		if (!m || !Number.isInteger(uid) || !Number.isInteger(inode)) continue;
		const port = Number.parseInt(m[2]!, 16), six = m[1]!.length === 32;
		if (port > 0) out.push({ port, addr: six ? v6(m[1]!) : v4(m[1]!), v6: six, uid, inode });
	}
	return out;
}

/** Process names that say nothing (a thread's name: Node calls its main thread so): the executable's name stands in. */
const VAGUE = new Set(["", "MainThread"]);

/**
 * The @own section: `inode pid comm` (comm may hold spaces, or be empty when
 * the process went) and `x pid path` (the executables the sampler could
 * read); a vague comm (VAGUE) becomes the executable's file name.
 */
export function parseOwners(lines: string[]): Owner[] {
	const out: Owner[] = [], exe = new Map<number, string>();
	for (const l of lines) {
		const x = /^x (\d+) (.+)$/.exec(l);
		if (x) { exe.set(+x[1]!, x[2]!.replace(/ \(deleted\)$/, "").replace(/^.*\//, "")); continue; }
		const m = /^(\d+) (\d+) ?(.*)$/.exec(l);
		if (m) out.push({ inode: +m[1]!, pid: +m[2]!, comm: m[3]!.trim() });
	}
	for (const o of out) if (VAGUE.has(o.comm)) o.comm = exe.get(o.pid) ?? o.comm;
	return out;
}

/** Well-known services that do not answer HTTP: a port's protocol label. */
const BY_PORT: Record<number, string> = {
	21: "FTP", 22: "SSH", 23: "Telnet", 25: "SMTP", 53: "DNS", 110: "POP3", 143: "IMAP", 389: "LDAP", 443: "HTTPS",
	445: "SMB", 465: "SMTP", 587: "SMTP", 993: "IMAP", 995: "POP3", 1433: "SQL Server", 1883: "MQTT", 2049: "NFS",
	3306: "MySQL", 3389: "RDP", 4369: "epmd", 5432: "PostgreSQL", 5672: "AMQP", 5900: "VNC", 6000: "X11", 6379: "Redis",
	9042: "Cassandra", 9092: "Kafka", 11211: "memcached", 27017: "MongoDB",
};
/** The same by process name, for a service on another port. */
const BY_COMM: Record<string, string> = {
	sshd: "SSH", dropbear: "SSH", postgres: "PostgreSQL", mysqld: "MySQL", mariadbd: "MySQL", "redis-server": "Redis",
	"valkey-server": "Redis", memcached: "memcached", mongod: "MongoDB", mosquitto: "MQTT", vncserver: "VNC", Xvnc: "VNC",
};

/** How far a port is reachable: every interface, the loopback only, or particular addresses. */
export type PortScope = "all" | "loopback" | "addr";

/** A port with its listeners put together. */
export interface GuestPort {
	port: number;
	scope: PortScope;
	/** The addresses it listens on (sorted). */
	addrs: string[];
	/** The Browser (vm.fetch(), vm.connect(): the guest's 127.0.0.1) reaches it. */
	reachable: boolean;
	/** The owner: its process name and pid when the sampler could see it, else null; the socket's uid. */
	comm: string | null;
	pid: number | null;
	uid: number;
	/** A protocol that is not HTTP (SSH, PostgreSQL, ...), or null: probably HTTP. */
	proto: string | null;
}

const ANY = new Set(["0.0.0.0", "::", "::ffff:0.0.0.0"]);
/** What a connection to the guest's 127.0.0.1 reaches. */
const VIA_LOOPBACK = new Set([...ANY, "127.0.0.1", "::ffff:127.0.0.1"]);
const isLoopback = (a: string) => a === "::1" || /^(?:::ffff:)?127\./.test(a);

/** One entry per port, sorted by port; `owners` by socket inode (missing: not known). */
export function groupPorts(list: Listener[], owners: ReadonlyMap<number, Owner | null> = new Map()): GuestPort[] {
	const by = new Map<number, Listener[]>();
	for (const l of list) by.set(l.port, [...(by.get(l.port) ?? []), l]);
	return [...by].sort(([a], [b]) => a - b).map(([port, ls]): GuestPort => {
		const addrs = [...new Set(ls.map((l) => l.addr))].sort();
		const owner = ls.map((l) => owners.get(l.inode)).find((o) => o?.comm) ?? null;
		const comm = owner?.comm || null;
		return {
			port, addrs, comm, pid: owner?.pid ?? null, uid: ls[0]!.uid,
			scope: addrs.some((a) => ANY.has(a)) ? "all" : addrs.every(isLoopback) ? "loopback" : "addr",
			reachable: addrs.some((a) => VIA_LOOPBACK.has(a)),
			proto: (comm && BY_COMM[comm]) || BY_PORT[port] || null,
		};
	});
}
