#!/usr/bin/env python3
"""Builds the Chronomap specification constellation.

Sources:  projects/src/<id>.md   (small markdown subset, see projects/src/README.md)
Outputs:  projects/specifications.{txt,html}      the hub (id "specifications")
          projects/spec/<id>.{txt,html}           every other document

One source gives both formats, so the .txt and .html versions cannot drift.
Cross links are written [text](doc-id#anchor) and are checked on every build:
a broken link or anchor fails the build.

Usage:  python3 projects/build.py            build everything and check links
"""
import html
import re
import sys
import textwrap
from pathlib import Path

ROOT = Path(__file__).resolve().parent
SRC = ROOT / "src"
HUB = "specifications"
VERSION = "0.4 (draft)"
DATE = "2026-12-02"
WIDTH = 79

GROUPS = [("hub", "Hub"), ("general", "General part"), ("container", "Containers")]


# ----------------------------------------------------------------- parsing --

class Doc:
    def __init__(self, doc_id, text):
        self.id = doc_id
        head, _, body = text.partition("\n---\n")
        self.meta = {}
        for line in head.strip().splitlines():
            k, _, v = line.partition(":")
            self.meta[k.strip()] = v.strip()
        self.title = self.meta["title"]
        self.group = self.meta.get("group", "general")
        self.order = int(self.meta.get("order", "50"))
        self.summary = self.meta.get("summary", "")
        self.status = self.meta.get("status", "")
        self.blocks = []
        self.anchors = {}  # id -> number string
        self.toc = []      # (level, number, title, id)
        self._parse(body)

    @property
    def rel(self):  # path of the output files without extension, relative to projects/
        return HUB if self.id == HUB else f"spec/{self.id}"

    def _parse(self, body):
        lines = body.splitlines()
        i, n = 0, len(lines)
        counters = [0, 0, 0]
        while i < n:
            ln = lines[i]
            if not ln.strip():
                i += 1
                continue
            if ln.startswith("```"):
                j = i + 1
                buf = []
                while j < n and not lines[j].startswith("```"):
                    buf.append(lines[j])
                    j += 1
                info = ln[3:].strip().split()
                if info[:1] == ["include"]:  # ```include <path under projects/src/include or repo root> [first last]
                    rel = info[1]
                    p = (SRC / "include" / rel) if (SRC / "include" / rel).exists() else (ROOT.parent / rel)
                    src = p.read_text(encoding="utf-8").splitlines()
                    if len(info) == 4:
                        src = src[int(info[2]) - 1:int(info[3])]
                    buf = src
                self.blocks.append(("code", "\n".join(buf)))
                i = j + 1
                continue
            m = re.match(r"^(#{2,4}) (.+?)(?:\s+\{#([\w-]+)\})?\s*$", ln)
            if m:
                lvl = len(m.group(1)) - 1  # 1..3
                counters[lvl - 1] += 1
                for k in range(lvl, 3):
                    counters[k] = 0
                num = ".".join(str(c) for c in counters[:lvl])
                title = m.group(2)
                hid = m.group(3) or re.sub(r"[^a-z0-9]+", "-", title.lower()).strip("-")
                if hid in self.anchors:
                    raise SystemExit(f"{self.id}: duplicate anchor {hid}")
                self.anchors[hid] = num
                self.toc.append((lvl, num, title, hid))
                self.blocks.append(("h", lvl, num, title, hid))
                i += 1
                continue
            if ln.startswith("|"):
                rows = []
                while i < n and lines[i].startswith("|"):
                    cells = [c.strip() for c in re.split(r"(?<!\\)\|", lines[i].strip().strip("|"))]
                    rows.append([c.replace("\\|", "|") for c in cells])
                    i += 1
                rows = [r for r in rows if not all(re.fullmatch(r":?-{2,}:?", c) for c in r)]
                self.blocks.append(("table", rows[0], rows[1:]))
                continue
            if ln.startswith("> "):
                buf = []
                while i < n and lines[i].startswith(">"):
                    buf.append(lines[i][1:].strip())
                    i += 1
                paras, cur = [], []
                for b in buf:
                    if b:
                        cur.append(b)
                    elif cur:
                        paras.append(" ".join(cur))
                        cur = []
                if cur:
                    paras.append(" ".join(cur))
                self.blocks.append(("note", paras))
                continue
            if re.match(r"^\s*(- |\d+\. )", ln):
                items = []  # (level, ordered, text)
                while i < n and lines[i].strip():
                    mm = re.match(r"^(\s*)(- |\d+\. )(.*)$", lines[i])
                    if mm:
                        items.append([len(mm.group(1)) // 2, mm.group(2) != "- ", mm.group(3)])
                    elif items:
                        items[-1][2] += " " + lines[i].strip()
                    else:
                        break
                    i += 1
                self.blocks.append(("list", items))
                continue
            buf = []
            while i < n and lines[i].strip() and not re.match(r"^(#{2,4} |```|\||> |\s*- |\s*\d+\. )", lines[i]):
                buf.append(lines[i].strip())
                i += 1
            self.blocks.append(("p", " ".join(buf)))


def load_docs():
    docs = {}
    for p in sorted(SRC.glob("*.md")):
        if p.name == "README.md":
            continue
        docs[p.stem] = Doc(p.stem, p.read_text(encoding="utf-8"))
    if HUB not in docs:
        raise SystemExit("missing hub source projects/src/specifications.md")
    return docs


def ordered(docs):
    gi = {g: i for i, (g, _) in enumerate(GROUPS)}
    return sorted(docs.values(), key=lambda d: (gi.get(d.group, 9), d.order, d.id))


# ------------------------------------------------------------------ links ---

LINK_RE = re.compile(r"(`[^`]+`)|(\*\*.+?\*\*)|(\[[^\]]+\]\([^)]+\))")
errors = []


def resolve(docs, cur, target):
    """-> (doc id, anchor or None, number or None) or None for external links."""
    if re.match(r"^(https?:|mailto:)", target):
        return None
    did, _, anc = target.partition("#")
    did = did or cur.id
    if did not in docs:
        errors.append(f"{cur.id}: link to unknown document '{did}'")
        return (did, anc or None, None)
    num = None
    if anc:
        if anc not in docs[did].anchors:
            errors.append(f"{cur.id}: link to unknown anchor '{did}#{anc}'")
        else:
            num = docs[did].anchors[anc]
    return (did, anc or None, num)


def href(docs, cur, did, anc, ext):
    """Relative URL from the current document to document `did`."""
    here_hub, there_hub = cur.id == HUB, did == HUB
    if here_hub and there_hub:
        base = f"{HUB}.{ext}"
    elif here_hub:
        base = f"spec/{did}.{ext}"
    elif there_hub:
        base = f"../{HUB}.{ext}"
    else:
        base = f"{did}.{ext}"
    return base + (f"#{anc}" if anc and ext == "html" else "")


def inline_html(docs, cur, text):
    out, pos = [], 0
    for m in LINK_RE.finditer(text):
        out.append(html.escape(text[pos:m.start()], quote=False))
        pos = m.end()
        if m.group(1):
            out.append("<code>" + html.escape(m.group(1)[1:-1], quote=False) + "</code>")
        elif m.group(2):
            out.append("<strong>" + inline_html(docs, cur, m.group(2)[2:-2]) + "</strong>")
        else:
            mm = re.match(r"\[([^\]]+)\]\(([^)]+)\)", m.group(3))
            label, target = mm.group(1), mm.group(2)
            r = resolve(docs, cur, target)
            url = target if r is None else href(docs, cur, r[0], r[1], "html")
            ext = ' rel="noopener"' if r is None else ""
            out.append(f'<a href="{html.escape(url)}"{ext}>{inline_html(docs, cur, label)}</a>')
    out.append(html.escape(text[pos:], quote=False))
    return "".join(out)


def inline_txt(docs, cur, text):
    out, pos = [], 0
    for m in LINK_RE.finditer(text):
        out.append(text[pos:m.start()])
        pos = m.end()
        if m.group(1):
            out.append(m.group(1)[1:-1])
        elif m.group(2):
            out.append(inline_txt(docs, cur, m.group(2)[2:-2]))
        else:
            mm = re.match(r"\[([^\]]+)\]\(([^)]+)\)", m.group(3))
            label, target = mm.group(1), mm.group(2)
            r = resolve(docs, cur, target)
            label = inline_txt(docs, cur, label)
            if r is None:
                out.append(f"{label} <{target}>")
            elif r[0] == cur.id:
                out.append(f"{label} [section {r[2]}]" if r[2] else label)
            else:
                f = href(docs, cur, r[0], None, "txt")
                out.append(f"{label} [{f}" + (f", section {r[2]}" if r[2] else "") + "]")
    out.append(text[pos:])
    return "".join(out)


# -------------------------------------------------------------------- txt ---

def wrap(text, indent="", sub=None, width=WIDTH):
    return textwrap.fill(text, width=width, initial_indent=indent,
                         subsequent_indent=indent if sub is None else sub,
                         break_long_words=False, break_on_hyphens=False)


def txt_table(head, rows, docs, cur):
    head = [inline_txt(docs, cur, c) for c in head]
    rows = [[inline_txt(docs, cur, c) for c in r] for r in rows]
    ncol = len(head)
    rows = [(r + [""] * ncol)[:ncol] for r in rows]
    allr = [head] + rows
    nat = [max(len(r[c]) for r in allr) for c in range(ncol)]
    minw = [min(max([len(w) for r in allr for w in r[c].split()] + [3]), 20) for c in range(ncol)]
    avail = WIDTH - 2 - (3 * ncol + 1)
    w = nat[:]
    while sum(w) > avail:
        c = max(range(ncol), key=lambda k: w[k] - minw[k])
        if w[c] <= minw[c]:
            c = max(range(ncol), key=lambda k: w[k])
            if w[c] <= 4:
                break
        w[c] -= 1
    sep = "  +" + "+".join("-" * (x + 2) for x in w) + "+"
    hsep = "  +" + "+".join("=" * (x + 2) for x in w) + "+"

    def fmt(r):
        cells = [textwrap.wrap(r[c], w[c], break_long_words=True, break_on_hyphens=False) or [""] for c in range(ncol)]
        h = max(len(x) for x in cells)
        lines = []
        for k in range(h):
            lines.append("  | " + " | ".join((cells[c][k] if k < len(cells[c]) else "").ljust(w[c]) for c in range(ncol)) + " |")
        return lines
    out = [sep] + fmt(head) + [hsep]
    for r in rows:
        out += fmt(r) + [sep]
    return "\n".join(out)


def nav_lines(docs, cur):
    lines = []
    for g, gname in GROUPS:
        ds = [d for d in ordered(docs) if d.group == g]
        if not ds:
            continue
        lines.append(f"  {gname}:")
        for d in ds:
            mark = "*" if d.id == cur.id else " "
            f = href(docs, cur, d.id, None, "txt") if d.id != cur.id else "(this file)"
            lines.append(f"   {mark} {d.title}")
            lines.append(f"        {f}")
    return lines


def render_txt(docs, cur):
    o = []
    bar = "=" * WIDTH
    rule = "-" * WIDTH
    o += [bar, f" CHRONOMAP - {cur.title.upper()}", f" Project specification, version {VERSION}, {DATE}", bar, ""]
    if cur.summary:
        o += [wrap(cur.summary), ""]
    if cur.status:
        o += [wrap("Status: " + cur.status), ""]
    o += ["THE SPECIFICATION SET (* = this file)"] + nav_lines(docs, cur) + [""]
    secs = [t for t in cur.toc if t[0] <= 2]
    if secs:
        o += ["CONTENTS"]
        for lvl, num, title, _ in secs:
            o.append(("  " + num + "  " + title) if lvl == 1 else ("      " + num + "  " + title))
        o.append("")
    for b in cur.blocks:
        k = b[0]
        if k == "h":
            _, lvl, num, title, _ = b
            if lvl == 1:
                o += ["", rule, f"{num}. {title.upper()}", rule, ""]
            elif lvl == 2:
                o += ["", f"{num} {title}", ""]
            else:
                o += [f"{num} {title}", ""]
        elif k == "p":
            o += [wrap(inline_txt(docs, cur, b[1])), ""]
        elif k == "note":
            for para in b[1]:
                o += [wrap(inline_txt(docs, cur, para), "  | ", "  | ")]
                o.append("  |")
            o.pop()
            o.append("")
        elif k == "list":
            cnt = {}
            for lvl, ordered_, text in b[1]:
                ind = 2 + 4 * lvl
                if ordered_:
                    cnt[lvl] = cnt.get(lvl, 0) + 1
                    mark = f"{cnt[lvl]}. "
                else:
                    mark = "- "
                for deeper in [x for x in cnt if x > lvl]:
                    del cnt[deeper]
                o.append(wrap(inline_txt(docs, cur, text), " " * ind + mark, " " * (ind + len(mark))))
            o.append("")
        elif k == "table":
            o += [txt_table(b[1], b[2], docs, cur), ""]
        elif k == "code":
            o += ["    " + x if x else "" for x in b[1].splitlines()]
            o.append("")
    o += ["", bar, "END OF DOCUMENT", bar, ""]
    text = "\n".join(o)
    text = re.sub(r"\n{4,}", "\n\n\n", text)
    return text


# ------------------------------------------------------------------- html ---

CSS = """
  :root { --bg:#fff; --surface:#f7f8fa; --border:#e5e7eb; --text:#1f2328; --muted:#57606a; --accent:#3b82d4; --second:#7c5cd8; --ok:#2e8b4f; --warn:#b7791f; }
  * { box-sizing: border-box; }
  body { margin:0; background:var(--bg); color:var(--text); font:15px/1.6 -apple-system,"Segoe UI",system-ui,sans-serif; }
  main { max-width: 920px; margin: 0 auto; padding: 24px 20px 64px; }
  h1 { font-size: 28px; margin: 8px 0 4px; }
  h2 { font-size: 21px; margin: 40px 0 10px; padding-top: 12px; border-top: 1px solid var(--border); }
  h3 { font-size: 17px; margin: 26px 0 6px; }
  h4 { font-size: 15px; margin: 18px 0 4px; }
  h2 .n, h3 .n, h4 .n { color: var(--muted); font-weight: 400; margin-right: 8px; }
  p, li { margin: 6px 0; }
  ul, ol { padding-left: 22px; }
  .muted { color: var(--muted); }
  a { color: var(--accent); text-decoration: none; }
  a:hover { text-decoration: underline; }
  code { background: var(--surface); border: 1px solid var(--border); border-radius: 3px; padding: 0 4px; font-size: 13px; }
  pre { background: var(--surface); border: 1px solid var(--border); border-radius: 6px; padding: 12px 14px; overflow-x: auto; font-size: 12.5px; line-height: 1.45; }
  pre code { background: none; border: 0; padding: 0; }
  table { border-collapse: collapse; width: 100%; margin: 10px 0; font-size: 14px; }
  th, td { border: 1px solid var(--border); padding: 6px 10px; text-align: left; vertical-align: top; }
  th { background: var(--surface); }
  .box { background: var(--surface); border: 1px solid var(--border); border-left: 3px solid var(--accent); padding: 4px 14px; margin: 12px 0; border-radius: 4px; }
  .set { background: var(--surface); border: 1px solid var(--border); border-radius: 6px; padding: 8px 14px; margin: 10px 0 18px; font-size: 14px; }
  .set b { color: var(--muted); font-weight: 600; margin-right: 6px; }
  .set a { margin-right: 12px; white-space: nowrap; }
  .set a.cur { color: var(--text); font-weight: 600; }
  .tag { display:inline-block; font-size:11px; color:#fff; background:var(--second); border-radius:3px; padding:0 6px; margin-left:6px; vertical-align:2px; }
  .st { display:inline-block; font-size:12px; color:#fff; border-radius:3px; padding:0 8px; margin-right:8px; }
  .st.built { background: var(--ok); } .st.partial { background: var(--warn); } .st.planned { background: var(--muted); }
  nav.toc { background: var(--surface); border: 1px solid var(--border); border-radius: 6px; padding: 10px 18px; margin: 16px 0; }
  nav.toc ol { margin: 4px 0; columns: 2; list-style: none; padding-left: 0; }
  nav.toc .l2 { padding-left: 16px; font-size: 13px; }
  .pn { display:flex; justify-content: space-between; margin-top: 40px; padding-top: 12px; border-top: 1px solid var(--border); font-size: 14px; }
  footer { margin-top: 24px; font-size: 12px; color: var(--muted); text-align: center; }
"""


def render_html(docs, cur):
    o = ["<!DOCTYPE html>", '<html lang="en">', "<head>", '<meta charset="utf-8">',
         '<meta name="viewport" content="width=device-width, initial-scale=1">',
         f"<title>Chronomap - {html.escape(cur.title)}</title>", f"<style>{CSS}</style>", "</head>", "<body>", "<main>"]
    o.append('<div class="set">')
    for g, gname in GROUPS:
        ds = [d for d in ordered(docs) if d.group == g]
        if not ds:
            continue
        o.append(f"<div><b>{gname}</b>")
        for d in ds:
            cls = ' class="cur"' if d.id == cur.id else ""
            o.append(f'<a{cls} href="{href(docs, cur, d.id, None, "html")}">{html.escape(d.title)}</a>')
        o.append("</div>")
    o.append("</div>")
    o.append(f"<h1>{html.escape(cur.title)}</h1>")
    o.append(f'<p class="muted">Chronomap project specification, version {VERSION}, {DATE}</p>')
    if cur.summary:
        o.append(f"<p>{inline_html(docs, cur, cur.summary)}</p>")
    if cur.status:
        kind = cur.status.split()[0].lower().strip(".,:")
        cls = kind if kind in ("built", "partial", "planned") else "planned"
        o.append(f'<p><span class="st {cls}">{html.escape(kind)}</span>{inline_html(docs, cur, cur.status.split(" ", 1)[1] if " " in cur.status else "")}</p>')
    secs = [t for t in cur.toc if t[0] <= 2]
    if len(secs) > 3:
        o.append('<nav class="toc"><strong>Contents</strong><ol>')
        for lvl, num, title, hid in secs:
            c = ' class="l2"' if lvl == 2 else ""
            o.append(f'<li{c}><a href="#{hid}">{num} {html.escape(title)}</a></li>')
        o.append("</ol></nav>")
    for b in cur.blocks:
        k = b[0]
        if k == "h":
            _, lvl, num, title, hid = b
            t = lvl + 1
            o.append(f'<h{t} id="{hid}"><span class="n">{num}</span>{inline_html(docs, cur, title)}</h{t}>')
        elif k == "p":
            o.append(f"<p>{inline_html(docs, cur, b[1])}</p>")
        elif k == "note":
            o.append('<div class="box">' + "".join(f"<p>{inline_html(docs, cur, p)}</p>" for p in b[1]) + "</div>")
        elif k == "list":
            stack = []  # (level, tag)
            for lvl, ordered_, text in b[1]:
                tag = "ol" if ordered_ else "ul"
                while stack and stack[-1][0] > lvl:
                    o.append(f"</li></{stack.pop()[1]}>")
                if stack and stack[-1][0] == lvl:
                    o.append("</li>")
                else:
                    o.append(f"<{tag}>")
                    stack.append((lvl, tag))
                o.append(f"<li>{inline_html(docs, cur, text)}")
            while stack:
                o.append(f"</li></{stack.pop()[1]}>")
        elif k == "table":
            o.append("<table><thead><tr>" + "".join(f"<th>{inline_html(docs, cur, c)}</th>" for c in b[1]) + "</tr></thead><tbody>")
            for r in b[2]:
                o.append("<tr>" + "".join(f"<td>{inline_html(docs, cur, c)}</td>" for c in r) + "</tr>")
            o.append("</tbody></table>")
        elif k == "code":
            o.append("<pre><code>" + html.escape(b[1]) + "</code></pre>")
    seq = ordered(docs)
    i = [d.id for d in seq].index(cur.id)
    prev = seq[i - 1] if i > 0 else None
    nxt = seq[i + 1] if i + 1 < len(seq) else None
    o.append('<div class="pn"><span>')
    if prev:
        o.append(f'&larr; <a href="{href(docs, cur, prev.id, None, "html")}">{html.escape(prev.title)}</a>')
    o.append("</span><span>")
    if nxt:
        o.append(f'<a href="{href(docs, cur, nxt.id, None, "html")}">{html.escape(nxt.title)}</a> &rarr;')
    o.append("</span></div>")
    txt = f"{cur.id}.txt"
    o.append(f'<footer>Plain-text version of this document: <a href="{txt}">{txt}</a></footer>')
    o += ["</main>", "</body>", "</html>", ""]
    return "\n".join(o)


# ------------------------------------------------------------------- main ---

def main():
    docs = load_docs()
    for d in docs.values():
        render_html(docs, d)  # collects link errors first
        render_txt(docs, d)
    if errors:
        print("LINK ERRORS:")
        for e in sorted(set(errors)):
            print("  " + e)
        return 1
    (ROOT / "spec").mkdir(exist_ok=True)
    total = 0
    for d in docs.values():
        t = render_txt(docs, d)
        h = render_html(docs, d)
        (ROOT / f"{d.rel}.txt").write_text(t, encoding="utf-8")
        (ROOT / f"{d.rel}.html").write_text(h, encoding="utf-8")
        total += len(t) + len(h)
        long_lines = [x for x in t.splitlines() if len(x) > WIDTH]
        print(f"{d.rel:34s} txt {len(t):7d} B  html {len(h):7d} B  lines>{WIDTH}: {len(long_lines)}")
    print(f"{len(docs)} documents, {total // 1024} KB, links OK")
    return 0


if __name__ == "__main__":
    sys.exit(main())
