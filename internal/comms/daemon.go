package comms

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

func (a app) command(ctx context.Context, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, a.dws(), args...)
	c.WaitDelay = 5 * time.Second
	setup(c)
	return c
}
func (a app) query(ctx context.Context, args ...string) (object, error) {
	timeout := 180 * time.Second
	if args[0] == "event" {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	b, e := a.command(ctx, append(args, "-f", "json")...).Output()
	if e != nil {
		return nil, fmt.Errorf("dws %s %s: %w", args[0], args[1], e)
	}
	var o object
	e = json.Unmarshal(b, &o)
	return o, e
}

type daemon struct {
	app
	ctx      context.Context
	gate     sync.Mutex
	workers  map[string]*worker
	self     string
	info     object
	failures int
}

func (a app) daemon() error {
	if e := a.ensure(); e != nil {
		return e
	}
	lock, e := a.lock()
	if e != nil {
		return fmt.Errorf("cannot acquire daemon lock (another daemon may be running): %w", e)
	}
	defer lock.Close()
	if runtime.GOOS == "windows" {
		f, e := os.OpenFile(a.path("daemon.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		defer f.Close()
		log.SetOutput(f)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	d := daemon{app: a, ctx: ctx, workers: map[string]*worker{}, info: object{"started": now(), "pid": os.Getpid()}}
	if e = a.write("daemon.json", d.info); e != nil {
		return e
	}
	d.loadSelf()
	health := time.NewTicker(300 * time.Second)
	defer health.Stop()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	d.sync()
	for {
		select {
		case <-ctx.Done():
			for _, w := range d.workers {
				<-w.done
			}
			return a.write("daemon.json", object{"pid": nil, "stopped": now()})
		case <-tick.C:
			d.sync()
		case <-health.C:
			d.health()
		}
	}
}
func (d *daemon) loadSelf() {
	r, e := d.query(d.ctx, "contact", "user", "get-self")
	rows := r.rows("result")
	if e != nil || len(rows) == 0 || rows[0].child("orgEmployeeModel") == nil {
		log.Print("get-self failed, using cache")
		d.self = d.read("self.json").str("name")
		return
	}
	m := rows[0].child("orgEmployeeModel")
	d.self = m.str("orgUserName")
	if e = d.write("self.json", object{"name": d.self, "open_dingtalk_id": m["openDingTalkId"]}); e != nil {
		log.Print(e)
	}
}
func (d *daemon) sync() {
	c, e := d.config()
	if e != nil {
		log.Print(e)
		return
	}
	for n, w := range d.workers {
		if s, ok := c.Subs[n]; !ok || s != w.spec {
			w.stop()
			<-w.done
			delete(d.workers, n)
		}
	}
	for n, s := range c.Subs {
		if d.workers[n] == nil {
			w, e := d.newWorker(n, s)
			if e != nil {
				log.Print(e)
				continue
			}
			d.workers[n] = w
			go w.run()
		}
	}
}
func (d *daemon) health() {
	d.gate.Lock()
	r, e := d.query(d.ctx, "event", "status")
	d.gate.Unlock()
	if e != nil {
		if d.failures == 0 {
			for _, w := range d.workers {
				w.mark()
			}
		}
		d.failures++
		maps.Copy(d.info, object{"health": "failing", "health_error": e.Error(), "health_error_at": now(), "health_failures": d.failures})
	} else {
		active := map[string]bool{}
		for _, v := range r.rows("subscriptions") {
			if v["status"] == "active" {
				active[v.str("subscribe_id")] = true
			}
		}
		for _, w := range d.workers {
			if d.failures > 0 {
				w.refill()
			}
			w.mu.Lock()
			id := w.st.str("subscribe_id")
			if w.st["state"] == "ready" && id != "" && !active[id] && w.restart != nil {
				w.save(object{"last_error": "subscription no longer active on server; restarting", "last_error_at": now()})
				w.restart()
			}
			w.mu.Unlock()
		}
		d.failures = 0
		maps.Copy(d.info, object{"health": "ok", "health_ok_at": now()})
	}
	if e = d.write("daemon.json", d.info); e != nil {
		log.Print(e)
	}
}

type worker struct {
	*daemon
	spec            spec
	name            string
	ctx             context.Context
	stop            context.CancelFunc
	done            chan struct{}
	fills           sync.WaitGroup
	mu              sync.Mutex
	restart         context.CancelFunc
	st              object
	seen            map[string]bool
	seq, generation int
	last            string
}

func (d *daemon) newWorker(n string, s spec) (*worker, error) {
	w := &worker{daemon: d, name: n, spec: s, done: make(chan struct{}), st: d.read(status(n)), seen: map[string]bool{}}
	delete(w.st, "backfill")
	e := d.scan(n, new(int64), func(v object, i int) { w.seq = i; w.remember(v) })
	if e != nil {
		return nil, e
	}
	w.ctx, w.stop = context.WithCancel(d.ctx)
	return w, nil
}
func (w *worker) remember(v object) {
	if id := v.str("message_id"); id != "" {
		w.seen[id] = true
	}
	w.last = max(w.last, v.str("time"))
}
func (w *worker) save(fields object) {
	maps.Copy(w.st, fields)
	w.st["updated"], w.st["seq"], w.st["last_event_time"] = now(), w.seq, nil
	if w.last != "" {
		w.st["last_event_time"] = w.last
	}
	if e := w.write(status(w.name), w.st); e != nil {
		log.Print(e)
	}
}
func (w *worker) update(fields object) { w.mu.Lock(); defer w.mu.Unlock(); w.save(fields) }
func (w *worker) fail(e error) {
	log.Printf("[%s] %v", w.name, e)
	w.update(object{"last_error": e.Error(), "last_error_at": now()})
}
func (w *worker) add(v object) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.seen[v.str("message_id")] || w.ctx.Err() != nil {
		return false, nil
	}
	text := v.str("content")
	v["mentions_me"] = w.spec.Kind == "at-me" || v["event_type"] == "user_im_message_receive_at" || strings.Contains(text, "@所有人") || w.self != "" && strings.Contains(text, "@"+w.self)
	v["seq"], v["received_at"] = w.seq+1, now()
	f, e := os.OpenFile(w.path(events(w.name)), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if e != nil {
		return false, e
	}
	e = json.NewEncoder(f).Encode(v)
	ce := f.Close()
	if e != nil {
		return false, e
	}
	if ce != nil {
		return false, ce
	}
	w.seq++
	w.remember(v)
	w.save(nil)
	return true, nil
}
func (w *worker) live(line string) {
	var r object
	if json.Unmarshal([]byte(line), &r) != nil || !strings.HasPrefix(r.str("type"), "user_im_message_receive") {
		return
	}
	v := object{"message_id": r["message_id"], "conversation_id": r["conversation_id"], "sender": r["sender"], "sender_id": r["sender_open_dingtalk_id"], "time": r["create_time"], "content": r["content"], "source": "live", "event_type": r["type"]}
	for _, k := range []string{"quoted_message", "forward_messages"} {
		if x, ok := r[k]; ok {
			v[k] = x
		}
	}
	if _, e := w.add(v); e != nil {
		w.fail(e)
	}
}

type lines struct {
	buf    []byte
	handle func(string)
}

func (l *lines) Write(p []byte) (int, error) {
	l.buf = append(l.buf, p...)
	for {
		line, rest, ok := bytes.Cut(l.buf, []byte{'\n'})
		if !ok {
			break
		}
		l.handle(strings.TrimSuffix(string(line), "\r"))
		l.buf = rest
	}
	return len(p), nil
}

var sid = regexp.MustCompile(`subscribe_id=(\S+)`)

func (w *worker) listen() error {
	w.gate.Lock()
	unlock := sync.OnceFunc(w.gate.Unlock)
	defer unlock()
	if e := w.ctx.Err(); e != nil {
		return e
	}
	w.mark()
	args := []string{"event", "+listen-im", "--events", "message", "--kind", w.spec.Kind}
	switch w.spec.Kind {
	case "group":
		args = append(args, "--chat-id", fmt.Sprint(w.spec.ID))
	case "sender":
		args = append(args, "--open-dingtalk-id", fmt.Sprint(w.spec.ID))
	}
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	c := w.command(ctx, args...)
	in, e := c.StdinPipe()
	if e != nil {
		return e
	}
	defer in.Close()
	if runtime.GOOS == "windows" {
		c.Cancel = in.Close
	}
	ready := false
	var reconnects float64
	started := make(chan struct{})
	c.Stdout = &lines{handle: w.live}
	c.Stderr = &lines{handle: func(line string) {
		<-started
		if strings.HasPrefix(line, "[event] ready") {
			var id any
			if m := sid.FindStringSubmatch(line); m != nil {
				id = m[1]
			}
			w.update(object{"state": "ready", "subscribe_id": id, "connected_at": now()})
			ready = true
			unlock()
			w.refill()
		} else if raw, ok := strings.CutPrefix(line, "[event] transport "); ok {
			var t object
			if json.Unmarshal([]byte(raw), &t) != nil {
				return
			}
			state := t.str("state")
			count, _ := t["reconnect_count"].(float64)
			w.mu.Lock()
			if state != "" && state != "connected" && w.st["transport"] == "connected" {
				w.markLocked()
			}
			w.save(object{"transport": state, "reconnect_count": count})
			w.mu.Unlock()
			if state == "connected" && count > reconnects {
				reconnects = count
				w.refill()
			}
		}
	}}
	if e = c.Start(); e != nil {
		return e
	}
	w.mu.Lock()
	w.restart = cancel
	w.save(object{"state": "connecting", "pid": c.Process.Pid, "transport": nil})
	w.mu.Unlock()
	close(started)
	timer := time.AfterFunc(60*time.Second, unlock)
	e = c.Wait()
	timer.Stop()
	if !ready {
		pause(w.ctx, 15*time.Second)
	}
	if e == nil {
		e = errors.New("listener exited with code 0")
	}
	return e
}
func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
func (w *worker) run() {
	defer close(w.done)
	delay := 5 * time.Second
	for w.ctx.Err() == nil {
		start := time.Now()
		e := w.listen()
		if w.ctx.Err() != nil {
			break
		}
		w.fail(fmt.Errorf("listener stopped: %w; restarting", e))
		w.update(object{"state": "disconnected", "pid": nil})
		delay = min(delay*2, 120*time.Second)
		if time.Since(start) > 300*time.Second {
			delay = 5 * time.Second
		}
		pause(w.ctx, delay)
	}
	w.fills.Wait()
	if _, e := os.Stat(w.path(status(w.name))); e == nil {
		w.update(object{"state": "stopped", "pid": nil})
	}
}
