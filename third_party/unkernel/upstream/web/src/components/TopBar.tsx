// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The top bar (#topbar), macOS's menu bar: a thin strip across the top of
// the page (style.css: --tb-h, over the top safe area), with no background
// over the wallpaper, nearly opaque while a maximized window is shown (wm.ts
// dockHides(): data-dark) and in compact mode. The workspace (#workspace, Workspace.tsx) starts below
// it (--tb-space). Left to right:
// - the current app, one control (what macOS's Apple menu has is in the
//   Control Center): its icon (AppIcon: its Dock tile's icon, wm.ts meta,
//   on its colours when it has them), then the focused window's app, its
//   descriptor's title (wm.ts meta: Terminal, or the terminal app a
//   Terminal window or a Wayland window stands for; Browser, Display,
//   Settings, System, another Wayland app's title) in semibold, then the
//   window's title in a quieter tone when it says more (appwindows.ts
//   windowDetail(); truncated); unkernel's mark and "Desktop" when no
//   window has the focus. It is a menu (#tb-app, #tb-app-menu): the
//   window's own items, as in its Dock tile's menu (winmenu.tsx
//   windowItems(): a Terminal window's New Tab, New Window and Close Tab,
//   then Minimize, Maximize or Restore Size, Tile Left, Tile Right, Close
//   Window). Until the boot is over this slot is the boot indicator
//   (BootIndicator.tsx: #tb-boot, the progress ring and the step);
// - on the right, macOS-style status items, the applets (applets/: each an
//   item in the bar and its own panel; Applet.tsx has what they share), then
//   the Control Center. Left to right: Errors with their count (#tb-errors,
//   key e) only while there are any; CPU (#tb-cpu, applets/Cpu.tsx), Memory
//   (#tb-mem, Memory.tsx), from sm up the data disk (#tb-disk, Disk.tsx, with
//   one): each its icon and a slim vertical bar filled to its share
//   (Applet.tsx Bars), amber from 85 % and red from 95 %, the figures in its
//   tooltip; the network and Tailscale (#tb-net, Network.tsx); from sm up
//   the guest's listening servers (#tb-ports, Ports.tsx: only while one
//   listens); from sm up the display (#tb-display, Display.tsx: the theme, the guest display, and
//   while guest GL's or Vulkan's renderer is loaded a bar of their share of
//   the page's time); sound and media (#tb-media, Media.tsx: the speaker, and
//   the microphone's or the camera's glyph with a dot while the guest uses
//   it, then also under sm); Bluetooth (#tb-bt, Bluetooth.tsx), the serial ports (#tb-serial,
//   Serial.tsx) and USB (#tb-usb, Usb.tsx); the transfers (#tb-transfers,
//   Transfers.tsx: only while one runs or finished lately). An applet's item may show
//   nothing (it has nothing to say). Its panel (#tb-<id>-panel: the header
//   with the state and the Monitor and Settings icon buttons, the applet's
//   content, its actions) opens as the Control Center's does (below). The resource items' figures are stats.ts's
//   light samples (useStats("lite"): every LITE_INTERVAL ms while the
//   machine runs and the page shows, every INTERVAL ms while a full user,
//   such as an open resource panel or the Overview, is mounted); before the
//   first one, and while the guest cannot be read or the machine does not
//   run, the bars are empty tracks.
//   Last, at the far right, the Control Center (#tb-status: two switches in
//   the state's colour, red on an error, dim once halted, green while
//   suspended, style.css; #tb-status-label is the state's name), which opens
//   its popover (ControlCenter.tsx, #tb-cc: the state and uptime, quick
//   settings, Settings…, System…, the log, the shortcuts, About, Suspend or
//   Resume and Reboot).
//   Every item (an applet's, the Control Center's) opens its popover the same
//   way: under the mouse it shows after HOVER_DELAY ms (so a sweep across the
//   bar opens nothing) and goes 300 ms after the mouse has left the items
//   and the popover; with one open, the mouse on another item switches to
//   that one's at once; a click (or a key) keeps it, a second click closes
//   it (and the mouse resting there does not open it again). One popover is
//   open at a time.
//   While the prefix is armed each control with a key shows it (which-key
//   style; looked up by command id, keys.ts keyFor()).
//   The right side sits on a soft glass plate over the wallpaper (style.css
//   .tb-right), so its icons read on any wallpaper; none while the bar is
//   solid.
// It always shows (a maximized window fills the workspace under it), but
// while the on-screen keyboard is up (style.css: kb). App.tsx renders it after the
// desktop (over the Resume card) and before the Display's page cover, which
// covers it on phones; the launcher, the dialogs and the toast
// are over the whole #app.
// A press on the bar never moves the keyboard focus (the terminal keeps it).
import { useEffect, useRef, useState, type ComponentType, type ReactNode } from "react";
import { windowDetail } from "../appwindows.ts";
import { toggleSection, useFocusedSection } from "../sysapps.ts";
import { keyFor, type CommandId } from "../keys.ts";
import { useStore } from "../store.ts";
import { windowItems } from "../winmenu.tsx";
import { dockHides, useWm, type WmWindow } from "../wm.ts";
import type { AppletItemProps } from "./applets/Applet.tsx";
import { BluetoothItem, BluetoothPanel } from "./applets/Bluetooth.tsx";
import { CpuItem, CpuPanel } from "./applets/Cpu.tsx";
import { DisplayItem, DisplayPanel } from "./applets/Display.tsx";
import { DiskItem, DiskPanel } from "./applets/Disk.tsx";
import { MediaItem, MediaPanel } from "./applets/Media.tsx";
import { MemoryItem, MemoryPanel } from "./applets/Memory.tsx";
import { NetworkItem, NetworkPanel } from "./applets/Network.tsx";
import { PortsItem, PortsPanel } from "./applets/Ports.tsx";
import { SerialItem, SerialPanel } from "./applets/Serial.tsx";
import { TransfersItem, TransfersPanel } from "./applets/Transfers.tsx";
import { UsbItem, UsbPanel } from "./applets/Usb.tsx";
import { BootSlot } from "./BootIndicator.tsx";
import { ControlCenter, type CcClose, type PopoverProps } from "./ControlCenter.tsx";
import { ControlIcon, ErrIcon, Mark, MetaIcon } from "./icons.tsx";
import { KeyHint, withKey } from "./KeyHint.tsx";
import { Menu, type MenuClose, type MenuEntry } from "./Menu.tsx";

/** A status icon (Errors): full strength, a soft plate when hovered or pressed; a press keeps the focus where it is. `cmd`: its command (its key shows while the prefix is armed). */
function BarButton({ id, title, label, cmd, on, tone, onClick, className = "", children }: {
	id?: string; title: string; label?: string; cmd?: CommandId; on?: boolean; tone?: string; onClick: () => void; className?: string; children: ReactNode;
}) {
	const hint = cmd && keyFor(cmd);
	return (
		<button id={id} type="button" title={withKey(title, hint)} aria-label={label ?? title} aria-pressed={on} data-tone={tone}
			className={`tb-btn ${className}`} onMouseDown={(e) => e.preventDefault()} onClick={onClick}>
			{children}{hint && <KeyHint k={hint} small />}
		</button>
	);
}

/**
 * A button with its menu (Menu.tsx, under the button). Esc, Tab or a pick
 * gives the focus back: to the button when the menu was opened from the
 * keyboard, else to where it was (the terminal). A press on the button while
 * its menu is open only closes it. `items` is read on each render while open.
 */
function BarMenu({ id, menuId, title, label, header, items, className = "", children }: {
	id: string; menuId: string; title?: string; label: string; header?: string; items: () => MenuEntry[];
	className?: string; children: ReactNode;
}) {
	const [open, setOpen] = useState<{ kb: boolean; at: DOMRect } | null>(null);
	const btn = useRef<HTMLButtonElement>(null);
	const prev = useRef<HTMLElement | null>(null);
	const onMe = useRef(false), swallow = useRef(0);
	useEffect(() => {
		if (!open) return;
		// The window's capture phase runs before the menu's listener on document: was the press on this button?
		const down = (e: PointerEvent) => { onMe.current = !!btn.current?.contains(e.target as Node); };
		addEventListener("pointerdown", down, true);
		return () => removeEventListener("pointerdown", down, true);
	}, [open]);
	const close = (how: MenuClose) => {
		const kb = open?.kb;
		setOpen(null);
		if (how === "away") {
			// Its press closed the menu: the click that follows must not open it again.
			if (onMe.current) swallow.current = performance.now();
			onMe.current = false;
			return;
		}
		const back = kb ? btn.current : prev.current;
		if (back?.isConnected && back !== document.body) back.focus({ preventScroll: true });
	};
	const show = (kb: boolean) => {
		prev.current = document.activeElement as HTMLElement | null;
		setOpen({ kb, at: btn.current!.getBoundingClientRect() });
	};
	return (
		<>
			<button ref={btn} id={id} type="button" title={title} aria-label={label} aria-haspopup="menu" aria-expanded={!!open}
				aria-controls={open ? menuId : undefined} className={`tb-btn ${className}`}
				onMouseDown={(e) => e.preventDefault()}
				onKeyDown={(e) => { if (e.key === "ArrowDown" && !open) { e.preventDefault(); show(true); } }}
				onClick={(e) => {
					// Only after a press that closed the menu (0: none; performance.now() is small on a fresh page).
					if (swallow.current && performance.now() - swallow.current < 1500) { swallow.current = 0; return; }
					if (open) close("key");
					else show(e.detail === 0);
				}}>
				{children}
			</button>
			{open && <Menu id={menuId} label={label} header={header} items={items()} anchor={open.at} onClose={close} />}
		</>
	);
}

/** The applets, left to right: each its id (its item is #tb-<id>, its panel #tb-<id>-panel), its item and its panel. */
const APPLETS: { id: string; Item: ComponentType<AppletItemProps>; Panel: ComponentType<PopoverProps> }[] = [
	{ id: "cpu", Item: CpuItem, Panel: CpuPanel },
	{ id: "mem", Item: MemoryItem, Panel: MemoryPanel },
	{ id: "disk", Item: DiskItem, Panel: DiskPanel },
	{ id: "net", Item: NetworkItem, Panel: NetworkPanel },
	{ id: "ports", Item: PortsItem, Panel: PortsPanel },
	{ id: "display", Item: DisplayItem, Panel: DisplayPanel },
	{ id: "media", Item: MediaItem, Panel: MediaPanel },
	{ id: "bt", Item: BluetoothItem, Panel: BluetoothPanel },
	{ id: "serial", Item: SerialItem, Panel: SerialPanel },
	{ id: "usb", Item: UsbItem, Panel: UsbPanel },
	{ id: "transfers", Item: TransfersItem, Panel: TransfersPanel },
];

/** How long the mouse rests on an item, with no popover open, before its popover opens (ms). */
const HOVER_DELAY = 130;
/** The Control Center's view; any other is an applet's id. */
const CC = "cc";
/** The popovers (ControlCenter.tsx BarPopover: the Control Center and the applets' panels) carry data-tb-pop. */
const POPS = "[data-tb-pop]";

/** The current app's icon: a 16 px rounded square in the app's colours with its icon in white (as unkernel's mark), or the bare icon. */
function AppIcon({ meta }: { meta: WmWindow["meta"] }) {
	if (!meta.colors) return <MetaIcon meta={meta} size={15} />;
	return (
		<span aria-hidden="true" className="flex size-4 flex-none items-center justify-center rounded-[4px] text-white"
			style={{ backgroundImage: `linear-gradient(135deg, ${meta.colors[0]}, ${meta.colors[1]})` }}>
			<MetaIcon meta={meta} size={11} />
		</span>
	);
}

/** The focused window's app, and its title when that says more. */
const appOf = (w: WmWindow): { name: string; detail: string } => ({ name: w.meta.title, detail: windowDetail(w) });

export function TopBar() {
	const label = useStore((s) => s.label);
	const suspended = useStore((s) => s.suspended);
	const errors = useStore((s) => s.errors.length);
	const section = useFocusedSection();
	const win = useWm((s) => s.windows.find((w) => w.id === s.focused));
	const dark = useWm(dockHides);

	const bar = useRef<HTMLElement>(null);
	/** In the bar, or in a menu or a popover (Menu.tsx and ControlCenter.tsx render them in <body>). */
	const inBar = (n: EventTarget | null): boolean => !!n && (!!bar.current?.contains(n as Node) || !!(n as Element).closest?.(`[role="menu"], ${POPS}`));

	// ---- the popovers (ControlCenter.tsx BarPopover): the Control Center (#tb-cc) and the applets' panels (#tb-<id>-panel) ----
	// One at a time. view: which (CC, or an applet's id); kb: opened from the keyboard (Esc goes back to its control);
	// pinned: opened by a click or a key, so it stays until closed. A hover (the mouse) on an item opens its popover
	// unpinned (hover() below): it goes when the mouse leaves the bar's popover controls and the popover; a click then pins it.
	const [pop, setPop] = useState<{ view: string; kb: boolean; pinned: boolean } | null>(null);
	const popOpen = !!pop;
	/** The control a popover opens from. */
	const fromId = (view: string) => (view === CC ? "tb-status" : `tb-${view}`);
	/** Where the focus was when it opened (not in the bar), for Esc after the user tabbed into a mouse-opened one. */
	const popPrev = useRef<HTMLElement | null>(null);
	useEffect(() => {
		if (!popOpen) return;
		const f = document.activeElement as HTMLElement | null;
		popPrev.current = f && !inBar(f) ? f : null;
	}, [popOpen]);
	const popNow = useRef(pop);
	popNow.current = pop;
	/** The item under the mouse (its view), and the one a click or a key just closed: hover does not open that again until the mouse leaves it. */
	const hovered = useRef<string | null>(null), shut = useRef<string | null>(null);
	const hoverTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
	const toggle = (view: string, kb: boolean) => {
		clearTimeout(hoverTimer.current);
		const c = popNow.current;
		if (c?.view === view && c.pinned) { shut.current = hovered.current; setPop(null); }
		else setPop({ view, kb, pinned: true });
	};
	/**
	 * The mouse on an item (`view`), or between them (null): with a popover open it switches to that item's at once,
	 * pinned as the one it replaces, as a menu bar does; with none, it opens unpinned after HOVER_DELAY ms still on
	 * the item (a sweep across the bar opens nothing).
	 */
	const hover = (view: string | null) => {
		if (view === hovered.current) return;
		hovered.current = view;
		clearTimeout(hoverTimer.current);
		if (view !== shut.current) shut.current = null;
		if (!view || view === shut.current) return;
		const open = () => setPop((c) => (c?.view === view ? c : { view, kb: false, pinned: !!c?.pinned }));
		if (popNow.current) open();
		else hoverTimer.current = setTimeout(open, HOVER_DELAY);
	};
	useEffect(() => () => clearTimeout(hoverTimer.current), []);
	/** The bar's popover item an event is on (the Control Center's, an applet's), or null. */
	const itemView = (t: EventTarget | null): string | null => {
		const el = (t as Element | null)?.closest?.("[data-applet], #tb-status");
		return !el ? null : el.id === "tb-status" ? CC : el.getAttribute("data-applet");
	};
	const hovering = !!pop && !pop.pinned;
	useEffect(() => {
		if (!hovering) return;
		// Away from the bar's popover controls and the popover for a moment (the gap between them is crossed in less): it goes.
		let t: ReturnType<typeof setTimeout> | undefined;
		const move = (e: PointerEvent) => {
			const over = !!(e.target as Element | null)?.closest?.(`[data-pop], ${POPS}`);
			if (over) { clearTimeout(t); t = undefined; }
			else t ??= setTimeout(() => setPop((c) => (c && !c.pinned ? null : c)), 300);
		};
		document.addEventListener("pointermove", move, true);
		return () => { clearTimeout(t); document.removeEventListener("pointermove", move, true); };
	}, [hovering]);
	// An applet's item that goes while its panel is open (the data disk or a device API gone): the panel goes too.
	const view = pop?.view;
	useEffect(() => {
		if (!view || view === CC || !bar.current) return;
		const id = fromId(view);
		const check = () => { if (!document.getElementById(id)) setPop((c) => (c?.view === view ? null : c)); };
		check();
		const mo = new MutationObserver(check);
		mo.observe(bar.current, { childList: true, subtree: true });
		return () => mo.disconnect();
	}, [view]);
	const closePop = (how: CcClose) => {
		const from = pop;
		shut.current = hovered.current;
		setPop(null);
		if (how !== "key" || !from) return;
		// Esc: back to the control it opened from after a keyboard open, else (the user tabbed into it) to where the focus was.
		const inPop = !!document.activeElement?.closest?.(POPS);
		const back = from.kb ? document.getElementById(fromId(from.view)) : inPop ? popPrev.current : null;
		if (back?.isConnected && back !== document.body) back.focus({ preventScroll: true });
	};
	/** The bar's controls that open a popover: a press on one does not close the open one (its click toggles or switches). */
	const onPopControl = (t: EventTarget | null) => !!(t as Element | null)?.closest?.("[data-pop]");
	const ccOn = pop?.view === CC;
	const applet = pop && !ccOn ? APPLETS.find((a) => a.id === pop.view) : undefined;

	// ---- menus ----
	/** The focused window's menu: its own items (winmenu.tsx, as on its Dock tile). */
	const appItems = (w: WmWindow) => (): MenuEntry[] => windowItems(w.id) ?? [];

	const app = win && appOf(win);

	return (
		<header id="topbar" ref={bar} data-dark={dark || undefined} aria-label="Menu bar">
			<nav aria-label="Menus" className="tb-left">
				<BootSlot>
					{win && app ? (
						<BarMenu id="tb-app" menuId="tb-app-menu" title={app.detail ? `${app.name}: ${app.detail}` : app.name} label={app.name} header={app.name}
							items={appItems(win)} className="tb-app">
							<AppIcon meta={win.meta} />
							<span className="truncate font-semibold">{app.name}</span>
							{app.detail && <span className="tb-detail truncate">{app.detail}</span>}
						</BarMenu>
					) : <span className="tb-app tb-btn pointer-events-none font-semibold"><Mark size={16} /><span className="truncate">Desktop</span></span>}
				</BootSlot>
			</nav>
			<div role="group" aria-label="Status" className="tb-right"
				onPointerOver={(e) => { if (e.pointerType === "mouse") hover(itemView(e.target)); }}
				onPointerLeave={(e) => { if (e.pointerType === "mouse") hover(null); }}>
				{(errors > 0 || section === "errors") && (
					<BarButton id="tb-errors" title="Errors" cmd="errors" label={`Errors: ${errors}`} on={section === "errors"} className="text-err!" onClick={() => toggleSection("errors")}>
						<ErrIcon size={16} />{errors > 0 && <span className="font-mono text-[12px]">{errors}</span>}
					</BarButton>
				)}
				{APPLETS.map(({ id, Item }) => <Item key={id} open={pop?.view === id} onToggle={(kb) => toggle(id, kb)} />)}
				<button id="tb-status" type="button" title={ccOn ? undefined : `Control Center: ${label}`}
					aria-label={`Control Center: ${label}`} aria-haspopup="dialog" aria-expanded={ccOn} aria-controls={ccOn ? "tb-cc" : undefined}
					data-pop="" className={`tb-btn ${suspended ? "text-ok!" : ""}`}
					onMouseDown={(e) => e.preventDefault()}
					onKeyDown={(e) => { if (e.key === "ArrowDown" && !(ccOn && pop?.pinned)) { e.preventDefault(); toggle(CC, true); } }}
					onClick={(e) => toggle(CC, e.detail === 0)}>
					<ControlIcon size={16} /><span id="tb-status-label" className="sr-only">{label}</span>
				</button>
			</div>
			{ccOn && <ControlCenter anchorId="tb-status" kb={pop.kb} inside={onPopControl} onClose={closePop} />}
			{applet && pop && <applet.Panel key={applet.id} anchorId={`tb-${applet.id}`} kb={pop.kb} inside={onPopControl} onClose={closePop} />}
		</header>
	);
}
