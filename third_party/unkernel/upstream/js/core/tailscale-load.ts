// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The Tailscale client (tailscale/client.ts), imported on demand, so that
// it is a chunk of its own that only `net.tailscale` loads. Only the
// entries' platforms (node/platform.ts, web/platform.ts) and the public
// index import this module; the kernel workers must not (their bundles
// have no chunks to load: the node runs on the owner, devices.ts).

import type { TailscaleClient, TailscaleClientOptions } from "./tailscale/client.ts";

/** Imports the Tailscale client module (TailscaleClient, tailscaleFromSpec, ...). */
export function loadTailscale(): Promise<typeof import("./tailscale/client.ts")> {
	return import("./tailscale/client.ts");
}

/** A TailscaleClient (its module imported first); call start() on it. */
export async function createTailscaleClient(opts: TailscaleClientOptions): Promise<TailscaleClient> {
	const { TailscaleClient } = await loadTailscale();
	return new TailscaleClient(opts);
}
