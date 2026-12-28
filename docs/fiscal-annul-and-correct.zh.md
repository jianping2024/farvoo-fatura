# 销售票的作废与「更正并重开」

> **状态：已实现（feat/at-cert-batch1，未合并）**  
> **权威：是**（FT / FS / FR 及其 RG 的作废、更正；PF / GR / GT 的作废见各自文档）  
> **对应实现：** `store.AnnulSale`、`store.CorrectSale`（`store/annul_sale.go`）、`service.AnnulSale` / `CorrectSale`、迁移 `026_sale_annul_exemption_pin.sql`  
> **依据：** Ofício-Circulado 25131/2026（形式错误 = 作废 + 重开，新票写明原票和交货日期）；Portaria 302/2016（SAF-T 状态 `A`，作废票不进合计）

## 1. 什么时候用哪个

| 情况 | 用什么 |
|------|--------|
| 购方 NIF 或名称写错 | **更正并重开**：作废原票，同一笔交易马上开新票；商品、金额、付款不能改 |
| 交易根本没发生 | **作废**，必填原因（1–50 字） |
| 退货、退款、少收多收 | 冲销（NC）/ 借记（ND），不作废 |
| 已经开过 NC / ND | 不能作废，也不能更正（`annul_has_notes`） |

## 2. 规则

1. 作废不可恢复。原票的内容、签名、二维码、号码都不变，只写状态 `A`、原因、时间、操作人；号码不回收，签名链不断。
2. 原票的 RG 一起作废；更正时按原金额、原付款方式补开新 RG，挂到新票。
3. 来源单据：更正后 PF / GR 仍为 `F`，关联到新票；只作废时，没有其他有效票引用的 PF / GR 由 `F` 回到 `N`。
4. 新票的税票日期是重开当天；原交货日期存 `invoices.supply_date`（多次更正保留最早那天），原票存 `replaces_invoice_id`。一张票最多被替换一次。
5. 票面：`Substitui (anulado): <原票号>` 和 `Data dos bens/serviços: <日期>`。
6. SAF-T：原票 `InvoiceStatus=A`、原因、操作人，RG 为 `PaymentStatus=A`，都不计入合计；新票 `TaxPointDate` = 原交货日期，`OrderReferences` = 原票号和日期；新 RG 的 `PaymentDate` = 原收款日期。
7. 更正是一个数据库事务：中途失败，原票保持有效。
8. 作废票不能重打、不能发邮件、不计营业额、不弹钱箱；还在排队的打印任务取消。
9. 权限：`can_issue_nc`。界面按钮只看单据状态和这个权限，**不看** `ready_to_issue`。
10. 原票所在日期已导出过 SAF-T 时，界面提醒重新导出，并按税务局流程更正。
11. 餐厅票据：更正后，同一票据重发或按旧票号重打，返回新票；只作废没有重开的，重发返回原作废票，**不会**自动再开一张。

## 3. 接口

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/local/v1/fiscal-documents/{id}/annul` | `request_id`、`reason`；按单据类型分流 |
| POST | `/local/v1/fiscal-documents/{id}/correct` | `request_id`、`station_id`、`reason`、`customer_nif`、`customer_name` |

详情返回 `can_annul`、`annul_blocked_by_note`、`status_reason`、`replaces_invoice_no`、`replaced_by_invoice_no`、`supply_date`、`saft_exported`。

错误码：`exemption_needs_buyer_nif`（更正时把必填的买方 NIF 去掉）、`annul_not_allowed`、`annul_has_notes`、`correction_no_change`、`note_permission_required`、`customer_nif_invalid`、`document_annulled`（发邮件）。审计：`SALE_ANNUL`、`SALE_CORRECT`。

## 4. 已知限制

- 旧的 0% 发票没有免税原因的，不能更正并重开（会要求免税原因），只能作废后新开。
- 餐厅系统界面仍显示旧票号；餐厅邮件 PDF 的票面字句未改。两者都在餐厅仓库，需另行安排。
