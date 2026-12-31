/* The front page as one screen. The opening is the first slide, and each answer
   takes its place. The slides turn by themselves until the reader clicks. The
   site's menu is the only menu: the slides have a progress line at the foot of
   the window, like a film. The slides are the blocks of today's home page, as
   front.json names them. Without this script the page shows them all. */
addEventListener("load", () => {
    "use strict";
    const $ = (selector, from) => (from || document).querySelector(selector);
    const make = (tag, className, text) => {
        const element = document.createElement(tag);
        if (className) element.className = className;
        if (text) element.textContent = text;
        return element;
    };
    const home = $(".site-home");
    // Hide all of a section but the pieces to keep, at any depth.
    const only = (root, keep) => {
        root.querySelectorAll(".front-off").forEach(one => one.classList.remove("front-off"));
        const walk = node => [...node.children].forEach(child => {
            if (keep.includes(child)) return;
            if (keep.some(one => child.contains(one))) walk(child);
            else child.classList.add("front-off");
        });
        if (keep) walk(root);
    };
    // A slide is a section, or some pieces of one: the rest of that section hides.
    // A piece from another section moves to the section of the first piece.
    const partOf = ({ name, shows }) => {
        const nodes = shows.map(one => $(one));
        const node = nodes[0].closest(".site-home > *, #front-map");
        nodes.forEach(one => { if (!node.contains(one)) node.append(one); });
        return { name, node, keep: nodes[0] === node ? null : nodes };
    };
    const chapters = JSON.parse($("#front-plan").textContent)
        .map(({ id, title, slides }) => ({ id, title, parts: slides.map(partOf) }));

    const backdrop = make("div", "home-opening front-sky");
    backdrop.setAttribute("aria-hidden", "true");
    backdrop.append($(".home-opening .opening-sky"));

    const stage = make("section", "front-stage");
    stage.id = "stage";
    stage.setAttribute("aria-label", "Questions about Ze");
    stage.setAttribute("aria-roledescription", "carousel");
    const view = make("div", "front-view");
    view.id = "front-view";
    const icon = (className, label, act) => {
        const button = make("button", className);
        button.type = "button";
        button.setAttribute("aria-label", label);
        button.addEventListener("click", act);
        return button;
    };
    const play = icon("front-play", "", () => tour(!playing));
    const back = icon("front-back", "Previous", () => { tour(false); turn(-1); });
    const next = icon("front-next", "Next", () => { tour(false); turn(1); });
    const line = make("div", "front-line");
    line.setAttribute("role", "group");
    line.setAttribute("aria-label", "Slides");
    const now = make("p", "front-now");
    const dock = make("div", "front-dock");
    dock.append(play, now, line, back, next);
    // The edges of the window turn the slides too. They repeat the two arrows of
    // the progress line, so the keyboard and a screen reader pass them over.
    const edges = [-1, 1].map(way => {
        const edge = icon(way < 0 ? "front-edge front-edge-back" : "front-edge", way < 0 ? "Previous" : "Next", () => { tour(false); turn(way); });
        edge.tabIndex = -1;
        edge.setAttribute("aria-hidden", "true");
        return edge;
    });
    stage.append(backdrop, ...edges, view, dock);

    // Every step of the walk, so that "next" runs through all of them.
    const steps = [];
    chapters.forEach((chapter, c) => chapter.parts.forEach(part => {
        steps.push({ c, chapter, part });
        part.node.classList.add("front-part");
        part.node.querySelectorAll(".reveal").forEach(one => one.classList.add("visible"));
        part.node.classList.add("visible");
        part.node.hidden = true;
        if (part.node.parentElement !== view) view.append(part.node);
    }));

    // One label for each question, and one mark for each of its slides.
    chapters.forEach((chapter, c) => {
        const group = make("div", "front-chapter");
        const marks = make("div", "front-marks");
        steps.forEach((step, index) => {
            if (step.c !== c) return;
            step.mark = icon("", chapter.parts.length > 1 && step.part.name !== chapter.title ? `${chapter.title} ${step.part.name}` : chapter.title, () => { tour(false); open(index); });
            step.mark.title = step.part.name;
            marks.append(step.mark);
        });
        const label = icon("front-label", chapter.title, () => { tour(false); open(steps.findIndex(step => step.c === c)); });
        label.textContent = chapter.title;
        label.tabIndex = -1;
        chapter.group = group;
        group.append(marks, label);
        line.append(group);
    });

    let at = -1;
    // What takes the arrow keys or a finger for itself.
    const uses = "input:not([name=home-update]), select, textarea, canvas, video, [contenteditable], [role=slider], [role=tablist], .vis-map, .terminal-body, .ap-wrapper, .ap-player";
    const slidesItself = node => {
        for (let one = node; one && one !== view; one = one.parentElement) {
            if (one.scrollWidth > one.clientWidth + 4 && /auto|scroll/.test(getComputedStyle(one).overflowX)) return true;
        }
        return false;
    };
    const calm = matchMedia("(prefers-reduced-motion: reduce)").matches;

    // Draw an element smaller and give the space back. It is laid out wider, so
    // it still fills its line. Browsers disagree on how "zoom" measures.
    function shrink(node, size) {
        const set = (name, value) => node.style.setProperty(name, value, "important");
        ["scale", "transform-origin", "width", "max-width", "margin-bottom"].forEach(name => node.style.removeProperty(name));
        if (size === 1) return node.offsetHeight;
        set("scale", size.toFixed(2));
        set("transform-origin", "0 0");
        set("width", 100 / size + "%");
        set("max-width", "none");
        const height = node.offsetHeight;
        set("margin-bottom", (size - 1) * height + "px");
        return height * size;
    }

    // Every slide fits between the menu and the progress line. A tall one shrinks.
    // Below 74% its text is too small to read, so the card scrolls inside itself.
    const squares = $(".vis-rfc", view);
    function fit() {
        const node = steps[at].part.node;
        node.classList.remove("front-tall");
        node.style.maxHeight = "";
        shrink(node, 1);
        if (innerWidth <= 1080) return;
        const room = innerHeight - view.getBoundingClientRect().top - scrollY - dock.offsetHeight - 26;
        // The style sheet draws the squares at 60%, before their script measures them.
        if (squares && node.contains(squares)) squares.style.setProperty("margin-bottom", -0.4 * squares.offsetHeight + "px", "important");
        let size = 1;
        while (shrink(node, size) > room && size > 0.75) size -= 0.02;
        if (shrink(node, size) <= room) return;
        node.style.maxHeight = room / size + "px";
        node.classList.add("front-tall");
        shrink(node, size);
    }

    // The film is a link to YouTube until the reader presses play. The player then
    // takes its place, and leaves with the slide, so no sound stays behind.
    const film = $("[data-film]", view);
    let player = null;
    function closeFilm() {
        if (!player) return;
        player.replaceWith(film);
        player = null;
    }
    if (film) film.addEventListener("click", event => {
        if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
        const frame = make("iframe", "film-player");
        // The local preview isolates its pages, and an isolated page shows another
        // site only in a frame without credentials. Elsewhere the link opens YouTube.
        if (window.crossOriginIsolated) {
            if (!("credentialless" in frame)) return;
            frame.credentialless = true;
        }
        event.preventDefault();
        frame.title = "Meet Ze: an open source network OS";
        frame.allow = "autoplay; encrypted-media; fullscreen; picture-in-picture";
        // YouTube refuses to play for a page that does not say which site it is.
        frame.referrerPolicy = "strict-origin-when-cross-origin";
        frame.src = `https://www.youtube-nocookie.com/embed/${film.dataset.film}?autoplay=1&rel=0`;
        film.replaceWith(frame);
        player = frame;
        frame.focus();
    });

    // The tour plays by itself, round and round. Each round shows the next group
    // of features. Nothing moves under a reader who scrolled down.
    let timer = 0, playing = false;
    const groups = $(".protocol-controls [data-next]", view);
    const rotate = $(".protocol-controls [data-rotate]", view);
    if (rotate && rotate.textContent.trim() === "Pause") rotate.click();
    const beat = 13000;
    const turn = way => open((at + way + steps.length) % steps.length);
    let bar = null; // the line that fills while a slide stays
    function wait() {
        clearTimeout(timer);
        if (bar) bar.cancel();
        bar = null;
        const run = playing && !document.hidden && scrollY < 120;
        stage.classList.toggle("front-running", run);
        if (!run) return;
        // One call starts the line and the clock, so they always end together.
        bar = steps[at].mark.animate([{ transform: "scaleX(0)" }, { transform: "scaleX(1)" }], { duration: beat, pseudoElement: "::after" });
        timer = setTimeout(() => {
            if (groups && steps[at].part.node.contains(groups)) groups.click();
            open((at + 1) % steps.length, "tour");
        }, beat);
    }
    function tour(on) {
        playing = on;
        play.classList.toggle("on", on);
        play.setAttribute("aria-label", on ? "Pause" : "Play");
        play.title = on ? "Pause" : "Play";
        wait();
    }

    function open(index, quiet) {
        if (index === at || index < 0 || index >= steps.length) return;
        const forward = index > at, step = steps[index];
        closeFilm();
        steps.forEach(one => { one.part.node.hidden = one.part.node !== step.part.node; });
        only(step.part.node, step.part.keep);
        at = index;
        chapters.forEach((chapter, c) => chapter.group.classList.toggle("on", c === step.c));
        steps.forEach((one, i) => {
            one.mark.classList.toggle("seen", i < index);
            one.mark.toggleAttribute("aria-current", i === index);
            one.mark.tabIndex = i === index ? 0 : -1;
        });
        now.textContent = step.chapter.parts.length > 1 && step.part.name !== step.chapter.title ? `${step.chapter.title} ${step.part.name}` : step.chapter.title;
        if (!quiet) history.replaceState(null, "", location.href.split("#")[0] + "#" + step.chapter.id);
        if (quiet !== true) {
            if (!calm) step.part.node.animate([{ opacity: 0, transform: `translateX(${forward ? 60 : -60}px)` }, { opacity: 1, transform: "none" }], { duration: 280, easing: "cubic-bezier(.2,.7,.2,1)" });
            if (!quiet && stage.getBoundingClientRect().top < 0) stage.scrollIntoView();
        }
        stage.classList.toggle("front-first", index === 0);
        dispatchEvent(new Event("resize"));
        fit();
        wait();
    }

    // An address that names a chapter, anything on a slide, or a section that
    // is spread over several slides, opens the first slide that has it.
    function find(name) {
        const chapter = chapters.findIndex(one => one.id === name);
        if (chapter >= 0) return steps.findIndex(step => step.c === chapter);
        const target = name && document.getElementById(name);
        if (!target) return -1;
        const pieces = step => step.part.keep || [step.part.node];
        const holds = steps.findIndex(step => pieces(step).some(one => one.contains(target)));
        return holds >= 0 ? holds : steps.findIndex(step => pieces(step).some(one => target.contains(one)));
    }
    document.addEventListener("click", event => {
        const link = event.target.closest("a[href]");
        if (!link) return;
        const name = link.getAttribute("href").match(/^#(.+)$/);
        const step = name ? find(name[1]) : -1;
        if (step < 0) return;
        event.preventDefault();
        tour(false);
        open(step);
        stage.scrollIntoView({ behavior: calm ? "auto" : "smooth" });
    }, true);

    home.replaceChildren(stage);
    document.documentElement.classList.add("front-ready");
    open(Math.max(0, find(location.hash.slice(1))), true);

    // A click anywhere, or a key, ends the tour. The groups' own button is clicked
    // by the tour, and that click is not the reader's.
    document.addEventListener("click", event => { if (event.isTrusted && !play.contains(event.target)) tour(false); }, true);
    addEventListener("keydown", event => {
        const way = { ArrowRight: 1, ArrowLeft: -1 }[event.key];
        // Enter and Space press the button they stand on, Play among them.
        if (!way && dock.contains(event.target)) return;
        tour(false);
        if (!way || event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
        if (event.target.closest && event.target.closest(uses)) return;
        event.preventDefault();
        turn(way);
        steps[at].mark.focus({ preventScroll: true });
    });

    // A swipe turns a slide, unless the finger is on something that uses it.
    let touch = null;
    view.addEventListener("touchstart", event => {
        const one = event.touches[0];
        touch = event.touches.length === 1 && !event.target.closest(uses) && !slidesItself(event.target) ? { x: one.clientX, y: one.clientY } : null;
    }, { passive: true });
    view.addEventListener("touchend", event => {
        if (!touch) return;
        const one = event.changedTouches[0], across = one.clientX - touch.x, down = one.clientY - touch.y;
        touch = null;
        if (Math.abs(across) < 60 || Math.abs(across) < 2 * Math.abs(down)) return;
        tour(false);
        turn(across < 0 ? 1 : -1);
    }, { passive: true });
    view.addEventListener("touchcancel", () => { touch = null; }, { passive: true });
    addEventListener("scroll", () => { if (playing && stage.classList.contains("front-running") !== scrollY < 120) wait(); }, { passive: true });
    document.addEventListener("visibilitychange", wait);
    if (squares) new ResizeObserver(() => fit()).observe(squares);
    let settle = 0;
    addEventListener("resize", event => { if (event.isTrusted) { clearTimeout(settle); settle = setTimeout(fit, 150); } });
    tour(!calm);
});
