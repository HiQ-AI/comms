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
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	keyAllDirect = "user_im_message_receive_o2o_all"
	keyAllGroup  = "user_im_message_receive_group_all"
	keyAtMe      = "user_im_message_receive_at"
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
	infoMu   sync.Mutex
	wmu      sync.RWMutex
	workers  map[string]*worker
	stream   *stream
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
			d.stopStream()
			for _, w := range d.snapshotWorkers() {
				w.stopAndWait()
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
func keysFor(s spec) []string {
	switch s.Kind {
	case "all-direct":
		return []string{keyAllDirect}
	case "all-group", "group":
		return []string{keyAllGroup}
	case "at-me":
		return []string{keyAtMe}
	case "sender":
		return []string{keyAllDirect, keyAllGroup}
	default:
		return nil
	}
}
func (d *daemon) requiredKeys() []string {
	set := map[string]bool{}
	d.wmu.RLock()
	for _, w := range d.workers {
		for _, k := range keysFor(w.spec) {
			set[k] = true
		}
	}
	d.wmu.RUnlock()
	keys := slices.Sorted(maps.Keys(set))
	return keys
}
func (d *daemon) snapshotWorkers() []*worker {
	d.wmu.RLock()
	defer d.wmu.RUnlock()
	out := make([]*worker, 0, len(d.workers))
	for _, w := range d.workers {
		out = append(out, w)
	}
	return out
}
func (d *daemon) stopStream() {
	if d.stream == nil {
		return
	}
	s := d.stream
	d.stream = nil
	s.stop()
	<-s.done
}
func (d *daemon) setStreamInfo(fields object) {
	d.infoMu.Lock()
	defer d.infoMu.Unlock()
	maps.Copy(d.info, fields)
	if e := d.write("daemon.json", d.info); e != nil {
		log.Print(e)
	}
}
func (d *daemon) sync() {
	c, e := d.config()
	if e != nil {
		log.Print(e)
		return
	}
	var removed []*worker
	d.wmu.Lock()
	for n, w := range d.workers {
		if s, ok := c.Subs[n]; !ok || s != w.spec {
			delete(d.workers, n)
			removed = append(removed, w)
		}
	}
	d.wmu.Unlock()
	for _, w := range removed {
		w.stopAndWait()
	}

	var added []*worker
	for n, s := range c.Subs {
		d.wmu.RLock()
		exists := d.workers[n] != nil
		d.wmu.RUnlock()
		if !exists {
			w, e := d.newWorker(n, s)
			if e != nil {
				log.Print(e)
				continue
			}
			d.wmu.Lock()
			d.workers[n] = w
			d.wmu.Unlock()
			added = append(added, w)
		}
	}

	need := d.requiredKeys()
	if d.stream != nil && slices.Equal(need, d.stream.keys) {
		if len(added) > 0 {
			st := d.stream.snapshot()
			for _, w := range added {
				w.applyStream(st)
				if st.state == "ready" {
					w.refill()
				}
			}
		}
		return
	}
	d.stopStream()
	if len(need) == 0 {
		d.setStreamInfo(object{"stream_state": "stopped", "stream_pid": nil, "stream_keys": []string{}})
		return
	}
	s := d.newStream(need)
	d.stream = s
	d.setStreamInfo(object{"stream_state": "connecting", "stream_pid": nil, "stream_keys": slices.Clone(need)})
	go s.run()
}
func (d *daemon) health() {
	d.gate.Lock()
	r, e := d.query(d.ctx, "event", "status")
	d.gate.Unlock()
	workers := d.snapshotWorkers()
	if e != nil {
		if d.failures == 0 {
			for _, w := range workers {
				w.mark()
			}
		}
		d.failures++
		d.setStreamInfo(object{"health": "failing", "health_error": e.Error(), "health_error_at": now(), "health_failures": d.failures})
		return
	}
	activeIDs := map[string]bool{}
	activeKeys := map[string]bool{}
	hasKeys := false
	for _, v := range r.rows("subscriptions") {
		if v["status"] == "active" {
			if id := v.str("subscribe_id"); id != "" {
				activeIDs[id] = true
			}
			if k := v.str("event_key"); k != "" {
				hasKeys = true
				activeKeys[k] = true
			}
		}
	}
	if d.failures > 0 {
		for _, w := range workers {
			w.refill()
		}
	}
	if s := d.stream; s != nil {
		s.mu.Lock()
		ready := s.state == "ready"
		restart := s.restart
		singleID := s.singleSubID
		missing := ""
		if ready {
			if hasKeys {
				for _, k := range s.keys {
					if !activeKeys[k] {
						missing = k
						break
					}
				}
			} else if singleID != "" && !activeIDs[singleID] {
				missing = singleID
			}
		}
		s.mu.Unlock()
		if missing != "" && restart != nil {
			msg := fmt.Errorf("subscription %s no longer active on server; restarting", missing)
			for _, w := range workers {
				w.fail(msg)
			}
			restart()
		}
	}
	d.failures = 0
	d.setStreamInfo(object{"health": "ok", "health_ok_at": now()})
}

type streamSnapshot struct {
	state       string
	pid         any
	transport   any
	connectedAt any
	reconnects  float64
	subIDs      map[string]string
	singleSubID string
}

type stream struct {
	*daemon
	keys        []string
	ctx         context.Context
	stop        context.CancelFunc
	done        chan struct{}
	mu          sync.Mutex
	restart     context.CancelFunc
	state       string
	pid         any
	transport   any
	connectedAt any
	reconnects  float64
	subIDs      map[string]string
	singleSubID string
}

func (d *daemon) newStream(keys []string) *stream {
	ctx, cancel := context.WithCancel(d.ctx)
	return &stream{
		daemon: d,
		keys:   slices.Clone(keys),
		ctx:    ctx,
		stop:   cancel,
		done:   make(chan struct{}),
		state:  "connecting",
		subIDs: map[string]string{},
	}
}
func (s *stream) snapshot() streamSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return streamSnapshot{
		state:       s.state,
		pid:         s.pid,
		transport:   s.transport,
		connectedAt: s.connectedAt,
		reconnects:  s.reconnects,
		subIDs:      maps.Clone(s.subIDs),
		singleSubID: s.singleSubID,
	}
}
func (s *stream) live(line string) {
	var r object
	if json.Unmarshal([]byte(line), &r) != nil || !strings.HasPrefix(r.str("type"), "user_im_message_receive") {
		return
	}
	var targets []*worker
	s.wmu.RLock()
	for _, w := range s.workers {
		if w.matches(r) {
			targets = append(targets, w)
		}
	}
	s.wmu.RUnlock()
	for _, w := range targets {
		v := object{
			"message_id":      r["message_id"],
			"conversation_id": r["conversation_id"],
			"sender":          r["sender"],
			"sender_id":       r["sender_open_dingtalk_id"],
			"time":            r["create_time"],
			"content":         r["content"],
			"source":          "live",
			"event_type":      r["type"],
		}
		for _, k := range []string{"quoted_message", "forward_messages"} {
			if x, ok := r[k]; ok {
				v[k] = x
			}
		}
		if _, e := w.add(v); e != nil {
			w.fail(e)
		}
	}
}

var (
	sid = regexp.MustCompile(`subscribe_id=(\S+)`)
	ek  = regexp.MustCompile(`event_key=(\S+)`)
)

func (s *stream) listen() error {
	s.gate.Lock()
	unlock := sync.OnceFunc(s.gate.Unlock)
	defer unlock()
	if e := s.ctx.Err(); e != nil {
		return e
	}
	workers := s.snapshotWorkers()
	for _, w := range workers {
		w.mark()
	}
	args := append([]string{"event", "consume"}, s.keys...)
	args = append(args, "--flatten")
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	c := s.command(ctx, args...)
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
	c.Stdout = &lines{handle: s.live}
	c.Stderr = &lines{handle: func(line string) {
		<-started
		if strings.HasPrefix(line, "[event] subscription ") {
			km := ek.FindStringSubmatch(line)
			sm := sid.FindStringSubmatch(line)
			if km != nil && sm != nil {
				s.mu.Lock()
				s.subIDs[km[1]] = sm[1]
				s.mu.Unlock()
			}
			return
		}
		if strings.HasPrefix(line, "[event] ready") {
			ts := now()
			s.mu.Lock()
			s.state = "ready"
			s.connectedAt = ts
			if m := sid.FindStringSubmatch(line); m != nil {
				s.singleSubID = m[1]
				if len(s.keys) == 1 && s.subIDs[s.keys[0]] == "" {
					s.subIDs[s.keys[0]] = m[1]
				}
			}
			s.mu.Unlock()
			snap := s.snapshot()
			s.setStreamInfo(object{"stream_state": "ready", "stream_pid": snap.pid, "stream_connected_at": ts})
			for _, w := range s.snapshotWorkers() {
				w.applyStream(snap)
				w.refill()
			}
			ready = true
			unlock()
		} else if raw, ok := strings.CutPrefix(line, "[event] transport "); ok {
			var t object
			if json.Unmarshal([]byte(raw), &t) != nil {
				return
			}
			state := t.str("state")
			count, _ := t["reconnect_count"].(float64)
			s.mu.Lock()
			prevTransport, _ := s.transport.(string)
			leaving := state != "" && state != "connected" && prevTransport == "connected"
			s.transport = state
			s.reconnects = count
			s.mu.Unlock()
			for _, w := range s.snapshotWorkers() {
				w.mu.Lock()
				if leaving {
					w.markLocked()
				}
				w.save(object{"transport": state, "reconnect_count": count})
				w.mu.Unlock()
			}
			if state == "connected" && count > reconnects {
				reconnects = count
				for _, w := range s.snapshotWorkers() {
					w.refill()
				}
			}
		}
	}}
	if e = c.Start(); e != nil {
		return e
	}
	s.mu.Lock()
	s.restart = cancel
	s.state = "connecting"
	s.pid = c.Process.Pid
	s.transport = nil
	clear(s.subIDs)
	s.singleSubID = ""
	s.mu.Unlock()
	snap := s.snapshot()
	s.setStreamInfo(object{"stream_state": "connecting", "stream_pid": c.Process.Pid})
	for _, w := range s.snapshotWorkers() {
		w.applyStream(snap)
	}
	close(started)
	timer := time.AfterFunc(60*time.Second, unlock)
	e = c.Wait()
	timer.Stop()
	if !ready {
		pause(s.ctx, 15*time.Second)
	}
	if e == nil {
		e = errors.New("listener exited with code 0")
	}
	return e
}
func (s *stream) run() {
	defer close(s.done)
	delay := 5 * time.Second
	for s.ctx.Err() == nil {
		start := time.Now()
		e := s.listen()
		if s.ctx.Err() != nil {
			break
		}
		err := fmt.Errorf("listener stopped: %w; restarting", e)
		log.Printf("[stream] %v", err)
		s.mu.Lock()
		s.state = "disconnected"
		s.pid = nil
		s.restart = nil
		s.mu.Unlock()
		s.setStreamInfo(object{"stream_state": "disconnected", "stream_pid": nil})
		for _, w := range s.snapshotWorkers() {
			w.fail(err)
			w.update(object{"state": "disconnected", "pid": nil})
		}
		delay = min(delay*2, 120*time.Second)
		if time.Since(start) > 300*time.Second {
			delay = 5 * time.Second
		}
		pause(s.ctx, delay)
	}
}

type worker struct {
	*daemon
	spec            spec
	name            string
	ctx             context.Context
	stop            context.CancelFunc
	fills           sync.WaitGroup
	mu              sync.Mutex
	st              object
	seen            map[string]bool
	seq, generation int
	last            string
}

func (d *daemon) newWorker(n string, s spec) (*worker, error) {
	w := &worker{daemon: d, name: n, spec: s, st: d.read(status(n)), seen: map[string]bool{}}
	delete(w.st, "backfill")
	e := d.scan(n, new(int64), func(v object, i int) { w.seq = i; w.remember(v) })
	if e != nil {
		return nil, e
	}
	w.ctx, w.stop = context.WithCancel(d.ctx)
	return w, nil
}
func (w *worker) stopAndWait() {
	w.stop()
	w.fills.Wait()
	if _, e := os.Stat(w.path(status(w.name))); e == nil {
		w.update(object{"state": "stopped", "pid": nil})
	}
}
func (w *worker) applyStream(st streamSnapshot) {
	fields := object{"state": st.state, "pid": st.pid, "transport": st.transport, "reconnect_count": st.reconnects}
	if st.connectedAt != nil {
		fields["connected_at"] = st.connectedAt
	}
	if st.state == "ready" {
		if id := w.subIDFrom(st); id != nil {
			fields["subscribe_id"] = id
		}
	}
	w.update(fields)
}
func (w *worker) subIDFrom(st streamSnapshot) any {
	keys := keysFor(w.spec)
	if len(keys) == 1 {
		if id := st.subIDs[keys[0]]; id != "" {
			return id
		}
	}
	if len(keys) > 1 {
		var ids []string
		for _, k := range keys {
			if id := st.subIDs[k]; id != "" {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			return strings.Join(ids, ",")
		}
	}
	if st.singleSubID != "" {
		return st.singleSubID
	}
	return nil
}
func (w *worker) matches(r object) bool {
	evType := r.str("type")
	switch w.spec.Kind {
	case "all-direct":
		return evType == keyAllDirect
	case "all-group":
		return evType == keyAllGroup
	case "at-me":
		return evType == keyAtMe
	case "group":
		return evType == keyAllGroup && r.str("conversation_id") == fmt.Sprint(w.spec.ID)
	case "sender":
		return (evType == keyAllDirect || evType == keyAllGroup) && r.str("sender_open_dingtalk_id") == fmt.Sprint(w.spec.ID)
	default:
		return false
	}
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
	v["mentions_me"] = w.spec.Kind == "at-me" || v["event_type"] == keyAtMe || strings.Contains(text, "@所有人") || w.self != "" && strings.Contains(text, "@"+w.self)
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

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
