/* FiscalUI Select — ONLY open list of a <select>, for every one on the page, also those added later.
 * The <select> stays the control: its value, options, label and change event work as always; this only
 * replaces the list the browser would open. Same behaviour as the restaurant's NativeSelect.
 * Load it before any other key listener: an open list keeps its keys from page shortcuts and dialogs. */
(function () {
  'use strict';

  var GAP = 6, MARGIN = 8, MIN_WIDTH = 168, MAX_HEIGHT = 288;
  var CHECK = '<svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8.5l3 3 6-7" ' +
    'stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"/></svg>';

  var cur = null; // the open list: { select, panel, list, rows: [{ option, el }], active, typed, typedAt }

  function isDisabled(option) {
    return option.disabled || (option.parentNode.tagName === 'OPTGROUP' && option.parentNode.disabled);
  }

  function open(select) {
    close();
    var panel = document.createElement('div');
    panel.className = 'fiscal-select__panel';
    var list = document.createElement('div');
    list.className = 'fiscal-select__list';
    list.id = 'fiscalSelectList';
    list.setAttribute('role', 'listbox');
    var name = select.getAttribute('aria-label') || (select.labels && select.labels[0] && select.labels[0].textContent.trim());
    if (name) list.setAttribute('aria-label', name);
    panel.appendChild(list);
    cur = { select: select, panel: panel, list: list, rows: [], active: -1, typed: '', typedAt: 0 };
    Array.prototype.forEach.call(select.options, function (option) {
      if (option.hidden) return;
      var el = document.createElement('div');
      el.className = 'fiscal-select__option';
      el.id = 'fiscalSelectOption' + cur.rows.length;
      el.setAttribute('role', 'option');
      el.setAttribute('aria-selected', String(option.selected));
      if (isDisabled(option)) el.setAttribute('aria-disabled', 'true');
      var text = document.createElement('span');
      text.textContent = option.label;
      el.appendChild(text);
      if (option.selected) el.insertAdjacentHTML('beforeend', CHECK);
      list.appendChild(el);
      cur.rows.push({ option: option, el: el });
    });
    document.body.appendChild(panel);
    select.classList.add('fiscal-select--open');
    select.setAttribute('aria-expanded', 'true');
    select.setAttribute('aria-controls', list.id);
    place();
    var at = cur.rows.findIndex(function (r) { return r.option.selected && !isDisabled(r.option); });
    if (at < 0) move(1); else setActive(at);
  }

  function close() {
    if (!cur) return;
    var select = cur.select;
    cur.panel.remove();
    cur = null;
    select.classList.remove('fiscal-select--open');
    ['aria-expanded', 'aria-controls', 'aria-activedescendant'].forEach(function (a) { select.removeAttribute(a); });
  }

  /** Under the control, or above it where there is more room. */
  function place() {
    var r = cur.select.getBoundingClientRect();
    if (!r.width || r.bottom < 0 || r.top > window.innerHeight) { close(); return; }
    var below = window.innerHeight - r.bottom - MARGIN - GAP;
    var above = r.top - MARGIN - GAP;
    var up = below < 210 && above > below;
    var style = cur.panel.style;
    style.minWidth = Math.min(Math.max(r.width, MIN_WIDTH), window.innerWidth - MARGIN * 2) + 'px';
    var frame = cur.panel.offsetHeight - cur.list.offsetHeight;
    cur.list.style.maxHeight = Math.max(120, Math.min(MAX_HEIGHT, (up ? above : below) - frame)) + 'px';
    style.top = up ? 'auto' : r.bottom + GAP + 'px';
    style.bottom = up ? window.innerHeight - r.top + GAP + 'px' : 'auto';
    style.left = Math.max(MARGIN, Math.min(r.left, window.innerWidth - cur.panel.offsetWidth - MARGIN)) + 'px';
  }

  function setActive(i, byPointer) {
    if (cur.rows[cur.active]) cur.rows[cur.active].el.classList.remove('is-active');
    cur.active = i;
    var el = cur.rows[i].el;
    el.classList.add('is-active');
    cur.select.setAttribute('aria-activedescendant', el.id);
    if (!byPointer) el.scrollIntoView({ block: 'nearest' });
  }

  /** The next choice from where it is now, past the ones that cannot be picked; stops at the ends. */
  function move(step, from) {
    for (var i = (from === undefined ? cur.active : from) + step; i >= 0 && i < cur.rows.length; i += step) {
      if (!isDisabled(cur.rows[i].option)) { setActive(i); return; }
    }
  }

  function typeAhead(key) {
    var now = Date.now();
    cur.typed = (now - cur.typedAt < 700 ? cur.typed : '') + key.toLowerCase();
    cur.typedAt = now;
    var i = cur.rows.findIndex(function (r) {
      return !isDisabled(r.option) && r.option.label.trim().toLowerCase().indexOf(cur.typed) === 0;
    });
    if (i >= 0) setActive(i);
  }

  function pick(i) {
    var select = cur.select, row = cur.rows[i];
    if (row && isDisabled(row.option)) return;
    close();
    // The page may have locked the control or drawn its choices again while the list was open.
    if (!row || select.disabled || row.option.closest('select') !== select || row.option.selected) return;
    row.option.selected = true;
    select.dispatchEvent(new Event('input', { bubbles: true }));
    select.dispatchEvent(new Event('change', { bubbles: true }));
  }

  function selectOf(target) {
    var s = target && target.closest && target.closest('select');
    return s && !s.multiple && s.size <= 1 ? s : null;
  }
  function inPanel(target) { return !!cur && cur.panel.contains(target); }
  function rowAt(target) { return cur.rows.findIndex(function (r) { return r.el.contains(target); }); }

  // Window capture runs before every listener of the page: a press in the list is not one outside a popup.
  window.addEventListener('mousedown', function (e) {
    if (inPanel(e.target)) { e.preventDefault(); e.stopImmediatePropagation(); return; }
    var select = selectOf(e.target);
    var wasOpen = !!cur && cur.select === select;
    close();
    if (!select || e.button !== 0) return;
    e.preventDefault(); // the browser's own list
    if (select.disabled) return;
    select.focus();
    if (!wasOpen) open(select);
  }, true);
  window.addEventListener('click', function (e) {
    if (!inPanel(e.target)) return;
    e.preventDefault();
    e.stopImmediatePropagation();
    var i = rowAt(e.target);
    if (i >= 0) pick(i);
  }, true);
  window.addEventListener('mousemove', function (e) {
    if (!inPanel(e.target)) return;
    var i = rowAt(e.target);
    if (i >= 0 && i !== cur.active && !isDisabled(cur.rows[i].option)) setActive(i, true);
  }, true);

  window.addEventListener('keydown', function (e) {
    var select = selectOf(e.target);
    if (!cur) {
      if (!select || select.disabled || e.ctrlKey || e.metaKey) return;
      if (e.key !== ' ' && e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
      e.preventDefault();
      e.stopImmediatePropagation();
      open(select);
      return;
    }
    if (e.key === 'Tab') { close(); return; }
    e.preventDefault();
    e.stopImmediatePropagation();
    if (e.key === 'Escape') close();
    else if (e.key === 'Enter' || (e.key === ' ' && !cur.typed)) pick(cur.active);
    else if (e.key === 'ArrowDown') move(1);
    else if (e.key === 'ArrowUp') move(-1);
    else if (e.key === 'Home') move(1, -1);
    else if (e.key === 'End') move(-1, cur.rows.length);
    else if (e.key.length === 1 && !e.ctrlKey && !e.metaKey) typeAhead(e.key);
  }, true);

  window.addEventListener('focusin', function (e) { if (cur && e.target !== cur.select) close(); }, true);
  window.addEventListener('blur', function (e) { if (e.target === window) close(); });
  window.addEventListener('resize', function () { if (cur) place(); });
  window.addEventListener('scroll', function (e) { if (cur && !inPanel(e.target)) place(); }, true);
})();
