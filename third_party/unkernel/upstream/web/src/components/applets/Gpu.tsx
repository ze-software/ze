// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The GPU renderers' parts of the Display applet (Display.tsx: #tb-display
// and its panel): loaded() (guest GL and Vulkan while their renderer is
// loaded, ready or lost, and the two renderers' share of the page's time,
// each time on the page's thread), bad() (a lost or failed renderer),
// gpuBar() (the item's meter, its red tone and its tooltip's lines: each
// one's frame rate and share, and Vulkan's instances, errors and device
// losses), and a panel section per renderer (GlSection: vm.gl; VkSection:
// vm.vk), each with its state, its activity history (frames per second;
// GL's command buffers without virtio-gpu, Vulkan's dispatches while
// nothing presents), the renderer's share of the page's time and its other
// figures; errors and device losses in red. Never called GPU utilisation:
// neither WebGL nor WebGPU tells it.
import { fmtBytes, fmtCount, fmtFps, fmtPct, fmtRate, plural } from "../../format.ts";
import type { GpuInfo, StatsState, VkInfo } from "../../stats.ts";
import { Spark, TONE } from "../Charts.tsx";
import { GPU_STATE, gpuSeries, latest, VK_STATE, vkPath, vkSeries, vkTrouble } from "../Glance.tsx";
import { AppletFacts, AppletSection } from "./Applet.tsx";
import { CHART_H } from "./Resource.tsx";

/** Guest GL and Vulkan while their renderer is loaded (the item's meter shows only then), and both renderers' share of the page's time. */
export function loaded(st: StatsState) {
	const gl = st.gpu?.state === "ready" || st.gpu?.state === "lost" ? st.gpu : null;
	const vk = st.vk?.state === "ready" || st.vk?.state === "lost" ? st.vk : null;
	const last = st.points[st.points.length - 1];
	const glBusy = gl && !st.idle ? last?.glBusy ?? null : null;
	const vkBusy = vk && !st.idle ? last?.vkBusy ?? null : null;
	const busy = glBusy == null && vkBusy == null ? null : Math.min(1, (glBusy ?? 0) + (vkBusy ?? 0));
	return { gl, vk, glBusy, vkBusy, busy, last };
}

export const bad = (s: GpuInfo["state"] | VkInfo["state"] | undefined) => s === "lost" || s === "failed";

/** The bar's figures while a renderer is loaded (else null): the renderers' share, red while one is lost or failed, and a line per renderer. */
export function gpuBar(st: StatsState): { busy: number | null; err: boolean; lines: string[] } | null {
	const { gl, vk, glBusy, vkBusy, busy, last } = loaded(st);
	if (!gl && !vk) return null;
	const fps = gl?.device && !st.idle ? last?.fps ?? null : null;
	const vkFps = vk && !st.idle ? last?.vkFps ?? null : null;
	const vkBad = vk && vkTrouble(vk);
	const lines = [
		gl && `GPU (guest GL): ${gl.state === "ready" ? `${fps != null ? `${fmtFps(fps)} · ` : ""}renderer ${glBusy != null ? fmtPct(glBusy) : "–"} of the page's time` : GPU_STATE[gl.state]}`,
		vk && `Vulkan: ${vk.state === "ready" ? `${vkFps != null && vkFps > 0 ? `${fmtFps(vkFps)} · ` : ""}${plural(vk.connections, "instance")} · renderer ${vkBusy != null ? fmtPct(vkBusy) : "–"} of the page's time` : VK_STATE[vk.state]}` +
			`${vkBad?.errors ? ` · ${plural(vkBad.errors, "error")}` : ""}${vkBad?.losses ? ` · device lost ${vkBad.losses}×` : ""}`,
	].filter((x): x is string => !!x);
	return { busy, err: bad(gl?.state) || bad(vk?.state), lines };
}

const RENDER_GL = "The share of the page's time spent in the GL renderer (decoding command buffers, issuing WebGL calls, reads that wait for the GPU); the GPU's own load is not measured";
const RENDER_VK = "The share of the page's time spent in the Vulkan renderer (parsing the guest's frames, translating shaders, encoding submits); the GPU's own load is not measured";

export function GlSection({ st, gpu }: { st: StatsState; gpu: GpuInfo }) {
	const pts = st.points, gs = gpuSeries(gpu);
	const v = latest(pts, gs.get), busy = latest(pts, (p) => p.glBusy);
	const ready = gpu.state === "ready", dev = gpu.device;
	return (
		<AppletSection title="Guest GL" aside={<span className={bad(gpu.state) ? "text-err" : ready ? "text-fg" : ""}>{ready ? (v != null ? gs.fmt(v) : "ready") : GPU_STATE[gpu.state]}</span>}>
			<Spark points={pts} height={CHART_H} fmt={gs.fmt} label={`GPU ${gs.label}`} series={[{ get: gs.get, label: gs.label, color: TONE.gpu, area: true }]} />
			<AppletFacts items={[
				ready && ["Renderer", <span title={RENDER_GL}>{busy != null ? fmtPct(busy) : "–"} of the page</span>],
				dev?.scanout && ["Scanout", `${dev.scanout.width}×${dev.scanout.height}`],
				["Programs", `${gpu.clients} now, ${gpu.opened} since boot`],
				gpu.loadMs != null && ["Loaded in", `${Math.round(gpu.loadMs)} ms`],
				!!dev?.errors && ["Errors", <span className="text-err" title={dev.lastError || undefined}>{fmtCount(dev.errors)}</span>],
				gpu.state === "idle" && ["Loads", "on the first GL program"],
			]} />
			{gpu.webgl && <p className="truncate text-[11px] text-faint" title={gpu.webgl}>{gpu.webgl}</p>}
		</AppletSection>
	);
}

export function VkSection({ st, vk }: { st: StatsState; vk: VkInfo }) {
	const pts = st.points, vs = vkSeries(pts);
	const v = latest(pts, vs.get), busy = latest(pts, (p) => p.vkBusy);
	const path = vkPath(latest(pts, (p) => p.vkFps), latest(pts, (p) => p.vkExt));
	const draws = latest(pts, (p) => p.vkDraws), up = latest(pts, (p) => p.vkUp), down = latest(pts, (p) => p.vkDown);
	const trouble = vkTrouble(vk), ready = vk.state === "ready";
	return (
		<AppletSection title="Vulkan" aside={<span className={bad(vk.state) ? "text-err" : ready ? "text-fg" : ""}>{ready ? (v != null ? vs.fmt(v) : "ready") : VK_STATE[vk.state]}</span>}>
			<Spark points={pts} height={CHART_H} fmt={vs.fmt} label={`Vulkan ${vs.label}`} series={[{ get: vs.get, label: vs.label, color: TONE.vk, area: true }]} />
			<AppletFacts items={[
				ready && ["Renderer", <span title={RENDER_VK}>{busy != null ? fmtPct(busy) : "–"} of the page</span>],
				["Instances", `${vk.connections} now, ${vk.opened} since boot`],
				path && ["Frames", path],
				ready && draws != null && ["Draws", `${fmtCount(draws)}/s`],
				ready && up != null && ["To the GPU", fmtRate(up)],
				ready && down != null && down > 0 && ["Read back", fmtRate(down)],
				!!trouble?.errors && ["Errors", <span className="text-err">{fmtCount(trouble.errors)}</span>],
				!!trouble?.losses && ["Device lost", <span className="text-err" title={vk.error ?? undefined}>{trouble.losses === 1 ? "once" : `${trouble.losses}×`}</span>],
				vk.renderer && ["Live objects", `${fmtCount(vk.renderer.liveObjects)} (${fmtBytes(vk.renderer.liveGpu)})`],
				vk.state === "idle" && ["Loads", "on the first Vulkan program"],
			]} />
			{vk.state === "failed" && vk.error && <p className="text-[11px] leading-snug break-words text-err">{vk.error}</p>}
			{vk.adapter && <p className="truncate text-[11px] text-faint" title={vk.adapter}>{vk.adapter}</p>}
		</AppletSection>
	);
}
