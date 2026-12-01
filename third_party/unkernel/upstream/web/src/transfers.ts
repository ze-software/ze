// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// What moves between the host and the guest, as one record (the top bar's
// Transfers applet, components/applets/Transfers.tsx, shows it):
// - Each transfer: an upload (host files into the guest: drop.ts
//   uploadFiles(), which drops, Wayland drags, pasted files and the
//   applet's Send files… go through), a download (a file or an app's bundle
//   the page fetches and pushes into the guest for an install: launcher.ts
//   prepare() and fetchBundle()), or a save (guest files saved through the
//   browser: wayland/copyout.ts). Its name (a file's, or "N files"), bytes
//   done and the total when known, its state (active, done, failed,
//   cancelled; a failure's error), its guest side (where it went, or for a
//   save where it came from), when it started and finished, the install it
//   is part of (an app id: the installs stay in installer.ts installs$),
//   and cancel() where its code path can stop it.
// - startTransfer() registers one and returns its handle: progress(),
//   finish(), fail(), cancelled(). Progress is published at most every
//   PUBLISH_MS, with a rate smoothed over the samples (bytes per second, null
//   until two samples are apart).
// - In memory only: the active ones and the last HISTORY finished ones;
//   clearTransfers() drops the finished ones. `seen` is when the applet's
//   panel was last open (markSeen()): what finished after that is news for
//   the bar item.
// - guestClip$ counts the Wayland selection's changes (wayland/copyout.ts
//   sees every selection event), so the applet reads the guest's clipboard
//   again; no clipboard content is kept here.
import { useSyncExternalStore } from "react";
import { createStore } from "./store.ts";

export type TransferKind = "upload" | "download" | "save";
export type TransferState = "active" | "done" | "failed" | "cancelled";

export interface Transfer {
	id: number;
	kind: TransferKind;
	name: string;
	/** Bytes done, and the total when known. */
	done: number;
	total: number | null;
	/** Bytes per second while active (null: not known yet). */
	rate: number | null;
	state: TransferState;
	/** A failure's reason; on a done one, what did not get there (some files of several). */
	error?: string;
	/** The guest's side: where it went (a file, or the directory of several), or for a save where it came from. */
	path?: string;
	/** The app whose install it is part of (installer.ts). */
	app?: string;
	/** Date.now() ms. */
	started: number;
	finished?: number;
	/** Stops it, where its code path can. */
	cancel?: () => void;
}

export interface TransferHandle {
	id: number;
	/** Bytes done (and the total, when it became known). */
	progress(done: number, total?: number | null): void;
	/** It got there: its guest path, and an error for what did not (some files of several). */
	finish(o?: { path?: string; done?: number; error?: string }): void;
	fail(e: unknown): void;
	cancelled(): void;
}

/** Finished transfers kept. */
const HISTORY = 20;
/** Progress is published at most this often. */
const PUBLISH_MS = 250;

interface TransfersState {
	/** Newest first. */
	list: Transfer[];
	/** When the applet's panel was last open (Date.now() ms; 0: never). */
	seen: number;
}

export const transfers$ = createStore<TransfersState>({ list: [], seen: 0 });

/** The Wayland selection's changes, counted (see the top). */
export const guestClip$ = createStore<{ seq: number }>({ seq: 0 });
export const noteGuestSelection = (): void => guestClip$.set((s) => ({ seq: s.seq + 1 }));

let nextId = 1;

function put(t: Transfer): void {
	transfers$.set((s) => {
		const list = s.list.some((x) => x.id === t.id) ? s.list.map((x) => (x.id === t.id ? t : x)) : [t, ...s.list];
		let kept = 0;
		return { list: list.filter((x) => x.state === "active" || kept++ < HISTORY) };
	});
}

/** Register a transfer that starts now (see the top). */
export function startTransfer(o: { kind: TransferKind; name: string; total?: number | null; path?: string; app?: string; cancel?: () => void }): TransferHandle {
	const id = nextId++;
	let t: Transfer = { id, kind: o.kind, name: o.name, done: 0, total: o.total ?? null, rate: null, state: "active", path: o.path, app: o.app, started: Date.now(), cancel: o.cancel };
	let timer: ReturnType<typeof setTimeout> | null = null;
	let at = performance.now(), atBytes = 0;
	put(t);
	const flush = () => { timer = null; if (t.state === "active") put(t); };
	const end = (p: Partial<Transfer>) => {
		if (t.state !== "active") return;
		if (timer) clearTimeout(timer);
		timer = null;
		t = { ...t, ...p, rate: null, cancel: undefined, finished: Date.now() };
		put(t);
	};
	return {
		id,
		progress(done, total) {
			if (t.state !== "active") return;
			const now = performance.now(), dt = now - at;
			let rate = t.rate;
			if (dt >= 500) {
				const r = (Math.max(0, done - atBytes) * 1000) / dt;
				rate = rate == null ? r : rate * 0.5 + r * 0.5;
				at = now;
				atBytes = done;
			}
			t = { ...t, done, rate, total: total === undefined ? t.total : total };
			timer ??= setTimeout(flush, PUBLISH_MS);
		},
		finish(f = {}) { end({ state: "done", path: f.path ?? t.path, error: f.error, done: f.done ?? (t.total ?? t.done) }); },
		fail(e) { end({ state: "failed", error: (e as Error)?.message ?? String(e) }); },
		cancelled() { end({ state: "cancelled" }); },
	};
}

/** Drop the finished transfers. */
export const clearTransfers = (): void => transfers$.set((s) => ({ list: s.list.filter((x) => x.state === "active") }));
/** The applet's panel is open: what finished until now is not news. */
export const markSeen = (): void => transfers$.set({ seen: Date.now() });

/** The transfers, re-rendering when they change. */
export function useTransfers(): TransfersState {
	return useSyncExternalStore(transfers$.subscribe, transfers$.get);
}
/** guestClip$'s count. */
export const useGuestClipSeq = (): number => useSyncExternalStore(guestClip$.subscribe, () => guestClip$.get().seq);
