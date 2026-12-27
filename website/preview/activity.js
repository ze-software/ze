(() => {
    const $ = id => document.getElementById(id);
    const data = JSON.parse($("act-data").textContent), days = data.days, parts = data.parts, last = days.length - 1;
    // Numbers of the parts, as preview_activity.go lists them.
    const OURS = [0, 1, 2, 3, 4, 5], OTHERS = [6, 7];
    const full = n => Math.round(n).toLocaleString("en-GB");
    const size = n => Math.abs(n) >= 999500 ? (n / 1e6).toFixed(1) + " million" : Math.abs(n) >= 1000 ? full(Math.round(n / 1000) * 1000) : full(n);
    const percent = x => x > 0 && x < 0.01 ? "under 1%" : Math.round(x * 100) + "%";
    const when = (day, options) => new Date(day + "T00:00:00Z").toLocaleDateString("en-GB", {timeZone: "UTC", ...options});
    const long = day => when(day, {weekday: "long", day: "numeric", month: "long", year: "numeric"}).replace(",", "");
    const short = day => when(day, {day: "numeric", month: "long", year: "numeric"});
    const sum = (list, pick = x => x) => list.reduce((total, item) => total + pick(item), 0);
    const el = (tag, set = {}, ...inside) => { const node = Object.assign(document.createElement(tag), set); node.append(...inside); return node; };
    const time = day => Date.parse(day + "T00:00:00Z") / 864e5;
    const date = number => new Date(number * 864e5).toISOString().slice(0, 10);
    const many = (n, word) => full(n) + " " + word + (n === 1 ? "" : "s");
    const press = (name, chosen) => document.querySelectorAll(`.act [data-${name}]`).forEach(b => b.setAttribute("aria-pressed", b === chosen));
    for (const node of document.querySelectorAll(".act [data-live]")) node.hidden = false;

    // ---- Tabs ----
    const tabs = [$("tab-size"), $("tab-commits")];
    function open(tab) {
        for (const other of tabs) {
            const on = other === tab;
            other.setAttribute("aria-selected", on);
            other.tabIndex = on ? 0 : -1;
            $(other.getAttribute("aria-controls")).hidden = !on;
        }
        draw();
    }
    for (const tab of tabs) {
        tab.onclick = () => { open(tab); history.replaceState(null, "", tab.id === "tab-size" ? "#size" : "#commits"); };
        tab.onkeydown = event => {
            const next = {ArrowLeft: tabs[1 - tabs.indexOf(tab)], ArrowRight: tabs[1 - tabs.indexOf(tab)], Home: tabs[0], End: tabs[1]}[event.key];
            if (!next) return;
            event.preventDefault();
            next.focus();
            next.click();
        };
    }

    // ---- The map: a treemap, where the area of a box is its number of lines ----
    // Squarified layout: fill the short side with a row of boxes for as long as the boxes get squarer.
    function squares(items, x, y, w, h) {
        const out = [], rest = items.filter(i => i.value > 0).sort((a, b) => b.value - a.value);
        const scale = w * h / sum(rest, i => i.value);
        while (rest.length) {
            const side = Math.min(w, h), row = [];
            let area = 0, worst = Infinity;
            while (rest.length) {
                const a = rest[0].value * scale, total = area + a;
                const next = Math.max(...[...row, rest[0]].map(i => { const v = i.value * scale; return Math.max(side * side * v / (total * total), total * total / (side * side * v)); }));
                if (row.length && next > worst) break;
                worst = next;
                area = total;
                row.push(rest.shift());
            }
            const thick = area / side;
            let at = 0;
            for (const item of row) {
                const length = item.value * scale / thick;
                out.push(w >= h ? {item, x, y: y + at, w: thick, h: length} : {item, x: x + at, y, w: length, h: thick});
                at += length;
            }
            if (w >= h) { x += thick; w -= thick; } else { y += thick; h -= thick; }
        }
        return out;
    }
    const lines = part => days[last].parts[part][0];
    const groups = part => data.inside[part].groups.map(({name, lines, where}) => ({name, value: lines, where}));
    const ours = sum(OURS, lines), others = sum(OTHERS, lines);
    let opened = null;
    function put(node, box, gap = 2) {
        Object.assign(node.style, {left: box.x + "px", top: box.y + "px", width: Math.max(1, box.w - gap) + "px", height: Math.max(1, box.h - gap) + "px"});
    }
    const kind = box => box.w < 78 || box.h < 62 ? " tiny" : box.w < 150 || box.h < 120 ? " small" : "";
    const big = (box, value) => Math.min(57, Math.max(22, Math.sqrt(box.w * box.h) / 6.6), (box.w - 34) / (size(value).length * 0.55));
    function words(name, value, share, box) {
        const span = el("span", {}, el("b", {textContent: name}));
        if (kind(box) === "") span.append(el("em", {textContent: size(value)}), share);
        else if (box.h > 44) span.append(size(value));
        span.style.setProperty("--big", big(box, value) + "px");
        return span;
    }
    function map() {
        const root = $("map"), w = root.clientWidth, h = root.clientHeight, phone = w < 700;
        if (!w) return;
        root.replaceChildren();
        $("map-back").hidden = opened === null;
        const title = $("map-title"), list = $("map-list");
        list.replaceChildren();
        if (opened !== null) {
            const inside = groups(opened), total = lines(opened);
            title.replaceChildren(el("p", {}, el("b", {textContent: `${parts[opened][0]}: ${full(total)} lines in ${full(data.inside[opened].files)} files`}), parts[opened][1]));
            for (const box of squares(inside, 0, 0, w, h)) {
                const tile = el("div", {className: "tile" + kind(box) + (opened > 5 ? " other" : ""), title: `${box.item.name}: ${full(box.item.value)} lines`}, words(box.item.name, box.item.value, percent(box.item.value / total) + " of " + parts[opened][0], box));
                tile.style.setProperty("--tone", `var(--p${opened})`);
                put(tile, box, 3);
                root.append(tile);
            }
            list.append(el("ul", {}, ...inside.map(g => el("li", {}, el("span", {textContent: g.name}), el("b", {textContent: full(g.value)}), el("small", {textContent: "Mostly in " + g.where.join(", ")})))));
            return;
        }
        const gap = 10, part = ours / (ours + others);
        const left = phone ? {x: 0, y: 0, w, h: (h - 64) * part} : {x: 0, y: 0, w: (w - gap) * part, h};
        const right = phone ? {x: 0, y: left.h + 64, w, h: (h - 64) * (1 - part)} : {x: left.w + gap, y: 0, w: (w - gap) * (1 - part), h};
        const head = (whose, value, box) => {
            const p = el("p", {}, el("b", {textContent: `${whose} ${size(value)} lines`}), percent(value / (ours + others)) + " of everything in the repository");
            if (!phone) p.style.width = box.w + "px";
            return p;
        };
        const second = head("Others wrote", others, right);
        title.replaceChildren(head("We wrote", ours, left));
        if (phone) {
            Object.assign(second.style, {position: "absolute", top: left.h + 10 + "px", margin: 0, color: "var(--muted)", lineHeight: 1.35});
            second.firstChild.style.cssText = "display:block;color:var(--text);font-size:1.3rem;letter-spacing:-0.02em";
            root.append(second);
        } else title.append(second);
        for (const [which, area, whole] of [[OURS, left, ours], [OTHERS, right, others]]) {
            for (const box of squares(which.map(p => ({part: p, value: lines(p)})), area.x, area.y, area.w, area.h)) {
                const p = box.item.part, share = percent(box.item.value / whole) + (p < 6 ? " of our work" : " of what others wrote");
                const tile = el("button", {type: "button", className: "tile" + kind(box) + (p > 5 ? " other" : "")});
                tile.dataset.part = p;
                tile.setAttribute("aria-label", `${parts[p][0]}: ${full(box.item.value)} lines, ${share}. Open to see what is inside.`);
                tile.title = parts[p][1] + " Open to see what is inside.";
                tile.style.setProperty("--tone", `var(--p${p})`);
                const top = {"": 62 + 1.1 * big(box, box.item.value), " small": 46, " tiny": parts[p][0].includes(" ") ? 48 : 34}[kind(box)];
                if (box.w > 3 && box.h - 3 > top) for (const cell of squares(groups(p), 0, top, box.w - 3, box.h - 3 - top)) {
                    const name = cell.item.name, line = el("i"), fits = kind(box) !== " tiny" && Math.max(...name.split(" ").map(word => word.length)) * 7.8 < cell.w - 14 && Math.ceil(name.length * 7.6 / (cell.w - 14)) * 17 < cell.h - 8;
                    if (fits) line.textContent = name;
                    put(line, cell, 0);
                    tile.append(line);
                }
                tile.append(words(parts[p][0], box.item.value, share, box));
                put(tile, box, 3);
                tile.onclick = () => { opened = p; grow(box, w, h); $("map-back").focus({preventScroll: true}); };
                root.append(tile);
            }
        }
    }
    // The opened part grows from the place it had.
    function grow(from, w, h) {
        map();
        for (const tile of $("map").children) {
            const end = {left: tile.style.left, top: tile.style.top, width: tile.style.width, height: tile.style.height}, n = parseFloat;
            Object.assign(tile.style, {transition: "none", left: from.x + n(end.left) / w * from.w + "px", top: from.y + n(end.top) / h * from.h + "px", width: n(end.width) / w * from.w + "px", height: n(end.height) / h * from.h + "px"});
            void tile.offsetWidth;
            tile.style.transition = "";
            Object.assign(tile.style, end);
        }
    }
    $("map-back").onclick = () => {
        const p = opened;
        opened = null;
        map();
        $("map").querySelector(`[data-part="${p}"]`)?.focus({preventScroll: true});
    };

    // ---- The year ----
    const NS = "http://www.w3.org/2000/svg";
    const shape = (tag, set, text) => { const node = document.createElementNS(NS, tag); for (const key in set) node.setAttribute(key, set[key]); if (text !== undefined) node.textContent = text; return node; };
    const begin = time(days[0].date), span = Math.max(1, time(days[last].date) - begin), calendarEnd = time(data.window[1]);
    // Two ways to divide the same lines. Each value starts with the lines held, those added or gained, and those removed or lost.
    const cuts = {
        parts: {names: parts.map(p => p[0]), about: parts.map(p => p[1]), tone: "--p", shown: new Set(OURS), values: i => days[i].parts, heads: ["Part", "Added", "Removed"]},
        types: null,
    };
    let cut = cuts.parts, mode = "lines", chosen = last;
    const months = [];
    for (let m = new Date(Date.UTC(+days[0].date.slice(0, 4), +days[0].date.slice(5, 7), 1)); m.getTime() / 864e5 <= Math.max(begin + span, calendarEnd); m.setUTCMonth(m.getUTCMonth() + 1)) months.push(m.toISOString().slice(0, 10));
    function step(top) {
        const rough = top / 4, power = 10 ** Math.floor(Math.log10(rough));
        return [1, 2, 2.5, 5, 10].map(k => k * power).find(s => s >= rough);
    }
    const tick = v => v === 0 ? "0" : Math.abs(v) >= 1e6 ? +(v / 1e6).toFixed(1) + "M" : Math.abs(v) >= 1e4 ? +(v / 1e3).toFixed(1) + "K" : full(v);
    function axis(svg, wide, high, low, top, X, name = tick) {
        const Y = v => 12 + (high - 40) * (1 - (v - low) / (top - low)), by = step(top - low);
        for (let v = Math.ceil(low / by) * by; v <= top * 1.0001; v += by) {
            svg.append(shape("path", {class: "grid", d: `M46 ${Y(v)}H${wide}`}), shape("text", {x: 38, y: Y(v) + 4, "text-anchor": "end"}, name(v)));
        }
        const seen = months.filter(m => X(time(m)) >= 46 && X(time(m)) < wide - 22), every = wide < 600 ? 2 : 1;
        seen.forEach((m, i) => { if (i % every === 0) svg.append(shape("text", {x: X(time(m)), y: high - 6}, when(m, {month: "short"}))); });
        return Y;
    }
    function near(t) {
        let best = 0;
        days.forEach((d, i) => { if (Math.abs(time(d.date) - t) < Math.abs(time(days[best].date) - t)) best = i; });
        return best;
    }
    function year() {
        const svg = $("year-chart"), wide = svg.clientWidth, high = wide < 600 ? 340 : 480;
        if (!wide) return;
        svg.replaceChildren();
        svg.setAttribute("viewBox", `0 0 ${wide} ${high}`);
        svg.style.height = high + "px";
        svg.setAttribute("aria-label", (mode === "change" ? "Lines added above the axis and removed below it, on each day of the year." : "Lines held on each day of the year, one layer for each row of the table.") + " The table beside it gives the numbers of the chosen day.");
        const on = [...cut.shown].sort((a, b) => a - b), X = t => 46 + (t - begin) / span * (wide - 46);
        const labels = mode === "change" ? changes(svg, on, X, wide, high) : layers(svg, on, X, wide, high);
        const now = X(time(days[chosen].date));
        svg.append(...labels, shape("path", {class: "at", id: "year-at", d: `M${now} 12V${high - 28}`}));
        svg.onpointermove = svg.onpointerdown = event => {
            const box = svg.getBoundingClientRect();
            choose(near(begin + (event.clientX - box.left - 46) / (wide - 46) * span));
        };
    }
    function layers(svg, on, X, wide, high) {
        const totals = days.map((_, i) => sum(on, p => cut.values(i)[p][0]));
        const Y = axis(svg, wide, high, 0, mode === "share" ? 1 : Math.max(...totals, 1), X, mode === "share" ? v => Math.round(v * 100) + "%" : tick);
        // A layer has its name where it is thick enough, near the end of the year.
        const labels = [], at = i => X(time(days[i].date)).toFixed(1), end = near(begin + span - 6);
        let floor = days.map(() => 0);
        for (const p of on) {
            const roof = days.map((_, i) => floor[i] + cut.values(i)[p][0] / (mode === "share" ? totals[i] || 1 : 1));
            const line = roof.map((v, i) => `${at(i)} ${Y(v).toFixed(1)}`).join("L"), back = floor.map((v, i) => `${at(i)} ${Y(v).toFixed(1)}`).reverse().join("L");
            svg.append(shape("path", {class: "layer", fill: `var(${cut.tone}${p})`, d: `M${line}L${back}Z`}));
            const start = near(time(days[end].date) - (cut.names[p].length * 8.2 + 6) / (wide - 46) * span);
            const top = Math.max(Y(roof[end]), Y(roof[start])), bottom = Math.min(Y(floor[end]), Y(floor[start]));
            if (bottom - top > 15 && wide > 600) labels.push(shape("text", {class: "name", x: at(end), y: (bottom + top) / 2 + 5, "text-anchor": "end"}, cut.names[p]));
            floor = roof;
        }
        return labels;
    }
    // Added above the axis, removed below it. A day is a bar.
    function changes(svg, on, X, wide, high) {
        const more = days.map((_, i) => sum(on, p => cut.values(i)[p][1])), less = days.map((_, i) => sum(on, p => cut.values(i)[p][2]));
        const Y = axis(svg, wide, high, -Math.max(...less), Math.max(...more, 1), X), thick = Math.max(1, (wide - 46) / span * 0.8);
        const bars = (list, sign) => list.map((v, i) => `M${(X(time(days[i].date)) - thick / 2).toFixed(1)} ${Y(0).toFixed(1)}V${Y(sign * v).toFixed(1)}h${thick.toFixed(1)}V${Y(0).toFixed(1)}Z`).join("");
        svg.append(shape("path", {class: "gained", d: bars(more, 1)}), shape("path", {class: "lost", d: bars(less, -1)}));
        return [];
    }
    const body = $("parts");
    function table() {
        $("cut-head").textContent = cut.heads[0];
        $("more-head").textContent = cut.heads[1];
        $("less-head").textContent = cut.heads[2];
        const shown = cut.shown;
        body.replaceChildren(...cut.names.map((name, p) => {
            const pick = el("button", {type: "button", textContent: name, title: cut.about[p] || ""});
            pick.style.setProperty("--tone", `var(${cut.tone}${p})`);
            pick.onclick = () => { if (shown.has(p)) { if (shown.size > 1) shown.delete(p); } else shown.add(p); year(); choose(chosen); };
            return el("tr", {}, el("th", {scope: "row"}, pick), el("td"), el("td"), el("td"));
        }), el("tr", {className: "sum"}, el("th", {textContent: "Shown", scope: "row"}), el("td"), el("td"), el("td")));
    }
    function choose(i) {
        chosen = i;
        const day = days[i], values = cut.values(i), on = [...cut.shown], [total, more, less] = [0, 1, 2].map(k => sum(on, p => values[p][k]));
        const share = mode === "share";
        $("held-head").textContent = share ? "Share" : "Lines";
        cut.names.forEach((_, p) => {
            const row = body.children[p], [held, gained, lost] = values[p], shown = cut.shown.has(p);
            row.className = shown ? "" : "off";
            row.querySelector("button").setAttribute("aria-pressed", shown);
            row.children[1].textContent = share ? (shown ? (held / (total || 1) * 100).toFixed(1) + "%" : "") : full(held);
            row.children[2].textContent = full(gained);
            row.children[3].textContent = full(lost);
        });
        [share ? "100%" : full(total), full(more), full(less)].forEach((text, k) => { body.lastChild.children[k + 1].textContent = text; });
        const everything = on.length === cut.names.length, work = cut === cuts.parts && on.length === OURS.length && OURS.every(p => cut.shown.has(p));
        const subject = everything ? "the whole repository held" : work ? "our work held" : "the rows shown held";
        $("year-say").replaceChildren(el("b", {textContent: long(day.date)}), `: ${subject} ${size(total)} lines. ` + (cut === cuts.parts ? `The day added ${many(more, "line")} and removed ${full(less)}.` : `Files grew by ${many(more, "line")} and shrank by ${full(less)}.`));
        const slide = $("day");
        slide.value = i;
        slide.setAttribute("aria-valuetext", long(day.date));
        const svg = $("year-chart"), line = $("year-at");
        if (line) line.setAttribute("d", line.getAttribute("d").replace(/^M[\d.]+/, "M" + (46 + (time(day.date) - begin) / span * (svg.clientWidth - 46))));
        if ($("types").open) types();
    }
    $("day").max = last;
    $("day").oninput = event => choose(+event.target.value);
    for (const button of document.querySelectorAll(".act [data-mode]")) button.onclick = () => {
        mode = button.dataset.mode;
        press("mode", button);
        year();
        choose(chosen);
    };
    for (const button of document.querySelectorAll(".act [data-cut]")) button.onclick = () => {
        cut = cuts[button.dataset.cut];
        press("cut", button);
        table();
        year();
        choose(chosen);
    };

    // The types of file come from the size record of the site, the file today's page reads.
    let record = null;
    function types() {
        if (!record) return;
        const day = days[chosen], held = record.days.get(day.date), of = id => held.sections[id] || {}, go = id => of(id).go || {};
        const row = (tag, cells) => el("tr", {}, ...cells.map((c, i) => el(i && tag === "td" ? "td" : "th", {textContent: typeof c === "number" ? full(c) : c, ...(i ? {} : {scope: tag === "td" ? "row" : "col"})})));
        const fields = ["files", "lines", "gained", "lost"];
        $("by-type").replaceChildren(el("thead", {}, row("th", ["Type of file", "Files", "Lines", "Gained", "Lost"])),
            el("tbody", {}, ...record.sections.map(s => row("td", [s.label, ...fields.map(f => of(s.id)[f] || 0)])), row("td", ["All", ...fields.map(f => sum(record.sections, s => of(s.id)[f] || 0))])));
        const production = "go-production", tests = "go-tests", third = "third-party-go";
        const counts = (name, pick) => row("td", [name, pick(production), pick(tests), pick(production) + pick(tests), pick(third)]);
        $("go").replaceChildren(
            el("table", {}, el("thead", {}, row("th", ["Go", "Go production", "Go tests", "Both together", "Third-party Go"])), el("tbody", {},
                counts("Files", id => of(id).files || 0), counts("Code", id => go(id).code || 0), counts("Blank", id => go(id).blank || 0), counts("Comments", id => go(id).comment || 0), counts("Total", id => of(id).lines || 0))),
            el("p", {textContent: `On ${short(day.date)}, all Go files together held ${full(sum([production, tests, third], id => of(id).lines || 0))} lines. The third-party Go comes from ${many(held.modules, "module")}.`}));
    }
    $("types").ontoggle = types;
    fetch($("view-size").dataset.history).then(response => {
        if (!response.ok) throw new Error("the server answered " + response.status);
        return response.json();
    }).then(file => {
        const held = new Map(file.days.map(d => [d.date, d]));
        if (!days.every(d => held.has(d.date))) throw new Error("it was recorded before this page was built");
        record = {sections: file.sections, days: held};
        const values = days.map(d => file.sections.map(({id}) => { const s = held.get(d.date).sections[id] || {}; return [s.lines || 0, s.gained || 0, s.lost || 0]; }));
        cuts.types = {names: file.sections.map(s => s.label), about: [], tone: "--t", shown: new Set(file.sections.keys()), values: i => values[i], heads: ["Type of file", "Gained", "Lost"]};
        document.querySelector('.act [data-cut="types"]').disabled = false;
        types();
    }).catch(error => {
        $("types-error").hidden = false;
        $("types-error").textContent = `The size record could not be read (${error.message}), so the tables below stay on the last recorded day.`;
    });

    // ---- The commit calendar ----
    const none = parts.map(() => 0), empty = {commits: 0, touched: none, added: none, removed: none};
    const dates = Array.from({length: calendarEnd - begin + 1}, (_, i) => date(begin + i));
    const log = dates.map(d => data.commits[d] || empty);
    // The counts start with the window of the calendar, which is at most a year. The squares before it stay.
    const from = Math.max(0, dates.indexOf(data.window[0])), start = dates[from], finish = dates.length - 1;
    // The lines leave out the code from others, as on today's page.
    const COUNTED = [...OURS, 7], counted = list => sum(COUNTED, p => list[p]);
    let metric = "commits", only = null, picked = finish;
    const value = i => metric === "commits" ? (only === null ? log[i].commits : log[i].touched[only]) : (only === null ? counted(log[i].added) : log[i].added[only]);
    const gone = i => only === null ? counted(log[i].removed) : log[i].removed[only];
    const touch = $("touch");
    [null, ...OURS].forEach(p => {
        const button = el("button", {type: "button"}, ...(p === null ? [] : [el("i")]), p === null ? "Everything" : parts[p][0]);
        if (p !== null) button.style.setProperty("--tone", `var(--p${p})`);
        button.setAttribute("aria-pressed", p === null);
        button.onclick = () => { only = p; [...touch.children].forEach(b => b.setAttribute("aria-pressed", b === button)); colour(); };
        touch.append(button);
    });
    for (const button of document.querySelectorAll(".act [data-metric]")) button.onclick = () => {
        metric = button.dataset.metric;
        press("metric", button);
        colour();
    };
    const cells = [];
    dates.forEach((day, i) => {
        if (!i || day.endsWith("-01")) {
            const box = el("div");
            $("cal").append(el("div", {className: "month"}, el("h3", {textContent: when(day, {month: "long", ...(!i || day.slice(5, 7) === "01" ? {year: "numeric"} : {})})}), box));
            const blank = (new Date(day.slice(0, 8) + "01T00:00:00Z").getUTCDay() + 6) % 7 + (+day.slice(8) - 1);
            for (let k = blank % 7; k > 0; k--) box.append(el("u"));
        }
        const cell = el("button", {type: "button", textContent: +day.slice(8), tabIndex: -1});
        cell.onpointerenter = cell.onfocus = cell.onclick = () => pick(i);
        cell.onkeydown = event => {
            const next = {ArrowRight: i + 1, ArrowLeft: i - 1, ArrowDown: i + 7, ArrowUp: i - 7, Home: 0, End: finish}[event.key];
            if (next === undefined) return;
            event.preventDefault();
            cells[Math.min(finish, Math.max(0, next))].focus();
        };
        cells.push(cell);
        $("cal").lastChild.lastChild.append(cell);
    });
    const about = () => only === null ? "" : " that touched " + (only === 2 ? "le" : only === 0 ? "Ze" : "the " + {1: "tests", 3: "website", 4: "documentation", 5: "plans"}[only]);
    function colour() {
        // Five colours with the same number of days in each, so that one huge day does not flatten the rest.
        const sorted = dates.map((_, i) => value(i)).filter(v => v > 0).sort((a, b) => a - b);
        const round = v => { const p = 10 ** Math.max(0, Math.floor(Math.log10(v || 1)) - 1); return Math.max(1, Math.round(v / p) * p); };
        const edges = [...new Set([1, ...[0.2, 0.4, 0.6, 0.8].map(q => round(sorted[Math.floor(sorted.length * q)] || 1))])];
        const level = v => v > 0 ? edges.filter(e => v >= e).length || 1 : 0;
        const what = metric === "commits" ? "commit" : "line";
        cells.forEach((cell, i) => { cell.className = "v" + level(value(i)) + (i === picked ? " on" : ""); cell.setAttribute("aria-label", `${long(dates[i])}: ${many(value(i), what)}`); });
        $("cal-key").replaceChildren(el("span", {}, el("i"), "None"), ...edges.map((e, k) => el("span", {}, el("i", {className: "v" + (k + 1)}), k + 1 < edges.length ? `${full(e)} to ${full(edges[k + 1] - 1)}` : `${full(e)} or more`)));
        const counting = dates.map((_, i) => i).slice(from), values = counting.map(value), most = Math.max(...values), best = from + values.indexOf(most);
        const total = sum(values), active = values.filter(Boolean).length, period = ` from ${short(start)} to ${short(dates[finish])}`;
        const p = $("cal-sum");
        if (metric === "commits") p.replaceChildren(el("b", {textContent: full(total) + " commits"}), `${about()}${period}, on ${active === values.length ? "every one of the " + active : full(active) + " of the " + values.length} days. The busiest was ${short(dates[best])}, with ${full(most)}.`);
        else {
            const out = sum(counting, gone);
            p.replaceChildren(el("b", {textContent: full(total) + " lines added"}), `${only === null ? "" : " to " + parts[only][0]}${period}, and ${full(out)} removed. The difference is ${full(total - out)}. Lines were added on ${full(active)} of the ${values.length} days. The most in one day was ${full(most)}, on ${short(dates[best])}.`);
        }
        pick(picked);
        growth();
    }
    function pick(i) {
        cells[picked].classList.remove("on");
        cells[picked].tabIndex = -1;
        picked = i;
        cells[i].classList.add("on");
        cells[i].tabIndex = 0;
        const {commits, touched, added, removed} = log[i], box = $("cal-day");
        const list = metric === "commits" ? touched : added, most = Math.max(1, ...COUNTED.map(p => list[p]));
        const rows = COUNTED.filter(p => list[p]).sort((a, b) => list[b] - list[a]).map(p => { const bar = el("i"); bar.style.setProperty("--tone", `var(--p${p})`); bar.style.width = list[p] / most * 100 + "%"; return el("li", {}, el("span", {textContent: parts[p][0]}), full(list[p]), bar); });
        box.replaceChildren(el("h3", {textContent: long(dates[i])}));
        if (!commits) { box.append(el("p", {textContent: "No commit on this day."})); return total(); }
        const theirs = added[6] || removed[6] ? ` Code from others: ${full(added[6])} added, ${full(removed[6])} removed.` : "";
        box.append(el("strong", {textContent: many(commits, "commit")}), el("p", {textContent: `${many(counted(added), "line")} added, ${full(counted(removed))} removed.${theirs}`}),
            el("p", {textContent: metric === "commits" ? "Commits that touched each part:" : "Lines added to each part:"}), el("ul", {}, ...rows));
        total();
    }
    // Everything since the calendar started to count, added up.
    let sums = [], place = null;
    function growth() {
        const svg = $("total-chart"), wide = svg.clientWidth, high = 240;
        if (!wide) return;
        const both = metric === "lines" && only === null;
        let added = 0, removed = 0, all = 0;
        sums = [];
        for (let i = from; i <= finish; i++) {
            added += value(i);
            if (metric === "lines") removed += gone(i);
            all += sum(log[i].added) - sum(log[i].removed);
            sums.push({held: added - removed, added, removed, all});
        }
        $("total-title").textContent = metric === "commits" ? "Commits added up" : "Lines added up";
        svg.replaceChildren();
        svg.setAttribute("viewBox", `0 0 ${wide} ${high}`);
        svg.style.height = high + "px";
        const held = sums.map(s => s.held), whole = both ? sums.map(s => s.all) : [];
        const low = Math.min(0, ...held, ...whole), top = Math.max(1, ...held, ...whole);
        const X = t => 46 + (t - time(start)) / Math.max(1, finish - from) * (wide - 46), Y = axis(svg, wide, high, low, top, X);
        const path = list => "M" + list.map((v, k) => `${X(time(dates[from + k])).toFixed(1)} ${Y(v).toFixed(1)}`).join("L");
        svg.append(shape("path", {class: "total-fill", d: path(held) + `L${wide} ${Y(0)}L46 ${Y(0)}Z`}), shape("path", {class: "total-line", d: path(held)}));
        if (both) svg.append(shape("path", {class: "total-line all", d: path(whole)}));
        svg.append(shape("path", {class: "at", id: "total-at"}));
        place = i => $("total-at").setAttribute("d", i < from ? "" : `M${X(time(dates[i]))} 12V${high - 28}`);
        svg.onpointermove = svg.onpointerdown = event => pick(Math.min(finish, Math.max(from, from + Math.round((event.clientX - svg.getBoundingClientRect().left - 46) / (wide - 46) * (finish - from)))));
        total();
    }
    const slide = $("total-day");
    slide.min = from;
    slide.max = finish;
    slide.oninput = () => pick(+slide.value);
    function total() {
        if (!place || !sums.length) return;
        place(picked);
        const k = picked - from, say = $("total-say"), day = short(dates[picked]);
        slide.value = Math.max(from, picked);
        if (k < 0) say.textContent = `This count starts on ${short(start)}.`;
        else if (metric === "commits") say.textContent = `From ${short(start)} to ${day}: ${full(sums[k].held)} commits${about()}.`;
        else say.textContent = `From ${short(start)} to ${day}, added minus removed: ${full(sums[k].held)} lines${only === null ? "" : " of " + parts[only][0]}. ${full(sums[k].added)} were added and ${full(sums[k].removed)} removed.${only === null ? ` With the code copied from others, the dashed line: ${full(sums[k].all)}.` : ""}`;
        slide.setAttribute("aria-valuetext", say.textContent);
        $("total-chart").setAttribute("aria-label", say.textContent);
    }

    function draw() {
        if (!$("view-size").hidden) { map(); year(); choose(chosen); } else colour();
    }
    let seen = innerWidth;
    addEventListener("resize", () => { if (innerWidth !== seen) { seen = innerWidth; draw(); } });
    table();
    open(location.hash === "#commits" ? tabs[1] : tabs[0]);
})();
