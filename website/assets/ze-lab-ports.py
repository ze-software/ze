#!/usr/bin/env python3
"""Connect to Ze1 and Ze2 in the browser lab. It runs one Linux VM with two Ze processes.

Run python3 ze-lab-ports.py, then paste its token into the running homepage
lab. For a local site, run python3 ze-lab-ports.py --origin http://localhost:8000.
Choose two local SSH ports when pairing. They reach ports 2200 on Ze1 and
2222 on Ze2 inside the guest. HTTPS reaches Ze1 on port 8443.
"""
import argparse
import asyncio
import base64
import binascii
import hmac
import json
import re
import secrets
import sys
from functools import partial
from http import HTTPStatus
from urllib.parse import urlsplit

HOST = "127.0.0.1"
ZE1_SSH = 2200
ZE2_SSH = 2222
ZE1_HTTPS = 8443
CONTROL = 8921
AUTHORITY = f"{HOST}:{CONTROL}"
LOCAL_ORIGIN = f"http://{AUTHORITY}"
DEFAULT_SITE = "https://ze-software.net"
CHUNK = 32768
MAX_CONNECTIONS = 32
WRITE_TIMEOUT = 20
MAX_BODY = 45 * 1024

# The opener and its guest use transferable ArrayBuffers. Only the local HTTP
# hop encodes bytes as base64, so streaming works with ordinary browser fetch.
POPUP = """<!doctype html>
<html lang="en"><meta charset="utf-8"><title>Ze lab ports</title>
<h1>Ze lab ports</h1><p id="status" role="status">Waiting for the Ze lab…</p>
<script src="/bridge.js"></script></html>"""
BRIDGE_JS = r"""
"use strict";
const site = SITE_ORIGIN;
const openerWindow = window.opener;
const token = location.hash.slice(1);
history.replaceState(null, "", "/");
const status = document.getElementById("status");
const cancel = new AbortController();
let port, session, stopped = false, queued = 0, writes = Promise.resolve();

function finish(message) {
    if (stopped) return;
    stopped = true;
    status.textContent = message;
    cancel.abort();
    if (port) {
        port.postMessage({type: "disconnected", message});
        port.close();
    }
    if (session) {
        fetch("/disconnect", {method: "POST", headers: {Authorization: "Bearer " + session},
            body: "", keepalive: true}).catch(() => {});
    }
}
function failure(error) {
    finish("Port forwarding stopped. " + error.message);
}

async function send(event) {
    const {type, id, data} = event;
    if (typeof id !== "string" || !["data", "ack", "fin", "close"].includes(type))
        throw new Error("Invalid guest message.");
    const message = {type, id};
    if (type === "data") {
        if (!(data instanceof ArrayBuffer) || !data.byteLength || data.byteLength > 32768)
            throw new Error("Invalid guest data length.");
        message.data = btoa(String.fromCharCode(...new Uint8Array(data)));
    }
    const response = await fetch("/messages", {
        method: "POST", headers: {Authorization: "Bearer " + session, "Content-Type": "application/json"},
        body: JSON.stringify(message), signal: cancel.signal
    });
    if (!response.ok) throw new Error("The companion rejected a guest message.");
}
function fromGuest({data}) {
    if (stopped) return;
    if (data?.type === "disconnected") return finish("The lab disconnected.");
    if (++queued > 128) return finish("The guest sent too many pending messages. Pair again.");
    writes = writes.then(() => stopped ? undefined : send(data)).catch(failure).finally(() => queued--);
}
async function connect(ze1Port, ze2Port) {
    if (![ze1Port, ze2Port].every(Number.isInteger))
        throw new Error("Choose a numeric SSH port for each Ze process.");
    const response = await fetch("/stream", {
        headers: {Authorization: "Bearer " + token, "X-Ze1-Port": String(ze1Port),
            "X-Ze2-Port": String(ze2Port)}, signal: cancel.signal
    });
    if (!response.ok) throw new Error(await response.text() || "The pairing token was rejected. Use the token in your terminal.");
    session = response.headers.get("X-Ze-Session");
    if (!session) throw new Error("Missing companion session.");
    port.onmessage = fromGuest;
    port.onmessageerror = () => finish("The lab channel closed.");
    port.addEventListener("close", () => finish("The lab channel closed."));
    port.postMessage({type: "paired", ze1Port, ze2Port});
    status.textContent = "Connected. Keep this window open for SSH to Ze1 or Ze2 and HTTPS to Ze1.";
    const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
    let pending = "";
    while (!stopped) {
        const {value, done} = await reader.read();
        if (done) throw new Error("The companion disconnected.");
        pending += value;
        let end;
        while ((end = pending.indexOf("\n")) !== -1) {
            const line = pending.slice(0, end);
            pending = pending.slice(end + 1);
            if (!line) continue; // The companion checks idle connections with a blank line.
            const message = JSON.parse(line);
            if (message.type === "data") {
                message.data = Uint8Array.from(atob(message.data), c => c.charCodeAt(0)).buffer;
                port.postMessage(message, [message.data]);
            } else {
                port.postMessage(message);
            }
        }
        if (pending.length > 46 * 1024) throw new Error("The companion sent an oversized message.");
    }
}
window.addEventListener("message", event => {
    if (port || stopped || event.source !== openerWindow || event.origin !== site ||
        event.data?.type !== "ze-lab-port-pair" || event.ports.length !== 1) return;
    port = event.ports[0];
    connect(event.data.ze1Port, event.data.ze2Port).catch(failure);
});
window.addEventListener("pagehide", () => finish("The pairing window closed."));
if (openerWindow && /^[A-Za-z0-9_-]{43}$/.test(token)) {
    openerWindow.postMessage("ze-lab-port-ready", site);
    setTimeout(() => {
        if (!port) finish("The homepage did not pair. Open the lab on " + site +
            " or restart the companion with --origin set to the homepage origin.");
    }, 15000);
    setInterval(() => {
        if (openerWindow.closed) finish("The homepage closed.");
    }, 1000);
} else {
    finish("Open this window from the running Ze homepage lab using the token printed by the companion.");
}
"""


class RequestError(Exception):
    def __init__(self, status, message=""):
        super().__init__(message)
        self.status = HTTPStatus(status)


def headers(status, fields):
    lines = [f"HTTP/1.1 {status.value} {status.phrase}", "Connection: close",
             "Cache-Control: no-store", "X-Content-Type-Options: nosniff",
             "Referrer-Policy: no-referrer", "X-Frame-Options: DENY",
             "Content-Security-Policy: default-src 'none'; script-src 'self'; "
             "connect-src 'self'; frame-ancestors 'none'; base-uri 'none'"]
    lines.extend(f"{key}: {value}" for key, value in fields.items())
    return ("\r\n".join(lines) + "\r\n\r\n").encode("ascii")


async def request(reader):
    try:
        raw = await reader.readuntil(b"\r\n\r\n")
        if len(raw) > 8192:
            raise RequestError(431)
        lines = raw.decode("ascii").split("\r\n")
        method, path, version = lines[0].split(" ")
        fields = {}
        for line in lines[1:-2]:
            name, value = line.split(":", 1)
            name = name.lower()
            if not re.fullmatch("[a-z0-9-]+", name) or name in fields:
                raise ValueError
            fields[name] = value.strip()
        if version != "HTTP/1.1" or fields.get("host") != AUTHORITY:
            raise RequestError(403)
        if fields.get("origin", LOCAL_ORIGIN) != LOCAL_ORIGIN:
            raise RequestError(403)
        if method == "POST" and fields.get("origin") != LOCAL_ORIGIN:
            raise RequestError(403)
        if "transfer-encoding" in fields:
            raise RequestError(400)
        length = int(fields.get("content-length", "0"))
        if length < 0 or length > MAX_BODY:
            raise RequestError(413)
        return method, path, fields, await reader.readexactly(length)
    except (ValueError, UnicodeError, asyncio.LimitOverrunError):
        raise RequestError(400) from None


def authenticated(fields, credential):
    return credential and hmac.compare_digest(fields.get("authorization", ""), "Bearer " + credential)


def ssh_ports(fields):
    ports = []
    for name in ("Ze1", "Ze2"):
        value = fields.get(f"x-{name.lower()}-port", "")
        if not re.fullmatch("[0-9]{1,5}", value) or not 1 <= int(value) <= 65535:
            raise RequestError(400, f"Choose a local SSH port from 1 to 65535 for {name}.")
        port = int(value)
        if port in (CONTROL, ZE1_HTTPS):
            raise RequestError(400, f"Port {port} is reserved. Choose another SSH port for {name}.")
        ports.append(port)
    if ports[0] == ports[1]:
        raise RequestError(400, "Choose different local SSH ports for Ze1 and Ze2.")
    return ports


class Forward:
    def __init__(self, writer):
        self.writer = writer
        self.receipt = None
        self.local_fin = False
        self.guest_fin = False

    def close(self, graceful=False):
        if self.receipt is not None:
            self.receipt.cancel()
        if graceful:
            self.writer.close()
        else:
            self.writer.transport.abort()


class Session:
    def __init__(self, stream):
        self.stream = stream
        self.secret = secrets.token_urlsafe(32)
        self.lock = asyncio.Lock()
        self.closed = asyncio.Event()
        self.connections = {}
        self.listeners = []

    def close(self):
        self.closed.set()
        for server in self.listeners:
            server.close()
        self.stream.close()
        for connection in self.connections.values():
            connection.close()
        self.connections.clear()

    def remove(self, ident, graceful=False):
        connection = self.connections.pop(ident, None)
        if connection:
            connection.close(graceful)

    async def emit(self, message=None):
        line = json.dumps(message, separators=(",", ":")) if message else ""
        async with self.lock:
            if self.closed.is_set():
                raise ConnectionError
            self.stream.write((line + "\n").encode("ascii"))
            try:
                await asyncio.wait_for(self.stream.drain(), WRITE_TIMEOUT)
            except (OSError, asyncio.TimeoutError):
                self.close()
                raise

    async def forward(self, port, reader, writer):
        ident = secrets.token_hex(12)
        connection = Forward(writer)
        self.connections[ident] = connection
        try:
            await self.emit({"type": "open", "id": ident, "port": port})
            while ident in self.connections:
                data = await reader.read(CHUNK)
                if not data:
                    if ident in self.connections:
                        connection.local_fin = True
                        await self.emit({"type": "fin", "id": ident})
                        if connection.guest_fin:
                            self.remove(ident, graceful=True)
                    return
                connection.receipt = asyncio.get_running_loop().create_future()
                await self.emit({"type": "data", "id": ident, "data": base64.b64encode(data).decode("ascii")})
                await asyncio.wait_for(connection.receipt, 60)
                connection.receipt = None
        except (OSError, asyncio.TimeoutError):
            if ident in self.connections:
                self.remove(ident)
                await self.emit({"type": "close", "id": ident})

    async def from_guest(self, body):
        try:
            message = json.loads(body)
            kind, ident = message["type"], message["id"]
            if not isinstance(ident, str) or not re.fullmatch("[0-9a-f]{24}", ident):
                raise ValueError
            if kind not in ("data", "ack", "fin", "close"):
                raise ValueError
            if kind == "data":
                data = base64.b64decode(message["data"], validate=True)
                if not 0 < len(data) <= CHUNK:
                    raise ValueError
        except (ValueError, KeyError, TypeError, UnicodeError, binascii.Error):
            raise RequestError(400) from None
        conn = self.connections.get(ident)
        if not conn:  # A simultaneous abort may already have released this ID.
            return
        try:
            if kind == "close":
                self.remove(ident)
            elif kind == "ack":
                if conn.receipt is not None and not conn.receipt.done():
                    conn.receipt.set_result(None)
            elif conn.guest_fin:
                raise ConnectionError
            elif kind == "fin":
                conn.guest_fin = True
                conn.writer.write_eof()
                if conn.local_fin:
                    self.remove(ident, graceful=True)
            else:
                conn.writer.write(data)
                await asyncio.wait_for(conn.writer.drain(), WRITE_TIMEOUT)
                await self.emit({"type": "ack", "id": ident})
        except (OSError, asyncio.TimeoutError):
            self.remove(ident)
            await self.emit({"type": "close", "id": ident})


class Companion:
    def __init__(self, site):
        self.site = site
        self.token = None
        self.session = None
        self.pairing = False
        self.http_connections = 0

    def new_token(self):
        self.token = secrets.token_urlsafe(32)
        print(f"Pairing token: {self.token}", flush=True)

    async def accept_client(self, session, guest_port, reader, writer):
        if self.session is not session or session.closed.is_set() or len(session.connections) >= MAX_CONNECTIONS:
            writer.close()
            return
        try:
            await session.forward(guest_port, reader, writer)
        except (OSError, asyncio.TimeoutError):
            writer.close()

    async def serve_stream(self, reader, writer, ze1_port, ze2_port):
        session = Session(writer)
        self.pairing = True
        try:
            # Reserve all three addresses before any listener accepts clients.
            try:
                for host_port, guest_port in ((ze1_port, ZE1_SSH), (ze2_port, ZE2_SSH), (ZE1_HTTPS, ZE1_HTTPS)):
                    listener = await asyncio.start_server(partial(self.accept_client, session, guest_port),
                                                          HOST, host_port, start_serving=False)
                    session.listeners.append(listener)
                for listener in session.listeners:
                    host_port = listener.sockets[0].getsockname()[1]
                    await listener.start_serving()
            except OSError as error:
                action = "Free this port" if host_port == ZE1_HTTPS else "Choose another local SSH port"
                raise RequestError(409, f"Cannot listen on {HOST}:{host_port} ({error.strerror}). "
                                        f"{action} and pair again with the same token.") from error
            self.token = None
            self.session = session
            print(f"Ze1 SSH: ssh -p {ze1_port} lab@{HOST}", flush=True)
            print(f"Ze2 SSH: ssh -p {ze2_port} lab@{HOST}", flush=True)
            print(f"Ze1 HTTPS: https://{HOST}:{ZE1_HTTPS}/", flush=True)
            writer.write(headers(HTTPStatus.OK, {"Content-Type": "application/x-ndjson",
                                                "X-Ze-Session": session.secret}))
            await session.emit()
            # The other end sends no bytes after the GET. Its EOF ends the session
            # immediately; a periodic flush also detects a lost connection.
            while not session.closed.is_set():
                try:
                    await asyncio.wait_for(reader.read(1), 3)
                    break
                except asyncio.TimeoutError:
                    await session.emit()
        finally:
            if self.session is session:
                session.close()
                self.session = None
                print("Port forwarding disconnected.", flush=True)
                self.new_token()
            else:
                for listener in session.listeners:
                    listener.close()
            self.pairing = False

    async def http(self, reader, writer):
        if self.http_connections >= 32:
            writer.close()
            return
        self.http_connections += 1
        try:
            method, path, fields, body = await asyncio.wait_for(request(reader), 5)
            status, content_type, content = HTTPStatus.OK, "text/plain", b""
            if (method, path) == ("GET", "/"):
                content_type, content = "text/html; charset=utf-8", POPUP.encode()
            elif (method, path) == ("GET", "/bridge.js"):
                script = BRIDGE_JS.replace("SITE_ORIGIN", json.dumps(self.site))
                content_type, content = "text/javascript; charset=utf-8", script.encode()
            elif (method, path) == ("GET", "/stream"):
                if not authenticated(fields, self.token):
                    raise RequestError(403)
                if self.pairing:
                    raise RequestError(409, "Another pairing is in progress.")
                await self.serve_stream(reader, writer, *ssh_ports(fields))
                return
            elif method == "POST" and path in ("/messages", "/disconnect"):
                session = self.session
                if not session or not authenticated(fields, session.secret):
                    raise RequestError(403)
                if path == "/disconnect":
                    session.close()
                else:
                    if fields.get("content-type") != "application/json":
                        raise RequestError(415)
                    await session.from_guest(body)
                status = HTTPStatus.NO_CONTENT
            else:
                raise RequestError(404)
            writer.write(headers(status, {"Content-Type": content_type, "Content-Length": len(content)}) + content)
            await asyncio.wait_for(writer.drain(), WRITE_TIMEOUT)
        except RequestError as error:
            content = str(error).encode()
            writer.write(headers(error.status, {"Content-Type": "text/plain; charset=utf-8",
                                                "Content-Length": len(content)}) + content)
        except (asyncio.IncompleteReadError, asyncio.TimeoutError, OSError):
            pass
        finally:
            self.http_connections -= 1
            writer.close()


async def run(site):
    helper = Companion(site)
    control = await asyncio.start_server(helper.http, HOST, CONTROL, limit=8192)
    try:
        print(f"Pairing control is listening on {LOCAL_ORIGIN}.")
        print(f"On {site}, start the lab, choose two local SSH ports and pair this companion.")
        print("The lab runs one Linux VM with two Ze processes.")
        helper.new_token()
        await asyncio.Event().wait()
    finally:
        control.close()
        if helper.session:
            helper.session.close()
        await control.wait_closed()


def origin(value):
    try:
        url = urlsplit(value)
        if (url.scheme in ("https", "http") and url.hostname and not url.username
                and not url.password and not url.path and not url.query and not url.fragment
                and re.fullmatch(r"[a-zA-Z0-9.\-:\[\]]+", url.netloc)):
            port = url.port
            host = f"[{url.hostname}]" if ":" in url.hostname else url.hostname
            if port is not None and port != (443 if url.scheme == "https" else 80):
                host += f":{port}"
            return f"{url.scheme}://{host}"
    except ValueError:
        pass
    raise argparse.ArgumentTypeError("supply the homepage origin, for example http://localhost:8000")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--origin", type=origin, default=DEFAULT_SITE, help="exact authorized homepage origin")
    try:
        asyncio.run(run(parser.parse_args().origin))
    except KeyboardInterrupt:
        pass
    except OSError as error:
        sys.exit(f"Cannot start the Ze lab companion: {error}. Free loopback port {CONTROL} and run it again.")
