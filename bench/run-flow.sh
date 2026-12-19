#!/bin/bash
# run-flow.sh plain|localplace [model] — the flow benchmark: a bug report
# that only shows up by going through a checkout. Copies fixture-flow,
# serves it, gives Claude Code the report, then grades by placing the order
# in privvy (grade-flow.sh). Writes results/flow-<mode>-<time>.json.
set -u
mode="$1"; model="${2:-claude-sonnet-5-5}"
here="$(cd "$(dirname "$0")" && pwd)"
CLAUDE="${CLAUDE:-claude}"
LP="${LOCALPLACE_BIN:-localplace}"
export LOCALPLACE_PRIVVY="${LOCALPLACE_PRIVVY:-/Applications/privvy.app/Contents/MacOS/privvy}"
stamp=$(date +%Y%m%d-%H%M%S)
work=$(mktemp -d)/site; cp -R "$here/fixture-flow" "$work"
port=$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])')
python3 -m http.server "$port" --bind 127.0.0.1 --directory "$work" >/dev/null 2>&1 &
srv=$!; trap 'kill $srv 2>/dev/null' EXIT; sleep 1

task="The shop website in this folder is being served at http://localhost:$port/ (a static server; edit the files and reload).
A customer wrote in: \"I couldn't finish my order on my phone. My email is sam+shop@example.com and I wanted Express shipping.\"
Reproduce it the way they would, in a rendered page at phone size (390x844), find what's wrong, fix it in the files, then go through the whole checkout again in a rendered page to confirm the order goes through with the right total. Finish with a short list of what you fixed."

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
"$CLAUDE" -p "$task" --model "$model" --output-format stream-json --verbose \
  --mcp-config "$cfg" --strict-mcp-config --setting-sources project \
  --allowedTools $tools --permission-mode acceptEdits \
  --no-session-persistence --max-budget-usd "${BUDGET:-4}" > "$home/claude.json" 2> "$home/claude.err"
secs=$(( $(date +%s) - start ))
if ! grep -q '"num_turns"' "$home/claude.json" || tail -1 "$home/claude.json" | grep -q '"is_error":true'; then
  echo "Claude Code did not run: $(head -c 300 "$home/claude.json") $(head -c 300 "$home/claude.err")" >&2
  exit 1
fi
grade=$("$here/grade-flow.sh" "http://127.0.0.1:$port/")
python3 -I - "$home/claude.json" "$mode" "$model" "$secs" "$grade" "$home/savings" > "$here/results/flow-$mode-$stamp.json" <<'PY'
import json,sys,os
import collections,glob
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
sav=[json.load(open(f)) for f in sorted(glob.glob(sys.argv[6]+"/*.json"))]
print(json.dumps({"mode":sys.argv[2],"model":sys.argv[3],"seconds":int(sys.argv[4]),
 "turns":c.get("num_turns"),"cost_usd":c.get("total_cost_usd"),
 "input":u.get("input_tokens"),"cache_read":u.get("cache_read_input_tokens"),
 "cache_write":u.get("cache_creation_input_tokens"),"output":u.get("output_tokens"),
 "grade":json.loads(sys.argv[5]),"tool_calls":dict(calls),"answer":c.get("result","")[-1500:],"localplace_savings":sav},indent=1))
PY
cat "$here/results/flow-$mode-$stamp.json" | python3 -c 'import json,sys;r=json.load(sys.stdin);print(r["mode"],"turns",r["turns"],"cost",r["cost_usd"],"cache_read",r["cache_read"],"passed",r["grade"]["passed"],"secs",r["seconds"])'
