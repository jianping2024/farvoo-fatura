# 餐厅结账票据开票（CheckoutInvoiceTicket 第 2 版）

> **状态：定稿**  
> **权威：是**（本仓接收与开票规则）；票据字段以 restaurant-ordering `apps/web/src/lib/checkout-invoice-ticket.ts` 的类型为准，设计背景见该仓 `docs/technical/checkout-invoice-ticket-plan.zh.md`  
> **对应实现：** `billsync.ParseJob` / `Ticket.Sale`；`service.ProcessBillSyncJob`；`billsync.Puller`

---

## 1. 一句话

一次收款 = 一份票据 = 最多一张发票。餐厅算好每行的原价、优惠和实付，发票程序**只核对，不改数**；对不上就拒绝并写明原因。

## 2. 流程

```text
餐厅云端 bill_sync_jobs
  → Puller 拉取 → ProcessBillSyncJob
       ├─ 有 reprint_document_id → ReprintDocument（不出新号）
       ├─ contract_version ≠ 2  → 拒绝 unsupported_contract
       ├─ 该 ticket_id 已开过   → 返回原票，不看新内容，也不再开
       └─ 核对 → IssueDocument → 出纸 → 更新商品资料
  → ack succeeded { invoice_no, document_id } 或 failed { error_code, error_message }
```

本机不存草稿：被拒绝的票据不留任何记录，修好后重发即可。

## 3. 核对规则（`Ticket.Sale`）

| 项 | 规则 |
|----|------|
| 单据类型 | 必须写明 `FT`、`FS` 或 `CM`（预结单），发票程序不推断 |
| `table_session_ids` | 这一餐的 table session，第一个是当前桌，其余是并进来的，最多 100 个。`CM` 必填；发票可选，用来写明来自哪些预结单 |
| `CM` | 不得带付款；规则见 [`fiscal-consulta-de-mesa.zh.md`](fiscal-consulta-de-mesa.zh.md) |
| `item_code`、`vat_rate`、名称 | 缺了就拒绝，一次列出所有缺资料的菜 |
| 税率 | 只收 0 / 6 / 13 / 23。0% 的菜要在开票端「商品」里选免税原因：第一次会先存下这个菜，再以 `invalid_vat_rate` 拒绝并列出名称；选好后重发即可。选了买方自行申报 IVA 的原因而票据没有买方 NIF，以 `validation_failed` 拒绝 |
| 税率 | 整数百分比（`13.00`）；`6.50` 这类拒绝，不四舍五入 |
| 数量 | 大于 0，最多 4 位小数 |
| 每行 | 原价 − 优惠 = 实付，三者都不能为负 |
| 数量 × 单价 | 与原价相差不超过 `0.00005 × 单价 + 0.20` |
| 合计 | 原价、优惠、实付三个合计都等于各行之和；实付合计必须大于 0 |
| 付款 | 每笔大于 0，加起来等于实付合计 |

容差的依据：数量只保留 4 位小数，误差最多 0.00005 份；分到每人的分币尾差按餐厅真实算法模拟 6000 张账单，最大 14.7 分（60 座），所以取 20 分。

税按实付金额计算，只在 `compliance.PriceLine` 一处算。

## 4. 防止重复开票

- 按 `ticket_id` 查已开的票，重发返回原票（全额退款后也一样）。
- 数据库唯一索引 `idx_invoices_ticket_sale` 兜底。

## 5. 本机默认（无人登录时）

| 项 | 定法 |
|----|------|
| 操作员 | `ListOperatorsForLogin` 第一名；没有 → `operator_required` |
| 打印档口 | `taxpayer_settings.local_default_station_id`；未设 → `station_required` |
| 终端 | `LoopbackFiscalTerminalID` |

## 6. 错误码

`unsupported_contract`、`validation_failed`、`empty_item_code`、`invalid_vat_rate`、`item_code_conflict`、`saft_text_invalid`、`station_required`、`operator_required`、`persist_failed`、`clock_unverified`（主机日期或时间待核对，店员可以自己处理，所以原样返回，不并入 `validation_failed`）、`clock_rollback`、`series_missing`，以及开票本身的错误码（如系列未激活）。
