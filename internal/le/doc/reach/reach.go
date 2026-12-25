// Design: docs/architecture/le-tooling.md -- the public pages a change reaches
// Detail: ties.go -- why a page is tied to a change
// Detail: comparison.go -- the data file each comparison page renders
//
// Package docreach derives the public pages a change reaches. `./le doc pages
// list` and the news gate of `./le commit create` both call Derive, so the
// list an author reads and the pages a closure is asked about agree.
//
// It reads no disk and runs no git. Every fact comes in as a value, because the
// gate judges the tree a commit produces and the command judges the checkout.
package docreach

import (
	"cmp"
	"errors"
	"path"
	"slices"
	"strings"

	docindex "github.com/ze-software/ze/internal/le/doc/index"
	"github.com/ze-software/ze/internal/le/feature"
	sitewiki "github.com/ze-software/ze/internal/le/site/wiki"
)

// Input is the change, and the pages it is judged against.
type Input struct {
	// Changed is every path the change adds, edits or removes, from the
	// checkout root in slash form.
	Changed []string
	// Touched says which declarations the change reached in a changed Go file.
	// A changed file it does not hold ties its pages by the file alone.
	Touched map[string]Touched
	// Declarations is every feature declaration.
	Declarations []feature.Declaration
	// Named is the id of the feature the change is filed under, or "" when
	// nobody has named one yet.
	Named string
	// Published reports whether the website publishes a page. It compares whole
	// paths, so it never sees a #section.
	Published func(page string) bool
	// Documents holds the source links of the documentation trees, by the path
	// each names (docindex.ClaimsByPath).
	Documents map[string][]docindex.AnchorClaim
	// Website is the website-only and comparison pages.
	Website []docindex.WebsitePage
	// DataFiles maps a comparison page to the data file its tables come from
	// (ComparisonData).
	DataFiles map[string]string
	// Follows says which pages each wiki page follows.
	Follows []sitewiki.Follow
}

// Touched is what a change reached in one Go file.
type Touched struct {
	// Whole says the change reached every declaration: the file is new, gone
	// or unreadable, or the change is the file itself.
	Whole bool
	// Names is the declarations reached, as docindex.TouchedSymbolsIn answers
	// them.
	Names map[string]bool
}

// Answer is the pages a change reaches. A page is in one of Owed and ToRead,
// with all its ties.
type Answer struct {
	// Features is the features that hold the change, the one that holds most
	// of its files first.
	Features []Holder
	// NamedHoldsNone says Input.Named names a feature that holds no changed
	// path.
	NamedHoldsNone bool
	// Owed is the pages a closure answers for, by path.
	Owed []Page
	// ToRead is every other page tied to the change. The pages whose link names
	// a changed symbol come first.
	ToRead []Page
	// Wiki is the wiki pages that follow a page the change edited.
	Wiki []WikiPage
}

// Holder is one feature and how many changed paths its Components hold.
type Holder struct {
	Feature string `json:"feature"`
	Files   int    `json:"files"`
}

// Page is one public page of this repository.
type Page struct {
	Path string `json:"page"`
	// Changed says the change edited the page, or the data file it renders.
	Changed bool  `json:"changed"`
	Ties    []Tie `json:"ties"`
}

// WikiPage is one wiki page and the edited pages it follows.
type WikiPage struct {
	Path    string   `json:"page"`
	Follows []string `json:"follows"`
}

// found is one page while its ties are gathered.
type found struct {
	ties []Tie
	owed bool
}

// derivation gathers the pages of one Input.
type derivation struct {
	input   *Input
	changed []string
	pages   map[string]*found
}

// Derive answers the pages the change of input reaches. It refuses a Named
// feature that input declares nowhere, because nobody can say whether such a
// feature holds the change.
func Derive(input *Input) (Answer, error) {
	changed := slices.Clone(input.Changed)
	slices.Sort(changed)
	d := derivation{input: input, changed: slices.Compact(changed), pages: map[string]*found{}}

	answer := Answer{Features: d.features()}
	if input.Named != "" {
		index := slices.IndexFunc(input.Declarations, func(declaration feature.Declaration) bool { //nolint:gocritic // hugeParam: IndexFunc fixes the predicate's value signature
			return declaration.ID == input.Named
		})
		if index < 0 {
			return Answer{}, errors.New("feature " + input.Named + " has no declaration among those read")
		}
		if !slices.ContainsFunc(d.changed, func(changedPath string) bool {
			return len(feature.OwnersOf(input.Declarations[index:index+1], changedPath)) != 0
		}) {
			answer.NamedHoldsNone = true
		}
		d.addNamed(&input.Declarations[index])
	}
	d.addDocumentLinks()
	d.addWebsiteLinks()
	answer.Owed, answer.ToRead = d.groups()
	answer.Wiki = d.wiki()
	return answer, nil
}

// features ties the pages of each feature that holds a changed path, and
// answers those features. A path is asked about itself and never about its
// directory: OwnersOf answers a directory nobody holds with the features below
// it, and those do not hold the file.
func (d *derivation) features() []Holder {
	files := map[*feature.Declaration]int{}
	for _, changedPath := range d.changed {
		for _, owner := range feature.OwnersOf(d.input.Declarations, changedPath) {
			files[owner]++
			d.add(owner.Source, Tie{Kind: TieComponents, Feature: owner.ID, Path: closestComponent(owner, changedPath)}, false)
		}
	}
	holders := make([]Holder, 0, len(files))
	for owner, count := range files {
		holders = append(holders, Holder{Feature: owner.ID, Files: count})
		// Until a feature is named, any of them may be the one, so the pages
		// of each are owed.
		d.addDeclaredPages(owner, d.input.Named == "")
	}
	slices.SortFunc(holders, func(a, b Holder) int {
		if order := cmp.Compare(b.Files, a.Files); order != 0 {
			return order
		}
		return cmp.Compare(a.Feature, b.Feature)
	})
	return holders
}

// addNamed ties the pages of the feature the change is filed under, whether or
// not it holds any of the change.
func (d *derivation) addNamed(declaration *feature.Declaration) {
	d.add(declaration.Source, Tie{Kind: TieNamed, Feature: declaration.ID}, false)
	d.addDeclaredPages(declaration, true)
}

// addDeclaredPages ties the Page and Docs of one declaration.
func (d *derivation) addDeclaredPages(declaration *feature.Declaration, owed bool) {
	if page, _, _ := strings.Cut(declaration.Page, "#"); page != "" {
		d.add(page, Tie{Kind: TiePage, Feature: declaration.ID}, owed && d.input.Published(page))
	}
	for _, page := range declaration.Docs {
		d.add(page, Tie{Kind: TieDocs, Feature: declaration.ID}, owed && d.input.Published(page))
	}
}

// addDocumentLinks ties the pages of docs/ and features/ whose source link
// names a changed file. The other trees the links are read from (ai/) hold
// pages for agents, which are not public.
func (d *derivation) addDocumentLinks() {
	d.addLinks(d.input.Documents, func(page string) bool {
		return strings.HasPrefix(page, "docs/") || strings.HasPrefix(page, "features/")
	}, func(string) bool { return false })
}

// addWebsiteLinks ties the website-only and comparison pages. One that names a
// changed file, and that a visitor can open, is owed.
func (d *derivation) addWebsiteLinks() {
	d.addLinks(docindex.WebsiteClaimsByPath(d.input.Website), func(string) bool { return true }, d.input.Published)
}

// addLinks ties each public page whose source link names a changed path or the
// directory that path is directly in. A link to a directory says little about
// one file, so it never makes a page owed.
func (d *derivation) addLinks(claims map[string][]docindex.AnchorClaim, public, owed func(page string) bool) {
	for _, changedPath := range d.changed {
		for _, claim := range claims[changedPath] {
			if !public(claim.Doc) {
				continue
			}
			d.add(claim.Doc, d.linkTie(changedPath, claim.Symbols), owed(claim.Doc))
		}
		directory := path.Dir(changedPath)
		if directory == "." {
			continue
		}
		for _, claim := range slices.Concat(claims[directory], claims[directory+"/"]) {
			if public(claim.Doc) {
				d.add(claim.Doc, Tie{Kind: TieDirectory, Path: directory}, false)
			}
		}
	}
}

// linkTie answers the tie of one link to a changed file: by the symbols it
// names that the change reached, or by the file.
func (d *derivation) linkTie(changedPath string, claimed []string) Tie {
	touched := d.input.Touched[changedPath]
	reached := claimed
	if !touched.Whole {
		reached = docindex.ClaimedSymbolsTouched(claimed, touched.Names)
	}
	if len(reached) == 0 {
		return Tie{Kind: TieFile, Path: changedPath}
	}
	return Tie{Kind: TieSymbol, Path: changedPath, Symbols: slices.Clone(reached)}
}

// add records one tie of page. Several links of a page to one path are one
// tie, which names every symbol they reach.
func (d *derivation) add(page string, tie Tie, owed bool) {
	entry := d.pages[page]
	if entry == nil {
		entry = &found{}
		d.pages[page] = entry
	}
	entry.owed = entry.owed || owed
	for index := range entry.ties {
		if entry.ties[index].absorb(tie) {
			return
		}
	}
	entry.ties = append(entry.ties, tie)
}

// groups divides the pages, each into the one group its ties put it in.
func (d *derivation) groups() (owed, toRead []Page) {
	owed, toRead = []Page{}, []Page{}
	for name, entry := range d.pages {
		slices.SortFunc(entry.ties, compareTies)
		page := Page{Path: name, Changed: d.edited(name), Ties: entry.ties}
		if entry.owed {
			owed = append(owed, page)
			continue
		}
		toRead = append(toRead, page)
	}
	slices.SortFunc(owed, func(a, b Page) int { return cmp.Compare(a.Path, b.Path) })
	slices.SortFunc(toRead, func(a, b Page) int {
		if a.namesSymbol() != b.namesSymbol() {
			if a.namesSymbol() {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Path, b.Path)
	})
	return owed, toRead
}

// namesSymbol reports whether a link of the page names a changed symbol.
func (p Page) namesSymbol() bool {
	return slices.ContainsFunc(p.Ties, func(tie Tie) bool { return tie.Kind == TieSymbol })
}

// edited reports whether the change edited page, or the data file it renders:
// the tables of a comparison page are in that file.
func (d *derivation) edited(page string) bool {
	if slices.Contains(d.changed, page) {
		return true
	}
	data, renders := d.input.DataFiles[page]
	return renders && slices.Contains(d.changed, data)
}

// wiki answers the wiki pages that follow an edited page. Whether the website
// publishes that page plays no part: the wiki follows unpublished pages too.
func (d *derivation) wiki() []WikiPage {
	pages := []WikiPage{}
	for _, follow := range d.input.Follows {
		var edited []string
		for _, page := range follow.Follows {
			if slices.Contains(d.changed, page) {
				edited = append(edited, page)
			}
		}
		if len(edited) == 0 {
			continue
		}
		slices.Sort(edited)
		pages = append(pages, WikiPage{Path: follow.Page, Follows: slices.Compact(edited)})
	}
	slices.SortFunc(pages, func(a, b WikiPage) int { return cmp.Compare(a.Path, b.Path) })
	return pages
}

// closestComponent answers the Components entry by which owner holds
// changedPath: the longest of those that hold it when asked alone, which is
// the one OwnersOf chose.
func closestComponent(owner *feature.Declaration, changedPath string) string {
	closest := ""
	for _, component := range owner.Components {
		if len(component) <= len(closest) {
			continue
		}
		if len(feature.OwnersOf([]feature.Declaration{{Components: []string{component}}}, changedPath)) != 0 {
			closest = component
		}
	}
	return closest
}
