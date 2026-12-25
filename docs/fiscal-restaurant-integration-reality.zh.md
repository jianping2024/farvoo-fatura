# Restaurant ↔ Fiscal Agent 实际开票调用口径

> **核实日期：** 2026-12-25  
> **核实来源：** `restaurant-ordering/apps/web/src/` 与 `farvoo-fatura/apps/fiscal-agent/` 现网代码（非旧文档假设）

## 1. 结论（统一口径）

1. **`restaurant-ordering` 目前不直连本地 `/local/v1/fiscal-documents`。**
2. **「打印发票」和「重打发票」目前唯一在跑的通道是云端 `bill_sync_jobs` 队列：**
   - `auto_issue: true` → 自动开票并出纸；
   - `reprint_document_id` → 仅重打已签发单据，不重签。
3. **「纯草稿同步（不开票）」和「Agent 本机按菜分单工作台（`allocation`）」在 `restaurant-ordering` 侧已不再使用：**
   - `POST /api/restaurants/[slug]/bill-syncs` 会直接拒绝既没有 `auto_issue: true` 也没有 `reprint_document_id` 的请求（返回 `400 auto_issue_or_reprint_required`）。
4. **后续任何清理都必须遵守：**
   - **不能删**：`bill_sync_jobs` 拉取/ack、`billsync.Puller`、`auto_issue`、`reprint_document_id` 及其背后的 `IssueFromBillDraft`（除非 `restaurant-ordering` 先完成改接本地 HTTP API 并上线验证）。
   - **可以安全删**：只服务于“本机手工按菜分单”的 UI 与接口（`admin/index.html` 的 `view-bill-split`、`PUT /local/v1/bill-drafts/{id}/allocation` 及对应分单编辑逻辑）。

## 2. 实际调用链路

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
       ├─ billsync.PullAndIngest → service.IngestBillSyncJob
       │    ├─ reprint_document_id → ReprintDocument（不出新号）
       │    └─ auto_issue=true → UpsertBillDraftOpen → IssueFromBillDraft → 出纸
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
- `internal/fiscal/billsync/ingest.go`、`internal/fiscal/service/bill_sync_auto_issue.go`（消费与自动开票/重打）
- `internal/fiscal/store/bill_drafts.go`（`auto_issue` 流程目前仍落 `bill_sync_drafts` 再调 `IssueFromBillDraft`）
