# M6：FS / FR / ND + 认证扫尾（D6.1）

> **状态：定稿**  
> **权威：是**（M6 D6.1 行为与 API；库列仍以 [`fiscal-sqlite-schema.zh.md`](fiscal-sqlite-schema.zh.md) + `migrations/*.sql` 为准）  
> **对应实现：** M6 D6.1 已落地（`IssueDocument` FT/FS/FR、`store.IssueND`、`service.IssueDebitNote`）；**0.4.34** Admin 部分借记 + ND 原票回链（与 NC 共用 `adjustModal` / `CorrectiveOriginalForDocument`）；**FR 产品化**：Admin/手工 API 可签 FR（系列可选）；账单同步仍仅 FT/FS；票号行前缀按类型（`documentNoPrefix`）  
> **计划：** [`fiscal-dev-plan.zh.md`](fiscal-dev-plan.zh.md) M6  
> **后续：** D6.2–D6.4 见 [`fiscal-m6-backup-swap.zh.md`](fiscal-m6-backup-swap.zh.md) / 认证清单（0.4.32 已完成）

## 1. 目标（D6.1）

| 项 | 定法 |
|----|------|
| FS / FR 签发 | 与 FT 同一路径：`service.IssueDocument` → `store.IssueFT`；`document_type` 可选 `FT` / `FS` / `FR`；各自 **ACTIVE** 系列 |
| 产品白名单 | 手工/Local API：`ParseSaleDocumentType` → **FT / FS / FR**；账单同步：`ParseBillSyncDocumentType` → **仅 FT / FS** |
| Admin | 手工开票下拉 + 发票列表 Tab 含 FR；设置页 **可选** 注册 FR（`fr_series_ok` **不**进 `ready_to_issue`）；分单下拉无 FR |
| 票号行前缀 | 唯一 `documentNoPrefix`：FT=`Fatura No.:`；FS/FR/NC/ND=种类名+`:`（无额外 No.） |
| ND 借记 | 唯一写路径：`service.IssueDebitNote` → `store.IssueND`；API `POST /local/v1/fiscal-documents/{id}/debit-notes` |
| 可借记原票 | **FT / FS / FR**；没作废、没全部冲销就可以；冲销单同一规则（`domain.CanCorrect`），借记和冲销互不影响 |
| 累计借记 | 原票 `debited_gross_total` 累加；任一次 ND 后状态均为 `DEBITED_PARTIAL`（已有冲销时保持 `CREDITED_PARTIAL`）（可以超过原票 gross；累计超过时返回 `debit_over_original`，操作人确认后以 `confirm_over_original: true` 重发才开出） |
| 权限 | P0 复用 `operators.can_issue_nc`（Admin 文案「NC / ND」） |
| SAF-T | 同月 **FT + NC + ND + FS + FR** 进入同一 XML；ND 行引用同 NC（`invoice_line_references`） |
| Admin ND | 与 NC **同一** `openAdjustModal`；默认 **按行**；纠正金额可大于原行/原票；详情原票回链 |
| 原票借记行 | 唯一读 `DebitLinesForInvoice` → `debited_gross_total` / `debit_lines`（无 `remaining_debit_*` 天花板） |
| ND 行构建 | 唯一 `buildNDLines`（禁止再走 `buildNCLines` 剩余逻辑） |

## 2. API

### 2.1 签发 FS / FR

`POST /local/v1/fiscal-documents` 或 `POST /local/v1/fiscal-documents/manual`（`document_type`: `FS` / `FR`）。

### 2.2 借记 ND

```http
POST /local/v1/fiscal-documents/{documentId}/debit-notes
```

| 字段 | 说明 |
|------|------|
| request_id | 幂等键 |
| operator_id | 操作员 |
| station_id | 打印档口 |
| reason | 1–200 字 |
| debit_full | 全额借记 |
| lines | 部分借记行（同 NC `lines` 结构） |

错误码：`debit_not_allowed`、`debit_amount_exceeded`、`series_missing`（无 ND 系列）。

## 3. 迁移

`migrations/003_debited_gross.sql`：`invoices.debited_gross_total TEXT NOT NULL DEFAULT '0.00'`。

## 4. 回归

- `go test ./internal/fiscal/store/...`（`issue_m6_test.go`）
- `node scripts/fiscal-m6-regression.mjs`（FS/FR/ND/NC + SAF-T 五类型）

## 5. 非目标（本里程碑）

- D6.2 认证检查清单文档与自动报告
- D6.3 备份/恢复校验工具
- D6.4 换机最小流程
