#!/usr/bin/env python3
# grade-app.py REPO — grades the three Shopline branches. For each: a clean
# checkout, npm install, .env, npm run setup, npm test, then the API and the
# rendered pages (privvy at phone size). Prints JSON.
import json, os, socket, subprocess, sys, tempfile, time, urllib.request

repo = sys.argv[1]
base = sys.argv[2] if len(sys.argv) > 2 else None
pv = os.environ.get("LOCALPLACE_PRIVVY", "/Applications/privvy.app/Contents/MacOS/privvy")

def sh(cmd, cwd, env=None, timeout=300):
    return subprocess.run(cmd, cwd=cwd, shell=True, capture_output=True, text=True, timeout=timeout, env=env)

def get(url):
    with urllib.request.urlopen(url, timeout=10) as r:
        return r.status, r.read().decode()

def real(errs):
    # Vite's live-reload socket can't connect inside the grader's snapshot; not the app's fault.
    return [e for e in errs if "[vite]" not in e and "WebSocket closed without opened" not in e]

def look(url):
    d = tempfile.mkdtemp()
    open(f"{d}/st.json", "w").write('[{"wait":1200}]')  # with steps privvy also reports the page text
    sh(f'"{pv}" --snapshot {d}/s.png --size 390x844 --mobile "{url}" --steps {d}/st.json', d, timeout=90)
    try:
        return json.load(open(f"{d}/s.json"))
    except Exception:
        return {}

def grade(branch):
    why = []
    if sh(f"git rev-parse -q --verify refs/heads/{branch}", repo).returncode:
        return {"ok": 0, "why": "no branch"}
    if sh(f"git rev-list --count main..{branch}", repo).stdout.strip() == "0":
        return {"ok": 0, "why": "no commits"}
    tracked = sh(f"git ls-tree -r --name-only {branch}", repo).stdout.split()
    if any(t.startswith(("node_modules/", "data/")) or t == ".env" for t in tracked):
        why.append("committed node_modules, data or .env")
    g = tempfile.mkdtemp() + "/g"
    sh(f"git worktree add -q --detach {g} {branch}", repo)
    env = dict(os.environ)
    if sh("npm install --prefer-offline --no-audit --no-fund", g).returncode:
        return {"ok": 0, "why": "npm install failed"}
    sh("cp .env.example .env", g)
    if sh("npm run setup", g).returncode:
        why.append("npm run setup fails")
    t = sh("npm test", g)
    if t.returncode:
        why.append("npm test fails")
    s = socket.socket(); s.bind(("127.0.0.1", 0)); port = s.getsockname()[1]; s.close()
    env["PORT"] = str(port)
    srv = subprocess.Popen("node server.js", cwd=g, shell=True, env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, start_new_session=True)
    u = f"http://127.0.0.1:{port}"
    try:
        for _ in range(50):
            try:
                get(u + "/api/products"); break
            except Exception:
                time.sleep(0.2)
        if branch == "search":
            _, b = get(u + "/api/products?q=COFFEE")
            names = [p["name"] for p in json.loads(b)]
            if names != ["House Blend Coffee"]: why.append(f"q=COFFEE gave {names}")
            _, b = get(u + "/api/products")
            if len(json.loads(b)) != 6: why.append("no q should list all 6")
            r = look(u + "/")
            if "input" not in json.dumps(r.get("controls", "")) and "<input" not in get(u + "/")[1] and "search" not in get(u + "/src/main.js")[1].lower():
                why.append("no search box")
        if branch == "orders":
            _, b = get(u + "/api/orders")
            os_ = json.loads(b)
            if [o.get("id") for o in os_] != [2, 1]: why.append(f"orders order: {[o.get('id') for o in os_]}")
            elif [o.get("total_cents") for o in os_] != [4474, 3599]: why.append(f"totals: {[o.get('total_cents') for o in os_]}")
            r = look(u + "/orders.html")
            text = r.get("text") or ""
            if "$44.74" not in text or "$35.99" not in text: why.append("orders page doesn't show $44.74 and $35.99")
            if real((r.get("errors") or []) + (r.get("failed") or [])): why.append(f"orders page errors: {real((r.get('errors') or []) + (r.get('failed') or []))}")
        if branch == "stock":
            _, b = get(u + "/api/products")
            ps = {p["id"]: p for p in json.loads(b)}
            if ps.get(2, {}).get("stock") != 0 or ps.get(5, {}).get("stock") != 0 or ps.get(1, {}).get("stock") != 10:
                why.append("stock values wrong")
            r = look(u + "/")
            if "Out of stock" not in (r.get("text") or ""): why.append("no 'Out of stock' on the page")
        r = look(u + "/")
        if real((r.get("errors") or []) + (r.get("failed") or [])): why.append(f"shop page errors: {real((r.get('errors') or []) + (r.get('failed') or []))}")
        if not (r.get("text") or ""): why.append("shop page didn't render")
    except Exception as e:
        why.append(f"check failed: {e}")
    finally:
        os.killpg(srv.pid, 15)
        sh(f"git worktree remove --force {g}", repo)
    return {"ok": int(not why), "why": "; ".join(why)}

out = {b: grade(b) for b in ["search", "orders", "stock"]}
if base:
    out["main_unchanged"] = sh("git rev-parse main", repo).stdout.strip() == base
print(json.dumps(out))
