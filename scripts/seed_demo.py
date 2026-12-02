#!/usr/bin/env python3
"""Load demo data into a running Greenlight server through its REST API.

Usage:
    python3 scripts/seed_demo.py --url http://localhost:8080 --email admin@greenlight.local --password <admin password>

Creates a "Web Shop" project with sections, cases, two users, a milestone,
a test plan with runs, and a spread of results over the last two weeks.
Only the Python standard library is needed.
"""
import argparse
import json
import random
import urllib.request

parser = argparse.ArgumentParser()
parser.add_argument("--url", default="http://localhost:8080")
parser.add_argument("--email", default="admin@greenlight.local")
parser.add_argument("--password", required=True)
args = parser.parse_args()
BASE = args.url.rstrip("/") + "/api/v1"
token = None


def call(method, path, body=None, tok=None):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(BASE + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    if tok or token:
        req.add_header("Authorization", "Bearer " + (tok or token))
    try:
        with urllib.request.urlopen(req) as r:
            raw = r.read()
            return json.loads(raw) if raw else None
    except urllib.error.HTTPError as e:
        raise SystemExit(f"{method} {path} -> {e.code}: {e.read().decode()}")


token = call("POST", "/auth/login", {"email": args.email, "password": args.password})["token"]

testers = []
for name, email in [("Priya Shah", "priya@example.com"), ("Marco Rossi", "marco@example.com")]:
    existing = [u for u in call("GET", "/users") if u["email"] == email]
    u = existing[0] if existing else call("POST", "/users", {"email": email, "name": name, "role": "tester", "password": "demo-password"})
    testers.append((u, call("POST", "/auth/login", {"email": email, "password": "demo-password"})["token"]))

project = call("POST", "/projects", {"name": "Web Shop", "description": "Customer-facing storefront and checkout"})
pid = project["id"]

tree = {
    "Accounts": {
        "Sign up": ["Register with valid email", "Reject duplicate email", "Password strength rules enforced"],
        "Sign in": ["Sign in with valid credentials", "Lock account after 5 failed attempts", "Remember me keeps session", "Sign in with Google SSO"],
    },
    "Catalog": {
        "Search": ["Search by product name", "Search with no results shows suggestions", "Filter by price range", "Sort by rating"],
        "Product page": ["Images zoom on hover", "Out-of-stock item cannot be added", "Reviews paginate"],
    },
    "Checkout": {
        "Cart": ["Add item to cart", "Update quantity", "Remove item", "Cart persists across sessions"],
        "Payment": ["Pay with Visa", "Declined card shows error", "Apply discount code", "3-D Secure challenge", "Order confirmation email sent"],
    },
}
prios = ["low", "medium", "medium", "high", "high", "critical"]
types = ["functional", "functional", "regression", "smoke", "security", "usability"]
case_ids = []
for top, subs in tree.items():
    parent = call("POST", f"/projects/{pid}/sections", {"name": top})
    for sub, titles in subs.items():
        sec = call("POST", f"/projects/{pid}/sections", {"name": sub, "parent_id": parent["id"]})
        for t in titles:
            c = call("POST", f"/projects/{pid}/cases", {
                "section_id": sec["id"], "title": t,
                "priority": random.choice(prios), "type": random.choice(types),
                "preconditions": "A test account exists and the shop is reachable.",
                "steps": [
                    {"content": "Open the shop home page", "expected": "Home page loads"},
                    {"content": f"Perform: {t.lower()}", "expected": "The action succeeds as specified"},
                    {"content": "Check the result", "expected": "UI and data are consistent"},
                ],
                "expected_result": "Behaviour matches the specification.",
                "tags": [top.lower(), "smoke"] if random.random() < 0.3 else [top.lower()],
                "refs": f"SHOP-{random.randint(100, 400)}",
                "is_automated": random.random() < 0.4,
            })
            case_ids.append(c["id"])

ms = call("POST", f"/projects/{pid}/milestones", {"name": "Release 2.4", "description": "Holiday release", "due_date": "2026-12-18"})
plan = call("POST", f"/projects/{pid}/plans", {"name": "2.4 regression", "milestone_id": ms["id"]})
runs = [
    call("POST", f"/projects/{pid}/runs", {"name": "2.4 regression – Chrome", "plan_id": plan["id"], "include_all": True, "assigned_to": testers[0][0]["id"]}),
    call("POST", f"/projects/{pid}/runs", {"name": "2.4 regression – Safari", "plan_id": plan["id"], "include_all": True, "assigned_to": testers[1][0]["id"]}),
    call("POST", f"/projects/{pid}/runs", {"name": "Smoke – build 2.4.0-rc1", "milestone_id": ms["id"], "case_ids": case_ids[::3]}),
]

weights = {"passed": 70, "failed": 10, "blocked": 5, "retest": 7, "skipped": 3}
for i, run in enumerate(runs):
    tests = call("GET", f"/runs/{run['id']}/tests")
    for t in tests[: int(len(tests) * [0.85, 0.55, 1.0][i])]:
        _, tok = random.choice(testers)
        status = random.choices(list(weights), weights=list(weights.values()))[0]
        body = {"status": status, "version": "2.4.0-rc1", "elapsed": f"{random.randint(1, 9)}m"}
        if status == "failed":
            body["comment"] = "Unexpected error message shown; see screenshot."
            body["defects"] = [f"SHOP-{random.randint(500, 900)}"]
        elif status == "blocked":
            body["comment"] = "Payment sandbox unavailable."
        call("POST", f"/tests/{t['id']}/results", body, tok)

print(f"Demo project created: {args.url}/projects/{pid}")
print("Demo testers: priya@example.com / marco@example.com (password: demo-password)")
