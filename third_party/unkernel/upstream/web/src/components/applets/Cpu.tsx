// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The CPU applet (#tb-cpu, its panel #tb-cpu-panel). The item: a chip and a
// bar filled to the share of the guest's CPUs busy (amber from 85 %, red
// from 95 %), the share, the load and the CPU count in its tooltip. The
// panel: the share as its pill, the busy history (Charts.tsx Spark, the
// last three minutes), each CPU's share with several, the load averages,
// the CPUs, the tasks, the guest's context switches and the host's JIT
// compiles (and kwemu's instruction rate on a stats kernel) per second,
// then the busiest user processes. Monitor (the header) opens System's Overview,
// Settings opens Settings' Machine section.
import { fmtCount, fmtPct, plural } from "../../format.ts";
import { KW } from "../../kw.ts";
import { useStats } from "../../stats.ts";
import { Bars as CpuBars, Spark, TONE } from "../Charts.tsx";
import type { PopoverProps } from "../ControlCenter.tsx";
import { latest } from "../Glance.tsx";
import { CpuIcon } from "../icons.tsx";
import { AppletButton, AppletFacts, AppletNote, AppletPanel, AppletSection, Bars, ICON, shareTone, type AppletItemProps } from "./Applet.tsx";
import { CHART_H, guestOf, idlePill, ProcList, whyNot } from "./Resource.tsx";

export function CpuItem(props: AppletItemProps) {
	const st = useStats("lite");
	const g = guestOf(st);
	const cpu = g?.derived.cpu ?? null, load = g?.raw.load ?? null, n = g?.raw.stat?.cpus.length ?? 0;
	const why = st.idle ? `not sampled (${st.idle})` : "waiting for the guest";
	const title = cpu != null ? `CPU ${fmtPct(cpu)}${load ? ` · load ${load.one.toFixed(2)}` : ""}${n > 1 ? ` · ${n} CPUs` : ""}` : g ? "CPU: measuring…" : `CPU: ${why}`;
	return (
		<AppletButton id="cpu" title={title} tone={shareTone(cpu)} meter {...props}>
			<CpuIcon size={ICON} /><Bars values={[cpu]} />
		</AppletButton>
	);
}

export function CpuPanel(props: PopoverProps) {
	const st = useStats();
	const cfg = KW.config;
	const g = guestOf(st), d = g?.derived, raw = g?.raw;
	const cpu = d?.cpu ?? null, load = raw?.load;
	const n = raw?.stat?.cpus.length || st.host?.stats.cpus || cfg.cpus;
	const jit = latest(st.points, (p) => p.jit), mips = latest(st.points, (p) => p.mips);
	const pill = cpu != null ? { state: `${fmtPct(cpu)} busy`, tone: shareTone(cpu) ?? "pending" } : idlePill(st);
	return (
		<AppletPanel id="cpu" title="CPU" icon={<CpuIcon size={16} />} {...pill} monitor="status" settings="boot" {...props}>
			<AppletSection>
				{g ? <Spark points={st.points} height={CHART_H} max={1} fmt={fmtPct} label="CPU use" series={[{ get: (p) => p.cpu, label: "busy", color: TONE.cpu, area: true }]} />
					: <AppletNote height={CHART_H}>{whyNot(st)}</AppletNote>}
				{d?.cpus && <CpuBars values={d.cpus} names={d.cpus.map((_, i) => `CPU ${i}`)} label="Each CPU's use" color={TONE.cpu} height={18} />}
				<AppletFacts items={[
					["Load 1 · 5 · 15 min", load ? `${load.one.toFixed(2)} · ${load.five.toFixed(2)} · ${load.fifteen.toFixed(2)}` : "–"],
					["CPUs", `${plural(n, "CPU")}${cfg.worker ? ", Web Workers" : ""}`],
					["Tasks", load ? `${load.running} running of ${fmtCount(load.tasks)}` : "–"],
					d?.ctxt != null && ["Context switches", `${fmtCount(d.ctxt)}/s`],
					jit != null && ["JIT compiles", `${fmtCount(jit)}/s`],
					mips != null && ["Instructions", `${fmtCount(mips)} M/s`],
				]} />
			</AppletSection>
			<AppletSection title="Processes" aside="share of one CPU" className="border-t border-ink/10">
				<ProcList st={st} by="cpu" color={TONE.cpu} />
			</AppletSection>
		</AppletPanel>
	);
}
