// Design: website/AI.md -- each published drawn page has a producer of its name
// Related: drawn.go holds the pages and renders them.
package site

// The pages are set here, because some of them ask drawnLinks which pages there are.
func init() {
	drawnPages = allDrawnPages()
	for index := range drawnPages {
		page := &drawnPages[index]
		if page.Review {
			continue
		}
		// The home producer renders the front page, with the files that page shares with the site.
		if page.Name == frontName {
			continue
		}
		registerProducer(Producer{Name: page.Name, Render: page.publish})
	}
}
