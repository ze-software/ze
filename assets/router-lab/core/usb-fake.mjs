// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// FakeUsbBackend: a small USB device behind the UsbBackend interface
// (usb.ts), with WebUSB's rules, for tests and the CLI's --usb. As a
// browser's device it starts opened by nobody and configured (the OS's
// configuration 1), and it keeps WebUSB's restrictions: transfers need an
// open device, a claimed interface and an endpoint of its current
// alternate setting; the HID interface (a protected class) cannot be
// claimed (SecurityError); a pending transferIn cannot be cancelled, only
// ended by close(), reset(), selectConfiguration() or
// selectAlternateInterface() (AbortError) or an unplug (NotFoundError).
//
// Configuration 1:
//  - interface 0, vendor class, alternate setting 0: bulk OUT 0x01 and
//    bulk IN 0x81, a loopback (each OUT transfer comes back as one IN
//    transfer, split where an IN asks for less in whole packets; a read
//    asking for less than a packet's worth gets babble), and interrupt IN
//    0x82 (what vendor request 0x05 or interrupt() queues). Alternate
//    setting 1 adds isochronous IN 0x83, whose packets carry a counter.
//  - interface 1, HID (protected: the host hides it), interrupt IN 0x84.
// Vendor requests (device recipient): 0x01 IN reads the control buffer,
// 0x02 OUT writes it, 0x03 OUT halts endpoint wValue (its transfers stall
// until clearHalt()), 0x05 OUT queues its data on 0x82.
// The speed is "high" (default), "full" or "super" (with SuperSpeed
// endpoint companions and a BOS descriptor), with the packet sizes of
// that speed.

                                                                                                                                                  

                                 
	                                 
	                  
	                   
	                      
	               
 

/** One entry of FakeUsbBackend.calls: what the host asked, in order. */
                              
	           
	           
	                
 

class FakeError extends Error {
	constructor(name        , message = name) {
		super(message);
		this.name = name;
	}
}

const le16 = (n        ) => [n & 0xff, (n >> 8) & 0xff];

function strDesc(s        )             {
	const out = [2 + s.length * 2, 3];
	for (const ch of s) out.push(...le16(ch.charCodeAt(0)));
	return Uint8Array.from(out);
}

                  
	               
	                                  
	                           
 

/** The fake's endpoints: address -> [interface, alternate settings it is in, max packet]. */
                 
	              
	               
	                  
 

export class FakeUsbBackend                       {
	         info                ;
	         speed                          ;
	         calls                = [];
	         device            ;
	         config            ;
	         bos                        ;
	opened = false;
	/** The configuration the device is in (the OS's, as a browser finds it). */
	configuration                     = 1;
	claimed = new Set        ();
	alts = new Map                ();
	halted = new Set        ();
	resets = 0;
	/** Bytes that went through the loopback. */
	looped = 0;
	controlBuffer             = new Uint8Array(0);
	#eps = new Map               ();
	#loop               = [];
	#intr               = [];
	#readers = new Map                  ();
	#fail = new Map                ();
	#lost = new Set            ();
	#gone = false;
	#isoSeq = 0;

	constructor(opts                 = {}) {
		this.speed = opts.speed ?? "high";
		const vid = opts.vendorId ?? 0x1209, pid = opts.productId ?? 0x0001;
		const serial = opts.serialNumber ?? "kwusb-0001";
		this.info = { vendorId: vid, productId: pid, serialNumber: serial, manufacturerName: "unkernel", productName: "kwusb test device", label: opts.label ?? `USB ${vid.toString(16).padStart(4, "0")}:${pid.toString(16).padStart(4, "0")} kwusb test device` };
		const ss = this.speed === "super", hs = this.speed === "high";
		const bulk = ss ? 1024 : hs ? 512 : 64;
		const iso = ss || hs ? 512 : 256;
		this.#eps.set(0x01, { iface: 0, alts: [0, 1], maxPacket: bulk });
		this.#eps.set(0x81, { iface: 0, alts: [0, 1], maxPacket: bulk });
		this.#eps.set(0x82, { iface: 0, alts: [0, 1], maxPacket: 64 });
		this.#eps.set(0x83, { iface: 0, alts: [1], maxPacket: iso });
		this.#eps.set(0x84, { iface: 1, alts: [0], maxPacket: 8 });
		this.device = Uint8Array.from([18, 1, ...le16(ss ? 0x0300 : 0x0200), 0, 0, 0, ss ? 9 : 64, ...le16(vid), ...le16(pid), ...le16(0x0100), 1, 2, 3, 1]);
		const comp = (bpi        ) => (ss ? [6, 0x30, 0, 0, ...le16(bpi)] : []);
		const ep = (addr        , attr        , maxp        , interval        , bpi = 0) => [7, 5, addr, attr, ...le16(maxp), interval, ...comp(bpi)];
		const intInterval = ss || hs ? 4 : 1;
		const body = [
			// interface 0, alternate setting 0: the loopback and interrupt IN
			9, 4, 0, 0, 3, 0xff, 0, 0, 0,
			...ep(0x01, 2, bulk, 0), ...ep(0x81, 2, bulk, 0), ...ep(0x82, 3, 64, intInterval, 64),
			// interface 0, alternate setting 1: the same and isochronous IN
			9, 4, 0, 1, 4, 0xff, 0, 0, 0,
			...ep(0x01, 2, bulk, 0), ...ep(0x81, 2, bulk, 0), ...ep(0x82, 3, 64, intInterval, 64), ...ep(0x83, 5, iso, 1, iso),
			// interface 1: HID, which WebUSB does not let a page claim
			9, 4, 1, 0, 1, 3, 0, 0, 0,
			9, 0x21, 0x11, 0x01, 0, 1, 0x22, 0x20, 0,
			...ep(0x84, 3, 8, intInterval, 8),
		];
		this.config = Uint8Array.from([9, 2, ...le16(9 + body.length), 2, 1, 0, 0x80, 50, ...body]);
		this.bos = ss ? Uint8Array.from([5, 15, ...le16(22), 2, 7, 16, 2, 0, 0, 0, 0, 10, 16, 3, 0, ...le16(0x000e), 1, 0, 0, 0]) : undefined;
	}

	#call(op        , ...args           )       {
		this.calls.push({ at: performance.now(), op, args });
	}

	/** The calls of one kind, in order. */
	callsOf(op        )                {
		return this.calls.filter((c) => c.op === op);
	}

	/** Queue `data` on interrupt IN 0x82. */
	interrupt(data                     )       {
		this.#intr.push(typeof data === "string" ? new TextEncoder().encode(data) : data.slice());
		this.#pump(0x82);
	}

	/** Halt endpoint `address`: its transfers stall until clearHalt(). */
	stall(address        )       {
		this.halted.add(address);
		const rs = this.#readers.get(address) ?? [];
		this.#readers.set(address, []);
		for (const r of rs) r.resolve({ status: "stall" });
	}

	/** The next transfer on `address` rejects with an error of this name. */
	failNext(address        , name = "NetworkError")       {
		this.#fail.set(address, name);
	}

	/** Pending transferIn calls on `address` (the host's spare reads included). */
	pendingReads(address        )         {
		return this.#readers.get(address)?.length ?? 0;
	}

	/** The device is unplugged: listeners are told, pending transfers reject with NotFoundError, and everything fails. */
	unplug()       {
		this.#gone = true;
		this.opened = false;
		this.#abort("NotFoundError", "the device was disconnected");
		for (const l of this.#lost) try { l(); } catch {}
	}

	listen(lost            )             {
		this.#lost.add(lost);
		return () => this.#lost.delete(lost);
	}

	#abort(name        , message        , only                               )       {
		for (const [addr, rs] of this.#readers) {
			if (only && !only(addr)) continue;
			this.#readers.set(addr, []);
			for (const r of rs) r.reject(new FakeError(name, message));
		}
	}

	#check()       {
		if (this.#gone) throw new FakeError("NotFoundError", "the device was disconnected");
		if (!this.opened) throw new FakeError("InvalidStateError", "the device must be opened first");
	}

	/** An endpoint the current alternate setting of a claimed interface has. */
	#endpoint(address        )        {
		this.#check();
		const d = this.#eps.get(address);
		if (!d || this.configuration !== 1 || !d.alts.includes(this.alts.get(d.iface) ?? 0)) throw new FakeError("NotFoundError", `endpoint 0x${address.toString(16)} is not part of a claimed and selected alternate interface`);
		if (!this.claimed.has(d.iface)) throw new FakeError("InvalidStateError", `interface ${d.iface} is not claimed`);
		const f = this.#fail.get(address);
		if (f) {
			this.#fail.delete(address);
			throw new FakeError(f, `${f} (injected)`);
		}
		return d;
	}

	async open()                {
		this.#call("open");
		if (this.#gone) throw new FakeError("NotFoundError", "the device was disconnected");
		this.opened = true;
	}

	async close()                {
		this.#call("close");
		this.opened = false;
		this.claimed.clear();
		this.#abort("AbortError", "the device was closed");
	}

	async reset()                {
		this.#call("reset");
		this.#check();
		this.resets++;
		this.halted.clear();
		this.#loop = [];
		this.#intr = [];
		this.#abort("AbortError", "the device was reset");
	}

	async selectConfiguration(value        )                {
		this.#call("selectConfiguration", value);
		this.#check();
		if (value !== 1) throw new FakeError("NotFoundError", `no configuration ${value}`);
		if (this.configuration === value) return;
		this.configuration = value;
		this.alts.clear();
		this.claimed.clear();
		this.#abort("AbortError", "the configuration changed");
	}

	async claimInterface(n        )                {
		this.#call("claimInterface", n);
		this.#check();
		if (this.configuration !== 1 || (n !== 0 && n !== 1)) throw new FakeError("NotFoundError", `no interface ${n}`);
		if (n === 1) throw new FakeError("SecurityError", "the interface implements a protected class");
		this.claimed.add(n);
	}

	async releaseInterface(n        )                {
		this.#call("releaseInterface", n);
		this.#check();
		this.claimed.delete(n);
	}

	async selectAlternateInterface(n        , alt        )                {
		this.#call("selectAlternateInterface", n, alt);
		this.#check();
		if (!this.claimed.has(n)) throw new FakeError("InvalidStateError", `interface ${n} is not claimed`);
		if (n !== 0 || (alt !== 0 && alt !== 1)) throw new FakeError("NotFoundError", `no alternate setting ${alt}`);
		this.alts.set(n, alt);
		this.#abort("AbortError", "the alternate setting changed", (a) => this.#eps.get(a)?.iface === n);
	}

	async clearHalt(direction              , endpoint        )                {
		this.#call("clearHalt", direction, endpoint);
		this.#endpoint(endpoint | (direction === "in" ? 0x80 : 0));
		this.halted.delete(endpoint | (direction === "in" ? 0x80 : 0));
	}

	async controlTransferIn(setup                 , length        )                       {
		this.#call("controlTransferIn", { ...setup }, length);
		this.#check();
		const reply = (d            )              => ({ status: d.length > length ? "babble" : "ok", data: d.slice(0, length) });
		if (setup.requestType === "standard" && setup.recipient === "device") {
			if (setup.request === 6) {
				const type = setup.value >> 8, index = setup.value & 0xff;
				if (type === 1) return reply(this.device.subarray(0, length));
				if (type === 2 && index === 0) return reply(this.config.subarray(0, length));
				if (type === 3) {
					const s = [Uint8Array.of(4, 3, 0x09, 0x04), strDesc("unkernel"), strDesc("kwusb test device"), strDesc(this.info.serialNumber ?? "")][index];
					return s ? reply(s.subarray(0, length)) : { status: "stall" };
				}
				if (type === 15 && this.bos) return reply(this.bos.subarray(0, length));
				if (type === 6 && this.speed === "high") return reply(Uint8Array.from([10, 6, 0x00, 0x02, 0, 0, 0, 64, 1, 0]).subarray(0, length));
				return { status: "stall" };
			}
			if (setup.request === 0) return reply(Uint8Array.of(1, 0).subarray(0, length));
			return { status: "stall" };
		}
		if (setup.requestType === "vendor" && setup.recipient === "device" && setup.request === 0x01) return reply(this.controlBuffer.subarray(0, length));
		this.#recipient(setup);
		return { status: "stall" };
	}

	async controlTransferOut(setup                 , data             )                        {
		this.#call("controlTransferOut", { ...setup }, data?.slice());
		this.#check();
		const n = data?.length ?? 0;
		if (setup.requestType === "vendor" && setup.recipient === "device") {
			if (setup.request === 0x02) {
				this.controlBuffer = (data ?? new Uint8Array(0)).slice();
				return { status: "ok", bytesWritten: n };
			}
			if (setup.request === 0x03) {
				this.stall(setup.value & 0xff);
				return { status: "ok", bytesWritten: n };
			}
			if (setup.request === 0x05) {
				this.interrupt(data ?? new Uint8Array(0));
				return { status: "ok", bytesWritten: n };
			}
		}
		this.#recipient(setup);
		return { status: "stall", bytesWritten: 0 };
	}

	/** WebUSB's checks of a request to an interface or an endpoint. */
	#recipient(setup                 )       {
		if (setup.recipient === "interface") {
			const n = setup.index & 0xff;
			if (n === 1) throw new FakeError("SecurityError", "the interface implements a protected class");
			if (!this.claimed.has(n)) throw new FakeError("InvalidStateError", `interface ${n} is not claimed`);
		} else if (setup.recipient === "endpoint") {
			this.#endpoint(setup.index & 0xff);
		}
	}

	transferIn(endpoint        , length        )                       {
		const addr = endpoint | 0x80;
		this.#call("transferIn", endpoint, length);
		try {
			this.#endpoint(addr);
		} catch (e) {
			return Promise.reject(e);
		}
		if (addr !== 0x81 && addr !== 0x82) return Promise.reject(new FakeError("InvalidAccessError", `0x${addr.toString(16)} is not a bulk or interrupt endpoint`));
		if (this.halted.has(addr)) return Promise.resolve({ status: "stall" });
		return new Promise((resolve, reject) => {
			let rs = this.#readers.get(addr);
			if (!rs) this.#readers.set(addr, (rs = []));
			rs.push({ length, resolve, reject });
			this.#pump(addr);
		});
	}

	#pump(addr        )       {
		const rs = this.#readers.get(addr);
		const q = addr === 0x81 ? this.#loop : this.#intr;
		const maxp = this.#eps.get(addr) .maxPacket;
		while (rs?.length && q.length) {
			const r = rs.shift() ;
			const c = q[0] ;
			if (c.length <= r.length) {
				q.shift();
				r.resolve({ status: "ok", data: c });
			} else {
				q[0] = c.subarray(r.length);
				// Whole packets fit; a request that ends inside a packet overflows.
				r.resolve({ status: r.length % maxp === 0 ? "ok" : "babble", data: c.subarray(0, r.length) });
			}
		}
	}

	async transferOut(endpoint        , data            )                        {
		this.#call("transferOut", endpoint, data.length);
		this.#endpoint(endpoint);
		if (endpoint !== 0x01) throw new FakeError("InvalidAccessError", `0x${endpoint.toString(16)} is not an OUT endpoint`);
		if (this.halted.has(endpoint)) return { status: "stall", bytesWritten: 0 };
		this.#loop.push(data.slice());
		this.looped += data.length;
		this.#pump(0x81);
		return { status: "ok", bytesWritten: data.length };
	}

	async isochronousTransferIn(endpoint        , packetLengths          )                          {
		this.#call("isochronousTransferIn", endpoint, packetLengths.slice());
		this.#endpoint(endpoint | 0x80);
		if ((endpoint | 0x80) !== 0x83) throw new FakeError("InvalidAccessError", "not an isochronous endpoint");
		const maxp = this.#eps.get(0x83) .maxPacket;
		await new Promise((r) => setTimeout(r, 1));
		return {
			packets: packetLengths.map((len) => {
				const seq = this.#isoSeq++;
				const n = Math.min(len, maxp, 16);
				const data = new Uint8Array(n);
				for (let i = 0; i < n; i++) data[i] = (seq + i) & 0xff;
				return { status: len < n ? "babble" : "ok", data };
			}),
		};
	}

	async isochronousTransferOut(endpoint        , _data            , packetLengths          )                           {
		this.#call("isochronousTransferOut", endpoint, packetLengths.slice());
		this.#endpoint(endpoint);
		throw new FakeError("InvalidAccessError", "the device has no isochronous OUT endpoint");
	}
}
