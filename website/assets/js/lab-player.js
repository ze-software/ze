// The original recording remains the downloadable evidence. Only its local
// playback timeline changes, to give introductions and results time on screen.
import { lessons } from "./lab-lessons.js";

const showcase = ["rpki", "irr-filter", "bfd-failover", "ospf-adjacency",
    "ipsec", "vrrp-tracking", "traffic-anomaly", "commit-confirmed"];

const irrCues = [
    [2, "peer customer {", "The example pairs Ze in AS 65000 with a customer in AS 65001."],
    [2, "entries: []", "The IRR table is empty. We can now add the policy over SSH."],
    [3, "+ system irr", "Pending change 1 of 3 · Query the local registry every hour."],
    [4, "+ bgp peer customer session irr", "Pending change 2 of 3 · The customer now references AS-TEST."],
    [5, "+ bgp peer customer filter", "Pending change 3 of 3 · Review the filter, AS-SET and server together."],
    [5, "Session committed", "The policy is live. The customer can now send its routes."],
    [6, "status: ok", "Ze has fetched AS-TEST. Which prefixes does it cover?"],
    [6, "prefix: 10.0.0.0/24", "Look for 10.0.0.0/24 in the customer’s list."],
    [6, "accepted: true", "The filter allows 10.0.0.0/24."],
    [6, "accepted: false", "The filter rejects 192.168.0.0/24. Which routes did Ze keep?"],
    [6, "prefixes-total   2", "The customer route and a second allowed prefix both arrived."],
    [7, "- bgp peer", "Only the AS-SET changes. The server and filter stay in place."],
    [7, "Session committed", "AS-V4ONLY is now active. The customer sends the same routes again."],
    [8, "accepted: false", "Ze rejects 10.0.0.0/24. Check the new list."],
    [8, "prefix: 192.0.2.0/24", "AS-V4ONLY covers 192.0.2.0/24 and leaves the customer route out."],
    [8, "prefixes-total   1", "Only 192.0.2.0/24 passed. The peer is still sending updates."],
    [9, "- bgp peer", "Check the replacement carefully. AS-TEST is the set we want."],
    [9, "Session committed", "The repair is live. Refresh the registry data and announce the routes again."],
    [9, "accepted: true", "The filter would allow it. Check Adj-RIB-In, the list of routes received from the peer."],
    [9, "prefixes-total   2", "Both 10.0 routes are back. The filter still rejects 192.168.0.0/24."],
    [10, "merged from", "5-named-set.conf loaded into the draft. Compare before committing."],
    [10, "+ bgp peer transit filter", "The transit filter names bgp-filter-irr:AS-TEST directly, with no session AS-SET."],
    [10, "Session committed", "The named filter is live on transit. Check how Ze selected its AS-SET."],
    [10, "selected-by: filter", "selected-by: filter confirms transit uses the set named in its filter."],
];

function irrTimeline(events) {
    const slides = [];
    const cues = [];
    events.forEach(([time, kind, text], i) => {
        if (kind !== "o") return;
        if (text.includes("\r\n  IRR LAB   ")) {
            const [, title, ...lines] = text.split(/\r?\n/).slice(1).map(line => line.trim()).filter(Boolean);
            const index = slides.length;
            const hint = lines.pop();
            slides.push({ time, end: events[i + 1][0], title, body: lines.join(" "), hint });
            if (index === 1) slides[index].body = "We’ll follow a route from the customer to Ze. Each AS number identifies a network.";
            if (index === 3) slides[index].hint = "A plus sign marks a pending addition. It takes effect when we commit.";
            if (index === 4) slides[index].body = "AS-TEST is an AS-SET, a group of network numbers. Ze looks up the prefixes registered to its members.";
            if (index === 5) slides[index].hint = "bgp-filter-irr gives the customer’s session the prefix list Ze built from AS-TEST.";
            return;
        }
        for (const [chapter, pattern, message] of irrCues) {
            if (chapter === slides.length - 1 && text.includes(pattern) && cues.at(-1)?.message !== message) {
                cues.push({ time, message });
            }
        }
    });
    if (slides.length !== 12) throw new Error("Incomplete IRR walkthrough");
    slides.shift(); // Contents is the paused poster, never a timed chapter.
    slides[0].end = slides[1].time;
    slides[10].review = true;
    return { slides, cues };
}

function stepsFor(id) {
    const own = lessons[id].steps;
    if (id !== "showcase") return own.map(step => [id, step]);
    const steps = [[id, own[0]], [id, own[1]]];
    for (const topic of showcase) {
        for (const step of lessons[topic].steps) steps.push([topic, step]);
        if (topic === "irr-filter") {
            steps.push([topic, [lessons[topic].steps[3][0], "Restore AS-TEST",
                "We’ll compare the repair and refresh the customer’s prefix list.",
                "Look for both 10.0 routes to return."]]);
        }
    }
    steps.push([id, own[2]]);
    return steps;
}

// A PTY can split a title or a command across any number of events. Keep
// the byte-to-event correspondence as we strip control sequences for matching.
function locate(events, id) {
    const offsets = [];
    let text = "";
    for (const [, kind, output] of events) {
        if (kind === "o") text += output.replace(/\x1b(?:\[[0-9?;>!<: ]*[@-~]|\][^\x07]*\x07)/g, "");
        offsets.push(text.length);
    }
    let cursor = 0;
    let index = 0;
    const steps = stepsFor(id);
    // Published casts predate config enter. Keep their evidence intact and
    // warn before viewers reach the earlier editor behaviour.
    const oldPermissions = id === "rbac" && text.includes("Can the operator change the hostname?");
    if (oldPermissions) {
        steps[0] = [id, [steps[0][1][0], "Earlier Ze build · Check permissions",
            "This recording predates the check on configure. The account could still read settings. Don’t use this build for version-only access.",
            "We’ll read the run and edit rules. Both deny by default. Entry 10 allows only show version."]];
        steps[5] = [id, ["Can the operator change the hostname?", "Watch for the old behaviour",
            "In this recording configure opens the editor at ze#. The account can read settings even though Ze refuses the hostname change.",
            "With the new check, configure must be refused at ze> with the message config enter."]];
        steps[6] = [id, ["What the profile allowed", "Check your build before granting access",
            "The older build blocked the change but exposed the configuration. Don’t grant this account to someone who must only check the version.",
            "Test configure first. Stop if the prompt changes to ze#."]];
    }
    const slides = steps.map(([topic, [anchor, title, body, hint]]) => {
        const command = anchor.startsWith("@");
        const marker = command ? anchor.slice(1) : "\n  " + anchor + "\r\n  ===";
        const match = text.indexOf(marker, cursor);
        if (match < 0) throw new Error("Missing lab step " + id + " / " + title);
        cursor = match + marker.length;
        while (offsets[index] <= match) index++;
        // A shell prompt arrives with the previous result. Put the card
        // just before typing starts so the viewer sees the result during
        // the recorded pause. Don't extend a freshly cleared screen.
        const afterResult = marker.startsWith("$ ") &&
            !events[index][2].includes("\x1b[2J") && !events[index - 1]?.[2].includes("\x1b[2J");
        if (afterResult) {
            while (offsets[index] <= match + 2) index++;
        }
        const first = index;
        // Skip the original card's reading interval, including a shell prompt
        // painted immediately afterwards. No operational output is skipped.
        if (!command) {
            while (index + 1 < events.length && events[index + 1][0] - events[index][0] < 0.6) index++;
            const card = events.slice(first, index + 1).map(event => event[2]).join("");
            // Refuse an ambiguous boundary. Fall back to the original cast
            // if a short hold would swallow a command or an editor repaint.
            if (!/^\x1b(?:\[0m\x1b)?\[H\x1b\[2J\r\n  [^\x1b]+\r\n(?:\x1b\[\?2004h\$ )?$/.test(card)) {
                throw new Error("Unexpected teaching card in " + id + " / " + title);
            }
        }
        return { topic, title, body, hint, afterResult, first, next: command ? first : index + 1 };
    });
    if (oldPermissions) slides[0].warning = slides[0].body;
    return slides;
}

function chapterTimeline(events, id) {
    const slides = locate(events, id);
    // These standalone topics source showcase-lab/start.tape before Show.
    if (showcase.includes(id)) {
        slides[0].body = "Ze has loaded the showcase-lab/ze.conf example. " + slides[0].body;
    }
    const timed = [];
    // Only shorten long reading holds in the non-realtime tapes.
    const maxGap = ["rbac", "launcher", "rib-fib", "health-reports", "config-views",
        "host-inventory", "config-graph"].includes(id) ? 5 : Infinity;
    let time = 0;
    let previous = 0;
    function emit(i) {
        const [at, kind, value] = events[i];
        time += Math.min(maxGap, at - previous);
        previous = at;
        timed.push([time, kind, value]);
    }
    for (const [j, slide] of slides.entries()) {
        const stop = slides[j + 1]?.first ?? events.length;
        if (slide.next > stop) throw new Error("Overlapping lab steps in " + id);
        if (j && slide.first < events.length) {
            const gap = events[slide.first][0] - previous;
            // Count the existing pause once. Keep longer reading time for
            // results such as the RBAC profile, even on accelerated tapes.
            time += slide.afterResult ? Math.max(5, Math.min(10, gap)) : Math.min(maxGap, gap);
        }
        slide.time = time;
        const words = (slide.body + " " + slide.hint).split(/\s+/).length;
        slide.end = time + 2 + words * 0.27;
        // The presentation replaces only the recorder's own teaching card.
        // Editor output (including the full repaint) comes from the cast.
        if (slide.first !== slide.next) {
            timed.push([time, "o", "\x1b[0m\x1b[H\x1b[2J"]);
            const prompt = events[slide.next - 1][2];
            if (prompt.endsWith("$ ")) timed.push([time, "o", "\x1b[?2004h$ "]);
        }
        time = slide.end;
        if (slide.next < stop) previous = events[slide.next][0];
        for (let i = slide.next; i < stop; i++) emit(i);
    }
    // A cast ends at its last event, even if the tape slept after it.
    const last = slides.at(-1);
    last.review = last.next === events.length;
    if (!last.review) {
        time += 5;
        const review = lessons[id].review;
        if (review) {
            const [title, body, hint] = review;
            slides.push({ topic: id, title, body, hint, time, end: time + 8, review: true });
            time += 8;
        }
    }
    timed.push([time, "o", ""]);
    return { slides, cues: [], events: timed };
}

// The cast contains terminal output. Use only the keys named by the lesson,
// synced to the retimed output so that pausing and seeking work both ways.
function keyPresses(events, keys) {
    const presses = [];
    if (!keys?.length) return presses;
    let buffer = "";
    for (const [time, kind, output] of events) {
        if (kind !== "o") continue;
        const [marker, key, label, message] = keys[presses.length];
        buffer += output;
        const match = buffer.indexOf(marker);
        if (match < 0) {
            // The PTY may split the marker between writes.
            buffer = buffer.slice(-marker.length);
            continue;
        }
        presses.push({ time, key, label, message });
        if (presses.length === keys.length) break;
        buffer = "";
    }
    return presses;
}

export function prepareLab(id, cast) {
    const [header, ...rows] = cast.trimEnd().split("\n");
    const events = rows.map(row => JSON.parse(row));
    const timeline = id === "irr-filter" && cast.includes("IRR LAB   Contents")
        ? irrTimeline(events) : chapterTimeline(events, id);
    const data = timeline.events
        ? [header, ...timeline.events.map(event => JSON.stringify(event)), ""].join("\n") : cast;
    const { slides, cues } = timeline;
    const start = slides[0].time;
    const end = (timeline.events ?? events).at(-1)[0];
    const presses = keyPresses(timeline.events ?? events, lessons[id].keys);
    if (presses.length) {
        cues.push(...presses.filter(press => press.message));
        cues.sort((a, b) => a.time - b.time);
    }
    return { slides, cues, presses, start, end, data };
}

// Keep the homepage poster and the recording's time base. Locate the end
// of the opening card in the cast, since its duration varies on each take.
export async function recordingStart(url, chapter) {
    const response = await fetch(url);
    if (!response.ok) throw new Error("Recording unavailable " + url);
    const cast = await response.text();
    const id = new URL(url, document.baseURI).pathname.split("/").pop().replace(/\.cast$/, "");
    const [header, ...rows] = cast.trimEnd().split("\n");
    const events = rows.map(row => JSON.parse(row));
    const steps = locate(events, id);
    const start = chapter ? chapter.split(":").reduce((n, part) => 60 * n + Number(part), 0) : 0;
    const card = chapter ? steps.findLast(step => events[step.first][0] <= start) : steps[0];
    const action = card && events[card.next];
    if (!action || card.first === card.next || action[0] <= start) return { data: cast, start };
    // Some recordings type directly below the title instead of clearing it.
    if (!action[2].includes("\x1b[2J") && events[card.next - 1][2].endsWith("$ ")) {
        action[2] = "\x1b[H\x1b[2J\x1b[?2004h$ " + action[2];
        rows[card.next] = JSON.stringify(action);
    }
    return { data: [header, ...rows, ""].join("\n"), start: action[0] };
}

let currentPlayer;

function element(parent, tag, className, text) {
    const node = document.createElement(tag);
    if (className) node.className = "lab-" + className;
    if (text) node.textContent = text;
    parent.append(node);
    return node;
}

function button(parent, label, action) {
    const node = element(parent, "button", "", label);
    node.type = "button";
    node.addEventListener("click", action);
    return node;
}

const pad = value => String(value).padStart(2, "0");
function clock(value) {
    const seconds = Math.max(0, Math.floor(value));
    return Math.floor(seconds / 60) + ":" + pad(seconds % 60);
}

function layout(figure, media, id, slides, choose) {
    const lesson = lessons[id];
    const frame = figure.querySelector(".terminal-demo__frame");
    const header = element(frame, "div", "head");
    const index = element(header, "strong", "index");
    const heading = element(header, "span", "heading");
    const menu = element(header, "select", "selector");
    menu.setAttribute("aria-label", "Choose a chapter");
    const prompt = new Option("Chapters", "");
    prompt.disabled = true;
    menu.add(prompt);
    menu.add(new Option("Contents", "-1"));
    menu.addEventListener("change", () => choose(Number(menu.value)));
    const stage = element(frame, "div", "stage");
    const viewport = element(stage, "div", "viewport");
    viewport.append(media);
    viewport.inert = true;
    const panel = element(stage, "div", "slide");
    const controls = element(frame, "div", "controls");
    frame.classList.add("lab-frame");
    frame.setAttribute("role", "group");
    frame.setAttribute("aria-label", lesson.title);
    const chapters = [];
    const options = [];
    let group;
    slides.forEach((slide, i) => {
        const top = id !== "showcase" || slide.topic === id || slide.topic !== slides[i - 1]?.topic;
        if (top && !slide.review) {
            const name = id === "showcase" && slide.topic !== id ? lessons[slide.topic].title : slide.title;
            chapters.push({ name, i });
            if (id === "showcase") {
                group = element(menu, "optgroup");
                group.label = pad(chapters.length) + "  " + name;
            }
        }
        slide.number = chapters.length;
        const option = new Option((id === "showcase" || slide.review ? "" : pad(slide.number) + "  ") + slide.title, String(i));
        (slide.review ? menu : group || menu).append(option);
        options.push({ option, label: option.text });
    });

    let selected;
    function show(i) {
        if (selected === i) return;
        if (i === slides.length) {
            selected = i;
            panel.hidden = true;
            viewport.inert = false;
            index.textContent = "Result";
            heading.textContent = "Committed hostname · open the image for full size";
            return;
        }
        const moveFocus = panel.contains(document.activeElement);
        selected = i;
        menu.value = "";
        options.forEach(({ option, label }, j) => {
            option.text = (j === i ? "▸  " : "") + label;
        });
        viewport.scrollTo(0, 0);
        panel.replaceChildren();
        panel.hidden = false;
        viewport.inert = true;
        if (i < 0) {
            index.textContent = "Contents";
            heading.textContent = id === "web-config" ? "Choose a step or open the guide" : "Choose a chapter or press Play";
            element(panel, "span", "kicker", id === "web-config" ? "Ze / Browser lab" : "Ze / Terminal lab");
            element(panel, "div", "title", lesson.title);
            element(panel, "div", "body", slides[0].warning || lesson.goal);
            const list = element(panel, "div", "list");
            list.style.setProperty("--lab-rows", Math.ceil(chapters.length / 2));
            list.classList.toggle("lab-short", chapters.length < 5);
            chapters.forEach((chapter, n) => {
                const link = button(list, "", () => choose(chapter.i));
                element(link, "strong", "", pad(n + 1));
                element(link, "span", "", chapter.name);
            });
        } else {
            const slide = slides[i];
            index.textContent = slide.review ? "Review" : pad(slide.number) + " / " + pad(chapters.length);
            heading.textContent = id === "showcase" && slide.topic !== id ? lessons[slide.topic].title : lesson.title;
            const topic = lessons[slide.topic] || lesson;
            const first = !i || slide.topic !== slides[i - 1].topic;
            const label = "Chapter " + pad(slide.number) + " of " + pad(chapters.length);
            element(panel, "span", "kicker", slide.review ? "Lab complete" : label);
            element(panel, "div", "title", slide.title);
            element(panel, "div", "body", slide.body);
            if (first && topic.topology) {
                const path = element(panel, "div", "path");
                topic.topology.forEach((node, j) => {
                    if (j) element(path, "span", "", "↔");
                    element(path, "strong", "", node);
                });
            }
            element(panel, "div", "hint", slide.hint);
        }
        if (moveFocus) controls.querySelector("button")?.focus({ preventScroll: true });
    }

    function expandControl() {
        if (!document.fullscreenEnabled) return;
        const expand = button(controls, "Full screen", () => {
            if (document.fullscreenElement === frame) document.exitFullscreen();
            else frame.requestFullscreen();
        });
        expand.className = "lab-expand";
        expand.setAttribute("aria-label", "Toggle full screen");
        frame.addEventListener("fullscreenchange", () => {
            expand.textContent = document.fullscreenElement === frame ? "Exit full screen" : "Full screen";
        });
    }
    show(-1);
    return { frame, controls, stage, viewport, panel, heading, show, expandControl };
}

export function browserLab(figure) {
    const image = figure.querySelector(".terminal-demo__frame > a");
    if (!image) return;
    const slides = lessons["web-config"].steps.map(([, title, body, hint]) => ({ title, body, hint }));
    let current = -1;
    const view = layout(figure, image, "web-config", slides, choose);
    const back = button(view.controls, "Back", () => choose(current - 1));
    const next = button(view.controls, "Open guide", () => choose(current === slides.length ? -1 : current + 1));
    element(view.controls, "span", "note", "Step guide · one captured screen");
    view.expandControl();
    back.disabled = true;
    function choose(i) {
        current = i;
        view.show(i);
        back.disabled = i < 0;
        next.textContent = i < 0 ? "Open guide" : i === slides.length ? "Contents" :
            i === slides.length - 1 ? "View result" : "Next";
    }
}

function keyDisplay(stage, presses) {
    if (!presses.length) return null;
    const badge = element(stage, "div", "keypress");
    badge.setAttribute("role", "status");
    badge.hidden = true;
    let current;
    return time => {
        const press = presses.findLast(p => p.time <= time && time < p.time + 1.4);
        if (press === current) return;
        current = press;
        badge.hidden = !press;
        badge.replaceChildren();
        if (press) {
            element(badge, "kbd", "", press.key);
            element(badge, "span", "", press.label);
        }
    };
}

export async function mountLab(mount, url) {
    const figure = mount.closest("[data-terminal-demo]");
    const id = figure.dataset.terminalDemo;
    const response = await fetch(url);
    if (!response.ok) throw new Error("Recording unavailable " + id);
    const { slides, cues, presses, start, end, data } = prepareLab(id, await response.text());
    const view = layout(figure, mount, id, slides, choose);
    // Keep the reading key with the transcript, outside the playback area.
    const transcript = figure.querySelector(".terminal-demo__transcript pre");
    if (transcript) {
        const key = document.createElement("p");
        key.className = "lab-key";
        key.textContent = "$ marks a shell command. Leave the prompt out when copying commands. ";
        if (transcript.textContent.includes("ze>") || transcript.textContent.includes("ze#")) {
            key.textContent += "ze> is the router prompt. ";
        }
        if (transcript.textContent.includes("ze#")) {
            key.textContent += "ze# means you’re editing a draft. ";
        }
        if (transcript.textContent.includes("show | compare")) {
            key.textContent += "In show | compare, + marks an addition and − marks a removal. Commit applies the changes. ";
        }
        if (transcript.textContent.includes("ze-demo run ") || transcript.textContent.includes("ze-demo card ")) {
            key.textContent += "The ze-demo helper controls the lab and displays instructions.";
        }
        transcript.before(key);
    }
    const { controls, panel, heading } = view;
    const showKey = keyDisplay(view.stage, presses);
    const player = window.AsciinemaPlayer.create({ data }, mount, {
        fit: "both", theme: "ze", controls: false, poster: "npt:0",
        terminalLineHeight: 1.32, terminalFontFamily: '"JetBrains Mono", "SFMono-Regular", Consolas, monospace',
    });
    let contents = true;
    let playing = false;
    let scrubbing = false;
    let timer;
    // A topology card can lead directly into another card. Play starts at
    // the first terminal action. The chapter menu keeps every explanation.
    const opening = slides.find((slide, i) => slide.end < (slides[i + 1]?.time ?? end));
    const toggle = button(controls, "▶ Play", async () => {
        if (playing) await player.pause();
        else if (contents || player.getCurrentTime() >= end - 0.1) await playFrom(opening?.end ?? start);
        else await play();
    });
    const seek = element(controls, "input");
    seek.type = "range";
    seek.min = 0;
    seek.max = end - start;
    seek.step = 0.1;
    seek.value = 0;
    seek.setAttribute("aria-label", "Playback position");
    const time = element(controls, "span", "clock");
    const zoom = button(controls, "Zoom", () => {
        const enlarged = view.viewport.classList.toggle("lab-zoom");
        zoom.setAttribute("aria-pressed", String(enlarged));
        view.viewport.scrollTo(0, 0);
        zoom.textContent = enlarged ? "Fit" : "Zoom";
    });
    zoom.setAttribute("aria-pressed", "false");
    zoom.setAttribute("aria-label", "Enlarge terminal text");
    zoom.title = "Zoom applies to terminal output. Use Full screen for the whole lab.";
    view.expandControl();

    function display(t) {
        if (scrubbing) return;
        const elapsed = contents ? 0 : Math.max(0, t - start);
        const shown = clock(elapsed) + " / " + clock(end - start);
        if (time.textContent !== shown) {
            time.textContent = shown;
            seek.setAttribute("aria-valuetext", shown);
        }
        seek.value = elapsed;
        if (contents) {
            showKey?.(-1);
            zoom.disabled = true;
            return;
        }
        const i = Math.max(0, slides.findLastIndex(slide => slide.time <= t));
        const slide = slides[i];
        view.show(i);
        if (panel.hidden && t < slide.end) {
            heading.textContent = id === "showcase" && slide.topic !== id ? lessons[slide.topic].title : lessons[id].title;
        }
        panel.hidden = !slide.review && t >= slide.end;
        const explaining = !panel.hidden;
        showKey?.(explaining ? -1 : t);
        if (view.viewport.inert !== explaining) view.viewport.inert = explaining;
        if (zoom.disabled !== explaining) zoom.disabled = explaining;
        if (panel.hidden) {
            const cue = cues.findLast(item => item.time <= t && item.time >= slide.end);
            const caption = cue ? cue.message : slide.hint;
            if (heading.textContent !== caption) heading.textContent = caption;
        }
    }
    async function play() {
        if (currentPlayer && currentPlayer !== player) await currentPlayer.pause();
        currentPlayer = player;
        await player.play();
    }
    async function choose(i) {
        if (i < 0) {
            await player.pause();
            contents = true;
            view.show(-1);
            toggle.textContent = "▶ Play";
            display(start);
            return;
        }
        await playFrom(slides[i].time + 0.01);
    }
    async function playFrom(at) {
        contents = false;
        await player.seek(at);
        display(at);
        await play();
    }
    function status(run) {
        playing = run;
        toggle.textContent = run ? "Ⅱ Pause" : "▶ Play";
        clearInterval(timer);
        if (run) timer = setInterval(() => display(player.getCurrentTime()), 80);
        display(player.getCurrentTime());
    }
    seek.addEventListener("input", () => {
        scrubbing = true;
        time.textContent = clock(+seek.value) + " / " + clock(end - start);
    });
    seek.addEventListener("change", async () => {
        contents = false;
        const at = Math.min(end, start + Number(seek.value));
        await player.seek(at);
        scrubbing = false;
        display(at);
    });
    player.addEventListener("play", () => status(true));
    player.addEventListener("pause", () => status(false));
    player.addEventListener("seeked", () => display(player.getCurrentTime()));
    player.addEventListener("ended", () => {
        status(false);
        toggle.textContent = "↻ Replay";
    });
    display(start);
    const duration = figure.querySelector("figcaption span:nth-child(2)");
    if (duration) duration.textContent = clock(end - start) + " guided";
}
