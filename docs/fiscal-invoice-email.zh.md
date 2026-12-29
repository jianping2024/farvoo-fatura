# 发票邮件发送设计（Invoice Email）

> **状态：** 草稿  
> **权威：** 是（发票邮件功能设计与新增表结构权威）  
> **对应实现：** 本地 Agent 已落地（`020_invoice_email.sql`、`store/invoice_email.go`、`fiscalsigning/invoice_email.go`、`service/invoice_email.go`、`api/invoice_email_handlers.go`、`bootstrap/admin/index.html`、`bootstrap/ui/admin-i18n.js`）；云端 `/api/print-agent/invoice-email` 与 A4 PDF 渲染待联调

本文定义 `farvoo-fatura` 将已签发税务单据通过邮件发送给顾客的完整架构、合规红线、库表增量、Local API、云端中继契约与前端交互规范。

---

## 1. 背景与目标

### 1.1 目标

1. 顾客需要电子版发票时，收银员或店长可在门店端一键将已签发单据发送到顾客邮箱。
2. 复用现有 SAF-T 邮件中继通道（门店 Agent → Farvoo Cloud API → Resend / Central Ops），不在门店电脑存放邮件服务商密钥。
3. **云端根据冻结的 JSON 快照渲染标准 A4 PDF**，避免给 Windows 安装包增加 PDF 字体与重依赖，且模板调整无需门店逐台升级。
4. 记录每次发送尝试与结果，方便门店查询“是否已发、发给谁、失败重试”。

### 1.2 非目标（首版不做）

- 不在顾客未主动提供邮箱时自动群发邮件。
- 不向顾客发送 SAF-T XML 或原始内部调试数据。
- 不引入门店本机直连 SMTP（首版统一走云端中继；直连 SMTP 属非首版备选）。
- 不支持批量一次给多张发票打包群发。
- 不改写、不重签任何已签发发票的税务字段或哈希链。

### 1.3 首版单据范围（已拍板）

| 单据类型 | 是否支持邮件发送 | 说明 |
|----------|------------------|------|
| `FS` | 是 | Fatura Simplificada |
| `FT` | 是 | Fatura |
| `FR` | 是 | Fatura-Recibo |
| `NC` | 是 | Nota de Crédito（PDF 须包含原单引用与原因） |
| `ND` | 是 | Nota de Débito（PDF 须包含原单引用与原因） |
| `RG` | 是 | Recibo（收款凭证） |
| `PF` | 是 | Fatura Pró-Forma（PDF 须醒目标注非正式税务发票） |
| `GR` / `GT` | 否（非首版） | 货运单据首版不开放，后续按需在白名单放开 |

---

## 2. 总体架构

```mermaid
flowchart LR
  UI["门店 Admin UI"] -->|"POST /local/v1/fiscal-documents/{id}/email"| Agent["本地 Fiscal Agent (Go)"]
  Agent -->|"读取冻结快照"| DB[("SQLite fiscal.db")]
  Agent -->|"POST /api/print-agent/invoice-email (JSON)"| Cloud["Farvoo Cloud API"]
  Cloud -->|"渲染 A4 PDF + QR"| PDF["PDF 渲染服务"]
  PDF --> Relay{"部署形态"}
  Relay -->|"云端门店"| Resend["Resend"]
  Relay -->|"本地部署门店"| Ops["Central Ops 中继"]
  Resend --> Customer["顾客邮箱"]
  Ops --> Customer
  Agent -->|"写入发送记录与审计"| DB
```

### 2.1 架构定法（V1 拍板）

- **职责切分**：门店 Agent 负责校验邮箱、组装冻结快照、调用云端接口、写入本地发送日志与 `audit_log`；云端负责 PDF 渲染、邮件模板组装、投递、频率限制。
- **PDF 生成位置**：V1 定为**云端根据 JSON 快照生成 A4 PDF**。门店本机生成 PDF 后上传仅作为非首版备选（仅当未来出现完全离线局域网 SMTP 场景时再评估）。
- **认证与密钥边界**：Resend API Key / 发信域名凭据仅存在于云端/Central Ops，门店 Agent 继续使用已配对的 `Bearer JWT`（与 `fiscalsigning/saft_email.go` 一致）。

---

## 3. 合规与最佳实践红线

1. **签发与发邮件彻底解耦**
   - 断网、邮箱格式错误、云端故障、邮件退信均**不影响**已签发发票的合法性、编号与哈希链。
   - 绝不因记录邮箱而修改 `invoices` 或 `invoice_customer_snapshots` 的已有列。
2. **数据不可变与图文一致**
   - 邮件 JSON 必须直接读取 SQLite 已落库的冻结快照（`invoices`、`invoice_lines`、`invoice_customer_snapshots`、`invoice_payments`、`invoice_line_references`、`taxpayer_settings`），严禁重新计算或使用当前商品表最新价格/名称覆盖历史单据。
3. **葡萄牙法定 PDF 要素齐全**
   - 卖方 NIF、法定名称、地址；买方 NIF、名称、地址（散客显示 `Consumidor Final` / `999999990`）。
   - 单据类型名称与编号（`invoice_no`）、开票日期与系统录入时间。
   - 明细行（描述、数量、单位、单价、税率、免税原因代码如适用、行金额）。
   - 按税率汇总的 IVA 明细（税基、税额、含税总额）。
   - **`ATCUD`**、**QR Code（由冻结的 `qr_content` 原样生成）**、签名校验字符（`hash_control` / `hash` 4 位摘要）与软件认证号声明（`software_certificate_number`）。
   - **法规文字由 Agent 传、云端照印**：认证文字 `certification_text`、「não serve de fatura」`nature_notice`、付款方式名称 `payments[].method`、税率 `vat_rate`（`13` 而不是 `0.13`）都取自小票的同一处定义（`print/document_texts.go`）；缺认证文字时云端拒绝，不发不合规的 PDF。
   - **多页**：每页写单据类型、票号、页码，以及各行合计的 `A transportar` / `Transporte`；税额和总额只在最后一页（Despacho 8632/2014 2.2.11）。
   - `NC` / `ND` 必须展示原发票编号（`original_invoice_no`）及原因。
   - `PF` 必须醒目标注非税务有效发票（`Este documento não serve de fatura`）。
   - 若单据状态为作废（`A` / `Anulado`），PDF 必须叠加醒目 `ANULADO` 水印或状态标签。FT / FS / FR / RG 作废后不能再发邮件（`document_annulled`）。
   - 若为补发邮件（`copy_index > 1` 或 `is_reissue = true`），PDF 标注 `2.ª via`。
4. **发件人与回复地址（Deliverability）**
   - `From`：使用已配置 SPF / DKIM / DMARC 的平台可靠域名（避免进入顾客垃圾箱）。
   - `Reply-To`：若门店已配置 `taxpayer_settings.email`，则设为门店邮箱，确保顾客点击“回复”能直接联系到餐厅。
5. **散客隐私保护（`999999990`）**
   - `customers` 表中 `customer_tax_id = '999999990'`（Consumidor Final）**禁止**保存或更新 `email`，避免把上一位散客的邮箱泄露或误发给下一位散客。
6. **防手抖与防滥用**
   - 前端提交后按钮进入“发送中”禁用状态；发送成功后给予短冷却提示。
   - 后端与云端对同单据同邮箱做幂等/限流保护，云端超限返回 `429 rate_limited` + `retry_after_sec`。
7. **审计留痕**
   - 每次发送无论成败均写入 `invoice_email_logs` 与 `audit_log`（动作：`EMAIL_INVOICE` / `EMAIL_INVOICE_FAILED`）。

---

## 4. 数据库设计（增量迁移）

计划新增迁移文件：`apps/fiscal-agent/internal/fiscal/store/migrations/020_invoice_email.sql`（紧跟 `019_invoice_status_source_id.sql`）。  
**不修改** `invoices` 与 `invoice_customer_snapshots`。

### 4.1 `customers` 增量列

| 列 | 类型 | 必填 | 说明 |
|----|------|------|------|
| email | TEXT | 否 | 顾客默认收票邮箱（小写归一化）；无则 `NULL`。仅用于非散客（`customer_tax_id != '999999990'`）在开票或发邮件时自动预填；**不是**单张发票的发送记录，也不参与 SAF-T 强制字段校验。 |

> 约束：应用层 `UpsertLocalCustomer` 与开票后“记住邮箱”均必须拒绝写入 `999999990` 的 `email`。

### 4.2 `taxpayer_settings` 增量列

| 列 | 类型 | 必填 | 说明 |
|----|------|------|------|
| email | TEXT | 否 | 门店对外联系邮箱（小写归一化）；无则 `NULL`。用于邮件 `Reply-To` 与 PDF 页脚店方联系方式；**不是** AT 登录账号，也不是系统发件人 `From`。 |

### 4.3 新增表 `invoice_email_logs`

记录每张单据的每一次邮件发送尝试，支撑详情抽屉历史记录与列表状态徽标。

| 列 | 类型 | 必填 | 说明 |
|----|------|------|------|
| id | TEXT | 是 | 主键 UUID |
| invoice_id | TEXT | 是 | 关联 `invoices.id`（外键） |
| store_id | TEXT | 是 | 门店标识 |
| recipient_email | TEXT | 是 | 实际发送的目标邮箱（小写归一化）；允许临时邮箱，不要求存在于 `customers.email` |
| locale | TEXT | 是 | 邮件正文语言枚举（`pt-PT` / `en` / `zh`），默认值 `'pt-PT'` |
| status | TEXT | 是 | 发送结果应用层枚举（见 §4.4）；**不是**发票税务状态（`invoices.document_status`） |
| copy_label | TEXT | 是 | 本次邮件标注枚举：`ORIGINAL` / `SECOND_COPY` |
| provider | TEXT | 否 | 云端实际投递通道（如 `resend` / `central_ops`）；失败且未到达云端时为 `NULL` |
| provider_message_id | TEXT | 否 | 云端/服务商返回的消息 ID，用于排障追踪；失败时为 `NULL` |
| error_code | TEXT | 否 | 失败时的稳定错误码（见 §5.3）；成功时为 `NULL` |
| error_message | TEXT | 否 | 脱敏后的简短错误说明（不含 JWT、堆栈或密钥）；成功时为 `NULL` |
| operator_id | TEXT | 是 | 发起发送的操作员 ID（对应 `operators.id`） |
| created_at | TEXT | 是 | 发送尝试时间（UTC RFC3339） |

索引设计：

```sql
CREATE INDEX IF NOT EXISTS idx_invoice_email_logs_invoice
  ON invoice_email_logs(invoice_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_invoice_email_logs_store_created
  ON invoice_email_logs(store_id, created_at DESC);
```

### 4.4 枚举说明（应用层）

| 表.列 | 允许取值 | 含义 |
|-------|----------|------|
| `invoice_email_logs.status` | `sent` | 云端已受理并成功交给投递服务商 |
| `invoice_email_logs.status` | `failed` | 校验通过后的发送尝试失败（网络/云端/限流/配置缺失） |
| `invoice_email_logs.locale` | `pt-PT` | 葡萄牙语（默认） |
| `invoice_email_logs.locale` | `en` | 英语 |
| `invoice_email_logs.locale` | `zh` | 中文 |
| `invoice_email_logs.copy_label` | `ORIGINAL` | 该单据首次成功发送的邮件 |
| `invoice_email_logs.copy_label` | `SECOND_COPY` | 该单据此前已有 `sent` 记录，本次为补发 |

---

## 5. Local API 契约

沿用 `apps/fiscal-agent/internal/fiscal/api/routes.go` 的 `guardAuto` 认证体系（已登录的 `cashier` / `owner` / `admin` 均可操作，受局域网终端准入控制）。

### 5.1 发送发票邮件

`POST /local/v1/fiscal-documents/{documentId}/email`

请求体：

```json
{
  "to": "cliente@empresa.pt",
  "locale": "pt-PT",
  "save_to_customer": false
}
```

- `to`（必填）：单个有效邮箱地址（RFC 5322，长度 ≤ 254，转小写去空格，复用 `normalizeSingleEmail`）。
- `locale`（可选）：`pt-PT` | `en` | `zh`，省略时默认 `pt-PT`。
- `save_to_customer`（可选）：布尔值，默认 `false`。若为 `true` 且该单据买方 NIF 不是 `999999990`，则在发送成功后把 `to` 同步写入 `customers.email`。

成功响应（`200 OK`）：

```json
{
  "ok": true,
  "log_id": "uuid",
  "document_id": "uuid",
  "invoice_no": "FT 2026/12",
  "to": "cliente@empresa.pt",
  "locale": "pt-PT",
  "copy_label": "ORIGINAL",
  "provider": "resend",
  "provider_message_id": "re_xxx"
}
```

### 5.2 查询单据邮件发送历史

`GET /local/v1/fiscal-documents/{documentId}/email/history`

成功响应（`200 OK`）：

```json
{
  "emails": [
    {
      "id": "uuid",
      "recipient_email": "cliente@empresa.pt",
      "locale": "pt-PT",
      "status": "sent",
      "copy_label": "ORIGINAL",
      "provider": "resend",
      "provider_message_id": "re_xxx",
      "operator_id": "op-xxx",
      "created_at": "2026-12-25T10:20:00Z"
    }
  ]
}
```

### 5.3 错误码规范（与 `saft_email.go` 对齐）

| HTTP 状态 | error code | 触发场景 |
|-----------|------------|----------|
| `400` | `invalid_email` | 邮箱为空、格式不合法或包含多个地址 |
| `400` | `doc_type_not_emailable` | 单据类型不在白名单（如 `GR`、`GT`） |
| `404` | `not_found` | `documentId` 不存在或不属于当前门店 |
| `409` | `cloud_not_paired` | 门店未配对 Farvoo Cloud API / JWT |
| `429` | `rate_limited` | 触发防重复发送冷却或云端限流（带 `retry_after_sec`） |
| `502` / `503` | `email_unavailable` | 云端邮件服务暂不可用或网络超时 |

### 5.4 列表与详情可选汇总字段

为方便列表直接显示状态徽标，后续可在 `InvoiceListItem` / `InvoiceDetail` 中按需补充只读汇总字段（不落库冗余列，查 `invoice_email_logs` 聚合）：

- `email_sent_count`（`int`）：历史 `status = 'sent'` 的次数
- `last_email_status`（`string`）：最近一次尝试状态（`sent` / `failed` / 空）
- `last_email_to`（`string`）：最近一次目标邮箱
- `last_email_at`（`string`）：最近一次尝试时间

---

## 6. 云端中继接口契约

接口：`POST /api/print-agent/invoice-email`  
认证：`Authorization: Bearer <store_jwt>`（复用 `fiscalsigning.Client`）。  
超时：建议 `40s`（与 `saftEmailTimeout` 一致）。

### 6.1 请求体（冻结快照 JSON）

```json
{
  "request_key": "sha256_or_uuid_for_idempotency",
  "to": "cliente@empresa.pt",
  "reply_to": "loja@restaurante.pt",
  "locale": "pt-PT",
  "copy_label": "ORIGINAL",
  "store": {
    "nif": "517535009",
    "legal_name": "Empresa Exemplo Lda",
    "business_name": "Restaurante Exemplo",
    "address_detail": "Rua Exemplo 10",
    "city": "Lisboa",
    "postal_code": "1000-001",
    "country": "PT",
    "phone": "+351 210 000 000",
    "email": "loja@restaurante.pt",
    "software_certificate_number": "1234"
  },
  "customer": {
    "tax_id": "501234567",
    "company_name": "Cliente Lda",
    "address_detail": "Av. Liberdade 1",
    "city": "Lisboa",
    "postal_code": "1250-001",
    "country": "PT"
  },
  "document": {
    "document_id": "uuid",
    "document_type": "FT",
    "invoice_no": "FT 2026/12",
    "atcud": "ABCD1234-12",
    "invoice_date": "2026-12-25",
    "system_entry_date": "2026-12-25T10:15:30",
    "document_status": "N",
    "status_reason": "",
    "hash_4chars": "AbCd",
    "hash_control": 1,
    "qr_content": "A:517535009*B:501234567*...",
    "currency": "EUR",
    "net_total": "10.00",
    "tax_payable": "2.30",
    "gross_total": "12.30",
    "original_invoice_no": "",
    "credit_reason": ""
  },
  "lines": [
    {
      "line_number": 1,
      "product_code": "P001",
      "description": "Prato do Dia",
      "quantity": "1",
      "unit_of_measure": "UN",
      "unit_price_net": "10.00",
      "unit_price_gross": "12.30",
      "line_net": "10.00",
      "line_tax": "2.30",
      "line_gross": "12.30",
      "vat_rate": "23",
      "tax_code": "NOR",
      "tax_exemption_code": "",
      "tax_exemption_reason": ""
    }
  ],
  "vat_summary": [
    {
      "vat_rate": "23",
      "tax_code": "NOR",
      "taxable_net": "10.00",
      "tax_amount": "2.30"
    }
  ],
  "payments": [
    {
      "method": "MULTIBANCO",
      "amount": "12.30"
    }
  ]
}
```

### 6.2 云端 PDF 与邮件模板要求

1. **附件文件名**：对 `invoice_no` 做安全字符替换（空格与 `/` 替换为 `_`），例如 `FT_2026_12.pdf`；`SECOND_COPY` 可加后缀 `_2via`。
2. **邮件主题（按 `locale`）**：
   - `pt-PT`：`Fatura FT 2026/12 - Restaurante Exemplo`（`PF` 显示 `Fatura Pró-Forma`，`NC` 显示 `Nota de Crédito`，`ND` 显示 `Nota de Débito`，`RG` 显示 `Recibo`）
   - `en`：`Invoice FT 2026/12 - Restaurante Exemplo`
   - `zh`：`发票 FT 2026/12 - Restaurante Exemplo`
3. **邮件正文**：简短、友好、不堆砌隐私信息，仅包含单据编号、金额、日期、店名与“附件为 PDF 发票”提示。
4. **QR 码渲染**：云端必须直接编码 `document.qr_content`，不得自行拼装二维码字段。

### 6.3 云端响应

成功（`200 OK`）：

```json
{
  "ok": true,
  "provider": "resend",
  "provider_message_id": "re_xxx",
  "file_name": "FT_2026_12.pdf"
}
```

失败（非 `2xx`）：

```json
{
  "error": "rate_limited",
  "retry_after_sec": 30
}
```

---

## 7. 前端交互设计（Admin UI）

### 7.1 触发入口

1. **发票详情抽屉（主入口）**：在单据操作栏新增「发送到邮箱」按钮（白名单单据可见）。
2. **开票成功弹窗（快捷入口）**：开出 `FT` / `FR` / `NC` / `ND` / `RG` / `PF` 后，除打印外提供「发送到邮箱」次按钮。

### 7.2 发送弹窗要素

- **收件人邮箱**：若该单据买方 NIF 非 `999999990` 且 `customers.email` 非空，自动预填。
- **记住到客户档案**勾选框：仅当买方 NIF 非 `999999990` 时显示，默认不勾选（或仅在 `customers.email` 为空时提示勾选）。
- **邮件语言下拉**：默认 `Português (pt-PT)`，可选 `English`、`中文`。
- **发送按钮状态机**：`空闲 → 发送中（禁用防连点）→ 发送成功（Toast + 刷新历史） / 发送失败（展示错误原因 + 一键重试）`。
- **历史记录区**（详情抽屉）：按时间倒序展示最近发送记录（邮箱、时间、结果、`2.ª via` 标记）。

---

## 8. 审计日志约定

沿用现有 `audit_log` 表：

| action | entity_type | entity_id | detail_json 示例 |
|--------|-------------|-----------|------------------|
| `EMAIL_INVOICE` | `invoices` | `invoice_id` | `{"to":"a@b.pt","invoice_no":"FT 2026/12","locale":"pt-PT","copy_label":"ORIGINAL","provider":"resend","provider_message_id":"re_xxx"}` |
| `EMAIL_INVOICE_FAILED` | `invoices` | `invoice_id` | `{"to":"a@b.pt","invoice_no":"FT 2026/12","locale":"pt-PT","error":"email_unavailable"}` |

---

## 9. 待确认项（TBD）

以下事项不影响本地 Agent 与表结构定稿，在云端联调前拍板即可：

1. **TBD-1（发信域名）**：平台统一使用共享域名（如 `faturas@farvoo.com`）还是支持商户自定义发信域名？
2. **TBD-2（门店 Logo）**：云端 A4 PDF 的门店 Logo 是从云端门店资料自动读取，还是首版先纯文字排版？
3. **TBD-3（限流阈值）**：云端对单据/邮箱的限流具体数值（建议参考：同一 `invoice_id + to` 60 秒内最多 1 次，单店每小时上限 100 封）。
4. **TBD-4（退信回传）**：首版仅记录“云端/Resend 受理成功（`sent`）”，是否需要二期通过 Resend Webhook 回传 `bounced` / `delivered` 状态？

---

## 10. 落地顺序建议

1. **阶段 1（本地库表与服务层）**：提交 `020_invoice_email.sql`，补齐 `customers.email`（含 `999999990` 保护）、`taxpayer_settings.email`、`invoice_email_logs`、`fiscalsigning.SendInvoiceEmail` 与 `FiscalService.EmailInvoice`。
2. **阶段 2（云端中继与 PDF 渲染）**：实现 `/api/print-agent/invoice-email`、A4 PDF 模板（含 QR / ATCUD / `ANULADO` / `2.ª via`）及 Resend / Central Ops 投递。
3. **阶段 3（Local API 与 Admin UI）**：挂载 `/email` 与 `/emails` 路由，补充发票详情抽屉按钮、开票成功弹窗快捷入口与多语言文案（`admin-i18n.js`）。
4. **阶段 4（验证）**：单测覆盖邮箱校验、`999999990` 禁止存邮箱、白名单单据拦截、`ORIGINAL` / `SECOND_COPY` 计算、`audit_log` 写入与云端错误码透传。

---

## 11. 文档与 DDL 同步检查单

落地 `020_invoice_email.sql` 时逐项核对：

- [ ] `customers.email` 可空、`TEXT`，且应用层禁止为 `999999990` 写入
- [ ] `taxpayer_settings.email` 可空、`TEXT`
- [ ] `invoice_email_logs` 所有列名、类型、NOT NULL、索引与 §4.3 一一对应
- [ ] `invoice_email_logs.status` / `locale` / `copy_label` 枚举值与 §4.4 一致
- [ ] 同步更新 `docs/fiscal-sqlite-schema.zh.md` 权威总表
- [ ] 将本文头部状态从「草稿」改为「定稿」，并更新「对应实现」路径

---

## 12. 修订记录

| 日期 | 说明 |
|------|------|
| 2026-12-25 | 首版草稿：复用 `saft_email` 云端中继架构，定稿云端 JSON→A4 PDF 方案、增量库表、Local API、云端契约与合规红线 |
