# 本次改动业务场景测试报告：现金收款后开发票，钱箱不再弹第二次

分支 `fix/fiscal-drawer-double-kick`，基于 `main` f61c249（0.5.90）。没有真打印机、真钱箱。

## 1. 本次修改

- **根因**：现金或混合收款时，点餐系统发一次开箱指令；同一笔款的发票打印时，本机又按「付款含现金」弹一次。
- **终点形状**：谁收款谁开箱。发票的打印数据带上销售来源，点餐系统收的款，打印发票时不再开箱。
- **权威依据**：餐厅仓 `docs/product/collect-payment-receipt-iva.zh.md`（确认收款后开钱箱）。不改数据库、签名、SAF-T、AT 和小票内容。
- **唯一写法**：开箱判断只有 `print.ShouldAppendCashDrawerKick`；来源值只有 `domain.SourceFarvoo`（替换原来的 `billsync.SourceSystem`）；来源只由 `BuildPayload` 写入打印数据。
- **文件**：`domain/types.go`、`billsync/ticket.go`、`print/{payload,build,cash_drawer}.go`、`store/issue.go`、`service/bill_sync.go` 及测试。

## 2. 核心业务规则

- 【已实现】点餐系统：现金、含现金的混合付款，确认收款时弹一次；刷卡不弹。
- 【本次新增】点餐系统传来的发票，打印时不弹。
- 【已实现】本机直接开的 FT / FS：现金、混合弹一次，刷卡不弹。重打、NC、ND 不弹。

## 3. 详细测试场景

检查实际发往打印机的字节里有几条开箱指令（`TestDrawerOpensOncePerCollection`）。

| 场景 | 预期 | 结果 |
|---|---|---|
| 点餐系统现金发票 | 打印时 0 次 | 【已验证】pass |
| 点餐系统混合发票 | 打印时 0 次 | 【已验证】pass |
| 点餐系统发票重打 | 0 次 | 【已验证】pass |
| 本机现金 / 混合发票 | 1 次 | 【已验证】pass |
| 本机刷卡发票 | 0 次 | 【已验证】pass |
| 去掉新判断再测 | 测试失败 | 【已验证】确实失败，报「kicked 1 times」 |
| 小票内容、金额、SAF-T | 不变 | 【已验证】基线只多了来源字段，去掉后与旧基线逐字节相同 |
| 真机：现金收款后开发票 | 钱箱只弹一次 | 【未验证】需到店 |

## 4. mesa-local-product-test

N/A，点餐系统没有改动，不经 Mesa `:3000`。替代验收：上面的测试和第 5 节的回归脚本。

## 5. 实际测试结果

`go test ./...`、`go vet ./...`、Windows 编译通过。回归脚本 `manual-ft`、`cash-tender`、`reprint`、`local` 通过。`scripts/check-fiscal-agent.sh` 未跑，发布前须跑。

## 6. 风险与待确认

- 升级时还在排队、未打印的旧发票没有来源字段，会按旧规则弹一次。
- 点餐系统的开箱指令 60 秒没被取走就过期。以前之后打印发票还会弹一次，现在不会；可用「开钱箱」按钮。
- 「出纸蜂鸣」选「钱箱口脉冲」时，点餐小票仍会弹钱箱，这是原有设置，本次未改。
