// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// GTKTerm: a serial terminal (GTK 3, a window on the page's Wayland
// desktop; Debian) on the guest's serial ports, which are this browser's
// Web Serial devices (serial.ts: Settings > Serial ports, Connect...). gtkterm.sh starts it on the first /dev/ttyACM port
// that has a device (GTKTerm's own default is /dev/ttyS0), at 115200 8N1
// unless told otherwise. An open of a port without a device fails with
// ENODEV, which the page answers with a toast that offers to connect one;
// an open that succeeds is a real open of the device (DTR and RTS, which
// may reset an ESP32), so the script opens each port at most once.
// Not run yet (2026-11-29).
import type { TerminalApp } from "../types.ts";

const README = `GTKTerm, a serial terminal on this browser's serial ports.

Connect the board first: plug it in by USB, then in the page open Settings >
Serial ports, click Connect... and pick it (or use the
Connect button of the notice this app brings up). It is then /dev/ttyACM0
(or the next free one, up to ttyACM3) in the guest.

  ./gtkterm.sh             GTKTerm on the connected board at 115200 8N1
  ./gtkterm.sh 9600        ... at another speed
  ./gtkterm.sh 115200 /dev/ttyACM1    ... on a port by name

In its window: Configuration > Port for the speed and framing, Control
signals for DTR and RTS (F7, F8) and Send break (an ESP32's reset lines are
DTR and RTS), View > Hexadecimal for raw bytes, Log to save what arrives.
Use the board from one program at a time.
`;

const GTKTERM_SH = String.raw`#!/bin/bash
# GTKTerm on the page's serial ports (/dev/ttyACM0..3). Written by the
# unkernel launcher's GTKTerm app.
#   ./gtkterm.sh [SPEED [PORT]]
set -e
cd "$(dirname "$0")"
B='\033[1m' D='\033[90m' N='\033[0m'
speed=${"$"}{1:-115200}
port=${"$"}{2-}
# The first port with a device: an open of one without fails (ENODEV).
find_port() {
	local p
	for p in /dev/ttyACM[0-9]; do
		if (exec 3<>"$p") 2>/dev/null; then port=$p; return 0; fi
	done
	return 1
}
if [ -z "$port" ] && ! find_port; then
	printf "$B%s$N\n" "No serial device is connected to the guest yet."
	echo "Plug the board in by USB, then in the page: Settings > Serial ports,"
	echo "Connect..., and pick it (or the notice's Connect button)."
	printf "$D%s$N\n" "Waiting for it. Enter starts GTKTerm on /dev/ttyACM0 anyway, Ctrl-C stops."
	until find_port; do
		if read -r -t 2 _; then port=/dev/ttyACM0; break; fi
	done
fi
printf "$B%s$N\n" "GTKTerm on $port at $speed"
exec gtkterm --port "$port" --speed "$speed" --bits 8 --parity none --stopbits 1
`;

export default {
	id: "gtkterm",
	title: "GTKTerm",
	desc: "A serial terminal for a board on this browser's serial ports: its output, typing to it, DTR, RTS and break by hand",
	// A terminal window with a prompt and a plug's two pins under it (crafted).
	icon: { svg: '<path fill-rule="evenodd" d="M4 3h16a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2Zm2.3 4.3a1 1 0 0 0 0 1.4L7.6 10l-1.3 1.3a1 1 0 1 0 1.4 1.4l2-2a1 1 0 0 0 0-1.4l-2-2a1 1 0 0 0-1.4 0ZM12 12a1 1 0 1 0 0 2h4a1 1 0 1 0 0-2h-4Z"/><path d="M8 18.5h2V22H8zM14 18.5h2V22h-2z"/>' },
	colors: ["#10b981", "#064e3b"],
	needs: { net: true, wayland: true, serial: true },
	packages: { debian: ["gtkterm"] },
	files: {
		README,
		"gtkterm.sh": { content: GTKTERM_SH, mode: 0o755 },
	},
	commands: ["cat README", "./gtkterm.sh"],
} satisfies TerminalApp;
