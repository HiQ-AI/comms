package comms

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const layout = "2006-01-02 15:04:05"

func now() string { return time.Now().Format(layout) }

type object map[string]any

func (o object) str(k string) string   { v, _ := o[k].(string); return v }
func (o object) child(k string) object { v, _ := o[k].(map[string]any); return v }
func (o object) rows(k string) []object {
	a, _ := o[k].([]any)
	var out []object
	for _, v := range a {
		if m, ok := v.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

type spec struct {
	Kind    string `json:"kind"`
	ID      any    `json:"target_id"`
	Target  string `json:"target"`
	Created string `json:"created"`
}

func (s spec) all() bool { return s.Kind == "all-group" || s.Kind == "all-direct" }
func (s spec) zone() *time.Location {
	if s.all() {
		return time.FixedZone("CST", 8*3600)
	}
	return time.Local
}

type config struct {
	Subs map[string]spec `json:"subscriptions"`
}
type app struct {
	root string
	out  io.Writer
}

func (a app) path(p string) string { return filepath.Join(a.root, p) }
func (a app) ensure() error {
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(a.root); err != nil {
			return errors.New("run install.ps1 first to create the private state directory")
		}
	}
	for _, p := range []string{"", "events", "status"} {
		d := a.path(p)
		if err := os.MkdirAll(d, 0700); err != nil {
			return err
		}
		if runtime.GOOS != "windows" {
			if err := os.Chmod(d, 0700); err != nil {
				return err
			}
		}
	}
	return nil
}
func valid(n string) bool {
	return n != "" && utf8.RuneCountInString(n) <= 64 && !strings.ContainsAny(n, "/\x00") && strings.IndexFunc(n, unicode.IsSpace) < 0 && filepath.IsLocal(n+".json") && (runtime.GOOS != "windows" || (!strings.ContainsAny(n, `<>:"\|?*`) && !strings.HasSuffix(n, ".") && strings.IndexFunc(n, unicode.IsControl) < 0))
}
func (a app) config() (config, error) {
	c := config{map[string]spec{}}
	b, e := os.ReadFile(a.path("subscriptions.json"))
	if os.IsNotExist(e) {
		return c, nil
	}
	if e != nil {
		return c, e
	}
	if e = json.Unmarshal(b, &c); e != nil {
		return c, e
	}
	if c.Subs == nil {
		return c, errors.New("missing subscriptions")
	}
	for n := range c.Subs {
		if !valid(n) {
			return c, errors.New("invalid subscription name")
		}
	}
	return c, nil
}
func (a app) read(p string) object {
	b, _ := os.ReadFile(a.path(p))
	var v object
	if json.Unmarshal(b, &v) != nil || v == nil {
		return object{}
	}
	return v
}
func (a app) write(p string, v any) error {
	path := a.path(p)
	f, e := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	e = json.NewEncoder(f).Encode(v)
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	deadline := time.Now().Add(time.Second)
	for {
		e = os.Rename(f.Name(), path)
		if runtime.GOOS != "windows" || e == nil || time.Now().After(deadline) {
			return e
		}
		time.Sleep(10 * time.Millisecond)
	}
}
func events(n string) string { return "events/" + n + ".jsonl" }
func status(n string) string { return "status/" + n + ".json" }
func (a app) scan(n string, off *int64, visit func(object, int)) error {
	f, e := os.Open(a.path(events(n)))
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	defer f.Close()
	if _, e = f.Seek(*off, 0); e != nil {
		return e
	}
	r := bufio.NewReader(f)
	for {
		line, e := r.ReadBytes('\n')
		if e == io.EOF {
			return nil
		}
		if e != nil {
			return e
		}
		*off += int64(len(line))
		var v object
		if json.Unmarshal(line, &v) == nil {
			if seq, ok := v["seq"].(float64); ok {
				visit(v, int(seq))
			}
		}
	}
}
func (a app) last(n string) (int, error) {
	seq := 0
	e := a.scan(n, new(int64), func(_ object, i int) { seq = i })
	return seq, e
}
func (a app) lock() (*os.File, error) {
	f, e := os.OpenFile(a.path("daemon.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = tryLock(f); e != nil {
		f.Close()
		return nil, e
	}
	return f, nil
}
