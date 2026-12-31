package site

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// VALIDATES: the film slide links to the film on YouTube and shows a picture
// served from the site, and the published page asks YouTube for nothing.
// PREVENTS: a YouTube frame, script or picture that loads before the reader
// presses play, which the slide says does not happen.
func TestHomepageFilmLoadsNothingFromYouTubeBeforePlay(t *testing.T) {
	page, _ := renderHomeFixture(t)
	_, after, found := strings.Cut(page, `id="film"`)
	if !found {
		t.Fatal("the homepage has no film slide")
	}
	slide, _, _ := strings.Cut(after, "</section>")
	for _, want := range []string{
		`href="https://www.youtube.com/watch?v=fHR7_jaz3ew"`,
		`data-film="fHR7_jaz3ew"`,
		`src="assets/meet-ze.webp"`,
	} {
		if !strings.Contains(slide, want) {
			t.Errorf("the film slide lacks %s", want)
		}
	}
	if !strings.Contains(page, `href="#film"`) {
		t.Error("the opening has no link to the film")
	}
	for _, host := range []string{"youtube.com", "youtube-nocookie.com", "ytimg.com"} {
		for _, attribute := range []string{"src", "srcset", "data-src"} {
			for _, scheme := range []string{"https://", "https://www.", "https://i.", "//www."} {
				if loaded := attribute + `="` + scheme + host; strings.Contains(page, loaded) {
					t.Errorf("the homepage loads %s before the reader presses play", loaded)
				}
			}
		}
	}
	if _, err := os.Stat(filepath.Join(repositoryRoot(t), "website", "assets", "meet-ze.webp")); err != nil {
		t.Errorf("the picture of the film is missing: %v", err)
	}
}
