/* Fiscal Admin toast — mirrors restaurant-ordering components/ui/Toast.tsx
 * API:
 *   FiscalUI.showToast(message, 'success'|'error'|'info')  — presentation only
 *   FiscalUI.formatError(err)                              — thrown/API → user string
 *   FiscalUI.reportError(err)                              — ONLY error-toast path for thrown objects
 * Placement: fixed bottom-right stack (same as ToastContainer).
 * Do not reimplement toast in page HTML; load this file once.
 *
 * Error UX contract (who speaks):
 *   - Business helpers ONLY throw { error: code } or, for a page-only check, { text: i18n text }.
 *   - withBusy / .catch(FiscalUI.reportError) speak once.
 *   - Do not toast then throw the same failure.
 */
(function (global) {
  'use strict';

  var DURATION_MS = { success: 3000, error: 5000, info: 3000 };
  var ICONS = { success: '✅', error: '⚠️', info: 'ℹ️' };

  /** ONLY list of codes sharing one text: code → the code whose errors.<code> text it uses. */
  var SAME_TEXT = {
    bad_json: 'request_incomplete',
    invalid_json: 'request_incomplete',
    invalid_request: 'request_incomplete',
    id_required: 'request_incomplete',
    operator_id_required: 'request_incomplete',
    no_updates: 'request_incomplete',
    store_id_mismatch: 'request_incomplete',
    unsupported_scope: 'request_incomplete',
    invalid_document_type: 'request_incomplete',
    invalid_from: 'date_range_invalid',
    invalid_to: 'date_range_invalid',
    session_revoked: 'unauthorized',
    email_cooldown: 'rate_limited',
    email_rate_limited: 'rate_limited',
    email_not_configured: 'email_unavailable',
    email_authentication_failed: 'email_unavailable',
    email_sender_forbidden: 'email_unavailable',
    station_unmapped: 'printer_not_configured',
    print_not_configured: 'print_unavailable',
    not_configured: 'print_unavailable',
    list_failed: 'load_failed',
    lookup_failed: 'load_failed',
    status_failed: 'load_failed',
    summary_failed: 'load_failed',
    lan_access_failed: 'load_failed',
    lan_access_save_failed: 'save_failed',
    cash_drawer_save_failed: 'save_failed',
    change_pin_failed: 'save_failed',
    station_failed: 'save_failed',
    activate_failed: 'save_failed',
    revoke_failed: 'save_failed',
    delete_failed: 'save_failed',
    allow_failed: 'save_failed',
    label_failed: 'save_failed',
    fiscal_unavailable: 'internal_error',
    session_unavailable: 'internal_error',
    session_check_failed: 'internal_error',
    terminal_check_failed: 'internal_error',
    terminal_resolve_failed: 'internal_error',
    bill_sync_pull_failed: 'internal_error',
    dev_forbidden: 'internal_error',
    farvoo_env_missing: 'internal_error',
    encode_error: 'internal_error',
    db_error: 'internal_error'
  };

  function ensureRoot() {
    var el = document.getElementById('fiscal-toast-root');
    if (el) return el;
    el = document.createElement('div');
    el.id = 'fiscal-toast-root';
    el.className = 'fiscal-toast-root';
    el.setAttribute('aria-live', 'polite');
    document.body.appendChild(el);
    return el;
  }

  /**
   * @param {string} message
   * @param {'success'|'error'|'info'} [type]
   */
  function showToast(message, type) {
    type = type || 'info';
    if (type !== 'success' && type !== 'error' && type !== 'info') {
      type = 'info';
    }
    var root = ensureRoot();
    var el = document.createElement('div');
    el.className = 'fiscal-toast fiscal-toast--' + type;
    el.setAttribute('role', 'status');

    var inner = document.createElement('div');
    inner.className = 'fiscal-toast__inner';

    var icon = document.createElement('span');
    icon.className = 'fiscal-toast__icon';
    icon.setAttribute('aria-hidden', 'true');
    icon.textContent = ICONS[type];

    var msg = document.createElement('p');
    msg.className = 'fiscal-toast__msg';
    msg.textContent = String(message == null ? '' : message);

    inner.appendChild(icon);
    inner.appendChild(msg);
    el.appendChild(inner);
    root.appendChild(el);

    var ms = DURATION_MS[type] || 3000;
    setTimeout(function () {
      el.classList.add('fiscal-toast--hide');
      setTimeout(function () {
        if (el.parentNode) el.parentNode.removeChild(el);
      }, 300);
    }, ms);
  }

  /** saft_text_invalid (Agent field = dotted path, part = encoding|too_short|too_long, min/max):
   *  "Line 3: Portuguese name must use Latin characters…". Empty when i18n is unavailable. */
  function saftTextMessage(err) {
    var i18n = global.FiscalAdminI18n;
    var field = err.field != null ? String(err.field) : '';
    var part = err.part != null ? String(err.part) : '';
    var key = 'errors.saft_text_invalid.' + part;
    var name = field.slice(field.lastIndexOf('.') + 1);
    var role = field.slice(0, field.indexOf('.'));
    var label = i18n.t('saft.field.' + name);
    if (label === 'saft.field.' + name) label = field;
    if (role === 'ship_from' || role === 'ship_to') {
      var roleLabel = i18n.t('gr.addr.role.' + role);
      if (roleLabel !== 'gr.addr.role.' + role) label = roleLabel + ' · ' + label;
    }
    var msg = i18n.fmt(key, { field: label, min: err.min, max: err.max });
    if (msg === key) return '';
    var line = /^lines\.(\d+)\./.exec(field);
    if (line) {
      msg = i18n.fmt('saft.line_prefix', { n: line[1] }) + msg;
      if (name === 'saft_name') msg += ' ' + i18n.t('saft.saft_name_hint');
    }
    return msg;
  }

  /** transport_address_incomplete (field = whose address, part = what is missing). */
  function transportAddressMessage(err) {
    var i18n = global.FiscalAdminI18n;
    var roleKey = 'gr.addr.role.' + err.field;
    var partKey = 'gr.addr.part.' + err.part;
    var role = i18n.t(roleKey);
    var need = i18n.t(partKey);
    if (role === roleKey || need === partKey) return '';
    return i18n.fmt('gr.addr.incomplete', { role: role, need: need });
  }

  /** ONLY code → words. { text } is written by the page and shown as is; { error } is a code whose
   *  words are errors.<code>. The server's message is English detail: console only, except the
   *  tax authority's own reason, which its texts quote as {msg}. */
  function formatError(err) {
    var i18n = global.FiscalAdminI18n;
    if (err && err.text) return String(err.text);
    var code = err && err.error != null ? String(err.error) : '';
    if (global.console) console.error('fiscal:', code, (err && err.message) || err);
    if (!code) return i18n.t('errors.unknown');

    if (code === 'transport_address_incomplete') {
      var address = transportAddressMessage(err);
      if (address) return address;
    }
    if (code === 'saft_text_invalid') {
      var saft = saftTextMessage(err);
      if (saft) return saft;
    }

    var key = 'errors.' + (Object.prototype.hasOwnProperty.call(SAME_TEXT, code) ? SAME_TEXT[code] : code);
    if (i18n.t(key) === key) key = 'errors.unexpected';
    var words = i18n.fmt(key, { code: code, msg: err.message, barcode: err.barcode, name: err.product_name });
    return err.line ? i18n.fmt('saft.line_prefix', { n: err.line }) + words : words;
  }

  /** ONLY path that turns a thrown/API error object into an error toast. */
  function reportError(err) {
    showToast(formatError(err), 'error');
    return err;
  }

  global.FiscalUI = global.FiscalUI || {};
  global.FiscalUI.showToast = showToast;
  global.FiscalUI.formatError = formatError;
  global.FiscalUI.reportError = reportError;
})(typeof window !== 'undefined' ? window : this);
