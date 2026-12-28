package simulator

import (
	"os"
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
	if problems := pageProblems([]byte(`{"status"` + sample)); len(problems) > 0 {
		t.Error(problems)
	}
	for kind := range filled {
		if kind != "timeline" && kind != "lanes" && !strings.Contains(string(guide), "`"+kind+"`") {
			t.Errorf("the guide has no %s", kind)
		}
	}
}
