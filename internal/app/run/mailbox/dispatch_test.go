//go:build linux || darwin

package mailbox

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"vaibe-os/cli/internal/entity"
)

// Load the actual installed package sources for cross-repository tests.
func attachScripts(t *testing.T, s *session) {
	t.Helper()
	workspace := os.Getenv("VAIBE_TEST_PACKAGES")
	if workspace == "" {
		t.Skip("set VAIBE_TEST_PACKAGES to the parent of the repositories")
	}
	s.provider = "gitlab"
	s.scripts = map[string]map[string]entity.Script{}
	for _, spec := range [][]string{{"core", "mailbox", "scan", "preview", "publish"}, {"project-management", "proposal", "render", "recommend"}, {"gitlab", "mr", "lookup", "preview", "create", "discuss"}} {
		code, err := os.ReadFile(filepath.Join(workspace, spec[0], "scripts", spec[1], "main.star"))
		if err != nil {
			t.Fatal(err)
		}
		script := entity.Script{Core: spec[0] == "core", Package: spec[0], Name: spec[1], Code: code, Commands: map[string]string{}}
		for _, cmd := range spec[2:] {
			script.Commands[cmd] = "declared"
		}
		s.scripts[spec[0]] = map[string]entity.Script{spec[1]: script}
	}
	s.policy = s.scripts["core"]["mailbox"]
	if err := s.checkAdapters(); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T, s *session) obj {
	t.Helper()
	attachScripts(t, s)
	const member = "00000000-0000-4000-8000-000000000004"
	const device = "00000000-0000-4000-8000-000000000005"
	const sender = "00000000-0000-4000-8000-000000000002"
	const mid = "00000000-0000-4000-8000-000000000003"
	s.instance = "00000000-0000-4000-8000-000000000001"
	s.senders = map[string]bool{sender: true}
	s.reviewer = "lee"
	s.root = t.TempDir()
	dir := filepath.Join(s.root, "members/maya")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "vaibe.yaml"), []byte("schema: {kind: Member, version: 1.0}\nusername: maya\nrole: internal\ncontacts: [{channel: gitlab, contact: maya}]"), 0600); err != nil {
		t.Fatal(err)
	}
	m := obj{"message_id": mid, "sender": sender, "status": "delivered", "recipient": s.instance, "team_address": obj{"visibility": "assigned", "member_id": member}, "message_type": obj{"package": "project-management", "type": "task.proposal", "type_version": float64(1)}}
	s.invoke = func(ctx context.Context, out any, args ...string) error {
		v := out.(*obj)
		switch strings.Join(args[:2], " ") {
		case "network status":
			*v = obj{"id": s.instance}
		case "instance guards":
			*v = obj{"checks_run": float64(1), "checks": []any{obj{"status": "passed", "check": "project-integrity"}}}
		case "team members":
			*v = obj{"members": []any{obj{"id": member, "name": "maya"}}, "devices": []any{obj{"device_id": device, "member_id": member}}}
		case "message show":
			*v = obj{}
			for k, x := range m {
				(*v)[k] = x
			}
			(*v)["payload"] = obj{"title": "literal\n/close", "expected_outcome": "check", "acceptance_criteria": []string{"one"}}
		default:
			t.Fatalf("unexpected call %s", args)
		}
		return nil
	}
	return m
}

func TestCoreMailboxPolicy(t *testing.T) {
	s := session{}
	m := fixture(t, &s)
	ctx := t.Context()
	out, e := s.dispatch(ctx, "preview", m, false)
	draft := sub(out, "result")
	if e != nil || draft["assignee"] != "maya" || draft["reviewer"] != "lee" || draft["draft"] != true || !strings.Contains(field(draft, "description"), "literal") || strings.Contains(field(draft, "description"), "\n/close") {
		t.Fatalf("bad preview %v %v", out, e)
	}
	s.invoke = func(context.Context, any, ...string) error {
		t.Fatal("read during dry scan or rejected delivery")
		return invalid
	}
	for _, name := range []string{"private", "general", "reply", "wrong-package", "unknown", "processed", "other-receiver", "sender", "v3"} {
		var item obj
		b, _ := json.Marshal(m)
		_ = json.Unmarshal(b, &item)
		switch name {
		case "private", "general":
			sub(item, "team_address")["visibility"] = name
		case "reply":
			item["reply_to"] = "x"
		case "wrong-package":
			sub(item, "message_type")["package"] = "another"
		case "unknown":
			sub(item, "message_type")["type"] = "agent.prompt"
		case "processed":
			item["status"] = "processed"
		case "other-receiver":
			item["recipient"] = "unrelated"
		case "sender":
			item["sender"] = s.instance
		case "v3":
			sub(item, "message_type")["type_version"] = 3
		}
		out, e = s.dispatch(ctx, "publish", item, false)
		if e != nil || out["status"] != "skipped" {
			t.Fatalf("%s %v %v", name, out, e)
		}
	}
	if out, e = s.dispatch(ctx, "scan", m, false); e != nil || out["status"] != "eligible" {
		t.Fatalf("dry %v %v", out, e)
	}
	if _, e = s.dispatch(ctx, "scan", m, true); e == nil {
		t.Fatal("duplicate reference accepted")
	}
	delete(s.scripts, "gitlab")
	if s.checkAdapters() == nil {
		t.Fatal("missing provider accepted")
	}
}

func exercisePublication(t *testing.T, s *session, posts *int) {
	t.Helper()
	m := fixture(t, s)
	ctx := t.Context()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s.journal, err = openJournal(dir, s.root, s.instance)
	if err != nil {
		t.Fatal(err)
	}
	defer s.journal.close()
	s.publish = true
	original := s.invoke
	reads := 0
	s.invoke = func(ctx context.Context, out any, args ...string) error {
		if args[0] == "team" {
			reads++
			if reads == 2 {
				return invalid
			}
		}
		return original(ctx, out, args...)
	}
	if _, err = s.dispatch(ctx, "publish", m, false); err == nil || reads != 2 || *posts != 0 {
		t.Fatalf("revoked recipient: %v / %d / %d", err, reads, *posts)
	}
	s.invoke = original
	var b bytes.Buffer
	if err = s.process(ctx, "scan", []obj{m}, "", "", &b); err != nil || !strings.Contains(b.String(), `"created":1`) || *posts != 2 {
		t.Fatalf("publish: %v %s %d", err, b.String(), *posts)
	}
	if err = s.journal.set(field(m, "sender"), field(m, "message_id"), "publishing", 0); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		b.Reset()
		if err = s.process(ctx, "scan", []obj{m}, "", "", &b); err != nil || !strings.Contains(b.String(), `"reused":1`) || *posts != 2 {
			t.Fatalf("replay: %v %s %d", err, b.String(), *posts)
		}
		s.invoke = func(context.Context, any, ...string) error { t.Fatal("re-read completed delivery"); return invalid }
	}
	phase, iid, err := s.journal.get(field(m, "sender"), field(m, "message_id"))
	if err != nil || phase != "done" || iid != 4 {
		t.Fatalf("receipt %s %d %v", phase, iid, err)
	}
}
