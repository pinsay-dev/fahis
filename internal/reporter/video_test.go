package reporter

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/runner"
)

func videoRecord(video bool) *Record {
	tr := passedT()
	tr.Artifacts = []runner.Artifact{{ArtifactID: "art_vid", MimeType: "video/mp4", SHA256: strings.Repeat("cd", 32), Size: 2048, Kind: "video", Path: "videos/video-1.mp4"}}
	r := run(tr)
	r.Privacy = runner.Privacy{Screenshots: "off", Video: video}
	return BuildRecord(r)
}

func TestHTMLVideoNotRedactedSentence(t *testing.T) {
	for lang, want := range map[i18n.Lang]string{i18n.EN: "Video is not redacted.", i18n.AR: "الفيديو غير منقّح."} {
		on, err := RenderHTML(videoRecord(true), RenderOptions{Lang: lang})
		if err != nil {
			t.Fatal(err)
		}
		s := string(on)
		for _, w := range []string{want, "videos/video-1.mp4", strings.Repeat("cd", 32)} {
			if !strings.Contains(s, w) {
				t.Errorf("%s: missing %q", lang, w)
			}
		}
		if strings.Contains(s, "<video") {
			t.Errorf("%s: no inline player", lang)
		}
		off, _ := RenderHTML(videoRecord(false), RenderOptions{Lang: lang})
		if strings.Contains(string(off), want) {
			t.Errorf("%s: sentence shown with video off", lang)
		}
	}
}
