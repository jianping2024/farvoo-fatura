# CM：预结单（Consulta de mesa）

> **状态：发票端已实现（feat/consulta-mesa-2a，未合并）；餐厅端已接入（feat/consulta-mesa-2b，两个仓库，未合并；每店开关 `consulta_via_fiscal`，默认关闭）**  
> **权威：是**（CM 的签发、重打、关联、作废与票据字段）  
> **对应实现：** `service.IssueConsultaMesa`、`store.IssueCM` / `AnnulCM` / `linkConsultasInTx`（`store/issue_cm.go`）、与 PF 共用的 `store/issue_working_doc.go`、迁移 `027_consulta_de_mesa.sql`  
> **依据：** Despacho 8632/2014：1.1（预结单必须由认证程序签名）、1.2（写明单据性质和「Este documento não serve de fatura」）、1.3（来源单据写进 `OrderReferences`）、1.10（未签名不得打印）；Portaria 302/2016 表 4.3（`WorkType=CM`）

## 1. 是什么

客人付款前看的账单。它有编号、签名、ATCUD、二维码，进 SAF-T `WorkingDocuments`；不是发票，不收款，不计营业额。

## 2. 规则

| 项 | 定法 |
|----|------|
| 门闸 | 注册了 `CM` 系列才显示和可开；没有 CM 系列不影响开正式发票 |
| 来源 | 手工新建，或餐厅票据 `document_type=CM` |
| 再次打印，内容没变 | 重打原单，不占新号 |
| 再次打印，内容变了 | 开新的一张，写明来自上一张（`previous_consulta_id`、票面 `Consulta anterior:`、`OrderReferences`）；旧的保留有效 |
| 「同一张账单」 | 同一个 table session + 同一个 `source_sale_id`；与桌号无关，换桌不算变化 |
| 开发票 | 发票关联这一餐所有有效的 CM；分开付款时每张发票都写 |
| 餐厅来的 CM | 发票端只能查看、重打、作废，**不能**手工转发票（餐厅收款时会自动开，避免重复） |
| 手工建的 CM | 可转 FT / FS / FR；可多次（分开付），合计不得超过这张 CM；开满后不能再开。发票作废或冲销后，对应金额可以重新开。一张发票手工只能选一张 CM |
| 作废 | 只有 `N` 可以；原因 1–50 字；要 `can_issue_nc` 权限；已开过发票的不行；写入「操作记录」 |
| 发票作废且没重开 | 没有其他有效发票引用的 CM 由 `F` 回到 `N` |
| 发票更正并重开 | 新票继续引用原来的 CM |
| 缺资料的菜 | 整单拒绝，不打印，一次列出所有缺的 |

状态：`N` 正常 → `F` 已开票；`N` → `A` 已作废。

## 3. 餐厅票据

合同仍是 `contract_version: 2`，见 [`fiscal-order-side-invoice-via-sync.zh.md`](fiscal-order-side-invoice-via-sync.zh.md)。

- `document_type: "CM"`：不得带付款方式或付款明细；必须带 `table_session_ids`。
- `table_session_ids`：第一个是当前桌的 session，其余是并进来的；最多 100 个。发票票据也可带，用来找这一餐的 CM；不带则不关联。

## 4. 接口

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/local/v1/fiscal-documents/manual` | `document_type=CM` 新建；开发票时用 `consulta_ids` 关联 |
| POST | `/local/v1/fiscal-documents/{id}/reprints` | 重打 |
| POST | `/local/v1/fiscal-documents/{id}/annul` | `request_id`、`reason` |

详情返回 `can_issue_sale_from`、`previous_consulta_invoice_no`、`source_invoice_nos`（发票的来源单号）、`linked_sale_invoice_nos`。错误码：`consulta_not_allowed`、`series_missing`、`note_permission_required`。

## 5. 还没做

- 没有打开 `consulta_via_fiscal` 的店仍打印未签名的结账单；全部切换并删掉开关属于 2C。
- 发票端旧的未签名账单打印（`apps/fiscal-agent/escpos.go`）仍保留；停用属于 2C。
- 手工新建没有「桌号」输入框（接口支持 `table_display_name`）。

## 6. 待会计确认

分单时，每人的预结单只引用**自己那份**的上一张，不引用整桌那张。是否也要引用整桌那张，法规没有写明。
