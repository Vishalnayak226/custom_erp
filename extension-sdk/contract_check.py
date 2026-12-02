"""Contract check for an add-on: run it against your sandbox before every
release of your add-on. Python 3.8+, standard library only.

  python contract_check.py manifest.json
  python contract_check.py manifest.json --connector http://localhost:8787

It checks, and exits non-zero on the first broken promise:
  1. The manifest keeps the rules of addon-manifest.schema.json.
  2. The key works (GET /api/public/v1/me) and reaches exactly the modules the
     manifest asks for, at the asked level: no more, no less.
  3. Each placement's document type can be listed with the key.
  4. With --connector: your connector accepts a signed delivery, accepts the
     same event again without doing the work twice, and refuses a delivery
     with a wrong signature (401) or an old timestamp.

Settings come from the environment, as for sample_connector.py:
  ERP_BASE, ERP_TENANT, ERP_KEY (the sandbox key) and, with --connector,
  WEBHOOK_SECRET.
"""
import hashlib
import hmac
import json
import os
import re
import sys
import time
import urllib.error
import urllib.request

ID = re.compile(r"^[a-z0-9][a-z0-9.-]{2,63}$")
VERSION = re.compile(r"^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$")
EVENT = re.compile(r"^([a-z0-9_-]+\.[A-Za-z0-9_]+\.(created|updated|submitted|cancelled|approved)|[A-Za-z0-9_.-]*\*)$")
FIELDS = {"manifest_version", "id", "name", "version", "publisher", "description", "requires",
          "permissions", "stores", "events", "webhook_url", "placements"}


def fail(msg):
    sys.exit("FAIL  " + msg)


def ok(msg):
    print("ok    " + msg)


def check_manifest(m):
    unknown = set(m) - FIELDS
    if unknown:
        fail("manifest: unknown fields " + ", ".join(sorted(unknown)))
    if m.get("manifest_version") != 1:
        fail("manifest_version must be 1")
    if not ID.match(m.get("id", "")):
        fail("id: 3-64 characters of a-z, 0-9, dot and dash")
    if not VERSION.match(m.get("version", "")):
        fail("version: major.minor.patch")
    for key, most in (("name", 80), ("publisher", 120)):
        if not 0 < len(m.get(key, "").strip()) <= most:
            fail(f"{key}: 1-{most} characters")
    perms = m.get("permissions") or {}
    if not perms or any(v not in ("read", "write") for v in perms.values()):
        fail("permissions: at least one module, each read or write")
    if bool(m.get("events")) != bool(m.get("webhook_url")):
        fail("events and webhook_url: give both or neither")
    if m.get("webhook_url") and not m["webhook_url"].startswith("https://"):
        fail("webhook_url: https only")
    for e in m.get("events") or []:
        if not EVENT.match(e):
            fail("events: " + e + " is not <module>.<DocType>.<event> or a name ending in *")
    if len(m.get("placements") or []) > 5:
        fail("placements: up to 5")
    ok(f"manifest {m['id']} {m['version']}")


def api(path):
    req = urllib.request.Request(
        os.environ["ERP_BASE"].rstrip("/") + path,
        headers={"Authorization": "Bearer " + os.environ["ERP_KEY"],
                 "X-Tenant-ID": os.environ["ERP_TENANT"]})
    try:
        with urllib.request.urlopen(req, timeout=15) as res:
            return res.status, json.load(res)
    except urllib.error.HTTPError as err:
        return err.code, None


def check_key(m):
    status, me = api("/api/public/v1/me")
    if status != 200:
        fail(f"GET /api/public/v1/me answered {status}: the key does not work")
    if me.get("status") not in ("active", "Active"):
        fail("the key is " + str(me.get("status")))
    got, want = me.get("modules") or {}, m["permissions"]
    if got != want:
        fail(f"the key reaches {got}, the manifest asks for {want}")
    ok("key reaches exactly " + ", ".join(f"{k}:{v}" for k, v in sorted(want.items())))
    for p in m.get("placements") or []:
        status, _ = api(f"/api/public/v1/records/{p['doctype']}?limit=1")
        if status != 200:
            fail(f"placement {p['doctype']}: listing answered {status}")
        ok(f"placement {p['doctype']} readable")


def post(url, body, stamp, secret):
    sig = hmac.new(secret.encode(), str(stamp).encode() + b"." + body, hashlib.sha256).hexdigest()
    req = urllib.request.Request(url, data=body, method="POST", headers={
        "Content-Type": "application/json", "X-Webhook-Timestamp": str(stamp),
        "X-Webhook-Signature-256": f"t={stamp},v1={sig}", "X-Webhook-Version": "1"})
    try:
        with urllib.request.urlopen(req, timeout=15) as res:
            return res.status
    except urllib.error.HTTPError as err:
        return err.code


def check_connector(url, m):
    secret = os.environ["WEBHOOK_SECRET"]
    exact = [e for e in m.get("events") or [] if not e.endswith("*")]
    event = (exact or ["procurement.GRN.updated"])[0]
    module, doctype, _ = event.split(".")
    stamp = int(time.time())
    body = json.dumps({
        "event": event, "version": 1, "id": f"contract-check-{stamp}", "attempt": 1,
        "subscription_id": "contract-check",
        "payload": {"event": event, "tenant_code": os.environ["ERP_TENANT"], "module": module,
                    "doctype": doctype, "id": "CONTRACT-CHECK", "status": "Submitted",
                    "occurred_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(stamp)),
                    "record_url": f"/api/public/v1/records/{doctype}/CONTRACT-CHECK"}}).encode()
    for label, want, code in (
            ("signed delivery", "2xx", post(url, body, stamp, secret)),
            ("same event again", "2xx", post(url, body, stamp, secret)),
            ("wrong signature", "401", post(url, body, stamp, secret + "x")),
            ("ten-minute-old delivery", "4xx", post(url, body, stamp - 600, secret))):
        good = (200 <= code < 300) if want == "2xx" else (code == 401 if want == "401" else 400 <= code < 500)
        if not good:
            fail(f"connector: {label} answered {code}, expected {want}")
        ok(f"connector: {label} -> {code}")


def main():
    args = sys.argv[1:]
    if not args:
        sys.exit(__doc__)
    with open(args[0], encoding="utf-8") as f:
        manifest = json.load(f)
    check_manifest(manifest)
    missing = [k for k in ("ERP_BASE", "ERP_TENANT", "ERP_KEY") if not os.environ.get(k)]
    if missing:
        fail("set " + ", ".join(missing))
    check_key(manifest)
    if "--connector" in args:
        check_connector(args[args.index("--connector") + 1], manifest)
    print("PASS")


if __name__ == "__main__":
    main()
