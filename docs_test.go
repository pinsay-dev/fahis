package fahis_test

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/docs"
)

func TestEmbeddedDocsHaveCoreTopics(t *testing.T) {
	for _, lang := range []string{"en", "ar"} {
		for _, name := range []string{"yaml-tests", "mcp", "quick-start", "testingbot", "fahis-planner", "fahis-generator", "fahis-healer"} {
			text, err := docs.Get(fahis.Docs, name, lang)
			if err != nil || strings.TrimSpace(text) == "" {
				t.Errorf("%s/%s: %v", lang, name, err)
			}
		}
	}
}
