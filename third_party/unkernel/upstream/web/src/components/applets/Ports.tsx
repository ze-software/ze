// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The Ports applet (#tb-ports, its panel #tb-ports-panel): the TCP servers
// listening in the guest, each one click from the Browser window (the guest
// preview, preview.ts). The list is stats.ts's (its snippet reads the LISTEN
// lines of /proc/net/tcp and tcp6 with every sample, light ones included,
// and looks up a new socket's owner once; ports.ts parses and groups them),
// so it follows the sampler: every LITE_INTERVAL ms while the machine runs
// and the page shows, every INTERVAL ms while this panel is open; none
// while the machine does not run. The guest's own plumbing listens on vsock
// and unix sockets only (kwtty, kw9p, wland), and neither the distro images
// nor the base shell start a TCP server at boot, so every port here is the
// user's: none is left out.
// - The item: a broadcast glyph with the number of ports; hidden when
//   nothing listens (it takes no room then), and under sm. The tooltip lists
//   the ports.
// - The panel: the count as the pill; one row per port (#tb-ports-port-<port>,
//   Devices.tsx DeviceRow): the owner's process name (another user's process
//   is not visible to the sampler, which runs as the default user: then its
//   uid), the port, where it listens (all interfaces, and the tailnet too
//   while Tailscale runs; loopback only; particular addresses) and whether
//   the Browser reaches it (it connects to the guest's 127.0.0.1, so a server
//   only on ::1 or on eth0's address is out of its reach; the dot is green
//   for one it reaches), and the port in the Browser now (else the one
//   opened last) is marked. Its actions: Open (#tb-ports-open-<port>:
//   openPreview(), the panel closes) and Copy URL (#tb-ports-copy-<port>:
//   the preview's URL on this page, which opens in a tab while this page
//   runs; a tick for a moment), for a port the Browser reaches that is not
//   a well-known service speaking something else than HTTP (SSH, PostgreSQL,
//   HTTPS ...: its protocol as a quiet label instead). Without service
//   workers (not a secure context) Open is disabled and Copy left out.
// - The header's Monitor (System's Overview) and Settings (Network, which
//   has the preview).
// Guest-supplied strings (process names) are text nodes.
import { useEffect, useState } from "react";
import { lastPreviewPort, openPreview, previewSupported, previewUrl, PREVIEW_WIN, useBrowser } from "../../preview.ts";
import type { GuestPort } from "../../ports.ts";
import { store } from "../../prefs.ts";
import { useStats } from "../../stats.ts";
import { useStore } from "../../store.ts";
import type { PopoverProps } from "../ControlCenter.tsx";
import type { MenuItem } from "../Menu.tsx";
import { BroadcastIcon, CheckIcon, CopyIcon } from "../icons.tsx";
import { AppletButton, AppletPanel, ICON, type AppletItemProps } from "./Applet.tsx";
import { Count, DeviceList, DeviceRow, Empty, RowButton, RowIcon } from "./Devices.tsx";

const ID = "ports";
/** Ports the item's tooltip names before "…". */
const TIP_PORTS = 8;

const plural = (n: number) => `${n} server${n === 1 ? "" : "s"} listening`;

export function PortsItem(props: AppletItemProps) {
	const ports = useStats("lite").ports ?? [];
	if (!ports.length) return null;
	const names = ports.slice(0, TIP_PORTS).map((p) => p.port).join(", ") + (ports.length > TIP_PORTS ? ", …" : "");
	return (
		<AppletButton id={ID} title={`Ports: ${plural(ports.length)} (${names})`} wide {...props}>
			<BroadcastIcon size={ICON} />
			<Count n={ports.length} />
		</AppletButton>
	);
}

/** The owner as the row names it: its process, else its uid (another user's processes are not visible to the sampler). */
const owner = (p: GuestPort): string => p.comm ?? (p.uid === 0 ? "A root process" : `A process of uid ${p.uid}`);

/** Where it listens, and whether the Browser (the guest's 127.0.0.1) or the tailnet reaches it. */
function where(p: GuestPort, tailnet: boolean): string {
	const on = p.addrs.join(", ");
	if (!p.reachable) return `Only on ${on}: the Browser connects to 127.0.0.1`;
	if (p.scope === "all") return tailnet ? "All interfaces, the tailnet too" : "All interfaces";
	return p.scope === "loopback" ? "Loopback only" : `Only on ${on}`;
}

/** Copy URL: the preview's URL of a port on this page; a tick for a moment once copied. */
function CopyUrl({ port }: { port: number }) {
	const [done, setDone] = useState(false);
	useEffect(() => {
		if (!done) return;
		const t = setTimeout(() => setDone(false), 1500);
		return () => clearTimeout(t);
	}, [done]);
	const url = new URL(previewUrl(port), location.href).href;
	return (
		<RowIcon id={`tb-ports-copy-${port}`} label={`Copy the URL of port ${port}`} title={done ? "Copied" : `Copy ${url} (it opens in a tab while this page runs)`}
			onClick={() => void navigator.clipboard.writeText(url).then(() => setDone(true), () => {})}>
			{done ? <CheckIcon size={14} /> : <CopyIcon size={14} />}
		</RowIcon>
	);
}

function PortRow({ p, mark, tailnet, pick }: { p: GuestPort; mark: string; tailnet: boolean; pick: (it: MenuItem) => void }) {
	const web = !p.proto && p.reachable, sw = previewSupported();
	return (
		<DeviceRow id={`tb-ports-port-${p.port}`} tone={p.reachable ? "ok" : "idle"} label={owner(p)} where={`:${p.port}`} detail={[mark, where(p, tailnet)].filter(Boolean).join(" · ")}>
			{p.proto && <span className="flex-none px-2 font-mono text-[11px] text-faint" title={`${p.proto}: not HTTP, not for the Browser`}>{p.proto}</span>}
			{web && sw && <CopyUrl port={p.port} />}
			{web && (
				<RowButton id={`tb-ports-open-${p.port}`} title={sw ? `Open port ${p.port} in the Browser window` : "The Browser needs a secure context (https or localhost)"} disabled={!sw}
					onClick={() => pick({ label: "Open in Browser", run: () => void openPreview(p.port) })}>Open</RowButton>
			)}
		</DeviceRow>
	);
}

export function PortsPanel(props: PopoverProps) {
	const ports = useStats().ports ?? [];
	const shown = useBrowser(PREVIEW_WIN)?.here.port ?? null;
	const tailnet = useStore((s) => s.tailscale.state === "running");
	// The one opened last only when one was (lastPreviewPort() falls back to 8000).
	const marked = shown ?? (store("previewPort") ? lastPreviewPort() : null);
	const n = ports.length;
	return (
		<AppletPanel id={ID} title="Ports" icon={<BroadcastIcon size={16} />} state={n ? `${n} listening` : "None"} tone={n ? "ok" : "off"}
			monitor="status" settings="network" width={360} {...props}>
			{(pick) => !n ? <Empty id="tb-ports-empty">No server listens in the guest now.</Empty> : (
				<DeviceList id="tb-ports-list" label="Listening servers">
					{ports.map((p) => (
						<PortRow key={p.port} p={p} tailnet={tailnet} pick={pick}
							mark={p.port !== marked ? "" : shown != null ? "In the Browser" : "Opened last"} />
					))}
				</DeviceList>
			)}
		</AppletPanel>
	);
}
