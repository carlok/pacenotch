package tui

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/carlok/pacenotch/internal/serve"
	"github.com/carlok/pacenotch/internal/usage"
)

func TestParseServeArgs(t *testing.T) {
	o, port, err := parseServeArgs(nil)
	if err != nil || port != serve.DefaultPort || o.TTL != 180 || o.Band != 5 {
		t.Errorf("defaults: %d %+v %v", port, o, err)
	}
	o, port, err = parseServeArgs([]string{"-b", "3", "--port", "5000", "--ttl=600", "--refresh-token", "--from", "a.json"})
	if err != nil || port != 5000 || o.TTL != 600 || o.Band != 3 || !o.RefreshToken || o.From != "a.json" {
		t.Errorf("flags: %d %+v %v", port, o, err)
	}
	if _, port, err := parseServeArgs([]string{"--port=0"}); err != nil || port != 0 {
		t.Errorf("port 0: %d %v", port, err)
	}
	for _, args := range [][]string{{"--port"}, {"--port", "x"}, {"--port=-1"}, {"--port", "+5"}, {"--port", "65536"}} {
		if _, _, err := parseServeArgs(args); err == nil || err.Error() != "--port needs a number from 0 to 65535" {
			t.Errorf("%q: %v", args, err)
		}
	}
	for _, args := range [][]string{{"-c"}, {"-w"}, {"--raw"}, {"--json"}, {"--ascii"}, {"--width", "9"}, {"--color", "never"}} {
		if _, _, err := parseServeArgs(args); err == nil || !strings.HasPrefix(err.Error(), "serve takes only") {
			t.Errorf("%q: %v", args, err)
		}
	}
	if _, _, err := parseServeArgs([]string{"--from", "-"}); err == nil || !strings.Contains(err.Error(), "standard input") {
		t.Errorf("stdin: %v", err)
	}
	if _, _, err := parseServeArgs([]string{"--nope"}); err == nil {
		t.Error("unknown flag")
	}
}

var servingRe = regexp.MustCompile(`serving (http://127\.0\.0\.1:\d+/usage) `)

type running struct {
	h      *harness
	url    string
	tick   chan time.Time
	cancel context.CancelFunc
	done   chan int
}

// startServe runs `serve --port 0` with a hand-driven clock tick.
func startServe(t *testing.T, h *harness, args ...string) *running {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{h: h, tick: make(chan time.Time), cancel: cancel, done: make(chan int, 1)}
	h.deps.Ctx = ctx
	h.deps.Args = append([]string{"serve", "--port", "0"}, args...)
	h.deps.After = func(time.Duration) <-chan time.Time { return r.tick }
	h.stderr.writes = make(chan string, 64)
	go func() { r.done <- h.run() }()
	first := <-h.stderr.writes
	m := servingRe.FindStringSubmatch(first)
	if m == nil {
		cancel()
		t.Fatalf("no URL in %q", first)
	}
	r.url = m[1]
	r.step() // returns once the first load is recorded
	return r
}

// step makes the loop load once more; it returns after the previous load was recorded.
func (r *running) step() { r.tick <- time.Time{} }

func (r *running) stop(t *testing.T) {
	t.Helper()
	r.cancel()
	select {
	case code := <-r.done:
		if code != 0 {
			t.Errorf("exit %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not stop")
	}
}

func (r *running) get(t *testing.T) (int, string) {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := client.Get(r.url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestServe(t *testing.T) {
	h := newHarness(t)
	r := startServe(t, h, "-b", "20")
	code, body := r.get(t)
	if code != 200 || !strings.Contains(body, `"band_points": 20`) || !strings.Contains(body, `"left_percent": 28`) {
		t.Fatalf("%d %s", code, body)
	}
	// requests never fetch: only the loop does, and only when the TTL says so
	calls := h.src.Calls()
	for range 20 {
		r.get(t)
	}
	r.step()
	r.step()
	if h.src.Calls() != calls || calls != 1 {
		t.Errorf("fetches: %d before the requests, %d after", calls, h.src.Calls())
	}
	r.stop(t)
	if _, err := net.DialTimeout("tcp", strings.TrimSuffix(strings.TrimPrefix(r.url, "http://"), "/usage"), time.Second); err == nil {
		t.Error("the port must be closed after serve stops")
	}
}

func TestServeReportsAProblemOnce(t *testing.T) {
	h := newHarness(t)
	h.src.err = &usage.FetchError{Status: 500, Msg: "HTTP 500 from usage endpoint"}
	r := startServe(t, h, "--ttl", "0")
	r.step()
	r.step()
	if code, body := r.get(t); code != 503 || !strings.Contains(body, `"ok": false`) || !strings.Contains(body, "HTTP 500") {
		t.Errorf("%d %s", code, body)
	}
	if n := strings.Count(h.stderr.String(), "HTTP 500"); n != 1 {
		t.Errorf("the same problem was printed %d times:\n%s", n, h.stderr)
	}
	r.stop(t)

	// a stale cache is served, and the reason printed
	h2 := newHarness(t)
	h2.run() // fill the cache
	h3 := newHarness(t)
	h3.src = &fakeSource{err: &usage.FetchError{Status: 502, Msg: "HTTP 502 from usage endpoint"}}
	h3.deps.NewLoader = loaderWith(h2.dir, h3.src)
	h3.env[NowEnv] = strconv.Itoa(testNow + 3600)
	r3 := startServe(t, h3)
	if code, body := r3.get(t); code != 200 || !strings.Contains(body, `"stale": true`) || !strings.Contains(h3.stderr.String(), "HTTP 502") {
		t.Errorf("stale: %d %s\n%s", code, body, h3.stderr)
	}
	r3.stop(t)
}

func TestServeRefreshToken(t *testing.T) {
	expired := &usage.FetchError{Status: 401, Msg: "HTTP 401: token rejected"}
	for _, ask := range []bool{false, true} {
		h := newHarness(t)
		h.src.err = expired
		if ask {
			h.env[RefreshEnv] = "1"
		}
		r := startServe(t, h)
		for range 5 {
			r.get(t)
		}
		r.stop(t)
		if (h.refreshes > 0) != ask {
			t.Errorf("ask=%v: %d refreshes", ask, h.refreshes)
		}
	}
}

func TestServeSetupErrors(t *testing.T) {
	taken, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	busy := strconv.Itoa(taken.Addr().(*net.TCPAddr).Port)

	run := func(change func(*harness), args ...string) (int, string, string) {
		h := newHarness(t, append([]string{"serve"}, args...)...)
		if change != nil {
			change(h)
		}
		code := h.run()
		return code, h.stdout.String(), h.stderr.String()
	}
	if code, _, errOut := run(nil, "--port", busy); code != 1 || !strings.Contains(errOut, "cannot listen on 127.0.0.1:"+busy) {
		t.Errorf("busy port: %d %q", code, errOut)
	}
	if code, _, errOut := run(nil, "--raw"); code != 1 || !strings.Contains(errOut, "serve takes only") {
		t.Errorf("bad flag: %d %q", code, errOut)
	}
	if code, out, _ := run(nil, "--help"); code != 0 || out != Help {
		t.Errorf("help: %d", code)
	}
	if code, out, _ := run(nil, "--version"); code != 0 || out != "pacenotch test\n" {
		t.Errorf("version: %d %q", code, out)
	}
	if code, _, errOut := run(func(h *harness) { h.env[NowEnv] = "x" }); code != 1 || !strings.Contains(errOut, NowEnv) {
		t.Errorf("bad clock: %d %q", code, errOut)
	}
	if code, _, errOut := run(func(h *harness) {
		h.deps.NewLoader = func(string, io.Reader, time.Duration, func() time.Time) (*usage.Loader, error) {
			return nil, errors.New("no cache directory")
		}
	}); code != 1 || !strings.Contains(errOut, "no cache directory") {
		t.Errorf("no loader: %d %q", code, errOut)
	}
}
