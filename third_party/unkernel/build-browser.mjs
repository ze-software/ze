// Build the terminal demo's browser SDK from an extracted unkernel source tree.
import { copyFileSync, globSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { stripTypeScriptTypes } from "node:module";
import { dirname, join, resolve } from "node:path";

const [source, output] = process.argv.slice(2);
if (process.argv.length !== 4) {
    throw new Error("Usage: node build-browser.mjs <unkernel-source-directory> <output-directory>");
}

const js = resolve(source, "js");
mkdirSync(output, { recursive: true });
copyFileSync(join(source, "vendor/build/bundle/unkernel.wasm"), join(output, "unkernel.wasm"));

// Upstream uses erasable TypeScript and explicit .ts paths for imports,
// re-exports, dynamic imports and module workers launched with new URL().
// Keep its directory layout so each URL still resolves from the same module.
const modules = ["web.ts", ...globSync(["web/**/*.ts", "core/**/*.ts"], { cwd: js })];
for (const file of modules) {
    const code = stripTypeScriptTypes(readFileSync(join(js, file), "utf8"));
    const browserCode = code.replace(/(["'])(\.\.?\/[\w./-]+)\.ts\1/g, "$1$2.mjs$1");
    const target = join(output, file.replace(/\.ts$/, ".mjs"));
    mkdirSync(dirname(target), { recursive: true });
    writeFileSync(target, browserCode);
}
