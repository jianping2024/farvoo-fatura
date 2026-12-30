# 葡萄牙单据类型：开票场景与测试方案

> **状态：草稿**（九种均已落地，场景对齐现网）  
> **权威：否**（**用途/当事人/开具方法**以 [`fiscal-doc-types-usage.zh.md`](fiscal-doc-types-usage.zh.md) 为准；实现规则以各里程碑设计文为准；本文是场景/测试对照；库列以 [`fiscal-sqlite-schema.zh.md`](fiscal-sqlite-schema.zh.md) + `migrations/*.sql` 为准）  
> **对应实现：**  
> - 已落地：`FT` / `FS` / `FR` / `NC` / `ND` / `RG` / `PF` / `GR`（[`fiscal-gr.zh.md`](fiscal-gr.zh.md)）/ `GT`（[`fiscal-gt.zh.md`](fiscal-gt.zh.md)）；GR/GT 于 AT test 已真通信（2026-11-03）  
> - 互动实测记录：[`test-scenarios/2026-11-03-a2-admin-gt-test.md`](test-scenarios/2026-11-03-a2-admin-gt-test.md)  
> **写作规范：** [`design-doc-standards.zh.md`](design-doc-standards.zh.md)

本文把 **9 种**单据的**可执行测试场景**写在一处。用途、谁开给谁、开具步骤见 [`fiscal-doc-types-usage.zh.md`](fiscal-doc-types-usage.zh.md)。

---

## 1. 范围与总原则

### 1.1 九种单据一览

| # | 代码 | 葡语名 | 中文 | 产品状态 | SAF-T 表 |
|---|------|--------|------|----------|----------|
| 1 | FT | Fatura | 正式发票 | **已有** | 4.1 SalesInvoices |
| 2 | FS | Fatura simplificada | 简化发票 | **已有** | 4.1 |
| 3 | FR | Fatura-recibo | 发票-收据 | **已有** | 4.1 |
| 4 | NC | Nota de crédito | 贷记/冲销 | **已有** | 4.1 |
| 5 | ND | Nota de débito | 借记/补收 | **已有** | 4.1 |
| 6 | RG | Recibo | 收款收据 | **已有**（0.5.18） | 4.4 Payments |
| 7 | PF | Fatura pró-forma | 形式发票 | **已有**（[`fiscal-pf.zh.md`](fiscal-pf.zh.md)） | 4.3 WorkingDocuments |
| 7b | CM | Consulta de mesa | 预结单 | **发票端已有**（[`fiscal-consulta-de-mesa.zh.md`](fiscal-consulta-de-mesa.zh.md)；场景见 `test-scenarios/2026-12-28-consulta-mesa-2a.md`） | 4.3 WorkingDocuments |
| 8 | GR | Guia de remessa | 发货/交货单 | **已有**（[`fiscal-gr.zh.md`](fiscal-gr.zh.md) + 用途文 §8；AT test 已通） | 4.2 MovementOfGoods |
| 9 | GT | Guia de transporte | 运输单 | **已有**（[`fiscal-gt.zh.md`](fiscal-gt.zh.md) + 用途文 §9；AT test 已通） | 4.2 |

### 1.2 P0 总原则（拍板）

1. **销售税票只有 FT / FS / FR**；NC / ND 改税基；RG / PF / GR / GT **不能**替代销售税票。  
2. **堂食 / 账单同步主路径**仍直接开 FS 或 FT；P0 **不**在结账流强制插入 PF / GR / GT / RG。  
3. **硬关联**（无原票不可开）：NC / ND → FT|FS|FR；RG → **仅 FT**（P0）。  
4. **软关联**（可选）：真票 → PF；FT → GR。  
5. **无销售关联**：GT（调拨可永远无 FT）。  
6. **金额**：仅 NC / ND / RG 须与原销售票余额对齐；PF / CM 的真票合计不得超过原单（可少开、分次开）；GR / GT **不要求**与 FT/FS 数字相等。  
7. **新增票开发顺序（定法）：** `RG` → `PF` → `GR` → `GT`（GT 须先有 AT 运输通信方案，否则不做）。

### 1.3 关联总图

```text
PF ──(可选)──► FT / FS / FR ──(强制)──► NC / ND
                     │
                     └──(强制, 仅 FT)──► RG

GR ──(可选)──► FT
GT ──(通常无)──► （可无销售票）
```

### 1.4 测试写法约定

每个场景含：

| 项 | 含义 |
|----|------|
| **前置** | 系列、原票、权限等 |
| **步骤** | 操作顺序 |
| **期望** | 状态、金额、错误码、票面/SAF-T |
| **类型** | 正路径 / 负路径 / 边界 |

自动化优先挂现有脚本风格（`scripts/fiscal-*-regression.mjs` + `go test ./internal/fiscal/...`）；九种均有回归脚本（`fiscal-{rg,pf,gr,gt}-regression.mjs` 等）。需真界面 / 真 AT 的场景按 `.claude/skills/interactive-scenario-test` 互动执行。

---

## 2. FT — Fatura（正式发票）

### 2.1 使用场景

- B2B、要完整购方资料、超 FS 限额、或需挂账后收款。  
- 账单同步可选 FT；手工开票可选 FT。

### 2.2 规则摘要

| 项 | 定法 |
|----|------|
| 系列 | 独立 ACTIVE `FT` 系列 |
| 默认结账 | 否（产品默认 FS） |
| 可被 | NC / ND 调整；未来 RG 收款（仅 FT） |
| 可选引用 | 未来 PF、GR |

### 2.3 测试场景

| ID | 类型 | 前置 | 步骤 | 期望 |
|----|------|------|------|------|
| FT-01 | 正 | FT 系列 ACTIVE | 手工开 FT，购方含 NIF | 签发 SIGNED；票号 `FT …/n`；打印 ORIGINAL；有 ATCUD/Hash/QR |
| FT-02 | 正 | 账单草稿 | 分单/整桌选 FT 签发 | 同 FT-01；草稿消账；不可重复开同 scope |
| FT-03 | 正 | 已签 FT | 重打 | 新打印任务；Hash/ATCUD **不变** |
| FT-04 | 负 | 无 FT 系列 | 尝试签发 | 失败，稳定错误（系列缺失） |
| FT-05 | 正 | 同 request_id | 重复提交签发 | 幂等，不双开 |
| FT-05b | 反 | 已签发的 request_id | 改内容、单据类型或关联单据后再提交（FT/FS/FR/PF/GR/GT） | `idempotency_conflict`，不开新单、GR/GT 不再报 AT |
| FT-06 | 边界 | 有 PF | 开 FT 时引用 PF | 可选成功；金额可少于 PF，不能超过（见 PF-04） |
| FT-07 | 边界 | 有同一购方 GR | 开 FT 引用 1..N 张 GR | 可选成功；金额不必轧平（见 GR-04、GR-11） |
| FT-08 | 正 | — | 散客开 FT（NIF 空） | **允许**（消费者 NIF 可选，CIVA art. 36）；SAF-T 用 `999999990` |
| FT-09 | UI | FS 已选 | 填有效 NIF | 自动升 FT；已选 FT 时清空 NIF **不**降回 FS；改付款方式不影响类型；FR/PF/GR/GT 不受影响 |

**回归锚点（已有）：** `fiscal-local-regression.mjs`、`fiscal-manual-ft-regression.mjs`、`go test ./internal/fiscal/service -run Ticket`、`fiscal-reprint-regression.mjs`。

---

## 3. FS — Fatura simplificada（简化发票）

### 3.1 使用场景

- 餐厅/零售堂食、当场付款、金额在简化票限额内。  
- **产品默认**销售类型；账单同步默认 FS。

### 3.2 规则摘要

| 项 | 定法 |
|----|------|
| 系列 | 独立 ACTIVE `FS` |
| 账单同步 | 允许 FT / FS；**不允许 FR** |
| 不可当 | 运输单（法规）；P0 不做「FS 兼 GT」 |
| 可被 | NC / ND；**P0 RG 不挂 FS** |

### 3.3 测试场景

| ID | 类型 | 前置 | 步骤 | 期望 |
|----|------|------|------|------|
| FS-01 | 正 | FS 系列 ACTIVE | 不选类型直接手工开票 | 签发为 **FS** |
| FS-02 | 正 | 账单草稿 | 默认可开票类型签发 | FS；打印与 ATCUD 正常 |
| FS-03 | 正 | 已签 FS | NC 全额冲销 | 原票 CREDITED_FULL；NC 引用正确 |
| FS-04 | 正 | 已签 FS | ND 借记 | 原票 DEBITED_*；ND 引用正确 |
| FS-05 | 负 | （未来 RG 落地后） | 对 FS 开 RG | **拒绝**（P0 仅 FT） |
| FS-06 | UI | Admin | 账单分单类型下拉 | 仅 FT、FS；无 FR |
| FS-07 | 边界 | 餐馆 | FS 净额 €100.00 / €100.01 | FS / 改开 FT |
| FS-08 | 边界 | 零售，未填 NIF | FS 净额 €1000.00 / €1000.01 | FS / 改开 FT |
| FS-09 | 边界 | 零售，买方有 NIF | FS 净额 €100.01（经 API） | 改开 FT |

**回归锚点（已有）：** `fiscal-m6-regression.mjs`、`fiscal-d62-cert-regression.mjs`、手测 [`fiscal-m6-manual-uat.zh.md`](fiscal-m6-manual-uat.zh.md) H1。

---

## 4. FR — Fatura-recibo（发票-收据）

### 4.1 使用场景

- 开票当日全额收讫，一张票同时表示销售+收款。  
- **仅**手工 / Local API；**账单同步不可选 FR**。

### 4.2 规则摘要

| 项 | 定法 |
|----|------|
| 系列 | 独立 `FR`；`fr_series_ok` **不**阻塞 `ready_to_issue` |
| 与 RG | 互斥语义：已 FR **不应**再开 RG |
| 可被 | NC / ND |

### 4.3 测试场景

| ID | 类型 | 前置 | 步骤 | 期望 |
|----|------|------|------|------|
| FR-01 | 正 | FR 系列 ACTIVE | 手工选 FR 签发 | SIGNED；票号 FR 前缀；进 SAF-T InvoiceType=FR |
| FR-02 | 负 | 账单同步 | document_type=FR | API 拒绝（仅 FT/FS） |
| FR-03 | 正 | 无 FR 系列 | 仅开 FT/FS | `ready_to_issue` 仍可为真 |
| FR-04 | 正 | 已签 FR | NC / ND | 与 FT/FS 相同可调整 |
| FR-05 | 负 | （未来 RG） | 对 FR 开 RG | **拒绝** |
| FR-06 | UI | Admin | 手工下拉 | 可见 FR；发票列表有 FR Tab |

**回归锚点（已有）：** `fiscal-m6-regression.mjs`、`fiscal-d62-cert-regression.mjs`。

---

## 5. NC — Nota de crédito（冲销）

### 5.1 使用场景

- 退菜、退货、折扣、开错需冲减已签销售票。

### 5.2 规则摘要

| 项 | 定法 |
|----|------|
| 原票 | **必须** FT / FS / FR |
| 金额 | ≤ 行/票剩余可冲额度；全额或部分 |
| 系列 | 独立 `NC` |
| 权限 | `can_issue_nc` |

### 5.3 测试场景

| ID | 类型 | 前置 | 步骤 | 期望 |
|----|------|------|------|------|
| NC-01 | 正 | 已签 FT | 全额 NC | 原票 CREDITED_FULL；NC 含原票引用+原因；打印 |
| NC-02 | 正 | 已签 FS | 部分 NC（按行） | CREDITED_PARTIAL；剩余可继续冲 |
| NC-03 | 正 | 已签 FR | NC | 同 NC-01/02 |
| NC-04 | 负 | 无可冲余额 | 再开 NC | 失败（超额/不允许） |
| NC-05 | 负 | 无 NC 系列 | 开 NC | series_missing 类错误 |
| NC-06 | 负 | 无 can_issue_nc | 开 NC | 权限拒绝 |
| NC-07 | 正 | 同月 FT+NC | 导出 SAF-T | 两者均在；NC References 正确 |
| NC-08 | 幂等 | 同 request_id | 重复 NC | 不双开 |

**回归锚点（已有）：** `fiscal-m3-regression.mjs`、[`fiscal-m3-nc.zh.md`](fiscal-m3-nc.zh.md)、`fiscal-m5-regression.mjs`。

---

## 6. ND — Nota de débito（借记）

### 6.1 使用场景

- 原票少收、需补加金额（服务费漏收等）。

### 6.2 规则摘要

| 项 | 定法 |
|----|------|
| 原票 | **必须** FT / FS / FR |
| 金额上限 | P0：**不以**原票 gross 为天花板（可继续借记）；见 [`fiscal-m6-fs-fr-nd.zh.md`](fiscal-m6-fs-fr-nd.zh.md) |
| 系列 | 独立 `ND` |
| 权限 | 复用 `can_issue_nc` |

### 6.3 测试场景

| ID | 类型 | 前置 | 步骤 | 期望 |
|----|------|------|------|------|
| ND-01 | 正 | 已签 FT | 全额 ND（按产品「全额借记」语义） | ND 签发；原票 debited 累加；状态 DEBITED_PARTIAL |
| ND-02 | 正 | 已签 FS | 部分按行 ND | 行引用正确；可再次 ND |
| ND-03 | 正 | 已签 FR | ND | 同可调整原票白名单 |
| ND-04 | 正 | 已 ND 一次 | 再 ND 且金额 > 原票 gross | 先提示金额超过原票（`debit_over_original`），确认后开出 |
| ND-05 | 负 | 无 ND 系列 | 开 ND | series_missing |
| ND-06 | 负 | 无权限 | 开 ND | 拒绝 |
| ND-07 | 正 | 同月含 ND | SAF-T | InvoiceType=ND + 行引用 |
| ND-08 | UI | Admin | 与 NC 同一调整入口 | 默认按行；详情回链原票 |

**回归锚点（已有）：** `fiscal-m6-regression.mjs`、store `issue_m6_test.go`。

---

## 7. RG — Recibo（收款收据）【已有 · 权威 [`fiscal-rg.zh.md`](fiscal-rg.zh.md)】

### 7.1 使用场景

- 已开 **FT** 挂账，客户事后付款 → 开 RG 证明收款。  
- **不是**发票；不改变销售额/VAT。

### 7.2 P0 规则（拍板）

| 项 | 定法 |
|----|------|
| 原票 | **必须** ≥1 张已签 **FT** |
| 禁止原票 | FS、FR（FR 已表示收讫） |
| 金额 | 必填；单次 ≤ 该 FT **未收余额**；允许多张 RG 分期 |
| 与 NC | 冲销后按剩余应收计算；应收为 0 则不可再 RG |
| 系列 | 独立 `RG` |
| SAF-T | 4.4，`PaymentType=RG` |
| 入口 | FT 详情「登记收款」；不进堂食默认结账 |

### 7.3 测试场景

| ID | 类型 | 前置 | 步骤 | 期望 |
|----|------|------|------|------|
| RG-01 | 正 | FT €100，未收款 | 开 RG €100 | RG SIGNED；FT 未收余额 0；SAF-T 含 RG |
| RG-02 | 正 | FT €100 | RG €40 再 RG €60 | 两张 RG；余额 0；累计=100 |
| RG-03 | 负 | FT €100，已收 €100 | 再 RG €1 | 失败（超额） |
| RG-04 | 负 | 仅有 FS | 开 RG | 失败（原票类型非法） |
| RG-05 | 负 | 仅有 FR | 开 RG | 失败 |
| RG-06 | 负 | 无原票 | 裸开 RG | 失败 |
| RG-07 | 正 | FT €100，NC 冲 €30 | 开 RG | 最多可收 €70；收 €71 失败 |
| RG-08 | 负 | 无 RG 系列 | 开 RG | series_missing |
| RG-09 | 幂等 | 同 request_id | 重复 | 不双开 |
| RG-10 | UI | Admin | FT 详情 | 有收款入口；FS/FR 详情无此入口（或禁用） |
| RG-11 | 打印 | RG-01 | 出纸 | 票面标明收据/关联 FT 号；非「Fatura」税票文案 |
| RG-12 | 正 | 挂账 FT | 两次同金额同付款方式部分收款（不同 request_id） | 两张收据，未收余额扣两次 |

**落地后回归（建议名）：** `scripts/fiscal-rg-regression.mjs`。

---

## 8. PF — Fatura pró-forma（形式发票）【已有 · 权威 [`fiscal-pf.zh.md`](fiscal-pf.zh.md)】

### 8.1 使用场景

- 宴会/企业询价：先报价，确认后再开 FT/FS/FR。  
- **非正式发票**；可不转真票。

### 8.2 P0 规则（摘要；细节以权威文为准）

| 项 | 定法 |
|----|------|
| 金额 | 有；与最终真票 **不必**相等 |
| 转真票 | **可选**；1 PF→多真票；1 真票→最多 1 PF；FT/FS/**FR** 挂上即 PF=`F` |
| 强制 | 无 PF 也可直接开真票；签后禁补挂/解挂 |
| 系列 | 独立 `PF`；无 PF 系列不挡 `ready_to_issue` |
| SAF-T | 4.3，`WorkType=PF`；`WorkStatus` N/A/F |
| 票面 | 必须可见 **Pró-forma** + 非发票句 |
| 入口 | 仅手工；不计入销售营收 |

### 8.3 测试场景

| ID | 类型 | 前置 | 步骤 | 期望 |
|----|------|------|------|------|
| PF-01 | 正 | PF 系列 | 开 PF €800 | 签发成功；票面非发票；不进 SalesInvoices |
| PF-02 | 正 | 已有 PF | 客户取消，不转真票 | PF 保持未开票；系统允许 |
| PF-03 | 正 | PF €800 | 开 FS €800，引用该 PF | 真票成功；PF 状态可标已开票 |
| PF-04 | 负 / 正 | PF €800 | 开 FT €920；再开 FT €720，都引用该 PF | €920 被拒（超过剩余）；€720 成功 |
| PF-05 | 正 | 无 PF | 直接开 FS | 成功（无强制前置） |
| PF-06 | 负 | 无 PF 系列 | 开 PF | series_missing |
| PF-07 | 负 | 误把 PF 当税票申报唯一依据 | （流程/培训） | 产品不提供「仅用 PF 完成结账报税」路径 |
| PF-08 | UI | 开真票 | 可选挂 PF | 不选也能签发 |
| PF-11 | UI | PF 含 13% / 6% 行 | PF 详情「开真票」 | 进入新单页，按原明细（数量、含税单价、税率）与购方预填，自动挂 PF（2026-11-03 前为白屏且税率固定 23%） |
| PF-09 | SAF-T | 仅 PF、未转 | 月导 | WorkingDocuments 有 PF；SalesInvoices 无对应假发票 |
| PF-10 | 打印 | PF-01 | 出纸 | 含「Pró-forma」；无误导为 Fatura 的主标题 |

**落地后回归（建议名）：** `scripts/fiscal-pf-regression.mjs`。

---

## 9. GR — Guia de remessa（发货单）【已有 · AT test 已通】

### 9.1 使用场景

- 批发/送货：先交货开 GR，后开 FT（可多张 GR 汇总一张 FT）。  
- 堂食 **不使用** GR。

### 9.2 P0 规则（拍板）

用途/当事人/开具步骤权威见 [`fiscal-doc-types-usage.zh.md`](fiscal-doc-types-usage.zh.md) §8。

| 项 | 定法 |
|----|------|
| 金额 | 可有；与后续 FT **不必**相等、不必一张对一张 |
| 开 FT | **可选**引用 1..N 张 GR（在开 FT 时选挂） |
| 一张 GR 多张 FT | **允许**（部分开票） |
| 未开 FT | **允许**；可提供「未开票 GR」列表提醒，**不**自动开 FT |
| 作废 | **仅未挂真票**可作废；已挂 FT 禁止作废 |
| 全局运输单 | **P0 不做** |
| 系列 | 独立 `GR` |
| SAF-T | 4.2，`MovementType=GR` |
| 退货 | P0 仍用 **NC** 冲 FT；不做 GD |
| AT 运输实时通信 | **签发前必须成功**（见 [`fiscal-gr.zh.md`](fiscal-gr.zh.md) §7） |

### 9.3 测试场景

| ID | 类型 | 前置 | 步骤 | 期望 |
|----|------|------|------|------|
| GR-01 | 正 | GR 系列 | 开 GR €500（含行项目） | 签发；进 MovementOfGoods |
| GR-02 | 正 | GR €300 + GR €200 | 月末开一张 FT €500，引用两张 GR | FT 成功；引用可选落库 |
| GR-03 | 正 | GR €500 | 开 FT €520（加运费） | **允许**；以 FT 为准 |
| GR-04 | 正 | GR €500 | 先 FT €200（部分开票） | **允许**；再开 FT 挂同一 GR 时先列出已开发票和金额，确认后开出（`delivery_already_invoiced`） |
| GR-05 | 正 | 有 GR 未开 FT | 跨月末仍未开 FT | GR 仍有效；提醒列表可见；**不**自动作废 |
| GR-06 | 正 | 无 GR | 直接开 FT | 成功 |
| GR-07 | 负 | 无 GR 系列 | 开 GR | series_missing |
| GR-08 | UI | 堂食结账 | — | **无**强制选 GR 步骤 |
| GR-09 | UI | 开 FT，购方 NIF 有效 | 展开「该客户有 N 张可挂发货单」 | 只列该 NIF 的 `N`/`F` GR；多选 1..N；可不选；无 NIF 时只提示不列 |
| GR-10 | 混用 | GR 交货后退货 | 已开 FT 则 NC；未开 FT | 未挂真票可作废 GR；已挂则禁作废（`annul_not_allowed`）、退货走 NC |
| GR-11 | 负 | 开 FT | 改购方 NIF | 已挂的他人 GR 被移除；列表换成新购方的 GR |
| GR-12 | 正 | GR `N`/`F` | GR 详情「开发票」 | 新单按 GR 原明细与收货方预填，票种 FT，默认挂本 GR（可移除）；散客 GR 只能经此挂 |
| GR-13 | 负 | 非纳税人收货方 | 名称空或 `Consumidor Final` | `recipient_name_required`，签发前拦截，不通信 AT |
| GR-14 | 负 | AT 拒绝 | 签发（如收货方 NIF 在 AT 不存在） | 「税务局（AT）拒绝，单据状态未变：<AT 原文>」；零单据行、不占号 |
| GR-15 | 正 | 装 / 卸货地手填 | 签发 | 报文 `AddressFrom` / `AddressTo` 为手填值；省略时 = 门店 / 收货地址 |

**GR-04 / GR-10：** 已于用途文 §8.4 拍板。

**落地后回归（建议名）：** `scripts/fiscal-gr-regression.mjs`。

---

## 10. GT — Guia de transporte（运输单）【已有 · AT test 已通】

> **权威设计：** [`fiscal-gt.zh.md`](fiscal-gt.zh.md)

### 10.1 使用场景

- 货在途合规（仓→店、店→店、外送需独立运输单）。  
- **调拨可永远无 FT**。

### 10.2 P0 规则（拍板）

用途/当事人/开具步骤权威见 [`fiscal-doc-types-usage.zh.md`](fiscal-doc-types-usage.zh.md) §9 + [`fiscal-gt.zh.md`](fiscal-gt.zh.md)。

| 项 | 定法 |
|----|------|
| 与销售票 | **无强制关联** |
| 必填 | 品名/数量、收货地址、开始运输时间、`movement_purpose`；装货地 / 卸货地可省略（= 门店 / 收货地址，报文三者齐全） |
| 金额 | 非验收重点 |
| 时点 | **上路前**签发；默认禁止「已上路补开」 |
| AT 通信 | mock / AT test 均已实现；签发前必须成功（失败整单失败、不占号） |
| 全局运输单 | **P0 不做** |
| 系列 | 独立 `GT` |
| 状态 | 仅 `N` / `A`（无 `F`） |
| 作废 | `N`→`A` 允许（须 reason）；mock 不按开运时刻拒 |
| 调拨地址 | 装卸可相同（不硬拦） |
| SAF-T | 4.2，`MovementType=GT` |
| FS 兼运输单 | **禁止** |

### 10.3 测试场景

| ID | 类型 | 前置 | 步骤 | 期望 |
|----|------|------|------|------|
| GT-01 | 正 | GT 系列 + AT 通信可用 | 上路前开 GT | 签发；获 AT 文档码（或约定成功回执）；可打印 |
| GT-02 | 正 | 店间调拨 | 仅 GT，不开 FT | **允许**；无销售票 |
| GT-03 | 正 | 外送 | GT + 另开 FS | 两张独立；无强制父子引用 |
| GT-04 | 负 | AT 通信失败 / 拒绝 | 开 GT | 单据保留、占号、不打印；`at_status` = `pending` / `rejected` / `number_taken`，见 [`2026-12-30-transport-offline.md`](test-scenarios/2026-12-30-transport-offline.md) |
| GT-05 | 负 | 收货地址不完整 / 邮编非 `NNNN-NNN` | 开 GT | `transport_address_incomplete`，定位到出错字段；装 / 卸货地全空 = 默认，不报错 |
| GT-06 | 负 | 开运时间早于现在 | 签发 | `movement_start_past`；用户未改过的默认时间在签发时自动顺延到现在 + 1 分钟 |
| GT-09 | 负 | 调拨 | NIF ≠ 本店 | `transfer_nif_not_store`，签发前拦截 |
| GT-10 | 负 | 外送 | NIF = 本店 | `customer_nif_is_store`（提示改选调拨），签发前拦截 |
| GT-11 | UI | 调拨已预填本店 | 切票种或改外送 | 购方回到空（散客）；用户改过的值保留 |
| GT-07 | 负 | 试图用 FS 当 GT | — | 产品无此能力 |
| GT-08 | SAF-T | 仅调拨 GT | 月导 | MovementOfGoods 有 GT；无对应假 FT |

**落地状态：** mock T1–T4 完成；live（A2）2026-11-03 在 AT test 走通。

**落地后回归（建议名）：** `scripts/fiscal-gt-regression.mjs`（含通信 mock）。

---

## 11. 跨类型矩阵（验收速查）

### 11.1 谁可以挂谁

| 子单据 | 合法原件 / 前置 | 强制？ | 金额对齐？ |
|--------|-----------------|--------|------------|
| NC | FT / FS / FR | 是 | 是（≤ 可冲余额） |
| ND | FT / FS / FR | 是 | 行引用；累计超过原票要确认 |
| RG | **仅 FT** | 是 | 是（≤ 未收） |
| 真票引用 PF | PF | 否 | 否 |
| FT 引用 GR | GR | 否 | 否 |
| GT | — | — | — |

### 11.2 堂食主路径不得出现的步骤

| 步骤 | P0 |
|------|-----|
| 结账强制 PF | 否 |
| 结账强制 GR / GT | 否 |
| 结账开 RG | 否 |
| 默认真票 | **FS** |

### 11.3 顺序开发与依赖

| 顺序 | 类型 | 依赖 | 阻塞条件 |
|------|------|------|----------|
| 1 | RG | 已有 FT、NC 余额语义 | 无 |
| 2 | PF | 已有 FT/FS/FR 签发；权威 [`fiscal-pf.zh.md`](fiscal-pf.zh.md) | 无 |
| 3 | GR | 已有 FT；可选引用 | GR-04/10 须先拍板 |
| 4 | GT | AT 运输通信方案 | **无方案则跳过** |

---

### 11.4 销售票作废与更正（权威 [`fiscal-annul-and-correct.zh.md`](fiscal-annul-and-correct.zh.md)）

| ID | 类型 | 操作 | 预期 |
|----|------|------|------|
| AN-01 | 正 | 作废 FT / FS / FR，填原因 | 状态 `A`，不计营业额，下一张号码接着排 |
| AN-02 | 负 | 不填原因；没权限；已有 NC/ND；对 NC 作废 | 都拒绝，单据不变 |
| AN-03 | 正 | 改 NIF 后更正并重开（有两张 RG） | 原票和 RG 为 `A`，新票和新 RG 金额相同 |
| AN-04 | 负 | NIF 和名称都没改 | `correction_no_change` |
| AN-05 | 关联 | 来自 PF + GR 的票：更正，再作废 | 先都为 `F` 且只挂新票，后都回 `N` |
| AN-06 | 餐厅 | 更正后重发同一票据 | 返回新票，不多开 |

---

## 12. 与现有文档的关系

| 文档 | 关系 |
|------|------|
| [`fiscal-doc-types-usage.zh.md`](fiscal-doc-types-usage.zh.md) | **用途 / 当事人 / 开具方法**权威合订 |
| [`fiscal-dev-plan.zh.md`](fiscal-dev-plan.zh.md) | 工程里程碑；新增票种须立项后再改计划表 |
| [`fiscal-m3-nc.zh.md`](fiscal-m3-nc.zh.md) | NC 实现权威 |
| [`fiscal-m6-fs-fr-nd.zh.md`](fiscal-m6-fs-fr-nd.zh.md) | FS/FR/ND 实现权威 |
| [`fiscal-rg.zh.md`](fiscal-rg.zh.md) | RG 实现权威 |
| [`fiscal-pf.zh.md`](fiscal-pf.zh.md) | PF 实现权威 |
| [`fiscal-gr.zh.md`](fiscal-gr.zh.md) | GR 实现权威 |
| [`fiscal-gt.zh.md`](fiscal-gt.zh.md) | GT 实现权威 |
| [`fiscal-m5-saft.zh.md`](fiscal-m5-saft.zh.md) | SAF-T；新类型落地须扩展导出范围 |
| [`fiscal-m6-manual-uat.zh.md`](fiscal-m6-manual-uat.zh.md) | 已有类型手测 |
| [`fiscal-certification-checklist.zh.md`](fiscal-certification-checklist.zh.md) | 认证项；新类型不自动纳入除非认证范围变更 |

---

## 13. 修订记录

| 日期 | 说明 |
|------|------|
| 2026-09-24 | 初稿：9 种单据场景 + 测试 ID；新增 RG→PF→GR→GT 顺序与关联定法 |
| 2026-09-30 | PF 权威改挂 [`fiscal-pf.zh.md`](fiscal-pf.zh.md)；抬头更正 RG 已落地 / PF 定稿未做 |
| 2026-10-15 | 用途/开具改挂 [`fiscal-doc-types-usage.zh.md`](fiscal-doc-types-usage.zh.md)；PF 标已有；GR-04/10 与全局单 P0 对齐用途文 |
| 2026-10-15 | GR 实现挂 [`fiscal-gr.zh.md`](fiscal-gr.zh.md)；通信改「签发前必须」 |
| 2026-11-03 | GR/GT 标已有（AT test 已通）；FT-08/09、PF-11、GR-11…15、GT-09…11 新增；GR-09 改同一购方；GT-04…06 按现行为定稿 |
