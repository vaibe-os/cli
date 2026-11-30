package harness

import (
	"strings"
	"testing"
)

func TestRenderConditionsPreservesFencedExamples(t *testing.T) {
	body := "<!-- IF harness == cursor -->\n" +
		"~~~md\n<!-- ELSE -->\n~~~\n" +
		"<!-- IF harness == kilo -->\nKilo only\n<!-- ELSE -->\nCursor only\n<!-- ENDIF -->\n" +
		"<!-- ELSE -->\nFallback\n<!-- ENDIF -->\n"
	for harness, want := range map[string]string{
		"cursor": "~~~md\n<!-- ELSE -->\n~~~\nCursor only\n",
		"kilo":   "Fallback\n",
	} {
		t.Run(harness, func(t *testing.T) {
			got, err := renderConditions([]byte(body), harness)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != want {
				t.Errorf("rendered = %q, want %q", got, want)
			}
		})
	}
}

func TestRenderConditionsReportsUnclosedDirective(t *testing.T) {
	_, err := renderConditions([]byte("Title\n<!-- IF harness == cursor -->\n"), "cursor")
	if err == nil || !strings.Contains(err.Error(), "line 2: IF has no matching ENDIF") {
		t.Errorf("got %v, want an unmatched IF at line 2", err)
	}
}
