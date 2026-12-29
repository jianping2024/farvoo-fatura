# RG：收款收据（Recibo）

> **状态：定稿**  
> **权威：是**（RG 行为与 API；库列以本文 + [`fiscal-sqlite-schema.zh.md`](fiscal-sqlite-schema.zh.md) + `migrations/012_rg_receipt.sql` 为准）  
> **对应实现：** `store.IssueRG`、`service.IssueReceipt`、`POST .../receipts`、Admin FT「登记收款」  
> **测试场景：** [`fiscal-doc-type-test-scenarios.zh.md`](fiscal-doc-type-test-scenarios.zh.md) §7  
> **计划顺序：** RG → PF → GR → GT

## 1. 目标

对已签发票连同它的**借记单**开具 **RG**，证明事后收款；独立 RG 系列与 Hash 链；打印逐行写明收的是哪张单；幂等；原票 `received_gross_total` 与未收余额正确。

## 2. 非目标

| 项 | 说明 |
|----|------|
| RC（IVA de caixa） | 不做 |
| 对 FS / FR 本身的金额开 RG | 禁止（开票时已付清）；只能收后来借记单加的钱 |
| 无原票裸收据 | 禁止 |
| PF / GR / GT | 后续里程碑 |
| 用 RG 替代 FR | 禁止 |

## 3. P0 定法

| 项 | 定法 |
|----|------|
| 可收原票 | FT；开过借记单的 FS / FR（`domain.CanReceive`） |
| 原票状态 | 未作废即可；应收为 0 则拒绝 |
| 借记单付款方式 | 一律 `ACCOUNT`：借记单本身不代表已收款，收款由 RG 证明 |
| 收款顺序 | 先发票，再按先后顺序付借记单；每张单一行（Portaria 302/2016 4.4.4.14） |
| 作废借记单 | 有有效收据收了它的钱时拒绝（`annul_has_receipt`），先作废收据 |
| 挂账识别 | 付款方式 **`ACCOUNT`** 不计入「开票时已结清」；其它方式计入 |
| 未收余额 | `gross + debited − credited − settled_at_issue − received_via_rg`（见 §4） |
| 金额 | 单次 RG ≤ 未收余额；允许多张分期 |
| 系列 | 独立 `series.document_type = 'RG'` |
| SAF-T | 表 4.4 Payments，`PaymentType=RG`；**不**进 SalesInvoices |
| 权限 | 已登录可开票操作员（与 IssueDocument 同；不要求 `can_issue_nc`） |
| 入口 | FT 详情「登记收款」+ `POST /local/v1/fiscal-documents/{id}/receipts` |

## 4. 未收余额（唯一算法）

```text
settled_at_issue = Σ invoice_payments.amount WHERE method ≠ ACCOUNT
received_via_rg  = invoices.received_gross_total   （IssueRG 事务内累加）
credited         = invoices.credited_gross_total
debited          = invoices.debited_gross_total
receivable       = max(0, gross + debited − credited − settled_at_issue − received_via_rg)
```

读者唯一：`store.ReceiptRemainingForInvoice`（同时给出每张单各欠多少）。冲销金额不超过借记金额时，视为冲掉借记，发票仍欠全额；超过时算在发票上。  
写入原票 `received_gross_total` 唯一：`store.IssueRG` 事务内 UPDATE。

## 5. 唯一写路径

```text
Admin UI / Local API
  → service.IssueReceipt（唯一编排）
    → store.IssueRG（唯一 SQLite 事务）
```

| 层 | 唯一入口 | 禁止 |
|----|----------|------|
| 编排 | `service.IssueReceipt` | handler / IssueFT 内联插 RG |
| 持久化 | `store.IssueRG` | 第二套 INSERT invoices for RG |
| 原票引用 | `invoice_receipt_references` | 复用 `invoice_line_references` 冒充 |
| 未收余额 | `ReceiptRemainingForInvoice` | 第二套公式 |
| 打印 | `print.BuildPayload` + `RenderESCPOS` | handler 拼 ESC/POS |

## 6. API

### `POST /local/v1/fiscal-documents/{documentId}/receipts`

Path：`documentId` = 原发票（FT / FS / FR）`invoices.id`，不是借记单。

| 字段 | 必填 | 说明 |
|------|------|------|
| request_id | 是 | 幂等键，也是**唯一**去重依据：同编号同内容返回原收据，同编号不同内容 → `idempotency_conflict`；同金额同方式再收一次用新编号，出新收据。Admin 每次打开收款窗口生成一次 |
| operator_id | 是（会话） | |
| station_id | 否 | |
| amount | 条件 | `receive_full=false` 时必填；正数 money |
| receive_full | 否 | `true` = 收剩余全部未收 |
| payment_method | 否 | 默认 CASH；**禁止 ACCOUNT**（收据本身是实收） |
| reason | 否 | 备注；空则默认 `Recibo` |

**错误码：** `not_found`、`validation_failed`、`receipt_not_allowed`、`receipt_amount_exceeded`、`series_missing`、`idempotency_conflict`。

## 7. 库表

见 `migrations/012_rg_receipt.sql`：

- `invoices.received_gross_total`
- `invoice_receipt_references`（`032_receipt_lines.sql`）：每张收据每付一张单一行；`original_invoice_id` = 所属发票，`paid_invoice_id` = 实际付的发票或借记单

## 8. 回归

- `go test ./internal/fiscal/store/ ./internal/fiscal/service/ ./internal/fiscal/saft/ ./internal/fiscal/print/ ...`
- `node scripts/fiscal-rg-regression.mjs`

## 9. 修订

| 日期 | 说明 |
|------|------|
| 2026-09-24 | 初稿定稿并落地 |
| 2026-12-25 | 去重只按 request_id，不再按金额与付款方式 |
| 2026-12-29 | 收据可收借记单的钱；余额加上借记金额；一张收据可写多张单 |
