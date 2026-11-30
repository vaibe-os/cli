package repository

import (
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/yuin/goldmark"

	"vaibe-os/cli/internal/entity"
)

func TestInspectMarkdownLinksReportsBrokenPath(t *testing.T) {
	tree := fstest.MapFS{
		"docs/linked page.md": {Data: []byte("# Linked page\n")},
	}
	body := "[Existing](linked%20page.md#section)\n" +
		"[External](https://example.com)\n" +
		"[Broken](missing.md)\n" +
		"~~~md\n[Example](also-missing.md)\n~~~\n"
	f := findings{guard: entity.Guard{ID: "internal-links", Severity: "error"}}
	err := inspectMarkdownLinks(tree, goldmark.DefaultParser(), "docs/current.md", []byte(body), "internal-links", time.Time{}, &f)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.items) != 1 || f.items[0].Path != "docs/current.md" || !strings.HasSuffix(f.items[0].Message, ": missing.md") {
		t.Errorf("findings = %+v, want only the broken local link", f.items)
	}
}

func TestCheckReferenceDate(t *testing.T) {
	today := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ name, header, message string }{
		{"recent", "references_checked: '2026-10-01'\n", ""},
		{"stale", "references_checked: '2025-01-01'\n", "more than 18 months ago"},
		{"future", "references_checked: '2026-12-02'\n", "in the future"},
		{"unquoted", "references_checked: 2026-10-01\n", "quoted references_checked date"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := findings{guard: entity.Guard{ID: "reference-freshness", Severity: "warning"}}
			checkReferenceDate("references/example.md", []byte("---\n"+tc.header+"---\n"), today, &f)
			if tc.message == "" {
				if len(f.items) != 0 {
					t.Errorf("unexpected findings: %+v", f.items)
				}
			} else if len(f.items) != 1 || !strings.Contains(f.items[0].Message, tc.message) {
				t.Errorf("findings = %+v, want %q", f.items, tc.message)
			}
		})
	}
}
