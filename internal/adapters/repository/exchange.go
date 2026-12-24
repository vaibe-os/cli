package repository

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"vaibe-os/cli/internal/entity"
)

type Exchange struct {
	db  *pgxpool.Pool
	box cipher.AEAD
}

func NewExchange(db *pgxpool.Pool, key []byte) (*Exchange, error) {
	if len(key) != 32 {
		return nil, errors.New("expected a 32-byte server key")
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	g, e := cipher.NewGCM(block)
	return &Exchange{db, g}, e
}

func (s *Exchange) seal(text string, aad string) []byte {
	n := make([]byte, s.box.NonceSize())
	rand.Read(n)
	return s.box.Seal(n, n, []byte(text), []byte(aad))
}

func (s *Exchange) open(b []byte, aad string) (string, error) {
	n := s.box.NonceSize()
	if len(b) < n {
		return "", errors.New("missing ciphertext")
	}
	p, e := s.box.Open(nil, b[:n], b[n:], []byte(aad))
	return string(p), e
}

func checked(t pgconn.CommandTag, e error) error {
	var pe *pgconn.PgError
	if errors.As(e, &pe) && (pe.Code == "23505" || pe.Code == "23503") {
		return entity.Conflict
	}
	if e != nil {
		return e
	}
	if t.RowsAffected() != 1 {
		return entity.Conflict
	}
	return nil
}

func found(e error) error {
	if errors.Is(e, pgx.ErrNoRows) {
		return entity.Denied
	}
	return e
}

func (s *Exchange) Register(c context.Context, i entity.InstanceRef) error {
	return checked(s.db.Exec(c, `INSERT INTO instances VALUES($1,$2,$3) ON CONFLICT(id) DO UPDATE SET name=excluded.name WHERE instances.url=excluded.url`, i.ID, i.Name, i.URL))
}

func (s *Exchange) All(c context.Context) ([]entity.InstanceRef, error) {
	rows, e := s.db.Query(c, "SELECT id,name,url FROM instances ORDER BY id")
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[entity.InstanceRef])
}

func (s *Exchange) Instance(c context.Context, id int64) (i entity.InstanceRef, e error) {
	e = found(s.db.QueryRow(c, "SELECT id,name,url FROM instances WHERE id=$1", id).Scan(&i.ID, &i.Name, &i.URL))
	return
}

func (s *Exchange) Route(c context.Context, src, dst int64, on bool) error {
	q := "DELETE FROM routes WHERE src=$1 AND dst=$2"
	if on {
		q = "INSERT INTO routes VALUES($1,$2) ON CONFLICT DO NOTHING"
	}
	_, e := s.db.Exec(c, q, src, dst)
	return e
}

func (s *Exchange) Grant(c context.Context, a entity.Actor, on bool) error {
	if !on {
		return checked(s.db.Exec(c, "UPDATE people SET panel=false WHERE instance=$1 AND account=$2", a.Instance, a.Account))
	}
	return checked(s.db.Exec(c, `INSERT INTO people VALUES($1,$2,$3,true) ON CONFLICT(instance,account) DO UPDATE SET panel=true WHERE people.card=excluded.card`, a.Instance, a.Account, a.Card))
}

func (s *Exchange) Invite(c context.Context, a entity.Actor, d []byte) error {
	return checked(s.db.Exec(c, `WITH who AS (
 INSERT INTO people(instance,account,card) VALUES($1,$2,$3) ON CONFLICT(instance,account) DO UPDATE SET card=excluded.card WHERE people.card=excluded.card RETURNING instance,account)
 INSERT INTO invitations SELECT $4,instance,account,now()+interval '15 minutes' FROM who`, a.Instance, a.Account, a.Card, d))
}

func (s *Exchange) Token(c context.Context, d []byte, invite bool) (a entity.Actor, e error) {
	q := `SELECT p.instance,p.account,card,panel,d.id FROM people p JOIN invitations i USING(instance,account) JOIN devices d ON d.invitation=i.digest WHERE d.digest=$1 AND NOT revoked`
	if invite {
		q = `SELECT instance,account,card,panel,0 FROM people JOIN invitations USING(instance,account) WHERE digest=$1 AND expires>now()`
	}
	e = found(s.db.QueryRow(c, q, d).Scan(&a.Instance, &a.Account, &a.Card, &a.Panel, &a.Device))
	return
}

func (s *Exchange) Join(c context.Context, d, key []byte) (id int64, e error) {
	e = found(s.db.QueryRow(c, `INSERT INTO devices(invitation,digest) SELECT digest,$2 FROM invitations WHERE digest=$1 AND expires>now()
 ON CONFLICT(invitation) DO UPDATE SET digest=excluded.digest WHERE NOT devices.revoked AND devices.digest=excluded.digest RETURNING id`, d, key).Scan(&id))
	return
}

func (s *Exchange) Revoke(c context.Context, i, id int64) error {
	return checked(s.db.Exec(c, `UPDATE devices d SET revoked=true FROM invitations i WHERE d.invitation=i.digest AND i.instance=$1 AND d.id=$2`, i, id))
}

const delivery = `id,src,dst,coalesce(parent,0),coalesce(reply_to,0),sent,delivered,seen`

func deliveryFields(d *entity.Delivery) []any {
	return []any{&d.ID, &d.From, &d.To, &d.Parent, &d.Reply, &d.Sent, &d.Delivered, &d.Read}
}

func (s *Exchange) Board(c context.Context, i, uid int64, manage bool) (b entity.Dashboard, e error) {
	if !manage {
		var yes bool
		e = found(s.db.QueryRow(c, "SELECT panel FROM people WHERE instance=$1 AND account=$2 AND panel", i, uid).Scan(&yes))
		if e != nil {
			return b, e
		}
	}
	b.InstanceRef, e = s.Instance(c, i)
	if e != nil {
		return b, e
	}
	b.Manage = manage
	if manage {
		rows, err := s.db.Query(c, "SELECT dst FROM routes WHERE src=$1 ORDER BY dst", i)
		if err != nil {
			return b, err
		}
		b.Routes, e = pgx.CollectRows(rows, pgx.RowTo[int64])
		if e != nil {
			return b, e
		}
		rows, err = s.db.Query(c, `SELECT p.instance,p.account,p.card,coalesce(d.id,0),p.panel FROM people p LEFT JOIN (invitations i JOIN devices d ON d.invitation=i.digest AND NOT d.revoked) ON (p.instance,p.account)=(i.instance,i.account) WHERE p.instance=$1 ORDER BY p.account,d.id`, i)
		if err != nil {
			return b, err
		}
		b.People, e = pgx.CollectRows(rows, pgx.RowToStructByPos[entity.Actor])
		if e != nil {
			return b, e
		}
	}
	rows, err := s.db.Query(c, "SELECT "+delivery+" FROM messages WHERE src=$1 OR dst=$1 ORDER BY id DESC", i)
	if err != nil {
		return b, err
	}
	b.Messages, e = pgx.CollectRows(rows, func(row pgx.CollectableRow) (d entity.Delivery, err error) {
		err = row.Scan(deliveryFields(&d)...)
		return
	})
	return
}

func (s *Exchange) History(c context.Context, a entity.Actor, pending bool) ([]entity.Letter, error) {
	where := "src=$1 OR dst=$1"
	if pending {
		// Filter before opening bodies. Reading a question does not answer it.
		where = `dst=$1 AND (
          (parent IS NULL AND reply_to IS NULL AND decision IS NULL)
          OR (reply_to IS NOT NULL AND seen IS NULL)
          OR (parent IS NOT NULL AND (seen IS NULL OR (
            EXISTS (SELECT 1 FROM messages root WHERE root.id=m.parent AND root.decision IS NULL)
            AND NOT EXISTS (SELECT 1 FROM messages answer WHERE answer.parent=m.parent AND answer.src=$1 AND answer.id>m.id)
          )))
        )`
	}
	rows, e := s.db.Query(c, "SELECT "+delivery+",author,body,coalesce(decision,''),reason,coalesce(decided_by,0) FROM messages m WHERE "+where+" ORDER BY id", a.Instance)
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (m entity.Letter, err error) {
		var body, reason []byte
		err = row.Scan(append(deliveryFields(&m.Delivery), &m.Author, &body, &m.Decision, &reason, &m.DecidedBy)...)
		if err != nil {
			return
		}
		m.Text, err = s.open(body, fmt.Sprintf("body:%d:%d:%d", m.From, m.To, m.Author))
		if err == nil && m.Decision != "" {
			m.Reason, err = s.open(reason, fmt.Sprintf("decision:%d", m.ID))
		}
		return
	})
}

// Apply serializes retries across devices. A lost commit response must never produce a second effect.
func (s *Exchange) Apply(c context.Context, a entity.Actor, key string, x entity.Action, external func(bool) (int64, error)) (int64, error) {
	raw, e := json.Marshal(x)
	if e != nil {
		return 0, e
	}
	hash := sha256.Sum256(fmt.Appendf(nil, "%s/%d:%s", x.Kind, x.ID, raw))
	tx, e := s.db.Begin(c)
	if e != nil {
		return 0, e
	}
	defer tx.Rollback(context.Background())
	var active bool
	if e = found(tx.QueryRow(c, "SELECT true FROM devices WHERE id=$1 AND NOT revoked FOR SHARE", a.Device).Scan(&active)); e != nil {
		return 0, e
	}
	var prior *int64
	e = tx.QueryRow(c, `INSERT INTO operations VALUES($1,$2,$3,$4,NULL)
 ON CONFLICT(instance,account,key) DO UPDATE SET key=excluded.key WHERE operations.request=excluded.request RETURNING result`, a.Instance, a.Account, key, hash[:]).Scan(&prior)
	if errors.Is(e, pgx.ErrNoRows) {
		return 0, entity.Conflict
	}
	if e != nil {
		return 0, e
	}
	if prior != nil {
		return *prior, nil
	}
	var id int64
	if x.Kind == "publish" || x.Kind == "link" {
		// Reserve the operation durably before calling GitLab. An uncertain publication is only looked up.
		if x.Kind == "publish" {
			var ok bool
			e = found(tx.QueryRow(c, "SELECT true FROM messages WHERE id=$1 AND dst=$2 AND parent IS NULL", x.ID, a.Instance).Scan(&ok))
			if e != nil {
				return 0, e
			}
		}
		if e = tx.Commit(c); e != nil {
			return 0, e
		}
		first := true
		if x.Kind == "publish" {
			t, err := s.db.Exec(c, "INSERT INTO publications VALUES($1,$2,$3,$4,NULL) ON CONFLICT DO NOTHING", a.Instance, x.ID, a.Account, key)
			if err != nil {
				return 0, err
			}
			first = t.RowsAffected() == 1
		}
		id, e = external(first)
		if e != nil {
			return 0, e
		}
		tx, e = s.db.Begin(c)
		if e != nil {
			return 0, e
		}
		defer tx.Rollback(context.Background())
		if x.Kind == "publish" {
			if e = checked(tx.Exec(c, "UPDATE publications SET iid=$3 WHERE instance=$1 AND message=$2 AND (iid IS NULL OR iid=$3)", a.Instance, x.ID, id)); e != nil {
				return 0, e
			}
		}
	} else {
		id, e = s.change(c, tx, a, x)
		if e != nil {
			return 0, e
		}
	}
	e = checked(tx.Exec(c, "UPDATE operations SET result=$4 WHERE instance=$1 AND account=$2 AND key=$3", a.Instance, a.Account, key, id))
	if e != nil {
		return 0, e
	}
	return id, tx.Commit(c)
}

func (s *Exchange) change(c context.Context, tx pgx.Tx, a entity.Actor, x entity.Action) (int64, error) {
	var parent, reply any
	if x.Kind != "send" {
		var src, dst int64
		var comment bool
		e := found(tx.QueryRow(c, "SELECT src,dst,parent IS NOT NULL FROM messages WHERE id=$1 AND (src=$2 OR dst=$2) FOR UPDATE", x.ID, a.Instance).Scan(&src, &dst, &comment))
		if e != nil {
			return 0, e
		}
		if x.Kind == "read" {
			if dst != a.Instance {
				return 0, entity.Denied
			}
			return x.ID, checked(tx.Exec(c, "UPDATE messages SET seen=coalesce(seen,now()) WHERE id=$1", x.ID))
		}
		if comment {
			return 0, entity.Invalid
		}
		if x.Kind == "decide" {
			if dst != a.Instance {
				return 0, entity.Denied
			}
			return x.ID, checked(tx.Exec(c, `UPDATE messages SET decision=$2,reason=$3,decided_by=$4 WHERE id=$1 AND decision IS NULL AND reply_to IS NULL`, x.ID, x.Decision, s.seal(x.Text, fmt.Sprintf("decision:%d", x.ID)), a.Account))
		}
		x.To = src
		if a.Instance == src {
			x.To = dst
		}
		if x.Kind == "reply" {
			if dst != a.Instance {
				return 0, entity.Denied
			}
			reply = x.ID
		} else {
			parent = x.ID
		}
	}
	var ok bool
	if e := found(tx.QueryRow(c, "SELECT true FROM routes WHERE src=$1 AND dst=$2 FOR SHARE", a.Instance, x.To).Scan(&ok)); e != nil {
		return 0, e
	}
	body := s.seal(x.Text, fmt.Sprintf("body:%d:%d:%d", a.Instance, x.To, a.Account))
	var id int64
	e := tx.QueryRow(c, "INSERT INTO messages(src,dst,author,parent,reply_to,body) VALUES($1,$2,$3,$4,$5,$6) RETURNING id", a.Instance, x.To, a.Account, parent, reply, body).Scan(&id)
	return id, e
}
