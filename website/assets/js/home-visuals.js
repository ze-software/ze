/*
 * home-visuals.js draws the homepage's pictures from files the site build
 * publishes (docs/architecture/site-facts.md, "Homepage pictures"):
 *
 *   .vis-binary   the file its data-vis-file names, the compiled code of one
 *                 binary as a map: data/binary-map.json for Ze and
 *                 data/le-map.json for le. A click opens an area, down to one source file. The path
 *                 above the map, or Escape, goes back up.
 *   .vis-rfc      data/rfc-squares.json, one square per mandatory requirement
 *                 in the colors of the bars above it.
 *
 * Each file is fetched when its picture comes near the screen.
 *
 *   .year-ring    is drawn in the page itself, one line per day of the last
 *                 year. The script only says what the day or the
 *                 month under the pointer holds.
 */
(function () {
    "use strict";

    const root = document.documentElement;

    // whenNear fetches one file as its picture nears the screen, then draws it.
    // A file that cannot be read is said under the picture's place.
    function whenNear(box, file, note, start) {
        new IntersectionObserver((entries, watch) => {
            if (!entries.some(entry => entry.isIntersecting)) return;
            watch.disconnect();
            Promise.all([
                fetch(file).then(answer => {
                    if (!answer.ok) throw new Error(file);
                    return answer.json();
                }),
                document.fonts.ready
            ]).then(([data]) => start(data)).catch(() => {
                box.classList.add("vis-missing");
                note("This picture could not be loaded. Reload the page to try again.");
            });
        }, { rootMargin: "600px" }).observe(box);
    }

    // noteOf writes a line under a picture, and puts the page's own text back
    // when there is nothing to say.
    function noteOf(box) {
        const idle = box.querySelector("[data-vis-idle]"), live = box.querySelector("[data-vis-live]");
        return text => {
            live.textContent = text;
            live.hidden = !text;
            idle.hidden = !!text;
        };
    }

    // redrawOn redraws when the theme or the width of the picture changes, with
    // the window or without it. A picture that is hidden has no width, and is
    // drawn when it shows again.
    function redrawOn(box, draw) {
        new MutationObserver(draw).observe(root, { attributes: true, attributeFilter: ["data-theme"] });
        let width = box.clientWidth;
        new ResizeObserver(() => {
            if (!box.clientWidth || box.clientWidth === width) return;
            width = box.clientWidth;
            draw();
        }).observe(box);
    }

    function fitCanvas(canvas, width, height) {
        const density = Math.min(3, devicePixelRatio || 1);
        canvas.width = Math.round(width * density);
        canvas.height = Math.round(height * density);
        return density;
    }

    /* The binary map. */
    function drawMap(area, file, note) {
        const still = matchMedia("(prefers-reduced-motion: reduce)");
        const GAP = 4, HEAD = 25, OPEN_MS = 380;
        const box = area.querySelector(".vis-map"), canvas = box.querySelector("canvas"), cx = canvas.getContext("2d");
        const path = area.querySelector(".vis-path");
        const bytes = n => n >= 1e6 ? (n / 1e6).toFixed(1) + " MB" : n >= 1e3 ? Math.round(n / 1e3) + " KB" : n + " bytes";

        const libraryAreas = new Set(Array.isArray(file.libraries) ? file.libraries : file.libraries ? [file.libraries] : []);
        const top = (function read(raw, up) {
            const n = { name: raw.name, up, kids: null, size: raw.size || 0, library: Boolean((up && !up.up && libraryAreas.has(raw.name)) || (up && up.library)), lit: 0 };
            if (raw.parts) {
                n.kids = raw.parts.map(part => read(part, n));
                n.size = n.kids.reduce((sum, kid) => sum + kid.size, n.size);
                n.kids.sort((a, b) => b.size - a.size);
            }
            return n;
        })(file.tree, null);

        let W = 0, H = 0, ink = {}, at = top, tiles = [], hover = null, anim = null, frame = 0;

        // squarify lays parts, largest first, into a rectangle as tiles close to
        // square. It answers [part, x, y, width, height] for each.
        function squarify(items, x, y, w, h, gap) {
            const out = [], k = w * h / items.reduce((sum, item) => sum + item.size, 0);
            let i = 0;
            while (i < items.length) {
                const side = Math.min(w, h), from = i;
                let area = 0, best = Infinity;
                while (i < items.length) { // the row's worst shape is its largest or its smallest item
                    const s = area + items[i].size * k, big = items[from].size * k, small = items[i].size * k;
                    const worst = Math.max(side * side * big / (s * s), s * s / (side * side * small));
                    if (worst > best) break;
                    best = worst;
                    area = s;
                    i++;
                }
                const thick = area / side, wide = w >= h;
                let along = 0;
                for (let j = from; j < i; j++) {
                    const long = items[j].size * k / thick;
                    out.push(wide ? [items[j], x, y + along, thick, long] : [items[j], x + along, y, long, thick]);
                    along += long;
                }
                if (wide) { x += thick; w -= thick; } else { y += thick; h -= thick; }
            }
            for (const r of out) {
                r[3] = Math.max(0.5, r[3] - Math.min(gap, r[3] * 0.3));
                r[4] = Math.max(0.5, r[4] - Math.min(gap, r[4] * 0.3));
            }
            return out;
        }
        const named = r => r[3] >= 46 && r[4] >= 20;
        const full = n => squarify(n.kids, 0, 0, W + GAP, H + GAP, GAP);
        function inside(r) { // the parts of a tile, drawn under its name
            const [n, x, y, w, h] = r, head = named(r) ? HEAD : 4;
            return n.kids && w > 14 && h > head + 10 ? squarify(n.kids, x + 4, y + head, w - 7, h - head - 3, 1) : [];
        }

        const hex = s => [1, 3, 5].map(i => parseInt(s.slice(i, i + 2), 16));
        function colors() {
            const light = root.dataset.theme === "light";
            ink = {
                own: light ? ["#dbe9f7", "#b7d4f0"] : ["#19344f", "#255480"],
                library: light ? ["#e9eef3", "#d2dbe5"] : ["#26303c", "#354252"],
                lit: light ? ["#a9d0f5", "#74b2ea"] : ["#2566a3", "#4a9ae8"]
            };
            for (const name in ink) ink[name] = ink[name].map(hex);
            ink.text = getComputedStyle(box).color;
            ink.font = "500 12px " + getComputedStyle(box).fontFamily;
        }
        const mix = (a, b, t) => a.map((v, i) => v + (b[i] - v) * t);
        const tone = (n, lit) => (n.library ? ink.library : ink.own).map((c, i) => mix(c, ink.lit[i], lit));
        function tile(x, y, w, h, color, alpha, radius) {
            cx.globalAlpha = alpha;
            cx.fillStyle = "rgb(" + color.map(Math.round) + ")";
            if (w < 3 || h < 3) { cx.fillRect(x, y, w, h); return; }
            cx.beginPath();
            cx.roundRect(x, y, w, h, Math.min(radius, w / 4, h / 4));
            cx.fill();
        }
        function whole(r, parts, alpha) {
            const [n, x, y, w, h] = r, t = tone(n, n.lit);
            tile(x, y, w, h, t[0], alpha, 6);
            for (const p of parts) tile(p[1], p[2], p[3], p[4], t[1], alpha, 3);
            cx.globalAlpha = alpha * 0.85;
            cx.fillStyle = ink.text;
            for (const p of parts) {
                const text = p[3] > 34 && p[4] > 20 ? fit(p[0].name, p[3] - 12) : "";
                if (text) cx.fillText(text, p[1] + 6, p[2] + 15);
            }
        }
        const fitted = new Map();
        function fit(name, room) { // the name, shortened to the room there is, or nothing when too little is left of it
            const key = name + "|" + Math.floor(room);
            if (!fitted.has(key)) {
                let s = name;
                while (s.length > 3 && cx.measureText(s === name ? s : s + "…").width > room) s = s.slice(0, -1);
                const short = s.length > 3 ? s + "…" : "";
                fitted.set(key, s !== name ? short : cx.measureText(s).width <= room ? s : "");
            }
            return fitted.get(key);
        }
        function moving(e) { // e = 0: anim.n is one tile among its siblings. e = 1: it fills the map.
            for (const [r, parts] of anim.around) if (r[0] !== anim.n) whole(r, parts, 1 - e);
            const s = anim.r, grow = (a, b) => a + (b - a) * e, t = tone(anim.n, 0);
            tile(grow(s[1], 0), grow(s[2], 0), grow(s[3], W), grow(s[4], H), t[0], 1 - e, 6);
            anim.big.forEach(([r, parts], i) => {
                const a = anim.small[i] || [0, s[1] + s[3] / 2, s[2] + s[4] / 2, 0, 0];
                tile(grow(a[1], r[1]), grow(a[2], r[2]), grow(a[3], r[3]), grow(a[4], r[4]), mix(t[1], t[0], e), 1, 6);
                if (e > 0.6) for (const p of parts) tile(p[1], p[2], p[3], p[4], t[1], (e - 0.6) * 2.5, 3);
            });
        }
        function draw(now) {
            frame = 0;
            let again = false;
            const d = canvas.width / W;
            cx.setTransform(d, 0, 0, d, 0, 0);
            cx.clearRect(0, 0, W, H);
            cx.font = ink.font;
            if (anim) {
                const p = Math.min(1, Math.max(0, (now - anim.start) / OPEN_MS));
                const e = p < 0.5 ? 4 * p * p * p : 1 - Math.pow(2 - 2 * p, 3) / 2;
                if (p < 1) { moving(anim.open ? e : 1 - e); paint(); return; }
                const done = anim.done;
                anim = null;
                done();
            }
            for (const [r, parts] of tiles) {
                const n = r[0], goal = n === hover ? 1 : 0, gap = goal - n.lit;
                if (still.matches || Math.abs(gap) < 0.02) n.lit = goal;
                else { n.lit += gap * 0.25; again = true; }
                whole(r, parts, 1);
            }
            cx.globalAlpha = 1;
            if (again) paint();
        }
        const paint = () => { if (!frame) frame = requestAnimationFrame(draw); };

        function say(n) {
            hover = n;
            paint();
            if (!n) { note(at === top ? "" : at.name + ", " + bytes(at.size) + "."); return; }
            const share = n.size / at.size * 100, shown = share < 0.1 ? "Less than 0.1" : share.toFixed(share < 10 ? 1 : 0);
            note(n.name + ", " + bytes(n.size) + ". " + shown + "% of " + (at === top ? "compiled code" : at.name) + ".");
        }
        function trail() {
            path.textContent = "";
            const line = [];
            for (let n = at; n; n = n.up) line.unshift(n);
            for (const n of line) {
                const step = document.createElement(n === at ? "span" : "button");
                step.textContent = n === top ? top.name + " binary" : n.name;
                if (n === at) step.setAttribute("aria-current", "true");
                else { step.type = "button"; step.addEventListener("click", () => go(n)); }
                path.append(step);
            }
        }
        const clear = () => box.querySelectorAll("button").forEach(b => b.remove());
        function buttons() { // one per tile, so the mouse, touch and the keyboard share the same targets
            clear();
            tiles.forEach(([r], i) => {
                const n = r[0], b = document.createElement("button");
                b.type = "button";
                b.tabIndex = i ? -1 : 0;
                b.style.cssText = "left:" + r[1] + "px;top:" + r[2] + "px;width:" + r[3] + "px;height:" + r[4] + "px";
                b.setAttribute("aria-label", (n.kids ? "Open " : "") + n.name + ", " + bytes(n.size));
                if (n.kids) b.className = "vis-open";
                if (named(r)) {
                    const name = document.createElement("span");
                    name.textContent = n.name;
                    b.append(name);
                    if (r[3] > 110) {
                        const size = document.createElement("small");
                        size.textContent = bytes(n.size);
                        b.append(size);
                    }
                }
                b.addEventListener("pointerenter", () => say(n));
                b.addEventListener("focus", () => { if (b.matches(":focus-visible")) say(n); });
                b.addEventListener("click", () => { if (n.kids) go(n); else say(n); });
                box.append(b);
            });
        }
        const view = () => { tiles = full(at).map(r => [r, inside(r)]); buttons(); };
        function go(to) {
            if (anim || to === at) return;
            const from = at, open = to.up === from;
            const keep = box.contains(document.activeElement) || path.contains(document.activeElement);
            let n = open ? to : from;
            while (!open && n.up !== to) n = n.up;
            const around = open ? tiles : full(to).map(r => [r, inside(r)]), r = around.find(t => t[0][0] === n)[0];
            if (hover) hover.lit = 0;
            at = to;
            say(null);
            trail();
            clear();
            const done = () => {
                view();
                if (!keep) return;
                const all = box.querySelectorAll("button"), i = open ? 0 : tiles.findIndex(t => t[0][0] === n);
                all[0].tabIndex = -1;
                all[i].tabIndex = 0;
                all[i].focus({ preventScroll: true });
            };
            if (still.matches) done();
            else anim = { n, r, around, open, small: inside(r), big: full(n).map(q => [q, inside(q)]), start: performance.now(), done };
            paint();
        }
        box.addEventListener("pointerleave", () => say(null));
        area.addEventListener("keydown", event => {
            const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[event.key];
            const all = [...box.querySelectorAll("button")], i = all.indexOf(document.activeElement);
            if (!step || i < 0) return;
            event.preventDefault();
            const next = all[(i + step + all.length) % all.length];
            all[i].tabIndex = -1;
            next.tabIndex = 0;
            next.focus();
        });
        document.addEventListener("keydown", event => { // Safari does not focus a clicked button, so the pointer counts too
            if (event.key === "Escape" && at.up && (area.matches(":hover") || area.contains(document.activeElement))) go(at.up);
        });
        function all() {
            W = box.offsetWidth; // the size on the page, whatever scale a parent draws it at
            H = box.offsetHeight;
            fitCanvas(canvas, W, H);
            anim = null;
            fitted.clear();
            colors();
            view();
            trail();
            say(null);
        }
        all();
        redrawOn(box, all);
    }

    /* The requirement squares. */
    // squareGrid answers how many squares stand in one row, the step between two, and the height they take.
    function squareGrid(box, count) {
        const width = box.clientWidth, columns = Math.floor(width / (width < 700 ? 7 : 11)), step = width / columns;
        return { columns, step, height: Math.ceil(count / columns) * step };
    }

    // reserveSquares gives the picture its height before its file arrives, from the total its own caption
    // states, so the page below does not move when the squares are drawn.
    function reserveSquares(box) {
        const total = Number(box.querySelector("[data-vis-idle] [data-ze-stat]").textContent.replace(/\D/g, ""));
        box.querySelector("canvas").style.height = squareGrid(box, total).height + "px";
    }

    function drawSquares(box, file, note) {
        const canvas = box.querySelector("canvas"), cx = canvas.getContext("2d"), squares = [];
        const kinds = file.segments, count = (rfc, kind) => rfc.counts[kinds.indexOf(kind)] || 0;
        file.rfcs.forEach((rfc, i) => rfc.counts.forEach((n, kind) => {
            for (; n > 0; n--) squares.push([i, kind]);
        }));
        let columns = 0, step = 0, current = -1;

        function colorOf(kind) { // the color the legend gives this kind of evidence
            const swatch = document.createElement("i");
            swatch.className = "rfc-seg-swatch rfc-seg-" + kind;
            box.append(swatch);
            const color = getComputedStyle(swatch).backgroundColor;
            swatch.remove();
            return color;
        }
        function draw() {
            const colors = kinds.map(colorOf), width = box.clientWidth, grid = squareGrid(box, squares.length);
            const height = grid.height;
            columns = grid.columns;
            step = grid.step;
            const gap = step > 9 ? 2 : 1;
            const density = fitCanvas(canvas, width, height);
            canvas.style.height = height + "px";
            cx.scale(density, density);
            squares.forEach(([rfc, kind], i) => {
                cx.fillStyle = colors[kind];
                cx.globalAlpha = current < 0 || current === rfc ? 1 : 0.3;
                cx.fillRect(i % columns * step, Math.floor(i / columns) * step, step - gap, step - gap);
            });
        }
        function under(event) { // the RFC of the square under the pointer, or -1
            const r = canvas.getBoundingClientRect(), drawn = step * r.width / canvas.offsetWidth; // a parent may scale the picture
            const column = Math.min(columns - 1, Math.floor((event.clientX - r.left) / drawn));
            const square = squares[Math.floor((event.clientY - r.top) / drawn) * columns + column];
            return square ? square[0] : -1;
        }
        function show(i) {
            if (i === current) return;
            current = i;
            draw();
            if (i < 0) { note(""); return; }
            const rfc = file.rfcs[i], total = rfc.counts.reduce((a, b) => a + b, 0), absent = count(rfc, "not-built");
            note(rfc.stem.replace(/^rfc/, "RFC ") + ", " + rfc.title + ": " + (count(rfc, "ze-proven") + count(rfc, "os-verified")) +
                " of " + total + " verified" + (absent ? ", " + absent + " not built" : ""));
        }
        canvas.addEventListener("pointermove", event => show(under(event)));
        canvas.addEventListener("pointerleave", () => show(-1));
        canvas.addEventListener("click", event => {
            const i = under(event), report = document.querySelector(".rfc-links .rfc-report");
            if (i < 0 || !report) return;
            const target = new URL(report.href);
            target.search = "?rfc=" + file.rfcs[i].stem;
            location.href = target.href;
        });
        draw();
        redrawOn(box, draw);
    }

    /* The ring of the last year. A day answers from the ring's edge outward, whatever the length of its line,
       and a month answers from the band inside the ring that holds its name. */
    function readYear(box) {
        const ring = box.querySelector(".year-days"), note = noteOf(box);
        const days = [...ring.querySelectorAll("line")], months = [...ring.querySelectorAll("text")];
        const first = Date.parse(ring.dataset.first), center = +ring.dataset.center, radius = +ring.dataset.radius;
        const angleOf = (x, y) => Math.atan2(y - center, x - center);
        const places = new Map(); // where each day and each month name stands, as an angle
        days.forEach(line => places.set(line, angleOf(+line.getAttribute("x1"), +line.getAttribute("y1"))));
        months.forEach(name => places.set(name, angleOf(+name.getAttribute("x"), +name.getAttribute("y"))));
        const apart = (a, b) => Math.abs(Math.atan2(Math.sin(a - b), Math.cos(a - b)));
        const nearest = (marks, angle) => marks.reduce((best, mark) =>
            apart(places.get(mark), angle) < apart(places.get(best), angle) ? mark : best);
        const monthOf = new Map(days.map((line, i) => [line, months[new Date(first + i * 864e5).getUTCMonth()]]));
        let current = null;
        function under(event) { // the day or the month under the pointer, or null
            const r = ring.getBoundingClientRect(), scale = ring.viewBox.baseVal.width / r.width;
            const x = (event.clientX - r.left) * scale, y = (event.clientY - r.top) * scale;
            const far = Math.hypot(x - center, y - center) - radius;
            if (far < -50 || far > 120) return null;
            return nearest(far < -4 ? months : days, angleOf(x, y));
        }
        function dayText(line) {
            const day = new Date(first + days.indexOf(line) * 864e5), n = +line.dataset.n;
            return day.toLocaleDateString("en-GB", { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" }) +
                ": " + (n || "no") + (n === 1 ? " commit" : " commits");
        }
        function show(mark) {
            if (mark === current) return;
            if (current) current.classList.remove("year-on");
            current = mark;
            const month = months.includes(mark);
            ring.classList.toggle("year-one-month", month);
            days.forEach(line => line.classList.toggle("year-in", monthOf.get(line) === mark));
            if (mark) mark.classList.add("year-on");
            note(!mark ? "" : month ? mark.getAttribute("aria-label") : dayText(mark));
        }
        ring.addEventListener("pointermove", event => show(under(event)));
        ring.addEventListener("pointerdown", event => show(under(event)));
        ring.addEventListener("pointerleave", () => show(null));
        months.forEach(month => {
            month.addEventListener("focus", () => { if (month.matches(":focus-visible")) show(month); });
            month.addEventListener("blur", () => show(null));
        });
    }

    function picture(box, file, draw) {
        const note = noteOf(box);
        whenNear(box, file, note, data => draw(box, data, note));
    }
    document.querySelectorAll(".year-ring").forEach(readYear);
    document.querySelectorAll(".vis-binary").forEach(box => picture(box, box.dataset.visFile, drawMap));
    document.querySelectorAll(".vis-rfc").forEach(box => {
        reserveSquares(box);
        picture(box, "data/rfc-squares.json", drawSquares);
    });
})();
