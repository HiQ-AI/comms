package comms

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func sandbox(t *testing.T) *daemon {
	dir := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "XDG_STATE_HOME", "LOCALAPPDATA", "PATH"} {
		t.Setenv(key, dir)
	}
	a := app{filepath.Join(dir, "comms"), io.Discard}
	must(t, os.MkdirAll(a.root, 0700))
	must(t, a.ensure())
	must(t, os.WriteFile(filepath.Join(dir, "dws"), []byte(`#!/bin/sh
printf '%s\n' "$*" >> "$HOME/calls"
case "$1 $2" in
 'contact user') if [ "$3" = get-self ]; then printf '%s\n' '{"result":[{"orgEmployeeModel":{"orgUserName":"Me","openDingTalkId":"self"}}]}'; else printf '%s\n' '{"result":[{"name":"Sam","openDingTalkId":"uid"}]}'; fi;;
 'chat +chat-search') printf '%s\n' '{"chats":[{"title":"Team","openConversationId":"cid1"}]}' ;;
 'chat +chat-messages'|'chat +search-msg') printf '%s\n' '{"messages":[{"messageId":"old","createTime":"2025-01-01 00:00:01","text":"hello"}]}' ;;
 'chat message') printf '%s\n' '{"success":true,"result":{"conversationMessagesList":[{"singleChat":true,"messages":[{"messageId":"dm","createTime":"2025-01-01 00:00:02"}],"openConversationId":"cid2"},{"singleChat":false}],"hasMore":false},"paging":{"hasMore":false,"requestSatisfied":true,"sourceExhausted":true,"truncated":false}}';;
 'event +listen-im') printf '%s\n' '[event] ready subscribe_id=sub1' >&2; printf '%s\n' '{"type":"user_im_message_receive","message_id":"new","sender":"Sam","content":"@Me hi","quoted_message":{"text":"quote"}}'; read -r x;;
 'event status') printf '%s\n' '{"subscriptions":[{"subscribe_id":"sub1","status":"active"}]}' ;;
 *) exit 2;;
esac
`), 0700))
	return &daemon{app: a, ctx: t.Context(), workers: map[string]*worker{}, info: object{"pid": os.Getpid()}}
}
func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func cli(t *testing.T, code int, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if got := Run(args, &out, "v1"); got != code {
		t.Fatalf("%v: exit %d: %s", args, got, out.String())
	}
	return out.String()
}
func contains(t *testing.T, s, sub string) {
	t.Helper()
	if !strings.Contains(s, sub) {
		t.Fatalf("%q missing in %q", sub, s)
	}
}
func TestCLI(t *testing.T) {
	d := sandbox(t)
	contains(t, cli(t, 0, "version"), "v1")
	cli(t, 0, "skill", "install", d.root)
	b, e := os.ReadFile(d.path("SKILL.md"))
	must(t, e)
	contains(t, string(b), "name: comms")
	lock, e := d.lock()
	must(t, e)
	defer lock.Close()
	if f, e := d.lock(); e == nil {
		f.Close()
		t.Fatal("second lock acquired")
	}
	cli(t, 0, "subscribe", "--at-me")
	contains(t, cli(t, 0, "subscribe", "--at-me", "--name", "dup"), "已存在")
	cli(t, 2, "subscribe", "--all-direct", "--all-group")
	cli(t, 2, "subscribe", "--all-group", "--name", "../bad")
	cli(t, 0, "subscribe", "--all-group")
	contains(t, cli(t, 0, "list"), "全部群聊")
	cli(t, 1, "status")
	must(t, d.write("daemon.json", d.info))
	contains(t, cli(t, 0, "status", "-v"), "running pid=")
}
func TestWait(t *testing.T) {
	d := sandbox(t)
	cli(t, 0, "subscribe", "--all-group", "--name", "g")
	must(t, os.WriteFile(d.path(events("g")), []byte(`{"seq":1,"sender":"A","mentions_me":true,"content":"hit"}
{"seq":2,"sender":"B","sender_id":"id","mentions_me":true}
{"seq":3,"sender":"A","mentions_me":false}
{"seq":4}`), 0600))
	s := cli(t, 0, "wait", "--sub", "g", "--after", "0", "--mention-only", "--exclude-sender", "id", "--json", "--timeout", "1")
	contains(t, s, `"next_after":3`)
	contains(t, s, "hit")
	if strings.Count(s, `"seq"`) != 1 {
		t.Fatal(s)
	}
	contains(t, cli(t, 124, "wait", "--sub", "g", "--after", "0", "--exclude-sender", "A", "--exclude-sender", "B", "--timeout", "-1"), "TIMEOUT NEXT_AFTER=3")
	cli(t, 2, "wait", "--sub", "g", "--after", "4")
	cli(t, 0, "unsubscribe", "g", "--purge")
	if _, e := os.Stat(d.path(events("g"))); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
func TestListener(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stub")
	}
	d := sandbox(t)
	d.loadSelf()
	cli(t, 0, "subscribe", "--group", "Team")
	d.sync()
	w := d.workers["Team"]
	defer w.stop()
	deadline := time.Now().Add(5 * time.Second)
	for {
		st := d.read(status("Team"))
		if st["last_backfill"] != nil && st["seq"] == float64(2) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(st)
		}
		time.Sleep(10 * time.Millisecond)
	}
	d.health()
	contains(t, cli(t, 0, "wait", "--sub", "Team", "--after", "0", "--mention-only", "--json", "--timeout", "1"), "quote")
	cli(t, 0, "unsubscribe", "Team")
	d.sync()
	if d.read(status("Team"))["state"] != "stopped" {
		t.Fatal("listener still running")
	}
	w, e := d.newWorker("Team", w.spec)
	must(t, e)
	defer w.stop()
	w.backfill()
	if w.seq != 2 {
		t.Fatal(w.seq)
	}
}
func TestHistory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stub")
	}
	d := sandbox(t)
	cli(t, 0, "subscribe", "--sender", "Sam")
	c, e := d.config()
	must(t, e)
	s := c.Subs["from-Sam"]
	w, e := d.newWorker("from-Sam", s)
	must(t, e)
	defer w.stop()
	w.backfill()
	b, e := os.ReadFile(filepath.Join(os.Getenv("HOME"), "calls"))
	must(t, e)
	created, e := time.ParseInLocation(layout, s.Created, time.Local)
	must(t, e)
	contains(t, string(b), "+search-msg --senders uid --start "+created.Add(-120*time.Second).Format("2006-01-02T15:04:05-07:00"))
	w, e = d.newWorker("dm", spec{Kind: "all-direct", Created: "2020-01-01 00:00:00"})
	must(t, e)
	defer w.stop()
	w.mark()
	w.backfill()
	if !w.seen["dm"] || w.st["backfill_since"] != nil || w.st["backfill_gap_before"] == nil {
		t.Fatal(w.st)
	}
}
func TestBinary(t *testing.T) {
	bin := os.Getenv("COMMS_TEST_BINARY")
	if bin == "" {
		t.Skip("set COMMS_TEST_BINARY for compiled smoke test")
	}
	sandbox(t)
	for _, tc := range []struct {
		args string
		code int
	}{{"--help", 0}, {"version", 0}, {"subscribe --at-me", 0}, {"list", 0}, {"status", 1}, {"wait --sub at-me --after latest --timeout 1", 124}} {
		cmd := exec.CommandContext(context.Background(), bin, strings.Fields(tc.args)...)
		b, e := cmd.CombinedOutput()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code {
			t.Fatalf("%v %s", e, b)
		}
		t.Log(fmt.Sprintf("%s=%d %s", tc.args, tc.code, b))
	}
}
