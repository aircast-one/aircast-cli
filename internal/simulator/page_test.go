package simulator

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestThePageInTheGuideForAIsCanBeDrawn(t *testing.T) {
	guide, err := os.ReadFile("../scaffold/template/AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	_, sample, found := strings.Cut(string(guide), "```json\n{\"status\"")
	if !found {
		t.Fatal("the guide has no page")
	}
	sample, _, _ = strings.Cut(sample, "```")
	if problems := pageProblems([]byte(`{"status"`+sample), false); len(problems) > 0 {
		t.Error(problems)
	}
	_, watch, found := strings.Cut(string(guide), "```json\n{\"sections\"")
	if !found {
		t.Fatal("the guide has no watch page")
	}
	watch, _, _ = strings.Cut(watch, "```")
	if problems := pageProblems([]byte(`{"sections"`+watch), true); len(problems) > 0 {
		t.Error(problems)
	}
	for kind := range filled {
		if kind != "timeline" && kind != "lanes" && !strings.Contains(string(guide), "`"+kind+"`") {
			t.Errorf("the guide has no %s", kind)
		}
	}
}

func TestAPictureNeedsAPathOfTheExtension(t *testing.T) {
	refused := []string{"sections[0].blocks[0]: picture needs path, like /picture.jpg"}
	for name, c := range map[string]struct {
		block string
		want  []string
	}{
		"its own":        {`{"type": "picture", "path": "/picture.jpg", "text": "What the camera sees"}`, nil},
		"without a path": {`{"type": "picture", "text": "What the camera sees"}`, refused},
		"from elsewhere": {`{"type": "picture", "path": "https://example.com/a.jpg"}`, refused},
	} {
		t.Run(name, func(t *testing.T) {
			got := pageProblems([]byte(`{"status": {}, "sections": [{"blocks": [`+c.block+`]}]}`), false)
			if !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
