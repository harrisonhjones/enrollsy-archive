# /// script
# requires-python = ">=3.11"
# dependencies = ["httpx", "keyring", "tzdata"]
# ///
"""Personal archiver for Enrollsy parent-portal timelines (photos, videos, notes).

Commands:
  set-login               store email/password (Credential Manager) and test a login
  import-har <file.har>   store the session token found in a Firefox HAR capture
  token-info              show when the stored token expires
  sync [--full]           download new activities (--full re-walks all history)

The token lives in Windows Credential Manager (service "enrollsy-archive").
"""

import base64
import json
import sys
import time
from datetime import datetime, timezone
from pathlib import Path
from urllib.parse import quote
from zoneinfo import ZoneInfo

import httpx
import keyring

ROOT = Path(__file__).resolve().parent
ARCHIVE = ROOT.parent / "archive"  # archive lives at the repo root, outside git
CONFIG = json.loads((ROOT / "config.json").read_text(encoding="utf-8"))
QUERY = (ROOT / "queries" / "activities.graphql").read_text(encoding="utf-8")
GQL = "https://gql.enrollsy.com/"
FILE_URL = "https://gql.enrollsy.com/file/"
KR_SERVICE, KR_USER = "enrollsy-archive", "token"
TZ = ZoneInfo(CONFIG.get("timezone", "America/New_York"))
PAGE_SIZE = 25
PAUSE = 0.5  # seconds between requests; be gentle


class AuthError(Exception):
    pass


# ---------- token handling ----------

def jwt_claims(token: str) -> dict:
    payload = token.split(".")[1]
    return json.loads(base64.urlsafe_b64decode(payload + "=" * (-len(payload) % 4)))


LOGIN_MUTATION = """mutation AuthenticateParentAccount($companyId: ID!, $email: String!, $password: String!) {
  authenticateParentAccount(companyId: $companyId, email: $email, password: $password) {
    id
    token
  }
}"""


def password_login() -> str:
    """Log in with the stored email/password via the legacy GraphQL mutation."""
    raw = keyring.get_password(KR_SERVICE, "login")
    if not raw:
        raise AuthError("No login stored. Run: enrollsy.py set-login (in a normal terminal)")
    creds = json.loads(raw)
    r = httpx.post(GQL, timeout=60, headers={"origin": "https://app.enrollsy.com",
                                             "apollographql-client-name": "web",
                                             "apollographql-client-version": "1.0"},
                   json={"operationName": "AuthenticateParentAccount", "query": LOGIN_MUTATION,
                         "variables": {"companyId": CONFIG["company_id"], **creds}})
    body = r.json() if r.headers.get("content-type", "").startswith("application/json") else {}
    tok = ((body.get("data") or {}).get("authenticateParentAccount") or {}).get("token")
    if not tok:
        raise AuthError(f"Password login failed: HTTP {r.status_code} "
                        + json.dumps(body.get("errors"))[:300])
    keyring.set_password(KR_SERVICE, KR_USER, tok)
    return tok


def get_token() -> str:
    tok = keyring.get_password(KR_SERVICE, KR_USER)
    # Renew when missing or within 2 days of expiry, if a login is stored.
    if not tok or jwt_claims(tok)["exp"] < time.time() + 2 * 86400:
        if keyring.get_password(KR_SERVICE, "login"):
            return password_login()
    if not tok:
        raise AuthError("No token stored. Run: enrollsy.py import-har <capture.har>")
    if jwt_claims(tok)["exp"] < time.time() + 60:
        raise AuthError("Stored token has expired, and no login is stored.")
    return tok


def cmd_set_login() -> None:
    import getpass
    email = input("Enrollsy email: ").strip()
    pw = getpass.getpass("Enrollsy password (hidden): ")
    keyring.set_password(KR_SERVICE, "login", json.dumps({"email": email, "password": pw}))
    try:
        tok = password_login()
        print("Login works. Token expires", datetime.fromtimestamp(jwt_claims(tok)["exp"], TZ))
    except AuthError as e:
        print(f"Saved, but the test login failed: {e}")


def cmd_import_har(path: str) -> None:
    har = json.loads(Path(path).read_text(encoding="utf-8"))
    best = None
    for e in har["log"]["entries"]:
        if "gql.enrollsy.com" not in e["request"]["url"]:
            continue
        for h in e["request"]["headers"]:
            if h["name"].lower() == "authorization" and h["value"].startswith("Bearer "):
                tok = h["value"][7:]
                if best is None or jwt_claims(tok)["exp"] > jwt_claims(best)["exp"]:
                    best = tok
    if not best:
        sys.exit("No Bearer token found in that HAR.")
    keyring.set_password(KR_SERVICE, KR_USER, best)
    print("Token stored; expires", datetime.fromtimestamp(jwt_claims(best)["exp"], TZ))


def cmd_token_info() -> None:
    tok = keyring.get_password(KR_SERVICE, KR_USER)
    if not tok:
        print("No token stored.")
        return
    exp = datetime.fromtimestamp(jwt_claims(tok)["exp"], TZ)
    days = (jwt_claims(tok)["exp"] - time.time()) / 86400
    print(f"Token expires {exp:%Y-%m-%d %H:%M} ({days:.1f} days)")


# ---------- API ----------

def fetch_page(client: httpx.Client, enrollment_id: str, after: str | None) -> dict:
    variables = {
        "first": PAGE_SIZE,
        "activityWhereInput": {
            "deletedAt": None,
            "company": {"id": CONFIG["company_id"]},
            "enrollment": {"id": enrollment_id},
            "OR": [
                {"definition": None},
                {"definition": {"visibleTo_some": {"type": "PARENT_ACCOUNT"}}},
            ],
        },
    }
    if after:
        variables["after"] = after
    r = client.post(GQL, json={"operationName": "getActivitiesAsParentAccount",
                               "variables": variables, "query": QUERY})
    if r.status_code in (401, 403):
        raise AuthError(f"HTTP {r.status_code} from GraphQL")
    r.raise_for_status()
    body = r.json()
    if body.get("errors"):
        msg = json.dumps(body["errors"])[:500]
        if any(w in msg.lower() for w in ("auth", "token", "permission")):
            raise AuthError(msg)
        raise RuntimeError(msg)
    return body["data"]["activitiesConnection"]


def download(client: httpx.Client, key: str, dest: Path, when: datetime) -> None:
    if dest.exists():
        return
    tmp = dest.with_suffix(dest.suffix + ".part")
    with client.stream("GET", FILE_URL + quote(key, safe="")) as r:
        r.raise_for_status()
        with open(tmp, "wb") as f:
            for chunk in r.iter_bytes():
                f.write(chunk)
    tmp.replace(dest)
    ts = when.timestamp()
    import os
    os.utime(dest, (ts, ts))
    time.sleep(PAUSE)


# ---------- archive layout ----------

def local_time(node: dict) -> datetime:
    return datetime.fromisoformat(node["visibleCreatedAt"].replace("Z", "+00:00")).astimezone(TZ)


def base_name(node: dict) -> str:
    t = local_time(node)
    return f"{t:%Y-%m-%d_%H%M%S}_{node['type'].lower()}_{node['id'][-8:]}"


def files_of(node: dict) -> list[tuple[str, str]]:
    """(key, suffix) for every file attached to an activity."""
    out = []
    if node.get("file") and node["file"].get("key"):
        out.append((node["file"]["key"], ""))
    for fi in node.get("customFormInstances") or []:
        for ci in fi.get("customFieldInstances") or []:
            for f in ci.get("files") or []:
                out.append((f["key"], f"_{f['id'][-6:]}"))
    return out


def ext_of(key: str) -> str:
    name = key.rsplit("/", 1)[-1]
    return "." + name.rsplit(".", 1)[-1].lower() if "." in name else ""


def save_activity(client: httpx.Client, child_dir: Path, node: dict) -> bool:
    """Save JSON + files. Returns True if this activity was new."""
    t = local_time(node)
    month_dir = child_dir / f"{t:%Y-%m}"
    month_dir.mkdir(parents=True, exist_ok=True)
    base = base_name(node)
    meta = month_dir / f"{base}.json"
    is_new = not meta.exists()
    for key, suffix in files_of(node):
        download(client, key, month_dir / f"{base}{suffix}{ext_of(key)}", t)
    meta.write_text(json.dumps(node, indent=2, ensure_ascii=False), encoding="utf-8")
    return is_new


def custom_fields_text(node: dict) -> list[str]:
    labels = {}
    for form in (node.get("definition") or {}).get("customForms") or []:
        stack = list(form.get("customFields") or [])
        while stack:
            cf = stack.pop()
            labels[cf["id"]] = cf.get("label") or ""
            stack.extend(cf.get("children") or [])
    lines = []
    for fi in node.get("customFormInstances") or []:
        for ci in fi.get("customFieldInstances") or []:
            if ci.get("value") not in (None, "", [], {}):
                lines.append(f"- {labels.get(ci['customField']['id'], 'Field')}: {ci['value']}")
    return lines


def write_timeline(child: str, child_dir: Path) -> None:
    nodes = []
    for p in child_dir.glob("*/*.json"):
        nodes.append((p, json.loads(p.read_text(encoding="utf-8"))))
    nodes.sort(key=lambda x: x[1]["visibleCreatedAt"], reverse=True)
    out = [f"# {child}: Enrollsy timeline", "",
           f"{len(nodes)} posts. Regenerated by enrollsy.py; don't edit by hand.", ""]
    for p, n in nodes:
        t = local_time(n)
        label = (n.get("definition") or {}).get("label") or n["type"].title()
        who = n.get("createdByDirector") or n.get("director") or {}
        by = " ".join(x for x in (who.get("firstName"), who.get("lastName")) if x)
        cls = (n.get("class") or {}).get("name")
        extra = ", ".join(x for x in (by, cls) if x)
        out.append(f"## {t:%Y-%m-%d %a %I:%M %p}: {label}" + (f" ({extra})" if extra else ""))
        if n.get("publicComment"):
            out += ["", n["publicComment"].strip()]
        cf = custom_fields_text(n)
        if cf:
            out += [""] + cf
        for key, suffix in files_of(n):
            rel = f"{p.parent.name}/{p.stem}{suffix}{ext_of(key)}"
            embed = "!" if ext_of(key) in (".jpg", ".jpeg", ".png", ".gif", ".webp", ".heic") else ""
            out += ["", f"{embed}[{Path(rel).name}](<{rel}>)"]
        out.append("")
    (child_dir / "timeline.md").write_text("\n".join(out), encoding="utf-8")


# ---------- sync ----------

def cmd_sync(full: bool) -> int:
    token = get_token()
    headers = {
        "authorization": f"Bearer {token}",
        "apollographql-client-name": "web",
        "apollographql-client-version": "1.0",
        "origin": "https://app.enrollsy.com",
        "referer": "https://app.enrollsy.com/",
        "user-agent": "enrollsy-archive (personal family archive)",
    }
    new_items: list[str] = []
    with httpx.Client(headers=headers, timeout=60, follow_redirects=True) as client:
        for child in CONFIG["children"]:
            name, child_dir = child["name"], ARCHIVE / child["name"]
            child_dir.mkdir(parents=True, exist_ok=True)
            after, pages, count = None, 0, 0
            while True:
                conn = fetch_page(client, child["enrollment_id"], after)
                pages += 1
                page_new = 0
                for edge in conn["edges"]:
                    n = edge["node"]
                    if save_activity(client, child_dir, n):
                        page_new += 1
                        count += 1
                        label = (n.get("definition") or {}).get("label") or n["type"].title()
                        new_items.append(f"{name}: {local_time(n):%Y-%m-%d %H:%M} {label}"
                                         + (f": {n['publicComment'].strip()[:80]}" if n.get("publicComment") else ""))
                if not conn["pageInfo"]["hasNextPage"]:
                    break
                if page_new == 0 and not full:
                    break  # caught up with what we already have
                after = conn["pageInfo"]["endCursor"]
                time.sleep(PAUSE)
            write_timeline(name, child_dir)
            print(f"{name}: {count} new ({pages} page(s) checked)")
    if new_items:
        stamp = datetime.now(TZ).strftime("%Y-%m-%d %H:%M")
        with open(ARCHIVE / "new-items.log", "a", encoding="utf-8") as f:
            for line in new_items:
                f.write(f"[{stamp}] {line}\n")
    return 0


def main() -> int:
    sys.stdout.reconfigure(encoding="utf-8")
    args = sys.argv[1:]
    try:
        if args[:1] == ["import-har"] and len(args) == 2:
            cmd_import_har(args[1])
        elif args[:1] == ["set-login"]:
            cmd_set_login()
        elif args[:1] == ["token-info"]:
            cmd_token_info()
        elif args[:1] == ["sync"]:
            return cmd_sync("--full" in args)
        else:
            print(__doc__)
            return 1
    except AuthError as e:
        print(f"AUTH: {e}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
