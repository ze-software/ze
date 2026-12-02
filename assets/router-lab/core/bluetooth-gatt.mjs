// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// GattCentral: what VirtualLeController (bluetooth-le.ts) needs of a host's
// BLE central, as an abstract interface: the known devices and their
// advertisements, connect, discover, read, write, notifications and
// disconnects. js/web/bluetooth.ts implements it on the browser's Web
// Bluetooth (WebBluetoothCentral); FakeGattCentral below is a scriptable
// one for tests and the CLI's --bluetooth.
//
// Attributes are named by their place in the discovered tree (service,
// characteristic and descriptor indexes in discover()'s order), since Web
// Bluetooth hands out objects, not handles; the controller numbers the
// handles itself.

/** A device the central knows (in a browser: one the user granted), with what it advertises. */
                                 
	                                                                                                 
	           
	              
	                                                                        
	                 
	                                         
	              
	                 
	                          
	                                           
	                            
	                                      
	                                                                                             
	               
 

                                     
	             
 

                                         
	             
	                                                   
	                   
	                                  
 

                                  
	             
	                 
	                                          
	                                                              
	                    
 

/** Where an attribute is in the discovered tree; `desc` absent: the characteristic's value. */
                           
	                
	             
	              
 

/** Why a GATT operation failed, as the ATT error the guest gets. */
                           
	                      
	                       
	                               
	                              
	                           
	                  
	                  
	                 
	                
	           

export class GattError extends Error {
	         kind               ;
	constructor(kind               , message         ) {
		super(message ?? kind);
		this.name = "GattError";
		this.kind = kind;
	}
}

/** One connection to a device. Operations may be issued one at a time (the controller serializes them). */
                                 
	                                                                                        
	                                       
	                                          
	                                                                               
	                                                                        
	                                                      
	                                                                              
	                                                                            
	                                                                          
	                                               
	                   
 

/** A BLE central on the host. */
                              
	                        
	                             
	                            
	                                                                 
	                                                                 
	                                                                 
	                                                      
	                                                                                                         
	                         
	                                             
 

/** GATT characteristic property bits. */
export const GATT_PROP_BROADCAST = 0x01;
export const GATT_PROP_READ = 0x02;
export const GATT_PROP_WRITE_NO_RESPONSE = 0x04;
export const GATT_PROP_WRITE = 0x08;
export const GATT_PROP_NOTIFY = 0x10;
export const GATT_PROP_INDICATE = 0x20;
export const GATT_PROP_SIGNED_WRITE = 0x40;
export const GATT_PROP_EXTENDED = 0x80;

const BASE_SUFFIX = "-0000-1000-8000-00805f9b34fb";

/** A UUID as a canonical 128-bit string: a 16- or 32-bit number, or "180d", "0x180d" and full forms. */
export function canonicalUuid(u                 )         {
	if (typeof u === "number") return (u >>> 0).toString(16).padStart(8, "0") + BASE_SUFFIX;
	const s = u.trim().toLowerCase().replace(/^0x/, "");
	if (/^[0-9a-f]{4}$/.test(s)) return "0000" + s + BASE_SUFFIX;
	if (/^[0-9a-f]{8}$/.test(s)) return s + BASE_SUFFIX;
	if (/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(s)) return s;
	throw new Error(`not a UUID: ${u}`);
}

/** The 16-bit alias of a UUID on the Bluetooth base, else undefined. */
export function shortUuid(u        )                     {
	const s = canonicalUuid(u);
	return s.startsWith("0000") && s.endsWith(BASE_SUFFIX) ? parseInt(s.slice(4, 8), 16) : undefined;
}

/** A UUID as ATT bytes: 2 for a 16-bit alias, else 16 (little-endian). */
export function uuidBytes(u        )             {
	const short = shortUuid(u);
	if (short !== undefined) return Uint8Array.of(short & 0xff, short >> 8);
	const hex = canonicalUuid(u).replace(/-/g, "");
	const out = new Uint8Array(16);
	for (let i = 0; i < 16; i++) out[15 - i] = parseInt(hex.slice(i * 2, i * 2 + 2), 16);
	return out;
}

/** ATT UUID bytes (2 or 16, little-endian) as a canonical string. */
export function uuidFromBytes(b            )         {
	if (b.length === 2) return canonicalUuid(b[0]  | (b[1]  << 8));
	if (b.length === 4) return canonicalUuid((b[0]  | (b[1]  << 8) | (b[2]  << 16) | (b[3]  << 24)) >>> 0);
	if (b.length !== 16) throw new Error(`bad UUID length ${b.length}`);
	let hex = "";
	for (let i = 15; i >= 0; i--) hex += b[i] .toString(16).padStart(2, "0");
	return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}

/**
 * The guest's address of a device: a static random address (the top two
 * bits set) derived from its id, so the same device keeps its address
 * across connections and boots. Little-endian, as HCI carries it.
 */
export function deviceAddress(id        )             {
	// FNV-1a, 64 bits in two halves.
	let h1 = 0x811c9dc5, h2 = 0x01000193;
	for (let i = 0; i < id.length; i++) {
		const c = id.charCodeAt(i);
		h1 = Math.imul(h1 ^ c, 0x01000193) >>> 0;
		h2 = Math.imul(h2 ^ c ^ (h1 >>> 7), 0x01000193) >>> 0;
	}
	const a = Uint8Array.of(h1 & 0xff, (h1 >>> 8) & 0xff, (h1 >>> 16) & 0xff, (h1 >>> 24) & 0xff, h2 & 0xff, (h2 >>> 8) & 0xff);
	a[5] = a[5]  | 0xc0;
	// Neither all ones nor all zeros in the random part.
	if (a.every((x, i) => (i === 5 ? (x & 0x3f) === 0x3f : x === 0xff))) a[0] = 0xfe;
	if (a.every((x, i) => (i === 5 ? (x & 0x3f) === 0 : x === 0))) a[0] = 1;
	return a;
}

/** An address as text, most significant byte first ("C3:12:..."). */
export function formatAddress(a            )         {
	return [...a].reverse().map((b) => b.toString(16).padStart(2, "0").toUpperCase()).join(":");
}

/** "C3:12:..." as HCI's little-endian bytes. */
export function parseAddress(s        )             {
	const parts = s.split(":");
	if (parts.length !== 6 || parts.some((p) => !/^[0-9a-fA-F]{2}$/.test(p))) throw new Error(`not a Bluetooth address: ${s}`);
	return Uint8Array.from(parts.reverse().map((p) => parseInt(p, 16)));
}

// FakeGattCentral

                                 
	                      
	                   
	                                      
	                      
 

                                     
	                      
	                                                                     
	                                                                                                           
	                   
	                               
	                            
	                          
	                             
	                           
	                                                                                                   
	                                                   
 

                              
	                      
	                  
	                                      
 

                                 
	           
	              
	                                                       
	                                   
	              
	                        
	                                          
	                      
	                                                                           
	                 
 

/** One entry of FakeGattCentral.calls. */
                          
	                               
	                                  
	                                
	                                          
	                                                                                     
	                                                            
	                              

const PROP_BITS                         = {
	broadcast: GATT_PROP_BROADCAST, read: GATT_PROP_READ, writeWithoutResponse: GATT_PROP_WRITE_NO_RESPONSE,
	write: GATT_PROP_WRITE, notify: GATT_PROP_NOTIFY, indicate: GATT_PROP_INDICATE,
};

/** The CLI's --bluetooth peripheral: battery, heart rate (ticks while subscribed), and a loopback (write, then it notifies). */
export function fakeDemoPeripheral()                 {
	return {
		id: "unkernel-fake-peripheral",
		name: "unkernel fake",
		rssi: -50,
		services: [
			{ uuid: 0x180f, characteristics: [{ uuid: 0x2a19, properties: ["read", "notify"], value: Uint8Array.of(87) }] },
			{ uuid: 0x180d, characteristics: [{ uuid: 0x2a37, properties: ["notify"] }, { uuid: 0x2a38, properties: ["read"], value: Uint8Array.of(1) }] },
			{
				uuid: FAKE_LOOPBACK_SERVICE,
				characteristics: [{
					uuid: FAKE_LOOPBACK_CHAR, properties: ["read", "write", "writeWithoutResponse", "notify"], value: new TextEncoder().encode("hello"),
					descriptors: [{ uuid: 0x2901, value: new TextEncoder().encode("loopback") }],
					onWrite: (v) => v,
				}],
			},
		],
	};
}

/** The demo peripheral's loopback service and characteristic. */
export const FAKE_LOOPBACK_SERVICE = "7b6b0001-6b77-4274-8000-000000000001";
export const FAKE_LOOPBACK_CHAR = "7b6b0002-6b77-4274-8000-000000000001";

                     
	                  
	                                 
 

class FakeConnection                           {
	#central                 ;
	#st           ;
	#notify = new Set                                             ();
	#disc = new Set            ();
	#subs = new Set        ();
	#hr                                            ;
	open = true;

	constructor(central                 , st           ) {
		this.#central = central;
		this.#st = st;
	}

	async #wait()                {
		await new Promise((r) => setTimeout(r, this.#st.p.delayMs ?? 0));
		if (!this.open) throw new GattError("disconnected", "GATT Server is disconnected");
	}

	#find(path          )                                                {
		const c = this.#st.p.services[path.service]?.characteristics[path.char];
		if (!c) throw new GattError("failed", "no such characteristic");
		if (path.desc === undefined) return { c };
		const d = c.descriptors?.[path.desc];
		if (!d) throw new GattError("failed", "no such descriptor");
		return { c, d };
	}

	async discover()                             {
		this.#central.calls.push({ op: "discover", id: this.#st.p.id });
		await this.#wait();
		return this.#st.p.services.map((s) => ({
			uuid: canonicalUuid(s.uuid),
			primary: s.primary ?? true,
			characteristics: s.characteristics.map((c) => ({
				uuid: canonicalUuid(c.uuid),
				properties: c.properties.reduce((n, p) => n | (PROP_BITS[p] ?? 0), 0),
				descriptors: (c.descriptors ?? []).map((d) => ({ uuid: canonicalUuid(d.uuid) })),
			})),
		}));
	}

	async read(path          )                      {
		const { c, d } = this.#find(path);
		this.#central.calls.push({ op: "read", id: this.#st.p.id, uuid: canonicalUuid(d ? d.uuid : c.uuid) });
		await this.#wait();
		if (d) {
			if (d.error) throw new GattError(d.error);
			return (d.value ?? new Uint8Array(0)).slice();
		}
		if (c.readError) throw new GattError(c.readError);
		if (!c.properties.includes("read")) throw new GattError("read-not-permitted", "GATT operation not permitted.");
		return (c.value ?? new Uint8Array(0)).slice();
	}

	async write(path          , value            , withResponse         )                {
		const { c, d } = this.#find(path);
		this.#central.calls.push({ op: "write", id: this.#st.p.id, uuid: canonicalUuid(d ? d.uuid : c.uuid), value: value.slice(), withResponse });
		await this.#wait();
		if (d) {
			if (d.error) throw new GattError(d.error);
			d.value = value.slice();
			return;
		}
		if (c.writeError) throw new GattError(c.writeError);
		const ok = withResponse ? c.properties.includes("write") : c.properties.includes("writeWithoutResponse");
		if (!ok) throw new GattError("write-not-permitted", "GATT operation not permitted.");
		c.value = value.slice();
		const echo = c.onWrite?.(value.slice());
		if (echo) setTimeout(() => this.emit(path, echo), 0);
	}

	async subscribe(path          , on         )                {
		const { c } = this.#find(path);
		this.#central.calls.push({ op: "subscribe", id: this.#st.p.id, uuid: canonicalUuid(c.uuid), on });
		await this.#wait();
		if (!c.properties.includes("notify") && !c.properties.includes("indicate")) throw new GattError("not-supported", "The characteristic does not support notifications.");
		const key = `${path.service}/${path.char}`;
		if (on) this.#subs.add(key);
		else this.#subs.delete(key);
		// The heart rate measurement ticks once a second while subscribed.
		const hr = canonicalUuid(c.uuid) === canonicalUuid(0x2a37);
		if (hr && on && !this.#hr) {
			let bpm = 60;
			this.#hr = setInterval(() => this.emit(path, Uint8Array.of(0, bpm = bpm >= 80 ? 60 : bpm + 1)), 1000);
			(this.#hr                          ).unref?.();
		} else if (hr && !on && this.#hr) {
			clearInterval(this.#hr);
			this.#hr = undefined;
		}
	}

	/** Notify `value` on `path` if subscribed. */
	emit(path          , value            )       {
		if (!this.open || !this.#subs.has(`${path.service}/${path.char}`)) return;
		for (const l of this.#notify) try { l(path, value.slice()); } catch {}
	}

	onNotify(listener                                             )             {
		this.#notify.add(listener);
		return () => this.#notify.delete(listener);
	}

	onDisconnect(listener            )             {
		this.#disc.add(listener);
		return () => this.#disc.delete(listener);
	}

	#end()       {
		this.open = false;
		if (this.#hr) clearInterval(this.#hr);
		this.#hr = undefined;
		this.#subs.clear();
		if (this.#st.conn === this) this.#st.conn = undefined;
	}

	disconnect()       {
		if (!this.open) return;
		this.#central.calls.push({ op: "disconnect", id: this.#st.p.id });
		this.#end();
	}

	/** The device dropped the link. */
	remoteDisconnect()       {
		if (!this.open) return;
		this.#end();
		for (const l of this.#disc) try { l(); } catch {}
	}
}

/**
 * A scriptable central: peripherals with a GATT database (values,
 * notifications, errors, a loopback), added, removed and dropped at will,
 * and a record of every call.
 */
export class FakeGattCentral                        {
	         label = "Fake Bluetooth";
	         calls                 = [];
	scanning = false;
	#devs = new Map                   ();
	#onDevice = new Set                             ();
	#onRemove = new Set                      ();

	constructor(peripherals                   = []) {
		for (const p of peripherals) this.#devs.set(p.id, { p, conn: undefined });
	}

	#info(p                )                 {
		const adv = p.advertise ?? p.services.filter((s) => s.primary ?? true).map((s) => s.uuid);
		return { id: p.id, name: p.name, uuids: adv.map(canonicalUuid), rssi: p.rssi, seen: this.scanning };
	}

	devices()                   {
		return [...this.#devs.values()].map((s) => this.#info(s.p));
	}

	onDevice(listener                             )             {
		this.#onDevice.add(listener);
		return () => this.#onDevice.delete(listener);
	}

	onRemove(listener                      )             {
		this.#onRemove.add(listener);
		return () => this.#onRemove.delete(listener);
	}

	scan(on         )       {
		this.scanning = on;
		this.calls.push({ op: "scan", on });
	}

	/** Add (or replace) a peripheral. */
	add(p                )       {
		this.#devs.set(p.id, { p, conn: undefined });
		const d = this.#info(p);
		for (const l of this.#onDevice) try { l(d); } catch {}
	}

	/** Remove a peripheral (a forgotten device); a connection to it drops. */
	remove(id        )       {
		const st = this.#devs.get(id);
		if (!st) return;
		st.conn?.remoteDisconnect();
		this.#devs.delete(id);
		for (const l of this.#onRemove) try { l(id); } catch {}
	}

	peripheral(id        )                             {
		return this.#devs.get(id)?.p;
	}

	/** Whether the guest holds a connection to it. */
	connected(id        )          {
		return !!this.#devs.get(id)?.conn?.open;
	}

	async connect(id        )                          {
		this.calls.push({ op: "connect", id });
		const st = this.#devs.get(id);
		if (!st) throw new GattError("failed", `no device ${id}`);
		await new Promise((r) => setTimeout(r, st.p.delayMs ?? 0));
		if (st.p.connectError) throw new GattError("failed", st.p.connectError);
		st.conn?.remoteDisconnect();
		const c = new FakeConnection(this, st);
		st.conn = c;
		return c;
	}

	/** Notify a characteristic's new value (by UUIDs) to a subscribed guest. */
	notify(id        , charUuid                 , value            )          {
		const st = this.#devs.get(id);
		if (!st?.conn) return false;
		const want = canonicalUuid(charUuid);
		for (let s = 0; s < st.p.services.length; s++) {
			const cs = st.p.services[s] .characteristics;
			for (let c = 0; c < cs.length; c++) {
				if (canonicalUuid(cs[c] .uuid) !== want) continue;
				cs[c] .value = value.slice();
				st.conn.emit({ service: s, char: c }, value);
				return true;
			}
		}
		return false;
	}

	/** The device drops the link. */
	disconnectRemote(id        )       {
		this.#devs.get(id)?.conn?.remoteDisconnect();
	}
}
