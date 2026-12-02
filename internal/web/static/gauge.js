// Time gauge: a two-thumb slider at the top of the header that mirrors the "from" / "to"
// year boxes of the query form, in both directions. Built only when the boxes
// exist (Map and Agents tabs) and scripts run; the boxes work on their own without it.
// An empty box means "no limit", which is the slider end stop.
(function () {
  'use strict';
  var from = document.getElementById('from'), to = document.getElementById('to');
  var top = document.querySelector('header.top');
  if (!from || !to || !top) return;

  // Piecewise-linear scale: slider position (0..1000) -> year. The data runs from
  // 17000 BCE to today but most of it is recent, so a linear scale would crush it.
  // step = rounding of the year read off the slider in that segment.
  var NODES = [
    { p: 0, y: -20000, step: 100 },
    { p: 120, y: -3000, step: 10 },
    { p: 280, y: 1, step: 5 },
    { p: 560, y: 1500, step: 1 },
    { p: 1000, y: 2025 }
  ];
  var END = NODES[NODES.length - 1].p;
  var TICKS = [[0, '20000 BCE'], [120, '3000 BCE'], [280, '1'], [560, '1500'], [END, '2025']];

  function toYear(pos) {
    var i = 0;
    while (i < NODES.length - 2 && pos > NODES[i + 1].p) i++;
    var a = NODES[i], b = NODES[i + 1];
    var y = a.y + (b.y - a.y) * (pos - a.p) / (b.p - a.p);
    y = Math.round(y / a.step) * a.step;
    return y === 0 ? 1 : y; // there is no year 0
  }

  function toPos(year) {
    year = Math.min(NODES[NODES.length - 1].y, Math.max(NODES[0].y, year));
    var i = 0;
    while (i < NODES.length - 2 && year > NODES[i + 1].y) i++;
    var a = NODES[i], b = NODES[i + 1];
    return Math.round(a.p + (year - a.y) * (b.p - a.p) / (b.y - a.y));
  }

  function fmt(y) { return y < 0 ? -y + ' BCE' : String(y); }

  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text) e.textContent = text;
    return e;
  }

  function slider(label) {
    var r = el('input');
    r.type = 'range';
    r.min = 0; r.max = END; r.step = 1;
    r.setAttribute('aria-label', label);
    return r;
  }

  var box = el('div', 'gauge');
  box.setAttribute('role', 'group');
  box.setAttribute('aria-label', 'Time range');
  var read = el('div', 'read');
  var rFrom = el('span'), rTo = el('span');
  read.appendChild(rFrom);
  read.appendChild(rTo);
  var rail = el('div', 'rail');
  var fill = el('i', 'fill');
  var lo = slider('Years from'), hi = slider('Years to');
  rail.appendChild(fill);
  rail.appendChild(lo);
  rail.appendChild(hi);
  var ticks = el('div', 'ticks');
  TICKS.forEach(function (t, n) {
    var s = el('span', n === 0 ? 'first' : n === TICKS.length - 1 ? 'last' : '', t[1]);
    s.style.setProperty('--p', t[0] / END * 100);
    ticks.appendChild(s);
  });
  box.appendChild(read);
  box.appendChild(rail);
  box.appendChild(ticks);
  top.appendChild(box);

  // number box -> slider position; an empty or invalid box is the end stop
  function posOf(input, dflt) {
    var n = parseInt(input.value, 10);
    return isNaN(n) ? dflt : toPos(n);
  }

  function paint() {
    var a = +lo.value, b = +hi.value;
    var l = Math.min(a, b), h = Math.max(a, b);
    fill.style.setProperty('--a', l / END * 100);
    fill.style.setProperty('--w', (h - l) / END * 100);
    rail.classList.toggle('lo-top', a > END / 2); // keep the thumb that can move on top
    rFrom.textContent = 'from ' + (from.value.trim() === '' ? 'earliest' : fmt(parseInt(from.value, 10)));
    rTo.textContent = 'to ' + (to.value.trim() === '' ? 'latest' : fmt(parseInt(to.value, 10)));
    lo.setAttribute('aria-valuetext', rFrom.textContent);
    hi.setAttribute('aria-valuetext', rTo.textContent);
  }

  function fromBoxes() {
    lo.value = posOf(from, 0);
    hi.value = posOf(to, END);
    paint();
  }

  var busy = false; // true while the slider writes the boxes, so they do not write back
  function fromSliders(which) {
    var a = +lo.value, b = +hi.value;
    if (a > b) { if (which === lo) lo.value = a = b; else hi.value = b = a; } // from <= to
    busy = true;
    from.value = a <= 0 ? '' : toYear(a);
    to.value = b >= END ? '' : toYear(b);
    // same event the user typing would raise: map.js reruns the query on it
    [from, to].forEach(function (f) { f.dispatchEvent(new Event('input', { bubbles: true })); });
    busy = false;
    paint();
  }

  lo.addEventListener('input', function () { fromSliders(lo); });
  hi.addEventListener('input', function () { fromSliders(hi); });
  // Agents tab: no in-place query there (map.js), so reload with the new years once a
  // thumb is released or a box is committed; the Show button is then redundant
  var plain = document.querySelector('form.timefilter');
  if (plain) {
    plain.classList.add('live');
    [lo, hi, from, to].forEach(function (r) { r.addEventListener('change', function () { plain.requestSubmit(); }); });
  }
  [from, to].forEach(function (f) {
    f.addEventListener('input', function () { if (!busy) fromBoxes(); });
  });
  fromBoxes();
})();
