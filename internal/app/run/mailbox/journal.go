package mailbox

import (
	"database/sql"
	"errors"
	_ "modernc.org/sqlite"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type journal struct {
	db       *sql.DB
	instance string
	unlock   func()
}

func openJournal(dir, root, instance string) (*journal, error) {
	real, e := filepath.EvalSymlinks(dir)
	if e != nil || real != dir || !filepath.IsAbs(dir) || dir == root || strings.HasPrefix(dir, root+string(os.PathSeparator)) {
		return nil, invalid
	}
	for p := dir; ; p = filepath.Dir(p) {
		if _, e = os.Lstat(filepath.Join(p, ".git")); !os.IsNotExist(e) {
			return nil, invalid
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	file := filepath.Join(dir, "mailbox.sqlite3")
	unlock, e := lockJournal(dir, file)
	if e != nil {
		return nil, e
	}
	uri := url.URL{Scheme: "file", Path: file}
	db, e := sql.Open("sqlite", uri.String())
	if e != nil {
		unlock()
		return nil, e
	}
	db.SetMaxOpenConns(1)
	if _, e = db.Exec("PRAGMA synchronous=FULL; CREATE TABLE IF NOT EXISTS receipts(instance TEXT,sender TEXT,message TEXT,phase TEXT NOT NULL,iid INTEGER,PRIMARY KEY(instance,sender,message))"); e != nil {
		db.Close()
		unlock()
		return nil, e
	}
	return &journal{db, instance, unlock}, nil
}
func (j *journal) close() { j.db.Close(); j.unlock() }
func (j *journal) get(sender, mid string) (string, int, error) {
	if j == nil {
		return "", 0, nil
	}
	var phase string
	var iid int
	e := j.db.QueryRow("SELECT phase,coalesce(iid,0) FROM receipts WHERE instance=? AND sender=? AND message=?", j.instance, sender, mid).Scan(&phase, &iid)
	if errors.Is(e, sql.ErrNoRows) {
		e = nil
	}
	return phase, iid, e
}
func (j *journal) set(sender, mid, phase string, iid int) error {
	if j == nil {
		return nil
	}
	var receiptID any
	if iid > 0 {
		receiptID = iid
	}
	_, e := j.db.Exec("INSERT OR REPLACE INTO receipts VALUES(?,?,?,?,?)", j.instance, sender, mid, phase, receiptID)
	return e
}
