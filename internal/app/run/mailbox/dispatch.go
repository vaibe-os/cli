package mailbox

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"unicode/utf8"

	"vaibe-os/cli/internal/drivers/starscript"
	"vaibe-os/cli/internal/entity"
)

// A delivery binds all host operations to one verified inbox entry. Scripts
// never receive the service token, raw GitLab responses or a generic HTTP API.
type delivery struct {
	*session
	header, task, draft                          obj
	sender, id, branch, user, phase, description string
	previous                                     int
	readOK, checked, published, recommended      bool
}

func (s *session) checkAdapters() error {
	if s.provider != "gitlab" {
		return errors.New("set VAIBE_MAILBOX_PROVIDER=gitlab for merge request delivery")
	}
	for _, key := range [][3]string{{"project-management", "proposal", "render"}, {"project-management", "proposal", "recommend"}, {s.provider, "mr", "lookup"}, {s.provider, "mr", "preview"}, {s.provider, "mr", "create"}, {s.provider, "mr", "discuss"}} {
		if s.scripts[key[0]][key[1]].Commands[key[2]] == "" {
			return errors.New("missing proposal or merge request adapter")
		}
	}
	return nil
}

func execute(ctx context.Context, script entity.Script, command string, input obj, call starscript.Call) (obj, error) {
	if script.Commands[command] == "" {
		return nil, invalid
	}
	b, err := starscript.Execute(ctx, script.Code, command, input, call)
	var result obj
	if err != nil || json.Unmarshal(b, &result) != nil {
		return nil, invalid
	}
	return result, nil
}

func (s *session) dispatch(ctx context.Context, command string, m obj, duplicate bool) (obj, error) {
	a, b := field(m, "sender"), field(m, "message_id")
	d := delivery{session: s, header: m, sender: a, id: b, branch: "mailbox/" + a + "/" + b}
	input := obj{"follow": s.follow, "header": m, "instance": s.instance, "allowed_sender": s.senders[a] && a != s.instance, "duplicate": duplicate, "provider": s.provider, "publish": s.publish, "recommend": s.recommend}
	return execute(ctx, s.policy, command, input, func(ctx context.Context, op string, args []string) (any, error) {
		if duplicate || !s.eligible(m) || command == "scan" && !s.publish {
			return nil, invalid
		}
		switch op {
		case "receipt":
			var err error
			d.phase, d.previous, err = s.journal.get(a, b)
			return d.phase, err
		case "read":
			if d.readOK {
				return nil, invalid
			}
			var err error
			d.task, d.user, err = s.read(ctx, m)
			d.readOK = err == nil
			return d.readOK, err
		case "run":
			if s.follow && s.publish && command == "scan" && d.phase == "done" && d.previous > 0 && reflect.DeepEqual(args, []string{s.provider, "mr", "discuss"}) {
				return d.discuss(ctx)
			}
			if !d.readOK || len(args) != 3 {
				return nil, invalid
			}
			return d.run(ctx, args[0], args[1], args[2])
		}
		return nil, invalid
	})
}

func (d *delivery) run(ctx context.Context, pkg, name, command string) (any, error) {
	script := d.scripts[pkg][name]
	if script.Package != pkg || script.Name != name || script.Core {
		return nil, invalid
	}
	if pkg == "project-management" && name == "proposal" {
		if command != "render" && command != "recommend" {
			return nil, invalid
		}
		input := obj{"sender": d.sender, "message_id": d.id, "task": d.task, "version": sub(d.header, "message_type")["type_version"]}
		result, err := execute(ctx, script, command, input, func(ctx context.Context, op string, args []string) (any, error) {
			if op != "suggest" || len(args) != 0 || command != "recommend" || !d.recommend || d.recommended || d.phase != "" || d.description == "" || d.publish && !d.checked {
				return nil, invalid
			}
			d.recommended = true
			if err := d.journal.set(d.sender, d.id, "model_started", 0); err != nil {
				return nil, err
			}
			return d.suggest(ctx, d.task), nil
		})
		if command == "recommend" && utf8.RuneCountInString(field(result, "description")) > 1048576 && d.description != "" {
			return true, nil
		}
		d.description = field(result, "description")
		if err != nil || len(d.description) == 0 || utf8.RuneCountInString(d.description) > 1048576 {
			return nil, invalid
		}
		return true, nil
	}
	if pkg != d.provider || name != "mr" {
		return nil, invalid
	}
	input := obj{"source_branch": d.branch, "assignee": d.user, "reviewer": d.reviewer, "description": d.description}
	result, err := execute(ctx, script, command, input, func(ctx context.Context, op string, args []string) (any, error) {
		if !d.publish || d.published || op != command {
			return nil, invalid
		}
		switch op {
		case "lookup":
			if d.checked || len(args) != 0 {
				return nil, invalid
			}
			target, err := d.destination(ctx, d.branch, d.user)
			if err != nil {
				return nil, err
			}
			d.checked = true
			if target.prior != nil {
				return d.record(target.prior)
			}
			return nil, nil
		case "create":
			var draft obj
			if !d.checked || d.draft == nil || len(args) != 1 || json.Unmarshal([]byte(args[0]), &draft) != nil || !reflect.DeepEqual(draft, d.draft) {
				return nil, invalid
			}
			return d.submit(ctx)
		}
		return nil, invalid
	})
	if err != nil {
		return nil, err
	}
	if command == "preview" {
		if d.description == "" || result["source_branch"] != d.branch || result["target_branch"] != "main" || result["draft"] != true || result["assignee"] != d.user || result["reviewer"] != d.reviewer || result["description"] != d.description {
			return nil, invalid
		}
		d.draft = result
	}
	return result, nil
}

func (d *delivery) record(result obj) (obj, error) {
	iid := number(result, "iid")
	if iid == 0 || d.previous != 0 && d.previous != iid {
		return nil, invalid
	}
	d.published = true
	return result, d.journal.set(d.sender, d.id, "done", iid)
}

// Recheck authorization and mutable state just before committing a side effect.
func (d *delivery) submit(ctx context.Context) (obj, error) {
	if d.check(ctx) != nil {
		return nil, invalid
	}
	current, name, err := d.read(ctx, d.header)
	if err != nil || name != d.user || !reflect.DeepEqual(current, d.task) {
		return nil, invalid
	}
	target, err := d.destination(ctx, d.branch, name)
	if err != nil {
		return nil, err
	}
	if target.prior != nil {
		return d.record(target.prior)
	}
	phase, _, err := d.journal.get(d.sender, d.id)
	if err != nil || phase != "" && phase != "model_started" {
		return nil, invalid
	}
	if err = d.journal.set(d.sender, d.id, "publishing", 0); err != nil {
		return nil, err
	}
	d.published = true
	result, err := d.create(ctx, target, d.branch, field(d.draft, "description"))
	if err != nil {
		return nil, err
	}
	return d.record(result)
}
