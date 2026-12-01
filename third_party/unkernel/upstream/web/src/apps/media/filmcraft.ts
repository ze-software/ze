// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// FilmCraft: the video editor (pure Rust, wgpu and egui) as a window on the
// page's Wayland desktop, its renderer and its effects (wgpu compute
// shaders) on guest Vulkan, which here is this browser's WebGPU (the base's
// ICD, .agents/vk.md) (Debian).
//
// Nothing of FilmCraft is in the page or in Debian. The page fetches its
// aarch64 AppImage (98 MiB, the version and SHA-256 below are this app's
// pin) from its mirror's copy of the GitHub release, which sends CORS
// headers (github.com and release-assets.githubusercontent.com send none),
// and pushes it into this directory; filmcraft.sh extracts it once into
// ~/.local/filmcraft-<version> (the AppImage's runtime needs FUSE to mount
// it, which the guest lacks) and deletes it. When the page could not fetch
// it, filmcraft.sh does: the mirror over plain http (where the page routes
// it), then GitHub.
//
// --graphics default: FilmCraft falls back to its "software" mode by
// itself after failed starts, and keeps it (no adapter here). Its window's
// app id (ai.storyteller.filmcraft) ends in this app's id. The packages
// are the .deb's dependencies and the Wayland libraries winit loads (#57).
import type { TerminalApp } from "../types.ts";

const VER = "0.20.1";
const NAME = `filmcraft-${VER}-linux-aarch64.AppImage`;
const REL = `storytold/filmcraft/releases/download/v${VER}/${NAME}`;
const RELEASE_URL = `https://github.com/${REL}`;
/** The page's own fetch: the mirror's copy of the release file, with CORS headers. */
const MIRROR = `https://mirror.unkernel.dev/github/${REL}`;
const SHA256 = "487c1750281285de67f68752e1154332b08993c95aee2b4271e4164ec3c33365";
const SIZE = 102885896;
const APP = `$HOME/.local/filmcraft-${VER}`;

const FILMCRAFT_SH = String.raw`#!/bin/sh
# FilmCraft ${VER} in a window on the page, on guest Vulkan. Written by the
# unkernel launcher's FilmCraft app.
#   ./filmcraft.sh [filmcraft arguments]
# The first run extracts the AppImage into ~/.local/filmcraft-${VER};
# delete that directory to extract it again.
set -e
NAME=${NAME}
SHA=${SHA256}
APP=${APP}
B='\033[1m' R='\033[31m' N='\033[0m'
die() { printf "$R%s$N\n" "$*" >&2; exit 1; }

if [ ! -x "$APP/AppRun" ]; then
	free=$(df -Pk "$HOME" | awk 'NR == 2 { print int($4 / 1024) }')
	[ "$free" -ge 500 ] || die "FilmCraft needs 500 MiB on the disk, $free MiB free."
	if ! echo "$SHA  $NAME" | sha256sum -c --quiet 2>/dev/null; then
		printf "$B%s$N\n" "Fetching FilmCraft ${VER} (aarch64 AppImage, 98 MiB)"
		rm -f "$NAME"
		# The page's mirror first (plain HTTP, answered by the page's fetch()), then GitHub.
		curl -fsL -o "$NAME" "http://mirror.unkernel.dev/github/${REL}" 2>/dev/null || curl -fL# -o "$NAME" "${RELEASE_URL}"
		echo "$SHA  $NAME" | sha256sum -c --quiet || { rm -f "$NAME"; die "FilmCraft: wrong SHA-256, deleted"; }
	fi
	echo "Extracting..."
	chmod +x "$NAME"
	rm -rf squashfs-root
	./"$NAME" --appimage-extract >/dev/null
	mkdir -p "$(dirname "$APP")"
	rm -rf "$APP" && mv squashfs-root "$APP" && rm -f "$NAME"
	printf "$B%s$N\n" "FilmCraft is in $APP"
fi
# In the foreground: this script lasts as long as FilmCraft, and its output is the log.
exec "$APP/AppRun" --graphics default "$@"
`;

export default {
	id: "filmcraft",
	title: "FilmCraft",
	desc: "The FilmCraft video editor in a window on the page, its effects on this browser's WebGPU (guest Vulkan); its AppImage (98 MiB) is fetched on first run",
	// Crafted: a clapperboard.
	icon: { svg: '<g fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="M3.5 10h17v9.5a1 1 0 0 1-1 1h-15a1 1 0 0 1-1-1Z"/><path d="m3.2 9.6-.5-2.9a1 1 0 0 1 .8-1.2l14.8-2.6a1 1 0 0 1 1.2.8l.5 2.9Z"/><path d="m8 4.8 2.6 3.6M13.4 3.9l2.6 3.6" stroke-linecap="round"/></g>' },
	colors: ["#f97316", "#431407"],
	needs: { net: true, wayland: true, vk: true },
	packages: { debian: ["libvulkan1", "libwayland-client0", "libwayland-cursor0", "libwayland-egl1", "libxkbcommon0", "libasound2t64", "curl", "ca-certificates"] },
	files: { "filmcraft.sh": { content: FILMCRAFT_SH, mode: 0o755 } },
	downloads: [{ url: MIRROR, cors: true, sha256: SHA256, size: SIZE, path: NAME, unless: `test -x "${APP}/AppRun"` }],
	commands: ["./filmcraft.sh"],
} satisfies TerminalApp;
