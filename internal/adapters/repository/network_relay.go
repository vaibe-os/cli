package repository

import (
	"context"
	"database/sql"
	"errors"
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
CREATE INDEX IF NOT EXISTS mailbox_recipient ON mailbox(recipient,acknowledged,expires);`

type RelayStore struct{ db *sql.DB }

func OpenRelayStore(directory string) (*RelayStore, error) {
	db, err := openNetworkDB(filepath.Join(directory, "relay.db"), relayTable)
	if err != nil {
		return nil, err
	}
	return &RelayStore{db: db}, nil
}

func (relay *RelayStore) Close() error { return relay.db.Close() }

func (relay *RelayStore) Put(ctx context.Context, packet entity.Envelope, wire, digest string) error {
	tx, err := relay.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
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
	now := time.Now().Unix()
	if _, err := relay.db.ExecContext(ctx, "DELETE FROM mailbox WHERE expires<=?", now); err != nil {
		return nil, err
	}
	rows, err := relay.db.QueryContext(ctx, `SELECT sender,id,wire FROM mailbox WHERE recipient=? AND acknowledged=0 AND expires>?
		ORDER BY rowid LIMIT 16`, recipient, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	batch := []usecase.MailboxItem{}
	for rows.Next() {
		var item usecase.MailboxItem
		if err := rows.Scan(&item.Sender, &item.ID, &item.Wire); err != nil {
			return nil, err
		}
		batch = append(batch, item)
	}
	return batch, rows.Err()
}

func (relay *RelayStore) Acknowledge(ctx context.Context, recipient string, ref entity.MessageRef) error {
	_, err := relay.db.ExecContext(ctx, "UPDATE mailbox SET acknowledged=1,wire='' WHERE recipient=? AND sender=? AND id=?",
		recipient, ref.Sender, ref.ID)
	return err
}

func (relay *RelayStore) Expire(ctx context.Context) error {
	_, err := relay.db.ExecContext(ctx, "DELETE FROM mailbox WHERE expires<=?", time.Now().Unix())
	return err
}
