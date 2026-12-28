#!/usr/bin/env node
/**
 * CM (consulta de mesa) regression over HTTP: series gate, issue, detail, invoice from CM, annul.
 * Restaurant tickets are covered by service/consulta_test.go.
 * No skips.
 */
import {
  ensureOwnerSession, setFiscalProfileViaDb, envWithCookie, fiscalAgentTestEnv,
  startFiscalLocal, stopAgent,
} from './fiscal-session-helper.mjs';
import { spawn } from 'node:child_process';
import { mkdirSync, rmSync, existsSync, readFileSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = dirname(fileURLToPath(import.meta.url));
const root = join(__dirname, '..');
const agent = join(root, 'apps', 'fiscal-agent');
const bind = '127.0.0.1:17889';
const base = `http://${bind}`;
const dbPath = join(agent, 'data', 'fiscal-cm.db');
const dataDir = join(agent, 'data', 'fiscal-cm-secure');
const uat = join(root, 'scripts', 'fiscal-local-uat.mjs');
const pemPath = join(agent, 'internal', 'fiscal', 'testdata', 'dev_signing_key.pem');
const year = new Date().getFullYear();
const month = new Date().getMonth() + 1;

function run(cmd, args, opts = {}) {
  return new Promise((resolve, reject) => {
    const p = spawn(cmd, args, { stdio: ['ignore', 'pipe', 'pipe'], ...opts });
    let out = '', err = '';
    p.stdout.on('data', (d) => (out += d));
    p.stderr.on('data', (d) => (err += d));
    p.on('close', (code) => {
      if (code !== 0) reject(new Error(`${cmd} ${args.join(' ')}\n${err || out}`));
      else resolve(out);
    });
  });
}

let uatEnv = { FISCAL_UAT_BASE: base };

async function uatCmd(...args) {
  return (
    await run(process.execPath, [uat, ...args], {
      env: { ...process.env, ...uatEnv },
    })
  ).trim();
}

async function uatJson(...args) {
  return JSON.parse(await uatCmd(...args));
}

const results = [];
function record(name, ok, note) {
  results.push({ name, status: ok ? 'pass' : 'fail', note: note || '' });
  console.log(`${ok ? 'PASS' : 'FAIL'}  ${name}${note ? ' — ' + note : ''}`);
}

async function expectErr(fn, code) {
  try {
    await fn();
    return false;
  } catch (e) {
    const msg = String(e && e.message ? e.message : e);
    return msg.includes(code);
  }
}

function order(requestId, docType, extra = {}) {
  return uatJson('req', 'POST', '/local/v1/fiscal-documents/manual', '--body', JSON.stringify({
    request_id: requestId, document_type: docType,
    lines: [{ display_name: 'Jantar', saft_name: 'Jantar', unit_price_gross: '35.00', vat_rate_percent: '13.00', quantity: '1' }],
    ...extra,
  }));
}
const detail = (id) => uatJson('req', 'GET', `/local/v1/fiscal-documents/${id}`);
const annul = (id, requestId, reason) => uatJson('req', 'POST', `/local/v1/fiscal-documents/${id}/annul`, '--body',
  JSON.stringify({ request_id: requestId, reason }));

async function setupFiscal(withCM) {
  const sess = ensureOwnerSession(base);
  uatEnv = envWithCookie(base, sess.cookie);
  const pem = readFileSync(pemPath, 'utf8');
  await uatCmd('req', 'PUT', '/local/v1/setup/taxpayer', '--body', JSON.stringify({
    tax_registration_number: '517535009',
    legal_name: 'Farvoo Demo Lda',
    address_detail: 'Rua Demo 1',
    city: 'Lisboa',
    postal_code: '1000-001',
    country: 'PT',
    timezone: 'Europe/Lisbon',
    software_certificate_number: '0',
  }));
  await uatCmd('req', 'PUT', '/local/v1/setup/at-credentials', '--body', JSON.stringify({
    username: '517535009/37', password: 'demo-secret',
  }));
  const types = [['FT', 'FT01'], ['FS', 'FS01'], ['FR', 'FR01'], ['NC', 'NC01']];
  if (withCM) types.push(['CM', 'CM01']);
  for (const [docType, suffix] of types) {
    await uatCmd('req', 'POST', '/local/v1/setup/series/register', '--body', JSON.stringify({
      series_code: `${docType}${year}CM${suffix}`, document_type: docType, fiscal_year: year,
    }));
  }
  setFiscalProfileViaDb(dbPath, 'restaurant', 3);
  await uatCmd('req', 'POST', '/local/v1/setup/activate', '--body', JSON.stringify({
    product_private_key_pem: pem,
  }));
}

async function main() {
  try { await run('pkill', ['-f', 'fiscal-local']); } catch { /* */ }
  await new Promise((r) => setTimeout(r, 400));

  mkdirSync(join(agent, 'data'), { recursive: true });
  if (existsSync(dbPath)) rmSync(dbPath);
  if (existsSync(dataDir)) rmSync(dataDir, { recursive: true, force: true });

  const childEnv = fiscalAgentTestEnv({
    PATH: `/opt/homebrew/bin:${process.env.PATH}`,
    FISCAL_DB: dbPath,
    FISCAL_DATA_DIR: dataDir,
    FISCAL_BIND: bind,
    FISCAL_STORE_ID: 'store-demo-001',
    FISCAL_AT_ENV: 'mock',
    FISCAL_ALLOW_LOCAL_PROVISION: '1',
  });
  const child = startFiscalLocal(agent, childEnv);
  let boot = '';
  child.stdout.on('data', (d) => (boot += d));
  child.stderr.on('data', (d) => (boot += d));

  let healthy = false;
  for (let i = 0; i < 120; i++) {
    if (child.exitCode != null && child.exitCode !== 0) break;
    try { await uatCmd('stack-health'); healthy = true; break; }
    catch { await new Promise((r) => setTimeout(r, 250)); }
  }
  record('stack-health', healthy, healthy ? base : boot.slice(-500));
  if (!healthy) { stopAgent(child); process.exit(1); }

  try {
    await setupFiscal(false);
    const st0 = await uatJson('req', 'GET', '/local/v1/setup/status');
    record('ready to invoice without CM', !!st0.ready_to_issue && !st0.cm_series_ok && !st0.ready_to_consulta);
    record('no CM series', await expectErr(() => order('cm-no-series', 'CM'), 'series_missing'));

    await uatCmd('req', 'POST', '/local/v1/setup/series/register', '--body', JSON.stringify({
      series_code: `CM${year}CM01`, document_type: 'CM', fiscal_year: year,
    }));
    const st1 = await uatJson('req', 'GET', '/local/v1/setup/status');
    record('ready_to_consulta', !!st1.ready_to_consulta && st1.cm_series_code === `CM${year}CM01`);

    const cm = await order('cm-1', 'CM');
    record('issue', cm.document_type === 'CM' && cm.document_status === 'N' && cm.invoice_no === `CM CM${year}CM01/1`, cm.invoice_no);
    const d1 = await detail(cm.document_id);
    record('detail', d1.can_issue_sale_from === true && d1.source_system === 'manual' && (d1.item_lines || []).length === 1);
    const list = await uatJson('req', 'GET', '/local/v1/fiscal-documents?document_type=CM');
    record('list tab', list.invoices.length === 1);

    const fs = await order('fs-1', 'FS', { payment_method: 'CASH', consulta_ids: [cm.document_id] });
    const dFs = await detail(fs.document_id);
    record('invoice names the CM', (dFs.linked_consulta_invoice_nos || []).join() === cm.invoice_no);
    const d2 = await detail(cm.document_id);
    record('CM is invoiced', d2.document_status === 'F' && (d2.linked_sale_invoice_nos || []).join() === fs.invoice_no);
    record('invoiced CM offers no second invoice', d2.can_issue_sale_from !== true && d2.remaining_to_invoice === '0.00');
    record('second invoice for the same CM refused', await expectErr(
      () => order('fs-1b', 'FS', { payment_method: 'CASH', consulta_ids: [cm.document_id] }), 'source_fully_invoiced'));
    record('invoiced CM is not annulled', await expectErr(() => annul(cm.document_id, 'a-1', 'Erro'), 'annul_not_allowed'));

    const cm2 = await order('cm-2', 'CM');
    record('annul needs a reason', await expectErr(() => annul(cm2.document_id, 'a-2', ''), 'reason'));
    const a = await annul(cm2.document_id, 'a-3', 'Mesa errada');
    record('annul', a.document_status === 'A');
    record('annulled CM is not invoiced', await expectErr(
      () => order('fs-2', 'FS', { payment_method: 'CASH', consulta_ids: [cm2.document_id] }), 'consulta_not_allowed'));
    record('annulled CM is not reprinted', await expectErr(
      () => uatJson('req', 'POST', `/local/v1/fiscal-documents/${cm2.document_id}/reprints`, "--body", JSON.stringify({ station_id: "st-uat" })), 'reprint_not_allowed'));
  } catch (e) {
    record('unexpected', false, String(e));
  }

  stopAgent(child);
  const failed = results.filter((r) => r.status === 'fail');
  console.log(JSON.stringify({ pass: results.length - failed.length, fail: failed.length }));
  process.exit(failed.length ? 1 : 0);
}

main().catch((e) => { console.error(e); process.exit(1); });
