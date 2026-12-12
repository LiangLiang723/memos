"""Compare equivalent inbox and calendar reads on disposable local SQLite instances."""

import argparse
import concurrent.futures
import contextlib
import hashlib
import http.client
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import sqlite3
import statistics
import subprocess
import tempfile
import threading
import time

ORIGIN = "127.0.0.1"
START = 1796083200  # 2026-12-01 at 00:00 UTC
DAY = 86400


class Client:
    def __init__(self, port):
        self.port = port
        self.local = threading.local()
        self.lock = threading.Lock()
        self.token = ""
        self.calls = self.size = 0

    def rpc(self, method, payload):
        if not hasattr(self.local, 'conn'):
            self.local.conn = http.client.HTTPConnection(ORIGIN, self.port, timeout=90)
        c = self.local.conn
        headers = {"Content-Type": "application/json", "Connect-Protocol-Version": "1"}
        if self.token:
            headers["Authorization"] = "Bearer " + self.token
        c.request("POST", "/memos.api.v1." + method, json.dumps(payload).encode(), headers)
        reply = c.getresponse()
        data = reply.read()
        if reply.status != 200:
            raise RuntimeError((method, reply.status, data[:160]))
        with self.lock:
            self.calls += 1
            self.size += len(data)
        return json.loads(data)


@contextlib.contextmanager
def service(executable, folder):
    with socket.socket() as sock:
        sock.bind((ORIGIN, 0))
        port = sock.getsockname()[1]
    env = {k: v for k, v in os.environ.items() if not k.startswith("MEMOS_")}
    args = [str(Path(executable).resolve()), "--addr", ORIGIN, "--data", str(folder), "--driver", "sqlite", "--port", str(port)]
    with (folder / "bench.log").open("ab") as log:
        p = subprocess.Popen(args, env=env, cwd=folder, stdout=log, stderr=subprocess.STDOUT)
        try:
            for _ in range(140):
                if p.poll() is not None:
                    raise RuntimeError("service startup failed")
                try:
                    with contextlib.closing(http.client.HTTPConnection(ORIGIN, port, timeout=1)) as conn:
                        conn.request("GET", "/healthz")
                        if conn.getresponse().status == 200:
                            break
                except OSError:
                    time.sleep(0.1)
            else:
                raise TimeoutError("service did not respond")
            yield Client(port)
        finally:
            p.terminate()
            p.wait(timeout=15)


def login(c, password):
    result = c.rpc("AuthService/SignIn", {"passwordCredentials": {"username": "benchowner", "password": password}})
    c.token = result["accessToken"]


def seed(folder, password, exe, count, comments, files):
    with service(exe, folder) as c:
        for name in ["benchowner", "benchguest"]:
            c.rpc("UserService/CreateUser", {"user": {"username": name, "password": password, "displayName": name}})
            if not c.token:
                login(c, password)
    with contextlib.closing(sqlite3.connect(folder / "memos_prod.db")) as db:
        assert db.execute("SELECT id FROM user ORDER BY id").fetchall() == [(1,), (2,)]
        for i in range(1, count + 1):
            stamp = START + i % 31 * DAY + i * 2
            text = f"Journal {i} #weekend\n" + "Play outside and walk to the park. " * 10
            db.execute("INSERT INTO memo (id,uid,creator_id,created_ts,updated_ts,content,visibility,payload) VALUES (?,?,1,?,?,?,'PUBLIC',?)",
                       (i, f"note{i}", stamp, stamp, text, '{"tags":["weekend"],"location":{"placeholder":"Park"}}'))
        for i in range(1, files + 1):
            db.execute("INSERT INTO attachment (uid,creator_id,filename,type,size,memo_id,storage_type,reference) VALUES (?,1,?,'image/jpeg',100000,?,'LOCAL',?)",
                       (f"media{i}", f"photo-{i}.jpg", (i - 1) % count + 1, f"assets/{i}.jpg"))
        for i in range(1, comments + 1):
            parent = (i - 1) % count + 1
            stamp = START + DAY * 30 + i
            db.execute("INSERT INTO memo (id,uid,creator_id,created_ts,updated_ts,content,visibility) VALUES (?,?,2,?,?,?,'PUBLIC')",
                       (count+i, f"reply{i}", stamp, stamp, f"Comment {i}"))
            db.execute("INSERT INTO memo_relation VALUES (?,?,'COMMENT')", (count + i, parent))
            pair = {"memoId": count+i, "relatedMemoId": parent}
            db.execute("INSERT INTO activity (id,creator_id,type,payload) VALUES (?,2,'MEMO_COMMENT',?)",
                       (i, json.dumps({"memoComment": pair})))
            db.execute("INSERT INTO inbox (id,sender_id,receiver_id,status,message) VALUES (?,2,1,'UNREAD',?)",
                       (i, json.dumps({"type": "MEMO_COMMENT", "activityId": i, "memoComment": pair})))
        db.commit()


def inbox(client, compact, pool):
    rows = client.rpc("UserService/ListUserNotifications", {"parent": "users/1", **({"includePreview": True} if compact else {})})
    notifications = rows['notifications']
    if compact:
        def load(n):
            view = n["preview"]
            return (n['name'], n['status'], view['senderName'], view['original'], view['originalExcerpt'][:60],
                    view['comment'], view['commentExcerpt'][:60])
        return sorted(map(load, notifications))

    def load(n):
        payload = client.rpc("ActivityService/GetActivity", {"name": f"activities/{n['activityId']}"})['payload']['memoComment']
        root = client.rpc("MemoService/GetMemo", {"name": payload["relatedMemo"]})
        comment = client.rpc("MemoService/GetMemo", {"name": payload["memo"]})
        return (n['name'], n['status'], sender, root['name'], root['content'][:60], comment['name'], comment['content'][:60])

    # All messages have the same sender. React Query deduplicates this request.
    sender = client.rpc("UserService/GetUser", {"name": notifications[0]['sender']})["displayName"]
    return sorted(pool.map(load, notifications))


def calendar(client, compact):
    def pages(method, field, query):
        token = ""
        while True:
            page = client.rpc(method, {**query, "pageToken": token})
            yield from page.get(field, [])
            token = page.get("nextPageToken")
            if not token:
                break

    def full(start, end):
        return pages("MemoService/ListMemos", "memos", {
            "pageSize": 100, "filter": f"creator_id == 1 && created_ts >= {start} && created_ts < {end}",
            "orderBy": "display_time desc",
        })

    if compact:
        items = list(pages("DiaryService/ListDiaryEntries", "entries", {
            "pageSize": 300, "startTime": "2026-12-01T00:00:00Z", "endTime": "2027-01-01T00:00:00Z",
        }))
        details = list(full(START + 4 * DAY, START + 5 * DAY))
    else:
        items = list(full(START, START + 31 * DAY))
        details = [m for m in items if m["createTime"][:10] == "2026-12-05"]
    # Compare all month card inputs and full bodies of the selected day.
    previews = [(m["createTime"], m["name"], [a["name"] for a in m.get("media" if compact else "attachments", [])]) for m in items]
    return sorted(previews), sorted((m["name"], m["content"]) for m in details)


def media(c, kind):
    conn = c.local.conn
    path = "/file/attachments/benchphoto/fixture.jpg"
    headers = {"Authorization": "Bearer " + c.token}
    if kind == "thumbnail":
        path += "?thumbnail=true"
    elif kind == "range":
        headers["Range"] = "bytes=0-65535"
    elif kind == "revalidate":
        headers["If-Modified-Since"] = "Tue, 01 Dec 2026 00:00:00 GMT"
    conn.request("GET", path, headers=headers)
    r = conn.getresponse()
    content = r.read()
    assert r.status == {"thumbnail": 200, "range": 206, "revalidate": 304}[kind], (kind, r.status)
    assert r.getheader("Cache-Control") == "private, no-cache"
    if kind == "thumbnail":
        assert content.startswith(b"\xff\xd8") and len(content) < 1_000_000
    if kind == "range":
        assert len(content) == 65536
    return hashlib.sha256(content).hexdigest(), len(content)


def measure_media(c, rounds):
    results = {}
    for kind in ("thumbnail", "range", "revalidate"):
        start = time.perf_counter_ns()
        digest, size = media(c, kind)
        first_ms = round((time.perf_counter_ns() - start) / 1e6, 3)
        samples = []
        for _ in range(rounds):
            start = time.perf_counter_ns()
            actual = media(c, kind)
            samples.append(round((time.perf_counter_ns() - start) / 1e6, 3))
            assert actual == (digest, size)
        results[kind] = {"median_ms": statistics.median(samples), "first_ms": first_ms, "ms": samples,
                         "fingerprint": digest, "response_bytes": size}
    return results


def measure(exe, compact, args):
    with tempfile.TemporaryDirectory(prefix="memos-diary-") as work:
        folder = Path(work).resolve()
        password = secrets.token_urlsafe(25)
        seed(folder, password, exe, args.memos, args.comments, args.files)
        if args.image:
            image = folder / 'fixture.jpg'
            shutil.copyfile(args.image, image)
            with contextlib.closing(sqlite3.connect(folder / "memos_prod.db")) as db:
                db.execute("INSERT INTO attachment (uid,creator_id,filename,type,size,storage_type,reference,updated_ts) VALUES ('benchphoto',1,'fixture.jpg','image/jpeg',?,'LOCAL','fixture.jpg',?)",
                           (image.stat().st_size, START))
                db.commit()
        with service(exe, folder) as client, concurrent.futures.ThreadPoolExecutor(max_workers=6) as pool:
            login(client, password)
            if args.image:
                return measure_media(client, args.rounds)
            stats = {}
            for name, run in (("inbox", lambda: inbox(client, compact, pool)), ("calendar", lambda: calendar(client, compact))):
                samples = []
                for i in range(args.rounds + 1):
                    client.calls = client.size = 0
                    start = time.perf_counter_ns()
                    result = run()
                    elapsed = (time.perf_counter_ns() - start) / 1e6
                    assert len(result if name == "inbox" else result[0]) == (args.comments if name == "inbox" else args.memos)
                    fingerprint = hashlib.sha256(json.dumps(result).encode()).hexdigest()
                    if i:
                        assert fingerprint == expected
                        samples.append(round(elapsed, 3))
                    else:
                        expected = fingerprint
                stats[name] = {"requests": client.calls, "json_bytes": client.size, "median_ms": statistics.median(samples),
                               "ms": samples, "fingerprint": fingerprint}
            return stats


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--image", help="optional JPEG to benchmark cached previews, 64 KiB reads and conditional GET instead")
    parser.add_argument("--before", help="v1.2.33 executable")
    parser.add_argument("--after", help="candidate executable")
    parser.add_argument("--memos", type=int, default=261)
    parser.add_argument("--comments", type=int, default=55)
    parser.add_argument("--files", type=int, default=619)
    parser.add_argument("--rounds", type=int, default=9)
    parser.add_argument("--pairs", type=int, default=1, help="repeat on fresh databases, alternating execution order")
    args = parser.parse_args()
    if (not args.before and not args.after) or min(args.comments, args.memos, args.rounds, args.pairs) < 1 or args.files < 0:
        parser.error("specify executables and positive fixture sizes")
    binaries = [("before", args.before), ("after", args.after)]
    results = {label: [] for label, exe in binaries if exe}
    for index in range(args.pairs):
        for label, exe in (binaries if index % 2 == 0 else reversed(binaries)):
            if exe:
                results[label].append(measure(exe, label == "after", args))
    stats = {}
    for label, samples in results.items():
        stats[label] = {}
        for name, initial in samples[0].items():
            runs = [sample[name] for sample in samples]
            assert all(row["fingerprint"] == initial["fingerprint"] for row in runs), f"{name} changed across runs"
            combined = initial.copy()
            if len(runs) > 1:
                combined["ms"] = [item["ms"] for item in runs]
                combined["run_medians_ms"] = [item["median_ms"] for item in runs]
                combined["median_ms"] = statistics.median(combined["run_medians_ms"])
                if "first_ms" in initial:
                    combined["cold_samples_ms"] = [item["first_ms"] for item in runs]
                    combined["first_ms"] = statistics.median(combined["cold_samples_ms"])
            stats[label][name] = combined
    if len(stats) == 2:
        for name, old in stats["before"].items():
            new = stats["after"][name]
            assert old["fingerprint"] == new["fingerprint"], f"{name} result changed"
            stats[name + "_gain"] = {k: round(old[k] / new[k], 2) for k in ("median_ms", "requests", "json_bytes") if k in old}
    print(json.dumps(stats, indent=2))


if __name__ == "__main__":
    main()
