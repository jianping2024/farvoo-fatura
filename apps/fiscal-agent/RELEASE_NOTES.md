# Print Agent Release Notes

Each release section starts with `## X.Y.Z`. The release workflow reads the matching section and appends standard install instructions.

## 0.5.96

**普通小票印出优惠券明细**

升级前：

- **从 0.5.95 升级不改数据库**。从 0.5.94 或更早版本升级会改数据库，请先备份，并看 0.5.95 的说明。
- **餐厅要用会员优惠券，请先升级到本版，再打开会员功能**。旧版能照常打印，应付金额也对，但会把用券后的金额印成原价。

普通小票（预结账单、结账单和付款后的收据）：

- **用了优惠券时**：印原价、每项优惠减了多少，以及应付金额。优惠名称太长会换行，不会截断。
- **没用优惠券时**：小票和以前完全一样，店员打折也照旧。
- 税务单据（包括签名预结单）不变。

## 0.5.95

**断网也能开运输单；修复运输单作废被税务局拒绝；商品分货物和服务；开票页重新排版**

升级前：

- **请先备份数据库**：本版会改数据库（迁移 033），升级后不能直接退回旧版本。从 0.5.93 或更早版本升级，还要看 0.5.94 的说明。

升级后请检查：

- **商号和邮箱**：旧版每次保存门店资料都会把这两项清空。请到「设置」看一下，缺了就补上。
- **安装、维修等服务**：以前都按货物开票。没开过单据的商品，把类型改成「服务」；已开过的不能改，请用新编码新建。

运输单（GR / GT）：

- **断网也能开**：单据先保存，联网后自动上报税务局（AT），确认后自动打印。**没确认之前不要发货。**
- **一张没确认，不影响继续开下一张**。以前没收到税务局回信，后面的运输单都会开不出来。
- **没报成时说明原因和下一步**：可以重新上报、填入税务局网站上的代码，或作废重开。
- **修复：起运前作废会被税务局拒绝**。已经起运的仍不能作废，提示也改清楚了。
- **修复：上报的日期**改为开单日期，以前用的是起运日期。
- 不再显示「付款方式」和「实收金额」。
- 还有没确认的运输单时，不能停用该系列。

开票页新布局：

- **签发按钮固定在右下角**：换票种或出现提醒时都不会移动，也不会被挡住。
- **能看到更多商品**：商品区变宽、行距变小，商品名一般一行放得下。
- **付款方式、实收和找零固定在签发按钮上方**，开公司发票不用滚动去找。
- **「开钱箱」**在开票页移到签发按钮旁边；发票页不变。
- **左侧菜单**在较窄的窗口（1440 像素以下）收成图标加文字，所有页面都一样。
- **触摸屏**：数量框和删除按钮会自动放大。

开票：

- **商品类型**：商品可以选「货物」或「服务」，会写进 SAF-T。零售模式下，含服务的简化发票（FS）超过 €100（不含 IVA）会自动改开 FT。
- **挂账只能用 FT**：FS / FR 不再提供挂账。
- **客户 NIF**：多一位或带字母会提示错误，不再自动截成 9 位。

设置和客户：

- **门店 NIF**：必须有效，开过单据后不能再改。
- **修复：重新配对**不再丢掉税务局环境、证书、局域网访问和打印选项。
- **修复：保存客户**不再清空邮箱；输入已有的 NIF 会转为编辑那位客户。
- **下拉框**：各页面统一了样式。

## 0.5.94

**按税务局认证要求补齐开票规则：签名预结单、作废与更正、补录、备份和数据检查**

升级前：

- **请先备份数据库**：本版会改数据库（迁移 026–032），升级后不能直接退回旧版本。
- **升级后每个开票员要改一次 PIN**：第一次登录时会提示。
- **餐厅要用签名预结单，请先注册 CM 系列**：设置 → 系列与授权。

开票：

- **预结单（CM）**：有编号、有签名，写进 SAF-T，并和后来的发票关联。预结单和形式发票不能重复开票。
- **作废与更正**：FT / FS / FR、贷记单、借记单和收据可以作废；购方开错时可以一次作废并重开。
- **有借记单的发票也能冲销**；一张收据可以同时结清发票和它的借记单。
- **购方名称和地址**：FT / FR 可以填地址。没填全只提醒，照常开票。
- **供货日期、来源单据、付款方式**：写进票面或 SAF-T。混合付款可以分成现金和 Multibanco。
- **0% 税率**要选官方的免税原因。
- **已开过票的商品编码不能改名**：餐厅菜名变了，会自动用新编码开票。
- **先问一次再开**：数量 1000 起、金额为 0、借记超过原发票金额。

系列和补录：

- **停用并更换系列**：管理员填原因、输 PIN，再注册新系列。
- **补录**：手写发票和丢失的票据录进专用的补录系列。

备份和安全：

- **自动备份**：有改动时每小时一次，退出和升级前各一次；可以在设置里恢复。
- **外部备份**：没有设置 U 盘或另一块硬盘时会一直提示。磁盘不到 100 MB 又没有 24 小时内的外部备份时，要先备份才能开新单。
- **数据检查**：启动时和每 24 小时检查一次。已开出的票据被其他程序改动时，开票会停用，要导入软件商的技术报告才能继续（DL 28/2019 第 11 条）。
- **日期或时间不可信**时先停开，由开票员确认。

## 0.5.93

**错误提示改为界面所选的语言，并说清原因和下一步**

- **升级前请先备份数据库**：从 0.5.85 或更早版本升级会改数据库（迁移 025），升级后不能直接退回旧版本。从 0.5.87 或更新版本升级不改数据库。
- **不再弹英文提示**：中文界面下，部分错误以前会显示英文，例如导出 SAF-T 时的「no invoices in period」。现在显示「所选日期内没有可导出的单据，请换个日期」，英文和葡语界面也各有对应说法。
- **说清原因和下一步**：「校验未通过」「未找到」「没有权限」这类笼统提示，已按实际原因分开说明。店员处理不了的故障会带错误码，联系客服时请一并告知。
- **打印助手的配对页和打印机设置页**：错误提示同样改为界面所选的语言。
- **税务局（AT）拒绝系列注册时**：说明后面仍附上税务局的葡语原文。
- **修复**：没有托盘程序时，用命令单独打开配对页会直接退出。

## 0.5.92

**安装包换了图标，不再和 Agent 混淆**

- **升级前请先备份数据库**：从 0.5.85 或更早版本升级会改数据库（迁移 025），升级后不能直接退回旧版本。从 0.5.87 或更新版本升级不改数据库。
- **安装包图标**：`FarvooFiscalAgent-Setup-amd64.exe` 改为橙色盒子加向下箭头。以前它和已安装的 Agent 图标一样，下载到桌面后容易被当成多出来的快捷方式。
- **不变的**：已安装的 Agent、「OULIN 开票」和 Fiscal Client 安装包的图标。装完后，下载的安装包可以自行删除。

## 0.5.91

**修复：现金收款后再打印发票，钱箱会弹第二次**

- **升级前请先备份数据库**：从 0.5.85 或更早版本升级会改数据库（迁移 025），升级后不能直接退回旧版本。从 0.5.87 或更新版本升级不改数据库。
- **点餐系统收款**：现金或混合收款只在确认收款时弹一次钱箱，之后打印发票不再弹。刷卡仍不弹。
- **本机直接开的发票**：不变，现金和混合付款仍弹一次。
- **开箱指令没送到时**：如果收款时断网、钱箱没弹，打印发票不会再补弹，请点「开钱箱」。

## 0.5.90

**餐馆模式去掉扫码和条码内容**

- **升级前请先备份数据库**：从 0.5.85 或更早版本升级会改数据库（迁移 025），升级后不能直接退回旧版本。从 0.5.87 或更新版本升级不改数据库。
- **餐馆模式**：开票页不再提示扫码，改为输入编码、名称或点「选商品」；商品页不再显示条码列和条码设置。已存的条码不会删除。
- **餐馆模式的长数字**：购方名称、地址里的长数字不再被当成扫码拿走；在输入框输入 6 位以上数字时，也会显示候选商品。
- **商超模式**：不变。刚取得商超业态的店，重新登录后才会显示扫码内容。

## 0.5.89

**修复：一直在用，登录满 30 分钟也会被退出**

- **升级前请先备份数据库**：从 0.5.85 或更早版本升级会改数据库（迁移 025），升级后不能直接退回旧版本。从 0.5.87 或 0.5.88 升级不改数据库。
- **登录续期**：有操作就续期，连续 30 分钟没有操作才退出；从登录算起满 8 小时仍须重新输入 PIN。设置页等待总部激活时的自动查询不算操作。
- **退出登录**：点「退出登录」后，这次登录立即作废，还没返回的请求不会让它恢复。同一开票员在其他电脑上的登录不受影响。

## 0.5.88

**修复：点「设置」提示「请重新登录」并退回登录页**

- **升级前请先备份数据库**：从 0.5.85 或更早版本升级会改数据库（迁移 025），升级后不能直接退回旧版本。从 0.5.87 升级不改数据库。
- **点「设置」被退出**（0.5.84 起）：主机还没完成开票授权、打印助手的配对又已失效时，不再退出登录，改为留在设置并提示「打印助手的配对已失效，请重新配对」。看到这条提示后，仍需重新配对，才能完成开票授权。
- **接口变更**：总部拒绝打印助手的配对时，`POST /local/v1/setup/activate-from-cloud` 返回 403 `cloud_pairing_rejected`，不再是 401 `unauthorized`；后者只表示登录失效。

## 0.5.87

**界面文案统一，中 / 英 / 葡三语补齐（包含未单独发布的 0.5.86）**

- **升级前请先备份数据库**：从 0.5.85 或更早版本升级会改数据库（迁移 025），升级后不能直接退回旧版本。
- **购方名称**（0.5.86）：填了 NIF、没填名称时，发票名称改用 NIF，不再写成散客。没有 NIF 的仍为 `Consumidor Final`。已签发的发票不会改动。
- **客户列表**（0.5.86）：以前存错名称的客户标为「缺名称」并排在最前；新增「编辑」按钮，可以补上名称。
- **发货单 / 运输单（GR / GT）**（0.5.86）：收货方是 IVA 纳税人时，接口也要求填写名称，返回 `recipient_name_required`。
- **开钱箱按钮**（0.5.86）：位置仍在左下角，改为单独占一行，不再挡住列表。
- **统一叫法**：同一样东西只用一个名字，如开票员、主机、打印助手、档口、总部；开票电脑用「登记码」，打印助手用「配对码」。
- **修正提示**：不再指向已经不存在的按钮。
- **补齐三语**：打印模板、操作记录、「连接主机」窗口不再只有中文；「连接主机」窗口的语言跟随 Windows。
- **左下角开票员名字**：切换界面语言后仍显示本人名字。
- **接口变更**：`GET /local/v1/audit-log` 用 `summary_kind` / `summary_value` 取代 `action_label` / `summary`，`filter_actions` 改为代码列表；打印模板接口不再返回 `label` / `name`。

## 0.5.86

**修复：有 NIF 的客人被写成「Consumidor Final」；开钱箱按钮挡住发票列表**

- **升级前请先备份数据库**：本版会改数据库（迁移 025），升级后不能直接退回旧版本。
- **购方名称**：填了 NIF、没填名称时，发票名称改用 NIF，不再写成散客。没有 NIF 的仍为 `Consumidor Final`。已签发的发票不会改动。
- **客户列表**：以前存错名称的客户标为「缺名称」并排在最前；新增「编辑」按钮，可以补上名称。
- **发货单 / 运输单（GR / GT）**：收货方是 IVA 纳税人时，接口也要求填写名称，返回 `recipient_name_required`。
- **开钱箱按钮**：位置仍在左下角，改为单独占一行，不再挡住列表。

## 0.5.85

**单页开票（扫码优先）、商品条码、FS 法定限额，以及断线丢票修复**

- **升级前请先备份数据库**：本版会改数据库结构（迁移 023、024），升级后不能直接退回 0.5.84 或更早版本。
- **单页开票**：扫码框常驻，扫完按 `F9` 签发，立刻开始下一单；`F2` 数量、`F4` NIF、`F6` 付款、`F8` 实收、`Esc` 回扫码框，回车不会签发。扫码枪须设为扫完自动回车。没找到的码须处理完才能签发；未开完的单在换页、刷新、登录过期后仍保留。零售店登录后直接进开票页。
- **商品条码**：一个商品可有多个条码，在用条码不能重复，EAN 校验位错误会拒绝。开票时把标准码写进发票行，并导出到 SAF-T `ProductNumberCode`。新建商品不再覆盖已有编码，已保存商品的编码不能再改。
- **FS 法定限额**（CIVA art. 40 n.º 1，折后不含 IVA）：零售店卖货物、客人未提供 NIF 时为 €1000，其他情况为 €100，超过自动改开 FT。付款方式不再影响票种。
- **打印机断线丢票**：打印前检查网络连接，已断开就重连再打，不再把没打出来的票记成已打印。已知限制：刚拔网线或断电后立刻发送的票，仍可能误报已打印。
- **防止开错票**：每单从空表单开始；商品改价后按屏幕金额核对，不一致不开票；找零超过 €100 先确认。
- **NC / ND**：允许跨日开具。
- **新接口**：`GET /local/v1/products/lookup?code=` 按条码、再按商品编码精确查询；手工开票支持 `expected_total`，不一致返回 `409 price_changed`。

## 0.5.84

**安全加固、错误码规范化与本地服务可靠性提升**

- **终端备注权限收紧**：`PUT /local/v1/setup/terminals/{terminalId}/label` 改为 `authManager`，收银员不再能修改终端备注名。
- **Admin 界面防 XSS**：补齐商品列表、客户列表、客户 NIF 下拉联想、开票商品选择器与发票行 `data-inv` 属性的 `escHtml` 转义。
- **云端 401 错误码结构化**：`fiscalsigning` 新增 `ErrUnauthorized`，在 `service` / `api` 层映射为标准 `unauthorized`（HTTP `401`），前端可直接显示重新配对提示。
- **HTTP 超时、请求体上限与配对限流**：主 HTTP 服务补齐读写/空闲超时与 `10 MiB` 请求体上限；`fiscalsigning`、`billsync`、`cashdrawer` 统一增加 `30s` 默认超时；`POST /local/v1/setup/terminals/pair` 增加单 IP 失败限流（15 分钟 10 次）。
- **回归测试升级**：`scripts/fiscal-reprint-regression.mjs` 接入登录 Session 与虚拟工位并验证通过。

## 0.5.83

**发票端界面显示当前程序版本号**

- **健康检查接口返回版本**：`GET /local/v1/health` 响应新增 `version` 字段，直接复用 `software.Version()` 作为唯一来源。
- **多位置展示版本**：登录卡片底部、侧边栏「退出」按钮下方及「设置 → 概览」底部右侧（支持中 / 英 / 葡多语言标签 `系统版本 / Version / Versão`）统一展示当前版本号。
- **回归测试**：在 `mount_test.go` 中补充 `/local/v1/health` 版本字段与 Admin HTML 版本显示契约测试。

## 0.5.82

**在 `agent.log` 中记录发票同步任务（bill-sync）的成功与失败详情**

- **失败详情直出日志**：`billsync.Puller` 处理任务失败时，在回传 ack 前写入 `bill-sync: job=<id> failed code=<code> error=<message>`，现场无需再连数据库即可直接从 `agent.log` 定位如 `saft_text_invalid` 等具体字段与原因。
- **成功记录可追踪**：处理成功时记录 `bill-sync: job=<id> succeeded invoice_no=<no> document_id=<id>`，方便与云端订单核对。
- **单元测试**：新增 `TestIngestAndAckLogsFailureAndSuccess`。

## 0.5.81

**修复已有发票数据的本地库升级 022 迁移失败导致开票服务无法启动**

- **标准表重建迁移**：`022_invoice_ticket_v2.sql` 改为 SQLite 标准表重建方式，保留 `line_before_discount`、`discount_amount` 严格的 `TEXT NOT NULL` 约束（不加虚假 `DEFAULT`），并将已有行回填为 `line_before_discount = line_gross`、`discount_amount = '0.00'`。
- **迁移外键安全校验**：`store.DB.Migrate()` 仅在存在待执行迁移时于事务外关闭 `PRAGMA foreign_keys`，迁移完成后强制执行 `PRAGMA foreign_key_check` 并恢复开启。
- **透传开票启动错误**：`ensureFiscalStarted` 不再吞掉启动错误，打开开票窗口失败时直接弹窗显示真实原因，避免误报 `actively refused`。
- **回归测试**：新增 `TestMigrate022RebuildsNonEmptyInvoiceLines`，验证带数据旧库（含 `invoice_line_references` 引用）平滑升级与 `NOT NULL` 约束。

## 0.5.80

**打印模板仅限管理员可见与操作 + 结账单 v2 开票与 SAF-T 结算额修正**

- **打印模板权限收紧**：全部 `/local/v1/setup/print-templates/*` 接口统一收紧为 `authAdmin`；Admin 界面对应入口与面板改用 `settings-admin-only` 与 `canManageProvisioning()`，仅管理员可见与修改，店主与收银员不可见。
- **结账单 v2 开票与重试幂等**：支持从 checkout ticket v2 开具发票；按 `request_id` 区分收据与手动开单，避免重试幂等混淆。
- **SAF-T 结算额修正**：SAF-T `SettlementAmount` 改为不含税口径。

## 0.5.79

**新增 80mm 发票打印模板编辑模式（单机本地保存，保存即生效）**

- **本地模板存储与安全校验**：新增 SQLite 迁移 `021_print_templates.sql` 及 `print_templates` 读写层（含乐观锁版本号）；新增模板校验器（锁定合规必留块、禁止 QR 下方可见文本、限制切纸留白安全下限、拦截伪造发票关键词、P0 仅开放 `1x1`/`1x2`/`2x2`）。
- **唯一渲染入口升级**：`print.RenderESCPOSWithTemplate` 读取当前门店生效模板并实时生效，默认模板与既有 `fiscal-ft-receipt-layout.zh.md` 字节级一致，模板异常自动回退默认不阻塞开票。
- **统一中文基准字号**：正式税票位图渲染接入门店 `han_bitmap_font_px` 配置（默认 22），与厨打联保持一致。
- **管理接口与编辑界面**：新增 `/local/v1/setup/print-templates/*` 接口，并在后台「设置 → 打印模板（80mm 小票）」内嵌 3 套预设底稿（标准版 / 紧凑省纸版 / 大字总计版）、拖拽/上下排序、实时 48 列预览、样式调整、测试打印与恢复默认。

## 0.5.78

**合并 0.5.75–0.5.77 功能并修复打包测试与发版说明**

- **SAF-T 邮件发送（原 0.5.75）**：支持将已归档的 SAF-T 导出文件打包为 zip 并通过云端中继发送邮件。
- **金额舍入修复**：统一签发、NC/ND 与汇总流程中的金额计算，消除 `float64`/`REAL` 舍入漂移。
- **发票邮件发送（原 0.5.76）**：新增发票邮件云端中继、发送记录及 Admin 操作界面。
- **清理旧分单接口**：移除未使用的本地 bill-split allocation 接口。
- **修复弹窗与发版门禁**：统一发票邮件与 SAF-T 邮件弹窗的 `data-sheet-close` 关闭路径并接入 `closeModalById`；同步更新 `ui_toast_test.go` 断言；补齐发版说明。

## 0.5.74

**内置安装包简体中文语言文件（修复 0.5.73 打包失败）**

- 将官方 Inno Setup `ChineseSimplified.isl` 内置到 `apps/fiscal-agent/installer/languages/`，不再依赖打包机上的可选语言包目录。
- 包含 0.5.73 的安装包语言选择弹窗与 `--ui-locale` 透传功能。

## 0.5.73

**安装包支持启动时选择语言并透传为默认界面语言**

- Agent（`FarvooFiscalAgent-Setup-amd64.exe`）与 Client（`FarvooFiscalClient-Setup-amd64.exe`）安装向导均启用语言选择弹窗（`ShowLanguageDialog=yes`），支持英文、简体中文、葡语。
- Agent 安装完成后启动时通过 `--ui-locale=zh|en|pt` 透传所选语言，仅在 `config.json` 尚未设置 `ui_locale` 时写入，升级不会覆盖客户已有偏好。

## 0.5.72

**优化开票授权文案与等待激活自动轮询领取**

- 按钮文案按状态区分（中/英/葡）：未申请时为「申请开票授权」，已上报待激活时为「检查激活状态」，激活后为「已激活」。
- 上报后进入 `ops_activate_pending` 时，页面每 5 秒自动静默检查一次；Ops 点击「激活开票」后自动领取授权并更新为已激活（后台标签页自动暂停，切回恢复，成功/异常/离开页面自动清理计时器）。
- 修复等待激活期间状态刷新误将黄条重置为未申请、以及 `withBusy` 恢复旧按钮文案的问题。

## 0.5.71

**补充 OpsFiscalEntitled 拉取门店开票策略日志**

- `OpsFiscalEntitled` 调用 `/api/print-agent/fiscal-store-policy` 失败、返回为空或返回非 `restaurant`/`retail` 时不再静默吞错，改为打印包含 `api_base`、`store_id` 与错误详情的日志，便于快速定位冷启动卡在「等待运营开通开票」的原因。

## 0.5.70

**全店单据开具前拦截系统时钟回拨**

- 新增全店统一的时钟回拨校验：每次开具任何单据（FT、RG、NC、ND、GR、GT、PF）前，对比当前门店本地时间与店内已开单据的最新 `system_entry_date`。
- 若当前系统时间早于上一张单据，直接拒绝开单并返回 `clock_rollback` 错误码；同一秒内的连续开单仍允许通过。

## 0.5.69

**修复纯外文菜品单中文桌号不打印的问题（改为逐行按需判定）**

- 移除厨打单/收据/测试单的整票预扫描（`*NeedsBitmap`），与发票 FT 统一为「配置决定编码模式 + 逐行按 `NeedsRaster` 分流」，避免任何字段（中文桌号、分类大类等）被遗漏吞字。
- 纯葡语/英文行仍走打印机 Font A（WPC1252），含中文的桌号行在纯外文饮品/菜品单、开台单、预结/结账单上均可正常打印。

## 0.5.68

**移除已下线的 fiscal-clear 拉取；Realtime 防漏单**

- 服务端已删除 `pending-fiscal-clears` 接口，Agent 不再拉取/订阅 `fiscal_clear_jobs`，消除启动与重连时的 404 报错。
- Realtime 每 30 秒补偿拉取一次；90 秒收不到服务端消息或频道报错/关闭时自动补拉并重连，避免长时间“假在线”漏单。

## 0.5.67

**出纸蜂鸣（滴滴滴）可在配置页选择**

- 配置页 / 首次设置页新增「出纸蜂鸣」：关闭（默认）、ESC B（国产机）、BEL（Star）、钱箱口脉冲（外接蜂鸣器）。
- 切纸后响 3 声，所有小票生效；选完下一张起生效，用「测试打印」试听。

## 0.5.66

**配置页清理已删除档口的旧打印机映射**

- 档口列表只显示后台当前出品档口；本机残留的已删除档口编号不再出现、也不能再绑打印机提交。
- 成功读到档口后自动丢掉陈旧映射并写回本机；保存时服务端再滤一遍，避免 `invalid_station`。

## 0.5.65

**配置页可手填网口打印机 IP（跨段也能绑档口）**

- configure / setup：扫描旁增加「手填网口 IP」（默认 `:9100`），并入同一「网线打印机」列表；再扫描不冲掉。
- 扫描仍只扫本机 `/24`；手填是正式绑定入口，无需改 `config.json`。
- 试打失败写入 `agent.log`。

## 0.5.64

**可见品牌 OULIN + SAF-T / GR 作废 / Admin 一批**

- 用户可见产品名：Farvoo → **OULIN**（Agent / Client / 安装文案；与 shared brand 对齐）。
- SAF-T：行金额不含 VAT、官方 XSD 1.1；拒绝 Windows-1252/XSD 装不下的文本；审计批（header 身份、状态操作员、限额、归档、日期范围）。
- 发票挂 GR：校验买方；运输单作废上报 AT；`fiscal_clear_jobs` 认领与测试销售清空。
- Admin：壳滚动锁定；钱箱仅发票页；产品行打开与角关闭；「税票名称」→「葡语名称」。

## 0.5.63

**打印代理设置页：勾选框与字号行排版**

- setup / configure：`input` 整行样式不再套到 checkbox；数字 + `px` 用 `.inline-unit` 垂直对齐。
- 说明文字去掉负 margin；回归断言锁住唯一 CSS 写法。

## 0.5.62

**系列注册成功后按钮立即保持灰态**

- `withBusy` 结束不再无条件 `disabled=false`；服从 `data-fiscal-locked`。
- `setFiscalBtnLocked`：系列按钮（`applySeriesForm`）与「从运营同步」（`applySettingsStatusUI`）唯一锁写入口。

## 0.5.61

**冷启动建管理员须 Ops 已开通开票业态**

- 首位 `admin` bootstrap：须打印已配对，且 Ops 已保存 `fiscal_profile`（餐馆/商超）；未开通时登录页只提示等待，`POST bootstrap-owner` 同步拒绝。
- UAT：`FISCAL_ALLOW_LOCAL_PROVISION=1` 仍可旁路（与本地 PEM 同口径）。
- 签名「激活开票」仍在建管理员之后；唯一开通门 `OpsFiscalEntitled`。

## 0.5.60

**AT test 升级包（A1+A2 + Setup 预置 test）**

- **本包用途：** 对接 AT **test**（非 prod）。Setup/zip 安装 `at-certs\`（公开 `TesteWebservices.pfx` + `ChavePublicaAT.cer`）；启动时若 `config.json` 未写 `fiscal_at_env`，自动写入 `test` 与证路径（库为 `fiscal-test.db`）。已显式写 `mock`/`prod` 不改。
- **A1：** 系列 SOAP live（test）— Admin 注册得真 `validation_code`。
- **A2：** 运输 SOAP live（test）— Admin 开 GR/GT 得真 `ATDocCodeID`；失败关闭；脱敏 fixtures 入库。
- 近期 Admin：作废原因、作废视觉、发票 Tab 仅 ACTIVE 系列、FT 挂 GR、开票/Agent 图标拆分等。
- 下一刀：**A3 prod 门禁**（正式证；禁止本测试 pfx 打 prod）。

## 0.5.59

**AT live A0：共享底座（加密 / mTLS / SOAP 公共件）**

- 落地 `EncryptATAuth`（ChavePublicaAT：AES-128-ECB + RSA-PKCS1）、`LoadClientTLS`（TesteWebservices.pfx）、`BuildUsernameTokenXML` / `WrapSOAPEnvelope`、`LiveMaterialsFromEnv`（`FISCAL_AT_CLIENT_*` + 旧 TRANSPORT 别名）。
- 默认仍 `FISCAL_AT_ENV=mock`；不联网；系列/运输业务 SOAP 仍骨架（下一刀 A1）。
- 唯一写法各一份；单测无网回解 Password/Created、坏口令明确失败。

## 0.5.58

**档口小票强制一行 + 中文位图字号迁本机**

- 本机勾选 `station_name_one_line` / `station_note_one_line`（默认关）：开启后每个语种菜名 / 备注各自只打一行，超出硬丢弃（不加省略号）。闸门仅 `stationSlipKeepLines`。
- 中文位图字号 `han_bitmap_font_px` 改本机配置（打印配置页，默认 **22**）；出纸只听 Agent，忽略云端 payload 旧字段。
- 设置页 / 首次配对：热敏编码 → 中文位图字号 → 葡语菜名字号 → 菜名一行 → 备注一行。

## 0.5.57

**档口小票：葡语菜名字号可调（1×2 / 2×2）**

- 本机配置 `station_pt_name_size`（默认 `1x2`）：只控制出品联第一行菜名（通常葡语）的 Font A 字号；可选 `2x2` 与数量编号同大。
- 数量×编号、中文副名、备注、抬头、结账/预结不变。设置页 / 首次配对与「热敏文字编码」并列下拉，改完下一张档口票生效。

## 0.5.56

**开台票人数：A/C 并排 2×2 居中**

- 大人/小孩改为固定缩写 `A:n  C:n`，同一行、2×2、居中，与桌号同级醒目。
- 去掉三语 Adultos/Children/大人等开台人数文案字段。

## 0.5.55

**出品联数量乘号改为 ASCII x**

- 菜品行首「数量×编号」由 Unicode `×`（部分机型 2×2 Font A 空白）改为 ASCII `x`，例如 `1x 01`、`2x 43`。
- 唯一写法仍为 `stationSlipQtyCodeLead`。

## 0.5.54

**出品联：Mesa 直接跟桌号；副名中文改为 1×2**

- 桌号行去掉 `n.º`：由 `Mesa n.º:16A` 改为 `Mesa 16A`（空格分隔；预结/收据固定栏同口径）。
- 多语菜名第二语种（如中文副名）由 1×1 改为 1×2，与首名同倍高。

## 0.5.53

**BillSync：open_price 同行可不同单价**

- Farvoo 外卖/打包费等同 `item_code`、不同收银单价且 `open_price: true` 时，同码冲突只比名称 + VAT；目录行仍严格比对名称/单价/VAT。
- 每笔仍各自发票行；商品主数据保留首次单价。

## 0.5.52

**打印机映射页显示档口中文名**

- 「打印机设置」/ 首次配对：档口主标题跟界面语言走（中文界面优先中文名）；副标题列出与主标题不同的其它已填语言（`ZH … · EN … · PT …`）。
- 试打档口下拉与列表同一套主标题规则；逻辑只在 `wizard_ui_shared.js` 一份。

## 0.5.51

**出品联大类行改为 1×2 居中**

- `category_group_header` 行：倍高（1×2）、居中；仍原样文案、同类一次、受 `show_category_group` 控制、上下无分隔线。

## 0.5.50

**出品联恢复菜品大类行（受开关控制）**

- 当 `station_slip_options.show_category_group=true` 时，同类第一道菜前打印一行服务端下发的 `category_group_header`（原样，如 `(BEBIDAS)`）；同类只打一次。
- 缺省 / `false` / 无 options：不打大类行（与 0.5.44 后行为一致）。
- 大类行上下不加分隔线；菜与菜之间虚线照旧。样式：左对齐、1×1、加粗。

## 0.5.49

**日志记录每张单收到的中文字号**

- 每处理一张打印任务，`agent.log` 记一行：`print job <id> (<类型>): han_bitmap_font_px payload=<收到的值> used=<实际用的值>`。payload=0 表示云端没传这个字段（按默认 24 打）。
- 用于排查「功能设置里改了中文字号，出单却没变」。

## 0.5.48

**出品联：只有中文那一行才画成图片；中文图片字变细变清楚**

- 以前单子上只要有一个汉字，整块菜品都画成图片（葡文菜名也变成电脑字体、偏大）。现在按行判断：
  - 菜名不带中文（如 `3× 902 Café Cheio`）：打印机字体，和纯葡文单子一模一样；
  - 只有备注 / 副名是中文（如 `» 三分糖`）：只有这一行是图片，和菜名左对齐；
  - 菜名本身是中文：这一行（含 `3× 902`）整行画成图片。
- 单子语言为中文时同样按上面规则，不再整块画图。
- 画中文时关掉平滑边（之前笔画发粗发糊）。
- 自检页「BITMAP SIZE」改为按正式出单路径打 px=22 / 24 两组对比。

## 0.5.47

**自检页新增「中文图片字号对比」**

- 打码页自检（CODE PAGE TEST）末尾新增一段：先用打印机字体打一行参照 `3× 902 Café Cheio`，再用正式出品联的画图路径按 px=16 / 18 / 20 / 24 各打一组（含备注「三分糖」），看哪组和参照一样大。
- 再打同一张图两次（A 前面不开倍高，B 开倍高），看打印机会不会拿倍高开关把图片再拉高。
- 只加了自检内容，正式出单不变。

## 0.5.46

**开台小票：只印大人/小孩人数（无份数、无应付）**

- `receipt_variant=open_table`：`buildOpenTableSlip` 只打桌号 + 大人/小孩；不再打菜品行、「共 N 份」、应付金额。
- 档口出品联仍走 `buildStationTicket`，与开台票分路。

## 0.5.45

**中文出品联标题、桌号行不再加粗**

- 「出菜单」标题和「桌号 / 下单时间」行仍是 2×2 大字，但中文时不加粗，与下面不加粗的菜品行协调。葡文/英文出品联保持原样（加粗）。

## 0.5.44

**出品联去掉菜品分类行**

- 不再打印「(PRATOS)」「(BEBIDAS)」等分类标题行及其上下分隔线；菜与菜之间仍是虚线分隔。即使服务端仍下发 `show_category_group` / `category_group_header` 也不打印。
- 菜品顺序不变（仍按分类排序，再按点单顺序）。

## 0.5.43

**出品联编号与菜名拉开间距；设置页可选热敏文字编码**

- **间距：** 0.5.42 位图出品联上「2× 012」与菜名贴在一起（微软雅黑数字比打印机 2×2 字宽）。菜名列改为按编号实际宽度 + 24 点空隙起排，副名、备注同列对齐。
- **设置页：** 配置页与首次设置向导新增「热敏文字编码」下拉框——标准（推荐，中文转图片）/ 中文用打印机汉字库（需自检 B 正常）/ UTF-8 / 仅拉丁；选择即保存，下一张单据起生效。

## 0.5.42

**中文默认改为位图打印：任何品牌热敏机都不乱码**

- **根因：** 门店换新品牌热敏机后中文乱码——打印机自带汉字库（`FS &` + GBK）没有跨品牌标准，打印机也无法回报是否乱码。
- **默认（`auto`，界面「标准」）：** 葡语/英文仍用打印机字体；中文及其它超出 Windows-1252 的字转图片（`GS v 0`）。
- **字号对齐现票样：** 1×1 = 24 点汉字格；1×2 = 同字号逐点行加倍（与打印机倍高同法，瘦长）；2×2 = 48 点。出品联「数量× 编号」2×2 + 首个菜名 1×2 同行、副名 1×1、备注 1×2，与 0.5.41 版式一致；正式发票小票同样跟随倍高。
- **省纸：** 图片行按墨迹上下裁紧。
- **不丢行：** 图片渲染失败时本行改用打印机字体输出（中文显示为 `?`），并写日志。
- **可选：** `text_encoding=han_firmware` = 0.5.41 的打印机汉字库路径，仅码页自检中文 B 正常的门店使用；旧值 `bitmap` 自动并入默认。
- **字形差异：** 中文（及含中文行里的编号数字）为 Windows 微软雅黑字形，非打印机点阵字。

## 0.5.41

**出品联定稿：数量 + 编号 2×2 大字（不反白）；多语菜名分级字号**

- **根因：** 0.5.39/0.5.40 门店实测 `GS B` 反白编号块白字被热量糊掉；对比条选定 E（2×2 不加粗）。
- **菜品行：** 「`2× 012`」2×2、不加粗、不反白；第一个菜名 1×2 同行（底部对齐）；其他语言菜名 1×1、备注 `» …` 1×2，均缩进到菜名列下。
- 删除反白（`GS B`）与试打对比条；样张提示文案按新字号更新。
- `text_encoding=bitmap`：编号用 Han 大号、副名小号，同行图像底部对齐。

## 0.5.40

**出品联：菜品区取消加粗；试打新增「数量/编号」对比条**

- **根因：** 0.5.39 门店实测，菜名/备注 1×2 + `ESC E` 加粗后瘦高字发糊；反白编号块加粗后白字几乎看不清。
- **改法：** 菜名、副名、备注、编号块一律不加粗（与 0.5.38 旧版同字形）；编号块暂保留 `GS B` 反白（不加粗）。抬头 2×2 加粗不变。
- **试打：** 「打印出品联样张」后另出一张对比条，同一行「2× 020 Frango Piri-Piri」六种打法：OLD（0.5.39 反白加粗）、A 反白 1×2、B 反白 2×2、C 2×2 加粗、D 1×2 + 粗下划线、E 2×2。按门店实物选定后再改出品联。

## 0.5.39

**出品联（Pedido）改版：数量 + 编号反白置前，更易读**

- **抬头：** 「restaurant · 档口」1×1 居中；标题单独一行 2×2 加粗；桌号与下单时间 HH:MM 同一行 2×2 加粗；下一行人数 + 总份数（如 `4 artigos`）。
- **菜品行：** 行首「` 1× 001 `」1×2 加粗 + `GS B` 反白，菜名同行 1×2 加粗；第二个菜名（中文副名）不加粗、备注 `» 正常冰` 加粗，均缩进到菜名列下；菜与菜之间虚线分隔。去掉右侧 Qtd 列与「Artigos / Qtd」列头。
- **折行：** 菜名/备注按单词折行（不再从单词中间断开）。
- **页脚：** 一行：下单日期时间 + 「Impresso por」。
- 开台单（Abrir mesa）共用同一套抬头与菜品行。
- `text_encoding=bitmap`：反白在 GS v 0 图像上做像素反转（`GS B` 对位图无效）。
- 不支持 `GS B` 的老机型会把编号块打成普通加粗字，内容不丢。

## 0.5.38

**修复：备注汉字与菜名同高——汉字段禁止 FS !**

- **根因：** 0.5.37 备注对汉字发 `FS ! 0x80`（下划线），门店机上会清掉 `GS !` 倍高 → `Observação:` 瘦长、`多冰` 变矮。
- **改法：** `HanFirmwareLine` 只发 `FS &` + `GS !` + GBK + `FS .`；下划线仅 Font A `ESC -`。菜名与备注汉字同一字节路径。
- **唯一写法：** `escposenc.HanFirmwareLine(s, FontASize(…))`。删除 `HanUnderline` / `hanMode`。
- 定稿：[`docs/fiscal-thermal-text-encoding.zh.md`](../../docs/fiscal-thermal-text-encoding.zh.md)。

## 0.5.37

**修复：中文 1×2 改走 GS !（瘦长）；废除 FS ! 当字号**

- **根因：** 0.5.36 用 `FS ! 0x04` 当初「汉字 1×2」，门店实测是倍宽→中文变扁、列头「菜品/数量」换行；自检 **ZH B GS!1x2** 才与葡语同高瘦长。
- **改法：** 固件汉字段与葡语同一 `GS !`；当时仍留 `FS ! 0x80` 备注下划线（**0.5.38 已去掉**）。
- 自检 SIZE：ZH B / MIX 只调 `HanFirmwareLine`；保留 **ZH B FS!flat** 对比行。
- **唯一写法（0.5.37）：** `HanFirmwareLine(s, FontASize, hanMode)`（hanMode 已于 0.5.38 删除）。

## 0.5.36

**中文改走打印机汉字库（含 1×2 倍高）；出品联多语菜名**

- `auto`（默认）逐行分流：葡语/英文 Font A + `GS !`；含中文的行按段输出，中文段 `FS &` + GBK + `FS !`（1×2 = `0x04`，2×2 = `0x0C`，按当时 SIZE 自检），段前清 `GS !`、段后恢复；葡语重音段照常 WPC1252。**0.5.37 已改：字号改 `GS !`。**
- 码页自检单 SIZE 段新增 **MIX** 混打行：1×1、1×2、1×2 下划线（备注样式）、2×2（抬头样式）。
- 设置页试打新增 **「打印出品联样张（葡+中）」**。
- 新增 `text_encoding=bitmap`；出品联 `print_names`。
- **唯一写法（0.5.36）：** `LinePathFor` / `HanFirmwareLine` / `HanFirmwareSize`（后者已于 0.5.37 删除）。

## 0.5.35

**码页自检单：记下汉语 B + 新增 SIZE 1×2 试打**

- 文档钉死 pirata 中文段实测：**B `FS &` + GBK + `FS .`** 与参照一致；A / C 乱码。
- 自检单末段新增 **SIZE 1x2**：PT 1x1 / PT 1x2（`GS !`，同厨打正文）对照 **ZH B 1x1** / **ZH B GS!1x2** / **ZH B FS!1x2**（汉字倍高备选 `FS ! 0x04`）。看哪行和 PT 1x2 同高，即该机汉语能否用硬件倍高。
- **唯一写法：** `escposenc.SizeProbeRows`；整票仍 `buildCodePageProbe`。不改 `auto` 出纸（中文默认仍位图）。

## 0.5.34

**新增：GR 发货单 + GT 运输单（mock AT）**

- **GR（guia de remessa）：** 上路前 mock AT 运输通信 → 本机占号/Hash/ATCUD；可作废（N→A）；开 FT 时可挂 1..N 张 GR；进 SAF-T `MovementOfGoods`；不计入营收。
- **GT（guia de transporte）：** 独立系列与写路径；场景 `transfer`｜`customer`；状态仅 N/A（无 F、无挂 FT）；`ready_to_gt`；装卸/开运/AT 码；打印前缀「Guia de transporte」。
- **唯一写法：** GR=`IssueDeliveryNote`→`IssueGR`；GT=`IssueTransportNote`→`IssueGT`；共用 `at.TransportClient`（`MovementType` 分流）；迁移 `014_gr_delivery` / `015_gt_transport`。
- 回归：`scripts/fiscal-gr-regression.mjs`、`scripts/fiscal-gt-regression.mjs`（mock）。Live AT SOAP 仍随 A2，不挡本版产品化。

## 0.5.33

**新增：开台小票 `receipt_variant=open_table`（档口版式 + 一行金额）**

- Mesa 冷开台入队 `order_receipt` / `open_table` 后，本端按档口出品联 chrome 打一张开台单：一行标题（按 `print_locale`）+ 合计金额，走收银默认机。
- **唯一写法：** `receipt_variant=open_table` → `buildOpenTableSlip`；不走预结 `pre_bill` 文案/免责，不含付款行。
- 单测：`TestBuildOpenTableSlipStationChromeWithAmount`（en locale 断言）。

## 0.5.32

**修复：葡语重音菜（Água、Pêssego、Limão…）在厨打单上字变小、数量列错位、字体不一致**

- **根因：** 0.5.29 把所有带重音的行改成图片打印（微软雅黑），丢了倍高、比例字体导致 Qtd 列错位。
- **改回：** 与 0.3.83～0.5.28 一致——葡语/英文走打印机自带字体（`ESC t 16` + Windows-1252），只有中文等 Windows-1252 装不下的字才转图片。pirata 门店码页自检单实测 WPC1252 / CP860 / CP850 / CP858 全部正确。
- **唯一写法：** 自动模式下「这一行要不要转图片」仅 `escposenc.NeedsRaster`（Mesa 厨打/预结/结账与发票 FT 共用）。删除重复的 `HasNonASCII`、`LineUsesRaster`、`needsBitmapText`、`textModeForConfiguredChinese`。
- **码页自检单新增中文段：** 图片参照 + A 直发 GBK / B `FS &` + GBK + `FS .` / C `ESC 9 1` + UTF-8；末尾复位。中文出纸策略不变（仍走图片）。
- 设置页「热敏文字编码」说明文案同步更新。

## 0.5.31

**新增：设置页「打印码页自检单」（诊断用，不改出纸策略）**

- 设置页试打区新增按钮：打印一张自检单，顶部是固件无关的位图对照行，下面按 CP850 / CP860 / WPC1252 / CP858 各打一行同样的葡语重音字母（每行标 `n=`）。门店找出与对照图一致的那一行，即可知道该机固件认哪个 `ESC t` 码页。
- 历史上只试过 WPC1252、UTF-8、GBK；CP850 / CP860 / CP858 此前未试过，本版用于现场验证。
- **唯一写法：** 自检单各码页行=`escposenc.CodePageProbeRows`；整票=`buildCodePageProbe`；发送=复用 `/api/test-print`（`kind: "code_page"`），设置页走 `sendTestPrint`。
- 不自动改配置，`auto` 位图出纸路径不变。详见 [`docs/fiscal-thermal-text-encoding.zh.md`](../../docs/fiscal-thermal-text-encoding.zh.md) §5。

## 0.5.30

**修复：Settings 保存档口映射 / 换餐厅重新配对后，新单不打、要重启才恢复**

- **根因：** Notifier 判断「这单接不接」用的是启动时的配置快照；启动后保存的映射（或换绑餐厅后重配的映射）不生效，新单被静默跳过，云端一直 pending。
- **唯一写法 · 接单读配置：**仅 `freshAdmitConfig`（读盘，读不到退回快照）；**唯一写法 · 接单判断 + 跳过日志：**仅 `admitJob`（Realtime 事件 / 补拉 / 轮询同一入口）。
- 跳过的单写日志：`skip job <id> (type=…): 原因`（同单 60s 一次）。
- 未覆盖：改映射之前漏掉的旧单仍待下次重连补拉（超 10 分钟按过期处理）；换餐厅后发票模块 store / 营业时间仍需重启托盘才更新。
- 钉死：`TestFreshAdmitConfigSeesMappingSavedAfterStart`；`TestAdmitSkipIsLogged`；`TestSoleAdmitPath`。

## 0.5.29

**热敏文字编码：非 ASCII 固件无关位图（葡语重音）**

- **定稿** [`docs/fiscal-thermal-text-encoding.zh.md`](../../docs/fiscal-thermal-text-encoding.zh.md)：`auto` 下含非 ASCII 的**整行**仅 `escposbitmap.Line`（GS v 0）；ASCII 仍 Font A；`utf8`/`latin` 为逃生口。
- **唯一写法：** policy=`escposenc.NormalizeThermalEncoding` / `HasNonASCII` / `LineUsesRaster`；行位图=`escposbitmap.Line`；Mesa=`textModeForThermal`+`escposWriter.text`；FT=`emitThermalLine`+`SetThermalEncoding`。删除重复的 `escpos_bitmap_text_{windows,stub}.go` 行渲染。
- Mesa 厨打/预结/结账与 FT 同规则；恢复 pt-PT chrome 重音（`Preço`/`Líquido`/`1ª Via`/`Observação`…）；禁止去重音躲码页。
- 设置页文案：热敏文字编码；`latin` 标明 Epson/排障。SAF-T 仍 Windows-1252（分轨）。
- 钉死：`TestRenderESCPOS_AccentEncoding`（auto→GS v 0）、latin 逃生口、pt station/receipt 无 UTF-8 重音直出。

## 0.5.28

**首次配置向导：语言选择放第一步**

- Admin 未就绪向导步骤：`lang` → `store` → `series`；复用唯一 `#uiLocaleSelect`（概览日常入口不变）。
- 步进键 `fiscal_settings_wizard_step_v2` + `lang_ok`；下一步按 nav 语义；语言 PUT 失败不前进。
- 定稿 [`fiscal-ui-locale.zh.md`](../../docs/fiscal-ui-locale.zh.md)；钉死 `TestAdminWizardLanguageFirstUnique`。

## 0.5.27

**Realtime 续期 token 不再冲掉档口打印机映射**

- **唯一写法 · token 落盘：**仅 `persistRealtimeSessionTokens`（先读盘 → 只改 access/refresh → 写回；读盘失败不写）。禁止 `saveConfig(r.configPath, r.config)` 用过期内存整文件覆盖。
- `ensureFreshAccessToken` 成功后 `r.config = merged`，内存与盘上 `station_printers` 一致。
- 钉死：`TestPersistRealtimeSessionTokensPreservesStationPrinters`；`TestEnsureFreshAccessTokenPreservesDiskMappings`；`TestSoleRealtimeTokenPersistWriting`。

## 0.5.26

**PF（Fatura pró-forma）：形式发票**

- **唯一写法 · 签发：**仅 `service.IssueProforma` → `store.IssuePF`（独立 PF 系列 / Hash / ATCUD）；禁止用 `IssueFT` 冒充 PF。
- **唯一写法 · 作废：**仅 `service.AnnulProforma` → `store.AnnulPF`（`N`→`A`）；已 `F` 禁止作废。
- **唯一写法 · 挂真票：**仅 `store.IssueFT` 事务内 `linkProformaInTx` → `invoice_proforma_references`；FT/FS/FR 挂上即 PF=`F`；签后禁补挂/解挂。
- SAF-T：WorkingDocuments（`WorkType=PF`）；真票行 `OrderReferences`；营收汇总排除 PF。
- Admin：PF 系列 / Tab / 开真票 / 作废；权威 [`fiscal-pf.zh.md`](../../docs/fiscal-pf.zh.md)。
- 钉死：`scripts/fiscal-pf-regression.mjs`（PF-01…10 + FR→F / 作废闸门）。

## 0.5.25

**bill_sync：混合付款分行 + FS 超 €100 升 FT**

- **唯一写法 · 付款拆行：**仅 `billsync.ApplyPaymentOverride` 消费顶层 `payment_lines` → 多行 `sale.Payments`；`MIXED` 无 lines / 缺 CASH+MULTIBANCO → fail-closed。禁止票面/落库只写一行 MIXED。
- **唯一写法 · FS→FT 升票：**仅 `domain.ApplyFSGrossLimit`（门槛 `FSGrossLimitEUR=100.00`）在 `IssueDocument` 查系列前调用；含税总额 >100 的 FS 请求签成 FT。禁止第二套阈值/并联 `fs_amount_threshold` 读路径。
- 钉死：`TestApplyPaymentOverride_MixedRequiresLines`；`TestApplyFSGrossLimit`；`TestIssueDocument_FSOver100BecomesFT`。

## 0.5.24

**Farvoo「打印发票」重打：复用现有 ReprintDocument（同 bill_sync 管道）**

- **唯一写法 · 重打：**`IngestBillSyncJob` 见 `reprint_document_id` → 仅调已有 `ReprintDocument`（不重签）；ack 带回 `invoice_no` + `document_id`。
- **唯一写法 · ProcessJob：**`(invoiceNo, documentID, error)` → pull ack；禁止第二套 hang-queue / 浏览器直连 Local reprint。
- 钉死：`TestIngestBillSyncJob_ReprintUsesExistingDocument`；`TestProcessBillSyncJob_ReturnsInvoiceNo`（含 document_id）。

## 0.5.23

**Farvoo CASH 收款：挂账式开钱箱（cloud hang-queue）**

- **唯一写法 · 踢箱：**仅 `KickCashDrawerOnLocalDefault` → `KickCashDrawerAtStation` → `CashDrawerKickBytes`（本机默认站）；禁止浏览器直连 Local 开箱，禁止第二路 ESC p。
- **唯一写法 · 拉取：**仅 `pullCashDrawersOnce` → `cashdrawer.Puller.PullAndKick`（GET pending-cash-drawer-opens → kick → ack）；Realtime `cash_drawer_jobs` 与 print/bill_sync 同 join，Polling 同环兜底。
- 钉死：`TestBillSyncRealtimeSubscribeIncludesCashDrawer`（join + doorbell + poll 均会 `pullCashDrawersOnce`）。

## 0.5.22

**付款方式：挂账排在「其他」之上**

- **唯一写法 · 付款码顺序：**仅 `domain.knownPaymentMethods`（`ACCOUNT` 紧挨 `OTHER` 之上）；Admin `PAYMENT_METHODS` 同序。
- 钉死：`TestKnownPaymentMethodsStable` / `TestAdminPaymentMethodKeysMatchDomain`。

## 0.5.21

**Admin setup 缓存：登录摘要与会话完整状态分家**

- **唯一写法 · 登录匿名 status：**仅 `loadLoginSetupPublic` → `loginSetupPublicCache`（`bootstrap_required`）；禁止写入 `setupStatusCache`。
- **唯一写法 · 会话 SetupStatus 缓存：**仅 `refreshSetupStatus` / `applySetupStatusFromResponse` 写入；`ensureSetupStatus` 只信 `isFullSetupStatus`（有 `taxpayer_ok`）。
- 修复：登录页 Public 污染缓存 → 进 App 后 NC/ND/RG 详情按钮不出现，逛设置才「忽然」出现。
- 钉死：`TestAdminSetupStatusCacheSplit`；`loadLoginOperators` 禁触 `setupStatusCache`。

## 0.5.20

**安装器 EULA（同意条款才能继续）**

- **唯一写法 · 条款正文：**仅 `installer/LICENSE.txt`（Agent + Client 共用同一份）。
- **唯一写法 · 挂接：**两个 `.iss` 各一行 `LicenseFile=LICENSE.txt`；禁止第二份 EULA / `wizard-before` 塞同意条款。
- 钉死：`TestInnoLicenseFileSolePath`。

## 0.5.19

**开票壳默认最大化（修上半截被裁）**

- **唯一写法 · 壳启动态：**仅 `maximizeShellHWND`（`SW_SHOWMAXIMIZED`）在 `runWindowOnThread` 创建后调用一次；禁止居中固定窗作为可见启动态。
- CreateWindow 的 `1280×860` + `Center` 仅作还原矩形；设置小窗不 maximize。
- 钉死：`sole_path_test`（定义/调用各一份；HTML 路径禁 maximize）。设计 [`fiscal-client-webview.zh.md`](../../docs/fiscal-client-webview.zh.md) §7。

## 0.5.18

**RG 收款收据（Recibo）**

- **唯一写法 · RG 签发：**仅 `service.IssueReceipt` → `store.IssueRG`（`POST .../receipts`）；原票仅 FT；未收余额仅 `ReceiptRemainingForInvoice`。
- **唯一写法 · RG→FT 引用：**仅 `invoice_receipt_references` + `ReceiptOriginalForDocument`（不复用 line_references）。
- **唯一写法 · SAF-T Payments：**仅 `LoadSAFTPaymentsForPeriod` + `saft.writePayments`（`PaymentType=RG`）；RG **不**进 SalesInvoices。
- **唯一写法 · 挂账付款：**`domain.PaymentAccount` 不计开票时已结；Admin 付款可选 ACCOUNT。
- Admin：FT 详情「登记收款」；发票 Tab / 可选 RG 系列；票号前缀 `Recibo:`。
- 回归：`scripts/fiscal-rg-regression.mjs`；设计 [`fiscal-rg.zh.md`](../../docs/fiscal-rg.zh.md)。

## 0.5.17

**Admin i18n 残留一次收齐（多 attr / 来源列 / 系列状态）**

- **唯一写法 · `data-i18n-attr`：**仅 `FiscalAdminI18n.apply` 按空白拆多属性（`aria-label title`）；并设 `document.title = t('brand.name')`。
- **唯一写法 · 发票来源文案：**Go 只吐 `table_display_name` / `split_name`（`orderSourceFromMeta`）；屏幕仅 `formatInvoiceOrderCell` → `orders.source.table*` / `sale`；删 `order_label` 中文拼接。
- **唯一写法 · 单据/打印状态：**仅 `formatInvoiceDocStatus` / `formatInvoicePrintStatus`（详情抽屉）。
- **唯一写法 · 未激活云状态：**`applySettingsStatusUI` 补 `settings.series.sync_hint` 分支；静态壳挂同一 key。

## 0.5.16

**商品 IVA：大陆三档下拉**

- **唯一写法 · 商品税率选项：**仅 `PRODUCT_VAT_RATES`（`23.00` / `13.00` / `6.00`）+ `DEFAULT_PRODUCT_VAT`（`13.00`）+ `productVatOrDefault` + `fillProductVatSelect`；`#pVat` 为空 `<select>`，禁止自由输入。

## 0.5.15

**FR 产品化 + 票号行按类型前缀**

- **唯一写法 · 销售类型解析：**仅 `domain.ParseSaleDocumentType`（FT/FS/FR）与 `domain.ParseBillSyncDocumentType`（账单仅 FT/FS）。
- **唯一写法 · 可纠正原票：**仅 `domain.IsAdjustableOriginalDocumentType`（含 FR）；Admin `SALE_DOC_TYPES` 对齐。
- **唯一写法 · 票号行前缀：**仅 `print.documentNoPrefix` → `formatFaturaNoLine`（FT 保留 No.；FS/FR/NC/ND 种类名+`:`）。
- Admin：手工下拉/发票 Tab/可选 FR 系列卡；`ready_to_issue` 不依赖 FR；认证 C2.2 可签 FR。

## 0.5.14

**现金实收默认 = 应收**

- **唯一写法 · Admin 现金实收同步：**仅 `syncCashTenderWrap`：选 CASH 时实收默认填应收；未改过（空或仍等于上次应收）则随应收更新；收银员改过则保留；找零仍由此处重算。

## 0.5.13

**发票 hub：净营业额 / 现金 / 非现金 + 开票电脑冻结**

- **唯一写法 · 净营业额汇总：**仅 `store.InvoiceRevenueSummary` → `GET /local/v1/fiscal-documents/revenue-summary`（日期 + 可选 `fiscal_terminal_id`；**不受**票种/搜索影响）。口径：FT+FS+FR+ND 进桶、NC 按主付款从对应桶扣；MIXED→非现金；净额=现金+非现金。
- **唯一写法 · 开票电脑冻结：**仅 `api.resolveIssueFiscalTerminal` + `store.requireFiscalTerminalFreeze`；列 `fiscal_terminal_id` / `fiscal_terminal_label`（迁移 `011_invoice_fiscal_terminal.sql`）；本机哨兵 `domain.LoopbackFiscalTerminalID`；展示名仅 `domain.FiscalTerminalDisplayName`（备注空→IP）。
- **唯一写法 · 跨日 NC/ND 禁止：**仅 `store.assertCorrectiveSameInvoiceDate`（原票 `invoice_date` 须等于冲销/借记当日）。
- **唯一写法 · 付款落库：**仍仅 `insertInvoicePayment`（空 method→CASH；未知 method / 空 amount 拒写）。
- **唯一写法 · Admin hub UI：**仅 `renderInvoiceHubStats` / `refreshInvoiceHubStats`；三枚横条 + 开票电脑下拉；列表刷新顺带刷汇总。

## 0.5.12

**发票类型筛选：去掉英文/代码副标**

- 发票列表类型 tab（全部 / 完整发票 / 简式发票 / 冲销单 / 借记单）不再显示 `ALL` / `FT` / `FS` / `NC` / `ND` 副标，仅保留 i18n 主文案。

## 0.5.11

**现金实收 / 找零：UI + 票面两行 + 落库**

- **唯一写法 · 计算：**仅 `domain.ApplyCashTender` / `ApplyCashTenderToSale`（服务端重算 `change_due`；`amount` 仍为结算额）。
- **唯一写法 · 落库：**仅 `store.insertInvoicePayment`（列 `tendered` / `change_due`；迁移 `010_invoice_payments_tendered.sql`）。
- **唯一写法 · 票面：**仅 `print.writePaymentBlock`（有 tendered 才印 Valor entregue / Troco）。
- **唯一写法 · Admin UI：**仅 `bindCashTenderUI` + `syncCashTenderWrap` + `readCashTenderedOrToast`；开票/分单各一 wrap（`#invCashTenderWrap` / `#splitCashTenderWrap`）。
- API：`tendered` 进 manual issue 与 bill-draft issue；非 CASH 或空 tendered → 不写不印。

## 0.5.10

**开钱箱：content 左下固定 + 主按钮样式**

- **唯一写法 · 开箱壳层：**仅 `#mainChrome` / `.main-chrome`（`position: fixed; left: calc(224px + 1.75rem); bottom: 1.25rem`）；窄屏 `left: 1.75rem`；禁止顶栏右上 / 侧栏脚第二入口。
- **唯一写法 · 开箱按钮等级：**仅主按钮（`#btnOpenCashDrawer.btn-drawer`，无 `secondary`）；尺寸/阴影仅 `.btn-drawer`；禁止再造第四种 button level。

## 0.5.9

**钱箱：主区开箱 + 现金签发自动踢 + pin2/pin5**

- **唯一写法 · ESC/POS 开箱字节：**仅 `print.CashDrawerKickBytes` / `AppendCashDrawerKick`（`ESC p`）；禁止第二套 kick。
- **唯一写法 · 自动踢门闩：**仅 `print.ShouldAppendCashDrawerKick`（ORIGINAL FT/FS + CASH/MIXED）；REPRINT / NC / ND 不开。
- **唯一写法 · Worker 追加：**仅 `worker.RunOnce` 在 `RenderESCPOS` 后按门闩追加；pin 仅 `CashDrawerPinFn`。
- **唯一写法 · 手动开箱 API：**仅 `POST /local/v1/cash-drawer/open` → `handleOpenCashDrawer`；Admin 仅 `openCashDrawer`。
- **唯一写法 · pin 配置：**仅 `GET|PUT /local/v1/setup/cash-drawer`；Agent `config.json` `cash_drawer_pin`（`loadAgentCashDrawerPin` / `setAgentCashDrawerPin`）；fiscal-local 仅 `print.PinPrefsFile`。
- **UI：**主区 `#mainChrome`「开钱箱」；设置 → 设备 pin2/pin5 + 测试开箱；**不**进托盘。

## 0.5.8

**签发时刻：含秒，格式 MM/dd HH:mm:ss**

- **唯一写法 · 带秒时刻：**仅 `formatMdHms` → `MM/dd HH:mm:ss`（`Europe/Lisbon`）；终端最近使用同此。
- **唯一写法 · 签发时刻单元格：**仅 `formatInvoiceWhenCell`（列表 + 详情）；禁止再走无秒的 `fmtTime`。

## 0.5.7

**登录进壳：落地页数据就绪后再亮 shell（不再空表晃一下）**

- **唯一写法 · 视图数据加载：**仅 `loadViewData`（invoices / products / customers / bills / settings）；`showView` 只切 chrome 后 `await loadViewData`。
- **唯一写法 · 登录亮壳：**仅 `revealAppShell`（唯一 `$('#app-shell').on`）；`enterApp` 必须先 `await showView('invoices')` 再 reveal。
- **唯一写法 · CTA focus 门闩：**仅 `appShellIsOn`；shell 未亮时 `focusHomePrimaryCta` 直接 return（去掉临时 suppress 旗标）。

## 0.5.6

**登出清场：列表页码 / 筛选 / 日期不再带到下次登录**

- **唯一写法 · 登出列表清场：**仅 `resetAdminListSessionState`（只由 `forceLogout` 调用）；清空发票 / 商品 / 客户 / 账单 / 操作记录的页码、搜索、tbody、分页条，以及开票员/终端表与 hub 统计。
- **唯一写法 · 发票日期复位：**仅 `date-range.js` 的 `resetToDefault`（无 `onChange`）；无控件时删 `fiscal_invoice_date_range_v2`，下次默认今天。
- **票型 Tab：**登出回「全部」；禁止同页重登闪出上一屏第 N 页或旧筛选。

## 0.5.5

**列表翻页导航改为图标（对齐 restaurant）**

- **唯一写法 · 翻页导航可见控件：**仅 `list-pagination.js` 的 `PAGER_ICON_SVG` + `__icon-btn`（first/prev/next/last 四键）；禁止按钮 `textContent` 显示「上一页」等文字。
- **唯一写法 · 翻页文案：**仍仅 `listPagerLabels` → `pager.first|prev|next|last`，只用于 `aria-label` / `title`；禁止散落硬编码。
- **唯一写法 · 翻页图标样式：**仅 `list-pagination.css` 的 `__icon-btn` 方按钮规则。

## 0.5.4

**列表翻页：补第一页 / 最后一页；Admin 原生 select 箭头边距对齐**

- **唯一写法 · 翻页导航：**仅 `list-pagination.js` 的 `data-role="first|prev|next|last"`（账单 / 发票 / 商品 / 客户 / 操作记录五处共用）；禁止在各列表再写一套首页/末页。
- **唯一写法 · 翻页文案：**仅 `listPagerLabels` → `pager.first|prev|next|last`（zh/en/pt）；禁止散落硬编码「第一页」「最后一页」。
- **唯一写法 · 原生 select 箭头：**仅 Admin `select` 一条 disclosure（`appearance: none` + SVG，`--select-pad-x` / `--select-chevron-slot`）；箭头距右边框与文字距左边框同为 `0.75rem`；分页 size 不得用 `padding` 简写冲掉右侧槽。

## 0.5.3

**手工开票：本单明细 / 本单摘要显示 IVA**

- **唯一写法 · 销售票默认类型：**仅 `DEFAULT_SALE_DOC = 'FS'`（选项初值 / 软建议回落 / issue fallback）；非现金或已识别购方 NIF 仍软建议 `FT`。
- **唯一写法 · 行 IVA% 展示：**仅 `fmtVatPercent`（本单明细 / 本单摘要 / 商品表 / 选品器）；禁止再拼 `vat_rate + '%'`。
- **唯一写法 · 含税拆净额/IVA：**仅 `lineFromGrossPreview`（对齐 `compliance.LineFromGross`）；本单合计仅 `orderMoneyBreakdown` + `renderOrderMoneyBox`。

## 0.5.2

**界面用语收短：账单 / ＋ 开票**

- **唯一写法 · 账单：**侧栏 `nav.bills`、hub `#ctaPendingBills`、账单页标题仅「账单」；禁止「收银账单」「处理收银账单」。
- **唯一写法 · 开票入口：**hub 仅「＋ 开票」（`#ctaNewOrder`）；四步页标题仅「开票」（`orders.new`）；禁止「手工开票」「新建开票」「＋ 手工开票」。

## 0.5.1

**发票 hub CTA 用语收口：收银账单 / ＋ 手工开票**

- **唯一写法 · hub 收银入口：**仅「收银账单」（`#ctaPendingBills` / `home.stat.bills_cta`），与侧栏 `nav.bills` 同名；禁止「处理收银账单」。
- **唯一写法 · hub 手工入口：**仅「＋ 手工开票」（`#ctaNewOrder` / `home.cta.new_order`）；四步页标题仅「手工开票」（`orders.new`）；禁止「新建开票」「＋ 新建开票」。

## 0.5.0

**Admin 字色三档：表正文清晰、表头可读、muted 只留给次要（minor：结束 0.4.x 三位数 patch）**

- **唯一写法 · 字色 token：**仅 `--ink`（正文/单元格）/ `--head`（表头）/ `--muted`（hint、空态第二行、购方副名）；禁止表头再用 `--muted`。
- **唯一写法 · 发票表强调：**票号/金额 `font-weight:600`；空态主句 `--ink`。

## 0.4.106

**工具条搜索对齐 + FISCAL_SEED 测试账号改管理员**

- **唯一写法 · 工具条搜索壳：**仅 `admin-list-toolbar__search`（`margin:0`）；禁止再套全局 `.field`（`0.85rem` 底距会把同行按钮居中线拉歪）。
- **唯一写法 · seed 测试账号：**`SeedDemo` 仅写 `role=admin` + `can_issue_nc=1` + `SeedDemoOperatorPIN`；再 seed 时 `UPDATE` 把既有 `op-demo-cashier` 升成管理员（稳定 id，显示名 `Demo Admin`）。

## 0.4.105

**按钮等级锁定 + 工具条同高 + 新建开票进入口条**

- **唯一写法 · 按钮等级：**仅 `primary`（裸 `button`）/ `secondary` / `ghost` / `btn-toolbar`（+ `btn-toolbar--icon`）/ 尺寸 `btn-sm`；禁止再发明全局按钮族；PIN/日期 pill 等仅控件内特例。
- **唯一写法 · 工具条控件：**仅 `list-pagination.css` 的 `.btn-toolbar`（高 `2rem`、白底、圆角 10px 与搜索同）；刷新=`btn-toolbar btn-toolbar--icon`；筛选=`btn-toolbar`；收掉 `btn-icon-refresh` 与工具条裸 `secondary`。
- **唯一写法 · 新建开票：**仅 `#ctaNewOrder` 在 `.hub-entry-strip`、位于 `#ctaPendingBills` 右侧；顶栏只留欢迎语 + 日期 chip。

## 0.4.104

**发票顶栏卡片语言对齐列表 + Filtrar 收掉空 footer**

- **唯一写法 · 表面卡片：**仅 `.home-topbar, .panel` 共享 `background/border/radius/shadow`；顶栏非 sticky 玻璃条；水平 padding `1.25rem` 与 panel 内容对齐。
- **唯一写法 · hub 指标圆角：**`.hub-metric` 仅 `var(--radius)`（禁止第三套 `10px`）。
- **唯一写法 · Filtrar 操作：**日期控件 +「清除」同一 `__row`；禁止 `__footer`；禁止面板底「应用」/`btnInvoiceFilterApply`/`common.apply_filters`（自由区间只用日期旁「应用」）。
- **唯一写法 · 票型 Tab 文案：**业务名 + 缩写居中；「全部」下固定 `ALL`（与 FT/FS 同结构）。

## 0.4.103

**发票顶栏：欢迎语 + 与列表同宽**

- **唯一写法 · 欢迎：**仅 `renderHomeGreeting` → `#homeGreeting`（顶栏左侧，替换「发票」标题）。
- **唯一写法 · 宽度：**去掉 `#view-invoices` 负边距出血；顶栏与下方 panel 同属 main 内边距，左右对齐。

## 0.4.102

**日期筛选：收掉「自定义」pill**

- **唯一写法 · 快捷区间：**仅 `PRESET_IDS = today|yesterday|last7|month`（点即查）。
- **唯一写法 · 自由区间：**改起止 DatePicker → 内部 `preset=custom` →「应用」；禁止第五颗「自定义」chip / `date.custom` 文案。

## 0.4.101

**Admin 列表：listoo 工具条 + sticky ⋯ 操作列（收掉三行筛选架 / 顶栏文字刷新）**

- **唯一写法 · 列表工具条：**仅 `.admin-list-toolbar`（搜索 + 可选条数 + 右侧 `btn-icon-refresh` ↻ + 可选「筛选」）；发票 / 账单 / 商品 / 客户 / 开票员 / 审计 / 开票电脑 / SAF-T 刷新同口径。
- **唯一写法 · 日期筛选：**仅 `FiscalUI.createDateRangeFilter` 挂在 `#invoiceFilterPanel`（Filtrar）；storage key `fiscal_invoice_date_range_v2`；禁止主区常驻三行日期架。
- **唯一写法 · 票型 Tab：**`全部|FT|FS|NC|ND`，默认全部（`fiscal_invoice_doc_type_v2` 空串）；API 空 `document_type` = 全部。
- **唯一写法 · 行操作：**仅 `listRowMenuTriggerHtml` → `#listRowMenuPop`（发票重打 / 商品编辑 / 账单进入 / 开票员 / 开票电脑）；sticky `.col-actions` 仅 `list-pagination.css`。
- 顶栏去掉文字「刷新」；新建开票仍在顶栏。

## 0.4.100

**发票日期筛选：mesa DatePicker 口径（选中可见、无纵向晃动）**

- **唯一写法 · 单日选择：**仅 `FiscalUI.createDatePicker`（`date-picker.js/css`，门户月历；禁止原生 `input[type=date]`）。
- **唯一写法 · 区间筛选：**仅 `FiscalUI.createDateRangeFilter` 挂两个 DatePicker（起—止常驻同一行）+ 描边 `.fiscal-date-preset` / `.active`；禁止展开第二行 `display:none` 撑高表格。
- 选中态压过 Admin 全局主按钮绿渐变；自定义改日切 `custom`，点「应用」才查询。

## 0.4.99

**FISCAL_SEED demo 开票员带 PIN（修登录「无法加载开票员」）**

- **唯一写法 · seed PIN：**`SeedDemo` 仅用 `hashPIN(SeedDemoOperatorPIN="123456")` 写入 demo cashier；并对旧库 pinless 行 `UPDATE … WHERE pin_hash IS NULL OR ''` 回填。
- 根因：`FISCAL_SEED=1` 曾插无 PIN 的 `op-demo-cashier` → `operators_count≥1` 关掉 bootstrap，登录列表又只要有 PIN → 空下拉显示「无法加载开票员」。

## 0.4.98

**发票 hub：矮条入口 + 筛选一行 + 空态引导（收掉问候/大 KPI）**

- **唯一写法 · 入口条：**仅 `.hub-entry-strip`（今日指标 `#statTodayInvoices` / 商超 `#statTodaySales` + 餐馆 `.hub-bills-cta` `#ctaPendingBills`）；禁止问候行、`.stat-row` 高大 KPI 卡。
- **唯一写法 · 待开计数：**仅 `renderPendingBillsStat` → `#statPendingBills` + CTA `has-open`。
- **唯一写法 · 空态：**仅 `invoiceListEmptyCellHtml`（`invoices.empty_*` + `empty_next` / `empty_next_search`）。
- **唯一写法 · 筛选行：**仅 `.admin-list-filter-row`（`align-items: center`）；发票搜索限宽右贴，无中间空洞。
- **唯一写法 · 0 条藏分页：**仅 `list-pagination.js` `paint` 内 `root.style.display = state.total === 0 ? 'none' : ''`。
- 票型 Tab：业务名优先、缩写次之；去掉 `renderHomeGreeting` / `home.greet.*`（保留 `operator_fallback`）。

## 0.4.97

**发票页合并工作台 + 手工列表；取消草稿/稍后开票**

- **唯一写法 · 发票 hub 页：**侧栏默认「发票」；顶栏 `home-topbar`（`nav.invoices` 标题、日期 chip、＋新建开票、刷新）+ 问候语 + 今日统计 + 下方完整发票列表（FT/FS/NC/ND Tab）。
- **唯一写法 · 无草稿列表：**移除 `sessionStorage fiscal_orders`、手工开票列表页、`稍后开票`；中途取消/侧栏离开丢弃 `currentOrder`，不恢复草稿。
- **唯一写法 · 取消即回发票：**`btnOrderNewCancel` / `btnOrderInvoiceCancel` → `cancelManualOrderFlow` → `showView('invoices')`；登录/设置拒绝默认 `invoices`。

## 0.4.96

**发票列表/详情/工作台：展示付款方式（来源与金额之间）**

- **唯一写法 · 取数：**列表 SQL 仅 `primaryPaymentMethodSubquery`；详情仅 `primaryPaymentMethod`（皆为首条 `invoice_payments` by rowid）→ JSON `payment_method`。
- **唯一写法 · 文案：**Admin 仅 `formatInvoicePaymentLabel`（`pay.*`）；表头复用 `pay.label`。
- **唯一写法 · 列序/列宽：**工作台今日发票与发票列表同为 签发时刻→票号→购方→来源→付款方式→金额→操作；共用 clerk 表列宽 CSS（仍在工作台顶栏同宽主栏内，不加宽）。

## 0.4.95

**开票电脑：档口下拉撑满列 + 停用两字 + 最近使用时分秒**

- **唯一写法 · 表宽：**仅 `#terminalsTable.list-table { table-layout: fixed }` + `.col-station select` / `.col-note input` 的 `width:100%`（收掉备注 input 内联 `maxWidth`）。
- **唯一写法 · 最近使用：**仅 `formatMdHms` → `MM-dd HH:mm:ss`（`Europe/Lisbon`）；禁止表格直接吐 ISO。
- 按钮文案 `停止这台开票` → `停用`（确认框/toast 同步「停用」口径）。

## 0.4.94

**开票电脑：备注必填 + 列表可改（收掉「电脑名称」空列）**

- **唯一写法 · 改备注：**仅 `SetFiscalTerminalLabel`（store + service）→ `PUT …/terminals/{id}/label`；Admin 仅 `saveTerminalLabel` / `mountTerminalLabelInput`。
- **唯一写法 · 添加时备注：**`AllowNextTerminal` 拒绝空 label；Admin `startAddTerminalWizard` 必填后再发卡。
- 表头 `电脑名称` → `备注`；空态 placeholder `未备注`；历史空备注可在列表内联改。

## 0.4.93

**设置菜单：「开票电脑」缩短文案**

- 侧栏/摘要菜单由「多台电脑开票」改为「开票电脑」（EN: Invoice PCs；PT: PCs de faturação）。
- 相关提示、Client README、运维文档路径同步。

## 0.4.92

**Admin 报错 toast：只说一次 + i18n（收掉双弹窗）**

- **唯一写法 · 错误 toast：**仅 `FiscalUI.reportError`（`formatError` 优先用户文案 / `errors.*`，不拼 `code: message`）。
- **唯一写法 · 按钮忙态失败：**仅 `withBusy` 内 `catch → reportError`；业务函数（如 `requireStation`）只 `throw`，禁止先 toast 再 throw。
- 约束：`.cursor/rules/fiscal-admin-error-toast.mdc`；缺默认档口不再叠中文引导 + `validation_failed: station_id required`。

## 0.4.91

**开票电脑：重新启用 / 删除停用行 / 每机默认打印档口**

- **唯一写法 · 启用：**仅 `ActivateFiscalTerminal`（占 `active=1` 名额；旧 Cookie 恢复可用）。
- **唯一写法 · 删除：**仅 `DeleteInactiveFiscalTerminal`（只删 `active=0`）。
- **唯一写法 · LAN 档口：**仅 `SetFiscalTerminalDefaultStation`（`fiscal_terminals.default_station_id`）。
- **唯一写法 · 本机档口：**仅 `SetLocalDefaultStation` / `GetLocalDefaultStation`（`taxpayer_settings.local_default_station_id`，不占名额）。
- **唯一写法 · 开票有效档口：**仅 `ResolveEffectivePrintStation`；Admin `refreshEffectivePrintStation`。
- 设备页去掉档口下拉，仅「档口打印机映射：打开配置向导」；发票页改为只读当前档口提示。
- 「开票电脑」列表：本机 127.0.0.1 行 + 各电脑档口列；停用可启用/删除。

## 0.4.90

**托盘 Restart：继任进程必须持有单实例 Mutex（收掉无锁跑 Agent）**

- **唯一写法 · Restart 继任抢锁：**仅 `waitAcquireAgentSingleInstance`（轮询 `acquireAgentSingleInstance` 至持锁或超时 fail-closed）；`--restart-wait` 成功后才 `runAgent`。
- **唯一写法 · 冷启动/重复启动：**仍仅 `guardMainAgentSingleInstance` → 一次 `acquireAgentSingleInstance` / `exitAlreadyRunning`。
- 收掉：`--restart-wait` 固定 `Sleep(1s)` + 空转的 `guardMainAgentSingleInstance`（因 `isMainAgentInvocation` 排除导致无锁进 `runAgent`，再点桌面「Farvoo 开票」会第二份 Agent）。
- `verify-single-instance.sh` + `TestSoleSingleInstanceWritings` 锁定上述唯一路径。

## 0.4.89


**Client 设置窗：保存/取消真正关窗后再开开票页**

- **唯一写法 · HTML 对话框退出：**仅 `runHTMLWindowOnThread` 内 `closeHTMLDialog`（`Dispatch` → `Terminate`）；`Bind` 工厂注入，禁止用 Go 返回 `true` 假装关窗。
- **唯一写法 · 设置结果+关窗：**仅 `finishSettings`（写 `result` + `closeDialog`）；`saveSettings` / `closeSettings` 共用；JS 保存不再二次 `closeSettings`。
- 体感：测试成功 →「保存并打开」关设置窗并进入开票；「取消」关窗退出。

## 0.4.88

**多台电脑开票：Agent 监听只认 config.json，收掉 LAN 环境变量管道**

- **唯一写法 · 监听地址：**仅 `resolveFiscalListenBind`（磁盘 `fiscal_allow_lan` → `0.0.0.0:17880` / `127.0.0.1:17880`；不读不写 `FISCAL_ALLOW_LAN` / `FISCAL_BIND`）。
- **唯一写法 · H2 校验：**仅 `validateBindAddr(addr, allowLAN)`（`Options.AllowLAN`；禁止再读进程 env）。
- **唯一写法 · 本机打开 URL：**仅 `loopbackAdminURL`；**监听重绑：**仅 `startEmbeddedFiscal`（保存后 `agentLanAccessSet`）。
- **唯一写法 · config 读写 / 快照：**`loadAgentFiscalAllowLANState` / `setAgentFiscalAllowLAN` / `buildAgentLanAccessSnapshot`。
- 收掉：`captureLanOpsEnvLocksOnce`、LAN `Setenv`、`env_locked` / `ErrLanEnvLocked`、Admin 环境变量锁定文案。
- `applyFiscalRuntimeFromConfig` 只灌 provision / AT env（不再碰 LAN）。
- `fiscal-local` CLI 仍可用 `FISCAL_ALLOW_LAN`+`FISCAL_BIND` 做本机 UAT（非店员产品路径）。

## 0.4.87

**LAN 监听落地：磁盘权威 + 本机壳永不打开 0.0.0.0 + 禁止误锁 env**

- **唯一写法 · ops env 锁定捕获：**仅 `captureLanOpsEnvLocksOnce`（进程首次 apply 前快照；禁止把自身 `Setenv` 当成锁定）。
- **唯一写法 · LAN env 灌入：**仅 `applyFiscalRuntimeFromConfig`（磁盘 `fiscal_allow_lan` → `FISCAL_ALLOW_LAN` / `FISCAL_BIND`；关 LAN 时 `Unsetenv(FISCAL_BIND)`）。
- **唯一写法 · 本机打开 URL：**仅 `loopbackAdminURL`（`0.0.0.0` → `127.0.0.1`）；`fiscalAdminBaseURL` 唯一调用。
- **唯一写法 · 监听重绑：**仅 `startEmbeddedFiscal`（listen URL 变化时 Close 再 Listen）；保存后 `agentLanAccessSet` 调它一次。
- 收掉「每次看当前 env 非空就 env_locked」的错误路径。

## 0.4.86

**发票日期筛选：接入 Admin i18n（收掉硬编码中文）**

- **唯一写法 · 日期筛选文案：**仅 `listDateRangeLabels` → `FiscalUI.createDateRangeFilter({ getLabels })`；切语言仅 `relabel`（与分页同一条 locale 循环）。
- **唯一写法 · 预设/校验渲染：**仅 `date-range.js` 内 `paint`（`getLabels` 再读）；禁止 PRESET 上硬编码 `label: '今天'`。
- 字典 `date.*`（zh/en/pt）：今天/昨天/近7天/本月/自定义、从/至/应用与校验句。

## 0.4.85

**多台电脑开票：LAN 开关 + 傻瓜登记（收掉「允许下一台」）**

- **唯一写法 · config→env LAN：**仅 `applyFiscalRuntimeFromConfig`（`fiscal_allow_lan` → `FISCAL_ALLOW_LAN` / 默认 `FISCAL_BIND`）。
- **唯一写法 · config.json 读写：**仅 `loadAgentFiscalAllowLANState` / `setAgentFiscalAllowLAN`。
- **唯一写法 · LAN 快照：**仅 `buildAgentLanAccessSnapshot`；HTTP 仅 `handleGetLanAccess` / `handlePutLanAccess`。
- **唯一写法 · 店内 IPv4 列表：**仅 `api.AgentLANIPv4`。
- **唯一写法 · Admin LAN 块：**仅 `refreshLanAccessPanel` / `saveLanAccess`。
- **唯一写法 · 发卡：**仅 `startAddTerminalWizard`（仍调 `allow-next` API；UI 禁止「允许下一台」文案）。
- Admin 页拆成 ① 连接 ② 批准电脑；登录页话术对齐；env 锁定可覆盖。

**Admin 全屏屏幕 i18n（login / home / orders / bills / invoices / products / customers）一次写完**

- **唯一写法 · Admin 字典：**仅 `FiscalAdminI18n`（`admin-i18n.js`）；插值仅 `fmt`；`data-i18n-attr` 只改属性（不冲导航子节点）。
- **唯一写法 · 应用语言：**仅 `applyAdminLocale`（唯一 `setLocale`）→ chrome + `refreshLocalizedSelects` + mode/home/lists/split 重绘 + 分页 `relabel`。
- **唯一写法 · 共享列/单据/购方/动作：**`col.*` / `doc.*` / `buyer.*` / `action.*`（工作台、列表、详情、分单共用，禁止近义第二套）。
- **唯一写法 · 销售单据/支付下拉：**仅 `saleDocTypeOptionsHtml` / `paymentMethodOptionsHtml`（空 select 由 locale 灌入）。
- **唯一写法 · 设置残留 toast：**门店/凭证保存与校验改走已有 `settings.store.*` / `common.fix_fields`（不另造「保存成功」近义词）。
- 登录配对话术复用 `settings.terminals.*`（不另造 `login.pair.*` 近义第二套）。
- 登录、侧栏、工作台、手工开票、收银分单、发票详情/纠正、商品/客户与 picker 全部挂字典；pt-PT；NIF/FT/FS/NC/ND/PIN/IVA/SAF-T 不跟 UI 译。

## 0.4.84

**设置页屏幕 i18n（zh/en/pt）一次写完，不留第二套文案**

- **唯一写法 · Admin 字典：**仅 `FiscalAdminI18n`（`admin-i18n.js`）；插值仅 `fmt`。
- **唯一写法 · 应用语言：**仅 `applyAdminLocale`（`setLocale` + 设置动态区 + 分页 `relabel`）。
- **唯一写法 · 分页文案：**仅 `listPagerLabels` → `createListPaginationBar({ getLabels })`。
- **唯一写法 · 设置导航：**`settings.nav.*`（含 `terminals`）；面板 summary 复用同 key。
- **唯一写法 · 审计操作名：**仅 `auditActionText`（字典 `audit.action.*`，缺 key 才回落 API label）。
- 收掉 `LIST_PAGE_INFO_ROWS`、重复 `escapeHtml`/`escHtml`、向导第二套中文 label。

## 0.4.83

**列表筛选行：一行 flex，去掉发票专用重复 class**

- **唯一写法 · 筛选行布局：**仅 `.admin-list-filter-row`（`list-pagination.css`）。
- **唯一写法 · 下拉筛：**仅 `.admin-list-select-field`（操作记录类型/开票员；搜索仍用 `.admin-list-search-field`）。
- 删 `.invoice-filter-row` / `.invoice-search-field`。不扩 Admin i18n 字典。

## 0.4.82

**工作台今日发票表：对齐 + 票号量宽 + 补购方/来源**

- **唯一写法 · 票号单元格：**仅 `formatInvoiceNoCell`（工作台 + 发票页；禁止回退 `document_type`）。
- **唯一写法 · 签发时刻单元格：**仅 `formatInvoiceWhenCell`。
- **唯一写法 · 购方 / 来源单元格：**仅 `formatInvoiceBuyerCell` / `formatInvoiceOrderCell`（工作台 + 发票页共用）。
- **唯一写法 · 今日表 tbody：**仅 `renderHomeRecentInvoices`；列序 签发时刻 / 票号 / 购方 / 来源 / 金额 / 操作（去掉类型；**禁止**假 spacer、禁止靠右侧留白凑布局）。
- **唯一写法 · 今日表布局：**`width:100%`；票号宽仅 `applyHomeRecentColNoWidth`（量最长 `invoice_no` → `--home-col-no-w`）；购方+来源吃中间剩余宽度；首/末列 `1.25rem` 齐字。
- 标题与空态口径统一为「今日」。

## 0.4.81

**开票台：工作台 C 布局 + 禁止整页左右拖**

- **唯一写法 · 整页横滑：**仅 `html, body { overflow-x: hidden }`。
- **唯一写法 · 主列收缩：**`#app-shell` 用 `224px minmax(0, 1fr)`，`.main` 用 `min-width: 0`；窄屏同样 `minmax(0, 1fr)`。
- 宽表仍只在 `.table-scroll` 里横滑。Toast 宽度改 `100%`，不用 `100vw`。
- **唯一写法 · 工作台标题：**仅 `data-i18n="home.title"`（顶栏 h1）。
- **唯一写法 · 日期胶囊：**仅 `renderHomeDateChip` → `#homeDateChip`。
- **唯一写法 · 问候：**仅 `renderHomeGreeting` → `#homeGreeting`。
- **唯一写法 · 今日票数/最近发票：**仅 `refreshHomeStats` 拉一次；`renderHomeStats` / `renderHomeRecentInvoices` 分写。
- **唯一写法 · 重打按钮：**仅 `invoiceReprintButtonHtml`（发票页与工作台共用）。
- **唯一写法 · 主操作：**`#ctaNewOrder` 在顶栏；`#ctaPendingBills` 即餐馆「收银账单」卡（「处理收银账单」只出现一次）。

## 0.4.80

**开票台 C 风格壳层（登录仍要 PIN）**

- 侧栏：品牌渐变底、Logo 标、模式 pill、导航图标、当前项金色左边；脚部头像+姓名。
- 工作台问候语只写 `#homeGreeting`；操作员名只写 `#operatorName`。
- **唯一写法 · 导航标签：**仅 `data-i18n="nav.*"`（去掉 `nav.*.sub` 与 `<small>` 副标题）。
- **唯一写法 · 工作台标题：**仅 `data-i18n="home.title"`。
- 登录页 PIN 流程不变。

## 0.4.79

**登录页背景（仅 CSS 渐变）**

- 登录页 `#view-login` 增加深色企业风的纯 CSS 背景（渐变/遮罩/纹理），不影响登录后主界面。

## 0.4.78

**设置页去掉重复说明，状态行唯一引导**

- 删系列/角色/审计/开票电脑/SAF-T/备份总述等与按钮或状态重复的 hint。
- **唯一写法 · 激活引导：**仅 `#actCloudStatus`（去掉 `#actCloudHint` 及 JS 双写）。
- 保留：界面语言↔发票语言说明、开发 PEM 提示、换机停用后果说明。

## 0.4.77

**托盘去掉「显示调试控制台」**

- 排障改用「打开日志 / 打开日志文件夹」；删除托盘项与 `showOrFocusConsoleWindow`。
- 保留 `FarvooFiscalAgent.exe -console` 与 CLI 子命令挂控制台。

## 0.4.76

**开票台改本地管：admin 定上限，owner 管电脑**

- **唯一写法 · 登记：** `CreateTerminalPairCode` / `RedeemTerminalPairCode` / `PairFiscalTerminal`（本地兑码，**废止 Ops pair/list/sync**）。
- **唯一写法 · 上限：** `SetMaxFiscalTerminals`（仅 admin API）；`SaveOpsFiscalProfile` **只**写 `fiscal_profile`，不覆盖 max。
- **唯一写法 · 运行时：**仍 `requireActiveLANTerminal`；`TouchFiscalTerminal` 记 `last_seen_ip`（只读展示）。
- 设置页「开票电脑」：允许下一台 / 停用 /（admin）改上限；登录页兑码。
- 自检：`TestLocalTerminalPairAndMax` + 路由 RBAC + `TestSoleLANAuthWritings` 更新。

## 0.4.75

**安装器：升级也不再沿用旧「开票桌面」勾选**

- **唯一写法：** `UsePreviousTasks=no`（Inno 默认 yes 会从注册表恢复上次 Tasks）。否则从 0.4.72 及更早升级时，即使 `desktopfiscal` 已 `Flags: unchecked`，向导仍显示勾选。
- 与 0.4.73 一起：桌面两项 + 自启均默认不勾；WebView2 Runtime 仍默认勾。

## 0.4.74

**LAN 鉴权收口：终端门闩 + 吊销会话不再漏系列码**

- **唯一写法 · 终端：** `requireActiveLANTerminal`（仅 `guardAuto` 调用）；非 loopback 已鉴权路由必须 `fiscal_terminal_id` 且 `TouchFiscalTerminal` 成功；本机免检。
- **唯一写法 · status：** `sessionIfValidCookie` → `refreshSessionFromDB`；吊销/停用 Cookie 只回 `SetupStatusPublic`（永不凭未校验 Cookie 吐 `validation_code`）。
- **唯一写法 · store_id：** `resolveRequestStoreID` / `writeResolvedStoreID`；拒绝错店 ID。SAFT `operator_id` 只从会话。SSE `/events` 走 `guardAuto`。会话 MAC 用 `hmac.Equal`。
- 自检：`TestSoleLANAuthWritings` + `TestRequireActiveLANTerminal` + `TestSetupStatus_RevokedSessionGetsPublic`。

## 0.4.73

**安装器：桌面「开票」快捷方式默认不勾**

- Agent Setup「Farvoo Fiscal (WebView2)」桌面快捷方式改为默认不勾（与 Agent 快捷方式、登录自启一致）；只打印、不开票的店不再被动落桌面图标。开票仍可从托盘 / 开始菜单进入，需要时安装向导手动勾选即可。

## 0.4.72

**冷开壳门牌：盘上 restaurant_id；禁止错 store 假「创建管理员」**

- **唯一写法：** `resolveEmbedStoreID`（`FISCAL_STORE_ID` → `cfg.RestaurantID` → 盘上 `config.json` → `store-demo-001`）；`startEmbeddedFiscal` **只**调用它（冷开在 Mesa Connected 前也能对上已配对店）。
- **Bootstrap 皮带：** 本店 operators=0 但库内其它 `store_id` 已有人 → `bootstrap_required=false`；`BootstrapOwner` → `ErrBootstrapStoreMismatch`（不 INSERT）；Admin 登录页 **只认** `bootstrap_required`（废止「列表空就创建管理员」）。
- 自检：`TestSoleEmbedStoreIDWritings` + `TestResolveEmbedStoreID_Order`。

## 0.4.71

**开票壳两件事：记住最小化 HWND + 健康后再开窗**

- **HWND 生命周期（唯一写法）：** `rememberShellHWND` 登记、`clearShellHWND` **仅**在 `wv.Run()` 返回后清理（废止 `trackHWND` 内 defer——一返回就忘窗，最小化再点无反应）。
- **开壳唯一路径：** `openFiscalShellFromTray` → `ensureFiscalStarted` → **`waitFiscalHTTPReady`**（`GET /local/v1/health`）→ `RequestOpen` / `focusHWND`。
- 桌面 `fiscal` 冷启动：**不等 Mesa Connected**，尽早按健康闸开壳；托盘/IPC 同路径。

## 0.4.70

**开票窗最小化后再点入口：强制还原可见**

- **唯一写法：** `takeExistingShellHWND`（已开壳门闩，含最小化，**不用** `hwndResponsive`）→ **唯一** `focusHWND`（`GetAncestor` 顶层 + `IsIconic` → `SW_RESTORE` + `PostMessage(SC_RESTORE)` + 前置；失败闪任务栏）。
- 桌面「Farvoo 开票」/ 托盘「开票」仍走 `RequestOpen`；删 `hwnd_windows.go`（避免最小化被误判「无响应」而静默无界面）。
- 跨进程 Client：`FocusExistingByTitle` 同样只调 `focusHWND`。

## 0.4.69

**单例 UX：重复启动静默、开票/控制台开或聚焦、Client 单进程**

- **唯一写法：** `exitAlreadyRunning` 静默退出（无 MessageBox / 无 `instance_running_*`）；`acquireAgentSingleInstance` **fail-closed**；桌面 `fiscal` **唯一** `runFiscalCommand`（Mutex 已占用 → `RequestOpenFiscal` 重试后退出，绝不第二份 Agent）；IPC **唯一** `RequestOpenFiscal`（内置重试）；托盘控制台 **唯一** `showOrFocusConsoleWindow`（删除 `toggleConsoleWindow`）；Client **唯一** `AcquireClientSingleInstance` + `FocusExistingByTitle`。
- 聚焦 best-effort（`focusHWND` / `AllowSetForegroundWindow`）；抢不到焦点不报错、不 Fatal。
- 自检：`scripts/verify-single-instance.sh` + `TestSoleSingleInstanceWritings`。

## 0.4.68

**预结单 Consulta de Mesa：非发票声明 + 姓名/NIF 填写栏**

- 跟 `print_locale`（空→pt）：标题 zh `预结账单` / en `Table Consultation` / pt `Consulta Mesa`。
- **唯一** `writePreBillLegalBlock` + `preBillFillLine`：`ESTE DOCUMENTO NÃO SERVE DE FATURA`（及中英对照）、姓名/NIF/地址下划线、致谢；**不**印在厨打 / 结账收据 / FT 税票。

## 0.4.67

**WebView2 开票壳：专用 UI 线程 + IPC 长驻 + 僵窗重建**

- **唯一写法：** WebView2 消息循环 ONLY `fiscalwebview.startUIThread`（`LockOSThread`）；`newWebView` 只在 `open_windows.go`；Client 设置 ONLY `RunHTMLWindow`（去掉 `settings_windows` 直连 webview2）。
- `RequestOpen` / `RunWindow` 排队到 UI 线程；HWND 无响应（`SendMessageTimeout`）→ 丢弃 stale HWND、允许重建；不再在线程池 `go RunWindow`。
- Agent IPC：`ServeAgentCommands` pipe **长驻 accept**（连点桌面「Farvoo 开票」不再 accept-once-close）。
- Admin：去掉 stale `fiscal_session` cookie 假 PIN（`pin='******'`）。
- 定稿：[`docs/fiscal-client-webview.zh.md`](../../docs/fiscal-client-webview.zh.md) §7 UI 线程；`scripts/verify-fiscal-webview-sole-path.sh`。

## 0.4.66

**P1-S 方案 A 定稿：Retail `session_hmac.key` + 唯一写法收拢**

- 定稿 [`docs/fiscal-session-secret.zh.md`](../../docs/fiscal-session-secret.zh.md) + 修订 P1-S §2.2：Retail 首启写 `{DataDir}/session_hmac.key`；env 可选覆盖；不要求店机手工 env。
- `NewSessionManager` **唯一**调用点：`bootstrap.StartCore`；`AutoSessionSecretFile=true` **唯一**赋值：`fiscal_embed.go`。
- `api.Mount` 不再构造 SessionManager；去掉 `MustNewSessionManager` 进程 Fatal 路径。

## 0.4.65

**修复安装后 Launch 闪退（嵌入 Fiscal 缺 session secret）**

- 0.4.64 起生产模式嵌入 Fiscal 在 `Mount` 时 `log.Fatal`（无 `FISCAL_SESSION_SECRET`）；已有配对 config 的店机 Launch 后整进程退出。
- Agent 嵌入路径：`AutoSessionSecretFile` → 首次启动在 `{DataDir}/session_hmac.key` 持久化 HMAC secret（仍可用 env 覆盖）。
- 去掉 `MustNewSessionManager` 进程级 Fatal；`fiscal-local` 无 env 且无 autoFile 仍拒绝启动（P1-S 不变）。

## 0.4.64

**P2：Mesa print_locale 驱动热敏票固定栏（zh/en/pt）**

- `printTicketLabels` → `normalizePrintLocale` → `labelsFor` 为 station / pre-bill / receipt **唯一**固定栏入口；修复此前「zh 否则 English」忽略 `pt` 的问题。
- `connectionTestNeedsBitmap` 与 wizard 测试打票同走 `printTicketLabels`；与 `ui_locale` / `normalizeUILocale` 分轨。
- 文档：`docs/fiscal-ui-locale.zh.md` 三条语言轨；Admin i18n 范围；React `web/fiscal-admin` 标废弃。

## 0.4.63

**P1 收冗余：支付 code 门禁、ui_locale 赋值唯一、wizard 打印机 helper 共用**

- `domain.KnownPaymentMethods` 为支付方式唯一 code 表；Admin `pay.*` / 票面 `formatPaymentMethod` 仅 key 对齐断言（文案表不合并）。
- `applyUILocaleToConfig` 为 `config.UILocale` 唯一赋值；Admin/托盘/`POST /api/ui-locale` 共用（wizard 仍可同请求写 `text_encoding`）。
- `setup_ui` / `configure_ui` 的 `printerDisplayName` / `savedPrinterAddrs` / `mergePrinterGroup` 收进 `wizard_ui_shared.js`。

## 0.4.62

**P0 清冗余：死代码删除 + ui_locale 唯一读写**

- 删除未使用的 `WrapWithSessionAuth`、`guard`，以及厨房打印死符号 `labelsASCII` / `hanQtyColWidthPx` / `payloadNeedsBitmap`（位图判定仅保留 `station|receipt|connectionTest`NeedsBitmap）。
- 折叠 `loadTrayUILocale` / `setTrayUILocale` 别名层；托盘与 embed 一律走 `loadAgentUILocale` / `setAgentUILocale`（与方案 A「唯一写法」一致）。

## 0.4.61

**修复 Inno Tasks：去掉无效 `Flags: checked`**

- Inno `[Tasks]` 默认已勾选，合法标志只有 `unchecked` 等；`Flags: checked` 会 ISCC 报 unknown flag（0.4.59/0.4.60 失败根因，随 0.4.58 WebView 任务引入）。
- 保留 UTF-8 BOM；桌面快捷方式名仍为「Farvoo 开票」。

## 0.4.60

**修复 Inno 安装包编译（UTF-8 BOM）**

- `farvoo-fiscal-agent.iss` / `farvoo-fiscal-client.iss`：UTF-8 BOM，避免 Tasks 含中文时 `Flags` 解析失败（0.4.59 CI 根因）。
- 任务描述改为 ASCII；桌面快捷方式名称仍为「Farvoo 开票」。
- 含 0.4.59：WebView/任务栏 `app_icon.ico` + Admin 冗余 hint 清理。

## 0.4.59

**开票壳图标 + 登录等冗余文案清理**

- WebView2 / 任务栏 / 安装包：嵌入 `assets/app_icon.ico`（深绿底 + 衬线 F + 橙点）；`fiscalwebview.WindowIconID`；Inno `SetupIconFile`。
- Admin：去掉登录页与各页多余 hint（保留冷启动创建管理员与状态类提示）。
- 再生：`scripts/embed-app-icon.sh` / `scripts/gen-app-icon.py`。

## 0.4.58

**开票 WebView2 壳 + LAN Client**

- 托盘「开票 / Fiscal…」与 `FarvooFiscalAgent fiscal` 打开 **WebView2** 专用窗口（`http://127.0.0.1:17880/`），不再调系统浏览器。
- 新增 **`FarvooFiscalClient.exe`**（LAN 其它 PC）：设置 Agent IP → WebView2 壳；`--settings` 改 IP。
- 共用模块：`internal/fiscalwebview`；Agent IPC：`\\.\pipe\FarvooFiscalAgent-v1`（`open-fiscal`）。
- 安装器：Agent / Client 均默认勾选 WebView2 Runtime；Agent 默认桌面「Farvoo 开票」快捷方式。
- 设计：[`docs/fiscal-client-webview.zh.md`](../../docs/fiscal-client-webview.zh.md)。

## 0.4.57

**P1-S：Admin 安全加固（登录 IP 限速、会话密钥、匿名 status）**

- 登录：`store.RecordLoginFailures` 唯一写入 `LOGIN_FAILED`（开票员 + `client_ip`）；`IsLoginIPRateLimited` 唯一 IP 限速读路径（15min/30 次 → 429 `ip_rate_limited`）。
- 生产：`FISCAL_ALLOW_DEV_KEY` 未设时强制 `FISCAL_SESSION_SECRET`（≥32 字节）；`NewSessionManager` 唯一读 env。
- 匿名 `GET /setup/status`：`SetupStatusPublic` 唯一 JSON（`bootstrap_required`、`operators_count` 等）；会话下仍返回完整 `SetupStatus`。
- 回归：`scripts/fiscal-p1-security-regression.mjs`。

## 0.4.56

**设置 → 操作记录（审计日志只读 UI）**

- `GET /local/v1/audit-log`（authManager）：分页、筛选；owner 服务端 action 白名单。
- `internal/fiscal/audit`：唯一 action 文案 / 摘要 / RBAC 过滤；`store.ListAuditLog` 唯一读路径。
- Admin 设置分区「操作记录」：表格 + 筛选 + `FiscalUI.createListPaginationBar`；`LOGIN_FAILED` 经 `store.RecordLoginFailures` 写入。
- 回归：`scripts/fiscal-audit-log-regression.mjs`。

## 0.4.55

**设置页：去掉冗余 status 请求；开票员模块死代码清理**

- `applySetupStatusFromResponse`：mutation 响应内嵌 `SetupStatus` 时直接更新 UI，不再额外 `GET /setup/status`（开票员、门店、AT 凭证、系列注册、本地/云端激活）。
- 删除未使用的 `store.GetOperatorRole` 与 `FiscalService` legacy operator 包装（Handler 仅走 `*WithActor`）。
- `operator_rbac`：`requireOwnerManagesCashier` 合并 owner→cashier 校验。

## 0.4.54

**开票员模块收拢：排序、写路径分流、表格 CSS、菜单 RBAC**

- 列表排序（登录下拉 + 设置名册）：店员 → 店长 → 管理员（SQL `operatorRoleOrderSQL` 唯一入口）。
- `PUT /setup/operator` 按字段分流：meta / `active` / `pin` / `can_issue_nc` 各走对应 `*WithActor`；`SetOperatorPINWithActor` 补全 owner 约束。
- Admin：`#operatorsTable` 去掉 colgroup，scoped 等宽列；`loadOperatorManageCache` 为唯一 `GET /operators/manage` 路径。
- 行菜单：`operatorMenuActionVisible` 隐藏 admin 停用与自停用；PIN/停用/冲销请求体只带必要字段。

## 0.4.53

**开票员名册表格列宽（已由 0.4.54 替换为 scoped fixed 等宽列）**

- 本节方案废弃；以 0.4.54 为准。

## 0.4.52

**Admin / 向导：去掉原生 `confirm()`，统一应用内确认**

- Admin 唯一 `#confirmActionModal` + `openConfirmAction` / `runConfirmAction`（停用开票员、换机准备、放弃未开票部分）。
- `setup_ui.html`：`#finishConfirmBlock` 替代关闭前浏览器确认框。
- Go 测试门禁：`TestAdminHTMLConfirmActionSinglePath`、`TestSetupUINoNativeConfirm`。

## 0.4.51

**M3.2c 三档 RBAC（admin / owner / cashier）**

- Bootstrap 创建 `admin`；`authAdmin` / `authManager` API 档位。
- 店长设置子集：门店信息、店员、打印机、SAFT；不可见 AT 凭证 / 系列 / 激活 / 备份。
- 迁移 `007_operators_bootstrap_admin.sql`（首位 owner → admin）。

## 0.4.50

**开票员名册浮层菜单（方案 A）**

- `#operatorsTable` 列宽收紧（姓名 ellipsis、角色 10%）。
- 全局唯一 `#operatorMenuPop`（`position: fixed`）；`openOperatorMenuPop` / `closeOperatorMenuPop` / `runOperatorMenuAction` 单路径。
- 移除 `<details class="op-menu">`；菜单支持点击外部与 Esc 关闭。

## 0.4.49

**M3.2b 开票员会话吊销 + 设置页改版**

- `session_epoch`：停用 / PIN 重置 / 角色变更吊销 Cookie；Admin `forceLogout` 唯一清场。
- 设置 §5：开票员管理表格（添加 / 编辑 / 重置 PIN / 停启用 / 可冲销）。
- 设置页改版：就绪仪表板、分区导航、折叠记忆、未完成配置向导、系列 2×2 网格、inline 校验。

## 0.4.48

**Admin 列表统一（分页 + 搜索 + 操作列）**

- 商品 / 客户：`GET` 支持 `page`、`page_size`、`q` 服务端分页与搜索。
- 五张浏览列表（发票、商品、客户、手工开票、收银账单）统一 `admin-list-panel` 壳：搜索栏 + 表格滚动 + 底部分页。
- 列表操作列统一 `list-table` + `col-actions` + 行内小按钮。

## 0.4.47

**手工开票列表 + 商品表操作列**

- 手工开票列表仅保留未开票草稿；开票成功后从列表移除并跳转「发票」详情。
- 商品/客户目录表：操作列右对齐、行内「编辑」缩小按钮，修复与数据行垂直错位。

## 0.4.46

**开票授权同步简化（P0）**

- §4「从运营同步」：仅在 **已配对 + 门店信息已保存** 时可点；不再要求本机先有 `fiscal_profile`（一次同步拉齐业态 + 密钥）。
- `setup.status` 增加 `cloud_paired_ok`；进入设置 / 刷新状态时 **自动尝试** `activate-from-cloud`。
- 启动后若已配对会更新云凭据并重试同步；自动同步失败写日志不再静默吞掉。

## 0.4.45

**冷启动安装流：登录页创建首个开票员**

- 唯一 bootstrap UI：登录页（无 `has_pin` 开票员时）；移除设置 §5 重复入口。（本节发布时写 `role=owner`；**0.4.51** 起 bootstrap 写 **`admin`**。）
- `POST /bootstrap-owner` **仅 loopback**（`bootstrap_loopback_only`）；`BEGIN IMMEDIATE` 事务（H3）。
- `setup.status.operator_ok`：须至少 1 名已设 PIN 的 active 开票员。

## 0.4.44

**M3.2 开票员 + Ops 门店策略同步**

- 开票员角色 **owner / cashier**（**0.4.51** 起三档 **admin / owner / cashier**，bootstrap 写 **admin**）；PIN 登录与会话门闩（默认拒绝未登录 API）。
- 首次 **bootstrap-owner**（路径名保留）、改 PIN、开票员名册（Admin §5）；移除 demo `op-demo-cashier` 路径。
- 云端激活拉取 Ops `fiscal_profile` / 终端策略；未配置 `fiscal_profile` 时激活失败 `fiscal_profile_missing`。
- 本地迁移 `005_store_policy_terminals`；`setup.status` 增加 `fiscal_profile_ok`。

## 0.4.43

**档口出品单 / 预结单 / 账单：底部留白减半**

- 唯一 `escposWriter.finish`：切前 LF **2→1** 行；`GS V 66` 进纸 **24→12** 点（倍高票 **56→28**）。
- 税票 FT（`internal/fiscal/print`）不变。

## 0.4.42

**重打门闩 + 撕口→店名留白**

- 重打：允许 `SIGNED` / `CREDITED_*` / `DEBITED_*`（唯一 `domain.IsReprintableDocumentStatus`）；API 错误码 `reprint_not_allowed`（不再误报 `issue_failed`）。
- 票面：正常票唯一 `receiptStreamBegin`（无 `ESC @`），减少撕口→店名固件进纸；`nil` payload 测试切刀仍用 `ESC @`。
- 回归：`fiscal-reprint-regression.mjs` 增补 ND 后重打；`TestCreateReprintPrintJobAfterND`。

## 0.4.41

**税票留白：顶 ×½、底 ×⅔（相对 0.4.40 软件进纸）**

- 店名后 `ESC J 7`（原 15 点之半）；QR 后合计 **56 点**（原 85 之 ⅔）：`writeQR` LF 30 + `GS V 66` 26。
- 常量由 v0.4.40 基线推导；单测 `TestReceiptVerticalPaddingConstants`。权威 `docs/fiscal-ft-receipt-layout.zh.md` P0 #9/#11。

## 0.4.40

**热修：店名后间距误用 ESC d（15 行）→ ESC J（15 点）**

- 0.4.39 用 `ESC d 15` 会进 **15 行**（约 6 cm 空白），非半行；改为 `ESC J 15` 点进纸。
- 单测禁止 `ESC d` + `receiptTopGapDots`；设计文 P0 #9/#11 已更正。

## 0.4.39

**Admin 发票按类型 Tab；税票上下留白减半**

- 发票列表：FT / FS / NC / ND 分 Tab；`GET /local/v1/fiscal-documents?document_type=` 服务端过滤；选中 Tab 记 `sessionStorage`。
- 税票打印：店名后 `ESC d 15`（半行进纸）；QR 后切前进纸 **85 点**（`writeQR` LF 30 + `GS V 66` 55，原 170 点之半）。权威 `docs/fiscal-ft-receipt-layout.zh.md` P0 #11。

## 0.4.38

**Admin 固定按钮：冲销/借记/已关联发票去掉 data-* 双绑风险**

- 详情 `#btnInvoiceDetailCredit` / `#btnInvoiceDetailDebit` 改用 `_creditDocId` / `_debitDocId`（不再写 `data-credit` / `data-debit`）。
- 手工开票 `#btnInvLinkedOpen` 改用 `_openOriginalDocId`（不再写 `data-open-original`）。
- NC/ND 详情正文内「原票」链接仍仅用 `#invoiceDetailBody` 委托 + `data-open-original`（动态行，无 onclick）。
- 单测：禁止固定 `#btn*` 再写会被委托匹配的 `data-*`。

## 0.4.37

**Admin 重打：去掉双重点击，详情/订单不再双打**

- 唯一 `handleReprintClick`（`withBusy` + `reprintInvoice`）；列表仍用 `data-reprint` 委托。
- 详情 `#btnInvoiceDetailReprint`、订单 `#btnOrderReprint` 改用 `_reprintDocId`，不再带 `data-reprint`，避免与委托重复触发。
- 修复：详情点重打 → 打两张 + 按钮卡在「重打中…」。

## 0.4.36

**Admin 冲销/借记按钮：进 App 即加载 setup；清单与按钮对齐**

- `ensureSetupStatus`：进入 App / 打开发票详情前保证已拉 setup（退出清空缓存）。
- `ready_to_credit` / `ready_to_debit` 含 `operator_can_issue_nc`；详情按钮唯一门闩 `invoiceCanCredit` / `invoiceCanDebit`。
- 修复：设置全绿但未进过设置页 → 借记按钮不出现。

## 0.4.35

**ND 纠正差额：取消原票金额天花板**

- `buildNDLines` 唯一构建 ND 行；金额须 >0，**可大于原行/原票**；废止累计 ≤ 原票 gross。
- 任一次 ND 后原票均为 `DEBITED_PARTIAL`（可继续借记；含历史 `DEBITED_FULL`）。
- 读模型：`DebitLinesForInvoice`（废止 `DebitRemainingForInvoice` / `remaining_debit_gross_total`）。
- Admin：借记按行无 max；详情只显示「已借记」。
- 回归：m6 / m6-product / d62 C4.2 改为允许超额。

## 0.4.34

**ND 部分借记 UI + 原票回链；手工开票已开关联**

- ND/NC 原票：唯一读 `CorrectiveOriginalForDocument`（废止 `CreditOriginalForNC`）；原票借记余额唯一读 `DebitRemainingForInvoice`。
- Admin：单一 `adjustModal` / `openAdjustModal`（NC+ND）；借记默认按行；`debitInvoice` 支持部分/全额；ND 详情原票按钮。
- 手工开票已开：唯一 `syncOrderInvoicePanel` — 显示关联票号、签发隐藏、主 CTA「重打」走 `reprintInvoice`；`openInvoiceDetail` 可按 id GET（不依赖列表缓存）。
- 回归：`fiscal-m6-product-regression.mjs`（部分 ND + ND 详情原票）；单测 `TestCorrectiveOriginalForDocument_*`。

## 0.4.33

**系列注册防重复：幂等同码 + 拒同类型新码 + Admin 唯一路径**

- `RegisterSeries`：同 ACTIVE `series_code` 幂等（不调 AT）；同类型已有不同 ACTIVE code → `series_already_active` (409)。
- Admin §3：单一 `registerSeries`；就绪清单展示系列号；已注册输入只读并禁用按钮；提示日常只需 FT+FS。
- 回归：`scripts/fiscal-series-register-regression.mjs`；单测 `TestRegisterSeries_IdempotentAndRejectSecondCode`。

## 0.4.32

**M6 D6.3 / D6.4：备份校验 + 换机最小集**

- 备份：`POST /local/v1/setup/backup`（`VACUUM INTO`）；校验：`POST .../integrity/verify`（失配将 ACTIVE→FAILED 阻断开票；可 heal）。
- 换机：`POST .../prepare-swap`（备份 + `ClearLocalActivation`）；Admin 设置 §8；设计 `docs/fiscal-m6-backup-swap.zh.md`。
- 回归：`scripts/fiscal-d63-d64-regression.mjs`；认证清单 C7.1/C7.2 可自动出具。

## 0.4.31

**M6 D6.1b：产品单据规则收口（唯一写法）**

- 默认销售单据 **FS**；产品 UI / 手工开票 / 分单仅 **FT + FS**；六种付款方式统一 `domain.NormalizePaymentMethod`。
- 账单同步挡重与已开 scope：`HasSignedSaleForSale` / `ListSignedSaleScopesForSale`（FT+FS，含 DEBITED_*）。
- NC/ND Admin：**FT + FS** 显示冲销/借记；`ready_to_issue` 须 FT **与** FS 系列齐备。
- 认证清单骨架：`docs/fiscal-certification-checklist.zh.md`；回归 `scripts/fiscal-m6-product-regression.mjs`。

## 0.4.30

**M6 D6.1：FS / FR / ND**

- `IssueDocument` 支持 `FT` / `FS` / `FR`；各自独立 ACTIVE 系列；手动开票可选类型。
- ND：`service.IssueDebitNote` → `store.IssueND`；API `POST .../debit-notes`；原票 `debited_gross_total` / `DEBITED_*` 状态。
- SAF-T 含 ND；Setup `nd_series_ok` / `fs_series_ok` / `fr_series_ok`；Admin 注册系列与全额借记按钮。
- 回归：`scripts/fiscal-m6-regression.mjs`；设计 `docs/fiscal-m6-fs-fr-nd.zh.md`。

## 0.4.29

**M5.1：SAF-T Windows-1252 校验修复**

- `validateWindows1252`：CP1252 编解码 roundtrip（修复葡语重音 `Água`、`Guarná` 等误报 INVALID）。
- 回归：`fiscal-m5-regression.mjs` 使用重音 `saft_name`；`saft/build_test.go` 增葡语 VALID + 中文 INVALID 断言。

## 0.4.28

**M5：SAF-T 月报导出**

- 唯一路径：`service.ExportSAFT` → `store.LoadSAFTInvoicesForPeriod` → `saft.Build` → `store.InsertSAFTExport`；Admin §7 `exportSAFT()`。
- API：`POST/GET /local/v1/saft/exports`、详情、下载；空月 `no_invoices`；重复导出追加新归档行。
- 同月 FT + NC 进同一 XML；NC References 与 `invoice_line_references` 一致；Windows-1252 校验。
- 回归：`scripts/fiscal-m5-regression.mjs`；设计定稿 `docs/fiscal-m5-saft.zh.md`。

## 0.4.27

**M3.1b：NC 详情原票回链（读模型收口）**

- `GET /local/v1/fiscal-documents/{id}`：NC 返回 `original_invoice_id`、`original_invoice_no`、`credit_reason`（唯一读 `CreditOriginalForNC`）；原票仍走 `CreditRemainingForInvoice`；NC 不再误返 `remaining_gross_total`。
- Admin NC 详情：原票按钮跳转原 FT 详情；显示冲销原因。
- 回归：`fiscal-m3-regression.mjs` 增加 `nc-detail-original-ref`、`nc-detail-no-credit-remaining`。

## 0.4.26

**M3.1：Admin NC 补强（部分冲销 + 权限 + Setup 可见性）**

- Setup：`nc_series_ok`、`ready_to_credit`；Admin §3「注册 NC 系列」；checklist 显示 NC / 可冲销。
- 发票详情扩展：`credited_gross_total`、`remaining_gross_total`、行级 `remaining_line_gross`（唯一读 `CreditRemainingForInvoice`）。
- Admin 冲销 modal：全额 / 按行（仅 `line_gross`）、确认框、幂等 toast；**仅 FT** 显示冲销按钮。
- `can_issue_nc` enforce（API 409）；设置 §5 checkbox；owner 默认 1、cashier 默认 0。
- 回归：`scripts/fiscal-m3-regression.mjs` 扩展 partial + permission；设计 `docs/fiscal-m3-nc.zh.md` §16。

## 0.4.25

**M3：NC 冲销（全额 P0）**

- 唯一写路径：`service.IssueCreditNote` → `store.IssueNC`；API `POST /local/v1/fiscal-documents/{id}/credit-notes`。
- 独立 NC 系列；原票更新 `credited_gross_total` / `document_status`；`invoice_line_references` 行级引用。
- Admin 发票详情「冲销」（P0 全额）；ESC/POS 打印原票号与原因。
- 回归：`scripts/fiscal-m3-regression.mjs`；设计定稿 `docs/fiscal-m3-nc.zh.md`。

## 0.4.24

**吊销后重启同步：清本机开票授权**

- Agent 启动 `TryPullCloudProvisionIfNeeded`：本机已激活且云端 provision=`not_active`（含 Ops 吊销）→ `ClearLocalActivation`（唯一本机废钥路径）。
- 开票仍不查云；重打不重签，吊销后仍可重打已开票。

## 0.4.23

**同步开票授权：一眼可见的结果态**

- Admin「从运营同步」下方固定状态条：已同步（绿）/ 等待运营激活（黄）/ 失败（红）。
- Ops 未激活改为独立错误码 `ops_activate_pending`（info，不再当硬失败）。

## 0.4.22

**Ops 激活开票 → Agent 自动领取封装签名钥**

- 生产默认关闭本地粘贴 PEM；主路径 `POST /local/v1/setup/activate-from-cloud`（register B' + pull C → `SaveActivation`）。
- 配对后自动尝试向云端注册设备公钥；Ops「激活开票」后可同步领钥。
- UAT/回归仍可用 `FISCAL_ALLOW_LOCAL_PROVISION=1` 粘贴 PEM。

## 0.4.20

**分单开票：同菜累加 + 本票预估金额**

- 「加入当前人」对同一 `line_key` **有理数累加**（如 `1/2+1/2→1`），不再报「已有该菜」。
- 服务端 `NormalizeAllocation` 当场合并重复份额（Parse / Save / Issue / ingest）；签发不会出现同菜多行。
- 当前人表增加只读 **小计** 与底部 **本票预估**（口径对齐 `line_gross` 比例）。

## 0.4.19

**账单同步：按菜小数份额 qty 不再误判为 0**

- `ParseQtyString` 唯一解析入口改为整串 `big.Rat.SetString`（+ `"N n/d"` 混合形）；去掉 `fmt.Sscanf("%d")` 半截匹配。
- 修复 Restaurant 契约十进制份额（如 `"0.33"`）被读成 `0` → ack `share qty must be positive`、同步关台失败。

## 0.4.18

**打印：LAN 连接复用，避免每张票 SOCKA 事件**

- `tcp:9100` 按 host:port **保持一条长连接**，多张票（厨打 + 税票）复用同一 socket，不再每 job connect/disconnect。
- 写失败时自动重连；Agent 重启后首次打单仍可能见 1 对 `+EVENT=SOCKA_*`（固件限制）。

## 0.4.17

**打印：TCP 单次连接 + 中文标题画布居中**

- LAN `tcp:9100` 预检不再单独 dial，避免部分网口机把 `+EVENT=SOCKA_*` 打到小票顶栏。
- Han 位图（`GS v 0`）在 576px 画布内对齐；满宽光栅不再依赖 `ESC a` 居中（兼容新型号热敏机）。

## 0.4.16

**打印机档口下拉：显示档口名称**

- `GET /local/v1/printers` 合并云端 `print_stations`，返回 `label` / `sort_order`。
- Admin「默认打印档口」与开票「打印机」下拉显示 **`档口名 · 打印机`**（如 `厨房 · 172.20.10.3:9100`），不再只有打印机地址 + UUID 片段。
- 唯一格式化：`FiscalUI.formatPrinterStationOption`（`bootstrap/ui/printer-station.js`）。

## 0.4.15

**发票列表：翻页 + 单卡片查询区（对齐 restaurant ListPaginationBar）**

- 共享 `FiscalUI.createListPaginationBar`（第 N / M 页 · 共 X 张、每页 10/20、上一页/下一页）。
- `GET /local/v1/fiscal-documents` 支持 `page` / `page_size`，返回 `total` / `gross_total_sum`；移除 `limit`。
- 发票页合并为单 panel：筛选 + 表 + 底栏；去掉 topbar hint 与 `#invoiceListMeta`。
- 筛选变更回第 1 页；`buildInvoicesQueryPath` / `refreshInvoices` / `refreshHomeStats` 各唯一一份。

## 0.4.14

**发票列表 Phase 2：日期预设 + 搜索**

- 共享 `FiscalUI.createDateRangeFilter`（今天/昨天/近7天/本月/自定义 + 原生 date 起止）。
- `GET /local/v1/fiscal-documents` 支持 `from`/`to`（`invoice_date`）与 `q`（票号/NIF/桌号）。
- 发票页搜索框；空态区分「该时段暂无」/「未找到匹配」；工作台今日统计走 `refreshHomeStats` 唯一路径。

## 0.4.13

**发票列表 Phase 1：主表瘦身 + 详情抽屉**

- 主表 6 列：签发时刻、票号、金额、购方（NIF+名称合并）、来源、重打。
- Hash / ATCUD / 类型 / 状态 / 打印状态移入点行详情；Hash 仅详情内截断预览 +「复制全文」。
- `refreshInvoices` / `renderInvoiceDetailModal` / `reprintInvoice` / `formatInvoiceBuyerCell` 各唯一一份。

## 0.4.12

**发票列表：Hash 入参可见列（无发票日/打印状态）**

- 列：签发时刻、票号、金额、上张 Hash、Hash、ATCUD、类型、单据状态、购方 NIF/名称、来源、重打。
- `ListInvoices` 唯一列表读：JOIN 客户快照；`truncateHash` / `refreshInvoices` 各一份。
- 来源优先桌号 `display_meta`（`orderLabelFromMeta` 唯一）。

## 0.4.11

**开票成功后清空当前槽**

- 有下一未开人 → 自动选中；否则中间/开票槽清空（禁止 fallback 到已开人当 current）。
- 已开人仅保留顶上 chip（✓，可点只读）。

## 0.4.10

**分单：付一张清一张（单人槽 + 人条进度）**

- 顶上人条可点切换；已开 ✓ 可点只读；中间+开票永远只服务当前一人。
- 中间名为分单标记（不进票面购方）；开票条 NIF/名称为唯一购方；跨票无身份约束。
- 去掉「添加用餐人 / 保存分单」；标记名失焦/回车建人；**签发 = 唯一 allocation PUT**（`commitSplitAllocationForIssue`）。
- 切人丢弃未提交改动并清空开票条；提交时已开人份额强制用 committed 副本，避免误改已开人。

## 0.4.9

**分单左右数量守恒 + 超分实时提示**

- 左边剩余 = 源行 − 本机全部分配（`localRemainingMap` 唯一）；改右边整/分子/分母即时刷新左边（`onSplitQtyEdited` → `paintSplitPoolAndHint`，不重建输入框）。
- 超分：红字 `#splitAllocHint` + toast；保存/开票前 `assertSplitNotOverAllocated` 阻断。
- 分完（剩余≤0）不再出现在左边。

## 0.4.8

**收银账单本机按菜分单工作台**

- Admin：`view-bill-split` 主区（左剩余池 / 右当前人份额 / 同页开票条）；废止列表下钻 `#billDetail`。
- 本机 `allocation_json` + OCC `allocation_revision`；入库冻结 `source_lines`；不回写云。
- `whole_table` 可本机代分后 `mode=person`；签发校验超分；清草稿须人开完且池空。
- 唯一路径：`DraftPersonFromAllocation` / `SaveBillDraftAllocation`；`DraftPartToSaleSnapshot` 仅适配器。

## 0.4.7

**NIF 失焦即时校验**

- 唯一绑定 `bindCustomerNifAutofill`：`blur` → Mod-11 toast；签发/保存仍走 `assertCustomerNifOrToast`。
- 覆盖手工开票、收银账单（含按人）、客户表单。

## 0.4.6

**Admin 用语方案 A：收银账单 / 手工开票**

- 侧栏：「收银账单」（待开票 · 来自收银）、「手工开票」（本机新建）；废止侧栏主名「待开票账单」「订单」。
- 工作台 CTA：「新建开票」「处理收银账单」；SSE toast「有新的收银账单」。
- 文档：原型 README / workbench §0 / M2.6 定法同步；`TestAdminHTMLSchemeACopyUnique` 锁唯一文案。

## 0.4.5

**待开票实时提示 + 税率/NIF 收口 + 票面 MESA/认证折行 + 按人 NIF**

- **SSE**：草稿写入/删除 → `uievents.Hub` → `GET /local/v1/events`；Admin 侧栏角标 + `refreshBills`；禁空转轮询主路径。UAT 门铃：`POST /local/v1/dev/bill-sync/pull`（同进程 `PullAndIngest`）。
- **税率**：唯一 `vatpercent.Normalize`（`23`→`23.00`）；商品保存/同步/手动开票统一；清晰中文错误。
- **NIF**：唯一 `ptnif` Mod-11（空=散客；`999999990` 放行）；Admin + `ApplyCustomerOverride` + 客户保存。
- **票面**：有桌号印 `MESA:`；认证句超宽故意两行（`formatCertificationFaceLines`）。
- **按人**：每人独立 NIF/名称 +「签发此人发票」。

## 0.4.4

**订单添加商品：检索 + 新建一体弹窗**

- 去掉「添加一行」；唯一入口「添加商品」→ `openProductWorkbench`。
- 弹窗：名称/编码检索选用；无命中可新建（同一套 `#pCode`… 字段）；保存走 `saveProductFromFields` 并加入订单。
- 商品页新建/编辑复用同一工作台。
- **P0 定法（文档）**：餐馆不加扫码；商超扫码为主路径（实现待后续刀）。

## 0.4.3

**Admin 工作台双 CTA + FT 票号加粗**

- 餐馆工作台：`新建订单` 与 `处理待开票账单` 同级 `.cta-big`；有 open 待开票时 `focusHomePrimaryCta` 优先后者。
- FT 票面：`Fatura No.` 整行 `ESC E` 加粗（不倍高）；唯一写在 `RenderESCPOS`。

## 0.4.2

**Admin：待开票账单列表金额 + NIF 体验**

- 列表 API / UI 显示 `gross_total`（整桌直读；按人汇总 splits）。
- **待开票账单** 与 **订单开票** 共用客户 datalist + 选 NIF 自动填名；登录即预拉 customers。
- 签发前 UI 校验 NIF 须 9 位数字（空=散客）；唯一 helper：`billSyncPayloadAmount` / `assertCustomerNifOrToast` / `renderCustomerNifDatalist`。

## 0.4.1

**Admin：按人账单 scope 对齐 cloud**

- 同步载荷 `scope_type=split` 与开票 API `mode=person` 分离；唯一 helper：`syncScopeType` / `isSplitSyncScope` / `billScopeLabel`。
- 待开票账单列表/详情正确显示「按人」并列出 splits 人选。
- 回归：`TestAdminHTMLSplitSyncScopeHelper`；`scripts/fiscal-admin-split-ui-prep.mjs`。
- M4 联调清单：`docs/fiscal-m4-farvoo-uat.zh.md`（白云饭店 · 整桌+按人）。

## 0.4.0

**M2.6：正式 Admin + 重打 API**

- 重打唯一路径：`print.ClonePayloadForReprint` → `store.CreateReprintPrintJob` → `POST /local/v1/fiscal-documents/{id}/reprints`（不重签）。
- 发票列表/详情：`GET /local/v1/fiscal-documents`、`GET /local/v1/fiscal-documents/{id}`。
- 正式 Admin（v2 原型）：订单四步、餐馆/商超、待开票账单、商品/客户/设置；替换调试 § 页。
- 回归：`scripts/fiscal-reprint-regression.mjs`。

## 0.3.99

**FT 收口：薄商品 / 客户 + 手动开 FT**

- LOCAL 商品：`UpsertLocalFiscalProduct`（REMOTE 同步 `UpsertFiscalProductByCode` 不覆盖 LOCAL）。
- LOCAL 客户：`UpsertLocalCustomer`；开票 `ensureCustomerIDTx` 绑定 `invoices.customer_id`。
- 手动 FT 唯一入口：`POST /local/v1/fiscal-documents/manual` → `catalog.BuildManualSaleSnapshot` → `IssueDocument`。
- Admin §6–8：商品 / 客户 / 手动开票（去掉旧 demo 直开 FT）。

## 0.3.98

**FT 明细表头 + 店名抬头**

- 唯一 `formatItemLinesHeader` / `formatItemLine`：Qtd、Preco 分列宽；明细区 `rule` → 表头+Soma → `rule` → 行（上下虚线紧贴、不插空行）。
- 店名仅 `LegalName`：加粗 + 1×2（`GS ! 0x01`），下空一行；地址/NIF 仍 1×1。

## 0.3.97

**中文出品联：表头与数量同一套列画布**

- `stationSlipColumnBlockUsesHanCanvas`：`print_locale=zh` 时强制 Items/Qty 走 Han 画布（含西文菜名）；禁止中文表头位图 + 拉丁等宽数量混排导致「数量」与数字错位。
- 葡/英出品联、收据、FT 不动。唯一门闸仍该函数。

## 0.3.96

**FT 票面铺满 80mm（48 列，对齐样票）**

- `receiptWidth` 32→48（与厨打 `escposWidth` 一致）；虚线/`moneyRow`/Resumo IVA 铺满；禁止再缩窄。
- 唯一渲染仍 `RenderESCPOS`。权威：`docs/fiscal-ft-receipt-layout.zh.md` P0#7。
- `POST /local/v1/fiscal-documents` 贯通 `station_id`；M2 smoke 用 `-config` + `station_printers`（去掉失效的 `FISCAL_PRINTER_TCP`）。

## 0.3.95

**Setup 向导显示版本号**

- `AppVerName` = 产品名 + 版本（安装窗口标题可见，例如 `Farvoo Fiscal Agent 0.3.95`）。
- `UninstallDisplayName` 仍为产品名（托盘卸载前缀匹配不变）。
- `wizard-before` 提示对照窗口标题确认版本。

## 0.3.94

**收据菜品行不加粗（列头 / 应付仍加粗）**

- `writeReceiptMenuBodyLine`：列头 `bold=true`，菜品行 `bold=false`（Han 位图与拉丁 `ESC E` 一致）；避免含汉字菜名比拉丁行更黑。
- 应付等其它票面加粗不变。

## 0.3.93

**FT 脚对齐样票：认证在 QR 上、TOTAL 突出、无 Hash 行**

- `Fatura No.:`；TOTAL 加粗倍高；认证=`{四字}-Processado…`（无 `Hash:`）；ATCUD+QR 居中 module=6；QR 下只留白+`GS V 66` 切。
- 依据 VOZ/Pingo 样票原文 + 0.3.92 真机横切。见 `docs/fiscal-ft-receipt-layout.zh.md`。

## 0.3.92

**FT 票面：居中抬头 + 单行明细**

- 抬头 `ESC a 1`（法定名加粗）后回左；明细表头 + 单行 `qtyx price vat%-name … soma`（废两行品名模式）。
- 店名仍仅 `merchant.legal_name`；唯一 `RenderESCPOS`。见 `docs/fiscal-ft-receipt-layout.zh.md`。

## 0.3.91

**FT 票面 P1：1252 编码、列宽 32、QR 居中缩小、脚留白**

- 拉丁编码唯一 `internal/escposenc.Windows1252` + `ESC t 16`（厨打复用）；禁 UTF-8 直出。
- 列宽 32 + rune 计宽，避免付款行孤儿金额；联次 `1a Via - Original`；QR 居中 module=4，认证/Hash 后留白再切。
- 权威：`docs/fiscal-ft-receipt-layout.zh.md`。

## 0.3.90

**FT 热敏票面按零售参考重整（唯一 RenderESCPOS）**

- 抬头 → 票号/日期/联次 → 客户 → 明细（税率%）→ 合计+付款 → Resumo IVA → ATCUD/QR/认证/Hash。
- 禁止 `FT: FT FT…` 重复前缀；出纸仍 `printToTarget`。见 `docs/fiscal-ft-receipt-layout.zh.md`。

## 0.3.89

**税票 FT 出纸复用档口 `printToTarget`（TCP/USB）**

- 开票必填 `station_id`；`local_print_jobs.station_id`；worker 经注入 `PrintBytesFn`→`parsePrinterTarget`+`printToTarget`（与厨打同一出口）。
- `GET /local/v1/printers`；Admin §7 档口下拉 + 链 `17892/configure`；去掉 fiscal 专用 TCPSink / Memory 假成功生产路径。

## 0.3.88

**Admin 反馈对齐 restaurant Toast**

- 唯一组件 `FiscalUI.showToast`（`/fiscal-ui/toast.js`）；Admin 保存/开票成败右下角 toast，禁止页内再造 banner。
- 测试锁死 Admin 不得内联第二套 `showToast`。

## 0.3.87

**M2.5 草稿工作台：整桌/按人 + NIF**

- `POST .../issue`：`mode`/`scope_id`/`customer_nif`；按人 `DraftPartToSaleSnapshot`；互斥 `scope_mutex`；按人开完才硬删草稿。
- `GET .../bill-drafts/{id}` 已开标记；`POST .../discard`；签票成功不因清草稿失败失败（`cleanup_pending`）。
- Admin §7 演进为工作台（每人独立 NIF）。

## 0.3.86

**账单同步进本地草稿（不自动开票）+ 整桌从草稿开 FT**

- 打印 Realtime/Polling 同管道加订 `bill_sync_jobs` → `pending-bill-syncs` → 本地 `bill_sync_drafts` + 按 `item_code` upsert 商品，再 ack。
- Admin §7：open 草稿一键整桌开 FT（散客+全额现金）；`POST /local/v1/bill-drafts/{id}/issue`；映射唯一 `DraftToSaleSnapshot` → `IssueFromBillDraft` → `IssueDocument`。
- 开票成功 **硬删** 该 `source_sale_id` 全部草稿；再同步靠税务库 `HasSignedFTForSale` → `already_invoiced`（不保留 `invoiced` 行）。
- `vat_rate` 同步用百分数串（如 `"13.00"`）；开票映射为小数串。`split` 草稿本刀拒绝开票。

## 0.3.85

**本机激活默认开：不用再设系统环境变量**

- Agent 启动时默认 `fiscal_allow_local_provision` / AT mock；可用 `config.json` 改，env 仍可覆盖。
- 装完托盘即可走 Admin 激活开票流程。

## 0.3.84

**产品身份收口：Farvoo Fiscal Agent 打包 / 安装 / 发布**

- 产物与 Inno：`FarvooFiscalAgent.exe`、`FarvooFiscalAgent-Setup-amd64.exe`、`installer/farvoo-fiscal-agent.iss`（AppId GUID 不变）。
- 升级：`PrepareToInstall` taskkill 新 exe + 迁移窗口 `MesaPrintAgent.exe`；无 AppMutex。
- Windows 数据目录：`%LOCALAPPDATA%\Farvoo Fiscal Agent\`；配置仍在 `.config/farvoo-fiscal-agent`。
- 本仓 CI：tag `fiscal-agent-v*` → `.github/workflows/fiscal-agent-release.yml`。

## 0.3.83

**Realtime 断网回落：本批打完后整进程重启再试推送；控制台/状态字色统一**

- Realtime→polling fallback 后，本批至少一单打印成功且本地队列打空 → **唯一**自动恢复路径：托盘 `requestTrayRestart`（与菜单「重启」同逻辑，不弹确认）；5 分钟冷却防重启死循环。
- 托盘状态首行不再 `Disable`（避免发灰）；调试控制台统一亮白字；设置页 `.status` 与正文同色。

## 0.3.82

**出品联固定壳跟打印语言（与预结同一规则）**

- 唯一入口 `printTicketLabels(locale)`：zh→中文壳，否则英文；出品联/预结/收据共用。
- 删除出品联强制 `stationTicketLabels()` 英文第二套。
- 票头/页脚 branding：`ticketBrandingWord`（zh `餐厅` / 其它 `restaurant`）。

## 0.3.81

**修复：中文位图废纸（档口行距 + 预结单拆行）**

- GS v 0 **不再尾随 LF**（图高已走纸）；收紧位图上下 padding。
- 预结/结账含汉字菜单行：唯一入口 `escposHanReceiptRow`（576 单行三栏）；合计 `escposHanPadRow`；禁止垫 48 列再 `wrapDisplay`。

## 0.3.80

**出品联：Qty 列 8→4，菜名/备注可贴得更近数字**

- 唯一列宽 `stationSlipQtyColWidth = 4`（仍右对齐贴右 4 列边距内侧）；正文折行右界随 `stationSlipQtyColStart` 自动右移。
- 菜名「列宽够则一行」、576 画布、备注跟语言：不变。

## 0.3.79

**修复：POS-80 576 满纸 + 备注跟打印语言 + 取消前缀半号**

- Han/GS v 0 画布 `bitmapTextMaxWidthPx = 576`（48×12）；禁止 384。
- 备注标签唯一来源 `labelsFor(locale).itemNote`（zh `备注: ` / en `Note: ` / pt `Observação: `）；删除死常量。
- 前缀与正文同字号；删除 `hanNotePrefixFontPx` / `escposHanNoteRow` / `renderBitmapNoteRow`。
- 菜名折行：保持 Font A 列宽闸门（不回退）。

## 0.3.78

**修复：站票左右边距对称 + 备注首行可写满**

- 菜名、备注左缘统一为 `Items` 表头左缘（col `stationSlipSideMargin` = 4）；删除 col 5 菜名 / col 1 备注第二套左距。
- 拉丁 Qty 表头/数量在 8 列 field 内 **右对齐**（`padFieldRight`），与 Han `hanQtyTextStartPx` 一致。
- 备注 `wrapHanNoteLines`：首行先扣前缀宽再折正文，避免 font 34 下「Observação:」占满首行只剩两字。

## 0.3.77

**修复：Qty 贴右 + 中文备注并入 Han canvas（唯一标尺）**

- Qty 表头/行内数量在 8 列 field 内 **右对齐**（`hanQtyTextStartPx`），不再 band 内居中留大块右侧空白。
- 备注与菜名同 canvas：`wrapHanNoteLines` + `escposHanLeftRow`；**禁止** `wrapDisplay` → `escposBitmapText` 二次折行。
- 续行 hanging indent；`wrapHanTextByPx` 优先在空格处断行。

## 0.3.76

**修复：中文站票 Qty 与表头同列（384px 画布 + 像素锚点）**

- 含汉字的 Items/Qty 区块：表头与菜品行同一张 384px 画布；数量 `TextOut` 钉在 Qty 列像素带，不再用空格假对齐。
- 纯拉丁行仍走 Font A 48 列；中文位图按角色字号（页脚 0.75×B / 正文 B / 标题 1.5×B）。

## 0.3.75

**修复：中文站票 Qty 掉行 / 与菜名粘在续行**

- 站票菜品行只走 `stationSlipItemLine`（按 display 列钉 Qty）；删除 `stationSlipItemBitmapLine` 拼接后再 wrap 的路径。
- 含汉字时按 `bitmapMaxDisplayCols` 折菜名；数量只在首行右侧，续行仅菜名。

## 0.3.74

**中文位图字号可配置（功能设置 → payload）**

- 读 `print_jobs.payload.han_bitmap_font_px`（缺省/越界回退 24）；折行列宽随字号变。
- 店级配置在功能设置「打印助手」；下一张云端打印任务即生效。

## 0.3.73

**中文菜单位图：固定 24px + 只折行不截断；清理 GBK 误导命名**

- Han 字号默认 `bitmapTextDefaultFontPx=24`（`DoubleH`/`DoubleW` 不再加倍 TrueType）。
- `escposBitmapText` / 出品联菜名与备注：`wrapDisplay` 折行，不截断；菜名续行无 Qty，首行保留数量。
- `localeUsesGBK` → `printLocaleIsZh`；删除 `text_encoding_gbk` 文案；无 GBK 出纸路径。

## 0.3.72

**回退：恢复 0.3.67 中文位图出纸（店端已验证可读）**

- print-agent 源码整体回退到 `7f9c1126`（当时 VERSION 为 0.3.67）：含「先清白再 TextOutW」位图、试打中英葡；不含 0.3.68+ 格子/`ESC J`/强制 FontPx/拉丁半行混打等后续改动。
- 本版号 **0.3.72**（不可复用已发的 0.3.69–0.3.71）；行为对齐本地已验证的 0.3.67 包。

## 0.3.67

**配对/设置页：试打可选中英葡**

- configure / setup 试打增加「试打语言」三选一（zh / en / pt），与托盘界面语言无关。
- `/api/test-print` 接受 `locale`，纸面标签与编码路径跟所选语言走。

**修复：中文位图试打空白**

- Windows GDI 渲染改为先清白再 `TextOutW` 再采样；画完后不再整帧刷白（此前会打出空白光栅）。

## 0.3.66

**隐藏托盘卸载入口**

- 托盘右键菜单不再显示卸载按钮。
- 安装器/Windows 系统卸载路径保留。

## 0.3.65

**中文票面改为位图输出**

- 默认中文打印不再依赖整票 GBK 模式，中文行转为 ESC/POS raster bitmap。
- 显式 UTF-8 配置继续保留；旧 GBK 配置按自动位图处理。
- 出品联、结账小票、连接测试统一走同一中文输出策略。

## 0.3.63

**档口冲突：向导内「接管并保存」；凭证失效提示重配**

- 云端 `POST /api/print-agent/routing` 支持 `force_takeover`：从其他活跃设备摘掉冲突档口再写入本机（不必误吊刚配对设备）。
- Setup/Configure：冲突时显示「接管并保存」；401/吊销失效时提示重新配对。
- Dashboard「已配对收银机」：无映射标「尚未映射档口」；吊销未映射设备时加强确认文案。

## 0.3.62

**托盘卸载：找对 Inno 卸载项并真正拉起 unins000**

- 注册表键认 Inno 实际写入的 `{GUID}}_is1`（外加 DisplayName 前缀匹配、exe 旁 `unins000.exe` 兜底）。
- 启动卸载器：解析 UninstallString → `ShellExecute`（不再 `cmd /C` + HideWindow）。
- Setup：`AppVerName` / `UninstallDisplayName` 固定为产品名，避免 DisplayName 带 `version X`。

## 0.3.61

**Cloud claim Realtime URL；重配热切换；托盘一键卸载**

- Connected 重配：进程内 `rebindTrayAgentWork`（不杀托盘 / `:17892`）；菜单「重启」仍整进程重启。
- 托盘新增「卸载…」：清除本机配置与日志，并拉起 Setup 卸载器（便携版仅清数据并提示手删）。
- 须配合 Web：cloud claim 的 `supabase_url` 固定 `getPublishedSupabaseUrl()`（`*.supabase.co`），Mode B 仍可优先 `api_base`。

## 0.3.64

**Setup 覆盖升级：运行中直接装，不要先退出 / yes-no**

- 去掉 `AppMutex`（会挡在「请先关闭再 OK/Cancel」）。
- 去掉 `CloseApplications=yes/force`（会问是否关闭应用）。
- 唯一关托盘路径：`PrepareToInstall` 静默 `taskkill /F /IM MesaPrintAgent.exe`；仍 `PrivilegesRequired=admin` + `UsePreviousAppDir` + `restartreplace`。
- 托盘 `agentMutexName` 只防第二进程启动，不参与 Setup。

## 0.3.60

**Setup 覆盖升级（管理员 + 关闭运行中进程）**

- Inno：`PrivilegesRequired=admin`（匹配 Program Files / HKLM 卸载项，升级而非“新装”）。
- （已被 0.3.64 取代）曾用 `AppMutex` + `CloseApplications`；exe 用 `restartreplace`；`UsePreviousAppDir=yes`。
- 向导前提示会请求管理员权限并在替换前关闭 `MesaPrintAgent.exe`。

## 0.3.59

**配对成功直接进入打印机设置**

- `/api/pair` 成功后浏览器唯一出口：`location.replace` 到 `/configure`（不再停在成功面板/可选链接，避免误以为失败）。
- Connected 重配触发的托盘重启延迟约 2s，先让跳转落地再杀本机 HTTP。

## 0.3.58

**配对成功后禁用「连接并保存」10 秒**

- 成功后清掉 URL/输入框里的配对码，避免刷新或连点复用一次性码。

## 0.3.57

**Realtime：`supabase_url` 跟 `api_base` 同 host 时对齐 scheme**

- claim 上报 `api_base`；服务端以该 origin 写 `supabase_url`（避免 Tunnel 把 proto 弄成 http → `ws://` bad handshake）。
- 启动/配对落盘：`alignSupabaseURLWithAPIBase` 纠正已有错误配置（同 host 的 http→https）；云端不同 host（Vercel vs `*.supabase.co`）不改。

## 0.3.56

**claim-on-fetch；JWT renew 强制 refresh**

- `GET pending-jobs` 服务端已 claim-on-fetch 时，agent 不再对已非 `pending` 的任务重复 PATCH `processing`；仍兼容旧服务端（`pending`/空状态时照旧 PATCH）。
- Realtime 因 token 临近过期退出后，重连前**必定** refresh（不再因仍在 skew 内跳过），避免同秒连续 renew。
- `connect` 分步日志：ensuring token → dial → subscribe → connected。

## 0.3.55

**重配后重建 Realtime；店内 CDC 含 print_jobs**

- Connected 后再配对成功会自动重启托盘进程，避免旧 Realtime 会话 + 新 `api_base` PATCH 分裂（`job_not_found`）。
- 首次未配对配对仍走原 bootstrap，不额外重启。
- 配合 Web：Mode B claim 的 `supabase_url` 跟请求边沿 origin；on-prem ensure 将 `print_jobs` 加入 `supabase_realtime`。

## 0.3.54

**未配对即可用本机 17892 配对页**

- 托盘启动即监听 `127.0.0.1:17892`（`/pair`、`/configure`、`/api/health`），不再等 Connected 后才起本地 HTTP。
- 未配对 bootstrap 优先打开同一端口的 `/pair` 并等 JWT 落盘；托盘路径不再并行起 17890。
- Dashboard「在本机打开设置」与托盘「打印机设置」未配对时也可 probe/打开；CLI `pair` 仍可在无托盘时用 17890。

## 0.3.53

**启动排障日志；撤回定时补偿与启动总超时**

- 保留启动阶段日志（拉配置 / 同步档口 + 耗时）、托盘 `ready (UI only)` vs `Connected`、入队等待时长与打印耗时，便于分辨网络卡住。
- 撤回 Realtime 健康时定时拉 `pending-jobs`、开门 reconcile，以及启动路径统一 HTTP 总超时；启动恢复行为与线上一致（网通后同一次请求可成功）。
- Token 刷新仍使用原有短超时；仅启动/连接/重连等原有时机补拉 pending。

## 0.3.51

**打印代理通知模式可观测性（Realtime / Polling）**
- Heartbeat 上报并写入 `print_agent_devices.notification_mode`，当 Realtime 不可用/失败后自动降级到 Polling 时也会同步体现。
- 后台 `PrintAgentDevicesPanel` 增加“运行方式”展示每台设备当前实际使用的 notifier 模式。

## 0.3.50

**清理死路径；本地队列生命周期收口**

- 删除不可达的单体 `runPollLoop` 及仅为其服务的队首轮转辅助。
- 正式路径统一为 Notifier + JobProcessor；暂不可打 / claim 失败用 `Requeue`，终态与 Retry 用 `Forget`。
- Realtime 推送、补偿拉取、Polling 共用同一 `jobEligibleForQueue` 入队规则。

## 0.3.49

**省流：云端配置只在启动拉取；心跳 5 分钟**

- 运行中不再定时请求 `runtime-config`；改 Dashboard 营业时段/轮询后需托盘「重启」。
- 设备心跳改为每 5 分钟；Dashboard 约 10 分钟无心跳视为离线。
- 营业时间闸门仍每 15 秒在本地判定（不上网）。

## 0.3.48

**营业时间支持跨午夜**

- 窗口仍为 `{start,end}`：若结束钟点早于开始（如 `19:30–02:00`），按跨天半开区间判定。
- 与 Dashboard 保存规则对齐；开始与结束相同仍非法。

## 0.3.47

**营业时间闸门与托盘状态对齐**

- 关店时统一黄灯「非营业时间」，空闲 Ready 不再盖成绿灯。
- 关店清空待打印队列并清除去重，开店后同一任务可重新入队。
- 定时热更新云端营业时间/轮询配置，改时段无需手动重启 agent。
- Polling / Realtime 入队与打印前均过同一 `scheduleOpen` 闸门。

## 0.3.46

**Realtime：JWT 到期前主动续期**

- 连接与订阅前按 `exp` 提前刷新 session，减少中途断线。
- JWT 过期辅助函数与测试去重，行为与 supabase-js 对齐。

## 0.3.45

**Realtime session 契约对齐 GoTrue / supabase-js**

- Auth refresh 使用官方 JSON body（修复生产 `bad_json`）。
- 连接前按 JWT `exp` 决定是否 refresh；刷新失败不再假装成功，走既有 Realtime→Polling 回退。
- WebSocket 握手只带 URL `apikey`；用户身份仅在 subscribe 的 `access_token`。
- 已配对时「打印机设置」露出「重新配对」→ 同一 `/pair` 页。

## 0.3.44

**Realtime 使用店内 print_agent 员工 session**

- 配对 claim 若返回 `access_token` / `refresh_token` / `anon_key`，默认用 Realtime 听本店 `print_jobs`；失败自动回退 polling（兼容仅有 `agentjwt` 的旧配置）。
- 控制台与托盘显示当前模式（Realtime / Polling）；打烊时段与 polling 一样不入队、不出票。
- 需配合 Web：系统 `print_agent` 员工、claim 签发 session、print_jobs RLS。单独升级 Agent 而无 Web/migration 时仍走 polling。

## 0.3.43

**出品联备注折行**

- 菜品备注（`Observação:`）超长时按 Items 区宽度折行完整打印，不再截断加省略号；续行不进入 Qty 列。
- 业务侧单条备注上限仍由 Web `APPEND_CART_NOTE_MAX_LEN`（120）约束。

## 0.3.42

**账单菜单区排版**

- 列头（Items / Qty / Pri）、菜品行、Amount Due 统一 Font A 1×2 加粗；英文价格列头由 Original Price 改为 Pri。
- 费用明细与时间戳仍为 1×1 普通；出品联不受影响。

## 0.3.41

**出品联 / 账单纸面版式**

- 出品联：Items 表头左缩进 4（对齐 Guest 的 t），菜品行再缩进 1；Qty 列内居中；左右边距对称。
- 账单：菜品行改为 1×2 字号（表头/费用/时间戳不变）；不印备注行。
- 需配合 Web 端：账单菜品标签与出品联一致（`{编号}-{菜名}`，无类别前缀）。

## 0.3.40

**出品联（Guest Order）版式**

- 菜品区改为 1×2 字号；列模型左/右各缩进 1，Qty 列头偏左对齐。
- 菜品行仅 `{编号}-{菜名}`；可选居中分类分组行由 Web 配置开关控制（默认关）。
- 出品联固定 Windows-1252（葡语/英语重音）；页脚 `Printed By:restaurant`。

## 0.3.39

**换店重新配对**

- 配对成功后持久化 `restaurant_id`；切换到另一家餐厅重新配对时，自动清空旧店的档口打印机映射，引导重新配置。
- 需配合 Web 端 claim 设备转移（同次发布）；单独升级 Agent 无法解决换店 409 冲突。

## 0.3.38

**预结/结账小票：表头与虚线间距**

- 去掉虚线与 `Items` 表头之间多余的一行空白（v0.3.36 误加）；菜品行之间的间距不变。

## 0.3.37

**预结/结账小票：自助餐 Qty 列**

- Qty 列加宽至 9 字符并居中，支持 `A4-C2`、`A9`、`C3` 等自助餐人数标签（由 Web 端 `share_qty_label` 下发）。

## 0.3.36

**预结/结账小票：菜品行间距**

- 表头 `Items` 与上方虚线之间增加一行空白。
- 每道菜品（含备注后）与下一行之间增加同等空白，便于核对长编号行。

## 0.3.35

**托盘：重启**

- 托盘右键菜单在「退出」上方新增 **重启**，可重新加载云端配置并恢复打印，无需手动退出再打开。
- 更新相关提示文案（已运行、首次启动等）。

## 0.3.34

**安装器：可选桌面快捷方式**

- Inno Setup「Select Additional Tasks」页新增 **Desktop shortcut**（默认不勾选），与 **Sign-in startup** 并列展示，便于用户按需勾选。
- 卸载时移除安装器创建的桌面与登录启动快捷方式。

## 0.3.33

**安装器：登录自启默认不勾选**

- Inno Setup 向导「当前用户登录时启动」改为默认**不勾选**；需要登录自启的用户可在安装时手动勾选。

## 0.3.32

**备注行前加 `Observação:` 标签**

- 出品联与预结/结账：菜品备注仍单独一行、下划线，前缀固定为 `Observação: `（与备注内容同一行）。

## 0.3.31

**统一打单排版：出品联 1×1 + 备注下划线**

- 出品联菜单项改回 **Font A 1×1**（与预结单菜品密度一致），票头/桌号仍为 2×2。
- 出品联与预结/结账单：菜品 **备注** 单独一行、**下划线**（ESC/POS `ESC -`）；菜品名不加粗。
- 预结/结账此前未输出的 `note` 字段现已打印。
- 合并票头与菜品行排版逻辑，移除 2×2 菜单专用冗余代码。

## 0.3.30

**厨房单菜单行距**

- 2×2 菜单块行距略加大（ESC/POS 行距），分类/菜名/数量行不再贴得过密；页眉页脚不变。

## 0.3.29

**修复托盘「打印机设置」保存无反应**

- 托盘本地 HTTP（`:17892`）未放行 `/wizard-ui-shared.js`，导致 `MesaWizardUI` 未加载、点击保存无反应；已修复。

**厨房单菜单字号加大一档**

- 厨房单 **仅菜单项**（分类标题、菜名、数量、备注）改为 **2×2**；`restaurant`、人数、`Items/Qty` 表头、页脚等其余行保持原字号。
- 菜单块倍宽下列宽按 24 字符排版，长菜名截断略早，纸长会略增。

## 0.3.28

**支持清除全部档口映射**

- 打印机设置中可将所有出品档口置空后保存，**解除本机全部打印职责**（本机不再接收任何打印任务）。
- 清空映射**仅影响当前这台 Agent** 的云端 `routing_snapshot`，**不会覆盖或删除其他 Agent** 已占用的档口。
- 保存流程仍为先同步 MesaGo、成功后再写本地配置；试打仍须先选择档口打印机。
- 配置/setup 向导共用 `wizard_ui_shared.js`，减少重复逻辑。

## 0.3.27

**多代理打印隔离（需 MesaGo Web 与 Print Agent 同时升级）**

- **按设备过滤待打印任务**：`pending-jobs` 只返回本机 `routing_snapshot` 已订阅档口的任务，避免多台 Agent 抢同一厨房单。
- **档口映射冲突校验**：保存映射时，若某档口已被另一台 Agent 占用，云端返回 **409**，本机配置**不会**保存。
- **先同步云端、再写本地**：配置向导改为校验 → 同步 MesaGo → 成功后再写入本机 config。
- **认领二次校验**：不属于本机档口的任务无法 claim（403）。
- **配置界面**：冲突时展示具体档口与占用设备名称。
- **Dashboard**：打印助手设备列表显示已映射档口名称。

**升级注意**

- 升级后请在各 Agent 上**重新保存一次档口映射**，云端 snapshot 才会生效。
- 若之前有多台 Agent 映射重叠，保存时会提示冲突，需手动拆分到不同设备。
