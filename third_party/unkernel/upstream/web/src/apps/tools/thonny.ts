// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// Thonny: the Python IDE, for MicroPython boards (ESP32, Raspberry Pi Pico)
// on the guest's serial ports, which are this browser's Web Serial devices
// (serial.ts: Settings > Serial ports, Connect...). Its
// windows are on the page's Wayland desktop through Xwayland and
// xwayland-satellite (Tk is X only; xwl.ts; Debian). With it: the board's
// REPL, its files, running a script on it, and for the ESP32 family
// MicroPython flashed with esptool (Thonny's Install or update MicroPython
// link, which downloads the firmware from micropython.org); esptool and
// picocom are there for the terminal too.
//
// Chosen over the Arduino tools (2026-11-29, CLI, Debian, 2 GiB): the
// Arduino IDE 2 has no Linux arm64 build, 1.8 is a Java IDE whose Debian
// package has only the AVR core, and arduino-cli works (AVR Blink compiled
// in 20 s, avrdude reached the port) but the ESP32 core's install is all of
// its toolchains: 2.1 GB to download for esp32 4.0.0 (985 MB for 3.0.7),
// several GB unpacked, more than the data disk's 4 GiB. Thonny, esptool
// and picocom are 75 packages, 30 MB to download; with the X packages 137,
// 88 MB, about 450 MB installed: 5.6 min on the CLI, 8 min from the tile's
// click in the page (headless Chromium), most of it Python byte-compiling.
// Thonny's window then maps in about 8 s.
//
// A Pico in BOOTSEL mode is a USB drive, not a serial port, and picotool
// needs raw USB: neither reaches the guest through Web Serial, so a Pico
// must run MicroPython (or a sketch with USB serial) already: its UF2 is
// copied onto the RPI-RP2 drive on the host. The README says so.
//
// thonny.sh first waits for a port with a device: an open of a port without
// one fails with ENODEV, which reaches nothing, but an open that succeeds is
// a real open of the device, with DTR and RTS raised and dropped again (seen
// on the CLI's loopback), which may reset an ESP32 as any serial program's
// open can. So each port is opened once while it has a device: thonny.sh
// passes the ports it found on (KWTHONNY_PORTS), and kwthonny.py probes
// only the others. thonny.sh asks the board family on the first run and
// starts kwthonny.py, which points the chosen MicroPython interpreter at
// the attached port when its own is not one, and starts Thonny. pyserial,
// so Thonny, lists the guest's four /dev/ttyACM ports itself, attached or
// not, without a description (so Thonny's automatic port detection does not
// take one: the interpreter's port is always set). Its window's app id is
// Tk's class, Thonny.
import type { TerminalApp } from "../types.ts";
import { XWL_DOWNLOAD, XWL_PACKAGES, XWL_PREP, XWL_SH } from "../xwl.ts";

const README = `Thonny with MicroPython boards on this browser's serial ports.

Connect the board first: plug it in by USB, then in the page open Settings >
Serial ports, click Connect... and pick it. It is then
/dev/ttyACM0 (or the next free one, up to ttyACM3) in the guest, and Thonny's
interpreter (the bottom right corner of its window) uses it.

  ./thonny.sh              start Thonny (it waits for a connected board)
  ./thonny.sh esp32        ... with MicroPython (ESP32) as the interpreter
  ./thonny.sh pico         ... MicroPython (Raspberry Pi Pico)
  ./thonny.sh generic      ... MicroPython (generic)

ESP32 (and -S2, -S3, -C3, -C6): Tools > Options > Interpreter, Install or
update MicroPython (esptool) flashes MicroPython over the serial port (the
firmware comes from micropython.org). If the board does not answer, hold its
BOOT button while the flashing starts.

Raspberry Pi Pico (RP2040, RP2350): it must run MicroPython already. In
BOOTSEL mode a Pico is a USB drive, not a serial port, which the browser does
not hand to the guest: flash it from your own computer (hold BOOTSEL, plug it
in, copy the UF2 from micropython.org/download onto the RPI-RP2 drive), then
connect it here.

In a terminal:
  picocom -b 115200 -e b /dev/ttyACM0    a serial monitor; Ctrl-B Ctrl-X quits (Ctrl-A,
                                         picocom's own, is the page's prefix)
  esptool --port /dev/ttyACM0 chip_id    which ESP chip is there
  esptool --port /dev/ttyACM0 write_flash 0x1000 firmware.bin
                                         (0x1000 on an ESP32, 0 on the -S3, -C3, -C6)
Use the board from one program at a time: in Thonny, Run > Disconnect lets it
go (Stop/Restart takes it again).
`;

const THONNY_SH = String.raw`#!/bin/bash
# Thonny for a MicroPython board on the page's serial ports (/dev/ttyACM0..3).
# Written by the unkernel launcher's Thonny app.
#   ./thonny.sh [esp32|esp8266|pico|generic]    (the board; asked on the first run)
set -e
cd "$(dirname "$0")"
B='\033[1m' D='\033[90m' N='\033[0m'
ports=$(python3 kwthonny.py ports)
if [ -z "$ports" ]; then
	printf "$B%s$N\n" "No serial device is connected to the guest yet."
	echo "Plug the board in by USB, then in the page: Settings > Serial ports,"
	echo "Connect..., and pick it (a CP210x or CH340 bridge, an ESP32's"
	echo "USB JTAG/serial debug unit, a Pico's Board CDC). A Pico in BOOTSEL mode is a"
	echo "USB drive, not a serial port: it must run MicroPython first (README)."
	printf "$D%s$N\n" "Waiting for it. Enter starts Thonny without a board, Ctrl-C stops."
	until ports=$(python3 kwthonny.py ports); [ -n "$ports" ]; do
		if read -r -t 2 _; then break; fi
	done
fi
for p in $ports; do printf "$B%s$N\n" "A device is on $p"; done
board=${"$"}{1-}
if [ -z "$board" ] && [ ! -e "${"$"}{XDG_CONFIG_HOME:-$HOME/.config}/Thonny/configuration.ini" ]; then
	echo "Which board is it?"
	echo "  1  ESP32 family (ESP32, -S2, -S3, -C3, -C6)"
	echo "  2  Raspberry Pi Pico (RP2040, RP2350)"
	echo "  3  another MicroPython board"
	read -r -p "Board [1]: " b || true
	case $b in 2) board=pico ;; 3) board=generic ;; *) board=esp32 ;; esac
fi
KWTHONNY_PORTS=$ports exec ./xwl.sh python3 kwthonny.py $board
`;

const KWTHONNY_PY = String.raw`#!/usr/bin/python3
# Thonny with the unkernel guest's serial ports. Written by the unkernel
# launcher's Thonny app.
#   python3 kwthonny.py ports      the /dev/ttyACM ports that have a device, one a line
#   python3 kwthonny.py [BOARD]    start Thonny (BOARD: esp32, esp8266, pico, generic)
# Thonny lists the guest's four ttyACM ports itself (pyserial), attached or
# not; this points its interpreter at an attached one. A port without a
# device fails its open with ENODEV, which reaches nothing; an open that
# succeeds opens the device (DTR and RTS up and down, which may reset an
# ESP32), so a port found once (or named in KWTHONNY_PORTS) is not opened
# again.
import configparser
import errno
import glob
import os
import sys

BACKENDS = {"esp32": "ESP32", "esp8266": "ESP8266", "pico": "RPiPico", "generic": "GenericMicroPython"}
# Thonny's interpreters on a serial port.
SERIAL_BACKENDS = {*BACKENDS.values(), "RP2040", "CircuitPython"}


# The ports found with a device, which are not opened again.
known = set(os.environ.get("KWTHONNY_PORTS", "").split())


def attached():
    found = []
    for dev in sorted(glob.glob("/dev/ttyACM[0-9]")):
        if dev in known:
            found.append(dev)
            continue
        try:
            os.close(os.open(dev, os.O_RDWR | os.O_NONBLOCK | os.O_NOCTTY))
        except OSError as e:
            if e.errno != errno.EBUSY:  # EBUSY: in use (TIOCEXCL), so there
                continue
        known.add(dev)
        found.append(dev)
    return found


def configure(board, ports):
    """The interpreter BOARD names, and its port the attached one unless it is on an attached port already."""
    home = os.environ.get("XDG_CONFIG_HOME") or os.path.expanduser("~/.config")
    path = os.path.join(home, "Thonny", "configuration.ini")
    ini = configparser.ConfigParser(interpolation=None)
    ini.read(path, encoding="utf-8")
    if not ini.has_section("run"):
        ini.add_section("run")
    if board:
        ini.set("run", "backend_name", BACKENDS[board])
    backend = ini.get("run", "backend_name", fallback="")
    if backend in SERIAL_BACKENDS:
        if not ini.has_section(backend):
            ini.add_section(backend)
        port = ini.get(backend, "port", fallback="auto")
        # Another port the user picked in Thonny (not a ttyACM, or WebREPL) stays.
        if ports and port not in ports and (port in ("", "auto") or port.startswith("/dev/ttyACM")):
            ini.set(backend, "port", ports[0])
    os.makedirs(os.path.dirname(path), mode=0o700, exist_ok=True)
    with open(path, "w", encoding="utf-8") as f:
        ini.write(f)


if __name__ == "__main__":
    if sys.argv[1:2] == ["ports"]:
        print("\n".join(attached()))
        sys.exit(0)
    board = sys.argv[1] if len(sys.argv) > 1 else ""
    if board and board not in BACKENDS:
        sys.exit("kwthonny.py: BOARD is one of " + ", ".join(BACKENDS))
    configure(board, attached())
    sys.argv[1:] = []
    from thonny import launch

    sys.exit(launch())
`;

export default {
	id: "thonny",
	title: "Thonny",
	desc: "MicroPython on an ESP32 or a Raspberry Pi Pico over this browser's serial ports: the board's REPL and files, and MicroPython flashed onto ESP32s",
	// A microcontroller: a chip with pins on its four sides and its pin 1 mark (crafted).
	icon: { svg: '<path d="M8 2h1.5v4H8zM11.25 2h1.5v4h-1.5zM14.5 2H16v4h-1.5zM8 18h1.5v4H8zM11.25 18h1.5v4h-1.5zM14.5 18H16v4h-1.5zM2 8h4v1.5H2zM2 11.25h4v1.5H2zM2 14.5h4V16H2zM18 8h4v1.5h-4zM18 11.25h4v1.5h-4zM18 14.5h4V16h-4z"/><path fill-rule="evenodd" d="M8 5h8a3 3 0 0 1 3 3v8a3 3 0 0 1-3 3H8a3 3 0 0 1-3-3V8a3 3 0 0 1 3-3Zm1.5 3a1.5 1.5 0 1 0 0 3 1.5 1.5 0 0 0 0-3Z"/>' },
	colors: ["#0ea5e9", "#0c4a6e"],
	needs: { net: true, wayland: true, serial: true },
	packages: { debian: [...XWL_PACKAGES, "thonny", "esptool", "picocom"] },
	files: {
		README,
		"thonny.sh": { content: THONNY_SH, mode: 0o755 },
		"kwthonny.py": { content: KWTHONNY_PY, mode: 0o755 },
		"xwl.sh": { content: XWL_SH, mode: 0o755 },
	},
	downloads: [XWL_DOWNLOAD],
	commands: [XWL_PREP, "./thonny.sh"],
} satisfies TerminalApp;
