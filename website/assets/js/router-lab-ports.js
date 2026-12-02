const helperOrigin = "http://127.0.0.1:8921";
const chunkSize = 32 * 1024;
const maxPendingLine = 46 * 1024;
const maxQueuedWrites = 128;
const guestPorts = new Set([2200, 2222, 8443]);

function encodeBase64(bytes) {
    let binary = "";
    for (let offset = 0; offset < bytes.length; offset += 4096) {
        binary += String.fromCharCode(...bytes.subarray(offset, offset + 4096));
    }
    return btoa(binary);
}

function decodeBase64(text) {
    const binary = atob(text);
    const bytes = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
    return bytes;
}

// Each TCP connection has independent read and write halves. One outstanding
// chunk per direction keeps a slow client from buffering the rest of a stream.
function forwardGuestPorts(vm, emit) {
    const flows = new Map();

    function close(flow, notify = true) {
        if (flows.get(flow.id) !== flow) return;
        flows.delete(flow.id);
        flow.cancel.abort();
        flow.ack?.();
        flow.reader?.cancel().catch(() => {});
        flow.writer?.abort().catch(() => {});
        if (notify) emit({type: "close", id: flow.id});
    }

    function finish(flow) {
        if (!flow.guestFin || !flow.localFin || flows.get(flow.id) !== flow) return;
        flows.delete(flow.id);
        flow.reader.releaseLock();
        flow.writer.releaseLock();
    }

    async function readGuest(flow) {
        while (flows.get(flow.id) === flow) {
            const {value, done} = await flow.reader.read();
            if (flows.get(flow.id) !== flow) return;
            if (done) {
                emit({type: "fin", id: flow.id});
                flow.guestFin = true;
                finish(flow);
                return;
            }
            for (let offset = 0; offset < value.length; offset += chunkSize) {
                const data = value.slice(offset, offset + chunkSize);
                const received = new Promise(resolve => { flow.ack = resolve; });
                emit({type: "data", id: flow.id, data});
                await received;
                if (flows.get(flow.id) !== flow) return;
            }
        }
    }

    async function connect(flow, number) {
        const socket = await vm.connect(number, {signal: flow.cancel.signal});
        if (flows.get(flow.id) !== flow) {
            await socket.close();
            return;
        }
        flow.reader = socket.readable.getReader();
        flow.writer = socket.writable.getWriter();
        socket.closed.then(reason => {
            if (reason === "reset") close(flow);
        }).catch(() => close(flow));
        readGuest(flow).catch(() => close(flow));
    }

    async function writeGuest(flow, message) {
        if (flow.writing || flow.localFin) {
            close(flow);
            return;
        }
        const {type, data} = message;
        if (type === "data" && (!(data instanceof Uint8Array) || !data.byteLength || data.byteLength > chunkSize)) {
            close(flow);
            return;
        }
        flow.writing = true;
        // The native client can send its first bytes before vm.connect returns.
        await flow.ready;
        if (flows.get(flow.id) !== flow) return;
        if (type === "fin") {
            await flow.writer.close();
            flow.localFin = true;
            finish(flow);
        } else {
            await flow.writer.write(data);
            if (flows.get(flow.id) === flow) emit({type: "ack", id: flow.id});
        }
        flow.writing = false;
    }

    function receive(message) {
        const {type, id} = message;
        if (typeof id !== "string" || !id.length || id.length > 128) return;
        const flow = flows.get(id);
        if (type === "open") {
            if (flow) {
                close(flow);
                return;
            }
            if (!guestPorts.has(message.port) || flows.size >= 32) {
                emit({type: "close", id});
                return;
            }
            const next = {id, cancel: new AbortController()};
            flows.set(id, next);
            next.ready = connect(next, message.port).catch(() => close(next));
        } else if (flow) {
            if (type === "data" || type === "fin") {
                writeGuest(flow, message).catch(() => close(flow));
            } else if (type === "ack" && flow.ack) {
                const ack = flow.ack;
                flow.ack = null;
                ack();
            } else if (type === "close") {
                close(flow, false);
            }
        }
    }

    function stop() {
        for (const flow of flows.values()) close(flow, false);
    }
    return {receive, stop};
}

export function attachLabPorts(vm, root, signal, baseOrigin = helperOrigin) {
    const pair = root.querySelector("[data-pair]");
    const input = root.querySelector("[data-token]");
    const ze1Input = root.querySelector("[data-ze1-port]");
    const ze2Input = root.querySelector("[data-ze2-port]");
    const ze1Command = root.querySelector("[data-ze1-ssh]");
    const ze2Command = root.querySelector("[data-ze2-ssh]");
    const httpsLink = root.querySelector("[data-port-links] a");
    const status = root.querySelector("[data-port-status]");
    const links = root.querySelector("[data-port-links]");
    const initialLabel = pair.textContent;
    const defaultHttpsHref = httpsLink?.href || "https://127.0.0.1:8443/";
    let current;
    let disposed = false;

    function disconnect(message) {
        const session = current;
        current = null;
        if (session) {
            clearTimeout(session.timeout);
            session.forward?.stop();
            session.abort.abort();
            if (session.secret) {
                fetch(baseOrigin + "/disconnect", {
                    method: "POST",
                    headers: {Authorization: "Bearer " + session.secret},
                    body: "",
                    keepalive: true
                }).catch(() => {});
            }
        }
        pair.textContent = initialLabel;
        input.disabled = false;
        ze1Input.disabled = false;
        ze2Input.disabled = false;
        links.hidden = true;
        ze1Command.textContent = "";
        ze2Command.textContent = "";
        if (httpsLink) httpsLink.href = defaultHttpsHref;
        status.textContent = message;
    }

    async function sendGuest(session, event) {
        const {type, id, data} = event;
        if (typeof id !== "string" || !["data", "ack", "fin", "close"].includes(type)) {
            throw new Error("Invalid guest message.");
        }
        const message = {type, id};
        if (type === "data") {
            if (!(data instanceof Uint8Array) || !data.byteLength || data.byteLength > chunkSize) {
                throw new Error("Invalid guest data length.");
            }
            message.data = encodeBase64(data);
        }
        const response = await fetch(baseOrigin + "/messages", {
            method: "POST",
            headers: {
                Authorization: "Bearer " + session.secret,
                "Content-Type": "application/json"
            },
            body: JSON.stringify(message),
            signal: session.abort.signal
        });
        if (!response.ok) throw new Error("The companion rejected a guest message.");
    }

    function enqueueGuest(session, event) {
        if (current !== session || !session.secret) return;
        if (++session.queued > maxQueuedWrites) {
            disconnect("The guest sent too many pending messages. Pair again.");
            return;
        }
        session.writes = session.writes
            .then(() => (current === session ? sendGuest(session, event) : undefined))
            .catch(error => {
                if (current === session) disconnect("Port forwarding stopped. " + error.message);
            })
            .finally(() => {
                session.queued--;
            });
    }

    async function connect(session, token) {
        session.timeout = setTimeout(() => {
            if (current === session) {
                disconnect("Pairing timed out. Check that the local helper is running and its --origin matches this page.");
            }
        }, 30000);
        try {
            const response = await fetch(baseOrigin + "/stream", {
                headers: {
                    Authorization: "Bearer " + token,
                    "X-Ze1-Port": String(session.ze1Port),
                    "X-Ze2-Port": String(session.ze2Port)
                },
                signal: session.abort.signal
            });
            if (current !== session) return;
            if (!response.ok) {
                const detail = (await response.text()).trim();
                if (current === session) {
                    disconnect(detail || "The pairing token was rejected. Use the token in your terminal.");
                }
                return;
            }
            const secret = response.headers.get("X-Ze-Session");
            if (!secret) {
                disconnect("Missing companion session. Update ze-lab-ports.py and pair again.");
                return;
            }
            const rawHttpsPort = response.headers.get("X-Ze-Https-Port");
            const parsedHttpsPort = rawHttpsPort ? Number(rawHttpsPort) : 8443;
            const httpsPort = Number.isInteger(parsedHttpsPort) && parsedHttpsPort >= 1 && parsedHttpsPort <= 65535
                ? parsedHttpsPort : 8443;

            clearTimeout(session.timeout);
            session.secret = secret;
            session.connected = true;
            session.forward = forwardGuestPorts(vm, event => enqueueGuest(session, event));
            input.value = "";
            ze1Command.textContent = "ssh -p " + session.ze1Port + " lab@127.0.0.1";
            ze2Command.textContent = "ssh -p " + session.ze2Port + " lab@127.0.0.1";
            if (httpsLink) httpsLink.href = "https://127.0.0.1:" + httpsPort + "/";
            links.hidden = false;
            pair.textContent = "Disconnect local ports";
            status.textContent = "Connected. Keep this tab and the Python helper running while using Ze1 and Ze2.";

            const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
            let pending = "";
            while (current === session) {
                const {value, done} = await reader.read();
                if (current !== session) return;
                if (done) {
                    disconnect("The helper disconnected. Pair again with the token in your terminal.");
                    return;
                }
                pending += value;
                let end;
                while ((end = pending.indexOf("\n")) !== -1) {
                    const line = pending.slice(0, end);
                    pending = pending.slice(end + 1);
                    if (!line) continue; // The companion checks idle connections with a blank line.
                    const message = JSON.parse(line);
                    if (message.type === "data") {
                        message.data = decodeBase64(message.data);
                    }
                    session.forward.receive(message);
                }
                if (pending.length > maxPendingLine) {
                    disconnect("The companion sent an oversized message. Pair again.");
                    return;
                }
            }
        } catch (error) {
            if (current !== session) return;
            if (!session.connected) {
                const hint = location.origin === "https://ze-software.net"
                    ? "python3 ze-lab-ports.py"
                    : "python3 ze-lab-ports.py --origin " + location.origin;
                disconnect("Could not reach the local helper on 127.0.0.1:8921. Start it with " + hint + " and pair again.");
                return;
            }
            disconnect("Port forwarding stopped. " + error.message);
        }
    }

    function start() {
        if (current) {
            disconnect("Local ports disconnected.");
            return;
        }
        const token = input.value.trim();
        if (!/^[A-Za-z0-9_-]{43}$/.test(token)) {
            status.textContent = "Enter the pairing token printed by the local helper.";
            input.focus();
            return;
        }
        const ze1Port = ze1Input.valueAsNumber;
        const ze2Port = ze2Input.valueAsNumber;
        for (const field of [ze1Input, ze2Input]) {
            const port = field.valueAsNumber;
            if (!Number.isInteger(port) || port < 1 || port > 65535 || port === 8921) {
                status.textContent = "Choose an SSH port from 1 through 65535. Port 8921 is reserved for pairing.";
                field.focus();
                return;
            }
        }
        if (ze1Port === ze2Port) {
            status.textContent = "Choose a different SSH port for each router.";
            ze2Input.focus();
            return;
        }
        const session = {
            abort: new AbortController(),
            ze1Port,
            ze2Port,
            queued: 0,
            writes: Promise.resolve(),
            connected: false,
            secret: ""
        };
        current = session;
        input.disabled = true;
        ze1Input.disabled = true;
        ze2Input.disabled = true;
        pair.textContent = "Cancel pairing";
        status.textContent = "Connecting to the local helper…";
        void connect(session, token);
    }

    function dispose() {
        if (disposed) return;
        disposed = true;
        pair.removeEventListener("click", start);
        signal.removeEventListener("abort", dispose);
        disconnect("");
        input.value = "";
        pair.disabled = true;
    }

    if (signal.aborted) {
        dispose();
        return dispose;
    }
    links.hidden = true;
    pair.disabled = false;
    pair.addEventListener("click", start);
    signal.addEventListener("abort", dispose, {once: true});
    return dispose;
}
