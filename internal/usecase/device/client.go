package device

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"vaibe-os/cli/internal/entity"
)

func origin(u *url.URL) bool {
	if u == nil || u.Hostname() == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Path != "" && u.Path != "/" {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http" && (net.ParseIP(u.Hostname()).IsLoopback() || u.Hostname() == "localhost")
}

func (c Client) Join(ctx context.Context, link string) (entity.Actor, error) {
	var member entity.Actor
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || !origin(u) || len(u.Fragment) != 64 {
		return member, errors.New("paste the complete HTTPS invitation including # and its code. HTTP is for loopback only")
	}
	invite, err := hex.DecodeString(u.Fragment)
	if err != nil {
		return member, errors.New("invalid invitation code")
	}
	server := u.Scheme + "://" + u.Host
	hash := fmt.Sprintf("%x", sha256.Sum256(invite))
	st, err := c.Store.Device()
	if err != nil {
		return member, err
	}
	if st.Secret != "" {
		if st.Server != server || st.InvitationHash != hash {
			return member, errors.New("this folder already has a device or pending invitation. Check vaibe device status and revoke the old device before vaibe device forget --confirm")
		}
	} else {
		var b [32]byte
		rand.Read(b[:])
		st = State{Server: server, Secret: hex.EncodeToString(b[:]), InvitationHash: hash}
		if err = c.Store.Save(st); err != nil {
			return member, err
		}
	}
	if err = c.API.Call(ctx, server, "join", "", "", map[string]string{"invite": u.Fragment, "secret": st.Secret}, &member); err != nil {
		return member, err
	}
	if member.Instance <= 0 || member.Device <= 0 || member.Account <= 0 || member.Card == "" {
		return member, errors.New("incomplete device confirmation. Retry the same link")
	}
	st.Member = member
	return member, c.Store.Save(st)
}

func (c Client) Connected() (State, error) {
	st, err := c.Store.Device()
	if err != nil {
		return st, err
	}
	if st.Member.Device == 0 {
		return st, errors.New("device not connected. Run vaibe device join with the original invitation or ask the maintainer for a new one")
	}
	u, err := url.Parse(st.Server)
	if err != nil || !origin(u) || u.Fragment != "" || len(st.Secret) != 64 {
		return st, errors.New("invalid local device configuration")
	}
	return st, nil
}

func (c Client) History(ctx context.Context, pending bool) ([]entity.Letter, error) {
	st, err := c.Connected()
	if err != nil {
		return nil, err
	}
	rows := []entity.Letter{}
	path := "messages"
	if pending {
		path += "/pending"
	}
	err = c.API.Call(ctx, st.Server, path, st.Secret, "", nil, &rows)
	if rows == nil {
		rows = []entity.Letter{}
	}
	return rows, err
}

func (c Client) Execute(ctx context.Context, a entity.Action, key string) (int64, string, error) {
	st, err := c.Connected()
	if err != nil {
		return 0, "", err
	}
	path := "messages"
	switch a.Kind {
	case "send":
		if a.To <= 0 || a.To == st.Member.Instance {
			return 0, "", errors.New("choose another project ID with --to")
		}
	case "link":
		if a.Path == "" || a.Revision == "" || a.Source == "" || a.Issue == "" {
			return 0, "", errors.New("provide path, revision, source and issue")
		}
		path = "link"
	case "comment", "read", "decide", "reply", "publish":
		if a.ID <= 0 {
			return 0, "", errors.New("provide a positive message ID")
		}
		path = fmt.Sprintf("messages/%d/%s", a.ID, a.Kind)
	default:
		return 0, "", entity.Invalid
	}
	if a.Kind == "decide" && a.Decision != "accepted" && a.Decision != "rejected" {
		return 0, "", errors.New("use --decision accepted or --decision rejected")
	}
	if a.Kind != "read" && a.Kind != "link" && a.Kind != "publish" && (strings.TrimSpace(a.Text) == "" || len(a.Text) > 65536) {
		return 0, "", errors.New("provide 1 to 65536 bytes of text on stdin or with --file")
	}
	if key == "" {
		data, err := json.Marshal(a)
		if err != nil {
			return 0, "", err
		}
		fingerprint := sha256.Sum256([]byte(st.Secret + "/" + path + "/" + string(data)))
		key, err = c.Store.Key(hex.EncodeToString(fingerprint[:]))
		if err != nil {
			return 0, "", err
		}
	}
	if _, err = uuid.Parse(key); err != nil || len(key) != 36 {
		return 0, "", errors.New("supply a valid operation UUID with --key")
	}
	var result struct{ ID int64 }
	err = c.API.Call(ctx, st.Server, path, st.Secret, key, a, &result)
	if err == nil && result.ID <= 0 {
		err = errors.New("missing confirmation. Retry with the same operation key")
	}
	return result.ID, key, err
}
