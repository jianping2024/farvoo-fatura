# 本次改动业务场景测试报告：配置页手填网口打印机 IP

**日期：** 2026-12-02  
**仓：** farvoo-fatura（`apps/fiscal-agent`）  
**分支：** `fix/configure-manual-lan-printer`

## 1. 本次修改

| 项 | 说明 |
|---|---|
| 终点形状 | 扫描仍只发现本网段；店员可手填 LAN IP（默认 `:9100`）并入同一「网线打印机」列表；再扫描不冲掉手填；档口绑定/保存/试打路径不变 |
| 权威依据 | 已确认方案（跨段 `192.168.1.248` 扫不到 → 手填为正式入口，禁止靠改 `config.json`） |
| 唯一写法 | `normalizeManualLanPrinterAddr` / `rememberManualLanAddr` / `mergeLanPrinterList`（`wizard_ui_shared.js`）；configure + setup 共用 |
| 文件 | `wizard_ui_shared.js`、`configure_ui.html`、`setup_ui.html`、`ui_i18n.go`、`wizard_routes.go`（试打失败写 log）、`log_strings.go`、测试 |
| 不改 | `discover.go` 扫描网段算法；出纸 `tcpPrint` / winspool 路径 |

## 2. 核心业务规则

1. 手填接受 `IP` 或 `IP:端口`（可带 `tcp:` 前缀）；默认端口 `9100`；拒绝空、`winspool:`、非法 host/port。
2. 添加后进入内存 `manualLanAddrs`，与扫描结果、已保存 `tcp:` 映射经 `mergeLanPrinterList` 合并。
3. 点「重新扫描」只刷新扫描缓存，再走同一合并；手填项不丢。
4. 绑定/保存仍写 `station_printers`；保存后即使清空内存，下次打开仍由「已保存」合并回来。
5. 试打失败写入 `agent.log`（`log_test_print_fail`），不仅页面红字。

## 3. 详细测试场景

### 场景 1：规范化默认 9100

- **操作：** `normalizeManualLanPrinterAddr('192.168.1.248')`
- **预期：** `tcp:192.168.1.248:9100`
- **标签：** 【已验证】（node via `TestNormalizeManualLanPrinterAddrJS`）

### 场景 2：非法输入

- **操作：** 空串 / `winspool:POS` / `http://1.2.3.4`
- **预期：** `manual_lan_empty` / `manual_lan_invalid`
- **标签：** 【已验证】

### 场景 3：手填 + 扫描 + 已保存合并去重

- **操作：** scan 有 `tcp:192.168.0.10:9100`；手填与已保存均为 `tcp:192.168.1.248:9100`
- **预期：** 列表仅两台，248 不重复
- **标签：** 【已验证】

### 场景 4：唯一写法与两页接线

- **操作：** `go test` 嵌入 HTML/JS 断言
- **预期：** 三函数各定义一次；configure/setup 均含控件与调用；zh/en/pt 文案齐全
- **标签：** 【已验证】

### 场景 5：真机跨段手填绑档口试打

- **前置：** 前台 `192.168.0.x`，打印机 `192.168.1.248:9100` 已通；装本分支 Agent 并重启托盘
- **操作：** configure → 手填 248 → 添加到列表 → 档口选该 LAN → 保存 → 试打
- **预期：** 列表出现网线项；试打走 `tcp:…` 出纸；`agent.log` 成功记试打或失败记 `试打失败：…`
- **标签：** 【未验证】（需店端 Windows 托盘装本分支）

### 场景 6：再扫描不冲掉未保存手填

- **操作：** 手填添加后点重新扫描（尚未保存）
- **预期：** 手填 IP 仍在下拉 LAN 组
- **标签：** 【未验证】（逻辑已单测合并；真 UI 待店端）

### 场景 7：扫描回归（同网段）

- **预期：** 原扫描路径与 Windows 队列组行为不变
- **标签：** 【未验证】（未改 discover；代码路径保留）

## 4. mesa-local-product-test（本仓适配）

| 项 | 结果 |
|---|---|
| Mesa `:3000` | N/A ·【未验证】（不经 Mesa；改动仅 fiscal-agent 本地配置页） |
| 替代验收 | `go test -count=1 -run 'ManualLan\|WizardUI\|MappingSave\|ConfigureUI\|SetupUI' ./...` → pass |

## 5. 实际测试结果

| 场景 | 结果 |
|---|---|
| 1–4 自动 | pass |
| 5–7 真界面 / 店机 | 未跑；待装分支后验 |

## 6. 风险与待确认

- 店端需**重启托盘**（HTML/JS `go:embed`）才看到新手填区。
- 手填不探测 9100 是否通；仍靠试打门闩。
- 长期仍建议打印机与收银同网段；手填解决跨段可绑，不解决网络不稳。
