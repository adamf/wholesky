#!/usr/bin/env python3
"""Put the hash of the script of docs/replay/index.html into the page's policy. Run from the wholesky worktree after each change of that script."""
import base64, hashlib, re
p = "docs/replay/index.html"
s = open(p, encoding="utf-8").read()
m = re.search(r"<script>(.*?)</script>", s, re.S)
h = base64.b64encode(hashlib.sha256(m.group(1).encode("utf-8")).digest()).decode()
meta = ('<meta http-equiv="Content-Security-Policy" content="default-src \'self\'; script-src \'sha256-%s\'; style-src \'unsafe-inline\'; '
        'img-src \'self\' data:; connect-src \'self\'; object-src \'none\'; base-uri \'none\'; form-action \'none\'">' % h)
if "Content-Security-Policy" in s:
    s = re.sub(r'<meta http-equiv="Content-Security-Policy"[^>]*>', meta, s, count=1)
else:
    s = s.replace('<!doctype html><meta charset="utf-8">', '<!doctype html><meta charset="utf-8">\n' + meta + '\n<meta name="referrer" content="no-referrer">', 1)
open(p, "w", encoding="utf-8").write(s)
print(h)
