package comms

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/HiQ-AI/comms/skills"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

const usage = `comms daemon | list | status [-v] | version | skill install [directory]
comms subscribe (--group GROUP | --sender NAME | --at-me | --all-group | --all-direct) [--name NAME]
comms unsubscribe NAME [--purge]
comms wait --sub NAME --after N|latest [--timeout SECONDS] [--json] [--exclude-sender NAME] [--mention-only]`

func Run(args []string, out io.Writer, version string) int {
	code, err := execute(args, out, version)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintln(os.Stderr, "comms:", err)
		return 2
	}
	return code
}
func execute(args []string, out io.Writer, version string) (int, error) {
	if len(args) == 0 {
		return 2, errors.New(usage)
	}
	cmd, args := args[0], args[1:]
	if cmd == "--help" || cmd == "-h" || slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		fmt.Fprintln(out, usage)
		return 0, nil
	}
	if cmd == "version" && len(args) == 0 {
		fmt.Fprintln(out, "comms", version)
		return 0, nil
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return 2, e
	}
	if cmd == "skill" && len(args) > 0 && args[0] == "install" && len(args) <= 2 {
		dir := filepath.Join(home, ".claude/skills/comms")
		if len(args) == 2 {
			dir = args[1]
		}
		if e = os.MkdirAll(dir, 0755); e != nil {
			return 2, e
		}
		data, e := skills.Files.ReadFile("comms/SKILL.md")
		if e != nil {
			return 2, e
		}
		return 0, os.WriteFile(filepath.Join(dir, "SKILL.md"), data, 0644)
	}
	root := os.Getenv("XDG_STATE_HOME")
	if root == "" {
		root = filepath.Join(home, ".local/state")
	}
	if runtime.GOOS == "windows" {
		root = os.Getenv("LOCALAPPDATA")
		if root == "" {
			return 2, errors.New("LOCALAPPDATA required")
		}
	}
	a := app{filepath.Join(root, "comms"), out}
	f := flag.NewFlagSet(cmd, flag.ContinueOnError)
	if cmd == "daemon" && len(args) == 0 {
		return 0, a.daemon()
	}
	if cmd == "subscribe" {
		return 0, a.subscribe(f, args)
	}
	c, e := a.config()
	if e != nil {
		return 2, e
	}
	switch cmd {
	case "unsubscribe":
		purge := f.Bool("purge", false, "")
		if len(args) == 2 && args[1] == "--purge" {
			args = []string{args[1], args[0]}
		}
		if e = f.Parse(args); e != nil {
			return 2, e
		}
		n := f.Arg(0)
		if _, ok := c.Subs[n]; !ok || f.NArg() != 1 {
			return 2, fmt.Errorf("没有订阅 %q", n)
		}
		delete(c.Subs, n)
		if e = a.write("subscriptions.json", c); e != nil {
			return 2, e
		}
		note := "本地事件保留"
		if *purge {
			for _, p := range []string{events(n), status(n)} {
				if e = os.Remove(a.path(p)); e != nil && !os.IsNotExist(e) {
					return 2, e
				}
			}
			note = "已删除本地事件"
		}
		fmt.Fprintf(out, "已取消订阅：%s（%s）\n", n, note)
		return 0, nil
	case "wait":
		return a.wait(c, f, args)
	case "list", "status":
		var verbose bool
		if cmd == "status" {
			f.BoolVar(&verbose, "v", false, "")
			f.BoolVar(&verbose, "verbose", false, "")
		}
		if e = f.Parse(args); e != nil {
			return 2, e
		}
		if f.NArg() == 0 {
			return a.show(c, cmd == "list", verbose)
		}
	}
	return 2, errors.New(usage)
}
func (a app) subscribe(f *flag.FlagSet, args []string) error {
	name := f.String("name", "", "")
	group := f.String("group", "", "")
	sender := f.String("sender", "", "")
	kinds := map[string]string{"all-group": "全部群聊", "all-direct": "全部私聊", "at-me": "@我"}
	for k := range kinds {
		f.Bool(k, false, "")
	}
	if e := f.Parse(args); e != nil {
		return e
	}
	var s spec
	count := 0
	f.Visit(func(v *flag.Flag) {
		if v.Name != "name" {
			s.Kind = v.Name
			count++
		}
	})
	if count != 1 || f.NArg() != 0 {
		return errors.New(usage)
	}
	if e := a.ensure(); e != nil {
		return e
	}
	label := s.Kind
	s.Target = kinds[s.Kind]
	if s.Target == "" {
		value := *group + *sender
		if value == "" {
			return errors.New(usage)
		}
		id, target, e := a.resolve(s.Kind, value)
		if e != nil {
			return e
		}
		s.ID, s.Target = id, target
		label = target
		if s.Kind == "sender" {
			label = "from-" + label
		}
	}
	if *name != "" {
		label = *name
	}
	if !valid(label) {
		return errors.New("订阅名不可用，请用 --name 指定")
	}
	c, e := a.config()
	if e != nil {
		return e
	}
	for n, v := range c.Subs {
		if v.Kind == s.Kind && v.ID == s.ID {
			fmt.Fprintf(a.out, "已存在：%s（%s %s）\n", n, v.Kind, v.Target)
			return nil
		}
	}
	for n := range c.Subs {
		if n == label || runtime.GOOS == "windows" && strings.EqualFold(n, label) {
			return errors.New("订阅名已被占用，请用 --name 换一个")
		}
	}
	s.Created = time.Now().In(s.zone()).Format(layout)
	c.Subs[label] = s
	if e = a.write("subscriptions.json", c); e != nil {
		return e
	}
	seq, e := a.last(label)
	if e != nil {
		return e
	}
	fmt.Fprintf(a.out, "已订阅：%s（%s %s）\n当前序号：%d；首次等待用 --after latest，之后用 wait 打印的新序号\n", label, s.Kind, s.Target, seq)
	return nil
}
func (a app) resolve(kind, value string) (string, string, error) {
	ctx := context.Background()
	args := []string{"contact", "user", "search", "--query", value}
	key, id, title := "result", "openDingTalkId", "name"
	fields := []string{"name", "nick", "flowerName"}
	if kind == "group" {
		if strings.HasPrefix(value, "cid") {
			r, e := a.query(ctx, "chat", "+conversation-info", "--group", value)
			ci := r.child("result").child("conversationInfo")
			if e == nil && ci.str("openConversationId") == value {
				return value, first(ci.str("title"), value), nil
			}
		}
		args = []string{"chat", "+chat-search", "--query", value, "--page-all"}
		key, id, title = "chats", "openConversationId", "title"
		fields = []string{"title", "name"}
	}
	r, e := a.query(ctx, args...)
	if e != nil {
		return "", "", e
	}
	var matches, hints []string
	var selected object
	for _, o := range r.rows(key) {
		if len(hints) < 10 {
			hints = append(hints, o.str(title))
		}
		for _, k := range fields {
			if o.str(k) == value {
				selected = o
				detail := o.str("title")
				if kind == "group" {
					detail = o.str(id)
				}
				matches = append(matches, o.str(title)+"("+detail+")")
				break
			}
		}
	}
	if len(matches) == 1 && selected.str(id) != "" {
		return selected.str(id), first(selected.str(title), value), nil
	}
	if len(matches) == 0 {
		return "", "", fmt.Errorf("%q 零命中（相近：%s）", value, strings.Join(hints, ", "))
	}
	return "", "", fmt.Errorf("%q 有 %d 个候选：%s", value, len(matches), strings.Join(matches[:min(10, len(matches))], ", "))
}
func first(values ...string) string {
	for _, s := range values {
		if s != "" {
			return s
		}
	}
	return ""
}
func (a app) show(c config, list, verbose bool) (int, error) {
	print := func(format string, args ...any) { fmt.Fprintf(a.out, format+"\n", args...) }
	down := false
	if !list {
		d := a.read("daemon.json")
		down = !a.running(d)
		if down {
			msg := "daemon: NOT running"
			if d.str("stopped") != "" {
				msg += " (stopped " + d.str("stopped") + ")"
			}
			print("%s", msg)
		} else {
			print("daemon: running pid=%v since %v", d["pid"], d["started"])
			if rawKeys, ok := d["stream_keys"].([]any); ok && len(rawKeys) > 0 {
				keys := make([]string, 0, len(rawKeys))
				for _, k := range rawKeys {
					keys = append(keys, fmt.Sprint(k))
				}
				print("stream: state=%s pid=%v keys=%s", first(d.str("stream_state"), "-"), d["stream_pid"], strings.Join(keys, ","))
			}
			if d["health"] == "failing" {
				print("health: FAILING x%v since check at %v: %v", d["health_failures"], d["health_error_at"], d["health_error"])
			} else if verbose && d["health_ok_at"] != nil {
				print("health: ok at %v", d["health_ok_at"])
			}
		}
		if len(c.Subs) == 0 {
			print("subscriptions: none")
		}
	} else if len(c.Subs) == 0 {
		print("没有订阅")
	}
	for _, n := range slices.Sorted(maps.Keys(c.Subs)) {
		s := c.Subs[n]
		st := a.read(status(n))
		state := first(st.str("state"), "-")
		seq, e := a.last(n)
		if e != nil {
			return 2, e
		}
		if list {
			print("%s\t%s\t%s\tseq=%d\tstate=%s", n, s.Kind, s.Target, seq, state)
			continue
		}
		if down {
			state = "daemon down"
		}
		print("- %s [%s %s] state=%s transport=%s seq=%d last_event=%s", n, s.Kind, s.Target, state, first(st.str("transport"), "-"), seq, first(st.str("last_event_time"), "-"))
		if msg := st.str("last_error"); msg != "" {
			stale := st.str("last_error_at") < st.str("connected_at")
			if !stale || verbose {
				prefix := ""
				if stale {
					prefix = " (before current connection)"
				}
				print("    last_error%s %v: %s", prefix, st["last_error_at"], strings.Join(strings.Fields(msg), " "))
			}
		}
		if s.all() {
			if v := st.str("backfill_since"); v != "" {
				print("    backfill_pending_since=%s", v)
			}
			if v := st.str("backfill_gap_before"); v != "" {
				print("    backfill_gap_before=%s（超过补读窗口）", v)
			}
		}
		if verbose {
			print("    subscribe_id=%v pid=%v connected_at=%v last_backfill=%v", st["subscribe_id"], st["pid"], st["connected_at"], st["last_backfill"])
		}
	}
	if down {
		return 1, nil
	}
	return 0, nil
}
func (a app) wait(c config, f *flag.FlagSet, args []string) (int, error) {
	n := f.String("sub", "", "")
	after := f.String("after", "", "")
	timeout := f.Int("timeout", 0, "")
	asJSON := f.Bool("json", false, "")
	mention := f.Bool("mention-only", false, "")
	exclude := map[string]bool{}
	f.Func("exclude-sender", "", func(s string) error { exclude[s] = true; return nil })
	if e := f.Parse(args); e != nil {
		return 2, e
	}
	if _, ok := c.Subs[*n]; !ok || f.NArg() != 0 {
		return 2, fmt.Errorf("没有订阅 %q（comms list 查看）", *n)
	}
	cur, e := a.last(*n)
	if e != nil {
		return 2, e
	}
	cursor := cur
	if *after != "latest" {
		cursor, e = strconv.Atoi(*after)
		if e != nil || cursor > cur {
			return 2, fmt.Errorf("--after 需要不大于 %d 的整数序号或 latest", cur)
		}
	}
	deadline := time.Now().Add(time.Duration(*timeout) * time.Second)
	var offset int64
	warned := false
	hits := []object{}
	for {
		e = a.scan(*n, &offset, func(ev object, i int) {
			if i <= cursor {
				return
			}
			cursor = i
			if *mention && ev["mentions_me"] != true || exclude[ev.str("sender")] || exclude[ev.str("sender_id")] {
				return
			}
			hits = append(hits, ev)
		})
		if e != nil {
			return 2, e
		}
		if len(hits) > 0 {
			break
		}
		if !warned && !a.running(a.read("daemon.json")) {
			fmt.Fprintln(os.Stderr, "comms: 警告：常驻进程未运行，等待期间不会有新事件（comms status）")
			warned = true
		}
		if *timeout != 0 && time.Now().After(deadline) {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	code := 0
	if len(hits) == 0 {
		code = 124
	}
	if *asJSON {
		return code, json.NewEncoder(a.out).Encode(object{"events": hits, "next_after": cursor})
	}
	for _, ev := range hits {
		tag := ""
		if ev["mentions_me"] == true {
			tag = " [@我]"
		}
		fmt.Fprintf(a.out, "#%v %v %v%s (messageId=%v conversation=%v)\n%s\n\n", ev["seq"], ev["time"], ev["sender"], tag, ev["message_id"], ev["conversation_id"], strings.ReplaceAll(ev.str("content"), "\r", ""))
	}
	if code == 124 {
		fmt.Fprint(a.out, "TIMEOUT ")
	}
	fmt.Fprintf(a.out, "NEXT_AFTER=%d\n", cursor)
	return code, nil
}
