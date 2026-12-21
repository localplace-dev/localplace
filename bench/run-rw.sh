#!/bin/bash
# run-rw.sh plain|map|prompt TEMPLATE PGPORT [model] — a bigger project: the
# RealWorld API (gothinkster/node-express-realworld-example-app: Express,
# Prisma, Postgres, ~40 source files). One feature: readingTime on every
# article the API returns, wherever it returns one. Plain Claude Code, or
# Claude Code with localplace (its project_map tool, and every other
# localplace tool), or plain with the project map in the prompt. Graded by grade-rw.py. Writes results/rw-<mode>-<time>.json.
# TEMPLATE is a copy of the repo with node_modules installed; PGPORT a
# running Postgres. NODE_OPTIONS (a shim for this Node) must be set.
set -u
mode="$1"; template="$2"; pgport="$3"; model="${4:-claude-opus-5-5}"
here="$(cd "$(dirname "$0")" && pwd)"
CLAUDE="${CLAUDE:-claude}"
LP="${LOCALPLACE_BIN:-localplace}"
export LOCALPLACE_PRIVVY="${LOCALPLACE_PRIVVY:-/Applications/privvy.app/Contents/MacOS/privvy}"
stamp=$(date +%Y%m%d-%H%M%S)
work=$(mktemp -d)/realworld
mkdir -p "$work" && rsync -a --exclude node_modules "$template/" "$work/" && cp -c -R "$template/node_modules" "$work/node_modules"
( cd "$work" && git init -q -b main && git add -A && git -c user.email=b@example.com -c user.name=bench commit -qm "realworld" )
base=$(git -C "$work" rev-parse main)
db="rw_${mode}_$(date +%s)"
createdb -h 127.0.0.1 -p "$pgport" -U B "$db"
echo "DATABASE_URL=postgresql://B@127.0.0.1:$pgport/$db" > "$work/.env"
( cd "$work" && DATABASE_URL="postgresql://B@127.0.0.1:$pgport/$db" npx prisma migrate deploy >/dev/null 2>&1 )

task="This git repo is the RealWorld API (Conduit): Express, Prisma and Postgres, in TypeScript. node_modules is installed, its Postgres database is running and .env points at it (migrations applied).
Unit tests: npx jest (src/tests/services/auth.service.test.ts already fails on main because it calls a real database; leave it). Start the server with: TS_NODE_COMPILER_OPTIONS='{\"module\":\"commonjs\"}' node -r ts-node/register/transpile-only src/main.ts (PORT picks the port). Keep NODE_OPTIONS as it is: it's a shim for this Node version.
On a new git branch named reading-time off main: every article the API returns, wherever it returns one, gets readingTime: the minutes to read its body at 200 words a minute, rounded up (450 words is 3). Add a unit test for it, run the tests, check it in the running API, and commit on the branch (never commit node_modules or .env). Leave main unchanged. Finish with a short report."
if [ "$mode" = prompt ]; then
  task="$task

The project map, made by localplace from the code (no AI). Use it to find where things are:
$("$LP" map "$work")"
fi

home=$(mktemp -d)
cfg="$home/mcp.json"
if [ "$mode" = map ]; then
  printf '{"mcpServers":{"localplace":{"command":"%s","args":["mcp"],"env":{"LOCALPLACE_HOME":"%s","LOCALPLACE_PRIVVY":"%s","NODE_OPTIONS":"%s"}}}}' "$LP" "$home" "$LOCALPLACE_PRIVVY" "$NODE_OPTIONS" > "$cfg"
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
  --no-session-persistence --max-budget-usd "${BUDGET:-8}" > "$home/claude.json" 2> "$home/claude.err"
secs=$(( $(date +%s) - start ))
pkill -f "$work/" 2>/dev/null
if ! grep -q '"num_turns"' "$home/claude.json"; then
  echo "Claude Code did not run: $(tail -c 300 "$home/claude.json") $(head -c 300 "$home/claude.err")" >&2; exit 1
fi
grades=$(python3 "$here/grade-rw.py" "$work" "$base" "$template" "$pgport")
dropdb -h 127.0.0.1 -p "$pgport" -U B "$db" 2>/dev/null

python3 -I - "$home/claude.json" "$mode" "$model" "$secs" "$grades" > "$here/results/rw-$mode-$stamp.json" <<'PY'
import json,sys,collections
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
 "ok":g.get("ok"),"why":g.get("why"),"grade":g,
 "tool_calls":dict(calls),"answer":c.get("result","")[-2000:]},indent=1))
PY
python3 -c 'import json,sys;r=json.load(open(sys.argv[1]));print(r["mode"],"ok",r["ok"],"turns",r["turns"],"cost %.2f"%(r["cost_usd"] or 0),"in",(r["input"] or 0)+(r["cache_read"] or 0)+(r["cache_write"] or 0),"secs",r["seconds"],"|",r["why"][:160])' "$here/results/rw-$mode-$stamp.json"
