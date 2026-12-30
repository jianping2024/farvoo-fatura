# 运输单（GR / GT）连不上税务局（2026-12-30）

运输单上报税务局（AT）的规则以本文为准。

## 规则

先在本机签名、占号、存单，再上报；上报只发生在存单之后（`service.reportMovement`）。单据用签名时的单号、ATCUD、开单日期上报，重报不变。

| `at_status`（`domain.MovementATStatus`） | 含义 | 能做什么 |
|---|---|---|
| 空 | AT 已确认（或旧单、补录单） | 打印、挂发票、作废 |
| `pending` | 没收到 AT 回信；不打印，先别发货 | 每分钟自动重报；可手动重报、作废 |
| `start_past` | 到起运时间仍没确认；不再报 | 到 AT 网站查：有就填代码，没有就作废重开 |
| `number_taken` | AT 说号码已存在（-3） | 到 AT 网站核对，填代码后完成并打印 |
| `rejected` | AT 明确拒绝 | 作废（不必再问 AT），改好重开 |
| `annul_pending` | 要求作废但没收到 AT 回信；单据仍有效 | 自动完成；期限是起运时间 |

- 一张未确认不影响后面开单。
- AT 确认前：不打印、不能重打、不能挂发票。
- 作废要带本单的 AT 代码。没有代码而 AT 答「号码已存在」（-3）或「已起运」（-13）：AT 有这张单，标为 `number_taken`，填了代码才能作废，用户勾选也不行。
- 作废一张 AT 从未确认、又不接受作废的单（`at_annul_unclear`）：用户勾选「我已经在税务局网站查过，那里没有这张单」后才作废。
- 还有未确认的运输单时，该系列不能停用（`series_open_at_at`）。
- 接口：`POST /local/v1/fiscal-documents/{id}/at-report`，`{}` 重报，`{"at_doc_code_id":"…"}` 填代码（审计 `AT_CODE_ENTERED`）。

## 法规依据

- 单据须在起运前开出并通信：DL 147/2003 第 5 条，[条文](https://www.pgdlisboa.pt/leis/lei_mostra_articulado.php?nid=372&tabela=leis&so_miolo=S)、[AT 问答](https://info.portaldasfinancas.gov.pt/pt/faturas/Pages/faqs-01005.aspx)。
- 只能在起运前作废；改起运时间须作废重开：AT 问答 5381、5418–5420。
- 运营商证明的线路故障可以打电话报备，并在起运后第 5 个工作日内到网站补录：AT 问答 5375、5437–5440。**程序没有做「电话报备后打印」。**
- AT 网站查询页面是否显示代码：官方资料没有明说，**未核实**。

## 场景

| 场景 | 结果 |
|---|---|
| 断网连开两张，联网后同号同日期重报并打印（GR、GT） | 【已验证】`TestTransport_OfflineIsReportedLater`；界面 GR |
| 同一开单请求重发 | 【已验证】`TestTransport_IssueRetriedReportsAgain` |
| -3 后填代码；非法代码、重复填写被拒 | 【已验证】`TestTransport_NumberTakenTakesTheCodeByHand`；界面 |
| 明确拒绝 → 作废 → 重开 | 【已验证】`TestTransport_RejectedIsAnnulledHere`；界面看到拒绝原因 |
| 过了起运时间：不再报；作废要先查网站 | 【已验证】`TestTransport_StartPassedUnconfirmed`；界面 |
| 已确认单断网作废，联网后完成 | 【已验证】`TestTransport_AnnulledOffline` |
| 断网作废拖过起运时间：请求取消，单据仍有效 | 【已验证】`TestTransport_AnnulledOfflineTooLate` |
| 未确认单断网作废 | 【已验证】`TestTransport_UnconfirmedAnnulledOffline`；界面 |
| 有未确认单时停用系列 | 【已验证】`TestTransport_SeriesWithOpenDocumentStaysOpen` |
| 后补代码后断电重启，不误报「数据被改」 | 【已验证】`TestTransport_LateCodeIsNoAlteration` |
| 一张在等 AT，另一张照常开 | 【已验证】`TestTransport_SlowATDoesNotBlockOthers` |
| 旧版数据库升级后旧单照常显示、作废 | 【已验证】旧版程序建库，新版打开 |

界面实测用本机假 AT（可切换断网 / 成功 / -3 / -1），走真实报文通道。GT 界面和真 AT 测试环境见 [2026-12-30-at-live-gr-gt.md](2026-12-30-at-live-gr-gt.md)：开单、补报、作废都已通过。
