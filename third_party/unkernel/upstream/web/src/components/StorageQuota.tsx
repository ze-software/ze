// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// Settings > Storage's data disk block (Options.tsx StorageOptions, under
// Disk size), across the section's width:
// - the disk's state (#data-status, boot.ts dataStatus()): where it is kept
//   (OPFS or IndexedDB; the store, size and what it holds in its title), or
//   why it is not saved (in memory only, no data disk: off, open in another
//   tab), or that saving fails (red); and whether the browser keeps the site's storage
//   (navigator.storage.persisted(): persistent, or best effort in amber);
// - the browser's storage quota for the page as one bar
//   (navigator.storage.estimate(), data.ts storageState()), split into the
//   data disk (the store's `disk.used`: what the disk keeps in the browser, as
//   System's Overview shows it; only while it is saved there), the site's
//   other data (a suspended session, the image caches) and free, with a mark
//   where the chosen Disk size would end;
// - one sentence on why the disk is limited (not in a tab without the disk,
//   which is open in another tab): it can be at most the quota less
//   the site's other data (config.ts dataSizeCap(), the Disk size slider's
//   end and boot.ts's clamp), or, larger than that already, that its writes
//   fail once the quota is used up.
// The estimate is the browser's own and rough: `usage` covers all of the
// site's data. Without one (a plain-http page, an older browser, it throws, a
// quota of 0) a quiet line says so instead of the bar.
// The estimate is read once at mount (the Disk size slider's end) and again
// while Settings shows Storage: every 10 s and when the disk's usage, its
// status line or the session changes; not while Settings is closed.
// Ids: #data-status, #data-quota (role meter), #data-quota-text, #data-quota-note.
import { useEffect, useRef, useState } from "react";
import { storageState, type StorageState } from "../data.ts";
import { fmtBytes } from "../format.ts";
import { useStore } from "../store.ts";
import { useAppVisible } from "../sysapps.ts";
import { useSection } from "./AppShell.tsx";
import { Key, Meter, TONE } from "./Charts.tsx";

const GiB = 1073741824;
const REFRESH_MS = 10000;
const OTHER = "color-mix(in srgb, var(--color-muted) 55%, transparent)";

/** navigator.storage's state (null until the first answer), refreshed while Settings shows Storage. */
export function useStorageEstimate(): StorageState | null {
	const [st, setSt] = useState<StorageState | null>(null);
	const visible = useAppVisible("settings");
	const active = useSection("settings") === "storage" && visible;
	const disk = useStore((s) => s.disk);
	const status = useStore((s) => s.dataStatus);
	const suspended = useStore((s) => s.suspended);
	const seq = useRef(0);
	const refresh = useRef(() => {
		const n = ++seq.current;
		void storageState().then((s) => {
			if (n !== seq.current) return; // a later read answered first
			setSt((p) => (p && p.usage === s.usage && p.quota === s.quota && p.persisted === s.persisted ? p : s));
		});
	}).current;
	useEffect(refresh, [refresh]);
	useEffect(() => {
		if (!active) return;
		const t = setInterval(refresh, REFRESH_MS);
		return () => clearInterval(t);
	}, [active, refresh]);
	useEffect(() => { if (active) refresh(); }, [active, refresh, disk?.used, disk?.size, disk?.saved, status, suspended]);
	return st;
}

const TONES = { warn: "text-warn", err: "text-err" } as const;

/** The disk's state, and whether the site's storage is persistent. */
function Status({ persisted }: { persisted?: boolean }) {
	const text = useStore((s) => s.dataStatus);
	const { detail, tone } = useStore((s) => s.dataDetail);
	const keepTitle = persisted
		? "The browser keeps this site's data under storage pressure (navigator.storage.persisted())"
		: "The browser may clear this site's data, the data disk with it, when the device runs low on space (it did not grant persistent storage)";
	return (
		<p className="text-[12.5px]">
			<span id="data-status" title={detail} className={tone ? TONES[tone] : "text-muted"}>{text}</span>
			{persisted !== undefined && (
				<span className="text-faint"> · <span title={keepTitle} className={persisted ? "" : "text-warn"}>{persisted ? "persistent" : "best effort"}</span></span>
			)}
		</p>
	);
}

/**
 * The block. `size`: the Disk size the next boot uses, in GiB (undefined: no
 * data disk); `cap`: the largest one the site's storage can hold
 * (dataSizeCap()); `asked`: the size asked for (?datasize=, the saved setting).
 */
export function StorageQuota({ st, size, cap, asked }: { st: StorageState | null; size?: number; cap: number; asked: number }) {
	const disk = useStore((s) => s.disk);
	const elsewhere = useStore((s) => s.diskElsewhere);
	const quota = st?.quota, usage = st?.usage;
	if (!st || !quota || usage === undefined || !Number.isFinite(quota)) {
		return (
			<div className="mt-1 flex flex-col gap-1.5">
				<Status persisted={st?.persisted} />
				{st && (
					<p id="data-quota-note" className="text-[11.5px] text-faint">
						The browser does not report its storage limit here{!window.isSecureContext ? " (the page is not on https or localhost)" : ""}.
					</p>
				)}
			</div>
		);
	}
	const used = Math.min(usage, quota);
	const mine = disk?.saved ? Math.min(disk.used, used) : 0;
	const other = used - mine;
	const free = quota - used;
	const room = quota - other; // what the disk can fill
	const sizeB = size === undefined ? undefined : size * GiB;
	const mark = sizeB === undefined ? undefined : Math.min(1, sizeB / quota);
	const text = `${fmtBytes(usage)} used of ${fmtBytes(quota)}`;
	const why = sizeB !== undefined && sizeB > room
		? `This ${size} GiB disk is larger than the ${fmtBytes(room)} the browser leaves it (its quota for this site less the site's other data): writes to /data fail once that is used up.`
		: `The browser limits how much this site may store, so the data disk can be at most ${cap} GiB here: the quota less the site's other data` +
			(asked > cap ? ` (${asked} GiB was asked for).` : ".");
	return (
		<div className="mt-1 flex flex-col gap-1.5 text-[11.5px] text-faint">
			<Status persisted={st.persisted} />
			<div className="flex min-w-0 flex-wrap items-baseline justify-between gap-x-3">
				<span>Site storage</span>
				<span id="data-quota-text" className="text-muted tabular-nums">{text}</span>
			</div>
			<div id="data-quota" role="meter" aria-label="Site storage" aria-valuemin={0} aria-valuemax={quota} aria-valuenow={used}
				aria-valuetext={`${text}${mine ? `, ${fmtBytes(mine)} of it the data disk` : ""}${sizeB !== undefined ? `; disk size ${size} GiB, at most ${cap} GiB` : ""}`}
				className="relative py-1">
				<Meter total={quota} label="Site storage" parts={[
					{ value: mine, color: TONE.disk, label: "data disk", text: fmtBytes(mine) },
					{ value: other, color: OTHER, label: "other site data", text: fmtBytes(other) },
				]} />
				{mark !== undefined && (
					<span aria-hidden="true" title={`Disk size: ${size} GiB`} className="absolute inset-y-0 w-0.5 -translate-x-1/2 rounded-full bg-fg"
						style={{ left: `clamp(1px, ${mark * 100}%, calc(100% - 1px))` }} />
				)}
			</div>
			<div className="flex flex-wrap gap-x-4 gap-y-1 text-[11px]">
				{disk?.saved && <Key color={TONE.disk}>data disk {fmtBytes(mine)}</Key>}
				<Key color={OTHER}>{disk?.saved ? "other site data" : "site data"} {fmtBytes(other)}</Key>
				<Key color="var(--color-line)">free {fmtBytes(free)}</Key>
				{sizeB !== undefined && (
					<span className="inline-flex items-center gap-1.5">
						<span aria-hidden="true" className="h-2.5 w-0.5 flex-none rounded-full bg-fg" />disk size {size} GiB, at most {cap} GiB
					</span>
				)}
			</div>
			{!elsewhere && <small id="data-quota-note" className={`text-[11.5px] ${sizeB !== undefined && sizeB > room ? "text-warn" : "text-faint"}`}>{why}</small>}
		</div>
	);
}
