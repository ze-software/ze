/* "Break this network". The first half is the model and has no page in it: break-check.mjs runs it alone. */
const BreakModel = (() => {
    const NAMES = { W: "West", N: "North", C: "Centre", S: "South", A: "Edge A", B: "Edge B", P: "Provider A", Q: "Provider B" };
    // Costs chosen so that two best ways are never equal (break-costs.mjs).
    const LINKS = [["W", "N", 10], ["W", "C", 35], ["W", "S", 25], ["N", "C", 20], ["C", "S", 20], ["N", "A", 10],
        ["C", "A", 35], ["C", "B", 30], ["S", "B", 15], ["A", "B", 10], ["A", "P", 0], ["B", "Q", 0]]
        .map(([a, b, cost]) => ({ id: a + b, a, b, cost }));
    const byId = Object.fromEntries(LINKS.map((l) => [l.id, l]));
    const PROVIDER = { A: "P", B: "Q" };
    // Ze's defaults, in seconds: ze-ospf-conf.yang, ze-bgp-conf.yang, docs/guide/bfd.md ("LAN between routers").
    const TIME = { hello: 10, dead: 40, hold: 90, bfd: 0.15, spf: 0.05 };
    const isBgp = (id) => /[PQ]/.test(id);
    const isLink = (id) => id.length === 2;
    const list = (ids) => { const n = ids.map((i) => NAMES[i]); return n.length < 2 ? n.join("") : n.slice(0, -1).join(", ") + " and " + n.at(-1); };
    const label = (id) => isLink(id) ? `the link ${NAMES[id[0]]} to ${NAMES[id[1]]}` : NAMES[id];
    const works = (broken, l) => !broken.has(l.id) && !broken.has(l.a) && !broken.has(l.b);
    const around = (broken, at) => LINKS.filter((l) => works(broken, l) && (l.a === at || l.b === at)).map((l) => l.a === at ? l.b : l.a);

    // OSPF: the shortest way by cost, over the working links between Ze routers.
    function shortest(broken, from, to) {
        const cost = { [from]: 0 }, back = {}, done = new Set();
        if (broken.has(from) || broken.has(to)) return null;
        for (;;) {
            const at = Object.keys(cost).filter((n) => !done.has(n)).sort((x, y) => cost[x] - cost[y])[0];
            if (!at) return null;
            if (at === to) break;
            done.add(at);
            for (const l of LINKS) {
                if (isBgp(l.id) || !works(broken, l) || (l.a !== at && l.b !== at)) continue;
                const next = l.a === at ? l.b : l.a, sum = cost[at] + l.cost;
                if (!(next in cost) || sum < cost[next]) { cost[next] = sum; back[next] = at; }
            }
        }
        const nodes = [to];
        while (nodes[0] !== from) nodes.unshift(back[nodes[0]]);
        return { nodes, cost: cost[to] };
    }
    // BGP: Provider A has local preference 200, Provider B 100. An edge that OSPF cannot reach does not count.
    function route(broken) {
        for (const edge of ["A", "B"]) {
            if (!works(broken, byId[edge + PROVIDER[edge]])) continue;
            const way = shortest(broken, "W", edge);
            if (way) return { edge, cost: way.cost, nodes: [...way.nodes, PROVIDER[edge]] };
        }
        return null;
    }
    const uses = (way, id) => !!way && (isLink(id) ? way.nodes.some((n, i) => byId[id] && [n + way.nodes[i + 1], way.nodes[i + 1] + n].includes(id)) : way.nodes.includes(id));
    const arrows = (way) => way.nodes.map((n) => NAMES[n]).join(" → ");
    const sum = (way) => {
        const inside = way.nodes.slice(0, -1);
        const parts = inside.slice(1).map((n, i) => (byId[inside[i] + n] || byId[n + inside[i]]).cost);
        return parts.length > 1 ? `${parts.join(" + ")} = ${way.cost}` : String(way.cost);
    };
    const seconds = (s) => s === 0 ? "at once" : `up to ${+s.toFixed(2)} s`;

    // Who notices that `id` broke, and how long it takes.
    function notice(before, id, { bfd, dark }) {
        const near = isLink(id) ? [id[0], id[1]].filter((n) => !before.has(n)) : around(before, id);
        const silent = isLink(id) && (before.has(id[0]) || before.has(id[1]));
        const bgp = isBgp(id), who = silent ? [] : near.filter((n) => !/[PQ]/.test(n));
        return { who, bgp, secs: bgp ? (bfd ? TIME.bfd : TIME.hold) : dark ? 0 : bfd ? TIME.bfd : TIME.dead };
    }

    function choose(old, now) {
        if (!now) return "";
        const same = old && old.edge === now.edge;
        const how = `${arrows({ nodes: now.nodes.slice(0, -1) })} costs ${sum(now)}.`;
        return same ? `${how} The old way cost ${old.cost}.` : how;
    }

    function cut(before, id, how) {
        const after = new Set(before).add(id), old = route(before), now = route(after);
        const seen = notice(before, id, how), hit = uses(old, id), what = label(id), big = what[0].toUpperCase() + what.slice(1);
        const { who, bgp, secs } = seen, them = list(who), many = who.length > 1, moved = old && now && old.edge !== now.edge;
        const lost = hit && !now, steps = [];
        const add = (kind, title, text) => steps.push({ kind, title, text });
        const state = isLink(id)
            ? (how.dark ? "The cable is cut. The port at each end goes down." : "Every packet on it is lost, but the port at each end still looks fine.")
            : (how.dark ? "It loses power. The ports that face it go down." : "It is dead, but the ports that face it still look fine.");
        add("break", hit ? `${big} breaks. The traffic stops.` : `${big} breaks.`, hit ? state : old ? `${state} The traffic goes another way, so nobody feels it.` : `${state} There was no traffic to stop.`);
        if (!who.length) add("notice", "Nobody is there to notice", "The routers next to it are already cut off or switched off.");
        else if (bgp && how.bfd) add("notice", `BFD misses three packets: ${seconds(secs)}`, `BFD sends a small packet every 50 ms. Three in a row are missing, so ${them} closes the BGP session.`);
        else if (bgp) add("notice", `BGP waits out its hold time: ${seconds(secs)}`, `${them} hears nothing more from the provider. ${how.dark ? "A port that goes down does not end a BGP session, so" : "BGP cannot tell silence from failure, so"} the session stays open until 90 s pass without a message.`);
        else if (how.dark) add("notice", `${them} ${many ? "see" : "sees"} it at once`, "The port is down, so OSPF drops the neighbour without waiting for a timer.");
        else if (how.bfd) add("notice", `BFD misses three packets: ${seconds(secs)}`, `BFD sends a small packet every 50 ms. Three in a row are missing, so it tells OSPF on ${them} that the neighbour is down.`);
        else add("notice", `OSPF waits for a Hello: ${seconds(secs)}`, `Hello packets come every 10 s. After 40 s without one, OSPF on ${them} declares the neighbour dead.`);

        if (id === "W") {
            add("lost", "No way is left", "West was the only router the users had. They need a second one beside it, sharing the same gateway address with VRRP.");
        } else {
            if (who.length && !bgp) add("tell", `${them} ${many ? "tell" : "tells"} the others`, `${many ? "Each sends" : "It sends"} a new list of its links, called an LSA. OSPF passes it from router to router.`);
            else if (who.length && hit) add("tell", `${them} takes its route back`, "It sends a BGP withdraw to the other Ze routers: do not come to me for this destination.");
            const takes = moved ? (bgp ? "" : "Edge A is out of reach, so BGP drops the route through it. ") + "Edge B has a route from Provider B, and now announces it. " : "";
            const spf = who.length && !bgp ? "After 50 ms, each router looks for its cheapest ways again. " : "";
            if (lost) {
                const cause = bgp || (after.has("AP") || after.has("P") || after.has("A")) && (after.has("BQ") || after.has("Q") || after.has("B")) ? "No provider is within reach any more." : "West has no working way to a provider any more.";
                add("lost", "No way is left", `${cause} Nothing can route around this. Repair something and the traffic comes back.`);
            } else if (hit) {
                add("choose", moved ? "Provider B takes over" : `The lowest cost wins: ${now.cost}`, spf + takes + choose(old, now));
                add("flow", "The traffic flows again", `The moment on top is for the news to travel and the new routes to be written.`);
            } else if (now) {
                add("flow", "Nothing changes", `${spf}${arrows(now)} is still the best way.`);
            } else add("lost", "Still no way through", "Repair something and the traffic comes back.");
        }
        return { id, before, after, old, now, hit, lost, who, bgp, secs, spf: hit && !bgp && !lost ? TIME.spf : 0, steps, repair: false };
    }

    function mend(before, id) {
        const after = new Set(before); after.delete(id);
        const old = route(before), now = route(after), what = label(id), big = what[0].toUpperCase() + what.slice(1), steps = [];
        const add = (kind, title, text) => steps.push({ kind, title, text });
        const met = isLink(id) ? works(after, byId[id]) : around(after, id).length > 0;
        const change = arrows(old || { nodes: [] }) !== arrows(now || { nodes: [] });
        add("break", `${big} is repaired`, met ? "Packets can cross it again." : "But nothing next to it works yet.");
        if (met) add("tell", "The routers find each other again", isBgp(id) ? "The BGP session opens again, and the provider sends its routes." : "Hello packets go out every 10 s. Two routers that hear each other compare their link lists, and tell the others.");
        if (!now) add("lost", "Still no way through", "Repair something else.");
        else if (!old) add("flow", "The traffic flows again", `${arrows(now)}. ${choose(null, now)}`);
        else if (change) add("flow", now.edge !== old.edge ? "Provider A is preferred again" : "The traffic moves back", `${choose(old, now)} The old way carries the traffic until the new one is ready.`);
        else add("flow", "Nothing changes", `${arrows(now)} is still the best way.`);
        return { id, before, after, old, now, hit: false, lost: !now, who: [], bgp: isBgp(id), secs: 0, spf: 0, steps, repair: true };
    }
    return { NAMES, LINKS, TIME, isBgp, isLink, label, works, route, uses, notice, cut, mend, seconds, arrows, shortest, around };
})();
if (typeof document === "undefined") globalThis.BreakModel = BreakModel;
else (() => {
    const M = BreakModel, root = document.querySelector("#break"), $ = (s) => root.querySelector(s);
    const NS = "http://www.w3.org/2000/svg";
    const el = (tag, attrs = {}, parent, text) => {
        const e = document.createElementNS(NS, tag);
        for (const k in attrs) e.setAttribute(k, attrs[k]);
        if (text !== undefined) e.textContent = text;
        parent?.append(e);
        return e;
    };
    const WIDE = {
        box: "0 0 880 620", zone: [112, 24, 508, 572], zoneName: [134, 56], font: 15,
        U: [42, 310, "b"], W: [165, 310, "b"], N: [330, 118, "t"], C: [372, 310, "r"], S: [330, 502, "b"], A: [560, 170, "t"], B: [560, 450, "b"],
        P: [712, 170, "t"], Q: [712, 450, "b"], I: [835, 310, "b"],
    };
    const TALL = {
        box: "0 0 400 680", zone: [8, 96, 384, 360], zoneName: [24, 124], font: 15,
        U: [200, 34, "r"], W: [200, 142, "r"], N: [94, 236, "l"], C: [200, 285, "b"], S: [306, 236, "r"], A: [98, 410, "l"], B: [302, 410, "r"],
        P: [124, 536, "l"], Q: [276, 536, "r"], I: [200, 632, "r"],
    };
    const HOST = "M-9-7H9V4H-9ZM-3 8H3", CLOUD = "M-7 6a5 5 0 0 1 0-9 7 7 0 0 1 13-1 5 5 0 0 1 1 10Z";
    const ARROWS = "M-8 0H8M0-8V8M-8 0l3-3M-8 0l3 3M8 0l-3-3M8 0l-3 3M0-8l-3 3M0-8l3 3M0 8l-3-3M0 8l3-3";
    const how = { bfd: false, dark: false };
    let history = [], last = null, shape = null, svg, parts = {}, layers = {}, playing = 0, finish = null;
    const broken = () => new Set(history);
    const calm = () => matchMedia("(prefers-reduced-motion: reduce)").matches;
    const at = (id) => shape[id].slice(0, 2);
    const mid = ([x, y], [u, v], t = 0.5) => [x + (u - x) * t, y + (v - y) * t];

    // ---- Drawing ----
    function draw() {
        const next = matchMedia("(max-width: 700px)").matches ? TALL : WIDE;
        if (next === shape) return;
        shape = next; parts = {};
        svg?.remove();
        svg = el("svg", { class: "net", viewBox: shape.box, role: "group", "aria-label": "A network of six Ze routers and two provider routers. Choose a link or a router to break it, or to repair it." });
        svg.style.setProperty("--font", shape.font + "px");
        const [zx, zy, zw, zh] = shape.zone;
        el("rect", { class: "zone", x: zx, y: zy, width: zw, height: zh, rx: 26 }, svg);
        el("text", { class: "zone-name", x: shape.zoneName[0], y: shape.zoneName[1] }, svg, "Your network");
        for (const [a, b] of [["U", "W"], ["P", "I"], ["Q", "I"]]) el("path", { class: "wire plain", d: `M${at(a)}L${at(b)}` }, svg);
        layers.links = el("g", {}, svg);
        layers.flow = el("g", { class: "flow", "aria-hidden": "true" }, svg);
        layers.top = el("g", {}, svg);
        const order = ["W", "WN", "WC", "WS", "N", "C", "S", "NC", "CS", "NA", "CA", "CB", "SB", "A", "B", "AB", "AP", "BQ", "P", "Q"];
        for (const id of order) M.isLink(id) ? link(id) : router(id);
        ends("U", HOST, "Users"); ends("I", CLOUD, "Internet");
        layers.news = el("g", { "aria-hidden": "true" }, svg);
        $(".stage").prepend(svg);
        paint();
    }
    function hot(id, parent) {
        const g = el("g", { class: "hot", tabindex: 0, role: "button", "data-id": id }, parent);
        g.addEventListener("click", () => press(id));
        g.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); press(id); } });
        return g;
    }
    function link(id) {
        const l = M.LINKS.find((x) => x.id === id), a = at(l.a), b = at(l.b), bgp = M.isBgp(id), [x, y] = mid(a, b, id === "NC" || id === "CS" ? 0.48 : 0.5);
        el("path", { class: "wire " + (bgp ? "bgp" : "igp"), d: `M${a}L${b}`, "data-line": id }, layers.links);
        const g = hot(id, layers.top), short = (t) => mid(a, b, t);
        el("path", { class: "halo", d: `M${short(0.2)}L${short(0.8)}` }, g);
        const chip = el("g", { class: "chip", transform: `translate(${x} ${y})` }, g), wide = bgp ? 46 : 36;
        el("rect", { x: -wide / 2, y: -13, width: wide, height: 26, rx: 13 }, chip);
        el("text", { y: 5 }, chip, bgp ? "BGP" : String(l.cost));
        cross(g, x, y, 15);
        parts[id] = g;
    }
    function cross(g, x, y, r) {
        const c = el("g", { class: "cross", transform: `translate(${x} ${y})` }, g);
        el("circle", { r }, c); el("path", { d: "M-6-6 6 6M6-6-6 6" }, c);
    }
    function name(g, id, text) {
        const [x, y, side] = shape[id];
        const place = { b: [0, 45, "middle"], t: [0, -36, "middle"], l: [-34, 5, "end"], r: [34, 5, "start"] }[side];
        el("text", { class: "name", x: place[0], y: place[1], "text-anchor": place[2] }, g, text);
    }
    function router(id) {
        const g = hot(id, layers.top), ze = !/[PQ]/.test(id);
        g.setAttribute("transform", `translate(${at(id)})`);
        g.classList.add("router", ze ? "ze" : "other");
        el("circle", { class: "halo", r: 33 }, g); el("circle", { class: "body", r: 24 }, g);
        ze ? el("text", { class: "ze-mark", y: 7 }, g, "Ze") : el("path", { class: "sign", d: ARROWS }, g);
        el("circle", { class: "ring", r: 30, pathLength: 100, "stroke-dasharray": "0 200", transform: "rotate(-90)" }, g);
        name(g, id, M.NAMES[id]); cross(g, 0, 0, 24);
        parts[id] = g;
    }
    function ends(id, icon, text) {
        const g = el("g", { class: "end", transform: `translate(${at(id)})` }, layers.top);
        el("rect", { x: -23, y: -20, width: 46, height: 40, rx: 10 }, g); el("path", { d: icon }, g); name(g, id, text);
    }
    function paint() {
        const now = broken();
        for (const id in parts) {
            const off = now.has(id), dim = M.isLink(id) && !off && !M.works(now, M.LINKS.find((l) => l.id === id));
            parts[id].classList.toggle("off", off);
            parts[id].classList.toggle("dim", dim);
            const cost = M.isLink(id) && !M.isBgp(id) ? `, cost ${M.LINKS.find((l) => l.id === id).cost}` : "", text = M.label(id);
            parts[id].setAttribute("aria-label", `${text[0].toUpperCase() + text.slice(1)}${cost}. ${off ? "Broken. Press to repair it." : dim ? "One end is switched off. Press to break it." : "Working. Press to break it."}`);
            if (M.isLink(id)) svg.querySelector(`[data-line="${id}"]`).classList.toggle("off", off || dim);
        }
        const links = history.filter(M.isLink).length, routers = history.length - links;
        const count = (n, word) => n ? `${n} ${word}${n > 1 ? "s" : ""}` : "";
        $(".tally").textContent = history.length ? `Broken: ${[count(links, "link"), count(routers, "router")].filter(Boolean).join(", ")}` : "Nothing is broken";
        $("[data-do=undo]").disabled = $("[data-do=reset]").disabled = !history.length;
    }
    // The traffic: whole when it flows, cut at the break when it does not.
    function flow(way, stop) {
        layers.flow.replaceChildren();
        if (!way && !stop) return;
        let points = [at("U"), ...way.nodes.map(at), at("I")];
        if (stop) {
            const nodes = way.nodes, i = M.isLink(stop) ? nodes.findIndex((n, k) => [n + nodes[k + 1], nodes[k + 1] + n].includes(stop)) : nodes.indexOf(stop) - 1;
            points = [at("U"), ...nodes.slice(0, i + 1).map(at)];
            points.push(M.isLink(stop) ? mid(at(nodes[i]), at(nodes[i + 1])) : at(stop));
        }
        const d = "M" + points.join("L");
        layers.flow.classList.toggle("stopped", !!stop);
        el("path", { class: "stream", d }, layers.flow);
        points.slice(1).forEach((p, i) => {
            const q = points[i], [x, y] = mid(q, p, stop && i === points.length - 2 ? 0.45 : 0.74), turn = Math.atan2(p[1] - q[1], p[0] - q[0]) * 180 / Math.PI;
            el("path", { class: "arrow", d: "M-4-5 3 0-4 5", transform: `translate(${x} ${y}) rotate(${turn})` }, layers.flow);
        });
        return el("path", { class: "packets", d, pathLength: 100 }, layers.flow);
    }

    // ---- Time ----
    const run = (mine, ms, frame) => new Promise((done) => {
        const start = performance.now();
        const tick = (t) => {
            if (mine !== playing) return done(false);
            const p = Math.min(1, Math.max(0, (t - start) / ms));
            frame?.(p);
            p < 1 ? requestAnimationFrame(tick) : done(true);
        };
        requestAnimationFrame(tick);
    });
    function clock(value, state, most) {
        $(".clock b").textContent = value;
        $(".clock").classList.toggle("most", !!most);
        $(".clock").dataset.state = state;
        $(".clock span").textContent = { flows: "The traffic flows", down: "The traffic is down", lost: "The traffic is down", back: "The traffic flows again" }[state];
    }
    const speed = (text) => { $(".speed").textContent = text; };
    function rings(who, p) {
        for (const id in parts) parts[id].querySelector(".ring")?.setAttribute("stroke-dasharray", who.includes(id) && p > 0 && p < 1 ? `${p * 100} 200` : "0 200");
    }
    // News passes from router to router, over the links that still work.
    async function flood(mine, who, after, bgp) {
        const seen = new Set(who);
        let front = who;
        while (front.length && mine === playing) {
            const hops = [], next = [];
            for (const from of front) for (const to of M.around(after, from)) {
                if (/[PQ]/.test(to) || seen.has(to)) continue;
                seen.add(to); next.push(to); hops.push([at(from), at(to)]);
            }
            const dots = hops.map(() => {
                const g = el("g", { class: "news " + (bgp ? "bgp" : "igp") }, layers.news);
                el("rect", { x: -13, y: -9, width: 26, height: 18, rx: 3 }, g); el("path", { d: "M-12-7 0 2 12-7" }, g);
                return g;
            });
            if (hops.length && !await run(mine, 620, (p) => dots.forEach((g, i) => g.setAttribute("transform", `translate(${mid(...hops[i], p)})`)))) break;
            dots.forEach((g) => g.remove());
            front = next;
        }
    }
    function steps(story, shown) {
        $(".steps").innerHTML = "";
        story.steps.forEach((s, i) => {
            const li = document.createElement("li");
            li.className = s.kind + (i < shown ? "" : " wait");
            if (i >= shown) li.setAttribute("aria-hidden", "true");
            const h = document.createElement("strong"), p = document.createElement("p");
            h.textContent = s.title; p.textContent = s.text;
            li.append(h, p); $(".steps").append(li);
        });
    }
    const show = (i) => { const li = $(".steps").children[i]; li?.classList.remove("wait"); li?.removeAttribute("aria-hidden"); };

    const total = (story) => +(story.secs + story.spf).toFixed(2);
    function settle(story) {
        playing++; finish = null;
        layers.news.replaceChildren(); rings([], 0);
        steps(story, story.steps.length); speed("");
        $("[data-do=skip]").hidden = true;
        if (!story.now) { story.hit ? flow(story.old, story.id) : flow(null); clock("No path", "lost"); }
        else { flow(story.now); clock(story.hit ? `${total(story)} s` : "0 s", story.hit ? "back" : "flows", story.hit); }
        $(".say").textContent = story.steps.map((s) => `${s.title.replace(/\.$/, "")}. ${s.text}`).join(" ");
    }
    async function play(story) {
        last = story; paint(); compare(story); config();
        if (calm()) return settle(story);
        const mine = ++playing;
        finish = () => settle(story);
        layers.news.replaceChildren(); rings([], 0); steps(story, 0); speed("");
        $("[data-do=skip]").hidden = false;
        const { hit, who, secs, spf, old, now, id } = story, state = !old ? "lost" : hit ? "down" : "flows";
        const show0 = (v) => clock(!old ? "No path" : hit ? v : "0 s", state);
        flow(old, hit ? id : null); show0("0.00 s"); show(0);
        if (!await run(mine, 1300)) return;
        let i = 1;
        if (!story.repair) {
            show(i++);
            const ms = !who.length || secs === 0 ? 900 : secs < 1 ? 2200 : secs < 60 ? 4000 : 6000;
            const rate = secs * 1000 / ms;
            if (secs && who.length) speed(rate > 1 ? `Shown ${Math.round(rate)} times faster than real` : `Shown ${Math.round(1 / rate)} times slower than real`);
            if (!await run(mine, ms, (p) => { rings(who, p); show0(`${(secs * p).toFixed(secs < 1 ? 2 : 1)} s`); })) return;
            rings([], 0); speed("");
        }
        if (story.steps[i].kind === "tell") {
            show(i++);
            const from = story.repair ? (M.isLink(id) ? [id[0], id[1]] : [id]).filter((n) => !/[PQ]/.test(n)) : who;
            await flood(mine, from, story.after, story.bgp);
            if (!await run(mine, 500)) return;
        }
        if (story.steps[i].kind === "choose") {
            show(i++);
            if (!await run(mine, 1500, (p) => show0(`${(secs + spf * Math.min(1, p * 2)).toFixed(2)} s`))) return;
        }
        show(i);
        const moves = now && (hit || M.arrows(old || { nodes: [] }) !== M.arrows(now));
        settle(story);
        if (!moves) return;
        const packets = layers.flow.querySelector(".packets"), more = playing;
        packets.style.opacity = 1;
        await run(more, 3000, (p) => packets.setAttribute("stroke-dashoffset", String(-p * 3 * 25)));
        if (more === playing) packets.remove();
    }

    // ---- The reader ----
    function press(id) {
        const before = broken();
        if (before.has(id)) { history = history.filter((x) => x !== id); play(M.mend(before, id)); }
        else { history.push(id); play(M.cut(before, id, how)); }
    }
    root.addEventListener("click", (e) => {
        const b = e.target.closest("button");
        if (!b) return;
        if (b.dataset.set) {
            const [key, value] = b.dataset.set.split("=");
            if (how[key] === (value === "1")) return;
            how[key] = value === "1"; options();
            if (last && !last.repair && history.at(-1) === last.id) play(M.cut(last.before, last.id, how)); else { compare(last); config(); }
        } else if (b.dataset.do === "undo") press(history.at(-1));
        else if (b.dataset.do === "skip") finish?.();
        else if (b.dataset.do === "reset") { history = []; last = null; start(); }
    });
    function options() {
        root.querySelectorAll("[data-set]").forEach((b) => { const [k, v] = b.dataset.set.split("="); b.setAttribute("aria-pressed", String(how[k] === (v === "1"))); });
    }

    // ---- Beside the drawing ----
    function compare(story) {
        const id = story?.id || "WN", bgp = M.isBgp(id), box = $(".bars");
        $(".compare h2 + p").textContent = `Until a router notices that ${M.label(id)} is broken.`;
        box.innerHTML = "";
        for (const [bfd, dark] of [[false, false], [true, false], [false, true], [true, true]]) {
            const secs = bgp ? (bfd ? M.TIME.bfd : M.TIME.hold) : dark ? 0 : bfd ? M.TIME.bfd : M.TIME.dead;
            const row = document.createElement("li"), on = bfd === how.bfd && dark === how.dark;
            row.className = on ? "on" : "";
            row.innerHTML = `<span>${bfd ? "BFD on" : "BFD off"}, ports ${dark ? "go down" : "stay up"}${on ? " <em>your choice</em>" : ""}</span><i style="--w:${secs ? `max(3px, ${secs / M.TIME.hold * 100}%)` : "0px"}"></i><b>${secs ? `${secs} s` : "at once"}</b>`;
            box.append(row);
        }
    }
    function config() {
        const id = last?.id && last.id !== "P" && last.id !== "Q" ? last.id : last ? { P: "AP", Q: "BQ" }[last.id] : "WN", bgp = M.isBgp(id), pre = $(".config pre");
        const l = M.LINKS.find((x) => x.id === id) || M.LINKS.find((x) => !M.isBgp(x.id) && (x.a === id || x.b === id)), plus = (t) => how.bfd ? t.split("\n").map((s) => [s, "add"]) : [];
        const same = (t) => t.split("\n").map((s) => [s]);
        const lines = bgp ? [
            ...plus("bfd {\n    profile fast-link {\n        desired-min-tx 50000\n        required-min-rx 50000\n        detect-multiplier 3\n    }\n}"),
            ...same(`bgp {\n    peer provider-${id[0].toLowerCase()} {\n        connection {`),
            ...plus("            bfd {\n                enabled true\n                mode single-hop\n                profile fast-link\n            }"),
            ...same("        }\n        timer { receive-hold-time 90 }\n    }\n}"),
        ] : [
            ...plus("bfd {\n    enabled true\n}"),
            ...same(`ospf {\n    interfaces {\n        interface eth1 {\n            area 0.0.0.0\n            network-type point-to-point\n            cost ${l.cost}`),
            ...plus("            bfd {\n                enabled true\n            }"),
            ...same("        }\n    }\n}"),
        ];
        pre.replaceChildren(...lines.map(([text, kind]) => { const s = document.createElement("span"); s.textContent = text; if (kind) s.className = kind; return s; }));
        $(".config h2 + p").textContent = bgp
            ? `${M.NAMES[id[0]]}, towards ${M.NAMES[id[1]]}. ${how.bfd ? "The marked lines turn BFD on. The provider must turn it on too." : "Turn BFD on to see the lines it adds."}`
            : `${M.NAMES[l.a]}, towards ${M.NAMES[l.b]}. ${how.bfd ? "The marked lines turn BFD on. Both ends need them." : "Turn BFD on to see the lines it adds."}`;
    }
    function start() {
        playing++; finish = null;
        layers.news.replaceChildren(); rings([], 0); paint(); options(); compare(null); config(); speed("");
        $("[data-do=skip]").hidden = true;
        flow(M.route(broken()))?.remove();
        clock("0 s", "flows"); $(".say").textContent = "";
        steps({ steps: [
            { kind: "flow", title: "Everything works", text: "The traffic goes West → North → Edge A → Provider A. The numbers are OSPF costs, and this way has the lowest: 10 + 10 = 20." },
            { kind: "hint", title: "Your turn", text: "Choose a link or a router in the drawing. Choose it again to repair it." }] }, 2);
    }
    draw(); start();
    addEventListener("resize", () => { const old = shape; draw(); if (old !== shape) last ? settle(last) : start(); });
})();
