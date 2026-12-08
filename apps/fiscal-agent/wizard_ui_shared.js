/* Shared printer-mapping wizard helpers (configure + setup). */
(function (global) {
  'use strict';

  var DEFAULT_TEST_BLOCK_IDS = [
    'testStationLabel', 'testStation', 'testPrintLocaleLabel', 'testPrintLocale', 'testPrintBtn', 'testErr', 'testSent',
    'testConfirmBlock', 'testDone',
  ];

  function t(ui, key) {
    return ui && ui[key] ? ui[key] : key;
  }

  function fmt(ui, key, val) {
    return t(ui, key).replace('%s', val);
  }

  function fmt2(ui, key, a, b) {
    var s = t(ui, key);
    s = s.replace('%s', a);
    s = s.replace('%s', b);
    return s;
  }

  function isStationMappingConflict(res) {
    return !!(res && res.j && res.j.error_code === 'station_mapping_conflict');
  }

  function isAgentAuthFailed(res) {
    if (!res) return false;
    if (res.status === 401) return true;
    var j = res.j || {};
    if (j.error_code === 'agent_revoked' || j.error_code === 'unauthorized') return true;
    return /HTTP 401|\bunauthorized\b/i.test(String(j.error || ''));
  }

  function formatSaveError(ui, payload, status) {
    var j = payload || {};
    if (isAgentAuthFailed({ status: status || 0, j: j })) {
      return t(ui, 'save_auth_revoked');
    }
    if (j.error_code === 'station_mapping_conflict' && Array.isArray(j.conflicts) && j.conflicts.length) {
      var lines = j.conflicts.map(function (c) {
        var dev = (c.other_device_label && String(c.other_device_label).trim()) ||
          String(c.other_device_id || '').slice(0, 8);
        return fmt2(ui, 'save_station_conflict_line', c.station_label || c.station_id || '?', dev);
      });
      return t(ui, 'save_station_conflict_title') + '\n' + lines.join('\n') +
        '\n' + t(ui, 'save_station_conflict_takeover_hint');
    }
    return j.error || t(ui, 'save_failed');
  }

  /** Non-empty station_id -> printer target from .station-row / .station-printer selects. */
  function collectFromRows(root, opts) {
    opts = opts || {};
    var out = {};
    var scope = root || document;
    scope.querySelectorAll('.station-printer').forEach(function (sel) {
      var row = sel.closest('.station-row');
      if (!row) return;
      var sid = row.dataset.stationId;
      if (!sid) return;
      if (opts.draft) opts.draft[sid] = sel.value;
      if (sel.value) out[sid] = sel.value;
    });
    return out;
  }

  function mappingCount(maps) {
    return Object.keys(maps || {}).length;
  }

  function isMappingCleared(maps) {
    return mappingCount(maps) === 0;
  }

  function saveOkMessage(ui, maps) {
    return isMappingCleared(maps) ? t(ui, 'save_cleared_ok') : t(ui, 'save_ok');
  }

  function postSetup(stationPrinters, opts) {
    opts = opts || {};
    var body = { station_printers: stationPrinters || {} };
    if (opts.forceTakeover) body.force_takeover = true;
    return fetch('/api/setup', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }).then(function (r) {
      return r.json().then(function (j) {
        return { ok: r.ok, status: r.status, j: j };
      });
    });
  }

  /** Thermal text_encoding choices; 'auto' first (recommended default). */
  var TEXT_ENCODING_OPTIONS = ['auto', 'han_firmware', 'utf8', 'latin'];

  /** Server sends normalizeTextEncoding(); anything unknown (legacy bitmap, '') shows as auto. */
  function normalizeTextEncodingValue(v) {
    v = String(v || '').trim().toLowerCase();
    return TEXT_ENCODING_OPTIONS.indexOf(v) < 0 ? 'auto' : v;
  }

  /** Fill a <select> with text_encoding_* labels and select current (unknown -> auto). */
  function fillTextEncodingSelect(sel, ui, current) {
    if (!sel) return;
    var cur = normalizeTextEncodingValue(current);
    sel.innerHTML = '';
    TEXT_ENCODING_OPTIONS.forEach(function (v) {
      var o = document.createElement('option');
      o.value = v;
      o.textContent = t(ui, 'text_encoding_' + v);
      if (v === cur) o.selected = true;
      sel.appendChild(o);
    });
  }

  /** Persist text_encoding via /api/ui-locale (saves config + applyThermalEncodingFromConfig). */
  function postTextEncoding(enc) {
    return fetch('/api/ui-locale', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ text_encoding: normalizeTextEncodingValue(enc) }),
    }).then(function (r) {
      return r.json().then(function (j) {
        return { ok: r.ok, status: r.status, j: j };
      });
    });
  }

  /**
   * Save-on-change for the text_encoding <select>. opts: getUI(), getCurrent(), setCurrent(v),
   * errEl, okEl, log(msg) optional. Reverts the select when the save fails.
   */
  function bindTextEncodingSelect(sel, opts) {
    if (!sel) return;
    sel.addEventListener('change', function () {
      var ui = opts.getUI();
      var prev = opts.getCurrent();
      if (opts.errEl) opts.errEl.textContent = '';
      if (opts.okEl) opts.okEl.textContent = '';
      sel.disabled = true;
      if (opts.log) opts.log('phase text_encoding save value=' + sel.value);
      function fail(msg) {
        if (opts.errEl) opts.errEl.textContent = msg;
        fillTextEncodingSelect(sel, ui, prev);
      }
      postTextEncoding(sel.value)
        .then(function (res) {
          if (!res.ok) {
            fail((res.j && res.j.error) || t(ui, 'save_failed'));
            return;
          }
          opts.setCurrent(res.j.text_encoding);
          fillTextEncodingSelect(sel, ui, res.j.text_encoding);
          if (opts.okEl) opts.okEl.textContent = t(ui, 'text_encoding_saved');
        })
        .catch(function () { fail(t(ui, 'pair_service_unreachable')); })
        .finally(function () { sel.disabled = false; });
    });
  }

  /** Station slip first-name (PT) Font A size; 1x2 default matches current paper. */
  var STATION_PT_NAME_SIZE_OPTIONS = ['1x2', '2x2'];

  function normalizeStationPtNameSizeValue(v) {
    v = String(v || '').trim().toLowerCase();
    return STATION_PT_NAME_SIZE_OPTIONS.indexOf(v) < 0 ? '1x2' : v;
  }

  function fillStationPtNameSizeSelect(sel, ui, current) {
    if (!sel) return;
    var cur = normalizeStationPtNameSizeValue(current);
    sel.innerHTML = '';
    STATION_PT_NAME_SIZE_OPTIONS.forEach(function (v) {
      var o = document.createElement('option');
      o.value = v;
      o.textContent = t(ui, 'station_pt_name_size_' + v);
      if (v === cur) o.selected = true;
      sel.appendChild(o);
    });
  }

  function postStationPtNameSize(size) {
    return fetch('/api/ui-locale', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ station_pt_name_size: normalizeStationPtNameSizeValue(size) }),
    }).then(function (r) {
      return r.json().then(function (j) {
        return { ok: r.ok, status: r.status, j: j };
      });
    });
  }

  function bindStationPtNameSizeSelect(sel, opts) {
    if (!sel) return;
    sel.addEventListener('change', function () {
      var ui = opts.getUI();
      var prev = opts.getCurrent();
      if (opts.errEl) opts.errEl.textContent = '';
      if (opts.okEl) opts.okEl.textContent = '';
      sel.disabled = true;
      if (opts.log) opts.log('phase station_pt_name_size save value=' + sel.value);
      function fail(msg) {
        if (opts.errEl) opts.errEl.textContent = msg;
        fillStationPtNameSizeSelect(sel, ui, prev);
      }
      postStationPtNameSize(sel.value)
        .then(function (res) {
          if (!res.ok) {
            fail((res.j && res.j.error) || t(ui, 'save_failed'));
            return;
          }
          opts.setCurrent(res.j.station_pt_name_size);
          fillStationPtNameSizeSelect(sel, ui, res.j.station_pt_name_size);
          if (opts.okEl) opts.okEl.textContent = t(ui, 'station_pt_name_size_saved');
        })
        .catch(function () { fail(t(ui, 'pair_service_unreachable')); })
        .finally(function () { sel.disabled = false; });
    });
  }

  /** Print-finished buzzer mode; off default (printer_buzzer.go is the byte source). */
  var PRINT_BUZZER_OPTIONS = ['off', 'esc_b', 'bel', 'drawer'];

  function normalizePrintBuzzerValue(v) {
    v = String(v || '').trim().toLowerCase();
    return PRINT_BUZZER_OPTIONS.indexOf(v) < 0 ? 'off' : v;
  }

  function fillPrintBuzzerSelect(sel, ui, current) {
    if (!sel) return;
    var cur = normalizePrintBuzzerValue(current);
    sel.innerHTML = '';
    PRINT_BUZZER_OPTIONS.forEach(function (v) {
      var o = document.createElement('option');
      o.value = v;
      o.textContent = t(ui, 'print_buzzer_' + v);
      if (v === cur) o.selected = true;
      sel.appendChild(o);
    });
  }

  function postPrintBuzzer(mode) {
    return fetch('/api/ui-locale', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ print_buzzer: normalizePrintBuzzerValue(mode) }),
    }).then(function (r) {
      return r.json().then(function (j) {
        return { ok: r.ok, status: r.status, j: j };
      });
    });
  }

  function bindPrintBuzzerSelect(sel, opts) {
    if (!sel) return;
    sel.addEventListener('change', function () {
      var ui = opts.getUI();
      var prev = opts.getCurrent();
      if (opts.errEl) opts.errEl.textContent = '';
      if (opts.okEl) opts.okEl.textContent = '';
      sel.disabled = true;
      if (opts.log) opts.log('phase print_buzzer save value=' + sel.value);
      function fail(msg) {
        if (opts.errEl) opts.errEl.textContent = msg;
        fillPrintBuzzerSelect(sel, ui, prev);
      }
      postPrintBuzzer(sel.value)
        .then(function (res) {
          if (!res.ok) {
            fail((res.j && res.j.error) || t(ui, 'save_failed'));
            return;
          }
          opts.setCurrent(res.j.print_buzzer);
          fillPrintBuzzerSelect(sel, ui, res.j.print_buzzer);
          if (opts.okEl) opts.okEl.textContent = t(ui, 'print_buzzer_saved');
        })
        .catch(function () { fail(t(ui, 'pair_service_unreachable')); })
        .finally(function () { sel.disabled = false; });
    });
  }

  var HAN_BITMAP_FONT_PX_MIN = 16;
  var HAN_BITMAP_FONT_PX_MAX = 40;
  var HAN_BITMAP_FONT_PX_DEFAULT = 22;

  function normalizeHanBitmapFontPxValue(v) {
    var n = parseInt(v, 10);
    if (!isFinite(n)) return HAN_BITMAP_FONT_PX_DEFAULT;
    if (n < HAN_BITMAP_FONT_PX_MIN) return HAN_BITMAP_FONT_PX_MIN;
    if (n > HAN_BITMAP_FONT_PX_MAX) return HAN_BITMAP_FONT_PX_MAX;
    return n;
  }

  function postWizardPrintOpts(body) {
    return fetch('/api/ui-locale', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }).then(function (r) {
      return r.json().then(function (j) {
        return { ok: r.ok, status: r.status, j: j };
      });
    });
  }

  function bindHanBitmapFontPxInput(inp, opts) {
    if (!inp) return;
    function save() {
      var ui = opts.getUI();
      var prev = opts.getCurrent();
      var next = normalizeHanBitmapFontPxValue(inp.value);
      inp.value = String(next);
      if (opts.errEl) opts.errEl.textContent = '';
      if (opts.okEl) opts.okEl.textContent = '';
      if (next === prev) return;
      inp.disabled = true;
      if (opts.log) opts.log('phase han_bitmap_font_px save value=' + next);
      postWizardPrintOpts({ han_bitmap_font_px: next })
        .then(function (res) {
          if (!res.ok) {
            if (opts.errEl) opts.errEl.textContent = (res.j && res.j.error) || t(ui, 'save_failed');
            inp.value = String(prev);
            return;
          }
          opts.setCurrent(res.j.han_bitmap_font_px);
          inp.value = String(res.j.han_bitmap_font_px);
          if (opts.okEl) opts.okEl.textContent = t(ui, 'han_bitmap_font_px_saved');
        })
        .catch(function () {
          if (opts.errEl) opts.errEl.textContent = t(ui, 'pair_service_unreachable');
          inp.value = String(prev);
        })
        .finally(function () { inp.disabled = false; });
    }
    inp.addEventListener('change', save);
    inp.addEventListener('blur', save);
  }

  function bindStationOneLineCheckbox(cb, field, opts) {
    if (!cb) return;
    cb.addEventListener('change', function () {
      var ui = opts.getUI();
      var prev = !!opts.getCurrent();
      var next = !!cb.checked;
      if (opts.errEl) opts.errEl.textContent = '';
      if (opts.okEl) opts.okEl.textContent = '';
      cb.disabled = true;
      if (opts.log) opts.log('phase ' + field + ' save value=' + next);
      var body = {};
      body[field] = next;
      postWizardPrintOpts(body)
        .then(function (res) {
          if (!res.ok) {
            if (opts.errEl) opts.errEl.textContent = (res.j && res.j.error) || t(ui, 'save_failed');
            cb.checked = prev;
            return;
          }
          var saved = !!res.j[field];
          opts.setCurrent(saved);
          cb.checked = saved;
          if (opts.okEl) opts.okEl.textContent = t(ui, field + '_saved');
        })
        .catch(function () {
          if (opts.errEl) opts.errEl.textContent = t(ui, 'pair_service_unreachable');
          cb.checked = prev;
        })
        .finally(function () { cb.disabled = false; });
    });
  }

  function setTakeoverVisible(btn, show) {
    if (!btn) return;
    btn.classList.toggle('hidden', !show);
    if (!show) btn.onclick = null;
  }

  function setTestBlockVisible(show, ids) {
    (ids || DEFAULT_TEST_BLOCK_IDS).forEach(function (id) {
      var el = document.getElementById(id);
      if (el) el.classList.toggle('hidden', !show);
    });
  }

  /** Display label for a discovered/saved printer addr (LAN / winspool / raw). */
  function printerDisplayName(p, ui) {
    var addr = (p && p.addr) || '';
    if (addr.indexOf('tcp:') === 0) return fmt(ui, 'printer_lan_label', addr.slice(4));
    if (addr.indexOf('winspool:') === 0) return addr.slice(9);
    return (p && p.label) || addr;
  }

  function trimStationName(v) {
    return String(v == null ? '' : v).trim();
  }

  /**
   * Merge API row with optional namesById (configure keeps id-only rows for saved maps).
   * Sole name resolution for mapping UI — do not reimplement in configure/setup HTML.
   */
  function resolveStationNames(station, namesById) {
    var s = station || {};
    var id = trimStationName(s.id);
    var known = namesById && id ? namesById[id] : null;
    if (known) {
      return {
        id: id,
        name_zh: known.name_zh,
        name_en: known.name_en,
        name_pt: known.name_pt,
      };
    }
    return s;
  }

  /**
   * Sole primary station title on printer-mapping pages (configure + setup + test dropdown).
   * Follows agent UI locale: zh → name_zh|pt|en; pt → name_pt|en|zh; else → name_en|pt|zh.
   */
  function stationPrimaryLabel(station, uiLocale, namesById) {
    var s = resolveStationNames(station, namesById);
    var zh = trimStationName(s.name_zh);
    var en = trimStationName(s.name_en);
    var pt = trimStationName(s.name_pt);
    var id = trimStationName(s.id) || '?';
    var loc = String(uiLocale || '').trim().toLowerCase();
    if (loc === 'zh') return zh || pt || en || id;
    if (loc === 'pt') return pt || en || zh || id;
    return en || pt || zh || id;
  }

  /**
   * Sole alt line under the title: other filled languages that differ from title.
   * Format: "ZH 后厨 · EN Kitchen · PT Cozinha" (omit empty / same-as-title).
   */
  function stationAltLine(station, title, namesById) {
    var s = resolveStationNames(station, namesById);
    var titleNorm = trimStationName(title);
    var parts = [];
    [
      ['ZH', s.name_zh],
      ['EN', s.name_en],
      ['PT', s.name_pt],
    ].forEach(function (pair) {
      var value = trimStationName(pair[1]);
      if (!value || value === titleNorm) return;
      parts.push(pair[0] + ' ' + value);
    });
    return parts.join(' · ');
  }

  /** Unique printer addrs from a station_printers map. */
  function savedPrinterAddrs(maps) {
    maps = maps || {};
    var seen = {};
    var out = [];
    Object.keys(maps).forEach(function (sid) {
      var addr = String(maps[sid] || '').trim();
      if (!addr || seen[addr]) return;
      seen[addr] = true;
      out.push(addr);
    });
    return out;
  }

  /**
   * Merge scanned printers with saved addrs for one prefix (tcp:/winspool:/null=any).
   * Returns { list, addedFromSaved, skippedDup }.
   */
  function mergePrinterGroup(scanned, savedAddrs, prefix) {
    var byAddr = {};
    (scanned || []).forEach(function (p) {
      var a = String(p && p.addr || '').trim();
      if (a) byAddr[a] = p;
    });
    var addedFromSaved = 0;
    var skippedDup = 0;
    (savedAddrs || []).forEach(function (addr) {
      if (prefix != null && addr.indexOf(prefix) !== 0) return;
      if (byAddr[addr]) {
        skippedDup++;
        return;
      }
      byAddr[addr] = { addr: addr };
      addedFromSaved++;
    });
    return {
      list: Object.keys(byAddr).map(function (k) { return byAddr[k]; }),
      addedFromSaved: addedFromSaved,
      skippedDup: skippedDup
    };
  }

  /**
   * ONLY normalize path for configure/setup "add LAN printer by IP".
   * Matches Agent tcp targets: tcp:host:port (default 9100).
   * Returns { addr } or { errorKey }.
   */
  function normalizeManualLanPrinterAddr(raw) {
    var s = String(raw == null ? '' : raw).trim();
    if (!s) return { errorKey: 'manual_lan_empty' };
    var lower = s.toLowerCase();
    if (lower.indexOf('winspool:') === 0) return { errorKey: 'manual_lan_invalid' };
    if (lower.indexOf('tcp:') === 0) s = s.slice(4).trim();
    if (!s || s.indexOf('://') >= 0) return { errorKey: 'manual_lan_invalid' };
    var host = s;
    var port = '9100';
    var colon = s.lastIndexOf(':');
    if (colon > 0) {
      host = s.slice(0, colon).trim();
      port = s.slice(colon + 1).trim();
    }
    if (!host || !/^[A-Za-z0-9._-]+$/.test(host)) return { errorKey: 'manual_lan_invalid' };
    if (!/^\d{1,5}$/.test(port)) return { errorKey: 'manual_lan_invalid' };
    var portNum = parseInt(port, 10);
    if (portNum < 1 || portNum > 65535) return { errorKey: 'manual_lan_invalid' };
    return { addr: 'tcp:' + host + ':' + port };
  }

  /** ONLY writer for in-memory hand-added LAN addrs (survives re-scan until page reload). */
  function rememberManualLanAddr(list, addr) {
    var a = String(addr || '').trim();
    if (!a || a.indexOf('tcp:') !== 0) return list || [];
    var out = (list || []).slice();
    for (var i = 0; i < out.length; i++) {
      if (out[i] === a) return out;
    }
    out.push(a);
    return out;
  }

  /**
   * ONLY LAN list merge for mapping UI: scan ∪ hand-added ∪ saved tcp: maps.
   * Re-scan must call this (not replace with scan-only).
   */
  function mergeLanPrinterList(scanned, manualAddrs, stationPrinters) {
    var savedTcp = [];
    savedPrinterAddrs(stationPrinters || {}).forEach(function (addr) {
      if (addr.indexOf('tcp:') === 0) savedTcp.push(addr);
    });
    var extras = [];
    (manualAddrs || []).forEach(function (addr) {
      var a = String(addr || '').trim();
      if (a.indexOf('tcp:') === 0) extras.push(a);
    });
    return mergePrinterGroup(scanned || [], extras.concat(savedTcp), 'tcp:');
  }

  /**
   * Sole prune for station_printers vs live print_stations from {brand}.
   * Drop keys not in the cloud station list (deleted / foreign leftovers).
   * Call only after a successful stations fetch — never when the list failed to load.
   */
  function pruneStationPrintersToKnown(stationPrinters, stations) {
    var valid = {};
    (stations || []).forEach(function (s) {
      var id = String(s && s.id || '').trim();
      if (id) valid[id] = true;
    });
    var kept = {};
    var removedIds = [];
    Object.keys(stationPrinters || {}).forEach(function (sid) {
      var key = String(sid || '').trim();
      var addr = String((stationPrinters || {})[sid] || '').trim();
      if (!key || !addr) return;
      if (valid[key]) {
        kept[key] = String((stationPrinters || {})[sid]).trim();
      } else {
        removedIds.push(key);
      }
    });
    return {
      station_printers: kept,
      removed_ids: removedIds,
      removed_count: removedIds.length,
    };
  }

  global.MesaWizardUI = {
    DEFAULT_TEST_BLOCK_IDS: DEFAULT_TEST_BLOCK_IDS,
    t: t,
    fmt: fmt,
    fmt2: fmt2,
    formatSaveError: formatSaveError,
    isStationMappingConflict: isStationMappingConflict,
    isAgentAuthFailed: isAgentAuthFailed,
    collectFromRows: collectFromRows,
    mappingCount: mappingCount,
    isMappingCleared: isMappingCleared,
    saveOkMessage: saveOkMessage,
    postSetup: postSetup,
    setTakeoverVisible: setTakeoverVisible,
    setTestBlockVisible: setTestBlockVisible,
    printerDisplayName: printerDisplayName,
    resolveStationNames: resolveStationNames,
    stationPrimaryLabel: stationPrimaryLabel,
    stationAltLine: stationAltLine,
    savedPrinterAddrs: savedPrinterAddrs,
    mergePrinterGroup: mergePrinterGroup,
    normalizeManualLanPrinterAddr: normalizeManualLanPrinterAddr,
    rememberManualLanAddr: rememberManualLanAddr,
    mergeLanPrinterList: mergeLanPrinterList,
    pruneStationPrintersToKnown: pruneStationPrintersToKnown,
    TEXT_ENCODING_OPTIONS: TEXT_ENCODING_OPTIONS,
    normalizeTextEncodingValue: normalizeTextEncodingValue,
    fillTextEncodingSelect: fillTextEncodingSelect,
    postTextEncoding: postTextEncoding,
    bindTextEncodingSelect: bindTextEncodingSelect,
    STATION_PT_NAME_SIZE_OPTIONS: STATION_PT_NAME_SIZE_OPTIONS,
    normalizeStationPtNameSizeValue: normalizeStationPtNameSizeValue,
    fillStationPtNameSizeSelect: fillStationPtNameSizeSelect,
    postStationPtNameSize: postStationPtNameSize,
    bindStationPtNameSizeSelect: bindStationPtNameSizeSelect,
    PRINT_BUZZER_OPTIONS: PRINT_BUZZER_OPTIONS,
    normalizePrintBuzzerValue: normalizePrintBuzzerValue,
    fillPrintBuzzerSelect: fillPrintBuzzerSelect,
    postPrintBuzzer: postPrintBuzzer,
    bindPrintBuzzerSelect: bindPrintBuzzerSelect,
    HAN_BITMAP_FONT_PX_MIN: HAN_BITMAP_FONT_PX_MIN,
    HAN_BITMAP_FONT_PX_MAX: HAN_BITMAP_FONT_PX_MAX,
    HAN_BITMAP_FONT_PX_DEFAULT: HAN_BITMAP_FONT_PX_DEFAULT,
    normalizeHanBitmapFontPxValue: normalizeHanBitmapFontPxValue,
    bindHanBitmapFontPxInput: bindHanBitmapFontPxInput,
    bindStationOneLineCheckbox: bindStationOneLineCheckbox,
  };
})(typeof window !== 'undefined' ? window : globalThis);
