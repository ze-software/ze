// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The resource helpers System's Overview (Overview.tsx), the desktop's
// resource widget (Widget.tsx) and the top bar's resource applets
// (applets/Cpu.tsx, Memory.tsx, Disk.tsx, Gpu.tsx) share: the newest value
// of a series (latest()), /data's use (diskUse(): df, else the data disk's
// blocks written), guest GL's activity series (gpuSeries(): frames per
// second with virtio-gpu, else command buffers) and its state in words
// (GPU_STATE), guest Vulkan's (vkSeries(): frames presented, else compute
// dispatches; VK_STATE), its errors and device losses (vkTrouble()) and how
// its frames reach the page (vkPath()).
import { fmtCount, fmtFps } from "../format.ts";
import type { GpuInfo, Point, StatsState, VkInfo } from "../stats.ts";

/** The renderer's state, in words. */
export const GPU_STATE: Record<GpuInfo["state"], string> = { idle: "not loaded", loading: "loading", ready: "ready", lost: "context lost", failed: "failed" };

/** The Vulkan renderer's state, in words. */
export const VK_STATE: Record<VkInfo["state"], string> = { idle: "not loaded", loading: "loading", ready: "ready", lost: "device lost", failed: "failed" };

/** Guest Vulkan's errors and device losses (they show in red), or null with none. */
export function vkTrouble(vk: VkInfo): { errors: number; losses: number; lost: number } | null {
	const errors = vk.renderer?.errors ?? 0, lost = vk.renderer?.lost ?? 0;
	return errors || lost || vk.losses ? { errors, losses: vk.losses, lost } : null;
}

/** Guest Vulkan's activity series: frames presented, else (compute only, as llama.cpp) dispatches. */
export const vkSeries = (points: Point[]) => (!points.some((p) => (p.vkFps ?? 0) > 0) && points.some((p) => (p.vkDispatch ?? 0) > 0)
	? { get: (p: Point) => p.vkDispatch, label: "dispatches/s", fmt: (v: number) => `${fmtCount(v)}/s` }
	: { get: (p: Point) => p.vkFps, label: "frames/s", fmt: fmtFps });

/** How the last sample's Vulkan frames reached the page: by external buffer (zero-copy), read back, or both; null with none. */
export function vkPath(fps: number | null, ext: number | null): string | null {
	if (fps == null || ext == null || fps <= 0) return null;
	const back = Math.max(0, fps - ext);
	return back < 0.05 ? "zero-copy" : ext < 0.05 ? "by readback" : `zero-copy ${fmtFps(ext)} · readback ${fmtFps(back)}`;
}

/** The newest sample's value of a series, or null. */
export const latest = (points: Point[], get: (p: Point) => number | null): number | null => {
	const p = points[points.length - 1];
	return p ? get(p) : null;
};

/** /data's use from the last df, else the data disk's blocks written (the store), or null. */
export function diskUse(st: StatsState, disk: { used: number; size: number } | null): { used: number; size: number; exact: boolean } | null {
	const data = st.df?.find((r) => r.mount === "/data" && r.size > 0);
	if (data) return { used: data.used, size: data.size, exact: true };
	return disk && disk.size > 0 ? { used: disk.used, size: disk.size, exact: false } : null;
}

/** The GPU's activity series: frames shown with virtio-gpu, else command buffers. */
export const gpuSeries = (gpu: GpuInfo) => (gpu.device
	? { get: (p: Point) => p.fps, label: "frames/s", fmt: fmtFps }
	: { get: (p: Point) => p.glCmd, label: "command buffers/s", fmt: (v: number) => `${fmtCount(v)}/s` });
