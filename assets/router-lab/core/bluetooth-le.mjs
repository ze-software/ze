// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// VirtualLeController: an emulated LE-only Bluetooth controller at the HCI
// level (a BluetoothController, bluetooth.ts), for a host whose BLE is a
// GATT client API only (the browser's Web Bluetooth, through a GattCentral:
// bluetooth-gatt.ts). It answers the HCI commands Linux's init and mgmt
// paths send, synthesizes advertising reports for the devices the central
// knows while the guest scans, and on an LE connection terminates the link
// itself: L2CAP's fixed channels on this side, with ATT (CID 4) as a GATT
// server that proxies the remote device's database.
//
// The feature set is the smallest that keeps Linux and BlueZ on simple
// paths: Bluetooth 4.2 (HCI and LMP 8), LE only (LMP features: LE
// supported, BR/EDR not supported), no LE features (no encryption, no
// connection parameter request, data length extension, privacy, extended
// advertising or scanning, 2M or coded PHY), the central role only (LE
// states: passive and active scanning, initiating), legacy scanning and
// connecting, a filter accept list of 16 and no resolving list. The
// supported-commands bitmap lists exactly what is answered; anything else
// gets Command Complete with Unknown HCI Command (logged once per opcode),
// advertising (the peripheral role) included.
//
// Devices: the central's devices (in a browser the ones the user granted)
// appear as connectable ADV_IND reports while the guest scans, at a static
// random address derived from the device's id (deviceAddress()), with
// flags, the advertised service UUIDs, the name (in the scan response when
// it does not fit) and whatever a watched advertisement adds (RSSI, TX
// power, manufacturer and service data). Without duplicate filtering each
// device is reported every SCAN_REPEAT_MS; with it once per scan, again
// when its data changes, and again after DUP_REPEAT_MS (as a controller's
// small duplicate table forgets). The first reports of a scan come
// FIRST_REPORT_MS after it is enabled, as a device's advertising interval
// spaces them on air: Linux drops reports that arrive before its
// discovery state has moved on from starting, which it does only after the
// Scan Enable's Command Complete.
// when its data changes.
//
// A connection (LE Create Connection to an address, or to the first known
// device on the accept list) is the central's connect(); then LE Connection
// Complete, and the remote database is discovered in the background (ATT
// requests wait for it). The handle table: a synthesized GAP service
// (Device Name, Appearance) and GATT service (Service Changed with its
// CCCD), then the remote's services (its own GAP and GATT services are left
// out: browsers hide or restrict them), each characteristic's declaration,
// value and descriptors, and a CCCD where it can notify or indicate and the
// browser hid the remote's one. A CCCD write is the central's
// subscribe(); notifications go out as notifications or, with only the
// indicate bit set, as indications that wait for the confirmation.
// Remote operations run one at a time per link (Web Bluetooth refuses
// overlapping ones). Errors become ATT errors (GattError kinds), and a
// remote disconnect is Disconnection Complete (Remote User Terminated).
//
// L2CAP signalling (CID 5): credit-based connection requests are refused
// (SPSM not supported), anything else is a Command Reject. SMP (CID 6): the
// host's OS pairs, out of the page's sight, so a Pairing Request gets
// Pairing Failed (Pairing Not Supported); a characteristic that needs
// security fails with Insufficient Authentication or Encryption.
//
// Flow control: every ACL packet from the host is counted back with
// Number of Completed Packets (one event per microtask), which Linux needs
// or it stops sending.

                                                                         
import { H4_ACL, H4_COMMAND, H4_EVENT } from "./bluetooth.mjs";
import {
	GATT_PROP_EXTENDED, GATT_PROP_INDICATE, GATT_PROP_NOTIFY, GATT_PROP_READ, GATT_PROP_WRITE, GATT_PROP_WRITE_NO_RESPONSE,
	GattError, canonicalUuid, deviceAddress, formatAddress, parseAddress, shortUuid, uuidBytes, uuidFromBytes,
	                                                                                                                    
} from "./bluetooth-gatt.mjs";

/** How often a device is reported again while the guest scans without duplicate filtering. */
export const SCAN_REPEAT_MS = 1000;
/** With duplicate filtering, a device unchanged is reported again after this long. */
export const DUP_REPEAT_MS = 3000;
/** The first reports of a scan, this long after it is enabled. */
export const FIRST_REPORT_MS = 100;
/** The ATT MTU this server offers. */
export const ATT_MTU = 517;
/** LE ACL data packet length and count (LE Read Buffer Size). */
export const LE_ACL_MTU = 251;
export const LE_ACL_PACKETS = 16;
const ACCEPT_LIST_SIZE = 16;
const HCI_VERSION = 0x08; // 4.2
const MANUFACTURER = 0x05f1; // The Linux Foundation (as BlueZ's emulator)

// HCI status codes.
const ST_UNKNOWN_COMMAND = 0x01;
const ST_UNKNOWN_CONN = 0x02;
const ST_MEMORY_FULL = 0x07;
const ST_DISALLOWED = 0x0c;
const ST_INVALID_PARAMS = 0x12;
const ST_REMOTE_USER = 0x13;
const ST_LOCAL_HOST = 0x16;
const ST_CONN_FAILED = 0x3e;

// ATT.
const ATT_ERROR_RSP = 0x01;
const ATT_ERR                         = {
	invalidHandle: 0x01, readNotPermitted: 0x02, writeNotPermitted: 0x03, invalidPdu: 0x04, insufficientAuthentication: 0x05,
	requestNotSupported: 0x06, invalidOffset: 0x07, insufficientAuthorization: 0x08, attributeNotFound: 0x0a,
	attributeNotLong: 0x0b, invalidLength: 0x0d, unlikely: 0x0e, insufficientEncryption: 0x0f, unsupportedGroupType: 0x10,
	cccdImproper: 0xfd,
};
const KIND_TO_ATT                                = {
	"read-not-permitted": 0x02, "write-not-permitted": 0x03, "insufficient-authentication": 0x05, "insufficient-authorization": 0x08,
	"insufficient-encryption": 0x0f, "invalid-offset": 0x07, "invalid-length": 0x0d, "not-supported": 0x06, disconnected: 0x0e, failed: 0x0e,
};

const U_PRIMARY = canonicalUuid(0x2800);
const U_SECONDARY = canonicalUuid(0x2801);
const U_INCLUDE = canonicalUuid(0x2802);
const U_CHAR = canonicalUuid(0x2803);
const U_CCCD = canonicalUuid(0x2902);
const U_GAP = canonicalUuid(0x1800);
const U_GATT = canonicalUuid(0x1801);

/** The supported-commands bitmap: [octet, bit] of every command answered. */
const COMMANDS                          = [
	[0, 5], // Disconnect
	[2, 7], // Read Remote Version Information
	[5, 6], // Set Event Mask
	[5, 7], // Reset
	[14, 3], // Read Local Version Information
	[14, 5], // Read Local Supported Features
	[14, 7], // Read Buffer Size
	[15, 1], // Read BD_ADDR
	[25, 0], // LE Set Event Mask
	[25, 1], // LE Read Buffer Size
	[25, 2], // LE Read Local Supported Features
	[25, 4], // LE Set Random Address
	[26, 2], // LE Set Scan Parameters
	[26, 3], // LE Set Scan Enable
	[26, 4], // LE Create Connection
	[26, 5], // LE Create Connection Cancel
	[26, 6], // LE Read Filter Accept List Size
	[26, 7], // LE Clear Filter Accept List
	[27, 0], // LE Add Device To Filter Accept List
	[27, 1], // LE Remove Device From Filter Accept List
	[27, 2], // LE Connection Update
	[27, 5], // LE Read Remote Features
	[27, 7], // LE Rand
	[28, 3], // LE Read Supported States
];

const le16 = (v        ) => [v & 0xff, (v >> 8) & 0xff];
const rd16 = (b            , at        ) => b[at]  | (b[at + 1]  << 8);
const hex = (a            ) => [...a].map((x) => x.toString(16).padStart(2, "0")).join("");

                
	               
	             
	                                                                       
	                   
	                                    
	                
	                                             
	             
	                                             
	               
	                                                                                       
	                
	                                                 
	                 
 

                
	               
	           
	                 
	                 
	                     
	            
	           
	                     
	                                   
	                   
	                                        
	                      
	                                                            
	                           
	              
	                          
	                          
	                    
	                                                                       
	                                                         
	                               
	                         
	                
 

                   
	                             
	                 
	                       
	                    
	                
	                
	                    
	                   
 

                                   
	                     
	                                                                                                                                    
	                              
	               
	                            
 

/** What the controller is doing, for a page to show (onActivity). */
                                    
	                                                                                  
	                  
	                                      
	                    
 

                                 
	                 
	                        
	                   
	                    
	                    
	                      
 

/** A random address for a controller: unicast, locally administered (little-endian). */
export function randomControllerAddress()             {
	const a = new Uint8Array(6);
	globalThis.crypto.getRandomValues(a);
	a[5] = (a[5]  & 0xfc) | 0x02;
	return a;
}

export class VirtualLeController                                {
	         bus = "virtual";
	         label        ;
	/** BD_ADDR, little-endian. */
	         address            ;
	         central             ;
	         stats                 = { commands: 0, unknownCommands: 0, advReports: 0, connections: 0, attRequests: 0, notifications: 0 };
	#log                       ;
	#sink                           ;
	#unsub                    = [];
	#unknownLogged = new Set        ();
	#eventMask = Uint8Array.of(0xff, 0xff, 0xfb, 0xff, 0x07, 0xf8, 0xbf, 0x3d);
	#leMask = Uint8Array.of(0x1f, 0, 0, 0, 0, 0, 0, 0);
	#scanParams = { active: false, filter: 0 };
	#scanning = false;
	#filterDup = false;
	#reported = new Map                                     ();
	#scanTimer                                            ;
	#accept = new Set        ();
	#devices = new Map                        ();
	#pending                     ;
	#links = new Map              ();
	#nextHandle = 0x40;
	#completed = new Map                ();
	#activity = new Set                                ();
	#epoch = 0;

	constructor(opts                  ) {
		this.central = opts.central;
		this.label = opts.label ?? opts.central.label ?? "Bluetooth";
		this.address = typeof opts.address === "string" ? parseAddress(opts.address) : opts.address?.slice() ?? randomControllerAddress();
		if (this.address.length !== 6) throw new Error("bluetooth: an address is 6 bytes");
		this.#log = opts.log ?? ((m) => console.error(m));
	}

	/** The controller's address as text. */
	get addressText()         {
		return formatAddress(this.address);
	}

	get scanning()          {
		return this.#scanning;
	}

	get activity()                    {
		return { scanning: this.#scanning, connected: [...this.#links.values()].map((l) => l.id) };
	}

	/** Scanning started or stopped, a link came or went; returns the unsubscribe. */
	onActivity(listener                                )             {
		this.#activity.add(listener);
		return () => this.#activity.delete(listener);
	}

	#changed()       {
		const a = this.activity;
		for (const l of this.#activity) try { l(a); } catch {}
	}

	attach(sink               )       {
		this.#sink = sink;
		this.#reset(false);
		this.#refreshDevices();
		this.#unsub.push(this.central.onDevice((d) => this.#onDevice(d)));
		if (this.central.onRemove) this.#unsub.push(this.central.onRemove((id) => this.#onRemove(id)));
	}

	open()       {}

	/** The kernel closed the transport (power off): links and scanning end, as after a reset. */
	close()       {
		this.#reset(false);
	}

	detach()       {
		this.#reset(false);
		for (const u of this.#unsub) u();
		this.#unsub = [];
		this.#sink = undefined;
	}

	send(packet            )       {
		if (!this.#sink || packet.length < 2) return;
		if (packet[0] === H4_COMMAND) this.#command(packet.subarray(1));
		else if (packet[0] === H4_ACL) this.#acl(packet.subarray(1));
		// SCO and ISO: this controller has neither.
	}

	// HCI events

	#emit(code        , params                   )       {
		if (!this.#sink) return;
		const p = Uint8Array.from(params                     );
		const out = new Uint8Array(3 + p.length);
		out[0] = H4_EVENT;
		out[1] = code;
		out[2] = p.length;
		out.set(p, 3);
		this.#sink.packet(out);
	}

	#masked(code        )          {
		const bit = code - 1;
		return bit >= 0 && bit < 64 && !(this.#eventMask[bit >> 3]  & (1 << (bit & 7)));
	}

	#event(code        , params                   )       {
		if (!this.#masked(code)) this.#emit(code, params);
	}

	#complete(opcode        , params                   )       {
		this.#emit(0x0e, [1, ...le16(opcode), ...Array.from(params)]);
	}

	#status(opcode        , status        )       {
		this.#emit(0x0f, [status, 1, ...le16(opcode)]);
	}

	#leEvent(sub        , params                   )       {
		if (this.#masked(0x3e)) return;
		const bit = sub - 1;
		if (!(this.#leMask[bit >> 3]  & (1 << (bit & 7)))) return;
		this.#emit(0x3e, [sub, ...Array.from(params)]);
	}

	#reset(full = true)       {
		this.#epoch++;
		for (const l of [...this.#links.values()]) this.#dropLink(l, undefined);
		this.#links.clear();
		if (this.#pending) this.#pending.cancelled = true;
		this.#pending = undefined;
		this.#completed.clear();
		this.#setScan(false);
		this.#accept.clear();
		this.#reported.clear();
		if (full) {
			this.#eventMask = Uint8Array.of(0xff, 0xff, 0xfb, 0xff, 0x07, 0xf8, 0xbf, 0x3d);
			this.#leMask = Uint8Array.of(0x1f, 0, 0, 0, 0, 0, 0, 0);
			this.#scanParams = { active: false, filter: 0 };
		}
	}

	#command(cmd            )       {
		if (cmd.length < 3) return;
		const op = rd16(cmd, 0);
		const p = cmd.subarray(3, 3 + cmd[2] );
		this.stats.commands++;
		switch (op) {
		case 0x0c03: // Reset
			this.#reset(true);
			this.#complete(op, [0]);
			break;
		case 0x0c01: // Set Event Mask
			if (p.length >= 8) this.#eventMask = p.slice(0, 8);
			this.#complete(op, [0]);
			break;
		case 0x1001: // Read Local Version Information
			this.#complete(op, [0, HCI_VERSION, 0, 0, HCI_VERSION, ...le16(MANUFACTURER), 0, 0]);
			break;
		case 0x1002: { // Read Local Supported Commands
			const bits = new Uint8Array(64);
			for (const [o, b] of COMMANDS) bits[o] = bits[o]  | (1 << b);
			this.#complete(op, [0, ...bits]);
			break;
		}
		case 0x1003: // Read Local Supported Features: LE supported (controller), BR/EDR not supported
			this.#complete(op, [0, 0, 0, 0, 0, 0x60, 0, 0, 0]);
			break;
		case 0x1005: // Read Buffer Size: no BR/EDR buffers
			this.#complete(op, [0, 0, 0, 0, 0, 0, 0, 0]);
			break;
		case 0x1009: // Read BD_ADDR
			this.#complete(op, [0, ...this.address]);
			break;
		case 0x0406: // Disconnect
			this.#disconnectCmd(op, p);
			break;
		case 0x041d: { // Read Remote Version Information
			const link = p.length >= 2 ? this.#links.get(rd16(p, 0) & 0x0fff) : undefined;
			this.#status(op, link ? 0 : ST_UNKNOWN_CONN);
			if (link) queueMicrotask(() => this.#event(0x0c, [0, ...le16(link.handle), HCI_VERSION, 0xff, 0xff, 0, 0]));
			break;
		}
		case 0x2001: // LE Set Event Mask
			if (p.length >= 8) this.#leMask = p.slice(0, 8);
			this.#complete(op, [0]);
			break;
		case 0x2002: // LE Read Buffer Size
			this.#complete(op, [0, ...le16(LE_ACL_MTU), LE_ACL_PACKETS]);
			break;
		case 0x2003: // LE Read Local Supported Features: none
			this.#complete(op, [0, 0, 0, 0, 0, 0, 0, 0, 0]);
			break;
		case 0x2005: // LE Set Random Address
			this.#complete(op, [this.#scanning ? ST_DISALLOWED : 0]);
			break;
		case 0x200b: // LE Set Scan Parameters
			if (this.#scanning) {
				this.#complete(op, [ST_DISALLOWED]);
				break;
			}
			if (p.length < 7) {
				this.#complete(op, [ST_INVALID_PARAMS]);
				break;
			}
			this.#scanParams = { active: p[0] === 1, filter: p[6]  & 1 };
			this.#complete(op, [0]);
			break;
		case 0x200c: // LE Set Scan Enable
			if (p.length < 2) {
				this.#complete(op, [ST_INVALID_PARAMS]);
				break;
			}
			this.#complete(op, [0]);
			this.#filterDup = p[1] === 1;
			this.#setScan(p[0] === 1);
			break;
		case 0x200d: // LE Create Connection
			this.#createConnection(op, p);
			break;
		case 0x200e: // LE Create Connection Cancel
			this.#cancelConnection(op);
			break;
		case 0x200f: // LE Read Filter Accept List Size
			this.#complete(op, [0, ACCEPT_LIST_SIZE]);
			break;
		case 0x2010: // LE Clear Filter Accept List
			this.#accept.clear();
			this.#complete(op, [0]);
			break;
		case 0x2011: // LE Add Device To Filter Accept List
			if (p.length < 7) this.#complete(op, [ST_INVALID_PARAMS]);
			else if (this.#accept.size >= ACCEPT_LIST_SIZE) this.#complete(op, [ST_MEMORY_FULL]);
			else {
				this.#accept.add(hex(p.subarray(1, 7)));
				this.#complete(op, [0]);
			}
			break;
		case 0x2012: // LE Remove Device From Filter Accept List
			if (p.length >= 7) this.#accept.delete(hex(p.subarray(1, 7)));
			this.#complete(op, [0]);
			break;
		case 0x2013: { // LE Connection Update
			const link = p.length >= 10 ? this.#links.get(rd16(p, 0) & 0x0fff) : undefined;
			this.#status(op, link ? 0 : ST_UNKNOWN_CONN);
			if (link) {
				const interval = Math.max(6, Math.min(3200, rd16(p, 2)));
				const latency = rd16(p, 6), timeout = rd16(p, 8);
				queueMicrotask(() => this.#leEvent(0x03, [0, ...le16(link.handle), ...le16(interval), ...le16(latency), ...le16(timeout)]));
			}
			break;
		}
		case 0x2016: { // LE Read Remote Features
			const link = p.length >= 2 ? this.#links.get(rd16(p, 0) & 0x0fff) : undefined;
			this.#status(op, link ? 0 : ST_UNKNOWN_CONN);
			if (link) queueMicrotask(() => this.#leEvent(0x04, [0, ...le16(link.handle), 0, 0, 0, 0, 0, 0, 0, 0]));
			break;
		}
		case 0x2018: { // LE Rand
			const r = new Uint8Array(8);
			globalThis.crypto.getRandomValues(r);
			this.#complete(op, [0, ...r]);
			break;
		}
		case 0x201c: // LE Read Supported States: passive and active scanning, initiating (central)
			this.#complete(op, [0, 0x70, 0, 0, 0, 0, 0, 0, 0]);
			break;
		default:
			this.stats.unknownCommands++;
			if (!this.#unknownLogged.has(op)) {
				this.#unknownLogged.add(op);
				this.#log(`[bluetooth] unknown HCI command 0x${op.toString(16).padStart(4, "0")} (OGF 0x${(op >> 10).toString(16)}, OCF 0x${(op & 0x3ff).toString(16)})`);
			}
			this.#complete(op, [ST_UNKNOWN_COMMAND]);
			break;
		}
	}

	// Scanning

	#refreshDevices()       {
		this.#devices.clear();
		for (const d of this.central.devices()) this.#devices.set(hex(deviceAddress(d.id)), d);
	}

	#onDevice(d                )       {
		const key = hex(deviceAddress(d.id));
		const merged                 = { ...this.#devices.get(key), id: d.id };
		for (const [k, v] of Object.entries(d)) if (v !== undefined) (merged                                      )[k] = v;
		this.#devices.set(key, merged);
		if (this.#scanning) this.#report(key, this.#devices.get(key) );
		this.#tryPending();
	}

	#onRemove(id        )       {
		this.#devices.delete(hex(deviceAddress(id)));
		for (const l of this.#links.values()) if (l.id === id) this.#dropLink(l, ST_REMOTE_USER);
	}

	#setScan(on         )       {
		if (on === this.#scanning) {
			// Enabled again: report everything again.
			if (on) this.#reported.clear();
			return;
		}
		this.#scanning = on;
		if (this.#scanTimer) clearInterval(this.#scanTimer);
		this.#scanTimer = undefined;
		this.#reported.clear();
		try { this.central.scan?.(on); } catch (e) { this.#log(`[bluetooth] scan: ${(e         )?.message ?? e}`); }
		if (on) {
			this.#refreshDevices();
			const epoch = this.#epoch;
			const first = setTimeout(() => {
				if (this.#epoch === epoch && this.#scanning) this.#reportAll();
			}, FIRST_REPORT_MS);
			(first                          ).unref?.();
			this.#scanTimer = setInterval(() => this.#reportAll(), SCAN_REPEAT_MS);
			(this.#scanTimer                          ).unref?.();
		}
		this.#changed();
	}

	#reportAll()       {
		if (!this.#scanning) return;
		for (const [key, d] of this.#devices) this.#report(key, d);
	}

	/** Report one device if the filters let it through. */
	#report(key        , d                )       {
		if (!this.#scanning || !this.#sink) return;
		if (this.#scanParams.filter && !this.#accept.has(key)) return;
		if ([...this.#links.values()].some((l) => l.id === d.id)) return; // connected: it does not advertise
		const { adv, rsp } = advertisingData(d);
		const sig = hex(adv) + "/" + hex(rsp);
		const last = this.#reported.get(key);
		const now = performance.now();
		if (this.#filterDup && last?.sig === sig && now - last.at < DUP_REPEAT_MS) return;
		this.#reported.set(key, { sig, at: now });
		const addr = deviceAddress(d.id);
		const rssi = d.rssi === undefined ? 127 : Math.max(-127, Math.min(20, Math.round(d.rssi)));
		const one = (type        , data            ) => this.#leEvent(0x02, [1, type, 0x01, ...addr, data.length, ...data, rssi & 0xff]);
		one(0x00, adv); // ADV_IND
		if (this.#scanParams.active) one(0x04, rsp); // SCAN_RSP
		this.stats.advReports++;
	}

	// Connections

	#createConnection(op        , p            )       {
		if (p.length < 25) {
			this.#status(op, ST_INVALID_PARAMS);
			return;
		}
		if (this.#pending) {
			this.#status(op, ST_DISALLOWED);
			return;
		}
		this.#status(op, 0);
		this.#pending = {
			useAcceptList: (p[4]  & 1) === 1, peerType: p[5] , peer: p.slice(6, 12),
			intervalMin: Math.max(6, Math.min(3200, rd16(p, 13))), latency: rd16(p, 17), timeout: rd16(p, 19),
			connecting: false, cancelled: false,
		};
		this.#tryPending();
	}

	/** Connect the pending request once its device is known. */
	#tryPending()       {
		const pend = this.#pending;
		if (!pend || pend.connecting || pend.cancelled) return;
		let key                    ;
		if (pend.useAcceptList) key = [...this.#devices.keys()].find((k) => this.#accept.has(k));
		else if (pend.peer && this.#devices.has(hex(pend.peer))) key = hex(pend.peer);
		if (!key) return; // a real controller would go on scanning; the kernel cancels after its timeout
		const dev = this.#devices.get(key) ;
		pend.connecting = true;
		const epoch = this.#epoch;
		const addr = deviceAddress(dev.id);
		void this.central.connect(dev.id).then(
			(conn) => {
				if (pend.cancelled || this.#epoch !== epoch || !this.#sink) {
					conn.disconnect();
					return;
				}
				this.#pending = undefined;
				this.#openLink(dev, addr, conn, pend);
			},
			(e) => {
				if (pend.cancelled || this.#epoch !== epoch) return;
				this.#pending = undefined;
				this.#log(`[bluetooth] connect ${dev.name ?? dev.id}: ${(e         )?.message ?? e}`);
				this.#connComplete(ST_CONN_FAILED, 0, addr, pend);
			},
		);
	}

	#connComplete(status        , handle        , addr            , pend         )       {
		this.#leEvent(0x01, [status, ...le16(handle), 0x00, 0x01, ...addr, ...le16(pend.intervalMin), ...le16(pend.latency), ...le16(pend.timeout), 0x00]);
	}

	#cancelConnection(op        )       {
		const pend = this.#pending;
		if (!pend) {
			this.#complete(op, [ST_DISALLOWED]);
			return;
		}
		pend.cancelled = true;
		this.#pending = undefined;
		this.#complete(op, [0]);
		this.#connComplete(ST_UNKNOWN_CONN, 0, pend.peer ?? new Uint8Array(6), pend);
	}

	#openLink(dev                , addr            , conn                , pend         )       {
		let handle = this.#nextHandle;
		while (this.#links.has(handle)) handle = handle >= 0x0eff ? 0x40 : handle + 1;
		this.#nextHandle = handle >= 0x0eff ? 0x40 : handle + 1;
		const link       = {
			handle, id: dev.id, addr, addrType: 1, conn, mtu: 23, db: localDb(dev.name), ready: Promise.resolve(),
			att: Promise.resolve(), ops: Promise.resolve(), rx: undefined, rxLen: 0, cccd: new Map(), indications: [], indicating: false,
			prepared: [], blobs: new Map(), unsub: [], closed: false,
		};
		this.#links.set(handle, link);
		this.stats.connections++;
		link.unsub.push(conn.onDisconnect(() => this.#dropLink(link, ST_REMOTE_USER)));
		link.unsub.push(conn.onNotify((path, value) => this.#notified(link, path, value)));
		this.#connComplete(0, handle, addr, pend);
		link.ready = this.#remote(link, () => conn.discover()).then(
			(services) => {
				if (!link.closed) link.db = buildDb(dev.name, services                     );
			},
			(e) => this.#log(`[bluetooth] ${dev.name ?? dev.id}: discovery failed: ${(e         )?.message ?? e}`),
		);
		this.#changed();
	}

	#disconnectCmd(op        , p            )       {
		const link = p.length >= 3 ? this.#links.get(rd16(p, 0) & 0x0fff) : undefined;
		if (!link) {
			this.#status(op, ST_UNKNOWN_CONN);
			return;
		}
		this.#status(op, 0);
		this.#dropLink(link, ST_LOCAL_HOST);
	}

	/** End a link; `reason` undefined: silently (a reset or detach). */
	#dropLink(link      , reason                    )       {
		if (link.closed) return;
		link.closed = true;
		this.#links.delete(link.handle);
		this.#completed.delete(link.handle);
		for (const u of link.unsub) u();
		try { link.conn.disconnect(); } catch {}
		if (reason !== undefined) this.#event(0x05, [0, ...le16(link.handle), reason]);
		this.#changed();
	}

	/** Run a remote operation after the link's earlier ones. */
	#remote   (link      , fn                  )             {
		const run = link.ops.then(() => {
			if (link.closed) throw new GattError("disconnected", "the link is gone");
			return fn();
		});
		link.ops = run.catch(() => {});
		return run;
	}

	// ACL and L2CAP

	#acl(pkt            )       {
		if (pkt.length < 4) return;
		const hf = rd16(pkt, 0);
		const handle = hf & 0x0fff, pb = (hf >> 12) & 3;
		const len = rd16(pkt, 2);
		const data = pkt.subarray(4, 4 + len);
		const link = this.#links.get(handle);
		if (!link) return;
		this.#countCompleted(handle);
		if (pb === 1) {
			if (!link.rx) return;
			const n = new Uint8Array(link.rx.length + data.length);
			n.set(link.rx);
			n.set(data, link.rx.length);
			link.rx = n;
		} else {
			if (data.length < 4) return;
			link.rx = data.slice();
			link.rxLen = rd16(data, 0) + 4;
		}
		if (link.rx.length >= link.rxLen) {
			const pdu = link.rx.subarray(0, link.rxLen);
			link.rx = undefined;
			const cid = rd16(pdu, 2);
			const payload = pdu.subarray(4);
			if (cid === 4) this.#att(link, payload);
			else if (cid === 5) this.#signal(link, payload);
			else if (cid === 6) this.#smp(link, payload);
		}
	}

	#countCompleted(handle        )       {
		const was = this.#completed.size;
		this.#completed.set(handle, (this.#completed.get(handle) ?? 0) + 1);
		if (!was) queueMicrotask(() => this.#flushCompleted());
	}

	#flushCompleted()       {
		if (!this.#completed.size) return;
		const entries = [...this.#completed];
		this.#completed.clear();
		// Number of Completed Packets: (handle, count) pairs, as Linux reads them.
		const out           = [entries.length];
		for (const [h, n] of entries) out.push(...le16(h), ...le16(n));
		this.#emit(0x13, out);
	}

	#l2cap(link      , cid        , payload            )       {
		if (link.closed || !this.#sink) return;
		const pdu = new Uint8Array(4 + payload.length);
		pdu.set([...le16(payload.length), ...le16(cid)]);
		pdu.set(payload, 4);
		for (let at = 0; at < pdu.length; at += LE_ACL_MTU) {
			const frag = pdu.subarray(at, at + LE_ACL_MTU);
			const pb = at === 0 ? 0x2 : 0x1;
			const out = new Uint8Array(5 + frag.length);
			out[0] = H4_ACL;
			out.set([...le16(link.handle | (pb << 12)), ...le16(frag.length)], 1);
			out.set(frag, 5);
			this.#sink.packet(out);
		}
	}

	#signal(link      , p            )       {
		if (p.length < 4) return;
		const code = p[0] , ident = p[1] ;
		const data = p.subarray(4, 4 + rd16(p, 2));
		const reply = (rcode        , body          ) => this.#l2cap(link, 5, Uint8Array.from([rcode, ident, ...le16(body.length), ...body]));
		switch (code) {
		case 0x01: // Command Reject
		case 0x13: // Connection Parameter Update Response
		case 0x16: // Flow Control Credit
			break;
		case 0x14: // LE Credit Based Connection Request: SPSM not supported
			reply(0x15, [0, 0, 0, 0, 0, 0, 0, 0, ...le16(0x0002)]);
			break;
		case 0x17: { // Credit Based Connection Request (ECRED)
			const n = Math.max(0, Math.floor((data.length - 8) / 2));
			reply(0x18, [0, 0, 0, 0, ...le16(0x0002), ...new Array(n * 2).fill(0)]);
			break;
		}
		case 0x06: // Disconnection Request: no such channel
			reply(0x01, [...le16(0x0002), ...(data.length >= 4 ? [data[0] , data[1] , data[2] , data[3] ] : [0, 0, 0, 0])]);
			break;
		default:
			if (code & 1) break; // a response we did not ask for
			reply(0x01, [...le16(0x0000)]); // Command not understood
			break;
		}
	}

	#smp(link      , p            )       {
		if (!p.length || p[0] === 0x05) return; // Pairing Failed from the host
		// The host's OS pairs, out of sight: Pairing Not Supported.
		this.#l2cap(link, 6, Uint8Array.of(0x05, 0x05));
	}

	// ATT

	#attSend(link      , pdu                   )       {
		this.#l2cap(link, 4, Uint8Array.from(pdu                     ));
	}

	#attError(link      , req        , handle        , code        )       {
		this.#attSend(link, [ATT_ERROR_RSP, req, ...le16(handle), code]);
	}

	#att(link      , p            )       {
		if (!p.length) return;
		const op = p[0] ;
		if (op === 0x02 && p.length >= 3) { // Exchange MTU: needs no database
			link.mtu = Math.max(23, Math.min(ATT_MTU, rd16(p, 1)));
			this.#attSend(link, [0x03, ...le16(ATT_MTU)]);
			return;
		}
		if (op === 0x1e) { // Handle Value Confirmation
			link.indicating = false;
			this.#nextIndication(link);
			return;
		}
		if (op === 0x52) { // Write Command
			void link.ready.then(() => this.#writeCommand(link, p));
			return;
		}
		if (op & 0x40) return; // other commands (signed write): nothing to answer
		this.stats.attRequests++;
		const pdu = p.slice();
		link.att = link.att.then(() => link.ready).then(() => (link.closed ? undefined : this.#request(link, pdu))).catch((e) => {
			this.#log(`[bluetooth] ATT 0x${op.toString(16)}: ${(e         )?.message ?? e}`);
			if (!link.closed) this.#attError(link, op, 0, ATT_ERR.unlikely );
		});
	}

	async #request(link      , p            )                {
		const op = p[0] ;
		const db = link.db;
		const range = ()                               => {
			if (p.length < 5) return undefined;
			const s = rd16(p, 1), e = rd16(p, 3);
			if (!s || s > e) {
				this.#attError(link, op, s, ATT_ERR.invalidHandle );
				return undefined;
			}
			return [s, e];
		};
		switch (op) {
		case 0x04: { // Find Information
			const r = range();
			if (!r) return;
			const max = link.mtu - 2;
			let fmt = 0;
			const out           = [];
			for (const a of db) {
				if (a.handle < r[0] || a.handle > r[1]) continue;
				const u = uuidBytes(a.type);
				const f = u.length === 2 ? 1 : 2;
				if (!fmt) fmt = f;
				if (f !== fmt || out.length + 2 + u.length > max) break;
				out.push(...le16(a.handle), ...u);
			}
			if (!out.length) this.#attError(link, op, r[0], ATT_ERR.attributeNotFound );
			else this.#attSend(link, [0x05, fmt, ...out]);
			return;
		}
		case 0x06: { // Find By Type Value
			const r = range();
			if (!r || p.length < 7) return;
			const type = canonicalUuid(rd16(p, 5));
			const value = p.subarray(7);
			const out           = [];
			for (const a of db) {
				if (a.handle < r[0] || a.handle > r[1] || a.type !== type || !a.value) continue;
				if (hex(a.value) !== hex(value)) continue;
				if (out.length + 4 > link.mtu - 1) break;
				out.push(...le16(a.handle), ...le16(a.end ?? a.handle));
			}
			if (!out.length) this.#attError(link, op, r[0], ATT_ERR.attributeNotFound );
			else this.#attSend(link, [0x07, ...out]);
			return;
		}
		case 0x08: { // Read By Type
			const r = range();
			if (!r) return;
			if (p.length !== 7 && p.length !== 21) return this.#attError(link, op, r[0], ATT_ERR.invalidPdu );
			const type = uuidFromBytes(p.subarray(5));
			const found = db.filter((a) => a.handle >= r[0] && a.handle <= r[1] && a.type === type);
			if (!found.length) return this.#attError(link, op, r[0], ATT_ERR.attributeNotFound );
			if (found[0] .value) {
				// Local values (declarations): as many of one length as fit.
				const len = Math.min(found[0] .value.length, link.mtu - 4, 253);
				const out           = [];
				for (const a of found) {
					if (!a.value || Math.min(a.value.length, link.mtu - 4, 253) !== len) break;
					if (out.length + 2 + len > link.mtu - 2) break;
					out.push(...le16(a.handle), ...a.value.subarray(0, len));
				}
				this.#attSend(link, [0x09, 2 + len, ...out]);
				return;
			}
			// A remote value (read by UUID): the first one.
			const a = found[0] ;
			try {
				const v = await this.#readAttr(link, a);
				const len = Math.min(v.length, link.mtu - 4, 253);
				this.#attSend(link, [0x09, 2 + len, ...le16(a.handle), ...v.subarray(0, len)]);
			} catch (e) {
				this.#attError(link, op, a.handle, attCode(e, "read"));
			}
			return;
		}
		case 0x10: { // Read By Group Type
			const r = range();
			if (!r) return;
			if (p.length !== 7 && p.length !== 21) return this.#attError(link, op, r[0], ATT_ERR.invalidPdu );
			const type = uuidFromBytes(p.subarray(5));
			if (type !== U_PRIMARY && type !== U_SECONDARY) return this.#attError(link, op, r[0], ATT_ERR.unsupportedGroupType );
			const found = db.filter((a) => a.handle >= r[0] && a.handle <= r[1] && a.type === type);
			if (!found.length) return this.#attError(link, op, r[0], ATT_ERR.attributeNotFound );
			const len = found[0] .value .length;
			const out           = [];
			for (const a of found) {
				if (a.value .length !== len || out.length + 4 + len > link.mtu - 2) break;
				out.push(...le16(a.handle), ...le16(a.end ), ...a.value );
			}
			this.#attSend(link, [0x11, 4 + len, ...out]);
			return;
		}
		case 0x0a: // Read
		case 0x0c: { // Read Blob
			if (p.length < (op === 0x0a ? 3 : 5)) return this.#attError(link, op, 0, ATT_ERR.invalidPdu );
			const h = rd16(p, 1);
			const offset = op === 0x0c ? rd16(p, 3) : 0;
			const a = db.find((x) => x.handle === h);
			if (!a) return this.#attError(link, op, h, ATT_ERR.invalidHandle );
			try {
				let v = op === 0x0c && offset > 0 ? link.blobs.get(h) : undefined;
				if (!v) v = await this.#readAttr(link, a);
				if (a.path || a.cccdOf !== undefined) link.blobs.set(h, v);
				if (offset > v.length) return this.#attError(link, op, h, ATT_ERR.invalidOffset );
				this.#attSend(link, [op + 1, ...v.subarray(offset, offset + link.mtu - 1)]);
			} catch (e) {
				this.#attError(link, op, h, attCode(e, "read"));
			}
			return;
		}
		case 0x0e: // Read Multiple
		case 0x20: { // Read Multiple Variable Length
			const handles           = [];
			for (let i = 1; i + 1 < p.length; i += 2) handles.push(rd16(p, i));
			if (handles.length < 2) return this.#attError(link, op, 0, ATT_ERR.invalidPdu );
			const out           = [];
			for (const h of handles) {
				const a = db.find((x) => x.handle === h);
				if (!a) return this.#attError(link, op, h, ATT_ERR.invalidHandle );
				try {
					const v = await this.#readAttr(link, a);
					if (op === 0x20) out.push(...le16(v.length));
					out.push(...v);
				} catch (e) {
					return this.#attError(link, op, h, attCode(e, "read"));
				}
			}
			this.#attSend(link, [op + 1, ...out.slice(0, link.mtu - 1)]);
			return;
		}
		case 0x12: { // Write Request
			if (p.length < 3) return this.#attError(link, op, 0, ATT_ERR.invalidPdu );
			const h = rd16(p, 1);
			const a = db.find((x) => x.handle === h);
			if (!a) return this.#attError(link, op, h, ATT_ERR.invalidHandle );
			try {
				await this.#writeAttr(link, a, p.slice(3), true);
				this.#attSend(link, [0x13]);
			} catch (e) {
				this.#attError(link, op, h, attCode(e, "write"));
			}
			return;
		}
		case 0x16: { // Prepare Write
			if (p.length < 5) return this.#attError(link, op, 0, ATT_ERR.invalidPdu );
			const h = rd16(p, 1);
			const a = db.find((x) => x.handle === h);
			if (!a) return this.#attError(link, op, h, ATT_ERR.invalidHandle );
			if (!writable(a, true)) return this.#attError(link, op, h, ATT_ERR.writeNotPermitted );
			if (link.prepared.length >= 64) return this.#attError(link, op, h, 0x09); // Prepare Queue Full
			link.prepared.push({ handle: h, offset: rd16(p, 3), value: p.slice(5) });
			this.#attSend(link, [0x17, ...p.subarray(1)]);
			return;
		}
		case 0x18: { // Execute Write
			const queue = link.prepared;
			link.prepared = [];
			if (p[1] === 1) {
				const byHandle = new Map                                                      ();
				for (const w of queue) byHandle.set(w.handle, [...(byHandle.get(w.handle) ?? []), w]);
				for (const [h, parts] of byHandle) {
					const a = db.find((x) => x.handle === h) ;
					const size = Math.max(...parts.map((w) => w.offset + w.value.length));
					if (size > 512) return this.#attError(link, op, h, ATT_ERR.invalidLength );
					const v = new Uint8Array(size);
					for (const w of parts) v.set(w.value, w.offset);
					try {
						await this.#writeAttr(link, a, v, true);
					} catch (e) {
						return this.#attError(link, op, h, attCode(e, "write"));
					}
				}
			}
			this.#attSend(link, [0x19]);
			return;
		}
		default:
			this.#attError(link, op, 0, ATT_ERR.requestNotSupported );
			return;
		}
	}

	async #readAttr(link      , a      )                      {
		if (a.cccdOf !== undefined) return Uint8Array.from(le16(link.cccd.get(a.cccdOf) ?? 0));
		if (a.noRead) throw new GattError("read-not-permitted");
		if (a.value) return a.value;
		if (!a.path) throw new GattError("read-not-permitted");
		if (a.props !== undefined && !(a.props & GATT_PROP_READ)) throw new GattError("read-not-permitted");
		const path = a.path;
		return this.#remote(link, () => link.conn.read(path));
	}

	async #writeAttr(link      , a      , value            , withResponse         )                {
		if (a.cccdOf !== undefined) return this.#writeCccd(link, a, value);
		if (!writable(a, withResponse) || !a.path) throw new GattError("write-not-permitted");
		if (value.length > 512) throw new GattError("invalid-length");
		const path = a.path;
		link.blobs.delete(a.handle);
		await this.#remote(link, () => link.conn.write(path, value, withResponse));
	}

	async #writeCccd(link      , a      , value            )                {
		if (value.length !== 2) throw new GattError("invalid-length");
		const v = rd16(value, 0) & 3;
		const valueAttr = link.db.find((x) => x.handle === a.cccdOf);
		const old = link.cccd.get(a.cccdOf ) ?? 0;
		const props = valueAttr?.props ?? 0;
		if (((v & 1) && !(props & GATT_PROP_NOTIFY)) || ((v & 2) && !(props & GATT_PROP_INDICATE))) {
			// Not the remote's capability; the synthesized Service Changed takes indications.
			if (!(valueAttr && !valueAttr.path && v === 2)) throw new ATTCodeError(ATT_ERR.cccdImproper );
		}
		if (valueAttr?.path && !!v !== !!old) {
			const path = valueAttr.path;
			await this.#remote(link, () => link.conn.subscribe(path, !!v));
		}
		link.cccd.set(a.cccdOf , v);
	}

	#writeCommand(link      , p            )       {
		if (link.closed || p.length < 3) return;
		const a = link.db.find((x) => x.handle === rd16(p, 1));
		if (!a) return;
		this.#writeAttr(link, a, p.slice(3), false).catch((e) => this.#log(`[bluetooth] write command: ${(e         )?.message ?? e}`));
	}

	#notified(link      , path          , value            )       {
		if (link.closed) return;
		const a = link.db.find((x) => x.path && x.props !== undefined && x.path.service === path.service && x.path.char === path.char && x.path.desc === undefined);
		if (!a) return;
		const cccd = link.cccd.get(a.handle) ?? 0;
		const v = value.subarray(0, link.mtu - 3);
		if (cccd & 1) {
			this.stats.notifications++;
			this.#attSend(link, [0x1b, ...le16(a.handle), ...v]);
		} else if (cccd & 2) {
			this.stats.notifications++;
			link.indications.push(Uint8Array.from([0x1d, ...le16(a.handle), ...v]));
			this.#nextIndication(link);
		}
	}

	#nextIndication(link      )       {
		if (link.indicating || link.closed) return;
		const ind = link.indications.shift();
		if (!ind) return;
		link.indicating = true;
		this.#attSend(link, ind);
	}
}

/** An ATT error code to answer with as it is. */
class ATTCodeError extends Error {
	         code        ;
	constructor(code        ) {
		super(`ATT error 0x${code.toString(16)}`);
		this.code = code;
	}
}

function attCode(e         , op                  )         {
	if (e instanceof ATTCodeError) return e.code;
	if (e instanceof GattError) {
		if (e.kind === "read-not-permitted" && op === "write") return ATT_ERR.writeNotPermitted ;
		if (e.kind === "write-not-permitted" && op === "read") return ATT_ERR.readNotPermitted ;
		return KIND_TO_ATT[e.kind] ?? ATT_ERR.unlikely ;
	}
	return ATT_ERR.unlikely ;
}

function writable(a      , withResponse         )          {
	if (a.cccdOf !== undefined) return true;
	if (!a.path) return false;
	if (a.props === undefined) return true; // a remote descriptor: the device decides
	return withResponse ? !!(a.props & GATT_PROP_WRITE) : !!(a.props & GATT_PROP_WRITE_NO_RESPONSE);
}

/** The synthesized GAP and GATT services (handles 1-9). */
function localDb(name                    )         {
	const db         = [];
	let h = 1;
	const nameBytes = new TextEncoder().encode((name ?? "").slice(0, 248));
	db.push({ handle: h++, type: U_PRIMARY, value: uuidBytes(U_GAP) });
	db.push({ handle: h++, type: U_CHAR, value: Uint8Array.from([GATT_PROP_READ, ...le16(h), ...uuidBytes(canonicalUuid(0x2a00))]) });
	db.push({ handle: h++, type: canonicalUuid(0x2a00), value: nameBytes, props: GATT_PROP_READ });
	db.push({ handle: h++, type: U_CHAR, value: Uint8Array.from([GATT_PROP_READ, ...le16(h), ...uuidBytes(canonicalUuid(0x2a01))]) });
	db.push({ handle: h++, type: canonicalUuid(0x2a01), value: Uint8Array.of(0, 0), props: GATT_PROP_READ });
	db[0] .end = h - 1;
	const gatt = db.length;
	db.push({ handle: h++, type: U_PRIMARY, value: uuidBytes(U_GATT) });
	db.push({ handle: h++, type: U_CHAR, value: Uint8Array.from([GATT_PROP_INDICATE, ...le16(h), ...uuidBytes(canonicalUuid(0x2a05))]) });
	const sc = h;
	db.push({ handle: h++, type: canonicalUuid(0x2a05), props: GATT_PROP_INDICATE, noRead: true });
	db.push({ handle: h++, type: U_CCCD, cccdOf: sc });
	db[gatt] .end = h - 1;
	return db;
}

/** The handle table: the local services, then the remote's (its GAP and GATT left out). */
function buildDb(name                    , services                   )         {
	const db = localDb(name);
	let h = db[db.length - 1] .handle + 1;
	const keep = services.map((s, i) => ({ s, i })).filter(({ s }) => s.uuid !== U_GAP && s.uuid !== U_GATT);
	// First the handle ranges (includes point at other services).
	const ranges = new Map                          ();
	let at = h;
	for (const { s, i } of keep) {
		const start = at;
		at += 1 + (s.includes?.length ?? 0);
		for (const c of s.characteristics) {
			at += 2 + c.descriptors.filter((d) => d.uuid !== U_CCCD).length;
			if (c.properties & (GATT_PROP_NOTIFY | GATT_PROP_INDICATE)) at++;
		}
		ranges.set(i, [start, at - 1]);
	}
	for (const { s, i } of keep) {
		const svc       = { handle: h++, type: s.primary ? U_PRIMARY : U_SECONDARY, value: uuidBytes(s.uuid), end: ranges.get(i) [1] };
		db.push(svc);
		for (const inc of s.includes ?? []) {
			const r = ranges.get(inc);
			if (!r) {
				h++; // counted, but the included service was left out: a gap in the handles
				continue;
			}
			const u = uuidBytes(services[inc] .uuid);
			db.push({ handle: h++, type: U_INCLUDE, value: Uint8Array.from([...le16(r[0]), ...le16(r[1]), ...(u.length === 2 ? u : [])]) });
		}
		s.characteristics.forEach((c, ci) => {
			// No signed writes or broadcast here; extended properties only with their descriptor.
			let props = c.properties & 0xbe;
			if (!c.descriptors.some((d) => shortUuid(d.uuid) === 0x2900)) props &= ~GATT_PROP_EXTENDED;
			const vh = h + 1;
			db.push({ handle: h++, type: U_CHAR, value: Uint8Array.from([props, ...le16(vh), ...uuidBytes(c.uuid)]) });
			db.push({ handle: h++, type: c.uuid, path: { service: i, char: ci }, props });
			c.descriptors.forEach((d, di) => {
				if (d.uuid === U_CCCD) return;
				db.push({ handle: h++, type: d.uuid, path: { service: i, char: ci, desc: di } });
			});
			if (c.properties & (GATT_PROP_NOTIFY | GATT_PROP_INDICATE)) db.push({ handle: h++, type: U_CCCD, cccdOf: vh });
		});
		h = svc.end  + 1;
	}
	return db;
}

/** A device's advertising data and scan response (each at most 31 bytes). */
export function advertisingData(d                )                                       {
	const adv           = [2, 0x01, 0x06]; // LE General Discoverable, BR/EDR not supported
	const rsp           = [];
	const put = (into          , type        , data                   )          => {
		if (into.length + 2 + data.length > 31) return false;
		into.push(data.length + 1, type, ...Array.from(data));
		return true;
	};
	const u16           = [], u128               = [];
	for (const u of d.uuids ?? []) {
		const s = shortUuid(u);
		if (s !== undefined) u16.push(s);
		else u128.push(uuidBytes(u));
	}
	const name = new TextEncoder().encode(d.name ?? "");
	// 16-bit UUIDs, as many as fit (an incomplete list when not all do).
	if (u16.length) {
		const room = Math.floor((31 - adv.length - 2) / 2);
		const n = Math.min(u16.length, room);
		put(adv, n < u16.length ? 0x02 : 0x03, u16.slice(0, n).flatMap(le16));
	}
	if (name.length && !put(adv, 0x09, name)) {
		if (!put(rsp, 0x09, name)) put(rsp, 0x08, name.subarray(0, 29));
	}
	if (u128.length) {
		const into = adv.length + 18 <= 31 ? adv : rsp;
		put(into, u128.length > 1 ? 0x06 : 0x07, u128[0] );
	}
	if (d.txPower !== undefined) put(adv.length + 3 <= 31 ? adv : rsp, 0x0a, [d.txPower & 0xff]);
	for (const [cid, data] of d.manufacturerData ?? []) {
		if (!put(adv, 0xff, [...le16(cid), ...data])) put(rsp, 0xff, [...le16(cid), ...data.subarray(0, 27 - rsp.length)]);
	}
	for (const [u, data] of d.serviceData ?? []) {
		const s = shortUuid(u);
		if (s === undefined) continue;
		if (!put(adv, 0x16, [...le16(s), ...data])) put(rsp, 0x16, [...le16(s), ...data]);
	}
	return { adv: Uint8Array.from(adv), rsp: Uint8Array.from(rsp) };
}
