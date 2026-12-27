// website/preview/ready.html. internal/le/site/preview_ready.go computes the data this draws.
(() => {
    const root = document.getElementById("ready"), workBox = document.getElementById("work"), source = document.getElementById("ready-data");
    if (!root || !workBox || !source) return;
    const data = JSON.parse(source.textContent);
    const known = new Map(data.items.map((item) => [item.k, item])), areas = new Map(data.areas.map((area) => [area.id, area]));
    const states = {
        proven: ["Proven", "Built in full, and it passed all our release checks."],
        full: ["Built in full", "It runs today. It has not passed all our release checks."],
        part: ["Built in part", "You can use it today, with gaps that we name."],
        none: ["Missing", "Ze does not have it."],
    };
    const levels = {
        supported: ["Supported", "It passed all our release checks."],
        experimental: ["Experimental", "It works through its normal commands, but it has not passed all our release checks."],
        "stub-backed": ["Stub-backed", "We tested it against a stand-in, not against the real outside system."],
    };
    const work = [["build", "to build"], ["fix", "to fix"], ["prove", "to prove"], ["ship", "to package and publish"]];
    const order = Object.keys(states);
    const esc = (text) => String(text).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
    const mark = (state, met) => `<i class="m ${state}${met ? " met" : ""}" aria-hidden="true"></i>`;
    const link = (href, text) => `<a href="${esc(href)}">${esc(text)}</a>`;
    const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;
    const list = (words) => (words.length > 1 ? `${words.slice(0, -1).join(", ")} and ${words.at(-1)}` : words[0]);
    // A recorded pass, not a written test.
    const ran = (item) => !!item.i && item.i.k === "run";
    const isBase = (item) => !!item.need && item.need.o === "base";
    // The same rule as readySlug in Go: "Prefix limits" becomes prefix-limits.
    const slug = (text) => text.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");

    let job = null, filter = "", picked = -1, shown = [], opener = null;

    // What the map holds now: every feature, or the needs of one job.
    const collect = () => (job
        ? job.needs.map((need) => { const item = known.get(need.k); return { ...item, s: need.s || item.s, n: need.n || item.n, g: need.g || item.g, need }; })
        : data.items.filter((item) => !item.x));
    const count = (state) => shown.filter((item) => item.s === state).length;
    // The features on show, each one once: a list can name two parts of one feature.
    const features = () => (job ? [...new Set(job.needs.map((need) => need.k))].map((key) => known.get(key)) : shown);

    root.innerHTML = `<div class="jobs" role="group" aria-label="What do you need?"><span>I need</span>
        <button type="button" data-job="">Everything</button>${data.jobs.map((j) => `<button type="button" data-job="${esc(j.id)}">${esc(j.label)}</button>`).join("")}</div>
        <div class="verdict" aria-live="polite"></div>
        <div class="counts" role="group" aria-label="Show one state only"></div>
        <div class="under"><div class="facts"><p class="others"></p><p class="changed"></p></div><span class="copied" role="status"></span><button type="button" class="copy">Copy this list</button></div>
        <div class="stage"><aside class="read" aria-label="Summary"></aside>
        <div class="box" role="group" aria-label="The router, with each feature where it works. Arrow keys move between features."></div>
        <aside class="read sheet" aria-live="polite" aria-label="The feature you chose" tabindex="-1" hidden></aside></div>`;
    const [verdict, counts, others, changed, copied, stage, read, box, sheet] = ["verdict", "counts", "others", "changed", "copied", "stage", "read", "box", "sheet"].map((name) => root.querySelector("." + name));

    const drawVerdict = () => {
        const full = count("full") + count("proven"), part = count("part"), none = count("none"), proven = count("proven");
        if (job) {
            const own = job.needs.filter((need) => need.o !== "base").length;
            verdict.innerHTML = `<h2>${esc(job.who)} needs ${shown.length} things. Ze has <b>${full} in full</b> and <b>${part} in part</b>. <b>${none === 1 ? "1 is" : none + " are"} missing.</b></h2><p>${own} are for this job, and ${shown.length - own} are for every router.</p>`;
        } else {
            const title = data.unproven ? "Most of it is built. Almost none of it is proven." : `${full} features are built in full. ${proven} ${proven === 1 ? "is" : "are"} proven.`;
            const checks = proven ? `${data.unproven ? "but only " : ""}${plural(proven, "has", "have")} passed all our release checks${data.proven ? `: ${esc(data.proven)}` : ""}` : "but none has passed all our release checks";
            verdict.innerHTML = `<h2>${title}</h2><p>Ze has ${data.declared} listed features. ${full} are built in full, ${data.unproven || !proven ? "" : "and "}${checks}.</p>`;
        }
        counts.innerHTML = order.map((state) => `<button type="button" data-state="${state}" aria-pressed="${filter === state}" ${count(state) ? "" : "disabled"}>${mark(state)}<b>${count(state)}</b><span>${states[state][0]}</span></button>`).join("");
    };

    const drawFacts = () => {
        const seen = features(), kind = (k) => seen.filter((item) => item.i && item.i.k === k).length;
        const [run, written, own] = ["run", "written", "own"].map(kind), all = run + written + own;
        others.innerHTML = `<b>With other software:</b> ${plural(all, "feature here speaks", "features here speak")} to other software. ${run ? plural(run, "has", "have") : "None has"} a recorded pass against it.${written ? ` For ${written}${run ? " more" : ""}, a test is written but no pass is recorded.` : ""}${own ? ` ${plural(own, "has", "have")} only our own tests.` : ""}`;

        // Without the history of the declarations we know nothing about changes, so we say nothing.
        changed.hidden = !data.dated;
        if (!data.dated) return;
        const built = (state) => state === "full" || state === "proven", dated = seen.filter((item) => item.b), old = dated.filter((item) => item.b !== "new");
        const up = old.filter((item) => !built(item.b) && built(item.s)).length, down = old.filter((item) => built(item.b) && !built(item.s)).length;
        const lost = old.filter((item) => item.b === "proven" && item.s !== "proven").length, won = old.filter((item) => item.b !== "proven" && item.s === "proven").length;
        const fresh = dated.length - old.length;
        const say = [up && `${up} went to built in full`, down && `${down} went back from full`, won && `${plural(won, "is", "are")} now proven`, lost && `${lost} lost the "proven" mark`, fresh && `${plural(fresh, "is", "are")} new on our list`].filter(Boolean);
        changed.innerHTML = `<b>Last 30 days:</b> ${say.length ? list(say) : "nothing on this list changed its state"}.${!job && down + lost && data.note ? ` ${esc(data.note)}` : ""}`;
    };

    const drawMap = () => {
        const cell = (item) => {
            const label = `${item.n}: ${states[item.s][0].toLowerCase()}${ran(item) ? ", a test with other software has a recorded pass" : ""}`;
            return `<button type="button" class="cell${isBase(item) ? " base" : ""}" data-at="${shown.indexOf(item)}" tabindex="-1" aria-label="${esc(label)}">${mark(item.s, ran(item))}${job ? `<span>${esc(item.n)}</span>` : ""}</button>`;
        };
        const many = (id) => shown.filter((item) => item.p === id).length;
        box.classList.toggle("named", !!job);
        // For one job, a part of the router that the list does not use gives its room to the others.
        const span = {};
        if (job) [["manage", "watch"], ["tunnels", "routes", "services"]].forEach((row) => {
            const used = row.filter(many), total = used.reduce((sum, id) => sum + many(id), 0);
            let room = 12 - 2 * (row.length - used.length) - 3 * used.length;
            row.forEach((id) => { span[id] = many(id) ? 3 : 2; });
            [...used].sort((a, b) => many(b) - many(a)).forEach((id, i, all) => {
                const more = i === all.length - 1 ? room : Math.min(room, Math.round(room * many(id) / total));
                span[id] += more;
                room -= more;
            });
        });
        const parts = data.places.map(({ id, name, note }) => {
            const mine = shown.filter((item) => item.p === id).sort((a, b) => isBase(a) - isBase(b) || order.indexOf(a.s) - order.indexOf(b.s));
            const cells = mine.length ? `<div class="cells">${mine.map(cell).join("")}</div>` : '<p class="idle">Not on this list</p>';
            const cables = id === "packets" ? '<span class="cable in">Internet</span><span class="cable out">Your network</span>' : "";
            return `<section class="place ${id}${mine.length ? "" : " off"}"${span[id] ? ` style="grid-column:span ${span[id]}"` : ""}><h3>${esc(name)}</h3><small>${esc(note)}</small>${cells}${cables}</section>`;
        });
        const off = job ? data.places.filter(({ id }) => !many(id)).map(({ name }) => esc(name)) : [];
        if (off.length) parts.push(`<p class="fold">Not on this list: ${off.join("; ")}.</p>`);
        if (job) parts.push(`<p class="note">A name without a border is something every router needs.${shown.some(ran) ? " A dot on a square means that at least one of its tests with other software has a recorded pass." : ""}</p>`);
        box.innerHTML = parts.join("");
        dim();
    };

    const cells = () => [...box.querySelectorAll(".cell")];
    const dim = () => {
        cells().forEach((cell) => {
            const at = +cell.dataset.at;
            cell.classList.toggle("dim", !!filter && shown[at].s !== filter);
            cell.classList.toggle("on", at === picked);
            cell.tabIndex = -1;
        });
        const stop = box.querySelector(".cell.on") || box.querySelector(".cell:not(.dim)");
        if (stop) stop.tabIndex = 0;
    };

    const names = (state) => {
        const found = shown.map((item, at) => [item, at]).filter(([item]) => item.s === state);
        const rows = (some) => `<ul class="names">${some.map(([item, at]) => `<li><button type="button" data-go="${at}">${esc(item.n)}</button>${item.g[0] ? `<small>${esc(item.g[0])}</small>` : ""}</li>`).join("")}</ul>`;
        // For a job, what every router needs stays folded: the gaps of the job itself come first.
        const [own, base] = [false, true].map((is) => found.filter(([item]) => (!filter && state === "part" && isBase(item)) === is));
        return found.length ? `<h4>${mark(state)}${states[state][0]}</h4>${rows(own)}${base.length ? `<details><summary>${base.length} more that every router needs</summary>${rows(base)}</details>` : ""}` : "";
    };

    const drawRead = () => {
        read.classList.toggle("first", !!filter || !!job);
        read.classList.toggle("long", !!filter);
        if (filter) read.innerHTML = `<p>${states[filter][1]}</p>${names(filter)}`;
        else if (job) read.innerHTML = `<h3>Look at these first</h3>${names("none")}${names("part")}`;
        else read.innerHTML = `<h3>How to read it</h3><dl>${order.map((state) => `<div>${mark(state)}<dt>${states[state][0]}</dt><dd>${states[state][1]}</dd></div>`).join("")}<div>${mark("full", true)}<dt>With a dot</dt><dd>We ran at least one of its tests against other software, and the pass is recorded. It is a step towards proven, not proven. A test that is only written gives no dot.</dd></div></dl><p>Each square is one feature. Choose one to see what it does and what is missing.</p><p class="links">${link(data.checks, "What the release checks ask")}</p>`;
        read.scrollTop = 0;
    };

    // What the tests against other software prove, and what they do not.
    const proof = (i) => {
        if (i.k === "none") return "<p>There is nothing to run it against.</p>";
        if (i.k === "own") return "<p>Only our own tests so far. Its record names no test against other software.</p>";
        const who = i.who ? esc(list(i.who)) : "other software", all = i.k === "run" && i.n === i.of;
        const later = i.ch ? " The set-up of these tests changed after that, and no newer pass is recorded." : "";
        const text = all
            ? `<b>Run against ${who}.</b> ${i.of === 1 ? "The test" : `All ${i.of} tests`} passed, last on ${esc(i.day)}.${later}`
            : i.k === "run"
                ? `<b>${i.n} of ${i.of} tests ${i.n === 1 ? "has" : "have"} a recorded pass</b>, last on ${esc(i.day)}. The tests use ${who}.${later}`
                : `<b>${i.of === 1 ? "A test is" : `${i.of} tests are`} written with ${who}.</b> No pass is recorded, so we do not count it as proof.`;
        const proves = i.p ? `<p>${all ? "What it proved" : i.k === "run" ? "What a pass of all of them would prove" : "What a pass would prove"}: ${esc(i.p)}</p>` : "";
        return `<p>${text}</p>${proves}${i.not ? `<p class="limit">${esc(i.not)}</p>` : ""}<p>${link(data.tests, "How we test with other software")}</p>`;
    };

    const whys = {
        page: () => `On this list because ${link(job.u, job.t)} uses it.`,
        added: () => "On this list because we added it. Your network may not need it.",
        base: () => "On every list, because we think every router needs it.",
    };
    const detail = (item) => {
        const area = areas.get(item.a), level = levels[item.l], need = item.need || {};
        const bits = [`<button type="button" class="close">Close</button><div class="now">${mark(item.s, ran(item))}${states[item.s][0]}</div><h3>${esc(item.n)}</h3>`];
        const does = need.cut ? `This is part of the feature "${esc(known.get(need.k).n)}".` : esc(item.t || "");
        if (does) bits.push(`<p>${does}</p>`);
        if (item.h) bits.push(`<p>${esc(list(item.h))} ${item.h.length > 1 ? "have" : "has"} it, at least in part.</p>`);
        if (item.g.length) bits.push(`<h4>${item.s === "none" && !need.k ? "Where it is" : "What is missing"}</h4><ul class="gaps">${item.g.map((gap) => `<li>${esc(gap)}</li>`).join("")}</ul>`);
        if (item.i && item.s !== "none") bits.push(`<h4>With other software${need.cut ? ", for the whole feature" : ""}</h4>${proof(item.i)}`);
        if (level && item.s !== "none") bits.push(`<h4>How sure are we?</h4><p><b>${level[0]}.</b> ${level[1]}</p>`);
        if (item.x) bits.push("<h4>How sure are we?</h4><p>No feature record covers it yet, so we have not rated it.</p>");
        if (area) bits.push(`<p>It belongs to <b>${esc(area.n)}</b>. There, the plan for the first release ${area.fix ? `still has ${plural(area.fix, "thing", "things")} to fix` : "has nothing left to fix"}.</p>`);
        if (need.o) bits.push(`<p class="why">${whys[need.o]()}</p>`);
        // Only a declared feature has a level. The rest come from the comparison.
        const links = [item.d && link(item.d, "Read how to use it"), need.w && need.w !== item.u && link(need.w, "Where this gap is written"), link(item.u, item.l ? "See the full record" : "See the comparison")].filter(Boolean);
        return `${bits.join("")}<p class="links">${links.join("")}</p>`;
    };
    const drawSheet = (at = picked) => {
        sheet.hidden = at < 0;
        stage.classList.toggle("open", at >= 0);
        if (at >= 0) sheet.innerHTML = detail(shown[at]);
        sheet.scrollTop = 0;
    };

    // The work left, with the areas of this list first. The area comes from the declaration of each feature.
    const drawWork = () => {
        const all = [...data.areas].sort((a, b) => b.left - a.left), most = Math.max(1, ...all.map((area) => area.left));
        const keys = job ? [...new Set(job.needs.map((need) => need.k))] : [], on = (area) => keys.filter((key) => known.get(key).a === area.id).length;
        const mine = all.filter((area) => (job ? on(area) : area.left)), rest = job ? all.filter((area) => !on(area) && area.left) : [];
        const sum = (some, kind) => some.reduce((total, area) => total + area[kind], 0);
        const row = (area) => `<li><span>${esc(area.n)}${on(area) ? `<small>${on(area)} on your list</small>` : ""}</span><b>${area.left}</b><i class="bar" style="width:${area.left / most * 100}%">${work.filter(([kind]) => area[kind]).map(([kind]) => `<i class="${kind}" style="flex:${area[kind]}"></i>`).join("")}</i></li>`;
        const blank = keys.filter((key) => !areas.has(known.get(key).a)).length, flow = data.flow, them = blank === 1 ? "it" : "them";
        const title = job ? `${sum(mine, "left")} of the ${data.left} pieces of work left are in areas on this list` : `${data.left} pieces of work left before the first release`;
        const text = job
            ? `We count work by area, and an area is wider than your list. Much of this work will not touch you.${blank ? ` ${plural(blank, "thing on the list has", "things on the list have")} no area, because Ze does not have ${them} or no feature record covers ${them}. We cannot count work for ${them}.` : ""}`
            : `Some are small and some are large.${flow ? ` New ones still appear: since ${esc(flow.since)} we closed ${flow.closed}, added ${flow.added}, and moved ${flow.moved} to after the release.` : ""}`;
        const done = all.filter((area) => !area.left).map((area) => esc(area.n));
        const key = work.filter(([kind]) => kind !== "build" || sum(all, kind)).map(([kind, words]) => `<li><i class="${kind}"></i><b>${sum(mine, kind)}</b> ${words}</li>`).join("");
        workBox.innerHTML = `<header><h2>${title}</h2><p>${text}</p><ul class="work-key">${key}</ul></header>
            <div><ol class="work-bars">${mine.map(row).join("")}</ol>${rest.length ? `<h3>Not on this list: ${sum(rest, "left")}</h3><ol class="work-bars away">${rest.map(row).join("")}</ol><p class="fold">${rest.map((area) => `${esc(area.n)} ${area.left}`).join("; ")}.</p>` : ""}</div>
            ${job || !done.length ? "" : `<p class="none-left">Nothing left before the first release: ${done.join("; ")}. Their known gaps wait until after it.</p>`}`;
    };

    // Every choice has an address: #internet-edge, or #internet-edge/snmp for one feature of it.
    const address = (at) => {
        const base = job ? job.id : at >= 0 ? "everything" : "";
        return base ? `#${base}${at >= 0 ? "/" + slug(shown[at].n) : ""}` : "";
    };
    const remember = (replace) => {
        const to = address(picked);
        if (to !== location.hash) history[replace ? "replaceState" : "pushState"](null, "", to || location.pathname + location.search);
    };

    // Plain text for a message or a ticket.
    const asText = () => {
        const met = (item) => (ran(item) ? ` [${item.i.n} of ${item.i.of} tests with other software passed]` : "");
        const part = (state, title) => {
            const found = shown.filter((item) => item.s === state);
            return found.length ? [`${title} (${found.length})`, ...found.map((item) => `- ${item.n}${met(item)}${item.g.length ? `: ${item.g.join("; ")}` : ""}`), ""] : [];
        };
        return [`What is ready in Ze, ${data.date}`, "Ze is pre-release. Try it in a lab, not in your network.", "", verdict.querySelector("h2").textContent, others.textContent, "",
            ...part("proven", "Built in full, and passed all our release checks"), ...part("full", "Built in full, but has not passed all our release checks"),
            ...part("part", "Built in part, and what is missing"), ...part("none", "Missing"), location.href.split("#")[0] + address(-1)].join("\n");
    };
    const copy = async () => {
        let done = true;
        try { await navigator.clipboard.writeText(asText()); } catch {
            // A page over plain HTTP has no clipboard, so copy a selection instead.
            const area = document.createElement("textarea");
            area.value = asText();
            document.body.append(area);
            area.select();
            done = document.execCommand("copy");
            area.remove();
            root.querySelector(".copy").focus();
        }
        copied.textContent = done ? "Copied" : "Your browser refused the copy";
        setTimeout(() => { copied.textContent = ""; }, 4000);
    };

    const show = (id) => {
        job = data.jobs.find((j) => j.id === id) || null;
        filter = "";
        picked = -1;
        shown = collect();
        root.querySelectorAll("[data-job]").forEach((b) => b.setAttribute("aria-pressed", b.dataset.job === (job ? job.id : "")));
        [drawVerdict, drawFacts, drawMap, drawRead, () => drawSheet(), drawWork].forEach((draw) => draw());
    };
    // Follow the address: a link somebody sent, Back, or Forward.
    const follow = () => {
        const [id, name] = location.hash.slice(1).split("/"), to = data.jobs.some((j) => j.id === id) ? id : "";
        if (!shown.length || to !== (job ? job.id : "")) show(to);
        picked = name ? shown.findIndex((item) => slug(item.n) === name) : -1;
        dim();
        drawSheet();
    };
    const pick = (at, replace) => {
        picked = at;
        dim();
        drawSheet();
        remember(replace);
    };
    const close = () => {
        const at = picked, back = opener && opener.isConnected ? opener : box.querySelector(`[data-at="${at}"]`);
        pick(-1);
        if (back) back.focus({ preventScroll: true });
        opener = null;
    };

    root.addEventListener("click", (event) => {
        const hit = event.target.closest("button");
        if (!hit) return;
        if (hit.dataset.job !== undefined) {
            show(hit.dataset.job);
            remember();
        } else if (hit.dataset.state) {
            const state = hit.dataset.state;
            filter = filter === state ? "" : state;
            if (picked >= 0) pick(-1);
            drawVerdict();
            dim();
            drawRead();
            counts.querySelector(`[data-state="${state}"]`).focus();
        } else if (hit.classList.contains("copy")) copy();
        else if (hit.classList.contains("close")) close();
        else if (hit.dataset.at) {
            opener = hit;
            if (+hit.dataset.at === picked) close();
            else pick(+hit.dataset.at);
        } else if (hit.dataset.go) {
            opener = hit;
            pick(+hit.dataset.go);
            sheet.focus({ preventScroll: true });
        }
    });

    // A mouse shows a feature by passing over it, until one is chosen.
    if (matchMedia("(hover: hover) and (min-width: 1001px)").matches) {
        box.addEventListener("pointerover", (event) => {
            const cell = event.target.closest(".cell");
            if (picked < 0 && cell) drawSheet(+cell.dataset.at);
        });
        box.addEventListener("pointerleave", () => { if (picked < 0) drawSheet(); });
    }

    root.addEventListener("keydown", (event) => {
        if (event.key === "Escape") {
            if (picked >= 0) close();
            else if (filter) counts.querySelector(`[data-state="${filter}"]`).click();
            return;
        }
        const from = event.target.closest(".cell");
        const step = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[event.key];
        if (!from || !step) return;
        event.preventDefault();
        const near = cells().filter((cell) => !cell.classList.contains("dim"));
        let to;
        if (step[0]) to = near[near.indexOf(from) + step[0]];
        else {
            const here = from.getBoundingClientRect(), away = (cell) => {
                const r = cell.getBoundingClientRect(), down = (r.top - here.top) * step[1];
                return down < 4 ? Infinity : down * 3 + Math.abs(r.left + r.width / 2 - here.left - here.width / 2);
            };
            to = near.reduce((best, cell) => (away(cell) < away(best) ? cell : best), near[0]);
            if (away(to) === Infinity) to = null;
        }
        if (!to) return;
        cells().forEach((cell) => { cell.tabIndex = -1; });
        to.tabIndex = 0;
        to.focus();
        opener = to;
        if (picked >= 0) pick(+to.dataset.at, true);
    });

    addEventListener("popstate", follow);
    follow();
})();
