"""Prepare a 0.27.3 fork DB without dropping activity, or guard an upstream v0.31.0 source tree."""

import argparse
import hashlib
import json
import os
import sqlite3
from contextlib import closing
from pathlib import Path

SQL_DIR = Path(__file__).resolve().parents[1] / "store/migration/sqlite"
UPSTREAM_02 = "dee0852ed366573ce154dac092a99708a8ae05bfdbb79f539d060bb9b29b7697"


def run_sql(db, sql):
    # sqlite3.executescript would commit the caller's transaction before the script.
    statement = ""
    for line in sql.splitlines(keepends=True):
        statement += line
        if sqlite3.complete_statement(statement):
            db.execute(statement)
            statement = ""
    if statement.strip() or not db.in_transaction:
        raise RuntimeError("incomplete SQL or lost transaction")


def audit(db):
    version = db.execute("SELECT json_extract(value, '$.schemaVersion') FROM system_setting WHERE name='BASIC'").fetchone()
    if version != ("0.27.3",):
        raise RuntimeError("expected SQLite schema 0.27.3")
    if db.execute("PRAGMA quick_check(1)").fetchone() != ("ok",):
        raise RuntimeError("SQLite quick_check failed")
    totals = dict(db.execute("SELECT status, count(*) FROM inbox GROUP BY status"))
    digest = hashlib.sha256()
    # Only the new memoComment property may change. Never log messages or user data.
    for row in db.execute("SELECT id, created_ts, sender_id, receiver_id, status, message FROM inbox ORDER BY id"):
        payload = json.loads(row[-1])
        payload.pop("memoComment", None)
        digest.update(json.dumps([*row[:-1], payload], sort_keys=True).encode())
    counts = {name: db.execute("SELECT count(*) FROM " + name).fetchone()[0]
              for name in ("memo", "memo_relation", "attachment", "activity", "inbox")}
    pending = db.execute("""SELECT count(*) FROM inbox
        WHERE json_type(message,'$.activityId') IS NOT NULL AND json_type(message,'$.memoComment') IS NULL""").fetchone()[0]
    return {"schema": version[0], "counts": counts, "statuses": totals, "legacy_digest": digest.hexdigest()}, pending


def prepare(path, commit, expected=None):
    # mode=rw refuses to create a database if the path is wrong.
    with closing(sqlite3.connect(path.resolve(strict=True).as_uri() + "?mode=rw", uri=True,
                                 timeout=5, isolation_level=None)) as db:
        db.execute("PRAGMA temp_store=MEMORY")
        db.execute("BEGIN IMMEDIATE")
        try:
            before, pending = audit(db)
            if expected is not None and pending != expected:
                raise RuntimeError("the number of pending notifications changed")
            run_sql(db, (SQL_DIR / "inbox_compat.sql").read_text(encoding="utf-8"))
            after, remaining = audit(db)
            if before != after or remaining:
                raise RuntimeError("notification metadata changed or incomplete conversion")
            if commit:
                db.commit()
            else:
                db.rollback()
            return {"committed": commit, "prepared": pending, "pending": 0 if commit else pending, **before}
        except BaseException:
            db.rollback()
            raise


def guard_bridge(source):
    # Patch only a separate upstream source tree. No numbered file is added to the fork.
    folder = source.resolve(strict=True) / "store/migration/sqlite/0.27"
    if folder.resolve() == (SQL_DIR / "0.27").resolve():
        raise RuntimeError("use a separate upstream v0.31.0 source tree")
    original = (folder / "02__migrate_inbox_message_payload.sql").read_text(encoding="utf-8")
    target = folder / "03__drop_activity.sql"
    if hashlib.sha256(original.encode()).hexdigest() != UPSTREAM_02 or not (folder.parent / "0.31/07__unique_email.sql").is_file():
        raise RuntimeError("unrecognized migration set, expected upstream v0.31.0")
    guarded = "".join((SQL_DIR / name).read_text(encoding="utf-8") for name in
                      ("inbox_compat.sql", "inbox_finalize.sql")) + "DROP TABLE activity;\n"
    existing = target.read_text(encoding="utf-8")
    if existing == guarded:
        return {"guard": "already installed"}
    if target.is_symlink() or existing.strip() != "DROP TABLE activity;":
        raise RuntimeError("refusing to replace an unrecognized migration")
    staging = target.with_suffix(".sql.tmp")
    with staging.open("x", encoding="utf-8", newline="\n") as output:
        output.write(guarded)
    os.replace(staging, target)
    return {"guard": "installed", "path": str(target)}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="action", required=True)
    for command, description in (("rehearse", "check and roll back"), ("apply", "retain activityId and add memoComment")):
        cmd = commands.add_parser(command, help=description)
        cmd.add_argument("database", type=Path)
        cmd.add_argument("--expect-pending", type=int)
    commands.add_parser("guard-bridge", help="protect a v0.31.0 source tree before building").add_argument("source", type=Path)
    args = parser.parse_args()
    if args.action == "guard-bridge":
        result = guard_bridge(args.source)
    else:
        result = prepare(args.database, args.action == "apply", args.expect_pending)
    print(json.dumps(result, sort_keys=True))


if __name__ == "__main__":
    main()
