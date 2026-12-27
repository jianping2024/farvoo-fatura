#!/usr/bin/env node
/** Order page rules: what a typed or scanned text means. No agent needed.
 *  The lookup API is covered by TestLookupProduct (Go). */
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
(0, eval)(readFileSync(join(root, 'apps/fiscal-agent/internal/fiscal/bootstrap/ui/order-entry.js'), 'utf8'));
const { parseQuantity, parseOrderEntry, misplacedScan } = globalThis.FiscalUI;

let failed = 0;
function check(name, got, want) {
  const ok = JSON.stringify(got) === JSON.stringify(want);
  if (!ok) failed++;
  console.log((ok ? 'PASS ' : 'FAIL ') + name + (ok ? '' : ` got=${JSON.stringify(got)} want=${JSON.stringify(want)}`));
}

for (const [text, want] of [['3', 3], ['1,5', 1.5], ['1.5', 1.5], [' 2 ', 2], ['0', NaN], ['', NaN], ['-1', NaN],
  ['1e3', NaN], ['12abc', NaN], ['96385074', NaN], ['5601234567892', NaN]]) {
  check(`quantity "${text}"`, parseQuantity(text), want);
}

check('plain code is one unit', parseOrderEntry('5601234567892'), { qty: 1, code: '5601234567892' });
check('3*code', parseOrderEntry('3*ARROZ'), { qty: 3, code: 'ARROZ' });
check('1,5 * code', parseOrderEntry('1,5 * ARROZ'), { qty: 1.5, code: 'ARROZ' });
check('0*code has no quantity', parseOrderEntry('0*ARROZ'), { qty: NaN, code: 'ARROZ' });
check('a code containing * stays whole', parseOrderEntry('A*B'), { qty: 1, code: 'A*B' });

const EAN = '5601234567892';
for (const [name, value, before, want] of [
  ['scan replaces a quantity', EAN, '3', { code: EAN, kept: '3' }],
  ['scan into an empty NIF', EAN, '', { code: EAN, kept: '' }],
  ['EAN-8 into cash received', '96385074', '9.01', { code: '96385074', kept: '9.01' }],
  ['scan after a kept name', 'Maria' + EAN, 'Maria', { code: EAN, kept: 'Maria' }],
  ['scan after a name just typed', 'Maria' + EAN, '', { code: EAN, kept: 'Maria' }],
  ['scan after a kept house number', 'Rua X 1' + EAN, 'Rua X 1', { code: EAN, kept: 'Rua X 1' }],
  ['a NIF is not a scan', '517535009', '', null],
  ['a postal code is not a scan', '4000-001', '', null],
  ['an amount is not a scan', '20,50', '9.01', null],
  ['an address is not a scan', 'Rua Y 12', '', null]
]) check(name, misplacedScan(value, before), want);

console.log(failed ? `\n${failed} failed` : '\nall passed');
process.exit(failed ? 1 : 0);
