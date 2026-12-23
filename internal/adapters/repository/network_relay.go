package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"vaibe-os/cli/internal/entity"
	usecase "vaibe-os/cli/internal/usecase/network"
)

const mailboxLimit = 1000

const relayTable = `CREATE TABLE IF NOT EXISTS mailbox (
	sender TEXT NOT NULL, id TEXT NOT NULL, recipient TEXT NOT NULL,
	expires INTEGER NOT NULL, wire TEXT NOT NULL, digest TEXT NOT NULL, acknowledged INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(sender,id)
);
CREATE INDEX IF NOT EXISTS mailbox_recipient ON mailbox(recipient,acknowledged,expires);
CREATE TABLE IF NOT EXISTS relay_members (
	id TEXT PRIMARY KEY, signing_key TEXT NOT NULL, fingerprint TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS relay_isolations (name TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS relay_office_policy (enabled INTEGER PRIMARY KEY CHECK(enabled=1));
INSERT OR IGNORE INTO relay_office_policy SELECT 1 WHERE EXISTS (SELECT 1 FROM relay_isolations);
CREATE TABLE IF NOT EXISTS relay_member_profiles (
	id TEXT PRIMARY KEY, name TEXT NOT NULL, summary TEXT NOT NULL, encryption_key TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS relay_team_profiles (id TEXT PRIMARY KEY, members TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS relay_isolation_members (
	isolation TEXT NOT NULL, member_id TEXT NOT NULL, PRIMARY KEY(isolation,member_id)
);
CREATE INDEX IF NOT EXISTS relay_member_isolations ON relay_isolation_members(member_id,isolation);
CREATE TABLE IF NOT EXISTS relay_isolation_invites (
	digest TEXT PRIMARY KEY, isolation TEXT NOT NULL, expires INTEGER NOT NULL, member_id TEXT NOT NULL DEFAULT ''
);`

type RelayStore struct{ db *sql.DB }

func OpenRelayStore(directory string) (*RelayStore, error) {
	db, err := openNetworkDB(filepath.Join(directory, "relay.db"), relayTable)
	if err != nil {
		return nil, err
	}
	return &RelayStore{db: db}, nil
}

func (relay *RelayStore) Close() error { return relay.db.Close() }

var ErrRelayInvitationUnavailable = errors.New("relay invitation is invalid, expired or already used")
var ErrRelayOfficeNotFound = errors.New("relay office does not exist")
var ErrRelayOfficeRequired = errors.New("specify an office for this relay")

type RelayMember struct {
	ID          string
	SigningKey  string
	Fingerprint string
}

func (relay *RelayStore) AddOffice(ctx context.Context, name string) error {
	tx, err := relay.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO relay_office_policy VALUES(1)"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO relay_isolations VALUES(?)", name); err != nil {
		return err
	}
	return tx.Commit()
}

func (relay *RelayStore) RemoveOffice(ctx context.Context, name string) error {
	tx, err := relay.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "DELETE FROM relay_isolations WHERE name=?", name)
	if err != nil {
		return err
	}
	if removed, err := result.RowsAffected(); err != nil {
		return err
	} else if removed == 0 {
		return ErrRelayOfficeNotFound
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM relay_isolation_members WHERE isolation=?", name); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM relay_isolation_invites WHERE isolation=?", name); err != nil {
		return err
	}
	return tx.Commit()
}

type RelayOffice struct {
	Name    string `json:"name"`
	Members int    `json:"members"`
}

// RelayHasMembers reports whether the state already has identities pinned to the relay.
func RelayHasMembers(ctx context.Context, directory string) (bool, error) {
	db, err := openNetworkDBReadOnly(filepath.Join(directory, "relay.db"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer db.Close()
	var table bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name='relay_members')").Scan(&table); err != nil || !table {
		return false, err
	}
	var members bool
	err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM relay_members)").Scan(&members)
	return members, err
}

// InspectRelayOffices reads the current office policy without creating or migrating relay state.
func InspectRelayOffices(ctx context.Context, directory string) (offices []RelayOffice, restricted bool, err error) {
	db, err := openNetworkDBReadOnly(filepath.Join(directory, "relay.db"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer db.Close()
	var hasOffices, hasPolicy bool
	if err := db.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM sqlite_schema WHERE name='relay_isolations'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE name='relay_office_policy')`).Scan(&hasOffices, &hasPolicy); err != nil {
		return nil, false, err
	}
	if hasOffices {
		offices, err = (&RelayStore{db: db}).Offices(ctx)
		if err != nil {
			return nil, false, err
		}
	}
	if hasPolicy {
		err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM relay_office_policy)").Scan(&restricted)
	}
	return offices, restricted || len(offices) > 0, err
}

func (relay *RelayStore) Offices(ctx context.Context) ([]RelayOffice, error) {
	rows, err := relay.db.QueryContext(ctx, `SELECT i.name,count(m.member_id) FROM relay_isolations i
		LEFT JOIN relay_isolation_members m ON m.isolation=i.name GROUP BY i.name ORDER BY i.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	offices := []RelayOffice{}
	for rows.Next() {
		var office RelayOffice
		if err := rows.Scan(&office.Name, &office.Members); err != nil {
			return nil, err
		}
		offices = append(offices, office)
	}
	return offices, rows.Err()
}

func (relay *RelayStore) Invite(ctx context.Context, isolation, digest string, expires time.Time) error {
	result, err := relay.db.ExecContext(ctx, `INSERT INTO relay_isolation_invites(digest,isolation,expires)
		SELECT ?,?,? WHERE EXISTS (SELECT 1 FROM relay_isolations WHERE name=?)
		OR (?='' AND NOT EXISTS (SELECT 1 FROM relay_office_policy))`, digest, isolation, expires.Unix(), isolation, isolation)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		if isolation == "" {
			return ErrRelayOfficeRequired
		}
		return ErrRelayOfficeNotFound
	}
	return err
}

func (relay *RelayStore) Join(ctx context.Context, digest string, member RelayMember) error {
	tx, err := relay.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var isolation, claimed string
	err = tx.QueryRowContext(ctx, `SELECT isolation,member_id FROM relay_isolation_invites WHERE digest=? AND expires>?
		AND (isolation<>'' OR NOT EXISTS (SELECT 1 FROM relay_office_policy))`, digest, time.Now().Unix()).Scan(&isolation, &claimed)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && claimed != "" && claimed != member.ID) {
		return ErrRelayInvitationUnavailable
	}
	if err != nil {
		return err
	}
	var signing, fingerprint string
	err = tx.QueryRowContext(ctx, "SELECT signing_key,fingerprint FROM relay_members WHERE id=?", member.ID).Scan(&signing, &fingerprint)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = tx.ExecContext(ctx, "INSERT INTO relay_members(id,signing_key,fingerprint) VALUES(?,?,?)",
			member.ID, member.SigningKey, member.Fingerprint)
		if err != nil {
			return err
		}
	case err != nil:
		return err
	case signing != member.SigningKey || fingerprint != member.Fingerprint:
		return ErrRelayInvitationUnavailable
	}
	if isolation != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO relay_isolation_members(isolation,member_id) VALUES(?,?)
			ON CONFLICT(isolation,member_id) DO NOTHING`, isolation, member.ID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE relay_isolation_invites SET member_id=? WHERE digest=?", member.ID, digest); err != nil {
		return err
	}
	return tx.Commit()
}

func (relay *RelayStore) Member(ctx context.Context, id string) (RelayMember, bool, error) {
	member := RelayMember{ID: id}
	err := relay.db.QueryRowContext(ctx, `SELECT signing_key,fingerprint FROM relay_members
		WHERE id=? AND (NOT EXISTS (SELECT 1 FROM relay_office_policy)
			OR EXISTS (SELECT 1 FROM relay_isolation_members WHERE member_id=relay_members.id))`, id).
		Scan(&member.SigningKey, &member.Fingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		return member, false, nil
	}
	return member, err == nil, err
}

func (relay *RelayStore) Put(ctx context.Context, packet entity.Envelope, wire, digest string) error {
	return relay.put(ctx, packet, wire, digest, false)
}

const isolationJoin = `((NOT EXISTS (SELECT 1 FROM relay_office_policy)
	AND EXISTS (SELECT 1 FROM relay_members WHERE id=%[1]s)
	AND EXISTS (SELECT 1 FROM relay_members WHERE id=%[2]s))
	OR EXISTS (SELECT 1 FROM relay_isolation_members a
	JOIN relay_isolation_members b ON a.isolation=b.isolation
	WHERE a.member_id=%[1]s AND b.member_id=%[2]s))`

func (relay *RelayStore) PublishPeer(ctx context.Context, profile entity.RelayPeer) error {
	members, err := json.Marshal(profile.Members)
	if err != nil {
		return err
	}
	tx, err := relay.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `INSERT INTO relay_member_profiles(id,name,summary,encryption_key)
		SELECT id,?,?,? FROM relay_members WHERE id=? AND signing_key=?
		AND (NOT EXISTS (SELECT 1 FROM relay_office_policy)
		  OR EXISTS (SELECT 1 FROM relay_isolation_members WHERE member_id=relay_members.id))
		ON CONFLICT(id) DO UPDATE SET name=excluded.name,summary=excluded.summary
		WHERE relay_member_profiles.encryption_key=excluded.encryption_key`,
		profile.Name, profile.Summary, profile.EncryptionKey, profile.ID, profile.SigningKey)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return entity.ErrInvalidMessage
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO relay_team_profiles VALUES(?,?)
		ON CONFLICT(id) DO UPDATE SET members=excluded.members`, profile.ID, string(members)); err != nil {
		return err
	}
	return tx.Commit()
}

func (relay *RelayStore) Peers(ctx context.Context, id string) ([]entity.RelayPeer, error) {
	query := `SELECT m.id,p.name,p.summary,m.signing_key,p.encryption_key,COALESCE(t.members,'null') FROM relay_members m
		JOIN relay_member_profiles p ON p.id=m.id LEFT JOIN relay_team_profiles t ON t.id=m.id WHERE m.id<>?1 AND `
	rows, err := relay.db.QueryContext(ctx, query+fmt.Sprintf(isolationJoin, "?1", "m.id")+" ORDER BY p.name,m.id", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	peers := []entity.RelayPeer{}
	for rows.Next() {
		var peer entity.RelayPeer
		var members string
		if err := rows.Scan(&peer.ID, &peer.Name, &peer.Summary, &peer.SigningKey, &peer.EncryptionKey, &members); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(members), &peer.Members); err != nil {
			return nil, err
		}
		peers = append(peers, peer)
	}
	return peers, rows.Err()
}

func (relay *RelayStore) put(ctx context.Context, packet entity.Envelope, wire, digest string, isolated bool) error {
	tx, err := relay.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if isolated {
		var allowed bool
		if err := tx.QueryRowContext(ctx, "SELECT "+fmt.Sprintf(isolationJoin, "?1", "?2"), packet.Sender, packet.Recipient).Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return entity.ErrInvalidMessage
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM mailbox WHERE expires<=?", time.Now().Unix()); err != nil {
		return err
	}
	var existing string
	err = tx.QueryRowContext(ctx, "SELECT digest FROM mailbox WHERE sender=? AND id=?", packet.Sender, packet.ID).Scan(&existing)
	if err == nil {
		if existing != digest {
			return entity.ErrMessageConflict
		}
		return tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var pending int
	err = tx.QueryRowContext(ctx, "SELECT count(*) FROM mailbox WHERE recipient=? AND acknowledged=0", packet.Recipient).Scan(&pending)
	if err != nil {
		return err
	}
	if pending >= mailboxLimit {
		return entity.ErrMailboxFull
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO mailbox(sender,id,recipient,expires,wire,digest) VALUES(?,?,?,?,?,?)",
		packet.Sender, packet.ID, packet.Recipient, packet.ExpiresAt.Unix(), wire, digest)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (relay *RelayStore) Mailbox(ctx context.Context, recipient string) ([]usecase.MailboxItem, error) {
	return relay.mailbox(ctx, recipient, false)
}

func (relay *RelayStore) mailbox(ctx context.Context, recipient string, isolated bool) ([]usecase.MailboxItem, error) {
	now := time.Now().Unix()
	if _, err := relay.db.ExecContext(ctx, "DELETE FROM mailbox WHERE expires<=?", now); err != nil {
		return nil, err
	}
	query := `SELECT sender,id,wire FROM mailbox WHERE recipient=? AND acknowledged=0 AND expires>?`
	if isolated {
		query += " AND " + fmt.Sprintf(isolationJoin, "mailbox.sender", "mailbox.recipient")
	}
	rows, err := relay.db.QueryContext(ctx, query+" ORDER BY rowid LIMIT 16", recipient, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	batch := []usecase.MailboxItem{}
	total := 0
	for rows.Next() {
		var item usecase.MailboxItem
		if err := rows.Scan(&item.Sender, &item.ID, &item.Wire); err != nil {
			return nil, err
		}
		if total+len(item.Wire) > entity.MessageLimit {
			break
		}
		total += len(item.Wire)
		batch = append(batch, item)
	}
	return batch, rows.Err()
}

func (relay *RelayStore) Acknowledge(ctx context.Context, recipient string, ref entity.MessageRef) error {
	return relay.acknowledge(ctx, recipient, ref, false)
}

func (relay *RelayStore) acknowledge(ctx context.Context, recipient string, ref entity.MessageRef, isolated bool) error {
	query := "UPDATE mailbox SET acknowledged=1,wire='' WHERE recipient=? AND sender=? AND id=?"
	if isolated {
		query += " AND " + fmt.Sprintf(isolationJoin, "mailbox.sender", "mailbox.recipient")
	}
	_, err := relay.db.ExecContext(ctx, query,
		recipient, ref.Sender, ref.ID)
	return err
}

func (relay *RelayStore) Expire(ctx context.Context) error {
	now := time.Now().Unix()
	if _, err := relay.db.ExecContext(ctx, "DELETE FROM relay_isolation_invites WHERE expires<=?", now); err != nil {
		return err
	}
	_, err := relay.db.ExecContext(ctx, "DELETE FROM mailbox WHERE expires<=?", now)
	return err
}

type IsolatedRelayMailbox struct{ Store *RelayStore }

func (mailbox IsolatedRelayMailbox) Put(ctx context.Context, packet entity.Envelope, wire, digest string) error {
	return mailbox.Store.put(ctx, packet, wire, digest, true)
}

func (mailbox IsolatedRelayMailbox) Mailbox(ctx context.Context, recipient string) ([]usecase.MailboxItem, error) {
	return mailbox.Store.mailbox(ctx, recipient, true)
}

func (mailbox IsolatedRelayMailbox) Acknowledge(ctx context.Context, recipient string, ref entity.MessageRef) error {
	return mailbox.Store.acknowledge(ctx, recipient, ref, true)
}
