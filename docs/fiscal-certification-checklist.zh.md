# Fiscal 认证检查清单

> **状态：定稿**（提交用证据以当前程序为准，不再用 0.4.55 那一版）  
> **权威范围：** 程序实际能开的单据 **FT + FS + FR + NC + ND + RG + PF + GR + GT**（账单同步签发仍仅 FT+FS）  
> **权威制品：** `apps/fiscal-agent/VERSION`（当前工作区版本）  
> **出具命令：** `node scripts/fiscal-d62-cert-regression.mjs`（含票种回归与 SAF-T XSD）；运维细测 `fiscal-d63-d64-regression.mjs`  
> **样本：** 干净库。提审报文用将写入申请的产品签名私钥；本脚本的自动项使用开发私钥，不能代替那份样本。证书号保持 `0`。  
> **分类：** `自动` = runner/单测可判；`手测` = 真机/扫枪/UI 肉眼  
> **手测：** H1–H3 **已通过**（2026-09-02；步骤见 [`fiscal-m6-manual-uat.zh.md`](fiscal-m6-manual-uat.zh.md)）  
> **设计：** [`fiscal-m6-backup-swap.zh.md`](fiscal-m6-backup-swap.zh.md)（D6.3/D6.4）；FR 产品定法见 [`fiscal-m6-fs-fr-nd.zh.md`](fiscal-m6-fs-fr-nd.zh.md)

## 如何读本表

| 列 | 含义 |
|----|------|
| 分类 | 自动 / 手测 |
| 验证方式 | 命令或操作；自动项以 d62 runner 为准 |
| 结果 | 以最近一次 `fiscal-d62-cert-regression.mjs` 输出为准（本文件不手填历史） |

关联脚本（runner 未覆盖的补充证据）：

- `scripts/fiscal-m6-regression.mjs` — FS/FR/ND 内核
- `scripts/fiscal-m6-product-regression.mjs` — 产品规则
- `scripts/fiscal-m3-regression.mjs` — NC 部分冲销
- `scripts/fiscal-m5-regression.mjs` — SAF-T
- `scripts/fiscal-reprint-regression.mjs` — 重打 Hash 不变
- `scripts/fiscal-d63-d64-regression.mjs` — 备份 / 完整性 / 换机停用
- `scripts/fiscal-series-register-regression.mjs` — 系列注册幂等 / 拒重复

---

## 1. 系列与 Setup

| # | 检查项 | 通过标准 | 分类 | 验证方式 |
|---|--------|----------|------|----------|
| C1.1 | FT ACTIVE 系列 + validation_code | `setup.status.series_ok` | 自动 | d62 → GET `/local/v1/setup/status` |
| C1.2 | FS ACTIVE 系列 + validation_code | `setup.status.fs_series_ok` | 自动 | 同上 |
| C1.3 | NC ACTIVE 系列 | `setup.status.nc_series_ok` | 自动 | 同上 |
| C1.4 | ND ACTIVE 系列 | `setup.status.nd_series_ok` | 自动 | 同上 |
| C1.5 | 可开票门闸 | `ready_to_issue` = 门店 + FT + **FS** + 激活 + 操作员 | 自动 | 同上 |
| C1.6 | 可冲销 / 可借记 | `ready_to_credit` / `ready_to_debit` | 自动 | 同上 |

## 2. 签发（FT / FS）

| # | 检查项 | 通过标准 | 分类 | 验证方式 |
|---|--------|----------|------|----------|
| C2.1 | 默认单据类型 | 省略 `document_type` → **FS** | 自动 | d62 POST `/fiscal-documents` 无类型 |
| C2.2 | 产品类型限制 | API/手工可签 **FR**；UI 销售下拉 FT、FS、FR；账单同步仍仅 FT、FS | 自动 + 手测 | d62 签 FR；**手测** Admin 下拉 |
| C2.3 | 付款方式 | CASH / CARD / MBWAY / MULTIBANCO / MIXED / OTHER | 自动 | d62 六种 manual issue |
| C2.4 | Hash 链 | 同系列 `previous_hash` = 上张 `hash` | 自动 | d62 连开两张 FS + sqlite |
| C2.5 | ATCUD | `validation_code-n` 与详情/DB 一致 | 自动 | d62 |
| C2.6 | QR 内容 | `qr_content` 含 `H:` ATCUD 与税额字段 | 自动 + 手测 | d62 sqlite；**手测** 扫枪 |

## 3. NC（冲销）

| # | 检查项 | 通过标准 | 分类 | 验证方式 |
|---|--------|----------|------|----------|
| C3.1 | 原票类型 | FT、FS 可冲销 | 自动 | d62 NC on FS（FT 见 m3） |
| C3.2 | 原票状态 | `CREDITED_PARTIAL` / `CREDITED_FULL` | 自动 | d62 全额；部分见 `fiscal-m3-regression.mjs` |
| C3.3 | 剩余金额 | 详情 `remaining_gross_total` 正确 | 自动 | d62 全额后 remaining≈0 |
| C3.4 | 权限 | `can_issue_nc` enforce | 自动 | d62 `note_permission_required` |

## 4. ND（借记）

| # | 检查项 | 通过标准 | 分类 | 验证方式 |
|---|--------|----------|------|----------|
| C4.1 | 原票类型 | FT、FS 可借记 | 自动 | d62 ND on FT |
| C4.2 | 允许超过原票金额 | ND `line_gross` > 原票 gross 成功 | 自动 | d62 |
| C4.3 | 原票状态 | 任意 ND 后 `DEBITED_PARTIAL`（可继续借记） | 自动 | d62 |

## 5. SAF-T 与打印

| # | 检查项 | 通过标准 | 分类 | 验证方式 |
|---|--------|----------|------|----------|
| C5.1 | 月导含 FT/FS/FR/NC/ND | XML `InvoiceType` 齐全 + VALID | 自动 | d62 export + download |
| C5.2 | Windows-1252 | 葡语重音产品月导 VALID | 自动 | d62（Água）；单测见 `saft/build_test.go` |
| C5.3 | 原票打印 | ORIGINAL → `PRINTED` | 自动 + 手测 | d62 MemorySink；**手测** 真热敏 |
| C5.4 | 副本 Hash | 重打后详情 `hash` 不变 | 自动 | d62 reprint |

## 6. 账单同步（餐馆）

| # | 检查项 | 通过标准 | 分类 | 验证方式 |
|---|--------|----------|------|----------|
| C6.1 | 重发挡重 | 同一份结账票据再发 → 返回原票，不开第二张 | 自动 | d62 `go test TestTicketResendReturnsOriginal` |
| C6.2 | FS 限额（CIVA art. 40 n.º 1，折后不含 IVA） | 餐馆净额 €100.00 开 FS，€100.01 改开 FT；零售卖货给未提供 NIF 的客人为 €1000.00 / €1000.01 | 自动 | `go test` `TestApplyFSLimit`、`TestIssueDocument_FSOverTheLimitBecomesFT`、`TestTicketFSLimitUsesPaidTotal` |

## 7. 运维（D6.3 / D6.4）

| # | 检查项 | 通过标准 | 分类 | 验证方式 |
|---|--------|----------|------|----------|
| C7.1 | 备份恢复校验 | backup 成功；`last_number`/`last_hash` 与票库一致（失配 block） | 自动 | d62 / `fiscal-d63-d64-regression.mjs` |
| C7.2 | 换机本机停用 | `prepare-swap` → `activated_ok=false`；新机重新 wrap | 自动 + 手测 | d62 API；**手测** 真机拷库+运营激活 |

## 8. 当前程序多出来的单据

| # | 检查项 | 通过标准 | 分类 | 验证方式 |
|---|--------|----------|------|----------|
| C8.1 | GR 签发、作废、挂 FT | `fiscal-gr-regression.mjs` 退出码 0 | 自动 | d62 调用该脚本 |
| C8.2 | GT 签发、作废 | `fiscal-gt-regression.mjs` 退出码 0 | 自动 | 同上 |
| C8.3 | RG | `fiscal-rg-regression.mjs` 退出码 0 | 自动 | 同上 |
| C8.4 | PF | `fiscal-pf-regression.mjs` 退出码 0 | 自动 | 同上 |
| C8.5 | 全票种 SAF-T 过 XSD | `scripts/fiscal-saft-xsd-check.sh` 打印 `SAF-T XSD OK` | 自动 | 同上 |
| C8.6 | 销售票作废、更正并重开 | 新旧票、收据、来源单据、签名链正确 | 自动 | `service/annul_sale_test.go` |
| C8.7 | 二维码按官方例子 | `I1`–`O` 字段一致 | 自动 | `compliance/qr_test.go` |
| C8.8 | 0% 必须有官方免税原因 | 没有原因不能开票 | 自动 | `service/vat_exemption_test.go` |
| C8.8a | 买方自行申报 IVA 的免税原因（`M30`–`M35`、`M40`–`M43`）必须有买方 NIF | FT / FS / FR、更正、餐厅票据都拒绝 | 自动 | `TestReverseChargeNeedsBuyerNIF` |
| C8.9 | 别人设的 PIN 必须先改 | 改之前只能改 PIN 或退出 | 自动 | `api/pin_must_change_test.go` |
| C8.10 | 预结单（CM）签发、重打、转发票、作废 | `fiscal-cm-regression.mjs` 退出码 0 | 自动 | d62 调用；餐厅票据见 `service/consulta_test.go` |
| C8.11 | NC / ND / RG 作废（8632/2014 第 3.3.7、3.3.8 点） | 原票金额和状态恢复；没确认原件收回、已重新开票的拒绝 | 自动 | `service/annul_note_test.go` |
| C8.12 | 日期或时间可疑先确认（8632/2014 第 3.4.2、3.4.3 点） | 所有单据都停；同系列不能开更早日期 | 自动 | `store/clock_guard_test.go`、`service/clock_test.go`；规则见 [`fiscal-clock-check.zh.md`](fiscal-clock-check.zh.md) |
| C8.13 | 已开过票的 GR 再开票、ND 超过原票 | 先提示，确认后才开 | 自动 | `service/clock_test.go`、`fiscal-gr-regression.mjs`、`fiscal-m6-regression.mjs` |
| C8.14 | 磁盘到上限时强制外部存档（8632/2014 第 3.2.10 点） | 不到 100 MB 又没有 24 小时内的外部备份：不开新单，导出后继续 | 自动 + 手测 | `service/storage_guard_test.go`；规则见 [`fiscal-m6-backup-swap.zh.md`](fiscal-m6-backup-swap.zh.md) 1.1；**手测** Windows 真机 |
| C8.16 | 数据被改动后不能继续使用，直到软件商出技术报告（DL 28/2019 第 11 条 2(c)） | 所有开单、补录、作废都停；只有签名的报告能解除 | 自动 | `service/integrity_stop_test.go`；规则见 [`fiscal-m6-backup-swap.zh.md`](fiscal-m6-backup-swap.zh.md) 2.1 |
| C8.15 | 数量 1000 起、€0 发票 | 先提示，确认后才开 | 自动 | `service/unusual_order_test.go` |

---

## 你（产品）手测项 — 已通过（2026-09-02）

逐步操作见 [`fiscal-m6-manual-uat.zh.md`](fiscal-m6-manual-uat.zh.md)。摘要：

1. **C2.2-UI** — Admin 手工开票类型可见 FT / FS / FR（餐厅票据仅 FT / FS） — **通过**（2026-09-02 时为 FT/FS；FR 产品化后需复核下拉）
2. **C2.6-scan** — 扫枪能读出纸 QR — **通过**
3. **C5.3-hw** — 真热敏 ORIGINAL 出纸含 ATCUD — **通过**
4. **C7.2-hw** —（可选）真机换机：停用授权并备份 → 新 PC 换库 → 启动检查 → 运营同步授权  
