package mailbox

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/app/network"
	"vaibe-os/cli/internal/entity"
)

const waiting = "Ожидает уточнения"

type thread interface {
	Ask(context.Context, int, int, string) (string, error)
	List(context.Context) ([]repository.Question, error)
	Answer(context.Context, repository.Question) (string, error)
	Mark(context.Context, repository.Question) error
}

func (d *delivery) discuss(ctx context.Context) (obj, error) {
	script := d.scripts[d.provider]["mr"]
	if script.Core || script.Package != d.provider || script.Name != "mr" {
		return nil, invalid
	}
	return execute(ctx, script, "discuss", obj{"source_branch": d.branch}, func(ctx context.Context, op string, args []string) (any, error) {
		if op != "discuss" || len(args) != 0 || d.published {
			return nil, invalid
		}
		d.published = true
		if d.check(ctx) != nil {
			return nil, invalid
		}
		_, user, e := d.read(ctx, d.header)
		if e != nil {
			return nil, e
		}
		d.user = user
		auth, e := d.authorize(ctx, user)
		if e != nil {
			return nil, e
		}
		t, e := network.OpenDiscussion(d.root, d.instance, entity.MessageRef{Sender: d.sender, ID: d.id}, field(sub(d.header, "team_address"), "member_id"))
		if e != nil {
			return nil, e
		}
		defer t.Close()
		return obj{"ok": true}, d.syncNotes(ctx, auth, t)
	})
}

func (g *service) notes(ctx context.Context, path string) ([]obj, error) {
	var notes []obj
	for page := 1; ; page++ {
		data, e := g.request(ctx, fmt.Sprintf("%s/notes?sort=asc&order_by=created_at&per_page=20&page=%d", path, page), nil)
		rows, ok := data.([]any)
		if e != nil || !ok {
			return nil, invalid
		}
		for _, row := range rows {
			note, ok := row.(obj)
			if !ok || number(note, "id") == 0 {
				return nil, invalid
			}
			notes = append(notes, note)
		}
		if len(rows) < 20 {
			return notes, nil
		}
	}
}

// Only an explicit first line, written by the authorized assignee, can
// transfer a comment. A system note, quoted command or edit is not consent.
func questionText(note obj, user int) string {
	if note["system"] != false || note["internal"] == true || note["confidential"] == true || number(sub(note, "author"), "id") != user || note["created_at"] != note["updated_at"] {
		return ""
	}
	first, body, ok := strings.Cut(field(note, "body"), "\n")
	if !ok || strings.TrimSpace(first) != "@vaibe-os уточнить" {
		return ""
	}
	return strings.TrimSpace(body)
}

func (d *delivery) review(ctx context.Context, path string, a destination) (obj, error) {
	m := d.git.get(ctx, path)
	if number(m, "iid") != d.previous || number(m, "source_project_id") != d.git.id || number(m, "target_project_id") != d.git.id || m["source_branch"] != d.branch || m["target_branch"] != "main" || number(sub(m, "author"), "id") != a.bot {
		return nil, invalid
	}
	if m["state"] == "closed" || m["state"] == "merged" {
		return nil, nil
	}
	if m["state"] != "opened" || !only(list(m, "reviewers"), a.reviewer) {
		return nil, invalid
	}
	return m, nil
}

func (d *delivery) syncNotes(ctx context.Context, a destination, t thread) error {
	g := d.git
	path := fmt.Sprintf("%s/merge_requests/%d", g.project(), d.previous)
	m, e := d.review(ctx, path, a)
	if e != nil || m == nil {
		return e
	}
	qs, e := t.List(ctx)
	if e != nil {
		return e
	}
	assigned := only(list(m, "assignees"), a.user)
	marked := slices.Contains(list(m, "labels"), any(waiting))
	if len(qs) == 0 && !assigned {
		return nil
	}
	notes, e := g.notes(ctx, path)
	if e != nil {
		return e
	}
	known := map[int]bool{}
	for _, q := range qs {
		if !q.Published && q.Assignee != a.user {
			return invalid
		}
		known[q.Note] = true
	}
	// The original recipient is trusted only while assigned or waiting for a reply.
	if assigned || (len(qs) > 0 && marked && len(list(m, "assignees")) == 0) {
		for _, n := range notes {
			id := number(n, "id")
			if known[id] {
				continue
			}
			text := questionText(n, a.user)
			if text == "" {
				continue
			}
			if _, e = t.Ask(ctx, id, a.user, text); e != nil {
				return e
			}
			known[id] = true
		}
	}
	if len(known) == 0 {
		return nil
	}
	qs, e = t.List(ctx)
	if e != nil {
		return e
	}
	pending, failed := false, false
	var finish []repository.Question
	for _, q := range qs {
		if q.Published {
			continue
		}
		if q.Answer == "" && (q.State == entity.Rejected || q.State == entity.Expired) {
			failed = true
			pending = true
			continue
		}
		if q.Answer == "" {
			pending = true
			continue
		}
		marker := fmt.Sprintf("<!-- vaibe-answer:%s -->", q.ID)
		found := false
		for _, note := range notes {
			if number(sub(note, "author"), "id") == a.bot && strings.HasPrefix(field(note, "body"), marker+"\n") {
				found = true
				break
			}
		}
		if !found {
			answer, e := t.Answer(ctx, q)
			if e != nil {
				return e
			}
			body := fmt.Sprintf("%s\n**Ответ отправителя на вопрос %d**\n\n", marker, q.Note) + literalBlock(answer)
			if utf8.RuneCountInString(body) > 1000000 {
				return invalid
			}
			current, e := d.review(ctx, path, a)
			if e != nil || current == nil {
				return invalid
			}
			data, e := g.request(ctx, path+"/notes", obj{"body": body})
			note, _ := data.(obj)
			if e != nil || number(sub(note, "author"), "id") != a.bot || note["body"] != body {
				return invalid
			}
		}
		finish = append(finish, q)
	}
	if !pending && len(finish) == 0 {
		return nil
	}
	m, e = d.review(ctx, path, a)
	if e != nil || m == nil {
		return invalid
	}
	marked = slices.Contains(list(m, "labels"), any(waiting))
	change := obj{}
	if pending && !marked && only(list(m, "assignees"), a.user) {
		change["add_labels"] = waiting
		change["assignee_ids"] = []int{}
	} else if !pending && marked {
		change["remove_labels"] = waiting
		if len(list(m, "assignees")) == 0 {
			change["assignee_ids"] = []int{a.user}
		}
	}
	if len(change) > 0 {
		if _, set := change["assignee_ids"]; set && d.user != "" && g.user(ctx, d.user, false) != a.user {
			return invalid
		}
		data, e := g.request(ctx, path, change)
		updated, _ := data.(obj)
		if e != nil || number(updated, "iid") != d.previous || slices.Contains(list(updated, "labels"), any(waiting)) != pending {
			return invalid
		}
		if _, changed := change["assignee_ids"]; changed && (pending && len(list(updated, "assignees")) > 0 || !pending && !only(list(updated, "assignees"), a.user)) {
			return invalid
		}
	}
	for _, q := range finish {
		if e = t.Mark(ctx, q); e != nil {
			return e
		}
	}
	if failed {
		return invalid
	}
	return nil
}

// Fencing and indenting every line prevents user text from becoming GitLab
// quick actions, mentions, or a prematurely terminated Markdown block.
func literalBlock(text string) string {
	return "```text\n    " + strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n", "\n    ") + "\n```"
}
