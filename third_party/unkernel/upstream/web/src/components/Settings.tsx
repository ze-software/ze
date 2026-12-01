// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The Settings app (sysapps.ts; a desktop window, AppShell.tsx): what the user
// changes or acts on. Sections (the options are Options.tsx's groups, saved
// and applied by Reboot, ui.nextSettings()):
// - Machine (boot): CPUs, memory, worker thread, JIT, verbose boot, the
//   kernel command line;
// - Distro: the image, safe mode;
// - Storage (the old Guest tab's name opens it): the data disk option, its
//   size, its state with the site's storage quota (StorageQuota.tsx), the
//   safe-mode note and its actions (Export, Import, Reset, Safe mode);
// - Network: Wisp, Tailscale (TailscaleSettings.tsx: set up, or the node's
//   status, its exit node, the login server and keys; tailscale.ts), and the
//   preview of the guest's web servers;
// - Display and sound: display, guest GL, sound, the terminal font size (at
//   once);
// - Serial ports: Web Serial devices for /dev/ttyACM0..3 (at once:
//   serial.ts);
// - Bluetooth: the guest's adapter and the browser's BLE devices (at once:
//   bluetooth.ts);
// - USB devices: WebUSB devices on the guest's root hub (at once: usb.ts);
// - Desktop: the wallpaper and its dim and blur (at once, DesktopSettings.tsx);
// - Session: suspend in the background, ask before closing;
// - Keyboard: the shortcuts (keys.ts COMMANDS), under the keyboard the
//   shortcuts HUD draws (KeysHud.tsx Keyboard, not on phones);
// - About: the build and the credits (About.tsx).
// A section with options changed since this boot has a dot in the list.
// Footer, from every section: what changed, Suspend (Resume once suspended)
// and Reboot, which says "Reboot to apply" while the options differ from
// this boot's.
// Rendered all the time (into its element, sysapps.ts), so its ids are always in
// the document, as the old dialog's were.
import { useRef, useState } from "react";
import { KW } from "../kw.ts";
import { connectSerial, disconnectSerial, useSerial } from "../serial.ts";
import { addBluetoothDevice, forgetBluetoothDevice, parseUuids, setBluetoothAdapter, setBluetoothUuids, useBluetooth, type AdapterId, type BluetoothView } from "../bluetooth.ts";
import { connectUsb, disconnectUsb, useUsb } from "../usb.ts";
import { deviceAddress, formatAddress, type SerialPortState, type UsbPortState } from "../sdk.ts";
import { launch } from "../launcher.ts";
import { bluetoothShell } from "../apps/tools/bluetooth.ts";
import { serialTerminal } from "../apps/tools/serialmon.ts";
import { lastPreviewPort, openPreview, previewSupported } from "../preview.ts";
import { APPLE, CHORD, COMMANDS, DIALOG_KEYS, PREFIX, directKeys, keyFor } from "../keys.ts";
import { ui$, useStore, type Tab } from "../store.ts";
import { exitPending } from "../tailscale.ts";
import { AboutInfo } from "./About.tsx";
import { AppShell, H3, K, type SectionDef } from "./AppShell.tsx";
import { Keyboard } from "./KeysHud.tsx";
import { DesktopSettings } from "./DesktopSettings.tsx";
import { BluetoothIcon, DiskIcon, DisplayIcon, KeysIcon, LayersIcon, MemIcon, PauseIcon, PlugIcon, PreviewIcon, Triangle, UsbIcon, WallpaperIcon } from "./icons.tsx";
import { DisplayOptions, DistroOptions, FontSize, MachineOptions, NetworkOptions, SessionOptions, StorageOptions, TermGlass, TermTheme } from "./Options.tsx";
import { TailscaleSettings } from "./TailscaleSettings.tsx";

const SECTIONS: SectionDef[] = [
	{ id: "boot", name: "Machine", icon: <MemIcon size={14} />, desc: "The virtual machine and the kernel. Applied when you reboot." },
	{ id: "distro", name: "Distro", icon: <LayersIcon />, desc: "The root file system the guest boots. Applied when you reboot." },
	{ id: "storage", name: "Storage", icon: <DiskIcon size={14} />, desc: "The data disk: /data and your changes to the root, kept in this browser." },
	{ id: "network", name: "Network", icon: <PreviewIcon size={14} />, desc: "The guest's internet, and its web servers in a browser window." },
	{ id: "display", name: "Display and sound", icon: <DisplayIcon size={14} />, desc: "The guest's devices (applied when you reboot), and the terminal's font and colours (at once)." },
	{ id: "serial", name: "Serial ports", icon: <PlugIcon />, desc: "This browser's serial devices as the guest's /dev/ttyACM ports. Applied at once." },
	{ id: "bluetooth", name: "Bluetooth", icon: <BluetoothIcon />, desc: "The guest's Bluetooth adapter, and the devices it can find. Applied at once." },
	{ id: "usb", name: "USB devices", icon: <UsbIcon />, desc: "This browser's USB devices on the guest's USB ports. Applied at once." },
	{ id: "desktop", name: "Desktop", icon: <WallpaperIcon size={14} />, desc: "The theme, the wallpaper and the console after boot. Applied at once." },
	{ id: "session", name: "Session", icon: <PauseIcon size={14} />, desc: "Saving the running system when the tab is hidden or closed." },
	{ id: "keys", name: "Keyboard", icon: <KeysIcon />, desc: <>Shortcuts work anywhere: {PREFIX}, then a key.</> },
	{ id: "about", name: "About", icon: <Triangle size={12} /> },
];
/** Which section each saved setting's control is in (ui.nextSettings()'s names), for the changed dots. */
const SETTING_SECTION: Record<string, Tab> = {
	mem: "boot", cpus: "boot", worker: "boot", jit: "boot", verbose: "boot", append: "boot",
	distro: "distro", root: "distro", data: "storage", datasize: "storage", wisp: "network",
	tailscale: "network", tsserver: "network", tsserverkey: "network", tshost: "network",
	display: "display", gl: "display", vk: "display", sound: "display", mic: "display", cam: "display", autosuspend: "session", askleave: "session",
};

/** The sections whose options differ from this boot's settings. */
function changedSections(): Set<Tab> {
	const next = KW.ui!.nextSettings(), cur = KW.config.settings as Record<string, string>;
	const out = new Set<Tab>();
	for (const k of new Set([...Object.keys(next), ...Object.keys(cur)]))
		if (next[k] !== cur[k] && SETTING_SECTION[k]) out.add(SETTING_SECTION[k]);
	if (ui$().get().options.tsauthkey.trim() || exitPending(ui$().get().options)) out.add("network"); // a new auth key or exit node, no setting (ui.ts reboot())
	return out;
}

export function Settings() {
	const ui = KW.ui!;
	const options = useStore((s) => s.options);
	const suspended = useStore((s) => s.suspended);
	void options; // re-render (the dots, the Reboot label) when an option changes
	const changed = ui.optionsChanged();
	const dirty = changed ? changedSections() : new Set<Tab>();
	const sections = SECTIONS.map((s) => (dirty.has(s.id) ? { ...s, changed: true } : s));
	const names = SECTIONS.filter((s) => dirty.has(s.id)).map((s) => s.name).join(", ");
	return (
		<AppShell app="settings" label="Settings" sections={sections}
			render={(id) => id === "boot" ? <MachineOptions />
				: id === "distro" ? <DistroOptions />
				: id === "storage" ? <Storage />
				: id === "network" ? <Network />
				: id === "display" ? <><DisplayOptions /><H3>Terminal</H3><FontSize /><TermTheme /><TermGlass /></>
				: id === "serial" ? <SerialPorts />
				: id === "bluetooth" ? <BluetoothSettings />
				: id === "usb" ? <UsbDevices />
				: id === "desktop" ? <DesktopSettings />
				: id === "session" ? <SessionOptions />
				: id === "keys" ? <KeysHelp />
				: <AboutInfo />}
			footer={<>
				<p className={`mr-auto min-w-0 truncate text-[12px] max-sm:basis-full ${changed ? "text-warn" : "text-faint"}`} title={changed && names ? `Changed: ${names}` : undefined}>
					{changed ? `Changed${names ? `: ${names}` : ""}. Applies when you reboot` : "Options apply when you reboot"}
				</p>
				{suspended
					? <button id="resume-settings" type="button" className="btn btn-sm max-sm:flex-1" onClick={() => ui.resume()}>Resume</button>
					: <button id="suspend" type="button" className="btn btn-sm max-sm:flex-1" title="Save the running system in this browser and stop it; Resume, or the next load, resumes it"
						onClick={() => ui.suspend()}>Suspend</button>}
				<button id="reboot" type="button" className={`btn btn-sm max-sm:flex-1 ${changed ? "btn-primary" : ""}`} onClick={() => ui.reboot()}>{changed ? "Reboot to apply" : "Reboot"}</button>
			</>}
		/>
	);
}

function Storage() {
	return (
		<>
			<StorageOptions />
			<H3>Data disk</H3>
			<DataDisk />
		</>
	);
}

function Network() {
	return (
		<>
			<NetworkOptions />
			<H3>Tailscale</H3>
			<TailscaleSettings />
			<H3>Guest web servers</H3>
			<PreviewOpen />
		</>
	);
}

function DataDisk() {
	const ui = KW.ui!;
	const safeNote = useStore((s) => s.safeNote);
	const file = useRef<HTMLInputElement>(null);
	const safe = KW.config.root === "initramfs";
	return (
		<>
			<p id="data-safe-note" hidden={!safeNote} className="mb-3 border-l-2 border-warn pl-3 text-fg">{safeNote}</p>
			<div className="flex flex-wrap gap-2">
				<button id="data-export" type="button" className="btn btn-sm" title="Download /data as a .kwsparse.gz file" onClick={() => ui.dataExport()}>Export</button>
				<button id="data-import" type="button" className="btn btn-sm" title="Replace /data with an exported file"
					onClick={async () => { if (await ui.dataImport() && file.current) { file.current.value = ""; file.current.click(); } }}>Import…</button>
				<button id="data-reset" type="button" className="btn btn-sm" title="Start /data again from an empty file system" onClick={() => ui.dataReset()}>Reset</button>
				<button id="data-safe" type="button" className="btn btn-sm"
					title={safe ? "Reboot with the overlay root and your changes on the data disk" : "Reboot with the plain image as the root (kw.root=initramfs), to repair an overlay root"}
					onClick={() => ui.safeModeToggle()}>{safe ? "Leave safe mode" : "Safe mode"}</button>
				<input ref={file} type="file" id="data-file" accept=".gz,.kwsparse,application/gzip,application/octet-stream" hidden
					onChange={(e) => { const f = e.currentTarget.files?.[0]; if (f) ui.dataImport(f); }} />
			</div>
		</>
	);
}

/** What a port is doing, in a few words. */
export function serialUse(p: SerialPortState): string {
	if (p.error && !p.guestOpen) return p.error;
	if (p.hungUp) return "hung up: the program using it should close it";
	if (!p.guestOpen) return "not in use";
	const c = p.config;
	if (p.phase !== "open" || !c) return "opening";
	return `in use, ${c.baudRate} ${c.dataBits}${c.parity[0]!.toUpperCase()}${c.stopBits}${c.flowControl === "hardware" ? " RTS/CTS" : ""}`;
}

/** Web Serial devices on the guest's /dev/ttyACM0..3 (serial.ts); applied at once, outside the Options form. */
function SerialPorts() {
	const v = useSerial();
	if (v.why) return <p id="serial-status" className="text-muted">Serial devices are not available: {v.why}.</p>;
	const attached = v.ports.filter((p) => p.attached);
	const full = v.running && attached.length === v.ports.length;
	return (
		<>
			<p id="serial-status" className="text-muted">
				A USB serial device (an ESP32, an Arduino) for the guest: Connect, pick it, then use its <code className="text-fg">/dev/ttyACM</code> port in the guest
				(<code className="text-fg">picocom -b 115200 /dev/ttyACM0</code>, esptool, arduino-cli). Ports allowed here before come back at the next boot.
			</p>
			{attached.length > 0 && (
				<ul id="serial-ports" className="mt-3 flex flex-col gap-1.5">
					{attached.map((p) => (
						<li key={p.slot} id={`serial-port-${p.slot}`} className="flex flex-wrap items-center gap-x-3 gap-y-1">
							<code className="text-fg">{p.device}</code>
							<span className="text-muted">{p.info?.label ?? "serial port"}</span>
							<span className="mr-auto text-[11.5px] text-faint">{serialUse(p)}</span>
							<button type="button" className="btn btn-sm" title={`picocom on ${p.device} in a terminal (the Serial Monitor app; it installs picocom the first time)`}
								onClick={() => void launch(serialTerminal(p.device))}>Terminal</button>
							<button type="button" className="btn btn-sm" title="Detach it from the guest (a program using it sees a hangup) and forget it"
								onClick={() => void disconnectSerial(p.slot)}>Disconnect</button>
						</li>
					))}
				</ul>
			)}
			<div className="mt-3 flex flex-wrap items-center gap-2">
				<button id="serial-connect" type="button" className="btn btn-sm" disabled={!v.running || full}
					title={!v.running ? "Once the system runs" : full ? "Every port has a device; disconnect one first" : "Pick a serial device for the guest"}
					onClick={() => connectSerial()}>Connect…</button>
			</div>
		</>
	);
}

/** The guest's adapter in a few words. */
function btStatus(v: BluetoothView): string {
	const name = v.adapters.find((a) => a.id === v.adapter);
	if (v.adapter === "off") return "Off: the guest has no Bluetooth adapter.";
	if (name?.why) return `${name.label}: not available here (${name.why}).`;
	if (!v.running || !v.state) return "Attached once the system runs.";
	const s = v.state;
	if (!s.attached) return s.error ? `Not attached: ${s.error}.` : "Attaching…";
	const parts = [s.open ? "powered on" : "powered off"];
	if (v.scanning) parts.push("scanning");
	if (v.connected.length) parts.push(`${v.connected.length} connected`);
	return `hci0: ${s.label ?? "Bluetooth"}${v.address ? ` (${v.address})` : ""}, ${parts.join(", ")}.`;
}

/** The guest's Bluetooth (bluetooth.ts): its adapter and Browser Bluetooth's devices; applied at once, outside the Options form. */
function BluetoothSettings() {
	const v = useBluetooth();
	const [uuids, setUuids] = useState(v.uuids);
	if (v.why) return <p id="bt-status" className="text-muted">Bluetooth is not available: {v.why}.</p>;
	const browser = v.adapter === "browser" && !v.adapters.find((a) => a.id === "browser")?.why;
	const typed = parseUuids(uuids);
	return (
		<>
			<p className="text-muted">
				A BLE device (a sensor, a heart rate strap, a micro:bit, a board's BLE UART) for the guest, through this browser's Bluetooth: Add device…, pick it,
				then scan and connect in the guest (<code className="text-fg">bluetoothctl</code>, Python's bleak). Only devices added here can be found.
			</p>
			<p id="bt-status" className={`mt-2 text-[11.5px] ${v.state?.error && !v.state.attached ? "text-warn" : "text-faint"}`}>{btStatus(v)}</p>
			{browser && v.unavailable && <p className="mt-1 text-[11.5px] text-warn">The browser sees no Bluetooth adapter on this computer, or it is turned off.</p>}
			<div className="mt-3 flex flex-col gap-1.5">
				<div className="flex items-baseline justify-between gap-3 text-[11.5px] text-faint">
					<label htmlFor="bt-adapter">Adapter</label>
					<span>applies at once</span>
				</div>
				<select id="bt-adapter" value={v.adapter} onChange={(e) => setBluetoothAdapter(e.currentTarget.value as AdapterId)} className="field h-8 w-full min-w-0 px-2 text-[12.5px]">
					{v.adapters.map((a) => <option key={a.id} value={a.id} disabled={!!a.why}>{a.label}{a.why ? ` — ${a.why}` : ""}</option>)}
				</select>
			</div>
			{browser && (
				<>
					{v.devices.length > 0 && (
						<ul id="bt-devices" className="mt-3 flex flex-col gap-1.5">
							{v.devices.map((d, i) => (
								<li key={d.id} id={`bt-device-${i}`} className="flex flex-wrap items-center gap-x-3 gap-y-1">
									<span className="text-fg">{d.name || "Unnamed device"}</span>
									<span className="mr-auto text-[11.5px] text-faint">
										{v.connected.includes(d.id) ? "connected" : d.seen ? `in range${d.rssi !== undefined ? `, ${d.rssi} dBm` : ""}` : "not connected"}
									</span>
									<button type="button" className="btn btn-sm" disabled={!v.running}
										title={!v.running ? "Once the system runs" : "bluetoothctl in a terminal, connected to this device (the Bluetooth app; it installs BlueZ the first time)"}
										onClick={() => void launch(bluetoothShell(formatAddress(deviceAddress(d.id))))}>Terminal</button>
									<button type="button" className="btn btn-sm" title="Take it from the guest (a connection drops) and from this site's Bluetooth permissions"
										onClick={() => void forgetBluetoothDevice(d.id)}>Forget</button>
								</li>
							))}
						</ul>
					)}
					<div className="mt-3 flex flex-wrap items-center gap-2">
						<button id="bt-add" type="button" className="btn btn-sm" disabled={!v.running}
							title={!v.running ? "Once the system runs" : "Pick a Bluetooth device for the guest"}
							onClick={() => addBluetoothDevice()}>Add device…</button>
						<button id="bt-terminal" type="button" className="btn btn-sm" disabled={!v.running}
							title={!v.running ? "Once the system runs" : "bluetoothctl in a terminal (the Bluetooth app; it installs BlueZ the first time)"}
							onClick={() => void launch(bluetoothShell())}>Terminal</button>
					</div>
					<div className="mt-3 flex flex-col gap-1.5">
						<label htmlFor="bt-uuids" className="text-[11.5px] text-faint">Custom service UUIDs</label>
						<input id="bt-uuids" type="text" autoCapitalize="off" autoComplete="off" spellCheck={false} placeholder="6e400001-b5a3-f393-e0a9-e50e24dcca9e, ffe0"
							value={uuids} onChange={(e) => { const t = e.currentTarget.value; setUuids(t); setBluetoothUuids(t); }}
							aria-describedby="bt-uuids-note" className="field h-8 w-full min-w-0 px-2.5 text-[12.5px]" />
						<small id="bt-uuids-note" aria-live="polite" className={`text-[11.5px] ${typed.bad.length || typed.blocked.length ? "text-warn" : "text-faint"}`}>
							{typed.bad.length ? `Not a UUID: ${typed.bad.join(", ")}. `
								: typed.blocked.length ? `Blocked by the browser (a page cannot use it): ${typed.blocked.join(", ")}. `
								: ""}
							A device's services the guest may use besides the standard ones (and Nordic UART, ffe0, fff0): 16-bit (ffe0) or full UUIDs, comma or space separated.
							Asked for at the next Add device; add a device again for its new services.
						</small>
					</div>
				</>
			)}
		</>
	);
}

/** What a USB device is doing, in a few words. */
export function usbUse(p: UsbPortState): string {
	if (p.phase !== "connected") return p.error ?? "opening";
	const parts = [`${p.speed ?? "?"} speed`];
	parts.push(p.configuration ? (p.claimed.length ? `in use (interface${p.claimed.length > 1 ? "s" : ""} ${p.claimed.join(", ")})` : "configured") : "not configured yet");
	if (p.hidden.length) parts.push(`interface${p.hidden.length > 1 ? "s" : ""} ${p.hidden.join(", ")} kept by the browser`);
	if (p.runs === "owner") parts.push("on the page's thread");
	if (p.error) parts.push(p.error);
	return parts.join(", ");
}

/** WebUSB devices on the guest's root hub (usb.ts); applied at once, outside the Options form. */
function UsbDevices() {
	const v = useUsb();
	if (v.why) return <p id="usb-status" className="text-muted">USB devices are not available: {v.why}.</p>;
	const attached = v.ports.filter((p) => p.attached);
	const full = v.running && attached.length === v.ports.length;
	return (
		<>
			<p id="usb-status" className="text-muted">
				A USB device for the guest (a phone for adb or fastboot, a board in DFU mode, a debug probe, an FTDI, CP210x or CH340 adapter, an SDR): Connect, pick it, and
				the guest sees it as its own (<code className="text-fg">lsusb</code>, libusb programs, <code className="text-fg">/dev/ttyUSB0</code> for serial adapters).
				Keyboards, drives, cameras and sound devices stay with the browser. Devices allowed here before come back at the next boot.
			</p>
			{attached.length > 0 && (
				<ul id="usb-ports" className="mt-3 flex flex-col gap-1.5">
					{attached.map((p) => (
						<li key={p.slot} id={`usb-port-${p.slot}`} className="flex flex-wrap items-center gap-x-3 gap-y-1">
							<code className="text-fg">port {p.slot + 1}</code>
							<span className="text-muted">{p.info?.label ?? "USB device"}</span>
							<span className="mr-auto text-[11.5px] text-faint">{usbUse(p)}</span>
							<button type="button" className="btn btn-sm" title="Unplug it from the guest and forget it"
								onClick={() => void disconnectUsb(p.slot)}>Disconnect</button>
						</li>
					))}
				</ul>
			)}
			<div className="mt-3 flex flex-wrap items-center gap-2">
				<button id="usb-connect" type="button" className="btn btn-sm" disabled={!v.running || full}
					title={!v.running ? "Once the system runs" : full ? "Every port has a device; disconnect one first" : "Pick a USB device for the guest"}
					onClick={() => connectUsb()}>Connect…</button>
			</div>
		</>
	);
}

/** Open the guest preview (preview.ts, Preview.tsx) on a port; outside the Options form, as it is no URL parameter. */
function PreviewOpen() {
	const ui = KW.ui!;
	const [port, setPort] = useState(() => String(lastPreviewPort()));
	if (!previewSupported()) return <p id="preview-status" className="text-muted">Needs a secure context (https or localhost): the preview runs on a service worker.</p>;
	const open = () => { if (!openPreview(port)) ui.toast(`Not a port: ${port}`); };
	return (
		<>
			<p className="text-muted">A web server running in the guest (e.g. <code className="text-fg">python3 -m http.server 8000</code>), in a window over the terminal or a tab of its own while this page stays open. {PREFIX} {keyFor("preview")} opens it too.</p>
			<div className="mt-3 flex flex-wrap items-center gap-2">
				<label className="flex items-center gap-1.5 text-[11.5px] text-faint">Port
					<input id="preview-open-port" type="text" inputMode="numeric" value={port} size={5} autoComplete="off" spellCheck={false}
						onChange={(e) => setPort(e.currentTarget.value)} onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); open(); } }}
						className="field h-8 w-20 px-2 text-[12.5px] text-fg" />
				</label>
				<button id="preview-open" type="button" className="btn btn-sm" onClick={open}>Preview</button>
			</div>
		</>
	);
}

function KeysHelp() {
	return (
		<>
			<H3>Anywhere: {PREFIX}, then a key</H3>
			<div className="mb-4 max-sm:hidden"><Keyboard /></div>
			<dl className="grid grid-cols-[minmax(84px,auto)_minmax(108px,auto)_1fr] gap-x-4 gap-y-1.5 max-sm:grid-cols-[minmax(72px,auto)_1fr]">
				{COMMANDS.map((c) => (
					<div key={c.id} className="contents">
						<dt>{c.keys.map((k) => <K key={k}>{k}</K>)}</dt>
						<dd className="text-faint max-sm:hidden">{directKeys(c).join(", ")}</dd>
						<dd className="text-muted">{c.label}</dd>
					</div>
				))}
				{!APPLE && <><dt><K>{PREFIX}</K></dt><dd className="max-sm:hidden" /><dd className="text-muted">Send {PREFIX} itself to the guest</dd></>}
				<dt><K>1</K>…<K>9</K></dt><dd className="text-faint max-sm:hidden">{CHORD}-1…9</dd><dd className="text-muted">Terminals 1 to 9: tabs of the Terminal windows, each its own shell ({keyFor("new-tab")} opens one; its tab closes when its shell exits)</dd>
			</dl>
			<H3>In Settings and System</H3>
			<dl className="grid grid-cols-[minmax(84px,auto)_1fr] gap-x-4 gap-y-1.5">
				{DIALOG_KEYS.map(([k, label]) => (
					<div key={label} className="contents"><dt className="text-muted">{k}</dt><dd className="text-muted">{label}</dd></div>
				))}
			</dl>
			<H3>Terminal</H3>
			<p className="text-muted">{APPLE ? "⌘C copies the selected text; Ctrl-C always sends ^C." : "With text selected, Ctrl-C copies instead of sending ^C; Ctrl-Shift-C always copies."} On phones, pinch the terminal to change the font size; the extra keys show above the on-screen keyboard.</p>
		</>
	);
}
