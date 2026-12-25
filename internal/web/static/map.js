// Progressive enhancement for the map page. Without this file every link and
// the Show me button still work as plain page loads.
//  - wheel / buttons / double-click zoom, drag to pan (view survives updates)
//  - the query form, marker clicks and result rows update the page in place
//  - hovering a marker lights its row, and the other way round
//  - choosing a row zooms to its marker
(function () {
  'use strict';
  var MAX = 12, W = 1000, H = 487, ZOOM_TO = 4;
  var v = { k: 1, tx: 0, ty: 0 };   // current view, kept across in-place updates
  var cur = null;                   // { box, svg, view, pts } of the live map
  var form = document.querySelector('form.query');
  var live = !!(form && document.querySelector('.results'));

  function clamp() {
    v.k = Math.min(MAX, Math.max(1, v.k));
    v.tx = Math.min(0, Math.max(W - W * v.k, v.tx));
    v.ty = Math.min(0, Math.max(H - H * v.k, v.ty));
  }

  function apply() {
    if (!cur) return;
    clamp();
    cur.view.setAttribute('transform', 'translate(' + v.tx + ' ' + v.ty + ') scale(' + v.k + ')');
    // markers keep their screen size, so they separate as you zoom in
    cur.pts.forEach(function (p) {
      p.setAttribute('transform', 'translate(' + p.getAttribute('data-x') + ' ' + p.getAttribute('data-y') + ') scale(' + 1 / v.k + ')');
    });
    cur.box.classList.toggle('zoomed', v.k > 1);
  }

  function local(cx, cy) { // client px -> svg user units
    var m = cur.svg.getScreenCTM().inverse();
    return { x: m.a * cx + m.c * cy + m.e, y: m.b * cx + m.d * cy + m.f };
  }

  function zoomAt(f, p) { // keep the point p (user units) under the cursor
    var nk = Math.min(MAX, Math.max(1, v.k * f));
    v.tx = p.x - (p.x - v.tx) * nk / v.k;
    v.ty = p.y - (p.y - v.ty) * nk / v.k;
    v.k = nk;
    apply();
  }

  function focusOn(pt) { // zoom in and centre a marker
    v.k = Math.max(v.k, ZOOM_TO);
    v.tx = W / 2 - pt.getAttribute('data-x') * v.k;
    v.ty = H / 2 - pt.getAttribute('data-y') * v.k;
    apply();
  }

  var drag = null, moved = false;

  function setup(box) {
    var svg = box.querySelector('svg.map');
    var view = svg && svg.querySelector('g.view');
    if (!view) { cur = null; return; }
    cur = { box: box, svg: svg, view: view, pts: svg.querySelectorAll('.pt') };

    svg.addEventListener('wheel', function (e) {
      e.preventDefault();
      zoomAt(Math.exp(-e.deltaY * (e.deltaMode ? 0.05 : 0.0015)), local(e.clientX, e.clientY));
    }, { passive: false });
    svg.addEventListener('dblclick', function (e) {
      e.preventDefault();
      zoomAt(e.shiftKey ? 0.5 : 2, local(e.clientX, e.clientY));
    });
    svg.addEventListener('pointerdown', function (e) {
      if (e.button !== 0 || v.k === 1) return;
      drag = { x: e.clientX, y: e.clientY, tx: v.tx, ty: v.ty };
      moved = false;
    });

    var bar = document.createElement('div');
    bar.className = 'zoomctl';
    [['+', 'Zoom in', 1.6], ['\u2212', 'Zoom out', 1 / 1.6], ['\u2302', 'Reset zoom', 0]].forEach(function (d) {
      var btn = document.createElement('button');
      btn.type = 'button';
      btn.textContent = d[0];
      btn.title = d[1];
      btn.setAttribute('aria-label', d[1]);
      btn.addEventListener('click', function () {
        if (d[2]) zoomAt(d[2], { x: W / 2, y: H / 2 });
        else { v.k = 1; v.tx = v.ty = 0; apply(); }
      });
      bar.appendChild(btn);
    });
    box.appendChild(bar);
    apply();
  }

  // ---- in-place updates ----------------------------------------------------

  var pending = null; // AbortController of the request in flight

  function swap(doc, focus) {
    var col = document.querySelector('.mapcol'), ncol = doc.querySelector('.mapcol');
    var res = document.querySelector('.results'), nres = doc.querySelector('.results');
    if (!col || !ncol || !res || !nres) return false;

    var legend = col.querySelector('.legend');
    var open = legend && legend.open;
    col.innerHTML = ncol.innerHTML;
    if (open && col.querySelector('.legend')) col.querySelector('.legend').open = true;
    setup(col.querySelector('.mapbox'));
    res.innerHTML = nres.innerHTML;

    // active-filter chips live inside the form: replace them, leave the inputs alone
    var chips = form.querySelector('.chips'), nchips = doc.querySelector('form.query .chips');
    if (chips && nchips) chips.innerHTML = nchips.innerHTML;
    else if (chips) chips.remove();
    else if (nchips) form.querySelector('fieldset.qlist').before(document.importNode(nchips, true));

    // facet counts follow the query; the lists and what is ticked stay as typed
    var counts = {};
    doc.querySelectorAll('form.query li[data-item]').forEach(function (li) {
      var i = li.querySelector('input');
      counts[i.name + '\0' + i.value] = li.querySelector('.count').textContent;
    });
    form.querySelectorAll('li[data-item]').forEach(function (li) {
      var i = li.querySelector('input'), c = counts[i.name + '\0' + i.value];
      if (c !== undefined) li.querySelector('.count').textContent = c;
    });

    if (focus) {
      var ring = cur && cur.svg.querySelector('.ring');
      if (ring) focusOn(ring.parentNode);
    }
    return true;
  }

  function go(url, opts) {
    opts = opts || {};
    if (pending) pending.abort();
    var ctl = pending = new AbortController();
    if (cur) cur.box.classList.add('busy');
    fetch(url, { signal: ctl.signal, headers: { 'X-Requested-With': 'fetch' } })
      .then(function (r) { if (!r.ok) throw new Error(r.status); return r.text(); })
      .then(function (html) {
        var doc = new DOMParser().parseFromString(html, 'text/html');
        if (!swap(doc, opts.focus)) throw new Error('unexpected page');
        if (opts.push !== false) history.pushState(null, '', url);
        if (cur) cur.box.classList.remove('busy');
      })
      .catch(function (err) {
        if (err.name === 'AbortError') return;
        location.href = url; // anything odd: fall back to a normal page load
      });
  }

  function queryURL() {
    var p = new URLSearchParams(new FormData(form)); // disabled boxes are left out
    return new URL(form.getAttribute('action') || '/map', location.href).pathname + '?' + p.toString();
  }

  var timer = null;
  function later() { clearTimeout(timer); timer = setTimeout(function () { form.requestSubmit(); }, 250); }

  // ---- hover link between markers and rows ---------------------------------

  function light(href, on) {
    document.querySelectorAll('.pt[href], .list a').forEach(function (a) {
      if (a.getAttribute('href') !== href) return;
      (a.classList.contains('pt') ? a : a.parentNode).classList.toggle('hl', on);
    });
  }

  function hover(e, on) {
    var a = e.target.closest && e.target.closest('.pt[href], .list a');
    if (a) light(a.getAttribute('href'), on);
  }

  // ---- wiring ---------------------------------------------------------------

  var box = document.querySelector('.mapbox');
  if (box) setup(box);

  window.addEventListener('pointermove', function (e) {
    if (!drag || !cur) return;
    var a = local(drag.x, drag.y), b = local(e.clientX, e.clientY);
    if (Math.abs(e.clientX - drag.x) + Math.abs(e.clientY - drag.y) > 4) moved = true;
    if (!moved) return;
    v.tx = drag.tx + (b.x - a.x);
    v.ty = drag.ty + (b.y - a.y);
    apply();
  });
  window.addEventListener('pointerup', function () { drag = null; });

  document.addEventListener('click', function (e) {
    if (moved) { // a drag that ends on a marker must not follow its link
      moved = false;
      if (e.target.closest && e.target.closest('svg.map')) { e.preventDefault(); e.stopPropagation(); return; }
    }
    // the Edit tab keeps its form outside .mapcol: a click there is a normal page load that opens the row
    if (!live || document.querySelector('.editor') || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey) return;
    var a = e.target.closest && e.target.closest('.pt[href], .list a');
    if (!a) return;
    e.preventDefault();
    go(a.getAttribute('href'), { focus: !a.classList.contains('pt') });
  }, true);

  document.addEventListener('mouseover', function (e) { hover(e, true); });
  document.addEventListener('mouseout', function (e) { hover(e, false); });

  if (live) {
    form.addEventListener('submit', function (e) {
      e.preventDefault();
      var url = queryURL();
      // app.js disables the list search boxes on submit; they stay usable here
      form.querySelectorAll('fieldset.qlist input[type=search]').forEach(function (b) { b.disabled = false; });
      go(url);
    });
    form.addEventListener('change', function (e) {
      // the list search boxes only filter the lists (app.js); they never run a query
      if (e.target.type === 'search' && e.target.closest('.qlist')) return;
      later();
    });
    form.addEventListener('input', function (e) {
      if (e.target.matches('#from, #to, #q')) later();
    });
    form.addEventListener('click', function (e) {
      if (e.target.closest('a[data-bulk]')) later();
    });
    window.addEventListener('popstate', function () { location.reload(); });
  }
})();
