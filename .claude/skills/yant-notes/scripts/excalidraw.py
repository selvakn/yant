#!/usr/bin/env python3
"""Excalidraw helpers for yant (stdlib only).

  excalidraw.py build SPEC.json [-o scene.excalidraw.json]
      Turn a compact diagram spec (nodes/edges/texts) into a full Excalidraw
      scene that opens and edits cleanly in the yant Excalidraw editor.

  excalidraw.py svg SCENE.json [-o preview.svg]
      Render an Excalidraw scene to a clean SVG preview (what yant shows inline).

  excalidraw.py validate SCENE.json
      Check a hand-written scene for structural problems.

Use "-" for stdin/stdout. See references/excalidraw.md for the spec format.
"""
import argparse
import json
import math
import random
import sys
import time
from html import escape

# ── palette (Excalidraw open-color picks) ────────────────────────────────────
PALETTE = {
    "default": ("#1e1e1e", "transparent"),
    "black": ("#1e1e1e", "transparent"),
    "gray": ("#495057", "#e9ecef"),
    "red": ("#e03131", "#ffc9c9"),
    "pink": ("#c2255c", "#fcc2d7"),
    "violet": ("#6741d9", "#d0bfff"),
    "blue": ("#1971c2", "#a5d8ff"),
    "teal": ("#0c8599", "#99e9f2"),
    "green": ("#2f9e44", "#b2f2bb"),
    "yellow": ("#f08c00", "#ffec99"),
    "orange": ("#e8590c", "#ffd8a8"),
}
FONT_FAMILIES = {"hand": 5, "normal": 2, "code": 3}
SHAPES = {"rectangle", "ellipse", "diamond"}

CHAR_W = 0.6  # rough glyph width / font size
LINE_H = 1.25


def die(msg):
    print(f"excalidraw.py: {msg}", file=sys.stderr)
    sys.exit(1)


def load_json(path):
    try:
        if path == "-":
            return json.load(sys.stdin)
        with open(path, encoding="utf-8") as f:
            return json.load(f)
    except (OSError, json.JSONDecodeError) as e:
        die(f"cannot read {path}: {e}")


def write_out(path, text):
    if not path or path == "-":
        sys.stdout.write(text)
    else:
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)


# ── build ────────────────────────────────────────────────────────────────────
class Builder:
    def __init__(self, spec):
        self.spec = spec
        self.rng = random.Random(spec.get("seed", 42))
        self.now = int(time.time() * 1000)
        self.elements = []
        self.index = 0
        self.font = FONT_FAMILIES.get(spec.get("font", "hand"), 5)

    def _id(self, prefix):
        return f"{prefix}-{self.rng.getrandbits(40):010x}"

    def _frac_index(self):
        # Excalidraw fractional indices: "a0".."aZ", "b00"... — base62, ordered.
        digits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
        i = self.index
        self.index += 1
        if i < 62:
            return "a" + digits[i]
        i -= 62
        return "b" + digits[(i // 62) % 62] + digits[i % 62]

    def _base(self, etype, x, y, w, h, stroke, bg, **kw):
        el = {
            "id": kw.pop("id", None) or self._id(etype[:4]),
            "type": etype,
            "x": round(x, 2), "y": round(y, 2),
            "width": round(w, 2), "height": round(h, 2),
            "angle": 0,
            "strokeColor": stroke,
            "backgroundColor": bg,
            "fillStyle": kw.pop("fillStyle", "solid"),
            "strokeWidth": kw.pop("strokeWidth", 2),
            "strokeStyle": kw.pop("strokeStyle", "solid"),
            "roughness": kw.pop("roughness", 1),
            "opacity": 100,
            "groupIds": [],
            "frameId": None,
            "index": self._frac_index(),
            "roundness": kw.pop("roundness", None),
            "seed": self.rng.randint(1, 2**31 - 1),
            "version": 1,
            "versionNonce": self.rng.randint(1, 2**31 - 1),
            "isDeleted": False,
            "boundElements": [],
            "updated": self.now,
            "link": None,
            "locked": False,
        }
        el.update(kw)
        self.elements.append(el)
        return el

    def text_size(self, text, size):
        lines = text.split("\n")
        w = max(len(l) for l in lines) * size * CHAR_W
        h = len(lines) * size * LINE_H
        return w, h

    def text(self, text, x, y, size=20, color="#1e1e1e", align="left", container=None, valign="top"):
        w, h = self.text_size(text, size)
        return self._base(
            "text", x, y, w, h, color, "transparent",
            text=text, originalText=text, fontSize=size, fontFamily=self.font,
            textAlign=align, verticalAlign=valign, containerId=container,
            autoResize=True, lineHeight=LINE_H,
        )

    def node(self, n, x, y, w, h):
        stroke, bg = PALETTE.get(n.get("color", "default"), PALETTE["default"])
        shape = n.get("shape", "rectangle")
        if shape not in SHAPES:
            die(f"node {n['id']}: unknown shape {shape!r} (use {', '.join(sorted(SHAPES))})")
        roundness = {"type": 3} if shape == "rectangle" else ({"type": 2} if shape == "diamond" else None)
        el = self._base(shape, x, y, w, h, stroke, bg, id=n["id"], roundness=roundness,
                        strokeStyle=n.get("style", "solid"), fillStyle=n.get("fill", "solid"))
        label = n.get("label", "")
        if label:
            size = n.get("fontSize", 20)
            tw, th = self.text_size(label, size)
            t = self.text(label, x + (w - tw) / 2, y + (h - th) / 2, size, stroke, "center", el["id"], "middle")
            el["boundElements"].append({"id": t["id"], "type": "text"})
        return el

    @staticmethod
    def edge_point(el, toward):
        """Point on el's boundary in the direction of `toward` (x, y)."""
        cx, cy = el["x"] + el["width"] / 2, el["y"] + el["height"] / 2
        dx, dy = toward[0] - cx, toward[1] - cy
        if dx == 0 and dy == 0:
            return cx, cy
        hw, hh = el["width"] / 2, el["height"] / 2
        if el["type"] == "ellipse":
            t = 1 / math.sqrt((dx / hw) ** 2 + (dy / hh) ** 2)
        elif el["type"] == "diamond":
            t = 1 / (abs(dx) / hw + abs(dy) / hh)
        else:
            t = min(hw / abs(dx) if dx else math.inf, hh / abs(dy) if dy else math.inf)
        return cx + dx * t, cy + dy * t

    def edge(self, e, by_id):
        for end in ("from", "to"):
            if e.get(end) not in by_id:
                die(f"edge {e}: unknown node {e.get(end)!r}")
        a, b = by_id[e["from"]], by_id[e["to"]]
        ac = (a["x"] + a["width"] / 2, a["y"] + a["height"] / 2)
        bc = (b["x"] + b["width"] / 2, b["y"] + b["height"] / 2)
        gap = 6
        sx, sy = self.edge_point(a, bc)
        ex, ey = self.edge_point(b, ac)
        length = math.hypot(ex - sx, ey - sy) or 1
        ux, uy = (ex - sx) / length, (ey - sy) / length
        sx, sy, ex, ey = sx + ux * gap, sy + uy * gap, ex - ux * gap, ey - uy * gap

        stroke = PALETTE.get(e.get("color", "default"), PALETTE["default"])[0]
        arrow = e.get("arrow", "end")
        etype = "line" if arrow == "none" else "arrow"
        dx, dy = ex - sx, ey - sy
        kw = dict(
            points=[[0, 0], [round(dx, 2), round(dy, 2)]],
            lastCommittedPoint=None,
            strokeStyle=e.get("style", "solid"),
            roundness={"type": 2},
        )
        if etype == "arrow":
            kw.update(
                startBinding={"elementId": a["id"], "focus": 0, "gap": gap},
                endBinding={"elementId": b["id"], "focus": 0, "gap": gap},
                startArrowhead="arrow" if arrow == "both" else None,
                endArrowhead="arrow",
                elbowed=False,
            )
        el = self._base(etype, sx, sy, abs(dx), abs(dy), stroke, "transparent", **kw)
        if etype == "arrow":
            a["boundElements"].append({"id": el["id"], "type": "arrow"})
            b["boundElements"].append({"id": el["id"], "type": "arrow"})
        label = e.get("label")
        if label:
            size = e.get("fontSize", 16)
            tw, th = self.text_size(label, size)
            mx, my = sx + dx / 2, sy + dy / 2
            t = self.text(label, mx - tw / 2, my - th / 2, size, stroke, "center",
                          el["id"] if etype == "arrow" else None, "middle")
            if etype == "arrow":
                el["boundElements"].append({"id": t["id"], "type": "text"})
        return el

    def layout(self, nodes, edges):
        """Layered layout for nodes without explicit x/y."""
        direction = self.spec.get("direction", "LR").upper()
        gap_main = self.spec.get("gap", 90)
        gap_cross = self.spec.get("gapCross", 50)
        ids = [n["id"] for n in nodes]
        incoming = {i: [] for i in ids}
        for e in edges:
            if e.get("to") in incoming and e.get("from") in incoming and e["from"] != e["to"]:
                incoming[e["to"]].append(e["from"])
        rank = {}

        def rank_of(i, stack=()):
            if i in rank:
                return rank[i]
            if i in stack:  # cycle
                return 0
            r = 0
            for p in incoming[i]:
                r = max(r, rank_of(p, stack + (i,)) + 1)
            rank[i] = r
            return r

        for i in ids:
            rank_of(i)
        for n in nodes:
            if "rank" in n:
                rank[n["id"]] = n["rank"]

        layers = {}
        for n in nodes:
            layers.setdefault(rank[n["id"]], []).append(n)

        sizes = {n["id"]: self.node_size(n) for n in nodes}
        main_sizes = {r: max((sizes[n["id"]][0] if direction == "LR" else sizes[n["id"]][1]) for n in layer)
                      for r, layer in layers.items()}
        cross_totals = {r: sum((sizes[n["id"]][1] if direction == "LR" else sizes[n["id"]][0]) for n in layer)
                        + gap_cross * (len(layer) - 1) for r, layer in layers.items()}
        max_cross = max(cross_totals.values()) if cross_totals else 0

        pos = {}
        main = 0
        for r in sorted(layers):
            cross = (max_cross - cross_totals[r]) / 2
            for n in layers[r]:
                w, h = sizes[n["id"]]
                if direction == "LR":
                    pos[n["id"]] = (main + (main_sizes[r] - w) / 2, cross)
                    cross += h + gap_cross
                else:
                    pos[n["id"]] = (cross, main + (main_sizes[r] - h) / 2)
                    cross += w + gap_cross
            main += main_sizes[r] + gap_main
        return pos, sizes

    def node_size(self, n):
        size = n.get("fontSize", 20)
        tw, th = self.text_size(n.get("label", "") or " ", size)
        pad_w, pad_h = (60, 40) if n.get("shape", "rectangle") == "rectangle" else (90, 60)
        w = n.get("w") or max(140, tw + pad_w)
        h = n.get("h") or max(70, th + pad_h)
        return w, h

    def build(self):
        nodes = self.spec.get("nodes", [])
        edges = self.spec.get("edges", [])
        seen = set()
        for n in nodes:
            if "id" not in n:
                die(f"node without id: {n}")
            if n["id"] in seen:
                die(f"duplicate node id {n['id']!r}")
            seen.add(n["id"])

        pos, sizes = self.layout(nodes, edges)
        by_id = {}
        for n in nodes:
            w, h = sizes[n["id"]]
            x, y = (n["x"], n["y"]) if "x" in n and "y" in n else pos[n["id"]]
            by_id[n["id"]] = self.node(n, x, y, w, h)

        for e in edges:
            self.edge(e, by_id)

        title = self.spec.get("title")
        if title:
            min_x = min((el["x"] for el in self.elements), default=0)
            min_y = min((el["y"] for el in self.elements), default=0)
            self.text(title, min_x, min_y - 70, 28)

        for t in self.spec.get("texts", []):
            color = PALETTE.get(t.get("color", "default"), PALETTE["default"])[0]
            self.text(t["text"], t.get("x", 0), t.get("y", 0), t.get("size", 20), color)

        return {
            "type": "excalidraw",
            "version": 2,
            "source": "yant-notes-skill",
            "elements": self.elements,
            "appState": {"gridSize": 20, "gridStep": 5, "gridModeEnabled": False,
                         "viewBackgroundColor": "#ffffff"},
            "files": {},
        }


# ── validate ─────────────────────────────────────────────────────────────────
def validate(scene):
    problems = []
    if scene.get("type") != "excalidraw":
        problems.append('top-level "type" must be "excalidraw"')
    els = scene.get("elements")
    if not isinstance(els, list):
        return problems + ['"elements" must be an array']
    ids = {}
    for i, el in enumerate(els):
        where = f"elements[{i}]"
        for k in ("id", "type", "x", "y"):
            if k not in el:
                problems.append(f"{where}: missing {k!r}")
        if el.get("id") in ids:
            problems.append(f"{where}: duplicate id {el.get('id')!r}")
        ids[el.get("id")] = el
        if el.get("type") in ("arrow", "line", "freedraw") and not el.get("points"):
            problems.append(f"{where}: {el.get('type')} needs 'points'")
        if el.get("type") == "text" and "text" not in el:
            problems.append(f"{where}: text element needs 'text'")
    for i, el in enumerate(els):
        cid = el.get("containerId")
        if cid and cid not in ids:
            problems.append(f"elements[{i}]: containerId {cid!r} not found")
        for b in ("startBinding", "endBinding"):
            ref = (el.get(b) or {}).get("elementId")
            if ref and ref not in ids:
                problems.append(f"elements[{i}]: {b} references missing {ref!r}")
    return problems


# ── svg ──────────────────────────────────────────────────────────────────────
FONT_CSS = {
    1: "Virgil, Excalifont, 'Segoe Print', 'Comic Sans MS', cursive",
    5: "Excalifont, Virgil, 'Segoe Print', 'Comic Sans MS', cursive",
    2: "Helvetica, Arial, sans-serif",
    6: "Nunito, Helvetica, Arial, sans-serif",
    3: "'Cascadia Code', Menlo, monospace",
    8: "'Comic Shanns', Menlo, monospace",
}
DASH = {"dashed": "8 6", "dotted": "1.5 6"}


def _bbox(els):
    xs, ys = [], []
    for el in els:
        x, y = el.get("x", 0), el.get("y", 0)
        if el.get("points"):
            for px, py in el["points"]:
                xs.append(x + px)
                ys.append(y + py)
        else:
            xs += [x, x + el.get("width", 0)]
            ys += [y, y + el.get("height", 0)]
    return min(xs), min(ys), max(xs), max(ys)


def _common(el):
    attrs = []
    if el.get("opacity", 100) != 100:
        attrs.append(f'opacity="{el["opacity"] / 100:.2f}"')
    if el.get("angle"):
        cx = el["x"] + el.get("width", 0) / 2
        cy = el["y"] + el.get("height", 0) / 2
        attrs.append(f'transform="rotate({math.degrees(el["angle"]):.2f} {cx:.2f} {cy:.2f})"')
    return " ".join(attrs)


def _stroke(el):
    s = f'stroke="{escape(el.get("strokeColor", "#1e1e1e"))}" stroke-width="{el.get("strokeWidth", 2)}"'
    dash = DASH.get(el.get("strokeStyle"))
    if dash:
        s += f' stroke-dasharray="{dash}"'
    return s + ' stroke-linecap="round" stroke-linejoin="round"'


def _fill(el):
    bg = el.get("backgroundColor", "transparent")
    if bg in ("transparent", "", None):
        return 'fill="none"'
    op = "" if el.get("fillStyle", "solid") == "solid" else ' fill-opacity="0.55"'
    return f'fill="{escape(bg)}"{op}'


def _arrowhead(tip, prev, color, width):
    ang = math.atan2(tip[1] - prev[1], tip[0] - prev[0])
    size = 10 + width * 2
    pts = []
    for da in (math.radians(155), -math.radians(155)):
        pts.append((tip[0] + size * math.cos(ang + da), tip[1] + size * math.sin(ang + da)))
    return (f'<polyline points="{pts[0][0]:.2f},{pts[0][1]:.2f} {tip[0]:.2f},{tip[1]:.2f} '
            f'{pts[1][0]:.2f},{pts[1][1]:.2f}" fill="none" stroke="{escape(color)}" '
            f'stroke-width="{width}" stroke-linecap="round" stroke-linejoin="round"/>')


def _text_svg(el, by_id):
    size = el.get("fontSize", 20)
    lh = size * el.get("lineHeight", LINE_H)
    lines = str(el.get("text", "")).split("\n")
    align = el.get("textAlign", "left")
    x, y, w, h = el["x"], el["y"], el.get("width", 0), el.get("height", 0)
    container = by_id.get(el.get("containerId"))
    if container and container.get("type") not in ("arrow", "line"):
        # Center within the container regardless of stored text box.
        x, w = container["x"], container.get("width", 0)
        block = lh * len(lines)
        y = container["y"] + (container.get("height", 0) - block) / 2
        align = "center"
    anchor = {"left": "start", "center": "middle", "right": "end"}.get(align, "start")
    tx = x if anchor == "start" else (x + w / 2 if anchor == "middle" else x + w)
    family = FONT_CSS.get(el.get("fontFamily", 5), FONT_CSS[5])
    tspans = "".join(
        f'<tspan x="{tx:.2f}" y="{y + lh * i + size * 0.95:.2f}">{escape(line) or " "}</tspan>'
        for i, line in enumerate(lines)
    )
    bg = ""
    if container and container.get("type") == "arrow":
        bw = max(len(l) for l in lines) * size * CHAR_W + 8
        bg = (f'<rect x="{tx - bw / 2:.2f}" y="{y - 2:.2f}" width="{bw:.2f}" height="{lh * len(lines) + 4:.2f}" '
              f'fill="#ffffff"/>')
    return (f'{bg}<text font-family="{escape(family)}" font-size="{size}" '
            f'fill="{escape(el.get("strokeColor", "#1e1e1e"))}" text-anchor="{anchor}" {_common(el)}>{tspans}</text>')


# Raster image types yant accepts in SVG previews (SVG images are rejected server-side).
RASTER_DATA_TYPES = {"data:image/png", "data:image/jpeg", "data:image/jpg", "data:image/gif", "data:image/webp"}


def render_svg(scene, warn=None):
    """Render a scene to SVG. Problems (e.g. unrenderable images) are passed to
    warn(msg), which defaults to printing on stderr."""
    warn = warn or (lambda m: print(f"excalidraw.py: warning: {m}", file=sys.stderr))
    warnings = []
    files = scene.get("files") or {}
    els = [e for e in scene.get("elements", []) if not e.get("isDeleted")]
    bg = (scene.get("appState") or {}).get("viewBackgroundColor", "#ffffff")
    if not els:
        return ('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 100" width="200" height="100">'
                f'<rect width="200" height="100" fill="{escape(bg)}"/></svg>\n')
    by_id = {e.get("id"): e for e in els}
    pad = 20
    x0, y0, x1, y1 = _bbox(els)
    x0, y0, w, h = x0 - pad, y0 - pad, (x1 - x0) + 2 * pad, (y1 - y0) + 2 * pad
    out = [f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{x0:.2f} {y0:.2f} {w:.2f} {h:.2f}" '
           f'width="{w:.0f}" height="{h:.0f}">',
           f'<rect x="{x0:.2f}" y="{y0:.2f}" width="{w:.2f}" height="{h:.2f}" fill="{escape(bg)}"/>']
    texts = []
    for el in els:
        t = el.get("type")
        x, y = el.get("x", 0), el.get("y", 0)
        ew, eh = el.get("width", 0), el.get("height", 0)
        common = _common(el)
        if t == "rectangle":
            r = min(ew, eh) * 0.15 if el.get("roundness") else 0
            out.append(f'<rect x="{x:.2f}" y="{y:.2f}" width="{ew:.2f}" height="{eh:.2f}" rx="{r:.2f}" '
                       f'{_fill(el)} {_stroke(el)} {common}/>')
        elif t == "ellipse":
            out.append(f'<ellipse cx="{x + ew / 2:.2f}" cy="{y + eh / 2:.2f}" rx="{ew / 2:.2f}" ry="{eh / 2:.2f}" '
                       f'{_fill(el)} {_stroke(el)} {common}/>')
        elif t == "diamond":
            pts = f"{x + ew / 2:.2f},{y:.2f} {x + ew:.2f},{y + eh / 2:.2f} {x + ew / 2:.2f},{y + eh:.2f} {x:.2f},{y + eh / 2:.2f}"
            out.append(f'<polygon points="{pts}" {_fill(el)} {_stroke(el)} {common}/>')
        elif t in ("line", "arrow", "freedraw"):
            pts = [(x + px, y + py) for px, py in el.get("points", [])]
            if len(pts) < 2:
                continue
            p = " ".join(f"{px:.2f},{py:.2f}" for px, py in pts)
            fill = _fill(el) if t == "line" and pts[0] == pts[-1] else 'fill="none"'
            out.append(f'<polyline points="{p}" {fill} {_stroke(el)} {common}/>')
            color, sw = el.get("strokeColor", "#1e1e1e"), el.get("strokeWidth", 2)
            if t == "arrow":
                if el.get("endArrowhead"):
                    out.append(_arrowhead(pts[-1], pts[-2], color, sw))
                if el.get("startArrowhead"):
                    out.append(_arrowhead(pts[0], pts[1], color, sw))
        elif t == "text":
            texts.append(el)  # draw text last so it sits above shapes and arrows
        elif t == "frame":
            out.append(f'<rect x="{x:.2f}" y="{y:.2f}" width="{ew:.2f}" height="{eh:.2f}" fill="none" '
                       f'stroke="#bbb" stroke-dasharray="4 4" {common}/>')
            if el.get("name"):
                out.append(f'<text x="{x:.2f}" y="{y - 6:.2f}" font-family="Helvetica, Arial, sans-serif" '
                           f'font-size="14" fill="#888">{escape(el["name"])}</text>')
        elif t == "image":
            f = files.get(el.get("fileId")) or {}
            url = str(f.get("dataURL", ""))
            if url.split(";", 1)[0].lower() in RASTER_DATA_TYPES:
                out.append(f'<image x="{x:.2f}" y="{y:.2f}" width="{ew:.2f}" height="{eh:.2f}" '
                           f'href="{escape(url)}" preserveAspectRatio="none" {common}/>')
            else:
                why = "missing from scene files" if not url else f"unsupported type {url.split(';', 1)[0][5:]}"
                warnings.append(f"image {el.get('id')}: {why}; drawn as a placeholder in the preview")
                out.append(f'<rect x="{x:.2f}" y="{y:.2f}" width="{ew:.2f}" height="{eh:.2f}" fill="#f1f3f5" '
                           f'stroke="#ced4da" {common}/>')
    for el in texts:
        out.append(_text_svg(el, by_id))
    out.append("</svg>\n")
    for m in warnings:
        warn(m)
    return "\n".join(out)


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    b = sub.add_parser("build", help="compact spec -> Excalidraw scene")
    b.add_argument("spec")
    b.add_argument("-o", "--out", default="-")
    s = sub.add_parser("svg", help="Excalidraw scene -> SVG preview")
    s.add_argument("scene")
    s.add_argument("-o", "--out", default="-")
    v = sub.add_parser("validate", help="check a scene for structural problems")
    v.add_argument("scene")
    args = ap.parse_args()

    if args.cmd == "build":
        spec = load_json(args.spec)
        write_out(args.out, json.dumps(Builder(spec).build(), indent=2) + "\n")
    elif args.cmd == "svg":
        write_out(args.out, render_svg(load_json(args.scene)))
    else:
        problems = validate(load_json(args.scene))
        if problems:
            print("\n".join(problems), file=sys.stderr)
            sys.exit(1)
        print("ok")


if __name__ == "__main__":
    main()
