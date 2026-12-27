/*
 * comparison-picture.js draws a comparison page's findings as squares, from the
 * same data/comparisons/<name>.json that fills the tables and the CSV. Change
 * that file and the picture changes with it: no product, feature, area or
 * count is named here (website/AI.md, "Comparison picture").
 *
 * One product view holds every product. The other sets Ze beside one product.
 * The wording says what each product offers and never scores them, and every
 * product is put through the same rules.
 */
(function () {
    "use strict";

    const kinds = {
        Yes: ["yes", "Yes"],
        Partial: ["part", "Partial"],
        No: ["no", "No"],
        Detail: ["word", "Described in words"],
        "N/A": ["none", "Does not apply"],
        Unclear: ["open", "Unclear or not checked"],
        "Not checked": ["open", "Unclear or not checked"],
    };

    // The order in which a pair is read. What the other product offers comes
    // before what Ze offers.
    const relations = [
        ["both", () => "Both have it", other => `Ze and ${other} both have it.`],
        ["other", other => `${other} adds`, other => `${other} has it, and Ze does not.`],
        ["other-more", other => `Fuller in ${other}`, other => `${other} has it in full or in part, and Ze has less of it.`],
        ["ze-more", () => "Fuller in Ze", other => `Ze has it in full or in part, and ${other} has less of it.`],
        ["ze", () => "Ze adds", other => `Ze has it, and ${other} does not.`],
        ["neither", () => "Not complete in either", () => "Both have it in part, or neither has it."],
        ["words", () => "Described in words", () => "A yes or no would mislead, or one answer is unclear. Read the answers."],
    ];

    function relation(ze, other) {
        const rank = { no: 0, part: 1, yes: 2 };
        if (!(ze in rank) || !(other in rank)) return "words";
        if (ze === other) return ze === "yes" ? "both" : "neither";
        const leader = rank[ze] > rank[other] ? "ze" : "other";
        return Math.abs(rank[ze] - rank[other]) === 2 ? leader : leader + "-more";
    }

    function make(tag, attributes, ...children) {
        const element = document.createElement(tag);
        for (const [name, value] of Object.entries(attributes || {})) {
            if (name === "text") element.textContent = value;
            else if (name.startsWith("on")) element.addEventListener(name.slice(2), value);
            else if (value !== null && value !== undefined) element.setAttribute(name, value);
        }
        element.append(...children);
        return element;
    }

    const plain = text => (text || "")
        .replace(/\[([^\]]*)\](?:\([^)]*\)|\[[^\]]*\])/g, "$1").replace(/[`*]/g, "").trim();

    function answer(cell) {
        const words = [plain(cell.qualification).replace(/^\((.*)\)$/, "$1"), cell.with && "software: " + cell.with]
            .filter(Boolean).join("; ");
        if (cell.status === "Detail") return words;
        return cell.status + (words ? ": " + words : "");
    }

    // A table that only describes, such as the licence and the language, reads
    // better as text. The evidence appendices stay in the page's tables.
    const describes = table => table.rows.every(row => Object.values(row.cells).every(cell => cell.status === "Detail"));
    const appendix = table => table.rows.some(row => Object.values(row.cells).some(cell => cell.status === "Evidence"));

    // The links between the pages of one comparison say which tables and which
    // headings each page holds, so the picture links to them without a list here.
    const pages = [...document.querySelectorAll(".cmp-tabs a[data-tables]")]
        .map(link => ({ link, tables: link.dataset.tables.split(" "), holds: link.dataset.holds.split(" ") }));
    const pageOf = table => pages.find(page => page.tables.includes(table.id));
    const fold = text => plain(text).toLowerCase().replace(/\s+/g, " ");

    // An address written before the page was split still finds its heading.
    // "#row=<feature>" finds that feature in the page's table.
    function follow() {
        const wanted = decodeURIComponent(location.hash.slice(1));
        if (!wanted) return;
        if (wanted.startsWith("row=")) {
            const row = [...document.querySelectorAll(".doc-body tbody tr")]
                .find(one => fold(one.cells[0].textContent) === fold(wanted.slice(4)));
            if (!row) return;
            document.querySelectorAll(".cmp-found").forEach(one => one.classList.remove("cmp-found"));
            row.classList.add("cmp-found");
            row.scrollIntoView({ block: "center" });
        } else if (!document.getElementById(wanted)) {
            const page = pages.find(one => one.holds.includes(wanted));
            if (page) location.replace(page.link.href + "#" + wanted);
        }
    }

    function draw(root, data) {
        const part = root.dataset.comparisonPicture;
        const products = Object.entries(data.products).map(([key, product]) => ({ key, name: product.name }));
        const ze = products.find(product => product.key === "ze");
        const tables = data.tables.filter(table => !appendix(table));
        const facts = tables.filter(describes);
        const areas = tables.filter(table => !describes(table) && (!part || table.id === part));
        if (!areas.length) return;
        const total = areas.reduce((sum, table) => sum + table.rows.length, 0);
        const missing = { status: "Not checked", explanation: "The comparison does not cover this product here." };
        const cellOf = (row, product) => row.cells[product.key] || missing;
        const kind = cell => (kinds[cell.status] || kinds.Unclear)[0];

        // The product a reader chose stays chosen from one page to the next.
        const memory = "comparison:" + products.map(product => product.key).join();
        const choose = product => {
            other = product;
            only = held = null;
            try { sessionStorage.setItem(memory, product ? product.key : ""); } catch { /* storage is off */ }
            render();
        };
        let other = null, only = null, search = "", held = null;
        try {
            other = products.find(product => product !== ze && product.key === sessionStorage.getItem(memory)) || null;
        } catch { /* storage is off */ }

        const panel = make("div", { class: "cmp-read", "aria-live": "polite" });
        const body = make("div", { class: "cmp-body" });

        function read(row, table) {
            const answers = make("dl");
            (other ? [ze, other] : products).forEach(product => {
                const cell = cellOf(row, product);
                const said = make("dd", {}, make("i", { class: kind(cell), "aria-hidden": "true" }));
                const words = make("span", { text: answer(cell) });
                if (cell.explanation) words.append(make("small", { text: plain(cell.explanation) }));
                if (data.sources[cell.source]) {
                    words.append(" ", make("a", {
                        href: data.sources[cell.source], text: "Source",
                        "aria-label": `Source for ${product.name}, ${plain(row.feature)}`,
                    }));
                }
                said.append(words);
                answers.append(make("div", {}, make("dt", { text: product.name }), said));
            });
            panel.replaceChildren(make("div", {},
                make("small", { text: title(table) }), make("strong", { text: plain(row.feature) }),
                make("p", { text: plain(row.notes) }), more(row, table)), answers);
            panel.classList.toggle("many", !other && products.length > 4);
            panel.scrollTop = 0;
        }

        function more(row, table) {
            const page = pageOf(table);
            if (!page) return "";
            return make("a", {
                class: "cmp-more", text: "See it in the table",
                href: page.link.href + "#row=" + encodeURIComponent(plain(row.feature)),
            });
        }

        const title = table => table.title.replace(/ matrix$/, "");

        function dim() {
            const wanted = search.trim().toLowerCase();
            body.querySelectorAll(".cmp-cols button").forEach(column => {
                column.classList.toggle("dim", Boolean((only && column.dataset.relation !== only) ||
                    (wanted && !column.dataset.find.includes(wanted))));
            });
        }

        function chooser() {
            const button = (name, chosen, choose) => make("button", {
                type: "button", "aria-pressed": String(chosen), text: name, onclick: choose,
            });
            return make("div", { class: "cmp-picks", role: "group", "aria-label": "Set Ze beside" },
                make("span", { text: "What do you run today?" }),
                button("Show everything", !other, () => choose(null)),
                ...products.filter(product => product !== ze).map(product =>
                    button(product.name, other === product, () => choose(product))));
        }

        function area(table) {
            if (part) return "";
            const page = pageOf(table);
            return make("div", { class: "cmp-area" }, page ? make("a", { href: page.link.href, text: title(table) }) : title(table));
        }

        // Rows that name the same group stand together in one small block.
        function groups(features) {
            const found = new Map();
            features.forEach(one => {
                const name = one.row.group || "";
                found.set(name, [...(found.get(name) || []), one]);
            });
            return [...found];
        }

        function render() {
            const tally = {};
            const list = areas.map(table => [table, table.rows.map(row => {
                const what = other ? relation(kind(cellOf(row, ze)), kind(cellOf(row, other))) : null;
                if (what) tally[what] = (tally[what] || 0) + 1;
                return { row, what, order: relations.findIndex(entry => entry[0] === what) };
            })]);

            const counts = make("div", { class: "cmp-counts" });
            if (other) {
                relations.forEach(([key, name]) => tally[key] && counts.append(make("button", {
                    type: "button", class: key, "aria-pressed": String(only === key),
                    onclick: () => { only = only === key ? null : key; held = null; render(); },
                }, make("b", { text: tally[key] }), make("span", { text: name(other.name) }))));
            }

            const picture = make("div", { class: "cmp-areas" + (other ? "" : " all") + (part ? " one" : "") });
            list.forEach(([table, features]) => {
                const blocks = make("div", { class: "cmp-blocks" });
                groups(features).forEach(([name, members]) => {
                    if (other) members.sort((a, b) => a.order - b.order);
                    const columns = make("div", { class: "cmp-cols" });
                    members.forEach(({ row, what }) => {
                        const show = () => {
                            if (held && held !== row) return;
                            body.querySelectorAll(".cmp-cols .on").forEach(one => one.classList.remove("on"));
                            column.classList.add("on");
                            read(row, table);
                        };
                        const squares = other ? [make("i", { class: what })]
                            : products.map(product => make("i", { class: kind(cellOf(row, product)) }));
                        const column = make("button", {
                            type: "button", "aria-label": plain(row.feature),
                            "data-find": plain(row.feature + " " + (row.notes || "")).toLowerCase(), "data-relation": what,
                            onpointerenter: show, onfocus: show,
                            onclick: () => { const same = held === row; held = null; show(); held = same ? null : row; },
                        }, ...squares);
                        columns.append(column);
                    });
                    const names = other ? "" : make("div", { class: "cmp-who", "aria-hidden": "true" },
                        ...products.map(product => make("b", { text: product.name })));
                    blocks.append(make("div", { class: "cmp-block" }, name ? make("small", { text: name }) : "", names, columns));
                });
                picture.append(make("section", { style: `--across:${Math.min(4, blocks.children.length)}` }, area(table), blocks));
            });

            const shown = make("div", { class: "cmp-names" });
            if (only) {
                const [, name, why] = relations.find(entry => entry[0] === only);
                shown.append(make("strong", { text: `${name(other.name)}: ${tally[only]}` }), make("p", { text: why(other.name) }),
                    make("ul", {}, ...list.flatMap(([table, features]) => features.filter(one => one.what === only)
                        .map(({ row }) => make("li", {}, make("button", {
                            type: "button", text: plain(row.feature), onclick: () => {
                                held = row;
                                read(row, table);
                                panel.scrollIntoView({ block: "nearest" });
                            },
                        }))))));
            }

            const key = make("ul", { class: "cmp-key" });
            if (!other) {
                const met = new Set(areas.flatMap(table => table.rows.flatMap(row => products.map(product => kind(cellOf(row, product))))));
                const named = new Set();
                Object.values(kinds).forEach(([name, label]) => {
                    if (!met.has(name) || named.has(name)) return;
                    named.add(name);
                    key.append(make("li", {}, make("i", { class: name, "aria-hidden": "true" }), label));
                });
            }

            const names = products.map(product => product.name);
            const who = names.length > 4 ? `Ze and ${names.length - 1} others` : `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
            heading.textContent = other ? `Ze beside ${other.name}` : `${who}: ${total} features compared`;
            panel.classList.remove("many");
            panel.replaceChildren(make("p", {
                text: other ? "Select a square to read both answers, or a number to list its features."
                    : "Point at a column or select it to read every answer and open its source.",
            }));
            // The choice and the answers stay in view beside the picture.
            body.replaceChildren(make("div", { class: "cmp-main" }, counts, picture, key, shown),
                make("div", { class: "cmp-side" }, chooser(), part ? "" : find, panel));
            facing.replaceChildren(about());
            dim();
        }

        // The products in words: licence, language and whatever else the data holds.
        function about() {
            const columns = other ? [ze, other] : products;
            const wrap = make("div", { class: "cmp-facts" });
            // Long passages stay in the page that holds their table.
            const brief = facts.filter(table => !part && table.rows.every(row => Object.values(row.cells).every(cell => answer(cell).length < 160)));
            brief.forEach(table => {
                const covered = columns.filter(product => table.products.includes(product.key));
                wrap.append(make("details", { open: "" },
                    make("summary", { text: title(table) }),
                    make("div", { class: "cmp-scroll", tabindex: "0", role: "region", "aria-label": title(table) },
                        make("table", { "data-column-controls": "off" },
                            make("thead", {}, make("tr", {}, make("th", { text: "" }), ...table.rows.map(row => make("th", { scope: "col", text: plain(row.feature) })))),
                            make("tbody", {}, ...covered.map(product => make("tr", {}, make("th", { scope: "row", text: product.name }),
                                ...table.rows.map(row => {
                                    const cell = cellOf(row, product), url = data.sources[cell.source];
                                    return make("td", {}, url ? make("a", { href: url, text: answer(cell) }) : answer(cell));
                                }))))))));
            });
            return wrap;
        }

        const heading = make("p", { class: "cmp-title" });
        const find = make("input", {
            type: "search", placeholder: "Find a feature", "aria-label": "Find a feature in the picture",
            oninput: event => { search = event.target.value; dim(); },
        });
        const facing = make("div");
        root.replaceChildren(heading, body, facing);
        render();
    }

    follow();
    addEventListener("hashchange", follow);
    document.querySelectorAll(".cmp-tabs [aria-current]").forEach(here => {
        const row = here.parentElement;
        row.scrollLeft = here.offsetLeft - row.offsetLeft - (row.clientWidth - here.offsetWidth) / 2;
    });

    document.querySelectorAll("[data-comparison-picture]").forEach(root => {
        // The page links its own data, so the picture and the download agree.
        const link = document.querySelector('a[href*="data/comparisons/"][href$=".json"]');
        if (!link) return;
        fetch(link.href).then(reply => {
            if (!reply.ok) throw new Error(link.href);
            return reply.json();
        }).then(data => {
            // The text column is too narrow for the picture, so it goes above it.
            const layout = root.closest(".doc-layout");
            if (layout) layout.before(root);
            draw(root, data);
            follow();
        }).catch(() => {
            root.textContent = "The picture could not be loaded. The tables below hold every answer.";
        });
    });
})();
