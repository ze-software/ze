// Run after recording with node --test website/tools/lab-player.test.mjs.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { join } from "node:path";
import { lessons } from "../assets/js/lab-lessons.js";
import { prepareLab } from "../assets/js/lab-player.js";

const root = fileURLToPath(new URL("../../", import.meta.url));
const read = path => readFileSync(join(root, path), "utf8");
const media = process.env.TERMINAL_DEMO_OUTPUT || join(root, "../gh-pages/assets/demos");
const manifest = JSON.parse(read("demos/terminal/manifest.json"));
const gallery = read("docs/" + manifest["gallery-page"]);

test("every demo appears in the gallery with a lesson", () => {
    assert.deepEqual(Object.keys(lessons).sort(), manifest.demos.map(d => d.id).sort());
    for (const { id, page } of manifest.demos) {
        const marker = "<!-- terminal-demo: " + id + " -->";
        assert.ok(gallery.includes(marker), id);
        if (page !== manifest["gallery-page"]) assert.ok(read("docs/" + page).includes(marker), page);
        assert.ok(lessons[id].goal && lessons[id].steps.length > 1, id);
    }
});

for (const { id, kind } of manifest.demos) {
    if (kind !== "terminal") continue;
    test(id + " opens on the first explanation and keeps recorded output in order", () => {
        const cast = readFileSync(join(media, id + ".cast"), "utf8");
        const { start, slides, data, end, cues } = prepareLab(id, cast);
        assert.equal(slides[0].time, start);
        assert.ok(slides.length >= 2);
        for (const [i, slide] of slides.entries()) {
            assert.ok(slide.title && slide.body && slide.hint, slide.title);
            assert.ok(slide.time < slide.end && slide.end <= (slides[i + 1]?.time ?? end), slide.title);
        }
        if (id === "irr-filter") {
            assert.equal(slides.length, 11);
            assert.equal(slides[0].title, "The network topology");
            assert.equal(slides[9].title, "Name an AS-SET in the filter");
            assert.equal(slides[10].review, true);
            assert.ok(start > 0, "skip the recorded contents hold");
            assert.equal(new Set(cues.map(c => c.message)).size, 24);
        }
        const events = text => text.trimEnd().split("\n").slice(1).map(row => JSON.parse(row));
        const original = events(cast);
        const guided = events(data);
        for (let n = 1; n < guided.length; n++) assert.ok(guided[n][0] >= guided[n - 1][0]);
        // Match operational events exactly. Only the preamble and the old
        // teaching cards may be replaced by the player.
        let position = 0;
        for (const [i, slide] of slides.entries()) {
            if (slide.next === undefined) continue;
            const stop = slides[i + 1]?.first ?? original.length;
            for (const [, type, text] of original.slice(slide.next, stop)) {
                while (position < guided.length && (guided[position][1] !== type || guided[position][2] !== text)) position++;
                assert.ok(position++ < guided.length, slide.title);
            }
        }
    });
}

test("the read-only rules stay visible before the next card and typing resumes promptly", () => {
    const cast = readFileSync(join(media, "rbac.cast"), "utf8");
    const { slides, data } = prepareLab("rbac", cast);
    const rows = data.trimEnd().split("\n").slice(1).map(row => JSON.parse(row));
    const rules = rows.find(([, , text]) => text.includes("edit default-action deny"));
    const next = slides[1];
    assert.ok(rules && next.time - rules[0] >= 10, "give viewers ten seconds to read the whole profile");
    assert.ok(!rows.some(([time, , text]) => time > rules[0] && time < next.time && text.includes("\x1b[2J")));
    const typing = rows.find(([time, , text]) => time >= next.end && text.includes("z"));
    assert.ok(typing && typing[0] - next.end < 0.5, "do not hold the empty prompt after the explanation");
});

test("the noc profile lookup returns an assignment before testing permissions", () => {
    const cast = readFileSync(join(media, "rbac.cast"), "utf8");
    const { slides, data } = prepareLab("rbac", cast);
    const rows = data.trimEnd().split("\n").slice(1).map(line => JSON.parse(line));
    const lookup = rows.filter(([at, kind]) =>
        kind === "o" && at >= slides[1].end && at < slides[2].time
    ).map(([, , value]) => value).join("").replace(/\x1b\[[\d;?]*[a-zA-Z]/g, "");
    assert.match(lookup, /system authentication user noc/);
    assert.doesNotMatch(lookup, /path not found/);
    assert.match(lookup, /(?:^|[\r\n])profile version-check\s*[\r\n]/);
});

test("the RBAC guide assigns the same deny-by-default profile as the demo", () => {
    const guide = read("docs/guide/operator-access-rbac.md");
    assert.match(guide, /^set system authentication user noc profile version-check$/m);
    const prefix = "set system authorization profile version-check ";
    const expected = [
        "run default-action deny",
        "run entry 10 action allow",
        'run entry 10 match "^show version$"',
        "run entry 10 regex true",
        "edit default-action deny",
    ];
    const examples = guide.split("## 6. Add TACACS+ later");
    assert.equal(examples.length, 2);
    for (const example of examples) {
        const rules = example.split("\n").filter(line => line.startsWith(prefix));
        assert.deepEqual(rules.map(line => line.slice(prefix.length)), expected);
    }
});

test("the RBAC recording waits for entry denial before exiting", () => {
    const tape = read("demos/terminal/rbac/demo.tape");
    assert.match(tape, /Type "configure"\nEnter\nWait\+Screen \/restricted by access control: config enter\//);
    assert.doesNotMatch(tape, /ze#|set system host/);
    assert.match(lessons.rbac.steps[5][2], /config enter/);
});

test("RBAC shows the narrow grant and real refusals, warning about older footage", () => {
    const cast = readFileSync(join(media, "rbac.cast"), "utf8");
    const { slides, data } = prepareLab("rbac", cast);
    const rows = data.trimEnd().split("\n").slice(1).map(row => JSON.parse(row));
    const result = i => rows.filter(([at, kind]) =>
        kind === "o" && at >= slides[i].end && at < slides[i + 1].time
    ).map(([, , text]) => text).join("").replace(/\x1b\[[\d;? ]*[a-zA-Z]/g, "");
    const profile = result(0);
    assert.match(profile, /run\s*\{\s*default-action deny/);
    assert.match(profile, /edit default-action deny/);
    assert.match(profile, /match "\^show version\$"/);
    assert.match(profile, /regex enable/);
    assert.equal(profile.match(/action allow/g)?.length, 1);
    assert.match(result(2), /version\s+ze /);
    assert.match(result(3), /show health.*restricted by access control/s);
    assert.match(result(4), /clear interface counters all.*restricted by access control/s);
    if (cast.includes("Can the operator change the hostname?")) {
        assert.match(result(5), /restricted by access control: config set/);
        assert.match(slides[0].body, /Don’t use this build/);
        assert.match(slides[5].hint, /refused at ze>/);
    } else {
        assert.match(result(5), /restricted by access control: config enter/);
        assert.doesNotMatch(result(5), /ze#|set system host/);
    }
    assert.doesNotMatch(data, /noc-secret|admin-secret/);
});

test("traceroute shows each interactive key at its recorded result", () => {
    const cast = readFileSync(join(media, "traceroute.cast"), "utf8");
    const { data, presses, slides } = prepareLab("traceroute", cast);
    const events = data.trimEnd().split("\n").slice(1).map(line => JSON.parse(line));
    const tape = read("demos/terminal/traceroute/demo.tape");
    const interactive = tape.slice(tape.indexOf('Type "sshpass'), tape.lastIndexOf("Hide"));
    const keys = interactive.split("\n").filter(line => ["Enter", 'Type "q"', "Escape"].includes(line))
        .map(line => line === "Escape" ? "Esc" : line === 'Type "q"' ? "q" : line);
    assert.deepEqual(presses.map(p => p.key), keys);
    const results = ["welcome to ze", "rtt-ms", "Traceroute to", "traceroute stopped", "Quit?", "closed."];
    for (const [i, press] of presses.entries()) {
        const event = events.find(([at, kind, text]) => kind === "o" && at === press.time && text.includes(results[i]));
        assert.ok(event, press.label);
        assert.ok(press.time >= slides[i < 2 ? 0 : 1].end);
        assert.ok(press.time < (presses[i + 1]?.time ?? slides.at(-1).time));
    }
});

// The tape is the record of what was pressed. One Type line is one word.
function pressedKeys(id, from) {
    const tape = read("demos/terminal/" + id + "/demo.tape");
    const shown = tape.slice(tape.indexOf(from), tape.indexOf("\nHide", tape.indexOf(from)));
    const names = { Escape: "Esc", Left: "←", Down: "↓", Enter: "Enter" };
    return shown.split("\n").map(line => names[line] ?? line.match(/^Type "(.*)"$/)?.[1]).filter(Boolean);
}

for (const { id, from, count } of [
    // The last Escape of the tape reaches the shell, which shows nothing.
    { id: "launcher", from: "Enter\nWait+Screen /Operations/", count: keys => keys.length - 1 },
    // The commands typed around the monitor are echoed, so only its keys count.
    { id: "cli-dashboard", from: 'Type "s"\n', count: keys => keys.indexOf("exit") },
]) {
    test(id + " shows every key the terminal does not echo", () => {
        const { data, presses, slides } = prepareLab(id, readFileSync(join(media, id + ".cast"), "utf8"));
        const keys = pressedKeys(id, from);
        assert.deepEqual(presses.map(p => p.key), keys.slice(0, count(keys)));
        const events = data.trimEnd().split("\n").slice(1).map(line => JSON.parse(line));
        for (const [i, press] of presses.entries()) {
            assert.ok(press.label, press.key);
            assert.ok(events.some(([at, kind]) => kind === "o" && at === press.time), press.label);
            assert.ok(press.time < (presses[i + 1]?.time ?? slides.at(-1).time), press.label);
            // A chapter card covers the terminal, and the box with it.
            assert.ok(!slides.some(slide => slide.time <= press.time && press.time < slide.end), press.label);
        }
    });
}
