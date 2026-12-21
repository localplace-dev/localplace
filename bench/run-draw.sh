#!/bin/bash
# run-draw.sh plain|set [model] — does the drawing set save an agent work?
# One Shopline feature (orders: a route, a page, a test) by one agent, plain
# Claude Code both ways. "set" adds the project's drawing set, made by
# `localplace drawings` from the code (no AI), to the prompt. Graded by
# grade-app.py (orders only). Writes results/draw-<mode>-<time>.json.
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
On a new git branch named orders off main: GET /api/orders returns past orders, newest first, each with id, placed_at, items (name, qty, price_cents) and total_cents; a new page /orders.html lists them with totals formatted like \$35.99, linked from the header.
Add tests in tests/ for the new API behavior and run npm test; run the app and check the pages at phone size (390x844) in a rendered page (no layout that doesn't fit, console errors or failed loads); fix anything you find; commit on the branch (never commit node_modules, data or .env). Leave main unchanged. Finish with a short report."
if [ "$mode" = set ]; then
  task="$task

The project's drawing set, made by localplace from the code (no AI). Use it to find where things are:
$("$LP" drawings "$work")"
fi

home=$(mktemp -d)
cfg="$home/mcp.json"
echo '{"mcpServers":{}}' > "$cfg"
tools="Read Edit Write Glob Grep Bash"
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


python3 -I - "$home/claude.json" "$mode" "$model" "$secs" "$grades" "$home/savings" > "$here/results/draw-$mode-$stamp.json" <<'PY'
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
 "orders_ok":g["orders"]["ok"],"why":g["orders"]["why"],"grade":g,
 "tool_calls":dict(calls),"answer":c.get("result","")[-2000:],
 "localplace_savings":[json.load(open(f)) for f in sorted(glob.glob(sys.argv[6]+"/*.json"))]},indent=1))
PY
python3 -c 'import json,sys;r=json.load(open(sys.argv[1]));print(r["mode"],"turns",r["turns"],"cost",r["cost_usd"],"in",(r["input"] or 0)+(r["cache_read"] or 0)+(r["cache_write"] or 0),"out",r["output"],"orders_ok",r["orders_ok"],r["why"],"secs",r["seconds"],"calls",r["tool_calls"])' "$here/results/draw-$mode-$stamp.json"
