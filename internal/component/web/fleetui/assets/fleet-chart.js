/* Design: docs/architecture/fleet-interface.md -- draws the line chart of a fleet chart card with uPlot
 *
 * A chart card (ChartCard in component_card.templ) holds a .fleet-chart
 * element naming the address of its data in data-chart-url. The address
 * answers this JSON, already reduced by the hub to the width of a chart:
 *
 *   {
 *     "unit": "%",                        "%", "bit/s", "B" or a count's word: figures are
 *                                         written in its short form (Mb/s, GiB, 42%)
 *     "timestamps": [1763500000, ...],    Unix seconds, ascending, one per period
 *     "ends": [1763500300, ...],          optional Unix seconds, end of each period
 *     "series": [
 *       {
 *         "name": "CPU",                  equal to a legend item's data-chart-series
 *         "average": [12.5, null, 14.1],  one value per timestamp
 *         "maximum": [30.0, null, 31.2],  optional, one value per timestamp
 *         "whole": [2, 3, 2],             optional, whole-period device count per bucket
 *         "part": [1, 0, 0],              optional, partial-period device count per bucket
 *         "missing": [0, 0, 1]            optional, missing device count per bucket
 *       }
 *     ],
 *     "empty": false,                     true when there is nothing to draw
 *     "failed": false,                    true when the data could not be read: the card offers its retry
 *     "message": "No samples have been reported yet",
 *     "expected": "The first is expected at 14:05",
 *     "refresh": 60,                      seconds until the data is asked again; 0 or absent: never
 *     "retry": 10                         optional seconds before re-asking a busy hub
 *   }
 *
 * An empty answer that neither failed nor names a retry is a state of the data:
 * it replaces a drawn plot. One that failed or came from a busy hub leaves the
 * plot, with a note under it until the next good answer.
 *
 * A null value is a period with no sample. It is drawn as a gap: the line is
 * never joined across it. A series the legend does not name is not drawn, and
 * at most four are. Partial periods (where a set device missed part or all of
 * the period) are marked with a thin --text-secondary band at the foot of the
 * plot and an extra legend entry. The page queues chart requests sequentially
 * so at most one chart request runs at a time across the page.
 *
 * Colours are read from the chart variables when a chart is drawn, so the
 * shell script redraws every chart by dispatching the document event
 * "fleet:theme" after it changes the theme.
 */
(function() {
  'use strict';

  var REFRESH_SECONDS_MIN = 60;
  var RETRY_SECONDS_MIN = 1;
  var PLOT_HEIGHT_MIN = 160;

  // charts maps each connected .fleet-chart element to its state entry;
  // byURL indexes live entries by data-chart-url so a live update replacing a
  // card keeps its held data and refresh timer without re-fetching.
  // loadsByURL records fetches per address so a replaced element that asks
  // again reveals itself as data-chart-loads > 1.
  // requestQueue/inFlight/maxParallel serialize chart HTTP requests page-wide.
  var charts = new Map();
  var byURL = new Map();
  var loadsByURL = new Map();
  var requestQueue = [];
  var inFlight = 0;
  var maxParallel = 0;

  function cssValue(name) {
    return getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  }

  function note(root, text) {
    var element = root.querySelector('[data-chart-note]');
    if (!element) return;
    element.textContent = text;
    element.hidden = text === '';
  }

  // offersRetry says whether asking again can change an answer with nothing to
  // draw: it failed, or the hub was busy.
  function offersRetry(data) {
    return data.failed === true || data.retry > 0;
  }

  function showRetry(root, on) {
    var control = root.querySelector('[data-chart-retry]');
    if (control) control.hidden = !on;
  }

  // sayLatest writes the reading of a legend item, and keeps the words the card
  // came with for restoreLatest.
  function sayLatest(element, text) {
    if (!element.hasAttribute('data-chart-initial')) {
      element.setAttribute('data-chart-initial', element.textContent);
    }
    element.textContent = text;
  }

  // restoreLatest takes every reading of a plot that is gone off the legend.
  function restoreLatest(root) {
    root.querySelectorAll('[data-chart-initial]').forEach(function(element) {
      element.textContent = element.getAttribute('data-chart-initial');
      element.removeAttribute('data-chart-initial');
    });
  }

  function legendItems(root) {
    return Array.prototype.slice.call(root.querySelectorAll('[data-chart-series]'));
  }

  // SCALED holds the units whose figures are written with a prefix: bits per
  // second in steps of 1000 (kb/s, Mb/s, Gb/s), bytes in steps of 1024 (KiB,
  // MiB, GiB). A percentage carries its sign; a count is written plain, its
  // unit named once, on the vertical axis.
  var SCALED = {
    'bit/s': { base: 1000, steps: ['b/s', 'kb/s', 'Mb/s', 'Gb/s', 'Tb/s'] },
    'B': { base: 1024, steps: ['B', 'KiB', 'MiB', 'GiB', 'TiB'] }
  };

  // AXIS_CHAR_WIDTH and AXIS_PADDING size the vertical axis to its widest
  // label, in pixels, so no label is clipped.
  var AXIS_CHAR_WIDTH = 7;
  var AXIS_PADDING = 18;

  function shortNumber(value) {
    var size = Math.abs(value);
    if (size >= 100) return String(Math.round(value));
    if (size >= 10) return String(Math.round(value * 10) / 10);
    return String(Math.round(value * 100) / 100);
  }

  // formatValue writes a figure in the short form of its unit: "2.4 Gb/s",
  // "512 MiB", "42%", or a plain count.
  function formatValue(value, unit) {
    if (value === null || value === undefined) return '-';
    var scale = SCALED[unit];
    if (scale) {
      var step = 0;
      while (Math.abs(value) >= scale.base && step < scale.steps.length - 1) {
        value = value / scale.base;
        step++;
      }
      return shortNumber(value) + ' ' + scale.steps[step];
    }
    if (unit === '%') return shortNumber(value) + '%';
    return shortNumber(value);
  }

  // axisLabel answers the caption of the vertical axis: the unit of a count,
  // which its figures do not carry. A scaled unit and a percentage are written
  // on every figure, so the axis needs no caption.
  function axisLabel(unit) {
    if (!unit || SCALED[unit] || unit === '%') return '';
    return unit;
  }

  // axisSize answers the width of the vertical axis for its labels.
  function axisSize(plot, values) {
    var longest = 0;
    (values || []).forEach(function(text) {
      longest = Math.max(longest, String(text).length);
    });
    return longest * AXIS_CHAR_WIDTH + AXIS_PADDING;
  }

  function latestIndex(values) {
    for (var index = values.length - 1; index >= 0; index--) {
      if (values[index] !== null && values[index] !== undefined) return index;
    }
    return -1;
  }

  function latest(values) {
    var index = latestIndex(values);
    return index >= 0 ? values[index] : null;
  }

  function formatClock(date) {
    var hours = String(date.getHours()).padStart(2, '0');
    var minutes = String(date.getMinutes()).padStart(2, '0');
    return hours + ':' + minutes;
  }

  function formatTime(unixSeconds) {
    if (!unixSeconds) return '';
    var date = new Date(unixSeconds * 1000);
    var now = new Date();
    var hhmm = formatClock(date);
    if (date.getFullYear() === now.getFullYear() &&
      date.getMonth() === now.getMonth() &&
      date.getDate() === now.getDate()) {
      return 'at ' + hhmm;
    }
    return 'at ' + date.toLocaleDateString([], { month: 'short', day: 'numeric' }) + ' ' + hhmm;
  }

  function formatCoverage(line, index) {
    if (index < 0 || !line.whole || !line.part || !line.missing) return '';
    var whole = line.whole[index] || 0;
    var part = line.part[index] || 0;
    var missing = line.missing[index] || 0;
    var total = whole + part + missing;
    if (total <= 0) return '';
    if (part > 0) return whole + ' of ' + total + ' devices for the whole period, ' + part + ' for part of it';
    return whole + ' of ' + total + ' devices';
  }

  function loneSampleIndices(values) {
    var indices = [];
    for (var index = 0; index < values.length; index++) {
      var value = values[index];
      if (value === null || value === undefined) continue;
      var prev = index > 0 ? values[index - 1] : null;
      var next = index + 1 < values.length ? values[index + 1] : null;
      if ((prev === null || prev === undefined) && (next === null || next === undefined)) {
        indices.push(index);
      }
    }
    return indices;
  }

  function countGaps(values) {
    var first = -1;
    var last = -1;
    for (var index = 0; index < values.length; index++) {
      if (values[index] !== null && values[index] !== undefined) {
        if (first < 0) first = index;
        last = index;
      }
    }
    if (first < 0 || last <= first) return 0;
    var gaps = 0;
    var inGap = false;
    for (var i = first + 1; i < last; i++) {
      if (values[i] === null || values[i] === undefined) {
        if (!inGap) {
          gaps++;
          inGap = true;
        }
      } else {
        inGap = false;
      }
    }
    return gaps;
  }

  function partialPeriodIndices(drawn, length) {
    var indices = [];
    for (var i = 0; i < length; i++) {
      var hasSample = false;
      var isPartial = false;
      for (var s = 0; s < drawn.length; s++) {
        var line = drawn[s];
        if (!line.whole || !line.part || !line.missing) continue;
        var whole = line.whole[i] || 0;
        var part = line.part[i] || 0;
        var missing = line.missing[i] || 0;
        if (whole + part > 0) hasSample = true;
        if (part > 0 || missing > 0) isPartial = true;
      }
      if (hasSample && isPartial) indices.push(i);
    }
    return indices;
  }

  function isTotalChart(root) {
    return root.hasAttribute('data-chart-total') && root.getAttribute('data-chart-total') !== 'false';
  }

  function updatePartialLegend(root, hasPartial) {
    var legend = root.querySelector('.fleet-chart-legend');
    if (!legend) return;
    var existing = legend.querySelector('[data-chart-partial-legend]');
    if (!hasPartial) {
      if (existing) existing.remove();
      return;
    }
    if (!existing) {
      existing = document.createElement('li');
      existing.className = 'fleet-chart-legend-item fleet-chart-legend-item--partial';
      existing.setAttribute('data-chart-partial-legend', 'true');

      var swatch = document.createElement('span');
      swatch.className = 'fleet-chart-swatch fleet-chart-swatch--partial';
      existing.appendChild(swatch);

      var name = document.createElement('span');
      name.className = 'fleet-chart-series-name';
      name.textContent = 'Not every device reported';
      existing.appendChild(name);

      if (isTotalChart(root)) {
        var noteEl = document.createElement('span');
        noteEl.className = 'fleet-chart-partial-note';
        noteEl.textContent = 'A total can then be lower than the real traffic.';
        existing.appendChild(noteEl);
      }

      legend.appendChild(existing);
    }
  }

  function drawPartialBands(plot, timestamps, ends, partialIndices, color) {
    if (!partialIndices || partialIndices.length === 0 || !plot || !plot.ctx || !plot.bbox) return;
    var ctx = plot.ctx;
    var box = plot.bbox;
    var bandHeight = Math.max(2, Math.round(3 * (window.devicePixelRatio || 1)));
    var y = box.top + box.height - bandHeight;
    var fallbackWidth = timestamps.length > 1 ? timestamps[1] - timestamps[0] : 60;

    ctx.save();
    ctx.fillStyle = color;
    for (var i = 0; i < partialIndices.length; i++) {
      var idx = partialIndices[i];
      var startTs = timestamps[idx];
      var endTs = Array.isArray(ends) && ends[idx]
        ? ends[idx]
        : (idx + 1 < timestamps.length ? timestamps[idx + 1] : startTs + fallbackWidth);
      var x0 = Math.max(box.left, plot.valToPos(startTs, 'x', true));
      var x1 = Math.min(box.left + box.width, plot.valToPos(endTs, 'x', true));
      var w = Math.max(1, x1 - x0);
      ctx.fillRect(x0, y, w, bandHeight);
    }
    ctx.restore();
  }

  function retryText(seconds) {
    var n = Math.max(RETRY_SECONDS_MIN, Math.round(seconds));
    return n === 1 ? '1 second' : n + ' seconds';
  }

  // lines pairs each legend item with its series of the answer, in legend
  // order. An item whose series the answer does not hold is left out.
  function lines(root, data) {
    var byName = {};
    (data.series || []).forEach(function(series) { byName[series.name] = series; });

    var result = [];
    legendItems(root).forEach(function(item) {
      var series = byName[item.getAttribute('data-chart-series')];
      if (!series || !Array.isArray(series.average)) return;
      result.push({
        item: item,
        name: series.name,
        color: cssValue('--chart-' + item.getAttribute('data-chart-color')),
        average: series.average,
        maximum: item.getAttribute('data-chart-maximum') === 'true' && Array.isArray(series.maximum) ? series.maximum : null,
        whole: Array.isArray(series.whole) ? series.whole : null,
        part: Array.isArray(series.part) ? series.part : null,
        missing: Array.isArray(series.missing) ? series.missing : null
      });
    });
    return result;
  }

  function showLatest(root, drawn, unit, timestamps, ends) {
    drawn.forEach(function(line) {
      var element = line.item.querySelector('[data-chart-latest]');
      if (!element) return;
      var index = latestIndex(line.average);
      if (index < 0) {
        sayLatest(element, '-');
        return;
      }
      var whenSec = Array.isArray(ends) && ends[index] ? ends[index] : timestamps[index];
      var when = whenSec ? ' ' + formatTime(whenSec) : '';
      var coverage = formatCoverage(line, index);
      if (coverage) {
        sayLatest(element, !unit || unit === 'devices'
          ? coverage + when
          : formatValue(line.average[index], unit) + when + ' · ' + coverage);
        return;
      }
      sayLatest(element, formatValue(line.average[index], unit) + when);
    });
    var cursor = root.querySelector('[data-chart-cursor]');
    if (cursor) cursor.textContent = '';
  }

  function showCursor(root, plot, drawn, unit, timestamps, ends) {
    var index = plot.cursor.idx;
    if (index === null || index === undefined) {
      showLatest(root, drawn, unit, timestamps, ends);
      return;
    }

    drawn.forEach(function(line) {
      var element = line.item.querySelector('[data-chart-latest]');
      if (!element) return;
      var coverage = formatCoverage(line, index);
      if (coverage) {
        element.textContent = !unit || unit === 'devices'
          ? coverage
          : formatValue(line.average[index], unit) + ' · ' + coverage;
        return;
      }
      element.textContent = formatValue(line.average[index], unit);
    });
    var cursor = root.querySelector('[data-chart-cursor]');
    if (cursor) {
      var stamp = new Date(timestamps[index] * 1000).toLocaleString();
      var cov = drawn.length > 0 ? formatCoverage(drawn[0], index) : '';
      cursor.textContent = cov ? stamp + ' · ' + cov : stamp;
    }
  }

  function hasDrawn(data) {
    return Boolean(data && data.empty !== true && Array.isArray(data.timestamps) && data.timestamps.length > 0);
  }

  function destroy(root) {
    var state = charts.get(root);
    if (!state) return;
    if (state.plot) state.plot.destroy();
    state.plot = null;
  }

  function draw(root) {
    var state = charts.get(root);
    if (!state || !state.data) return;
    destroy(root);

    root.setAttribute('data-chart-loads', String(state.loads));

    var data = state.data;
    var timestamps = data.timestamps || [];
    var ends = data.ends || null;
    var drawn = lines(root, data);
    var holder = root.querySelector('[data-chart-plot]');
    if (!holder) return;

    if (data.empty === true || timestamps.length === 0 || drawn.length === 0) {
      holder.hidden = true;
      root.setAttribute('data-chart-dots', '0');
      root.setAttribute('data-chart-gaps', '0');
      root.setAttribute('data-chart-partial', '0');
      updatePartialLegend(root, false);
      var message = data.message || 'No samples were reported in this period';
      if (data.retry > 0) {
        note(root, message + ' Asking again in ' + retryText(data.retry) + '.');
      } else if (data.expected) {
        note(root, message + '. ' + data.expected);
      } else {
        note(root, message);
      }
      showRetry(root, offersRetry(data));
      restoreLatest(root);
      showLatest(root, drawn, data.unit, timestamps, ends);
      return;
    }

    holder.hidden = false;
    note(root, state.refreshNote);
    showRetry(root, false);

    var axis = cssValue('--text-secondary');
    var grid = cssValue('--border');
    var series = [{}];
    var columns = [timestamps];
    var dotsCount = 0;
    drawn.forEach(function(line) {
      var lone = loneSampleIndices(line.average);
      dotsCount += lone.length;
      series.push({
        label: line.name,
        stroke: line.color,
        width: 2,
        spanGaps: false,
        points: {
          show: function() { return false; },
          size: 6,
          fill: line.color,
          stroke: line.color,
          filter: function() { return lone.length > 0 ? lone : null; }
        }
      });
      columns.push(line.average);
      if (line.maximum) {
        series.push({
          label: line.name + ' maximum',
          stroke: line.color,
          width: 1,
          dash: [4, 4],
          spanGaps: false,
          points: { show: false }
        });
        columns.push(line.maximum);
      }
    });

    var partial = partialPeriodIndices(drawn, timestamps.length);
    root.setAttribute('data-chart-dots', String(dotsCount));
    root.setAttribute('data-chart-gaps', String(countGaps(drawn[0].average)));
    root.setAttribute('data-chart-partial', String(partial.length));
    updatePartialLegend(root, partial.length > 0);

    var options = {
      width: Math.max(holder.clientWidth, 1),
      height: Math.max(holder.clientHeight, PLOT_HEIGHT_MIN),
      legend: { show: false },
      cursor: { points: { show: false } },
      series: series,
      axes: [
        { stroke: axis, grid: { stroke: grid, width: 1 }, ticks: { stroke: grid, width: 1 } },
        {
          stroke: axis,
          grid: { stroke: grid, width: 1 },
          ticks: { stroke: grid, width: 1 },
          values: function(plot, ticks) {
            return ticks.map(function(tick) { return formatValue(tick, data.unit); });
          },
          size: axisSize,
          label: axisLabel(data.unit),
          labelSize: axisLabel(data.unit) ? 20 : 0
        }
      ],
      hooks: {
        draw: [function(plot) { drawPartialBands(plot, timestamps, ends, partial, axis); }],
        setCursor: [function(plot) { showCursor(root, plot, drawn, data.unit, timestamps, ends); }]
      }
    };

    state.plot = new uPlot(options, columns, holder);
    showLatest(root, drawn, data.unit, timestamps, ends);
  }

  function scheduleRefresh(entry, seconds, isRetry) {
    if (!entry) return;
    if (entry.timer) clearTimeout(entry.timer);
    entry.timer = null;
    if (!seconds || seconds <= 0) return;

    var minSeconds = isRetry ? RETRY_SECONDS_MIN : REFRESH_SECONDS_MIN;
    entry.timer = setTimeout(function() {
      if (entry.root && entry.root.isConnected) enqueueLoad(entry, true);
    }, Math.max(seconds, minSeconds) * 1000);
  }

  function enqueueLoad(entry, fromTimer) {
    if (!entry || !entry.root || !entry.root.isConnected) return;
    if (entry.loading || entry.queued) return;
    entry.queued = true;
    entry.queuedFromTimer = Boolean(fromTimer);
    requestQueue.push(entry);
    drainQueue();
  }

  function drainQueue() {
    while (inFlight < 1 && requestQueue.length > 0) {
      var next = requestQueue.shift();
      next.queued = false;
      if (!next.root || !next.root.isConnected) continue;
      runLoad(next, next.queuedFromTimer);
    }
  }

  // keepPlot says text under a plot whose refresh gave no answer. The entry holds
  // it, so a live update or a change of theme that draws the plot again says it
  // too.
  function keepPlot(entry, text) {
    entry.refreshNote = text;
    note(entry.root, text);
  }

  function runLoad(entry, fromTimer) {
    var root = entry.root;
    if (!root || !entry.url || typeof uPlot === 'undefined') {
      if (root) note(root, 'The chart cannot be drawn: its script did not load. Reload the page.');
      return;
    }

    if (!fromTimer) {
      entry.loads += 1;
      loadsByURL.set(entry.url, entry.loads);
      root.setAttribute('data-chart-loads', String(entry.loads));
    }
    entry.loading = true;
    inFlight += 1;
    maxParallel = Math.max(maxParallel, inFlight);
    if (document.body) {
      document.body.setAttribute('data-chart-parallel', String(maxParallel));
    }

    fetch(entry.url, { headers: { Accept: 'application/json' }, credentials: 'same-origin' })
      .then(function(response) {
        if (!response.ok) throw new Error('status ' + response.status);
        return response.json();
      })
      .then(function(data) {
        entry.loading = false;
        inFlight = Math.max(0, inFlight - 1);
        if (!entry.root || !entry.root.isConnected) {
          drainQueue();
          return;
        }
        if (data.empty === true && offersRetry(data) && hasDrawn(entry.data)) {
          var reason = data.message || 'the hub gave no answer';
          if (data.retry > 0) {
            keepPlot(entry, 'Refresh failed: ' + reason + ' Asking again in ' + retryText(data.retry) + '.');
            scheduleRefresh(entry, data.retry, true);
          } else {
            keepPlot(entry, 'Refresh failed: ' + reason);
            scheduleRefresh(entry, data.refresh || entry.data.refresh, false);
          }
          drainQueue();
          return;
        }
        entry.data = data;
        entry.refreshNote = '';
        draw(entry.root);
        if (data.retry > 0) {
          scheduleRefresh(entry, data.retry, true);
        } else {
          scheduleRefresh(entry, data.refresh, false);
        }
        drainQueue();
      })
      .catch(function(error) {
        entry.loading = false;
        inFlight = Math.max(0, inFlight - 1);
        if (!entry.root || !entry.root.isConnected) {
          drainQueue();
          return;
        }
        var reason = error && error.message ? error.message : 'no reason given';
        if (hasDrawn(entry.data)) {
          keepPlot(entry, 'Refresh failed (' + reason + ').');
          if (entry.data.refresh > 0) {
            scheduleRefresh(entry, entry.data.refresh, false);
          }
          drainQueue();
          return;
        }
        // Kept as the answer, so a live update that replaces the card shows
        // the failure and its retry again, and asks the hub nothing.
        entry.data = { empty: true, failed: true, message: 'The samples could not be loaded (' + reason + ').' };
        draw(entry.root);
        drainQueue();
      });
  }

  // onRetry asks again for the chart whose retry was pressed. The control stays
  // until an answer draws the plot, so it keeps the focus, and a press while the
  // chart is being asked for does nothing.
  function onRetry(event) {
    var control = event.target.closest ? event.target.closest('[data-chart-retry]') : null;
    if (!control) return;
    var entry = charts.get(control.closest('.fleet-chart'));
    if (!entry || entry.loading || entry.queued) return;
    scheduleRefresh(entry, 0, false);
    note(entry.root, 'Loading the samples');
    enqueueLoad(entry, false);
  }

  // scan forgets uPlot instances removed from the DOM and attaches existing
  // held state and timers to swapped-in replacements sharing the same URL.
  function scan() {
    charts.forEach(function(state, root) {
      if (root.isConnected) return;
      destroy(root);
      charts.delete(root);
    });

    document.querySelectorAll('.fleet-chart[data-chart-url]').forEach(function(root) {
      if (charts.has(root)) return;
      var url = root.getAttribute('data-chart-url');
      var existing = byURL.get(url);
      if (existing) {
        existing.root = root;
        charts.set(root, existing);
        root.setAttribute('data-chart-loads', String(existing.loads));
        if (existing.data) {
          draw(root);
        } else if (!existing.loading && !existing.queued) {
          enqueueLoad(existing, false);
        }
        return;
      }
      var entry = {
        url: url,
        root: root,
        data: null,
        plot: null,
        refreshNote: '',
        timer: null,
        loading: false,
        queued: false,
        queuedFromTimer: false,
        loads: loadsByURL.get(url) || 0
      };
      byURL.set(url, entry);
      charts.set(root, entry);
      root.setAttribute('data-chart-loads', String(entry.loads));
      enqueueLoad(entry, false);
    });

    byURL.forEach(function(entry, url) {
      if (entry.root && entry.root.isConnected) return;
      if (entry.timer) clearTimeout(entry.timer);
      entry.timer = null;
      byURL.delete(url);
    });
  }

  function redraw() {
    charts.forEach(function(state, root) {
      if (root.isConnected) draw(root);
    });
  }

  var resizing = false;
  function onResize() {
    if (resizing) return;
    resizing = true;
    requestAnimationFrame(function() {
      resizing = false;
      charts.forEach(function(state, root) {
        var holder = root.querySelector('[data-chart-plot]');
        if (state.plot && holder) {
          state.plot.setSize({ width: Math.max(holder.clientWidth, 1), height: state.plot.height });
        }
      });
    });
  }

  document.addEventListener('click', onRetry);
  document.addEventListener('fleet:theme', redraw);
  document.addEventListener('htmx:after:swap', scan);
  window.addEventListener('resize', onResize);

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', scan);
  } else {
    scan();
  }
})();
