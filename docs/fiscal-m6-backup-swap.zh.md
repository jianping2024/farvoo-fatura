# M6 D6.3 / D6.4 — 备份、恢复、数据库检查与换机

> **状态：定稿**（2026-12-28 重写：加入自动备份、启动/退出检查、页面恢复、恢复次数）
> **权威：是**
> **依据：** Despacho 8632/2014 的 2.5.1、3.1.2、3.1.3
> **关联：** [`fiscal-sqlite-schema.zh.md`](fiscal-sqlite-schema.zh.md)；[`fiscal-ops-signing-key.zh.md`](fiscal-ops-signing-key.zh.md)；[`fiscal-certification-checklist.zh.md`](fiscal-certification-checklist.zh.md) C7.1 / C7.2

不做：云端备份；把数据发到任何外部服务。

## 1. 备份

唯一写法：`store.BackupFiscalDB(kind)`（`VACUUM INTO`，写完才改成正式文件名）。

| 类型 | 什么时候 | 会不会自动删 |
|------|----------|--------------|
| `auto` | 有改动时每小时一次；正常退出时；设置第二个位置时 | 会：保留最近 48 份，另外每天一份、保留 30 天 |
| 手动 | 点「备份税务库」、换机 | 不会 |
| `upgrade` | 数据库升级前 | 不会 |
| `before-restore` | 恢复前，把当时的库整个留下 | 不会 |

- 位置：税务库旁边的 `backups/`，文件名 `<库名>-[类型-]YYYYMMDD-HHMMSS-<随机>.db`。mock / test / prod 三个库互不相干。
- 第二个位置（U 盘或另一块硬盘）：每次备份都复制过去。设置存在本机 `fiscal-secure/<库名>.backup.json`，不进税务库，也不随恢复变回去。
- 备份失败、复制失败，或者超过一天有改动却没有备份：页面顶部红色提示，照常开票。

## 2. 启动和退出检查

唯一写法：逐张检查用 `store.VerifySeriesIntegrity`，与上次相比用 `store.CheckDatabase`，编排在 `service/database_guard.go`。

- 核对记录：`fiscal-secure/<库名>.check`，加密。内容是每个系列的最后号码、签名、内容摘要、作废数，以及以往的检查记录。
- 换过库文件的判断：库里和核对记录里各有一个标记，启动、备份、退出时一起换新。标记对不上，就是换过文件。
- 启动时：检查每张票的号码、签名链、签名和内容摘要。有新票时每分钟更新一次核对记录；断电最多漏记一分钟，不会误报。
- 退出时：只核对新增的票，再备份。

| 发现 | 记录 `integrity_events.kind` | 能否继续开票 |
|------|------------------------------|--------------|
| 恢复备份，或换回旧库 | `restore`（次数 +1） | 开过票的系列停止（`SUSPENDED`），必须停用换新 |
| 少了已开的票 | `missing` | 该系列停止 |
| 号码或签名对不上 | `broken` | 该系列停止（`FAILED`） |
| 号码和签名都对，内容被改 | `changed` | 可以，红色提示 |
| 换机备份在新主机启动 | `moved`（次数 +1） | 可以，原系列继续 |
| 管理员点「知道了」 | `seen` | — |

- `integrity_events` 不能改、不能删；恢复旧备份后，会从核对记录里补回来。
- 第一次升级到有检查的版本：旧问题会记录、会提示，但不停止开票。
- `SUSPENDED` 不能恢复成在用，只能走 `CloseSeries` 停用。最后号码不得小于 `series.issued_last_number`。
- 恢复后还会补回：备份之后注册的系列（停止状态）和备份之后做过的停用。

## 3. 恢复

「设置 → 备份与换机」选一份，填原因和 PIN（`service.RestoreBackup`，唯一入口）：

1. 检查备份：文件完好、同一家店、同一个税务局环境、不是更新版本的程序做的。
2. 程序重启税务部分，把当前库留成 `before-restore`，再换上备份。中途断电，下次启动接着做完。换不了时继续用原来的库。
3. 记录恢复次数，停止开过票的系列。
4. 管理员停用这些系列（最后号码已填好），注册新的，再用「补录」录入丢失的票。

手工替换 `fiscal.db` 的，启动时按恢复处理。

## 4. 换机

1. 旧主机：「停用主机的开票授权」。先吊销签名密钥，再做最后一份备份，所以这份备份一定包含全部票据。
2. 新主机：关闭程序，用这份备份替换税务库（有 `-wal`、`-shm` 就删掉），打开程序，点「申请开票授权」。原系列继续。

旧主机坏了、做不了第 1 步时，用普通备份按第 3 节恢复。

## 5. API（仅管理员）

| Method | Path | 说明 |
|--------|------|------|
| GET | `/local/v1/setup/backups` | 备份列表、第二个位置、检查记录、恢复次数 |
| POST | `/local/v1/setup/backup` | 手动备份 |
| PUT | `/local/v1/setup/backup-folder` | 第二个位置，空 = 取消 |
| POST | `/local/v1/setup/restore` | 恢复并重启：`name`、`reason`、`pin` |
| POST | `/local/v1/setup/integrity/verify` | 立即检查；`heal_on_pass` 只恢复 `FAILED` |
| POST | `/local/v1/setup/integrity/seen` | 确认看到 |
| POST | `/local/v1/setup/prepare-swap` | 换机 |

提示内容在 `GET /local/v1/setup/status` 的 `database`。

## 6. 已知范围

- 把税务库和核对记录一起换回旧的，查不出来。
- 换机备份如果拿到第三台电脑上又用一次，查不出来。
- 内容被改时，记录写明系列，不写明哪一张。

## 7. 变更记录

| 日期 | 说明 |
|------|------|
| 2026-08-31 | 首版 |
| 2026-12-28 | 重写，见 [`测试报告`](test-scenarios/2026-12-28-backup-restore-check.md) |
