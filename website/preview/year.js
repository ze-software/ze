// website/preview/year.html. It opens on the whole year: the network as it is
// now, and the year in words below. A month then shows the page as it was in
// that month. Every word comes from the page, which holds it all without this script.
(() => {
    const all = (selector, from = document) => [...from.querySelectorAll(selector)];
    const stage = document.querySelector('.year .stage');
    const radios = all('input[name=month]', stage);
    const rows = all('.year .rows > li');
    const play = document.getElementById('play');
    const keys = rows.map(row => row.querySelector('h3 a').hash);
    const growth = JSON.parse(document.getElementById('growth').textContent);
    const last = rows.length - 1;
    const most = Math.max(1, ...Object.values(growth[last][1]));
    // The programs with the most tests at the end keep one line each all year.
    const lines = new Map(all('#programs li').map(line => [line.dataset.program, line]));
    const whole = document.getElementById('whole');
    const words = document.getElementById('year-words');
    let now = last;
    let open = false; // whether the page shows the whole year
    let timer = 0;

    function show(month, year = false) {
        now = month;
        open = year;
        stage.classList.toggle('whole', year);
        whole.setAttribute('aria-pressed', year);
        words.hidden = !year;
        stage.querySelector('.tabs').hidden = year;
        panels(year ? tabs[0] : tab);
        radios.forEach((radio, i) => {
            radio.checked = !year && i === month;
            radio.parentElement.classList.toggle('past', year || i < month);
        });
        for (const part of all('.map .t', stage)) {
            const first = +part.dataset.a;
            part.classList.toggle('later', month < first);
            part.classList.toggle('gone', month > +part.dataset.z);
            part.classList.toggle('started', month >= first && month < +(part.dataset.w || 0));
            part.classList.toggle('new', month === first && !('quiet' in part.dataset));
        }
        for (const badge of all('.badge', stage)) badge.classList.toggle('on', +badge.dataset.m === month);

        const row = rows[month];
        const say = row.querySelector('.r-ze').cloneNode(true);
        say.querySelector('h3').textContent = say.querySelector('h3').textContent;
        stage.querySelector('.say').replaceChildren(...say.childNodes);

        let checked = 0;
        for (const net of all('.checks li', stage)) {
            const first = +net.dataset.a;
            const tool = net.querySelector('b');
            net.classList.toggle('open', first > month);
            net.classList.toggle('new', first === month);
            tool.textContent = first > month ? 'not yet' : tool.dataset.tool;
            checked += first <= month;
        }
        document.getElementById('count').textContent = `${checked} ${checked === 1 ? 'kind' : 'kinds'} of check so far`;

        for (const kind of all('.other li', stage)) {
            kind.classList.toggle('open', +kind.dataset.a > month);
            kind.classList.remove('new');
            for (const step of all('.step', kind)) {
                step.hidden = month < +step.dataset.a || month > +step.dataset.z;
                if (+step.dataset.a === month) kind.classList.add('new');
            }
        }

        // How the tests grew. A test may use two programs, so the programs add up to more.
        const [total, programs] = growth[month];
        const more = total - (month ? growth[month - 1][0] : 0);
        document.getElementById('met').textContent = total ? total.toLocaleString('en-GB') : 'None yet';
        document.getElementById('more').textContent = total ? `tests${more > 0 ? `, ${more} more this month` : ''}` : '';
        for (const bar of all('.bars i', stage)) {
            bar.classList.toggle('later', +bar.dataset.m > month);
            bar.classList.toggle('now', +bar.dataset.m === month);
        }
        lines.forEach((line, name) => {
            const count = programs[name] || 0;
            line.classList.toggle('open', !count);
            line.querySelector('i').style.width = count / most * 100 + '%';
            line.querySelector('b').textContent = count || '';
        });
        const rest = Object.entries(programs).sort((a, b) => b[1] - a[1]).map(([name]) => name).filter(name => !lines.has(name));
        document.getElementById('rest').textContent = rest.length ? `Also ${rest.join(', ')}.` : '';

        const frame = stage.querySelector('.frame');
        const site = row.querySelector('.r-site').cloneNode(true);
        for (const img of all('img', site)) img.loading = 'eager';
        frame.replaceChildren(...site.childNodes);
        frame.classList.toggle('none', !frame.querySelector('img'));
        fit();
    }

    function stop() {
        clearInterval(timer);
        timer = 0;
        play.textContent = 'Play';
    }

    function choose(month) {
        stop();
        show(month);
        history.replaceState(null, '', keys[month]);
    }

    function wholeYear() {
        stop();
        show(last, true);
        history.replaceState(null, '', location.pathname + location.search);
    }

    // One step back or on. The whole year stands between December and January.
    function turn(way) {
        const next = open ? (way > 0 ? 0 : last) : now + way;
        if (next < 0 || next > last) return wholeYear();
        choose(next);
    }

    // The panel gets the room between the tabs and the last line, so that the
    // page fits the window. A small window keeps a map that can be read.
    const foot = stage.querySelector('.foot');
    function fit() {
        const above = stage.querySelector(open ? '.when' : '.tabs');
        const top = above.offsetTop + above.offsetHeight + stage.offsetParent.getBoundingClientRect().top + scrollY;
        // The whole year leaves room for the first of its words.
        const below = open ? 150 : foot.offsetHeight + 46;
        stage.style.setProperty('--room', Math.max(320, innerHeight - top - below) + 'px');
        // A month with much news is written smaller before it has to scroll.
        const say = stage.querySelector('.say');
        for (let size = 1; size >= 0.8; size -= 0.04) {
            say.style.setProperty('--fit', size.toFixed(2));
            if (say.scrollHeight <= say.clientHeight) break;
        }
    }
    addEventListener('resize', fit);

    // One panel at a time. Without this script the page shows them all.
    // The arrow keys turn the months, so the Tab key reaches each tab.
    const tabs = all('[role=tab]', stage);
    let tab = tabs[0];
    function panels(shown) {
        for (const one of tabs) {
            one.setAttribute('aria-selected', one === shown);
            document.getElementById(one.getAttribute('aria-controls')).hidden = one !== shown;
        }
    }
    function look(chosen) {
        tab = chosen;
        panels(tab);
        fit();
    }
    for (const one of tabs) {
        const panel = document.getElementById(one.getAttribute('aria-controls'));
        panel.setAttribute('role', 'tabpanel');
        panel.setAttribute('aria-labelledby', one.id);
        one.addEventListener('click', () => look(one));
    }

    for (const radio of radios) {
        radio.addEventListener('change', () => choose(+radio.value));
        // A mouse that rests on a month opens it. One that only crosses does not.
        let rest = 0;
        radio.parentElement.addEventListener('pointerenter', event => {
            if (event.pointerType === 'mouse') rest = setTimeout(() => { if (open || now !== +radio.value) choose(+radio.value); }, 90);
        });
        radio.parentElement.addEventListener('pointerleave', () => clearTimeout(rest));
    }
    whole.hidden = false;
    whole.addEventListener('click', wholeYear);

    // The arrow keys, the edges of the window and a swipe go one month back or on.
    addEventListener('keydown', event => {
        const way = { ArrowRight: 1, ArrowLeft: -1 }[event.key];
        if (!way || event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
        if (event.target.closest?.('select, textarea, [contenteditable], input:not([name=month])')) return;
        event.preventDefault();
        turn(way);
        if (radios.includes(document.activeElement)) (open ? whole : radios[now]).focus({ preventScroll: true });
    });
    for (const way of [-1, 1]) {
        const edge = document.createElement('button');
        edge.type = 'button';
        edge.className = way < 0 ? 'edge edge-back' : 'edge';
        edge.tabIndex = -1;
        edge.setAttribute('aria-hidden', 'true');
        edge.addEventListener('click', () => turn(way));
        stage.append(edge);
    }
    let touch = null;
    stage.addEventListener('touchstart', event => {
        const one = event.touches[0];
        touch = event.touches.length === 1 && !event.target.closest('.when') ? { x: one.clientX, y: one.clientY } : null;
    }, { passive: true });
    stage.addEventListener('touchend', event => {
        if (!touch) return;
        const one = event.changedTouches[0], across = one.clientX - touch.x, down = one.clientY - touch.y;
        touch = null;
        if (Math.abs(across) >= 60 && Math.abs(across) >= 2 * Math.abs(down)) turn(across < 0 ? 1 : -1);
    }, { passive: true });
    stage.addEventListener('touchcancel', () => { touch = null; }, { passive: true });
    play.addEventListener('click', () => {
        if (timer) return stop();
        play.textContent = 'Stop';
        show(now === last ? 0 : now + 1);
        timer = setInterval(() => {
            show(now + 1);
            if (now === last) stop();
        }, 3200);
    });
    for (const link of all('.year .rows h3 a')) {
        link.addEventListener('click', event => {
            event.preventDefault();
            tab = tabs[0];
            choose(keys.indexOf(link.hash));
            stage.scrollIntoView();
            radios[now].focus({ preventScroll: true });
        });
    }
    addEventListener('hashchange', () => { if (keys.includes(location.hash)) choose(keys.indexOf(location.hash)); });
    if (keys.includes(location.hash)) show(keys.indexOf(location.hash));
    else show(last, true);
})();
