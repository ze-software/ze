// Design: docs/architecture/site-facts.md -- the homepage's binary map and requirement squares
// Detail: website/assets/js/home-visuals.js draws both from the files named here.
// Related: home_rfc.go -- the percentages and bars the squares sit under
// Related: rfcdata.go -- the per-RFC files the squares are counted from
package site

import (
	"encoding/json"
	"fmt"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/rfc"
	sitebinary "github.com/ze-software/ze/internal/le/site/binary"
)

// homeVisualsScript draws both, and is published with every other script.
const homeVisualsScript = "home-visuals.js"

// homeBinaryMapFile and homeLeMapFile are the committed maps of the Ze binary
// and of le, staged unchanged.
const (
	homeBinaryMapFile = "data/" + sitebinary.DataFile
	homeLeMapFile     = "data/" + sitebinary.LeDataFile
)

// homeRFCSquaresFile holds, in one small file, the counts the squares draw. The
// page would otherwise fetch data/rfc/ file by file, one request per RFC.
const homeRFCSquaresFile = "data/rfc-squares.json"

// homeRFCSquares is that file. Counts holds one number per segment, in the
// order of Segments, which is the order of the bars.
type homeRFCSquares struct {
	Segments []string         `json:"segments"`
	RFCs     []homeRFCCounted `json:"rfcs"`
}

type homeRFCCounted struct {
	Stem   string `json:"stem"`
	Title  string `json:"title"`
	Counts []int  `json:"counts"`
}

// homeBinarySize answers the size of the compiled code one binary map
// draws, in whole decimal megabytes.
func homeBinarySize(source, name string) (string, error) {
	file, err := sitebinary.Read(source, name)
	if err != nil {
		return "", err
	}
	const megabyte = 1_000_000
	var text textbuf.Buffer
	return text.Uint((file.Tree.Total() + megabyte/2) / megabyte).Str(" MB").String(), nil
}

// writeHomeRFCSquares writes the squares of every RFC Ze implements whose
// requirement list was reviewed, from the same data as the per-RFC files. It
// refuses an RFC whose segments do not add up to its requirements, which would
// draw a different number of squares from the number the card states.
func writeHomeRFCSquares(output string, data *rfcData) error {
	squares := homeRFCSquares{RFCs: []homeRFCCounted{}}
	for _, segment := range data.index.Bars.Must {
		squares.Segments = append(squares.Segments, segment.Segment)
	}
	for position := range data.stems {
		stem := &data.stems[position]
		if !rfc.IsRFC(stem.Stem) {
			continue
		}
		if !stem.Implemented {
			continue
		}
		if stem.Must == nil { // nobody has reviewed its requirement list yet
			continue
		}
		if stem.Must.Kept == 0 {
			continue
		}
		bySegment := map[string]int{
			rfcSegZeProven: stem.Must.ZeProven, rfcSegOSVerified: stem.Must.OSVerified,
			rfcSegProofPending: stem.Must.ProofPending, rfcSegOSGap: stem.Must.OSGap,
			rfcSegExclusionUnchecked: stem.Must.ExclusionUnchecked, rfcSegNotAssessed: stem.Must.NotAssessed,
			rfcSegNotBuilt: stem.Must.NotBuilt,
		}
		counted, total := homeRFCCounted{Stem: stem.Stem, Title: stem.Title}, 0
		for _, segment := range squares.Segments {
			counted.Counts = append(counted.Counts, bySegment[segment])
			total += bySegment[segment]
		}
		if total != stem.Must.Kept {
			return fmt.Errorf("the MUST bar's segments hold %d requirements of %s and its file states %d; give every segment of rfcBars its count in writeHomeRFCSquares",
				total, stem.Stem, stem.Must.Kept)
		}
		squares.RFCs = append(squares.RFCs, counted)
	}
	content, err := json.Marshal(&squares)
	if err != nil {
		return err
	}
	return writeNamedArtifact(output, homeRFCSquaresFile, string(content)+"\n")
}
