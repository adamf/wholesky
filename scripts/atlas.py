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
    return CODE.sub(lambda m: '<%s class="sc">%s</%s>' % (tag, m.group(1), tag), esc(s)).replace(" %", "\u00a0%")


def href(ref):
    """The address of a document of this repository or of jetway."""
    REFS.append(ref)
    if ref.startswith("jetway:"):
        return JBLOB + ref[len("jetway:"):]
    return BLOB + ref


PLATE_NO = {}  # the number of each plate of the page, by its id
PLATE = re.compile(r"\{([Pp])late ([a-z0-9-]+)\}")
QUOTED = {}  # the data files, for the words that quote a value of them
QUOTE = re.compile(r"\{([a-z][a-z0-9-]*(?:\.[a-z0-9_-]+)+)(?::(\d))?\}")


def quoted(path, places=None):
    """The value at a path of the data, as the words have it: week.seed0.fuel
    is the key fuel of the key seed0 of week.json. A step of a path into a
    list is its place, from 0. A colon and a digit after the path give a
    number its decimal places, so that a load of 0.82 is 0.820."""
    o = QUOTED
    for k in path.split("."):
        o = o[int(k)] if isinstance(o, list) else o[k]
    if isinstance(o, bool) or isinstance(o, (dict, list)) or o is None:
        raise KeyError("%s is no number and no words" % path)
    if isinstance(o, int):
        return commas(o)
    if isinstance(o, float):
        return ("\u2212" if o < 0 else "") + (str(abs(o)) if places is None else "%.*f" % (int(places), abs(o)))
    return o


def fill(s):
    """The words of the data, with {plate id} as the number of that plate
    and {file.key.key} as the value that a data file has there. A figure
    that will be measured again is then in 1 place: its data file."""
    s = PLATE.sub(lambda m: "%slate\u00a0%d" % (m.group(1), PLATE_NO[m.group(2)]), s)
    return QUOTE.sub(lambda m: quoted(m.group(1), m.group(2)), s)


def prose(s):
    """A paragraph of the data: [words](path#anchor) is a link, `x` is code,
    {plate id} is the number of that plate, and {file.key} quotes the data."""
    s = fill(s)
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
.d{fill:%(ink)s}.d1{fill:%(g1)s}.dg{fill:%(g2)s}.dh{fill:%(g3)s}.da{fill:%(acc)s}.dp{fill:%(paper)s}
.bo{fill:none;stroke:%(g2)s;stroke-width:.6}
.band{fill:%(g3)s}.band2{fill:%(g2)s}
"""


class Fig:
    """An SVG figure. The classes take their colours from the page."""

    def __init__(self, w, h, label, minw=None, y0=0):
        # y0 cuts an empty band off the top of a figure that is in the page
        self.w, self.h, self.label, self.minw, self.y0 = w, h, label, minw, y0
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
        y0 = 0 if standalone else self.y0
        head = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 %d %d %d" role="img" aria-label="%s"' % (y0, self.w, self.h - y0, esc(self.label))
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
        "midnight": "at midnight", "days": "in the days after",
        "hold": "at the minute at which the flight leaves its hold"}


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
        self.FX = {"out": self.DX1, "off": self.DX1 + 44, "hold": self.DX1 + 104, "on": self.DX1 + 150, "in": self.DX1 + 188}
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
    g = Fig(S.W, S.H, "The passenger airline system on 1 sheet. Time runs across, from the booking window to the settlement. Each stave is a system of a party. Each vertical mark is a message from its sender to its receiver.", minw=1240, y0=34)
    ROW, y = S.ROW, S.y
    right = S.W - 6

    # the head of the sheet
    if standalone:
        g.text(0, 20, "The passenger airline system: 1 flight, from the booking window to the settlement", "tt")
    ky = 46
    key = [("l", "d", "a message on the wire, from sender to receiver"),
           ("lg", "dg", "a file, an act or an event that crosses no socket")]
    if any(e.get("pending") and e.get("sheet") is not None for e in D["messages"]["messages"] + D["messages"]["steps"]):
        key.append(("l dash", "", "not on the main branch"))
    for i, (line, fill, words) in enumerate(key):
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
    W, LABX, X0, LH = 1500, 128, 308, 13.5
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
        if t == "H":  # in the air: the minute at which a flight leaves its hold
            return xoff + CUT / 2.0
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
            key = {"out": 0, "off": ex["taxi_out"], "hold": "H", "on": "L+0", "in": "L+%d" % ex["taxi_in"]}[t]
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


# ---------------------------------------------------------------- plate 7

def share_bars(b):
    """Bars of 100 parties: money back, another flight, accept."""
    out = ['<svg class="mk" viewBox="0 0 330 %d" style="width:330px;height:%dpx" role="img" aria-label="shares of 100 parties">' % (34 + 20 * len(b["rows"]), 34 + 20 * len(b["rows"]))]
    x = [0]
    for j, name in enumerate(b["legend"]):
        pass
    for i, row in enumerate(b["rows"]):
        y = 16 + i * 20
        x0 = 0
        for j, v in enumerate(row[1:]):
            w = v * 2.0
            out.append('<rect x="%s" y="%s" width="%s" height="8" class="%s"/>' % (num(x0), y, num(w - 1.5), ("da", "band2", "band")[j]))
            out.append('<text x="%s" y="%s" class="ts num%s">%d</text>' % (num(x0 + 1), y - 3, " ta" if j == 0 else "", v))
            x0 += w
        out.append('<text x="208" y="%s" class="ts tg">%s</text>' % (y + 8, esc(row[0])))
    y = 16 + len(b["rows"]) * 20 + 4
    x0 = 0
    for j, name in enumerate(b["legend"]):
        out.append('<rect x="%s" y="%s" width="7" height="7" class="%s"/>' % (num(x0), y, ("da", "band2", "band")[j]))
        out.append('<text x="%s" y="%s" class="ts tg">%s</text>' % (num(x0 + 11), y + 7, esc(name)))
        x0 += 22 + tw(name, 10.4)
    out.append("</svg>")
    return "".join(out)


def amount_bars(b):
    top = max(r[1] for r in b["rows"])
    h = 28 * len(b["rows"]) + 2
    out = ['<svg class="mk" viewBox="0 0 330 %d" style="width:330px;height:%dpx" role="img" aria-label="2 amounts of dollars">' % (h, h)]
    for i, (name, v) in enumerate(b["rows"]):
        y = 13 + i * 28
        w = v * 120.0 / top
        out.append('<rect x="0" y="%d" width="%s" height="7" class="%s"/>' % (y, num(w), "da" if v == top else "band2"))
        out.append('<text x="%s" y="%d" class="ts num">$%s</text>' % (num(w + 5), y + 7, commas(v)))
        out.append('<text x="0" y="%d" class="ts tg">%s</text>' % (y - 3, esc(name)))
    out.append("</svg>")
    return "".join(out)


def steps_table(D, I, heads):
    """A table of steps in the order of time: what happens, the rule, what a seat sets, and a figure."""
    dep = {d["key"]: d["name"] for d in D["seat"]["departments"]}
    out = ['<table class="list irr">', "<thead><tr>%s</tr></thead>" % "".join("<th>%s</th>" % h for h in heads), "<tbody>"]
    for s in I["steps"]:
        REFS.append(s["src"])
        bars = ""
        if s.get("bars"):
            bars = share_bars(s["bars"]) if s["bars"]["kind"] == "shares" else amount_bars(s["bars"])
        who = '<span class="who">%s</span>' % caps(dep[s["dept"]]) if s.get("dept") else ""
        measured = caps(fill(s["measured"]))
        src = ' <a href="%s">source</a>' % esc(href(s["src"]))
        out.append('<tr%s><td class="when">%s</td><td>%s</td><td class="auto">%s</td><td>%s%s</td><td>%s</td><td class="meas">%s%s%s</td></tr>' % (
            ' class="brk"' if s.get("breaks") else "", caps(s["when"]), caps(s["what"]), caps(s["auto"]), who, caps(s["seat"]),
            " ".join("<code>%s</code>" % esc(l) for l in s["levers"]), bars, measured, src))
    out += ["</tbody>", "</table>"]
    return "\n".join(out)


FIGS["irregular"] = lambda D: steps_table(D, D["irregular"], ("When", "What happens", "The rule of the autopilot", "The seat decides", "Levers", "Measured"))
FIGS["front_seat"] = lambda D: steps_table(D, D["front"], ("When", "What happens", "The rule of a carrier that sets nothing", "The pricing seat sets", "Levers", "On the scorecard, and on the measured day"))


# ---------------------------------------------------------------- plate 8

def spark(vals, w=96, h=24, zero=False, cls="l"):
    """A sparkline of vals, with its lowest and its highest value marked."""
    lo, hi = (0 if zero else min(vals)), max(vals)
    span = float(hi - lo) or 1.0
    pts = [(3 + i * (w - 6) / float(len(vals) - 1), h - 3 - (v - lo) * (h - 6) / span) for i, v in enumerate(vals)]
    d = "M" + " L".join("%s %s" % (num(x), num(y)) for x, y in pts)
    i_hi, i_lo = vals.index(max(vals)), vals.index(min(vals))
    said = lambda v: commas(v) if float(v).is_integer() else num(v)
    return ('<svg class="mk" viewBox="0 0 %d %d" style="width:%dpx;height:%dpx" role="img" aria-label="from %s to %s">'
            '<path d="%s" class="%s"/><circle cx="%s" cy="%s" r="1.9" class="da"/><circle cx="%s" cy="%s" r="1.9" class="dg"/></svg>') % (
        w, h, w, h, said(min(vals)), said(max(vals)), d, cls, num(pts[i_hi][0]), num(pts[i_hi][1]), num(pts[i_lo][0]), num(pts[i_lo][1]))


def days_table(C):
    """A table of days with a sparkline at the head of each column. A day
    that has "off" is a day on which fewer flights fly. "more" is other
    days under the first ones: a day of them can have fewer columns."""
    REFS.append(C["src"])
    cols, days = C["columns"], C["days"]
    dense = len(cols) > 9

    def cell(v, c):
        if v is None:
            return ""
        return ("%%.%df" % c["dec"]) % v if c.get("dec") else commas(v)

    def row(d):
        return '<tr%s><td>%s</td>%s</tr>' % (' class="off"' if d.get("off") else "", d["day"],
                                           "".join('<td class="r">%s</td>' % cell(d.get(c["key"]), c) for c in cols))

    out = ['<table class="list cal%s">' % (" dense" if dense else ""), "<thead>", "<tr><th></th>" + "".join('<th class="r">%s</th>' % caps(c["name"]) for c in cols) + "</tr>",
           '<tr class="sp"><th>%s</th>' % caps(C.get("head", "14 days")) + "".join('<th class="r">%s</th>' % spark([d[c["key"]] for d in days], 62 if dense else 96) for c in cols) + "</tr>",
           "</thead>", "<tbody>"]
    for i, d in enumerate(days):
        out.append(row(d))
        if i == 6:
            out[-1] = out[-1].replace("<tr", '<tr data-w="1"', 1)
    lo = {c["key"]: min(d[c["key"]] for d in days) for c in cols}
    hi = {c["key"]: max(d[c["key"]] for d in days) for c in cols}
    out.append('<tr class="rng"><td>lowest to highest</td>%s</tr>' % "".join(
        '<td class="r">%s to %s</td>' % (cell(lo[c["key"]], c), cell(hi[c["key"]], c)) for c in cols))
    more = C.get("more")
    if more:
        REFS.append(more["src"])
        out.append('<tr class="sub"><td colspan="%d">%s</td></tr>' % (len(cols) + 1, caps(more["title"])))
        out.extend(row(d) for d in more["days"])
    out += ["</tbody>", "</table>"]
    return "\n".join(out)


FIGS["baseline"] = lambda D: days_table(D["baseline"]["flights"])
FIGS["baseline_defects"] = lambda D: days_table(D["baseline"]["defects"])


def fig_delays(D):
    F = D["recorded-day"]["flights"]
    bins = F["arrival_delay_bins"]["bins"]
    W, H = 1500, 330
    g = Fig(W, H, "The arrival delays of 2,327 flights of 1 carrier on 1 day, as a count by minutes of delay, and the minutes of delay by cause for each hour of the day.", minw=1240)
    # the count of flights by arrival delay
    x0, bw, y0, hh = 40, 12.4, 250, 200
    top = max(n for b, n in bins)
    k = hh / float(top)
    g.text(x0, 16, "FLIGHTS BY ARRIVAL DELAY", "tg")
    g.text(x0, 31, "%s flights with an arrival time, in bins of 5 minutes" % commas(F["with_arrival_delay"]), "ts tg")
    for i, (b, n) in enumerate(bins):
        if n:
            g.rect(x0 + i * bw, y0 - n * k, bw - 1.6, n * k, "da" if b >= 15 else "d")
    g.line(x0, y0 + 0.5, x0 + len(bins) * bw, y0 + 0.5, "lg")
    for b, lab in ((-60, "60 early"), (-30, "30"), (0, "on time"), (15, "15"), (30, "30"), (60, "60"), (120, "120"), (180, "180 late or more")):
        i = (b + 60) // 5
        g.line(x0 + i * bw, y0, x0 + i * bw, y0 + 5, "lg")
        g.text(x0 + i * bw, y0 + 17, lab, "ts tg num", "middle" if b not in (-60, 180) else ("start" if b == -60 else "end"))
    g.text(x0 + [n for b, n in bins].index(top) * bw - 5, y0 - top * k + 8, "%d flights" % top, "ts num", "end")
    late = F["late_15"]
    i15 = (15 + 60) // 5
    g.text(x0 + (i15 + 4) * bw, y0 - 96, "%d flights arrive 15 minutes late or more:" % late, "ta")
    g.text(x0 + (i15 + 4) * bw, y0 - 81, "%.1f %% of %s" % (100.0 * late / F["with_arrival_delay"], commas(F["with_arrival_delay"])), "ta num")
    # the minutes by cause, for each hour of scheduled departure
    names = (("NASDelay", "the airspace system"), ("LateAircraftDelay", "a late aircraft"), ("CarrierDelay", "the carrier"), ("WeatherDelay", "weather"))
    x1, cw, rh = 760, 26, 52
    peak = max(max(F["cause_minutes_by_hour"][c]) for c, _ in names)
    g.text(x1, 16, "MINUTES OF DELAY BY CAUSE", "tg")
    g.text(x1, 31, "for each hour of the scheduled departure, on 1 scale. The hour is local.", "ts tg")
    for r, (c, name) in enumerate(names):
        yb = 92 + r * rh
        vals = F["cause_minutes_by_hour"][c]
        g.line(x1, yb + 0.5, x1 + 24 * cw, yb + 0.5, "lh")
        for h, v in enumerate(vals):
            if v:
                g.rect(x1 + h * cw + 1, yb - v * 40.0 / peak, cw - 3, v * 40.0 / peak, "d")
        g.text(x1 + 24 * cw + 10, yb - 12, name, "")
        g.text(x1 + 24 * cw + 10, yb + 1, "%s min" % commas(F["cause_minutes"][c]), "ts tg num")
        hm = vals.index(max(vals))
        g.text(x1 + hm * cw + cw / 2.0 - 1, yb - max(vals) * 40.0 / peak - 4, commas(max(vals)), "ts tg num", "middle")
    yb = 92 + 3 * rh
    for h in range(0, 24, 3):
        g.text(x1 + h * cw + cw / 2.0, yb + 16, "%02d" % h, "ts tg num", "middle")
    dep = F["departures_by_hour"]
    for h, v in enumerate(dep):
        g.rect(x1 + h * cw + 1, yb + 50 - v * 20.0 / max(dep), cw - 3, v * 20.0 / max(dep), "band2")
    g.text(x1 + 24 * cw + 10, yb + 38, "departures", "")
    g.text(x1 + 24 * cw + 10, yb + 51, "%d at the most" % max(dep), "ts tg num")
    return g.svg()


FIGS["delays"] = fig_delays


# ---------------------------------------------------------------- the plate of revenue management

def fig_window(D):
    R = D["rm"]
    fr = R["frames"]["starts"]
    for k in ("frames", "cancel", "limits", "readings", "trial", "network"):
        REFS.append(R[k]["src"])
    W, H, XL, XR, ay = 1500, 150, 150, 1410, 44
    g = Fig(W, H, "The booking window of a flight: 63 days in 16 time frames, which are shorter near the departure. Under it, the probability that a booking with a refund is cancelled on a day.", minw=1240)

    def x(d):
        return XR - d * (XR - XL) / 63.0

    g.text(0, 14, "THE BOOKING WINDOW", "tg")
    g.text(XL + 100, 14, "days before departure, at the start of each of the 16 time frames", "ts tg ti")
    g.line(x(63), ay, x(0), ay, "l")
    for i, d in enumerate(fr):
        g.line(x(d), ay - 5, x(d), ay + 5, "lb")
        g.text(x(d), ay - 10, str(d), "ts num", "middle")
        if i + 1 < len(fr):
            g.text((x(d) + x(fr[i + 1])) / 2.0, ay + 17, str(i + 1), "ts tg2 num", "middle")
    g.text(x(0) + 10, ay + 17, "16", "ts tg2 num")
    g.text(0, ay + 17, "frame", "ts tg2")
    g.text(x(0) + 10, ay - 10, "the day", "ts tg")
    # the cancellations of a fare with a refund
    c = R["cancel"]["fares"][0]["pct_day"]
    yb, k = ay + 86, 10.0
    g.text(0, yb - 22, "A BOOKING IS", "tg")
    g.text(0, yb - 8, "CANCELLED", "tg")
    g.line(x(63), yb, x(0), yb, "lh")
    g.path("M%s %s L%s %s L%s %s L%s %s" % (num(x(63)), num(yb - c * k), num(x(7)), num(yb - c * k), num(x(7)), num(yb - 2 * c * k), num(x(0)), num(yb - 2 * c * k)), "lb")
    g.text(x(63) + 4, yb - c * k - 6, "%s %% on each day that a booking with a refund is held (classes %s)" % (c, R["cancel"]["fares"][0]["classes"]), "ts")
    g.text(x(7) - 6, yb - 2 * c * k + 4, "%s %% from 7 days before" % (2 * c), "ts", "end")
    o = R["cancel"]["fares"]
    g.text(x(63) + 4, yb + 14, "%s %% for a fare that %s, and %s %% for a fare that %s: under the width of this line" % (o[1]["pct_day"], o[1]["fare"], o[2]["pct_day"], o[2]["fare"]), "ts tg")
    return g.svg()


FIGS["window"] = fig_window


def fig_rm(D):
    R = D["rm"]
    W, H, top, ph = 1500, 268, 62, 160
    g = Fig(W, H, "4 small figures of revenue management: nested limits, 3 ways to read a record, a trial that learns, and what the network programme earns.", minw=1240)

    def head(x, title, sub):
        g.text(x, 14, title, "fb")
        for i, s in enumerate(sub):
            g.text(x, 28 + i * 12, s, "ts tg")

    # 1, the limits nest
    L = R["limits"]
    x0 = 0
    head(x0, "The limits nest", ["The example plan of the document,", "for 1 flight. A drawn example."])
    k = 250.0 / L["cabin_limit"]
    rows = [("the main cabin", L["cabin_limit"])] + [("%s and each class below" % c["class"], c["limit"]) for c in L["classes"]]
    for i, (name, n) in enumerate(rows):
        yy = top + 22 + i * 36
        g.rect(x0, yy, max(n * k, 0.8), 7, "d" if i else "band2")
        g.text(x0, yy - 5, name, "ts")
        g.text(x0 + max(n * k, 0.8) + 6, yy + 7, "%d bookings" % n if n else "0: closed", "ts tg num")
    # 2, 3 ways to read a record, by cabin
    Q = R["readings"]
    x0 = 345
    head(x0, "3 ways to read a record", ["Fares of a day in millions of dollars, in the last", "5 days of 38 at a peak. Seed %d of %d." % (Q["seed"], Q["seeds"])])
    bx, k = x0 + 122, 5.6
    for i, r in enumerate([{"name": "Fixed limits", "main": Q["fixed_main"]}] + Q["rows"]):
        yy = top + 8 + i * 40
        t = " ta" if r.get("breaks") else ""
        g.text(x0, yy + 8, r["name"].split(",")[0], "ts" + t)
        g.rect(bx, yy, r["main"] * k - 1, 8, "band")
        if "front" in r:
            g.rect(bx + r["main"] * k, yy, r["front"] * k, 8, "d1")
            g.text(bx + r["all"] * k + 6, yy + 8, "%.2f" % r["all"], "ts num" + t)
            g.text(bx, yy + 21, "main cabin %.2f, %s in 30 days. In front %.2f" % (r["main"], ("+" if r["change"] > 0 else "") + pct(r["change"]), r["front"]), "ts num" + (t or " tg"))
        else:
            g.text(bx + r["main"] * k + 6, yy + 8, "%.2f" % r["main"], "ts num")
            g.text(bx, yy + 21, "main cabin alone: the table has no cabin in front", "ts tg")
    # 3, a trial that learns
    T = R["trial"]
    x0 = 800
    head(x0, "A trial that learns", ["The change in a day's fares under a plan that", "reads sales as demand, by the days that each arm learns."])
    px = 11.0

    def yt(v):
        return top + 10 - v * (ph - 10) / 7.5

    g.line(x0, yt(0), x0 + 18 * px + 30, yt(0), "lg")
    g.text(x0 + 18 * px + 34, yt(0) + 4, "the plan in force", "ts tg")
    pts = [(x0 + r["learn"] * px, yt(r["change"])) for r in T["rows"]]
    g.path("M" + " L".join("%s %s" % (num(a), num(b)) for a, b in pts), "la")
    for (px_, py_), r in zip(pts, T["rows"]):
        g.dot(px_, py_, 2.6, "da")
        g.text(px_ + 8, py_ + 4, "−%.2f %%" % abs(r["change"]), "ts ta num", raw=True)
        if r["learn"] == 0:
            g.text(px_ + 8, py_ - 9, "%d s for the trial" % r["seconds"], "ts tg num")
        else:
            g.text(px_ + 8, py_ + 16, "%d s" % r["seconds"], "ts tg num")
        g.text(px_, top + ph + 18, "%d days" % r["learn"] if r["learn"] else "0", "ts tg num", "middle")
    # 4, the network programme
    N = R["network"]
    x0 = 1150
    head(x0, "The network programme", ["The gain in a day's fares over legs sold alone,", "by the share of the seats that fly full."])

    def xn(f):
        return x0 + (f - 0.68) * 250 / 0.20

    def yn(v):
        return top + ph - v * ph / 2.0

    g.line(x0, yn(0), x0 + 262, yn(0), "lg")
    for f in (0.70, 0.75, 0.80, 0.85):
        g.line(xn(f), yn(0), xn(f), yn(0) + 4, "lg")
        g.text(xn(f), top + ph + 18, "%.2f" % f, "ts tg num", "middle")
    ch = [(xn(f), yn(v)) for f, v in N["chart"]]
    g.path("M" + " L".join("%s %s" % (num(a), num(b)) for a, b in ch), "lg")
    for (a, b), (f, v) in zip(ch, N["chart"]):
        g.dot(a, b, 2.4, "dp")
        g.add('<circle cx="%s" cy="%s" r="2.4" class="lg"/>' % (num(a), num(b)))
        g.text(a - 6, b - 4, "%.1f" % v, "ts tg num", "end")
    g.text(ch[1][0] - 40, ch[1][1] - 22, "the chart of the simulator,", "ts tg", "end")
    g.text(ch[1][0] - 40, ch[1][1] - 10, "read by eye", "ts tg", "end")
    wd = [(xn(r["full"]), yn(r["gain"])) for r in N["world"]]
    g.path("M" + " L".join("%s %s" % (num(a), num(b)) for a, b in wd), "l")
    for (a, b), r in zip(wd, N["world"]):
        g.dot(a, b, 2.6)
        g.text(a + (7 if r["full"] > 0.8 else -4), b + (14 if r["full"] < 0.86 else 4), "+%.2f %%" % r["gain"], "ts num", None if r["full"] > 0.8 else "end")
    g.text(wd[0][0] - 4, wd[0][1] + 27, "this world,", "ts", "end")
    g.text(wd[0][0] - 4, wd[0][1] + 39, "an ordinary day", "ts", "end")
    return g.svg()


FIGS["rm"] = fig_rm


# ---------------------------------------------------------------- the plate of the seat

def dots(n, cls="d", shape="dot"):
    """A row of n marks, to count by eye."""
    if not n:
        return ""
    w = n * 7 + 1
    body = "".join('<circle cx="%d" cy="5" r="2.3" class="%s"/>' % (4 + i * 7, cls) if shape == "dot"
                   else '<rect x="%d" y="2.7" width="4.6" height="4.6" class="%s"/>' % (2 + i * 7, cls) for i in range(n))
    return '<svg class="mk" viewBox="0 0 %d 10" style="width:%dpx;height:10px" role="img" aria-label="%d">%s</svg>' % (w, w, n, body)


def fig_seat(D):
    S = D["seat"]
    deps = S["departments"]
    nq = sum(len(d["asks"]) for d in deps)
    nl = sum(len(d["levers"]) for d in deps)
    out = ['<table class="list seat">',
           "<thead><tr><th>Department</th><th>The rule of the autopilot</th><th>The simulator asks the seat <span class=\"n\">%d questions</span></th><th>From</th><th>Levers <span class=\"n\">%d</span></th></tr></thead>" % (nq, nl),
           "<tbody>"]
    for d in deps:
        asks = "".join("<li>%s</li>" % caps(a) for a in d["asks"])
        levers = " ".join("<code>%s</code>" % esc(l) for l in d["levers"])
        if d.get("uses"):
            levers += '<span class="pend">%s %s of operations control</span>' % (
                "and" if d["levers"] else "none of its own:", " and ".join("<code>%s</code>" % esc(l) for l in d["uses"]))
        out.append('<tr><td><code>%s</code><br>%s</td><td>%s</td><td>%s<ul>%s</ul></td><td>%s</td><td>%s<div>%s</div></td></tr>' % (
            esc(d["key"]), caps(d["name"]), caps(d["rule"]),
            dots(len(d["asks"])) or '<span class="pend">no question</span>', asks, caps(d["from"]),
            dots(len(d["levers"]), "dg", "sq"), levers))
    out += ["</tbody>", "</table>"]
    return "\n".join(out)


FIGS["seat"] = fig_seat


def fig_tools(D):
    S = D["seat"]
    n = sum(len(t["tools"]) for t in S["tools"])
    out = ['<table class="list tools">', "<thead><tr><th>The tools are for</th><th>Tools <span class=\"n\">%d</span></th></tr></thead>" % n, "<tbody>"]
    for t in S["tools"]:
        out.append("<tr><td>%s</td><td>%s %s</td></tr>" % (caps(t["for"]), dots(len(t["tools"]), "dg", "sq"),
                                                         " ".join("<code>%s</code>" % esc(x) for x in t["tools"])))
    out += ["</tbody>", "</table>"]
    return "\n".join(out)


FIGS["tools"] = fig_tools


# ---------------------------------------------------------------- the plate of what is built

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
            lacks = prose(s["lacks"])
            if pend:
                lacks += ' <span class="pend">Pending: %s</span>' % prose(pend["adds"])
            out.append('<tr><td><a href="%s">%s</a></td>%s<td>%s</td><td>%s</td><td>%s</td></tr>' % (
                esc(href(s["src"])), caps(s["name"]), "".join(cells), prose(s["has"]), lacks,
                ", ".join("<code>%s</code>" % esc(p.replace("jetway:", "")) for p in s["package"])))
    out += ["</tbody>", "</table>"]
    return "\n".join(out)


FIGS["coverage"] = fig_coverage


# ---------------------------------------------------------------- plate 6: the bridge to an airline

def spread(ys, gap):
    """The places of labels, moved apart until each 2 are gap apart."""
    out = list(ys)
    order = sorted(range(len(out)), key=lambda i: out[i])
    for _ in range(400):
        moved = False
        for a, b in zip(order, order[1:]):
            d = out[b] - out[a]
            if d < gap - 0.01:
                out[a] -= (gap - d) / 2.0
                out[b] += (gap - d) / 2.0
                moved = True
        if not moved:
            break
    return out


def pct(v, dec=1):
    """A per cent, with a true minus sign."""
    return ("−" if v < 0 else "") + ("%%.%df" % dec) % abs(v) + " %"


def head(g, x, y, s, cls="tg", anchor=None):
    """A head of a figure, in small capitals."""
    g.text(x, y, '<tspan class="sc">%s</tspan>' % esc(s.upper()), cls, anchor, raw=True)


def hollow(g, x, y, r=2.8, cls="l"):
    """A dot that is not full: a figure that is worked out, or an estimate."""
    g.add('<circle cx="%s" cy="%s" r="%s" class="dp"/><circle cx="%s" cy="%s" r="%s" class="%s"/>' % (num(x), num(y), num(r), num(x), num(y), num(r), cls))


def bridge_table(B, label):
    """The lines of a day for a seat-mile, each beside the published figure of the airlines of its kind."""
    REFS.append(B["src"])
    W, RH, top = 1500, 21, 78
    LO, HI = 0.4, 3.0
    NAME, NUM, STRIP = 0, {}, {}
    x = 356
    for gr in B["groups"]:
        for c in gr["carriers"]:
            x += 64
            NUM[c["key"]] = x
        x += 76
        NUM[gr["pub"]] = x
        STRIP[gr["pub"]] = (x + 32, x + 292)
        x += 322
    right = x - 24
    rows = list(B["lines"])
    n = len(rows) + (1 if B.get("at_haul") else 0) + (1 if B.get("seats_full") else 0)
    H = top + n * RH + 30
    g = Fig(W, H, label, minw=1240)
    under = []  # a figure that is under the scale of a strip

    def sx(pub, r):
        a, b = STRIP[pub]
        r = min(max(r, LO), HI)
        return a + (b - a) * math.log(r / LO) / math.log(HI / LO)

    def show(v):
        return ("%.2f" % v) if v else "0"

    # the heads
    head(g, NAME, top - 30, "cents for a seat-mile")
    for gr in B["groups"]:
        for c in gr["carriers"]:
            words = wrap(c["name"], 10)
            for j, ln in enumerate(words):
                g.text(NUM[c["key"]], top - 30 - (len(words) - 1 - j) * 12, ln, "ts", "end")
        pub = gr["pub"]
        g.text(NUM[pub], top - 42, gr["pub_name"][0], "ts tg ti", "end")
        g.text(NUM[pub], top - 30, gr["pub_name"][1], "ts tg ti", "end")
        head(g, STRIP[pub][0], top - 54, "the world over the published figure")
        for r, lab in ((0.5, "0.5"), (0.8, "0.8"), (1.0, "1"), (1.2, "1.2"), (2.0, "2"), (3.0, "3")):
            g.text(sx(pub, r), top - 30, lab, "ts tg num", "middle")
            g.line(sx(pub, r), top - 24, sx(pub, r), top + n * RH - 8, "lg" if r == 1.0 else "lh")
    g.line(NAME, top - 20, right, top - 20, "lg")

    def strip(pub, yy, pairs):
        """pairs: the world's figure and the published one, for each carrier of a group."""
        for world, published in pairs:
            if world is None or not published:
                continue
            r = world / float(published)
            off = abs(r - 1) > 0.2
            xx = sx(pub, r)
            g.line(sx(pub, 1.0), yy, xx, yy, "la" if off else "lg")
            if r < LO:
                under.append(r)
                g.add('<path d="M%s %s l6 -3.2 v6.4z" class="da"/>' % (num(xx - 2), num(yy)))
            else:
                g.dot(xx, yy, 2.7, "da" if off else "d")

    def number(key, yy, v, cls=""):
        if v is None:
            g.text(NUM[key], yy + 4, "none", "ts tg2 ti", "end")
        else:
            g.text(NUM[key], yy + 4, show(v), ("num " + cls).strip(), "end")

    yy = top
    for ln in rows:
        if ln.get("sum"):
            g.line(NAME, yy - RH / 2.0 + 1, right, yy - RH / 2.0 + 1, "lh")
        said = []
        for gr in B["groups"]:
            vals = ", ".join("%s %s" % (c["name"], show(ln[c["key"]])) for c in gr["carriers"])
            pv = ln.get(gr["pub"])
            said.append("%s, beside %s." % (vals, "%s %s" % (show(pv), gr["pub_words"]) if pv is not None else "no published figure"))
        g.open("%s, in cents for a seat-mile: %s" % (ln["name"], " ".join(said)))
        g.text(NAME + (16 if ln.get("part") else 0), yy + 4, ln["name"], "fb" if ln.get("sum") else ("tg" if ln.get("part") else ""))
        for gr in B["groups"]:
            for c in gr["carriers"]:
                number(c["key"], yy, ln[c["key"]], "tg" if ln.get("part") else "")
            number(gr["pub"], yy, ln.get(gr["pub"]), "tg")
            strip(gr["pub"], yy, [(ln[c["key"]], ln.get(gr["pub"])) for c in gr["carriers"]])
        g.close()
        yy += RH
    if B.get("at_haul"):
        # the cost without fuel, each carrier beside the table at its own haul
        A = B["at_haul"]
        g.line(NAME, yy - RH / 2.0 + 1, right, yy - RH / 2.0 + 1, "lh")
        g.text(NAME, yy + 4, A["name"])
        for gr in B["groups"]:
            keys = [c["key"] for c in gr["carriers"]]
            for k in keys:
                number(k, yy, A[k][0])
            table = [A[k][1] for k in keys]
            words = "%.2f" % table[0] if len(table) == 1 else "%.2f to %.2f" % (min(table), max(table))
            g.text(NUM[gr["pub"]], yy + 4, words, ("ts " if len(table) > 1 else "") + "tg num", "end")
            strip(gr["pub"], yy, [tuple(A[k]) for k in keys])
        yy += RH
    if B.get("seats_full"):
        F = B["seats_full"]
        g.text(NAME, yy + 4, F["name"], "tg ti")
        for gr in B["groups"]:
            for k in [c["key"] for c in gr["carriers"]] + [gr["pub"]]:
                g.text(NUM[k], yy + 4, "%.3f" % F[k], "tg num", "end")
            strip(gr["pub"], yy, [(F[c["key"]], F[gr["pub"]]) for c in gr["carriers"]])
        yy += RH
    g.dot(NAME + 3, yy + 8, 2.7, "da")
    g.text(NAME + 12, yy + 12, "a line that is more than a fifth off the published figure", "ts tg")
    g.dot(NAME + 330, yy + 8, 2.7, "d")
    g.text(NAME + 339, yy + 12, "a line within a fifth of it", "ts tg")
    first = STRIP[B["groups"][0]["pub"]][0]
    g.text(first, yy + 12, "the scale of each strip is logarithmic", "ts tg ti")
    if under:
        g.add('<path d="M%s %s l6 -3.2 v6.4z" class="da"/>' % (num(first + 214), num(yy + 8)))
        g.text(first + 226, yy + 12, "under 0.4 of it", "ts tg")
    return g.svg()


FIGS["bridge"] = lambda D: bridge_table(D["bridge"]["us"], "A table of the revenue and the cost of 4 carriers of the United States for a seat-mile on the recorded day, by line, each beside the published figure of the airlines of its kind. A strip shows each line as a share of the published figure.")
FIGS["bridge_europe"] = lambda D: bridge_table(D["bridge"]["europe"], "A table of the revenue and the cost of 4 carriers of Europe for a seat-mile on 1 day, by line, each beside the published figure of airlines of the region. A strip shows each line as a share of the published figure.")


def fig_margin_steps(D):
    """The margin of the recorded day, step by step, as a chart over its own table."""
    S = D["bridge"]["steps"]
    REFS.append(S["src"])
    car, rows = S["carriers"], S["rows"]
    W, X0 = 1500, 170
    CW = (W - 44 - X0) / float(len(rows))
    top, ch = 98, 190
    lo, hi = -5.0, 45.0
    H = top + ch + 34 + len(car) * 17 + 34
    g = Fig(W, H, "The operating margin of 4 carriers on the recorded day at each step of the work, before the cabins and with them, with each carrier's report for 2025.", minw=1240)

    def cx(i):
        return X0 + i * CW + CW / 2.0

    def y(v):
        return top + ch - (v - lo) * ch / (hi - lo)

    def now(r):
        """A row of the world as it is: with the cabins."""
        return r["kind"] in ("flown", "worked") and not r.get("before")

    head(g, 0, 14, "the margin")
    head(g, 0, 28, "of the recorded day")
    g.text(0, 42, "per cent of the revenue", "ts tg ti")
    for i, r in enumerate(rows):
        for j, ln in enumerate(wrap(r["name"], 27)):
            g.text(cx(i), 14 + j * 12, ln, "ts" if now(r) and r["kind"] == "flown" else "ts tg", "middle")
    for v in (0, 10, 20, 30, 40):
        g.line(X0, y(v), X0 + len(rows) * CW, y(v), "lg" if v == 0 else "lh")
        g.text(X0 - 8, y(v) + 4, "%d %%" % v, "ts tg num", "end")
    last = len(rows) - 1  # the reports
    for c in car:
        k = c["key"]
        pts = [(cx(i), y(r[k])) for i, r in enumerate(rows)]
        # the steps, from 1 row to the next: from another measure, before the cabins, and with the cabins
        for i in range(last - 1):
            a, b = rows[i], rows[i + 1]
            if b.get("alone") or a.get("alone") or b["kind"] == "report":
                continue
            cls = "lg dash" if a["kind"] == "other" else ("l" if now(b) else "lg")
            g.path("M%s %s L%s %s" % (num(pts[i][0]), num(pts[i][1]), num(pts[i + 1][0]), num(pts[i + 1][1])), cls)
        for i, r in enumerate(rows):
            xx, yy = pts[i]
            g.open("%s. %s: %s." % (c["name"], r["name"], pct(r[k])))
            if r["kind"] == "report":
                g.line(xx - 9, yy, xx + 9, yy, "lA")
            elif r["kind"] == "worked":
                hollow(g, xx, yy, 2.8, "l" if now(r) else "lg")
            else:
                g.dot(xx, yy, 2.8, "d" if now(r) else "dg")
            g.close()
    # the names of the lines, where they are apart
    at = max(i for i, r in enumerate(rows) if now(r) and r["kind"] == "flown")  # the flown day with the cabins
    by = sorted(car, key=lambda c: -rows[at][c["key"]])
    g.text(cx(at) + 9, y(rows[at][by[0]["key"]]) + 4, by[0]["name"], "ts halo")
    g.text(cx(at) + 9, y(rows[at][by[2]["key"]]) + 4, ", ".join(c["name"] for c in by[1:]), "ts halo")
    rep = sorted(car, key=lambda c: -rows[last][c["key"]])
    for pair in (rep[:2], rep[2:]):
        g.text(cx(last) + 14, sum(y(rows[last][c["key"]]) for c in pair) / 2.0 + 4, ", ".join(c["name"] for c in pair), "ts ta")
    # the numbers, under their columns
    ty = top + ch + 34
    g.line(0, ty - 14, X0 + len(rows) * CW, ty - 14, "lg")
    for j, c in enumerate(car):
        yy = ty + j * 17
        g.text(0, yy + 4, c["name"])
        for i, r in enumerate(rows):
            cls = " ta" if r["kind"] == "report" else ("" if now(r) and r["kind"] == "flown" else " tg")
            g.text(cx(i) + 18, yy + 4, pct(r[c["key"]]), "num" + cls, "end")
    yy = ty + len(car) * 17 + 14
    g.dot(4, yy - 4, 2.8, "d")
    g.text(13, yy, "the day flown with the cabins", "ts tg")
    hollow(g, 184, yy - 4)
    g.text(193, yy, "worked out from its scorecards", "ts tg")
    g.dot(374, yy - 4, 2.8, "dg")
    g.text(383, yy, "a day flown before the cabins", "ts tg")
    hollow(g, 554, yy - 4, 2.8, "lg")
    g.text(563, yy, "worked out from its scorecards", "ts tg")
    g.line(736, yy - 4, 754, yy - 4, "lA")
    g.text(762, yy, "a report", "ts tg")
    return g.svg()


FIGS["margin_steps"] = fig_margin_steps


WEEK = {"KEYW": 276, "PW": 300, "DX": 30, "top": 64, "ch": 300, "lo": -55.0, "hi": 32.0}  # the 4 graphs of a week, on 1 scale


def week_graphs(g, car, lines, hollow_marks, rows, sub, report=None):
    """4 graphs of a week, 1 for each carrier, on the scale of WEEK. A line is the margin of the 7 days of
    a week, with a mark for the whole week at its right. Under each graph, rows of numbers."""
    top, ch, lo, hi = WEEK["top"], WEEK["ch"], WEEK["lo"], WEEK["hi"]

    def y(v):
        return top + (hi - v) * ch / (hi - lo)

    for i, c in enumerate(car):
        k = c["key"]
        x0 = WEEK["KEYW"] + 40 + i * WEEK["PW"]  # the Monday of the graph
        xs = [x0 + d * WEEK["DX"] for d in range(7)]
        xw = xs[-1] + 44  # the whole week
        g.text(x0 - 8, 14, c["name"], "fb")
        g.text(x0 - 8, 28, sub(c), "ts tg")
        for v in (-40, -20, 0, 20):
            g.line(x0 - 8, y(v), xw + 12, y(v), "lg" if v == 0 else "lh")
            if i == 0:
                g.text(x0 - 14, y(v) + 4, pct(v, 0), "ts tg num", "end")
        if report and report(c) is not None:
            g.open("%s's report for 2025: an operating margin of %s." % (c["name"], pct(report(c))))
            g.line(x0 - 8, y(report(c)), xw + 12, y(report(c)), "la")
            g.line(x0 - 8, y(report(c)), xw + 12, y(report(c)), "hit")
            g.close()
        for ln in lines:
            pts = [(xs[d], y(dd[k][0])) for d, dd in enumerate(ln["days"])]
            g.path("M" + " L".join("%s %s" % (num(a), num(b)) for a, b in pts), ln["cls"])
            for d, (px, py) in enumerate(pts):
                g.open(ln["said"](c, ln["days"][d]))
                g.dot(px, py, 2.1, ln["dot"])
                g.add('<circle cx="%s" cy="%s" r="1" class="hit"/>' % (num(px), num(py)))
                g.close()
            g.open(ln["said_week"](c))
            g.line(xw - 8, y(ln["week"](c)), xw + 8, y(ln["week"](c)), ln["mark"])
            g.line(xw - 8, y(ln["week"](c)), xw + 8, y(ln["week"](c)), "hit")
            g.close()
        for value, words in hollow_marks:
            g.open(words(c))
            hollow(g, xw, y(value(c)), 2.6)
            g.close()
        for d, dd in enumerate(lines[0]["days"]):
            g.text(xs[d], top + ch + 16, dd["day"][:3], "ts tg", "middle")
        g.text(xw, top + ch + 16, "the week", "ts tg", "middle")
        # the numbers, under the graph
        ty = top + ch + 44
        g.line(x0 - 8, ty - 13, xw + 12, ty - 13, "lh")
        for j, (name, value, more, cls) in enumerate(rows(c)):
            g.text(x0 - 8, ty + j * 13, name, "ts" + (cls or " tg"))
            if value is None:
                g.text(x0 + 168, ty + j * 13, "none read", "ts tg2 ti", "end")
                continue
            g.text(x0 + 168, ty + j * 13, value, "ts num" + cls, "end")
            if more:
                g.text(x0 + 174, ty + j * 13, more, "ts tg num")
    return y


def fig_week(D):
    """Small multiples: the margin of each day of a week, for 4 carriers at 3 dates, on 1 scale."""
    Wk = D["week"]
    REFS.append(Wk["src"])
    car, weeks = Wk["carriers"], Wk["weeks"]
    W, top, ch = 1500, WEEK["top"], WEEK["ch"]
    H = top + ch + 124
    g = Fig(W, H, "4 graphs, 1 for each of 4 carriers of the United States. Each has the operating margin of the 7 days of a week at 3 dates with 3 prices of fuel, the margin of each whole week, and the carrier's report for 2025.", minw=1240)
    # a week: its line, its dots, and the mark of its whole week
    STYLE = {"jul25": ("lg", "dg", "lg"), "jan26": ("l", "d", "lb"), "jan27": ("l dash", "d", "lb dash")}

    # the key: each week with its dates and its fuel
    head(g, 0, 14, "the week")
    g.text(0, 28, "and its fuel, in dollars for a gallon", "ts tg ti")
    yy = 54
    for wk in weeks:
        cls, dot, _ = STYLE[wk["key"]]
        g.line(0, yy - 4, 28, yy - 4, cls)
        g.dot(14, yy - 4, 2.1, dot)
        g.text(36, yy, wk["dates"], "ts")
        g.text(36, yy + 12, "%s, %s" % (wk["fuel"], wk["price"]), "ts tg")
        yy += 34
    g.line(0, yy - 4, 28, yy - 4, "la")
    g.text(36, yy, "the carrier's report for 2025", "ts ta")
    g.text(36, yy + 12, "the operating margin of its year", "ts tg")
    # the travellers of each date: the cause of the form of a week
    ty0, th, tx0, tdx = top + ch - 62, 62, 16, 26
    tlo, thi = 0.65, 1.3

    def yt(v):
        return ty0 + (thi - v) * th / (thi - tlo)

    head(g, 0, ty0 - 24, "the travellers of the date")
    g.text(0, ty0 - 10, "as a share of those of an ordinary day", "ts tg ti")
    g.line(tx0 - 4, yt(1.0), tx0 + 6 * tdx + 4, yt(1.0), "lh")
    g.text(tx0 + 6 * tdx + 10, yt(1.0) + 4, "1", "ts tg num")
    for wk in weeks:
        cls, dot, _ = STYLE[wk["key"]]
        pts = [(tx0 + d * tdx, yt(dd["travellers"])) for d, dd in enumerate(wk["days"])]
        g.path("M" + " L".join("%s %s" % (num(a), num(b)) for a, b in pts), cls)
        for d, (px, py) in enumerate(pts):
            g.open("%s of the week of %s: %.3f of the travellers of an ordinary day." % (wk["days"][d]["day"], wk["dates"], wk["days"][d]["travellers"]))
            g.dot(px, py, 1.7, dot)
            g.add('<circle cx="%s" cy="%s" r="1" class="hit"/>' % (num(px), num(py)))
            g.close()
    every = [(dd["travellers"], d, wk) for wk in weeks for d, dd in enumerate(wk["days"])]
    most, fewest = max(every, key=lambda e: e[0]), min(every, key=lambda e: e[0])
    g.text(tx0 + most[1] * tdx + 7, yt(most[0]) + 4, "%.3f" % most[0], "ts num")
    g.text(tx0 + fewest[1] * tdx, yt(fewest[0]) + 13, "%.3f" % fewest[0], "ts num", "middle")
    for d, dd in enumerate(weeks[0]["days"]):
        g.text(tx0 + d * tdx, top + ch + 16, dd["day"][:3], "ts tg", "middle")

    def line(wk):
        cls, dot, mark = STYLE[wk["key"]]
        return {"days": wk["days"], "cls": cls, "dot": dot, "mark": mark,
                "week": lambda c: wk["week"][c["key"]][0],
                "said": lambda c, dd: "%s, %s of the week of %s: a margin of %s with %.3f of the seats full. The date has %.3f of the travellers of an ordinary day, and fuel is $%.2f a gallon." % (
                    c["name"], dd["day"], wk["dates"], pct(dd[c["key"]][0]), dd[c["key"]][1], dd["travellers"], dd["fuel"]),
                "said_week": lambda c: "%s, the week of %s: a margin of %s with %.3f of the seats full." % (c["name"], wk["dates"], pct(wk["week"][c["key"]][0]), wk["week"][c["key"]][1])}

    def rows(c):
        k = c["key"]
        out = [(wk["name"], pct(wk["week"][k][0]), "at %.3f" % wk["week"][k][1], "") for wk in weeks]
        out.append(("a year, as an estimate", pct(c["year"]), "", " tg ti"))
        out.append(("the report for 2025", pct(c["report"]) if c["report"] is not None else None, ("at %.3f" % c["report_load"]) if c.get("report_load") else "", " ta"))
        return out

    week_graphs(g, car, [line(wk) for wk in weeks], [], rows, lambda c: c["kind"] + ("" if c["report"] is not None else ": no report was read"), report=lambda c: c["report"])
    return g.svg()


FIGS["week"] = fig_week


def fig_fuel_week(D):
    """The same 4 graphs for 1 week, with the fuel part of a fare and without it."""
    Fw, Wk = D["fuel"]["week"], D["week"]
    REFS.append(Fw["src"])
    car, T = Fw["carriers"], Fw["table"]
    before = next(wk for wk in Wk["weeks"] if wk["key"] == "jan26")
    W, top, ch = 1500, WEEK["top"], WEEK["ch"]
    H = top + ch + 124
    g = Fig(W, H, "4 graphs, 1 for each of 4 carriers of the United States. Each has the operating margin of the 7 days of 1 week of January 2027 with the fuel part of a fare and with none, and of the week of January 2026.", minw=1240)
    head(g, 0, 14, "the week of " + Fw["dates"])
    g.text(0, 28, "%s a gallon over 60 days: %d steps, which is %s" % (Fw["paid"], Fw["steps"], Fw["a_gallon"]), "ts tg ti")
    key = (("lb", "d", "with the fuel part", "the autopilot's rule: all of the change"),
           ("l dash", "d", "with no fuel part", "the lever fuelfares at off"),
           ("lg", "dg", before["dates"], "%s a gallon, before the rise" % before["fuel"]))
    yy = 54
    for cls, dot, a, b in key:
        g.line(0, yy - 4, 28, yy - 4, cls)
        g.dot(14, yy - 4, 2.1, dot)
        g.text(36, yy, a, "ts")
        g.text(36, yy + 12, b, "ts tg")
        yy += 34
    # what comes back: the revenue more, as a share of the fuel cost more
    by0, bx0, bpx = top + ch - 78, 74, 1.5
    head(g, 0, by0 - 26, "revenue more")
    g.text(0, by0 - 12, "as a share of what the fuel costs more than in January 2026", "ts tg ti")
    for v in (0, 50, 100):
        g.line(bx0 + v * bpx, by0 - 4, bx0 + v * bpx, by0 + len(car) * 15 + 2, "lh")
        g.text(bx0 + v * bpx, by0 + len(car) * 15 + 14, pct(v, 0), "ts tg num", "middle")
    for j, c in enumerate(car):
        v = T["back"][c["key"]]
        yb = by0 + j * 15 + 5
        g.text(bx0 - 8, yb + 4, c["name"], "ts", "end")
        # A share below 0 is a bar to the left of the line of 0.
        g.rect(bx0 + min(v, 0) * bpx, yb - 3, abs(v) * bpx, 6, "d")
    for p in Fw["published"]:
        g.open("%s: %s of the fuel cost increase came back." % (p["who"], p["words"]))
        g.line(bx0 + p["back"] * bpx, by0 - 6, bx0 + p["back"] * bpx, by0 + len(car) * 15 + 4, "la")
        g.line(bx0 + p["back"] * bpx, by0 - 6, bx0 + p["back"] * bpx, by0 + len(car) * 15 + 4, "hit")
        g.close()
    for j, c in enumerate(car):
        v = T["back"][c["key"]]
        g.text(bx0 + max(v, max(p["back"] for p in Fw["published"]) if v > 50 else v) * bpx + 5, by0 + j * 15 + 9, pct(v), "ts num halo")
    g.text(0, top + ch + 44, "The red marks are what 2 airlines had back:", "ts tg")
    for j, p in enumerate(Fw["published"]):
        g.text(0, top + ch + 57 + j * 13, "%s: %s" % (p["who"], p["words"]), "ts ta")

    def line(days, cls, dot, mark, week, words):
        return {"days": days, "cls": cls, "dot": dot, "mark": mark, "week": lambda c: week[c["key"]],
                "said": lambda c, dd: "%s, %s, %s: a margin of %s with %.3f of the seats full%s." % (
                    c["name"], dd["day"], words, pct(dd[c["key"]][0]), dd[c["key"]][1], (", and fares of $%d for a passenger" % dd[c["key"]][2]) if len(dd[c["key"]]) > 2 else ""),
                "said_week": lambda c: "%s, the week %s: a margin of %s." % (c["name"], words, pct(week[c["key"]]))}

    lines = [line(before["days"], "lg", "dg", "lg", {k: v[0] for k, v in before["week"].items()}, "of " + before["dates"]),
             line(Fw["without"], "l dash", "d", "lb dash", T["margin_without"], "with no fuel part"),
             line(Fw["with"], "lb", "d", "lb", T["margin_with"], "with the fuel part")]

    def rows(c):
        k = c["key"]
        sign = lambda v: ("+" if v > 0 else "") + pct(v)
        return [("with the fuel part", pct(T["margin_with"][k]), "at %.3f" % T["full"][k][1], ""),
                ("with no fuel part", pct(T["margin_without"][k]), "at %.3f" % T["full"][k][0], ""),
                ("January 2026", pct(T["margin_jan26"][k]), "", " tg"),
                ("fares for a passenger", "$%d" % T["fares"][k][1], "from $%d" % T["fares"][k][0], ""),
                ("passengers", sign(T["passengers"][k]), "", ""),
                ("revenue", sign(T["revenue"][k]), "", "")]

    week_graphs(g, car, lines, [], rows, lambda c: c["kind"])
    return g.svg()


FIGS["fuel_week"] = fig_fuel_week


def fig_regions(D):
    """The share of the cost table by region and kind, and a day of 4 carriers of Europe before and after."""
    R = D["regions"]
    REFS.append(R["src"])
    kinds, regs, day = R["kinds"], R["regions"], R["day"]
    W, top, RH = 1500, 74, 25
    X0, CW, AX = 136, 262, 168
    H = top + len(regs) * RH + 49
    g = Fig(W, H, "At the left, the share of the cost table of the United States that a carrier has, for 7 regions and 3 kinds of carrier, with the shares from reports and the estimates told apart. At the right, the margin of a day of 4 carriers of Europe with the whole table and with the share of Europe.", minw=1240)
    head(g, 0, top - 44, "the region")
    g.text(0, top - 30, "of a carrier's hub", "ts tg ti")
    said = {"table": "the table is of the carriers of the United States", "estimate": "an estimate, the share of the region's fares"}
    for j, kd in enumerate(kinds):
        x0 = X0 + j * CW

        def x(v, x0=x0):
            return x0 + v * AX

        head(g, x0, top - 44, kd["name"])
        g.text(x0, top - 30, "a share of the table's %.2f cents for 2025" % kd["table"], "ts tg ti")
        for v, lab in ((0, "0"), (0.5, "0.5"), (1, "1")):
            g.line(x(v), top - 10, x(v), top + len(regs) * RH - 12, "lg" if v == 1 else "lh")
            g.text(x(v), top - 14, lab, "ts tg num", "middle")
        for r, rg in enumerate(regs):
            yy = top + r * RH + 6
            share, basis = rg[kd["key"]]
            own = [p for p in R["reports"] if p["region"] == rg["name"] and p["kind"] == kd["key"]]
            if basis == "report":
                why = "from the report%s of %s" % ("s" if len(own) > 1 else "", " and ".join("%s (%s)" % (p["carrier"], ("%.3f" % p["share"]).rstrip("0")) for p in own))
            else:
                why = said[basis]
            g.open("%s, %s: %.2f of the table, %s." % (rg["name"], kd["name"][0].lower() + kd["name"][1:], share, why))
            g.line(x(0), yy, x(share), yy, "lg")
            g.line(x(0), yy, x(share), yy, "hit")
            if basis == "estimate":
                hollow(g, x(share), yy)
            else:
                if len(own) > 1:
                    for p in own:
                        g.line(x(p["share"]), yy - 6, x(p["share"]), yy + 6, "l")
                g.dot(x(share), yy, 2.4 if len(own) > 1 else 2.8, "d")
            words = "%.2f" % share if basis != "table" else "1, the table"
            g.text(x(1) + 12, yy + 4, words, "ts num" + (" tg" if basis == "estimate" else ""))
            g.close()
    for r, rg in enumerate(regs):
        yy = top + r * RH + 6
        g.text(0, yy + 4, rg["name"])
        g.line(0, yy + RH / 2.0, X0 + len(kinds) * CW - 30, yy + RH / 2.0, "lh")
    ly = top + len(regs) * RH + 20
    g.dot(4, ly - 4, 2.8, "d")
    g.text(13, ly, "from the reports of carriers of the region", "ts tg")
    g.line(246, ly - 9, 246, ly + 1, "l")
    g.text(253, ly, "the share of 1 carrier's report", "ts tg")
    hollow(g, 424, ly - 4)
    g.text(433, ly, "an estimate: the share of the region's fares", "ts tg")

    # the day of 4 carriers of Europe
    xe = X0 + len(kinds) * CW + 34
    ax0, axw = xe + 172, 200
    mlo, mhi = -60.0, 5.0
    cols = (("before", "whole table", " tg"), ("after", "share", " tg"), ("with_fuel", "fuel part", ""))

    def xm(v):
        return ax0 + (v - mlo) * axw / (mhi - mlo)

    head(g, xe, top - 44, "a day of 4 carriers of Europe")
    g.text(xe, top - 30, "the operating margin of 26 January 2027", "ts tg ti")
    for v in (-60, -40, -20, 0):
        g.line(xm(v), top - 10, xm(v), top + len(regs) * RH - 12, "lg" if v == 0 else "lh")
        g.text(xm(v), top - 14, pct(v, 0), "ts tg num", "middle")
    for j, (key, name, cls) in enumerate(cols):
        g.text(ax0 + axw + 52 + j * 50, top - 14, name, "ts tg ti", "end")
    step = len(regs) * RH / float(len(day["carriers"]))
    for r, c in enumerate(day["carriers"]):
        yy = top + r * step + 10
        g.open("%s, a %s carrier: a margin of %s with the table of the United States, which is worked out, %s with the share of Europe, and %s with the fuel part of a fare. %s flights of %s miles, %.3f of the seats full with the fuel part." % (
            c["name"], c["kind"], pct(c["before"]), pct(c["after"]), pct(c["with_fuel"]), commas(c["flights"]), commas(c["haul"]), c["full"]))
        g.text(xe, yy + 4, c["name"])
        g.text(xe, yy + 17, "%s, %s flights of %s miles" % (c["kind"], commas(c["flights"]), commas(c["haul"])), "ts tg")
        far = max(c["after"], c["with_fuel"])
        g.line(xm(c["before"]), yy, xm(far), yy, "l")
        g.line(xm(c["before"]), yy, xm(far), yy, "hit")
        hollow(g, xm(c["before"]), yy)
        g.dot(xm(c["after"]), yy, 2.6, "dg")
        g.dot(xm(c["with_fuel"]), yy, 2.8, "d")
        for j, (key, name, cls) in enumerate(cols):
            g.text(ax0 + axw + 52 + j * 50, yy + 4, pct(c[key]), "ts num" + cls, "end")
        g.close()
    hollow(g, xe + 4, ly - 4)
    g.text(xe + 13, ly, "with the table of the United States, worked out", "ts tg")
    g.dot(xe + 252, ly - 4, 2.6, "dg")
    g.text(xe + 261, ly, "flown, with the share of Europe", "ts tg")
    g.dot(xe + 4, ly + 9, 2.8, "d")
    g.text(xe + 13, ly + 13, "flown, and with the fuel part of a fare: the world as it starts", "ts tg")
    return g.svg()


FIGS["regions"] = fig_regions


# ---------------------------------------------------------------- plate 7: the days of the solver


def fig_solver(D):
    """Small multiples: each measured day with the desks as they were, and with the plan carried out."""
    S = D["solver"]
    REFS.append(S["src"])
    days, meas = S["days"], S["measures"]
    W, X0, CW, top, RH = 1500, 232, 250, 76, 64
    H = top + len(meas) * RH + 30
    g = Fig(W, H, "Small graphs of 5 measured days by 4 counts. Each graph has the count with the desks as they were and the count with the plan of the solver carried out.", minw=1240)
    for i, d in enumerate(days):
        x0 = X0 + i * CW
        for j, ln in enumerate(wrap(d["name"], 34)):
            g.text(x0, 14 + j * 12, ln, "ts")
        g.text(x0, 14 + len(wrap(d["name"], 34)) * 12 + 1, d["world"], "ts tg")
    g.text(0, 14, "THE DESKS AS THEY WERE,", "tg")
    g.text(0, 28, "AND THE PLAN CARRIED OUT", "tg")
    for r, m in enumerate(meas):
        y0 = top + r * RH
        g.line(0, y0 - 8, X0 + len(days) * CW - 30, y0 - 8, "lh")
        g.text(0, y0 + 22, m["name"])
        hi = float(max(max(d[m["key"]]) for d in days))
        for i, d in enumerate(days):
            a, b = d[m["key"]]
            x0 = X0 + i * CW
            xa, xb = x0 + 62, x0 + 150
            ya, yb = y0 + 44 - a * 40 / hi, y0 + 44 - b * 40 / hi
            cls = "la" if b > a else ("l" if b < a else "lg")
            dot = "da" if b > a else ("d" if b < a else "dg")
            g.open("%s. %s: %s with the desks as they were, and %s with the plan carried out." % (d["name"], m["name"], commas(a), commas(b)))
            g.line(xa, ya, xb, yb, cls)
            g.dot(xa, ya, 2.2, "dg")
            g.dot(xb, yb, 2.4, dot)
            g.text(xa - 6, ya + 4, commas(a), "ts tg num", "end")
            g.text(xb + 6, yb + 4, commas(b), "ts num" + (" ta" if b > a else ""))
            g.close()
    yy = top + len(meas) * RH + 10
    g.line(0, yy - 10, X0 + len(days) * CW - 30, yy - 10, "lh")
    g.line(2, yy + 4, 24, yy + 4, "la")
    g.text(30, yy + 8, "worse with the plan", "ts tg")
    g.line(152, yy + 4, 174, yy + 4, "l")
    g.text(180, yy + 8, "better with the plan", "ts tg")
    g.line(304, yy + 4, 326, yy + 4, "lg")
    g.text(332, yy + 8, "the same", "ts tg")
    g.text(X0 + CW, yy + 8, "In each graph the count with the desks as they were is at the left, and the count with the plan is at the right.", "ts tg")
    return g.svg()


FIGS["solver"] = fig_solver


# ---------------------------------------------------------------- the cabins, and a seat in front

CABIN_FILL = {"F": "d", "C": "d1", "W": "band2", "Y": "band"}


def fig_layouts(D):
    """Small multiples: the cabins of each aircraft type at each kind of carrier, the seats to 1 scale."""
    C = D["cabins"]
    REFS.append(C["layouts"]["src"])
    REFS.append(C["room"]["src"])
    kinds, types, cabs = C["kinds"], C["layouts"]["types"], C["cabins"]
    said = {c["code"]: c["said"] for c in cabs}
    W, X0, CW, K, RU = 1500, 150, 446, 0.9, 5.0  # K px for a seat, RU px for the room of 1 main cabin seat
    top, RH = 62, 50
    H = top + len(types) * RH + 44
    g = Fig(W, H, "The cabins of 7 aircraft types at 3 kinds of carrier. Each cabin is a block: its width is its seats, to 1 scale, and its height is the room of 1 of its seats.", minw=1240)

    def room(t, cab):
        if cab == "Y":
            return 1
        return C["room"]["wide"][cab] if t["wide"] else C["room"]["narrow"]

    head(g, 0, 14, "the aircraft type")
    for j, kd in enumerate(kinds):
        x0 = X0 + j * CW
        head(g, x0, 14, kd["name"])
        for v in (0, 100, 200, 300, 400):
            g.line(x0 + v * K, top - 14, x0 + v * K, top + len(types) * RH - 20, "lh")
            g.text(x0 + v * K, top - 19, "%d seats" % v if v == 400 else str(v), "ts tg num", "middle")
    for r, t in enumerate(types):
        base = top + r * RH + 26  # the floor of the blocks of this row
        g.text(0, base - 9, t["name"])
        g.text(0, base + 4, t["type"], "ts tg", raw=True)
        for j, kd in enumerate(kinds):
            lay = t[kd["key"]]
            have = [(c["code"], lay["seats"][c["code"]]) for c in cabs if lay["seats"].get(c["code"])]
            total = sum(n for _, n in have)
            words = ", ".join("%s %d" % (said[cab], n) for cab, n in have)
            source = ("The layout of %s." % lay["of"]) if lay.get("of") else "The world's own layout."
            g.open("%s of %s: %s. %d seats. %s" % (t["name"], kd["name"][0].lower() + kd["name"][1:], words, total, source))
            x = X0 + j * CW
            for cab, n in have:
                h = room(t, cab) * RU
                g.rect(x, base - h, max(n * K - 1, 1), h, CABIN_FILL[cab])
                x += n * K
            g.text(x + 5, base, commas(total), "ts num")
            g.text(X0 + j * CW, base + 13, esc(" ".join("%s%d" % (cab, n) for cab, n in have)), "ts tg num", raw=True)
            if lay.get("of"):
                g.text(X0 + j * CW + tw(" ".join("%s%d" % (cab, n) for cab, n in have), 10.4) + 12, base + 13, lay["of"], "ts tg2 ti")
            g.close()
        g.line(0, base + 20, X0 + len(kinds) * CW - 40, base + 20, "lh")
    ly = top + len(types) * RH + 22
    x = 0
    for c in cabs:
        g.rect(x, ly - 9, 14, 9, CABIN_FILL[c["code"]])
        g.text(x + 20, ly, "%s, %s" % (c["said"], c["code"]), "ts tg", raw=True)
        x += 34 + tw("%s, %s" % (c["said"], c["code"]), 10.4)
    g.text(x + 20, ly, "The width of a block is the seats of the cabin. Its height is the room of 1 seat, in seats of the main cabin: %s in front on a narrow-body and in premium economy, %s in business and %s in first on a wide-body." % (
        num(C["room"]["narrow"]), num(C["room"]["wide"]["C"]), num(C["room"]["wide"]["F"])), "ts tg")
    return g.svg()


FIGS["layouts"] = fig_layouts


def ladder_level(Ld, c):
    """The fare of a class over the lowest regular fare, as the tariff works it out."""
    by = {x["class"]: x for x in Ld["classes"]}
    if "over_lowest" in c:
        return c["over_lowest"]
    if "as" in c:
        return Ld["premium_over_main"] * ladder_level(Ld, by[c["as"]])
    return c["of_full"] * Ld["full_over_lowest"]


def fig_ladder(D):
    """The 17 classes of the ladder by cabin: the level of each, its advance purchase and its terms."""
    C = D["cabins"]
    Ld = C["ladder"]
    REFS.append(Ld["src"])
    name = {c["code"]: c["name"] for c in C["cabins"]}
    rows = []  # a class, and for the discount class of the front cabin 1 row for each kind of market
    for c in Ld["classes"]:
        lv = ladder_level(Ld, c)
        if c.get("discount_front"):
            rows.append((c, lv * Ld["short_front"], Ld["short_days"], c["basis"], "on a market inside 1 region"))
            rows.append((c, lv, Ld["long_days"], "%sA%d" % (c["class"], Ld["long_days"]), "on a market between 2 regions"))
        else:
            rows.append((c, lv, c.get("days", 0), c["basis"], ""))
    W, top, RH = 1500, 70, 21
    XK, XB, X0, PX = 150, 178, 300, 58.0  # the class, its basis, the 0 of the level, px for 1 lowest regular fare
    XD, DPX, XT = 884, 6.0, 1104            # the 0 of the days, px for a day, the terms
    H = top + len(rows) * RH + 34
    g = Fig(W, H, "A table of the 17 booking classes of a market by cabin. Each class has its fare over the lowest regular fare of the market, the days before departure by which it is bought, and its terms.", minw=1240)

    def x(v):
        return X0 + v * PX

    def xd(v):
        return XD + v * DPX

    def show(c, v):
        if "of_full" in c and c["class"] != "Y":
            return "%.1f" % v
        s = "%.3f" % v
        return s.rstrip("0") if not s.endswith("00") else s[:-2]

    head(g, 0, top - 30, "the cabin")
    head(g, XK, top - 30, "class")
    head(g, X0, top - 44, "the fare over the lowest regular fare of the market")
    head(g, XD, top - 44, "days before departure")
    head(g, XT, top - 44, "the terms")
    for v in range(0, 10):
        g.line(x(v), top - 20, x(v), top + len(rows) * RH - 8, "lg" if v == 1 else "lh")
        g.text(x(v), top - 24, str(v), "ts tg num", "middle")
    fx = x(Ld["full_over_lowest"])
    g.line(fx, top - 20, fx, top + len(rows) * RH - 8, "lg")
    for v in (0, 3, 7, 14, 21, 30):
        g.line(xd(v), top - 20, xd(v), top + len(rows) * RH - 8, "lh")
        g.text(xd(v), top - 24, str(v), "ts tg num", "middle")
    g.line(0, top - 16, W - 20, top - 16, "lg")
    yy, last = top, None
    for c, lv, days, basis, where in rows:
        if c["cabin"] != last:
            if last is not None:
                g.line(0, yy - RH / 2.0 + 1, W - 20, yy - RH / 2.0 + 1, "lh")
            g.text(0, yy + 4, name[c["cabin"]])
            last = c["cabin"]
        if c.get("refund"):
            terms = "a refund"
        elif c.get("no_changes"):
            terms = "no change and no refund"
        else:
            terms = "a change fee of $%d, no refund" % c["fee"]
        more = [where] if where else []
        if c.get("fence"):
            more.append("a fence on long markets")
        if c.get("web"):
            more.append("own channels alone")
        g.open("Class %s of %s, fare basis %s: %s times the lowest regular fare of the market, %s. %s%s." % (
            c["class"], name[c["cabin"]][0].lower() + name[c["cabin"]][1:], basis, show(c, lv),
            "bought %d days before departure or more" % days if days else "bought on any day", terms[0].upper() + terms[1:], "".join(", " + m for m in more)))
        g.text(XK, yy + 4, c["class"], "fb", raw=True)
        g.text(XB, yy + 4, esc(basis), "ts tg", raw=True)
        g.line(x(0), yy, x(lv), yy, "lg")
        g.dot(x(lv), yy, 2.7, "d")
        mark = ", full fare" if c["class"] == "Y" else (", the lowest regular fare" if lv == 1 and "over_lowest" in c else "")
        g.text(x(lv) + 8, yy + 4, show(c, lv) + mark, "ts num halo")
        if days:
            g.line(xd(0), yy, xd(days), yy, "lg")
            g.line(xd(days), yy - 5, xd(days), yy + 5, "lb")
            g.text(xd(days) + 6, yy + 4, str(days), "ts num")
        else:
            g.text(xd(0) + 6, yy + 4, "on any day", "ts tg ti")
        g.text(XT, yy + 4, terms + "".join(". " + m[0].upper() + m[1:] for m in more), "ts" if c.get("refund") else "ts tg")
        g.close()
        yy += RH
    g.text(0, yy + 12, "A fence: on the long international markets of a network carrier, the 4 lowest classes of the main cabin need a round trip with a Saturday night.", "ts tg")
    return g.svg()


FIGS["ladder"] = fig_ladder


def seg_bar(g, x0, y, px, h, segs):
    """A bar of parts that sum to a whole, with the name of each part under it. A part is its size, its
    name and its class; a part with no class is a gap."""
    x, lx = x0, x0
    for n, words, cls in segs:
        w = n * px
        if cls:
            g.rect(x, y, max(w - 1, 1), h, cls)
        tx = max(x, lx)
        g.path("M%s %s V%s H%s V%s" % (num(x + 0.5), num(y + h), num(y + h + 4), num(tx + 0.5), num(y + h + 8)), "lg")
        label = "%s %s" % (num(n), words)
        g.text(tx + 4, y + h + 14, label, "ts" if cls in ("d", "d1") else "ts tg")
        lx = tx + tw(label, 10.4) + 24
        x += w
    return x


def fig_front_day(D):
    """The measured day of 4 carriers: the seats of each cabin that are booked, and who has a seat in front."""
    Dy = D["front"]["day"]
    REFS.append(Dy["src"])
    W, top, RH = 1500, 64, 30
    H = top + 4 * RH + 124
    g = Fig(W, H, "At the left, the share of the seats of each of 4 cabins that are booked on a measured day, with no offer of a seat in front and with the default offer. At the right, 100 seats of business by who has them, beside a published figure, and the upgrades of the day by their kind.", minw=1240)
    # the cabins
    AX, AW = 236, 280
    head(g, 0, 14, "the seats of a cabin that are booked")
    g.text(0, 28, "at departure, with no offer of a seat in front and with the default offer", "ts tg ti")
    for v, lab in ((0, "0"), (0.5, "0.5"), (1, "1")):
        g.line(AX + v * AW, top - 12, AX + v * AW, top + 4 * RH - 12, "lg" if v == 1 else "lh")
        g.text(AX + v * AW, top - 16, lab, "ts tg num", "middle")
    for r, c in enumerate(Dy["cabins"]):
        yy = top + r * RH + 4
        a, b = c["no_offer"], c["offer"]
        xa, xb = AX + a * AW, AX + b * AW
        g.open("%s, %s seats: %.3f are booked with no offer, and %.3f with the default offer. Its passengers are %s of the passengers and pay %s of the fares, $%s for a passenger with no offer." % (
            c["name"], commas(c["seats"]), a, b, c["of_passengers"], c["of_fares"], commas(c["fare"])))
        g.text(0, yy + 4, c["name"])
        g.text(AX - 14, yy + 4, "%s seats" % commas(c["seats"]), "ts tg num", "end")
        g.line(xa, yy, xb, yy, "l")
        g.line(xa, yy, xb, yy, "hit")
        g.dot(xa, yy, 2.6, "dg")
        g.dot(xb, yy, 2.8, "d")
        left, right = (xa, xb) if a <= b else (xb, xa)
        g.text(left - 7, yy + 4, "%.3f" % min(a, b), "ts num halo" + (" tg" if a <= b else ""), "end")
        g.text(right + 7, yy + 4, "%.3f" % max(a, b), "ts num halo" + ("" if a <= b else " tg"))
        g.text(AX + AW + 62, yy + 4, "%s of the passengers, %s of the fares" % (c["of_passengers"], c["of_fares"]), "ts tg")
        g.close()
    ly = top + 4 * RH + 8
    g.dot(4, ly - 4, 2.6, "dg")
    g.text(13, ly, "with no offer", "ts tg")
    g.dot(104, ly - 4, 2.8, "d")
    g.text(113, ly, "with the default offer: 0.5 of the fare difference, 2 days before and at check-in", "ts tg")
    # the money and the passengers of the 2 days
    M = Dy["measures"]
    my = ly + 30
    head(g, 0, my, "the 2 days")
    g.text(236, my, "no offer", "ts tg ti", "end")
    g.text(340, my, "default offer", "ts tg ti", "end")
    for i, (key, words) in enumerate((("revenue", "Revenue of the day"), ("profit", "Profit of the day"), ("moved_up", "Passengers moved up for want of a seat"), ("denied", "Passengers denied boarding"))):
        yy = my + 16 + i * 15
        a, b = M[key]
        g.text(0, yy, words, "ts")
        g.text(236, yy, commas(a) if isinstance(a, int) else a, "ts tg num", "end")
        g.text(340, yy, commas(b) if isinstance(b, int) else b, "ts num", "end")
    # 100 seats of business
    X1, PX = 840, 5.8
    O = Dy["of_100"]
    head(g, X1, 14, "of 100 seats of business")
    g.text(X1, 28, "who has the seat at the door", "ts tg ti")
    yy = top - 14
    for key, parts in (("world", (("paid", "paid for, as a fare or as an upgrade", "d"), ("given", "given to a member with standing", "band2"), ("empty", "empty", "bo"))),
                       ("delta", (("paid", "paid for", "d"), ("given", "upgrades", "band2"), (None, "with no name", ""), ("empty", "empty", "bo")))):
        o = O[key]
        segs = []
        for k, words, cls in parts:
            n = o[k] if k else 100 - sum(o[p] for p in ("paid", "given", "empty"))
            if n:
                segs.append((n, words, cls))
        g.text(X1, yy + 2, o["name"], "ts")
        seg_bar(g, X1, yy + 8, PX, 9, segs)
        yy += 56
    # the upgrades by their kind
    U = Dy["upgrades"]
    head(g, X1, yy + 2, "of 100 upgrades")
    g.text(X1, yy + 16, "the %s seats in front of the day that were bought or given as an upgrade, and under them American's upgrades of 2019" % commas(U["all"]), "ts tg ti")
    yy += 26
    seg_bar(g, X1, yy, PX, 9, [(p["share"], p["name"], cls) for p, cls in zip(U["world"], ("d", "d1", "band2"))])
    yy += 42
    seg_bar(g, X1, yy, PX, 9, [(p["share"], p["name"], cls) for p, cls in zip(U["american"], ("d1", "band2", "band2", "band"))])
    return g.svg()


FIGS["front_day"] = fig_front_day


def fig_rm_cabins(D):
    """1 flight with its cabins: what each cabin has of its own, and where a strategy acts."""
    F = D["rm"]["flight"]
    for r in F["src"]:
        REFS.append(r)
    C = D["cabins"]
    name = {c["code"]: c["name"] for c in C["cabins"]}
    t = next(x for x in C["layouts"]["types"] if x["type"] == F["type"])
    lay = t[F["kind"]]["seats"]
    cabs = [c["code"] for c in C["cabins"] if lay.get(c["code"])]
    classes = {cab: [c["class"] for c in C["ladder"]["classes"] if c["cabin"] == cab] for cab in cabs}
    k = 220.0 / max(lay.values())
    out = ['<table class="list rmc">', "<thead><tr><th>%s</th>%s</tr></thead>" % (caps(F["name"]), "".join("<th>%s, <code>%s</code></th>" % (caps(name[c]), c) for c in cabs)), "<tbody>"]
    out.append("<tr><td>Seats</td>%s</tr>" % "".join(
        '<td><svg class="mk" viewBox="0 0 %s 9" style="width:%spx;height:9px" role="img" aria-label="%d seats"><rect width="%s" height="9" class="%s"/></svg> %d</td>' % (
            num(max(lay[c] * k, 2)), num(max(lay[c] * k, 2)), lay[c], num(max(lay[c] * k, 2)), CABIN_FILL[c], lay[c]) for c in cabs))
    out.append("<tr><td>Classes, the highest fare first</td>%s</tr>" % "".join("<td>%s</td>" % " ".join("<code>%s</code>" % x for x in classes[c]) for c in cabs))
    for row in F["rows"]:
        if "each" in row:
            out.append('<tr><td>%s</td><td colspan="%d">%s</td></tr>' % (prose(row["name"]), len(cabs), prose(row["each"])))
        else:
            out.append("<tr><td>%s</td>%s</tr>" % (prose(row["name"]), "".join("<td>%s</td>" % prose(row.get(c, "")) for c in cabs)))
    out += ["</tbody>", "</table>"]
    return "\n".join(out)


FIGS["rm_cabins"] = fig_rm_cabins


# ---------------------------------------------------------------- the fuel part of a fare

def fig_fuel_rule(D):
    """The rule of the fuel part: the steps by what a carrier pays, and the amount by the length of a flight."""
    Fu = D["fuel"]["rule"]
    REFS.append(Fu["src"])
    base, step = Fu["fare_months"], Fu["step"]
    W, top = 1500, 70
    X0, PX, SY = 96, 440.0, 15.0  # the x of $1.80, px for a dollar, px for a step
    lo, hi, most = 1.84, 3.62, 9
    H = top + (most + 2) * SY + 62
    g = Fig(W, H, "At the left, the steps of the fuel part by what a carrier pays for a gallon: 1 step for each 15 cents over the level of the months of the fares. At the right, the fuel part of 1 flight by its length.", minw=1240)

    def x(v):
        return X0 + (v - lo) * PX

    def y(n):
        return top + (most - n) * SY

    head(g, 0, 14, "the steps")
    g.text(0, 28, "by what a carrier pays for a gallon: the mean price over %d days, less what its hedges pay" % Fu["mean_days"], "ts tg ti")
    for n in range(-1, most + 1):
        g.line(x(lo), y(n), x(hi), y(n), "lg" if n == 0 else "lh")
        g.text(x(lo) - 8, y(n) + 4, str(n) if n >= 0 else "−1", "ts tg num", "end")
    g.text(x(lo) - 8, y(most) - 12, "steps", "ts tg", "end")
    # the stairs: whole steps, toward 0
    d = "M%s %s" % (num(x(base - step)), num(y(0)))
    d += " L%s %s" % (num(x(base + step)), num(y(0)))
    for n in range(1, most + 1):
        d += " L%s %s L%s %s" % (num(x(base + n * step)), num(y(n)), num(x(min(base + (n + 1) * step, hi))), num(y(n)))
    g.path(d, "lb")
    g.path("M%s %s L%s %s L%s %s L%s %s" % (num(x(lo)), num(y(-1)), num(x(base - step)), num(y(-1)), num(x(base - step)), num(y(0)), num(x(base - step)), num(y(0))), "lb")
    for v in (2.0, 2.5, 3.0, 3.5):
        g.line(x(v), y(-1), x(v), y(-1) + 5, "lg")
        g.text(x(v), y(-1) + 17, "$%.2f" % v, "ts tg num", "middle")
    g.line(x(lo), y(-1), x(hi), y(-1), "lg")
    g.line(x(base), y(-1), x(base), y(5) - 8, "lg dash")
    g.text(x(base) + 6, y(5) - 2, "$%.2f, the level of the months of the fares" % base, "ts")
    g.text(x(base) + 6, y(5) + 10, "1 step is %d cents a gallon, and a part of a step is no step" % round(step * 100), "ts tg")
    said = lambda p: "$%.2f" % p["from"] if p["from"] == p["to"] else "$%.2f to $%.2f" % (p["from"], p["to"])
    for p in Fu["paid"]:
        g.open("%s, %s: %s a gallon, which is %d steps." % (p["who"], p["when"], said(p), p["steps"]))
        g.line(x(p["from"]) - 2, y(p["steps"]), x(p["to"]) + 2, y(p["steps"]), "lA")
        g.line(x(p["from"]) - 2, y(p["steps"]), x(p["to"]) + 2, y(p["steps"]), "hit")
        g.close()
    # 1 label for the carriers of each count of steps: over the stairs, or under the axis for no step
    for n in sorted({p["steps"] for p in Fu["paid"]}):
        group = [p for p in Fu["paid"] if p["steps"] == n]
        who = "; ".join("%s: %s" % (p["who"], said(p)) for p in group)
        if n > 0:
            tx = x(min(p["from"] for p in group)) - 8
            g.text(tx, y(n) - 20, who, "ts", "end")
            g.text(tx, y(n) - 8, "%s, %d steps" % (group[0]["when"], n), "ts tg", "end")
        else:
            g.text(x(lo), y(-1) + 34, who, "ts")
            g.text(x(lo), y(-1) + 46, "%s: less than 1 step under the level, and no fuel part" % group[0]["when"], "ts tg")
    # the amount of 1 flight, by its length
    Am = Fu["amount"]
    X1, MPX, DPX = 980, 0.168, 3.2
    y0 = y(-1)

    def xm(m):
        return X1 + m * MPX

    def ym(v):
        return y0 - v * DPX

    head(g, X1 - 30, 14, "the fuel part of 1 flight")
    g.text(X1 - 30, 28, "at %d steps, which is $%.2f a gallon: the world's United" % (Am["steps"], Am["a_gallon"]), "ts tg ti")
    g.line(xm(0), y0, xm(2600), y0, "lg")
    for v in (0, 10, 20, 30, 40):
        g.line(xm(0), ym(v), xm(2600), ym(v), "lg" if v == 0 else "lh")
        g.text(xm(0) - 8, ym(v) + 4, "$%d" % v, "ts tg num", "end")
    for j, (key, name) in enumerate((("southwest", "Southwest"), ("spirit", "Spirit"))):
        other = [(xm(p["miles"]), ym(p[key])) for p in Am["lengths"]]
        g.path("M" + " L".join("%s %s" % (num(a), num(b)) for a, b in other), "lg")
        g.text(other[-1][0] + 7, ym(Am["lengths"][-1]["southwest"]) + 5 + j * 12, "%s $%d" % (name, Am["lengths"][-1][key]), "ts tg num")
    pts = [(xm(p["miles"]), ym(p["dollars"])) for p in Am["lengths"]]
    g.path("M" + " L".join("%s %s" % (num(a), num(b)) for a, b in pts), "l")
    for (a, b), p in zip(pts, Am["lengths"]):
        g.open("A flight of %s miles: %s gallons for a passenger of the world's United, and a fuel part of $%d at %d steps. The world's Southwest has $%d and the world's Spirit $%d." % (
            commas(p["miles"]), p["gallons"], p["dollars"], Am["steps"], p["southwest"], p["spirit"]))
        g.dot(a, b, 2.7, "d")
        g.add('<circle cx="%s" cy="%s" r="1" class="hit"/>' % (num(a), num(b)))
        g.text(a - 6, b - 6, "$%d" % p["dollars"], "ts num", "end")
        g.line(a, y0, a, y0 + 5, "lg")
        g.text(a, y0 + 17, commas(p["miles"]), "ts tg num", "middle")
        g.text(a, y0 + 30, "%s" % p["gallons"], "ts num", "middle")
        g.close()
    g.text(xm(2600) + 6, y0 + 17, "miles", "ts tg")
    g.text(xm(2600) + 6, y0 + 30, "gallons", "ts tg")
    return g.svg()


FIGS["fuel_rule"] = fig_fuel_rule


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
figure{margin:1.5rem 0 1.6rem;clear:both;width:100%%}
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
table.seat ul{list-style:none;width:auto;margin:.2rem 0 0;padding:0}
table.seat li{margin:0 0 .15rem}
table.seat th .n,table.cov th .n{font-style:normal;color:var(--ink);margin-left:.4rem}
table.seat td:nth-child(1){white-space:nowrap}
table.seat td:nth-child(2){width:27%%;color:var(--g1)}
table.seat td:nth-child(3){width:30%%}
table.seat td:nth-child(4){width:9%%;color:var(--g1)}
figure.col table.list{min-width:0}
table.tools td:first-child{width:36%%;white-space:nowrap}
table.irr td.when{width:9%%;border-left:1px solid var(--ink);padding-left:.9rem;position:relative}
table.irr th:first-child{padding-left:.9rem}
table.irr{margin-left:5px;width:calc(100%% - 5px);min-width:1100px}
table.seat,table.cov{min-width:1040px}
table.tools{min-width:0}
table.irr td.when::before{content:'';position:absolute;left:-4px;top:.55rem;width:7px;height:7px;border-radius:50%%;background:var(--ink)}
table.irr tr.brk td.when::before{background:var(--acc)}
table.irr td:nth-child(2){width:22%%}
table.irr td.auto{width:20%%;color:var(--g1)}
table.irr td:nth-child(4){width:17%%}
table.irr td:nth-child(5){width:8%%}
table.irr td.meas{color:var(--g1)}
table.irr .who{display:block;font-variant-caps:all-small-caps;letter-spacing:.06em;color:var(--g1)}
table.irr svg.mk{display:block;margin:.1rem 0 .3rem}
table.cal{width:auto;min-width:760px}
table.cal td,table.cal th{padding-right:1.6rem}
table.cal tr.sp th{border-bottom:0;padding-bottom:0;font-style:normal}
table.cal thead tr:first-child th{border-bottom:0}
table.cal tr.off td{color:var(--g2)}
table.cal tr[data-w] td{border-bottom:1px solid var(--g2)}
table.cal tr.rng td{color:var(--g1);font-style:italic;border-bottom:0}
table.rmc{min-width:900px}
table.rmc td:first-child,table.rmc th:first-child{width:17%%;color:var(--g1)}
table.rmc th{font-style:normal;color:var(--ink)}
table.rmc th:first-child{font-style:italic}
table.rmc svg.mk{vertical-align:0;margin-right:.3rem}
table.cal tr.sub td{padding-top:1.1rem;color:var(--g1);font-style:italic;border-bottom:1px solid var(--g2)}
table.cal td:first-child,table.cal th:first-child{white-space:nowrap}
table.cal.dense{width:100%%}
table.cal.dense td,table.cal.dense th{padding-right:.7rem}
table.cal.dense tr.rng td{font-size:.74rem}
figure.col .row{display:block}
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
            out.append('<figure class="%s" id="fig-%s">' % (b.get("cls", "wide"), b["fig"].replace("_", "-")))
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
    QUOTED.clear()
    QUOTED.update(D)
    PLATE_NO.clear()
    PLATE_NO.update({pl["id"]: pl["no"] for pl in P["plates"]})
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

    def sources(o):
        """Each 'src' of the data, at any depth."""
        if isinstance(o, dict):
            for k, v in o.items():
                if k == "src":
                    refs.update([v] if isinstance(v, str) else v)
                else:
                    sources(v)
        elif isinstance(o, list):
            for v in o:
                sources(v)

    sources(D)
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

    for i, pl in enumerate(D["plates"]["plates"]):
        if pl["no"] != i + 1:
            bad.append("plate %s has the number %d, and it is plate %d of the page" % (pl["id"], pl["no"], i + 1))
    if PLATE.search(page) or QUOTE.search(re.sub(r"<code>.*?</code>", "", page)):
        bad.append("the page has a {plate id} or a {file.key} that was not filled")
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
