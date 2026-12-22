# <img src="assets/logo.svg" width="32" height="32" align="absmiddle" alt="Comms" /> Comms

Wake an agent when a DingTalk message arrives instead of polling chat history.

[简体中文](README.zh-CN.md)

[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE) [![CI](https://github.com/HiQ-AI/comms/actions/workflows/ci.yml/badge.svg)](https://github.com/HiQ-AI/comms/actions/workflows/ci.yml)

## When to Use

- **Event-driven agents on DingTalk.** Wake digital employees, ops controllers, or personal assistants as soon as an `@mention`, DM, or project-group message arrives, instead of burning tokens polling `dws` history in a loop.
- **Multiple agents sharing one connection.** Run one resident daemon (`launchd`, `systemd`, or Scheduled Task) backed by a single shared `dws event consume` stream that fans out locally to every subscription, keeping `dws` process count constant no matter how many people, groups, or sessions you watch.
- **No missed messages across restarts or compactions.** Resume precisely with `comms wait --sub NAME --after <seq>` using the previous call's `NEXT_AFTER` cursor.

**When you don't need Comms:** sending a one-off message or manually searching past chat history (use `dws` directly).

## Highlights

- Subscribe to mentions, a group or a sender.
- Share one local background service across agent sessions.
- Resume from a message sequence number and inspect connection status with `comms status -v`.

## Quick Start

Sign in to [dws](https://github.com/DingTalk-Real-AI/dingtalk-workspace-cli) as the user running Comms. The installer downloads a single Go binary from the HiQ CDN (with GitHub Releases as fallback), verifies SHA-256, installs the skill and registers a login service. Both amd64 and arm64 are supported.

**macOS (launchd) / Linux (systemd)** — `~/.local/bin` → `PATH`

```sh
curl -fsSL https://download.hiq.earth/cli/comms/latest/install.sh | sh
```

**Windows (PowerShell)**

```powershell
irm https://download.hiq.earth/cli/comms/latest/install.ps1 | iex
```

Fallback: [GitHub Releases](https://github.com/HiQ-AI/comms/releases/latest). Set `COMMS_RELEASE_BASE_URL` to `https://github.com/HiQ-AI/comms/releases/latest/download` to download packages from GitHub.

```sh
comms version
comms status
comms subscribe --at-me
comms list
```

Run `comms skill install [directory]` to install the embedded `SKILL.md` separately. The default directory is `~/.claude/skills/comms`.

## Use with AI Agents

Load the [Comms skill](skills/comms/SKILL.md). Replace `NAME` with the subscription name from `comms list`. Run `comms wait --sub NAME --after latest` for new messages, then pass the returned `NEXT_AFTER` value to `--after` on the next call.

## HiQ Tool Suite

Standalone tools linked by the [Command Contract v1](https://github.com/HiQ-AI/cortex-cli/blob/main/command-contract-v1.md). Each tool can be installed and used independently.

| Tool | Role | Account |
| --- | --- | --- |
| [Fixer](https://github.com/HiQ-AI/fixer) | Shared task ledger and handoffs for people and AI agents | Self-hosted |
| [Merc](https://github.com/HiQ-AI/merc) | Local multi-worker CLI session pool and message board | Local only |
| **[Comms](https://github.com/HiQ-AI/comms)** | Resident IM watcher daemon and CLI for AI agents | Local only (`dws`) |
| [Cortex CLI](https://github.com/HiQ-AI/cortex-cli) | Manifest-driven installer, upgrader and identity doctor | Local only |
| [Tinker](https://github.com/HiQ-AI/tinker) | LCA dataset editor CLI and stdio MCP client | HiQ Editor account |
| [Environmental Data](https://github.com/HiQ-AI/environmental-data) | Traceable LCA background data and published EPD search CLI | HiQ account (EPDs public) |

Full overview and architecture: [github.com/HiQ-AI](https://github.com/HiQ-AI)

## Security & License

Comms relies on the active `dws` profile. It neither reads nor stores tokens and opens no network ports. It stores message bodies only in the local state directory (`~/.local/state/comms` by default on Unix, `%LOCALAPPDATA%\comms` on Windows), not in daemon logs. [Apache-2.0](LICENSE).

Migrating from `dingwatch`? Stop the old service before installing Comms, then recreate your subscriptions.
