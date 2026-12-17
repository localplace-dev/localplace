#!/bin/sh
# Checks the site's files: HTML tags balance, every local file it links exists,
# and app.js parses.
python3 - <<'PY' || exit 1
import html.parser, os, re, sys
src = open("index.html").read()
class P(html.parser.HTMLParser):
    void = {"meta","link","img","br","hr","input","source"}
    def __init__(s): super().__init__(); s.stack=[]; s.refs=[]
    def handle_starttag(s, t, a):
        a = dict(a)
        for k in ("src","href"):
            v = a.get(k) or ""
            if v and not re.match(r"^(#|https?:|mailto:|data:)", v): s.refs.append(v)
        if t not in s.void: s.stack.append(t)
    def handle_endtag(s, t):
        if not s.stack or s.stack[-1] != t: sys.exit(f"unbalanced </{t}>")
        s.stack.pop()
p = P(); p.feed(src)
if p.stack: sys.exit(f"unclosed: {p.stack}")
missing = [r for r in p.refs if not os.path.exists(r.split("?")[0])]
if missing: sys.exit(f"missing files: {missing}")
print("html ok")
PY
node --check app.js && echo "js ok"
