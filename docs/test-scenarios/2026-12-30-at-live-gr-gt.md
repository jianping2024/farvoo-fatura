# GR / GT 在税务局测试环境实测（2026-12-30）

## 环境

- `FISCAL_AT_ENV=test`，`main` 的 `0bd9ec8`，Admin 真界面，运输接口 `:701`。
- 库：`apps/fiscal-agent/data/fiscal-test-transport/fiscal.db`，由 11-08 的测试库备份复制，系列 `GR2026T02`、`GT2026T01`。
- 没有直接用 `fiscal-test.db`：它的运输单已删，系列计数还在，升级后系列被标为 `FAILED`，不能开单；已用备份还原。

## 结果

| 场景 | 结果 | 证据 |
|---|---|---|
| 旧库（019）升级到 033，14 张旧运输单还在 | 【已验证】通过 | 系列仍为 `ACTIVE`，完整性 `ok` |
| GR 不填收货方名称 | 【已验证】本地拦下，没出网、没占号 | 界面提示 |
| 开 GR | 【已验证】通过 | `GR GR2026T02/9` → `1109027610` |
| 开 GT（调拨） | 【已验证】通过 | `GT GT2026T01/7` → `1109027670` |
| 起运前作废 GT | 【已验证】**失败** | AT 回 `-3` 和 `-5`；本机单据仍为正常 |
| 同一张 GT，报文加上 `ATDocCodeID` 再作废（临时版本，未进仓库） | 【已验证】通过 | AT 回 `0 OK`，本机变为 `A` |
| 断网开 GR，恢复后自动补报、自动打印 | 【已验证】通过 | `GR GR2026T02/10` → `1109027700`，号码和日期不变 |

修复后复测（分支 `fix/movement-annul-at-code`）：

| 场景 | 结果 | 证据 |
|---|---|---|
| 起运前作废 GT | 【已验证】通过 | `GT GT2026T01/8`（`1109027971`）→ `0 OK`，本机 `A` |
| 起运前作废 GR | 【已验证】通过 | `GR GR2026T02/11`（`1109027963`）→ `0 OK`，本机 `A` |
| 起运后作废 GR | 【已验证】本地拒绝，不通信 | `GR GR2026T02/9` 仍为 `N` |
| GR、GT 不显示收款栏；FT、FS 照常显示 | 【已验证】通过 | 界面 |
| AT 有这张单但本机没有代码：不能只在本机作废 | 【已验证】只有自动测试 | `TestTransport_NumberTakenIsAnnulledWithItsCode` |

## 缺陷 1：已确认的运输单作废不了

- **原因**：作废报文没带 `ATDocCodeID`。税务局把它当成新开的单：号码已有（`-3`），新单状态不能是 `A`（`-5`）。
- **依据**：[官方手册](https://info.portaldasfinancas.gov.pt/pt/apoio_ao_contribuinte/Outras_entidades/Suporte_tecnologico/Webservice/Documentos_de_transporte/Documents/Comunicacao_Dados_Documentos_Transporte.pdf)（2026-04-08 版）字段 1.6，错误码 `-3`、`-5`、`-8`、`-9`。手册没有明写「作废必须带代码」，结论来自上面两次实测对比。
- **为什么以前没发现**：作废上报只用假 AT 测过，假 AT 不检查这个字段。
- **修法**：作废报文带本单的 `ATDocCodeID`；没有代码而 AT 答 `-3` 时标为 `number_taken`，填了代码才能作废。假 AT 也改为不带代码就拒绝。
- **状态**：已修。真实报文见 `at/testdata/transport/fixtures/` 的 `gt-reject-annul-without-code`、`gt-annul-success`。

## 缺陷 2：开 GR / GT 时仍显示「付款方式、实收金额」

运输单不收款。界面只对 CM 隐藏了这一栏（`admin/index.html` 的 `syncPayRow`）。**状态**：已修（`UNPAID_DOC_TYPES`）。

## 缺陷 3：起运后作废的提示不合适

原来和开单共用 `movement_start_past`，提示「请改成当前或之后的时间」。作废改用 `annul_after_start`：「这张单已经起运，不能作废」（中、英、葡）。拦截规则不变。**状态**：已修。
