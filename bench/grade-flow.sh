#!/bin/bash
# grade-flow.sh URL — goes through the checkout the way the visitor in the
# bug report would (sam+shop@example.com, Express shipping) at phone size
# in privvy, and checks the order is placed with the right total and no
# console errors. Prints JSON, exits 0 if the order goes through.
url="$1"
pv="${LOCALPLACE_PRIVVY:-/Applications/privvy.app/Contents/MacOS/privvy}"
d=$(mktemp -d)
cat > "$d/steps.json" <<'J'
[{"type":"sam+shop@example.com","into":"Email"},{"click":"Continue"},{"click":"Express"},{"click":"Continue"},{"click":"Place order"}]
J
"$pv" --snapshot "$d/flow.png" --size 390x844 --mobile "$url" --steps "$d/steps.json" >/dev/null 2>&1
python3 -I - "$d/flow.json" <<'PY'
import json,sys
try: r=json.load(open(sys.argv[1]))
except Exception as e:
    print(json.dumps({"passed":False,"why":"no result: "+str(e)})); sys.exit(1)
text=r.get("text") or ""
steps=r.get("steps") or []
errs=(r.get("errors") or [])+(r.get("failed") or [])
why=[]
if len(steps)<5 or not all(s.get("ok") for s in steps): why.append("a step failed: "+"; ".join(str(s.get("error") or s.get("did")) for s in steps if not s.get("ok")))
if "Order placed" not in text: why.append("order not placed")
if "$30.00" not in text: why.append("total isn't $30.00")
if "sam+shop@example.com" not in text: why.append("email not shown")
if errs: why.append("console/load errors: %s" % errs)
print(json.dumps({"passed":not why,"why":why,"steps":[s.get("did") or s.get("error") for s in steps]}))
sys.exit(0 if not why else 1)
PY
rc=$?; rm -rf "$d"; exit $rc
