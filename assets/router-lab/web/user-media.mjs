// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// getUserMedia() for the guest's devices that read the user's microphone
// or camera (js/web/audio-in.ts, js/web/camera.ts): asked for only when a guest program
// starts using the device, with one message per way it can fail, and the
// tracks stopped when the guest is done (the browser's indicator goes off).

                             
	                         
	                                                                                                                                              
	                                                                  

/**
 * Ask for `constraints`. `what` names the device in the messages (e.g.
 * "microphone"). Never rejects.
 */
export async function requestUserMedia(constraints                        , what        )                           {
	const md = (globalThis.navigator                                  )?.mediaDevices;
	if (!md?.getUserMedia) {
		return { error: "unavailable", message: `${what}: this browser offers no media devices to the page (getUserMedia needs a secure context: https or localhost)` };
	}
	try {
		return { stream: await md.getUserMedia(constraints) };
	} catch (e) {
		const name = (e                     )?.name ?? "";
		const msg = (e                        )?.message || String(e);
		if (name === "NotAllowedError" || name === "SecurityError" || name === "PermissionDeniedError")
			return { error: "denied", message: `${what}: permission denied (${msg}); allow it in the site's settings, then start again` };
		if (name === "NotFoundError" || name === "OverconstrainedError" || name === "DevicesNotFoundError")
			return { error: "unavailable", message: `${what}: none found (${msg})` };
		return { error: "failed", message: `${what}: ${name || "error"}: ${msg}` };
	}
}

/** Stop every track of `stream` (null: nothing). */
export function stopUserMedia(stream                                )       {
	for (const t of stream?.getTracks() ?? []) {
		try { t.stop(); } catch {}
	}
}
