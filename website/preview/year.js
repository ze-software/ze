// website/preview/year.html. It shows the page as it was in one month. Every word
// comes from the page, which holds the whole year without this script.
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
    let now = last;
    let timer = 0;

    function show(month) {
        now = month;
        radios.forEach((radio, i) => {
            radio.checked = i === month;
            radio.parentElement.classList.toggle('past', i < month);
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

    // The panel gets the room between the tabs and the last line, so that the
    // page fits the window. A small window keeps a map that can be read.
    const foot = stage.querySelector('.foot');
    function fit() {
        const top = stage.querySelector('.tabs').getBoundingClientRect().bottom + scrollY;
        stage.style.setProperty('--room', Math.max(320, innerHeight - top - foot.offsetHeight - 46) + 'px');
        // A month with much news is written smaller before it has to scroll.
        const say = stage.querySelector('.say');
        for (let size = 1; size >= 0.8; size -= 0.04) {
            say.style.setProperty('--fit', size.toFixed(2));
            if (say.scrollHeight <= say.clientHeight) break;
        }
    }
    addEventListener('resize', fit);

    // One panel at a time. Without this script the page shows them all.
    const tabs = all('[role=tab]', stage);
    function look(tab, focus) {
        for (const one of tabs) {
            const on = one === tab;
            one.setAttribute('aria-selected', on);
            one.tabIndex = on ? 0 : -1;
            document.getElementById(one.getAttribute('aria-controls')).hidden = !on;
        }
        if (focus) tab.focus();
        fit();
    }
    for (const tab of tabs) {
        const panel = document.getElementById(tab.getAttribute('aria-controls'));
        panel.setAttribute('role', 'tabpanel');
        panel.setAttribute('aria-labelledby', tab.id);
        tab.addEventListener('click', () => look(tab));
        tab.addEventListener('keydown', event => {
            const move = { ArrowRight: 1, ArrowLeft: -1 }[event.key];
            if (!move) return;
            event.preventDefault();
            look(tabs[(tabs.indexOf(tab) + move + tabs.length) % tabs.length], true);
        });
    }
    stage.querySelector('.tabs').hidden = false;
    look(tabs[0]);

    for (const radio of radios) radio.addEventListener('change', () => choose(+radio.value));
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
            choose(keys.indexOf(link.hash));
            look(tabs[0]);
            stage.scrollIntoView();
            radios[now].focus({ preventScroll: true });
        });
    }
    addEventListener('hashchange', () => { if (keys.includes(location.hash)) show(keys.indexOf(location.hash)); });
    show(keys.includes(location.hash) ? keys.indexOf(location.hash) : last);
})();
