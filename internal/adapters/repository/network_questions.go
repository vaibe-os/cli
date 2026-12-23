package repository

import (
	"context"
	"database/sql"
	"errors"

	"vaibe-os/cli/internal/entity"
)

func checkQuestions(ctx context.Context, tx *sql.Tx, ref entity.MessageRef) error {
	var open bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM mail_questions WHERE sender=? AND proposal=? AND published=0)", ref.Sender, ref.ID).Scan(&open); err != nil {
		return err
	}
	if open {
		return errors.New("unresolved questions on this message")
	}
	return nil
}

// QueueQuestion stores the source event and outgoing encrypted message in one
// transaction. Replaying a note never sends a second message, even after a crash.
func (s *NetworkStore) QueueQuestion(ctx context.Context, ref entity.MessageRef, member string, note, assignee int, out entity.MessageRecord) (string, error) {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	var old string
	e = tx.QueryRowContext(ctx, "SELECT question FROM mail_questions WHERE sender=? AND proposal=? AND note=?", ref.Sender, ref.ID, note).Scan(&old)
	if e == nil {
		return old, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return "", e
	}
	var active bool
	e = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM messages m JOIN team_mail t USING(direction,sender,id)
 WHERE m.direction='in' AND m.sender=? AND m.id=? AND m.state IN ('delivered','reviewing') AND t.visibility='assigned' AND t.member=?)`, ref.Sender, ref.ID, member).Scan(&active)
	if e != nil {
		return "", e
	}
	if !active || !out.Type.Question() || out.Envelope.Recipient != ref.Sender {
		return "", entity.ErrTeamConflict
	}
	ok, e := insertMessage(ctx, tx, "out", out)
	if e != nil {
		return "", e
	}
	if !ok {
		return "", entity.ErrMessageConflict
	}
	id := out.Envelope.ID
	if _, e = tx.ExecContext(ctx, "INSERT INTO mail_questions(sender,proposal,note,question,assignee) VALUES(?,?,?,?,?)", ref.Sender, ref.ID, note, id, assignee); e != nil {
		return "", e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO team_mail(direction,sender,id,visibility,member) VALUES('out',?,?,'assigned',?)", out.Envelope.Sender, id, member); e != nil {
		return "", e
	}
	return id, tx.Commit()
}

type Question struct {
	Note, Assignee    int
	ID, Answer, State string
	Published         bool
}

func (s *NetworkStore) Questions(ctx context.Context, ref entity.MessageRef) ([]Question, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT q.note,q.assignee,q.question,q.answer,m.state,q.published FROM mail_questions q
 JOIN messages m ON m.direction='out' AND m.id=q.question AND m.recipient=q.sender WHERE q.sender=? AND q.proposal=? ORDER BY q.note`, ref.Sender, ref.ID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var all []Question
	for rows.Next() {
		var q Question
		if e = rows.Scan(&q.Note, &q.Assignee, &q.ID, &q.Answer, &q.State, &q.Published); e != nil {
			return nil, e
		}
		all = append(all, q)
	}
	return all, rows.Err()
}

func (s *NetworkStore) MarkAnswer(ctx context.Context, q Question) error {
	r, e := s.db.ExecContext(ctx, "UPDATE mail_questions SET published=1 WHERE question=? AND answer=? AND answer<>''", q.ID, q.Answer)
	if e != nil {
		return e
	}
	if n, _ := r.RowsAffected(); n != 1 {
		return entity.ErrTeamConflict
	}
	return nil
}

func bindResponse(ctx context.Context, tx *sql.Tx, record entity.MessageRecord) error {
	if record.ReplyTo != nil {
		if record.Type.Answer() {
			r, e := tx.ExecContext(ctx, `UPDATE mail_questions SET answer=? WHERE question=? AND sender=? AND answer='' AND EXISTS(SELECT 1 FROM messages WHERE direction='in' AND sender=mail_questions.sender AND id=proposal AND state IN ('delivered','reviewing'))`, record.Envelope.ID, record.ReplyTo.ID, record.Envelope.Sender)
			if e != nil {
				return e
			}
			if n, _ := r.RowsAffected(); n != 1 {
				return entity.ErrTeamRecipient
			}
		} else if !record.Type.Question() {
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO mail_closed VALUES(?,?)", record.ReplyTo.Sender, record.ReplyTo.ID); err != nil {
				return err
			}
		}
	}

	return nil
}
