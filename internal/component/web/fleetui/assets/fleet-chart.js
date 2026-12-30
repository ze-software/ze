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
 *     "series": [
 *       {
 *         "name": "CPU",                  equal to a legend item's data-chart-series
 *         "average": [12.5, null, 14.1],  one value per timestamp
 *         "maximum": [30.0, null, 31.2]   optional, one value per timestamp
 *       }
 *     ],
 *     "empty": false,                     true when the history holds no sample
 *     "message": "No samples have been reported yet",
 *     "expected": "The first is expected at 14:05",
 *     "refresh": 60                       seconds until the data is asked again; 0 or absent: never
 *   }
 *
 * A null value is a period with no sample. It is drawn as a gap: the line is
 * never joined across it. A series the legend does not name is not drawn, and
 * at most four are.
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
  var charts = new Map();
  var byURL = new Map();
  var loadsByURL = new Map();

  function cssValue(name) {
    return getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  }

  function note(root, text) {
    var element = root.querySelector('[data-chart-note]');
    if (!element) return;
    element.textContent = text;
    element.hidden = text === '';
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
        element.textContent = '-';
        return;
      }
      var whenSec = Array.isArray(ends) && ends[index] ? ends[index] : timestamps[index];
      var when = whenSec ? ' ' + formatTime(whenSec) : '';
      var coverage = formatCoverage(line, index);
      if (coverage) {
        element.textContent = !unit || unit === 'devices'
          ? coverage + when
          : formatValue(line.average[index], unit) + when + ' · ' + coverage;
        return;
      }
      element.textContent = formatValue(line.average[index], unit) + when;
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
      var message = data.message || 'No samples have been reported yet';
      note(root, data.expected ? message + '. ' + data.expected : message);
      showLatest(root, drawn, data.unit, timestamps, ends);
      return;
    }

    holder.hidden = false;
    note(root, '');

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

    root.setAttribute('data-chart-dots', String(dotsCount));
    root.setAttribute('data-chart-gaps', String(countGaps(drawn[0].average)));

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
      if (entry.root && entry.root.isConnected) load(entry, true);
    }, Math.max(seconds, minSeconds) * 1000);
  }

  function load(entry, fromTimer) {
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

    fetch(entry.url, { headers: { Accept: 'application/json' }, credentials: 'same-origin' })
      .then(function(response) {
        if (!response.ok) throw new Error('status ' + response.status);
        return response.json();
      })
      .then(function(data) {
        entry.loading = false;
        if (!entry.root || !entry.root.isConnected) return;
        if (data.empty === true && hasDrawn(entry.data)) {
          var reason = data.message || 'the hub gave no answer';
          note(entry.root, 'Refresh failed: ' + reason);
          if (data.retry > 0) {
            scheduleRefresh(entry, data.retry, true);
          } else {
            scheduleRefresh(entry, data.refresh || entry.data.refresh, false);
          }
          return;
        }
        entry.data = data;
        draw(entry.root);
        if (data.retry > 0) {
          scheduleRefresh(entry, data.retry, true);
        } else {
          scheduleRefresh(entry, data.refresh, false);
        }
      })
      .catch(function(error) {
        entry.loading = false;
        if (!entry.root || !entry.root.isConnected) return;
        var reason = error && error.message ? error.message : 'no reason given';
        if (hasDrawn(entry.data)) {
          note(entry.root, 'Refresh failed (' + reason + ').');
          if (entry.data.refresh > 0) {
            scheduleRefresh(entry, entry.data.refresh, false);
          }
          return;
        }
        destroy(entry.root);
        note(entry.root, 'The samples could not be loaded (' + reason + '). Reload the page to ask again.');
      });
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
        } else if (!existing.loading) {
          load(existing, false);
        }
        return;
      }
      var entry = {
        url: url,
        root: root,
        data: null,
        plot: null,
        timer: null,
        loading: false,
        loads: loadsByURL.get(url) || 0
      };
      byURL.set(url, entry);
      charts.set(root, entry);
      root.setAttribute('data-chart-loads', String(entry.loads));
      load(entry, false);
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

  document.addEventListener('fleet:theme', redraw);
  document.addEventListener('htmx:after:swap', scan);
  window.addEventListener('resize', onResize);

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', scan);
  } else {
    scan();
  }
})();
