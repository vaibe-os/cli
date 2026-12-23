// Package mailbox exposes narrowly scoped team-server operations to the selected Core.
package mailbox

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/entity"
)

type obj = map[string]any

var invalid = errors.New("mailbox precondition failed; verify server, permissions, assignment and journal")
var uuid = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$`)
var login = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,253}[a-zA-Z0-9_]$`)

func validUser(s string) bool {
	return login.MatchString(s) && !strings.Contains(s, "..") && !strings.HasSuffix(strings.ToLower(s), ".git") && !strings.HasSuffix(strings.ToLower(s), ".atom")
}
func field(m obj, k string) string { s, _ := m[k].(string); return s }
func sub(m obj, k string) obj      { v, _ := m[k].(obj); return v }
func list(m obj, k string) []any   { v, _ := m[k].([]any); return v }
func number(m obj, k string) int {
	v, _ := m[k].(float64)
	if v <= 0 || float64(int(v)) != v {
		return 0
	}
	return int(v)
}

type session struct {
	root, instance, reviewer, head string
	policy                         entity.Script
	scripts                        map[string]map[string]entity.Script
	provider                       string
	senders                        map[string]bool
	publish, recommend, follow     bool
	invoke                         func(context.Context, any, ...string) error
	git                            *service
	journal                        *journal
}

func local(ctx context.Context, root, exe string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, exe, args...)
	c.Dir = root
	c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "LANG=" + os.Getenv("LANG"), "GIT_OPTIONAL_LOCKS=0"}
	b, err := c.Output()
	if err != nil || len(b) > 16<<20 {
		return nil, invalid
	}
	return b, nil
}
func (s *session) check(ctx context.Context) error {
	var status, report obj
	if s.invoke(ctx, &status, "network", "status") != nil || field(status, "id") != s.instance {
		return invalid
	}
	if _, ok := status["team_device"]; ok {
		return invalid
	}
	if s.invoke(ctx, &report, "instance", "guards", "--format", "json", "--verbose") != nil || len(list(report, "errors")) != 0 || number(report, "checks_run") != len(list(report, "checks")) {
		return invalid
	}
	ok := len(list(report, "checks")) > 0 && s.scripts["project-management"] == nil
	for _, v := range list(report, "checks") {
		m, _ := v.(obj)
		if field(m, "status") != "passed" {
			return invalid
		}
		ok = ok || field(m, "check") == "project-integrity"
	}
	if !ok {
		return invalid
	}
	return nil
}
func (s *session) eligible(m obj) bool {
	a := sub(m, "team_address")
	sender := field(m, "sender")
	return (m["status"] == "delivered" || s.follow && m["status"] == "reviewing") && m["recipient"] == s.instance && s.senders[sender] && sender != s.instance && uuid.MatchString(field(m, "message_id")) && m["reply_to"] == nil && a["visibility"] == "assigned" && uuid.MatchString(field(a, "member_id"))
}
func (s *session) read(ctx context.Context, m obj) (obj, string, error) {
	var row, directory obj
	if s.invoke(ctx, &row, "message", "show", "--sender", field(m, "sender"), field(m, "message_id")) != nil || !s.eligible(row) || row["sender"] != m["sender"] || row["message_id"] != m["message_id"] || !reflect.DeepEqual(row["team_address"], m["team_address"]) || !reflect.DeepEqual(row["message_type"], m["message_type"]) {
		return nil, "", invalid
	}
	if s.invoke(ctx, &directory, "team", "members") != nil {
		return nil, "", invalid
	}
	user, e := recipient(s.root, directory, field(sub(row, "team_address"), "member_id"))
	return sub(row, "payload"), user, e
}

func recipient(root string, directory obj, target string) (string, error) {
	members := map[string]string{}
	active := map[string]string{}
	devices := map[string]bool{}
	for _, v := range list(directory, "members") {
		m, _ := v.(obj)
		id := field(m, "id")
		name := strings.ToLower(field(m, "name"))
		if !uuid.MatchString(id) || name == "" || members[id] != "" {
			return "", invalid
		}
		members[id] = name
	}
	for _, v := range list(directory, "devices") {
		m, _ := v.(obj)
		id, mid := field(m, "device_id"), field(m, "member_id")
		if !uuid.MatchString(id) || devices[id] || members[mid] == "" {
			return "", invalid
		}
		devices[id] = true
		active[mid] = members[mid]
	}
	if active[target] == "" {
		return "", invalid
	}
	entries, e := os.ReadDir(filepath.Join(root, "members"))
	if e != nil {
		return "", invalid
	}
	found := ""
	owners := map[string]bool{}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		m, e := repository.ScriptManifest(root, "members/"+entry.Name()+"/vaibe.yaml")
		if e != nil || sub(m, "schema")["kind"] != "Member" || m["username"] != entry.Name() {
			return "", invalid
		}
		var logins []string
		for _, v := range list(m, "contacts") {
			c, _ := v.(obj)
			if strings.EqualFold(field(c, "channel"), "gitlab") {
				name := field(c, "contact")
				key := strings.ToLower(name)
				if !validUser(name) || owners[key] {
					return "", invalid
				}
				owners[key] = true
				logins = append(logins, name)
			}
		}
		matches := 0
		match := false
		for id, n := range active {
			if strings.EqualFold(n, entry.Name()) || strings.EqualFold(n, field(m, "first_name")+" "+field(m, "last_name")) {
				matches++
				match = match || id == target
			}
		}
		if match {
			if matches != 1 || found != "" || len(logins) != 1 || m["role"] != "internal" || strings.EqualFold(entry.Name(), "vaibe-os") || strings.EqualFold(logins[0], "vaibe-os") {
				return "", invalid
			}
			found = logins[0]
		}
	}
	if found == "" {
		return "", invalid
	}
	return found, nil
}

func Run(ctx context.Context, root string, policy entity.Script, scripts map[string]map[string]entity.Script, command string, args []string, w io.Writer) error {
	f := flag.NewFlagSet("mailbox", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	sender := f.String("sender", "", "sender")
	mid := f.String("message", "", "message")
	publish := f.Bool("publish", false, "publish")
	recommend := f.Bool("recommend", false, "recommend")
	format := f.String("format", "json", "format")
	if f.Parse(args) != nil || f.NArg() != 0 || *format != "json" || command != "scan" && command != "preview" && command != "publish" {
		return invalid
	}
	scan := command == "scan"
	if scan && (*mid != "" || *sender != "" || *recommend && !*publish) || !scan && (!uuid.MatchString(*mid) || !uuid.MatchString(*sender) || *publish) {
		return invalid
	}
	for _, name := range []string{"team-server.yaml", "identity.yaml", "messages.db"} {
		p := filepath.Join(root, ".vaibe/var/network", name)
		real, e := filepath.EvalSymlinks(p)
		info, err := os.Stat(p)
		if e != nil || real != p || err != nil || !info.Mode().IsRegular() {
			return invalid
		}
	}
	for _, name := range []string{"team-client.yaml", "team-client.json"} {
		if _, e := os.Lstat(filepath.Join(root, ".vaibe/var/network", name)); !os.IsNotExist(e) {
			return invalid
		}
	}
	env := func(k string) string { return os.Getenv("VAIBE_MAILBOX_" + k) }
	s := session{follow: scan && *publish, root: root, policy: policy, scripts: scripts, provider: env("PROVIDER"), instance: env("INSTANCE_ID"), reviewer: env("REVIEWER"), senders: map[string]bool{}, publish: *publish || command == "publish", recommend: *recommend}
	if !policy.Core || policy.Name != "mailbox" {
		return invalid
	}
	if s.publish || !scan {
		if err := s.checkAdapters(); err != nil {
			return err
		}
	}
	if !uuid.MatchString(s.instance) || !validUser(s.reviewer) {
		return invalid
	}
	for _, v := range strings.Split(env("SENDERS"), ",") {
		if !uuid.MatchString(v) {
			return invalid
		}
		s.senders[v] = true
	}
	exe, e := os.Executable()
	if e != nil {
		return invalid
	}
	s.invoke = func(ctx context.Context, v any, a ...string) error {
		b, e := local(ctx, root, exe, a...)
		if e != nil || json.Unmarshal(b, v) != nil {
			return invalid
		}
		return nil
	}
	if e = s.check(ctx); e != nil {
		return e
	}
	if s.publish {
		git := func(a ...string) string {
			b, e := local(ctx, root, "git", a...)
			if e != nil {
				return "!"
			}
			return strings.TrimSpace(string(b))
		}
		if git("rev-parse", "--show-toplevel") != root || git("branch", "--show-current") != "main" || git("status", "--porcelain") != "" {
			return invalid
		}
		s.head = git("rev-parse", "HEAD")
		if !sha.MatchString(s.head) {
			return invalid
		}
		id, err := strconv.Atoi(env("GITLAB_PROJECT_ID"))
		if err != nil || id <= 0 || !validUser(env("BOT")) {
			return invalid
		}
		s.git = &service{origin: env("GITLAB_URL"), secret: env("GITLAB_TOKEN"), id: id, bot: env("BOT")}
		s.journal, e = openJournal(env("STATE_DIR"), root, s.instance)
		if e != nil {
			return invalid
		}
		defer s.journal.close()
	}
	var inbox []obj
	if s.invoke(ctx, &inbox, "message", "inbox") != nil {
		return invalid
	}
	return s.process(ctx, command, inbox, *sender, *mid, w)
}

func (s *session) process(ctx context.Context, command string, inbox []obj, sender, mid string, w io.Writer) error {
	scan := command == "scan"
	counts := map[string]int{"eligible": 0, "skipped": 0, "failed": 0, "created": 0, "reused": 0}
	refs := map[[2]string]int{}
	for _, m := range inbox {
		refs[[2]string{field(m, "sender"), field(m, "message_id")}]++
	}
	for _, m := range inbox {
		a, b := field(m, "sender"), field(m, "message_id")
		if !scan && (sender != a || mid != b) {
			continue
		}
		outcome, err := s.dispatch(ctx, command, m, refs[[2]string{a, b}] != 1)
		if !scan {
			if err != nil || sub(outcome, "result") == nil {
				return invalid
			}
			return json.NewEncoder(w).Encode(outcome["result"])
		}
		if err != nil {
			counts["failed"]++
			continue
		}
		switch field(outcome, "status") {
		case "skipped":
			counts["skipped"]++
		case "eligible":
			counts["eligible"]++
		case "reused", "created":
			counts["eligible"]++
			counts[field(outcome, "status")]++
		default:
			counts["failed"]++
		}
	}
	if !scan {
		return invalid
	}
	if err := json.NewEncoder(w).Encode(counts); err != nil {
		return err
	}
	if counts["failed"] != 0 {
		return fmt.Errorf("%d mailbox failures", counts["failed"])
	}
	return nil
}
