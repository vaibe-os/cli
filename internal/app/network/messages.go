package network

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/urfave/cli/v3"
	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/adapters/repository"
	driver "vaibe-os/cli/internal/drivers/network"
	"vaibe-os/cli/internal/entity"
)

func Types(_ context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe message types")
	}
	root, err := instanceRoot()
	if err != nil {
		return err
	}
	types, err := repository.LoadMessageTypes(root)
	if err != nil {
		return err
	}
	return writeJSON(cmd.Writer, types.List())
}

func Send(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 1 || !driver.ValidID(cmd.Args().First()) {
		return errors.New("usage: vaibe message send <peer-id> --package <name> --type <type> --file <json-file|->")
	}
	message, err := readMessage(cmd)
	if err != nil {
		return err
	}
	member := cmd.String("member")
	visibility := cmd.String("visibility")
	if visibility != "" || member != "" {
		switch {
		case visibility == entity.TeamGeneral && member == "":
		case (visibility == entity.TeamAssigned || visibility == entity.TeamPrivate) && driver.ValidID(member):
		default:
			return errors.New("use --visibility general without a member, or assigned/private with --member <id>")
		}
		message.Address = &entity.TeamAddress{Visibility: visibility, MemberID: member}
	}
	operation := cmd.String("operation-id")
	if operation == "" {
		operation = uuid.NewString()
	} else if !driver.ValidID(operation) {
		return errors.New("operation ID must be a UUID")
	}
	if handled, err := runTeamRequest(ctx, cmd.Writer, teamRequest{
		Action: "send", Message: &message, Recipient: cmd.Args().First(), OperationID: operation,
	}); handled || err != nil {
		if handled && err != nil {
			return fmt.Errorf("%w (retry with --operation-id %s)", err, operation)
		}
		return err
	}
	if cmd.IsSet("operation-id") {
		return errors.New("--operation-id requires a joined team clone")
	}
	instance, err := openRuntime()
	if err != nil {
		return err
	}
	defer instance.store.Close()
	if err := instance.validateAddress(cmd.Args().First(), message.Address); err != nil {
		return err
	}
	id, err := instance.service.Send(ctx, cmd.Args().First(), message)
	if err != nil {
		return err
	}
	return writeJSON(cmd.Writer, map[string]string{"message_id": id, "status": entity.Queued})
}

func (instance *runtime) validateAddress(recipient string, address *entity.TeamAddress) error {
	if address == nil || (address.Visibility == entity.TeamGeneral && address.MemberID == "") {
		return nil
	}
	if address.Visibility == entity.TeamAssigned || address.Visibility == entity.TeamPrivate {
		for _, member := range instance.peerMembers[recipient] {
			if member.ID == address.MemberID {
				return nil
			}
		}
	}
	return entity.ErrTeamRecipient
}

func Inbox(ctx context.Context, cmd *cli.Command) error {
	return list(ctx, cmd, "in")
}

func Outbox(ctx context.Context, cmd *cli.Command) error {
	return list(ctx, cmd, "out")
}

type messageView struct {
	ID        string    `json:"message_id"`
	Sender    string    `json:"sender"`
	Recipient string    `json:"recipient"`
	ExpiresAt time.Time `json:"expires_at"`
	entity.MessageRecord
	TeamAddress *entity.TeamAddress `json:"team_address,omitempty"`
	Payload     json.RawMessage     `json:"payload,omitempty"`
	ReplyTo     *entity.MessageRef  `json:"reply_to,omitempty"`
}

func viewMessage(record entity.MessageRecord) messageView {
	env := record.Envelope
	return messageView{
		ID: env.ID, Sender: env.Sender, Recipient: env.Recipient, ExpiresAt: env.ExpiresAt,
		MessageRecord: record, TeamAddress: record.Address,
	}
}

func list(ctx context.Context, cmd *cli.Command, direction string) error {
	if cmd.NArg() != 0 {
		return errors.New("message list takes no arguments")
	}
	action := "inbox"
	if direction == "out" {
		action = "outbox"
	}
	if handled, err := runTeamRequest(ctx, cmd.Writer, teamRequest{Action: action}); handled || err != nil {
		return err
	}
	instance, err := openRuntime()
	if err != nil {
		return err
	}
	defer instance.store.Close()
	if err := instance.store.Expire(ctx, time.Now()); err != nil {
		return err
	}
	records, err := instance.store.List(ctx, direction)
	if err != nil {
		return err
	}
	result := make([]messageView, 0, len(records))
	for _, record := range records {
		result = append(result, viewMessage(record))
	}
	return writeJSON(cmd.Writer, result)
}

func Show(ctx context.Context, cmd *cli.Command) error {
	ref, err := reference(cmd)
	if err != nil {
		return err
	}
	if handled, err := runTeamRequest(ctx, cmd.Writer, teamRequest{Action: "show", Ref: ref}); handled || err != nil {
		return err
	}
	instance, err := openRuntime()
	if err != nil {
		return err
	}
	defer instance.store.Close()
	if err := instance.store.Expire(ctx, time.Now()); err != nil {
		return err
	}
	record, err := instance.store.Message(ctx, "in", ref)
	if err != nil {
		return err
	}
	view := viewMessage(record)
	if record.State == entity.Delivered || record.State == entity.Processed || record.State == entity.Reviewing {
		message, err := instance.service.View(record)
		if err != nil {
			return err
		}
		view.Payload, view.ReplyTo = message.Payload, message.ReplyTo
	}
	return writeJSON(cmd.Writer, view)
}

func Claim(ctx context.Context, cmd *cli.Command) error {
	ref, err := reference(cmd)
	if err != nil {
		return err
	}
	project := cmd.String("project")
	root, err := instanceRoot()
	if err != nil {
		return err
	}
	if project != "" {
		if err := checkReviewProject(root, project); err != nil {
			return err
		}
	}
	if handled, err := runTeamRequest(ctx, cmd.Writer, teamRequest{Action: "claim", Ref: ref, Project: project}); handled || err != nil {
		return err
	}
	if project == "" {
		return errors.New("specify an existing local project folder name with --project")
	}
	instance, err := openRuntimeAt(root)
	if err != nil {
		return err
	}
	defer instance.store.Close()
	if err := instance.store.RequireLocalMessage(ctx, ref); err != nil {
		return err
	}
	if err := instance.service.Claim(ctx, ref, project); err != nil {
		return err
	}
	return writeJSON(cmd.Writer, map[string]string{"status": entity.Reviewing, "review_project": project})
}

func validProjectName(project string) bool {
	return filepath.IsLocal(project) && fs.ValidPath(project) && !strings.ContainsAny(project, "/\\") && project != "."
}

// ReviewProjects lists the project folders accepted by message claim.
func ReviewProjects(root string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, "projects"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if checkReviewProject(root, entry.Name()) == nil {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

func checkReviewProject(root, project string) error {
	if !validProjectName(project) {
		return errors.New("specify an existing local project folder name")
	}
	tree, err := os.OpenRoot(filepath.Join(root, "projects"))
	if err != nil {
		return err
	}
	defer tree.Close()
	data, err := tree.ReadFile(filepath.Join(project, "vaibe.yaml"))
	if err != nil {
		return err
	}
	var manifest struct{ Schema struct{ Kind string } }
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return err
	}
	if manifest.Schema.Kind != "Project" {
		return errors.New("specified folder must declare a Project")
	}
	return nil
}

func Decide(ctx context.Context, cmd *cli.Command) error {
	ref, err := reference(cmd)
	if err != nil {
		return err
	}
	retry, reject := cmd.Bool("retry-package"), cmd.Bool("reject-package")
	suppliedPayload := cmd.IsSet("file") || cmd.IsSet("package") || cmd.IsSet("type") || cmd.IsSet("version")
	if (retry && reject) || ((retry || reject) && suppliedPayload) {
		return errors.New("choose --retry-package, --reject-package, or a reply payload")
	}
	if (retry || reject) && cmd.IsSet("lease") {
		return errors.New("package resolution uses no review lease")
	}
	client, err := teamClient()
	if err != nil {
		return err
	}
	if client != nil {
		if retry || reject {
			return errors.New("ask the team server operator to resolve the package")
		}
		if !driver.ValidID(cmd.String("lease")) {
			return errors.New("set --lease to the token from message claim")
		}
		message, err := readMessage(cmd)
		if err != nil {
			return err
		}
		return writeTeamRequest(ctx, cmd.Writer, client, teamRequest{Action: "reply", Ref: ref, Lease: cmd.String("lease"), Message: &message})
	}
	if cmd.IsSet("lease") {
		return errors.New("--lease requires a joined team clone")
	}
	instance, err := openRuntime()
	if err != nil {
		return err
	}
	defer instance.store.Close()
	var id string
	if retry || reject {
		id, err = instance.service.ResolvePackage(ctx, ref, reject)
	} else {
		if err := instance.store.RequireLocalMessage(ctx, ref); err != nil {
			return err
		}
		var message entity.Message
		message, err = readMessage(cmd)
		if err == nil {
			id, err = instance.service.Reply(ctx, ref, message)
		}
	}
	if err != nil {
		return err
	}
	record, err := instance.store.Message(ctx, "in", ref)
	if err != nil {
		return err
	}
	return writeJSON(cmd.Writer, map[string]string{"result_message_id": id, "status": record.State})
}

func reference(cmd *cli.Command) (entity.MessageRef, error) {
	ref := entity.MessageRef{ID: cmd.Args().First(), Sender: cmd.String("sender")}
	if cmd.NArg() != 1 || !driver.ValidID(ref.ID) || (ref.Sender != "" && !driver.ValidID(ref.Sender)) {
		return ref, errors.New("specify one message UUID and optionally --sender <peer-id>")
	}
	return ref, nil
}

func readMessage(cmd *cli.Command) (entity.Message, error) {
	message := entity.Message{MessageType: entity.MessageType{
		Package: cmd.String("package"), Name: cmd.String("type"), Version: cmd.Int("version"),
	}}
	filename := cmd.String("file")
	if filename == "" || message.Package == "" || message.Name == "" || message.Version < 1 {
		return message, errors.New("set --package, --type, --file and an optional positive --version")
	}
	input := cmd.Reader
	if input == nil {
		input = os.Stdin
	}
	if filename != "-" {
		file, err := os.Open(filename)
		if err != nil {
			return message, err
		}
		defer file.Close()
		input = file
	}
	payload, err := io.ReadAll(io.LimitReader(input, entity.MessageLimit+1))
	if err != nil {
		return message, err
	}
	if len(payload) > entity.MessageLimit || !json.Valid(payload) {
		return message, fmt.Errorf("payload must be valid JSON and at most %d bytes", entity.MessageLimit)
	}
	message.Payload = payload
	return message, nil
}
