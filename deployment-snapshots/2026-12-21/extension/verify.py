"""Single-host ledger verifier; socket supplied by systemd, no public listener."""
import collections
import concurrent.futures
import os
import socket
import struct
import threading
import time

from receipt_policy import MAX_PAYLOAD_BYTES, ROUTES, parse_request, qualifies


# The receipt ID comes from the internal Sub2API HTTP response, not the
# external request. The unique index is (request_id, api_key_id).
MATCH = """
SELECT l.request_id, l.api_key_id, l.group_id, a.platform, a.type AS account_type,
       l.service_tier, l.requested_model AS request_model,
       l.upstream_response_model AS response_model, l.upstream_model_mismatch AS model_mismatch,
       l.upstream_endpoint AS endpoint, l.inbound_endpoint,
       l.openai_ws_mode AS ws, l.stream, l.output_tokens,
       floor(extract(epoch FROM (statement_timestamp()-l.created_at))*1000)::bigint AS age_ms,
       (l.total_cost>0 AND l.actual_cost>0) AS cost_positive, g.free_openai_fast AS free_fast,
       (l.model=l.requested_model AND l.model=l.upstream_model AND k.group_id=l.group_id
        AND a.parent_account_id IS NULL AND a.deleted_at IS NULL AND k.deleted_at IS NULL
        AND k.status='active' AND g.status='active' AND g.deleted_at IS NULL
        AND g.platform='openai' AND NOT g.force_openai_fast AND NOT g.force_openai_ultrafast
        AND l.created_at >= to_timestamp(%s)) AS active
FROM usage_logs l
JOIN accounts a ON a.id=l.account_id
JOIN groups g ON g.id=l.group_id
JOIN api_keys k ON k.id=l.api_key_id
WHERE l.request_id=%s AND l.api_key_id=%s
LIMIT 2
"""


class ReceiptLedger:
    def __init__(self, lookup, *, clock=time.monotonic, wait=time.sleep):
        self.lookup = lookup
        self.clock = clock
        self.wait = wait
        self.used = collections.OrderedDict()
        self.lock = threading.Lock()

    def verify(self, request):
        deadline = self.clock() + 0.78
        key = request["id"]
        # Wait only for a missing asynchronous usage row. Mismatched rows are
        # definitive denials. No authorization is returned after the deadline.
        for pause in (0, .025, .050, .090, .140, .180, .235):
            if pause:
                self.wait(pause)
            if self.clock() >= deadline:
                break
            rows = self.lookup("client:" + key, ROUTES[request["channel"]][0])
            if not rows:
                continue
            if len(rows) != 1 or not qualifies(request, rows[0]):
                return False
            with self.lock:
                now = self.clock()
                while self.used and next(iter(self.used.values())) <= now:
                    self.used.popitem(last=False)
                if now >= deadline or key in self.used or len(self.used) >= 8192:
                    return False
                # Longer than the maximum allowed receipt age. Never evict
                # unexpired confirmations to admit new requests.
                self.used[key] = now + 30
                return True
        return False


class Connection:
    def __init__(self, connect):
        self.connect = connect
        self.local = threading.local()
        self.started = None

    def start(self):
        c = self.connect()
        self.local.db = c
        # Reject records predating this verifier process, including replay
        # across restarts. Use the database clock on both sides.
        self.started = c.execute("SELECT extract(epoch FROM clock_timestamp()) AS now").fetchone()["now"]
        if c.execute("SHOW transaction_read_only").fetchone()["transaction_read_only"] != "on":
            raise RuntimeError("read-only check failed")
        self.lookup("client:00000000-0000-4000-8000-000000000000", 4)
        c.close()

    def lookup(self, request_id, key_id):
        conn = getattr(self.local, "db", None)
        if not conn or conn.closed:
            conn = self.local.db = self.connect()
        try:
            return conn.execute(MATCH, (self.started, request_id, key_id)).fetchall()
        except Exception:
            conn.close()
            raise


def handle(conn, ledger, limit):
    try:
        with conn:
            conn.settimeout(.15)
            _, uid, _ = struct.unpack("3i", conn.getsockopt(socket.SOL_SOCKET, socket.SO_PEERCRED, 12))
            if uid != 0:
                return
            with conn.makefile("rb") as reader:
                line = reader.readline(MAX_PAYLOAD_BYTES + 2)
            if not line.endswith(b"\n"):
                return
            request = parse_request(line[:-1])
            if ledger.verify(request):
                conn.sendall(b"verified " + request["id"].encode("ascii") + b"\n")
            else:
                conn.sendall(b"unverified\n")
    except (ValueError, OSError, KeyError):
        return
    except Exception as exc:
        # Never include SQL parameters, account data or credential material.
        print("ledger unavailable:", type(exc).__name__, flush=True)
    finally:
        limit.release()


def main():
    import sys
    sys.path.insert(0, "/opt/sub2-next-029")
    import psycopg
    from psycopg.rows import dict_row
    if os.environ.get("LISTEN_PID") != str(os.getpid()) or os.environ.get("LISTEN_FDS") != "1":
        raise RuntimeError("missing local socket")
    listener = socket.socket(fileno=3)
    if listener.family != socket.AF_UNIX:
        raise RuntimeError("local socket required")
    def connect():
        return psycopg.connect(
            os.environ["SUB2_RESERVE_DSN"], connect_timeout=2, autocommit=True,
            application_name="fast_receipt_verify", row_factory=dict_row,
            options="-c default_transaction_read_only=on -c statement_timeout=120 -c lock_timeout=50 -c search_path=public")
    db = Connection(connect)
    db.start()
    ledger = ReceiptLedger(db.lookup)
    print("ready: read-only receipt verifier", flush=True)
    limit = threading.BoundedSemaphore(4)
    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
        while True:
            conn, _ = listener.accept()
            if not limit.acquire(blocking=False):
                conn.close()
                continue
            pool.submit(handle, conn, ledger, limit)


if __name__ == "__main__":
    main()
