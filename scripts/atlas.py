#!/usr/bin/env python3
"""Write the atlas: docs/atlas.html and docs/atlas/whole-system.svg.

Usage: scripts/atlas.py           write the page and the sheet
       scripts/atlas.py --check   fail when the page is not what the data gives
       scripts/atlas.py --lint    print the labels of plate 1 that collide
       scripts/atlas.py --only ID FILE   write a page with 1 plate to FILE

The data is docs/atlas/*.json. Each figure is inline SVG, and the page has
no script and no external file. Python 3, standard library only.
"""
import html, json, math, os, re, sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DATA = os.path.join(ROOT, "docs", "atlas")
PAGE = os.path.join(ROOT, "docs", "atlas.html")
SHEET = os.path.join(DATA, "whole-system.svg")
def beside(name):
    """A repository beside this one. A worktree is some levels under it."""
    d = ROOT
    while True:
        up = os.path.dirname(d)
        if up == d:
            return os.path.join(os.path.dirname(ROOT), name)
        if os.path.isdir(os.path.join(up, name, "pkg")):
            return os.path.join(up, name)
        d = up


JETWAY = os.environ.get("JETWAY") or beside("jetway")
BLOB = "https://github.com/adamf/wholesky/blob/main/"
JBLOB = "https://github.com/adamf/jetway/blob/main/"

LIGHT = {"paper": "#fffff8", "ink": "#111111", "g1": "#55554f", "g2": "#8b8b82", "g3": "#d2d2c6", "acc": "#a00000"}
DARK = {"paper": "#151515", "ink": "#dddddd", "g1": "#a5a59d", "g2": "#77776f", "g3": "#3b3b37", "acc": "#f0705a"}
SERIF = '"ET Book","Iowan Old Style","Palatino Linotype",Palatino,"Book Antiqua",Georgia,serif'

REFS = []  # each link of the page to a document, as path#anchor


def load(name):
    with open(os.path.join(DATA, name + ".json"), encoding="utf-8") as fh:
        return json.load(fh)


def esc(s):
    return html.escape(str(s), quote=True)


def num(x):
    s = "%.1f" % x
    return s[:-2] if s.endswith(".0") else s


CODE = re.compile(r"\b([A-Z][A-Z0-9]{1,}(?:-[A-Z0-9]+)?)\b")


def caps(s, tag="span"):
    """Escape s and set each code of 2 capitals or more in small capitals."""
    return CODE.sub(lambda m: '<%s class="sc">%s</%s>' % (tag, m.group(1), tag), esc(s))


def href(ref):
    """The address of a document of this repository or of jetway."""
    REFS.append(ref)
    if ref.startswith("jetway:"):
        return JBLOB + ref[len("jetway:"):]
    return BLOB + ref


def prose(s):
    """A paragraph of the data: [words](path#anchor) is a link, `x` is code."""
    out, pos = [], 0
    for m in re.finditer(r"\[([^\]]+)\]\(([^)]+)\)|`([^`]+)`", s):
        out.append(caps(s[pos:m.start()]))
        if m.group(3) is not None:
            out.append("<code>%s</code>" % esc(m.group(3)))
        else:
            target = m.group(2)
            url = target if target.startswith("http") or target.startswith("#") or target.endswith(".html") or target.endswith(".svg") else href(target)
            out.append('<a href="%s">%s</a>' % (esc(url), caps(m.group(1))))
        pos = m.end()
    out.append(caps(s[pos:]))
    return "".join(out)


def tw(s, size, sc=False):
    """An estimate of the width of s in the serif, in px."""
    w = 0.0
    for ch in s:
        if ch in "iltfjI.,;:'|! ":
            w += 0.29
        elif ch in "mwMW":
            w += 0.82
        elif ch.isupper():
            w += 0.60 if sc else 0.70
        elif ch.isdigit():
            w += 0.50
        else:
            w += 0.47
    return w * size


SVG_CSS = """
text{font-family:%(font)s;fill:%(ink)s;font-size:12px}
.ts{font-size:10.4px}.tb{font-size:13px}.tt{font-size:17px}
.tg{fill:%(g1)s}.tg2{fill:%(g2)s}.ta{fill:%(acc)s}.ti{font-style:italic}.fb{font-weight:700}.tx{font-size:9.4px}
.sc{font-variant-caps:all-small-caps;letter-spacing:.06em;font-size:1.06em}
.num{font-variant-numeric:tabular-nums lining-nums}
.halo{paint-order:stroke;stroke:%(paper)s;stroke-width:3.4px;stroke-linejoin:round}
.l{stroke:%(ink)s;stroke-width:.8;fill:none}
.lb{stroke:%(ink)s;stroke-width:1.3;fill:none}
.lg{stroke:%(g2)s;stroke-width:.8;fill:none}
.lh{stroke:%(g3)s;stroke-width:.6;fill:none}
.la{stroke:%(acc)s;stroke-width:1;fill:none}
.lA{stroke:%(acc)s;stroke-width:2.6;fill:none}
.dash{stroke-dasharray:3 2.4}
.hit{stroke:transparent;stroke-width:9;fill:none}
.d{fill:%(ink)s}.dg{fill:%(g2)s}.dh{fill:%(g3)s}.da{fill:%(acc)s}.dp{fill:%(paper)s}
.band{fill:%(g3)s}.band2{fill:%(g2)s}
"""


class Fig:
    """An SVG figure. The classes take their colours from the page."""

    def __init__(self, w, h, label, minw=None):
        self.w, self.h, self.label, self.minw = w, h, label, minw
        self.out = []

    def add(self, s):
        self.out.append(s)

    def line(self, x1, y1, x2, y2, cls="l"):
        self.add('<line x1="%s" y1="%s" x2="%s" y2="%s" class="%s"/>' % (num(x1), num(y1), num(x2), num(y2), cls))

    def path(self, d, cls="l"):
        self.add('<path d="%s" class="%s"/>' % (d, cls))

    def dot(self, x, y, r=2.1, cls="d"):
        self.add('<circle cx="%s" cy="%s" r="%s" class="%s"/>' % (num(x), num(y), num(r), cls))

    def rect(self, x, y, w, h, cls="band"):
        self.add('<rect x="%s" y="%s" width="%s" height="%s" class="%s"/>' % (num(x), num(y), num(w), num(h), cls))

    def text(self, x, y, s, cls="", anchor=None, raw=False):
        a = ' text-anchor="%s"' % anchor if anchor else ""
        c = ' class="%s"' % cls if cls else ""
        self.add('<text x="%s" y="%s"%s%s>%s</text>' % (num(x), num(y), c, a, s if raw else caps(s, "tspan")))

    def open(self, title=None):
        self.add("<g>")
        if title:
            self.add("<title>%s</title>" % esc(title))

    def close(self):
        self.add("</g>")

    def svg(self, standalone=False):
        head = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" role="img" aria-label="%s"' % (self.w, self.h, esc(self.label))
        if standalone:
            css = SVG_CSS % dict(LIGHT, font=SERIF.replace('"', "'"))
            body = ['%s width="%d" height="%d">' % (head, self.w, self.h), "<style>%s</style>" % css,
                    '<rect width="%d" height="%d" fill="%s"/>' % (self.w, self.h, LIGHT["paper"])]
            return "\n".join(body + self.out + ["</svg>"]) + "\n"
        style = ' style="min-width:%dpx"' % self.minw if self.minw else ""
        return "\n".join([head + style + ">"] + self.out + ["</svg>"])


# ---------------------------------------------------------------- plate 1

FRAMES = [63, 56, 49, 42, 35, 30, 24, 21, 17, 14, 10, 7, 5, 3, 1, 0]
WHEN = {"out": "when the aircraft leaves the gate", "off": "at the take-off", "on": "at the landing",
        "in": "when the aircraft is at the gate", "arrival": "after the arrival",
        "midnight": "at midnight", "days": "in the days after"}


def when(at):
    phase, t = at
    if isinstance(t, list):
        t = t[0]
    if phase == "window":
        return "%s days before departure" % t if t != 1 else "1 day before departure"
    if phase == "day":
        return "%s minutes before departure" % t
    return WHEN[t]


def systems(D):
    return {s["id"]: s for p in D["parties"]["parties"] for s in p["systems"]}


def tip(m, D):
    """The words that a pointer shows for a message."""
    sysn = systems(D)
    fm = {f["id"]: f["name"] for f in D["messages"]["formats"]}
    parts = ["%s: %s to %s, %s." % (m["name"], sysn[m["from"]]["name"], " and ".join(sysn[t]["name"] for t in m["to"]), when(m["at"]))]
    parts.append(m["what"])
    wire = fm[m["format"]] + (" or " + fm[m["also"]] if m.get("also") else "")
    if m["wire"]:
        parts.append("Wire format: %s." % wire)
    if m.get("standard"):
        parts.append("Standard: %s." % m["standard"].rstrip("."))
    pk = [p.replace("jetway:", "jetway ") for p in m.get("package", [])]
    if pk:
        parts.append("Code: %s." % ", ".join(pk))
    if m.get("pending"):
        parts.append("This entry is not on the main branch.")
    return " ".join(parts)


class Sheet:
    """The geometry of plate 1: the staves and the 4 scales of time."""

    W, ROW, TOP, LABX, X0, FR = 1500, 24, 104, 116, 298, 24

    def __init__(self, D):
        self.rows, self.y, self.first = [], {}, {}
        yy = self.TOP
        prev = None
        for p in D["parties"]["parties"]:
            for s in p["systems"]:
                if prev is not None and prev is not p:
                    yy += 7
                if prev is not p:
                    self.first[p["id"]] = yy
                self.y[s["id"]] = yy
                self.rows.append((p, s))
                yy += self.ROW
                prev = p
        self.bottom = yy - self.ROW
        self.H = self.bottom + 122
        self.WX0, self.WX1 = self.X0, self.X0 + 15 * self.FR
        self.DX0 = self.WX1 + 22
        self.DXM = self.DX0 + 190
        self.DX1 = self.DXM + 270
        self.FX = {"out": self.DX1, "off": self.DX1 + 44, "on": self.DX1 + 150, "in": self.DX1 + 188}
        self.AX = {"arrival": self.DX1 + 206, "midnight": self.DX1 + 244, "days": self.DX1 + 296}
        self.boxes, self.segs = [], []

    def xw(self, d):
        for i in range(len(FRAMES) - 1):
            if FRAMES[i] >= d >= FRAMES[i + 1]:
                return self.WX0 + self.FR * (i + (FRAMES[i] - d) / float(FRAMES[i] - FRAMES[i + 1]))
        return self.WX0

    def xd(self, m):
        if m >= 60:
            return self.DX0 + (180 - m) * 190 / 120.0
        return self.DXM + (60 - m) * 270 / 60.0

    def x(self, at):
        phase, t = at
        if phase == "window":
            return self.xw(t)
        if phase == "day":
            return self.xd(t)
        if phase == "flight":
            return self.FX[t]
        return self.AX[t]


def whole_system(D, standalone=False, lint=False):
    S = Sheet(D)
    g = Fig(S.W, S.H, "The passenger airline system on 1 sheet. Time runs across, from the booking window to the settlement. Each stave is a system of a party. Each vertical mark is a message from its sender to its receiver.", minw=1240)
    ROW, y = S.ROW, S.y
    right = S.W - 6

    # the head of the sheet
    if standalone:
        g.text(0, 20, "The passenger airline system: 1 flight, from the booking window to the settlement", "tt")
    ky = 46
    for i, (line, fill, words) in enumerate((
            ("l", "d", "a message on the wire, from sender to receiver"),
            ("lg", "dg", "a file, an act or an event that crosses no socket"),
            ("l dash", "", "not on the main branch on 26 December 2026"))):
        yy = ky + i * 15
        g.line(2, yy, 22, yy, line)
        if fill:
            g.dot(2, yy, 2, fill)
            g.add('<path d="M22 %s l-5.5 -2.4 v4.8z" class="%s"/>' % (num(yy), fill))
        g.text(29, yy + 3.2, words, "ts tg")

    # the scales of time
    ay = S.TOP - 22

    def head(x, title, sub="", cls="tg"):
        s = '<tspan class="sc">%s</tspan>' % esc(title)
        if sub:
            s += '<tspan class="ts ti" dx="7">%s</tspan>' % esc(sub)
        g.text(x, ay - 22, s, cls, raw=True)

    head(S.WX0, "THE BOOKING WINDOW", "days before departure")
    head(S.DX0, "THE DAY", "minutes before departure")
    head(S.DX1, "THE FLIGHT", cls="ta")
    head(S.AX["arrival"], "AFTER")
    g.line(S.WX0, ay, S.WX1, ay, "lg")
    for d in FRAMES:
        xx = S.xw(d)
        g.line(xx, ay, xx, ay + 4, "lg")
        g.text(xx, ay - 5, str(d), "ts tg num", "middle")
    g.line(S.DX0, ay, S.DX1, ay, "lg")
    for m in (180, 150, 120, 90, 60, 50, 40, 30, 20, 10):
        xx = S.xd(m)
        g.line(xx, ay, xx, ay + 4, "lg")
        g.text(xx, ay - 5, "T−180" if m == 180 else str(m), "ts tg num", "middle" if m != 180 else "start", raw=True)
    g.line(S.DX1, ay - 3, S.DX1, ay + 4, "la")
    g.text(S.DX1, ay - 5, "T−0", "ts ta num", "middle", raw=True)
    g.line(S.DX1, ay, S.FX["in"], ay, "la")
    for k in ("off", "on", "in"):
        g.line(S.FX[k], ay, S.FX[k], ay + 4, "la")
    g.line(S.AX["arrival"], ay, right, ay, "lg")
    g.line(S.AX["midnight"], ay, S.AX["midnight"], ay + 4, "lg")
    g.text(S.AX["midnight"], ay - 5, "midnight", "ts tg", "middle")
    g.line(S.AX["days"], ay, S.AX["days"], ay + 4, "lg")
    g.text(S.AX["days"], ay - 5, "days after", "ts tg", "middle")

    # the staves, with the name of each party and each system
    for p, s in S.rows:
        yy = y[s["id"]]
        g.open(s["name"] + ". " + s["what"])
        g.line(S.X0 - 6, yy, right, yy, "lh")
        g.text(S.LABX, yy + 4, s["name"])
        g.close()
    for p in D["parties"]["parties"]:
        words = p.get("lines") or [p["name"]]
        g.text(0, S.first[p["id"]] + 4, words[0].upper(), "tg")
        if len(words) > 1:
            g.text(0, S.first[p["id"]] + ROW + 4, words[1].upper(), "tg")

    # the flight
    ya = y["acft"]
    g.line(S.FX["out"], ya, S.FX["in"], ya, "la")
    g.line(S.FX["off"], ya, S.FX["on"], ya, "lA")

    def label(x, ly, text, side, cls, key):
        w = tw(text, 12) + 3
        if side == "r":
            g.text(x + 4.5, ly + 4, text, cls + " halo")
            S.boxes.append((x + 4.5, ly - 5, x + 4.5 + w, ly + 5, key))
        else:
            g.text(x - 4.5, ly + 4, text, cls + " halo", "end")
            S.boxes.append((x - 4.5 - w, ly - 5, x - 4.5, ly + 5, key))

    # the steps on a stave
    for st in D["messages"]["steps"]:
        h = st.get("sheet")
        if h is None:
            continue
        ts = st["at"][1] if isinstance(st["at"][1], list) else [st["at"][1]]
        yy = y[st["system"]]
        dash = " dash" if st.get("pending") else ""
        g.open(st["name"] + ", " + when(st["at"]) + ". " + st["what"] + (" This entry is not on the main branch." if st.get("pending") else ""))
        xs = [S.x([st["at"][0], t]) + h.get("dx", 0) for t in ts]
        if h.get("seg"):
            xe = S.x([st["at"][0], h["seg"]])
            g.line(xs[0], yy, xe, yy, "lb" + dash)
            xs.append(xe)
        for xx in xs:
            g.line(xx, yy - 4, xx, yy + 4, "lb" + dash)
        g.line(xs[0], yy - 6, xs[0], yy + 6, "hit")
        if h.get("axis"):
            g.text(xs[0], ay + 15, h["axis"], "ts tg ti", "middle")
        if h.get("label"):
            side = h.get("side", "r")
            lx = xs[0] if (h.get("first") or h.get("seg") or side == "l") else xs[-1]
            label(lx + h.get("lx", 0), yy + h.get("dy", -ROW / 2.0), h["label"], side, "tg", st["id"])
        g.close()

    # the messages
    for m in D["messages"]["messages"]:
        h = m.get("sheet")
        if h is None:
            continue
        xx = S.x(m["at"]) + h.get("dx", 0)
        tos = m["to"] if h.get("chain") else m["to"][:1]
        ys, ye = y[m["from"]], y[tos[-1]]
        dirn = 1 if ye > ys else -1
        line = ("l" if m["wire"] else "lg") + (" dash" if m.get("pending") else "")
        fill = "d" if m["wire"] else "dg"
        g.open(tip(m, D))
        g.line(xx, ys, xx, ye - dirn * 5, line)
        g.line(xx, ys, xx, ye, "hit")
        g.dot(xx, ys, cls=fill)
        for mid in tos[:-1]:
            g.dot(xx, y[mid], 2.1, "dp")
            g.add('<circle cx="%s" cy="%s" r="2.1" class="%s"/>' % (num(xx), num(y[mid]), line.split()[0]))
        g.add('<path d="M%s %s l-2.4 %s h4.8z" class="%s"/>' % (num(xx), num(ye), num(-dirn * 5.5), fill))
        end = h.get("at", "from")
        ly = (ys + dirn * ROW / 2.0) if end == "from" else (ye - dirn * ROW / 2.0)
        ly += h.get("dy", 0)
        label(xx + h.get("lx", 0), ly, h.get("label", m["name"]), h.get("side", "r"), "" if m["wire"] else "tg", m["id"])
        S.segs.append((xx, min(ys, ye), max(ys, ye), m["id"]))
        g.close()

    # the money
    my = S.bottom + 32
    g.text(0, my + 4, "THE MONEY", "tg")
    tiers = [0, 0, 26, 52]
    for i, n in enumerate(D["messages"]["money"]):
        xx = S.x(n["at"]) + n.get("dx", 0)
        ty = my + tiers[i]
        g.line(xx, S.bottom + 8, xx, ty + 2, "lg")
        g.dot(xx, S.bottom + 8, 1.6, "dg")
        anchor = "start" if i == 0 else "end"
        tx = xx + 6 if i == 0 else xx - 6
        for j, t in enumerate(n["text"]):
            g.text(tx, ty + 4 + j * 12, t, "ts tg", anchor)
    if standalone:
        g.text(0, S.H - 6, "Each mark is in docs/atlas/messages.json with its standard and its package. wholesky.io/atlas.html", "ts tg2")

    if lint:
        for i, a in enumerate(S.boxes):
            for b in S.boxes[i + 1:]:
                if a[0] < b[2] and b[0] < a[2] and a[1] < b[3] and b[1] < a[3]:
                    print("labels collide: %s and %s" % (a[4], b[4]))
            for sx, s1, s2, key in S.segs:
                if key != a[4] and a[0] - 1 < sx < a[2] + 1 and s1 < a[3] and a[1] < s2:
                    print("the line of %s crosses the label of %s" % (key, a[4]))
    return g


def fig_whole_system(D):
    return whole_system(D).svg()


FIGS = {"whole_system": fig_whole_system}


# ---------------------------------------------------------------- plate 2

STYLE = {"typeb": "", "edifact": "fb", "ndc": "fb ti", "aftn": "ti", "adexp": "ti", "advisory": "ti", "acars": "ti",
         "file": "tg2", "none": "tg2"}
FAMILY = [("typeb", "Type B", "PNL"), ("edifact", "EDIFACT", "PAXLST"), ("ndc", "NDC XML", "NDC order"),
          ("aftn", "AFTN, ADEXP, an advisory, or ACARS", "FPL"), ("none", "a file, or no wire", "HOT")]


def wrap(s, n):
    """Break s into lines of n letters at most, at its spaces."""
    out, cur = [], ""
    for w in s.split(" "):
        if cur and len(cur) + 1 + len(w) > n:
            out.append(cur)
            cur = w
        else:
            cur = (cur + " " + w).strip()
    return out + [cur] if cur else out


def cell_lines(m):
    """The lines of a message in a cell of the matrix: (words, class)."""
    words = m["name"].split(", ") if m["name"].isupper() or "," in m["name"] else wrap(m["name"], 11)
    mark = {"public": "●", "profile": "○", "own": ""}[m["basis"]]
    out = [(w, STYLE[m["format"]], mark) for w in words]
    if m.get("also") and STYLE[m["also"]] != STYLE[m["format"]]:
        out += [(w, STYLE[m["also"]], mark) for w in words]
    return out


def cell_of(ms):
    """The lines of a cell, each name 1 time: (message, words, class, mark)."""
    out, seen = [], set()
    for m in ms:
        for words, cls, mark in cell_lines(m):
            if (words, cls) not in seen:
                seen.add((words, cls))
                out.append((m, words, cls, mark))
    return out


def fig_matrix(D):
    M = D["messages"]["messages"]
    order = [s for p in D["parties"]["parties"] for s in p["systems"]]
    party = {s["id"]: p for p in D["parties"]["parties"] for s in p["systems"]}
    cells = {}
    for m in M:
        for t in m["to"]:
            cells.setdefault((m["from"], t), []).append(m)
    rows = [s for s in order if any(k[0] == s["id"] for k in cells)]
    cols = [s for s in order if any(k[1] == s["id"] for k in cells)]
    W, LABX, X0, LH = 1500, 118, 282, 13.5
    cw = (W - 4 - X0) / float(len(cols))
    cx = {s["id"]: X0 + i * cw for i, s in enumerate(cols)}
    heads = {s["id"]: wrap(s["name"], 12) for s in cols}
    hh = max(len(v) for v in heads.values())
    top = 64 + hh * 12
    # the height of each row
    ys, yy = {}, top
    prev = None
    for s in rows:
        if prev is not None and party[s["id"]] is not prev:
            yy += 6
        prev = party[s["id"]]
        n = max(len(cell_of(ms)) for (f, t), ms in cells.items() if f == s["id"])
        ys[s["id"]] = (yy, n)
        yy += n * LH + 11
    H = yy + 50
    g = Fig(W, int(H), "A matrix of the messages. The sender of a message is its row and the receiver is its column. Each cell has the names of the messages.", minw=1240)
    g.text(0, 14, "THE SENDER, DOWN", "tg")
    g.text(X0, 14, "THE RECEIVER, ACROSS", "tg")
    for s in cols:
        for i, ln in enumerate(heads[s["id"]]):
            g.text(cx[s["id"]], 36 + (hh - len(heads[s["id"]]) + i) * 12, ln, "tx")
    g.line(X0 - 6, top - 12, W - 2, top - 12, "lg")
    seen = {}
    for s in rows:
        y0, n = ys[s["id"]]
        p = party[s["id"]]
        lines = p.get("lines") or [p["name"]]
        k = seen.get(p["id"], 0)
        seen[p["id"]] = k + 1
        if k == 0 and len(lines) > 1 and sum(1 for r in rows if party[r["id"]] is p) < len(lines):
            g.text(0, y0 + 4, " ".join(lines).upper(), "tg")
        elif k < len(lines):
            g.text(0, y0 + 4, lines[k].upper(), "tg")
        g.text(LABX, y0 + 4, s["name"])
        g.line(X0 - 8, y0 + n * LH + 3, W - 2, y0 + n * LH + 3, "lh")
        for c in cols:
            ms = cells.get((s["id"], c["id"]))
            if not ms:
                g.dot(cx[c["id"]] + 3, y0, 0.9, "dh")
                continue
            for k, (m, words, cls, mark) in enumerate(cell_of(ms)):
                yy = y0 + 4 + k * LH
                g.open(tip(m, D))
                if mark == "●":
                    g.dot(cx[c["id"]] - 5, yy - 3.6, 1.9, "dg")
                elif mark:
                    g.add('<circle cx="%s" cy="%s" r="1.7" class="lg"/>' % (num(cx[c["id"]] - 5), num(yy - 3.6)))
                g.text(cx[c["id"]], yy, words, cls)
                if m.get("pending"):
                    g.line(cx[c["id"]], yy + 3, cx[c["id"]] + tw(words, 12), yy + 3, "l dash")
                g.close()
    # the key
    ky = H - 8
    kx = 318
    g.text(0, ky, "THE TYPE IS THE WIRE FORMAT", "tg")
    for fid, words, ex in FAMILY:
        g.text(kx, ky, ex, STYLE[fid])
        kx += tw(ex, 12, True) * 1.12 + 9
        g.text(kx, ky, esc(words), "ts tg", raw=True)
        kx += tw(words, 10.4) + 30
    g.text(0, ky - 16, "THE MARK IS WHAT THE CODE FOLLOWS", "tg")
    kx = 318
    g.dot(kx + 2, ky - 19.6, 1.9, "dg")
    g.text(kx + 9, ky - 16, "a public specification", "ts tg")
    kx += 9 + tw("a public specification", 10.4) + 30
    g.add('<circle cx="%s" cy="%s" r="1.7" class="lg"/>' % (num(kx + 2), num(ky - 19.6)))
    g.text(kx + 9, ky - 16, "a stated profile", "ts tg")
    kx += 9 + tw("a stated profile", 10.4) + 30
    g.text(kx, ky - 16, "no mark: the world's own form, or an act", "ts tg")
    return g.svg()


FIGS["matrix"] = fig_matrix


def fig_standards(D):
    """The list of the messages by the document that each follows."""
    M = D["messages"]
    fm = {f["id"]: f["name"] for f in M["formats"]}
    sysn = systems(D)
    groups, order = {}, []
    for m in M["messages"]:
        if not m.get("standard"):
            continue
        key = (m["standard"], m["basis"])
        if key not in groups:
            groups[key] = []
            order.append(key)
        groups[key].append(m)
    rank = {"public": 0, "profile": 1, "own": 2}
    order.sort(key=lambda k: rank[k[1]])
    word = {"public": "public", "profile": "profile", "own": "the world's own"}
    out = ['<table class="list">', "<thead><tr><th>Messages</th><th>Wire format</th><th>The document</th><th>It follows</th><th>Package</th></tr></thead>", "<tbody>"]
    last = None
    for key in order:
        ms = groups[key]
        names, fmts, pks = [], [], []
        for m in ms:
            if m["name"] not in names:
                names.append(m["name"])
            for f in [m["format"]] + ([m["also"]] if m.get("also") else []):
                if fm[f] not in fmts:
                    fmts.append(fm[f])
            for p in m.get("package", []):
                if p not in pks:
                    pks.append(p)
        pend = any(m.get("pending") for m in ms)
        out.append("<tr%s><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>" % (
            ' class="pend"' if pend else "", caps(", ".join(names)), esc(", ".join(fmts)), caps(key[0]),
            (word[key[1]] if key[1] != last else "″") + (", pending" if pend else ""),
            ", ".join("<code>%s</code>" % esc(p.replace("jetway:", "")) + ("" if p.startswith("jetway:") else "") for p in pks)))
        last = key[1]
    out += ["</tbody>", "</table>"]
    return "\n".join(out)


FIGS["standards"] = fig_standards


# ---------------------------------------------------------------- plate 3

def fig_departure(D):
    dep = D["departure"]
    ex = dep["example"]
    W, X0, PX, CUT = 1500, 176, 4.6, 76
    xoff = X0 + (180 + ex["taxi_out"]) * PX
    xon = xoff + CUT

    def x(t):
        if isinstance(t, str):
            return xon + float(t[2:]) * PX
        return X0 + (t + 180) * PX

    # the height of each lane: its bar, then its rows of words
    ys, yy = {}, 58
    for ln in dep["lanes"]:
        rows = 1 + max([t.get("row", 0) for t in ln.get("ticks", [])] + [0])
        ys[ln["id"]] = yy
        yy += 16 + rows * 14 + 12
    my = yy + 8
    M = D["messages"]["messages"]
    groups = {}
    for m in M:
        ph, t = m["at"]
        if ph == "day":
            key = -t
        elif ph == "flight":
            key = {"out": 0, "off": ex["taxi_out"], "on": "L+0", "in": "L+%d" % ex["taxi_in"]}[t]
        else:
            continue
        if not m["wire"] and not m.get("pending"):
            continue
        groups.setdefault(key, []).append(m)
    deepest = max(sum(len(m["name"].split(", ")) if m["name"].isupper() else 1 for m in ms) for ms in groups.values())
    H = my + 20 + deepest * 13.5 + 10
    g = Fig(W, int(H), "The steps and the messages of 1 departure on 1 line of time, from 180 minutes before departure to the gate at the other airport.", minw=1240)

    # the scale
    ay = 34
    g.line(x(-180), ay, x(ex["taxi_out"]), ay, "lg")
    g.line(xon, ay, x("L+%d" % ex["taxi_in"]), ay, "lg")
    for t in range(-180, 1, 10):
        g.line(x(t), ay, x(t), ay + (5 if t % 30 == 0 else 3), "lg")
        if t % 30 == 0 or t == -10:
            g.text(x(t), ay - 6, "T−%d" % -t, "ts tg num" if t else "ts ta num", "middle", raw=True)
    for t, lab in ((ex["taxi_out"], "off, T+%d" % ex["taxi_out"]), ("L+0", "on"), ("L+%d" % ex["taxi_in"], "in, +%d" % ex["taxi_in"])):
        g.line(x(t), ay, x(t), ay + 5, "lg")
        g.text(x(t), ay - 6, lab, "ts tg num", "middle")
    g.text(xoff + CUT / 2.0, ay + 3.5, "in the air", "ts tg ti", "middle")
    g.text(0, ay + 4, "THE MINUTE", "tg")
    g.line(x(0), ay + 8, x(0), my - 14, "lh")

    for ln in dep["lanes"]:
        y0 = ys[ln["id"]]
        g.text(0, y0 + 4, ln["name"])
        for b in ln.get("bars", []):
            cls = b.get("cls", "")
            xa, xb = x(b["a"]), x(b["b"])
            if cls == "thin":
                g.line(xa, y0, xb, y0, "lg")
            elif cls == "acc":
                g.line(xa, y0, xb, y0, "lA")
            elif cls == "accthin":
                g.line(xa, y0, xb, y0, "la")
            elif cls == "grey":
                g.rect(xa, y0 - 3, xb - xa, 6, "band2")
            else:
                g.rect(xa, y0 - 3, xb - xa, 6, "band")
                g.line(xa, y0 - 5, xa, y0 + 5, "lb")
                g.line(xb, y0 - 5, xb, y0 + 5, "lb")
            for t in b.get("ticks", []):
                g.line(x(t), y0 - 5, x(t), y0 + 5, "lb")
            if b.get("label"):
                g.text(xa + 5, y0 - 8, b["label"], "tg halo" if cls != "acc" else "ta halo")
        for s in ln.get("strip", []):
            xa, xb = x(s["a"]), x(s["b"])
            if s["code"] == "F":
                xb = x("L+%d" % ex["taxi_in"])
                g.line(xa, y0, xoff, y0, "lb")
                g.line(xon, y0, xb, y0, "lb")
            else:
                g.line(xa, y0, xb, y0, "l" if s["code"] != "O" else "lg")
            g.line(xa, y0 - 5, xa, y0 + 5, "lb")
            g.text(xa + 5, y0 - 6, s["code"], "fb halo")
            g.text(xa + 5 + 12, y0 - 6, s["label"], "ts tg halo")
        for t in ln.get("ticks", []):
            xx = x(t["t"])
            row = t.get("row", 0)
            ly = y0 + 16 + row * 14
            dash = " dash" if t.get("pending") else ""
            if not ln.get("bars") and not ln.get("strip"):
                g.line(xx, y0 - 5, xx, y0 + 5, "lb" + dash)
                for u in t.get("more", []):
                    g.line(x(u), y0 - 5, x(u), y0 + 5, "lb")
            g.line(xx, y0 + 5, xx, ly, "lh" if not dash else "lg dash")
            if t.get("side") == "l":
                g.text(xx - 5, ly + 1, t["label"], "ts tg halo", "end")
            else:
                g.text(xx + 5, ly + 1, t["label"], "ts tg halo")
        if not ln.get("bars") and not ln.get("strip"):
            g.line(x(-180), y0, x(0), y0, "lh")

    # the messages, each at its minute
    g.text(0, my + 4, "THE MESSAGES", "tg")
    g.line(x(-180), my - 10, x(ex["taxi_out"]), my - 10, "lg")
    g.line(xon, my - 10, x("L+%d" % ex["taxi_in"]), my - 10, "lg")
    keys = sorted(groups, key=lambda k: x(k))
    for i, k in enumerate(keys):
        xx = x(k)
        left = i + 1 < len(keys) and x(keys[i + 1]) - xx < 30
        g.line(xx, my - 10, xx, my - 5, "lb")
        j = 0
        for m in groups[k]:
            words = m["name"].split(", ") if m["name"].isupper() else [m["name"]]
            g.open(tip(m, D))
            for w in words:
                yy = my + 6 + j * 13.5
                cls = STYLE[m["format"]]
                if left:
                    g.text(xx - 4, yy, w, cls, "end")
                else:
                    g.text(xx + 1, yy, w, cls)
                if m.get("pending"):
                    g.line(xx + 1, yy + 3, xx + 1 + tw(w, 12), yy + 3, "l dash")
                j += 1
            g.close()
    return g.svg()


FIGS["departure"] = fig_departure


# ---------------------------------------------------------------- plate 4

def hhmm(m):
    return "%02d:%02d" % ((m // 60) % 24, m % 60)


def marey_path(legs, sx, sy):
    """The path of a line: a leg is a diagonal and a stand is level."""
    pts = []
    for leg in legs:
        pts += [(sx(leg[2]), sy[leg[1]]), (sx(leg[4]), sy[leg[3]])]
    return "M" + " L".join("%s %s" % (num(px), num(py)) for px, py in pts)


def fig_marey(D):
    Y = D["marey"]
    st = Y["stations"]
    W, X0, X1, T0, T1, GAP = 1500, 204, 1262, 360, 1440, 46
    top = 44
    sy = {s["iata"]: top + i * GAP for i, s in enumerate(st)}
    H = top + (len(st) - 1) * GAP + 46

    def sx(t):
        return X0 + (t - T0) * (X1 - X0) / float(T1 - T0)

    g = Fig(W, H, "A Marey graph of 7 aircraft of 1 carrier. Time runs across and the 7 airports are down. Each line is 1 aircraft: a leg is a diagonal, and a stand is level.", minw=1240)
    for h in range(T0 // 60, T1 // 60 + 1):
        xx = sx(h * 60)
        g.line(xx, top - 14, xx, top + (len(st) - 1) * GAP + 8, "lh")
        g.text(xx, top - 20, "%02d:00" % (h % 24), "ts tg num", "middle")
    g.text(0, top - 20, "UTC", "tg")
    for s in st:
        yy = sy[s["iata"]]
        g.open(s["city"] + (". A maintenance station: " + s["why"] + "." if s["station"] else ""))
        g.line(X0 - 6, yy, X1 + 4, yy, "lg" if s["station"] else "lh")
        g.text(0, yy + 4, s["iata"], "fb" if s["station"] else "")
        g.text(34, yy + 4, s["city"] if s["city"] != "Tenerife" else ("Tenerife North" if s["iata"] == "TFN" else "Tenerife South"), "ts tg")
        g.close()
    last = {}
    for ln in Y["lines"]:
        legs = ln["legs"]
        g.open("%s, an %s: %s" % (ln["tail"], Y["carrier"]["type"], ", ".join("%s %s to %s %s" % (l[1], hhmm(l[2]), l[3], hhmm(l[4])) for l in legs)))
        some = [l for l in legs if l[5]]
        if some:
            g.path(marey_path(some + legs[len(some):len(some) + 1], sx, sy)[:-0 or None], "lg")
            g.path(marey_path(some, sx, sy), "lg")
        g.path(marey_path([l for l in legs if not l[5]], sx, sy), "l")
        a0, d0 = legs[0][1], legs[0][2]
        b1, r1 = legs[-1][3], legs[-1][4]
        g.dot(sx(d0), sy[a0], 1.8, "dg" if some else "d")
        g.line(sx(r1), sy[b1], X1 + 4, sy[b1], "lb")
        g.close()
        last.setdefault(b1, []).append((r1, ln, a0, d0))
    # the night, at the right of each station where a line ends
    for s in st:
        ends = sorted(last.get(s["iata"], []), key=lambda e: e[0])
        for i, (r1, ln, a0, d0) in enumerate(ends):
            night = d0 + 1440 - r1
            words = "%s  %d h %02d" % (ln["tail"][1:], night // 60, night % 60)
            if a0 != s["iata"]:
                words += ", begins at %s" % a0
            yy = sy[s["iata"]] + 4 + (i - (len(ends) - 1) / 2.0) * 11
            g.text(X1 + 12, yy, words, "ts num")
    g.text(X1 + 12, top - 20, "THE NIGHT", "tg")
    # the first leg of each line has its tail
    for ln in Y["lines"]:
        a0, d0 = ln["legs"][0][1], ln["legs"][0][2]
        dy = {"WNT006": 13, "WNT007": -17}.get(ln["tail"], -5)
        g.text(sx(d0) - 5, sy[a0] + dy, ln["tail"][1:], "ts tg halo num", "end")
    return g.svg()


FIGS["marey"] = fig_marey


def fig_recovery(D):
    """5 small graphs: the day of 2 lines as scheduled, with a cancelled
    leg, with a ferry, with a swap, and 2 crews that change aircraft."""
    Y = D["marey"]
    dr = Y["drawn"]
    lines = {ln["tail"]: ln["legs"] for ln in Y["lines"]}
    W, PW, GAPX, top, GAP = 1500, 238, 68, 52, 40
    H = top + 3 * GAP + 40
    g = Fig(W, H, "5 small graphs of 2 aircraft: as scheduled, with a cancelled leg, with a ferry, with a swap and a ferry, and 2 crews that change aircraft.", minw=1240)
    a, b = dr["tails"]
    A, B = lines[a], lines[b]
    k = [l[2] for l in A].index(dr["cancelled"]["dep_min"])
    fe = dr["ferry"]
    ferry = [["", fe["from"], fe["dep_min"], fe["to"], fe["arr_min"], ""]]

    def panel(i, title, sub, stations, t0, t1):
        x0 = 36 + i * (PW + GAPX)
        sy = {s: top + j * GAP for j, s in enumerate(stations)}

        def sx(t):
            return x0 + (t - t0) * PW / float(t1 - t0)

        g.text(x0, 14, title, "fb")
        g.text(x0, 28, sub, "ts tg")
        for s in stations:
            g.line(x0, sy[s], x0 + PW, sy[s], "lh")
            g.text(x0 - 6, sy[s] + 4, s, "ts tg", "end")
        for h in range((t0 + 59) // 60, t1 // 60 + 1, 3):
            g.line(sx(h * 60), top + 3 * GAP + 4, sx(h * 60), top + 3 * GAP + 8, "lg")
            g.text(sx(h * 60), top + 3 * GAP + 20, "%02d" % (h % 24), "ts tg num", "middle")
        return sx, sy, x0

    def stand(sx, sy, s, t, t1, cls):
        g.line(sx(t), sy[s], sx(t1), sy[s], cls)

    st = dr["stations"]
    T0, T1 = 420, 1350
    # 1, as scheduled
    sx, sy, x0 = panel(0, "As scheduled", "2 aircraft of 1 type", st, T0, T1)
    for tail, legs in ((a, A), (b, B)):
        g.path(marey_path(legs, sx, sy), "l")
        g.text(sx(legs[-1][4]) + 4, sy[legs[-1][3]] + (-5 if tail == a else 11), tail[1:], "ts tg num")
    # 2, a leg is cancelled
    sx, sy, x0 = panel(1, "A leg is cancelled", "The aircraft stays. 4 legs have no aircraft.", st, T0, T1)
    g.path(marey_path(B, sx, sy), "l")
    g.path(marey_path(A[:k], sx, sy), "l")
    g.path(marey_path(A[k:k + 1], sx, sy), "la dash")
    stand(sx, sy, A[k][1], A[k][2], T1, "la")
    g.path(marey_path(A[k + 1:], sx, sy), "la dash")
    g.text(sx(690), sy[A[k][1]] - 5, "%s stays at %s" % (a[1:], A[k][1]), "ts ta")
    # 3, a ferry
    sx, sy, x0 = panel(2, "A ferry", "The aircraft flies empty to its next leg.", st, T0, T1)
    g.path(marey_path(B, sx, sy), "l")
    g.path(marey_path(A[:k], sx, sy), "l")
    g.path(marey_path(A[k:k + 1], sx, sy), "la dash")
    stand(sx, sy, A[k][1], A[k][2], fe["dep_min"], "la")
    g.path(marey_path(ferry, sx, sy), "lA")
    stand(sx, sy, fe["to"], fe["arr_min"], A[k + 1][2], "la")
    g.path(marey_path(A[k + 1:], sx, sy), "l")
    g.text(sx(fe["dep_min"]) - 4, sy[fe["from"]] - 5, "ferry %s" % hhmm(fe["dep_min"]), "ts ta", "end")
    # 4, a swap and a ferry
    sx, sy, x0 = panel(3, "A swap and a ferry", "Each takes the legs of the other.", st, T0, T1)
    g.path(marey_path(B[:2] + A[k + 1:], sx, sy), "l")
    g.path(marey_path(A[:k], sx, sy), "l")
    g.path(marey_path(A[k:k + 1], sx, sy), "la dash")
    stand(sx, sy, A[k][1], A[k][2], fe["dep_min"], "la")
    g.path(marey_path(ferry, sx, sy), "lA")
    stand(sx, sy, fe["to"], fe["arr_min"], B[2][2], "la")
    g.path(marey_path(B[2:], sx, sy), "la")
    g.text(sx(A[-1][4]) + 4, sy[A[-1][3]] - 5, b[1:], "ts tg num")
    g.text(sx(B[-1][4]) + 4, sy[B[-1][3]] + 11, a[1:], "ts ta num")
    # 5, the crews
    cr = dr["crew"]
    sx, sy, x0 = panel(4, "2 crews change aircraft", "Each has 40 minutes or more.", cr["stations"], 840, 1400)
    LA, LB = lines[cr["a"]], lines[cr["b"]]
    g.path(marey_path([l for l in LA if l[2] >= 840], sx, sy), "lg")
    g.path(marey_path([l for l in LB if l[2] >= 900], sx, sy), "lg")
    xi, xo = cr["x"]["in"], cr["x"]["out"]
    yi, yo = cr["y"]["in"], cr["y"]["out"]
    leg = lambda tail, dep: next(l for l in lines[tail] if l[2] == dep)
    xin, xout = leg(xi[0], xi[1]), [leg(xo[0], j) for j in xo[1:]]
    yin, yout = leg(yi[0], yi[1]), [leg(yo[0], j) for j in yo[1:]]
    g.path(marey_path([xin] + xout, sx, sy), "lb")
    g.path(marey_path([yin] + yout, sx, sy), "lA")
    g.text(sx(xin[2]) - 4, sy[xin[1]] + 13, "crew X", "ts", "end")
    g.text(sx(yin[2]) + 6, sy[yin[1]] + 13, "crew Y", "ts ta")
    g.text(sx(xin[4]) + 3, sy[cr["at"]] - 5, "%d min" % cr["x"]["minutes"], "ts num")
    g.text(sx(yout[0][2]) - 4, sy[cr["at"]] + 13, "%d min" % cr["y"]["minutes"], "ts ta num", "end")
    return g.svg()


FIGS["recovery"] = fig_recovery


# ---------------------------------------------------------------- plate 5

def musd(cents):
    return "$%.2f M" % (cents / 1e8)


def commas(n):
    return "{:,}".format(int(n))


def fig_money(D):
    R = D["recorded-day"]
    sc, costs = R["scorecard"], R["costs"]
    rev = sc["revenue_cents"]
    W, X0, XR, YT, BH, STEP = 1500, 150, 1436, 56, 300, 64
    k = BH / float(rev)
    ybase = YT + BH + 30
    H = ybase + 78
    g = Fig(W, H, "A band whose width is the dollars of 1 day of 1 carrier. Each of the 19 cost lines leaves the band, and the profit is what is left.", minw=1240)
    # the band, with each cost leaving it downwards
    xs, pts = [], [(X0, YT), (XR, YT)]
    b = YT + BH
    x = X0 + 44
    steps = []
    for c in costs:
        h = c["cents"] * k
        w = max(h, 0.8)
        steps.append((x, w, b, b - h, c))
        b -= h
        x += STEP
    pts.append((XR, b))
    for x, w, b0, b1, c in reversed(steps):
        pts += [(x + w, b1), (x + w, ybase), (x, ybase), (x, b0)]
    pts.append((X0, YT + BH))
    g.add('<path d="M%s Z" class="band"/>' % " L".join("%s %s" % (num(px), num(py)) for px, py in pts))
    xl, wl = steps[-1][0], steps[-1][1]
    px0 = xl + wl + 22
    g.rect(px0, YT, XR - px0, b - YT, "da")
    # the revenue, at the left
    fares, other = sc["fares_cents"] * k, sc["other_revenue_cents"] * k
    g.line(X0 - 7, YT, X0 - 7, YT + fares - 1.5, "lb")
    g.line(X0 - 7, YT + fares + 1.5, X0 - 7, YT + BH, "lb")
    g.text(X0 - 14, YT + 12, "fares", "", "end")
    g.text(X0 - 14, YT + 26, musd(sc["fares_cents"]), "num", "end")
    g.text(X0 - 14, YT + 40, "%s tickets" % commas(sc["tickets"]), "ts tg num", "end")
    g.text(X0 - 14, YT + BH - 26, "other revenue", "", "end")
    g.text(X0 - 14, YT + BH - 12, musd(sc["other_revenue_cents"]), "num", "end")
    g.text(X0 - 14, YT + BH + 1, "extras %s of it" % musd(sc["ancillary_cents"]), "ts tg num", "end")
    g.text(X0, YT - 26, "REVENUE", "tg")
    g.text(X0 + 72, YT - 26, musd(rev), "tb num")
    g.text(X0, YT - 10, "%s passengers in %s seats on %s flights" % (commas(sc["passengers"]), commas(sc["seats"]), commas(sc["flights"])), "ts tg num")
    # each cost, under its branch
    for x, w, b0, b1, c in steps:
        g.open("%s: %s, %.1f %% of the revenue." % (c["line"], musd(c["cents"]), 100.0 * c["cents"] / rev))
        g.line(x, ybase + 3, x + max(w, 3), ybase + 3, "lb")
        for i, ln in enumerate(wrap(c["line"], 10)):
            g.text(x, ybase + 17 + i * 11.5, ln, "ts")
        n = len(wrap(c["line"], 10))
        g.text(x, ybase + 19 + n * 11.5, "$%.2f M" % (c["cents"] / 1e8), "ts tg num")
        g.text(x, ybase + 31 + n * 11.5, "%.1f %%" % (100.0 * c["cents"] / rev), "ts tg2 num")
        g.close()
    g.text(X0 + 44, ybase + 72, "THE 19 COST LINES, FROM THE LARGEST: %s, %.1f %% OF THE REVENUE" % (musd(sc["cost_cents"]), 100.0 * sc["cost_cents"] / rev), "tg")
    # the profit
    g.text(XR + 8, YT + 12, "profit", "ta")
    g.text(XR + 8, YT + 28, "$%.2f" % (sc["profit_cents"] / 1e8), "tb ta num")
    g.text(XR + 8, YT + 41, "million", "ts ta")
    g.text(XR + 8, YT + 60, "%.1f %%" % (100.0 * sc["margin"]), "ta num")
    g.text(XR + 8, YT + 72, "of the", "ts tg")
    g.text(XR + 8, YT + 83, "revenue", "ts tg")
    return g.svg()


FIGS["money"] = fig_money


# ---------------------------------------------------------------- plate 10

def mark(status, pending=False):
    """A mark of 14 units: full, part or none. A dashed ring is pending."""
    if pending:
        body = '<circle cx="7" cy="7" r="5" class="l dash"/>'
    elif status == "full":
        body = '<circle cx="7" cy="7" r="5" class="d"/>'
    elif status == "part":
        body = '<circle cx="7" cy="7" r="5" class="l"/><path d="M7 2 a5 5 0 0 0 0 10z" class="d"/>'
    else:
        body = '<circle cx="7" cy="7" r="5" class="lg"/>'
    return '<svg class="mk" viewBox="0 0 14 14" width="14" height="14" role="img" aria-label="%s">%s</svg>' % (("pending: " if pending else "") + status, body)


def fig_coverage(D):
    C = D["coverage"]
    cols = ("full", "part", "none")
    count = {c: sum(1 for s in C["systems"] if s["status"] == c) for c in cols}
    out = ['<table class="list cov">', "<thead><tr><th>A system of an airline</th>"]
    out += ['<th class="c">%s<br><span class="n">%d</span></th>' % (c, count[c]) for c in cols]
    out += ["<th>What the world has</th><th>What it lacks</th><th>Code</th></tr></thead>", "<tbody>"]
    for grp in C["groups"]:
        out.append('<tr class="grp"><td colspan="7">%s</td></tr>' % caps(grp["name"].upper()))
        for s in C["systems"]:
            if s["group"] != grp["id"]:
                continue
            REFS.append(s["src"])
            pend = s.get("pending")
            cells = []
            for c in cols:
                m = mark(c) if s["status"] == c else ""
                if pend and pend["status"] == c and s["status"] != c:
                    m = mark(c, True)
                elif pend and pend["status"] == c:
                    m += mark(c, True)
                cells.append('<td class="c">%s</td>' % m)
            lacks = caps(s["lacks"])
            if pend:
                lacks += ' <span class="pend">Pending: %s</span>' % caps(pend["adds"])
            out.append('<tr><td><a href="%s">%s</a></td>%s<td>%s</td><td>%s</td><td>%s</td></tr>' % (
                esc(href(s["src"])), caps(s["name"]), "".join(cells), caps(s["has"]), lacks,
                ", ".join("<code>%s</code>" % esc(p.replace("jetway:", "")) for p in s["package"])))
    out += ["</tbody>", "</table>"]
    return "\n".join(out)


FIGS["coverage"] = fig_coverage


# ---------------------------------------------------------------- the page

CSS = """
:root{--paper:%(lp)s;--ink:%(li)s;--g1:%(l1)s;--g2:%(l2)s;--g3:%(l3)s;--acc:%(la)s;color-scheme:light dark}
@media (prefers-color-scheme:dark){:root{--paper:%(dp)s;--ink:%(di)s;--g1:%(d1)s;--g2:%(d2)s;--g3:%(d3)s;--acc:%(da)s}}
html{background:var(--paper)}
body{margin:0;background:var(--paper);color:var(--ink);font:1.06rem/1.55 %(font)s;-webkit-text-size-adjust:100%%}
article{max-width:1400px;margin:0 auto;padding:3.2rem 5%% 6rem;box-sizing:border-box}
h1{font-weight:400;font-size:2.7rem;line-height:1.08;margin:.4rem 0 1.4rem;width:55%%}
h2{font-weight:400;font-style:italic;font-size:1.75rem;line-height:1.15;margin:5rem 0 1rem;width:55%%;clear:both}
h2 .no{display:block;font-style:normal;font-size:.95rem;color:var(--g1);font-variant-caps:all-small-caps;letter-spacing:.1em;margin-bottom:.2rem}
h3{font-weight:400;font-style:italic;font-size:1.2rem;margin:2rem 0 .6rem;width:55%%}
p,ul,ol{width:55%%;margin:0 0 1rem;padding:0}
ul,ol{padding-left:1.2rem;box-sizing:border-box}
a{color:inherit;text-decoration:underline;text-decoration-thickness:1px;text-decoration-color:var(--g2);text-underline-offset:.16em}
code{font:.84em/1 ui-monospace,Menlo,Consolas,monospace}
.sc{font-variant-caps:all-small-caps;letter-spacing:.06em}
.kicker{font-variant-caps:all-small-caps;letter-spacing:.1em;color:var(--g1);margin:0}
.lead{font-size:1.2rem;line-height:1.5}
nav ol{columns:2;column-gap:2rem;list-style:none;padding:0;font-size:.95rem}
nav li{break-inside:avoid;margin:0 0 .15rem}
nav .n{display:inline-block;width:1.6rem;color:var(--g1);font-variant-numeric:tabular-nums}
.row{display:grid;grid-template-columns:55%% 36%%;column-gap:9%%;align-items:start}
.row>p,.row>ul,.row>ol,.row>h3,.row>figcaption,.row>table{width:auto}
aside.mn{font-size:.82rem;line-height:1.42;color:var(--g1);padding-top:.25rem}
aside.mn p{width:auto;margin:0 0 .7rem}
figure{margin:2.2rem 0 1.6rem;clear:both;width:100%%}
figure.wide{width:106%%;margin-left:-3%%}
figure.col{width:55%%;clear:none}
figure .scroll{overflow-x:auto;overflow-y:hidden;max-width:100%%}
figure svg{display:block;width:100%%;height:auto}
figcaption{font-size:.86rem;line-height:1.42;color:var(--g1)}
figure .row{margin-top:.8rem}
table{border-collapse:collapse;font-size:.86rem;line-height:1.35;font-variant-numeric:tabular-nums lining-nums}
th{font-weight:400;font-style:italic;text-align:left;color:var(--g1);vertical-align:bottom;padding:.2rem .9rem .3rem 0;border-bottom:1px solid var(--g2)}
td{vertical-align:top;padding:.28rem .9rem .28rem 0;border-bottom:1px solid var(--g3)}
td.r,th.r{text-align:right}
table.list{width:100%%;min-width:900px}
tr.pend td{color:var(--g1);font-style:italic}
table.cov td.c,table.cov th.c{text-align:center;padding-right:.5rem;width:2.6rem}
table.cov th .n{font-style:normal;color:var(--ink)}
table.cov tr.grp td{border-bottom:0;padding-top:1.1rem;color:var(--g1);font-size:.8rem}
table.cov a{text-decoration-color:var(--g3)}
svg.mk{display:inline-block;width:14px;height:14px;min-width:0;vertical-align:-2px}
span.pend{display:block;font-style:italic;color:var(--g1)}
td code{white-space:nowrap}
footer{margin-top:5rem;font-size:.86rem;color:var(--g1)}
svg text{font-family:%(font)s;fill:var(--ink);font-size:12px}
@media (max-width:900px){
h1,h2,h3,p,ul,ol,figcaption,figure.col{width:100%%}
h1{font-size:2rem}h2{font-size:1.45rem;margin-top:3.5rem}
.row{display:block}
figure.wide{width:100%%;margin-left:0}
aside.mn{margin:0 0 1rem 1.1rem;padding-top:0}
figure aside.mn{margin-top:.7rem}
nav ol{columns:1}
}
"""


def page_css():
    c = {"font": SERIF}
    for k, v in (("p", "paper"), ("i", "ink"), ("1", "g1"), ("2", "g2"), ("3", "g3"), ("a", "acc")):
        c["l" + k], c["d" + k] = LIGHT[v], DARK[v]
    var = {k: "var(--%s)" % k for k in LIGHT}
    svg = SVG_CSS % dict(var, font="inherit")
    svg = "\n".join("svg " + ln.replace("}.", "}\nsvg .") for ln in svg.strip().split("\n")[1:])
    return (CSS % c).strip() + "\n" + svg


def notes(b):
    if not b.get("n"):
        return []
    return ['<aside class="mn">'] + ["<p>%s</p>" % prose(n) for n in b["n"]] + ["</aside>"]


def blocks(body, D):
    """The blocks of a plate. A block with notes is a row: the notes stand
    beside it on a wide page and under it on a narrow one."""
    out = []
    for b in body:
        row = bool(b.get("n")) and "fig" not in b
        if row:
            out.append('<div class="row">')
        if "p" in b:
            out.append("<p%s>%s</p>" % (' class="lead"' if b.get("lead") else "", prose(b["p"])))
        elif "h" in b:
            out.append("<h3>%s</h3>" % prose(b["h"]))
        elif "ul" in b or "ol" in b:
            tag = "ul" if "ul" in b else "ol"
            out.append("<%s>" % tag)
            out.extend("<li>%s</li>" % prose(i) for i in b[tag])
            out.append("</%s>" % tag)
        elif "fig" in b:
            out.append('<figure class="%s">' % b.get("cls", "wide"))
            out.append('<div class="scroll">')
            out.append(FIGS[b["fig"]](D))
            out.append("</div>")
            out.append('<div class="row">')
            out.append("<figcaption>%s</figcaption>" % prose(b.get("cap", "")))
            out.extend(notes(b))
            out.append("</div>")
            out.append("</figure>")
        if row:
            out.extend(notes(b))
            out.append("</div>")
    return out


def build(D, only=None):
    del REFS[:]
    P = D["plates"]
    out = ["<!doctype html>", '<html lang="en">', "<head>", '<meta charset="utf-8">',
           '<meta name="viewport" content="width=device-width, initial-scale=1">',
           "<title>%s</title>" % esc(P["title"]),
           '<meta name="description" content="%s">' % esc(P["description"]),
           "<style>", page_css(), "</style>", "</head>", "<body>", "<article>", "<header>",
           '<p class="kicker"><a href="./">wholesky</a></p>', "<h1>%s</h1>" % prose(P["title"])]
    out.extend(blocks(P["lead"], D))
    out.append("</header>")
    out.append("<nav>")
    out.append("<ol>")
    for pl in P["plates"]:
        out.append('<li><span class="n">%d</span><a href="#%s">%s</a></li>' % (pl["no"], pl["id"], prose(pl["title"])))
    out.append("</ol>")
    out.append("</nav>")
    for pl in P["plates"]:
        if only and pl["id"] != only:
            continue
        out.append('<section id="%s">' % pl["id"])
        out.append('<h2><span class="no">Plate %d</span>%s</h2>' % (pl["no"], prose(pl["title"])))
        out.extend(blocks(pl["body"], D))
        out.append("</section>")
    out.append('<section id="keeping">')
    out.append("<h2>%s</h2>" % prose(P["keeping"]["title"]))
    out.extend(blocks(P["keeping"]["body"], D))
    out.append("</section>")
    out.append("<footer>")
    out.extend(blocks(P["footer"], D))
    out.append("</footer>")
    out.extend(["</article>", "</body>", "</html>"])
    return "\n".join(out) + "\n"


def data():
    return {n: load(n) for n in sorted(f[:-5] for f in os.listdir(DATA) if f.endswith(".json"))}


# ---------------------------------------------------------------- the check

def anchors(path):
    """The anchors of the headings of a Markdown file, by GitHub's rule."""
    seen, out, fence = {}, set(), False
    with open(path, encoding="utf-8") as fh:
        for ln in fh:
            if ln.startswith("```"):
                fence = not fence
            m = re.match(r"#{1,6}\s+(.*)", ln)
            if fence or not m:
                continue
            t = re.sub(r"\[([^\]]*)\]\([^)]*\)", r"\1", m.group(1).strip())
            a = re.sub(r"[^\w\- ]", "", t.lower()).replace(" ", "-")
            n = seen.get(a, 0)
            seen[a] = n + 1
            out.add(a if n == 0 else "%s-%d" % (a, n))
    return out


def check(D, page, sheet):
    bad = []
    have_jetway = os.path.isdir(JETWAY)
    if not have_jetway:
        print("jetway is not beside the repository: its packages and its headings are not checked")
    sysn = systems(D)
    M = D["messages"]
    fmts = {f["id"] for f in M["formats"]}
    for m in M["messages"]:
        for s in [m["from"]] + m["to"]:
            if s not in sysn:
                bad.append("message %s names the system %s, which parties.json does not have" % (m["id"], s))
        for k in [m["format"]] + ([m["also"]] if m.get("also") else []):
            if k not in fmts:
                bad.append("message %s names the format %s" % (m["id"], k))
        if m["basis"] not in M["basis"]:
            bad.append("message %s names the basis %s" % (m["id"], m["basis"]))
    for st in M["steps"]:
        if st["system"] not in sysn:
            bad.append("step %s names the system %s, which parties.json does not have" % (st["id"], st["system"]))

    def packages(owner, pks, pending):
        for pk in pks:
            if pk.startswith("jetway:"):
                if not have_jetway:
                    continue
                path = os.path.join(JETWAY, pk[len("jetway:"):])
            else:
                path = os.path.join(ROOT, pk)
            if not os.path.exists(path):
                if pending:
                    print("pending: %s names %s, which is not here yet" % (owner, pk))
                else:
                    bad.append("%s names the package %s, which does not exist" % (owner, pk))

    for m in M["messages"]:
        packages("message " + m["id"], m.get("package", []), m.get("pending"))
    for f in M["formats"]:
        packages("format " + f["id"], f.get("package", []), False)
    for s in sysn.values():
        packages("system " + s["id"], s.get("package", []), False)
    for row in D.get("coverage", {}).get("systems", []):
        packages("coverage " + row["id"], row.get("package", []), False)
        if row["status"] not in ("full", "part", "none"):
            bad.append("coverage %s has the status %s" % (row["id"], row["status"]))

    refs = set(REFS)
    for m in M["messages"] + M["steps"] + M["money"]:
        refs.update(m.get("src", []))
    cache = {}
    for ref in sorted(refs):
        base = JETWAY if ref.startswith("jetway:") else ROOT
        if ref.startswith("jetway:") and not have_jetway:
            continue
        rel = ref.split(":", 1)[-1] if ref.startswith("jetway:") else ref
        path, _, anchor = rel.partition("#")
        full = os.path.join(base, path)
        if not os.path.exists(full):
            bad.append("the link %s names a file that does not exist" % ref)
            continue
        if anchor and path.endswith(".md"):
            if full not in cache:
                cache[full] = anchors(full)
            if anchor not in cache[full]:
                bad.append("the link %s names no heading" % ref)

    ids = re.findall(r'\sid="([^"]+)"', page)
    for i in sorted(set(ids)):
        if ids.count(i) > 1:
            bad.append("the id %s is %d times in the page" % (i, ids.count(i)))
    for m in re.finditer(r'href="#([^"]+)"', page):
        if m.group(1) not in ids:
            bad.append("the link #%s names no id of the page" % m.group(1))
    for path, want in ((PAGE, page), (SHEET, sheet)):
        try:
            with open(path, encoding="utf-8") as fh:
                got = fh.read()
        except IOError:
            got = None
        if got != want:
            bad.append("%s is not what the data gives: run scripts/atlas.py" % os.path.relpath(path, ROOT))
    for b in bad:
        print("FAIL: " + b)
    print("atlas: %d plates, %d messages, %d steps, %d links checked, %d faults" % (
        len(D["plates"]["plates"]), len(M["messages"]), len(M["steps"]), len(refs), len(bad)))
    return 1 if bad else 0


def main():
    D = data()
    if "--lint" in sys.argv:
        whole_system(D, lint=True)
        return 0
    if "--only" in sys.argv:
        # a page with 1 plate, to look at it alone: --only ID FILE
        i = sys.argv.index("--only")
        with open(sys.argv[i + 2], "w", encoding="utf-8") as fh:
            fh.write(build(D, sys.argv[i + 1]))
        return 0
    page = build(D)
    sheet = whole_system(D, standalone=True).svg(standalone=True)
    if "--check" in sys.argv:
        return check(D, page, sheet)
    with open(PAGE, "w", encoding="utf-8") as fh:
        fh.write(page)
    with open(SHEET, "w", encoding="utf-8") as fh:
        fh.write(sheet)
    print("wrote %s and %s" % (os.path.relpath(PAGE, ROOT), os.path.relpath(SHEET, ROOT)))
    return 0


if __name__ == "__main__":
    sys.exit(main())
