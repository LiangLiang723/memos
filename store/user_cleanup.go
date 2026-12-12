package store

import (
	"context"
	"log/slog"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	storepb "github.com/usememos/memos/proto/gen/store"
)

// DeleteUserCompletely removes an account and its owned records in one transaction.
// A different user's files on the removed memos are detached, never deleted.
func (s *Store) DeleteUserCompletely(ctx context.Context, userID int32) error {
	if userID <= 0 {
		return errors.New("invalid account")
	}
	tx, err := s.driver.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "begin account removal")
	}
	defer tx.Rollback()
	arg, userTable := "?", "`user`"
	memoName := "'memos/' || uid"
	if s.profile.Driver == "postgres" {
		arg, userTable = "$1", `"user"`
	}
	if s.profile.Driver == "mysql" {
		memoName = "CONCAT('memos/', uid)"
	}
	rows, err := tx.QueryContext(ctx, "SELECT id, uid, filename, storage_type, reference, payload FROM attachment WHERE creator_id = "+arg, userID)
	if err != nil {
		return errors.Wrap(err, "load account attachments")
	}
	defer rows.Close()
	var files []*Attachment
	for rows.Next() {
		a := &Attachment{CreatorID: userID}
		var storage string
		var payload []byte
		if err := rows.Scan(&a.ID, &a.UID, &a.Filename, &storage, &a.Reference, &payload); err != nil {
			return errors.Wrap(err, "scan account attachment")
		}
		a.StorageType = storepb.AttachmentStorageType(storepb.AttachmentStorageType_value[storage])
		if a.StorageType == storepb.AttachmentStorageType_S3 {
			a.Payload = &storepb.AttachmentPayload{}
			if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(payload, a.Payload); err != nil {
				return errors.Wrap(err, "read stored file metadata")
			}
		}
		files = append(files, a)
	}
	if err := rows.Err(); err != nil {
		return errors.Wrap(err, "collect account attachments")
	}
	if err := rows.Close(); err != nil {
		return err
	}
	memos := "(SELECT id FROM memo WHERE creator_id = " + arg + ")"
	for _, statement := range []string{
		"DELETE FROM user_setting WHERE user_id = " + arg,
		"DELETE FROM inbox WHERE receiver_id = " + arg,
		"DELETE FROM inbox WHERE sender_id = " + arg,
		"DELETE FROM activity WHERE creator_id = " + arg,
		"DELETE FROM reaction WHERE creator_id = " + arg,
		"DELETE FROM reaction WHERE content_id IN (SELECT " + memoName + " FROM memo WHERE creator_id = " + arg + ")",
		"DELETE FROM attachment WHERE creator_id = " + arg,
		"UPDATE attachment SET memo_id = NULL WHERE memo_id IN " + memos,
		"DELETE FROM memo_relation WHERE memo_id IN " + memos,
		"DELETE FROM memo_relation WHERE related_memo_id IN " + memos,
		"DELETE FROM memo WHERE creator_id = " + arg,
		"DELETE FROM " + userTable + " WHERE id = " + arg,
	} {
		if _, err := tx.ExecContext(ctx, statement, userID); err != nil {
			return errors.Wrap(err, "delete account data")
		}
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrap(err, "commit account removal")
	}
	s.userCache.Delete(ctx, userCacheKey(userID))
	for _, key := range storepb.UserSetting_Key_name {
		s.userSettingCache.Delete(ctx, getUserSettingCacheKey(userID, key))
	}
	for _, a := range files {
		if err := s.cleanupAttachmentFile(ctx, a); err != nil {
			slog.Warn("account deleted, attachment cleanup failed", "attachment_id", a.ID, "error", err)
		}
	}
	return nil
}
