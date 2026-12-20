# Comms

本机常驻的钉钉消息监听服务，供多个 Claude Code 会话共用。

- 一个常驻进程（macOS LaunchAgent、Linux systemd 用户服务或 Windows 计划任务）按订阅各开一条 `dws event +listen-im` 长连接，把消息追加到本机文件；
- 会话用 `comms wait` 阻塞等待，只读本地文件，不调用钉钉 API。多个会话等同一订阅互不影响；
- 断线或常驻进程重启后，按最后一条事件时间补读历史，回看最多三天。每个订阅按 messageId 去重。

只使用 dws 现有登录与 profile，不读取、不保存 token；不开网络端口；消息正文只存在本机状态目录。

Comms 是独立的 CLI 和守护进程，依赖 Python 3.8+ 和已登录的 [dws](https://github.com/DingTalk-Real-AI/dingtalk-workspace-cli)。Unix 请将 `~/.local/bin` 加入 PATH；设置 `XDG_STATE_HOME` 后，状态目录为 `$XDG_STATE_HOME/comms`，请确保服务和终端使用同一设置。

从 `dingwatch` 迁移时，先用旧版卸载脚本（不加清理参数）或停用旧服务，避免双开。安装 Comms 后重新订阅。

## macOS 安装、升级与卸载

前置：macOS、python3 ≥ 3.8、已登录的 `dws`。

```bash
git clone https://github.com/HiQ-AI/comms
cd comms
./install.sh
```

安装内容：

| 内容 | 位置 |
|---|---|
| CLI | `~/.local/bin/comms` |
| Claude Code 技能 | `~/.claude/skills/comms/SKILL.md` |
| LaunchAgent | `~/Library/LaunchAgents/local.comms.plist` |
| 状态目录（0700） | `~/.local/state/comms/` |

### 升级

```bash
git pull && ./install.sh
```

`~/.local/bin/comms` 只由 `install.sh` 从仓库复制，不要手改已安装的副本。重装会重启常驻进程，订阅和本地事件（含序号）保留。重启期间正在挂着的 `wait` 不受影响；重启后常驻进程会补齐停机期间的消息。

### 卸载

```bash
./uninstall.sh            # 保留订阅和本地事件
./uninstall.sh --purge    # 连同状态目录一起删除
```

## Linux systemd 用户服务

前置：Python 3.8+，以及已用服务账号登录的 `dws`。CLI 和服务由同一 Unix 用户运行，使用该用户的 DWS profile 和 `~/.local/state/comms/`。不要为同一账号和目标同时启动其他监听进程。

```bash
install -Dm755 bin/comms ~/.local/bin/comms
install -Dm644 systemd/comms.service ~/.config/systemd/user/comms.service
systemctl --user daemon-reload
systemctl --user enable --now comms.service
```

无人登录时也要运行的主机，由管理员为该服务账号启用 `loginctl enable-linger <用户>`。升级时重装上述两个文件、重新载入单元，再运行 `systemctl --user restart comms.service`。停用用 `systemctl --user disable --now comms.service`，保留订阅和事件。日志用 `journalctl --user -u comms.service` 查看。

## Windows 安装、升级与卸载

前置：Windows 10/11、PowerShell 5.1 或更新版本、Python 3.8+（`python.exe` 在 PATH 上并带有 `pythonw.exe`），以及已用当前 Windows 用户安装并登录的 [`dws`](https://github.com/DingTalk-Real-AI/dingtalk-workspace-cli)。安装前在同一个 PowerShell 窗口确认 `python --version` 和 `dws --version` 都能运行。

```powershell
git clone https://github.com/HiQ-AI/comms
cd comms
.\install.ps1
```

如果 PowerShell 的默认执行策略阻止脚本，可在当前终端运行 `powershell.exe -NoProfile -ExecutionPolicy RemoteSigned -File .\install.ps1`，只为这一次启动设置执行策略。

安装后重开终端或 Claude Code，再运行 `comms status`。安装程序会把 `%LOCALAPPDATA%\comms\bin` 加入当前用户 PATH，技能装在 `%USERPROFILE%\.claude\skills\comms\SKILL.md`。计划任务 `comms-<用户 SID>` 以当前用户身份在登录时启动，并每分钟检查一次：常驻进程仍在运行时不启动第二个，进程退出后由下一次触发恢复。任务只在当前用户登录期间运行，状态和日志放在仅当前用户有访问权限的 `%LOCALAPPDATA%\comms`。

升级会重新启动常驻进程，保留已有订阅和事件序号：

```powershell
git pull
.\install.ps1
```

卸载时默认保留订阅和事件，使用 `-Purge` 才删除状态目录：

```powershell
.\uninstall.ps1
.\uninstall.ps1 -Purge
```

Windows CLI 使用 UTF-8。用 Windows PowerShell 5.1 捕获输出时，先运行 `[Console]::OutputEncoding = [Text.Encoding]::UTF8`，以便正确读取中文。

## 订阅

```bash
comms subscribe --group <群openConversationId或完整群名> [--name exec]
comms subscribe --at-me
comms subscribe --sender <姓名> [--name <短名>]
comms subscribe --all-group
comms subscribe --all-direct
comms list
comms unsubscribe <name> [--purge]
```

群名、姓名必须唯一解析：零命中或多个同名候选都会报错，此时改用群 ID 或更完整的名字。同一目标重复订阅会提示已存在的订阅名。订阅变更会在约 2 秒内被常驻进程接管。

`--all-group` 和 `--all-direct` 需要 DWS 支持对应的 `--kind` 和跨会话历史分页（已核对 v1.0.68）。两者用 `dws chat message list-all --page-all --no-reactions` 补读群聊和私聊，按 DWS 的上海时区固定查询窗口，达到单次页数上限后沿返回游标继续读取。查询失败或无法确认完整时保留断点。订阅重叠时，同一消息可能出现在不同订阅中，序号不共用。

## 等待（会话端）

```bash
comms wait --sub exec --after latest --exclude-sender <本人姓名>          # 第一次
comms wait --sub exec --after 42 --exclude-sender <本人姓名> --timeout 3600  # 之后用上次的 NEXT_AFTER
```

| 参数 | 说明 |
|---|---|
| `--after` | 只看序号大于它的事件；首次可用 `latest` |
| `--exclude-sender` | 忽略某发送人（姓名或 openDingTalkId，可重复）；用来排除自己发的消息 |
| `--mention-only` | 只要 @我 / @所有人 的消息 |
| `--timeout` | 秒，超时退出码 124 |
| `--json` | 改用机器可读输出 |

默认命中时退出码 0，输出每条命中消息（序号、时间、发送人、messageId、会话 ID、正文），最后一行 `NEXT_AFTER=<n>`。超时输出 `TIMEOUT NEXT_AFTER=<n>`。

`--json` 在 stdout 输出一个 JSON 对象，含 `events`（下述文件格式的事件数组）和整数 `next_after`。命中退出码为 0；超时退出码为 124，且 `events` 为空。`next_after` 包括被过滤的已扫描事件：宿主应在处理完返回的事件后再持久化它，续读时继续传给 `--after`。

Claude Code 中的用法：用后台命令（Bash `run_in_background`）跑 `wait`，它退出时会唤醒会话；处理完马上带新的 `NEXT_AFTER` 重挂。技能 `comms` 写了完整约定，会话里提到"盯群消息""有人回复就叫我"等会自动加载。

## 状态

```bash
comms status -v
```

显示常驻进程 pid、每个订阅的状态（connecting / ready / disconnected）、dws 传输状态、最新序号、最后事件时间、最近一次补读和最近错误。全聊订阅的 `backfill_pending_since` 表示补读未完成，包括分页截断；`backfill_gap_before` 表示该时点之前有超出三天窗口、未核实的历史。常驻进程未运行时退出码为 1。日志为状态目录下的 `daemon.log`（不含正文）：macOS 的状态目录是 `~/.local/state/comms`，Windows 是 `%LOCALAPPDATA%\comms`。

macOS 手动重启：

```bash
launchctl kickstart -k gui/$(id -u)/local.comms
```

Windows 手动重启（PowerShell）：

```powershell
$task = "comms-$([Security.Principal.WindowsIdentity]::GetCurrent().User.Value)"
Stop-ScheduledTask -TaskName $task
Start-ScheduledTask -TaskName $task
```

## 文件格式

状态目录下的 `events/<name>.jsonl`，每行一条：

```json
{"message_id": "msg...", "conversation_id": "cid...", "sender": "<姓名>", "sender_id": "<openDingTalkId>",
 "time": "2026-11-16 18:06:26", "content": "...", "source": "live|backfill",
 "received_at": "...", "seq": 43, "mentions_me": false}
```

`seq` 在每个订阅内单调递增，只由常驻进程写入。`mentions_me` 对 @我 订阅恒为真，对群/发送人订阅按正文是否含 `@<本人姓名>` 或 `@所有人` 判断。

## dws 不能并发调用

dws 用一把本机文件锁保护 token。多个 dws 进程同时启动时，后来的进程等锁 10 秒后失败，listener 报 `acquiring token lock ... timeout`，查询命令报 `[LOCK_TIMEOUT]`，退出码都是 5。因此：

- 常驻进程内部对 dws 的调用全部串行：listener 逐个启动，前一个 ready 后才启动下一个；回填排队执行，失败按 10s / 30s / 60s 退避重试。
- 会话侧不要为了"看看有没有新消息"去调 dws，也不要自己再开 `dws event +listen-im`，用 `comms wait`。
- 不要对 comms 已订阅的目标另开 `dws event +listen-im`：dws 让同一目标的监听共用一个服务端订阅，创建它的那个进程退出时会把订阅取消，comms 的监听随之收不到消息。常驻进程每 5 分钟用 `dws event status` 核对一次，发现失效就重建监听并尝试补齐。
- 会话自己的 dws 调用（发消息、查资料）仍可能与常驻进程短暂抢锁；遇到退出码 5 时稍后重试即可。

## macOS 钥匙串

dws 把加密后的 token 存在 `~/.dws/data/`，解密密钥（DEK）放在登录钥匙串里，每次调用 dws 都要先从钥匙串读这把密钥。`~/.dws/token.json` 只记录登录态的版本号，不含 token。

登录钥匙串上锁后，dws 读密钥会卡住，报 `load access token: load from keychain: read DEK from macOS Keychain: context deadline exceeded`，或在 60 秒后超时。前台终端很少遇到这种情况，因为用的时候屏幕总是解锁的；常驻进程在后台持续运行，才会碰上。

钥匙串会不会上锁取决于它的设置，而不是锁屏本身。常见原因是开了"闲置一段时间后锁定"：例如 `timeout=72000s` 表示闲置 20 小时后上锁。上锁后要等用户解锁屏幕才会恢复。查看设置：

```bash
security show-keychain-info ~/Library/Keychains/login.keychain-db
```

输出 `no-timeout` 且没有 `lock-on-sleep` 才适合常驻运行。如果不是，用户自己改，二选一：

- 钥匙串访问：右键"登录"→"更改钥匙串'登录'的设置"，取消"在闲置以下时间后锁定"和"睡眠时锁定"；
- 终端（不带参数，表示既不按时间锁定也不在睡眠时锁定）：

```bash
security set-keychain-settings ~/Library/Keychains/login.keychain-db
```

这只是让登录钥匙串在登录期间保持解锁（也是 macOS 的默认设置）。其他程序读取钥匙串条目时仍需授权，注销或关机后照样会上锁。另一个办法是 `dws auth migrate-keychain --to file-dek`，把密钥改存为文件，不再依赖钥匙串。代价是同一用户下的任何进程都能静默解出 token，所以不推荐。

钥匙串不可读期间，常驻进程的处理：

- 健康检查失败会被记录，`comms status` 显示 `health: FAILING xN` 和原始报错；
- 断开的监听退避重启（5 秒起翻倍，最长 120 秒）。某个监听在 ready 前失败后，启动闸会再占 15 秒，避免下一个监听撞上正在拉起的 bus 或 token 锁；
- 健康检查恢复后，对所有订阅补齐一次，所以消息只会延迟、不会丢失；
- 不需要手动 `launchctl kickstart`，那样会重建全部订阅，反而延长中断。

## 已知限制

- dws 会把本人经 dws 发出的群消息也推送过来，所以会话需要 `--exclude-sender <本人姓名>`。
- 补齐窗口最多回看 3 天；超过 3 天的断线只补最近 3 天。
- 补齐依赖 dws 历史查询，单次约 10–30 秒；期间的实时消息照常写入，按 messageId 去重。
- 登录钥匙串上锁时 dws 读不到 token，监听会断开，直到钥匙串解开。设置方法见上文"macOS 钥匙串"。

## 许可证

[Apache-2.0](LICENSE)
