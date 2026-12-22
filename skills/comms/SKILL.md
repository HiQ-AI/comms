---
name: comms
description: Wait for new DingTalk (钉钉) messages through the shared local comms daemon instead of polling dws. Use whenever a session must watch a 钉钉群, @我 messages or messages from a person and react when they arrive — "盯群消息", "有人回复就叫我", "等某人回消息", "监听执行群". Not for reading history (use dingtalk-chat) or sending messages.
compatibility: macOS, Linux or Windows 10/11; installed comms CLI with its login task; dws logged in.
---

# Comms

One resident daemon runs a single shared `dws event consume` stream covering the event keys required by all active subscriptions, fans matching messages out locally to per-subscription JSONL files, and keeps `dws` process count constant regardless of subscription count. It starts at user login via a macOS LaunchAgent, a Linux systemd user service or a Windows scheduled task. Sessions never talk to DingTalk while waiting: `comms wait` only reads those files, so any number of sessions can wait on the same subscription.

## Rules

- Do **not** poll dws yourself (`dws chat +chat-messages` loops, scripts with `sleep`), and never run `dws event +listen-im` or `dws event consume` for IM events comms already watches: it shares the server subscription, and when it exits it cancels that subscription for comms too. Do not `sleep` inside a turn waiting for messages.
- Do **not** start a second manual `comms daemon` when the login service (`launchd`, `systemd`, or Scheduled Task) is already running. Check `comms version` and `comms status` first; install or refresh this skill with `comms skill install [directory]`.
- Run `comms wait` as a **background** command: in **Antigravity**, call `run_command` with **`IsDaemon: true`, `WaitMsBeforeAsync: 500`** (using `IsDaemon: false` queues user messages behind the watcher; `IsDaemon: true` keeps input unblocked and still auto-wakes the session on exit); in **Claude Code**, use Bash `run_in_background: true`.
- After **every** exit — match, timeout or error — handle it and **immediately re-launch `wait` with the new sequence** (`NEXT_AFTER`) before ending the turn. Forgetting to re-arm means missed messages.
- Keep your own `NEXT_AFTER` number (put it in your task checkpoint/handoff). Other sessions keep theirs; they do not interfere.
- Use `--exclude-sender <你自己的姓名>` so messages you sent (including via dws) do not wake you. Messages sent by the dws user show up as that person's name.

## Setup (once per target)

```bash
comms status                       # daemon running? subscriptions connected?
comms list                         # existing subscriptions and their latest seq
comms subscribe --group <群ID或完整群名> [--name <短名>]
comms subscribe --at-me
comms subscribe --sender <姓名> [--name <短名>]
```

Reuse an existing subscription if `list` already has the target. Names must resolve uniquely; on zero or multiple candidates, `subscribe` errors — ask the user or pass the group ID. `unsubscribe <name>` only when the user wants the target dropped for everyone (it affects all sessions).

## Waiting loop

First arm (no saved number yet): `--after latest`.

```bash
comms wait --sub <name> --after latest --exclude-sender <本人姓名>
```

Every later arm uses the number printed last time:

```bash
comms wait --sub <name> --after 42 --exclude-sender <本人姓名> [--mention-only] [--timeout 3600]
```

Output on a match (exit 0), one block per new matching message, then the next number:

```
#43 2026-11-16 18:06:26 <发送人> (messageId=msg... conversation=cid...)
<正文>

NEXT_AFTER=43
```

- Exit 124: `--timeout` elapsed; prints `TIMEOUT NEXT_AFTER=<n>`. Re-arm with that n.
- Exit 2: usage error (unknown subscription, bad `--after`). Fix and re-arm.
- `--mention-only`: only messages that @ you or @所有人 (at-me subscriptions always match; group messages are matched by `@<你的姓名>` in the text).
- To reply, use the printed `conversation` / messageId with `dws chat +messages-send` / `+messages-reply` (dingtalk-chat skill), after the user-approved reply flow.

## When something looks wrong

`comms status -v` shows daemon pid, per-subscription state, last event time and last error. If the daemon is down, `wait` warns on stderr; report it to the user. The daemon backfills messages on reconnect and deduplicates by messageId, so a waiting session does not need to re-read history.

For a manual restart on macOS, use `launchctl kickstart -k gui/$(id -u)/local.comms`. On Windows, use PowerShell:

```powershell
$task = "comms-$([Security.Principal.WindowsIdentity]::GetCurrent().User.Value)"
Stop-ScheduledTask -TaskName $task
Start-ScheduledTask -TaskName $task
```
