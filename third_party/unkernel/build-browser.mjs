// Build the terminal demo's browser SDK from an extracted unkernel source tree.
import { globSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { stripTypeScriptTypes } from "node:module";
import { dirname, join, resolve } from "node:path";

const [source, output] = process.argv.slice(2);
if (process.argv.length !== 4) {
    throw new Error("Usage: node build-browser.mjs <unkernel-source-directory> <output-directory>");
}

// Each worker starter holds one `new URL("./<entry>", import.meta.url)`.
// Upstream's package build (build.config.ts, WORKERS and inlinePlugin)
// replaces it with the starter's inline function applied to the bundled
// entry's code. With no bundler, the code is a one-line stub module that
// imports the entry module by its absolute URL, resolved against the
// starter's import.meta.url when the starter runs. A Worker's own script
// must be same-origin with the thread that starts it, and a Blob URL is of
// that thread's origin, while the modules the stub imports may come from
// any origin that answers CORS, so the SDK can be served from another site.
const workers = [
    { starter: "web/worker.mjs", entry: "web-worker-entry.mjs", inline: "inlineWorkerUrl" },
    { starter: "web/cpu.mjs", entry: "web-cpu-entry.mjs", inline: "inlineCpuUrl" },
    { starter: "web/wasi.mjs", entry: "web-wasi-entry.mjs", inline: "inlineWasiUrl" },
];

function startFromStub(file, code, worker) {
    const pattern = `new URL(${JSON.stringify(`./${worker.entry}`)}, import.meta.url)`;
    if (code.split(pattern).length !== 2) {
        throw new Error(`${file} must contain ${pattern} exactly once, where the worker starts (upstream build.config.ts WORKERS)`);
    }
    const resolved = `import.meta.resolve(${JSON.stringify(`./${worker.entry}`)})`;
    const stub = `${worker.inline}(\`import \${JSON.stringify(${resolved})};\`)`;
    return code.replace(pattern, () => stub);
}

// Upstream uses erasable TypeScript and explicit .ts paths for imports,
// re-exports and dynamic imports. Keep its directory layout so each
// relative URL still resolves from the same module. The page passes the
// kernel image, so upstream's bundled kernel is not copied.
const js = resolve(source, "js");
const modules = ["web.ts", ...globSync(["web/**/*.ts", "core/**/*.ts"], { cwd: js })];
const written = new Map();
for (const file of modules) {
    const code = stripTypeScriptTypes(readFileSync(join(js, file), "utf8"));
    const name = file.replace(/\.ts$/, ".mjs");
    let browserCode = code.replace(/(["'])(\.\.?\/[\w./-]+)\.ts\1/g, "$1$2.mjs$1");
    const worker = workers.find((w) => w.starter === name);
    if (worker) browserCode = startFromStub(join(js, file), browserCode, worker);
    written.set(name, browserCode);
}
for (const worker of workers) {
    if (!written.has(worker.starter)) {
        throw new Error(`${join(js, worker.starter.replace(/\.mjs$/, ".ts"))} is missing, so its worker start cannot be rewritten (upstream build.config.ts WORKERS)`);
    }
}

// Write only once every starter is rewritten, so a refusal writes nothing.
mkdirSync(output, { recursive: true });
for (const [name, code] of written) {
    const target = join(output, name);
    mkdirSync(dirname(target), { recursive: true });
    writeFileSync(target, code);
}
