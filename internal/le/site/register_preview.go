// Design: website/AI.md -- a new page is reviewed at its own address before it replaces one
// Related: preview.go holds the pages and renders them.
package site

func init() {
	registerProducer(Producer{Name: previewProducerName, Render: renderPreviews, OnRequest: true})
}
