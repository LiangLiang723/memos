package store

import (
	"context"
	"strings"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	storepb "github.com/usememos/memos/proto/gen/store"
)

// ErrDiarySelection signals a stale selection or an entry inaccessible to the caller.
var ErrDiarySelection = errors.New("diary selection has changed")

// UpdateDiaryBatch reads and validates the entire owner-scoped selection in
// one transaction. An edit may change either the status or the content and
// its derived metadata. Metadata edits do not move posts in the timeline.
func (s *Store) UpdateDiaryBatch(ctx context.Context, author int32, state RowStatus, uids []string, edit func(*Memo) error) (int, error) {
	if author <= 0 || len(uids) == 0 || len(uids) > 100 {
		return 0, ErrDiarySelection
	}
	tx, err := s.driver.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	args := []any{author, state}
	selected := make(map[string]bool, len(uids))
	for _, uid := range uids {
		if selected[uid] {
			return 0, ErrDiarySelection
		}
		args = append(args, uid)
		selected[uid] = true
	}
	query := `SELECT id,uid,content,payload FROM memo m WHERE creator_id=? AND row_status=?
        AND uid IN (?` + strings.Repeat(",?", len(uids)-1) + `)
        AND NOT EXISTS (SELECT 1 FROM memo_relation r WHERE r.memo_id=m.id AND r.type='COMMENT')
        ORDER BY id`
	if s.profile.Driver != "sqlite" {
		query += " FOR UPDATE"
	}
	rows, err := tx.QueryContext(ctx, s.bindDiarySQL(query), args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	items := make([]*Memo, 0, len(uids))
	for rows.Next() {
		item := &Memo{CreatorID: author, RowStatus: state, Payload: &storepb.MemoPayload{}}
		var raw []byte
		if err := rows.Scan(&item.ID, &item.UID, &item.Content, &raw); err != nil {
			return 0, err
		}
		if !selected[item.UID] {
			return 0, ErrDiarySelection
		}
		if err := protojson.Unmarshal(raw, item.Payload); err != nil {
			return 0, errors.Wrap(err, "read memo metadata")
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if len(items) != len(uids) {
		return 0, ErrDiarySelection
	}
	count := 0
	for _, m := range items {
		before := m.Content
		if err := edit(m); err != nil {
			return 0, err
		}
		var change string
		var fields []any
		switch {
		case m.RowStatus != state:
			change = "row_status=?"
			fields = []any{m.RowStatus}
		case m.Content != before:
			raw, err := protojson.Marshal(m.Payload)
			if err != nil {
				return 0, err
			}
			change = "content=?,payload=?"
			fields = []any{m.Content, string(raw)}
		default:
			continue
		}
		fields = append(fields, m.ID, author, state)
		res, err := tx.ExecContext(ctx, s.bindDiarySQL("UPDATE memo SET "+change+" WHERE id=? AND creator_id=? AND row_status=?"), fields...)
		if err != nil {
			return 0, err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return 0, ErrDiarySelection
		}
		count++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return count, nil
}
