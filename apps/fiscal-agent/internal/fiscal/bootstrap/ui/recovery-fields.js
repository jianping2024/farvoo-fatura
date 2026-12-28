/** The original of a document that is entered again (handwritten or lost). ONLY form for it: order page,
 *  credit / debit note and receipt dialogs mount one each. The server checks the values. */
(function (global) {
  'use strict';

  var seq = 0;

  /**
   * container   element the fields go into
   * o.t(key), o.getLocale(), o.today() → YYYY-MM-DD in the store's time zone
   * o.docType() → type being recovered; GR and GT also ask for the AT code
   * o.onChange()
   * → { read(), fill(values), sync() (type or language changed) }
   */
  function createRecoveryFields(container, o) {
    var id = 'recovery' + (++seq) + '-';
    function field(name, key, attrs) {
      return '<div class="field" data-field="' + name + '"><label for="' + id + name + '" data-i18n="' + key + '"></label>' +
        '<input id="' + id + name + '" autocomplete="off" ' + (attrs || '') + ' /></div>';
    }
    container.innerHTML =
      '<div class="field"><label for="' + id + 'source" data-i18n="recover.source"></label>' +
      '<select id="' + id + 'source"><option value="M" data-i18n="recover.source_manual"></option>' +
      '<option value="D" data-i18n="recover.source_lost"></option></select></div>' +
      '<div class="field"><label data-i18n="recover.date"></label><div data-date></div></div>' +
      '<div class="split">' + field('type_code', 'recover.type_code', 'maxlength="10"') + field('series', 'recover.series', 'maxlength="35"') +
      field('number', 'recover.number', 'maxlength="10" inputmode="numeric"') + '</div>' +
      field('at_doc_code', 'recover.at_code', 'maxlength="30"') + '<p class="hint" data-i18n="recover.hint"></p>';
    var source = container.querySelector('select');
    var inputs = {};
    ['type_code', 'series', 'number', 'at_doc_code'].forEach(function (name) {
      inputs[name] = container.querySelector('#' + id + name);
    });
    var date = global.FiscalUI.createDatePicker(container.querySelector('[data-date]'), {
      max: o.today, getLocale: o.getLocale, getPlaceholder: function () { return o.t('recover.date_ph'); },
      onChange: function () { o.onChange(); }
    });

    function movement() { return o.docType() === 'GR' || o.docType() === 'GT'; }
    function show(name, on) { container.querySelector('[data-field="' + name + '"]').classList.toggle('hidden', !on); }

    function sync() {
      show('type_code', source.value === 'D');
      show('at_doc_code', movement());
      container.querySelectorAll('[data-i18n]').forEach(function (el) { el.textContent = o.t(el.dataset.i18n); });
      date.relabel();
    }
    function read() {
      var out = { source: source.value, date: date.getValue() };
      Object.keys(inputs).forEach(function (name) { out[name] = inputs[name].value.trim(); });
      if (out.source !== 'D') delete out.type_code;
      if (!movement()) delete out.at_doc_code;
      return out;
    }
    function fill(v) {
      source.value = v.source || 'M';
      Object.keys(inputs).forEach(function (name) { inputs[name].value = v[name] || ''; });
      date.setValue(v.date || '');
      sync();
    }
    container.addEventListener('input', function () { o.onChange(); });
    source.addEventListener('change', function () { sync(); o.onChange(); });
    fill({});
    return { read: read, fill: fill, sync: sync };
  }

  global.FiscalUI = global.FiscalUI || {};
  global.FiscalUI.createRecoveryFields = createRecoveryFields;
})(typeof window !== 'undefined' ? window : globalThis);
