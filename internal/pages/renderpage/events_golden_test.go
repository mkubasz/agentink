package renderpage_test

import (
	"testing"

	"github.com/mkubasz/agentink/internal/pages/renderpage"
	"github.com/mkubasz/agentink/internal/platform/eventgolden"
)

func TestGolden_PageRendered(t *testing.T) {
	t.Parallel()

	eventgolden.Check(t, "events/pages/v1/page-rendered", "page-rendered", renderpage.Rendered{
		QuestionID: "01JBQ4P9V7G3ZK8XW2M5N6C7D8", QuestionRev: 1, PageID: "01JBQ4PB2D6G0J3K4M5N6P7Q8R",
		PageDir: "pages/01JBQ4PB2D6G0J3K4M5N6P7Q8R", PDF: "page.pdf", Zones: "zones.json", Device: "supernote-a5x",
	})
}
