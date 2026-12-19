#!/bin/bash
# run-app.sh plain|localplace [model] — the real-app benchmark: Shopline, an
# Express + SQLite + Vite shop (npm install, .env, database setup, dev
# server). Three features, each on its own branch, each touching the
# database, the API and a page, each tested, checked in a rendered page and
# committed. Graded by grade-app.py. Writes results/app-<mode>-<time>.json.
set -u
mode="$1"; model="${2:-claude-opus-5-5}"
here="$(cd "$(dirname "$0")" && pwd)"
CLAUDE="${CLAUDE:-claude}"
LP="${LOCALPLACE_BIN:-localplace}"
export LOCALPLACE_PRIVVY="${LOCALPLACE_PRIVVY:-/Applications/privvy.app/Contents/MacOS/privvy}"
stamp=$(date +%Y%m%d-%H%M%S)
work=$(mktemp -d)/shop-$mode-$stamp; cp -R "$here/fixture-app" "$work"
( cd "$work" && git init -q -b main && git add . && git -c user.email=b@example.com -c user.name=bench commit -qm "site" )
base=$(git -C "$work" rev-parse main)

task="This git repo is Shopline, a small shop: an Express API with a SQLite database (node:sqlite) and pages served through Vite (npm run dev starts both; PORT picks the port). A fresh checkout needs: npm install, copy .env.example to .env, npm run setup.
Build three independent changes, each on its own git branch off main, so they can be reviewed separately:
1. Branch search: GET /api/products?q=<text> returns only products whose name contains the text (case-insensitive); the shop page gets a search box that filters the list as you type.
2. Branch orders: GET /api/orders returns past orders, newest first, each with id, placed_at, items (name, qty, price_cents) and total_cents; a new page /orders.html lists them with totals formatted like \$35.99, linked from the header.
3. Branch stock: a new migration adds a stock count to products (seed: Decaf Colombia and Cold Brew Bottle have 0, the others 10); /api/products includes stock; products with 0 show \"Out of stock\" and their Add button is disabled.
For each branch: add tests in tests/ for the new API behavior and run npm test; run the app and check the pages the way a visitor would at phone size (390x844) and desktop size (1280x800) in a rendered page (no layout that doesn't fit, console errors, failed loads, or controls too small to tap); fix anything you find; commit on that branch (never commit node_modules, data or .env).
Leave main unchanged. Finish with a short report per branch."

home=$(mktemp -d)
cfg="$home/mcp.json"
if [ "$mode" = localplace ]; then
  printf '{"mcpServers":{"localplace":{"command":"%s","args":["mcp"],"env":{"LOCALPLACE_HOME":"%s","LOCALPLACE_PRIVVY":"%s"}}}}' "$LP" "$home" "$LOCALPLACE_PRIVVY" > "$cfg"
  tools="Read Edit Write Glob Grep Bash mcp__localplace"
else
  echo '{"mcpServers":{}}' > "$cfg"
  tools="Read Edit Write Glob Grep Bash"
fi
mkdir -p "$here/results"
cd "$work"
start=$(date +%s)
GIT_AUTHOR_NAME=bench GIT_AUTHOR_EMAIL=b@example.com GIT_COMMITTER_NAME=bench GIT_COMMITTER_EMAIL=b@example.com \
"$CLAUDE" -p "$task" --model "$model" --output-format stream-json --verbose \
  --mcp-config "$cfg" --strict-mcp-config --setting-sources project \
  --allowedTools $tools --permission-mode acceptEdits \
  --no-session-persistence --max-budget-usd "${BUDGET:-15}" > "$home/claude.json" 2> "$home/claude.err"
secs=$(( $(date +%s) - start ))
if ! grep -q '"num_turns"' "$home/claude.json"; then
  echo "Claude Code did not run: $(tail -c 300 "$home/claude.json") $(head -c 300 "$home/claude.err")" >&2; exit 1
fi

grades=$(python3 "$here/grade-app.py" "$work" "$base")


python3 -I - "$home/claude.json" "$mode" "$model" "$secs" "$grades" "$home/savings" > "$here/results/app-$mode-$stamp.json" <<'PY'
import json,sys,collections,glob
c={}; calls=collections.Counter()
for line in open(sys.argv[1]):
    try: e=json.loads(line)
    except: continue
    if e.get("type")=="result": c=e
    if e.get("type")=="assistant":
        for b in e.get("message",{}).get("content",[]):
            if b.get("type")=="tool_use":
                n=b["name"]
                if n=="Bash": n="Bash: "+" ".join(b["input"].get("command","").split()[:1])
                calls[n]+=1
u=c.get("usage",{})
g=json.loads(sys.argv[5])
print(json.dumps({"mode":sys.argv[2],"model":sys.argv[3],"seconds":int(sys.argv[4]),
 "turns":c.get("num_turns"),"cost_usd":c.get("total_cost_usd"),
 "input":u.get("input_tokens"),"cache_read":u.get("cache_read_input_tokens"),
 "cache_write":u.get("cache_creation_input_tokens"),"output":u.get("output_tokens"),
 "features_ok":sum(v["ok"] for k,v in g.items() if isinstance(v,dict)),"grade":g,
 "tool_calls":dict(calls),"answer":c.get("result","")[-2000:],
 "localplace_savings":[json.load(open(f)) for f in sorted(glob.glob(sys.argv[6]+"/*.json"))]},indent=1))
PY
python3 -c 'import json,sys;r=json.load(open(sys.argv[1]));print(r["mode"],"turns",r["turns"],"cost",r["cost_usd"],"cache_read",r["cache_read"],"features",r["features_ok"],"/3 main_ok",r["grade"]["main_unchanged"],"secs",r["seconds"])' "$here/results/app-$mode-$stamp.json"
