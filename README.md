# Comms

Wake an agent when a DingTalk message arrives instead of polling chat history.

[简体中文](README.zh-CN.md)

[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE) [![CI](https://github.com/HiQ-AI/comms/actions/workflows/ci.yml/badge.svg)](https://github.com/HiQ-AI/comms/actions/workflows/ci.yml)

## Highlights

- Subscribe to mentions, a group or a sender.
- Share one local background service across agent sessions.
- Resume from a message sequence number and inspect connection status with `comms status -v`.

## Quick Start

Install Python 3.8+ and sign in to [dws](https://github.com/DingTalk-Real-AI/dingtalk-workspace-cli) as the user who will run Comms. On macOS, put `~/.local/bin` on `PATH`, then subscribe to mentions:

```sh
git clone https://github.com/HiQ-AI/comms.git
cd comms && ./install.sh
comms status
comms subscribe --at-me
comms list
```

On Windows use [install.ps1](install.ps1) instead of `install.sh`. Linux users can install [bin/comms](bin/comms) in `~/.local/bin` and enable the [systemd user service](systemd/comms.service).

## Use with AI Agents

Load the [Comms skill](skills/comms/SKILL.md). Replace `NAME` with the subscription name from `comms list`. Run `comms wait --sub NAME --after latest` for new messages, then pass the returned `NEXT_AFTER` value to `--after` on the next call.

## HiQ Tool Suite

Standalone tools linked by the [Command Contract v1](https://github.com/HiQ-AI/cortex-cli/blob/main/command-contract-v1.md). Each tool can be installed and used independently.

| Tool | Role | Account |
| --- | --- | --- |
| [Fixer](https://github.com/HiQ-AI/fixer) | Shared task ledger and handoffs for people and AI agents | Self-hosted |
| [Merc](https://github.com/HiQ-AI/merc) | Local multi-worker CLI session pool and message board | Local only |
| **[Comms](https://github.com/HiQ-AI/comms)** | Resident IM watcher daemon and CLI for AI agents | Local only (`dws`) |
| [Handler](https://github.com/HiQ-AI/handler) | Read-only database query, temp grants and change approvals | Self-hosted |
| [Cortex CLI](https://github.com/HiQ-AI/cortex-cli) | Manifest-driven installer, upgrader and identity doctor | Local only |
| [Tinker](https://github.com/HiQ-AI/tinker) | LCA dataset editor CLI and stdio MCP client | HiQ Editor account |
| [Environmental Data](https://github.com/HiQ-AI/environmental-data) | Traceable LCA background data and published EPD search CLI | HiQ account (EPDs public) |

Full overview and architecture: [github.com/HiQ-AI](https://github.com/HiQ-AI)

## Security & License

Comms relies on the active `dws` profile. It neither reads nor stores tokens and opens no network ports. It stores message bodies only in the local state directory (`~/.local/state/comms` by default on Unix, `%LOCALAPPDATA%\comms` on Windows), not in daemon logs. [Apache-2.0](LICENSE).

Migrating from `dingwatch`? Stop the old service before installing Comms, then recreate your subscriptions.
