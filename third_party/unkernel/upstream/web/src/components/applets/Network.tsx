// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The Network applet (Applet.tsx): the guest's network and its Tailscale
// node together.
// - The item (#tb-net): a globe and two bars, received and sent, on a log
//   scale from NET_LO to NET_HI B/s (stats.ts's light samples, empty tracks
//   before the first one or while the guest is not read); the globe struck
//   through and the item dim when the network is off this boot. While
//   Tailscale is set up and not off (TailscalePanel.tsx tailscaleBar()), its
//   mark follows them (in a span with data-ts, the kind): its shape and the
//   item's tone follow tailscale.ts tailscaleKind() (amber when it needs the
//   user: a login, an approval, a link's settings, an exit node it cannot
//   use; red on an error). From sm up only, but always while Tailscale needs
//   the user. The tooltip has the rates and Tailscale's short state.
// - The panel (#tb-net-panel, the full sampling rate while open), top to
//   bottom: the header (the globe, "Network", a pill only while the guest's
//   eth0 says it is down: Link down); the mode (#tb-net-mode), how the
//   guest's network works, as three segments (radios), Wisp tunnel
//   (#tb-net-mode-wisp: the network on, Tailscale off), Off (-off: no network
//   device) and Tailscale (-tailscale: the network on and the Tailscale
//   option on). They are boot options (Settings, Network: Options.net and
//   Options.tailscale), so the mode this boot runs (config: cfg.net,
//   cfg.tailscaleParam) is drawn filled, and a different one picked for the
//   next boot is the checked radio, drawn with a dashed amber outline, with
//   "Applies when you reboot" and Reboot to apply (#tb-net-reboot,
//   ui.confirmReboot(), which asks while the system runs) under the row;
//   picking this boot's mode again takes the change back. A pick sets the
//   options at once (ui.setOption(), as Settings' controls do; Wisp keeps
//   custom servers typed in Settings) and keeps the panel open; Tailscale
//   not set up (neither on this boot nor a node saved in this browser, as
//   Settings tells Setup from Configured) opens Settings at its setup
//   instead. The Tailscale segment carries a dot in the node's state
//   (tailscaleKind()) while it runs this boot, and is amber while an exit
//   node it cannot use blocks the guest's internet. The Tailscale mode is
//   not the internet's path: without an exit node the guest's internet still
//   goes through Wisp and only the tailnet through Tailscale, so under the
//   row a small sketch of the path (#tb-net-path, PathSketch below) shows
//   where the traffic goes: Wisp and its server (or the fastest of several),
//   Tailscale's exit node by name, or that the exit node blocks it (amber),
//   with the tailnet as a branch. PATH_SKETCH false puts a line in its place
//   (#tb-net-via) that says the same in words.
//   Then the traffic: the
//   current rates in and out, a sparkline of both (the last three minutes,
//   with its scale and a crosshair), then the facts: the interfaces and their
//   state (guest operstate; no addresses: the page does not read them), the
//   totals since boot and the plain-HTTP hosts the page answers with
//   fetch() (config.ts DEFAULT_ROUTES); nothing of it without the network.
//   Then Tailscale's section (TailscalePanel.tsx TailscaleSection:
//   a compact row while it is off and not set up, else its state, facts,
//   devices, exit node and actions). The header's Monitor (System's
//   Overview) and Settings (Settings, Network) icon buttons.
import { fmtBytes, fmtRate, fmtRateShort } from "../../format.ts";
import { KW } from "../../kw.ts";
import { DEFAULT_WISP_SERVERS } from "../../net.ts";
import { useStats } from "../../stats.ts";
import { useStore, type Options, type TailscaleView } from "../../store.ts";
import { exitBlocked, exitLine, exitName, type TailscaleKind } from "../../tailscale.ts";
import { SECOND, Spark, TONE } from "../Charts.tsx";
import { Sep, type PopoverProps } from "../ControlCenter.tsx";
import type { MenuItem } from "../Menu.tsx";
import { NetIcon, TailscaleMark } from "../icons.tsx";
import { openTailscaleSettings, TailscaleSection, tailscaleBar } from "../TailscalePanel.tsx";
import { AppletButton, AppletPanel, Bars, ICON, type AppletItemProps, type AppletTone } from "./Applet.tsx";

/** Network rates map to a bar's fill on a log scale: NET_LO B/s and below empty, NET_HI B/s and above full. */
const NET_LO = 100, NET_HI = 10485760;
const netLevel = (n: number | null) => (n == null ? null : Math.min(1, Math.max(0, Math.log10(Math.max(1, n) / NET_LO) / Math.log10(NET_HI / NET_LO))));

/** Wide enough for Tailscale's IPv6 address and a DERP region's name on one line. */
const NET_W = 380;

/** Why there are no figures: not sampled (and why), or no sample yet. */
const whyNot = (idle: string | null | undefined, short = false) => (idle ? (short ? `not sampled (${idle})` : `Not sampled: ${idle}`) : short ? "waiting for the guest" : "Waiting for the guest…");

export function NetworkItem(props: AppletItemProps) {
	const st = useStats("lite");
	const v = useStore((s) => s.tailscale);
	const net = KW.config.net;
	const g = !st.waiting && !st.idle ? st.guest : null;
	const rx = g?.derived.rx ?? null, tx = g?.derived.tx ?? null;
	const ts = tailscaleBar(v);
	const netText = !net ? "Network: off" : rx != null && tx != null ? `Network ↓ ${fmtRateShort(rx)} · ↑ ${fmtRateShort(tx)}` : `Network: on; ${whyNot(st.idle, true)}`;
	const title = ts.shown ? `${netText}\nTailscale: ${ts.short}` : netText;
	const tone: AppletTone | undefined = !ts.shown ? undefined : ts.kind === "attention" ? "warn" : ts.kind === "error" ? "err" : undefined;
	return (
		<AppletButton id="net" title={title} tone={tone} wide={!(ts.shown && ts.kind === "attention")} off={!net} meter {...props}>
			<NetIcon off={!net} size={ICON} />
			{net && <Bars values={[netLevel(rx), netLevel(tx)]} />}
			{ts.shown && <span data-ts={ts.kind} className="ml-0.5 flex"><TailscaleMark kind={ts.kind} size={ICON} /></span>}
		</AppletButton>
	);
}

/** A URL's host (as written when it does not parse). */
function hostOf(u: string): string {
	try { return new URL(u).host || u; } catch { return u; }
}

/** Where the guest's internet goes this boot, as far as the page knows (#tb-net-via); null without the network. */
function internet(v: TailscaleView): { text: string; title: string; warn?: boolean } | null {
	const cfg = KW.config;
	if (!cfg.net) return null;
	if (exitBlocked(v)) return { text: `Internet blocked: exit node ${exitName(v)}`, title: `Tailscale exit node ${exitName(v)}: ${exitLine(v)}`, warn: true };
	if (v.state === "running" && v.exitNode?.usable) return { text: `Internet through exit node ${exitName(v)}`, title: `Tailscale exit node ${exitName(v)}: ${exitLine(v)}` };
	const servers = cfg.wisp ?? DEFAULT_WISP_SERVERS;
	const title = `Wisp: ${servers.join(", ")}${servers.length > 1 ? " (the first to answer)" : ""}`;
	const wisp = servers.length === 1 ? hostOf(servers[0]!) : `the fastest of ${servers.length} servers`;
	return { text: `Internet through Wisp, ${wisp}${cfg.tailscaleParam ? "; the tailnet through Tailscale" : ""}`, title };
}

/** The path sketch (#tb-net-path) in place of the line under the mode row (#tb-net-via); false: the line. */
const PATH_SKETCH = true;
/** Traffic (in and out together) above which the path's active links pulse, B/s. */
const PULSE_FLOOR = 1024;

type Tone = "on" | "idle" | "pending" | "warn" | "err";
const NODE: Record<Tone, string> = {
	on: "border-ink/20 text-fg", idle: "border-ink/12 text-faint", pending: "border-dashed border-ink/25 text-muted", warn: "border-warn/60 text-warn", err: "border-err/55 text-err",
};
const LINK: Record<Tone, string> = { on: "bg-ink/40", idle: "bg-ink/15", pending: "bg-ink/25", warn: "bg-warn/70", err: "bg-err/60" };

/** A hop of the path: a small pill, its short label, the whole value as its title. */
function Hop({ label, title, tone = "on", className = "" }: { label: string; title: string; tone?: Tone; className?: string }) {
	return <span title={title} className={`max-w-28 min-w-0 truncate rounded-md border px-1.5 py-[3px] text-[11px] leading-none select-text ${NODE[tone]} ${className}`}>{label}</span>;
}
/** A link between two hops: a line (dashed while pending), pulsing with traffic; `cut`: broken, with a cross. */
function Link({ tone = "on", cut, pulse }: { tone?: Tone; cut?: boolean; pulse?: boolean }) {
	return (
		<span aria-hidden="true" className="relative flex h-3 min-w-3 flex-1 items-center">
			{tone === "pending" || cut
				? <span className={`h-0 w-full border-t border-dashed ${tone === "warn" ? "border-warn/70" : tone === "err" ? "border-err/60" : "border-ink/30"}`} />
				: <span className={`h-px w-full ${LINK[tone]} ${pulse ? "motion-safe:animate-pulse" : ""}`} />}
			{cut && <span className={`absolute left-1/2 -translate-x-1/2 bg-transparent text-[11px] leading-none font-semibold ${tone === "warn" ? "text-warn" : tone === "err" ? "text-err" : "text-faint"}`}>×</span>}
		</span>
	);
}

/**
 * How the guest's traffic goes this boot (#tb-net-path), only hops the page
 * knows: the guest (eth0) to this page (the SDK's NetStack runs in the tab),
 * then the internet through the Wisp server (its host, or the fastest of
 * several), with Tailscale on a branch from the page to the tailnet (the
 * relay and peers in its title); with an exit node in use the internet goes
 * page, tailnet, exit node instead (Wisp left out); a blocked exit node cuts
 * its hop to the internet, in amber. Off: the guest alone, its line cut.
 * Links pulse while the traffic is above PULSE_FLOOR (not with reduced
 * motion). Its accessible name says the path in words.
 */
function PathSketch({ v }: { v: TailscaleView }) {
	const st = useStats();
	const cfg = KW.config;
	const g = !st.waiting && !st.idle ? st.guest : null;
	const busy = (g?.derived.rx ?? 0) + (g?.derived.tx ?? 0) > PULSE_FLOOR;
	const eth = g?.raw.ifs.eth0;
	const ts = tailscaleBar(v);
	const guest = <Hop label="Guest" title={`The guest's eth0${eth ? ` (${eth})` : ""}`} />;
	if (!cfg.net) {
		return (
			<div id="tb-net-path" role="img" aria-label="No network device this boot: the guest is not connected" className="flex min-w-0 items-center font-sans">
				<Hop label="Guest" title="The guest: no network device this boot" tone="idle" />
				<span className="flex w-10"><Link tone="idle" cut /></span>
			</div>
		);
	}
	const page = <Hop label="Page" title="This page: the guest's network stack runs in the browser tab" />;
	const tailnet = v.name.includes(".") ? v.name.slice(v.name.indexOf(".") + 1) : "";
	const tsTone: Tone = ts.kind === "ok" || (ts.kind === "attention" && v.state === "running") ? "on" : ts.kind === "pending" ? "pending" : ts.kind === "error" ? "err" : "warn";
	const tsTitle = `Tailnet${tailnet ? ` ${tailnet}` : ""} through Tailscale: ${ts.short}${v.state === "running" ? `; ${v.peers} peers (${v.online} online)${v.relay ? `, home relay ${v.relay}` : ""}` : ""}`;
	const tsHop = <Hop label={v.state === "running" ? `Tailnet · ${v.peers}` : "Tailnet"} title={tsTitle} tone={tsTone} />;
	const internetHop = (tone: Tone = "on") => <Hop label="Internet" title="The internet" tone={tone} />;
	const exitIn = v.state === "running" && !!v.exitNode?.usable, blocked = exitBlocked(v);
	if (ts.shown && (exitIn || blocked)) {
		const name = exitName(v);
		const words = blocked ? `the guest, this page, the tailnet, exit node ${name}; the internet is blocked: ${exitLine(v)}` : `the guest, this page, the tailnet, exit node ${name}, the internet`;
		return (
			<div id="tb-net-path" role="img" aria-label={`Network path: ${words}`} data-exit={blocked ? "blocked" : "on"} className="flex min-w-0 items-center font-sans">
				{guest}<Link pulse={busy} />{page}<Link pulse={busy} />{tsHop}<Link pulse={busy && !blocked} />
				<Hop label={name} title={`Exit node ${name}: ${exitLine(v)}`} tone={blocked ? "warn" : "on"} />
				<Link tone={blocked ? "warn" : "on"} cut={blocked} pulse={busy && !blocked} />{internetHop(blocked ? "idle" : "on")}
			</div>
		);
	}
	const servers = cfg.wisp ?? DEFAULT_WISP_SERVERS;
	const wisp = servers.length === 1 ? hostOf(servers[0]!).replace(/:\d+$/, "") : `Wisp ×${servers.length}`;
	const wispTitle = `Wisp server${servers.length > 1 ? "s (the first to answer)" : ""}: ${servers.join(", ")}`;
	const words = `the guest, this page, Wisp server ${servers.length === 1 ? hostOf(servers[0]!) : `the fastest of ${servers.length}`}, the internet${ts.shown ? `; and from this page the tailnet through Tailscale, ${ts.short}` : ""}`;
	return (
		<div id="tb-net-path" role="img" aria-label={`Network path: ${words}`}
			className="grid min-w-0 grid-cols-[auto_minmax(12px,1fr)_auto_minmax(12px,1fr)_minmax(0,auto)_minmax(12px,1fr)_auto] items-center gap-y-1.5 font-sans">
			{guest}<Link pulse={busy} />{page}<Link pulse={busy} /><Hop label={wisp} title={wispTitle} /><Link pulse={busy} />{internetHop()}
			{ts.shown && (
				<>
					<span />
					<span />
					{/* The branch: down from the page, then right to the tailnet. */}
					<span aria-hidden="true" className="relative h-full min-h-4 self-stretch">
						<span className={`absolute top-[-6px] left-1/2 h-[calc(50%+6px)] w-1/2 rounded-bl-[4px] border-b border-l ${tsTone === "on" ? "border-ink/40" : tsTone === "pending" ? "border-dashed border-ink/30" : tsTone === "warn" ? "border-warn/70" : "border-err/60"}`} />
					</span>
					<Link tone={tsTone === "on" ? "on" : tsTone} cut={tsTone === "err"} />
					{tsHop}
				</>
			)}
		</div>
	);
}

type Mode = "wisp" | "off" | "tailscale";
const MODES: { id: Mode; label: string; title: string }[] = [
	{ id: "wisp", label: "Wisp tunnel", title: "The guest's connections go through a Wisp server" },
	{ id: "off", label: "Off", title: "No network device" },
	{ id: "tailscale", label: "Tailscale", title: "Wisp, and the guest joins your tailnet (its internet goes through an exit node only when you choose one)" },
];
/** This boot's mode (the config), and the one the options pick for the next boot. */
const bootMode = (): Mode => (!KW.config.net ? "off" : KW.config.tailscaleParam ? "tailscale" : "wisp");
const nextMode = (o: Options): Mode => (o.net === "off" ? "off" : o.tailscale === "on" ? "tailscale" : "wisp");
/** The Tailscale segment's dot, by the node's state. */
const DOT: Record<TailscaleKind, string> = { ok: "bg-ok", pending: "bg-muted", attention: "bg-warn", error: "bg-err", off: "bg-ink/30" };

/** Picks a mode for the next boot (the top of this file); Tailscale not set up opens its setup instead. */
function pickMode(m: Mode, o: Options, v: TailscaleView, pick: (it: MenuItem) => void): void {
	const ui = KW.ui!;
	if (m === "tailscale" && !KW.config.tailscaleParam && !v.saved) { pick({ label: "Set up Tailscale", run: openTailscaleSettings }); return; }
	if (m === "off") { ui.setOption("net", "off"); return; }
	if (o.net === "off") ui.setOption("net", o.wisp.trim() ? "custom" : "default");
	ui.setOption("tailscale", m === "tailscale" ? "on" : "off");
}

/** The mode row, the line under it and, with a change for the next boot, Reboot to apply. */
function ModeRow({ v, pick, focus }: { v: TailscaleView; pick: (it: MenuItem) => void; focus: boolean }) {
	const o = useStore((s) => s.options);
	const now = bootMode(), next = nextMode(o);
	const ts = tailscaleBar(v);
	const blocked = exitBlocked(v);
	const via = internet(v);
	return (
		<div className="flex min-w-0 flex-col gap-2 px-4 pt-2.5 pb-1">
			<div id="tb-net-mode" role="radiogroup" aria-label="Network mode" className="flex rounded-lg bg-ink/[0.07] p-0.5 font-sans">
				{MODES.map((m) => {
					const running = now === m.id, chosen = next === m.id;
					const pending = chosen && !running;
					const warn = m.id === "tailscale" && running && blocked;
					return (
						<button key={m.id} id={`tb-net-mode-${m.id}`} type="button" role="radio" aria-checked={chosen}
							data-current={running ? "" : undefined} data-pending={pending ? "" : undefined} data-autofocus={focus && chosen ? "" : undefined}
							title={`${m.title}${running ? " (this boot)" : pending ? " (when you reboot)" : ""}`}
							onClick={() => pickMode(m.id, o, v, pick)}
							className={`flex h-7 min-w-0 flex-1 items-center justify-center gap-1.5 rounded-md text-[12px] transition-colors focus-visible:outline-none pointer-coarse:h-9 ${running
								? `bg-ink/[0.14] font-medium ${warn ? "text-warn" : "text-fg"}`
								: pending ? "border border-dashed border-warn/70 text-fg hover:bg-ink/[0.07] focus-visible:bg-ink/[0.07]"
								: "text-muted hover:bg-ink/[0.07] hover:text-fg focus-visible:bg-ink/[0.07] focus-visible:text-fg"}`}>
							<span className="truncate">{m.label}</span>
							{m.id === "tailscale" && running && ts.shown && <span aria-hidden="true" className={`size-1.5 flex-none rounded-full ${DOT[ts.kind]}`} />}
							{running && next !== now && <span className="sr-only"> (this boot)</span>}
						</button>
					);
				})}
			</div>
			{PATH_SKETCH ? <PathSketch v={v} /> : (
				<p id="tb-net-via" className={`min-w-0 truncate font-sans text-[11.5px] select-text ${via?.warn ? "text-warn" : "text-muted"}`} title={via?.title}>
					{via ? via.text : "No network device this boot."}
				</p>
			)}
			{next !== now && (
				<div id="tb-net-pending" className="flex min-w-0 items-center gap-2 font-sans">
					<span role="status" className="min-w-0 flex-1 text-[11.5px] leading-snug text-warn">
						{next === "off" ? "No network" : next === "wisp" ? "Wisp tunnel" : "Tailscale"} applies when you reboot.
					</span>
					<button id="tb-net-reboot" type="button" className="btn btn-sm flex-none" onClick={() => pick({ label: "Reboot to apply", run: () => void KW.ui!.confirmReboot() })}>Reboot to apply</button>
				</div>
			)}
		</div>
	);
}

/** A current rate: a key dot in its series' colour, in or out, and the rate. */
function Rate({ label, arrow, color, value }: { label: string; arrow: string; color: string; value: number | null }) {
	return (
		<span className="flex min-w-0 items-baseline gap-1.5">
			<span aria-hidden="true" className="size-2 flex-none translate-y-[-1px] rounded-full" style={{ background: color }} />
			<span className="font-sans text-[11px] text-faint">{label}</span>
			<span className="text-[15px] leading-none text-fg tabular-nums"><span aria-hidden="true" className="text-muted">{arrow} </span>{value != null ? fmtRate(value) : "–"}</span>
		</span>
	);
}

/** A fact: its label and value (selectable, truncated with the whole value as its title). */
function Fact({ label, value, title, className = "text-fg" }: { label: string; value: string; title?: string; className?: string }) {
	return (
		<div className="contents">
			<dt className="py-0.5 font-sans text-[11px] whitespace-nowrap text-faint">{label}</dt>
			<dd className={`min-w-0 truncate py-0.5 text-[11.5px] select-text ${className}`} title={title ?? value}>{value}</dd>
		</div>
	);
}

/** The traffic: rates, sparkline, facts (the top of this file). */
function Traffic() {
	const st = useStats();
	const cfg = KW.config;
	const g = !st.waiting && !st.idle ? st.guest : null;
	const rx = g?.derived.rx ?? null, tx = g?.derived.tx ?? null;
	const devs = g ? g.raw.net.filter((n) => n.name !== "lo") : [];
	const tot = devs.reduce((s, x) => ({ rx: s.rx + x.rx, tx: s.tx + x.tx }), { rx: 0, tx: 0 });
	const routes = cfg.routes ? Object.keys(cfg.routes) : [];
	return (
		<div id="tb-net-traffic" className="flex flex-col gap-2.5 px-4 pt-2.5 pb-3">
			<div className="flex min-w-0 flex-wrap items-baseline gap-x-5 gap-y-1">
				<Rate label="In" arrow="↓" color={TONE.net} value={rx} />
				<Rate label="Out" arrow="↑" color={SECOND} value={tx} />
				{!g && <span className="ml-auto font-sans text-[11px] text-faint">{whyNot(st.idle)}</span>}
			</div>
			<Spark points={st.points} height={44} fmt={fmtRate} label="Network traffic" series={[
				{ get: (p) => p.rx, label: "in", color: TONE.net, area: true },
				{ get: (p) => p.tx, label: "out", color: SECOND },
			]} />
			<dl className="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-4">
				{devs.length > 0 && <Fact label={devs.length > 1 ? "Interfaces" : "Interface"} value={devs.map((d) => `${d.name} ${g?.raw.ifs[d.name] ?? ""}`.trim()).join(" · ")} />}
				{g && <Fact label="Since boot" value={`in ${fmtBytes(tot.rx)} · out ${fmtBytes(tot.tx)}`} />}
				{routes.length > 0 && (
					<Fact label="HTTP mirrors" value={`${routes[0]}${routes.length > 1 ? ` and ${routes.length - 1} more` : ""}, by the page's fetch()`}
						title={`Plain HTTP to these hosts is answered by the page from their CORS mirrors:\n${routes.map((h) => `${h} → ${cfg.routes![h]}`).join("\n")}`} />
				)}
			</dl>
		</div>
	);
}

export function NetworkPanel(props: PopoverProps) {
	const v = useStore((s) => s.tailscale);
	const st = useStats();
	const net = KW.config.net;
	const g = !st.waiting && !st.idle ? st.guest : null;
	const eth = g?.raw.ifs.eth0;
	// The mode row says the rest; the pill only what it cannot.
	const down = net && eth === "down";
	// The Tailscale section's primary action (Log in…, Enable and reboot…) takes a keyboard open's focus, else the mode.
	const tsAction = (v.state === "needs-login" && !!v.authURL) || v.state === "ask";
	return (
		<AppletPanel id="net" title="Network" icon={<NetIcon off={!net} size={16} />} state={down ? "Link down" : undefined} tone="warn" width={NET_W}
			monitor="status" settings="network" {...props}>
			{(pick) => (
				<>
					<ModeRow v={v} pick={pick} focus={!tsAction} />
					{net && <Traffic />}
					<Sep />
					<TailscaleSection pick={pick} />
				</>
			)}
		</AppletPanel>
	);
}
