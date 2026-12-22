// Design: docs/architecture/site-facts.md -- the homepage RFC coverage card.
// Related: homebody.go -- the RFC card, whose two shares these graphs sit under
// Related: historyview.go -- the markers a graph carries and their fill
// Related: home_interop.go -- the scenario boxes, whose graph these are drawn like
//
// The RFC card shows a graph of each of
// its two percentages per day, under the percentage. The daily values are not
// this file's: the RFC history file holds them once a build publishes it, with
// the two curves in the home subject of its view. Until a build publishes that
// subject the card shows its two percentages with no graph, and no frame where
// one would be.

package site

import (
	"errors"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/rfc"
)

// homeRFCBucket holds one count and its share of each homepage bar.
type homeRFCBucket struct {
	AllWidth   float64 `json:"all_width"`
	BuiltWidth float64 `json:"built_width"`
	Display    string  `json:"display"`
}

// homeRFCBuckets reads the same sections and denominators as the headline
// percentages. Both denominators have been checked by ImplementedSectionsOf
// and ProvenBuiltPercent before the facts are published.
func homeRFCBuckets(must *rfc.MustSections) map[string]homeRFCBucket {
	counts := map[string]int{
		rfcSegZeProven: must.ZeProven, rfcSegOSVerified: must.OSVerified,
		rfcSegProofPending: must.ProofPending, rfcSegOSGap: must.OSGap,
		rfcSegExclusionUnchecked: must.ExclusionUnchecked, rfcSegNotAssessed: must.NotAssessed,
		rfcSegNotBuilt: must.NotBuilt,
	}
	buckets := make(map[string]homeRFCBucket, len(counts))
	for name, count := range counts {
		bucket := homeRFCBucket{Display: groupThousands(count), AllWidth: 100 * float64(count) / float64(must.Kept)}
		if name != rfcSegNotBuilt {
			bucket.BuiltWidth = 100 * float64(count) / float64(must.Built())
		}
		buckets[name] = bucket
	}
	return buckets
}

// homeRFCReportURL selects the RFCs behind the figures in the compliance report.
func homeRFCReportURL(metas map[string]rfc.Meta) string {
	var stems []string
	for stem := range metas {
		meta := metas[stem]
		if rfc.ImplementsRFC(stem, &meta) {
			stems = append(stems, stem)
		}
	}
	slices.Sort(stems)
	return versionPath("quality/rfc-compliance/") + "?rfc=" + strings.Join(stems, ",") + "#" + rfcListAnchor
}

// homeRFCBar prints both the colored segments and their accessible legend.
// Each shared count appears in the shipped legend. Only the additional
// category gets a legend entry under the all-requirements bar.
func homeRFCBar(lookup *factLookup, built bool) string {
	var track, legend textbuf.Buffer
	track.Str(`<div class="rfc-seg-figure"><div class="rfc-seg-bar" aria-hidden="true">`)
	legend.Str(`<ul class="rfc-seg-legend">`)
	widthField := ".all_width"
	if built {
		widthField = ".built_width"
	}
	for _, segment := range rfcBars.Must {
		additional := segment.Segment == rfcSegNotBuilt
		if built && additional {
			continue
		}
		key := "rfc.bars." + segment.Segment
		widthKey := key + widthField
		width := html.EscapeString(lookup.plain(widthKey))
		count := lookup.marked(key + ".display")
		track.Str(`<span class="rfc-seg rfc-seg-`).Str(segment.Segment).
			Str(`" data-segment="`).Str(segment.Segment).
			Str(`" title="`).Str(html.EscapeString(segment.Label)).
			Str(`" data-ze-stat-width="`).Str(widthKey).Str(`" style="width:`).Str(width).
			Str(`%"><span class="rfc-seg-count">`).Str(count).Str(`</span></span>`)
		if built || additional {
			legend.Str(`<li`).Str(homeRFCNonzero(lookup, key+".display")).
				Str(`><span class="rfc-seg-swatch rfc-seg-`).Str(segment.Segment).
				Str(`" aria-hidden="true"></span>`).Str(html.EscapeString(segment.Label)).
				Byte(' ').Str(count).Str(`</li>`)
		}
	}
	return track.Str("</div>").Str(legend.Str("</ul>").String()).Str("</div>").String()
}

// homeRFCNonzero keeps a zero count out of sight while allowing a newer
// snapshot to reveal it without regenerating the HTML.
func homeRFCNonzero(lookup *factLookup, key string) string {
	attribute := ` data-ze-stat-nonzero="` + key + `"`
	if lookup.plain(key) == "0" {
		return attribute + ` hidden aria-hidden="true"`
	}
	return attribute
}

// rfcHistoryArtifact is the RFC history file a build publishes with a view
// section. This file only reads it.
const rfcHistoryArtifact = "data/rfc/history.json"

// The subjects of the RFC history view the homepage card's markers name: the
// share of every MUST for Ze or the OS, and the share of the MUSTs for what Ze
// builds. Each holds an area and a line, the two paths of its graph on a
// 100 by 30 canvas, as countSparkline writes them.
const (
	rfcSubjectHome      = "home"
	rfcSubjectHomeAll   = rfcSubjectHome + ".all"
	rfcSubjectHomeBuilt = rfcSubjectHome + ".built"
)

// homeRFCShareGraphs answers the graph under each of the RFC card's two
// percentages, filled from the published RFC history view. Both are empty
// when the artifact holds no RFC history file, or its view holds no home
// subject: the card then shows no graph. A percentage whose line path is
// empty shows none either. A view that holds the subject and cannot answer
// one of its four paths is refused.
func homeRFCShareGraphs(output string) (every, built string, err error) {
	// refuse-by-default: guards renderHome -- a missing file means no build published an RFC history, and the card then draws no graph.
	_, err = os.Stat(filepath.Join(output, filepath.FromSlash(rfcHistoryArtifact)))
	if errors.Is(err, fs.ErrNotExist) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	published, err := readHistoryView(output, rfcHistoryArtifact)
	if err != nil {
		return "", "", err
	}
	// refuse-by-default: guards renderHome -- a view with no home subject publishes no graph for the card, which then draws none.
	if _, drawn := published.view[rfcSubjectHome]; !drawn {
		return "", "", nil
	}
	every, err = rfcShareGraph(published, rfcSubjectHomeAll)
	if err != nil {
		return "", "", err
	}
	built, err = rfcShareGraph(published, rfcSubjectHomeBuilt)
	if err != nil {
		return "", "", err
	}
	return every, built, nil
}

// rfcShareGraph answers one percentage's graph, filled from the view. A
// subject whose line path is empty has no day to draw (a history of fewer than
// two counted days), so it answers no graph and no frame, as a card with no
// history does. A subject the view cannot answer is refused.
func rfcShareGraph(published historyView, subject string) (string, error) {
	line, err := published.value(subject, "line")
	if err != nil {
		return "", err
	}
	// refuse-by-default: guards renderHome -- an empty line is a published history with nothing to draw, and the card then shows no frame.
	if line == "" {
		return "", nil
	}
	return published.fillHTML(rfcShareGraphMarkup(subject))
}

// rfcShareGraphMarkup writes one percentage's graph: the two paths of subject,
// marked as values of the RFC history view.
func rfcShareGraphMarkup(subject string) string {
	return `<div class="rfc-share-trend"` + historyFileHTML(rfcHistoryArtifact) + `>` +
		`<svg class="scenario-box-spark" viewBox="0 0 100 30" preserveAspectRatio="none" aria-hidden="true">` +
		`<path class="scenario-spark-area"` + historyAttributeHTML("d", subject, "area") + `></path>` +
		`<path class="scenario-spark-line"` + historyAttributeHTML("d", subject, "line") + `></path></svg></div>`
}
