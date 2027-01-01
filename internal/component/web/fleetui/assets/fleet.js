// Design: docs/architecture/fleet-interface.md -- fleet shell script
//
// The behaviour of the fleet shell, with no framework: the theme switch, the
// sidebar (collapse, resize, pin, its two tabs), the estate tree (expansion,
// lazy branches, the filter box, the keyboard), the side panel pin, the
// header search and the live event stream.
//
// The markup carries no script and no event attribute, because the content
// security policy refuses both. Everything here is found through an id or a
// data-fleet-* attribute that shell.templ and tree.templ write, and every
// listener is delegated from the document, so markup htmx swaps in later
// needs no wiring of its own.
//
// Menus, the task panel toggle, toasts and the confirm dialog belong to
// fleet-components.js. The theme is applied before the first paint by
// fleet-theme.js.
(function () {
  'use strict';

  var root = document.documentElement;
  var body = document.body;

  // --- Bounds ---------------------------------------------------------------

  var SIDEBAR_MIN = 12;        // rem
  var SIDEBAR_MAX = 28;        // rem
  var SIDEBAR_DEFAULT = 17;    // rem
  var SIDEBAR_STEP = 1;        // rem per arrow key on the handle
  var FILTER_DELAY = 250;      // ms between the last key and the tree request
  var SEARCH_DELAY = 200;      // ms between the last key and the search request
  var BACKOFF_FIRST = 1000;    // ms before the first reconnection
  var BACKOFF_MAX = 30000;     // ms, the longest wait between reconnections
  var RECONNECT_MAX = 8;       // attempts before the banner waits for the operator
  var TREE_STATE_MAX = 500;    // remembered rows per tree view
  var NARROW = '(max-width: 60rem)';

  // --- Browser settings -----------------------------------------------------

  var KEY_THEME = 'ze-theme';
  var KEY_WIDTH = 'ze-fleet-sidebar-width';
  var KEY_PINNED = 'ze-fleet-sidebar-pinned';
  var KEY_COLLAPSED = 'ze-fleet-sidebar-collapsed';
  var KEY_FALLBACK = 'ze-fleet-sidebar-fallback';
  var KEY_PANEL_PINNED = 'ze-fleet-panel-pinned';
  var KEY_TREE_VIEW = 'ze-fleet-tree-view';
  var KEY_TREE_STATE = 'ze-fleet-tree:';
  var KEY_COLUMNS = 'ze-fleet-columns:';
  var KEY_TASKS_SEEN = 'ze-fleet-tasks-seen:';
  var TREE_VIEW_DEFAULT = 'site-role';

  function read(storage, key) {
    try {
      return storage.getItem(key);
    } catch (_) {
      // The browser refuses storage access: the setting is not remembered.
      return null;
    }
  }

  function write(storage, key, value) {
    try {
      storage.setItem(key, value);
    } catch (_) {
      // The browser refuses storage access: the setting lasts for this page.
    }
  }

  function local(key) { return read(window.localStorage, key); }
  function setLocal(key, value) { write(window.localStorage, key, value); }

  function byId(id) { return document.getElementById(id); }

  function each(selector, fn, scope) {
    Array.prototype.forEach.call((scope || document).querySelectorAll(selector), fn);
  }

  // --- Addresses ------------------------------------------------------------

  // pageAttribute answers one fact of the page in hand, as the server wrote
  // it on the content region: data-fleet-path (its path), data-fleet-address
  // (the path with its query), data-fleet-base (the fleet prefix),
  // data-fleet-fragments (the fragment prefix) or data-fleet-events (the live
  // event stream). Every answer that changes the page carries the region, so
  // the script never reads the browser's location: shown anywhere else, as
  // in a recording's frame, the location is not the page.
  function pageAttribute(name) {
    var content = byId('fleet-content-body');
    return (content && content.getAttribute(name)) || '';
  }

  // queryOf answers the query of an address, without its question mark.
  function queryOf(address) {
    var mark = address.indexOf('?');
    return mark < 0 ? '' : address.slice(mark + 1);
  }

  // pagePath answers the path of the page in hand after the fleet prefix,
  // which is the tail of the address of each of its fragments. The estate
  // dashboard is the prefix itself, and its fragments spell it out.
  function pagePath() {
    var path = pageAttribute('data-fleet-path');
    var base = pageAttribute('data-fleet-base');
    var rest = base && path.indexOf(base) === 0 ? path.slice(base.length) : '';
    return rest === '' ? 'estate/dashboard/' : rest;
  }

  // fragmentURL answers the address of one fragment of the page in hand,
  // with the page's view parameters and the item, when there is one.
  function fragmentURL(name, item) {
    var params = new URLSearchParams(queryOf(pageAttribute('data-fleet-address')));
    params.delete('item');
    if (item) params.set('item', item);
    var query = params.toString();
    return pageAttribute('data-fleet-fragments') + encodeURIComponent(name) + '/' + pagePath() + (query ? '?' + query : '');
  }

  // navigate opens address in the content region, as a link inside the
  // shell does: htmx asks for the page, swaps the answer into the region,
  // applies the regions that follow the page out of band, and pushes the
  // address, or replaces the one in hand when replace is set. It is the one
  // way the script changes page, so no page is left by assigning the
  // location, which a page shown in a recording's frame cannot do.
  function navigate(address, replace) {
    if (!window.htmx || !address) return;
    var options = { target: '#fleet-content', swap: 'innerHTML' };
    if (replace) {
      options.replace = 'true';
    } else {
      options.push = 'true';
    }
    window.htmx.ajax('GET', address, options);
  }

  // load asks htmx to fetch url and swap the answer into target.
  function load(url, target, swap) {
    if (!window.htmx || !target) return;
    window.htmx.ajax('GET', url, { target: target, swap: swap || 'innerHTML' });
  }

  // --- Theme ----------------------------------------------------------------

  function toggleTheme() {
    var next = root.getAttribute('data-theme') === 'light' ? 'dark' : 'light';
    root.setAttribute('data-theme', next);
    setLocal(KEY_THEME, next);
    // Charts read their colours at draw time, so they redraw on this event.
    document.dispatchEvent(new CustomEvent('fleet:theme', { detail: { theme: next } }));
  }

  // --- Sidebar --------------------------------------------------------------

  // The sidebar's width is the custom property --fleet-sidebar-width, set on
  // the root element through the object model. Where the browser refuses
  // that, the width is one of three, chosen by a class on the body.
  var widthFallback = local(KEY_FALLBACK) === '1';
  var WIDTH_CLASSES = ['fleet-shell--sidebar-narrow', 'fleet-shell--sidebar-default', 'fleet-shell--sidebar-wide'];
  var WIDTH_STEPS = [SIDEBAR_MIN, SIDEBAR_DEFAULT, SIDEBAR_MAX];

  function clampWidth(rem) {
    if (!(rem >= SIDEBAR_MIN)) return SIDEBAR_MIN;
    if (rem > SIDEBAR_MAX) return SIDEBAR_MAX;
    return rem;
  }

  function nearestStep(rem) {
    var best = 0;
    for (var index = 1; index < WIDTH_STEPS.length; index++) {
      if (Math.abs(WIDTH_STEPS[index] - rem) < Math.abs(WIDTH_STEPS[best] - rem)) best = index;
    }
    return best;
  }

  // applyWidth sets the sidebar's width and answers the width it took.
  function applyWidth(rem) {
    rem = clampWidth(rem);

    if (!widthFallback) {
      root.style.setProperty('--fleet-sidebar-width', rem + 'rem');
      if (root.style.getPropertyValue('--fleet-sidebar-width') === '') widthFallback = true;
    }

    if (widthFallback) {
      var step = nearestStep(rem);
      WIDTH_CLASSES.forEach(function (name) { body.classList.remove(name); });
      body.classList.add(WIDTH_CLASSES[step]);
      rem = WIDTH_STEPS[step];
    }

    var handle = byId('fleet-sidebar-handle');
    if (handle) handle.setAttribute('aria-valuenow', String(Math.round(rem)));
    return rem;
  }

  function storedWidth() {
    var saved = parseFloat(local(KEY_WIDTH));
    return isNaN(saved) ? SIDEBAR_DEFAULT : saved;
  }

  function rootFontSize() {
    return parseFloat(window.getComputedStyle(root).fontSize) || 14;
  }

  // narrow reports whether the viewport is below the one breakpoint of the
  // layout, where the sidebar overlays whatever its pin says.
  function narrow() {
    return window.matchMedia(NARROW).matches;
  }

  function pinned() {
    return local(KEY_PINNED) !== '0';
  }

  // overlaying reports whether the sidebar lies over the content, which it
  // does unpinned and on a narrow viewport. It then closes after a selection.
  function overlaying() {
    return !pinned() || narrow();
  }

  function setCollapsed(collapsed) {
    body.classList.toggle('fleet-shell--collapsed', collapsed);
    each('[data-fleet-action="sidebar-toggle"]', function (button) {
      button.setAttribute('aria-expanded', collapsed ? 'false' : 'true');
    });
  }

  function applyPin() {
    var isPinned = pinned();
    body.classList.toggle('fleet-shell--unpinned', !isPinned);
    each('[data-fleet-action="sidebar-pin"]', function (button) {
      var label = isPinned ? 'Let the sidebar close after a selection' : 'Keep the sidebar open';
      button.setAttribute('aria-pressed', isPinned ? 'true' : 'false');
      button.setAttribute('aria-label', label);
      button.setAttribute('title', label);
    });
  }

  function toggleSidebar() {
    var collapsed = !body.classList.contains('fleet-shell--collapsed');
    setCollapsed(collapsed);
    // An overlaying sidebar opens closed on every page, so only the pinned
    // one remembers.
    if (!overlaying()) setLocal(KEY_COLLAPSED, collapsed ? '1' : '0');
  }

  function togglePin() {
    setLocal(KEY_PINNED, pinned() ? '0' : '1');
    applyPin();
  }

  function initSidebar() {
    applyWidth(storedWidth());
    applyPin();
    setCollapsed(overlaying() || local(KEY_COLLAPSED) === '1');
  }

  function initSidebarHandle() {
    var handle = byId('fleet-sidebar-handle');
    var sidebar = byId('fleet-sidebar');
    if (!handle || !sidebar) return;

    var dragging = false;

    handle.addEventListener('pointerdown', function (event) {
      dragging = true;
      handle.setPointerCapture(event.pointerId);
      body.classList.add('fleet-shell--resizing');
      event.preventDefault();
    });

    handle.addEventListener('pointermove', function (event) {
      if (!dragging) return;
      var left = sidebar.getBoundingClientRect().left;
      applyWidth((event.clientX - left) / rootFontSize());
    });

    function release(event) {
      if (!dragging) return;
      dragging = false;
      handle.releasePointerCapture(event.pointerId);
      body.classList.remove('fleet-shell--resizing');
      var left = sidebar.getBoundingClientRect().left;
      setLocal(KEY_WIDTH, String(applyWidth((event.clientX - left) / rootFontSize())));
    }

    handle.addEventListener('pointerup', release);
    handle.addEventListener('pointercancel', release);

    // The width is adjustable from the keyboard on the handle, so dragging
    // is never the only way.
    handle.addEventListener('keydown', function (event) {
      var current = parseFloat(handle.getAttribute('aria-valuenow')) || SIDEBAR_DEFAULT;
      var next = null;
      if (event.key === 'ArrowLeft') next = widthFallback ? WIDTH_STEPS[Math.max(0, nearestStep(current) - 1)] : current - SIDEBAR_STEP;
      if (event.key === 'ArrowRight') next = widthFallback ? WIDTH_STEPS[Math.min(WIDTH_STEPS.length - 1, nearestStep(current) + 1)] : current + SIDEBAR_STEP;
      if (event.key === 'Home') next = SIDEBAR_MIN;
      if (event.key === 'End') next = SIDEBAR_MAX;
      if (next === null) return;
      event.preventDefault();
      setLocal(KEY_WIDTH, String(applyWidth(next)));
    });
  }

  // selectSidebarTab opens the pane of one of the two sidebar tabs.
  function selectSidebarTab(tab) {
    each('[data-fleet-action="sidebar-tab"]', function (other) {
      var active = other === tab;
      other.classList.toggle('fleet-sidebar-tab--active', active);
      other.setAttribute('aria-selected', active ? 'true' : 'false');
      var pane = byId(other.getAttribute('aria-controls'));
      if (pane) pane.hidden = !active;
    });
  }

  // --- Tree -----------------------------------------------------------------

  function treeElement() { return byId('fleet-tree'); }

  function treeViewName() {
    var list = document.querySelector('#fleet-tree .fleet-tree-list');
    return (list && list.getAttribute('data-fleet-view')) || TREE_VIEW_DEFAULT;
  }

  // The rows the operator expanded or collapsed are kept per tree view, for
  // the browser session: true for expanded, false for collapsed.
  function treeState() {
    var raw = read(window.sessionStorage, KEY_TREE_STATE + treeViewName());
    if (!raw) return {};
    try {
      var state = JSON.parse(raw);
      return state && typeof state === 'object' ? state : {};
    } catch (_) {
      return {};
    }
  }

  function rememberRow(key, expanded) {
    var state = treeState();
    if (Object.keys(state).length >= TREE_STATE_MAX) state = {};
    state[key] = expanded;
    write(window.sessionStorage, KEY_TREE_STATE + treeViewName(), JSON.stringify(state));
  }

  function childList(item) {
    for (var node = item.firstElementChild; node; node = node.nextElementSibling) {
      if (node.classList.contains('fleet-tree-children')) return node;
    }
    return null;
  }

  // TREE_OPEN_MAX is the most open rows one tree request names, and
  // TREE_OPEN_CHARS the longest text they may take in its address (the server
  // reads treeOpenKeysMax, handler_tree.go).
  var TREE_OPEN_MAX = 64;
  var TREE_OPEN_CHARS = 6000;

  // withOpenRows adds to the address of the tree fragment the rows the operator
  // opened, so that one answer holds them with their rows.
  function withOpenRows(url) {
    var state = treeState();
    var named = 0;
    each('#fleet-tree .fleet-tree-item[aria-expanded="true"]', function (item) {
      var key = item.getAttribute('data-fleet-key');
      if (state[key] !== true || named >= TREE_OPEN_MAX) return;
      var next = url + (url.indexOf('?') < 0 ? '?' : '&') + 'open=' + encodeURIComponent(key);
      if (next.length > TREE_OPEN_CHARS) return;
      url = next;
      named++;
    });
    return url;
  }

  // keptRows holds, by key, the rows loaded under each open row before a swap. An
  // answer can leave the rows of an open row out: the ones it had then stand there
  // until theirs arrive, so the tree neither flickers nor changes its height.
  var keptRows = {};

  function keepRows() {
    keptRows = {};
    each('#fleet-tree .fleet-tree-item[aria-expanded="true"]:not([data-fleet-lazy])', function (item) {
      keptRows[item.getAttribute('data-fleet-key')] = childList(item);
    });
  }

  // setExpanded opens or closes one row. A row whose children were left out
  // of the tree loads them the first time it opens, with the rows it had before
  // the last swap in their place meanwhile, or skeleton rows when it had none.
  function setExpanded(item, expanded) {
    if (!item.hasAttribute('aria-expanded')) return;
    item.setAttribute('aria-expanded', expanded ? 'true' : 'false');

    var children = childList(item);
    if (!children) return;
    children.hidden = !expanded;

    var lazy = item.getAttribute('data-fleet-lazy');
    if (expanded && lazy) {
      item.removeAttribute('data-fleet-lazy');
      var kept = keptRows[item.getAttribute('data-fleet-key')];
      if (kept && kept !== children && !kept.isConnected) {
        children.replaceChildren.apply(children, Array.prototype.slice.call(kept.childNodes));
      }
      load(lazy, children, 'innerHTML');
    }
  }

  // applyTreeState re-applies the remembered rows to the tree on the page. A
  // row that leads to the selected row stays open, whatever was remembered:
  // the selected row is always in view after a load.
  function applyTreeState() {
    var tree = treeElement();
    if (!tree) return;
    var state = treeState();

    each('.fleet-tree-item[aria-expanded]', function (item) {
      var key = item.getAttribute('data-fleet-key');
      if (!Object.prototype.hasOwnProperty.call(state, key)) return;
      var want = state[key] === true;
      var open = item.getAttribute('aria-expanded') === 'true';
      if (want === open) return;
      if (!want && item.querySelector('.fleet-tree-row--selected')) return;
      setExpanded(item, want);
    }, tree);
  }

  function scrollToSelected() {
    var row = document.querySelector('#fleet-tree .fleet-tree-row--selected');
    if (row && row.scrollIntoView) row.scrollIntoView({ block: 'nearest' });
  }

  function toggleRow(item) {
    var expanded = item.getAttribute('aria-expanded') !== 'true';
    setExpanded(item, expanded);
    rememberRow(item.getAttribute('data-fleet-key'), expanded);
  }

  function visibleTreeLinks() {
    var links = [];
    each('#fleet-tree .fleet-tree-link', function (link) {
      if (link.offsetParent !== null) links.push(link);
    });
    return links;
  }

  function treeItemOf(element) {
    return element.closest('.fleet-tree-item');
  }

  // Up and down move, right expands, left collapses, enter opens: the link
  // of the row is what holds the focus, so enter is the link's own.
  function onTreeKey(event) {
    var link = event.target.closest('.fleet-tree-link');
    if (!link) return;
    var item = treeItemOf(link);
    var links = visibleTreeLinks();
    var at = links.indexOf(link);
    var target = null;

    switch (event.key) {
      case 'ArrowDown':
        target = links[at + 1];
        break;
      case 'ArrowUp':
        target = links[at - 1];
        break;
      case 'Home':
        target = links[0];
        break;
      case 'End':
        target = links[links.length - 1];
        break;
      case 'ArrowRight':
        if (!item.hasAttribute('aria-expanded')) return;
        if (item.getAttribute('aria-expanded') === 'true') {
          target = links[at + 1];
        } else {
          toggleRow(item);
        }
        break;
      case 'ArrowLeft':
        if (item.getAttribute('aria-expanded') === 'true') {
          toggleRow(item);
        } else {
          var parent = item.parentElement ? treeItemOf(item.parentElement) : null;
          target = parent ? parent.querySelector('.fleet-tree-link') : null;
        }
        break;
      default:
        return;
    }

    event.preventDefault();
    if (target) target.focus();
  }

  var filterTimer = null;

  function refreshTree() {
    var tree = treeElement();
    if (tree) refreshElement(tree);
  }

  function onTreeFilterInput() {
    window.clearTimeout(filterTimer);
    filterTimer = window.setTimeout(refreshTree, FILTER_DELAY);
  }

  function clearTreeFilter() {
    var field = byId('fleet-tree-filter');
    if (!field) return;
    field.value = '';
    window.clearTimeout(filterTimer);
    refreshTree();
    field.focus();
  }

  function viewOf(address) {
    return new URLSearchParams(queryOf(address)).get('view') || TREE_VIEW_DEFAULT;
  }

  // The tree view is in the address and remembered per browser: an address
  // that names none opens under the view the operator chose last.
  function initTreeView() {
    var select = byId('fleet-tree-view');
    if (!select) return;
    if (new URLSearchParams(queryOf(pageAttribute('data-fleet-address'))).has('view')) return;

    var saved = local(KEY_TREE_VIEW);
    if (!saved || saved === TREE_VIEW_DEFAULT) return;

    for (var index = 0; index < select.options.length; index++) {
      if (viewOf(select.options[index].value) === saved) {
        navigate(select.options[index].value, true);
        return;
      }
    }
  }

  function onTreeViewChange(select) {
    setLocal(KEY_TREE_VIEW, viewOf(select.value));
    navigate(select.value, false);
  }

  // --- Side panel -----------------------------------------------------------

  // panelPinned reads the stored pin. The panel is unpinned until the
  // operator pins it, so a table with no row open takes the full width.
  function panelPinned() {
    return local(KEY_PANEL_PINNED) === '1';
  }

  // applyPanel sets the pin class fleet-theme.js set before the first paint,
  // and names the pin on its control. The stylesheet draws the region from
  // that class and the region's state: pinned, it stays beside the content
  // and says how to fill it; unpinned, it opens over the content only while
  // it shows a row.
  function applyPanel() {
    var isPinned = panelPinned();
    document.documentElement.classList.toggle('fleet-panel-pinned', isPinned);

    var panel = byId('fleet-side-panel');
    if (!panel) return;

    each('[data-fleet-panel-pin]', function (button) {
      var label = isPinned ? 'Unpin the side panel' : 'Pin the side panel';
      button.setAttribute('aria-pressed', isPinned ? 'true' : 'false');
      button.setAttribute('aria-label', label);
      button.setAttribute('title', label);
    }, panel);
  }

  // followPanel makes the page follow the side panel region. An eye control
  // and the panel's close control swap the region in alone (PanelLink in
  // component_action.templ), so the content region still names the address
  // it was drawn for: it takes the address the region was drawn for, so a
  // fragment the page fetches next names the row the panel shows, and the
  // table marks that row with the selected band. After a whole page or a
  // navigation both name one address and one row already, and nothing
  // changes.
  function followPanel() {
    var panel = byId('fleet-side-panel');
    var content = byId('fleet-content-body');
    if (!panel || !content) return;

    var address = panel.getAttribute('data-fleet-address');
    if (address) content.setAttribute('data-fleet-address', address);

    var row = panel.getAttribute('data-fleet-row') || '';
    each('[data-fleet-eye]', function (eye) {
      var opened = row !== '' && eye.getAttribute('data-fleet-eye') === row;
      if (opened) {
        eye.setAttribute('aria-current', 'page');
      } else {
        eye.removeAttribute('aria-current');
      }
      var line = eye.closest('.fleet-table-row');
      if (line) line.classList.toggle('fleet-table-row--opened', opened);
    }, content);
  }

  function togglePanelPin() {
    setLocal(KEY_PANEL_PINNED, panelPinned() ? '0' : '1');
    applyPanel();
  }

  // --- Regions --------------------------------------------------------------

  // dialogOpen says whether a modal dialog is open: the confirm dialog holds
  // the control it was opened from, and a refresh would replace it.
  function dialogOpen() {
    return document.querySelector('dialog[open]') !== null;
  }

  // choiceChanged says whether a select shows another choice than the one it
  // was drawn with. A single choice drawn with no selected option shows its
  // first, as the browser does.
  function choiceChanged(field) {
    var i;
    if (field.multiple) {
      for (i = 0; i < field.options.length; i++) {
        if (field.options[i].selected !== field.options[i].defaultSelected) return true;
      }
      return false;
    }
    var drawn = 0;
    for (i = 0; i < field.options.length; i++) {
      if (field.options[i].defaultSelected) drawn = i;
    }
    return field.options.length > 0 && field.selectedIndex !== drawn;
  }

  // dirty says whether a field holds what the operator chose rather than what
  // the page was drawn with: a ticked row, typed text, a changed choice. The
  // boxes of the Columns menu hold nothing a refresh would discard: the choice is
  // kept in the browser settings, and applyAllColumns applies it after each swap.
  function dirty(field) {
    if (field.hasAttribute('data-fleet-col-toggle')) return false;
    var type = (field.type || '').toLowerCase();
    if (type === 'checkbox' || type === 'radio') return field.checked !== field.defaultChecked;
    if (field.tagName === 'SELECT') return choiceChanged(field);
    if (type === 'hidden' || type === 'submit' || type === 'button') return false;
    return field.value !== field.defaultValue;
  }

  // CHOICE_TYPES are the inputs a click settles: focus on one holds nothing
  // the page does not show, and its value is judged by dirty.
  var CHOICE_TYPES = ['checkbox', 'radio', 'button', 'submit', 'reset', 'image', 'hidden'];

  // entering says whether node is a field the operator is typing or choosing
  // in, whose text a refresh would take from under them.
  function entering(node) {
    if (!typing(node)) return false;
    if (node.tagName !== 'INPUT') return true;
    return CHOICE_TYPES.indexOf((node.type || '').toLowerCase()) < 0;
  }

  // holdsState says whether a region element holds what the browser alone
  // knows: a field the operator is in, a field they changed, or a dialog
  // opened over the page, or an open menu, whose next choice the operator is
  // about to make. A refresh would discard it.
  function holdsState(element) {
    if (dialogOpen()) return true;
    if (element.querySelector('.fleet-menu-list:not([hidden])')) return true;
    var focused = document.activeElement;
    if (focused && focused !== element && element.contains(focused) && entering(focused)) return true;
    var fields = element.querySelectorAll('input, textarea, select');
    for (var i = 0; i < fields.length; i++) {
      if (dirty(fields[i])) return true;
    }
    return false;
  }

  // held lists the region elements whose refresh waits, and heldTasks says
  // whether the task panel's does. Each is refreshed once, when what held it
  // is gone, or when the operator applies it from the paused mark.
  var held = [];
  var heldTasks = false;

  // HELD is the attribute the root carries while a refresh waits. A browser
  // test waits for it, and the paused mark (#fleet-held, shell.templ
  // heldBanner) is shown while it is set, so a page that holds its refresh
  // never looks live while it is not.
  var HELD = 'data-fleet-held';

  function markHeld(on) {
    var banner = byId('fleet-held');
    if (on) {
      root.setAttribute(HELD, 'true');
      if (banner) banner.hidden = false;
      return;
    }
    root.removeAttribute(HELD);
    if (banner) banner.hidden = true;
  }

  function hold(element) {
    if (held.indexOf(element) < 0) held.push(element);
    markHeld(true);
  }

  // releaseHeld applies the refreshes that waited and whose element no longer
  // holds browser state. An element a navigation removed is dropped: the
  // page that replaced it is current.
  function releaseHeld() {
    var waiting = held;
    held = [];
    waiting.forEach(function (element) {
      if (!element.isConnected) return;
      if (holdsState(element)) {
        held.push(element);
        return;
      }
      refreshElement(element);
    });
    if (heldTasks && !dialogOpen()) {
      heldTasks = false;
      refreshTasks();
    }
    if (held.length === 0 && !heldTasks) markHeld(false);
  }

  // applyHeld is the paused mark's Apply now: the operator chose the live
  // page over what they were editing, so every waiting refresh is fetched,
  // whatever the element still holds. The task panel still waits for an
  // open dialog, whose confirmation would otherwise lose its control.
  function applyHeld() {
    var waiting = held;
    held = [];
    waiting.forEach(function (element) {
      if (element.isConnected) fetchElement(element);
    });
    if (heldTasks && !dialogOpen()) {
      heldTasks = false;
      refreshTasks();
    }
    if (!heldTasks) markHeld(false);
  }

  function releaseSoon() {
    if (held.length === 0 && !heldTasks) return;
    // The browser moves the focus after the event that left a field, and
    // closes a dialog after its close event is queued: read the page once it
    // settled.
    window.setTimeout(releaseHeld, 0);
  }

  // refreshElement fetches again the fragment one element of a region names,
  // into that element. An element that names a field sends its text as the
  // item, which is how the tree keeps its filter across a refresh. An element
  // that holds browser state waits, and is refreshed when it no longer does.
  function refreshElement(element) {
    var name = element.getAttribute('data-fleet-name');
    if (!name) return;

    if (holdsState(element)) {
      hold(element);
      return;
    }

    fetchElement(element);
  }

  // fetchElement loads the fragment element names into it, sending the text
  // of the field it names as the item.
  function fetchElement(element) {
    var name = element.getAttribute('data-fleet-name');
    if (!name) return;

    var item = '';
    var from = element.getAttribute('data-fleet-item-from');
    if (from) {
      var field = byId(from);
      if (field) item = field.value;
    }

    var url = fragmentURL(name, item);
    load(element === treeElement() ? withOpenRows(url) : url, element, 'innerHTML');
  }

  // refreshTasks fetches the task panel again. It answers itself whole, on
  // the tab it shows, and closed when it is closed.
  function refreshTasks() {
    var panel = byId('fleet-task-panel');
    if (!panel) return;

    // The confirm dialog may have been opened from a control of the panel:
    // the refresh waits until it closes.
    if (dialogOpen()) {
      heldTasks = true;
      markHeld(true);
      return;
    }

    var url = fragmentURL('tasks', '');
    if (!panel.hidden) {
      var active = panel.querySelector('.fleet-task-tab--active');
      url = (active && active.getAttribute('hx-get')) || fragmentURL('tasks', 'running');
    }

    load(url, panel, 'outerHTML');
  }

  function refreshRegion(region) {
    if (region === 'tasks') {
      refreshTasks();
      return;
    }
    if (region === 'notifications') {
      refreshNotifications();
      return;
    }
    each('[data-fleet-region="' + region + '"]', refreshElement);
  }

  var REGIONS = ['tree', 'content', 'tasks', 'header', 'notifications'];

  function refreshEverything() {
    REGIONS.forEach(refreshRegion);
  }

  var NOTIFICATIONS_SEEN_MAX = 512;
  var notificationsCursor = '';
  var notificationsBusy = false;
  var notificationsAgain = false;
  var seenToastIDs = {};
  var seenToastOrder = [];

  function rememberToastID(id) {
    if (!id || seenToastIDs[id]) return;
    if (seenToastOrder.length >= NOTIFICATIONS_SEEN_MAX) {
      var drop = seenToastOrder.shift();
      delete seenToastIDs[drop];
    }
    seenToastIDs[id] = true;
    seenToastOrder.push(id);
  }

  function applyNotificationsHTML(markup) {
    if (!window.DOMParser) return;
    var doc = new window.DOMParser().parseFromString(markup, 'text/html');
    var batch = doc.querySelector('.fleet-notifications-batch');
    if (!batch) return;

    var next = batch.getAttribute('data-fleet-cursor');
    if (next) notificationsCursor = next;

    var area = byId('fleet-toasts');
    if (!area) return;

    each('[data-fleet-toast]', function (toast) {
      var id = toast.getAttribute('data-fleet-toast-id') || '';
      if (id && (seenToastIDs[id] || area.querySelector('[data-fleet-toast-id="' + id + '"]'))) {
        return;
      }
      if (id) rememberToastID(id);
      area.appendChild(document.importNode(toast, true));
    }, batch);
  }

  function refreshNotifications() {
    if (!eventsURL()) return;
    if (notificationsBusy) {
      notificationsAgain = true;
      return;
    }
    notificationsBusy = true;
    var url = fragmentURL('notifications', notificationsCursor);
    window.fetch(url, { credentials: 'same-origin' }).then(function (resp) {
      if (!resp.ok) return '';
      return resp.text();
    }).then(function (markup) {
      if (markup) applyNotificationsHTML(markup);
    }).catch(function () {
      // Transient fetch error waits for next stream tick or reconnect.
    }).finally(function () {
      notificationsBusy = false;
      if (notificationsAgain) {
        notificationsAgain = false;
        refreshNotifications();
      }
    });
  }

  // --- Live events ----------------------------------------------------------

  var stream = null;
  var streamPath = null;
  var streamTimer = null;
  var streamAttempts = 0;
  var streamLost = false;

  function eventsURL() {
    return pageAttribute('data-fleet-events');
  }

  function showStale() {
    var banner = byId('fleet-stale');
    if (!banner || !banner.hidden) return;
    var time = byId('fleet-stale-time');
    if (time) {
      var now = new Date();
      time.textContent = now.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
      time.setAttribute('datetime', now.toISOString());
    }
    banner.hidden = false;
  }

  function hideStale() {
    var banner = byId('fleet-stale');
    if (banner) banner.hidden = true;
  }

  // STREAM_OPEN is the attribute the root carries while the page's stream is
  // open. The hub subscribes before it answers, so from then on every event
  // reaches this page: a browser test waits for it before it steps the
  // estate, rather than for a length of time.
  var STREAM_OPEN = 'data-fleet-stream';
  var REFRESHED = 'data-fleet-refreshed';
  var refreshCount = 0;

  function closeStream() {
    window.clearTimeout(streamTimer);
    streamTimer = null;
    document.documentElement.removeAttribute(STREAM_OPEN);
    if (stream) {
      stream.close();
      stream = null;
    }
  }

  // streamFailed shows the banner and tries again, each time after twice the
  // wait, up to BACKOFF_MAX, and RECONNECT_MAX times. After that the banner
  // stays until the operator asks.
  function streamFailed() {
    closeStream();
    streamLost = true;
    showStale();

    if (streamAttempts >= RECONNECT_MAX) return;
    var wait = Math.min(BACKOFF_MAX, BACKOFF_FIRST * Math.pow(2, streamAttempts));
    streamAttempts++;
    streamTimer = window.setTimeout(openStream, wait);
  }

  // openStream follows the page in hand. A page with no stream address follows
  // none: the not-found state, and every page of a hub with no event part.
  function openStream() {
    closeStream();
    streamPath = pageAttribute('data-fleet-path');

    var base = eventsURL();
    if (!base || !window.EventSource) return;

    stream = new window.EventSource(base + '?scope=' + encodeURIComponent(streamPath));

    stream.onopen = function () {
      streamAttempts = 0;
      document.documentElement.setAttribute(STREAM_OPEN, 'open');
      if (!streamLost) {
        if (notificationsCursor === '') refreshNotifications();
        return;
      }
      // The stream is back. What changed meanwhile is not known, so every
      // region is fetched again, once.
      refreshCount++;
      document.documentElement.setAttribute(REFRESHED, String(refreshCount));
      streamLost = false;
      hideStale();
      refreshEverything();
    };

    stream.addEventListener('stale', function (event) {
      String(event.data).split(',').forEach(function (region) {
        if (REGIONS.indexOf(region) >= 0) refreshRegion(region);
      });
    });

    stream.onerror = streamFailed;
  }

  function reconnect() {
    streamAttempts = 0;
    streamLost = true;
    openStream();
  }

  // --- Header search --------------------------------------------------------

  var searchTimer = null;
  var searchOpensFirst = false;

  function searchField() { return byId('fleet-search'); }
  function searchBox() { return byId('fleet-search-results'); }

  function setSearchOpen(open) {
    var box = searchBox();
    var field = searchField();
    if (box) box.hidden = !open;
    if (field) field.setAttribute('aria-expanded', open ? 'true' : 'false');
  }

  function runSearch() {
    var field = searchField();
    var box = searchBox();
    if (!field || !box) return;

    window.clearTimeout(searchTimer);
    searchTimer = null;

    var text = field.value.trim();
    if (text === '') {
      // Nothing is searched, so there is no answer for the enter key to open.
      searchOpensFirst = false;
      box.textContent = '';
      setSearchOpen(false);
      return;
    }

    var base = field.getAttribute('data-fleet-fragment') || '';
    var join = base.indexOf('?') >= 0 ? '&' : '?';
    load(base + join + 'item=' + encodeURIComponent(text), box, 'innerHTML');
    setSearchOpen(true);
  }

  function closeSearch(clear) {
    var field = searchField();
    var box = searchBox();
    window.clearTimeout(searchTimer);
    searchTimer = null;
    searchOpensFirst = false;
    if (clear && field) field.value = '';
    if (clear && box) box.textContent = '';
    setSearchOpen(false);
  }

  function searchLinks() {
    var links = [];
    each('#fleet-search-results .fleet-search-link', function (link) { links.push(link); });
    return links;
  }

  function onSearchKey(event) {
    var field = searchField();
    var links = searchLinks();
    var inField = event.target === field;
    var at = links.indexOf(event.target);
    if (!inField && at < 0) return;

    if (event.key === 'Escape') {
      closeSearch(true);
      if (field) field.focus();
      event.preventDefault();
      return;
    }

    if (event.key === 'ArrowDown') {
      if (links[at + 1]) links[at + 1].focus();
      event.preventDefault();
      return;
    }

    if (event.key === 'ArrowUp') {
      if (at > 0) links[at - 1].focus();
      if (at === 0 && field) field.focus();
      event.preventDefault();
      return;
    }

    // Enter in the field opens the first result. When the text changed since
    // the last answer, the search runs first and the answer is opened.
    if (event.key === 'Enter' && inField) {
      event.preventDefault();
      if (searchTimer !== null) {
        searchOpensFirst = true;
        runSearch();
        return;
      }
      if (links[0]) links[0].click();
    }
  }

  // --- After a swap ---------------------------------------------------------

  function syncTasksDot() {
    var dot = document.querySelector('.fleet-tasks-failed[data-fleet-tasks-failed-at]');
    if (!dot) return;
    var scope = dot.getAttribute('data-fleet-tasks-scope') || '';
    var failedAt = Date.parse(dot.getAttribute('data-fleet-tasks-failed-at') || '');
    if (!scope || isNaN(failedAt)) return;
    var seen = parseInt(local(KEY_TASKS_SEEN + scope) || '0', 10);
    dot.hidden = seen >= failedAt;
  }

  function recordTasksPanelOpened(control) {
    if (!control || control.getAttribute('data-fleet-toggle') !== 'fleet-task-panel') return;
    window.setTimeout(function () {
      var panel = byId('fleet-task-panel');
      if (!panel || panel.hidden) return;
      var dot = document.querySelector('.fleet-tasks-failed[data-fleet-tasks-scope]');
      var scope = dot ? (dot.getAttribute('data-fleet-tasks-scope') || '') : '';
      if (!scope) return;
      var failedAt = Date.parse(dot.getAttribute('data-fleet-tasks-failed-at') || '') || 0;
      setLocal(KEY_TASKS_SEEN + scope, String(Math.max(Date.now(), failedAt)));
      syncTasksDot();
    }, 0);
  }

  // afterSwap runs after htmx swapped anything: a navigation inside the
  // shell, a refreshed region, a branch of the tree.
  function afterSwap(event) {
    var content = byId('fleet-content-body');
    var title = content ? content.getAttribute('data-fleet-title') : null;
    if (title) document.title = title;

    applyTreeState();
    applyAllColumns();
    followPanel();
    applyPanel();
    syncTasksDot();

    // The enter key asked for the first result of the answer it started.
    // That answer is this swap of the results, whatever it holds: an answer
    // with no result consumes the request, so no later answer opens a result
    // the operator did not ask for. htmx dispatches the event on the element
    // it swapped into.
    if (event && event.target === searchBox()) {
      var opens = searchOpensFirst;
      searchOpensFirst = false;
      var links = searchLinks();
      if (opens && links[0]) links[0].click();
    }

    releaseSoon();

    // The page changed: the stream follows the new one, and the selected
    // row is brought into view.
    if (streamPath !== pageAttribute('data-fleet-path')) {
      streamAttempts = 0;
      openStream();
      scrollToSelected();
    }
  }

  // --- Listeners ------------------------------------------------------------

  function typing(target) {
    if (!target || !target.tagName) return false;
    var tag = target.tagName;
    return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable;
  }

  function onClick(event) {
    var target = event.target;
    if (!target || !target.closest) return;

    if (target.closest('[data-fleet-panel-pin]')) {
      togglePanelPin();
      return;
    }

    // A link of the search closes it, and a link of an overlaying sidebar
    // closes the sidebar: both got the operator where they wanted to go.
    if (target.closest('.fleet-search-link')) closeSearch(true);
    if (target.closest('.fleet-tree-link, .fleet-admin-link') && overlaying()) setCollapsed(true);
    if (!target.closest('.fleet-search')) closeSearch(false);

    var panelToggle = target.closest('[data-fleet-toggle="fleet-task-panel"]');
    if (panelToggle) recordTasksPanelOpened(panelToggle);

    var resetCol = target.closest('[data-fleet-col-reset]');
    if (resetCol) {
      onColumnReset(resetCol);
      return;
    }

    var moveCol = target.closest('[data-fleet-col-move]');
    if (moveCol) {
      onColumnMove(moveCol);
      return;
    }

    var control = target.closest('[data-fleet-action]');
    if (!control) return;

    switch (control.getAttribute('data-fleet-action')) {
      case 'theme-toggle':
        toggleTheme();
        break;
      case 'sidebar-toggle':
        toggleSidebar();
        break;
      case 'sidebar-pin':
        togglePin();
        break;
      case 'sidebar-tab':
        selectSidebarTab(control);
        break;
      case 'tree-toggle':
        toggleRow(treeItemOf(control));
        break;
      case 'tree-filter-clear':
        clearTreeFilter();
        break;
      case 'events-reconnect':
        reconnect();
        break;
      case 'held-apply':
        applyHeld();
        break;
      default:
        break;
    }
  }

  // --- Chosen table columns -------------------------------------------------

  function tableColumnDefaults(table) {
    var order = [];
    var locked = {};
    each('thead th[data-fleet-col]', function (th) {
      var col = th.getAttribute('data-fleet-col');
      if (!col) return;
      order.push(col);
      if (th.getAttribute('data-fleet-col-locked') === 'true') locked[col] = true;
    }, table);
    return { order: order, locked: locked };
  }

  function sanitizeColumnsState(raw, defaults, locked) {
    var order = [];
    var seen = {};
    if (raw && Array.isArray(raw.order)) {
      raw.order.forEach(function (col) {
        if (defaults.indexOf(col) >= 0 && !seen[col]) {
          seen[col] = true;
          order.push(col);
        }
      });
    }
    defaults.forEach(function (col) {
      if (!seen[col]) {
        seen[col] = true;
        order.push(col);
      }
    });

    var hidden = [];
    var hiddenSeen = {};
    if (raw && Array.isArray(raw.hidden)) {
      raw.hidden.forEach(function (col) {
        if (defaults.indexOf(col) >= 0 && !locked[col] && !hiddenSeen[col]) {
          hiddenSeen[col] = true;
          hidden.push(col);
        }
      });
    }
    return { order: order, hidden: hidden };
  }

  function loadColumnsState(key, defaults, locked) {
    var rawText = local(KEY_COLUMNS + key);
    if (!rawText) return { order: defaults.slice(), hidden: [] };
    try {
      return sanitizeColumnsState(JSON.parse(rawText), defaults, locked);
    } catch (_) {
      return { order: defaults.slice(), hidden: [] };
    }
  }

  function saveColumnsState(key, state) {
    setLocal(KEY_COLUMNS + key, JSON.stringify(state));
  }

  function reorderRowCells(row, order, hiddenSet) {
    var anchor = row.querySelector('.fleet-table-controls');
    order.forEach(function (col) {
      var cell = null;
      for (var node = row.firstElementChild; node; node = node.nextElementSibling) {
        if (node.getAttribute('data-fleet-col') === col) {
          cell = node;
          break;
        }
      }
      if (!cell) return;
      cell.hidden = hiddenSet[col] === true;
      row.insertBefore(cell, anchor || null);
    });
  }

  function applyTableColumns(table) {
    var key = table.getAttribute('data-fleet-columns');
    if (!key) return;
    var meta = tableColumnDefaults(table);
    var state = loadColumnsState(key, meta.order, meta.locked);
    var hiddenSet = {};
    state.hidden.forEach(function (col) { hiddenSet[col] = true; });

    each('thead tr, tbody tr:not(.fleet-table-empty)', function (row) {
      reorderRowCells(row, state.order, hiddenSet);
    }, table);

    var visible = 0;
    state.order.forEach(function (col) {
      if (!hiddenSet[col]) visible++;
    });
    if (table.querySelector('thead .fleet-table-check')) visible++;
    if (table.querySelector('thead .fleet-table-controls')) visible++;
    each('tbody tr.fleet-table-empty > td', function (cell) {
      cell.setAttribute('colspan', String(visible));
    }, table);

    each('[data-fleet-columns-menu="' + key + '"]', function (menu) {
      syncColumnsMenu(menu, state, hiddenSet);
    });
  }

  function syncColumnsMenu(menu, state, hiddenSet) {
    var list = menu.querySelector('.fleet-columns-list');
    if (!list) return;
    var divider = list.querySelector('.fleet-menu-divider');
    state.order.forEach(function (col, index) {
      var item = list.querySelector('[data-fleet-col-item="' + col + '"]');
      if (!item) return;
      list.insertBefore(item, divider || null);
      var box = item.querySelector('[data-fleet-col-toggle]');
      if (box) box.checked = hiddenSet[col] !== true;
      var up = item.querySelector('[data-fleet-col-move="up"]');
      if (up) up.disabled = index === 0;
      var down = item.querySelector('[data-fleet-col-move="down"]');
      if (down) down.disabled = index === state.order.length - 1;
    });
  }

  function applyAllColumns() {
    each('table[data-fleet-columns]', applyTableColumns);
  }

  function tableOfColumnsNode(node) {
    var menu = node.closest('[data-fleet-columns-menu]');
    if (!menu) return null;
    var key = menu.getAttribute('data-fleet-columns-menu');
    return key ? document.querySelector('table[data-fleet-columns="' + key + '"]') : null;
  }

  function onColumnToggle(checkbox) {
    var table = tableOfColumnsNode(checkbox);
    if (!table) return;
    var key = table.getAttribute('data-fleet-columns');
    var col = checkbox.getAttribute('data-fleet-col-toggle');
    var meta = tableColumnDefaults(table);
    if (meta.locked[col]) return;

    var state = loadColumnsState(key, meta.order, meta.locked);
    var hidden = state.hidden.filter(function (entry) { return entry !== col; });
    if (!checkbox.checked) hidden.push(col);
    state.hidden = hidden;
    saveColumnsState(key, state);
    applyTableColumns(table);
  }

  function onColumnMove(button) {
    var table = tableOfColumnsNode(button);
    if (!table) return;
    var key = table.getAttribute('data-fleet-columns');
    var col = button.getAttribute('data-fleet-col-target');
    var dir = button.getAttribute('data-fleet-col-move');
    var meta = tableColumnDefaults(table);
    var state = loadColumnsState(key, meta.order, meta.locked);

    var index = state.order.indexOf(col);
    var swap = dir === 'up' ? index - 1 : index + 1;
    if (index < 0 || swap < 0 || swap >= state.order.length) return;
    var moved = state.order[swap];
    state.order[swap] = col;
    state.order[index] = moved;

    saveColumnsState(key, state);
    applyTableColumns(table);
  }

  function onColumnReset(button) {
    var key = button.getAttribute('data-fleet-col-reset');
    var table = key ? document.querySelector('table[data-fleet-columns="' + key + '"]') : null;
    if (!table) return;
    var meta = tableColumnDefaults(table);
    saveColumnsState(key, { order: meta.order.slice(), hidden: [] });
    applyTableColumns(table);
  }

  function onKey(event) {
    if (event.target && event.target.closest) {
      if (event.target.closest('#fleet-tree')) onTreeKey(event);
      if (event.target.closest('.fleet-search')) onSearchKey(event);
    }

    if (event.target && event.target.id === 'fleet-tree-filter' && event.key === 'Escape') {
      clearTreeFilter();
      event.preventDefault();
      return;
    }

    // The slash focuses the tree filter, unless the operator is typing.
    if (event.key === '/' && !event.ctrlKey && !event.metaKey && !event.altKey && !typing(event.target)) {
      var field = byId('fleet-tree-filter');
      if (!field) return;
      var estate = byId('fleet-tab-estate');
      if (estate) selectSidebarTab(estate);
      setCollapsed(false);
      field.focus();
      event.preventDefault();
    }
  }

  function onInput(event) {
    if (event.target.id === 'fleet-tree-filter') onTreeFilterInput();
    if (event.target.id === 'fleet-search') {
      window.clearTimeout(searchTimer);
      searchTimer = window.setTimeout(runSearch, SEARCH_DELAY);
    }
  }

  function onChange(event) {
    if (event.target.matches && event.target.matches('[data-fleet-col-toggle]')) {
      onColumnToggle(event.target);
      return;
    }
    if (event.target.getAttribute && event.target.getAttribute('data-fleet-action') === 'tree-view') {
      onTreeViewChange(event.target);
    }
  }

  function start() {
    initTreeView();
    initSidebar();
    initSidebarHandle();
    applyTreeState();
    applyAllColumns();
    applyPanel();
    syncTasksDot();
    scrollToSelected();
    openStream();

    document.addEventListener('click', onClick);
    document.addEventListener('keydown', onKey);
    document.addEventListener('input', onInput);
    document.addEventListener('change', onChange);
    document.addEventListener('htmx:before:swap', keepRows);
    document.addEventListener('htmx:after:swap', afterSwap);
    window.addEventListener('popstate', function () { window.setTimeout(afterSwap, 0); });
    window.addEventListener('pagehide', closeStream);
    // A page the browser restores from its back-forward cache runs no script
    // again, and pagehide closed its stream: it opens it again, and fetches
    // every region once, as after any lost stream.
    window.addEventListener('pageshow', function (event) {
      if (event.persisted) reconnect();
    });
    document.addEventListener('focusout', releaseSoon);
    // Escape closes an open menu (fleet-components.js onKeydown).
    document.addEventListener('keydown', releaseSoon);
    document.addEventListener('change', releaseSoon);
    // The selection buttons tick and untick rows with no change event.
    document.addEventListener('click', releaseSoon);
    document.addEventListener('reset', releaseSoon, true);
    // A completed bulk action unticks its rows with no change event
    // (fleet-components.js clearDoneSelection).
    document.addEventListener('htmx:after:request', releaseSoon);
    document.addEventListener('close', releaseSoon, true);
  }

  // The script is deferred, so the document is parsed when it runs.
  start();
})();
