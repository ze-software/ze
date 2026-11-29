// Design: website/AI.md -- hot-path Go performance samples rendered over time from committed NDJSON history
// Related: health.go -- inline SVG sparkline convention for trend tables
// Related: producer.go -- registers data/perf-samples.json in namedArtifacts
//
// perf_samples.go publishes /performance/samples/ (HTML + Markdown mirror) and
// data/perf-samples.json directly from test/perf/history/samples.ndjson and
// perf.PerfSamples. Building the site renders the committed history and never
// runs benchmarks.
package site

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/perf"
)

const (
	perfSamplesProducerName = "perf-samples"
	perfSamplesRoute        = "/performance/samples/"
	perfSamplesDest         = "performance/samples/" + pageIndexFile
	perfSamplesRoot         = "../../"
	perfSamplesDataFile     = "data/perf-samples.json"
	perfSamplesHistoryRel   = "test/perf/history/samples.ndjson"

	perfSparkWidth    = 140
	perfSparkHeight   = 32
	perfSparkMaxDrawn = 60

	perfStatusOK          = "ok"
	perfStatusRegressed   = "regressed"
	perfStatusOverCeiling = "over ceiling"
)

// perfSampleCatalogRow is one registered sample serialized into
// data/perf-samples.json so the page script knows each sample's package and
// memory ceilings without duplicating perf.PerfSamples in JavaScript.
type perfSampleCatalogRow struct {
	Name           string `json:"name"`
	Package        string `json:"package"`
	MaxAllocsPerOp int    `json:"max-allocs-per-op"`
	MaxBytesPerOp  int64  `json:"max-bytes-per-op"`
}

// perfSamplesPayload is the single JSON data file published at
// data/perf-samples.json.
type perfSamplesPayload struct {
	Source       string                 `json:"source"`
	ThresholdPct float64                `json:"ns-threshold-pct"`
	Catalog      []perfSampleCatalogRow `json:"catalog"`
	Runs         []perf.SampleRecord    `json:"runs"`
}

// perfSampleRow holds the resolved latest view for one registered benchmark.
type perfSampleRow struct {
	Sample        perf.PerfSample
	ShortPackage  string
	HasLatest     bool
	Latest        perf.SampleMeasurement
	HasDelta      bool
	Delta         perf.SampleDelta
	SeriesNs      []float64
	CeilingFailed bool
	Status        string
}

func renderPerfSamples(paths Paths) ([]string, error) {
	historyPath := filepath.Join(paths.Repository, filepath.FromSlash(perfSamplesHistoryRel))
	records, err := perf.LoadSampleHistory(historyPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("load %s: %w", perfSamplesHistoryRel, err)
		}
		records = nil
	}

	payload := buildPerfSamplesPayload(records)
	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", perfSamplesDataFile, err)
	}
	if err := writeNamedArtifact(paths.Output, perfSamplesDataFile, string(encoded)+"\n"); err != nil {
		return nil, err
	}

	links, err := loadPageLinks(paths.Source)
	if err != nil {
		return nil, err
	}
	rows := buildPerfSampleRows(records, perf.PerfSamples)
	body := perfSamplesBody(records, rows)
	mirror := perfSamplesMarkdown(records, rows)

	const description = "Hot-path Go micro-benchmarks tracked over time for execution time (ns/op), bytes allocated (B/op), and heap allocations (allocs/op)."
	shell := pageShell{
		Title:       "Performance Samples - Ze",
		Description: description,
		Root:        perfSamplesRoot,
		Path:        perfSamplesDest,
		ExtraHead:   perfSamplesStyle,
		Sidebar:     pageSidebar(perfSamplesRoot, perfSamplesDest, links),
	}
	if err := writePublishedPage(paths.Output, perfSamplesDest, shell.render(body), mirror); err != nil {
		return nil, err
	}
	return []string{perfSamplesRoute}, nil
}

func buildPerfSamplesPayload(records []perf.SampleRecord) perfSamplesPayload {
	catalog := make([]perfSampleCatalogRow, 0, len(perf.PerfSamples))
	for _, s := range perf.PerfSamples {
		catalog = append(catalog, perfSampleCatalogRow{
			Name:           s.Name,
			Package:        shortSamplePackage(s.Package),
			MaxAllocsPerOp: s.MaxAllocsPerOp,
			MaxBytesPerOp:  s.MaxBytesPerOp,
		})
	}
	slices.SortFunc(catalog, func(a, b perfSampleCatalogRow) int {
		return strings.Compare(a.Name, b.Name)
	})
	runs := records
	if runs == nil {
		runs = []perf.SampleRecord{}
	}
	return perfSamplesPayload{
		Source:       perfSamplesHistoryRel,
		ThresholdPct: perf.DefaultSampleNsThresholdPct,
		Catalog:      catalog,
		Runs:         runs,
	}
}

func shortSamplePackage(pkg string) string {
	trimmed := strings.TrimPrefix(pkg, "./")
	return strings.TrimSuffix(trimmed, "/...")
}

func buildPerfSampleRows(records []perf.SampleRecord, samples []perf.PerfSample) []perfSampleRow {
	sorted := slices.Clone(samples)
	slices.SortFunc(sorted, func(a, b perf.PerfSample) int {
		return strings.Compare(a.Name, b.Name)
	})

	seriesByName := make(map[string][]float64, len(sorted))
	latestByName := make(map[string]perf.SampleMeasurement, len(sorted))
	for idx := range records {
		rec := &records[idx]
		for _, m := range rec.Benchmarks {
			seriesByName[m.Name] = append(seriesByName[m.Name], m.NsPerOpMedian)
			if idx == len(records)-1 {
				latestByName[m.Name] = m
			}
		}
	}

	deltaByName := make(map[string]perf.SampleDelta, len(sorted))
	if len(records) >= 2 {
		deltas := perf.CompareSampleRecords(&records[len(records)-1], &records[len(records)-2], perf.DefaultSampleNsThresholdPct)
		for _, d := range deltas {
			deltaByName[d.Name] = d
		}
	}

	rows := make([]perfSampleRow, 0, len(sorted))
	for _, s := range sorted {
		row := perfSampleRow{
			Sample:       s,
			ShortPackage: shortSamplePackage(s.Package),
			SeriesNs:     seriesByName[s.Name],
			Status:       perfStatusOK,
		}
		if m, ok := latestByName[s.Name]; ok {
			row.HasLatest = true
			row.Latest = m
			if m.AllocsPerOp > s.MaxAllocsPerOp || m.BytesPerOp > s.MaxBytesPerOp {
				row.CeilingFailed = true
				row.Status = perfStatusOverCeiling
			}
		}
		if d, ok := deltaByName[s.Name]; ok {
			row.HasDelta = true
			row.Delta = d
			if d.Regressed && !row.CeilingFailed {
				row.Status = perfStatusRegressed
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func perfSamplesBody(records []perf.SampleRecord, rows []perfSampleRow) string {
	var out textbuf.Buffer
	out.Str(`<section aria-labelledby="perf-samples-title">`).Byte('\n')
	out.Str(`    <div class="section-head journey-hero reveal cat-observe">`).Byte('\n')
	out.Str(`        <span class="journey-eyebrow">Performance</span>`).Byte('\n')
	out.Str(`        <h1 id="perf-samples-title">Performance samples.</h1>`).Byte('\n')
	out.Str(`        <p>Hot-path Go benchmarks tracked over time.</p>`).Byte('\n')
	out.Str(`    </div>`).Byte('\n')

	writePerfSamplesStatusPanel(&out, records, rows)
	writePerfSamplesExplorer(&out, records, rows)
	writePerfSamplesTable(&out, records, rows)
	writePerfSamplesHistoryTable(&out, records)
	writePerfSamplesTerminal(&out)

	out.Str("</section>\n")
	out.Str(perfSamplesScript)
	return out.String()
}

func writePerfSamplesStatusPanel(out *textbuf.Buffer, records []perf.SampleRecord, rows []perfSampleRow) {
	passing := 0
	for i := range rows {
		r := &rows[i]
		if r.HasLatest && !r.CeilingFailed {
			passing++
		}
	}

	out.Str(`    <div class="status-panel reveal">`).Byte('\n')
	out.Str(`        <div class="status-copy">`).Byte('\n')
	out.Str(`            <span class="tag concept-evidence">Regression tracking</span>`).Byte('\n')
	out.Str(`            <p>Ze tracks <strong>`).Int(int64(len(rows))).Str(`</strong> steady-state Go benchmark loops across BGP wire parsing, forwarding, policy filters, plugin RPC streaming, attribute formatting, NLRI splitting, <code>textbuf</code>, BFD, and VRRP.</p>`).Byte('\n')
	out.Str(`            <p>Heap allocations (<code>allocs/op</code>) and bytes per operation (<code>B/op</code>) are machine-independent and gated on every GitHub CI push by <code>./le verify deps alloc</code>. Wall-clock timing (<code>ns/op</code>) is recorded on fixed macOS hardware via <code>./le perf samples record</code> so runs remain comparable over time.</p>`).Byte('\n')
	out.Str(`        </div>`).Byte('\n')
	out.Str(`        <div class="status-table" aria-label="Latest recorded sample run">`).Byte('\n')

	if len(records) == 0 {
		writeStatusRow(out, "Status", "No recorded runs yet — run <code>./le perf samples record</code> on macOS.")
	} else {
		latest := records[len(records)-1]
		writeStatusRow(out, "Latest commit", "<code>"+html.EscapeString(latest.Commit)+"</code> ("+html.EscapeString(shortTimestamp(latest.Timestamp))+")")
		hostLabel := html.EscapeString(latest.GOOS + "/" + latest.GOARCH)
		if latest.CPU != "" {
			hostLabel = html.EscapeString(latest.CPU) + " (" + hostLabel + ")"
		}
		writeStatusRow(out, "Host", hostLabel)
		runSpec := html.EscapeString(latest.GoVersion)
		if latest.Benchtime != "" {
			runSpec += " · " + html.EscapeString(latest.Benchtime)
		}
		if latest.Count > 0 {
			runSpec += " × " + strconv.Itoa(latest.Count)
		}
		writeStatusRow(out, "Toolchain &amp; run", runSpec)
		writeStatusRow(out, "Runs recorded", strconv.Itoa(len(records)))
		writeStatusRow(out, "Memory ceilings", strconv.Itoa(passing)+" / "+strconv.Itoa(len(rows))+" passing")
	}
	writeStatusRow(out, "Raw data", `<a href="`+perfSamplesRoot+perfSamplesDataFile+`">`+perfSamplesDataFile+`</a>`)
	out.Str(`        </div>`).Byte('\n')
	out.Str(`    </div>`).Byte('\n')
}

func writeStatusRow(out *textbuf.Buffer, label, valueHTML string) {
	out.Str(`            <div class="status-row"><strong>`).Str(label).Str(`</strong><span>`).Str(valueHTML).Str(`</span></div>`).Byte('\n')
}

func writePerfSamplesExplorer(out *textbuf.Buffer, records []perf.SampleRecord, rows []perfSampleRow) {
	out.Str(`    <div class="ps-panel reveal" id="ps-explorer" data-src="`).Str(perfSamplesRoot).Str(perfSamplesDataFile).Str(`">`).Byte('\n')
	out.Str(`        <div class="ps-panel-head">`).Byte('\n')
	out.Str(`            <div><h2>Trend explorer</h2><p class="ps-sub">Select a benchmark or click any row in the table below to inspect time and memory across commits.</p></div>`).Byte('\n')
	out.Str(`            <div class="ps-controls" aria-label="Chart controls">`).Byte('\n')
	out.Str(`                <label class="ps-field"><span>Package</span><select id="ps-pkg-filter"><option value="">All packages</option>`)
	pkgs := uniqueShortPackages(rows)
	for _, pkg := range pkgs {
		esc := html.EscapeString(pkg)
		out.Str(`<option value="`).Str(esc).Str(`">`).Str(esc).Str(`</option>`)
	}
	out.Str(`</select></label>`).Byte('\n')
	out.Str(`                <label class="ps-field"><span>Benchmark</span><select id="ps-bench-select">`)
	for i := range rows {
		esc := html.EscapeString(rows[i].Sample.Name)
		out.Str(`<option value="`).Str(esc).Str(`">`).Str(esc).Str(`</option>`)
	}
	out.Str(`</select></label>`).Byte('\n')
	out.Str(`                <div class="ps-metric-tabs" role="group" aria-label="Metric">`).Byte('\n')
	out.Str(`                    <button type="button" class="ps-metric-btn is-active" data-metric="ns">ns/op</button>`).Byte('\n')
	out.Str(`                    <button type="button" class="ps-metric-btn" data-metric="bytes">B/op</button>`).Byte('\n')
	out.Str(`                    <button type="button" class="ps-metric-btn" data-metric="allocs">allocs/op</button>`).Byte('\n')
	out.Str(`                </div>`).Byte('\n')
	out.Str(`            </div>`).Byte('\n')
	out.Str(`        </div>`).Byte('\n')
	if len(records) < 2 {
		out.Str(`        <p class="ps-note" id="ps-baseline-note">Only one baseline run is recorded so far. Each point plots below; trend lines connect automatically as future runs are recorded with <code>./le perf samples record</code>.</p>`).Byte('\n')
	}
	out.Str(`        <div class="ps-chart-wrap"><svg id="ps-chart" class="ps-chart" viewBox="0 0 760 260" role="img" aria-label="Performance sample trend over recorded commits"></svg></div>`).Byte('\n')
	out.Str(`        <div class="ps-readout" id="ps-readout" aria-live="polite">Select a benchmark above to inspect its recorded runs.</div>`).Byte('\n')
	out.Str(`    </div>`).Byte('\n')
}

func writePerfSamplesTable(out *textbuf.Buffer, records []perf.SampleRecord, rows []perfSampleRow) {
	out.Str(`    <div class="ps-panel reveal">`).Byte('\n')
	out.Str(`        <div class="ps-panel-head"><div><h2>All registered samples</h2><p class="ps-sub">Click any row to plot it in the explorer above. Timing regressions trigger above +`).Float(perf.DefaultSampleNsThresholdPct, 0).Str(`% (with a 5 ns noise floor); any B/op or allocs/op increase is flagged.</p></div></div>`).Byte('\n')
	out.Str(`        <div class="ps-table-wrap"><table class="ps-table"><thead><tr><th>Benchmark</th><th>ns/op (median)</th><th>Trend</th><th>Delta</th><th>B/op</th><th>allocs/op</th><th>Status</th></tr></thead><tbody>`).Byte('\n')

	for i := range rows {
		r := &rows[i]
		escName := html.EscapeString(r.Sample.Name)
		escPkg := html.EscapeString(r.ShortPackage)
		out.Str(`            <tr class="ps-row" data-bench="`).Str(escName).Str(`" data-pkg="`).Str(escPkg).Str(`" tabindex="0">`).Byte('\n')
		out.Str(`                <td><div class="ps-name"><code>`).Str(escName).Str(`</code></div><div class="ps-pkg">`).Str(escPkg).Str(`</div></td>`).Byte('\n')
		if !r.HasLatest {
			out.Str(`                <td>-</td><td><em>no data</em></td><td>-</td><td>- / `).Int(r.Sample.MaxBytesPerOp).
				Str(`</td><td>- / `).Int(int64(r.Sample.MaxAllocsPerOp)).Str(`</td><td><span class="ps-badge ps-badge-dim">pending</span></td>`).Byte('\n')
			out.Str(`            </tr>`).Byte('\n')
			continue
		}
		out.Str(`                <td class="ps-num"><strong>`).Float(r.Latest.NsPerOpMedian, 1).Str(`</strong><div class="ps-range">`).
			Float(r.Latest.NsPerOpMin, 1).Str(`–`).Float(r.Latest.NsPerOpMax, 1).Str(`</div></td>`).Byte('\n')
		out.Str(`                <td class="ps-spark-cell">`)
		if len(r.SeriesNs) >= 2 {
			out.Str(perfSampleSparkline(r.SeriesNs))
		} else {
			out.Str(`<span class="ps-badge ps-badge-dim">baseline</span>`)
		}
		out.Str(`</td>`).Byte('\n')
		out.Str(`                <td class="ps-num">`)
		if r.HasDelta {
			if r.Delta.NsDeltaPct >= 0 {
				out.Byte('+')
			}
			out.Float(r.Delta.NsDeltaPct, 1).Byte('%')
		} else {
			out.Str(`—`)
		}
		out.Str(`</td>`).Byte('\n')
		out.Str(`                <td class="ps-num">`).Int(r.Latest.BytesPerOp).Str(` <span class="ps-cap">/ `).Int(r.Sample.MaxBytesPerOp).Str(`</span></td>`).Byte('\n')
		out.Str(`                <td class="ps-num">`).Int(int64(r.Latest.AllocsPerOp)).Str(` <span class="ps-cap">/ `).Int(int64(r.Sample.MaxAllocsPerOp)).Str(`</span></td>`).Byte('\n')
		badgeClass := "ps-badge-ok"
		if r.Status == perfStatusOverCeiling || r.Status == perfStatusRegressed {
			badgeClass = "ps-badge-warn"
		}
		out.Str(`                <td><span class="ps-badge `).Str(badgeClass).Str(`">`).Str(html.EscapeString(r.Status)).Str(`</span></td>`).Byte('\n')
		out.Str(`            </tr>`).Byte('\n')
	}

	out.Str(`        </tbody></table></div>`).Byte('\n')
	if len(records) == 0 {
		out.Str(`        <p class="ps-sub">No runs recorded in <code>`).Str(perfSamplesHistoryRel).Str(`</code> yet.</p>`).Byte('\n')
	}
	out.Str(`    </div>`).Byte('\n')
}

func writePerfSamplesHistoryTable(out *textbuf.Buffer, records []perf.SampleRecord) {
	if len(records) == 0 {
		return
	}
	out.Str(`    <div class="ps-panel reveal">`).Byte('\n')
	out.Str(`        <div class="ps-panel-head"><div><h2>Recorded runs</h2><p class="ps-sub">Newest first, read directly from <code>`).Str(perfSamplesHistoryRel).Str(`</code>.</p></div></div>`).Byte('\n')
	out.Str(`        <div class="ps-table-wrap"><table class="ps-table"><thead><tr><th>Date (UTC)</th><th>Commit</th><th>Go</th><th>Host</th><th>Samples</th><th>Regressions</th></tr></thead><tbody>`).Byte('\n')
	for i := len(records) - 1; i >= 0; i-- {
		rec := &records[i]
		regressions := 0
		if i > 0 {
			for _, d := range perf.CompareSampleRecords(rec, &records[i-1], perf.DefaultSampleNsThresholdPct) {
				if d.Regressed {
					regressions++
				}
			}
		}
		host := rec.GOOS + "/" + rec.GOARCH
		if rec.CPU != "" {
			host = rec.CPU + " (" + host + ")"
		}
		out.Str(`            <tr><td>`).Str(html.EscapeString(shortTimestamp(rec.Timestamp))).
			Str(`</td><td><code>`).Str(html.EscapeString(rec.Commit)).Str(`</code></td><td>`).
			Str(html.EscapeString(rec.GoVersion)).Str(`</td><td>`).
			Str(html.EscapeString(host)).Str(`</td><td class="ps-num">`).
			Int(int64(len(rec.Benchmarks))).Str(`</td><td>`)
		switch {
		case i == 0:
			out.Str(`<span class="ps-badge ps-badge-dim">baseline</span>`)
		case regressions == 0:
			out.Str(`<span class="ps-badge ps-badge-ok">0</span>`)
		default:
			out.Str(`<span class="ps-badge ps-badge-warn">`).Int(int64(regressions)).Str(`</span>`)
		}
		out.Str(`</td></tr>`).Byte('\n')
	}
	out.Str(`        </tbody></table></div>`).Byte('\n')
	out.Str(`    </div>`).Byte('\n')
}

func writePerfSamplesTerminal(out *textbuf.Buffer) {
	out.Str(`    <div class="terminal-panel reveal">`).Byte('\n')
	out.Str(`        <div class="terminal" aria-label="Run performance sample commands">`).Byte('\n')
	out.Str(`            <div class="terminal-dots"><span></span><span></span><span></span><span class="terminal-title">le perf samples</span></div>`).Byte('\n')
	out.Str(`            <div class="terminal-body"><pre><span class="term-comment"># verify every registered sample package builds</span>` + "\n" +
		`<span class="term-prompt">$</span> <span class="term-cmd">./le</span> perf samples` + "\n\n" +
		`<span class="term-comment"># enforce allocs/op and B/op ceilings on any host (~0.25s)</span>` + "\n" +
		`<span class="term-prompt">$</span> <span class="term-cmd">./le</span> perf samples check` + "\n\n" +
		`<span class="term-comment"># record ns/op, B/op and allocs/op on macOS into history</span>` + "\n" +
		`<span class="term-prompt">$</span> <span class="term-cmd">./le</span> perf samples record` + "\n\n" +
		`<span class="term-comment"># compare latest run against previous baseline</span>` + "\n" +
		`<span class="term-prompt">$</span> <span class="term-cmd">./le</span> perf samples report</pre></div>`).Byte('\n')
	out.Str(`        </div>`).Byte('\n')
	out.Str(`        <div class="terminal-note">`).Byte('\n')
	out.Str(`            <span class="tag">How it works</span>`).Byte('\n')
	out.Str(`            <p>Each line appended to <code>test/perf/history/samples.ndjson</code> records the commit, UTC timestamp, Go version, CPU, and all registered samples. Rebuilding the site refreshes this page from that file without re-running benchmarks.</p>`).Byte('\n')
	out.Str(`            <div class="link-list">`).Byte('\n')
	out.Str(`                <a href="../">Performance overview<span>BGP convergence and throughput benchmarks</span></a>`).Byte('\n')
	out.Str(`                <a href="../../guides/benchmarking/">Benchmarking guide<span>samples, filter harness, Docker DUT suite</span></a>`).Byte('\n')
	out.Str(`            </div>`).Byte('\n')
	out.Str(`        </div>`).Byte('\n')
	out.Str(`    </div>`).Byte('\n')
}

func perfSampleSparkline(values []float64) string {
	drawn := values
	if len(drawn) > perfSparkMaxDrawn {
		drawn = drawn[len(drawn)-perfSparkMaxDrawn:]
	}
	if len(drawn) < 2 {
		return ""
	}
	low, high := drawn[0], drawn[0]
	for _, v := range drawn[1:] {
		low = min(low, v)
		high = max(high, v)
	}
	span := high - low
	if span == 0 {
		span = 1
	}
	step := float64(perfSparkWidth-8) / float64(len(drawn)-1)
	var pts textbuf.Buffer
	for i, v := range drawn {
		if i > 0 {
			pts.Byte(' ')
		}
		x := 4.0 + float64(i)*step
		y := float64(perfSparkHeight-4) - ((v-low)/span)*float64(perfSparkHeight-8)
		pts.Float(x, 1).Byte(',').Float(y, 1)
	}
	var svg textbuf.Buffer
	svg.Str(`<svg class="ps-spark" viewBox="0 0 `).Int(perfSparkWidth).Byte(' ').Int(perfSparkHeight).
		Str(`" width="`).Int(perfSparkWidth).Str(`" height="`).Int(perfSparkHeight).
		Str(`" aria-hidden="true"><polyline points="`).Str(pts.String()).
		Str(`" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"/></svg>`)
	return svg.String()
}

func uniqueShortPackages(rows []perfSampleRow) []string {
	seen := make(map[string]bool, len(rows))
	var out []string
	for i := range rows {
		pkg := rows[i].ShortPackage
		if seen[pkg] {
			continue
		}
		seen[pkg] = true
		out = append(out, pkg)
	}
	slices.Sort(out)
	return out
}

func shortTimestamp(ts string) string {
	if len(ts) >= 16 && strings.Contains(ts, "T") {
		return strings.ReplaceAll(ts[:16], "T", " ") + " UTC"
	}
	return ts
}

func perfSamplesMarkdown(records []perf.SampleRecord, rows []perfSampleRow) string {
	var out textbuf.Buffer
	out.Str("# Performance Samples\n\n")
	out.Str("Curated hot-path Go benchmarks tracked over time for execution time (`ns/op`), bytes allocated (`B/op`), and heap allocations (`allocs/op`).\n\n")
	if len(records) > 0 {
		latest := records[len(records)-1]
		out.Str("- Latest commit: `").Str(latest.Commit).Str("` (").Str(latest.Timestamp).Str(")\n")
		out.Str("- Host: ").Str(latest.CPU).Str(" (").Str(latest.GOOS).Byte('/').Str(latest.GOARCH).Str(")\n")
		out.Str("- Go version: `").Str(latest.GoVersion).Str("`\n")
		out.Str("- Recorded runs: ").Int(int64(len(records))).Byte('\n')
		out.Str("- Raw data: `").Str(perfSamplesDataFile).Str("`\n\n")
	}
	out.Str("| Benchmark | Package | ns/op (median) | B/op (max) | allocs/op (max) | Status |\n")
	out.Str("| --- | --- | ---: | ---: | ---: | --- |\n")
	for i := range rows {
		r := &rows[i]
		out.Str("| `").Str(r.Sample.Name).Str("` | `").Str(r.ShortPackage).Str("` | ")
		if !r.HasLatest {
			out.Str("- | - / ").Int(r.Sample.MaxBytesPerOp).Str(" | - / ").Int(int64(r.Sample.MaxAllocsPerOp)).Str(" | pending |\n")
			continue
		}
		out.Float(r.Latest.NsPerOpMedian, 1).Str(" | ").
			Int(r.Latest.BytesPerOp).Str(" / ").Int(r.Sample.MaxBytesPerOp).Str(" | ").
			Int(int64(r.Latest.AllocsPerOp)).Str(" / ").Int(int64(r.Sample.MaxAllocsPerOp)).Str(" | ").
			Str(r.Status).Str(" |\n")
	}
	return out.String()
}

const perfSamplesStyle = `        <style>
.ps-panel { border-radius: 14px; padding: 1.25rem 1.4rem; margin: 1.5rem 0; background: var(--panel); border: 1px solid var(--line); box-shadow: 0 2px 0 var(--shadow); }
.ps-panel-head { display: flex; flex-wrap: wrap; gap: 1rem; align-items: flex-end; justify-content: space-between; margin-bottom: 1rem; }
.ps-panel-head h2 { margin: 0 0 .25rem; font-size: 1.2rem; }
.ps-sub { margin: 0; color: var(--muted); font-size: .92rem; }
.ps-note { margin: 0 0 .85rem; padding: .6rem .85rem; border-radius: 10px; background: var(--panel-strong); border: 1px solid var(--line); color: var(--muted); font-size: .88rem; }
.ps-controls { display: flex; flex-wrap: wrap; gap: .75rem; align-items: flex-end; }
.ps-field { display: flex; flex-direction: column; gap: .25rem; font-size: .8rem; color: var(--dim); }
.ps-field select { background: var(--panel-strong); color: var(--text); border: 1px solid var(--line); border-radius: 8px; padding: .4rem .6rem; font-size: .86rem; }
.ps-metric-tabs { display: inline-flex; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: var(--panel-strong); }
.ps-metric-btn { background: transparent; color: var(--muted); border: 0; padding: .42rem .7rem; font-size: .84rem; cursor: pointer; font-family: inherit; }
.ps-metric-btn.is-active { background: var(--blue); color: var(--ink-on-light); font-weight: 600; }
.ps-chart-wrap { width: 100%; overflow-x: auto; }
.ps-chart { width: 100%; max-width: 760px; height: auto; display: block; color: var(--blue); }
.ps-readout { margin-top: .75rem; padding: .6rem .85rem; border-radius: 10px; background: var(--panel-strong); border: 1px solid var(--line); font-size: .86rem; color: var(--text); }
.ps-table-wrap { width: 100%; overflow-x: auto; }
.ps-table { width: 100%; border-collapse: collapse; font-size: .88rem; }
.ps-table th, .ps-table td { text-align: left; padding: .5rem .6rem; border-bottom: 1px solid var(--line); vertical-align: middle; }
.ps-table th { color: var(--dim); font-weight: 600; font-size: .78rem; text-transform: uppercase; letter-spacing: .04em; }
.ps-row { cursor: pointer; transition: background .12s ease; }
.ps-row:hover, .ps-row.is-selected { background: var(--panel-strong); }
.ps-name code { font-size: .84rem; }
.ps-pkg { font-size: .76rem; color: var(--dim); margin-top: .15rem; }
.ps-num { font-variant-numeric: tabular-nums; white-space: nowrap; }
.ps-range, .ps-cap { font-size: .76rem; color: var(--dim); }
.ps-spark { display: block; color: var(--blue); }
.ps-badge { display: inline-block; padding: .15rem .5rem; border-radius: 999px; font-size: .75rem; font-weight: 600; }
.ps-badge-ok { background: color-mix(in srgb, var(--green) 18%, transparent); color: var(--green); }
.ps-badge-warn { background: color-mix(in srgb, var(--danger-deep) 20%, transparent); color: var(--danger-deep); }
.ps-badge-dim { background: var(--panel-strong); color: var(--dim); }
        </style>
`

const perfSamplesScript = `<script>
(function () {
  var root = document.getElementById("ps-explorer");
  if (!root) return;
  var src = root.getAttribute("data-src");
  var pkgSel = document.getElementById("ps-pkg-filter");
  var benchSel = document.getElementById("ps-bench-select");
  var svg = document.getElementById("ps-chart");
  var readout = document.getElementById("ps-readout");
  var buttons = Array.prototype.slice.call(root.querySelectorAll(".ps-metric-btn"));
  var rows = Array.prototype.slice.call(document.querySelectorAll(".ps-row"));
  var state = { data: null, metric: "ns", bench: benchSel ? benchSel.value : "" };

  function fmt(n, digits) {
    if (typeof n !== "number" || !isFinite(n)) return "-";
    return digits > 0 ? n.toFixed(digits) : String(Math.round(n));
  }

  function seriesFor(benchName) {
    var out = [];
    if (!state.data || !state.data.runs) return out;
    state.data.runs.forEach(function (run) {
      var list = run.benchmarks || [];
      for (var i = 0; i < list.length; i++) {
        if (list[i].name === benchName) {
          out.push({ run: run, m: list[i] });
          break;
        }
      }
    });
    return out;
  }

  function catalogFor(benchName) {
    if (!state.data || !state.data.catalog) return null;
    for (var i = 0; i < state.data.catalog.length; i++) {
      if (state.data.catalog[i].name === benchName) return state.data.catalog[i];
    }
    return null;
  }

  function metricValue(entry) {
    if (state.metric === "bytes") return entry.m["bytes-per-op"];
    if (state.metric === "allocs") return entry.m["allocs-per-op"];
    return entry.m["ns-per-op-median"];
  }

  function metricUnit() {
    if (state.metric === "bytes") return "B/op";
    if (state.metric === "allocs") return "allocs/op";
    return "ns/op";
  }

  function ceilingFor(cat) {
    if (!cat) return null;
    if (state.metric === "bytes") return cat["max-bytes-per-op"];
    if (state.metric === "allocs") return cat["max-allocs-per-op"];
    return null;
  }

  function showReadout(pts, idx, cat) {
    if (!pts.length) {
      readout.textContent = "No recorded measurements for " + state.bench + " yet.";
      return;
    }
    var cur = pts[idx];
    var run = cur.run;
    var m = cur.m;
    var date = (run.timestamp || "").slice(0, 16).replace("T", " ") + " UTC";
    var deltaText = "";
    if (idx > 0) {
      var prev = pts[idx - 1].m;
      if (prev["ns-per-op-median"] > 0) {
        var pct = ((m["ns-per-op-median"] - prev["ns-per-op-median"]) / prev["ns-per-op-median"]) * 100;
        deltaText = " · ns/op delta: " + (pct >= 0 ? "+" : "") + pct.toFixed(1) + "% vs " + pts[idx - 1].run.commit;
      }
    }
    var capBytes = cat ? " / " + cat["max-bytes-per-op"] : "";
    var capAllocs = cat ? " / " + cat["max-allocs-per-op"] : "";
    readout.textContent =
      state.bench + " @ " + run.commit + " (" + date + ", " + run["go-version"] + (run.cpu ? ", " + run.cpu : "") + "): " +
      fmt(m["ns-per-op-median"], 1) + " ns/op (min " + fmt(m["ns-per-op-min"], 1) + ", max " + fmt(m["ns-per-op-max"], 1) + ") · " +
      m["bytes-per-op"] + capBytes + " B/op · " + m["allocs-per-op"] + capAllocs + " allocs/op" + deltaText;
  }

  function renderChart() {
    if (!svg || !state.data) return;
    var pts = seriesFor(state.bench);
    var cat = catalogFor(state.bench);
    rows.forEach(function (r) {
      r.classList.toggle("is-selected", r.getAttribute("data-bench") === state.bench);
    });
    while (svg.firstChild) svg.removeChild(svg.firstChild);
    var ns = "http://www.w3.org/2000/svg";
    function el(tag, attrs, text) {
      var node = document.createElementNS(ns, tag);
      Object.keys(attrs || {}).forEach(function (k) { node.setAttribute(k, String(attrs[k])); });
      if (text !== undefined) node.textContent = text;
      return node;
    }

    var W = 760, H = 260, L = 68, R = 24, T = 20, B = 42;
    var pw = W - L - R, ph = H - T - B;
    if (!pts.length) {
      svg.appendChild(el("text", { x: W / 2, y: H / 2, "text-anchor": "middle", fill: "var(--dim)", "font-size": 14 }, "No recorded runs for this benchmark yet."));
      showReadout(pts, 0, cat);
      return;
    }

    var vals = pts.map(metricValue);
    var cap = ceilingFor(cat);
    var maxV = Math.max.apply(null, vals);
    var minV = Math.min.apply(null, vals);
    if (state.metric === "ns") {
      pts.forEach(function (p) {
        maxV = Math.max(maxV, p.m["ns-per-op-max"]);
        minV = Math.min(minV, p.m["ns-per-op-min"]);
      });
    }
    if (cap !== null) maxV = Math.max(maxV, cap);
    if (minV > 0) minV = 0;
    if (maxV === minV) maxV = minV + 1;
    var padTop = maxV * 1.12;

    function xAt(i) {
      return pts.length === 1 ? L + pw / 2 : L + (pw * i) / (pts.length - 1);
    }
    function yAt(v) {
      return T + ph - (v / padTop) * ph;
    }

    for (var g = 0; g <= 4; g++) {
      var gv = (padTop * g) / 4;
      var gy = yAt(gv);
      svg.appendChild(el("line", { x1: L, y1: gy, x2: W - R, y2: gy, stroke: "var(--line)", "stroke-width": 1 }));
      svg.appendChild(el("text", { x: L - 8, y: gy + 4, "text-anchor": "end", fill: "var(--dim)", "font-size": 11 }, fmt(gv, state.metric === "ns" ? 1 : 0)));
    }
    svg.appendChild(el("text", { x: L, y: 13, fill: "var(--dim)", "font-size": 11 }, metricUnit()));

    if (cap !== null) {
      var cy = yAt(cap);
      svg.appendChild(el("line", { x1: L, y1: cy, x2: W - R, y2: cy, stroke: "var(--amber)", "stroke-width": 1.5, "stroke-dasharray": "5 4" }));
      svg.appendChild(el("text", { x: W - R, y: cy - 5, "text-anchor": "end", fill: "var(--amber)", "font-size": 11 }, "ceiling " + cap + " " + metricUnit()));
    }

    if (state.metric === "ns" && pts.length > 1) {
      var upper = pts.map(function (p, i) { return xAt(i).toFixed(1) + "," + yAt(p.m["ns-per-op-max"]).toFixed(1); });
      var lower = pts.map(function (p, i) { return xAt(i).toFixed(1) + "," + yAt(p.m["ns-per-op-min"]).toFixed(1); }).reverse();
      svg.appendChild(el("polygon", { points: upper.concat(lower).join(" "), fill: "var(--blue)", opacity: "0.14" }));
    }

    if (pts.length > 1) {
      var linePts = pts.map(function (p, i) { return xAt(i).toFixed(1) + "," + yAt(metricValue(p)).toFixed(1); }).join(" ");
      svg.appendChild(el("polyline", { points: linePts, fill: "none", stroke: "var(--blue)", "stroke-width": 2.4, "stroke-linejoin": "round", "stroke-linecap": "round" }));
    }

    pts.forEach(function (p, i) {
      var cx = xAt(i), cy = yAt(metricValue(p));
      if (state.metric === "ns") {
        svg.appendChild(el("line", { x1: cx, y1: yAt(p.m["ns-per-op-max"]), x2: cx, y2: yAt(p.m["ns-per-op-min"]), stroke: "var(--blue)", "stroke-width": 1.5, opacity: "0.5" }));
      }
      var over = cap !== null && metricValue(p) > cap;
      var dot = el("circle", { cx: cx, cy: cy, r: 5, fill: over ? "var(--danger-deep)" : "var(--green)", stroke: "var(--panel)", "stroke-width": 1.5, style: "cursor:pointer" });
      dot.addEventListener("mouseenter", function () { showReadout(pts, i, cat); });
      dot.addEventListener("click", function () { showReadout(pts, i, cat); });
      svg.appendChild(dot);

      if (pts.length <= 8 || i === 0 || i === pts.length - 1 || i % Math.ceil(pts.length / 6) === 0) {
        var label = (p.run.timestamp || "").slice(5, 10) + " " + (p.run.commit || "").slice(0, 7);
        svg.appendChild(el("text", { x: cx, y: H - 14, "text-anchor": "middle", fill: "var(--dim)", "font-size": 10 }, label));
      }
    });

    showReadout(pts, pts.length - 1, cat);
  }

  function applyPkgFilter() {
    var pkg = pkgSel ? pkgSel.value : "";
    rows.forEach(function (r) {
      var match = !pkg || r.getAttribute("data-pkg") === pkg;
      r.hidden = !match;
    });
    if (!benchSel || !state.data) return;
    var current = benchSel.value;
    while (benchSel.firstChild) benchSel.removeChild(benchSel.firstChild);
    var firstMatch = "";
    state.data.catalog.forEach(function (c) {
      if (pkg && c.package !== pkg) return;
      if (!firstMatch) firstMatch = c.name;
      var opt = document.createElement("option");
      opt.value = c.name;
      opt.textContent = c.name;
      benchSel.appendChild(opt);
    });
    state.bench = Array.prototype.some.call(benchSel.options, function (o) { return o.value === current; }) ? current : firstMatch;
    benchSel.value = state.bench;
    renderChart();
  }

  if (pkgSel) pkgSel.addEventListener("change", applyPkgFilter);
  if (benchSel) benchSel.addEventListener("change", function () { state.bench = benchSel.value; renderChart(); });
  buttons.forEach(function (btn) {
    btn.addEventListener("click", function () {
      state.metric = btn.getAttribute("data-metric") || "ns";
      buttons.forEach(function (b) { b.classList.toggle("is-active", b === btn); });
      renderChart();
    });
  });
  rows.forEach(function (r) {
    function pick() {
      var name = r.getAttribute("data-bench");
      if (!name) return;
      if (pkgSel && pkgSel.value && r.getAttribute("data-pkg") !== pkgSel.value) {
        pkgSel.value = "";
        applyPkgFilter();
      }
      state.bench = name;
      if (benchSel) benchSel.value = name;
      renderChart();
      root.scrollIntoView({ behavior: "smooth", block: "nearest" });
    }
    r.addEventListener("click", pick);
    r.addEventListener("keydown", function (e) { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); pick(); } });
  });

  fetch(src).then(function (r) {
    if (!r.ok) throw new Error("HTTP " + r.status);
    return r.json();
  }).then(function (data) {
    state.data = data;
    if (!state.bench && data.catalog && data.catalog.length) {
      state.bench = data.catalog[0].name;
      if (benchSel) benchSel.value = state.bench;
    }
    renderChart();
  }).catch(function (err) {
    readout.textContent = "Could not load " + src + ": " + err.message;
  });
})();
</script>
`
