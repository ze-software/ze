// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// Build-time constants from vite.config.ts (define).

/** The About dialog's build details; empty strings where unknown. */
declare const __KW_BUILD__: {
	/** Linux release from the base bundle's banner (7.3.4+). */
	linux: string;
	/** The kernel's GitHub release tag (web/scripts/kernel.ts pageSource()), or "local" (a local build: KW_KERNEL, KW_DISTROS or auto-detected). */
	kernel: string;
	/** The page's commit hash and its date (ISO 8601). */
	commit: string;
	date: string;
};

/** KW_WISP at build time, split at commas: the page's default Wisp servers (net.ts); empty for the project's own. */
declare const __KW_WISP__: readonly string[];

/**
 * The page's kernel and distro images (vite.config.ts, web/scripts/kernel.ts
 * pageSource()): the base bundle's UP kernel and its SMP one (null without
 * an SMP patch), the guest GL renderer's virgl.mjs (null without one; fetched
 * only with the GL option), the guest Vulkan renderer's kwvk-naga.wasm (null
 * without it; fetched only with the Vulkan option), and the images, debian first.
 */
declare module "virtual:unkernel-kernel" {
	export const kernelUrl: URL;
	export const kernelSmpUrl: URL | null;
	export const glUrl: URL | null;
	export const vkShaderUrl: URL | null;
	export const distros: { name: string; url: string; size: number; imageId?: string }[];
}
