#!/bin/bash
# grade.sh URL — checks a page the way a person would: phone and desktop,
# console errors, failed loads, layout problems. Prints JSON, exits 0 if clean.
url="$1"
pv="${LOCALPLACE_PRIVVY:-/Applications/privvy.app/Contents/MacOS/privvy}"
d=$(mktemp -d)
"$pv" --snapshot "$d/phone.png" --size 390x844 --mobile "$url" >/dev/null 2>&1
"$pv" --snapshot "$d/desk.png" --size 1280x800 "$url" >/dev/null 2>&1
python3 -I - "$d" <<'PY'
import json,sys,os
d=sys.argv[1]; out={}; bad=0
for n in ("phone","desk"):
    try: r=json.load(open(os.path.join(d,n+".json")))
    except Exception as e: out[n]={"error":str(e)}; bad+=1; continue
    p=(r.get("errors") or [])+(r.get("failed") or [])+(r.get("issues") or [])
    out[n]=p; bad+=len(p)
print(json.dumps({"problems":bad,"detail":out}))
sys.exit(1 if bad else 0)
PY
rc=$?; rm -rf "$d"; exit $rc
