# 本次改动业务场景测试报告：云端拒绝配对时不再退出登录

分支 `fix/cloud-pairing-rejected-logout`，基于 `main` 96fdb8a（0.5.87）。

## 1. 本次修改

- **问题**：已配对、已填税号、开票授权未完成的主机，点「设置」会自动向云端申请授权。云端拒绝配对凭证时，本机返回 401 `unauthorized`，页面当成登录失效，退回登录页。由 `2dbbf7e` 引入，0.5.84 起受影响。
- **终点形状**：401 `unauthorized` 只表示开票员登录失效；云端拒绝配对用 403 `cloud_pairing_rejected`。
- **权威依据**：`docs/fiscal-m3-2-operators.zh.md`（登录会话）；同类错误 `cloud_not_paired` 已是 403。
- **唯一写法**：`service.go` 的 `cloudCallErr`，设备登记、门店业态、拉取授权三处共用。
- **清冗余**：删除 `ErrCodeUnauthorized` 及其 401 映射；删除页面按错误文字猜「配对」的正则；缺少设备号改为返回 `cloud_not_paired`。
- **文件**：`service/service.go`、`service/operators_policy.go`、`api/routes.go`、`bootstrap/admin/index.html`、`bootstrap/ui/admin-i18n.js`、`api/cloud_pairing_rejected_test.go`。

## 2. 核心业务规则

- 【本次新增】云端错误不得影响本机登录状态。
- 【已实现】登录真正失效时仍退回登录页。

## 3. 详细测试场景

页面测试环境：mock AT、临时库、始终返回 401 的假云端。

| 场景 | 预期 | 结果 |
|---|---|---|
| 旧代码：登录后点「设置」 | 复现问题 | 【已验证】复现，提示「请重新登录」并退回登录页 |
| 新代码：登录后点「设置」 | 留在设置，登录有效 | 【已验证】pass |
| 新代码：手动申请开票授权 | 提示重新配对，不退出 | 【已验证】pass |
| 新代码：登录已失效再点「设置」 | 退回登录页 | 【已验证】pass |
| 登记 / 业态 / 拉取授权分别被拒 | 均为 403 `cloud_pairing_rejected` | 【已验证】pass（自动测试；同一测试在旧代码上失败） |
| 真实门店主机重新配对后完成授权 | 授权成功 | 【未验证】需要门店主机 |

## 4. mesa-local-product-test

N/A，不经 Mesa `:3000`。替代验收：上面的页面测试和 `go test ./...`。

## 5. 实际测试结果

`go test ./...`、`go vet ./...` 全部通过。`scripts/check-fiscal-agent.sh` 和 `fiscal-*-regression.mjs` 未跑：未涉及签发和 AT 路径，发布前须跑前者。

## 6. 风险与待确认

- 配对凭证失效的主机仍需重新配对，才能完成开票授权。
- 登录后 30 分钟不续期是 9 月 1 日起就有的问题，不在本次范围。
- 手动申请授权失败时，同一提示弹两次，本次未改。
