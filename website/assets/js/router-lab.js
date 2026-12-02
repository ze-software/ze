const panel = document.querySelector(".hero-demo");
const intro = panel.querySelector(".router-lab-intro");
const sizes = intro.querySelector(".router-lab-sizes");
if (sizes && window.matchMedia("(max-width: 600px)").matches) sizes.open = false;
const consolePanel = panel.querySelector(".router-lab-console");
const start = panel.querySelector("#router-lab-start");
const resume = panel.querySelector("#router-lab-resume");
const pause = panel.querySelector("#router-lab-pause");
const expand = panel.querySelector("#router-lab-expand");
const heroGrid = panel.closest(".hero-grid");
const stop = panel.querySelector("#router-lab-stop");
const views = new Map(Array.from(panel.querySelectorAll("[data-console]"), button => [button.dataset.console, button]));
const status = panel.querySelector("#router-lab-status");
const screen = panel.querySelector("#router-lab-terminal");
const ports = document.querySelector("#router-lab-ports");
const elapsed = panel.querySelector("#router-lab-elapsed");
const guideTabs = Array.from(document.querySelectorAll(".lab-guide-tabs [role=tab]"));
const routerReady = /^(Ze[12]) is ready\.$/;
const startupTrace = /^\[\d{2}:\d{2}:\d{2} UTC\] \+ /;
const startupNotice = /^(?:created live store: |Starting ze with config: |web UI default: |web server listening on |Ze running\. |Both routers are ready\.$)/;
// Ze uses both slog's ISO timestamp and the standard logger's UTC date and time.
const zeLogHeader = /^(?:time=\d{4}-\d{2}-\d{2}T(\d{2}:\d{2}:\d{2})(?:\.\d+)?Z|\d{4}\/\d{2}\/\d{2} (\d{2}:\d{2}:\d{2})) (?=(?:level=)?([A-Z]+)\b)/;
const imageDigest = start.dataset.imageSha256;
const snapshotVersion = [imageDigest, start.dataset.cpus, start.dataset.memoryMib].join("/");
const snapshotDB = imageDigest && window.indexedDB ? new Promise((resolve, reject) => {
    const open = indexedDB.open("ze-router-lab", 1);
    open.onupgradeneeded = () => open.result.createObjectStore("snapshots");
    open.onsuccess = () => {
        const db = open.result;
        db.onversionchange = () => db.close();
        resolve(db);
    };
    open.onerror = () => reject(open.error);
}).catch(() => null) : Promise.resolve(null);

async function snapshotRecord(mode, access) {
    const db = await snapshotDB;
    if (!db) return;
    const tx = db.transaction("snapshots", mode);
    return new Promise((resolve, reject) => {
        const request = access(tx.objectStore("snapshots"));
        tx.oncomplete = () => resolve(request.result);
        tx.onabort = () => reject(tx.error || new Error("Snapshot storage was interrupted."));
    });
}

async function cachedSnapshot() {
    // A snapshot saved by the preview before it switched to IndexedDB.
    const url = new URL("./router-lab/saved-vm", import.meta.url);
    const response = await window.caches?.match(url, {cacheName: "ze-router-lab-v1"});
    if (response?.headers.get("X-Ze-Lab-VM") === snapshotVersion) return response;
}

async function savedSnapshot() {
    const saved = await snapshotRecord("readonly", store => store.get("current"));
    if (saved?.version === snapshotVersion) return saved.bytes;
    return (await cachedSnapshot())?.arrayBuffer();
}

async function hasSavedSnapshot() {
    const version = await snapshotRecord("readonly", store => store.get("version"));
    return version === snapshotVersion || Boolean(await cachedSnapshot());
}

// Safari on a plain HTTP LAN origin can interpret the entire Wasm kernel.
if (location.protocol === "http:" && !window.isSecureContext) {
    const hint = document.createElement("p");
    hint.textContent = "Using Safari? Open this preview over HTTPS or through localhost. Safari can take several minutes to start Ze on a plain HTTP network address.";
    document.querySelector(".hero-lab-preface").append(hint);
}

function selectGuide(tab) {
    for (const item of guideTabs) {
        const selected = item === tab;
        item.setAttribute("aria-selected", String(selected));
        item.tabIndex = selected ? 0 : -1;
        document.getElementById(item.getAttribute("aria-controls")).hidden = !selected;
    }
}

for (const [index, tab] of guideTabs.entries()) {
    tab.addEventListener("click", () => selectGuide(tab));
    tab.addEventListener("keydown", event => {
        let target;
        switch (event.key) {
        case "ArrowRight": target = (index + 1) % guideTabs.length; break;
        case "ArrowLeft": target = (index + guideTabs.length - 1) % guideTabs.length; break;
        case "Home": target = 0; break;
        case "End": target = guideTabs.length - 1; break;
        default: return;
        }
        event.preventDefault();
        selectGuide(guideTabs[target]);
        guideTabs[target].focus();
    });
}

let session;
let stylesheetReady;

function labelAction(button, label) {
    button.title = label;
    button.querySelector(".sr-only").textContent = label;
}

function setExpanded(expanded) {
    heroGrid.classList.toggle("terminal-expanded", expanded);
    expand.setAttribute("aria-expanded", String(expanded));
    labelAction(expand, expanded ? "Restore size" : "Expand terminal");
}

expand.addEventListener("click", () => {
    setExpanded(expand.getAttribute("aria-expanded") !== "true");
    expand.scrollIntoView({block: "nearest"});
    if (session) session.consoles.get(session.view)?.terminal?.focus();
});

function loadTerminalStyles() {
    if (!stylesheetReady) {
        stylesheetReady = new Promise((resolve, reject) => {
            const style = document.createElement("link");
            style.rel = "stylesheet";
            style.href = new URL("./vendor/xterm/xterm.css", import.meta.url).href;
            style.onload = resolve;
            style.onerror = () => {
                style.remove();
                stylesheetReady = undefined;
                reject(new Error("The terminal stylesheet could not be loaded."));
            };
            document.head.append(style);
        });
    }
    return stylesheetReady;
}

function stopClock(current) {
    clearInterval(current.clock);
    elapsed.hidden = true;
}

function end(current, message) {
    if (session !== current) return;
    session = undefined;
    setExpanded(false);
    stopClock(current);
    current.abort.abort();
    pause.hidden = true;
    stop.disabled = false;
    for (const [view, button] of views) button.disabled = view !== "log";
    ports.hidden = true;
    ports.open = false;
    for (const pane of current.consoles.values()) disposeConsole(pane);
    if (current.vm) void current.vm.stop().catch(() => {});
    current.log.hidden = false;
    for (const [view, button] of views) button.setAttribute("aria-pressed", String(view === "log"));
    status.textContent = message;
    stop.classList.add("can-restart");
    labelAction(stop, "Restart lab");
    stop.focus({preventScroll: true});
}

function showRouterStatus(current) {
    const silence = current.quiet ? " No startup output from the guest for 45 seconds." : "";
    const notice = current.consoles.get(current.view)?.notice;
    status.textContent = [current.routerStatus + silence, notice].filter(Boolean).join(" ");
}

function startupTime() {
    return "[" + new Date().toISOString().slice(11, 19) + " UTC] ";
}

function appendStartupResult(log, message, time = startupTime(), warning = false) {
    const indicator = document.createElement("span");
    indicator.className = warning ? "router-lab-startup-warn" : "router-lab-startup-ok";
    indicator.textContent = warning ? "[ WARN ]" : "[ OK ]";
    log.append(indicator, " " + time + message + "\n");
}

function appendStartupLine(log, line, receivedAt) {
    if (!line.trim()) return;
    if (startupTrace.test(line)) {
        log.append(line + "\n");
        return;
    }
    if (/^Waiting for Ze[12] /.test(line)) {
        log.append(receivedAt + line + "\n");
        return;
    }
    const header = zeLogHeader.exec(line);
    if (header) {
        const [timestamp, isoTime, standardTime, level] = header;
        appendStartupResult(log, line.slice(timestamp.length), "[" + (isoTime || standardTime) + " UTC] ", level !== "INFO" && level !== "DEBUG");
        return;
    }
    appendStartupResult(log, line, receivedAt, !routerReady.test(line) && !startupNotice.test(line));
}

async function startRouters(current, signal) {
    current.routerStatus = "Starting Ze1…";
    current.lastOutput = performance.now();
    showRouterStatus(current);
    // The shell traces the invocation and merges the two output streams so
    // the browser sees commands and their results in the order Linux wrote them.
    const job = await current.vm.spawn("/bin/sh", ["-c", 'exec 2>&1; PS4="[$(date -u +%H:%M:%S) UTC] + "; set -x; exec /usr/bin/ze-lab start'], {
        pty: false, timeout: 180000, signal
    });
    const appendLines = lines => {
        if (session !== current || !lines.length) return;
        // The guest supplies timestamps for traces and logger messages.
        // Plain notices use the time the browser received the chunk.
        const prefix = startupTime();
        const output = document.createDocumentFragment();
        for (const line of lines) appendStartupLine(output, line, prefix);
        if (lines.some(line => /^(Waiting for Ze[12] |Ze[12] is ready\.)/.test(line))) {
            const jit = current.vm.stats?.().jit;
            if (jit) {
                const state = jit.enabled && jit.requested ? "active" : "inactive";
                output.append(prefix + "Unkernel ARM-to-Wasm JIT " + state + " (" + jit.compiled +
                    " blocks compiled, " + jit.failed + " failed, " + jit.refused + " refused, " +
                    (jit.compileMs / 1000).toFixed(1) + "s compiling since boot).\n");
            }
        }
        current.log.append(output);
        current.log.scrollTop = current.log.scrollHeight;
        for (const line of lines) {
            const failure = /^(Ze[12]) (?:stopped after reporting ready\.|\(PID \d+\) exited during startup\b)/.exec(line);
            if (failure) {
                const name = failure[1];
                current.failedRouters.add(name);
                views.get(name.toLowerCase()).disabled = true;
                const pane = current.consoles.get(name.toLowerCase());
                if (pane) pane.notice = "";
                current.routerStatus = name + " stopped. See Startup log.";
                if (current.view === name.toLowerCase() && !current.selected) selectConsole(current, "log");
                else showRouterStatus(current);
                continue;
            }
            const ready = routerReady.exec(line);
            if (!ready) continue;
            const name = ready[1];
            const view = name.toLowerCase();
            views.get(view).disabled = false;
            const other = view === "ze1" ? "Ze2" : "Ze1";
            if (current.failedRouters.has(other)) current.routerStatus = name + " is ready. " + other + " stopped.";
            else if (views.get(other.toLowerCase()).disabled) current.routerStatus = name + " is ready. Starting " + other + "…";
            else current.routerStatus = "Both routers are ready.";
            if (view === "ze1" && !current.selected) selectConsole(current, view);
            else showRouterStatus(current);
        }
    };
    const streamLog = stream => {
        let pending = "";
        return stream.pipeThrough(new TextDecoderStream()).pipeTo(new WritableStream({
            write(text) {
                if (session !== current) return;
                current.lastOutput = performance.now();
                if (current.quiet) {
                    current.quiet = false;
                    showRouterStatus(current);
                }
                const lines = (pending + text).split("\n");
                pending = lines.pop();
                appendLines(lines);
            },
            close() {
                if (pending) appendLines([pending]);
            }
        }), {signal});
    };
    const closeJob = () => { void job.close().catch(() => {}); };
    signal.addEventListener("abort", closeJob, {once: true});
    try {
        signal.throwIfAborted();
        await Promise.all([streamLog(job.stdout), streamLog(job.stderr), job.stdin.close()]);
        const result = await job.ended;
        if (result.type !== "exit" || result.code !== 0) {
            const reason = result.type === "exit" ? "exit code " + result.code : result.type;
            throw new Error("Router startup ended with " + reason + ". See the startup log.");
        }
    } catch (error) {
        closeJob();
        throw error;
    } finally {
        signal.removeEventListener("abort", closeJob);
    }
}

function disposeConsole(pane) {
    pane.resize?.disconnect();
    pane.flushed?.();
    if (pane.pty) void pane.pty.close().catch(() => {});
    pane.terminal?.dispose();
    pane.node.remove();
}

function finishConsole(current, pane, message) {
    if (session !== current || current.consoles.get(pane.view) !== pane || pane.closed) return;
    pane.closed = true;
    if (pane.terminal) pane.terminal.options.disableStdin = true;
    if (pane.pty) void pane.pty.close().catch(() => {});
    const button = views.get(pane.view);
    pane.notice = button.disabled ? message : message + " Select " + button.textContent + " to reconnect.";
    if (current.view === pane.view) showRouterStatus(current);
}

async function openConsole(current, pane) {
    const [{Terminal}, {FitAddon}] = await Promise.all([
        import("./vendor/xterm/xterm.mjs"),
        import("./vendor/xterm/addon-fit.mjs"),
        loadTerminalStyles()
    ]);
    const button = views.get(pane.view);
    if (session !== current || button.disabled) return;
    const colors = getComputedStyle(screen);
    const terminal = new Terminal({
        fontFamily: "ui-monospace, monospace",
        fontSize: 13,
        cursorBlink: true,
        screenReaderMode: true,
        disableStdin: true,
        theme: {
            background: colors.getPropertyValue("--term-bg").trim(),
            foreground: colors.getPropertyValue("--term-text").trim()
        }
    });
    pane.terminal = terminal;
    pane.fit = new FitAddon();
    terminal.loadAddon(pane.fit);
    const display = document.createElement("div");
    display.className = "router-lab-display";
    pane.node.append(display);
    terminal.open(display);
    const shell = pane.view === "shell";
    terminal.textarea.setAttribute("aria-label", button.textContent + ". Shift Escape returns to the console selector.");
    terminal.textarea.setAttribute("aria-describedby", "router-lab-status");
    terminal.attachCustomKeyEventHandler(event => {
        if (event.key !== "Escape" || !event.shiftKey) return true;
        if (event.type === "keydown") {
            event.preventDefault();
            (button.disabled ? views.get("log") : button).focus();
        }
        return false;
    });
    const fit = () => { if (!pane.node.hidden) pane.fit.fit(); };
    fit();
    terminal.onResize(({cols, rows}) => pane.pty?.resize(cols, rows));
    pane.resize = new ResizeObserver(fit);
    pane.resize.observe(display);

    const port = pane.view === "ze1" ? 2200 : 2222;
    const args = shell ? ["-i"] : ["cli", "--remote", "127.0.0.1:" + port, "--user", "lab"];
    const env = {ZE_SSH_HANDSHAKE_TIMEOUT: "90s"};
    if (!shell) env.ZE_SSH_PASSWORD = "lab";
    const pty = await current.vm.spawn(shell ? "/bin/sh" : "/usr/bin/ze", args, {
        env,
        cols: terminal.cols, rows: terminal.rows, term: "xterm-256color",
        timeout: 180000, signal: current.abort.signal
    });
    if (session !== current) {
        await pty.close();
        return;
    }
    pane.pty = pty;
    pty.resize(terminal.cols, terminal.rows);
    function writeInput(data) {
        if (current.view === pane.view && !pane.closed) {
            void pty.write(data).catch(error => finishConsole(current, pane, "Terminal input failed. " + error.message));
        }
    }
    terminal.onData(writeInput);
    terminal.onBinary(data => writeInput(Uint8Array.from(data, char => char.charCodeAt(0))));
    // A PTY merges stdout and stderr. Drain both even while hidden so the
    // operator can return to this console and read the client's diagnostics.
    await pty.output.pipeTo(new WritableStream({
        write(bytes) {
            if (session !== current || pane.closed) return;
            if (terminal.options.disableStdin) {
                terminal.options.disableStdin = false;
                pane.notice = "";
                if (current.view === pane.view) {
                    showRouterStatus(current);
                    if (document.activeElement === button || (!current.selected && document.activeElement === stop)) terminal.focus();
                }
            }
            return new Promise(resolve => {
                pane.flushed = resolve;
                terminal.write(bytes, () => {
                    pane.flushed = undefined;
                    resolve();
                });
            });
        }
    }), {signal: current.abort.signal});
    const result = await pty.ended;
    const message = result.type === "exit" ? "Session exited with code " + result.code + "." : "Session disconnected (" + result.type + ").";
    finishConsole(current, pane, message);
}

function selectConsole(current, view) {
    current.view = view;
    for (const [name, button] of views) button.setAttribute("aria-pressed", String(name === view));
    for (const pane of current.consoles.values()) pane.node.hidden = pane.view !== view;
    current.log.hidden = view !== "log";
    if (view === "log") {
        if (current.selected) current.log.focus({preventScroll: true});
    } else {
        let pane = current.consoles.get(view);
        if (!pane || pane.closed) {
            if (pane) disposeConsole(pane);
            const node = document.createElement("div");
            node.className = "router-lab-pane";
            screen.append(node);
            pane = {view, node, notice: "Opening " + views.get(view).textContent + "…"};
            current.consoles.set(view, pane);
            void openConsole(current, pane).catch(error => finishConsole(current, pane, error.message));
        } else {
            pane.fit?.fit();
            if (pane.pty) pane.terminal.focus();
        }
    }
    showRouterStatus(current);
}

for (const [view, button] of views) {
    button.addEventListener("click", () => {
        if (!session || button.disabled) return;
        session.selected = true;
        // A pointer click need not focus its button (Safari). Anchor focus
        // here so the first prompt can transfer it unless the visitor moves on.
        button.focus({preventScroll: true});
        selectConsole(session, view);
    });
}

async function pauseLab() {
    const current = session;
    if (!current || pause.disabled || pause.hidden) return;
    current.pausing = true;
    const previousStatus = current.routerStatus;
    pause.disabled = true;
    stop.disabled = true;
    current.routerStatus = "Saving the paused lab in this browser…";
    showRouterStatus(current);
    try {
        const {encodeSnapshot, gzipBlob} = await import("./router-lab/web.mjs");
        current.abort.signal.throwIfAborted();
        await current.vm.snapshot({
            commitTimeoutMs: 90000,
            async commit(snapshot, signal) {
                // WebKit can persist the bytes even when its object store
                // rejects file-backed blobs.
                const bytes = await (await gzipBlob([encodeSnapshot(snapshot)])).arrayBuffer();
                current.abort.signal.throwIfAborted();
                signal.throwIfAborted();
                const written = await snapshotRecord("readwrite", store => {
                    store.put(snapshotVersion, "version");
                    return store.put({version: snapshotVersion, bytes}, "current");
                });
                if (written !== "current") throw new Error("Snapshot storage is unavailable.");
            }
        });
        if (session !== current) return;
        end(current, "Lab paused.");
        consolePanel.hidden = true;
        intro.hidden = false;
        resume.hidden = false;
        resume.focus({preventScroll: true});
    } catch (error) {
        if (session !== current) return;
        if (current.exit) {
            end(current, "Linux stopped. " + current.exit.reason);
            return;
        }
        current.pausing = false;
        pause.disabled = false;
        stop.disabled = false;
        current.routerStatus = "Could not save the lab. " + error.message + " " + previousStatus;
        showRouterStatus(current);
    }
}

async function boot(resuming = false) {
    if (session) return;
    const current = {abort: new AbortController(), consoles: new Map(), failedRouters: new Set(), view: "log", routerStatus: "Loading the router lab…"};
    session = current;
    intro.hidden = true;
    consolePanel.hidden = false;
    const log = document.createElement("pre");
    log.className = "router-lab-log";
    log.setAttribute("aria-label", "Guest startup commands and output");
    log.tabIndex = 0;
    current.log = log;
    screen.replaceChildren(log);
    for (const [view, button] of views) {
        button.disabled = view !== "log";
        button.setAttribute("aria-pressed", String(view === "log"));
    }
    const started = performance.now();
    elapsed.textContent = "0s";
    elapsed.hidden = false;
    current.clock = setInterval(() => {
        elapsed.textContent = Math.floor((performance.now() - started) / 1000) + "s";
        if (current.lastOutput !== undefined && !current.quiet && performance.now() - current.lastOutput >= 45000) {
            current.quiet = true;
            showRouterStatus(current);
        }
    }, 1000);
    stop.classList.remove("can-restart");
    labelAction(stop, "Stop lab");
    pause.hidden = true;
    pause.disabled = false;
    showRouterStatus(current);
    stop.focus();
    try {
        const {createKernel, decodeSnapshot, gunzipIfNeeded} = await import("./router-lab/web.mjs");
        let restore;
        if (resuming) {
            current.routerStatus = "Reading the paused lab from this browser…";
            showRouterStatus(current);
            const saved = await savedSnapshot();
            if (!saved) throw new Error("The saved lab is unavailable. Restart for a fresh guest.");
            restore = decodeSnapshot(await gunzipIfNeeded(saved));
        }
        if (session !== current) return;
        const vm = await createKernel({
            worker: true,
            cpus: Number(start.dataset.cpus),
            memoryMiB: Number(start.dataset.memoryMib),
            memoryFallbackMiB: [],
            kernel: imageDigest ? new URL("./router-lab/unkernel.wasm?v=" + imageDigest, import.meta.url).href : undefined,
            restore,
            transferRestore: resuming,
            signal: current.abort.signal,
            onProgress(event) {
                if (session !== current) return;
                if (event.stage === "download") {
                    current.routerStatus = "Loading the Linux image… " + Math.floor(event.loaded / 1048576) + " MiB";
                } else if (event.stage === "start") {
                    current.routerStatus = resuming ? "Resuming Linux…" : "Booting Linux…";
                }
                showRouterStatus(current);
            }
        });
        if (session !== current) {
            await vm.stop();
            return;
        }
        current.vm = vm;
        const activeCPUs = vm.stats?.().cpus;
        if (activeCPUs) {
            appendStartupResult(current.log, "Linux " + (resuming ? "resumed" : "booted") + " with " + activeCPUs + " vCPU and " + vm.memoryMiB + " MiB of RAM.");
        }
        void vm.exited.then(result => {
            current.exit = result;
            if (!current.pausing) end(current, "Linux stopped. " + result.reason);
        });
        views.get("shell").disabled = false;
        try {
            await startRouters(current, current.abort.signal);
        } catch (error) {
            if (session !== current) return;
            stopClock(current);
            current.quiet = false;
            const failed = Array.from(current.failedRouters).join(" and ");
            current.routerStatus = (failed ? failed + " stopped. " : "") + error.message + " Use Linux shell to inspect the guest.";
            showRouterStatus(current);
            return;
        }
        const canPause = typeof vm.snapshot === "function" && await snapshotDB;
        if (session !== current) return;
        current.lastOutput = undefined;
        current.quiet = false;
        stopClock(current);
        current.routerStatus = "Both routers are ready.";
        showRouterStatus(current);
        pause.hidden = !canPause;
        const command = ports.querySelector("[data-helper-command]");
        command.textContent = location.origin === "https://ze-software.net"
            ? "python3 ze-lab-ports.py"
            : "python3 ze-lab-ports.py --origin " + location.origin;
        const pair = ports.querySelector("[data-pair]");
        pair.disabled = true;
        ports.querySelector("[data-port-status]").textContent = "";
        ports.querySelector("[data-port-links]").hidden = true;
        const loadPorts = async () => {
            if (!ports.open) return;
            ports.removeEventListener("toggle", loadPorts);
            try {
                const {attachLabPorts} = await import("./router-lab-ports.js?v=4");
                if (session !== current) return;
                pair.disabled = false;
                attachLabPorts(vm, ports, current.abort.signal);
            } catch (error) {
                if (session === current) {
                    ports.querySelector("[data-port-status]").textContent = "Local port controls could not load. Close and reopen to retry.";
                    ports.addEventListener("toggle", loadPorts, {signal: current.abort.signal});
                }
            }
        };
        ports.addEventListener("toggle", loadPorts, {signal: current.abort.signal});
        ports.hidden = false;
    } catch (error) {
        end(current, "The lab could not continue. " + error.message);
    }
}

start.disabled = start.dataset.imageReady !== "true";
void hasSavedSnapshot().then(saved => { resume.hidden = !saved || start.disabled; }).catch(() => {});
start.addEventListener("click", () => void boot());
resume.addEventListener("click", () => void boot(true));
pause.addEventListener("click", pauseLab);
stop.addEventListener("click", () => {
    if (session) end(session, "Lab stopped. Restart for a fresh guest.");
    else void boot();
});
window.addEventListener("pagehide", () => {
    if (session) end(session, "Lab stopped. Restart for a fresh guest.");
});
