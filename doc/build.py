#!/usr/bin/env python3
"""Builds doc/html from the Markdown files in doc/.

* every doc/*.md becomes doc/html/<name>.html (README.md becomes index.html)
* ```mermaid blocks are rendered to inline SVG by Mermaid in headless Chrome,
  so the pages need neither JavaScript nor a network
* every relative link and heading anchor is checked; a broken one fails the build

Usage:   python3 doc/build.py
Needs:   python3 with the "markdown" package, Google Chrome or Chromium,
         mermaid.min.js (MERMAID_JS, or doc/.cache/mermaid.min.js, or fetched
         once with "npm pack mermaid@11")
Env:     CHROME      browser binary (default: first of google-chrome, chromium, chromium-browser)
         MERMAID_JS  path to mermaid.min.js
"""
import html
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

import markdown

DOC = Path(__file__).resolve().parent
OUT = DOC / "html"
CACHE = DOC / ".cache"

# (file, nav title) in reading order
PAGES = [
    ("README.md", "Home"),
    ("overview.md", "Overview"),
    ("architecture.md", "Architecture"),
    ("kafka-messages.md", "Kafka messages"),
    ("data-classes.md", "Data classes"),
    ("database.md", "Database"),
    ("web.md", "Web application"),
    ("command-center.md", "Command Centre"),
    ("deployment.md", "Deployment"),
    ("development.md", "Development"),
]

FENCE = re.compile(r"^```mermaid[ \t]*\n(.*?)^```[ \t]*$", re.S | re.M)


def out_name(md_name):
    return "index.html" if md_name == "README.md" else md_name[:-3] + ".html"


def find_chrome():
    if os.environ.get("CHROME"):
        return os.environ["CHROME"]
    for c in ("google-chrome", "chromium", "chromium-browser"):
        p = shutil.which(c)
        if p:
            return p
    sys.exit("no Chrome/Chromium found; set CHROME")


def find_mermaid():
    if os.environ.get("MERMAID_JS"):
        return Path(os.environ["MERMAID_JS"])
    js = CACHE / "mermaid.min.js"
    if js.exists():
        return js
    npm = shutil.which("npm")
    if not npm:
        sys.exit("mermaid.min.js not found; set MERMAID_JS or install npm")
    CACHE.mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory() as tmp:
        subprocess.run([npm, "pack", "mermaid@11"], cwd=tmp, check=True, capture_output=True)
        tgz = next(Path(tmp).glob("mermaid-*.tgz"))
        subprocess.run(["tar", "xzf", str(tgz), "package/dist/mermaid.min.js"], cwd=tmp, check=True)
        shutil.copy(Path(tmp) / "package/dist/mermaid.min.js", js)
    return js


HARNESS = """<!DOCTYPE html><html><head><meta charset="utf-8"></head><body>
<script src="file://%(js)s"></script>
<script>
const SRC = %(src)s;
mermaid.initialize({startOnLoad: false, theme: 'default', securityLevel: 'loose',
  flowchart: {htmlLabels: true, curve: 'basis'}, sequence: {useMaxWidth: true}});
(async () => {
  for (let i = 0; i < SRC.length; i++) {
    const s = document.createElement('section');
    s.id = 'out-' + i;
    try {
      const r = await mermaid.render('%(prefix)s' + i, SRC[i]);
      s.innerHTML = r.svg;
    } catch (e) {
      s.textContent = 'MERMAID-ERROR ' + (e && e.message ? e.message : e);
    }
    document.body.appendChild(s);
  }
  document.body.appendChild(document.createElement('hr')).id = 'done';
})();
</script></body></html>"""


def render_mermaid(sources, prefix, chrome, js):
    """Returns one SVG string per diagram source."""
    if not sources:
        return []
    with tempfile.TemporaryDirectory() as tmp:
        page = Path(tmp) / "m.html"
        page.write_text(HARNESS % {"js": js, "src": json.dumps(sources), "prefix": prefix}, encoding="utf-8")
        r = subprocess.run(
            [chrome, "--headless=new", "--no-sandbox", "--disable-gpu", "--allow-file-access-from-files",
             "--virtual-time-budget=60000", "--dump-dom", "file://" + str(page)],
            capture_output=True, text=True, timeout=180, cwd=tmp)
    dom = r.stdout
    if 'id="done"' not in dom:
        sys.exit("mermaid did not finish:\n" + r.stderr[-1500:])
    svgs = []
    for i in range(len(sources)):
        m = re.search(r'<section id="out-%d">(.*?)</section>' % i, dom, re.S)
        if not m or "MERMAID-ERROR" in m.group(1) or "<svg" not in m.group(1):
            msg = html.unescape(m.group(1)[:600]) if m else "missing"
            sys.exit("diagram %d of %s failed: %s\n--- source ---\n%s" % (i, prefix, msg, sources[i]))
        svgs.append(m.group(1))
    return svgs


CSS = """
:root{--bg:#fff;--surface:#f7f8fa;--border:#e5e7eb;--text:#1f2328;--muted:#57606a;--accent:#3b82d4}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--text);font:15px/1.6 -apple-system,"Segoe UI",system-ui,sans-serif}
header.site{background:var(--surface);border-bottom:1px solid var(--border);position:sticky;top:0;z-index:5}
header.site .in{max-width:1100px;margin:0 auto;padding:10px 24px;display:flex;flex-wrap:wrap;gap:6px 18px;align-items:center}
header.site b{font-size:16px;margin-right:8px}
header.site a{color:var(--muted);text-decoration:none;padding:2px 0;border-bottom:2px solid transparent}
header.site a:hover{color:var(--text)}
header.site a.cur{color:var(--text);border-bottom-color:var(--accent)}
main{max-width:1100px;margin:0 auto;padding:8px 24px 48px}
h1{font-size:30px;margin:28px 0 8px}
h2{font-size:22px;margin:36px 0 8px;padding-bottom:6px;border-bottom:1px solid var(--border)}
h3{font-size:17px;margin:28px 0 6px}
h4{font-size:15px;margin:20px 0 4px}
a{color:var(--accent)}
code{font:13px/1.4 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;background:var(--surface);border:1px solid var(--border);border-radius:4px;padding:1px 4px}
pre{background:var(--surface);border:1px solid var(--border);border-radius:6px;padding:12px 14px;overflow:auto}
pre code{background:none;border:0;padding:0;font-size:12.5px}
table{border-collapse:collapse;margin:12px 0;display:block;overflow-x:auto;max-width:100%}
th,td{border:1px solid var(--border);padding:5px 10px;text-align:left;vertical-align:top}
th{background:var(--surface)}
tr:nth-child(even) td{background:#fcfcfd}
figure.diagram{margin:16px 0;padding:12px;border:1px solid var(--border);border-radius:6px;background:#fff;overflow:auto;text-align:center}
figure.diagram svg{max-width:100%;height:auto}
blockquote{margin:12px 0;padding:2px 14px;border-left:3px solid var(--border);color:var(--muted)}
footer{max-width:1100px;margin:0 auto;padding:14px 24px 30px;border-top:1px solid var(--border);color:var(--muted);font-size:12px;text-align:center}
@media print{header.site{position:static}}
"""


def page_html(title, nav, body):
    return """<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s - Chronomap documentation</title>
<style>%s</style></head><body>
<header class="site"><div class="in"><b>Chronomap docs</b>%s</div></header>
<main>
%s
</main>
<footer>Generated from doc/*.md by doc/build.py</footer>
</body></html>
""" % (html.escape(title), CSS, nav, body)


def main():
    chrome, js = find_chrome(), find_mermaid()
    OUT.mkdir(exist_ok=True)
    for old in OUT.glob("*.html"):
        old.unlink()

    bodies, ids = {}, {}
    for idx, (md_name, title) in enumerate(PAGES):
        text = (DOC / md_name).read_text(encoding="utf-8")
        sources = []

        def stash(m):
            sources.append(m.group(1))
            return "\n\nMERMAIDSLOT%dX\n\n" % (len(sources) - 1)

        text = FENCE.sub(stash, text)
        md = markdown.Markdown(extensions=["tables", "fenced_code", "toc", "sane_lists"])
        body = md.convert(text)
        svgs = render_mermaid(sources, "d%dm" % idx, chrome, js)
        for i, svg in enumerate(svgs):
            body = body.replace("<p>MERMAIDSLOT%dX</p>" % i, '<figure class="diagram">%s</figure>' % svg)
        if "MERMAIDSLOT" in body:
            sys.exit("unreplaced diagram slot in " + md_name)
        # .md links -> .html links
        body = re.sub(r'href="([A-Za-z0-9_-]+)\.md(#[^"]*)?"',
                      lambda m: 'href="%s%s"' % (out_name(m.group(1) + ".md"), m.group(2) or ""), body)
        bodies[md_name] = body
        # ids of headings only (the svg ids must not count)
        ids[out_name(md_name)] = set(re.findall(r'<h[1-6] id="([^"]+)"', body))
        print("%-18s %3d headings, %d diagrams" % (md_name, len(ids[out_name(md_name)]), len(svgs)))

    # link check
    bad = []
    for md_name, body in bodies.items():
        me = out_name(md_name)
        body_wo_svg = re.sub(r"<svg.*?</svg>", "", body, flags=re.S)
        for href in re.findall(r'href="([^"]+)"', body_wo_svg):
            if re.match(r"[a-z]+:", href):
                continue
            path, _, frag = href.partition("#")
            target = path or me
            if target not in ids:
                bad.append("%s: %s (no such page)" % (md_name, href))
            elif frag and frag not in ids[target]:
                bad.append("%s: %s (no such anchor)" % (md_name, href))
    if bad:
        sys.exit("broken links:\n  " + "\n  ".join(bad))

    for md_name, title in PAGES:
        cur = out_name(md_name)
        nav = "".join('<a href="%s"%s>%s</a>' % (out_name(f), ' class="cur"' if out_name(f) == cur else "", t)
                      for f, t in PAGES)
        (OUT / cur).write_text(page_html(title, nav, bodies[md_name]), encoding="utf-8")
    print("wrote %d pages to %s" % (len(PAGES), OUT))


if __name__ == "__main__":
    main()
