# 税号、挂账、运输单日期（2026-12-30）

## 规则

- 客户 NIF：只去掉空格、点、连字符（`ptnif.Clean`），剩下的必须正好 9 位数字并通过校验位；有字母或多一位就拒绝，不截断。
- 店铺 NIF：必须有效；开过第一张单据后锁定（`store.storeNIF`），其他资料仍可改。
- 挂账 `ACCOUNT`：销售票只有 FT 可以（`domain.CanBeOnAccount`）；写库时拒绝，界面选 FS / FR 时不显示。
- 运输单报 AT 的 `MovementDate` = 单据开单日期（AT 手册 1.8「Data de emissão」），作废重报用同一天。单据先存后报，见 [`2026-12-30-transport-offline.md`](2026-12-30-transport-offline.md)。

## 场景

| 场景 | 预期 | 结果 |
|---|---|---|
| `DE123456789`、10 位、13 位、`PT517535009`、全角数字 | 拒绝 | 【已验证】`TestNormalizeBuyer`；`DE123456789` 界面也提示 |
| `517.535-009` | 接受 | 【已验证】自动测试 |
| 店铺 NIF 改成 `123` / `999999990` | 拒绝，什么都不存 | 【已验证】`TestStoreNIF`；`123` 界面标红 |
| 开票后改店铺 NIF | `taxpayer_nif_locked`；界面只读 | 【已验证】自动测试 + 界面 |
| 开票后改城市 | 成功 | 【已验证】自动测试 |
| FS / FR 挂账 | 拒绝，不占号 | 【已验证】`TestOnlyAnFTCanBeOnAccount` |
| FT 选挂账后改成 FS | 改为现金并提示 | 【已验证】界面 |
| GR / GT 三天后起运，开单并作废 | 4 次都报开单日期 | 【已验证】`TestTransport_ATGetsTheIssueDate`（模拟 AT） |
| 等 AT 时店里开了一张 FT | 运输单照常开出 | 【已验证】`TestTransport_SaleWhileATAnswers` |
| 真 AT 测试环境 | — | 未测 |

## 保存门店不再清空商号和邮箱

保存门店会整体覆盖资料，而设置页以前没有商号、邮箱两个框，每次保存都把它们清空（2026-08-22 起）。现在两项都显示、都提交；`TestStoreFormSendsEveryTaxpayerField` 逐项核对后台字段与界面。

## 重新配对不再丢掉本机设置

配对以前写一份新配置，只抄回名单里的几项；AT 环境、AT 证书、局域网开关、厨房单选项都会丢。现在 `pairedConfig` 在旧配置上只写配对带来的内容（`pairing`），向导和命令行 `--code` 共用。换成另一家餐厅时，只去掉属于餐厅的打印机对应、营业时段和轮询设置。`TestPairingKeepsEveryOtherSetting` 逐项核对，以后新增的设置也在内。真机重新配对未测。

## 保存客户不再清空邮箱

| 场景 | 预期 | 结果 |
|---|---|---|
| 新建客户，输入已有税号 | 转为编辑那位客户 | 【已验证】界面 |
| 查询还没回来就点保存 | 后台拒绝 `customer_exists`，界面转为编辑 | 【已验证】界面 + 自动测试 |
| 改名后保存 | 邮箱、国家不变（表单不提交这两项） | 【已验证】界面 + `TestSavingACustomerKeepsWhatWasNotGiven` |

## 下拉框统一

所有 `<select>` 都由 `ui/select.js` 弹出自己的列表（样式照餐厅端 `NativeSelect`），后台页和两个打印机设置页共用；`<select>` 本身仍是控件，取值和事件不变。

| 场景 | 结果 |
|---|---|
| 登录、单据类型、付款方式、IVA、免税原因、时间、分页 | 【已验证】界面（Chromium） |
| 键盘上下、回车、键入跳转；Esc 只关列表不关弹窗；列表打开时 F9 不开票 | 【已验证】界面 |
| Safari 内核（WKWebView）点开并选中，只触发一次变更 | 【已验证】`select.js` 单独页面 |
| 打印机设置页 | 仅用其样式单独渲染过，未整页走流程 |
| 手机、平板触摸 | 未测 |
