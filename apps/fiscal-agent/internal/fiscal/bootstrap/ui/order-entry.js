/** Order page input: scan box, product candidates, missed codes, shortcuts and the kept draft.
 *  The page owns the order; this file only decides what a key or a scan means. */
(function (global) {
  'use strict';

  var BARCODE = /^(\d{8}|\d{12,14})$/;
  var PAGE_SIZE = 20;
  var SEARCH_DELAY_MS = 200;

  /** Quantity text → number, or NaN. Accepts 1,5 and 1.5; eight digits can only be a scan. */
  function parseQuantity(text) {
    var s = String(text == null ? '' : text).trim().replace(',', '.');
    var n = /^\d{1,7}(\.\d{1,4})?$/.test(s) ? Number(s) : NaN;
    return n > 0 ? n : NaN;
  }

  /** "3*CODE" → { qty: 3, code: 'CODE' }; anything else is one of that code. qty is NaN when wrong. */
  function parseOrderEntry(text) {
    var s = String(text == null ? '' : text).trim();
    var m = /^([\d.,]+)\s*\*\s*(.+)$/.exec(s);
    return m ? { qty: parseQuantity(m[1]), code: m[2] } : { qty: 1, code: s };
  }

  /** A barcode scanned into a field that is not the scan box → { code, kept }, kept being the field's
   *  own text; null when there is no scan in it. The scan either replaced the text, or follows what the
   *  field held on focus, or follows a word typed just before ("Maria5601234567892"). */
  function misplacedScan(value, before) {
    var v = String(value || '').trim();
    var old = String(before || '');
    if (BARCODE.test(v)) return { code: v, kept: old };
    if (old && v.indexOf(old) === 0 && BARCODE.test(v.slice(old.length))) return { code: v.slice(old.length), kept: old };
    var m = /^(.*[^\d\s,*-])(\d{8}|\d{12,14})$/.exec(v);
    return m ? { code: m[2], kept: m[1] } : null;
  }

  /** Short low tone: a cashier looks at the goods, not at the screen. */
  function errorBeep() {
    try {
      var Ctx = global.AudioContext || global.webkitAudioContext;
      var ctx = errorBeep.ctx || (errorBeep.ctx = new Ctx());
      if (ctx.state === 'suspended') ctx.resume();
      var osc = ctx.createOscillator();
      var gain = ctx.createGain();
      osc.type = 'square';
      osc.frequency.value = 220;
      gain.gain.value = 0.15;
      osc.connect(gain);
      gain.connect(ctx.destination);
      osc.start();
      osc.stop(ctx.currentTime + 0.35);
    } catch (_) { /* no audio device */ }
  }

  /** The unfinished order of one operator, kept over page changes and reloads. */
  function createOrderDraftStore(key) {
    return {
      save: function (operatorId, data) {
        try { sessionStorage.setItem(key, JSON.stringify({ operatorId: operatorId, data: data })); } catch (_) { /* */ }
      },
      load: function (operatorId) {
        try {
          var d = JSON.parse(sessionStorage.getItem(key));
          return d && d.operatorId === operatorId ? d.data : null;
        } catch (_) { return null; }
      }
    };
  }

  /**
   * o.root, o.input, o.list, o.missBox   elements (page, scan box, candidates, missed codes)
   * o.t(key), o.fmt(key, vars), o.esc(s), o.productHtml(p)
   * o.scannerEnabled() false: nothing typed is ever taken for a scan
   * o.isActive()      page shown and no dialog open
   * o.isCovered()     page shown under a dialog
   * o.lookup(code)    → product, or null when no product has this exact code
   * o.search(q, page, size) → { products, total }
   * o.add(product, qty), o.createProduct(miss)
   * o.moveLine(step, inQuantity), o.deleteLine()
   * o.captureForm(), o.restoreForm(snapshot)
   * o.commitField(el) → false keeps the focus in the field (Enter)
   * o.shortcuts       { F2: fn, … }
   * o.onChange(), o.onError(err)
   */
  function createOrderEntry(o) {
    var input = o.input, list = o.list, missBox = o.missBox;
    var queue = Promise.resolve();
    var locked = false;
    var held = { codes: [], text: '' }; // typed while locked
    var misses = [];
    var underway = []; // scans not answered yet: kept with the misses, so a lost session shows them
    var found = { items: [], total: 0, page: 0, q: '', text: '', active: -1 };
    var searchSeq = 0;
    var searchTimer = null;
    var fieldBefore = { el: null, value: '', form: null };
    var selectOnClick = false;

    function isBarcode(text) { return o.scannerEnabled() && BARCODE.test(text); }

    /** Scans run one after the other: none is lost and none overtakes another. */
    function enqueue(job) {
      queue = queue.then(job).catch(o.onError);
      return queue;
    }

    function focus() {
      input.focus();
    }

    // ---- candidates ----
    function closeList() {
      searchSeq++;
      clearTimeout(searchTimer);
      found = { items: [], total: 0, page: 0, q: '', text: '', active: -1 };
      list.innerHTML = '';
      list.classList.add('hidden');
      input.setAttribute('aria-expanded', 'false');
      input.removeAttribute('aria-activedescendant');
    }
    function isListOpen() { return !list.classList.contains('hidden'); }

    function renderList() {
      list.innerHTML = found.items.map(function (p, i) {
        return '<button type="button" role="option" tabindex="-1" id="orderOption' + i + '" data-option="' + i + '"' +
          ' aria-selected="' + (i === found.active) + '">' + o.productHtml(p) + '</button>';
      }).join('') + (found.items.length < found.total
        ? '<button type="button" class="secondary" tabindex="-1" data-more>' + o.esc(o.fmt('order.list_more', { n: found.total - found.items.length })) + '</button>'
        : '');
      list.classList.remove('hidden');
      input.setAttribute('aria-expanded', 'true');
    }

    function setActive(i) {
      if (!found.items.length) return;
      found.active = Math.max(0, Math.min(found.items.length - 1, i));
      Array.prototype.forEach.call(list.querySelectorAll('[data-option]'), function (el, n) {
        el.setAttribute('aria-selected', String(n === found.active));
        if (n === found.active) el.scrollIntoView({ block: 'nearest' });
      });
      input.setAttribute('aria-activedescendant', 'orderOption' + found.active);
    }

    /** Resolves to the number of products, or -1 when a newer search or a scan took over. */
    async function showMatches(q, page) {
      var seq = ++searchSeq;
      var res = await o.search(q, page, PAGE_SIZE);
      if (seq !== searchSeq) return -1;
      var items = page > 1 ? found.items.concat(res.products) : res.products;
      if (!items.length) { closeList(); return 0; }
      found = { items: items, total: res.total, page: page, q: q, text: input.value, active: page > 1 ? found.active : -1 };
      renderList();
      if (page === 1) list.scrollTop = 0;
      else setActive(found.active);
      return items.length;
    }

    function pick(i) {
      var p = found.items[i];
      var qty = parseOrderEntry(input.value).qty;
      if (!p) return;
      input.value = '';
      closeList();
      enqueue(function () { o.add(p, qty || 1); });
      focus();
    }

    /** The whole catalogue, for a mouse or touch screen. */
    function browse() {
      focus();
      if (isListOpen()) { closeList(); return; }
      input.value = '';
      showMatches('', 1).then(function (n) { if (!n) o.onError({ error: 'product_not_found' }); }, o.onError);
    }

    // ---- codes that added nothing: shown until the cashier deals with them ----
    function renderMisses() {
      missBox.innerHTML = misses.map(function (m, i) {
        return '<div class="order-miss"><span>' + o.esc(o.fmt('order.miss', { code: m.code, qty: m.qty })) + '</span>' +
          '<button type="button" class="secondary btn-sm" data-miss-create="' + i + '">' + o.esc(o.t('products.new')) + '</button>' +
          '<button type="button" class="secondary btn-sm" data-miss-drop="' + i + '">' + o.esc(o.t('order.miss_drop')) + '</button></div>';
      }).join('');
    }
    function addMiss(entry) {
      var same = misses.find(function (m) { return m.code === entry.code; });
      if (same) same.qty += entry.qty;
      else misses.push({ code: entry.code, qty: entry.qty });
      errorBeep();
      renderMisses();
      o.onChange();
    }
    function dropMiss(miss) {
      misses = misses.filter(function (m) { return m !== miss; });
      renderMisses();
      o.onChange();
    }

    // ---- scan box ----
    /** ONLY way a scanned or typed code becomes an order line. */
    function submit(text) {
      closeList();
      var entry = parseOrderEntry(text);
      if (!entry.code) return;
      if (!(entry.qty > 0)) {
        errorBeep();
        input.value = text;
        input.select();
        o.onError({ error: 'bad_quantity' });
        return;
      }
      underway.push(entry);
      o.onChange();
      enqueue(async function () {
        var product;
        try {
          product = await o.lookup(entry.code);
          if (!product && !isBarcode(entry.code)) {
            var n = await showMatches(entry.code, 1);
            // The next scan may already be in the box: then this text can only be reported as missed.
            if (n > 0 && !input.value) {
              input.value = text;
              found.text = text;
              input.select();
              setActive(0);
              return;
            }
            closeList();
          }
        } catch (er) {
          addMiss(entry);
          throw er;
        } finally {
          underway = underway.filter(function (u) { return u !== entry; });
        }
        if (product) o.add(product, entry.qty);
        else addMiss(entry);
      });
    }

    input.addEventListener('input', function () {
      clearTimeout(searchTimer);
      searchSeq++;
      var text = input.value.trim();
      var code = parseOrderEntry(text).code;
      if (!text || (o.scannerEnabled() && /^\d{6,}$/.test(code))) { closeList(); return; } // a number this long is a scan arriving
      searchTimer = setTimeout(function () { showMatches(code, 1).catch(o.onError); }, SEARCH_DELAY_MS);
    });
    // The list must not take the focus: the next scan belongs in the box.
    list.addEventListener('mousedown', function (e) { e.preventDefault(); });
    list.addEventListener('click', function (e) {
      var option = e.target.closest('[data-option]');
      if (option) pick(Number(option.dataset.option));
      else if (e.target.closest('[data-more]')) showMatches(found.q, found.page + 1).catch(o.onError);
    });
    missBox.addEventListener('click', function (e) {
      var create = e.target.closest('[data-miss-create]');
      var drop = e.target.closest('[data-miss-drop]');
      if (create) o.createProduct(misses[Number(create.dataset.missCreate)]);
      if (drop) { dropMiss(misses[Number(drop.dataset.missDrop)]); focus(); }
    });

    // ---- keyboard ----
    function isTextField(el) {
      return el.tagName === 'TEXTAREA' || (el.tagName === 'INPUT' && el.type !== 'checkbox' && el.type !== 'radio');
    }

    o.root.addEventListener('focusin', function (e) {
      if (!isTextField(e.target) || e.target === input) return;
      fieldBefore = { el: e.target, value: e.target.value, form: o.captureForm() };
      selectOnClick = true;
    });
    // A click replaces the number, as a shortcut does; a second click places the caret.
    o.root.addEventListener('click', function (e) {
      if (selectOnClick && e.target === fieldBefore.el && e.target.hasAttribute('data-select-on-focus')) e.target.select();
      selectOnClick = false;
    });

    function setField(el, value) {
      el.value = value;
      el.dispatchEvent(new Event('input', { bubbles: true }));
    }

    function onEnter(e, el) {
      if (el === input) {
        e.preventDefault();
        if (e.repeat) return;
        if (isListOpen() && found.active >= 0 && found.text === input.value) { pick(found.active); return; }
        var text = input.value.trim();
        input.value = '';
        submit(text);
        return;
      }
      if (el.hasAttribute('data-no-enter')) { e.preventDefault(); return; }
      if (el.tagName === 'SELECT') {
        e.preventDefault();
        if (o.commitField(el)) focus();
        return;
      }
      if (!isTextField(el)) return;
      e.preventDefault();
      var scan = o.scannerEnabled() && fieldBefore.el === el ? misplacedScan(el.value, fieldBefore.value) : null;
      if (scan) {
        setField(el, fieldBefore.value);
        o.restoreForm(fieldBefore.form); // the digits may also have changed the type or the buyer
        if (scan.kept !== fieldBefore.value) setField(el, scan.kept);
        focus();
        submit(scan.code);
        return;
      }
      if (o.commitField(el)) focus();
    }

    /** A scan into a dialog is lost, and its Enter would press the button in focus: stop it and say so. */
    var strayScan = '';
    function onKeyUnderDialog(e) {
      var behind = o.root.contains(e.target);
      if (behind && (e.key.length === 1 || e.key === 'Enter' || o.shortcuts[e.key])) e.preventDefault();
      if (!behind && isTextField(e.target)) { strayScan = ''; return; }
      if (e.key.length === 1) { strayScan += e.key; return; }
      if (e.key === 'Enter' && isBarcode(strayScan)) {
        e.preventDefault();
        errorBeep();
        o.onError({ error: 'order_dialog_open' });
      }
      strayScan = '';
    }

    document.addEventListener('keydown', function (e) {
      var el = e.target;
      if (e.key && o.isCovered()) { onKeyUnderDialog(e); return; }
      if (!e.key || !o.isActive() || e.isComposing || e.keyCode === 229) return;
      // Popups (date, time) live outside the page and keep their own keys.
      if (el !== document.body && !o.root.contains(el) && !el.closest('.sidebar')) return;
      var plain = !e.ctrlKey && !e.metaKey && !e.altKey;
      var printable = plain && e.key.length === 1;
      if (locked) {
        if (!printable && e.key !== 'Enter' && !(plain && o.shortcuts[e.key])) return;
        e.preventDefault();
        if (printable) held.text += e.key;
        else if (e.key === 'Enter' && held.text) held = { codes: held.codes.concat(held.text), text: '' };
        return;
      }
      if (plain && !e.shiftKey && o.shortcuts[e.key]) {
        e.preventDefault();
        if (!e.repeat) o.shortcuts[e.key]();
        return;
      }
      if (e.key === 'Escape') {
        if (isListOpen()) closeList();
        else if (el === input) input.value = '';
        focus();
        return;
      }
      if (e.key === 'Enter') { if (plain) onEnter(e, el); return; }
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        var step = e.key === 'ArrowDown' ? 1 : -1;
        var inQuantity = el.hasAttribute('data-qty');
        if (el !== input && !inQuantity && (isTextField(el) || el.tagName === 'SELECT')) return;
        e.preventDefault();
        if (el === input && isListOpen()) setActive(found.active + step);
        else o.moveLine(step, inQuantity);
        return;
      }
      if (e.key === 'Delete') {
        if (el === input ? input.value : (isTextField(el) || el.tagName === 'SELECT')) return;
        e.preventDefault();
        o.deleteLine();
        return;
      }
      // A scan that starts on a button, tick box or list belongs in the scan box.
      var goesElsewhere = isTextField(el) || (el.tagName === 'SELECT' && !/\d/.test(e.key));
      if (printable && e.key !== ' ' && !goesElsewhere) focus();
    }, true);

    return {
      focus: focus,
      browse: browse,
      /** Waits for the scans before it. False: something is not on the order yet, so do not issue. */
      settle: async function () {
        var seen;
        do { seen = queue; await seen; } while (seen !== queue);
        if (misses.length) {
          errorBeep();
          o.onError({ error: 'order_misses' });
          missBox.querySelector('[data-miss-drop]').focus();
          return false;
        }
        if (input.value.trim()) {
          errorBeep();
          o.onError({ error: 'order_entry_open' });
          focus();
          return false;
        }
        closeList();
        return true;
      },
      /** While an order is being issued nothing may be typed into it. */
      lock: function () {
        locked = true;
        o.root.inert = true;
      },
      /** issued: the next customer's scans were already coming in, so they go onto the new order.
       *  Otherwise it is unclear whose they were: the cashier scans them again. */
      unlock: function (issued) {
        var was = held;
        held = { codes: [], text: '' };
        locked = false;
        o.root.inert = false;
        if (!was.codes.length && !was.text) return;
        if (issued) {
          was.codes.forEach(submit);
          input.value = was.text;
        } else {
          errorBeep();
          o.onError({ error: 'order_busy' });
        }
      },
      created: function (miss, product) { dropMiss(miss); o.add(product, miss.qty); },
      misses: function () { return misses.concat(underway); },
      relabel: function () { renderMisses(); if (isListOpen()) closeList(); },
      reset: function (savedMisses) {
        misses = savedMisses || [];
        underway = [];
        input.value = '';
        closeList();
        renderMisses();
      }
    };
  }

  global.FiscalUI = global.FiscalUI || {};
  global.FiscalUI.parseQuantity = parseQuantity;
  global.FiscalUI.parseOrderEntry = parseOrderEntry;
  global.FiscalUI.misplacedScan = misplacedScan;
  global.FiscalUI.createOrderDraftStore = createOrderDraftStore;
  global.FiscalUI.createOrderEntry = createOrderEntry;
})(typeof window !== 'undefined' ? window : globalThis);
