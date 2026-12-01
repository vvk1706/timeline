// Progressive enhancement for the query panel (spec 13, R2 d): the two lists
// shrink while you type. Without this file the Find button does it on the server.
(function () {
  'use strict';
  var form = document.querySelector('form.query');
  if (!form) return;
  document.documentElement.classList.add('js');

  // same folding as model.Fold: lower case, and "ё" counts as "е"
  function fold(s) {
    return s.toLowerCase().replace(/ё/g, 'е');
  }

  function words(box) {
    return fold(box.value).split(/\s+/).filter(Boolean);
  }

  function refresh(fs) {
    var box = fs.querySelector('input[type=search]');
    var q = words(box);
    var shown = 0;
    fs.querySelectorAll('li[data-item]').forEach(function (li) {
      var name = fold(li.querySelector('.name').textContent);
      li.hidden = !q.every(function (w) { return name.indexOf(w) >= 0; });
      if (!li.hidden) shown++;
    });
    var none = fs.querySelector('.noresult');
    if (none) {
      none.hidden = shown > 0;
      none.textContent = 'No match for "' + box.value.trim() + '".';
    }
    var showing = fs.querySelector('[data-showing]');
    if (showing) showing.textContent = q.length ? '\u00b7 showing ' + shown : '';
    var n = fs.querySelectorAll('input[type=checkbox]:checked, input[type=hidden]').length;
    var sel = fs.querySelector('[data-selected]');
    if (sel) sel.textContent = n;
    var hint = fs.querySelector('[data-hint]');
    if (hint) hint.hidden = n > 0;
  }

  form.querySelectorAll('fieldset.qlist').forEach(function (fs) {
    fs.querySelector('input[type=search]').addEventListener('input', function () { refresh(fs); });
    fs.addEventListener('change', function () { refresh(fs); });
    fs.addEventListener('click', function (e) {
      var a = e.target.closest('a[data-bulk]');
      if (!a) return;
      e.preventDefault();
      var on = a.getAttribute('data-bulk') === 'all';
      fs.querySelectorAll('li[data-item]:not([hidden]) input[type=checkbox]').forEach(function (c) {
        c.checked = on;
      });
      refresh(fs);
    });
    refresh(fs);
  });

  // The page always renders full lists for the script to filter, so the search
  // text is not sent: otherwise the server would pre-cut the list after a run.
  form.addEventListener('submit', function () {
    form.querySelectorAll('fieldset.qlist input[type=search]').forEach(function (b) { b.disabled = true; });
  });
})();
