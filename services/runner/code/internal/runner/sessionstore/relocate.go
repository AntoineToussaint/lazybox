package sessionstore

import (
	"context"
	"encoding/json"
	"fmt"
)

// Relocate rewrites the working directory of every recorded attempt after
// the folders moved (ENVIRONMENTS.md, "Move the environments"). A
// conversation outside a workspace is resumed, continued or given a child in
// its recorded directory, and that fails for a directory that is no longer
// there. move maps a path from before the move to where it is now.
//
// Unlike Amend it leaves UpdatedAt alone: moving a folder is not activity,
// and must not reorder the person's conversations. It answers how many
// attempts it rewrote, in one transaction, and may be run again.
func (s *SQLite) Relocate(ctx context.Context, move func(string) string) (int, error) {
	defer s.records.changedAll()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT id, body FROM attempts")
	if err != nil {
		return 0, err
	}
	moved := map[string][]byte{}
	for rows.Next() {
		var id string
		var body []byte
		if err = rows.Scan(&id, &body); err != nil {
			rows.Close()
			return 0, err
		}
		var r Record
		if err = json.Unmarshal(body, &r); err != nil {
			rows.Close()
			return 0, fmt.Errorf("execution record %s: %w", id, err)
		}
		cwd := move(r.Cwd)
		if cwd == r.Cwd {
			continue
		}
		r.Cwd = cwd
		if moved[id], err = json.Marshal(r); err != nil {
			rows.Close()
			return 0, err
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	if err = rows.Close(); err != nil {
		return 0, err
	}
	for id, body := range moved {
		if _, err = tx.ExecContext(ctx, "UPDATE attempts SET body=? WHERE id=?", body, id); err != nil {
			return 0, err
		}
	}
	return len(moved), tx.Commit()
}
