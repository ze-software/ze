// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// What the top bar's applets share (TopBar.tsx; one file per applet in this
// directory). An applet is a status item in the bar (AppletButton: its icon,
// and what it shows at a glance) and the panel a click on it opens
// (AppletPanel, on ControlCenter.tsx's BarPopover: placement, Esc, a press
// elsewhere, the keys; a sheet under sm). Each applet module exports
// `<Name>Item({ open, onToggle })` and `<Name>Panel(props: PopoverProps)`;
// the bar keeps which one is open (one at a time).
// - The item's id is `tb-<id>`, its panel's `tb-<id>-panel`.
// - The panel, top to bottom: the header (the icon, the name, the state as
//   a pill in its tone, then two icon buttons: Monitor, `#tb-<id>-monitor`,
//   System on `monitor`'s section, with System's icon, or the kernel log's
//   icon and "Kernel log" when that section is the log; Settings,
//   `#tb-<id>-settings`, Settings on `settings`' section, with its icon;
//   either left out when the applet has none), the applet's own content,
//   then a footer with the applet's own actions (text buttons), only when it
//   has some.
// - The content's pieces, for a common look: AppletSection (a padded block
//   with an optional small heading), AppletFacts (a label/value grid),
//   AppletNote (a quiet line in place of what cannot be shown yet).
import type { ReactNode } from "react";
import type { Tab } from "../../store.ts";
import { openSection } from "../../sysapps.ts";
import { BarPopover, Sep, type PopoverProps } from "../ControlCenter.tsx";
import { ActivityIcon, LogIcon, SysIcon } from "../icons.tsx";
import type { MenuItem } from "../Menu.tsx";

/** What the bar passes to an applet's item. */
export interface AppletItemProps {
	/** Its panel is open. */
	open: boolean;
	/** A click (kb: from the keyboard, so the panel takes the focus) opens or closes its panel. */
	onToggle: (kb: boolean) => void;
}

/** A state's tone: the pill's colour, and the bar item's (warn and err only). */
export type AppletTone = "ok" | "pending" | "warn" | "err" | "off";

const PILL: Record<AppletTone, string> = {
	ok: "text-ok border-ok/40", pending: "text-muted border-ink/15", warn: "text-warn border-warn/45", err: "text-err border-err/45", off: "text-faint border-ink/12",
};

/** A share's tone: amber from 85 %, red from 95 %. */
export const shareTone = (v: number | null | undefined): AppletTone | undefined => (v == null ? undefined : v >= 0.95 ? "err" : v >= 0.85 ? "warn" : undefined);

/** The bar items' icon size, px. */
export const ICON = 16;

/**
 * An applet's item in the bar (`#tb-<id>`): full strength over the bar's
 * glass (style.css .tb-right), a soft plate when hovered or open; a press
 * keeps the focus where it is. `wide`: only from sm up; `off`: dim (the
 * thing is off, unavailable or has nothing); `meter`: an icon with Bars.
 */
export function AppletButton({ id, title, tone, wide, off, meter, open, onToggle, className = "", children }: AppletItemProps & {
	id: string; title: string; tone?: AppletTone; wide?: boolean; off?: boolean; meter?: boolean; className?: string; children: ReactNode;
}) {
	return (
		<button id={`tb-${id}`} type="button" title={open ? undefined : title} aria-label={title} aria-haspopup="dialog" aria-expanded={open}
			aria-controls={open ? `tb-${id}-panel` : undefined} data-pop="" data-applet={id} data-tone={tone === "warn" || tone === "err" ? tone : undefined}
			className={`tb-btn ${meter ? "tb-meter" : ""} ${wide ? "tb-wide" : ""} ${off ? "tb-off" : ""} ${className}`}
			onMouseDown={(e) => e.preventDefault()}
			onKeyDown={(e) => { if (e.key === "ArrowDown" && !open) { e.preventDefault(); onToggle(true); } }}
			onClick={(e) => onToggle(e.detail === 0)}>
			{children}
		</button>
	);
}

/** The meters' height and width, in px (style.css .tb-meter sizes the rest). */
const BAR_H = 13, BAR_W = 4;

/**
 * A meter: slim vertical bars (one, or two side by side) on faint tracks,
 * filled from the bottom in the button's colour; a null value leaves its
 * track empty.
 */
export function Bars({ values }: { values: (number | null)[] }) {
	const w = values.length > 1 ? 2.5 : BAR_W, gap = 1;
	const width = values.length * w + (values.length - 1) * gap;
	return (
		<svg width={width} height={BAR_H} viewBox={`0 0 ${width} ${BAR_H}`} aria-hidden="true" className="tb-bars">
			{values.map((v, i) => {
				const x = i * (w + gap), h = v == null || v <= 0 ? 0 : Math.max(1.5, Math.min(1, v) * BAR_H);
				return (
					<g key={i}>
						<rect x={x} y="0" width={w} height={BAR_H} rx="1" className="tb-track" />
						{h > 0 && <rect x={x} y={BAR_H - h} width={w} height={h} rx="1" fill="currentColor" />}
					</g>
				);
			})}
		</svg>
	);
}

/** A header's icon button (Monitor, Settings): its word is the tooltip and the label; touch-sized on coarse pointers. */
function HeadButton({ id, label, icon, onPick, run }: { id: string; label: string; icon: ReactNode; run: () => void; onPick: (it: MenuItem) => void }) {
	return (
		<button id={id} type="button" title={label} aria-label={label} onClick={() => onPick({ id, label, run })}
			className="flex size-7 flex-none items-center justify-center rounded-lg text-muted transition-colors hover:bg-ink/10 hover:text-fg focus-visible:bg-ink/10 focus-visible:text-fg focus-visible:outline-none pointer-coarse:size-9">
			<span aria-hidden="true" className="flex">{icon}</span>
		</button>
	);
}

/** A block of a panel's content, with an optional small heading (and something on its right). */
export function AppletSection({ title, aside, className = "", children }: { title?: ReactNode; aside?: ReactNode; className?: string; children: ReactNode }) {
	return (
		<section className={`flex min-w-0 flex-col gap-2 px-4 py-2.5 ${className}`}>
			{(title || aside) && (
				<header className="flex min-w-0 items-baseline gap-2 font-sans text-[11px] text-faint">
					{title && <h3 className="flex-none font-medium tracking-wide text-muted uppercase">{title}</h3>}
					{aside && <span className="ml-auto min-w-0 truncate text-right tabular-nums">{aside}</span>}
				</header>
			)}
			{children}
		</section>
	);
}

/** Facts as a grid of label and value, two to a row; falsy entries are left out. */
export function AppletFacts({ items, cols = 2 }: { items: Array<[ReactNode, ReactNode] | false | null | undefined | 0 | ""> ; cols?: 1 | 2 }) {
	const list = items.filter((x): x is [ReactNode, ReactNode] => !!x);
	if (!list.length) return null;
	return (
		<dl className={`grid gap-x-4 gap-y-2 ${cols === 2 ? "grid-cols-2" : "grid-cols-1"}`}>
			{list.map(([k, v], i) => (
				<div key={i} className="min-w-0">
					<dt className="truncate font-sans text-[11px] text-faint">{k}</dt>
					<dd className="truncate text-[12px] text-fg tabular-nums">{v}</dd>
				</div>
			))}
		</dl>
	);
}

/** A quiet line in place of what is not there yet (or at all), `height` px tall when given (a chart's). */
export const AppletNote = ({ children, height }: { children: ReactNode; height?: number }) => (
	<div className="grid place-items-center rounded-md border border-dashed border-ink/12 px-2 py-2 text-center font-sans text-[11.5px] text-faint" style={height ? { minHeight: height } : undefined}>{children}</div>
);

/**
 * An applet's panel (`#tb-<id>-panel`): the header, `children` (which get
 * pick(): it closes the panel and runs the item), the footer.
 */
export function AppletPanel({ id, title, icon, state, tone = "off", width = 340, monitor, settings, actions, children, ...props }: PopoverProps & {
	id: string; title: string; icon: ReactNode;
	/** The state, as the pill says it (a word or two). */
	state?: string; tone?: AppletTone; width?: number;
	/** System's section the Monitor button opens (the Overview is "status"; "log": the kernel log, so named). */
	monitor?: Tab;
	/** Settings' section the Settings button opens. */
	settings?: Tab;
	/** The footer: the applet's own action buttons (text), on the right; no footer without them. */
	actions?: (pick: (it: MenuItem) => void) => ReactNode;
	children: ReactNode | ((pick: (it: MenuItem) => void) => ReactNode);
}) {
	return (
		<BarPopover id={`tb-${id}-panel`} label={title} width={width} {...props}>
			{(pick) => (
				<>
					<div className="flex min-w-0 items-center gap-2.5 px-4 pt-2 pb-2.5 font-sans">
						<span aria-hidden="true" className="flex size-7 flex-none items-center justify-center rounded-lg bg-ink/[0.08] text-fg">{icon}</span>
						<span className="min-w-0 flex-1 truncate text-[13px] font-semibold text-fg">{title}</span>
						{state && <span id={`tb-${id}-state`} className={`flex-none rounded-full border px-2 py-0.5 text-[11px] tabular-nums ${PILL[tone]}`}>{state}</span>}
						{(monitor || settings) && (
							<span className="-mr-1.5 flex flex-none items-center">
								{monitor && <HeadButton id={`tb-${id}-monitor`} label={monitor === "log" ? "Kernel log" : "Monitor in System"} onPick={pick}
									icon={monitor === "log" ? <LogIcon size={15} /> : <ActivityIcon size={15} />} run={() => openSection(monitor)} />}
								{settings && <HeadButton id={`tb-${id}-settings`} label="Settings" icon={<SysIcon size={15} />} onPick={pick} run={() => openSection(settings)} />}
							</span>
						)}
					</div>
					<Sep />
					{typeof children === "function" ? children(pick) : children}
					{actions && (
						<>
							<Sep />
							<div className="flex items-center justify-end gap-1.5 px-3 pt-0.5 pb-0.5">{actions(pick)}</div>
						</>
					)}
				</>
			)}
		</BarPopover>
	);
}
