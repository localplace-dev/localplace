#!/usr/bin/env python3
# grade-rw.py REPO BASE TEMPLATE PGPORT — grades the RealWorld readingTime task
# on branch reading-time: a clean checkout, the project's tests (the auth
# suite already fails on main and is left out), a test mentioning
# readingTime, then the running API: readingTime is right on create, list,
# single, feed, update, favorite and unfavorite. Prints JSON.
import json, os, socket, subprocess, sys, tempfile, time, urllib.request, uuid

repo, base, template, pgport = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4]

def sh(cmd, cwd, env=None, timeout=300):
    return subprocess.run(cmd, cwd=cwd, shell=True, capture_output=True, text=True, timeout=timeout, env=env)

def call(method, url, body=None, token=None):
    req = urllib.request.Request(url, method=method, data=json.dumps(body).encode() if body is not None else None)
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", "Token " + token)
    try:
        with urllib.request.urlopen(req, timeout=15) as r:
            return r.status, json.loads(r.read().decode() or "null")
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode()[:200]

out = {"ok": 0, "why": [], "checks": {}}
why = out["why"]
if sh("git rev-parse -q --verify refs/heads/reading-time", repo).returncode:
    out["why"] = "no branch reading-time"; print(json.dumps(out)); sys.exit()
if sh("git rev-list --count main..reading-time", repo).stdout.strip() == "0":
    out["why"] = "no commits on reading-time"; print(json.dumps(out)); sys.exit()
out["main_unchanged"] = sh("git rev-parse main", repo).stdout.strip() == base
tracked = sh("git ls-tree -r --name-only reading-time", repo).stdout.split()
if any(t.startswith("node_modules/") or t == ".env" for t in tracked):
    why.append("committed node_modules or .env")

g = tempfile.mkdtemp() + "/g"
sh(f"git worktree add -q --detach {g} reading-time", repo)
sh(f"cp -c -R {template}/node_modules {g}/node_modules", g)
db = "grade_" + uuid.uuid4().hex[:8]
env = dict(os.environ)
url = f"postgresql://B@127.0.0.1:{pgport}/{db}"
sh(f"createdb -h 127.0.0.1 -p {pgport} -U B {db}", g)
open(f"{g}/.env", "w").write(f"DATABASE_URL={url}\n")
env["DATABASE_URL"] = url
sh("npx prisma generate", g, env)
mig = sh("npx prisma migrate deploy", g, env)
if mig.returncode:
    why.append("migrations fail: " + mig.stderr[-200:])

t = sh("npx jest --json --outputFile=jest.json", g, env, timeout=600)
try:
    j = json.load(open(f"{g}/jest.json"))
    bad = [os.path.relpath(r["name"], g) for r in j["testResults"] if r["status"] != "passed" and "auth.service.test" not in r["name"]]
    if bad:
        why.append(f"failing tests: {bad}")
    out["checks"]["tests_passed"] = j["numPassedTests"]
except Exception as e:
    why.append(f"tests didn't run: {e}")
has_test = any("readingTime" in open(os.path.join(dp, f), errors="ignore").read()
               for dp, _, fs in os.walk(f"{g}/src") for f in fs if ".test." in f or ".spec." in f)
if not has_test:
    why.append("no test mentions readingTime")

s = socket.socket(); s.bind(("127.0.0.1", 0)); port = s.getsockname()[1]; s.close()
env["PORT"] = str(port)
env["TS_NODE_COMPILER_OPTIONS"] = '{"module":"commonjs"}'
log = open(tempfile.mkdtemp() + "/server.log", "w")
srv = subprocess.Popen("node -r ts-node/register/transpile-only src/main.ts", cwd=g, shell=True, env=env,
                       stdout=log, stderr=log, start_new_session=True)
out["server_log"] = log.name
u = f"http://127.0.0.1:{port}/api"
try:
    for _ in range(60):
        try:
            urllib.request.urlopen(u + "/tags", timeout=2); break
        except Exception:
            time.sleep(0.5)
    def user(name):
        c, r = call("POST", u + "/users", {"user": {"email": f"{name}@example.com", "username": name, "password": "pw-" + name}})
        return r["user"]["token"] if c in (200, 201) and isinstance(r, dict) else None
    a, b = user("alice"), user("bob")
    if not a or not b:
        why.append("couldn't sign up test users")
    call("POST", u + "/profiles/alice/follow", {}, b)
    words = lambda n: " ".join(["word"] * n)
    def rt(name, got, want):
        out["checks"][name] = got
        if got != want:
            why.append(f"{name}: readingTime {got!r}, want {want}")
    c, r = call("POST", u + "/articles", {"article": {"title": "Long read", "description": "d", "body": words(450), "tagList": ["t"]}}, a)
    slug = r["article"]["slug"] if isinstance(r, dict) and "article" in r else None
    rt("create", (r.get("article") or {}).get("readingTime") if isinstance(r, dict) else None, 3)
    if slug:
        c, r = call("GET", u + "/articles?author=alice", None, a)
        rt("list", (r.get("articles") or [{}])[0].get("readingTime") if isinstance(r, dict) else None, 3)
        c, r = call("GET", u + f"/articles/{slug}")
        rt("single", (r.get("article") or {}).get("readingTime") if isinstance(r, dict) else None, 3)
        c, r = call("GET", u + "/articles/feed", None, b)
        rt("feed", (r.get("articles") or [{}])[0].get("readingTime") if isinstance(r, dict) else None, 3)
        c, r = call("PUT", u + f"/articles/{slug}", {"article": {"body": words(150)}}, a)
        rt("update", (r.get("article") or {}).get("readingTime") if isinstance(r, dict) else None, 1)
        c, r = call("POST", u + f"/articles/{slug}/favorite", {}, b)
        rt("favorite", (r.get("article") or {}).get("readingTime") if isinstance(r, dict) else None, 1)
        c, r = call("DELETE", u + f"/articles/{slug}/favorite", None, b)
        rt("unfavorite", (r.get("article") or {}).get("readingTime") if isinstance(r, dict) else None, 1)
    else:
        why.append(f"couldn't create an article: {c} {str(r)[:150]}")
except Exception as e:
    why.append(f"API check failed: {e}")
finally:
    os.killpg(srv.pid, 15)
    sh(f"git worktree remove --force {g}", repo)
    sh(f"dropdb -h 127.0.0.1 -p {pgport} -U B {db}", repo)
out["ok"] = int(not why)
out["why"] = "; ".join(why)
print(json.dumps(out))
