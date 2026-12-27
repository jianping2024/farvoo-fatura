#!/usr/bin/env node
/**
 * Product barcodes end to end: entry rules → issue → barcode change → credit note → SAF-T, with the
 * export checked against the official AT schema.
 */
import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, rmSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  loginOperator, setFiscalProfileViaDb, envWithCookie, DEFAULT_PIN, runUat, uatJson, ensureAdminSession,
  fiscalAgentTestEnv, startFiscalLocal,
} from './fiscal-session-helper.mjs';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const agent = join(root, 'apps', 'fiscal-agent');
const bind = '127.0.0.1:17888';
const base = `http://${bind}`;
const dbPath = join(agent, 'data', 'fiscal-product-barcode.db');
const dataDir = join(agent, 'data', 'fiscal-product-barcode-secure');
const outXml = join(agent, 'data', 'fiscal-product-barcode.xml');
const pemPath = join(agent, 'internal', 'fiscal', 'testdata', 'dev_signing_key.pem');
const year = new Date().getFullYear();

const EAN_OLD = '5601234567892';
const EAN_NEW = '96385074';
const UPC = '036000291452';

const results = [];
function record(name, ok, note) {
  results.push(ok);
  console.log(`${ok ? 'PASS' : 'FAIL'}  ${name}${note ? ' — ' + note : ''}`);
}
const sql = (q) => spawnSync('sqlite3', [dbPath, q], { encoding: 'utf8' }).stdout.trim();

async function setupFiscal() {
  const { cookie } = ensureAdminSession(base, 'Barcode Admin', DEFAULT_PIN);
  const env = envWithCookie(base, cookie);
  const pem = readFileSync(pemPath, 'utf8');
  runUat(['req', 'PUT', '/local/v1/setup/taxpayer', '--body', JSON.stringify({
    tax_registration_number: '517535009', legal_name: 'Farvoo Demo Lda',
    address_detail: 'Rua Demo 1', city: 'Lisboa', postal_code: '1000-001',
    country: 'PT', timezone: 'Europe/Lisbon', software_certificate_number: '0',
  })], env);
  runUat(['req', 'PUT', '/local/v1/setup/at-credentials', '--body', JSON.stringify({
    username: '517535009/37', password: 'demo-secret',
  })], env);
  for (const [docType, suffix] of [['FT', 'PFT'], ['FS', 'PFS'], ['FR', 'PFR'], ['NC', 'PNC'], ['ND', 'PND']]) {
    runUat(['req', 'POST', '/local/v1/setup/series/register', '--body', JSON.stringify({
      series_code: `${docType}${year}BC${suffix}`, document_type: docType, fiscal_year: year,
    })], env);
  }
  runUat(['req', 'POST', '/local/v1/setup/activate', '--body', JSON.stringify({ product_private_key_pem: pem })], env);
  setFiscalProfileViaDb(dbPath, 'retail', 3);
  runUat(['req', 'PUT', '/local/v1/setup/operator', '--body', JSON.stringify({
    id: 'op-demo-cashier', role: 'cashier', display_name: 'Demo', can_issue_nc: true, pin: DEFAULT_PIN,
  })], env);
  const cashierCookie = loginOperator(base, 'op-demo-cashier', DEFAULT_PIN);
  return { admin: env, cashier: envWithCookie(base, cashierCookie) };
}

async function main() {
  mkdirSync(join(agent, 'data'), { recursive: true });
  for (const p of [dbPath, dataDir, outXml]) if (existsSync(p)) rmSync(p, { recursive: true });
  const child = startFiscalLocal(agent, fiscalAgentTestEnv({
    FISCAL_DB: dbPath, FISCAL_DATA_DIR: dataDir, FISCAL_BIND: bind,
    FISCAL_STORE_ID: 'store-demo-001', FISCAL_AT_ENV: 'mock', FISCAL_ALLOW_LOCAL_PROVISION: '1',
    FISCAL_STATION_PRINTERS_JSON: JSON.stringify({ 'st-uat': 'memory:st-uat' }),
    FISCAL_STATION_META_JSON: JSON.stringify([{ id: 'st-uat', label: 'UAT' }]),
  }));
  let healthy = false;
  for (let i = 0; i < 120 && !healthy && child.exitCode == null; i++) {
    healthy = await fetch(`${base}/local/v1/health`).then((r) => r.ok, () => false);
    if (!healthy) await new Promise((r) => setTimeout(r, 250));
  }
  if (!healthy) throw new Error('agent not healthy');
  const { admin, cashier } = await setupFiscal();

  const save = (code, barcodes, extra = {}) => uatJson(['req', 'POST', '/local/v1/products', '--body', JSON.stringify({
    product_code: code, display_name: `商品 ${code}`, saft_name: `Produto ${code}`, unit_price_gross: '10.00', vat_rate: '23.00',
    barcodes: barcodes.map((b) => (typeof b === 'string' ? { barcode: b } : b)), ...extra,
  })], cashier);
  const refused = (name, code, call) => {
    try { call(); record(name, false, 'accepted'); }
    catch (e) { record(name, String(e).includes(code), String(e).slice(0, 160)); }
  };
  const issue = (type, code) => uatJson(['req', 'POST', '/local/v1/fiscal-documents/manual', '--body', JSON.stringify({
    request_id: `bc-${type}-${results.length}-${Date.now()}`, operator_id: 'op-demo-cashier', station_id: 'st-uat', document_type: type,
    customer_nif: '999999990', payment_method: 'CASH', lines: [{ product_code: code, quantity: '1' }],
  })], cashier);
  const frozen = (id) => sql(`SELECT IFNULL(product_ean,'NULL') FROM invoice_lines WHERE invoice_id='${id}'`);

  const a = save('A', [{ barcode: 'LOJA-1', internal: true }, EAN_OLD], { create: true });
  record('first standard barcode becomes the primary', a.barcodes[0].barcode === EAN_OLD && a.barcodes[0].is_primary && !a.barcodes[1].is_primary);
  save('BOX', ['15601234567899'], { create: true });
  save('OWN', ['LOJA-2', '2012345000001'], { create: true });
  refused('existing code is not overwritten', 'product_exists', () => save('A', [], { create: true }));
  refused('mistyped EAN', 'barcode_check_digit', () => save('B', ['5601234567893']));
  refused('barcode of another product', 'barcode_in_use', () => save('B', [EAN_OLD]));
  record('refused product is not half saved', sql("SELECT COUNT(*) FROM fiscal_products WHERE product_code='B'") === '0');
  save('UPC', [UPC], { create: true });
  const found = uatJson(['req', 'GET', `/local/v1/products?q=0${UPC}`], cashier).products;
  record('search with the EAN-13 form of a UPC', found.length === 1 && found[0].product_code === 'UPC');

  const first = issue('FS', 'A');
  record('issued line keeps the EAN', frozen(first.document_id) === EAN_OLD, frozen(first.document_id));
  const own = issue('FS', 'OWN');
  record('in-store codes are not frozen as EAN', frozen(own.document_id) === 'NULL', frozen(own.document_id));
  issue('FT', 'BOX');
  save('A', [EAN_NEW]);
  record('issued line is unchanged after a barcode change', frozen(first.document_id) === EAN_OLD);
  record('replaced barcode is kept as history', sql(`SELECT active FROM product_barcodes WHERE barcode='${EAN_OLD}'`) === '0');
  const second = issue('FR', 'A');
  record('next sale uses the new EAN', frozen(second.document_id) === EAN_NEW, frozen(second.document_id));
  const nc = uatJson(['req', 'POST', `/local/v1/fiscal-documents/${first.document_id}/credit-notes`, '--body', JSON.stringify({
    request_id: `bc-nc-${Date.now()}`, operator_id: 'op-demo-cashier', station_id: 'st-uat', reason: 'Devolucao', credit_full: true,
  })], cashier);
  record('credit note repeats the original EAN', frozen(nc.document_id) === EAN_OLD, frozen(nc.document_id));

  const [y, m] = sql(`SELECT invoice_date FROM invoices WHERE id='${first.document_id}'`).split('-').map(Number);
  const exp = uatJson(['req', 'POST', '/local/v1/saft/exports', '--body', JSON.stringify({ year: y, month: m })], admin);
  runUat(['req', 'GET', `/local/v1/saft/exports/${exp.export_id}/download`, '--out', outXml], admin);
  const xml = readFileSync(outXml, 'latin1');
  const numbers = Object.fromEntries([...xml.matchAll(/<Product>.*?<ProductCode>(.*?)<.*?<ProductNumberCode>(.*?)</gs)].map((x) => [x[1], x[2]]));
  record('SAF-T ProductNumberCode', numbers.A === EAN_NEW && numbers.OWN === 'OWN' && numbers.BOX === '15601234567899', JSON.stringify(numbers));
  const xsd = spawnSync('bash', [join(root, 'scripts', 'fiscal-saft-xsd-check.sh')], { encoding: 'utf8', env: { ...process.env, SAFT_XSD_CHECK_FILES: outXml } });
  record('official AT schema', xsd.status === 0, (xsd.stderr || '').slice(0, 300));

  const failed = results.filter((ok) => !ok).length;
  console.log(`\n${results.length - failed}/${results.length} passed`);
  process.exit(failed ? 1 : 0);
}

main().catch((e) => {
  console.error(e);
  process.exit(1);
});
