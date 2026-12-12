-- The fork used SQLite schema 0.27.3 for indexes. Upstream used the same
-- version for the inbox conversion. Run inside the caller's transaction.
-- Keep activityId so an installed 0.27 reader can still open the notification.
-- Do not depend on the memo rows: a deleted comment still has historical IDs.
UPDATE inbox AS i
SET message = json_insert(i.message, '$.memoComment', json_object(
    'memoId', json_extract(a.payload, '$.memoComment.memoId'),
    'relatedMemoId', json_extract(a.payload, '$.memoComment.relatedMemoId')
))
FROM activity AS a
WHERE json_extract(i.message, '$.type') IN ('MEMO_COMMENT', 1)
  AND json_type(i.message, '$.memoComment') IS NULL
  AND a.id = json_extract(i.message, '$.activityId')
  AND a.type = 'MEMO_COMMENT'
  AND a.creator_id = i.sender_id;

-- json_insert never overwrites a populated payload. Verify any previous
-- conversion too. A CHECK constraint turns missing or conflicting mappings
-- into an error that rolls back the entire migration before DROP TABLE.
CREATE TEMP TABLE memos_inbox_check (
  unresolved INTEGER NOT NULL CONSTRAINT unresolved_comment_notifications CHECK (unresolved = 0)
);
INSERT INTO temp.memos_inbox_check (unresolved)
SELECT count(*)
FROM inbox AS i
LEFT JOIN activity AS a ON a.id = json_extract(i.message, '$.activityId')
WHERE (json_extract(i.message, '$.type') IN ('MEMO_COMMENT', 1)
       OR json_type(i.message, '$.activityId') IS NOT NULL
       OR json_type(i.message, '$.activity_id') IS NOT NULL)
  AND NOT coalesce(
    json_extract(i.message, '$.type') IN ('MEMO_COMMENT', 1)
    AND json_type(i.message, '$.activity_id') IS NULL
    AND json_type(i.message, '$.memoComment.memoId') = 'integer'
    AND json_type(i.message, '$.memoComment.relatedMemoId') = 'integer'
    AND json_extract(i.message, '$.memoComment.memoId') BETWEEN 1 AND 2147483647
    AND json_extract(i.message, '$.memoComment.relatedMemoId') BETWEEN 1 AND 2147483647
    AND json_extract(i.message, '$.memoComment.memoId') <> json_extract(i.message, '$.memoComment.relatedMemoId')
    AND (json_type(i.message, '$.activityId') IS NULL OR (
      json_type(i.message, '$.activityId') = 'integer'
      AND a.type = 'MEMO_COMMENT' AND a.creator_id = i.sender_id
      AND json_type(a.payload, '$.memoComment.memoId') = 'integer'
      AND json_type(a.payload, '$.memoComment.relatedMemoId') = 'integer'
      AND json_extract(i.message, '$.memoComment.memoId') = json_extract(a.payload, '$.memoComment.memoId')
      AND json_extract(i.message, '$.memoComment.relatedMemoId') = json_extract(a.payload, '$.memoComment.relatedMemoId')
    )), 0);
DROP TABLE temp.memos_inbox_check;
