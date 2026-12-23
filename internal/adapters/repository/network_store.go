package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"vaibe-os/cli/internal/entity"
)

type NetworkStore struct{ db *sql.DB }

const messageTable = `CREATE TABLE IF NOT EXISTS messages (
	direction TEXT NOT NULL, sender TEXT NOT NULL, id TEXT NOT NULL, recipient TEXT NOT NULL,
	expires INTEGER NOT NULL, wire TEXT NOT NULL, digest TEXT NOT NULL,
	package TEXT NOT NULL, type TEXT NOT NULL, version INTEGER NOT NULL,
	state TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '', result_id TEXT NOT NULL DEFAULT '', project TEXT NOT NULL DEFAULT '',
	attempts INTEGER NOT NULL DEFAULT 0, next_attempt INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(direction, sender, id)
);
CREATE INDEX IF NOT EXISTS message_queue ON messages(direction, state, next_attempt, expires);
CREATE TABLE IF NOT EXISTS relay_peer_cache (
	relay_id TEXT NOT NULL, id TEXT NOT NULL, name TEXT NOT NULL, summary TEXT NOT NULL,
	signing_key TEXT NOT NULL, encryption_key TEXT NOT NULL, available INTEGER NOT NULL,
	PRIMARY KEY(relay_id,id)
);
CREATE TABLE IF NOT EXISTS relay_team_cache (relay_id TEXT NOT NULL, id TEXT NOT NULL, members TEXT NOT NULL, PRIMARY KEY(relay_id,id));`

func openNetworkDB(filename, schema string) (*sql.DB, error) {
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	location := url.URL{Scheme: "file", Path: filepath.ToSlash(filename)}
	params := location.Query()
	params.Add("_pragma", "busy_timeout(5000)")
	params.Add("_pragma", "synchronous(FULL)")
	params.Add("_pragma", "secure_delete(ON)")
	params.Set("_txlock", "immediate")
	location.RawQuery = params.Encode()
	db, err := sql.Open("sqlite", location.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func OpenNetworkStore(directory string) (*NetworkStore, error) {
	db, err := openNetworkDB(filepath.Join(directory, "messages.db"), messageTable+teamTables)
	if err != nil {
		return nil, err
	}
	return &NetworkStore{db: db}, nil
}

func (store *NetworkStore) Close() error { return store.db.Close() }

func InspectNetworkStore(directory string) (*NetworkStore, error) {
	db, err := openNetworkDBReadOnly(filepath.Join(directory, "messages.db"))
	if err != nil {
		return nil, err
	}
	return &NetworkStore{db: db}, nil
}

func openNetworkDBReadOnly(filename string) (*sql.DB, error) {
	if _, err := os.Stat(filename); err != nil {
		return nil, err
	}
	location := url.URL{Scheme: "file", Path: filepath.ToSlash(filename), RawQuery: "mode=ro&_pragma=busy_timeout(500)"}
	return sql.Open("sqlite", location.String())
}

func (store *NetworkStore) ReplaceRelayPeers(ctx context.Context, relayID string, peers []entity.RelayPeer) error {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE relay_peer_cache SET available=0 WHERE relay_id=? AND available=1", relayID); err != nil {
		return err
	}
	for _, peer := range peers {
		// Keep the first keys, including across periods without a common isolation.
		result, err := tx.ExecContext(ctx, `INSERT INTO relay_peer_cache(relay_id,id,name,summary,signing_key,encryption_key,available)
			VALUES(?,?,?,?,?,?,1) ON CONFLICT(relay_id,id) DO UPDATE SET name=excluded.name,summary=excluded.summary,available=1
			WHERE signing_key=excluded.signing_key AND encryption_key=excluded.encryption_key`,
			relayID, peer.ID, peer.Name, peer.Summary, peer.SigningKey, peer.EncryptionKey)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count == 0 {
			continue
		}
		members, err := json.Marshal(peer.Members)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO relay_team_cache VALUES(?,?,?)
			ON CONFLICT(relay_id,id) DO UPDATE SET members=excluded.members`, relayID, peer.ID, string(members)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (store *NetworkStore) RelayPeers(ctx context.Context, relayID string) ([]entity.RelayPeer, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT p.id,p.name,p.summary,p.signing_key,p.encryption_key,COALESCE(t.members,'null') FROM relay_peer_cache p
		LEFT JOIN relay_team_cache t ON p.relay_id=t.relay_id AND p.id=t.id WHERE p.relay_id=? AND p.available=1`, relayID)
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

type sqlExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func insertMessage(ctx context.Context, db sqlExecutor, direction string, record entity.MessageRecord) (bool, error) {
	envelope := record.Envelope
	result, err := db.ExecContext(ctx, `INSERT INTO messages
		(direction,sender,id,recipient,expires,wire,digest,package,type,version,state,reason)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(direction,sender,id) DO NOTHING`,
		direction, envelope.Sender, envelope.ID, envelope.Recipient, envelope.ExpiresAt.Unix(), record.Wire,
		record.Digest, record.Type.Package, record.Type.Name, record.Type.Version, record.State, record.Reason)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

func (store *NetworkStore) Enqueue(ctx context.Context, record entity.MessageRecord) error {
	inserted, err := insertMessage(ctx, store.db, "out", record)
	if err == nil && !inserted {
		return errors.New("outbound message ID already exists")
	}
	return err
}

func (store *NetworkStore) Receive(ctx context.Context, record entity.MessageRecord, response *entity.MessageRecord, ref *entity.MessageRef, state, reason string) error {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	inserted, err := insertMessage(ctx, tx, "in", record)
	if err != nil {
		return err
	}
	if !inserted {
		var digest string
		err := tx.QueryRowContext(ctx, "SELECT digest FROM messages WHERE direction='in' AND sender=? AND id=?",
			record.Envelope.Sender, record.Envelope.ID).Scan(&digest)
		if err != nil {
			return err
		}
		if digest != record.Digest {
			return entity.ErrMessageConflict
		}
		return tx.Commit()
	}
	if record.State == entity.Delivered {
		if err := bindResponse(ctx, tx, record); err != nil {
			return err
		}
	}
	if err := teamInbound(ctx, tx, record); err != nil {
		return err
	}
	if ref != nil {
		_, err := tx.ExecContext(ctx, `UPDATE messages SET state=?,reason=?
			WHERE direction='out' AND sender=? AND id=? AND recipient=? AND package<>?
			AND state IN ('queued','relayed','expired')`,
			state, reason, ref.Sender, ref.ID, record.Envelope.Sender, entity.ProtocolPackage)
		if err != nil {
			return err
		}
	}
	if response != nil {
		if _, err := insertMessage(ctx, tx, "out", *response); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (store *NetworkStore) Transition(ctx context.Context, record entity.MessageRecord, target, reason string, response *entity.MessageRecord) (string, error) {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	sender, id := record.Envelope.Sender, record.Envelope.ID
	var state, previousID string
	err = tx.QueryRowContext(ctx, "SELECT state,result_id FROM messages WHERE direction='in' AND sender=? AND id=?", sender, id).Scan(&state, &previousID)
	if err != nil {
		return "", err
	}
	if target == entity.Processed {
		if err := checkQuestions(ctx, tx, entity.MessageRef{Sender: sender, ID: id}); err != nil {
			return "", err
		}
	}
	if state == target {
		return previousID, tx.Commit()
	}
	if state != record.State {
		return "", fmt.Errorf("message status changed from %s to %s", record.State, state)
	}
	if target == entity.Delivered && record.State == entity.AwaitingPackage {
		if err := bindResponse(ctx, tx, record); err != nil {
			return "", err
		}
	}
	var resultID string
	if response != nil {
		if _, err := insertMessage(ctx, tx, "out", *response); err != nil {
			return "", err
		}
		resultID = response.Envelope.ID
	}
	_, err = tx.ExecContext(ctx, `UPDATE messages SET state=?,reason=?,result_id=?,
		wire=CASE WHEN ?='rejected' THEN '' ELSE wire END WHERE direction='in' AND sender=? AND id=?`,
		target, reason, resultID, target, sender, id)
	if err != nil {
		return "", err
	}
	return resultID, tx.Commit()
}

func (store *NetworkStore) Claim(ctx context.Context, ref entity.MessageRef, project string) error {
	result, err := store.db.ExecContext(ctx, `UPDATE messages SET state='reviewing',project=?
		WHERE direction='in' AND sender=? AND id=? AND state='delivered'`, project, ref.Sender, ref.ID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return errors.New("message has already been claimed or processed")
	}
	return err
}

const recordMetadata = "digest,package,type,version,state,reason,result_id,project,attempts"
const recordColumns = "sender,id,recipient,expires,wire," + recordMetadata

// Read current routing and the local message in the same snapshot. The
// original encrypted address can be stale after reassignment. A left join
// retains mail that predates team enrollment without inventing an audience.
func networkRecordSource(direction string) string {
	if direction == "in" {
		return ",t.visibility,t.member FROM messages m LEFT JOIN team_mail t USING(direction,sender,id) "
	}
	return ",NULL,NULL FROM messages m "
}

type rowScanner interface{ Scan(...any) error }

func scanNetworkRecord(row rowScanner) (entity.MessageRecord, error) {
	var record entity.MessageRecord
	var visibility, member sql.NullString
	var expires int64
	envelope := &record.Envelope
	err := row.Scan(&envelope.Sender, &envelope.ID, &envelope.Recipient, &expires, &record.Wire, &record.Digest,
		&record.Type.Package, &record.Type.Name, &record.Type.Version, &record.State, &record.Reason, &record.ResultID, &record.Project, &record.Attempts,
		&visibility, &member)
	if visibility.Valid {
		record.Address = &entity.TeamAddress{Visibility: visibility.String, MemberID: member.String}
	}
	envelope.ExpiresAt = time.Unix(expires, 0).UTC()
	return record, err
}

func (store *NetworkStore) Message(ctx context.Context, direction string, ref entity.MessageRef) (entity.MessageRecord, error) {
	rows, err := store.db.QueryContext(ctx, "SELECT "+recordColumns+networkRecordSource(direction)+
		"WHERE direction=? AND id=? AND (?='' OR sender=?) AND package<>? LIMIT 2",
		direction, ref.ID, ref.Sender, ref.Sender, entity.ProtocolPackage)
	if err != nil {
		return entity.MessageRecord{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return entity.MessageRecord{}, errors.Join(entity.ErrMessageNotFound, rows.Err())
	}
	record, err := scanNetworkRecord(rows)
	if err != nil {
		return record, err
	}
	if rows.Next() {
		return entity.MessageRecord{}, errors.New("ambiguous message ID; specify its sender")
	}
	return record, rows.Err()
}

func (store *NetworkStore) List(ctx context.Context, direction string) ([]entity.MessageRecord, error) {
	return store.records(ctx, "sender,id,recipient,expires,'',"+recordMetadata+networkRecordSource(direction),
		`WHERE direction=? AND package<>? ORDER BY m.rowid DESC`, direction, entity.ProtocolPackage)
}

func (store *NetworkStore) Due(ctx context.Context, now time.Time) ([]entity.MessageRecord, error) {
	return store.records(ctx, recordColumns+networkRecordSource("out"), `WHERE direction='out' AND state IN ('queued','relayed') AND next_attempt<=? AND expires>?
		ORDER BY next_attempt,rowid LIMIT 100`, now.Unix(), now.Unix())
}

func (store *NetworkStore) records(ctx context.Context, source, where string, args ...any) ([]entity.MessageRecord, error) {
	rows, err := store.db.QueryContext(ctx, "SELECT "+source+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := []entity.MessageRecord{}
	total := 0
	for rows.Next() {
		record, err := scanNetworkRecord(rows)
		if err != nil {
			return nil, err
		}
		if total+len(record.Wire) > entity.MessageLimit {
			break
		}
		total += len(record.Wire)
		records = append(records, record)
	}
	return records, rows.Err()
}

func (store *NetworkStore) Attempt(ctx context.Context, record entity.MessageRecord, state, reason string, next time.Time) error {
	_, err := store.db.ExecContext(ctx, `UPDATE messages SET state=?,reason=?,attempts=attempts+1,next_attempt=?
		WHERE direction='out' AND sender=? AND id=? AND state IN ('queued','relayed') AND attempts=?`,
		state, reason, next.Unix(), record.Envelope.Sender, record.Envelope.ID, record.Attempts)
	return err
}

func (store *NetworkStore) Expire(ctx context.Context, now time.Time) error {
	_, err := store.db.ExecContext(ctx, `UPDATE messages SET state='expired',
		wire=CASE WHEN state='awaiting-package' THEN '' ELSE wire END, reason='message expired'
		WHERE expires<=? AND ((direction='out' AND state IN ('queued','relayed')) OR (direction='in' AND state='awaiting-package'))`, now.Unix())
	return err
}
