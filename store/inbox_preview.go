package store

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	storepb "github.com/usememos/memos/proto/gen/store"
)

// InboxPreview contains only display fields for an authorized inbox owner.
// Missing or inaccessible subjects are represented by empty resource IDs.
type InboxPreview struct {
	Inbox
	OriginalUID, OriginalExcerpt string
	CommentUID, CommentExcerpt   string
	SenderName, SenderAvatar     string
}

func (s *Store) inboxJSON(field, key string, number bool) string {
	switch s.profile.Driver {
	case "postgres":
		value := "(" + field + "::jsonb #>> '{" + strings.ReplaceAll(key, ".", ",") + "}')"
		if number {
			return value + "::bigint"
		}
		return value
	case "mysql":
		value := "JSON_UNQUOTE(JSON_EXTRACT(" + field + ", '$." + key + "'))"
		if number {
			return "CAST(" + value + " AS SIGNED)"
		}
		return value
	default:
		return "json_extract(" + field + ", '$." + key + "')"
	}
}

// ListInboxPreviews resolves original memos, visible comments and sender names
// in one snapshot. The receiver must own the original, and the comment must
// still belong to that thread. Never return a private or archived reply.
func (s *Store) ListInboxPreviews(ctx context.Context, receiver int32) ([]InboxPreview, error) {
	activity := s.inboxJSON("i.message", "activityId", true)
	fk := func(id string) string {
		key := "memoComment." + id
		return "COALESCE(" + s.inboxJSON("i.message", key, true) + "," + s.inboxJSON("a.payload", key, true) + ")"
	}
	query := `SELECT i.id, ` + s.readTime("i.created_ts") + `, i.sender_id, i.status, ` + activity + `,
        COALESCE(NULLIF(u.nickname,''),u.username,''),
        CASE WHEN u.avatar_url LIKE 'data:%' THEN 'data:' ELSE COALESCE(u.avatar_url,'') END,
        COALESCE(p.uid,''),COALESCE(SUBSTR(p.content,1,120),''),
        COALESCE(c.uid,''),COALESCE(SUBSTR(c.content,1,240),'')
        FROM inbox i
        LEFT JOIN ` + s.diaryUsers() + ` u ON u.id=i.sender_id
        LEFT JOIN activity a ON a.id=` + activity + ` AND a.type='MEMO_COMMENT' AND a.creator_id=i.sender_id
        LEFT JOIN memo p ON p.id=` + fk("relatedMemoId") + ` AND p.creator_id=i.receiver_id
        LEFT JOIN memo c ON c.id=` + fk("memoId") + ` AND c.creator_id=i.sender_id AND c.row_status='NORMAL'
            AND c.visibility IN ('PROTECTED','PUBLIC')
            AND EXISTS (SELECT 1 FROM memo_relation r WHERE r.memo_id=c.id AND r.related_memo_id=p.id AND r.type='COMMENT')
        WHERE i.receiver_id=? AND ` + s.inboxJSON("i.message", "type", false) + `='MEMO_COMMENT'
        ORDER BY i.created_ts DESC,i.id DESC`
	rows, err := s.driver.GetDB().QueryContext(ctx, s.bindDiarySQL(query), receiver)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var previews []InboxPreview
	for rows.Next() {
		var item InboxPreview
		var id sql.NullInt32
		if err := rows.Scan(&item.ID, &item.CreatedTs, &item.SenderID, &item.Status, &id, &item.SenderName, &item.SenderAvatar,
			&item.OriginalUID, &item.OriginalExcerpt, &item.CommentUID, &item.CommentExcerpt); err != nil {
			return nil, err
		}
		item.ReceiverID = receiver
		item.Message = &storepb.InboxMessage{Type: storepb.InboxMessage_MEMO_COMMENT}
		if id.Valid {
			item.Message.ActivityId = &id.Int32
		}
		if item.SenderAvatar == "data:" {
			item.SenderAvatar = "/file/users/" + strconv.Itoa(int(item.SenderID)) + "/avatar"
		}
		previews = append(previews, item)
	}
	return previews, rows.Err()
}
