// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The launcher's Tools folder: Git, two editors (Neovim, Zed), tmux, the Go and Rust toolchains and
// Thonny (MicroPython boards on the serial ports), GTKTerm and Serial Monitor (serial terminals
// on them: a window, and picocom in the terminal) and
// Bluetooth (a walk through the guest's adapter with bluetoothctl).
// One file per app in this folder, listed below in the order it shows them.
import { defineGroup } from "../types.ts";
import git from "./git.ts";
import nvim from "./nvim.ts";
import zed from "./zed.ts";
import tmux from "./tmux.ts";
import go from "./go.ts";
import rust from "./rust.ts";
import thonny from "./thonny.ts";
import gtkterm from "./gtkterm.ts";
import serialmon from "./serialmon.ts";
import bluetooth from "./bluetooth.ts";

export default defineGroup({
	id: "tools", title: "Tools", desc: "Git, editors, tmux, compilers, microcontroller boards and Bluetooth",
	// Code brackets and a slash.
	icon: { svg: '<g fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m8 7-5 5 5 5M16 7l5 5-5 5M13.5 4.5l-3 15"/></g>' },
	colors: ["#6366f1", "#1e1b4b"],
}, [git, nvim, zed, tmux, go, rust, thonny, gtkterm, serialmon, bluetooth]);
