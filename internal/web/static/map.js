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

  var drag = null, moved = false, selTimer = null;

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
      if (e.target.closest('a[data-edit]')) return; // a marker: the edit window opens, the map stays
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
    var mbox = document.querySelector('.mapbox'), nbox = doc.querySelector('.mapbox');
    var res = document.querySelector('.results'), nres = doc.querySelector('.results');
    if (!mbox || !nbox || !res || !nres) return false;

    var side = document.querySelector('.side'), sideScroll = side ? side.scrollTop : 0;
    var list = document.querySelector('.list'), listScroll = list ? list.scrollTop : 0;
    var connlist = document.querySelector('.connlist'), connScroll = connlist ? connlist.scrollTop : 0;

    mbox.innerHTML = nbox.innerHTML;
    setup(mbox);
    res.innerHTML = nres.innerHTML;

    var nlist = document.querySelector('.list');
    if (nlist) nlist.scrollTop = listScroll;
    var nconn = document.querySelector('.connlist');
    if (nconn) nconn.scrollTop = connScroll;
    if (side) side.scrollTop = sideScroll;

    // the hidden connection lines are part of the URL state: keep the form's copy in step
    if (form) {
      form.querySelectorAll('input[name=hall], input[name=hc]').forEach(function (i) { i.remove(); });
      doc.querySelectorAll('form.query input[name=hall], form.query input[name=hc]').forEach(function (i) {
        form.appendChild(document.importNode(i, true));
      });
    }

    // active-filter chips live inside the form: replace them, leave the inputs alone
    var chips = form && form.querySelector('.chips'), nchips = doc.querySelector('form.query .chips');
    if (chips && nchips) chips.innerHTML = nchips.innerHTML;
    else if (chips) chips.remove();
    else if (nchips && form) {
      var target = form.querySelector('.bottom-filters') || form.querySelector('fieldset.qlist');
      if (target) target.before(document.importNode(nchips, true));
    }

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
      // a marker was clicked: bring its row in the Cohorts list into view
      var row = document.querySelector('.list li.sel');
      if (row) row.scrollIntoView({ block: 'center' });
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
    // a row or marker that opens the edit window on a double-click: selecting it swaps the list, which
    // would break the double-click, so the selection waits a moment and the second click cancels it
    var editRow = e.target.closest && e.target.closest('[data-edit] a, a[data-edit]');
    if (editRow && e.detail > 1) { clearTimeout(selTimer); e.preventDefault(); return; }
    if (!live || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey) return;
    var a = e.target.closest && e.target.closest('.pt[href], a.ln, .list a, .connlist a, .connbar a');
    if (!a) return;
    e.preventDefault();
    clearTimeout(selTimer);
    if (editRow) { selTimer = setTimeout(function () { go(a.getAttribute('href'), { focus: a.classList.contains('pt') }); }, 300); return; }
    go(a.getAttribute('href'), { focus: a.classList.contains('pt') });
  }, true);

  // a double-click on a row that opens the edit window ticks and unticks its checkbox: no query to run
  document.addEventListener('dblclick', function (e) {
    if (e.target.closest && e.target.closest('[data-edit]')) clearTimeout(timer);
  });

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
    document.addEventListener('input', function (e) {
      if (e.target.matches('#from, #to, #q')) later();
    });
    form.addEventListener('click', function (e) {
      if (e.target.closest('a[data-bulk]')) later();
    });
    window.addEventListener('popstate', function () { location.reload(); });
  }
})();

// The edit window (v0.7). Double-clicking a line of a list that carries
// data-edit opens a window with the whole row: Save, Cancel and Delete. The
// server renders the form (/map/edit) and does every check; this script only
// fetches it, posts it and reloads the page when something changed. The lines
// carry data-edit only while the Command Centre has editing switched on.
(function () {
  'use strict';
  var win = document.getElementById('editwin');
  if (!win || typeof win.showModal !== 'function') return;

  // After saving a cohort the page comes back with that cohort selected and the
  // Cohorts list scrolled to it, so the focus stays on the row that was edited.
  var edited = null;
  try { edited = sessionStorage.getItem('editedCohort'); sessionStorage.removeItem('editedCohort'); } catch (e) { /* storage off */ }
  if (edited) {
    var row = document.querySelector('.list li[data-key="' + edited + '"]');
    if (row) row.scrollIntoView({ block: 'center' });
  }

  function saved(form) {
    if (!/\/cohort\/save$/.test(form.getAttribute('action'))) { location.reload(); return; }
    var id = form.querySelector('input[name=id]').value, u = new URL(location.href);
    u.searchParams.set('sel', id);
    u.searchParams.delete('csel');
    try { sessionStorage.setItem('editedCohort', id); } catch (e) { /* storage off */ }
    location.replace(u.toString());
  }

  function show(html) {
    win.innerHTML = html;
    if (!win.open) win.showModal();
  }

  function fail(form, text) {
    var box = form.querySelector('.poperr');
    if (!box) return;
    box.textContent = text;
    box.hidden = false;
  }

  function post(url, form) {
    return fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
      body: new URLSearchParams(new FormData(form))
    });
  }

  function open(li) {
    var q = new URLSearchParams({ kind: li.getAttribute('data-edit'), id: li.getAttribute('data-key') });
    if (li.hasAttribute('data-sel')) q.set('sel', li.getAttribute('data-sel'));
    fetch('/map/edit?' + q.toString(), { headers: { 'X-Requested-With': 'fetch' } })
      .then(function (r) { return r.ok ? r.text() : r.text().then(function (t) { throw new Error(t || r.status); }); })
      .then(show)
      .catch(function (err) { window.alert('Cannot edit: ' + err.message); });
  }

  document.addEventListener('dblclick', function (e) {
    var li = e.target.closest && e.target.closest('[data-edit]');
    if (!li || e.target.closest('#editwin')) return;
    e.preventDefault();
    open(li);
  });

  win.addEventListener('submit', function (e) {
    e.preventDefault();
    var form = e.target;
    post(form.getAttribute('action'), form).then(function (r) {
      if (r.status === 204) { win.close(); saved(form); return; }
      if (r.status === 422) return r.text().then(show); // refused: the window again, with the reason
      return r.text().then(function (t) { fail(form, t); });
    }).catch(function () { fail(form, 'The server did not answer.'); });
  });

  win.addEventListener('click', function (e) {
    var b = e.target.closest && e.target.closest('[data-act]');
    if (!b) return;
    var form = b.closest('form');
    if (b.getAttribute('data-act') === 'cancel') { win.close(); return; }
    if (!window.confirm(form.getAttribute('data-confirm') || 'Delete this row?')) return;
    post(form.getAttribute('action').replace(/\/save$/, '/delete'), form).then(function (r) {
      if (r.status === 204) { win.close(); location.reload(); return; }
      return r.text().then(function (t) { fail(form, t); });
    }).catch(function () { fail(form, 'The server did not answer.'); });
  });
})();

// Snapshots (v0.7). Snapshot opens a window to name and save the filters that are
// applied now; Load Snapshot opens the list of saved snapshots. The server renders both
// (/map/snapshot/save, /map/snapshot/load) and does every check. The filters are read from
// the query form when the button is pressed, so they are the ones on the screen, not the
// ones the page was loaded with. Without this script the two buttons are plain links.
(function () {
  'use strict';
  var win = document.getElementById('snapwin');
  var form = document.querySelector('form.query');
  if (!win || typeof win.showModal !== 'function') return;

  function filters() {
    var p = new URLSearchParams(form ? new FormData(form) : location.search);
    ['cs', 'es', 'ls'].forEach(function (k) { p.delete(k); }); // list searches are not filters
    return p.toString();
  }

  function show(html) {
    win.innerHTML = html;
    if (!win.open) win.showModal();
    var name = win.querySelector('input[name=name]');
    if (name) { name.focus(); name.select(); }
  }

  function open(kind) {
    fetch('/map/snapshot/' + kind + '?' + filters(), { headers: { 'X-Requested-With': 'fetch' } })
      .then(function (r) { return r.ok ? r.text() : r.text().then(function (t) { throw new Error(t || r.status); }); })
      .then(show)
      .catch(function (err) { window.alert('Snapshot: ' + err.message); });
  }

  document.addEventListener('click', function (e) {
    var a = e.target.closest && e.target.closest('a[data-snap]');
    if (!a || a.closest('#snapwin') || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    open(a.getAttribute('data-snap'));
  });

  win.addEventListener('click', function (e) {
    var c = e.target.closest && e.target.closest('[data-act=cancel]');
    if (!c) return;
    e.preventDefault();
    win.close();
  });

  win.addEventListener('submit', function (e) {
    e.preventDefault();
    var f = e.target;
    fetch(f.getAttribute('action'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded', 'X-Requested-With': 'fetch' },
      body: new URLSearchParams(new FormData(f))
    }).then(function (r) {
      if (r.status === 204) {
        win.close();
        var note = document.getElementById('snapnote');
        if (note) note.textContent = 'Snapshot saved.';
        return;
      }
      if (r.status === 422) return r.text().then(show); // refused: the window again, with the reason
      return r.text().then(function (t) {
        var box = f.querySelector('.poperr');
        if (box) { box.textContent = t; box.hidden = false; }
      });
    }).catch(function () {
      var box = f.querySelector('.poperr');
      if (box) { box.textContent = 'The server did not answer.'; box.hidden = false; }
    });
  });
})();
