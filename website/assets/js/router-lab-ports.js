const helperOrigin = "http://127.0.0.1:8921";
const chunkSize = 32 * 1024;
const guestPorts = new Set([2200, 2222, 8443]);

// Each TCP connection has independent read and write halves. One outstanding
// chunk per direction keeps a slow client from buffering the rest of a stream.
function forwardGuestPorts(vm, port) {
    const flows = new Map();

    function close(flow, notify = true) {
        if (flows.get(flow.id) !== flow) return;
        flows.delete(flow.id);
        flow.cancel.abort();
        flow.ack?.();
        flow.reader?.cancel().catch(() => {});
        flow.writer?.abort().catch(() => {});
        if (notify) port.postMessage({type: "close", id: flow.id});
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
                port.postMessage({type: "fin", id: flow.id});
                flow.guestFin = true;
                finish(flow);
                return;
            }
            for (let offset = 0; offset < value.length; offset += chunkSize) {
                const data = value.slice(offset, offset + chunkSize).buffer;
                const received = new Promise(resolve => { flow.ack = resolve; });
                port.postMessage({type: "data", id: flow.id, data}, [data]);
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
        if (type === "data" && (!(data instanceof ArrayBuffer) || !data.byteLength || data.byteLength > chunkSize)) {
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
            await flow.writer.write(new Uint8Array(data));
            if (flows.get(flow.id) === flow) port.postMessage({type: "ack", id: flow.id});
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
                port.postMessage({type: "close", id});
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

export function attachLabPorts(vm, root, signal) {
    const pair = root.querySelector("[data-pair]");
    const input = root.querySelector("[data-token]");
    const ze1Input = root.querySelector("[data-ze1-port]");
    const ze2Input = root.querySelector("[data-ze2-port]");
    const ze1Command = root.querySelector("[data-ze1-ssh]");
    const ze2Command = root.querySelector("[data-ze2-ssh]");
    const status = root.querySelector("[data-port-status]");
    const links = root.querySelector("[data-port-links]");
    const initialLabel = pair.textContent;
    let current;
    let disposed = false;

    function disconnect(message, closePendingWindow = false) {
        const session = current;
        current = null;
        if (session) {
            clearInterval(session.watch);
            clearTimeout(session.timeout);
            session.forward?.stop();
            if (session.port) {
                session.port.onmessage = null;
                session.port.postMessage({type: "disconnected"});
                session.port.close();
            } else if (closePendingWindow) {
                session.popup.close();
            }
        }
        pair.textContent = initialLabel;
        input.disabled = false;
        ze1Input.disabled = false;
        ze2Input.disabled = false;
        links.hidden = true;
        ze1Command.textContent = "";
        ze2Command.textContent = "";
        status.textContent = message;
    }

    function handshake(event) {
        const session = current;
        if (!session || session.port || event.origin !== helperOrigin ||
            event.source !== session.popup || event.data !== "ze-lab-port-ready") return;
        const channel = new MessageChannel();
        session.port = channel.port1;
        session.port.onmessageerror = () => {
            if (current === session) disconnect("The helper connection failed. Pair again.");
        };
        session.port.onmessage = ({data}) => {
            if (current !== session || !data || typeof data !== "object") return;
            if (data.type === "disconnected") {
                const fallback = "The helper disconnected. Check its window, then pair again with the token in your terminal.";
                disconnect(typeof data.message === "string" && data.message.trim() ? data.message : fallback);
            } else if (data.type === "paired" && !session.forward) {
                if (data.ze1Port !== session.ze1Port || data.ze2Port !== session.ze2Port) {
                    disconnect("The helper did not confirm the requested SSH ports. Check the helper and pair again.");
                    return;
                }
                clearTimeout(session.timeout);
                session.forward = forwardGuestPorts(vm, session.port);
                input.value = "";
                ze1Command.textContent = "ssh -p " + data.ze1Port + " lab@127.0.0.1";
                ze2Command.textContent = "ssh -p " + data.ze2Port + " lab@127.0.0.1";
                links.hidden = false;
                pair.textContent = "Disconnect local ports";
                status.textContent = "Connected. Keep the helper window open while using Ze1 and Ze2.";
            } else {
                session.forward?.receive(data);
            }
        };
        try {
            session.popup.postMessage({
                type: "ze-lab-port-pair",
                ze1Port: session.ze1Port,
                ze2Port: session.ze2Port
            }, helperOrigin, [channel.port2]);
        } catch {
            channel.port2.close();
            disconnect("The helper window could not connect. Pair again.");
        }
    }

    function start() {
        if (current) {
            disconnect("Local ports disconnected.", true);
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
            if (!Number.isInteger(port) || port < 1 || port > 65535 || port === 8443 || port === 8921) {
                status.textContent = "Choose an SSH port from 1 through 65535. Ports 8443 and 8921 are reserved for HTTPS and pairing.";
                field.focus();
                return;
            }
        }
        if (ze1Port === ze2Port) {
            status.textContent = "Choose a different SSH port for each router.";
            ze2Input.focus();
            return;
        }
        const popup = window.open(helperOrigin + "/#" + token, "_blank");
        if (!popup) {
            status.textContent = "Allow the helper window to open, then connect again.";
            return;
        }
        const session = {popup, ze1Port, ze2Port};
        current = session;
        input.disabled = true;
        ze1Input.disabled = true;
        ze2Input.disabled = true;
        pair.textContent = "Cancel pairing";
        status.textContent = "Waiting for the local helper to authenticate…";
        session.watch = setInterval(() => {
            if (current === session && popup.closed) disconnect("The helper window closed. Pair again to reconnect.");
        }, 1000);
        session.timeout = setTimeout(() => {
            if (current === session) disconnect("Pairing timed out. Check the helper window and the origin in its command.");
        }, 30000);
    }

    function dispose() {
        if (disposed) return;
        disposed = true;
        window.removeEventListener("message", handshake);
        pair.removeEventListener("click", start);
        signal.removeEventListener("abort", dispose);
        disconnect("", true);
        input.value = "";
        pair.disabled = true;
    }

    if (signal.aborted) {
        dispose();
        return dispose;
    }
    links.hidden = true;
    pair.disabled = false;
    window.addEventListener("message", handshake);
    pair.addEventListener("click", start);
    signal.addEventListener("abort", dispose, {once: true});
    return dispose;
}
