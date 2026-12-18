// Design: docs/architecture/chaos-web-dashboard.md — web dashboard UI
// Related: viz_panels.go — multi-panel viz layout and panel content handlers

package web

import (
	"fmt"
	"html"
	"io"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/chaos/peer"
)

// CSS class constants for pin state.
const (
	cssPinDefault = "pin"
	cssPinPinned  = "pin pinned"
)

// Out-of-band marker for a panel fragment. The dashboard opens ONE stream, on
// the layout div, and htmx 4 swaps an unnamed message into the element that
// opened it. A panel arriving over that stream must therefore name its own
// target, which it does by carrying its id and this attribute; htmx removes the
// attribute before the element lands, so the DOM never holds it. A panel
// rendered in place is the page's own element and carries nothing.
const (
	streamPanel = ` hx-swap-oob="outerHTML"`
	pagePanel   = ""
)

// Marker for a poll the Freeze control stops. htmx 2 read a condition inside
// the trigger (`every 500ms [!window._frozen]`); htmx 4 has no trigger filter,
// parses the interval and ignores the rest, so that spelling polls forever and
// Freeze changes nothing. Measured against 4.0.0-beta6 in a browser: 15 polls
// in 3 seconds with the box ticked. A marked element is stopped instead by the
// listener in writeLayout, which cancels `htmx:before:request` when the request
// comes from the poll. Only the panels that carried the htmx 2 condition carry
// this: the sidebar, the peer grid and the stream were never frozen.
const freezePoll = ` data-freeze-poll="true"`

// escapeHTML escapes HTML special characters for safe interpolation into templates.
var escapeHTML = html.EscapeString

// htmlWriter wraps an io.Writer and captures the first write error.
// Subsequent writes after an error are no-ops. This avoids per-call error
// checks when rendering HTML fragments to an http.ResponseWriter where
// write failures (client disconnect) are unrecoverable.
type htmlWriter struct {
	w   io.Writer
	err error
}

func (h *htmlWriter) write(s string) {
	if h.err == nil {
		_, h.err = io.WriteString(h.w, s)
	}
}

func (h *htmlWriter) writef(format string, args ...any) {
	if h.err == nil {
		_, h.err = fmt.Fprintf(h.w, format, args...) //nolint:errcheck // output
	}
}

// writeLayout renders the full HTML page for the dashboard.
//
// The page ends with two error regions and the listeners that fill them, and
// the two say different things. #conn-error means the dashboard has lost the
// server: it is raised by a request that got NO answer and by a dropped stream,
// and it is cleared by the next answer of either kind. #action-error carries
// what a request the server REFUSED said, which errorfragment (internal/core/
// errorfragment) has already turned into markup.
//
// The refusal is retargeted here, and it must be. htmx 4 swaps a 4xx like any
// other answer, into the target the control named, and both outcomes were
// measured in a browser on 2026-08-15, with the Add control on outerHTML. The
// Add control targets #peer-tbody whole, so a refusal took the place of the
// peer table's body and left the table with its header alone. With the table
// off screen that target resolves to nothing, htmx falls back to the element
// that issued the request, and the refusal replaces the Add control itself.
// Retargeting leaves both alone.
//
// htmx:error is htmx 4's one error event, and htmx 2's sendError is gone. It fires
// for a failed fetch, a timeout and a swap that threw, so "the dashboard lost
// the server" is the case where the ctx carries no response at all.
//
// The refusal clears itself after 10 seconds, twice the dwell of a toast: it
// answers an action the operator took, and a live dashboard that keeps a stale
// refusal on screen is telling them about a request they have forgotten.
//
// The last listener is the Freeze control. htmx 4 has no trigger filter, so a
// poll is stopped by canceling its request: htmx:before:request is cancelable
// and returns before the fetch. A poll reports itself as ctx.sourceEvent.type
// "every", and freezePoll marks the panels Freeze owns.
func writeLayout(w io.Writer, d *Dashboard) {
	h := &htmlWriter{w: w}
	s := d.state
	now := s.clock.Now()

	h.write(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Le Chaos</title>
<link rel="stylesheet" href="/assets/style.css">
`)

	// The dashboard loads the assets its own markup needs.
	// internal/le/web/assets/webassets.go derives the set from every htmx attribute
	// this package renders, and page_assets.go is what it writes.
	for _, src := range pageAssets(pgWriteLayout) {
		h.writef("<script src=%q></script>\n", src)
	}

	h.write(`<script>
// Track which peer detail is currently shown (-1 = none).
var _shownPeer=-1;
// Toggle peer detail: if already shown, close it; otherwise let htmx load it.
function togglePeer(idx){
  if(_shownPeer===idx){
    document.getElementById('peer-detail').outerHTML='<div id="peer-detail"></div>';
    _shownPeer=-1;
    return false;
  }
  _shownPeer=idx;
  return true;
}
// [+] cell in grid: re-add an excluded peer by removing -N from search.
function gridAddPeer(){
  var grid=document.getElementById('peer-grid');
  if(!grid)return;
  var ex=grid.querySelector('.gp-input');
  if(ex){ex.focus();return}
  var cell=grid.querySelector('.peer-cell-add');
  if(!cell)return;
  var inp=document.createElement('input');
  inp.type='number';inp.min='0';inp.className='gp-input';
  inp.placeholder='#';
  inp.onkeydown=function(e){
    if(e.key==='Enter'&&this.value!==''){
      gridRestorePeer(parseInt(this.value));
      this.remove();
    } else if(e.key==='Escape'){this.remove()}
  };
  inp.onblur=function(){var self=this;setTimeout(function(){self.remove()},150)};
  cell.after(inp);
  inp.focus();
}
// [-] on a cell: add -N to search bar and refresh grid.
function gridRemovePeer(idx){
  var s=document.querySelector('[name="search"]');
  if(!s)return;
  var v=s.value.trim();
  if(v==='')v='-'+idx;
  else v+=(',-'+idx);
  s.value=v;
  htmx.trigger(s,'keyup');
}
// [+] re-add: remove -N from search bar and refresh grid.
function gridRestorePeer(idx){
  var s=document.querySelector('[name="search"]');
  if(!s)return;
  var parts=s.value.split(',').map(function(t){return t.trim()}).filter(function(t){return t!=='-'+idx});
  s.value=parts.join(',');
  htmx.trigger(s,'keyup');
}
// Trigger peer picker (sidebar).
function tpAddVal(n){
  var c=document.getElementById('trigger-peers');
  if(!c)return;
  if(c.querySelector('[data-peer="'+n+'"]'))return;
  var b=document.createElement('span');
  b.className='trigger-peer-badge';b.setAttribute('data-peer',n);
  var x=document.createElement('span');
  x.className='tp-remove';x.textContent='\u2212';
  x.onclick=function(){b.remove();tpSync()};
  b.appendChild(x);
  b.appendChild(document.createTextNode(' '+n));
  c.insertBefore(b,c.querySelector('.tp-add'));
  tpSync();
}
function tpSync(){
  var bs=document.querySelectorAll('#trigger-peers [data-peer]');
  var v=[];bs.forEach(function(b){v.push(b.getAttribute('data-peer'))});
  var el=document.getElementById('trigger-peers-value');
  if(el)el.value=v.join(',');
  var h=document.getElementById('tp-hint');
  if(h){h.style.display=v.length?'none':''}
}
</script>
</head>
<body>
<div class="layout" hx-sse:connect="/events">

<div class="header">
  <h1><img class="ze-logo" src="/assets/ze.svg" alt="Ze" width="24" height="24"> Le Chaos</h1>
  <span class="run-info">peers: ` + itoa(s.PeerCount) + ` | uptime: `)
	writeUptime(w, s.StartTime, now, pagePanel)
	h.write(`</span>
</div>`)

	// Control strip (between header and content).
	if s.Control.Status != "" {
		writeControlStrip(w, &s.Control)
	}
	h.write(`
<div class="content">
<div class="sidebar">
  <div class="card">
    <h3>Stats</h3>
    <div id="stats" hx-swap="outerMorph" hx-get="/sidebar/stats" hx-trigger="every 500ms">`)

	// Donut chart showing peer status distribution.
	counts := s.statusCounts()
	writeDonut(w, counts, s.PeerCount)
	writeDonutLegend(w, counts)
	writeDonutEnd(w)

	h.write(`
      <div class="stat-grid">
        <span></span><span class="stat-grid-header">Out</span><span class="stat-grid-header">In</span>
        <span class="stat-label">Msgs</span><span class="stat-value">` + itoa(s.TotalAnnounced) + `</span><span class="stat-value">` + itoa(s.TotalReceived) + `</span>
        <span class="stat-label">Bytes</span><span class="stat-value">` + formatBytes(s.TotalBytesSent) + `</span><span class="stat-value">` + formatBytes(s.TotalBytesRecv) + `</span>
        <span class="stat-label">Rate</span><span class="stat-value">` + FormatBitRate(s.AggregateThroughput(true)) + `</span><span class="stat-value">` + FormatBitRate(s.AggregateThroughput(false)) + `</span>
        <span class="stat-label">Wdraw</span><span class="stat-value">` + itoa(s.TotalWithdrawn) + `</span><span class="stat-value">` + itoa(s.TotalWdrawSent) + `</span>
      </div>
      <span class="stat"><span class="stat-label">Churn </span><span class="stat-value">` + itoa(s.TotalRouteActions) + `</span></span>
      <span class="stat"><span class="stat-label">Chaos </span><span class="stat-value">` + itoa(s.TotalChaos) + `</span></span>
      <span class="stat"><span class="stat-label">Reconn </span><span class="stat-value">` + itoa(s.TotalReconnects) + `</span></span>` +
		syncStat(s.EORCount, s.PeerCount, s.SyncDuration) + `
    </div>
  </div>

`)

	// Trigger sidebar (only when control channel is configured).
	if s.Control.Status != "" {
		writeControlSidebar(w, &s.Control)
	}

	// Route dynamics control panel (only when route control is configured).
	if s.Control.RouteStatus != "" {
		writeRouteControlPanel(w, &s.Control)
	}

	// Property badges.
	if len(s.Properties) > 0 {
		h.write(`
  <div class="card">
    <h3>Properties</h3>`)
		writePropertyBadges(w, s.Properties)
		h.write(`
  </div>`)
	}

	h.write(`
  <div class="card">
    <h3>Recent Events</h3>
    <div id="events" class="event-list" hx-swap="outerMorph" hx-get="/sidebar/events" hx-trigger="every 500ms">`)

	writeRecentEvents(w, s, now)

	h.write(`
    </div>
  </div>
</div>

<div class="main">
  <div id="toast-container" class="toast-container"></div>
  <div class="filters">`)
	writeTrackPeerControl(h, s)
	h.write(`<span class="strip-sep"></span>
    <input type="text" name="search" placeholder="Search peers..." autocomplete="off"
           hx-get="/peers/grid" hx-target="#peer-display" hx-swap="innerHTML"
           hx-trigger="keyup changed delay:200ms" hx-include="[name='status']">
    <label>Status:</label>
    <select hx-get="/peers/grid" hx-target="#peer-display" hx-swap="innerHTML" name="status"
            hx-include="[name='search']">
      <option value="" selected>All</option>
      <option value="fault">With Fault</option>
      <option value="up">Up</option>
      <option value="syncing">Syncing</option>
      <option value="down">Down</option>
      <option value="reconnecting">Reconnecting</option>
      <option value="idle">Idle</option>
    </select>`)
	writeActiveSetInfo(h, s)
	h.write(`
    <span class="view-toggle">
      <button class="view-btn" hx-get="/peers/table" hx-target="#peer-display" hx-swap="innerHTML"
              hx-include="[name='search'],[name='status']"
              onclick="document.querySelectorAll('.view-btn').forEach(b=>b.classList.remove('active'));this.classList.add('active')"
              title="Show peers as a detailed table (active set only)">Table</button>
      <button class="view-btn active" hx-get="/peers/grid" hx-target="#peer-display" hx-swap="innerHTML"
              onclick="document.querySelectorAll('.view-btn').forEach(b=>b.classList.remove('active'));this.classList.add('active')"
              title="Show all peers as a compact color-coded grid">Grid</button>
    </span>
  </div>

  <div id="peer-display">`)
	writePeerGrid(w, s)
	h.write(`
  </div>

  <div id="peer-detail"></div>

  <div class="tab-bar">
    <span class="tab-group-label">Peer</span>
    <button class="active" hx-get="/viz/families" hx-target="#viz-content" hx-swap="innerHTML" hx-trigger="load, click"
            onclick="document.querySelectorAll('.tab-bar button').forEach(b=>b.classList.remove('active'));this.classList.add('active')"
            title="Per-family sent/received route counts for all peers">Families</button>
    <button hx-get="/viz/convergence" hx-target="#viz-content" hx-swap="innerHTML"
            onclick="document.querySelectorAll('.tab-bar button').forEach(b=>b.classList.remove('active'));this.classList.add('active')"
            title="Route propagation latency distribution">Convergence</button>
    <button hx-get="/viz/route-matrix" hx-target="#viz-content" hx-swap="innerHTML"
            onclick="document.querySelectorAll('.tab-bar button').forEach(b=>b.classList.remove('active'));this.classList.add('active')"
            title="Heatmap of route announce/withdraw flow between peers">Route Matrix</button>
    <button hx-get="/viz/peer-timeline" hx-target="#viz-content" hx-swap="innerHTML"
            onclick="document.querySelectorAll('.tab-bar button').forEach(b=>b.classList.remove('active'));this.classList.add('active')"
            title="Peer session state changes over time">Timeline</button>
    <button hx-get="/viz/events" hx-target="#viz-content" hx-swap="innerHTML"
            onclick="document.querySelectorAll('.tab-bar button').forEach(b=>b.classList.remove('active'));this.classList.add('active')"
            title="Live feed of all BGP session and routing events">Events</button>
    <button hx-get="/viz/all-peers" hx-target="#viz-content" hx-swap="innerHTML"
            onclick="document.querySelectorAll('.tab-bar button').forEach(b=>b.classList.remove('active'));this.classList.add('active')"
            title="Complete list of all peers (not just the active set)">All Peers</button>
    <span class="tab-separator"></span>
    <span class="tab-group-label">Chaos</span>
    <button hx-get="/viz/chaos-timeline" hx-target="#viz-content" hx-swap="innerHTML"
            onclick="document.querySelectorAll('.tab-bar button').forEach(b=>b.classList.remove('active'));this.classList.add('active')"
            title="Visual timeline of chaos actions over time">Timeline</button>
    <button hx-get="/viz/chaos-events" hx-target="#viz-content" hx-swap="innerHTML"
            onclick="document.querySelectorAll('.tab-bar button').forEach(b=>b.classList.remove('active'));this.classList.add('active')"
            title="Table of chaos actions injected during the run">Events</button>
    <span class="tab-separator"></span>
    <button hx-get="/viz/panels" hx-target="#viz-content" hx-swap="innerHTML"
            onclick="document.querySelectorAll('.tab-bar button').forEach(b=>b.classList.remove('active'));this.classList.add('active')"
            title="Show multiple visualizations simultaneously in a 2×2 grid">Panels</button>
    <label class="freeze-toggle" title="Pause all live updates (for screenshots or copy/paste)">
      <input type="checkbox" id="freeze-updates" onchange="window._frozen=this.checked"> Freeze
    </label>
  </div>
  <div id="viz-content"></div>
</div>

</div>
</div>
<div id="conn-error" style="display:none;position:fixed;bottom:0;left:0;right:0;padding:8px 16px;background:#b91c1c;color:#fff;text-align:center;font-size:14px;z-index:999">
  Server disconnected
</div>
<div id="action-error" class="action-error"></div>
<script>
(function(){var conn=function(){return document.getElementById('conn-error').style},action=function(){return document.getElementById('action-error')},clear=null;
document.body.addEventListener('htmx:error',function(e){var c=e.detail&&e.detail.ctx;if(!c||!c.response)conn().display='block'});
document.body.addEventListener('htmx:response:error',function(e){var c=e.detail&&e.detail.ctx;if(!c)return;c.target='#action-error';c.swap='innerHTML';clearTimeout(clear);clear=setTimeout(function(){action().innerHTML=''},10000)});
document.body.addEventListener('htmx:sse:error',function(){conn().display='block'});
document.body.addEventListener('htmx:after:request',function(e){var c=e.detail&&e.detail.ctx;if(c&&c.response&&c.response.status<400)conn().display='none'});
document.body.addEventListener('htmx:sse:after:connection',function(){conn().display='none'});})();
document.body.addEventListener('htmx:before:request',function(e){var c=e.detail&&e.detail.ctx;if(!window._frozen||!c)return;if(c.sourceEvent&&c.sourceEvent.type==='every'&&c.sourceElement&&c.sourceElement.hasAttribute('data-freeze-poll'))e.preventDefault()});
</script>
</body>
</html>`)
}

// writeUptime keeps the initial label and polled/streamed replacements on the
// caller's producer-clock sample. Poll responses replace it out of band too.
func writeUptime(w io.Writer, start, now time.Time, oob string) {
	h := &htmlWriter{w: w}
	elapsed := now.Sub(start)
	h.writef(`<span id="uptime" data-start="%d"%s>%s</span>`,
		int(elapsed.Seconds()), oob, FormatDuration(elapsed))
}

// writeTrackPeerControl renders the "Track" input to promote a peer into the table.
func writeTrackPeerControl(h *htmlWriter, s *DashboardState) {
	h.writef(`<label class="stat-label" for="promote-id">Track </label>`+
		`<input type="number" id="promote-id" name="id" min="0" max="%d" placeholder="peer #" class="control-input"`+
		` title="Add a peer to the table by number — tracked peers appear in Table view" onkeydown="if(event.key==='Enter'){event.preventDefault();this.nextElementSibling.click()}">`+
		`<span class="badge" hx-post="/peers/promote" hx-target="#peer-tbody" hx-swap="outerMorph"`+
		` hx-include="#promote-id" title="Start tracking this peer in the table">Add</span>`, s.PeerCount-1)
}

// writeActiveSetInfo renders the active set stats and max-visible control.
func writeActiveSetInfo(h *htmlWriter, s *DashboardState) {
	h.write(`<span class="strip-sep"></span>`)
	h.writef(
		`<div id="active-set-info" hx-get="/sidebar/active-set" hx-trigger="every 500ms" hx-swap="outerMorph">`+
			`<span class="stat" title="Number of peers currently tracked in the table vs maximum allowed"><span class="stat-label">Visible </span><span class="stat-value">%d/%d</span></span>`+
			`<span class="stat" title="Adaptive time-to-live: inactive peers are removed from the table after this duration"><span class="stat-label">TTL </span><span class="stat-value">%s</span></span>`+
			`</div>`, s.Active.Len(), s.Active.MaxVisible, FormatDuration(s.Active.AdaptiveTTL()))
	h.writef(`<label class="stat-label" for="max-visible-input">Max </label>`+
		`<input type="number" id="max-visible-input" name="n" min="1" max="%d" value="%d" class="control-input"`+
		` title="Maximum number of peers tracked in the table">`+
		`<span class="badge" hx-post="/active-set/max-visible" hx-target="#active-set-info" hx-swap="outerHTML"`+
		` hx-include="#max-visible-input" title="Update max visible">Set</span>`, s.PeerCount, s.Active.MaxVisible)
}

// writePeerRows renders table rows for the given peer indices.
func writePeerRows(w io.Writer, state *DashboardState, indices []int) {
	h := &htmlWriter{w: w}
	for _, idx := range indices {
		ps := state.Peers[idx]
		if ps == nil {
			continue
		}
		pinned := state.Active.isPinned(idx)
		pinClass := cssPinDefault
		if pinned {
			pinClass = cssPinPinned
		}
		h.writef(`<tr id="peer-%d" hx-get="/peer/%d" hx-target="#peer-detail" hx-swap="outerHTML">`, idx, idx)
		h.writef(`<td><span class="%s" hx-post="/peers/%d/pin" hx-swap="none" hx-trigger="click" onclick="event.stopPropagation()"></span></td>`, pinClass, idx)
		h.writef(`<td>%d</td>`, idx)
		h.writef(`<td><span class="dot %s"></span> %s</td>`, ps.Status.CSSClass(), ps.Status.String())
		h.writef(`<td>%d</td>`, ps.RoutesSent)
		h.writef(`<td>%d</td>`, ps.RoutesRecv)
		h.writef(`<td>%s</td>`, formatBytes(ps.BytesSent))
		h.writef(`<td>%s</td>`, formatBytes(ps.BytesRecv))
		h.writef(`<td>%s</td>`, FormatBitRate(ps.throughputOut))
		h.writef(`<td>%s</td>`, FormatBitRate(ps.throughputIn))
		h.writef(`<td>%d</td>`, ps.ChaosCount)
		h.write(`</tr>`)
	}
}

// writePeerTable renders the full peer table container with thead and tbody.
// Used by the table toggle to restore the table view from grid mode.
func writePeerTable(w io.Writer, state *DashboardState, indices []int) {
	h := &htmlWriter{w: w}
	h.write(`<div class="peer-table-container">
    <table class="peer-table">
      <thead>
        <tr>
          <th style="width:30px" title="Pin a peer to keep it visible in the table"></th>
          <th hx-get="/peers" hx-target="#peer-tbody" hx-swap="outerHTML"
              hx-vals='{"sort":"id","dir":"asc"}' hx-include="[name='search'],[name='status']" title="Peer index">ID</th>
          <th hx-get="/peers" hx-target="#peer-tbody" hx-swap="outerHTML"
              hx-vals='{"sort":"status","dir":"asc"}' hx-include="[name='search'],[name='status']" title="BGP session state">Status</th>
          <th hx-get="/peers" hx-target="#peer-tbody" hx-swap="outerHTML"
              hx-vals='{"sort":"sent","dir":"desc"}' hx-include="[name='search'],[name='status']" title="BGP messages (routes) sent to Ze">Msgs&#x2192;</th>
          <th hx-get="/peers" hx-target="#peer-tbody" hx-swap="outerHTML"
              hx-vals='{"sort":"received","dir":"desc"}' hx-include="[name='search'],[name='status']" title="BGP messages (routes) received from Ze">Msgs&#x2190;</th>
          <th hx-get="/peers" hx-target="#peer-tbody" hx-swap="outerHTML"
              hx-vals='{"sort":"bytes-out","dir":"desc"}' hx-include="[name='search'],[name='status']" title="Total bytes sent to Ze">Bytes&#x2192;</th>
          <th hx-get="/peers" hx-target="#peer-tbody" hx-swap="outerHTML"
              hx-vals='{"sort":"bytes-in","dir":"desc"}' hx-include="[name='search'],[name='status']" title="Total bytes received from Ze">Bytes&#x2190;</th>
          <th hx-get="/peers" hx-target="#peer-tbody" hx-swap="outerHTML"
              hx-vals='{"sort":"rate-out","dir":"desc"}' hx-include="[name='search'],[name='status']" title="Current send bit rate to Ze">Rate&#x2192;</th>
          <th hx-get="/peers" hx-target="#peer-tbody" hx-swap="outerHTML"
              hx-vals='{"sort":"rate-in","dir":"desc"}' hx-include="[name='search'],[name='status']" title="Current receive bit rate from Ze">Rate&#x2190;</th>
          <th hx-get="/peers" hx-target="#peer-tbody" hx-swap="outerHTML"
              hx-vals='{"sort":"chaos","dir":"desc"}' hx-include="[name='search'],[name='status']" title="Chaos events targeting this peer">Chaos</th>
        </tr>
      </thead>
      <tbody id="peer-tbody">`)
	writePeerRows(w, state, indices)
	h.write(`
      </tbody>
    </table>
  </div>`)
}

// writePeerGrid renders a compact grid of all peers as colored cells.
// Each cell is ~28x28px, colored by status, with a tooltip and click target.
// The grid container has HTMX polling to auto-refresh.
func writePeerGrid(w io.Writer, state *DashboardState) {
	writePeerGridFiltered(w, state, "", "")
}

// writePeerGridFiltered renders the peer grid with optional status and search filters.
// When statusFilter is empty, all statuses are shown.
// When search is empty, all peers are shown.
// The "fault" status filter matches down, reconnecting, and idle peers.
func writePeerGridFiltered(w io.Writer, state *DashboardState, statusFilter, search string) {
	h := &htmlWriter{w: w}
	h.write(`<div id="peer-grid" class="peer-grid" hx-get="/peers/grid" hx-trigger="every 2s" hx-swap="outerMorph" hx-include="[name='search'],[name='status']">`)
	// [+] cell: always first, always visible, opens input for adding a peer by number.
	h.write(`<div class="peer-cell peer-cell-add" onclick="gridAddPeer()" title="Add peer by number"><span class="pc-id">+</span></div>`)
	for idx := range state.PeerCount {
		ps := state.Peers[idx]
		if ps == nil {
			continue
		}
		if statusFilter == "fault" {
			if ps.Status == PeerUp || ps.Status == PeerSyncing {
				continue
			}
		} else if statusFilter != "" && ps.Status.String() != statusFilter {
			continue
		}
		if search != "" && !peerMatchesSearch(ps, search) {
			continue
		}
		pulseClass := ""
		if ps.ChaosActive {
			pulseClass = " pulse"
		}
		// Compute sent percentage from per-family targets.
		sentTarget := 0
		for _, t := range ps.FamilySentTarget {
			sentTarget += t
		}
		sentPct := pctOf(ps.RoutesSent, sentTarget)
		// Compute received percentage: expected = sum of all other peers' targets.
		recvTarget := state.TotalAnnounced - ps.RoutesSent
		recvPct := pctOf(ps.RoutesRecv, recvTarget)

		// onclick togglePeer: if this peer's detail is already shown, close it.
		// Otherwise let htmx fetch the detail.
		// [-] button in top-right corner excludes this peer from the grid via search bar.
		h.writef(`<div id="peer-cell-%d" class="peer-cell %s%s" title="Peer %d: %s | Sent: %d/%d Recv: %d/%d | %s | Chaos: %d" hx-get="/peer/%d" hx-target="#peer-detail" hx-swap="outerHTML" onclick="return togglePeer(%d)">`+
			`<span class="pc-remove" onclick="event.stopPropagation();gridRemovePeer(%d)" title="Hide peer %d">&minus;</span>`+
			`<span class="pc-id">%d</span>`+
			`<span class="pc-row"><span class="pc-label">S</span><span class="pc-pct">%s</span></span>`+
			`<span class="pc-row"><span class="pc-label">R</span><span class="pc-pct">%s</span></span>`+
			`</div>`,
			idx, ps.Status.CSSClass(), pulseClass, idx, ps.Status.String(),
			ps.RoutesSent, sentTarget, ps.RoutesRecv, recvTarget,
			FormatBitRate(ps.throughputOut), ps.ChaosCount, idx,
			idx, idx, idx, idx, sentPct, recvPct)
	}
	h.write(`</div>`)
}

// toastForEvent returns a ToastEntry for toast-worthy events, or false for non-toast events.
func toastForEvent(ev peer.Event) (toastEntry, bool) {
	// Only noteworthy lifecycle and chaos events produce optional toasts.
	//exhaustive:ignore
	switch ev.Type {
	case peer.EventDisconnected:
		return toastEntry{PeerIndex: ev.PeerIndex, Label: eventLabelDisconnected, CSSClass: "toast-error", Time: ev.Time}, true
	case peer.EventReconnecting:
		return toastEntry{PeerIndex: ev.PeerIndex, Label: eventLabelReconnecting, CSSClass: "toast-warn", Time: ev.Time}, true
	case peer.EventError:
		detail := ""
		if ev.Err != nil {
			detail = ev.Err.Error()
		}
		return toastEntry{PeerIndex: ev.PeerIndex, Label: eventLabelError, Detail: detail, CSSClass: "toast-error", Time: ev.Time}, true
	case peer.EventChaosExecuted:
		return toastEntry{PeerIndex: ev.PeerIndex, Label: sortChaos, Detail: ev.ChaosAction, CSSClass: "toast-warn", Time: ev.Time}, true
	default:
		return toastEntry{}, false
	}
}

// renderToast returns the stream fragment for a single toast notification.
//
// The toast travels inside a wrapper because an out-of-band swap that is not
// outerHTML DISCARDS the element it is written on and keeps its children. The
// wrapper is therefore what carries hx-swap-oob, and the toast div itself
// reaches #toast-container with its class, its handlers and its animation.
func renderToast(t toastEntry) string {
	detail := ""
	if t.Detail != "" {
		detail = ` — ` + escapeHTML(t.Detail)
	}
	return `<div hx-swap-oob="beforeend:#toast-container">` +
		`<div class="toast ` + t.CSSClass + `" onclick="this.remove()" onanimationend="if(event.animationName==='toast-out')this.remove()">` +
		`<span class="toast-label">p` + itoa(t.PeerIndex) + ` ` + t.Label + detail + `</span>` +
		`<span class="toast-close">&times;</span>` +
		`</div></div>`
}

// donutStatusOrder defines the rendering order and colors for donut segments.
// Each entry maps a PeerStatus to its CSS color variable.
var donutStatusOrder = []struct {
	Status PeerStatus
	Color  string
	Label  string
}{
	{PeerUp, "var(--green)", "Up"},
	{PeerDown, "var(--red)", "Down"},
	{PeerReconnecting, "var(--yellow)", "Reconn"},
	{PeerSyncing, "var(--accent)", "Syncing"},
	{PeerIdle, "var(--text-muted)", "Idle"},
}

// writeDonut renders an SVG donut ring chart showing peer status distribution.
// counts is indexed by PeerStatus. total is the total peer count.
func writeDonut(w io.Writer, counts [5]int, total int) {
	h := &htmlWriter{w: w}

	// SVG parameters: viewBox 0 0 120 120, circle at center (60,60), radius 50.
	// Circumference = 2 * pi * 50 ≈ 314.159.
	const (
		cx     = 60
		cy     = 60
		radius = 50
		circ   = 314.159
	)

	h.write(`<div class="donut-container"><svg class="donut" viewBox="0 0 120 120">`)

	// Background ring (dim border color).
	h.writef(`<circle cx="%d" cy="%d" r="%d" fill="none" stroke="var(--border)" stroke-width="10"/>`, cx, cy, radius)

	if total > 0 {
		offset := 0.0 // cumulative offset in dasharray units
		for _, entry := range donutStatusOrder {
			count := counts[entry.Status]
			if count == 0 {
				continue
			}
			segLen := float64(count) / float64(total) * circ
			// stroke-dasharray: segment gap; stroke-dashoffset rotates start position.
			// Offset is negative to rotate clockwise from 12 o'clock (-90deg start via rotation).
			h.writef(`<circle cx="%d" cy="%d" r="%d" fill="none" stroke="%s" stroke-width="10" stroke-dasharray="%.2f %.2f" stroke-dashoffset="%.2f" transform="rotate(-90 %d %d)"/>`,
				cx, cy, radius, entry.Color, segLen, circ-segLen, -offset, cx, cy)
			offset += segLen
		}
	}

	// Center text showing total count.
	h.writef(`<text x="%d" y="%d" text-anchor="middle" dominant-baseline="central" class="donut-center">%d</text>`,
		cx, cy, total)

	h.write(`</svg>`)
}

// writeDonutLegend renders the legend to the right of the donut SVG.
// Must be called between writeDonut and writeDonutEnd.
func writeDonutLegend(w io.Writer, counts [5]int) {
	h := &htmlWriter{w: w}
	h.write(`<div class="donut-legend">`)
	for _, entry := range donutStatusOrder {
		h.writef(`<span class="donut-legend-item"><span class="donut-legend-dot" style="background:%s"></span>%s <span class="donut-legend-count">%d</span></span>`,
			entry.Color, entry.Label, counts[entry.Status])
	}
	h.write(`</div>`)
}

// writeDonutEnd closes the donut-container div.
func writeDonutEnd(w io.Writer) {
	h := &htmlWriter{w: w}
	h.write(`</div>`)
}

// writePeerDetail renders the detail pane for a single peer.
// allFamilies is the sorted list of all families seen across all peers.
func writePeerDetail(w io.Writer, ps *PeerState, pinned bool, allFamilies []string, now time.Time) {
	h := &htmlWriter{w: w}
	pinLabel := "Pin"
	if pinned {
		pinLabel = "Unpin"
	}

	h.writef(`<div class="detail-pane" id="peer-detail">
<h2>
  <span>Peer %d</span>
  <span>
    <span class="badge" hx-post="/peers/%d/pin" hx-swap="none">%s</span>
    <span class="close-btn" hx-get="/peer/close" hx-target="#peer-detail" hx-swap="outerHTML">&times;</span>
  </span>
</h2>`, ps.Index, ps.Index, pinLabel)

	h.writef(`
<div class="detail-section">
  <h4>State</h4>
  <div class="detail-grid">
    <div class="detail-item"><span class="label">Status: </span><span class="value"><span class="dot %s"></span>%s</span></div>
    <div class="detail-item"><span class="label">Msgs Sent: </span><span class="value">%d</span></div>
    <div class="detail-item"><span class="label">Msgs Recv: </span><span class="value">%d</span></div>
    <div class="detail-item"><span class="label">Missing: </span><span class="value">%d</span></div>
    <div class="detail-item"><span class="label">Bytes Sent: </span><span class="value">%s</span></div>
    <div class="detail-item"><span class="label">Bytes Recv: </span><span class="value">%s</span></div>
    <div class="detail-item"><span class="label">Rate Out: </span><span class="value">%s</span></div>
    <div class="detail-item"><span class="label">Rate In: </span><span class="value">%s</span></div>
    <div class="detail-item"><span class="label">Chaos: </span><span class="value">%d</span></div>
    <div class="detail-item"><span class="label">Reconnects: </span><span class="value">%d</span></div>
  </div>
</div>`, ps.Status.CSSClass(), ps.Status.String(),
		ps.RoutesSent, ps.RoutesRecv, ps.Missing,
		formatBytes(ps.BytesSent), formatBytes(ps.BytesRecv),
		FormatBitRate(ps.throughputOut), FormatBitRate(ps.throughputIn),
		ps.ChaosCount, ps.Reconnects)

	// Per-family route breakdown.
	if len(allFamilies) > 0 {
		// Build set of negotiated families for O(1) lookup.
		negotiated := make(map[string]bool, len(ps.Families))
		for _, f := range ps.Families {
			negotiated[f] = true
		}

		h.write(`
<div class="detail-section">
  <h4>Families</h4>
  <table class="family-table">
    <tr><th>Family</th><th></th><th>Sent</th><th>Recv</th></tr>`)
		for _, fam := range allFamilies {
			sent := ps.FamilySent[fam]
			recv := ps.FamilyRecv[fam]
			if negotiated[fam] {
				h.writef(`<tr><td>%s</td><td class="family-check">&#x2713;</td><td>%d</td><td>%d</td></tr>`,
					escapeHTML(fam), sent, recv)
			} else {
				h.writef(`<tr class="family-disabled"><td>%s</td><td class="family-cross">&#x2717;</td><td>-</td><td>-</td></tr>`,
					escapeHTML(fam))
			}
		}
		h.write(`
  </table>
</div>`)
	}

	// Recent events for this peer.
	h.write(`
<div class="detail-section">
  <h4>Recent Events</h4>
  <div class="event-list">`)

	events := ps.Events.All()
	// Show most recent first.
	for i := range slices.Backward(events) {
		ev := &events[i]
		evClass := eventTypeClass(ev.Type)
		elapsed := formatElapsed(now.Sub(ev.Time))
		label := eventTypeLabel(ev.Type)
		detail := eventDetail(ev)
		h.writef(`<div class="event-row"><span class="event-time">%s ago</span><span class="event-type %s">%s</span><span>%s</span></div>`,
			elapsed, evClass, label, detail)
	}

	h.write(`
  </div>
</div>
</div>`)
}

// writeRecentEvents renders the global recent events list.
func writeRecentEvents(w io.Writer, s *DashboardState, now time.Time) {
	h := &htmlWriter{w: w}
	events := s.GlobalEvents.All()
	// Show most recent first, limit to last 30.
	start := 0
	if len(events) > 30 {
		start = len(events) - 30
	}
	for i := len(events) - 1; i >= start; i-- {
		ev := events[i]
		evClass := eventTypeClass(ev.Type)
		elapsed := formatElapsed(now.Sub(ev.Time))
		label := eventTypeLabel(ev.Type)
		h.writef(`<div class="event-row"><span class="event-time">%s</span><span class="event-type %s">p%d %s</span></div>`,
			elapsed, evClass, ev.PeerIndex, label)
	}
}

// eventTypeClass returns the CSS class for an event type.
func eventTypeClass(t peer.EventType) string {
	switch t {
	case peer.EventEstablished:
		return "event-type-established"
	case peer.EventDisconnected, peer.EventError:
		return "event-type-disconnected"
	case peer.EventChaosExecuted, peer.EventReconnecting:
		return "event-type-chaos"
	case peer.EventRouteSent, peer.EventRouteReceived, peer.EventRouteWithdrawn,
		peer.EventEORSent, peer.EventWithdrawalSent:
		return "event-type-route"
	case peer.EventRouteAction:
		return "event-type-chaos"
	case peer.EventDroppedEvents:
		return "event-type-disconnected"
	default:
		panic("BUG: invalid rendered event type")
	}
}

// eventTypeLabel returns a short human-readable label for an event type.
func eventTypeLabel(t peer.EventType) string {
	switch t {
	case peer.EventEstablished:
		return "established"
	case peer.EventDisconnected:
		return eventLabelDisconnected
	case peer.EventError:
		return eventLabelError
	case peer.EventChaosExecuted:
		return sortChaos
	case peer.EventReconnecting:
		return eventLabelReconnecting
	case peer.EventRouteSent:
		return "route-sent"
	case peer.EventRouteReceived:
		return "route-recv"
	case peer.EventRouteWithdrawn:
		return "route-withdrawn"
	case peer.EventEORSent:
		return "eor"
	case peer.EventWithdrawalSent:
		return "withdrawal-sent"
	case peer.EventRouteAction:
		return "route-action"
	case peer.EventDroppedEvents:
		return "dropped"
	default:
		panic("BUG: invalid rendered event type")
	}
}

// eventDetail returns extra detail text for an event (prefix, error, count).
func eventDetail(ev *peer.Event) string {
	switch ev.Type {
	case peer.EventRouteSent, peer.EventRouteReceived, peer.EventRouteWithdrawn:
		if ev.Prefix.IsValid() {
			return ev.Prefix.String()
		}
	case peer.EventError:
		if ev.Err != nil {
			return escapeHTML(ev.Err.Error())
		}
	case peer.EventChaosExecuted:
		return escapeHTML(ev.ChaosAction)
	case peer.EventWithdrawalSent, peer.EventEORSent:
		if ev.Count > 0 {
			return itoa(ev.Count)
		}
	case peer.EventRouteAction:
		return escapeHTML(ev.ChaosAction)
	case peer.EventEstablished, peer.EventDisconnected, peer.EventReconnecting,
		peer.EventDroppedEvents:
		// No extra detail.
	default:
		panic("BUG: invalid rendered event type")
	}
	return ""
}
