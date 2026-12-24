//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"vaibe-os/cli/internal/adapters/api"
	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/drivers/teamgit"
	"vaibe-os/cli/internal/entity"
	"vaibe-os/cli/internal/usecase/exchange"
)

type host struct {
	repos     map[string]entity.InstanceRef
	lost      bool
	banned    bool
	published int
}

func (h *host) Identify(_ context.Context, s string) (int64, error) {
	switch s {
	case "owner":
		return 1, nil
	case "observer":
		return 2, nil
	}
	return 0, entity.Denied
}

func (h *host) Member(_ context.Context, i, uid int64) (entity.Account, error) {
	if h.banned || uid < 1 || uid > 3 {
		return entity.Account{}, entity.Denied
	}
	level := 20
	if uid == 1 {
		level = 40
	}
	return entity.Account{ID: uid, Username: []string{"", "boss", "alice", "duplicate"}[uid], Level: level}, nil
}

func (h *host) Project(_ context.Context, url string) (entity.InstanceRef, error) {
	i, ok := h.repos[url]
	if !ok {
		return i, entity.Invalid
	}
	return i, nil
}

func (h *host) Publish(_ context.Context, i, id int64, first bool) (int64, error) {
	if first {
		h.published++
		if h.lost {
			return 0, errors.New("response lost")
		}
	}
	return 77, nil
}

func check(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.org", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.org")
	b, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("git: %v: %s", e, b)
	}
	return strings.TrimSpace(string(b))
}

const file = "projects/Reports/tasks/001-first/vaibe.yaml"

func repo(t *testing.T, name string) (string, string) {
	dir := t.TempDir()
	remote := t.TempDir()
	git(t, dir, "init", "-b", "main")
	write := func(p, s string) {
		p = filepath.Join(dir, p)
		check(t, os.MkdirAll(filepath.Dir(p), 0700))
		check(t, os.WriteFile(p, []byte(s), 0600))
	}
	write("vaibe.yaml", "schema: {kind: Instance, version: 1.0}\nname: "+name+"\n")
	for card, login := range map[string]string{"lead": "boss", "engineer": "alice", "x": "duplicate", "y": "duplicate"} {
		write("members/"+card+"/vaibe.yaml", "schema: {kind: Member, version: 1.0}\nrole: internal\nusername: "+card+"\ncontacts: [{channel: gitlab, contact: "+login+"}]\n")
	}
	for _, p := range []string{"Reports", "Sales"} {
		write(strings.Replace(file, "Reports", p, 1), "schema: {kind: Task, version: 1.0}\nid: '001'\nproject: "+p+"\nexternal_links: [{source: youtrack, id: KOS-1}]\n")
	}
	git(t, dir, "add", "vaibe.yaml", "members", "projects")
	git(t, dir, "commit", "-m", "fixture")
	git(t, dir, "clone", "--bare", ".", remote)
	git(t, dir, "remote", "add", "origin", remote)
	return dir, remote
}

func TestExchange(t *testing.T) {
	c := t.Context()
	pg, e := postgres.Run(c, "postgres:17-alpine", postgres.WithDatabase("team"), postgres.WithUsername("fixture"), postgres.WithPassword("fixture"), postgres.BasicWaitStrategies())
	check(t, e)
	defer pg.Terminate(context.Background())
	dsn, e := pg.ConnectionString(c, "sslmode=disable")
	check(t, e)
	m, e := migrate.New("file://../../migrations/postgres", dsn)
	check(t, e)
	check(t, m.Up())
	m.Close()
	pool, e := pgxpool.New(c, dsn)
	check(t, e)
	defer pool.Close()
	h := &host{repos: map[string]entity.InstanceRef{}}
	work := t.TempDir()
	var server *httptest.Server
	var service exchange.Service
	start := func(db *pgxpool.Pool) {
		store, e := repository.NewExchange(db, make([]byte, 32))
		check(t, e)
		service = exchange.Service{Host: h, Store: store, Copies: &teamgit.Copies{Root: work}}
		server = httptest.NewServer(api.New(service))
	}
	start(pool)
	defer func() { server.Close() }()
	request := func(token, path, key, body string, want int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r, e := http.NewRequest(method, server.URL+"/v1/"+path, strings.NewReader(body))
		check(t, e)
		if strings.HasPrefix(path, "panel") {
			r.Header.Set("Authorization", "GitLab "+token)
		} else {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("Idempotency-Key", key)
		res, e := http.DefaultClient.Do(r)
		check(t, e)
		defer res.Body.Close()
		b, e := io.ReadAll(res.Body)
		check(t, e)
		if res.StatusCode != want {
			t.Errorf("%s: got %d %s, expected %d", path, res.StatusCode, b, want)
		}
		return strings.TrimSpace(string(b))
	}
	admin := func(op, body string) string { return request("owner", "panel/"+op, "", body, 200) }
	var dir, remote string
	for n, name := range []string{"Команда", "Разработка", "Дирекция"} {
		local, origin := repo(t, name)
		if n == 0 {
			dir, remote = local, origin
		}
		url := fmt.Sprintf("https://lab.invalid/group/%d", n+1)
		h.repos[url] = entity.InstanceRef{ID: int64(n + 1), URL: origin}
		for range 2 {
			if !strings.Contains(admin("instances", fmt.Sprintf(`{"url":%q}`, url)), name) {
				t.Fatal("missing instance name")
			}
		}
	}
	if all, e := service.Store.All(c); e != nil || len(all) != 3 {
		t.Fatal("duplicate instances", e)
	}
	request("observer", "panel/route", "", `{"instance":1,"to":2,"enable":true}`, 403)
	request("owner", "panel/invite", "", `{"instance":2,"account":3}`, 409)
	route := func(i, j int, enable bool) {
		admin("route", fmt.Sprintf(`{"instance":%d,"to":%d,"enable":%t}`, i, j, enable))
	}
	route(1, 2, true)
	route(2, 3, true)
	devices := map[string]int64{}
	join := func(i, uid int, letter string) string {
		var invite string
		check(t, json.Unmarshal([]byte(admin("invite", fmt.Sprintf(`{"instance":%d,"account":%d}`, i, uid))), &invite))
		secret := strings.Repeat(letter, 64)
		body := fmt.Sprintf(`{"secret":%q,"invite":%q}`, secret, invite)
		a := request("", "join", "", body, 200)
		if a != request("", "join", "", body, 200) {
			t.Fatal("lost join response")
		}
		var actor entity.Actor
		check(t, json.Unmarshal([]byte(a), &actor))
		devices[secret] = actor.Device
		if uid == 2 && !strings.Contains(a, "engineer") {
			t.Fatal("wrong card")
		}
		request("", "join", "", strings.Replace(body, secret, strings.Repeat("f", 64), 1), 403)
		return secret
	}
	a, b, b2, other, owner := join(1, 1, "a"), join(2, 2, "b"), join(2, 2, "c"), join(3, 1, "d"), join(2, 1, "e")
	if request("observer", "panel", "", "", 200) != "[]" {
		t.Fatal("implicit panel access")
	}
	send := func(token, path, body string, want int) string {
		return request(token, path, uuid.NewString(), body, want)
	}
	send(a, "messages", `{"to":3,"text":"no transit"}`, 403)
	send(b, "messages", `{"to":1,"text":"no reverse"}`, 403)
	original := uuid.NewString()
	first := request(a, "messages", original, `{"to":2,"text":"private-101"}`, 200)
	if request(a, "messages", original, `{"to":2,"text":"private-101"}`, 200) != first {
		t.Fatal("retry changed message ID")
	}
	send(other, "messages/1/comment", `{"text":"foreign"}`, 403)
	route(2, 1, true)
	key := uuid.NewString()
	var wg sync.WaitGroup
	for _, token := range []string{b, b2} {
		wg.Add(1)
		go func() { defer wg.Done(); request(token, "messages/1/comment", key, `{"text":"secret question"}`, 200) }()
	}
	wg.Wait()
	request(b, "messages/1/comment", key, `{"text":"changed"}`, 409)
	send(a, "messages/2/read", "{}", 200)
	send(a, "messages/1/comment", `{"text":"secret answer"}`, 200)
	send(b, "messages/1/read", "{}", 200)
	send(b, "messages/1/decide", `{"text":"secret reason","decision":"accepted"}`, 200)
	send(b2, "messages/1/decide", `{"text":"late","decision":"rejected"}`, 409)
	send(b, "messages/1/reply", `{"text":"secret result"}`, 200)
	admin("panel", `{"instance":2,"account":2,"enable":true}`)
	panel := request("observer", "panel", "", "", 200)
	for _, word := range []string{"private-101", "secret", "engineer", "Дирекция", "Команда", "accepted"} {
		if strings.Contains(panel, word) {
			t.Fatal("panel disclosure", word)
		}
	}
	if !strings.Contains(panel, "Разработка") {
		t.Fatal("missing board")
	}
	history := func(token string) []entity.Letter {
		var rows []entity.Letter
		check(t, json.Unmarshal([]byte(request(token, "messages", "", "", 200)), &rows))
		return rows
	}
	rows := history(b2)
	if len(rows) != 4 || rows[0].Read == nil || rows[1].Read == nil || rows[2].Read != nil || rows[3].Reply != 1 || rows[3].Text != "secret result" || len(history(other)) != 0 {
		t.Fatal("invalid history", rows)
	}
	var clear bool
	check(t, pool.QueryRow(c, "SELECT bool_or(position('secret'::bytea in body)>0 OR position('secret'::bytea in coalesce(reason,''::bytea))>0) FROM messages").Scan(&clear))
	if clear {
		t.Fatal("stored plaintext")
	}
	if os.Getenv("VAIBE_TEST_BROWSER") == "1" {
		cmd := exec.CommandContext(c, "node", "panel.cjs", server.URL)
		out, e := cmd.CombinedOutput()
		t.Log(string(out))
		check(t, e)
	}
	send(b2, "messages/3/read", "{}", 200)
	if after := history(a); after[2].Read == nil || after[3].Read != nil {
		t.Fatal("comment read leaked into result")
	}
	_, e = pool.Exec(c, "ALTER TABLE messages ADD CONSTRAINT test_unavailable CHECK(false) NOT VALID")
	check(t, e)
	send(a, "messages", `{"to":2,"text":"blocked write"}`, 503)
	_, e = pool.Exec(c, "ALTER TABLE messages DROP CONSTRAINT test_unavailable")
	check(t, e)
	if len(history(b)) != 4 {
		t.Fatal("failed write confirmed")
	}
	send(b, "messages/1/publish", "{}", 403)
	h.lost = true
	k := uuid.NewString()
	request(owner, "messages/1/publish", k, "{}", 503)
	request(owner, "messages/1/publish", k, "{}", 200)
	if h.published != 1 {
		t.Fatal("second publication")
	}
	rev := git(t, dir, "rev-parse", "HEAD")
	link := func(rev string) string {
		return fmt.Sprintf(`{"path":%q,"revision":%q,"source":"fixes","issue":"BUH-1"}`, file, rev)
	}
	check(t, os.WriteFile(filepath.Join(dir, "parallel"), []byte("preserve"), 0600))
	git(t, dir, "add", "parallel")
	git(t, dir, "commit", "-m", "another employee")
	git(t, dir, "push", "origin", "main")
	send(a, "link", strings.Replace(link(rev), "/tasks/", "/tasks/000-archive/", 1), 400)
	send(a, "link", link(rev), 409)
	rev = git(t, dir, "rev-parse", "HEAD")
	send(a, "link", link(rev), 200)
	send(a, "link", link(rev), 200)
	if git(t, remote, "rev-list", "--count", rev+"..main") != "1" || git(t, remote, "show", "main:parallel") != "preserve" || strings.Count(git(t, remote, "show", "main:"+file), "BUH-1") != 1 || strings.Count(git(t, remote, "show", "main:"+file), "KOS-1") != 1 || strings.Contains(git(t, remote, "show", "main:"+strings.Replace(file, "Reports", "Sales", 1)), "BUH-1") {
		t.Fatal("wrong commit")
	}
	check(t, os.WriteFile(filepath.Join(work, "1", "pending"), []byte("other"), 0600))
	send(a, "link", link(rev), 409)
	admin("panel", `{"instance":2,"account":2,"enable":false}`)
	if request("observer", "panel", "", "", 200) != "[]" || len(history(b2)) != 4 {
		t.Fatal("wrong effect of panel revocation")
	}
	h.banned = true
	request(b, "messages", "", "", 403)
	h.banned = false
	admin("revoke", fmt.Sprintf(`{"instance":2,"device":%d}`, devices[b]))
	request(b, "messages", "", "", 403)
	route(2, 1, false)
	send(b2, "messages/1/comment", `{"text":"forbidden"}`, 403)
	route(2, 1, true)
	server.Close()
	start(pool)
	if len(history(b2)) != 4 {
		t.Fatal("restart lost messages")
	}
	// Dump and restore into a different database on this disposable node.
	code, _, e := pg.Exec(c, []string{"sh", "-ec", "pg_dump -U fixture -Fc team > /tmp/backup && createdb -U fixture restored && pg_restore -U fixture -d restored /tmp/backup"})
	check(t, e)
	if code != 0 {
		t.Fatal("restore failed", code)
	}
	pool.Close()
	send(a, "messages", `{"to":2,"text":"not stored"}`, 503)
	server.Close()
	restored, e := pgxpool.New(c, strings.Replace(dsn, "/team?", "/restored?", 1))
	check(t, e)
	defer restored.Close()
	if restored.Config().ConnConfig.Database != "restored" {
		t.Fatal("wrong database")
	}
	start(restored)
	recovery := service
	recovery.ReadOnly = true
	normal := server
	server = httptest.NewServer(api.New(recovery))
	send(a, "messages", `{"to":2,"text":"during recovery"}`, 409)
	server.Close()
	server = normal
	if len(history(b2)) != 4 {
		t.Fatal("restore lost history")
	}
	request(b, "messages", "", "", 403)
	send(b2, "messages/1/comment", `{"text":"after recovery"}`, 200)
	if len(history(a)) != 5 {
		t.Fatal("cannot reply after recovery")
	}
	// Set aside the deliberately uncommitted file before refreshing the roster.
	check(t, os.Rename(filepath.Join(work, "1", "pending"), filepath.Join(work, "preserved")))
	// Invoke the actual client in separate user profiles against the restored service.
	bin := filepath.Join(t.TempDir(), "vaibe")
	build := exec.CommandContext(c, "go", "build", "-o", bin, "./cmd")
	build.Dir = "../.."
	if log, e := build.CombinedOutput(); e != nil {
		t.Fatalf("build: %s %v", log, e)
	}
	type session func(string, ...string) string
	connect := func(instance, account int) session {
		folder, config := t.TempDir(), t.TempDir()
		check(t, os.WriteFile(filepath.Join(folder, "vaibe.yaml"), []byte("schema: {kind: Instance, version: 1.0}\nname: Fixture\ncore: ./core\n"), 0600))
		call := func(input string, args ...string) string {
			t.Helper()
			cmd := exec.CommandContext(c, bin, args...)
			cmd.Dir = folder
			cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+config, "HOME="+config)
			cmd.Stdin = strings.NewReader(input)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s %v", args, out, err)
			}
			return string(out)
		}
		var token string
		check(t, json.Unmarshal([]byte(admin("invite", fmt.Sprintf(`{"instance":%d,"account":%d}`, instance, account))), &token))
		link := server.URL + "/#" + token
		receipt := call(link, "device", "join")
		if receipt != call(link, "device", "join") || strings.Contains(receipt, token) {
			t.Fatal("unsafe or unstable enrollment")
		}
		if account == 2 && !strings.Contains(call("", "device", "status"), "engineer") {
			t.Fatal("missing card")
		}
		return call
	}
	sender, receiver, second := connect(1, 1), connect(2, 2), connect(2, 2)
	id := func(response string) string {
		var result struct{ ID int64 }
		check(t, json.Unmarshal([]byte(response), &result))
		if result.ID <= 0 {
			t.Fatal("missing result id")
		}
		return fmt.Sprint(result.ID)
	}
	message := sender("R-104", "message", "send", "--to", "2")
	if message != sender("R-104", "message", "send", "--to", "2") {
		t.Fatal("repeat changed receipt")
	}
	rootID := id(message)
	qkey := uuid.NewString()
	query := receiver("details?", "message", "comment", "--key", qkey, rootID)
	if query != second("details?", "message", "comment", "--key", qkey, rootID) {
		t.Fatal("duplicate across devices")
	}
	sender("", "message", "read", id(query))
	if !strings.Contains(sender("", "message", "inbox", "--pending"), "details?") {
		t.Fatal("lost unanswered question")
	}
	answer := sender("reproduction", "message", "comment", rootID)
	receiver("", "message", "read", rootID)
	second("", "message", "read", id(answer))
	receiver("taking this", "message", "decide", "--decision", "accepted", rootID)
	if strings.Contains(receiver("", "message", "inbox", "--pending"), "R-104") {
		t.Fatal("reopened accepted message")
	}
	result := second("fixed", "message", "reply", rootID)
	if result != second("fixed", "message", "reply", rootID) {
		t.Fatal("duplicate reply")
	}
	var transcript []entity.Letter
	check(t, json.Unmarshal([]byte(sender("", "message", "inbox")), &transcript))
	if len(transcript) != 9 || transcript[5].Decision != "accepted" || transcript[8].Reply != transcript[5].ID || transcript[8].Read != nil || transcript[8].Text != "fixed" {
		t.Fatalf("unexpected client history: %+v", transcript)
	}
	for _, item := range transcript[5:8] {
		if item.Read == nil || item.Delivered.IsZero() || item.Sent.IsZero() {
			t.Fatal("missing status")
		}
	}
	doc := "|name|value|\r\n|---|---|\r\n|a|42|\r\n"
	file := filepath.Join(t.TempDir(), "doc.md")
	check(t, os.WriteFile(file, []byte(doc), 0600))
	next := id(sender("", "message", "send", "--to", "2", "--file", file))
	pending := func() string { return receiver("", "message", "inbox", "--pending") }
	var records []entity.Letter
	check(t, json.Unmarshal([]byte(pending()), &records))
	if len(records) == 0 || records[len(records)-1].Text != doc {
		t.Fatal("document changed")
	}
	receiver("declined", "message", "decide", "--decision", "rejected", next)
	if strings.Contains(pending(), "|name|") || !strings.Contains(receiver("", "message", "inbox"), "|name|") {
		t.Fatal("wrong history scope")
	}
	sender("amended", "message", "comment", next)
	if !strings.Contains(pending(), "amended") {
		t.Fatal("lost correction")
	}
	ctx, cancel := context.WithTimeout(c, time.Second)
	defer cancel()
	check(t, restored.Ping(ctx))
}
