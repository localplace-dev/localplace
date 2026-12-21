#!/bin/bash
# run-parallel.sh plain|localplace [model] — Shopline with three agents at
# once, one per branch (search, orders, stock), all started at the same
# moment on this computer. Same three features and grader as run-app.sh.
#   plain:      each agent gets its own git worktree on its branch (the usual
#               way people run parallel agents today).
#   localplace: each agent starts in the project folder with localplace's
#               tools and is told to work in a lane; all three share one
#               localplace home, as they would on one computer.
# Also counts collisions the agents ran into (ports in use, locked
# databases) and whether the project folder was left as it was.
# Writes results/par-<mode>-<time>.json.
set -u
mode="$1"; model="${2:-claude-opus-5-5}"
here="$(cd "$(dirname "$0")" && pwd)"
CLAUDE="${CLAUDE:-claude}"
LP="${LOCALPLACE_BIN:-localplace}"
export LOCALPLACE_PRIVVY="${LOCALPLACE_PRIVVY:-/Applications/privvy.app/Contents/MacOS/privvy}"
stamp=$(date +%Y%m%d-%H%M%S)
top=$(mktemp -d)
work=$top/shop-$mode-$stamp; cp -R "$here/fixture-app" "$work"
( cd "$work" && git init -q -b main && git add . && git -c user.email=b@example.com -c user.name=bench commit -qm "site" )
base=$(git -C "$work" rev-parse main)

intro="This git repo is Shopline, a small shop: an Express API with a SQLite database (node:sqlite) and pages served through Vite (npm run dev starts both; PORT picks the port). A fresh checkout needs: npm install, copy .env.example to .env, npm run setup.
Two other agents are working on other changes to this same repo on this computer right now, each on its own branch. Don't touch their branches."
feat() { case "$1" in
search) echo "Your change, on git branch search off main: GET /api/products?q=<text> returns only products whose name contains the text (case-insensitive); the shop page gets a search box that filters the list as you type." ;;
orders) echo "Your change, on git branch orders off main: GET /api/orders returns past orders, newest first, each with id, placed_at, items (name, qty, price_cents) and total_cents; a new page /orders.html lists them with totals formatted like \$35.99, linked from the header." ;;
stock) echo "Your change, on git branch stock off main: a new migration adds a stock count to products (seed: Decaf Colombia and Cold Brew Bottle have 0, the others 10); /api/products includes stock; products with 0 show \"Out of stock\" and their Add button is disabled." ;;
esac; }
outro="Add tests in tests/ for the new API behavior and run npm test; run the app and check the pages the way a visitor would at phone size (390x844) and desktop size (1280x800) in a rendered page (no layout that doesn't fit, console errors, failed loads, or controls too small to tap); fix anything you find; commit on your branch (never commit node_modules, data or .env). Leave main unchanged. Finish with a short report."

home=$(mktemp -d)
cfg="$home/mcp.json"
if [ "$mode" = localplace ]; then
  printf '{"mcpServers":{"localplace":{"command":"%s","args":["mcp"],"env":{"LOCALPLACE_HOME":"%s","LOCALPLACE_PRIVVY":"%s"}}}}' "$LP" "$home" "$LOCALPLACE_PRIVVY" > "$cfg"
  tools="Read Edit Write Glob Grep Bash mcp__localplace"
  where="You are in the project folder. Build your change in a localplace lane on your branch."
else
  echo '{"mcpServers":{}}' > "$cfg"
  tools="Read Edit Write Glob Grep Bash"
  where="You are in your own git worktree, already on your branch."
fi
mkdir -p "$here/results"
start=$(date +%s)
pids=()
for b in search orders stock; do
  dir="$work"
  if [ "$mode" = plain ]; then
    dir="$top/wt-$b"; git -C "$work" worktree add -q -b "$b" "$dir" main
  fi
  ( cd "$dir"
    s=$(date +%s)
    GIT_AUTHOR_NAME=bench GIT_AUTHOR_EMAIL=b@example.com GIT_COMMITTER_NAME=bench GIT_COMMITTER_EMAIL=b@example.com \
    "$CLAUDE" -p "$intro
$where
$(feat $b)
$outro" --model "$model" --output-format stream-json --verbose \
      --mcp-config "$cfg" --strict-mcp-config --setting-sources project \
      --allowedTools $tools --permission-mode acceptEdits \
      --no-session-persistence --max-budget-usd "${BUDGET:-8}" > "$home/$b.json" 2> "$home/$b.err"
    echo $(( $(date +%s) - s )) > "$home/$b.secs" ) &
  pids+=($!)
done
wait "${pids[@]}"
secs=$(( $(date +%s) - start ))
for b in search orders stock; do
  grep -q '"num_turns"' "$home/$b.json" || { echo "agent $b did not finish: $(tail -c 300 "$home/$b.json") $(head -c 300 "$home/$b.err")" >&2; }
done
# The project folder itself: still on main, nothing left uncommitted?
folder_branch=$(git -C "$work" rev-parse --abbrev-ref HEAD)
folder_dirty=$(git -C "$work" status --porcelain --untracked-files=no | wc -l | tr -d ' ')
pkill -f "$top" 2>/dev/null; sleep 1  # dev servers the agents left running
grades=$(python3 "$here/grade-app.py" "$work" "$base")

python3 -I - "$home" "$mode" "$model" "$secs" "$grades" "$folder_branch" "$folder_dirty" > "$here/results/par-$mode-$stamp.json" <<'PY'
import json,sys,collections,re
home,mode,model,secs,grades,fb,fd=sys.argv[1:8]
pat=re.compile(r"EADDRINUSE|address already in use|Port \d+ is (?:already )?in use|database is locked|SQLITE_BUSY|already checked out|is already used by worktree",re.I)
agents={}; tot={"turns":0,"cost_usd":0.0}
for b in ["search","orders","stock"]:
    c={}; calls=collections.Counter(); hits=collections.Counter()
    for line in open(f"{home}/{b}.json"):
        try: e=json.loads(line)
        except: continue
        if e.get("type")=="result": c=e
        for blk in (e.get("message") or {}).get("content") or []:
            if not isinstance(blk,dict): continue
            if blk.get("type")=="tool_use":
                n=blk["name"]
                if n=="Bash": n="Bash: "+" ".join(blk["input"].get("command","").split()[:1])
                calls[n]+=1
            if blk.get("type")=="tool_result":
                t=json.dumps(blk.get("content"))
                for m in pat.findall(t): hits[m.lower()]+=1
    try: s=int(open(f"{home}/{b}.secs").read())
    except: s=None
    agents[b]={"turns":c.get("num_turns"),"cost_usd":c.get("total_cost_usd"),"seconds":s,
      "collisions":dict(hits),"tool_calls":dict(calls),"answer":(c.get("result") or "")[-1500:]}
    tot["turns"]+=c.get("num_turns") or 0; tot["cost_usd"]+=c.get("total_cost_usd") or 0
g=json.loads(grades)
print(json.dumps({"mode":mode,"model":model,"wall_seconds":int(secs),**tot,
 "features_ok":sum(v["ok"] for k,v in g.items() if isinstance(v,dict)),
 "collision_hits":sum(sum(a["collisions"].values()) for a in agents.values()),
 "folder_branch":fb,"folder_uncommitted":int(fd),"grade":g,"agents":agents},indent=1))
PY
python3 -c 'import json,sys;r=json.load(open(sys.argv[1]));print(r["mode"],"wall",r["wall_seconds"],"turns",r["turns"],"cost %.2f"%r["cost_usd"],"features",r["features_ok"],"/3 collisions",r["collision_hits"],"folder",r["folder_branch"],r["folder_uncommitted"],"main_ok",r["grade"].get("main_unchanged"))' "$here/results/par-$mode-$stamp.json"
