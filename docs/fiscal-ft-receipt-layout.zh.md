# 税票 FT 小票版式（对照零售参考票）

> **状态：定稿**  
> **权威：是**  
> **对应实现：** `print.RenderESCPOS`（唯一）；热敏字形见 [`fiscal-thermal-text-encoding.zh.md`](fiscal-thermal-text-encoding.zh.md)  
> **参考样张：** VOZ / Pingo Doce（版式习惯）；店名等数据仍用本店 payload  
> **写作规范：** [`design-doc-standards.zh.md`](design-doc-standards.zh.md)

---

## 1. 范围

| 做 | 不做 |
|----|------|
| 居中抬头、单行明细、票号标签、合规脚（认证+ATCUD+QR） | 单独 `Hash:` 行；QR 下再印业务字；第二套 Render |
| 只用冻结 Payload | 写死店名/对方证号 |

---

## 2. P0 定法（本刀依据：样票原文 + 0.3.92 真机切坏）

| # | 定法 | 依据 |
|---|------|------|
| 1 | 票号：唯一 `documentNoPrefix(locale, document_type)` + `invoice_no`；**整行加粗**（`ESC E`）；日期/联次普通。前缀：FT=`Fatura No.:` / `Invoice No.:`；FS=`Fatura simplificada:` / `Simplified invoice:`；FR=`Fatura-recibo:` / `Invoice-receipt:`；NC=`Nota de crédito:` / `Credit note:`；ND=`Nota de débito:` / `Debit note:`（FS/FR/NC/ND **不加**额外 No.） | 市面样票分类习惯；语言见 [`fiscal-ui-locale.zh.md`](fiscal-ui-locale.zh.md) |
| 2 | 认证句：`{QRHashChars}-` + `Processado por programa certificado n.º {证号}/AT`（RG 为 `Emitido por…`；`n.º` 照印）；**禁止** `Hash:` 行；**超宽故意两行**（优先在 `programa ` 后折） | VOZ `/IJ6 -- Processado…`；Pingo `XLM/-Processado…` |
| 3 | 顺序：认证 → ATCUD → QR → 进纸切；QR 下无业务字 | 样票 QR 垫底；切前进纸见 §2.11 |
| 4 | ATCUD + QR **居中**；QR module **6** | VOZ 居中大 QR |
| 5 | 抬头居中 + 单行明细 | 既有定法，保留 |
| 6 | **TOTAL 突出**：加粗 + 倍高（`ESC E` + `GS ! 0x01`）；Liquido/IVA/付款普通 | VOZ：`TOTAL: … Euro` 明显大于邻行 |
| 6a | **现金实收/找零（可选）**：有 `payments[].tendered` 时，付款行后印 **Valor entregue** + **Troco**；无 tendered 则不印。唯一：`writePaymentBlock` | 零售收银习惯；非 CIVA 强制 |
| 6b | **优惠行（可选）**：有优惠的菜，明细行印**优惠前**金额，下一行印 `Desconto … -5.00`（英文票 `Discount`）；TOTAL 与 IVA 按实付。无优惠的票面不变 | 结账票据第 2 版 |
| 7 | **票面宽 48 列**（与厨打 `escposWidth` 一致）；虚线/金额行铺满 80mm；**禁止**再缩到 32 | VOZ/Pingo 样票铺满；0.3.95 真机 32 列右边空白丑 |
| 8 | **明细表头**：`formatItemLinesHeader` 唯一；Qtd/Preço 分列宽；**虚线夹住表头**（上虚线→表头→下虚线→明细）；**上下虚线与表头各紧贴一行、中间不插空行**（间距对称） | 零售样票隔离列头；避免 Qtd Preço 贴死、表头贴明细、上下疏密不一 |
| 9 | **店名**仅 `LegalName`：加粗 + 1×2（`GS ! 0x01`），印完恢复 1×1；店名下 **`ESC J 7`**（7 **点**，为 v0.4.40 的 15 点之半；**禁止** `ESC d`）；地址 / NIF / BusinessName 仍 1×1 | 王氏抬头观感；禁止把整段抬头都放大 |
| 10 | 有桌号时印 **`MESA: {table}`**（唯一 `formatMesaLine`；来自 `display_meta.table_display_name`） | 餐馆样票 |
| 11 | **纵向留白（软件）**：行高 **30 点**。店名后 **`receiptTopGapDots=7`**（`ESC J`）。QR 后：`writeQR` LF **30** + `GS V 66` **`cutFeedDots=26`**，合计 **56 点**（v0.4.40 合计 85 点之 **⅔**）。禁止 QR 后再印业务字 | 真机省纸；QR 横切时只增 `cutFeedDots` |

四字 = `compliance.QRHashChars`（已有）；斜杠是否出现取决于 Hash，不硬插。

**注：** 正常票面**不发 `ESC @`**（唯一 `receiptStreamBegin`：选码表 + `ESC 2`），避免固件自检进纸（约 3～5 mm）。`nil` payload 测试切刀仍可用 `ESC @`。

---

## 3. 票面顺序

```text
① 抬头（居中）：店名 1×2 加粗 → ESC J 7 点 → 地址/NIF（1×1）
② **票号行（加粗；前缀按 document_type）** / 日期 / 联次（左）→ 可选 **MESA:**
③ 客户（左）
④ 明细表：虚线 → 列头 → 虚线 → 单行明细（上下虚线与列头紧贴、不插空行）
⑤ Liquido / IVA（普通）→ **TOTAL（加粗倍高）** → 付款〔→ 可选 Valor entregue / Troco〕 → Resumo IVA
⑥ 认证句（居中，含四字前缀；超宽两行）
⑦ ATCUD（居中）
⑧ QR module=6（居中）
⑨ writeQR 末尾 LF（30 点）+ `GS V 66` 26 点进纸后切（合计 56 点）
```

---

## 4. 唯一写法

| 项 | 定法 |
|----|------|
| 渲染 | 仅 `RenderESCPOS` |
| 票面列宽 | 仅 `receiptWidth`（=48，与厨打一致） |
| 明细表头 | 仅 `formatItemLinesHeader` |
| 明细行 | 仅 `formatItemLine` |
| 认证票面拼装 | 仅 `formatCertificationFace` + 折行 `formatCertificationFaceLines` |
| 桌号行 | 仅 `formatMesaLine` |
| 票号标签行 | 仅 `formatFaturaNoLine` → `documentNoPrefix` |
| 拉丁/热敏字形 | `auto`：`escposenc.NeedsRaster` 为真（中文等 WPC1252 装不下）的整行仅 `escposbitmap.Line`；ASCII 与葡语重音 Font A + `escposenc.Windows1252`；见 [`fiscal-thermal-text-encoding.zh.md`](fiscal-thermal-text-encoding.zh.md) |
| 店名后间距 | 仅 `escFeedDots` → **`ESC J`** + `receiptTopGapDots`（禁止 `ESC d`） |
| 流前缀（撕口→内容） | 仅 `receiptStreamBegin`（禁止正常票面 `ESC @`） |
| 切前进纸 | 仅 `GS V 66` + `cutFeedDots`（与 `writeQR` 末尾 LF 合计 56 点） |

---

## 5. 验收

1. 输出含按类型的票号前缀（`documentNoPrefix`，跟 `payload.locale` + `document_type`）；无独立 `Hash:`  
2. **票号行前后有 `ESC E` 开/关加粗**；日期与联次行无加粗   
3. 认证在 ATCUD/QR 之前；含四字 + `Processado`  
4. QR 后至 cut 无业务 ASCII 行；切前软件进纸合计 **56 点**（30+26）  
5. `rg 'func RenderESCPOS'`=1；`Hash:` 拼接在 Render 中不存在  
6. `receiptWidth=48`；虚线与 `moneyRow` 行宽均为 48  
7. 店名后字节序含 **`ESC J`** + `receiptTopGapDots`（7 点），**不得**出现 `ESC d`
8. 正常票面流前缀为 **`receiptStreamBegin`**，**不得**含 `ESC @`

---

## 6. 实现状态

| 定法 | 代码 |
|------|------|
| 店名加粗倍高、TOTAL 加粗倍高 | 已落地 |
| **票号行整行加粗** | **已落地**（`RenderESCPOS`：`ESC E` 包 `formatFaturaNoLine`）；前缀唯一 `documentNoPrefix` |
| **MESA + 认证超宽两行** | **已落地**（`formatMesaLine` / `formatCertificationFaceLines`） |
| **纵向留白减半** | **已落地**（`receiptTopGapDots` / `cutFeedDots`；`TestRenderESCPOS_LayoutP0`） |
| **撕口→店名软前缀** | **已落地**（`receiptStreamBegin` 无 `ESC @`；`TestRenderESCPOS_SoftStreamBeginNoEscAt`） |

## 修订记录

| 日期 | 变更 |
|------|------|
| （既有） | 定稿：48 列、店名/TOTAL、认证→ATCUD→QR |
| 2026-08-25 | P0 #1：`Fatura No.` **整行加粗**（仅 `ESC E`，不倍高）；日期/联次普通；对齐店内样票观感 |
| 2026-08-25 | 实现落地：`RenderESCPOS` + `TestRenderESCPOS_FaturaNoBoldOnly` |
| 2026-08-25 | P0 #2/#10：认证超宽故意两行；Via 后 `MESA:` |
| 2026-09-01 | P0 #11：店名后 **7 点**（15 之半）；QR 后合计 **56 点**（85 之 ⅔）；`cutFeedDots=26` |
| 2026-09-01 | 撕口→店名：正常票面唯一 `receiptStreamBegin`（无 `ESC @`）；重打允许 `CREDITED_*`/`DEBITED_*` |

## 2026-12-28 修订（AT 认证第 1 批）

- 日期印 `AAAA-MM-DD HH:MM`（Despacho 8632/2014）。
- PF / CM / GR / GT / RG 必印 `Este documento não serve de fatura`；PF / CM / GR / GT 没有付款时不印现金。
- 0% 的行下一行印免税代码和官方文字，如 `M07 Isento artigo 9.º do CIVA`。
- 二维码：有税率的单据写 `I1:PT`，免税额写 `I2`；RG 写 `I1:0` 和 `L`；纠错级别 M。
- 更正票印 `Substitui (anulado): …` 和 `Data dos bens/serviços: …`。
