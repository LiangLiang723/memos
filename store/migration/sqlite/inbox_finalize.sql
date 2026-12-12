-- Only used in the same transaction as the upstream activity-table removal,
-- immediately after inbox_compat.sql has verified every legacy pointer.
UPDATE inbox SET message = json_remove(message, '$.activityId')
WHERE json_type(message, '$.activityId') IS NOT NULL;
