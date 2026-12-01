// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// Settings, Network, Tailscale (tailscale.ts; config.ts ?tailscale=1, off by
// default; the controls are Options.tsx's). Two layouts, by this boot (not by
// what is typed, so a field never moves while you type in it):
// - Setup, while Tailscale was off this boot and no device is saved for this
//   boot's login server: the Tailscale box (#opt-tailscale, disabled without
//   the network) and, once ticked, what joining needs (#opt-tailscale-fields):
//   the login server (empty: Tailscale's), the login server's key only once a
//   custom server is given (headscale), an optional auth key, and under More
//   options the host name and an exit node to start with; then the one
//   action, Reboot and join (#opt-ts-join; disabled, with the reason, where
//   the page cannot reach that server, config.ts tailscaleBlocker()).
// - Configured, once Tailscale was on this boot or a device is saved: the
//   node's status at a glance (#tailscale-status: its mark and state word,
//   what the state means, the login link, then Name, Address, Tailnet,
//   Peers, Home relay, Login server; Log out or Forget this device), the
//   Tailscale box, the exit node, and the login server, keys and host name
//   under a disclosure (#opt-ts-connection).
// What applies at once and what takes a reboot is the code's (tailscale.ts):
// the exit node applies at once to this boot's running node at the server
// chosen (chooseExitNode()); turning Tailscale on or off, the login server,
// its key, the host name and an auth key take a reboot. A change that waits
// for one is named under the box with Reboot now (#opt-ts-pending,
// #opt-ts-reboot); the footer's Reboot does the same.
// The exit node (#opt-tsexit) is a select (#opt-tsexit-select): None (the
// guest's internet through Wisp), the devices that offer themselves as exit
// nodes (name, address, offline), the others shown but disabled under "Not
// offered as exit nodes", and a choice that is in neither (typed, or not
// found) as the current value with its problem. Without the device list
// (no node this boot, another server chosen, not connected yet) it offers
// "Type a name or address…" instead, which shows a text field
// (#opt-tsexit-name): the choice is kept for the login server and used from
// the next boot. The note under it (#opt-tsexit-note, polite live region)
// says what happens: internet through the exit node, or blocked and why, or
// through Wisp; with no device offering itself, what that needs.
// The auth key is a password field whose value Reboot keeps next to the
// settings, never in them; a saved one is never shown. Server-supplied
// strings are text nodes.
import { useEffect, useRef, useState, type ChangeEvent } from "react";
import { TAILSCALE_DEFAULT_HOST, TAILSCALE_DEFAULT_SERVER, tailscaleBlocker, tailscaleServerOrigin } from "../config.ts";
import { KW } from "../kw.ts";
import { useStore, type Options as Opts, type TailscaleView } from "../store.ts";
import {
	acceptTailscaleLink, chooseExitNode, exitAppliesNow, exitBlocked, exitCandidate, exitName, exitShort, exitValue, forgetDevice, hasSavedAuthKey,
	ignoreTailscaleLink, openLogin, savedExitNode, serverName, tailscaleFacts, tailscaleKind, tailscaleLine, tailscalePending, tailscaleWord, type TailscaleKind,
} from "../tailscale.ts";
import { TailscaleMark } from "./icons.tsx";
import { Check, Field, OptionsForm, enter, onField } from "./Options.tsx";

const NOTE = "text-[11.5px] text-faint";
const TEXT: Record<TailscaleKind, string> = { ok: "text-ok", pending: "text-muted", attention: "text-warn", error: "text-err", off: "text-faint" };
const EDGE: Record<TailscaleKind, string> = { ok: "border-ok/60", pending: "border-line-strong", attention: "border-warn", error: "border-err", off: "border-line-strong" };

/** A node logged in at its login server (Log out, rather than Forget: tailscale.ts forgetDevice()). */
const LOGGED_IN: readonly TailscaleView["state"][] = ["connecting", "needs-machine-auth", "running"];
/** No node runs this boot (nothing to stop: Forget only clears saved keys). */
const NO_NODE: readonly TailscaleView["state"][] = ["off", "blocked", "ask", "failed", "loading", "stopped", "logged-out"];

/** The text fields' common props (Options.tsx: the form's listeners read them too; Enter reboots). */
const TEXT_FIELD = { type: "text", autoCapitalize: "off", autoComplete: "off", spellCheck: false, onChange: onField, onKeyDown: enter, className: "field h-8 px-2.5 text-[12.5px]" } as const;

export function TailscaleSettings() {
	const cfg = KW.config;
	const o = useStore((s) => s.options);
	const v = useStore((s) => s.tailscale);
	// Another login server is another tailnet: the exit node becomes the one saved for it (none if none).
	const server = tailscaleServerOrigin(o.tsserver.trim());
	const lastServer = useRef(server);
	useEffect(() => {
		if (lastServer.current === server) return;
		lastServer.current = server;
		KW.ui!.setOption("tsexit", savedExitNode(o.tsserver));
	}, [server]);
	const configured = cfg.tailscaleParam || v.saved;
	return (
		<OptionsForm>
			<div id="opt-ts" className="flex flex-col gap-4">
				{v.state === "ask" && <AskLink v={v} />}
				{configured ? <Configured o={o} v={v} /> : <Setup o={o} />}
			</div>
		</OptionsForm>
	);
}

/** The page's link asks to turn Tailscale on (config.ts tailscaleAsk): what it would do, Enable and reboot, Ignore. */
function AskLink({ v }: { v: TailscaleView }) {
	return (
		<div id="tailscale-ask" className="flex flex-col gap-2 border-l-2 border-warn pl-3">
			<p className="text-warn">{tailscaleLine(v)}</p>
			<div className="flex flex-wrap gap-2">
				<button id="tailscale-accept" type="button" className="btn btn-sm" onClick={() => void acceptTailscaleLink()}>Enable and reboot…</button>
				<button id="tailscale-ignore" type="button" className="btn btn-sm" onClick={ignoreTailscaleLink}>Ignore</button>
			</div>
		</div>
	);
}

/** Not set up: the box, then what joining needs and Reboot and join. */
function Setup({ o }: { o: Opts }) {
	const netOff = o.net === "off";
	const shown = o.tailscale === "on" && !netOff;
	const why = shown ? tailscaleBlocker(o.tsserver.trim(), o.tsserverkey.trim()) : null;
	return (
		<>
			<Check id="opt-tailscale" name="tailscale" on="on" off="off" value={o.tailscale} label="Tailscale" blocked={netOff}
				note={netOff ? "Off: needs the network"
					: "the guest joins your tailnet: it reaches the tailnet's devices at their 100.x addresses, and they reach it (relayed by Tailscale's DERP servers); everything else still goes through Wisp, or through an exit node you choose"} />
			<div id="opt-tailscale-fields" hidden={!shown} className="flex max-w-lg flex-col gap-4 pl-6 max-sm:pl-0">
				<ServerFields o={o} />
				<details className="group">
					<summary className="cursor-pointer text-[11.5px] text-faint hover:text-muted">More options: host name, exit node</summary>
					<div className="mt-3 flex flex-col gap-4">
						<HostField o={o} />
						<ExitNodeField />
					</div>
				</details>
				<div className="flex flex-col gap-1.5">
					<div>
						<button id="opt-ts-join" type="button" className="btn btn-sm btn-primary" disabled={!!why} aria-describedby="opt-ts-join-note" onClick={() => KW.ui!.reboot()}>Reboot and join</button>
					</div>
					{why
						? <small id="opt-tailscale-note" className="text-[11.5px] text-err">Not usable: {why}.</small>
						: <small id="opt-ts-join-note" className={NOTE}>The guest restarts with Tailscale on (unsaved state in the guest is lost); then, without an auth key, log in with the link shown here.</small>}
				</div>
			</div>
		</>
	);
}

/** Set up: the status at a glance, the box, the exit node (at once where it can), then the login server and keys. */
function Configured({ o, v }: { o: Opts; v: TailscaleView }) {
	const cfg = KW.config;
	const netOff = o.net === "off";
	const pending = tailscalePending(o);
	const on = o.tailscale === "on" && !netOff;
	const why = on ? tailscaleBlocker(o.tsserver.trim(), o.tsserverkey.trim()) : null;
	const note = netOff ? "Off: needs the network"
		: on && cfg.tailscaleParam ? "on this boot; turning it off applies when you reboot"
		: on ? "turned on: the guest joins when you reboot"
		: cfg.tailscaleParam ? "turned off: this boot's node runs until you reboot"
		: `off this boot; this browser keeps this device for ${serverName(o.tsserver)}: turn it on and reboot to rejoin as the same device`;
	const connection = ["login server", "login server key", "host name", "auth key"];
	const [open, setOpen] = useState(() => ["blocked", "failed"].includes(v.state) || pending.some((p) => connection.includes(p)));
	return (
		<>
			<TailscaleStatus v={v} />
			<div className="flex flex-col gap-2">
				<Check id="opt-tailscale" name="tailscale" on="on" off="off" value={o.tailscale} label="Tailscale" blocked={netOff} note={note} />
				{pending.length > 0 && (
					<div id="opt-ts-pending" className="ml-6 flex flex-wrap items-center gap-x-3 gap-y-1.5 border-l-2 border-warn pl-3 max-sm:ml-0">
						<span role="status" className="text-[11.5px] text-warn">Changed: {pending.join(", ")}. Applies when you reboot.</span>
						<button id="opt-ts-reboot" type="button" className="btn btn-sm" onClick={() => KW.ui!.reboot()}>Reboot now</button>
					</div>
				)}
			</div>
			<div className="max-w-lg"><ExitNodeField /></div>
			<details id="opt-ts-connection" open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
				<summary className="cursor-pointer text-[11.5px] text-faint hover:text-muted">
					Login server, keys and host name <span className="text-faint">· {serverName(o.tsserver.trim())} · applies when you reboot</span>
				</summary>
				<div id="opt-tailscale-fields" className="mt-3 flex max-w-lg flex-col gap-4">
					<ServerFields o={o} />
					<HostField o={o} />
					<small className={NOTE}>Another login server is another tailnet: this device joins it as a new device, and the one for {serverName(cfg.tsServer)} stays saved.</small>
					{why && <small id="opt-tailscale-note" className="text-[11.5px] text-err">Not usable: {why}.</small>}
				</div>
			</details>
		</>
	);
}

/** The login server, its key (only once a custom one is given: headscale's) and the auth key. */
function ServerFields({ o }: { o: Opts }) {
	const custom = !!o.tsserver.trim() && tailscaleServerOrigin(o.tsserver) !== tailscaleServerOrigin("");
	return (
		<>
			<Field label="Login server">
				<input id="opt-tsserver" name="tsserver" inputMode="url" placeholder={TAILSCALE_DEFAULT_SERVER} value={o.tsserver} {...TEXT_FIELD} aria-describedby="opt-tsserver-note" />
				<small id="opt-tsserver-note" className={NOTE}>Empty: Tailscale's. For headscale, its URL.</small>
			</Field>
			<Field label="Login server key" id="opt-tsserverkey-row" hidden={!custom && !o.tsserverkey.trim()}>
				<input id="opt-tsserverkey" name="tsserverkey" placeholder="mkey:…" value={o.tsserverkey} {...TEXT_FIELD} aria-describedby="opt-tsserverkey-note" />
				<small id="opt-tsserverkey-note" className={NOTE}>headscale answers the page's request for it without CORS: give its <code>publicKey</code> from <code>curl SERVER/key?v=130</code>.</small>
			</Field>
			<Field label="Auth key (optional)">
				<input id="opt-tsauthkey" name="tsauthkey" placeholder={hasSavedAuthKey(o.tsserver) ? "one is saved for the next login" : "tskey-auth-…"} value={o.tsauthkey} {...TEXT_FIELD} type="password" aria-describedby="opt-tsauthkey-note" />
				<small id="opt-tsauthkey-note" className={NOTE}>Without one you log in with a link. Kept in this browser only, for the next login at this server, then forgotten; never in the URL.</small>
			</Field>
		</>
	);
}

function HostField({ o }: { o: Opts }) {
	return (
		<Field label="Host name">
			<input id="opt-tshost" name="tshost" placeholder={TAILSCALE_DEFAULT_HOST} value={o.tshost} {...TEXT_FIELD} />
		</Field>
	);
}

/**
 * The node of this boot (tailscale.ts, from its status events): the mark and
 * the state's word in its tone, what the state means while not connected,
 * the login link while it waits for one (a link, so opening it is the user's
 * click), the facts once running, the last error, and Log out (or Forget,
 * for keys saved from another boot).
 */
function TailscaleStatus({ v }: { v: TailscaleView }) {
	const kind = tailscaleKind(v);
	const facts = tailscaleFacts(v);
	const word = v.state === "running" && exitBlocked(v) ? "Connected, internet blocked" : tailscaleWord(v);
	const line = v.state === "running" || v.state === "ask" ? null : tailscaleLine(v);
	return (
		<div id="tailscale-status" data-state={v.state} className={`flex flex-col gap-2 border-l-2 pl-3 ${EDGE[kind]}`}>
			<p className="flex min-w-0 items-center gap-2">
				<TailscaleMark kind={kind} size={14} className={kind === "off" ? "text-faint" : TEXT[kind]} />
				<span id="tailscale-state" role="status" className={kind === "off" ? "text-muted" : TEXT[kind]}>{word}</span>
			</p>
			{line && <p className="text-muted">{line}</p>}
			{v.state === "needs-login" && v.authURL && (
				<div>
					<a id="tailscale-login" href={v.authURL} target="_blank" rel="noopener noreferrer" className="btn btn-sm btn-primary"
						onClick={(e) => { e.preventDefault(); openLogin(v.authURL!); }}>Log in to Tailscale</a>
					<p className="mt-1.5 text-[11.5px] break-all text-faint">{v.authURL}</p>
				</div>
			)}
			{facts.length > 0 && (
				<dl className="grid grid-cols-[minmax(96px,auto)_1fr] gap-x-4 gap-y-1">
					{facts.map(([k, x]) => <div key={k} className="contents"><dt className="text-faint">{k}</dt><dd className="min-w-0 break-all text-fg select-text">{x}</dd></div>)}
				</dl>
			)}
			{v.error && !["failed", "blocked", "off", "ask"].includes(v.state) && <p className="text-[11.5px] break-words text-warn">{v.error}</p>}
			{(v.saved || !NO_NODE.includes(v.state) || v.state === "logged-out") && (
				<div className="flex flex-wrap gap-2">
					{v.state === "logged-out" && <button id="tailscale-reboot" type="button" className="btn btn-sm" onClick={() => KW.ui!.reboot()}>Reboot and log in</button>}
					{(v.saved || !NO_NODE.includes(v.state)) && (
						<button id="tailscale-logout" type="button" className="btn btn-sm" onClick={() => void forgetDevice()}
							title="Log out at the login server (where this boot's node runs) and forget this device's Tailscale keys in this browser">
							{LOGGED_IN.includes(v.state) ? "Log out…" : "Forget this device…"}
						</button>
					)}
				</div>
			)}
		</div>
	);
}

/** The select's value for "Type a name or address…" (no exit node choice is it). */
const TYPE = "\u0000type";

/** Why a choice the list does not have cannot be used, as its option says (tailscale.ts: the SDK's reasons). */
function unlistedProblem(v: TailscaleView, choice: string, now: boolean): string {
	if (!now) return "kept for the next boot";
	if (v.exitNode?.selected.trim() !== choice) return "applying…";
	switch (v.exitNode.reason) {
		case "not found": return "not found in the tailnet";
		case "not an exit node": return "not an exit node";
		case "offline": return "offline";
		case "expired": return "key expired";
		case undefined: return "in use";
		default: return "waiting for the connection";
	}
}

/** Why a chosen exit node cannot be used, said after its name (Settings' note). */
function blockedWhy(v: TailscaleView): string {
	switch (v.exitNode?.reason) {
		case "offline": return "is offline";
		case "not found": return "is not in this tailnet";
		case "not an exit node": return "does not offer itself as an exit node (or that is not approved, or the tailnet's policy does not let this device use it)";
		case "expired": return "has an expired key";
		default: return "cannot be used until this device is connected";
	}
}

/**
 * Tailscale's exit node (Options.tsexit; tailscale.ts): the select and what
 * it does now (the top of this file).
 */
function ExitNodeField() {
	const o = useStore((s) => s.options);
	const v = useStore((s) => s.tailscale);
	const now = exitAppliesNow(o);
	const offered = now ? v.exitNodes : [];
	const others = now ? v.devices.filter((d) => !offered.some((n) => n.id === d.id)) : [];
	const listed = offered.length + others.length > 0;
	const cur = o.tsexit.trim();
	const match = now && cur ? exitCandidate(v, cur) : undefined;
	const [typing, setTyping] = useState(false);
	const [draft, setDraft] = useState("");
	const input = useRef<HTMLInputElement>(null);
	useEffect(() => { if (typing) input.current?.focus(); }, [typing]);
	const value = typing ? TYPE : match ? exitValue(match) : cur;
	const onPick = (e: ChangeEvent<HTMLSelectElement>) => {
		const c = e.currentTarget.value;
		if (c === TYPE) { setDraft(match ? "" : cur); setTyping(true); return; }
		setTyping(false);
		chooseExitNode(c);
	};

	// What happens now, said plainly; warn while the guest's internet is blocked.
	const running = v.state === "running";
	const applied = !!v.exitNode && v.exitNode.selected.trim() === cur;
	const blocked = now && !!cur && applied && exitBlocked(v);
	let note: string;
	if (!now) {
		note = cur ? `${cur}: kept for ${serverName(o.tsserver.trim())}; from the next boot all the guest's internet traffic goes through it, and is blocked (never sent through Wisp) while it cannot be used.`
			: "None: the guest's internet goes through Wisp.";
		note += " The tailnet's devices are listed here once this device is connected to it.";
	} else if (!cur) note = "None: the guest's internet goes through Wisp; only the tailnet's own addresses go through Tailscale.";
	else if (!applied) note = "Applying…";
	else if (v.exitNode!.usable) note = `Internet goes through ${exitName(v)}${v.exitNode!.peer?.address ? ` (${v.exitNode!.peer.address})` : ""}: all the guest's internet traffic, not only the tailnet's.`;
	else if (blocked) note = `Internet blocked: ${exitName(v)} ${blockedWhy(v)}. The guest's internet traffic is refused, not sent through Wisp, until it can be used or you choose None.`;
	else note = `${exitName(v)}: not in use while the node does not run; the guest's internet goes through Wisp.`;
	const none = now && running && offered.length === 0;
	return (
		<div id="opt-tsexit" data-blocked={blocked ? "" : undefined} className="flex flex-col gap-1.5">
			<div className="flex items-baseline justify-between gap-3 text-[11.5px] text-faint">
				<label htmlFor="opt-tsexit-select">Exit node</label>
				<span>{now ? "applies at once" : "applies when the node starts"}</span>
			</div>
			<select id="opt-tsexit-select" value={value} onChange={onPick} aria-describedby="opt-tsexit-note" className="field h-8 w-full min-w-0 px-2 text-[12.5px]">
				<option value="">None (internet through Wisp)</option>
				{cur && !match && <option value={cur}>{cur} — {unlistedProblem(v, cur, now)}</option>}
				{offered.length > 0 && (
					<optgroup label="Exit nodes">
						{offered.map((n) => (
							<option key={n.id} id={`opt-tsexit-${n.id}`} value={exitValue(n)}>{exitShort(n)} — {n.address || n.name}{n.online === false ? ", offline" : ""}</option>
						))}
					</optgroup>
				)}
				{others.length > 0 && (
					<optgroup label="Not offered as exit nodes">
						{others.map((d) => (
							<option key={d.id} id={`opt-tsexit-${d.id}`} value={`\u0000device:${d.id}`} disabled>
								{d.name.split(".")[0] || d.name} — {d.address}{d.online === false ? ", offline" : ""}{d.exitNode ? ", key expired" : ", not an exit node"}
							</option>
						))}
					</optgroup>
				)}
				{!listed && <option value={TYPE}>Type a name or 100.x address…</option>}
				{typing && listed && <option value={TYPE} hidden>Type a name or 100.x address…</option>}
			</select>
			{typing && (
				<div className="flex flex-wrap items-center gap-2">
					<input ref={input} id="opt-tsexit-name" name="tsexit" type="text" aria-label="Exit node: name or 100.x address" autoCapitalize="off" autoComplete="off" spellCheck={false}
						placeholder="name or 100.x address" value={draft} onChange={(e) => setDraft(e.currentTarget.value)}
						onKeyDown={(e) => {
							// Enter keeps it: leaving the field commits it (its change event, Options.tsx onField: chooseExitNode()).
							if (e.key === "Enter") { e.preventDefault(); e.currentTarget.blur(); }
							else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); setDraft(match ? "" : cur); setTyping(false); }
						}}
						onBlur={() => setTyping(false)}
						className="field h-8 min-w-0 flex-1 px-2.5 text-[12.5px]" />
					<small className={NOTE}>Enter to keep it</small>
				</div>
			)}
			<small id="opt-tsexit-note" aria-live="polite" className={`text-[11.5px] ${blocked ? "text-warn" : "text-faint"}`}>
				{note}
				{none && " No device in this tailnet offers itself as an exit node. To use one: advertise it on that device (tailscale set --advertise-exit-node), approve it in the admin console (headscale: nodes approve-routes), and the tailnet's policy must let this device use it."}
			</small>
		</div>
	);
}
