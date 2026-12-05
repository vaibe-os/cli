package network

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/urfave/cli/v3"

	driver "vaibe-os/cli/internal/drivers/network"
	"vaibe-os/cli/internal/entity"
	usecase "vaibe-os/cli/internal/usecase/network"
)

type teamRequest struct {
	Action      string            `json:"action"`
	Ref         entity.MessageRef `json:"ref,omitzero"`
	Message     *entity.Message   `json:"message,omitempty"`
	Recipient   string            `json:"recipient,omitempty"`
	Project     string            `json:"project,omitempty"`
	Lease       string            `json:"lease,omitempty"`
	Member      string            `json:"member,omitempty"`
	OperationID string            `json:"operation_id,omitempty"`
}

type teamMessageView struct {
	messageView
	Address    entity.TeamAddress `json:"team_address"`
	Actor      string             `json:"actor_member_id,omitempty"`
	LeaseUntil time.Time          `json:"lease_until,omitzero"`
	Lease      string             `json:"lease,omitempty"`
}

func viewTeamMessage(mail entity.TeamMail) teamMessageView {
	view := teamMessageView{messageView: viewMessage(mail.Record), Address: mail.Address,
		Actor: mail.Actor, LeaseUntil: mail.LeaseUntil}
	if view.State == entity.Reviewing && !view.LeaseUntil.After(time.Now()) {
		view.State = entity.Delivered
	}
	return view
}

func teamHandler(root string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/team/enroll", func(w http.ResponseWriter, r *http.Request) {
		var input teamEnrollment
		if decodeTeam(w, r, &input) != nil || !validToken(input.Token) || !validToken(input.Secret) || !driver.ValidID(input.Device) {
			http.Error(w, "invalid team enrollment", http.StatusBadRequest)
			return
		}
		instance, err := openRuntimeAt(root)
		if err != nil {
			http.Error(w, "team server unavailable", http.StatusServiceUnavailable)
			return
		}
		defer instance.store.Close()
		device, err := instance.store.TeamEnroll(r.Context(), usecase.Digest(input.Token), input.Device, usecase.Digest(input.Secret), time.Now())
		teamResponse(w, device, err)
	})
	mux.HandleFunc("POST /v1/team/mail", func(w http.ResponseWriter, r *http.Request) {
		id, secret, ok := r.BasicAuth()
		if !ok || !driver.ValidID(id) || !validToken(secret) {
			teamResponse(w, nil, entity.ErrTeamAccess)
			return
		}
		instance, err := openRuntimeAt(root)
		if err != nil {
			http.Error(w, "team server unavailable", http.StatusServiceUnavailable)
			return
		}
		defer instance.store.Close()
		ctx := r.Context()
		actor, err := instance.store.TeamAuthenticate(ctx, id, usecase.Digest(secret))
		if err != nil {
			teamResponse(w, nil, err)
			return
		}
		var input teamRequest
		if decodeTeam(w, r, &input) != nil || !validTeamRequest(input) {
			http.Error(w, "invalid team mailbox request", http.StatusBadRequest)
			return
		}
		result, err := instance.teamAction(ctx, actor, input)
		teamResponse(w, result, err)
	})
	return mux
}

func decodeTeam(w http.ResponseWriter, r *http.Request, dst any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, entity.MessageLimit+4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return entity.ErrInvalidMessage
	}
	return nil
}

func teamResponse(w http.ResponseWriter, value any, err error) {
	switch {
	case err == nil:
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = writeJSON(w, value)
	case errors.Is(err, entity.ErrTeamAccess):
		http.Error(w, entity.ErrTeamAccess.Error(), http.StatusUnauthorized)
	case errors.Is(err, entity.ErrMessageNotFound):
		http.Error(w, entity.ErrMessageNotFound.Error(), http.StatusNotFound)
	case errors.Is(err, entity.ErrTeamConflict):
		http.Error(w, entity.ErrTeamConflict.Error(), http.StatusConflict)
	case errors.Is(err, entity.ErrTeamRecipient):
		http.Error(w, entity.ErrTeamRecipient.Error(), http.StatusUnprocessableEntity)
	default:
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
	}
}

func validTeamRequest(input teamRequest) bool {
	ref := input.Ref
	if ref.Sender != "" && !driver.ValidID(ref.Sender) {
		return false
	}
	switch input.Action {
	case "status", "members", "peers", "inbox", "outbox":
		return true
	case "show":
		return driver.ValidID(ref.ID)
	case "claim":
		return driver.ValidID(ref.ID) && (input.Project == "" || validProjectName(input.Project))
	case "renew", "release":
		return driver.ValidID(ref.ID) && driver.ValidID(input.Lease)
	case "assign":
		return driver.ValidID(ref.ID) && driver.ValidID(input.Member)
	case "send":
		return input.Message != nil && ref == (entity.MessageRef{}) && input.Lease == "" &&
			driver.ValidID(input.Recipient) && driver.ValidID(input.OperationID)
	case "reply":
		return input.Message != nil && input.Recipient == "" && input.OperationID == "" &&
			driver.ValidID(ref.ID) && driver.ValidID(input.Lease)
	}
	return false
}

func (instance *runtime) teamAction(ctx context.Context, actor entity.TeamDevice, input teamRequest) (any, error) {
	if input.Action == "peers" {
		return instance.peerViews(), nil
	}
	if err := instance.store.Expire(ctx, time.Now()); err != nil {
		return nil, err
	}
	switch input.Action {
	case "status":
		return map[string]any{"id": instance.service.ID, "team_device": actor}, nil
	case "members":
		return instance.store.TeamMembers(ctx, false)
	case "inbox", "outbox":
		direction := "in"
		if input.Action == "outbox" {
			direction = "out"
		}
		rows, err := instance.store.TeamList(ctx, direction, actor)
		views := make([]teamMessageView, 0, len(rows))
		for _, row := range rows {
			views = append(views, viewTeamMessage(row))
		}
		return views, err
	case "assign":
		err := instance.store.TeamAssign(ctx, actor, input.Ref, input.Member)
		return map[string]string{"assigned_member_id": input.Member}, err
	case "renew", "release":
		return instance.teamLease(ctx, actor, input)
	case "send":
		return instance.queueTeamMessage(ctx, actor, input, entity.MessageRecord{})
	}
	mail, err := instance.store.TeamMessage(ctx, "in", actor, input.Ref)
	if err != nil {
		return nil, err
	}
	input.Ref.Sender = mail.Record.Envelope.Sender
	switch input.Action {
	case "show":
		view := viewTeamMessage(mail)
		if view.State == entity.Delivered || view.State == entity.Reviewing || view.State == entity.Processed {
			message, err := instance.service.View(mail.Record)
			if err != nil {
				return nil, err
			}
			view.Payload, view.ReplyTo = message.Payload, message.ReplyTo
		}
		return view, nil
	case "claim":
		if mail.Record.State != entity.Delivered && mail.Record.State != entity.Reviewing {
			return nil, entity.ErrTeamConflict
		}
		message, err := instance.service.View(mail.Record)
		if err != nil {
			return nil, err
		}
		if message.ReplyTo != nil {
			return nil, errors.New("a reply cannot be claimed")
		}
		return instance.teamLease(ctx, actor, input)
	case "reply":
		return instance.queueTeamMessage(ctx, actor, input, mail.Record)
	default:
		return nil, entity.ErrInvalidMessage
	}
}

func (instance *runtime) teamLease(ctx context.Context, actor entity.TeamDevice, input teamRequest) (teamMessageView, error) {
	mail, lease, err := instance.store.TeamLease(ctx, actor, input.Ref, input.Action, input.Lease, uuid.NewString(), input.Project, time.Now())
	view := viewTeamMessage(mail)
	view.Lease = lease
	return view, err
}

func (instance *runtime) queueTeamMessage(ctx context.Context, actor entity.TeamDevice, input teamRequest, inbound entity.MessageRecord) (any, error) {
	submission := usecase.TeamSubmission{
		Recipient: input.Recipient, OperationID: input.OperationID, Ref: input.Ref, Lease: input.Lease, Message: *input.Message,
	}
	id, err := instance.service.SubmitTeamMessage(ctx, instance.store, actor, submission, inbound, instance.validateAddress)
	if err != nil {
		return nil, err
	}
	if input.Action == "reply" {
		return map[string]string{"result_message_id": id, "status": entity.Processed}, nil
	}
	result, err := instance.store.Message(ctx, "out", entity.MessageRef{Sender: instance.service.ID, ID: id})
	if err != nil {
		return nil, err
	}
	return map[string]string{"message_id": id, "status": result.State, "operation_id": input.OperationID}, nil
}

func runTeamRequest(ctx context.Context, out io.Writer, input teamRequest) (bool, error) {
	client, err := teamClient()
	if client == nil {
		return false, err
	}
	return true, writeTeamRequest(ctx, out, client, input)
}

func writeTeamRequest(ctx context.Context, out io.Writer, client *teamClientConfig, input teamRequest) error {
	var result json.RawMessage
	if err := client.request(ctx, "/v1/team/mail", input, &result); err != nil {
		return err
	}
	return writeJSON(out, result)
}

func Assign(ctx context.Context, cmd *cli.Command) error {
	ref, err := reference(cmd)
	if err != nil {
		return err
	}
	member := cmd.String("member")
	if !driver.ValidID(member) {
		return errors.New("set --member to the new assignee's ID")
	}
	if handled, err := runTeamRequest(ctx, cmd.Writer, teamRequest{Action: "assign", Ref: ref, Member: member}); handled || err != nil {
		return err
	}
	instance, _, err := openTeamServer(ctx)
	if err != nil {
		return err
	}
	defer instance.store.Close()
	return instance.store.TeamAssign(ctx, entity.TeamDevice{}, ref, member)
}

func Renew(ctx context.Context, cmd *cli.Command) error {
	return editTeamLease(ctx, cmd, "renew")
}

func Release(ctx context.Context, cmd *cli.Command) error {
	return editTeamLease(ctx, cmd, "release")
}

func editTeamLease(ctx context.Context, cmd *cli.Command, action string) error {
	ref, err := reference(cmd)
	if err != nil {
		return err
	}
	if !driver.ValidID(cmd.String("lease")) {
		return errors.New("set --lease to the token from message claim")
	}
	if handled, err := runTeamRequest(ctx, cmd.Writer, teamRequest{Action: action, Ref: ref, Lease: cmd.String("lease")}); handled || err != nil {
		return err
	}
	return errors.New("this command requires a joined team clone")
}
