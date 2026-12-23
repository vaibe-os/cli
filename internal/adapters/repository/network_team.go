package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"vaibe-os/cli/internal/entity"
)

const teamTables = `
CREATE TABLE IF NOT EXISTS mail_questions (
 sender TEXT NOT NULL, proposal TEXT NOT NULL, note INTEGER NOT NULL, assignee INTEGER NOT NULL, question TEXT UNIQUE NOT NULL,
 answer TEXT NOT NULL DEFAULT '', published INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(sender,proposal,note)
);
CREATE TABLE IF NOT EXISTS mail_closed (sender TEXT NOT NULL,proposal TEXT NOT NULL, PRIMARY KEY(sender,proposal));
CREATE TABLE IF NOT EXISTS team_enabled (enabled INTEGER PRIMARY KEY CHECK(enabled=1));
CREATE TABLE IF NOT EXISTS team_members (
	id TEXT PRIMARY KEY, name TEXT NOT NULL, published INTEGER NOT NULL DEFAULT 0, revoked INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS team_admins (member TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS team_devices (
	id TEXT PRIMARY KEY, member TEXT NOT NULL, secret TEXT NOT NULL, revoked INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS team_invites (
	digest TEXT PRIMARY KEY, member TEXT NOT NULL, expires INTEGER NOT NULL, device TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS team_mail (
	direction TEXT NOT NULL, sender TEXT NOT NULL, id TEXT NOT NULL,
	visibility TEXT NOT NULL, member TEXT NOT NULL, actor TEXT NOT NULL DEFAULT '',
	device TEXT NOT NULL DEFAULT '', fence TEXT NOT NULL DEFAULT '', until_at INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(direction,sender,id)
);
CREATE TABLE IF NOT EXISTS team_operations (
	device TEXT NOT NULL, operation TEXT NOT NULL, digest TEXT NOT NULL, result TEXT NOT NULL,
	PRIMARY KEY(device,operation)
);
CREATE TABLE IF NOT EXISTS team_audit (
	at INTEGER NOT NULL, action TEXT NOT NULL, member TEXT NOT NULL, device TEXT NOT NULL,
	sender TEXT NOT NULL, message_id TEXT NOT NULL, target TEXT NOT NULL
);
`

type teamQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (store *NetworkStore) EnableTeam(ctx context.Context) error {
	_, err := store.db.ExecContext(ctx, "INSERT OR IGNORE INTO team_enabled VALUES(1)")
	return err
}

func teamEnabled(ctx context.Context, db teamQuery) (bool, error) {
	var enabled bool
	err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM team_enabled)").Scan(&enabled)
	return enabled, err
}

func (store *NetworkStore) TeamEnabled(ctx context.Context) (bool, error) {
	return teamEnabled(ctx, store.db)
}

func (store *NetworkStore) TeamInvite(ctx context.Context, member entity.TeamMember, digest string, expires time.Time) error {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO team_members(id,name) SELECT ?,? WHERE ?<>''", member.ID, member.Name, member.Name); err != nil {
		return err
	}
	var active bool
	if err := tx.QueryRowContext(ctx, "SELECT revoked=0 FROM team_members WHERE id=?", member.ID).Scan(&active); err != nil {
		return err
	}
	if !active {
		return entity.ErrTeamAccess
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO team_invites(digest,member,expires) VALUES(?,?,?)",
		digest, member.ID, expires.Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

func (store *NetworkStore) TeamEnroll(ctx context.Context, invite, device, secret string, now time.Time) (entity.TeamDevice, error) {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return entity.TeamDevice{}, err
	}
	defer tx.Rollback()
	var member, used string
	var expires int64
	err = tx.QueryRowContext(ctx, `SELECT i.member,i.device,i.expires FROM team_invites i
		JOIN team_members m ON m.id=i.member WHERE i.digest=? AND m.revoked=0`, invite).Scan(&member, &used, &expires)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (used != "" && used != device || used == "" && expires <= now.Unix())) {
		return entity.TeamDevice{}, entity.ErrTeamAccess
	}
	if err != nil {
		return entity.TeamDevice{}, err
	}
	if used == "" {
		result, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO team_devices(id,member,secret) VALUES(?,?,?)", device, member, secret)
		if err := teamChanged(result, err); err != nil {
			return entity.TeamDevice{}, err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE team_invites SET device=? WHERE digest=?", device, invite); err != nil {
			return entity.TeamDevice{}, err
		}
	}
	actor, err := teamAuthenticate(ctx, tx, device, secret)
	if err != nil {
		return actor, err
	}
	return actor, tx.Commit()
}

func teamAuthenticate(ctx context.Context, db teamQuery, device, secret string) (entity.TeamDevice, error) {
	actor := entity.TeamDevice{ID: device}
	err := db.QueryRowContext(ctx, `SELECT d.member FROM team_devices d JOIN team_members m ON m.id=d.member
		WHERE d.id=? AND d.secret=? AND d.revoked=0 AND m.revoked=0`, device, secret).Scan(&actor.MemberID)
	if errors.Is(err, sql.ErrNoRows) {
		err = entity.ErrTeamAccess
	}
	return actor, err
}

func (store *NetworkStore) TeamAuthenticate(ctx context.Context, device, secret string) (entity.TeamDevice, error) {
	return teamAuthenticate(ctx, store.db, device, secret)
}

func teamActive(ctx context.Context, tx *sql.Tx, actor entity.TeamDevice) error {
	var active bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM team_devices d JOIN team_members m ON m.id=d.member
		WHERE d.id=? AND d.member=? AND d.revoked=0 AND m.revoked=0)`, actor.ID, actor.MemberID).Scan(&active)
	if err == nil && !active {
		err = entity.ErrTeamAccess
	}
	return err
}

func (store *NetworkStore) TeamMembers(ctx context.Context, published bool) ([]entity.TeamMember, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT id,name FROM team_members WHERE revoked=0 AND
		(?=0 OR (published=1 AND EXISTS(SELECT 1 FROM team_devices WHERE member=team_members.id AND revoked=0)))
		ORDER BY name,id`, published)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []entity.TeamMember{}
	for rows.Next() {
		var m entity.TeamMember
		if err := rows.Scan(&m.ID, &m.Name); err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	return result, rows.Err()
}

func (store *NetworkStore) TeamDevices(ctx context.Context) ([]entity.TeamDevice, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT d.member,d.id FROM team_devices d JOIN team_members m ON m.id=d.member
		WHERE d.revoked=0 AND m.revoked=0 ORDER BY d.member,d.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []entity.TeamDevice{}
	for rows.Next() {
		var d entity.TeamDevice
		if err := rows.Scan(&d.MemberID, &d.ID); err != nil {
			return nil, err
		}
		result = append(result, d)
	}
	return result, rows.Err()
}

func (store *NetworkStore) TeamPublish(ctx context.Context, member string, published bool) error {
	return teamChanged(store.db.ExecContext(ctx, `UPDATE team_members SET published=?1 WHERE id=?2 AND revoked=0
		AND (?1=0 OR published=1 OR (SELECT COUNT(*) FROM team_members WHERE published=1 AND revoked=0)<?3)`,
		published, member, entity.TeamDirectoryLimit))
}

func (store *NetworkStore) TeamAdmin(ctx context.Context, member string, enabled bool) error {
	if !enabled {
		_, err := store.db.ExecContext(ctx, "DELETE FROM team_admins WHERE member=?", member)
		return err
	}
	return teamChanged(store.db.ExecContext(ctx, `INSERT INTO team_admins(member)
		SELECT id FROM team_members WHERE id=? AND revoked=0 ON CONFLICT(member) DO UPDATE SET member=excluded.member`, member))
}

func (store *NetworkStore) TeamRevoke(ctx context.Context, id string, device bool) error {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	table, column := "team_members", "actor"
	if device {
		table, column = "team_devices", "device"
	}
	if err := teamChanged(tx.ExecContext(ctx, "UPDATE "+table+" SET revoked=1 WHERE id=?", id)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE team_mail SET until_at=0 WHERE direction='in' AND `+column+`=?
		AND EXISTS(SELECT 1 FROM messages m WHERE m.direction='in' AND m.sender=team_mail.sender AND m.id=team_mail.id AND m.state='reviewing')`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func teamChanged(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		err = entity.ErrTeamConflict
	}
	return err
}

func teamInbound(ctx context.Context, tx *sql.Tx, record entity.MessageRecord) error {
	if record.Type.Package == entity.ProtocolPackage || record.Reason == "recipient-unavailable" {
		return nil
	}
	enabled, err := teamEnabled(ctx, tx)
	if err != nil {
		return err
	}
	address := entity.TeamAddress{Visibility: entity.TeamGeneral}
	if record.Address != nil {
		address = *record.Address
	}
	if !enabled {
		if address.Visibility != entity.TeamGeneral || address.MemberID != "" {
			return entity.ErrTeamRecipient
		}
		return nil
	}
	if record.Type.Question() && record.ReplyTo != nil {
		// The author is resolved locally, never from a remote user ID.
		address.Visibility = entity.TeamPrivate
		err := tx.QueryRowContext(ctx, `SELECT actor FROM team_mail WHERE direction='out' AND sender=? AND id=? AND actor<>'' AND NOT EXISTS (SELECT 1 FROM mail_closed WHERE sender=? AND proposal=?)`, record.ReplyTo.Sender, record.ReplyTo.ID, record.ReplyTo.Sender, record.ReplyTo.ID).Scan(&address.MemberID)
		if err != nil {
			return entity.ErrTeamRecipient
		}
	}
	// A reply to a team message inherits the original internal audience.
	inherited := false
	if record.ReplyTo != nil && !record.Type.Question() {
		err := tx.QueryRowContext(ctx, `SELECT visibility,member FROM team_mail
			WHERE direction='out' AND sender=? AND id=?`, record.ReplyTo.Sender, record.ReplyTo.ID).
			Scan(&address.Visibility, &address.MemberID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		inherited = err == nil
	}
	switch address.Visibility {
	case entity.TeamGeneral:
		if address.MemberID != "" {
			return entity.ErrTeamRecipient
		}
	case entity.TeamAssigned, entity.TeamPrivate:
		if !inherited {
			var active bool
			err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM team_members m WHERE m.id=? AND m.revoked=0
				AND (m.published=1 OR ?) AND EXISTS(SELECT 1 FROM team_devices WHERE member=m.id AND revoked=0))`, address.MemberID, record.Type.Question()).Scan(&active)
			if err != nil {
				return err
			}
			if !active {
				return entity.ErrTeamRecipient
			}
		}
	default:
		return entity.ErrTeamRecipient
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO team_mail(direction,sender,id,visibility,member) VALUES('in',?,?,?,?)`,
		record.Envelope.Sender, record.Envelope.ID, address.Visibility, address.MemberID)
	return err
}

const teamMailFrom = ` FROM messages m JOIN team_mail t ON t.direction=m.direction AND t.sender=m.sender AND t.id=m.id
	WHERE m.direction=? AND (t.visibility<>'private' OR t.member=?)
	AND (?='' OR m.id=?) AND (?='' OR m.sender=?)`

func teamMessages(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, direction, member string, ref entity.MessageRef) ([]entity.TeamMail, error) {
	columns := "m." + strings.ReplaceAll(recordColumns, ",", ",m.")
	if ref.ID == "" {
		columns = strings.Replace(columns, "m.wire", "''", 1)
	}
	rows, err := db.QueryContext(ctx, "SELECT "+columns+",t.visibility,t.member,t.actor,t.until_at"+teamMailFrom+" ORDER BY m.rowid DESC",
		direction, member, ref.ID, ref.ID, ref.Sender, ref.Sender)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []entity.TeamMail{}
	for rows.Next() {
		var mail entity.TeamMail
		var expires, until int64
		r := &mail.Record
		e := &r.Envelope
		if err := rows.Scan(&e.Sender, &e.ID, &e.Recipient, &expires, &r.Wire, &r.Digest, &r.Type.Package, &r.Type.Name,
			&r.Type.Version, &r.State, &r.Reason, &r.ResultID, &r.Project, &r.Attempts,
			&mail.Address.Visibility, &mail.Address.MemberID, &mail.Actor, &until); err != nil {
			return nil, err
		}
		e.ExpiresAt = time.Unix(expires, 0).UTC()
		if until != 0 {
			mail.LeaseUntil = time.Unix(until, 0).UTC()
		}
		list = append(list, mail)
	}
	return list, rows.Err()
}

func (store *NetworkStore) TeamList(ctx context.Context, direction string, actor entity.TeamDevice) ([]entity.TeamMail, error) {
	return store.readTeamMessages(ctx, direction, actor, entity.MessageRef{})
}

func (store *NetworkStore) readTeamMessages(ctx context.Context, direction string, actor entity.TeamDevice, ref entity.MessageRef) ([]entity.TeamMail, error) {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := teamActive(ctx, tx, actor); err != nil {
		return nil, err
	}
	messages, err := teamMessages(ctx, tx, direction, actor.MemberID, ref)
	if err != nil {
		return nil, err
	}
	return messages, tx.Commit()
}

func singleTeamMessage(list []entity.TeamMail, err error) (entity.TeamMail, error) {
	if err != nil {
		return entity.TeamMail{}, err
	}
	if len(list) == 0 {
		return entity.TeamMail{}, entity.ErrMessageNotFound
	}
	if len(list) != 1 {
		return entity.TeamMail{}, errors.New("ambiguous message ID; specify its sender")
	}
	return list[0], nil
}

func (store *NetworkStore) TeamMessage(ctx context.Context, direction string, actor entity.TeamDevice, ref entity.MessageRef) (entity.TeamMail, error) {
	return singleTeamMessage(store.readTeamMessages(ctx, direction, actor, ref))
}

func auditTeam(ctx context.Context, tx *sql.Tx, actor entity.TeamDevice, action string, ref entity.MessageRef, target string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO team_audit VALUES(?,?,?,?,?,?,?)", time.Now().Unix(), action,
		actor.MemberID, actor.ID, ref.Sender, ref.ID, target)
	return err
}

func (store *NetworkStore) TeamLease(ctx context.Context, actor entity.TeamDevice, ref entity.MessageRef,
	action, fence, newFence, project string, now time.Time) (entity.TeamMail, string, error) {
	var mail entity.TeamMail
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return mail, "", err
	}
	defer tx.Rollback()
	if err := teamActive(ctx, tx, actor); err != nil {
		return mail, "", err
	}
	mail, err = singleTeamMessage(teamMessages(ctx, tx, "in", actor.MemberID, ref))
	if err != nil {
		return mail, "", err
	}
	ref.Sender = mail.Record.Envelope.Sender
	var owner, previousFence string
	if err := tx.QueryRowContext(ctx, `SELECT device,fence FROM team_mail WHERE direction='in' AND sender=? AND id=?`,
		ref.Sender, ref.ID).Scan(&owner, &previousFence); err != nil {
		return mail, "", err
	}
	active := mail.LeaseUntil.After(now)
	owned := active && owner == actor.ID
	state := mail.Record.State
	switch action {
	case "claim":
		if (mail.Address.Visibility != entity.TeamGeneral && mail.Address.MemberID != actor.MemberID) ||
			(state != entity.Delivered && state != entity.Reviewing) {
			return mail, "", entity.ErrTeamConflict
		}
		if active {
			return mail, "", entity.ErrTeamConflict
		}
		if project != "" && mail.Record.Project != "" && project != mail.Record.Project {
			return mail, "", entity.ErrTeamConflict
		}
		fence = newFence
	case "renew", "release":
		if !owned || state != entity.Reviewing || previousFence != fence {
			return mail, "", entity.ErrTeamConflict
		}
	default:
		return mail, "", entity.ErrTeamConflict
	}
	until := now.Add(entity.TeamLeaseTTL).Truncate(time.Second)
	if project == "" {
		project = mail.Record.Project
	}
	mail.Actor, mail.LeaseUntil, mail.Record.State, mail.Record.Project = actor.MemberID, until, entity.Reviewing, project
	if action == "release" {
		fence = ""
		mail.LeaseUntil, mail.Actor, mail.Record.State = time.Time{}, "", entity.Delivered
	}
	var untilUnix int64
	if !mail.LeaseUntil.IsZero() {
		untilUnix = mail.LeaseUntil.Unix()
	}
	device := actor.ID
	if action == "release" {
		device = ""
	}
	if _, err := tx.ExecContext(ctx, `UPDATE team_mail SET actor=?,device=?,fence=?,until_at=?
		WHERE direction='in' AND sender=? AND id=?`, mail.Actor, device, fence, untilUnix, ref.Sender, ref.ID); err != nil {
		return mail, "", err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE messages SET state=?,project=? WHERE direction='in' AND sender=? AND id=?`,
		mail.Record.State, project, ref.Sender, ref.ID); err != nil {
		return mail, "", err
	}
	if err := auditTeam(ctx, tx, actor, action, ref, project); err != nil {
		return mail, "", err
	}
	return mail, fence, tx.Commit()
}

func (store *NetworkStore) TeamAssign(ctx context.Context, actor entity.TeamDevice, ref entity.MessageRef, member string) error {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	admin := actor.ID == ""
	if !admin {
		if err := teamActive(ctx, tx, actor); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM team_admins WHERE member=?)", actor.MemberID).Scan(&admin); err != nil {
			return err
		}
	}
	mail, err := singleTeamMessage(teamMessages(ctx, tx, "in", actor.MemberID, ref))
	if err != nil {
		return err
	}
	if mail.Address.Visibility == entity.TeamPrivate ||
		(!admin && (mail.Address.Visibility != entity.TeamAssigned || mail.Address.MemberID != actor.MemberID)) ||
		(mail.Record.State != entity.Delivered && mail.Record.State != entity.Reviewing && mail.Record.State != entity.AwaitingPackage) {
		return entity.ErrTeamConflict
	}
	var active bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM team_members WHERE id=? AND revoked=0)", member).Scan(&active); err != nil {
		return err
	}
	if !active {
		return entity.ErrTeamRecipient
	}
	if mail.Address.Visibility == entity.TeamAssigned && mail.Address.MemberID == member {
		return tx.Commit()
	}
	if admin && mail.Address.Visibility == entity.TeamGeneral && mail.LeaseUntil.After(time.Now()) {
		return entity.ErrTeamConflict
	}
	ref.Sender = mail.Record.Envelope.Sender
	if _, err := tx.ExecContext(ctx, `UPDATE team_mail SET visibility='assigned',member=?,actor='',device='',fence='',until_at=0
		WHERE direction='in' AND sender=? AND id=?`, member, ref.Sender, ref.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE messages SET state='delivered' WHERE direction='in' AND sender=? AND id=? AND state='reviewing'`,
		ref.Sender, ref.ID); err != nil {
		return err
	}
	if err := auditTeam(ctx, tx, actor, "assign", ref, member); err != nil {
		return err
	}
	return tx.Commit()
}

// TeamQueue commits the shared outbox, lease transition, and idempotency record together.
func (store *NetworkStore) TeamQueue(ctx context.Context, actor entity.TeamDevice, key, digest string,
	ref entity.MessageRef, fence string, outgoing entity.MessageRecord) (string, error) {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if err := teamActive(ctx, tx, actor); err != nil {
		return "", err
	}
	var previous, previousDigest string
	err = tx.QueryRowContext(ctx, "SELECT digest,result FROM team_operations WHERE device=? AND operation=?",
		actor.ID, key).Scan(&previousDigest, &previous)
	if err == nil {
		if previousDigest != digest {
			return "", entity.ErrTeamConflict
		}
		return previous, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	address := entity.TeamAddress{Visibility: entity.TeamGeneral}
	action := "send"
	if ref.ID != "" {
		action = "reply"
		mail, err := singleTeamMessage(teamMessages(ctx, tx, "in", actor.MemberID, ref))
		if err != nil {
			return "", err
		}
		ref.Sender = mail.Record.Envelope.Sender
		var owner, currentFence string
		if err := tx.QueryRowContext(ctx, `SELECT device,fence FROM team_mail WHERE direction='in' AND sender=? AND id=?`,
			ref.Sender, ref.ID).Scan(&owner, &currentFence); err != nil {
			return "", err
		}
		if mail.Record.State != entity.Reviewing || owner != actor.ID || currentFence != fence ||
			!mail.LeaseUntil.After(time.Now()) || outgoing.Envelope.Recipient != ref.Sender {
			return "", entity.ErrTeamConflict
		}
		if outgoing.Type.Question() {
			return "", entity.ErrTeamConflict
		}
		if err = checkQuestions(ctx, tx, ref); err != nil {
			return "", err
		}
		address = mail.Address
	}
	if outgoing.Envelope.ID == "" {
		return "", entity.ErrTeamConflict
	}
	inserted, err := insertMessage(ctx, tx, "out", outgoing)
	if err != nil {
		return "", err
	}
	if !inserted {
		return "", entity.ErrTeamConflict
	}
	env := outgoing.Envelope
	if _, err := tx.ExecContext(ctx, `INSERT INTO team_mail(direction,sender,id,visibility,member,actor,device)
		VALUES('out',?,?,?,?,?,?)`, env.Sender, env.ID, address.Visibility, address.MemberID, actor.MemberID, actor.ID); err != nil {
		return "", err
	}
	if ref.ID != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE messages SET state='processed',result_id=? WHERE direction='in' AND sender=? AND id=?`,
			env.ID, ref.Sender, ref.ID); err != nil {
			return "", err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE team_mail SET until_at=0 WHERE direction='in' AND sender=? AND id=?`,
			ref.Sender, ref.ID); err != nil {
			return "", err
		}
	} else {
		ref = entity.MessageRef{Sender: env.Sender, ID: env.ID}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO team_operations VALUES(?,?,?,?)", actor.ID, key, digest, env.ID); err != nil {
		return "", err
	}
	if err := auditTeam(ctx, tx, actor, action, ref, env.ID); err != nil {
		return "", err
	}
	return env.ID, tx.Commit()
}

func (store *NetworkStore) TeamQueued(ctx context.Context, actor entity.TeamDevice, key, digest string) (string, error) {
	var previous, previousDigest string
	err := store.db.QueryRowContext(ctx, `SELECT o.digest,o.result FROM team_operations o JOIN team_devices d ON o.device=d.id
		JOIN team_members m ON d.member=m.id WHERE d.id=? AND d.member=? AND d.revoked=0 AND m.revoked=0 AND o.operation=?`,
		actor.ID, actor.MemberID, key).Scan(&previousDigest, &previous)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err == nil && previousDigest != digest {
		return "", entity.ErrTeamConflict
	}
	return previous, err
}

func (store *NetworkStore) RequireLocalMessage(ctx context.Context, ref entity.MessageRef) error {
	var shared bool
	err := store.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM team_mail
		WHERE direction='in' AND id=? AND (?='' OR sender=?))`, ref.ID, ref.Sender, ref.Sender).Scan(&shared)
	if err == nil && shared {
		err = errors.New("review this shared message from a joined team clone")
	}
	return err
}
