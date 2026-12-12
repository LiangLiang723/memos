"""Run with python -B -m unittest discover -s scripts -p test_sqlite_inbox.py."""

import sqlite3
import tempfile
import unittest
from contextlib import closing
from pathlib import Path

import sqlite_inbox


class SQLiteInboxToolTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.file = Path(tmp.name) / "memos sample.db"
        with closing(sqlite3.connect(self.file)) as db:
            db.executescript((sqlite_inbox.SQL_DIR / "LATEST.sql").read_text(encoding="utf-8"))
            db.executescript("""
                INSERT INTO system_setting(name,value) VALUES('BASIC','{"schemaVersion":"0.27.3"}');
                INSERT INTO activity(id,creator_id,type,payload) VALUES
                  (7,2,'MEMO_COMMENT','{"memoComment":{"memoId":51,"relatedMemoId":37}}');
                INSERT INTO inbox(sender_id,receiver_id,status,message)
                VALUES(2,1,'ARCHIVED','{"type":"MEMO_COMMENT","activityId":7,"other":1}');
            """)

    def pending(self):
        with closing(sqlite3.connect(self.file)) as db:
            return sqlite_inbox.audit(db)[1]

    def test_rehearsal_and_idempotent_apply(self):
        preview = sqlite_inbox.prepare(self.file, False, 1)
        self.assertFalse(preview["committed"])
        self.assertEqual(1, self.pending())
        applied = sqlite_inbox.prepare(self.file, True, 1)
        self.assertEqual(preview["legacy_digest"], applied["legacy_digest"])
        self.assertEqual(0, self.pending())
        self.assertEqual(0, sqlite_inbox.prepare(self.file, True, 0)["prepared"])
        with closing(sqlite3.connect(self.file)) as db:
            row = db.execute("""SELECT status, json_extract(message,'$.activityId'),
                json_extract(message,'$.memoComment.memoId'),
                json_extract(message,'$.memoComment.relatedMemoId'),
                json_extract(message,'$.other') FROM inbox""").fetchone()
            self.assertEqual(("ARCHIVED", 7, 51, 37, 1), row)

    def test_unresolved_reference_rolls_back_other_rows(self):
        with closing(sqlite3.connect(self.file)) as db:
            db.execute("""INSERT INTO inbox(sender_id,receiver_id,status,message)
                VALUES(2,1,'UNREAD','{"type":"MEMO_COMMENT","activityId":99}')""")
            db.commit()
        with self.assertRaisesRegex(sqlite3.IntegrityError, "unresolved_comment_notifications"):
            sqlite_inbox.prepare(self.file, True, 2)
        self.assertEqual(2, self.pending())

    def test_preconditions(self):
        with self.assertRaises(RuntimeError):
            sqlite_inbox.prepare(self.file, True, 0)
        self.assertEqual(1, self.pending())
        with closing(sqlite3.connect(self.file)) as db:
            db.execute("""UPDATE system_setting SET value='{"schemaVersion":"0.31.8"}'""")
            db.commit()
        with self.assertRaisesRegex(RuntimeError, "0.27.3"):
            sqlite_inbox.prepare(self.file, True)
        with self.assertRaisesRegex(RuntimeError, "separate"):
            sqlite_inbox.guard_bridge(sqlite_inbox.SQL_DIR.parents[2])
        missing = self.file.parent / "missing.db"
        with self.assertRaises(FileNotFoundError):
            sqlite_inbox.prepare(missing, True)
        self.assertFalse(missing.exists())
