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
const transfer = panel.querySelector("#router-lab-transfer");
const progress = transfer.querySelector("progress");
const amount = transfer.querySelector("span");
const screen = panel.querySelector("#router-lab-terminal");
const ports = document.querySelector("#router-lab-ports");
const elapsed = panel.querySelector("#router-lab-elapsed");
const guideTabs = Array.from(document.querySelectorAll(".lab-guide-tabs [role=tab]"));
const routerReady = /^(Ze[12]) is ready\.$/;
const startupTrace = /^\[\d{2}:\d{2}:\d{2} UTC\] \+ /;
// The launcher's download lines (third_party/unkernel/ze-lab.sh) are expected too.
const startupNotice = /^(?:created live store: |Starting ze with config: |web UI default: |web server listening on |Ze running\. |Both routers are ready\.$|Downloaded |Verified |Unpacked |Ze version: |Ze is already downloaded)/;
const zeInstalled = /^(?:Ze version: |Ze is already downloaded)/;
// Ze uses both slog's ISO timestamp and the standard logger's UTC date and time.
const zeLogHeader = /^(?:time=\d{4}-\d{2}-\d{2}T(\d{2}:\d{2}:\d{2})(?:\.\d+)?Z|\d{4}\/\d{2}\/\d{2} (\d{2}:\d{2}:\d{2})) (?=(?:level=)?([A-Z]+)\b)/;
// The nightly site the site build names (internal/le/site, nightlyBaseURL):
// the lab build's and Ze's descriptors, the emulator SDK and the image all
// come from there, and the guest's one mapped host name is answered from it.
const nightlyBase = start.dataset.nightlyBase;
const nightlyHost = start.dataset.nightlyHost;
const labDescriptorURL = new URL("router-lab/build.json", nightlyBase).href;
const zeDescriptorURL = new URL("ze/build.json", nightlyBase).href;
// The two Ze files the guest downloads at start, under the names
// third_party/unkernel/nightly.py publishes (ZE_LAB_ARCHIVE, ZE_LAB_CONFIGS):
// the router lab's stripped arm64 archive, not the preview's full one.
// TestNightlyHostNameAgrees compares zeArchive with nightly.py.
const zeArchive = "ze-linux-arm64-lab.tar.gz";
const labConfigsArchive = "ze-lab-configs.tar.gz";
const download = intro.querySelector("#router-lab-download");
const sizeBar = sizes?.querySelector(".router-lab-download-bar");
const sizeCells = new Map(Array.from(sizes ? sizes.querySelectorAll("[data-router-lab-size]") : [], cell => [cell.dataset.routerLabSize, cell]));
const hex64 = /^[0-9a-f]{64}$/;
// The lab build the page read at load. Resume is offered only once it is read.
let labBuild;

function positiveBytes(value) {
    return Number.isSafeInteger(value) && value > 0;
}

// A path of the descriptor that stays inside its build directory.
function inBuildDirectory(path, lab) {
    return typeof path === "string" && path.startsWith(lab["build-directory"] + "/") &&
        !path.split("/").some(part => part === "" || part === "." || part === "..");
}

function labBuildProblem(lab) {
    if (!hex64.test(lab?.version)) return "names no lab build identity";
    if (lab["build-directory"] !== lab.version.slice(0, 12)) return "names no build directory for its lab build";
    const image = lab.image;
    if (!hex64.test(image?.sha256) || !inBuildDirectory(image.path, lab)) return "names no image in its build directory";
    if (!inBuildDirectory(lab.sdk?.entry, lab)) return "names no SDK entry module in its build directory";
    for (const bytes of [image["kernel-bytes"], image["filesystem-bytes"], image["base-archive-bytes"], lab.sdk.bytes]) {
        if (!positiveBytes(bytes)) return "lacks the size of a part of the lab build";
    }
}

function zeFile(ze, name) {
    return Array.isArray(ze?.files) ? ze.files.find(file => file?.name === name) : undefined;
}

function zeBuildProblem(ze) {
    for (const name of [zeArchive, labConfigsArchive]) {
        if (!positiveBytes(zeFile(ze, name)?.bytes)) return "lists no size for " + name;
    }
    if (!positiveBytes(ze["ze-binary-bytes"]) || !positiveBytes(ze["lab-config-bytes"])) return "lacks the unpacked size of Ze or of its configurations";
}

// Read a descriptor of the nightly site afresh, or say which address failed.
async function readDescriptor(url, problemOf, signal) {
    let response;
    try {
        response = await fetch(url, {cache: "no-cache", signal});
    } catch (error) {
        throw new Error(url + " did not answer (" + error.message + ").");
    }
    if (!response.ok) throw new Error(url + " answered HTTP " + response.status + ".");
    let descriptor;
    try {
        descriptor = await response.json();
    } catch (error) {
        throw new Error(url + " is not a build descriptor (" + error.message + ").");
    }
    const problem = problemOf(descriptor);
    if (problem) throw new Error(url + " " + problem + ".");
    return descriptor;
}

// A saved VM holds the kernel's memory and the SDK's device state, so it
// resumes only on the lab build (SDK and image) and the VM size that saved it.
function snapshotKey(lab) {
    return [lab.version, lab.image.sha256, start.dataset.cpus, start.dataset.memoryMib].join("/");
}

// Every size the card shows, downloads and unpacked sizes alike, is in
// megabytes to two decimals, rounded up: a file that holds a byte never reads
// 0.00 MB, and the estimate is never below what is downloaded.
function hundredthsMB(bytes) {
    return Math.floor((bytes + 9999) / 10000);
}

function formatMB(hundredths) {
    return Math.floor(hundredths / 100) + "." + String(hundredths % 100).padStart(2, "0") + " MB";
}

function setSize(part, text) {
    const cell = sizeCells.get(part);
    if (cell) cell.textContent = text;
}

// Fill the start card: every row to hundredths of a megabyte, and each
// subtotal and the total from the displayed amounts, so they agree. The
// browser downloads the image and the SDK before Linux boots; the guest
// downloads Ze and its configurations once Linux runs.
function showSizes(lab, ze) {
    const parts = {
        kernel: lab.image["kernel-bytes"],
        filesystem: lab.image["filesystem-bytes"],
        browser: lab.sdk.bytes + Number(sizes.dataset.terminalBytes),
        "ze-archive": zeFile(ze, zeArchive).bytes,
        "configs-archive": zeFile(ze, labConfigsArchive).bytes
    };
    const shown = Object.fromEntries(Object.entries(parts).map(([part, bytes]) => [part, hundredthsMB(bytes)]));
    const sum = (...names) => names.reduce((total, name) => total + shown[name], 0);
    const subtotals = {
        image: sum("kernel", "filesystem"),
        "before-boot": sum("kernel", "filesystem", "browser"),
        "after-boot": sum("ze-archive", "configs-archive")
    };
    const total = subtotals["before-boot"] + subtotals["after-boot"];
    for (const [part, hundredths] of Object.entries({...shown, ...subtotals, total})) setSize(part, formatMB(hundredths));
    setSize("ze-binary", formatMB(hundredthsMB(ze["ze-binary-bytes"])));
    setSize("base", formatMB(hundredthsMB(lab.image["base-archive-bytes"])));
    setSize("configs", formatMB(hundredthsMB(ze["lab-config-bytes"])));
    // The bar is proportional to the displayed amounts, in hundredths of a
    // megabyte: a byte count serializes as an exponent once it is large.
    sizeBar.style.gridTemplateColumns = Object.values(shown).map(hundredths => hundredths + "fr").join(" ");
    download.textContent = "About " + formatMB(total) + " to download";
}

function showUnavailable(problem) {
    for (const cell of sizeCells.values()) cell.textContent = "Unavailable";
    sizeBar?.removeAttribute("style");
    download.textContent = "The download size is unavailable: " + problem +
        " The lab cannot start until the nightly site answers. Reload this page to try again.";
}

const snapshotDB = window.indexedDB ? new Promise((resolve, reject) => {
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

async function savedSnapshot(key) {
    const saved = await snapshotRecord("readonly", store => store.get("current"));
    if (saved?.version === key) return saved.bytes;
}

async function hasSavedSnapshot(key) {
    const version = await snapshotRecord("readonly", store => store.get("version"));
    return version === key;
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
    stopTransfer(current);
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

function startupActivity(current) {
    current.lastOutput = performance.now();
    if (current.quiet) {
        current.quiet = false;
        showRouterStatus(current);
    }
}

// The network bridge omits Content-Length. Measure the file wget is writing
// in Linux, so even a cached response only advances as the guest receives it.
function startTransfer(current, path) {
    current.routerStatus = "Downloading Ze";
    showRouterStatus(current);
    transfer.hidden = false;
    progress.removeAttribute("value");
    amount.textContent = "";
    current.transfer = new AbortController();
    const {signal} = current.transfer;
    // A new nightly may have replaced the one on the start card.
    let total, lastBytes = 0;
    readDescriptor(zeDescriptorURL, zeBuildProblem, signal).then(ze => {
        total = zeFile(ze, zeArchive).bytes;
    }).catch(() => {
        // The byte count alone still works without a total.
        total = undefined;
    });

    async function sample() {
        let result;
        try {
            result = await current.vm.exec("stat", ["-c", "%s", path], {signal, timeout: 3000});
        } catch {
            // The guest can stop or be busy. Only the launcher decides if wget failed.
        }
        if (signal.aborted) return;
        const bytes = result?.exitCode === 0 ? Number(result.stdout) : undefined;
        if (positiveBytes(bytes)) {
            if (bytes > lastBytes) startupActivity(current);
            lastBytes = bytes;
            const received = formatMB(hundredthsMB(bytes));
            if (total && bytes <= total) {
                progress.max = total;
                progress.value = bytes;
                amount.textContent = Math.floor(bytes * 100 / total) + "% · " + received + " of " + formatMB(hundredthsMB(total));
            } else {
                progress.removeAttribute("value");
                amount.textContent = received;
            }
        }
        current.sampleTimer = setTimeout(sample, 400);
    }
    void sample();
}

function stopTransfer(current) {
    current.transfer?.abort();
    clearTimeout(current.sampleTimer);
    transfer.hidden = true;
}

async function startRouters(current, signal) {
    current.routerStatus = "Downloading Ze from the nightly site…";
    current.lastOutput = performance.now();
    showRouterStatus(current);
    // The shell traces the invocation and merges the two output streams so
    // the browser sees commands and their results in the order Linux wrote them.
    // Three minutes covered starting the two daemons. The launcher now first
    // downloads about 40 MB, unpacks a binary of over 100 MB on the emulated
    // CPU and runs `ze version`, which a slow connection and machine can
    // stretch to several minutes more, so the job gets seven minutes.
    const job = await current.vm.spawn("/bin/sh", ["-c", 'exec 2>&1; PS4="[$(date -u +%H:%M:%S) UTC] + "; set -x; exec /usr/bin/ze-lab start'], {
        pty: false, timeout: 420000, signal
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
            if (startupTrace.test(line) && line.includes(" + wget ")) {
                const path = / -O (\S+) /.exec(line)?.[1];
                if (path?.endsWith("/" + zeArchive)) startTransfer(current, path);
            }
            if (line.startsWith("Downloaded " + zeArchive + " ")) {
                stopTransfer(current);
                current.routerStatus = "Downloading router configurations…";
                showRouterStatus(current);
            }
            if (line.startsWith("Downloaded " + labConfigsArchive + " ")) {
                current.routerStatus = "Checking and unpacking Ze…";
                showRouterStatus(current);
            }
            if (zeInstalled.test(line)) {
                current.routerStatus = "Starting Ze1…";
                showRouterStatus(current);
                continue;
            }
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
                startupActivity(current);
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
        const {encodeSnapshot, gzipBlob} = current.sdk;
        current.abort.signal.throwIfAborted();
        await current.vm.snapshot({
            commitTimeoutMs: 90000,
            async commit(snapshot, signal) {
                // WebKit can persist the bytes even when its object store
                // rejects file-backed blobs.
                const bytes = await (await gzipBlob([encodeSnapshot(snapshot)])).arrayBuffer();
                current.abort.signal.throwIfAborted();
                signal.throwIfAborted();
                // Saved under the key of the lab build this VM runs.
                const written = await snapshotRecord("readwrite", store => {
                    store.put(current.snapshotKey, "version");
                    return store.put({version: current.snapshotKey, bytes}, "current");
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
    setExpanded(true);
    stop.focus({preventScroll: true});
    panel.scrollIntoView({block: "center", behavior: "instant"});
    try {
        // The lab build is read again: a deployment since page load replaces
        // the build directory, and only the one it names now is served.
        let lab;
        try {
            lab = await readDescriptor(labDescriptorURL, labBuildProblem);
        } catch (error) {
            throw new Error("The lab build could not be read: " + error.message + " Press Restart lab to try again.");
        }
        if (session !== current) return;
        current.snapshotKey = snapshotKey(lab);
        const buildDirectory = new URL("router-lab/" + lab["build-directory"] + "/", nightlyBase).href;
        const sdkURL = new URL("router-lab/" + lab.sdk.entry, nightlyBase).href;
        try {
            current.sdk = await import(sdkURL);
        } catch (error) {
            throw new Error("The lab code " + sdkURL + " could not be loaded (" + error.message +
                "). The nightly site may have published a new lab build while it loaded. Press Restart lab to load it.");
        }
        if (session !== current) return;
        const {createKernel, decodeSnapshot, gunzipIfNeeded} = current.sdk;
        let restore;
        if (resuming) {
            if (current.snapshotKey !== snapshotKey(labBuild)) {
                throw new Error("The nightly site now serves another lab build, and a paused lab resumes only on the build that saved it. Restart for a fresh guest.");
            }
            current.routerStatus = "Reading the paused lab from this browser…";
            showRouterStatus(current);
            const saved = await savedSnapshot(current.snapshotKey);
            if (!saved) throw new Error("The saved lab is unavailable. Restart for a fresh guest.");
            try {
                restore = decodeSnapshot(await gunzipIfNeeded(saved));
            } catch (error) {
                throw new Error(error.message + " (lab build " + buildDirectory + ")");
            }
        }
        if (session !== current) return;
        let vm;
        try {
            vm = await createKernel({
                worker: true,
                cpus: Number(start.dataset.cpus),
                memoryMiB: Number(start.dataset.memoryMib),
                memoryFallbackMiB: [],
                kernel: new URL("router-lab/" + lab.image.path, nightlyBase).href,
                // The guest's one network destination: plain HTTP to the
                // nightly host name, answered by the browser from the nightly
                // site. No wisp server, so every other name is refused at once.
                net: {kind: "net", backend: {kind: "wisp", servers: [], routes: {[nightlyHost]: nightlyBase}}},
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
        } catch (error) {
            throw new Error(error.message + " (lab build " + buildDirectory + ")");
        }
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

// Read both descriptors and fill the card. Start lab stays disabled until
// they are read, and is enabled only after Resume is decided, so an enabled
// Start lab means the page has settled whether a paused lab can resume.
async function readNightly() {
    let lab;
    try {
        const [labRead, zeRead] = await Promise.all([
            readDescriptor(labDescriptorURL, labBuildProblem),
            readDescriptor(zeDescriptorURL, zeBuildProblem)
        ]);
        showSizes(labRead, zeRead);
        lab = labRead;
    } catch (error) {
        showUnavailable(error.message);
        return;
    }
    labBuild = lab;
    const saved = await hasSavedSnapshot(snapshotKey(lab)).catch(() => false);
    if (session) return;
    resume.hidden = !saved;
    start.disabled = false;
}

start.disabled = true;
if (start.dataset.labReady === "true") void readNightly();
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
