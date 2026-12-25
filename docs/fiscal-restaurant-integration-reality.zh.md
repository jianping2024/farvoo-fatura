# Restaurant ↔ Fiscal Agent 实际开票调用口径

> **核实日期：** 2026-12-25  
> **核实来源：** `restaurant-ordering/apps/web/src/` 与 `farvoo-fatura/apps/fiscal-agent/` 现网代码（非旧文档假设）

## 1. 结论（统一口径）

1. **`restaurant-ordering` 目前不直连本地 `/local/v1/fiscal-documents`。**
2. **「打印发票」和「重打发票」唯一的通道是云端 `bill_sync_jobs` 队列。** 发票程序只认 `contract_version: 2` 的结账票据，或 `reprint_document_id`（仅重打，不重签）。规则见 [`fiscal-order-side-invoice-via-sync.zh.md`](fiscal-order-side-invoice-via-sync.zh.md)。
3. **本机账单草稿和按菜分单已删除（2026-12-25）。**
4. ⚠️ **餐厅端仍在发旧格式**（`auto_issue`）。餐厅端改发第 2 版之前，新版发票程序会以 `unsupported_contract` 拒绝全部开票，**不能给店里装**。

## 2. 实际调用链路（餐厅端为现状，待改发第 2 版）

```text
Restaurant 前端（结账 / 订单历史 / 已收款列表）
  └─ POST /api/restaurants/[slug]/bill-syncs
       ├─ 首次开票：enqueueBillSyncJob → public.bill_sync_jobs (payload.auto_issue = true)
       │    含 customer_nif / customer_name / payment_method / payment_lines / document_type / lines
       └─ 重打发票：enqueueBillSyncReprintJob → public.bill_sync_jobs (payload.reprint_document_id)
       └─ 纯草稿（无 auto_issue 且无 reprint_document_id）：400 auto_issue_or_reprint_required

Fiscal Agent（本机）
  └─ Realtime 订阅 bill_sync_jobs + Polling 兜底（pullBillSyncsOnce）
       ├─ GET/POST /api/print-agent/pending-bill-syncs（agentjwt 拉取）
       ├─ billsync.Puller → service.ProcessBillSyncJob
       │    ├─ reprint_document_id → ReprintDocument（不出新号）
       │    └─ contract_version=2 → 核对 → IssueDocument → 出纸
       └─ POST /api/print-agent/bill-syncs/[id]/ack（回传 invoice_no + document_id）
```

## 3. 涉及的关键文件

### `restaurant-ordering`
- `apps/web/src/app/api/restaurants/[slug]/bill-syncs/route.ts`（入队唯一入口，强制要求 `auto_issue` 或 `reprint_document_id`）
- `apps/web/src/lib/bill-sync-enqueue.ts`（写 `public.bill_sync_jobs`）
- `apps/web/src/lib/bill-sync-build-payload.ts`（组装 `payload`，含 `auto_issue: true`）
- `apps/web/src/app/api/print-agent/pending-bill-syncs/route.ts`（Agent 拉取）
- `apps/web/src/app/api/print-agent/bill-syncs/[id]/ack/route.ts`（Agent 回传结果）

### `farvoo-fatura`（`apps/fiscal-agent`）
- `bill_sync_pull.go`、`fiscal_embed.go`、`realtime.go`、`polling.go`（拉取入口）
- `internal/fiscal/billsync/ticket.go`、`internal/fiscal/service/bill_sync.go`（核对、开票、重打）
