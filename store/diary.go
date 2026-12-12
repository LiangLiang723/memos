package store

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/pkg/errors"
)

// DiaryQuery is scoped to one author and uses a (time, id) cursor.
// Nil bounds include the entire account history.
type DiaryQuery struct {
	Author     int32
	Status     RowStatus
	ByUpdate   bool
	Start, End *int64
	BeforeTime int64
	BeforeID   int32
	Limit      int
}

// DiaryEntry is a lightweight card without raw attachment data or credentials.
type DiaryEntry struct {
	ID                  int32
	UID, Excerpt, Place string
	Created, Updated    int64
	Tags                []string
	Media               []DiaryMedia
	Hidden              bool
}

// DiaryMedia contains the fields needed to link to the file service.
type DiaryMedia struct {
	UID, Filename, Type string
}

// ListDiaryEntries loads a page and its media in two queries. The stable
// seek cursor avoids offsets that shift when another device posts a memo.
func (s *Store) ListDiaryEntries(ctx context.Context, q DiaryQuery) ([]*DiaryEntry, error) {
	if q.Author <= 0 || q.Limit < 1 || q.Limit > 501 {
		return nil, errors.New("invalid diary query")
	}
	col := "m.created_ts"
	if q.ByUpdate {
		col = "m.updated_ts"
	}
	args := []any{q.Author, q.Status}
	query := `SELECT m.id,m.uid,` + s.readTime("m.created_ts") + "," + s.readTime("m.updated_ts") + `,
        SUBSTR(m.content,1,128),m.payload FROM memo m
        WHERE m.creator_id=? AND m.row_status=?
        AND NOT EXISTS(SELECT 1 FROM memo_relation r WHERE r.memo_id=m.id AND r.type='COMMENT')`
	ts := s.timeArgument()
	if q.Start != nil {
		query += " AND " + col + ">=" + ts
		args = append(args, *q.Start)
	}
	if q.End != nil {
		query += " AND " + col + "<" + ts
		args = append(args, *q.End)
	}
	if q.BeforeID > 0 {
		query += " AND (" + col + "<" + ts + " OR (" + col + "=" + ts + " AND m.id<?))"
		args = append(args, q.BeforeTime, q.BeforeTime, q.BeforeID)
	}
	query += " ORDER BY " + col + " DESC,m.id DESC LIMIT ?"
	args = append(args, q.Limit)
	db := s.driver.GetDB()
	rows, err := db.QueryContext(ctx, s.bindDiarySQL(query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var page []*DiaryEntry
	ids := []any{q.Author, q.Author, q.Status}
	byID := make(map[int32]*DiaryEntry)
	for rows.Next() {
		m := new(DiaryEntry)
		var raw []byte
		if err := rows.Scan(&m.ID, &m.UID, &m.Created, &m.Updated, &m.Excerpt, &raw); err != nil {
			return nil, err
		}
		var props struct {
			Tags     []string
			Location struct{ Placeholder string }
		}
		if err := json.Unmarshal(raw, &props); err != nil {
			return nil, errors.Wrap(err, "decode diary metadata")
		}
		for _, tag := range props.Tags {
			if strings.EqualFold(tag, "nsfw") {
				m.Hidden = true
				break
			}
		}
		if m.Hidden {
			m.Excerpt = ""
		} else {
			m.Tags, m.Place = props.Tags, props.Location.Placeholder
			ids = append(ids, m.ID)
			byID[m.ID] = m
		}
		page = append(page, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if len(byID) == 0 {
		return page, nil
	}
	query = `SELECT a.memo_id,a.uid,a.filename,LOWER(a.type) FROM attachment a
       INNER JOIN memo m ON m.id=a.memo_id
       WHERE a.creator_id=? AND m.creator_id=? AND m.row_status=? AND a.storage_type <> 'EXTERNAL'
       AND a.memo_id IN (?` + strings.Repeat(",?", len(byID)-1) + `)
       AND (LOWER(a.type) LIKE 'image/%' OR LOWER(a.type) LIKE 'video/%' OR LOWER(a.type) LIKE 'audio/%')
       ORDER BY a.created_ts DESC,a.id DESC`
	media, err := db.QueryContext(ctx, s.bindDiarySQL(query), ids...)
	if err != nil {
		return nil, err
	}
	defer media.Close()
	for media.Next() {
		var mid int32
		var a DiaryMedia
		if err := media.Scan(&mid, &a.UID, &a.Filename, &a.Type); err != nil {
			return nil, err
		}
		if m := byID[mid]; m != nil {
			m.Media = append(m.Media, a)
		}
	}
	return page, media.Err()
}

// AttachmentUsage groups the recorded bytes without opening any files.
type AttachmentUsage struct {
	Kind                                       string
	Count, Bytes, UnlinkedCount, UnlinkedBytes int64
}

// GetAttachmentUsage returns usage for one author, or all authors for a nil filter.
// External links do not represent stored file bytes.
func (s *Store) GetAttachmentUsage(ctx context.Context, author *int32) ([]AttachmentUsage, error) {
	query := `SELECT CASE WHEN LOWER(type) LIKE 'image/%' THEN 'image'
        WHEN LOWER(type) LIKE 'video/%' THEN 'video'
        WHEN LOWER(type) LIKE 'audio/%' THEN 'audio' ELSE 'other' END AS media_kind,
        COUNT(*),SUM(size),SUM(CASE WHEN memo_id IS NULL THEN 1 ELSE 0 END),
        SUM(CASE WHEN memo_id IS NULL THEN size ELSE 0 END)
        FROM attachment WHERE storage_type <> 'EXTERNAL'`
	var args []any
	if author != nil {
		query += " AND creator_id=?"
		args = append(args, *author)
	}
	query += " GROUP BY media_kind ORDER BY media_kind"
	rows, err := s.driver.GetDB().QueryContext(ctx, s.bindDiarySQL(query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []AttachmentUsage
	for rows.Next() {
		var row AttachmentUsage
		if err := rows.Scan(&row.Kind, &row.Count, &row.Bytes, &row.UnlinkedCount, &row.UnlinkedBytes); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}
