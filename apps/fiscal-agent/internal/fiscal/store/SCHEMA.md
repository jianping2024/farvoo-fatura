# Fiscal Agent SQLite Schema（P0）速查

> **完整字段与规则**：[`docs/fiscal-sqlite-schema.zh.md`](../../../../../../docs/fiscal-sqlite-schema.zh.md)  
> **DDL**：[`migrations/001_init.sql`](migrations/001_init.sql)、[`migrations/003_print_job_station.sql`](migrations/003_print_job_station.sql)

## 原则

| 原则 | 定法 |
|------|------|
| 金额 | `TEXT` 小数串，禁止 `REAL` |
| 时间 | 库内 UTC；`InvoiceDate`/票面按 `taxpayer_settings.timezone`（默认 `Europe/Lisbon`） |
| 密钥 | **双钥**：产品 RSA（签发票）≠ 设备 TPM/DPAPI（解 wrapped）；见设计文档 §2.2 |
| 签后 | invoices / lines / 客户快照 / Hash / ATCUD / QR 不可业务 UPDATE |
| 打印 | 税务权威队列 = `local_print_jobs`；云端 `print_jobs` 仅业务热敏 |
| 票库 | **全部**已签发票仅本地 SQLite；**禁止**签发写 `sync_outbox`；对外 SAF-T 月导见 schema §1.1 |
| 商品 | `fiscal_products` 薄投影，无库存 |

## 表分组

```text
taxpayer_settings, at_credentials, signing_keys, agent_installations, operators
customers, fiscal_product_categories, fiscal_products, product_barcodes
series, invoices, invoice_lines, invoice_customer_snapshots,
  invoice_payments, invoice_line_references
idempotency_keys, local_print_jobs, print_attempts, audit_log
saft_exports
sync_outbox（DDL 保留；P0 不写入，见 schema §1.1）
fiscal_meta（at_env 印记：一库只绑一个 AT 环境，见 at_env_stamp.go）
```

## 签发同事务

idempotency → series 占号 → invoice(+lines/snapshot/payments) → ORIGINAL local_print_job → COMMIT  
打印失败不回滚税务行。

**唯一写路径：** `store.IssueFT`（经 `service.IssueDocument` / `POST /local/v1/fiscal-documents`）。禁止第二套插 FT 逻辑。

**NC 冲销唯一路径：** `service.IssueCreditNote` → `store.IssueNC`（API `POST /local/v1/fiscal-documents/{id}/credit-notes`）。原票仅 UPDATE `credited_gross_total`/`document_status`；禁止经 `IssueFT` 开 NC。

**餐厅票据唯一路径：** `billsync.Puller` → `service.ProcessBillSyncJob` → `IssueDocument`（本机不存草稿；按 `ticket_id` 去重，`idx_invoices_ticket_sale` 兜底，只算未作废的票）；含 `reprint_document_id` 时仅调 `ReprintDocument`。规则见 [`fiscal-order-side-invoice-via-sync.zh.md`](../../../../../docs/fiscal-order-side-invoice-via-sync.zh.md)。

**行金额唯一算法：** `compliance.PriceLine`（原价 − 优惠 = 实付，税按实付）；NC/ND 按比例仅 `store/corrective_lines.go`。

**备份唯一路径：** `store.BackupFiscalDB`（`VACUUM INTO`）← `service.BackupFiscalDB` / `POST /local/v1/setup/backup`。

**系列完整性唯一路径：** `store.VerifySeriesIntegrity` ← `POST /local/v1/setup/integrity/verify`（失配可 ACTIVE→FAILED）；启动时由 `store.CheckDatabase` 调用。备份、恢复、`integrity_events` 见 `docs/fiscal-m6-backup-swap.zh.md`。

**换机本机停用唯一路径：** `service.PrepareMachineSwap` →（可选 backup）→ `ClearLocalActivation` ← `POST /local/v1/setup/prepare-swap`。新机激活仍走 `ActivateFromCloud` / `ActivateFiscal`。

**REMOTE 商品同步唯一写路径：** `ProcessBillSyncJob`（开票成功后）→ `UpsertFiscalProductByCode`（不覆盖 LOCAL；餐厅改名后用另一个编码）。

**商品编码唯一规则：** `productCodeFor`（新单 `insertSaleLines` 和 `UpsertFiscalProductByCode` 都用它）；开过单据的编码不改名也不改类型，LOCAL 改动由 `UpsertLocalFiscalProduct` 拒绝（`product_name_locked`、`product_type_locked`）。

**商品类型唯一规则：** `domain.ParseProductType`（`P` 货物、`S` 服务，空 = 货物）。商品行取商品资料的类型，来源单转票带原行类型，餐厅菜品固定 `P`。

**LOCAL 商品唯一写路径：** `UpsertLocalFiscalProduct`（API `POST /local/v1/products`），条码同事务经 `setProductBarcodes`。

**开票行 EAN 唯一来源：** 新单 `insertSaleLines` → `productEAN`；NC/ND 抄原票行。导出只读 `invoice_lines.product_ean`，不读现在的商品库。

**LOCAL 客户唯一写路径：** `UpsertLocalCustomer`（API `POST /local/v1/customers`）；开票绑 `customer_id` 仅 `ensureCustomerIDTx`。

**手动 FT 唯一路径：** `catalog.BuildManualSaleSnapshot` → `service.IssueManualFT` → `IssueDocument` → `IssueFT`（API `POST /local/v1/fiscal-documents/manual`）。

**FT / FS / FR / NC / ND / RG 作废唯一路径：** `service.AnnulIssued` → `store.AnnulIssued`；**更正并重开：** `service.CorrectSale` → `store.CorrectSale`（同一事务：`annulInTx` + `issueSaleInTx` + `issueReceiptInTx`）。规则见 [`fiscal-annul-and-correct.zh.md`](../../../../../docs/fiscal-annul-and-correct.zh.md)。

**预结单（CM）唯一签发路径：** `service.IssueConsultaMesa` → `store.IssueCM`；作废 `store.AnnulCM`；发票关联仅 `linkConsultasInTx`。规则见 [`fiscal-consulta-de-mesa.zh.md`](../../../../../docs/fiscal-consulta-de-mesa.zh.md)。

**供货日期唯一决定：** `store.saleSupplyDate`（更正的原日期 → 手工填写 → 被更正发票的日期 → 最早的发货单 → 开票日）；空 = 开票日。**全额冲销后重新开票：** 关联只由 `linkCreditedSaleInTx` 写入 `invoice_correction_references`，读取走 `sourceDocumentsForSale`。

**行税率与免税原因唯一关口：** `store.lineTax` / `exemptionFor`，官方代码表仅在 `vatexemption`；餐厅商品的免税原因仅由 `SetProductTaxExemption` 写。

**重打唯一路径：** `print.ClonePayloadForReprint` → `store.CreateReprintPrintJob`（API `POST /local/v1/fiscal-documents/{id}/reprints`）。禁止重签；禁止经 `IssueFT` 插入 REPRINT 行。

## 聚合 ↔ 表（实现约束）

| 聚合 / 模块 | 表 | 唯一入口 |
|-------------|-----|----------|
| Series (FT) | `series` | 仅 `IssueFT` 更新 FT 系列 `last_number`/`last_hash` |
| Series (NC) | `series` | 仅 `IssueNC` 更新 NC 系列 `last_number`/`last_hash` |
| Invoice（签后不可变） | `invoices` + lines/snapshot/payments | FT：`IssueFT` INSERT；NC：`IssueNC` INSERT + 原票两列 UPDATE |
| Fiscal Print Job | `local_print_jobs` + `print_attempts` | 签发插入（含 `station_id`）；`worker.Worker` 认领；物理出纸仅注入 `PrintBytesFn`→`printToTarget` |
| 序号字符串 | — | 仅 `compliance.FormatSequence` / `FormatInvoiceNo` / `FormatATCUD` |
| Hash 输入 | — | 仅 `compliance.BuildSignPayload` |
| QR | — | 仅 `compliance.BuildQR` |
| 打印快照 / ESC/POS | — | 仅 `print.BuildPayload` / `print.RenderESCPOS`（版式）；出纸不另造 TCP/WinSpool |
