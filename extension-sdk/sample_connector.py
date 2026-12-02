"""Sample add-on connector: receives the ERP's webhook deliveries and reads
each changed record back with the add-on's key. Python 3.8+, standard
library only. Start from this, not from scratch (README.md, "Add-ons").

What it shows, in order:
  1. Check X-Webhook-Signature-256 against the raw body before anything else.
  2. Refuse a delivery older than five minutes (a captured one replayed).
  3. Drop a repeat by its event id: a retry and a Resend carry the same id.
  4. Read the record at payload.record_url with the key; the event holds no fields.
  5. Write the add-on's note back on the record (a posted GRN's packaging
     check here); the record's screen shows it under the placement title.
  6. Answer 2xx quickly. Any other answer is retried with backoff.

Settings come from the environment:
  ERP_BASE        the ERP's address, e.g. https://erp.example.com
  ERP_TENANT      the client's company code (sent as X-Tenant-ID)
  ERP_KEY         the add-on's API key, from its developer link
  WEBHOOK_SECRET  the signing secret from Hand over
  PORT            where to listen (default 8787)

Run:  python sample_connector.py
"""
import hashlib
import hmac
import json
import os
import sys
import time
import urllib.error
import urllib.request
from http.server import BaseHTTPRequestHandler, HTTPServer

CONTRACT_VERSION = 1      # webhook-event.schema.json
MAX_AGE_SECONDS = 300
MAX_BODY_BYTES = 1 << 20

SEEN = set()              # use your own database in production


def signature_ok(secret, header, body, now=None):
    """X-Webhook-Signature-256 is "t=<unix seconds>,v1=<hex>": HMAC-SHA256,
    keyed with the signing secret, of "<t>.<raw body>"."""
    parts = dict(p.split("=", 1) for p in header.split(",") if "=" in p)
    stamp, given = parts.get("t", ""), parts.get("v1", "")
    if not stamp.isdigit() or not given:
        return False
    if abs((now or time.time()) - int(stamp)) > MAX_AGE_SECONDS:
        return False
    want = hmac.new(secret.encode(), stamp.encode() + b"." + body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(want, given)


def read_record(record_url):
    """GET the record the event names, with the add-on's key."""
    req = urllib.request.Request(
        os.environ["ERP_BASE"].rstrip("/") + record_url,
        headers={"Authorization": "Bearer " + os.environ["ERP_KEY"],
                 "X-Tenant-ID": os.environ["ERP_TENANT"]})
    with urllib.request.urlopen(req, timeout=10) as res:
        return json.load(res)


def write_note(doctype, record_id, status, summary, event_id, url=""):
    """PUT the add-on's note on a record: status Pending, Passed or Failed,
    a summary of at most 200 characters, an optional https link. One note per
    add-on per record, so writing again replaces it. The Idempotency-Key is
    made from the event id: a retried delivery sends the same key and gets the
    first answer back, never a second write."""
    body = json.dumps({"status": status, "summary": summary, "url": url, "event_id": event_id}).encode()
    req = urllib.request.Request(
        os.environ["ERP_BASE"].rstrip("/") + f"/api/public/v1/addon-notes/{doctype}/{record_id}",
        data=body, method="PUT",
        headers={"Authorization": "Bearer " + os.environ["ERP_KEY"],
                 "X-Tenant-ID": os.environ["ERP_TENANT"],
                 "Content-Type": "application/json",
                 "Idempotency-Key": f"note-{event_id or record_id}"})
    with urllib.request.urlopen(req, timeout=10) as res:
        return json.load(res)


def inspect_packaging(record):
    """Stand-in for the partner's own check. Returns (status, summary)."""
    lines = record.get("children") or record.get("items") or []
    return "Passed", f"Packaging checked, {len(lines)} line(s)"


def handle(event):
    """Your add-on's work goes here. The sample prints the record's status
    and, on a posted goods receipt, writes its packaging note back."""
    payload = event["payload"]
    try:
        record = read_record(payload["record_url"])
    except urllib.error.HTTPError as err:
        # 403: the key no longer reaches it (paused, revoked, narrowed); 404: gone.
        print(f"{event['event']} {payload['id']}: read refused ({err.code})", flush=True)
        return
    # The record's fields, plus id, status and version, at the top level.
    print(f"{event['event']} {payload['id']}: status {record.get('status')}", flush=True)
    if payload.get("doctype") == "GRN" and payload.get("status") == "Posted":
        status, summary = inspect_packaging(record)
        try:
            write_note("GRN", payload["id"], status, summary, event.get("id", ""))
        except urllib.error.HTTPError as err:
            # 403 APIKEY-0522: the add-on is paused, revoked or not placed on GRN.
            print(f"note on {payload['id']} refused ({err.code})", flush=True)


class Receiver(BaseHTTPRequestHandler):
    def do_POST(self):
        length = int(self.headers.get("Content-Length") or 0)
        if length <= 0 or length > MAX_BODY_BYTES:
            return self.answer(413)
        body = self.rfile.read(length)
        secret = os.environ["WEBHOOK_SECRET"]
        if not signature_ok(secret, self.headers.get("X-Webhook-Signature-256", ""), body):
            return self.answer(401)
        event = json.loads(body)
        if event.get("version") != CONTRACT_VERSION:
            # A newer contract removed or changed a field: update the add-on first.
            return self.answer(422)
        event_id = event.get("id") or self.headers.get("X-Webhook-Event-Id", "")
        if event_id and event_id in SEEN:
            return self.answer(200)
        handle(event)
        if event_id:
            SEEN.add(event_id)
        return self.answer(200)

    def answer(self, code):
        self.send_response(code)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def log_message(self, *args):
        pass


def main():
    missing = [k for k in ("ERP_BASE", "ERP_TENANT", "ERP_KEY", "WEBHOOK_SECRET") if not os.environ.get(k)]
    if missing:
        sys.exit("set " + ", ".join(missing))
    port = int(os.environ.get("PORT", "8787"))
    print(f"listening on :{port}", flush=True)
    HTTPServer(("", port), Receiver).serve_forever()


if __name__ == "__main__":
    main()
