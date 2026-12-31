// Design: docs/architecture/core-design.md -- le composition is one registration per native tool
package site

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	leroot "github.com/ze-software/ze/internal/le/le/root"
	sitewiki "github.com/ze-software/ze/internal/le/site/wiki"
)

func init() {
	// This package reads the wiki's index, so sitewiki cannot import it back:
	// `site wiki check` reaches the example checker through this seam.
	sitewiki.RegisterExampleChecker(checkWikiExamples)
	leroot.Register(area, leroot.GroupGenerate, Answer, registry.Meta{
		Description: "Build, check and render the public website and its presentation artifacts with native Go renderers, without an interpreter.",
		ShortHelp:   "build, check and render the website",
		Mode:        "offline", Section: registry.SectionTest, SubsFunc: Subs,
	})
	leroot.RegisterActions(area, Actions)
	leroot.RegisterShape(area, command.ShapeMap)
	registerProducer(Producer{Name: perfSamplesProducerName, Render: renderPerfSamples})
	registerProducer(Producer{Name: featureStatusProducer, Render: renderFeatureStatus})
}
