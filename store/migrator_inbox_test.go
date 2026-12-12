package store

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

const sqliteDropActivity = "migration/sqlite/0.27/03__drop_activity.sql"

func newInboxDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	schema, err := migrationFS.ReadFile("migration/sqlite/LATEST.sql")
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), string(schema))
	require.NoError(t, err)
	// A deleted comment can still have a complete and recoverable activity.
	_, err = db.ExecContext(t.Context(), `
		INSERT INTO system_setting(name, value) VALUES ('BASIC', '{"schemaVersion":"0.27.3"}');
		INSERT INTO activity(id, creator_id, type, payload) VALUES
		  (7, 2, 'MEMO_COMMENT', '{"memoComment":{"memoId":51,"relatedMemoId":37}}');
		INSERT INTO inbox(id, sender_id, receiver_id, status, message) VALUES
		  (1, 2, 1, 'UNREAD', '{"type":"MEMO_COMMENT","activityId":7,"keep":true}'),
		  (2, 2, 1, 'ARCHIVED', '{"type":"MEMO_COMMENT","memoComment":{"memoId":42,"relatedMemoId":37}}'),
		  (3, 9, 1, 'ARCHIVED', '{"type":"OTHER","data":"untouched"}');`)
	require.NoError(t, err)
	return db
}

func TestSQLiteInboxCompatibility(t *testing.T) {
	db := newInboxDB(t)
	ctx := t.Context()
	s := &Store{}
	guard, err := migrationFS.ReadFile("migration/sqlite/inbox_compat.sql")
	require.NoError(t, err)
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	for _, path := range []string{"migration/sqlite/0.27/02__performance_indexes.sql", "migration/mysql/0.27/03__drop_activity.sql", "migration/postgres/0.27/03__drop_activity.sql"} {
		require.NoError(t, s.prepareSQLiteInboxMigration(ctx, tx, path))
	}
	var message string
	get := func(id int) string {
		t.Helper()
		require.NoError(t, tx.QueryRowContext(ctx, "SELECT message FROM inbox WHERE id=?", id).Scan(&message))
		return message
	}
	require.JSONEq(t, `{"type":"MEMO_COMMENT","activityId":7,"keep":true}`, get(1))
	for range 2 {
		_, err = tx.ExecContext(ctx, string(guard))
		require.NoError(t, err)
		require.JSONEq(t, `{"type":"MEMO_COMMENT","activityId":7,"keep":true,"memoComment":{"memoId":51,"relatedMemoId":37}}`, get(1))
	}
	// A legacy server may have inserted a new notification after preparation.
	_, err = tx.ExecContext(ctx, `INSERT INTO inbox(id, sender_id, receiver_id, status, message)
		VALUES (4, 2, 1, 'UNREAD', '{"type":"MEMO_COMMENT","activityId":7}')`)
	require.NoError(t, err)
	require.NoError(t, s.prepareSQLiteInboxMigration(ctx, tx, sqliteDropActivity))
	_, err = tx.ExecContext(ctx, "DROP TABLE activity")
	require.NoError(t, err)
	require.JSONEq(t, `{"type":"MEMO_COMMENT","keep":true,"memoComment":{"memoId":51,"relatedMemoId":37}}`, get(1))
	require.JSONEq(t, `{"type":"MEMO_COMMENT","memoComment":{"memoId":42,"relatedMemoId":37}}`, get(2))
	require.JSONEq(t, `{"type":"OTHER","data":"untouched"}`, get(3))
	require.JSONEq(t, `{"type":"MEMO_COMMENT","memoComment":{"memoId":51,"relatedMemoId":37}}`, get(4))
	require.NoError(t, tx.Commit())
}

func TestSQLiteInboxRejectsUnsafeDrop(t *testing.T) {
	for label, msg := range map[string]string{
		"missing activity":    `{"type":"MEMO_COMMENT","activityId":999}`,
		"wrong sender":        `{"type":"MEMO_COMMENT","activityId":8}`,
		"partial metadata":    `{"type":"MEMO_COMMENT","memoComment":{"memoId":51}}`,
		"conflicting mapping": `{"type":"MEMO_COMMENT","activityId":7,"memoComment":{"memoId":99,"relatedMemoId":37}}`,
		"empty payload":       `{"type":"MEMO_COMMENT","activityId":9}`,
		"non numeric":         `{"type":"MEMO_COMMENT","memoComment":{"memoId":"51","relatedMemoId":37}}`,
		"overflow":            `{"type":"MEMO_COMMENT","memoComment":{"memoId":2147483648,"relatedMemoId":37}}`,
		"invalid JSON":        `{incomplete`,
	} {
		t.Run(label, func(t *testing.T) {
			db := newInboxDB(t)
			ctx := t.Context()
			_, err := db.ExecContext(ctx, `INSERT INTO activity(id,creator_id,type,payload) VALUES
			    (8,5,'MEMO_COMMENT','{"memoComment":{"memoId":53,"relatedMemoId":37}}'), (9,2,'MEMO_COMMENT','{}')`)
			require.NoError(t, err)
			_, err = db.ExecContext(ctx, "INSERT INTO inbox(sender_id,receiver_id,status,message) VALUES(2,1,'UNREAD',?)", msg)
			require.NoError(t, err)
			tx, err := db.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer tx.Rollback()
			err = (&Store{}).prepareSQLiteInboxMigration(ctx, tx, sqliteDropActivity)
			require.Error(t, err)
			require.NoError(t, tx.Rollback())
			var row string
			require.NoError(t, db.QueryRowContext(ctx, "SELECT message FROM inbox WHERE id=1").Scan(&row))
			require.JSONEq(t, `{"type":"MEMO_COMMENT","activityId":7,"keep":true}`, row)
			var count int
			require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM activity").Scan(&count))
			require.Equal(t, 3, count)
			require.NoError(t, db.QueryRowContext(ctx, "SELECT json_extract(value,'$.schemaVersion') FROM system_setting WHERE name='BASIC'").Scan(&row))
			require.Equal(t, "0.27.3", row)
		})
	}
}
