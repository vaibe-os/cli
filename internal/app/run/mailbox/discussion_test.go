//go:build linux || darwin

package mailbox

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"vaibe-os/cli/internal/adapters/repository"
)

type memoryThread struct{ q []repository.Question }

func (f *memoryThread) List(context.Context) ([]repository.Question, error) { return f.q, nil }

func (f *memoryThread) Ask(_ context.Context, id, assignee int, text string) (string, error) {
	if text != "Адрес?" {
		return "", invalid
	}
	key := fmt.Sprint(id)
	f.q = append(f.q, repository.Question{Note: id, Assignee: assignee, ID: key, State: "delivered"})
	return key, nil
}

func (f *memoryThread) Answer(context.Context, repository.Question) (string, error) {
	return "/medicine/\n/close\n```", nil
}

func (f *memoryThread) Mark(_ context.Context, q repository.Question) error {
	for i, v := range f.q {
		if q.ID == v.ID {
			f.q[i].Published = true
			return nil
		}
	}
	return invalid
}

func TestDiscussionRecovery(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(fmt.Sprintf("manual=%v", manual), func(t *testing.T) {
			ctx := t.Context()
			g := &service{origin: "https://gitlab.example", secret: "scoped-credential", id: 12}
			d := delivery{session: &session{git: g}, branch: "mailbox/a/b", previous: 8}
			a := destination{bot: 1, user: 2, reviewer: 3}
			user := func(id int) obj { return obj{"id": float64(id)} }
			m := obj{"iid": 8, "source_project_id": 12, "target_project_id": 12, "author": user(1), "source_branch": d.branch, "target_branch": "main", "state": "opened", "reviewers": []obj{user(3)}, "assignees": []obj{user(2)}, "labels": []string{}}
			note := func(id, author int, body string) obj {
				return obj{"id": id, "author": user(author), "body": body, "system": false, "created_at": "now", "updated_at": "now"}
			}
			ask := "@vaibe-os уточнить\nАдрес?"
			notes := []obj{note(1, 2, "внутреннее обсуждение"), note(2, 4, ask), note(3, 2, ask), note(4, 2, ask), note(5, 2, ask), note(6, 2, ask)}
			notes[4]["internal"] = true
			notes[5]["updated_at"] = "later"
			writes := 0
			g.transport = round(func(r *http.Request) (*http.Response, error) {
				var result any
				path := g.project() + "/merge_requests/8"
				switch r.Method + " " + r.URL.Path {
				case "GET " + path:
					result = m
				case "GET " + path + "/notes":
					result = notes
				case "PUT " + path:
					var change obj
					if json.NewDecoder(r.Body).Decode(&change) != nil {
						t.Fatal("empty patch")
					}
					if change["add_labels"] == waiting {
						m["labels"] = []string{waiting}
						m["assignees"] = []obj{}
					} else if change["remove_labels"] == waiting {
						m["labels"] = []string{}
						if change["assignee_ids"] != nil {
							if manual {
								t.Fatal("overrode human")
							}
							m["assignees"] = []obj{user(2)}
						}
					} else {
						t.Fatal(change)
					}
					result = m
				case "POST " + path + "/notes":
					var post obj
					_ = json.NewDecoder(r.Body).Decode(&post)
					if strings.Contains(field(post, "body"), "\n/close") {
						t.Fatal("unsafe answer")
					}
					writes++
					result = note(20+writes, 1, field(post, "body"))
					notes = append(notes, result.(obj))
					if writes == 1 {
						return nil, io.ErrUnexpectedEOF
					}
				default:
					t.Fatal(r.URL)
				}
				b, _ := json.Marshal(result)
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
			})
			f := &memoryThread{}
			scan := func() {
				if e := d.syncNotes(ctx, a, f); e != nil {
					t.Fatal(e)
				}
			}
			scan()
			scan()
			if len(f.q) != 2 || len(m["assignees"].([]obj)) != 0 || len(m["labels"].([]string)) != 1 {
				t.Fatal(m, f)
			}
			f.q[1].Answer = "later"
			if d.syncNotes(ctx, a, f) == nil {
				t.Fatal("expected interruption")
			}
			scan()
			if writes != 1 || len(m["labels"].([]string)) != 1 {
				t.Fatal("lost waiting state or duplicated answer")
			}
			if manual {
				m["assignees"] = []obj{user(4)}
			}
			f.q[0].Answer = "earlier"
			scan()
			scan()
			if writes != 2 || len(m["labels"].([]string)) != 0 || len(m["assignees"].([]obj)) != 1 || !f.q[0].Published || !f.q[1].Published {
				t.Fatal(m, f)
			}
			m["state"] = "closed"
			notes = append(notes, note(8, 2, ask))
			scan()
			if len(f.q) != 2 {
				t.Fatal("closed MR")
			}
		})
	}
}
