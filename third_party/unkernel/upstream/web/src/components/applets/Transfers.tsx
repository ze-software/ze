// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The Transfers applet (#tb-transfers, its panel #tb-transfers-panel): what
// moves between the host and the guest, in one place: the transfers
// (transfers.ts: uploads, an install's downloads, saves to the host), the
// installs (installer.ts installs$) and the clipboard.
// - The item: two arrows. While a transfer or an install runs, a bar of the
//   overall share (the mean of each one's share known: the transfers not
//   part of an install, by bytes, and the installs' bars; an empty track
//   while none is known) and the count with more than one; shown on phones
//   too. For NEWS_MS after one finishes, until the panel was open, a quiet
//   tick, or red with a mark after a failure, also on phones. Then, while
//   something finished in the last KEEP_MS, the icon alone from sm up;
//   otherwise (and with nothing ever moved) no item at all: the clipboard's
//   actions are reachable from the panel only while it shows.
// - The panel, top to bottom: the header (the pill: N active, N recent or
//   Idle; no Monitor or Settings, none covers this); Now: the active
//   transfers (#tb-transfers-t-<id>: the name, the direction, the bytes and
//   the rate, a bar, where it goes, Cancel (#tb-transfers-cancel-<id>) only
//   for an install's download while the install can be cancelled: it
//   cancels the install), then the installs running or failed
//   (#tb-transfers-install-<app>, Show: its installer window); Recent: the
//   finished ones, newest first (where it went as selectable text with a
//   copy button, #tb-transfers-copypath-<id>; a failure's error in red);
//   Clipboard (ClipboardSection below); the footer: Clear
//   (#tb-transfers-clear: the finished ones) and Send files…
//   (#tb-transfers-send: the browser's file picker, opened from the click,
//   then drop.ts uploadFiles() into ~/Downloads, as a drop on the page).
// - The clipboard: whether wland's bridge joins the guest's Wayland
//   clipboard to the page's now (no Wayland app yet, the relay without the
//   bridge, not known yet, bridged); what the guest's clipboard holds, read
//   from the guest while the panel is open and again on each selection
//   change (transfers.ts guestClip$): an app's text as a one-line preview
//   (#tb-transfers-clip, at most PREVIEW characters), files, other data,
//   or what was pasted from the host (not shown: the host's content); and
//   two actions: Copy to the host (#tb-transfers-copy: the guest's text onto
//   the host's clipboard, from the click) while it holds an app's text, and
//   Paste into the terminal… (#tb-transfers-paste: the key bar's Paste,
//   ui.ts, which reads the host's clipboard from the click). The text is
//   kept in the panel only while it is open, never in an id, a title or the
//   transfers.
// File names and guest paths are text nodes.
import { useEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { fmtBytes, fmtPct, fmtRate, plural } from "../../format.ts";
import { uploadFiles } from "../../drop.ts";
import { cancelInstall, showInstaller, useInstalls, type Install } from "../../installer.ts";
import { KW } from "../../kw.ts";
import { isHeld, isRunning, useStore } from "../../store.ts";
import { clearTransfers, markSeen, useGuestClipSeq, useTransfers, type Transfer } from "../../transfers.ts";
import { getCurrent } from "../../wayland/state.ts";
import { useTick } from "../../hooks.ts";
import type { PopoverProps } from "../ControlCenter.tsx";
import { ProgressBar } from "../Installer.tsx";
import type { MenuItem } from "../Menu.tsx";
import { CheckIcon, CopyIcon, TransferIcon } from "../icons.tsx";
import { AppletButton, AppletPanel, AppletSection, Bars, ICON, type AppletItemProps, type AppletTone } from "./Applet.tsx";
import { Count, Empty, RowButton, RowIcon, idPart, type DeviceTone } from "./Devices.tsx";

const ID = "transfers";
/** How long a finish is news for the bar (until the panel was open). */
const NEWS_MS = 2 * 60_000;
/** How long the item stays (from sm up) after the last finish. */
const KEEP_MS = 30 * 60_000;
/** The clipboard preview's length, characters. */
const PREVIEW = 60;

const DOT: Record<DeviceTone, string> = { ok: "bg-ok", idle: "bg-ink/30", warn: "bg-warn", err: "bg-err" };

/** Which way it goes, in words. */
const WAY: Record<Transfer["kind"], string> = { upload: "Into the guest", download: "Fetched into the guest", save: "Saved to the host" };

/** A transfer's share done, or null when its total is not known. */
const share = (t: Transfer): number | null => (t.total ? Math.min(1, t.done / t.total) : null);

/** What the bar and the pill show. */
function useSummary() {
	const { list, seen } = useTransfers();
	const installs = useInstalls();
	const insts = Object.values(installs).filter((i): i is Install => !!i);
	const running = insts.filter((i) => i.state === "running");
	const active = list.filter((t) => t.state === "active");
	const finished = list.filter((t) => t.state !== "active");
	useTick(10_000, finished.length > 0);
	const now = Date.now();
	const news = finished.filter((t) => t.finished! > seen && now - t.finished! < NEWS_MS);
	const kept = finished.some((t) => now - t.finished! < KEEP_MS);
	// An install's downloads are in its bar already.
	const own = active.filter((t) => !t.app);
	const shares = [...own.map(share), ...running.map((i) => i.progress)].filter((v): v is number => v != null);
	const overall = shares.length ? shares.reduce((a, b) => a + b, 0) / shares.length : null;
	return { list, active, finished, insts, running, news, kept, overall, busy: own.length + running.length };
}

/** A transfer in one line (the item's tooltip). */
function line(t: Transfer): string {
	const s = share(t);
	return `${t.kind === "save" ? "Saving" : t.kind === "download" ? "Fetching" : "Copying"} ${t.name}${s != null ? `: ${fmtPct(s)}` : t.done ? `: ${fmtBytes(t.done)}` : ""}`;
}

export function TransfersItem(props: AppletItemProps) {
	const s = useSummary();
	const busy = s.busy > 0 || s.active.length > 0;
	if (!busy && !s.news.length && !s.kept && !props.open) return null;
	const failed = !busy && s.news.some((t) => t.state === "failed");
	const title = busy
		? ["Transfers", ...s.active.filter((t) => !t.app).map(line), ...s.running.map((i) => `Installing ${i.title}${i.progress != null ? `: ${fmtPct(i.progress)}` : ""}`)].join("\n")
		: s.news.length ? `Transfers: ${failed ? "one failed" : "done"}` : `Transfers: ${plural(s.finished.length, "recent one")}`;
	return (
		<AppletButton id={ID} title={title} tone={failed ? "err" : undefined} wide={!busy && !s.news.length && !props.open} meter={busy} {...props}>
			<TransferIcon size={ICON} />
			{busy && <Bars values={[s.overall]} />}
			{busy && s.busy > 1 && <Count n={s.busy} />}
			{!busy && s.news.length > 0 && (failed
				? <span aria-hidden="true" className="-ml-0.5 font-sans text-[12px] leading-none font-semibold">!</span>
				: <CheckIcon size={11} className="-ml-0.5 opacity-70" />)}
		</AppletButton>
	);
}

/** Copy `text` (a path) to the host's clipboard, from a click; a toast says how it went. */
function copyText(text: string, what: string): void {
	const ui = KW.ui!;
	if (!navigator.clipboard?.writeText || !isSecureContext) { ui.toast("The clipboard is not available here: select the text and copy it"); return; }
	navigator.clipboard.writeText(text).then(() => ui.toast(`${what} copied`), () => ui.toast("Not copied: the browser refused"));
}

/** A row's card: the dot, the name, the figures on the right, then the rest. */
function Card({ id, tone, name, figures, children }: { id: string; tone: DeviceTone; name: string; figures?: string; children?: ReactNode }) {
	return (
		<li id={id} className="flex flex-col gap-1.5 rounded-lg bg-ink/[0.05] px-3 py-2.5 font-sans">
			<div className="flex min-w-0 items-center gap-2">
				<span aria-hidden="true" className={`size-2 flex-none rounded-full ${DOT[tone]}`} />
				<span className="min-w-0 flex-1 truncate text-[12.5px] text-fg" title={name}>{name}</span>
				{figures && <span className="flex-none text-[11.5px] text-muted tabular-nums">{figures}</span>}
			</div>
			{children}
		</li>
	);
}

/** The figures on a transfer's right: share and rate while active, the size once done. */
function figures(t: Transfer): string {
	if (t.state === "active") {
		const s = share(t);
		return [s != null ? fmtPct(s) : t.done ? fmtBytes(t.done) : "", t.rate ? fmtRate(t.rate) : ""].filter(Boolean).join(" · ");
	}
	return t.state === "failed" ? "Failed" : t.state === "cancelled" ? "Cancelled" : t.done ? fmtBytes(t.done) : "";
}

function TransferRow({ t, installs }: { t: Transfer; installs: Record<string, Install | undefined> }) {
	const inst = t.app ? installs[t.app] : undefined;
	const tone: DeviceTone = t.state === "active" ? "idle" : t.state === "failed" ? "err" : t.state === "cancelled" ? "idle" : t.error ? "warn" : "ok";
	const canCancel = t.state === "active" && !!t.cancel && (!t.app || (inst?.state === "running" && inst.cancelable));
	const where = t.path ?? (t.kind === "upload" ? "~/Downloads" : undefined);
	const way = `${WAY[t.kind]}${inst ? `, for ${inst.title}` : ""}`;
	return (
		<Card id={`tb-${ID}-t-${t.id}`} tone={tone} name={t.name} figures={figures(t)}>
			{t.state === "active" && <ProgressBar value={share(t)} label={`${t.name}: ${WAY[t.kind].toLowerCase()}`} />}
			<div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 pl-4">
				<span className="min-w-0 flex-1 basis-40 text-[11.5px] leading-snug text-faint">
					{way}{where && <>{t.kind === "save" ? ", from " : t.state === "active" ? ", to " : ": "}<code className="font-mono break-all text-muted select-text">{where}</code></>}
				</span>
				<span className="-my-1 -mr-1.5 ml-auto flex flex-none items-center gap-0.5">
					{where && t.state === "done" && (
						<RowIcon id={`tb-${ID}-copypath-${t.id}`} label="Copy the path" title="Copy the guest path" onClick={() => copyText(where, "Path")}><CopyIcon size={14} /></RowIcon>
					)}
					{canCancel && (
						<RowButton id={`tb-${ID}-cancel-${t.id}`} title={t.app ? `Cancel the install this download is part of${inst ? ` (${inst.title})` : ""}` : "Stop it"}
							onClick={() => t.cancel?.()}>Cancel</RowButton>
					)}
				</span>
			</div>
			{t.error && <p className={`pl-4 text-[11.5px] leading-snug break-words ${t.state === "failed" ? "text-err" : "text-warn"}`}>{t.error}</p>}
		</Card>
	);
}

function InstallRow({ inst, pick }: { inst: Install; pick: (it: MenuItem) => void }) {
	const failed = inst.state === "failed";
	const id = `tb-${ID}-install-${idPart(inst.id)}`;
	return (
		<Card id={id} tone={failed ? "err" : "idle"} name={`Installing ${inst.title}`} figures={failed ? "Failed" : inst.progress != null ? fmtPct(inst.progress) : undefined}>
			{!failed && <ProgressBar value={inst.progress} label={`Installing ${inst.title}`} />}
			<div className="flex min-w-0 items-center gap-x-2 pl-4">
				<span className={`min-w-0 flex-1 truncate text-[11.5px] ${failed ? "text-err" : "text-faint"}`}>{inst.step}</span>
				<span className="-my-1 -mr-1.5 flex flex-none items-center gap-0.5">
					{!failed && inst.cancelable && <RowButton id={`${id}-cancel`} title="Cancel the install" onClick={() => cancelInstall(inst.id)}>Cancel</RowButton>}
					<RowButton id={`${id}-show`} title="Show the installer's window" onClick={() => pick({ label: "Installer", run: () => void showInstaller(inst.id) })}>Show</RowButton>
				</span>
			</div>
		</Card>
	);
}

const List = ({ id, label, children }: { id: string; label: string; children: ReactNode }) => (
	<ul id={id} aria-label={label} className="flex flex-col gap-1.5">{children}</ul>
);

type Bridge = "none" | "closed" | "unknown" | "no" | "yes";
type Holds = "empty" | "text" | "files" | "page" | "other";

/** The bridge's state and what the guest's clipboard holds (read while mounted; see the top). */
function useGuestClip(): { bridge: Bridge; holds: Holds; preview: string | null; text: RefObject<string | null> } {
	const seq = useGuestClipSeq();
	const attached = useStore((s) => s.wayland.attached);
	const engine = attached ? getCurrent()?.engine : undefined;
	const b = engine?.selectionBridged();
	const bridge: Bridge = !getCurrent() ? "none" : !attached ? "closed" : b == null ? "unknown" : b ? "yes" : "no";
	const sel = bridge === "yes" ? engine!.selection() : null;
	const holds: Holds = !sel || !sel.mimes.length ? "empty" : sel.conn === 0 ? "page" : sel.mimes.includes("text/uri-list") ? "files" : "text";
	const [preview, setPreview] = useState<{ text: string | null; none: boolean } | null>(null);
	const text = useRef<string | null>(null);
	useEffect(() => {
		text.current = null;
		if (!engine || holds !== "text") { setPreview(null); return; }
		let live = true;
		void (async () => {
			const W = await import("wland/client");
			const t = await W.readSelectionText(engine, { maxBytes: 1 << 20, timeout: 3000 }).catch(() => null);
			if (!live) return;
			text.current = t || null;
			const one = (t ?? "").replace(/\s+/g, " ").trim(), cps = [...one];
			setPreview({ text: t ? (cps.length > PREVIEW ? `${cps.slice(0, PREVIEW).join("")}…` : one || "(blank)") : null, none: !t });
		})();
		return () => { live = false; text.current = null; };
	}, [engine, holds, seq]);
	return { bridge, holds: holds === "text" && preview?.none ? "other" : holds, preview: holds === "text" ? preview?.text ?? null : null, text };
}

const BRIDGE: Record<Bridge, string> = {
	none: "Not bridged: it starts with the first Wayland app",
	closed: "Not bridged: no Wayland app runs now",
	unknown: "Bridge: not known yet",
	no: "Not bridged: this relay (wlandr 0.1.0) has no clipboard bridge",
	yes: "Bridged: plain text both ways, around a key or click in a Wayland window",
};

function ClipboardSection({ pick, running }: { pick: (it: MenuItem) => void; running: boolean }) {
	const c = useGuestClip();
	const holds = c.holds === "text" ? null
		: c.holds === "files" ? "Files copied in an app (their toast saves them to the host)"
		: c.holds === "page" ? "What was pasted in from the host"
		: c.holds === "other" ? "Something other than text (an image, data)"
		: c.bridge === "yes" ? "Nothing" : null;
	const canWrite = !!navigator.clipboard?.writeText && isSecureContext;
	return (
		<AppletSection title="Clipboard">
			<p id={`tb-${ID}-bridge`} className="font-sans text-[11.5px] leading-snug text-muted">{BRIDGE[c.bridge]}</p>
			{c.bridge === "yes" && (
				<div className="min-w-0 font-sans">
					<div className="text-[11px] text-faint">The guest's clipboard</div>
					{c.holds === "text"
						? <p id={`tb-${ID}-clip`} className="truncate font-mono text-[12px] text-fg select-text">{c.preview ?? "…"}</p>
						: <p id={`tb-${ID}-clip`} className="truncate text-[12px] text-muted">{holds}</p>}
				</div>
			)}
			<div className="flex flex-wrap items-center gap-1.5">
				{c.bridge === "yes" && c.holds === "text" && (
					<button id={`tb-${ID}-copy`} type="button" className="btn btn-sm pointer-coarse:h-9" disabled={!c.preview || !canWrite}
						title={canWrite ? "Put the guest's clipboard text on the host's clipboard" : "The clipboard is not available here"}
						onClick={() => { const t = c.text.current; if (t) pick({ label: "Copy", run: () => copyText(t, "The guest's clipboard") }); }}>Copy to the host</button>
				)}
				<button id={`tb-${ID}-paste`} type="button" className="btn btn-sm pointer-coarse:h-9" disabled={!running}
					title="Paste the host's clipboard into the current terminal (the key bar's Paste); in a Wayland window, paste with its own keys"
					onClick={() => pick({ label: "Paste", run: () => KW.ui!.pressKey("paste") })}>Paste into the terminal…</button>
			</div>
		</AppletSection>
	);
}

/** The browser's file picker, from the click; the files go into ~/Downloads (drop.ts uploadFiles()). */
function sendFiles(): void {
	const input = document.createElement("input");
	input.type = "file";
	input.multiple = true;
	input.hidden = true;
	const done = () => input.remove();
	input.addEventListener("cancel", done, { once: true });
	input.addEventListener("change", () => {
		const files = [...(input.files ?? [])];
		done();
		if (!files.length) return;
		void uploadFiles(files).then((paths) => {
			if (!paths.length) return;
			KW.ui!.toast(`${paths.length === 1 ? paths[0]!.split("/").pop() : `${paths.length} files`} copied to ~/Downloads`);
		});
	}, { once: true });
	document.body.append(input);
	input.click();
}

export function TransfersPanel(props: PopoverProps) {
	const s = useSummary();
	const running = useStore((st) => isRunning(st) && !isHeld(st));
	const installs = useInstalls();
	// What finished until it closes is not news.
	useEffect(() => { markSeen(); return markSeen; }, []);
	useEffect(() => { if (s.news.length) markSeen(); }, [s.news.length]);
	const n = s.active.length + s.running.length;
	const state: { state: string; tone: AppletTone } = n ? { state: `${n} active`, tone: "pending" }
		: s.finished.length ? { state: `${s.finished.length} recent`, tone: "off" } : { state: "Idle", tone: "off" };
	const now = s.active.length > 0 || s.insts.length > 0;
	return (
		<AppletPanel id={ID} title="Transfers" icon={<TransferIcon size={16} />} {...state} width={360} {...props}
			actions={() => (
				<>
					<button id={`tb-${ID}-clear`} type="button" className="btn btn-sm my-1 pointer-coarse:h-9" disabled={!s.finished.length}
						title="Forget the finished transfers" onClick={() => clearTransfers()}>Clear</button>
					<button id={`tb-${ID}-send`} type="button" data-autofocus="" className="btn btn-sm btn-primary my-1 pointer-coarse:h-9" disabled={!running}
						title={running ? "Pick files of the host to copy into the guest's ~/Downloads" : "Once the system runs"} onClick={sendFiles}>Send files…</button>
				</>
			)}>
			{(pick) => (
				<div className="flex max-h-[min(60dvh,30rem)] flex-col overflow-y-auto">
					{now && (
						<AppletSection title="Now">
							<List id={`tb-${ID}-now`} label="Active transfers">
								{s.active.map((t) => <TransferRow key={t.id} t={t} installs={installs} />)}
								{s.insts.map((i) => <InstallRow key={i.id} inst={i} pick={pick} />)}
							</List>
						</AppletSection>
					)}
					{s.finished.length > 0 && (
						<AppletSection title="Recent" aside={plural(s.finished.length, "transfer")}>
							<List id={`tb-${ID}-recent`} label="Recent transfers">
								{s.finished.map((t) => <TransferRow key={t.id} t={t} installs={installs} />)}
							</List>
						</AppletSection>
					)}
					{!now && !s.finished.length && (
						<Empty id={`tb-${ID}-empty`}>Nothing has moved between the host and the guest yet. Drop files on an app or a terminal, or send them from here.</Empty>
					)}
					<div role="separator" className="border-t border-ink/10" />
					<ClipboardSection pick={pick} running={running} />
				</div>
			)}
		</AppletPanel>
	);
}
