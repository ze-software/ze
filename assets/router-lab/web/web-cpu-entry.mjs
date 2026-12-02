// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// A secondary CPU's thread in browsers (started by cpu.ts): run it
// (core/cpu.ts) with what the first message brings. It finds nothing
// through import.meta.url: in the package it runs from a Blob URL. The
// build bundles it into a module that imports nothing.

import { runCpu,                               } from "../core/cpu.mjs";
import { errorText } from "../core/output.mjs";

/** The dedicated worker's global (the page's tsconfig has no webworker lib). */
const scope = globalThis                
	                                                             
	                                                                                                      
 ;
scope.addEventListener("message", (e) => {
	const init = e.data;
	const post = (msg            , transfer                ) => scope.postMessage(msg, transfer);
	// runCpu() reports its own failures; this catches anything it did not
	// (a browser's worker reports no unhandled rejection to its owner).
	runCpu(init, { post }).catch((err         ) => post({ t: "fatal", msg: `CPU ${init.cpu}: ${errorText(err)}` }));
}, { once: true });
