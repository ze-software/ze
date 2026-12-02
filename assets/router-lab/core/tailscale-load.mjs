// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The Tailscale client (tailscale/client.ts), imported on demand, so that
// it is a chunk of its own that only `net.tailscale` loads. Only the
// entries' platforms (node/platform.ts, web/platform.ts) and the public
// index import this module; the kernel workers must not (their bundles
// have no chunks to load: the node runs on the owner, devices.ts).

                                                                                     

/** Imports the Tailscale client module (TailscaleClient, tailscaleFromSpec, ...). */
export function loadTailscale()                                                  {
	return import("./tailscale/client.mjs");
}

/** A TailscaleClient (its module imported first); call start() on it. */
export async function createTailscaleClient(opts                        )                           {
	const { TailscaleClient } = await loadTailscale();
	return new TailscaleClient(opts);
}
