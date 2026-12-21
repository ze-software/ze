// Design: docs/contributing/gh-pages.md -- the nightly word of a homepage review render, and the check that refuses its homepage
// Related: home.go -- nightlyBaseURL, the nightly base every other render names
// Related: buildproducer.go -- buildProducers, the only render that takes the word
// Related: lgreplay_check.go -- checkLGReplay, the refusal checkNightlyBase is modeled on

package site

import (
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/ze-software/ze/internal/core/opererr"
)

// keywordNightly names, on a producer render of the homepage, the nightly base
// its start card names in place of nightlyBaseURL, for that render only. A lab
// build under review is published into ../gh-pages/tmp/nightly/, which
// website/serve-website.sh serves on its second listener, and this word points
// the homepage at it. A full build refuses the word.
const keywordNightly = "nightly"

const (
	// nightlyReviewCommand is the render that names a review base.
	nightlyReviewCommand = "./le --name session site build producer " + homeProducerName + " " + keywordNightly + " https://<host>:8445/"
	// nightlyRestoreCommand renders the declared base again.
	nightlyRestoreCommand = "./le site build"
)

// The start button of the homepage's router lab (homebody.go) carries the base
// the page loads the lab from. The check reads these two marks from the built
// page; TestReviewRenderNamesTheReviewNightly renders the homepage and checks
// it, so a template that spells them otherwise turns that test red.
const (
	nightlyStartID  = "router-lab-start"
	nightlyBaseMark = "data-nightly-base"
)

// namedReviewNightly answers the review base a producer run names with the nightly
// word, after refusing a run that does not render the homepage and a value
// that is no base the page can load from.
func namedReviewNightly(options producerBuildOptions) (string, error) {
	if options.Nightly == "" {
		// refuse-by-default: guards Paths.nightlyBase -- the run names no review base, so the homepage names nightlyBaseURL
		return "", nil
	}
	if !slices.Contains(options.Producers, homeProducerName) {
		return "", opererr.New("nightly names the base the homepage loads the router lab from, and this run does not render the homepage",
			"Only the homepage names a nightly base, so the word would change nothing. Name the homepage producer with it",
			nightlyReviewCommand)
	}
	return reviewNightlyBase(options.Nightly)
}

// reviewNightlyBase answers the nightly base the value of the nightly word
// names. It refuses anything but an absolute https address that ends with "/",
// written as url.URL writes it: the homepage imports the lab's script from
// that address, joins router-lab/ and ze/ to it, and writes it into an HTML
// attribute.
func reviewNightlyBase(text string) (string, error) {
	address, err := url.Parse(text)
	if err != nil {
		return "", nightlyBaseRefusal(text, "it is not a URL ("+err.Error()+")")
	}
	if address.Scheme != httpsScheme {
		return "", nightlyBaseRefusal(text, "it is not an https address")
	}
	if address.Host == "" {
		return "", nightlyBaseRefusal(text, "it names no host")
	}
	if address.User != nil {
		return "", nightlyBaseRefusal(text, "it carries a user name")
	}
	if address.RawQuery != "" {
		return "", nightlyBaseRefusal(text, "it carries a query")
	}
	if address.ForceQuery {
		return "", nightlyBaseRefusal(text, "it carries a query")
	}
	if address.Fragment != "" {
		return "", nightlyBaseRefusal(text, "it carries a fragment")
	}
	if !strings.HasSuffix(address.Path, "/") {
		return "", nightlyBaseRefusal(text, "it does not end with /")
	}
	if written := address.String(); written != text {
		return "", nightlyBaseRefusal(text, "it is not written as a URL is written, which is "+strconv.Quote(written))
	}
	return text, nil
}

// nightlyBaseRefusal is the refusal of a nightly value that is no base the
// homepage can load the router lab from.
func nightlyBaseRefusal(text, reason string) error {
	return opererr.New("nightly "+strconv.Quote(text)+" is not a base the homepage can load the router lab from: "+reason,
		"The homepage imports the router lab's script and image from that address and joins router-lab/ and ze/ to it. "+
			"Give the https address of the review server's nightly listener, ending with /",
		nightlyReviewCommand)
}

// nightlyOnAFullBuild is the refusal of the nightly word on a full build.
func nightlyOnAFullBuild() error {
	return opererr.New("nightly is only for a producer render of the homepage, and this is a full build",
		"A full build makes the site for publication, and a published homepage loads the router lab from the published nightly site "+
			nightlyBaseURL+". Render the homepage alone to review a lab build",
		nightlyReviewCommand)
}

// nightlyMarks is what the built homepage states about the nightly base it
// loads the router lab from.
type nightlyMarks struct {
	// startCard says the page holds the lab's start button.
	startCard bool
	// bases is every value of a nightly base mark, in page order.
	bases []string
}

// checkNightlyBase judges the nightly base the artifact's homepage names, from
// the marks of its start card: a producer render with the nightly word names a
// lab build under review, and this is where such a homepage is refused for
// publication. It refuses each base other than nightlyBaseURL, and a start
// card that names no base, which a review base would pass unseen.
//
// An artifact without the homepage, and a homepage without the start card,
// name no base: there is nothing to refuse, and the answer is no refusal.
func checkNightlyBase(paths Paths) ([]artifactRefusal, error) {
	page, err := os.ReadFile(filepath.Join(paths.Output, filepath.FromSlash(homeDest))) //nolint:gosec // a site check reads the artifact it was pointed at
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	marks, err := homeNightlyMarks(string(page))
	if err != nil {
		return nil, err
	}
	if len(marks.bases) == 0 {
		if !marks.startCard {
			return nil, nil
		}
		return []artifactRefusal{{
			Problem: "The homepage (" + homeDest + ") does not say which nightly site its router lab loads from, so it cannot be checked",
			Why: "The page was built before the start card named its nightly base, so a review base would pass unseen. " +
				"Build the site again",
			Fix: nightlyRestoreCommand,
		}}, nil
	}
	var refusals []artifactRefusal
	for _, base := range marks.bases {
		if base == nightlyBaseURL {
			continue
		}
		refusals = append(refusals, artifactRefusal{
			Problem: "The homepage (" + homeDest + ") loads its router lab from " + strconv.Quote(base) +
				", not from the published nightly site " + nightlyBaseURL + ", so this site is not ready to publish",
			Why: "A producer render with the nightly word points the homepage at a lab build under review. " +
				"Published, every visitor's browser would import the lab's script from that address. " +
				"A full build names the published nightly site again",
			Fix: nightlyRestoreCommand,
		})
	}
	return refusals, nil
}

// homeNightlyMarks reads the nightly marks from one built homepage. The loop
// ends at the end of the page, which bounds it.
func homeNightlyMarks(page string) (nightlyMarks, error) {
	var marks nightlyMarks
	tokenizer := xhtml.NewTokenizer(strings.NewReader(page))
	for {
		kind := tokenizer.Next()
		if kind == xhtml.ErrorToken {
			if errors.Is(tokenizer.Err(), io.EOF) {
				return marks, nil
			}
			return nightlyMarks{}, tokenizer.Err()
		}
		if kind != xhtml.StartTagToken {
			if kind != xhtml.SelfClosingTagToken {
				continue
			}
		}
		for _, attribute := range tokenizer.Token().Attr {
			if attribute.Key == nightlyBaseMark {
				marks.bases = append(marks.bases, attribute.Val)
			}
			if attribute.Key != "id" {
				continue
			}
			if attribute.Val == nightlyStartID {
				marks.startCard = true
			}
		}
	}
}
