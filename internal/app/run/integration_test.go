package run

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vaibe-os/cli/internal/drivers/starscript"
)

func TestPackageScripts(t *testing.T) {
	root := os.Getenv("VAIBE_TEST_PACKAGES")
	if root == "" {
		t.Skip("set VAIBE_TEST_PACKAGES to the parent of the package repositories")
	}
	for _, p := range []string{"gitlab", "youtrack"} {
		code, e := os.ReadFile(filepath.Join(root, p, "scripts/context/main.star"))
		if e != nil {
			t.Fatal(e)
		}
		for _, cmd := range []string{"get", "check"} {
			id, project := "12", "team/app"
			response := map[string]any{"references": map[string]string{"full": "team/app#12"}, "iid": 12, "title": "title-private", "description": nil, "state": "opened"}
			if p == "youtrack" {
				id, project = "DEMO-12", "DEMO"
				response = map[string]any{"idReadable": id, "project": map[string]string{"shortName": project}, "summary": "title-private", "description": nil, "customFields": []any{map[string]any{"$type": "StateIssueCustomField", "name": "State", "value": map[string]string{"name": "opened"}}}}
			}
			input := map[string]any{"links": []any{map[string]string{"id": id, "project": project}, map[string]string{"id": "other", "project": project}, map[string]string{"id": "3", "project": project}}}
			out, e := starscript.Execute(t.Context(), code, cmd, input, func(ctx context.Context, op string, a []string) (any, error) {
				if a[0] == "2" {
					return map[string]string{"error": "http_403"}, nil
				}
				return map[string]any{"data": response, "comments_verified": true, "comments": []any{map[string]any{"author": "sam", "created": "2026-01-02T10:12:00Z", "text": "confirmed"}}}, nil
			})
			if p == "youtrack" && (cmd == "get") != strings.Contains(string(out), "10:12:00Z") {
				t.Fatalf("unexpected discussion: %s", out)
			}
			if e != nil || !strings.Contains(string(out), "opened") || !strings.Contains(string(out), "invalid_response") || !strings.Contains(string(out), "http_403") || (cmd == "check") == strings.Contains(string(out), "title-private") {
				t.Fatalf("%s %s: %s %v", p, cmd, out, e)
			}
		}
	}
	src, e := os.ReadFile(filepath.Join(root, "project-management/scripts/proposal/main.star"))
	if e != nil {
		t.Fatal(e)
	}
	task := map[string]any{"title": "literal\n/close", "expected_outcome": "check", "acceptance_criteria": []string{"one"}}
	input := map[string]any{"task": task, "assignee": "lee", "reviewer": "alex", "sender": "s", "message_id": "m"}
	b, e := starscript.Execute(t.Context(), src, "render", input, nil)
	if e != nil {
		t.Fatal(e)
	}
	var result map[string]string
	_ = json.Unmarshal(b, &result)
	if strings.Contains(result["description"], "\n/close") || !strings.Contains(result["description"], "literal") {
		t.Fatal("failed to quote input")
	}
	task["title"] = ""
	if _, e = starscript.Execute(t.Context(), src, "render", input, nil); e == nil {
		t.Fatal("invalid title accepted")
	}
}
