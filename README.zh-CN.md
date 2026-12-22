# <img src="assets/logo.svg" width="32" height="32" align="absmiddle" alt="Comms" /> Comms

钉钉消息到达时唤醒 Agent，无需反复查询聊天记录。

[English](README.md)

[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE) [![CI](https://github.com/HiQ-AI/comms/actions/workflows/ci.yml/badge.svg)](https://github.com/HiQ-AI/comms/actions/workflows/ci.yml)

## 适用场景

- **让钉钉驱动 Agent（事件唤醒）。** 适用于数字员工、运维值守主控或个人助理：收到 `@我`、指定私信或项目群消息时立刻唤醒，不必反复轮询 `dws` 浪费 token。
- **多个 Agent 共享一条长连接。** 由单个本机常驻守护进程（`launchd`、`systemd` 或计划任务）通过**单个共享 `dws event consume` 进程**统一接收并按订阅本地分发，无论订阅多少人、多少群或开多少会话，`dws` 进程数始终恒定。
- **重启或上下文压缩不漏消息。** 每次用 `comms wait --sub NAME --after <seq>` 挂起，并按返回的 `NEXT_AFTER` 游标续接。

**不需要用 Comms 的情况：** 偶发发一条消息或手动查历史聊天记录（直接用 `dws` 即可）。

## 主要功能

- 订阅 @我、指定群聊或指定发送人的消息。
- 多个 Agent 会话共用一个本地常驻服务。
- 按消息序号接着读取，用 `comms status -v` 查看连接状态。

## 快速开始

用运行 Comms 的系统账号登录 [dws](https://github.com/DingTalk-Real-AI/dingtalk-workspace-cli)。安装脚本从 HiQ CDN（备用为 GitHub Releases）下载对应平台的 Go 单文件程序，校验 SHA-256，安装技能并注册登录服务。支持 amd64 和 arm64。

**macOS (launchd) / Linux (systemd)** — `~/.local/bin` → `PATH`

```sh
curl -fsSL https://download.hiq.earth/cli/comms/latest/install.sh | sh
```

**Windows (PowerShell)**

```powershell
irm https://download.hiq.earth/cli/comms/latest/install.ps1 | iex
```

备用下载：[GitHub Releases](https://github.com/HiQ-AI/comms/releases/latest)。将 `COMMS_RELEASE_BASE_URL` 设为 `https://github.com/HiQ-AI/comms/releases/latest/download` 可从 GitHub 下载安装包。

```sh
comms version
comms status
comms subscribe --at-me
comms list
```

用 `comms skill install [目录]` 单独安装内嵌的 `SKILL.md`，默认目录为 `~/.claude/skills/comms`。

## 与 AI Agent 配合使用

加载 [Comms 技能](skills/comms/SKILL.md)。将 `NAME` 替换为 `comms list` 列出的订阅名。首次运行 `comms wait --sub NAME --after latest` 等待新消息，下一次把返回的 `NEXT_AFTER` 值传给 `--after`。

## HiQ 工具套件

各工具独立安装、独立使用，通过[命令约定 v1](https://github.com/HiQ-AI/cortex-cli/blob/main/command-contract-v1.md) 协同工作。

| 工具 | 定位 | 账号要求 |
| --- | --- | --- |
| [Fixer](https://github.com/HiQ-AI/fixer) | 人与 AI Agent 共用的任务账本与交接流 | 自部署 |
| [Merc](https://github.com/HiQ-AI/merc) | 本机多终端会话池与共享消息板 | 纯本机 |
| **[Comms](https://github.com/HiQ-AI/comms)** | 常驻 IM 消息守望守护进程与 CLI | 纯本机（需 `dws`） |
| [Cortex CLI](https://github.com/HiQ-AI/cortex-cli) | 按清单安装、升级与自检各工具的管家入口 | 纯本机 |
| [Tinker](https://github.com/HiQ-AI/tinker) | LCA 数据集编辑器 CLI 与 stdio MCP 客户端 | 需 HiQ Editor 账号 |
| [Environmental Data](https://github.com/HiQ-AI/environmental-data) | 可溯源 LCA 背景库与已发布 EPD 检索 CLI | 需 HiQ 账号（EPD 公开） |

完整生态与协作架构见 [github.com/HiQ-AI](https://github.com/HiQ-AI)。

## 安全与许可

Comms 复用 `dws` 当前登录配置，不读取、不保存 token，不开放网络端口。消息正文只保存在本机状态目录，默认位置为 Unix 的 `~/.local/state/comms` 或 Windows 的 `%LOCALAPPDATA%\comms`，不写入守护进程日志。采用 [Apache-2.0](LICENSE) 许可。

从 `dingwatch` 迁移时，请先停用旧服务，安装 Comms 后重新订阅。
