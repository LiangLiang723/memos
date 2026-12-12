package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/usememos/memos/internal/base"
	storepb "github.com/usememos/memos/proto/gen/store"
)

// DiaryRestore holds only records owned by the selected account. Existing
// entries may be referenced, but are never overwritten or given new files.
type DiaryRestore struct {
	Account  int32
	Username string
	Existing map[string]int32
	New      []*RestoredMemo
}

// RestoredMemo describes a new record and its validated owner-scoped links.
type RestoredMemo struct {
	Memo       *Memo
	Parent     string
	References []string
	Files      []*Attachment
	Reactions  []*Reaction
}

type diaryReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// CheckRestoreUIDs resolves existing entries without reading their content.
// An attachment UID collision or an entry owned by another user is fatal.
func (s *Store) CheckRestoreUIDs(ctx context.Context, owner int32, entries, files []string) (map[string]int32, error) {
	existing, err := s.findRestoreUIDs(ctx, s.driver.GetDB(), owner, entries, false)
	if err != nil {
		return nil, err
	}
	if _, err := s.findRestoreUIDs(ctx, s.driver.GetDB(), owner, files, true); err != nil {
		return nil, err
	}
	return existing, nil
}

func (s *Store) findRestoreUIDs(ctx context.Context, db diaryReader, owner int32, uids []string, files bool) (map[string]int32, error) {
	ids := make(map[string]int32)
	table := "memo"
	if files {
		table = "attachment"
	}
	for group := range slices.Chunk(uids, 400) {
		args := make([]any, len(group))
		for i, uid := range group {
			args[i] = uid
		}
		query := "SELECT id,uid,creator_id FROM " + table + " WHERE uid IN (?" + strings.Repeat(",?", len(group)-1) + ")"
		if err := readRestoreIDs(ctx, db, s.bindDiarySQL(query), args, ids, owner, files); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

func readRestoreIDs(ctx context.Context, db diaryReader, query string, args []any, ids map[string]int32, owner int32, files bool) error {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, author int32
		var uid string
		if err := rows.Scan(&id, &uid, &author); err != nil {
			return err
		}
		if files || author != owner {
			return ErrDiarySelection
		}
		ids[uid] = id
	}
	return rows.Err()
}

// RestoreDiary inserts data in one transaction. File bytes must have already
// been verified and staged in a unique directory on the data volume.
func (s *Store) RestoreDiary(ctx context.Context, plan *DiaryRestore) error {
	if plan.Account <= 0 || plan.Username == "" {
		return ErrDiarySelection
	}
	tx, err := s.driver.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	query := "SELECT username FROM " + s.diaryUsers() + " WHERE id=? AND row_status='NORMAL'"
	if s.profile.Driver != "sqlite" {
		query += " FOR UPDATE"
	}
	var account string
	if err := tx.QueryRowContext(ctx, s.bindDiarySQL(query), plan.Account).Scan(&account); err != nil || account != plan.Username {
		return ErrDiarySelection
	}

	uids := make([]string, 0, len(plan.Existing)+len(plan.New))
	for uid := range plan.Existing {
		uids = append(uids, uid)
	}
	for _, entry := range plan.New {
		uids = append(uids, entry.Memo.UID)
	}
	ids, err := s.findRestoreUIDs(ctx, tx, plan.Account, uids, false)
	if err != nil {
		return err
	}
	if len(ids) != len(plan.Existing) {
		return ErrDiarySelection
	}
	for uid, id := range plan.Existing {
		if ids[uid] != id {
			return ErrDiarySelection
		}
	}

	ts := s.timeArgument()
	memoSQL := s.bindDiarySQL(`INSERT INTO memo (uid,creator_id,created_ts,updated_ts,row_status,content,visibility,pinned,payload)
        VALUES (?,?,` + ts + "," + ts + `,?,?,?,?,?)`)
	if s.profile.Driver != "mysql" {
		memoSQL += " RETURNING id"
	}
	for _, entry := range plan.New {
		m := entry.Memo
		if m.CreatorID != plan.Account || !base.UIDMatcher.MatchString(m.UID) || ids[m.UID] != 0 {
			return ErrDiarySelection
		}
		payload, err := protojson.Marshal(m.Payload)
		if err != nil {
			return err
		}
		args := []any{m.UID, m.CreatorID, m.CreatedTs, m.UpdatedTs, m.RowStatus, m.Content, m.Visibility, m.Pinned, string(payload)}
		var id int32
		if s.profile.Driver == "mysql" {
			result, err := tx.ExecContext(ctx, memoSQL, args...)
			if err != nil {
				return errors.Wrap(err, "restore memo")
			}
			key, err := result.LastInsertId()
			if err != nil {
				return err
			}
			id = int32(key)
		} else if err := tx.QueryRowContext(ctx, memoSQL, args...).Scan(&id); err != nil {
			return errors.Wrap(err, "restore memo")
		}
		ids[m.UID] = id
	}
	for _, entry := range plan.New {
		if err := s.restoreChildren(ctx, tx, entry, ids); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) restoreChildren(ctx context.Context, tx *sql.Tx, entry *RestoredMemo, ids map[string]int32) error {
	id := ids[entry.Memo.UID]
	insertRelation := func(uid string, kind MemoRelationType) error {
		other := ids[uid]
		if other <= 0 || other == id {
			return ErrDiarySelection
		}
		_, err := tx.ExecContext(ctx, s.bindDiarySQL("INSERT INTO memo_relation (memo_id,related_memo_id,type) VALUES (?,?,?)"), id, other, kind)
		return err
	}
	if entry.Parent != "" {
		if err := insertRelation(entry.Parent, MemoRelationComment); err != nil {
			return err
		}
	}
	for _, ref := range entry.References {
		if err := insertRelation(ref, MemoRelationReference); err != nil {
			return err
		}
	}
	ts := s.timeArgument()
	fileSQL := s.bindDiarySQL(`INSERT INTO attachment
        (uid,creator_id,created_ts,updated_ts,filename,type,size,memo_id,storage_type,reference,payload)
        VALUES (?,?,` + ts + "," + ts + `,?,?,?,?,?,?,'{}')`)
	for _, f := range entry.Files {
		if !base.UIDMatcher.MatchString(f.UID) || f.CreatorID != entry.Memo.CreatorID ||
			(f.StorageType != storepb.AttachmentStorageType_LOCAL && f.StorageType != storepb.AttachmentStorageType_EXTERNAL) {
			return ErrDiarySelection
		}
		if _, err := tx.ExecContext(ctx, fileSQL, f.UID, f.CreatorID, f.CreatedTs, f.UpdatedTs, f.Filename, f.Type, f.Size, id, f.StorageType.String(), f.Reference); err != nil {
			return errors.Wrap(err, "restore attachment")
		}
	}
	for _, r := range entry.Reactions {
		if r.CreatorID != entry.Memo.CreatorID {
			return ErrDiarySelection
		}
		if _, err := tx.ExecContext(ctx, s.bindDiarySQL("INSERT INTO reaction (creator_id,content_id,reaction_type,created_ts) VALUES (?,?,?,"+ts+")"),
			r.CreatorID, "memos/"+entry.Memo.UID, r.ReactionType, r.CreatedTs); err != nil {
			return errors.Wrap(err, "restore reaction")
		}
	}
	return nil
}
