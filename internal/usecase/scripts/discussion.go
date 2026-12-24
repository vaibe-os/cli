package scripts

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const issueFields = "?fields=idReadable,summary,description,project(shortName),reporter(login),updated,customFields($type,name,value(name))"

// Discussion keeps the verified issue and completed pages when a later
// comment page cannot be read. An empty successful page ends pagination.
func Discussion(ctx context.Context, r Reader, item Record) Record {
	out := Fetch(ctx, r, "youtrack", item)
	if out["error"] != nil {
		return out
	}
	data, _ := out["data"].(Record)
	if read(data, "idReadable") != read(item, "id") || read(manifest(data, "project"), "shortName") != read(item, "project") {
		return Record{"error": "issue_mismatch"}
	}
	comments, err := comments(ctx, r, read(item, "host"), read(item, "id"))
	out["comments"] = comments
	out["comments_verified"] = err == nil
	if err != nil {
		out["comments_error"] = err.Error()
	}
	return out
}

func comments(ctx context.Context, r Reader, origin, id string) ([]Record, error) {
	result := []Record{}
	seen := map[string]bool{}
	for offset := 0; offset < 5000; {
		path := fmt.Sprintf("/api/issues/%s/comments?fields=id,created,updated,author(login,name),text,deleted&$top=100&$skip=%d", id, offset)
		raw, err := r.Get(ctx, "youtrack", origin, path)
		if err != nil {
			return result, err
		}
		rows, ok := raw.([]any)
		if !ok {
			return result, errors.New("invalid_comments")
		}
		if len(rows) == 0 {
			return result, nil
		}
		for _, v := range rows {
			row, _ := v.(Record)
			key := read(row, "id")
			if key == "" || seen[key] {
				return result, errors.New("unstable_comment_page")
			}
			seen[key] = true
			if row["deleted"] == true {
				continue
			}
			ms, ok := row["created"].(float64)
			author := manifest(row, "author")
			if !ok || read(author, "login") == "" || row["text"] == nil {
				return result, errors.New("incomplete_comment")
			}
			result = append(result, Record{"id": key, "issue": id, "source": origin + "/issue/" + id, "author": read(author, "login"), "created": time.UnixMilli(int64(ms)).UTC().Format(time.RFC3339Nano), "updated": row["updated"], "text": row["text"]})
		}
		offset += len(rows)
	}
	return result, errors.New("comment_limit_reached")
}
