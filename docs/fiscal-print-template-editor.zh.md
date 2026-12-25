# 发票打印模板编辑模式方案

> **状态：草稿**  
> **权威：否（待评审；定稿前热敏版式仍以 [`fiscal-ft-receipt-layout.zh.md`](fiscal-ft-receipt-layout.zh.md) 为准）**  
> **对应模块：** `apps/fiscal-agent/internal/fiscal/print`（唯一渲染入口 `print.RenderESCPOS`）  
> **写作规范：** [`design-doc-standards.zh.md`](design-doc-standards.zh.md)

---

## 1. 目标与范围

让不同商家/门店能在后台**实时可视化调整发票样式，保存后下一张打印立即生效**，同时满足两个硬约束：

1. **零版权风险、免费商用**：全部核心组件仅使用 **MIT 协议**开源方案。
2. **不破坏葡萄牙税务合规**：只能改**样式与排版**，不能删改冻结 [`Payload`](../apps/fiscal-agent/internal/fiscal/print/payload.go) 中的法定内容。

| 做（P0） | 不做（P0） |
|---|---|
| 80mm 热敏小票「积木式 JSON 模板」可视化编辑 | 任意像素坐标自由拖拽（归入 P2 `pdfme` A4 方案） |
| 拖拽排序、显示/隐藏可选块、对齐/加粗/字体档位、间距 | 商家上传自定义 TTF 字体文件 |
| 实时 48 列预览 + 门店级保存 + 下一单立即生效 | 第二套并行 ESC/POS 渲染器 |
| 3 套官方预设模板（一键套用后微调） | 修改历史已开具票据的 `Payload` 快照 |

---

## 2. 总体架构

```mermaid
flowchart LR
    UI["后台模板编辑器<br/>(拖拽排序 + 样式面板 + 48列实时预览)"]
    API["本地/管理 API<br/>(校验合规红线)"]
    DB["SQLite<br/>(print_templates)"]
    RENDER["print.RenderESCPOS<br/>(唯一渲染入口)"]
    PRINTER["80mm 热敏打印机"]

    UI -->|"保存 template_json"| API
    API -->|"校验通过后写入"| DB
    API -->|"返回校验错误"| UI
    RENDER -->|"读取当前生效模板"| DB
    RENDER -->|"读取冻结 Payload"| PRINTER
```

**核心原则**：`print.RenderESCPOS` 仍然是唯一渲染函数——只是从「写死顺序和样式」升级为「按 `template_json` 顺序和样式渲染冻结 `Payload`」。当门店没有自定义模板时，自动回退到内置默认模板（与当前 `fiscal-ft-receipt-layout.zh.md` 字节行为一致）。

---

## 3. P0 定法

| # | 定法 | 原因 |
|---|---|---|
| 1 | **P0 选型：积木式 JSON 模板 + `dnd-kit`（或 `SortableJS`）**，均 MIT 协议 | 零费用零版权风险；贴合 80mm 热敏打印机硬件限制，打印快、字清晰 |
| 2 | **保持 48 列画布宽**（`receiptWidth = 48`） | 与现有 `fiscal-ft-receipt-layout.zh.md` 定法一致，避免铺不满纸或乱折行 |
| 3 | **字体大小用硬件档位枚举 `size_mode`**（`1x1` / `1x2` / `2x2`） | 与现有 `escposbitmap.Scale` 一一对应（当前不支持独立 `2x1`，避免预览与中文位图不一致） |
| 4 | **两层积木锁 + 表格字号锁**：法定合规块标记 `locked: true`；表格/税率/认证句/票号锁定 `1x1` | 防止商家误删合规项，或把 48 列明细表放大到 `2x2` 撑爆折行 |
| 5 | **保存即生效 + 安全回退**：新打印任务渲染前读取最新 `is_active = 1` 记录；若模板解析或校验异常，**自动回退内置默认模板并记日志** | 无需重启 `fiscal-agent`，且绝不因模板故障卡住法定开票打印 |
| 6 | **统一门店中文基准字号**：正式税票 `emitThermalRaster` 改为读取门店 `han_bitmap_font_px`（默认 `22`） | 消除目前正式税票写死 `DefaultFontPx` 而厨打联读配置的口径差异 |
| 7 | **内置 3 套预设底稿**：`standard`（现行默认）、`compact`（紧凑省纸）、`large_total`（大字突出店名与总计） | 避免商家面对空白画布无从下手 |
| 8 | **先验后存**：服务端保存接口执行合规校验（含安全切纸下限、禁放 QR 后文本、禁伪造发票关键词），不通过直接拒绝 | 防止绕过前端 UI 写出不合规或切坏 QR 的模板 |
| 9 | **不改冻结快照**：模板只管「怎么画」，数据始终只读开票时冻结的 `Payload` | 符合 SAF-T PT / 税务审计可重打要求 |

---

## 4. 数据模型（SQLite）

拟新增迁移文件：`apps/fiscal-agent/internal/fiscal/store/migrations/021_print_templates.sql`（列名严格一列一行）。

表名：`print_templates`

| 列 | 类型 | 必填 | 说明 |
|---|---|---|---|
| id | TEXT | 是 | 主键 UUID |
| store_id | TEXT | 是 | 所属门店标识 |
| template_scope | TEXT | 是 | 模板范围；P0 固定 `receipt_80mm`（预留 `invoice_a4`） |
| name | TEXT | 是 | 模板名称（如「前台省纸版」） |
| base_preset | TEXT | 是 | 来源预设：`standard` / `compact` / `large_total` |
| schema_version | INTEGER | 是 | `template_json` 结构版本；P0 固定 `1` |
| template_json | TEXT | 是 | 完整模板配置 JSON（见 §5） |
| is_active | INTEGER | 是 | 是否为该门店当前生效模板（`0` 或 `1`） |
| version | INTEGER | 是 | 乐观并发版本号，每次保存加 `1` |
| updated_by | TEXT | 否 | 最后修改的操作员 ID |
| created_at | TEXT | 是 | 创建时间（RFC3339） |
| updated_at | TEXT | 是 | 最后更新时间（RFC3339） |

约束建议：
- 对 `(store_id, template_scope)` 在 `is_active = 1` 上建唯一索引，确保同一门店同一纸型同时只有一套生效模板。

---

## 5. 模板 JSON 结构（`schema_version = 1`）

### 5.1 顶层字段

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| schema_version | int | 是 | 固定 `1` |
| paper_width_cols | int | 是 | 固定 `48` |
| top_gap_dots | int | 是 | 店名后 `ESC J` 点数，合法范围 `0`–`40`（默认 `7`） |
| cut_feed_dots | int | 是 | 切刀前 `GS V 66` 点数，合法范围 `20`–`60`（默认 `26`，防止切坏 QR） |
| han_bitmap_font_px | int | 否 | 门店中文位图基准字号，合法范围 `16`–`40`（缺省取本机配置，默认 `22`） |
| blocks | array | 是 | 有序积木块数组，打印顺序即数组顺序 |

### 5.2 单个积木块（`blocks[]`）

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| id | string | 是 | 唯一块 ID（枚举见 §6） |
| visible | bool | 是 | 是否打印（`locked` 块必须为 `true`） |
| align | string | 是 | `left` / `center` / `right` |
| bold | bool | 是 | 是否 `ESC E` 加粗 |
| size_mode | string | 是 | `1x1` / `1x2` / `2x2`（P0 不含 `2x1`；表格/税率/认证句/票号仅允许 `1x1`） |
| gap_before_dots | int | 否 | 块前 `ESC J` 进纸点数，范围 `0`–`40` |
| custom_text | string | 否 | 仅 `custom_header` / `custom_footer` 可用，限长 200 字符 |

### 5.3 示例 JSON

```json
{
  "schema_version": 1,
  "paper_width_cols": 48,
  "top_gap_dots": 7,
  "cut_feed_dots": 26,
  "blocks": [
    { "id": "merchant_legal_name", "visible": true, "align": "center", "bold": true, "size_mode": "1x2" },
    { "id": "merchant_business_name", "visible": true, "align": "center", "bold": false, "size_mode": "1x1" },
    { "id": "merchant_address", "visible": true, "align": "center", "bold": false, "size_mode": "1x1" },
    { "id": "merchant_nif", "visible": true, "align": "center", "bold": false, "size_mode": "1x1" },
    { "id": "custom_header", "visible": false, "align": "center", "bold": false, "size_mode": "1x1", "custom_text": "" },
    { "id": "doc_identity", "visible": true, "align": "left", "bold": true, "size_mode": "1x1" },
    { "id": "mesa", "visible": true, "align": "left", "bold": false, "size_mode": "1x1" },
    { "id": "customer", "visible": true, "align": "left", "bold": false, "size_mode": "1x1" },
    { "id": "items_table", "visible": true, "align": "left", "bold": false, "size_mode": "1x1" },
    { "id": "totals_subtotal_tax", "visible": true, "align": "left", "bold": false, "size_mode": "1x1" },
    { "id": "totals_grand", "visible": true, "align": "left", "bold": true, "size_mode": "1x2" },
    { "id": "payments", "visible": true, "align": "left", "bold": false, "size_mode": "1x1" },
    { "id": "iva_summary", "visible": true, "align": "left", "bold": false, "size_mode": "1x1" },
    { "id": "certification_line", "visible": true, "align": "center", "bold": false, "size_mode": "1x1" },
    { "id": "atcud", "visible": true, "align": "center", "bold": false, "size_mode": "1x1" },
    { "id": "qr_code", "visible": true, "align": "center", "bold": false, "size_mode": "1x1" },
    { "id": "custom_footer", "visible": false, "align": "center", "bold": false, "size_mode": "1x1", "custom_text": "" }
  ]
}
```

---

## 6. 积木块清单与合规红线

| 块 ID | 名称 | 锁定 | 允许改 | 合规校验 |
|---|---|---|---|---|
| `merchant_legal_name` | 商户法定名称 | 是 | 对齐 / 加粗 / 档位 / 间距 | 不可隐藏、不可删 |
| `merchant_business_name` | 商户营业名 | 否 | 全样式 + 开关 | 无 |
| `merchant_address` | 商户地址 | 是 | 对齐 / 加粗 / 档位 / 间距 | 不可隐藏、不可删 |
| `merchant_nif` | 商户 NIF | 是 | 对齐 / 加粗 / 档位 / 间距 | 不可隐藏、不可删 |
| `custom_header` | 自定义页头文字 | 否 | 全样式 + 开关 + 文本 | 禁含伪造发票号/ATCUD 关键词 |
| `doc_identity` | 票号 + 日期 + 联次 | 是 | 票号加粗 / 间距 | 不可隐藏、不可删 |
| `mesa` | 桌号 | 否 | 全样式 + 开关 | 仅 `table_display_name` 非空时打印 |
| `customer` | 客户信息 | 是 | 对齐 / 档位 / 间距 | 不可隐藏、不可删 |
| `items_table` | 明细表（含表头） | 是 | 间距 | 不可隐藏、不可删 |
| `totals_subtotal_tax` | 不含税合计 / 税额 | 是 | 间距 | 不可隐藏、不可删 |
| `totals_grand` | 应付总额 TOTAL | 是 | 加粗 / 档位 / 间距 | 不可隐藏、不可删 |
| `payments` | 付款与找零 | 是 | 间距 | 不可隐藏、不可删 |
| `iva_summary` | Resumo IVA 税率汇总 | 是 | 间距 | 不可隐藏、不可删 |
| `certification_line` | 认证句（含 4 字哈希） | 是 | 对齐 | 必须位于 `qr_code` 之前 |
| `atcud` | ATCUD 编码 | 是 | 对齐 | 必须位于 `qr_code` 之前 |
| `qr_code` | 合规二维码 | 是 | 对齐 | 固定 module=6；不可隐藏 |
| `custom_footer` | 自定义页脚（如 Wi‑Fi/感谢语） | 否 | 全样式 + 开关 + 文本 | 默认关闭；开启时必须在 QR 之前或由认证评审确认（P0 默认限制在 `custom_header` 或 `payments` 之后、`certification_line` 之前） |

> **重要合规说明**：依据 [`fiscal-ft-receipt-layout.zh.md`](fiscal-ft-receipt-layout.zh.md) §2.3，「QR 后无业务字」。因此 P0 默认校验规则为：**`qr_code` 之后不得放置任何可见文本块**，避免 QR 下方出现业务字引发合规风险。

> **开发期平台提醒**：Windows 门店环境使用 GDI 渲染中文位图；macOS/Linux 开发环境为 stub。布局/字节流可在开发机校验，**最终字号比例与切纸留白须以 Windows + 真机 80mm 打印机试打为准**。

> **多机部署决策（待拍板）**：
> - **单机本地**：模板只存本机 SQLite（改动最小、断网可用，适合一店一台 Agent）。
> - **云端同步**：模板存云端按门店统一下发，本机 SQLite 做离线缓存（适合一店多台收银机或总部统一管理样式）。

---

## 7. API 设计与权限边界（最小集合）

全部 `/local/v1/setup/print-templates/*` 接口统一为 **`authAdmin`（仅 `admin` 可访问；`owner` 与 `cashier` 返回 `403 forbidden`）**；Admin 界面对应入口与面板统一使用 **`settings-admin-only`** 与 `canManageProvisioning()`，店主不可见。后台打印 worker 直接读取 SQLite 生效模板，不受界面权限影响。

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| GET | `/local/v1/setup/print-templates/presets` | `authAdmin` | 获取内置 3 套预设模板（`standard` / `compact` / `large_total`） |
| GET | `/local/v1/setup/print-templates/active?scope=receipt_80mm` | `authAdmin` | 获取当前门店生效模板（无自定义则返回 `standard` 预设） |
| PUT | `/local/v1/setup/print-templates/active` | `authAdmin` | 校验并保存当前门店生效模板（立即生效，带 `version` 乐观锁） |
| POST | `/local/v1/setup/print-templates/reset?scope=receipt_80mm` | `authAdmin` | 重置回官方 `standard` 默认模板 |
| POST | `/local/v1/setup/print-templates/test-print` | `authAdmin` | 用草稿 JSON + 示例 `Payload` 直接发一次测试打印（不落库） |

---

## 8. 编辑页面布局（三栏所见即所得）

1. **左栏（预设 + 积木列表）**：顶部下拉切换预设底稿；下面列出所有积木块，右侧带拖拽手柄，锁定块显示 🔒 图标并禁用删除/隐藏开关。
2. **中栏（实时 48 列预览）**：用等宽字体 1:1 模拟 80mm 纸面宽度；拖完、点完按钮即时重绘，不发网络请求；提供「示例小票 / 长商品名 / 带桌号」切换预览数据。
3. **右栏（属性面板）**：选中某一块后显示其对齐、加粗、`size_mode`（`1x1` 普通 / `1x2` 加高 / `2x2` 大号；受限块自动禁用不支持的档位）、块前间距、以及可选的自定义文本输入框。
4. **底部操作栏**：「测试打印」「恢复默认」「保存并立即生效」。

---

## 9. 分期落地计划

| 阶段 | 交付内容 |
|---|---|
| **P0（最小可用）** | 迁移 `021_print_templates.sql`；`print.RenderESCPOS` 支持读取 `TemplateConfig`（空配置字节级兼容现有默认）；校验器 + 5 个 API；前端三栏编辑器 + 3 套预设 |
| **P1（体验增强）** | 支持多套草稿命名保存、一键导出/导入 JSON、门店间复制模板、Logo 位图上传与灰度抖动打印 |
| **P2（A4 自由画布）** | 当出现 B2B A4 正式发票自定义需求时，接入 **`pdfme`（MIT）**，复用同一张 `print_templates` 表（`template_scope = 'invoice_a4'`） |

---

## 10. 备选与以后

| 方案 | 协议 | 说明 |
|---|---|---|
| **`pdfme`** | **MIT** | 最适合 P2 的 A4 PDF 自由拖拽 + 任意字号方案，纯免费可商用 |
| **`vue-plugin-hiprint`** | 外层 MIT / 核心 `hiprint` LGPL 或商业双协议 | 功能最像国内套打设计器；直接调用不改核心源码可免费商用，但若需修改核心代码则须遵守 LGPL 开源义务或购买商业授权 |
| **全热敏位图渲染** | 自研 | 虽可实现任意 px 字号，但打印慢、小字易糊、跨机器 DPI 不一致，不作为 80mm P0 主路径 |
| **FastReport / Stimulsoft** | 商业付费 | 能力最全但授权昂贵，当前阶段不采用 |
