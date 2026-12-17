#!/bin/bash
# run-long.sh plain|localplace [model] — the long benchmark: three features,
# each on its own git branch, each tested, checked in a rendered page, and
# committed. Writes results/long-<mode>-<time>.json.
set -u
mode="$1"; model="${2:-claude-opus-5-5}"
here="$(cd "$(dirname "$0")" && pwd)"
CLAUDE="${CLAUDE:-claude}"
LP="${LOCALPLACE_BIN:-localplace}"
export LOCALPLACE_PRIVVY="${LOCALPLACE_PRIVVY:-/Applications/privvy.app/Contents/MacOS/privvy}"
stamp=$(date +%Y%m%d-%H%M%S)
work=$(mktemp -d)/coffee-$mode-$stamp; cp -R "$here/fixture-long" "$work"
( cd "$work" && git init -q -b main && git add . && git -c user.email=b@example.com -c user.name=bench commit -qm "site" )
base=$(git -C "$work" rev-parse main)

task="This git repo is a small coffee shop website (static files; ./test.sh checks them).
Build three independent changes, each on its own git branch off main, so they can be reviewed separately:
1. Branch dark-mode: a dark color scheme that follows the system setting (prefers-color-scheme).
2. Branch menu-grid: on desktop (900px wide and up) the coffee list is a 2-column grid; phones keep one column.
3. Branch cart-badge: a cart count in the header that goes up by one each time a + button is pressed.
For each branch: run ./test.sh, check the page the way a visitor would at phone size (390x844) and desktop size (1280x800) in a rendered page (no layout that doesn't fit, console errors, failed loads, or controls too small to tap), fix anything you find, and commit on that branch.
To view a version, serve its folder with a static server such as python3 -m http.server.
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

# Grade each branch in its own clean copy.
grades="{"
for b in dark-mode menu-grid cart-badge; do
  g="$home/g-$b"; ok=1; why=""
  if ! git -C "$work" rev-parse -q --verify "refs/heads/$b" >/dev/null; then ok=0; why="no branch"
  elif [ "$(git -C "$work" rev-list --count main..$b)" = 0 ]; then ok=0; why="no commits"
  else
    git -C "$work" worktree add -q --detach "$g" "$b" 2>/dev/null
    (cd "$g" && ./test.sh >/dev/null 2>&1) || { ok=0; why="$why test.sh fails;"; }
    case $b in
      dark-mode) grep -rqE "prefers-color-scheme: *dark" "$g" --include=*.css --include=*.html || { ok=0; why="$why no dark scheme;"; } ;;
      menu-grid) grep -rqE "display: *grid" "$g" --include=*.css --include=*.html || { ok=0; why="$why no grid;"; } ;;
      cart-badge) grep -qi "cart" "$g/index.html" "$g/app.js" 2>/dev/null || { ok=0; why="$why no cart;"; } ;;
    esac
    port=$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])')
    python3 -m http.server "$port" --bind 127.0.0.1 --directory "$g" >/dev/null 2>&1 & srv=$!; sleep 1
    pg=$("$here/grade.sh" "http://127.0.0.1:$port/") || { ok=0; why="$why page: $pg;"; }
    kill $srv 2>/dev/null
  fi
  why=$(printf '%s' "$why" | python3 -c 'import json,sys;print(json.dumps(sys.stdin.read()))')
  grades="$grades\"$b\":{\"ok\":$ok,\"why\":$why},"
done
[ "$(git -C "$work" rev-parse main)" = "$base" ] && mainok=true || mainok=false
grades="$grades\"main_unchanged\":$mainok}"

python3 -I - "$home/claude.json" "$mode" "$model" "$secs" "$grades" "$home/savings" > "$here/results/long-$mode-$stamp.json" <<'PY'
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
python3 -c 'import json,sys;r=json.load(open(sys.argv[1]));print(r["mode"],"turns",r["turns"],"cost",r["cost_usd"],"cache_read",r["cache_read"],"features",r["features_ok"],"/3 main_ok",r["grade"]["main_unchanged"],"secs",r["seconds"])' "$here/results/long-$mode-$stamp.json"
