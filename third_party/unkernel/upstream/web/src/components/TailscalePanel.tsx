// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// Tailscale in the top bar, as part of the Network applet
// (applets/Network.tsx: its mark in #tb-net, this section in #tb-net-panel).
// - tailscaleBar(): what the bar shows of it. The mark only while it is set
//   up and not off (its shape and tone: tailscale.ts tailscaleKind()); its
//   short state for the tooltip (tailscaleShort()). Off, not set up or
//   without the network, the bar shows nothing of it.
// - TailscaleSection (#tb-net-ts): off and not set up, or without the
//   network, one compact row: the faint mark, "Tailscale", the state pill
//   (#tb-ts-state: Off, or Unavailable) and Set up… (#tb-ts-settings:
//   Settings, Network, at the Tailscale section; Network settings… without
//   the network). Else, top to bottom:
//   - the mark (its shape says the state), "Tailscale" and the state pill
//     (#tb-ts-state, its word in the state's tone; "Internet blocked" while
//     connected with an exit node it cannot use);
//   - what the state means (tailscale.ts tailscaleLine()), or once connected
//     a label/value grid: IPv4, IPv6, Name, Tailnet, Home relay, Login server
//     (and Peers while no device is listed); while a login waits, its link.
//     Values are selectable text (the panel is select-none otherwise), mono,
//     truncated with the whole value as their title; the addresses, the name,
//     the tailnet and the login link each have a copy button
//     (#tb-ts-copy-<key>) that keeps the panel open, shows a check for a
//     moment and says "Copied …" to assistive tech;
//   - the devices (#tb-ts-devices), once connected: "Devices" with how many
//     are online, then each of the tailnet's other devices
//     (#tb-ts-device-<node id>) with a dot for online, its short name, what
//     it offers (exit node, subnet routes) and its IPv4 address;
//   - the exit node (#tb-ts-exit), while a node runs this load and there is a
//     choice or a peer that offers itself: "Exit node", what it does now
//     (#tb-ts-exit-state: through it, or in the attention tone that internet
//     traffic is blocked and why, tailscale.ts exitLine()), then the choices
//     as menu rows with a check on the current one: None (#tb-ts-exit-none),
//     each listed exit node (#tb-ts-exit-<node id>: its name, address,
//     offline) and a chosen one the list lacks (#tb-ts-exit-chosen). A row
//     switches at once (tailscale.ts setExitNode(), which saves it for the
//     next boot) and the panel stays, to show the new state;
//   - the last error control or DERP reported, if any;
//   - its actions: Tailscale settings… (#tb-ts-settings, quiet: Settings,
//     Network, at the Tailscale section) on the left; on the right Log out…
//     (#tb-ts-logout, quiet and red: it asks first, tailscale.ts
//     forgetDevice()) while logged in, and the state's action as the primary
//     button, which a keyboard open focuses (data-autofocus): Log in…
//     (#tb-ts-login), or Ignore and Enable and reboot… (#tb-ts-ignore,
//     #tb-ts-accept) for a link's settings.
// Server-supplied strings are text nodes. Nothing of the Tailscale client
// loads for it (types and tailscale.ts only).
import { useEffect, useRef, useState } from "react";
import { KW } from "../kw.ts";
import { useStore, type TailscaleView } from "../store.ts";
import { openSection } from "../sysapps.ts";
import { acceptTailscaleLink, exitBlocked, exitCandidate, exitLine, exitShort, exitValue, forgetDevice, ignoreTailscaleLink, openLogin, setExitNode, tailscaleKind, tailscaleLine, tailscaleShort, tailscaleWord, type TailscaleKind } from "../tailscale.ts";
import type { MenuItem } from "./Menu.tsx";
import { CheckIcon, CopyIcon, TailscaleMark } from "./icons.tsx";

/** What the top bar shows of Tailscale (the top of this file). */
export interface TailscaleBar {
	/** Its kind (tailscaleKind()), "off" while not set up or without the network. */
	kind: TailscaleKind;
	/** The option is off this load and nothing asks for it. */
	unset: boolean;
	/** The guest has no network this boot (and no link asks to turn Tailscale on). */
	noNet: boolean;
	/** Its mark shows in the bar: set up, with the network, and not off. */
	shown: boolean;
	/** Its short state, for the bar item's tooltip. */
	short: string;
}

export function tailscaleBar(v: TailscaleView): TailscaleBar {
	const cfg = KW.config;
	const unset = !cfg.tailscaleParam && v.state === "off";
	const noNet = !cfg.net && v.state !== "ask";
	const kind = noNet || unset ? "off" : tailscaleKind(v);
	return { kind, unset, noNet, shown: kind !== "off", short: noNet ? "unavailable, the network is off" : unset ? "off" : tailscaleShort(v) };
}

/** The state as the pill says it (with the kind: its tone; the mark's shape says it too). */
function pill(v: TailscaleView, b: TailscaleBar): { word: string; kind: TailscaleKind } {
	if (b.noNet) return { word: "Unavailable", kind: "off" };
	if (b.unset) return { word: "Off", kind: "off" };
	return { word: v.state === "running" && exitBlocked(v) ? "Internet blocked" : tailscaleWord(v), kind: b.kind };
}
const TONE: Record<TailscaleKind, string> = {
	ok: "text-ok border-ok/40", pending: "text-muted border-ink/15", attention: "text-warn border-warn/45", error: "text-err border-err/45", off: "text-faint border-ink/12",
};

/**
 * Puts `text` on the clipboard from the click: the Clipboard API, else (no
 * secure context) a hidden text area and execCommand("copy"), as Copy
 * diagnostics falls back to. False where neither works.
 */
async function copyText(text: string): Promise<boolean> {
	if (navigator.clipboard?.writeText && isSecureContext) return navigator.clipboard.writeText(text).then(() => true, () => false);
	const prev = document.activeElement as HTMLElement | null;
	const ta = document.createElement("textarea");
	ta.value = text;
	ta.setAttribute("readonly", "");
	ta.style.cssText = "position:fixed;top:0;left:0;opacity:0;pointer-events:none";
	document.body.append(ta);
	ta.select();
	let ok = false;
	try { ok = document.execCommand("copy"); } catch {}
	ta.remove();
	prev?.focus({ preventScroll: true });
	return ok;
}

interface Row { key: string; label: string; value: string; copy?: boolean }
/** A row's name in "Copy …" and "Copied …" (IPv4 and IPv6 as written, the others in lower case). */
const said = (r: Row) => (r.label.startsWith("IPv") ? r.label : r.label.toLowerCase());

/** The rows the state has (none before it is connected, but a waiting login's link); Peers only while no device is listed (the devices' heading counts them). */
function rows(v: TailscaleView): Row[] {
	if (v.state === "needs-login" && v.authURL) return [{ key: "login", label: "Login link", value: v.authURL, copy: true }];
	if (v.state !== "running") return [];
	const v4 = v.addresses.filter((a) => !a.includes(":")), v6 = v.addresses.filter((a) => a.includes(":"));
	const tailnet = v.name.includes(".") ? v.name.slice(v.name.indexOf(".") + 1) : "";
	return ([
		...v4.map((a, i) => ({ key: i ? `ipv4-${i}` : "ipv4", label: "IPv4", value: a, copy: true })),
		...v6.map((a, i) => ({ key: i ? `ipv6-${i}` : "ipv6", label: "IPv6", value: a, copy: true })),
		{ key: "name", label: "Name", value: v.name, copy: true },
		{ key: "tailnet", label: "Tailnet", value: tailnet, copy: true },
		{ key: "relay", label: "Home relay", value: v.relay },
		{ key: "peers", label: "Peers", value: v.devices.length ? "" : `${v.peers} (${v.online} online)` },
		{ key: "server", label: "Login server", value: v.server },
	] as Row[]).filter((r) => r.value);
}

/** The node runs (or starts) this load: its exit node can be switched. */
const LIVE: readonly TailscaleView["state"][] = ["idle", "starting", "needs-login", "needs-machine-auth", "connecting", "running"];

/** A small heading inside the section, with an optional note on the right. */
function Heading({ label, note, noteClass = "text-faint" }: { label: string; note?: string; noteClass?: string }) {
	return (
		<div className="flex min-w-0 items-baseline gap-3 pb-1">
			<span className="font-sans text-[11px] whitespace-nowrap text-faint">{label}</span>
			{note && <span className={`min-w-0 flex-1 text-right font-sans text-[11.5px] leading-snug break-words select-text ${noteClass}`}>{note}</span>}
		</div>
	);
}

/** One exit node choice, a menu row with a check on the current one; it switches at once and the panel stays. */
function ExitRow({ id, on, label, detail, onPick }: { id: string; on: boolean; label: string; detail?: string; onPick: () => void }) {
	return (
		<button id={id} type="button" role="menuitemradio" aria-checked={on} onClick={onPick}
			className={`flex min-w-0 items-center gap-2.5 rounded-lg px-2 py-1.5 text-left text-[12px] hover:bg-ink/10 hover:text-fg focus-visible:bg-ink/10 focus-visible:text-fg focus-visible:outline-none pointer-coarse:py-2.5 ${on ? "text-fg" : "text-muted"}`}>
			<span aria-hidden="true" className="inline-flex w-[13px] flex-none justify-center text-ok">{on && <CheckIcon size={12} />}</span>
			<span className="truncate">{label}</span>
			{detail && <span className="ml-auto flex-none pl-3 text-[11px] text-faint">{detail}</span>}
		</button>
	);
}

/** The tailnet's other devices: a dot for online, the short name, what it offers (exit node, routes) and its address. */
function Devices({ v }: { v: TailscaleView }) {
	return (
		<div id="tb-ts-devices" className="flex flex-col">
			<Heading label="Devices" note={`${v.online} of ${v.peers} online`} />
			<ul className="flex max-h-28 flex-col overflow-y-auto">
				{v.devices.map((d) => {
					const subnets = d.routes.filter((r) => !r.endsWith("/0"));
					const offers = [d.exitNode ? "exit node" : "", subnets.length ? subnets.join(", ") : ""].filter(Boolean).join(" · ");
					return (
						<li key={d.id} id={`tb-ts-device-${d.id}`} className="flex min-w-0 items-center gap-2 py-0.5 text-[11.5px]" title={`${d.name}${d.routes.length ? `\nroutes: ${d.routes.join(", ")}` : ""}`}>
							<span aria-hidden="true" className={`size-1.5 flex-none rounded-full ${d.online ? "bg-ok" : d.online === false ? "bg-ink/20" : "bg-ink/40"}`} />
							<span className={`min-w-0 truncate select-text ${d.online === false ? "text-muted" : "text-fg"}`}>{d.name.split(".")[0] || d.name}</span>
							<span className="sr-only">{d.online ? "online" : d.online === false ? "offline" : ""}</span>
							{offers && <span className="min-w-0 flex-shrink truncate font-sans text-[11px] text-faint">{offers}</span>}
							<span className="ml-auto flex-none pl-2 text-[11px] text-muted select-text">{d.address}</span>
						</li>
					);
				})}
			</ul>
		</div>
	);
}

/** The exit node: what it does now, and the choices (the top of this file). */
function ExitNode({ v }: { v: TailscaleView }) {
	const sel = v.exitNode;
	const chosen = sel ? exitCandidate(v, sel.selected) : undefined;
	const blocked = exitBlocked(v);
	const state = sel ? exitLine(v) : "none: the guest's internet goes through Wisp";
	return (
		<div id="tb-ts-exit" data-blocked={blocked ? "" : undefined} className="flex flex-col">
			<div className="flex min-w-0 items-baseline gap-3 pb-1">
				<span className="font-sans text-[11px] whitespace-nowrap text-faint">Exit node</span>
				<span id="tb-ts-exit-state" className={`min-w-0 flex-1 text-right font-sans text-[11.5px] leading-snug break-words select-text ${blocked ? "text-warn" : sel?.usable ? "text-fg" : "text-muted"}`}>
					{state.charAt(0).toUpperCase() + state.slice(1)}
				</span>
			</div>
			<div role="group" aria-label="Exit node" className="-mx-2 flex max-h-32 flex-col overflow-y-auto">
				<ExitRow id="tb-ts-exit-none" on={!sel} label="None" detail="Wisp" onPick={() => setExitNode("")} />
				{v.exitNodes.map((n) => (
					<ExitRow key={n.id} id={`tb-ts-exit-${n.id}`} on={!!sel && chosen?.id === n.id} label={exitShort(n)}
						detail={`${n.address}${n.online === false ? ", offline" : ""}`} onPick={() => setExitNode(exitValue(n))} />
				))}
				{sel && !chosen && <ExitRow id="tb-ts-exit-chosen" on label={sel.selected} detail={sel.reason ?? ""} onPick={() => setExitNode(sel.selected)} />}
			</div>
		</div>
	);
}

/** Settings, Network, scrolled to the Tailscale section. */
export function openTailscaleSettings(): void {
	openSection("network");
	requestAnimationFrame(() => document.getElementById("opt-tailscale")?.closest("form")?.scrollIntoView({ block: "nearest" }));
}

/** Tailscale's part of the Network panel (the top of this file); `pick` closes the panel and runs the item. */
export function TailscaleSection({ pick }: { pick: (it: MenuItem) => void }) {
	const v = useStore((s) => s.tailscale);
	const b = tailscaleBar(v);
	const p = pill(v, b);
	const compact = b.noNet || b.unset;
	const list = compact ? [] : rows(v);
	const [copied, setCopied] = useState<Row | null>(null);
	const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
	useEffect(() => () => clearTimeout(timer.current), []);
	const copy = async (r: Row) => {
		if (!await copyText(r.value)) {
			KW.ui?.toast(`Could not copy the ${said(r)}: the clipboard is not available here; select the text instead`);
			return;
		}
		setCopied(r);
		clearTimeout(timer.current);
		timer.current = setTimeout(() => setCopied(null), 1500);
	};
	const head = (
		<>
			<TailscaleMark kind={p.kind} size={15} className={p.kind === "off" ? "flex-none text-faint" : "flex-none text-fg"} />
			<span className="font-sans text-[12px] text-fg">Tailscale</span>
			<span id="tb-ts-state" data-kind={p.kind} className={`flex-none rounded-full border px-2 py-px font-sans text-[11px] ${TONE[p.kind]}`}>{p.word}</span>
		</>
	);
	if (compact) {
		return (
			<div id="tb-net-ts" role="group" aria-label="Tailscale" className="flex min-w-0 items-center gap-2 px-4 py-2.5">
				{head}
				<span className="flex-1" />
				<button id="tb-ts-settings" type="button" className="btn btn-sm"
					title={b.noNet ? "The guest's network is off this boot: turn it on in Settings, Network, then Tailscale there" : "With Tailscale the guest joins your tailnet: it reaches the tailnet's devices, and they reach it. It applies when you reboot"}
					onClick={() => pick({ label: "Settings", run: openTailscaleSettings })}>{b.noNet ? "Network settings…" : "Set up…"}</button>
			</div>
		);
	}
	const text = v.state === "running" ? null : tailscaleLine(v);
	const loggedIn = v.state === "running" || v.state === "connecting" || v.state === "needs-machine-auth";
	const url = v.authURL;
	return (
		<div id="tb-net-ts" role="group" aria-label="Tailscale" className="flex flex-col gap-2.5 px-4 pt-2.5 pb-3">
			<div className="flex min-w-0 items-center gap-2">{head}</div>
			{text && <p className="font-sans text-[11.5px] leading-snug text-muted select-text">{text}</p>}
			{list.length > 0 && (
				<dl className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-4">
					{list.map((r) => (
						<div key={r.key} className="contents">
							<dt className="py-0.5 font-sans text-[11px] whitespace-nowrap text-faint">{r.label}</dt>
							<dd className="min-w-0 truncate py-0.5 text-[11.5px] text-fg select-text" title={r.value}>{r.value}</dd>
							<dd className="flex justify-end">
								{r.copy && (
									<button id={`tb-ts-copy-${r.key}`} type="button" title={`Copy the ${said(r)}`}
										aria-label={copied?.key === r.key ? `Copied ${said(r)}` : `Copy ${said(r)}`} onClick={() => void copy(r)}
										className={`grid size-6 place-items-center rounded-md transition-colors hover:bg-ink/10 hover:text-fg focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ink/50 pointer-coarse:size-8 ${copied?.key === r.key ? "text-ok" : "text-faint"}`}>
										{copied?.key === r.key ? <CheckIcon size={12} /> : <CopyIcon size={12} />}
									</button>
								)}
							</dd>
						</div>
					))}
				</dl>
			)}
			{v.state === "running" && v.devices.length > 0 && <Devices v={v} />}
			{LIVE.includes(v.state) && (v.exitNode || v.exitNodes.length > 0) && <ExitNode v={v} />}
			{v.error && v.state !== "failed" && v.state !== "blocked" && (
				<p className="font-sans text-[11px] leading-snug break-words text-warn select-text">{v.error}</p>
			)}
			<span role="status" aria-live="polite" className="sr-only">{copied ? `Copied ${said(copied)}` : ""}</span>
			<div className="flex flex-wrap items-center gap-2 font-sans">
				<button id="tb-ts-settings" type="button" className="btn btn-sm" onClick={() => pick({ label: "Settings", run: openTailscaleSettings })}>Tailscale settings…</button>
				<span className="flex-1" />
				{loggedIn && <button id="tb-ts-logout" type="button" className="btn btn-sm text-err" onClick={() => pick({ label: "Log out", run: () => void forgetDevice() })}>Log out…</button>}
				{v.state === "needs-login" && url && <button id="tb-ts-login" type="button" data-autofocus="" className="btn btn-sm btn-primary" onClick={() => pick({ label: "Log in", run: () => openLogin(url) })}>Log in…</button>}
				{v.state === "ask" && <>
					<button id="tb-ts-ignore" type="button" className="btn btn-sm" onClick={() => pick({ label: "Ignore", run: ignoreTailscaleLink })}>Ignore</button>
					<button id="tb-ts-accept" type="button" data-autofocus="" className="btn btn-sm btn-primary" onClick={() => pick({ label: "Enable and reboot", run: () => void acceptTailscaleLink() })}>Enable and reboot…</button>
				</>}
			</div>
		</div>
	);
}
