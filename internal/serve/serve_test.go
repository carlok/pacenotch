package serve

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/carlok/pacenotch/internal/usage"
)

var loaded = time.Unix(1789126200, 0) // Fri 11 Sep 2026 11:30:00 UTC

const sample = `{"seven_day":{"utilization":72,"resets_at":"2026-09-14T00:59:59Z"}}`

type answer struct {
	OK        bool    `json:"ok"`
	Error     string  `json:"error"`
	AuthError bool    `json:"auth_error"`
	Band      float64 `json:"band_points"`
	Data      struct {
		Source string `json:"source"`
		Age    *int64 `json:"age_seconds"`
	} `json:"data"`
	Windows map[string]struct {
		Pace     float64 `json:"pace_percent"`
		ResetsIn int64   `json:"resets_in_seconds"`
	} `json:"windows"`
}

func read(t *testing.T, l *Latest, now time.Time) (answer, bool) {
	t.Helper()
	body, ok := l.Report(now, 5, "v1")
	var a answer
	if err := json.Unmarshal(body, &a); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, body)
	}
	if a.OK != ok {
		t.Fatalf("ok %v but body says %v", ok, a.OK)
	}
	return a, ok
}

func TestLatest(t *testing.T) {
	var l Latest
	if a, ok := read(t, &l, loaded); ok || a.Error != "no data yet" {
		t.Fatalf("before the first load: %+v", a)
	}
	l.Set(usage.Result{Data: []byte(sample), Age: 10, Cached: true}, nil, loaded)
	first, _ := read(t, &l, loaded)
	later, _ := read(t, &l, loaded.Add(time.Hour))
	if *first.Data.Age != 10 || *later.Data.Age != 3610 || later.Data.Source != "cache" || first.Band != 5 {
		t.Errorf("ages %d, %d", *first.Data.Age, *later.Data.Age)
	}
	a, b := first.Windows["seven_day"], later.Windows["seven_day"]
	if b.ResetsIn != a.ResetsIn-3600 || b.Pace <= a.Pace {
		t.Errorf("the notch must move with the clock: %+v then %+v", a, b)
	}
	// a clock that stepped back must not make the data younger than when it was loaded
	if back, _ := read(t, &l, loaded.Add(-time.Minute)); *back.Data.Age != 10 {
		t.Errorf("age %d after a clock step", *back.Data.Age)
	}
	// reading must not change what is stored
	if again, _ := read(t, &l, loaded); *again.Data.Age != 10 {
		t.Errorf("age %d on a second read", *again.Data.Age)
	}

	l.Set(usage.Result{Data: []byte(sample), Age: -1, From: "x"}, nil, loaded)
	if f, _ := read(t, &l, loaded.Add(time.Hour)); f.Data.Age != nil || f.Data.Source != "file" {
		t.Errorf("a file has no age: %+v", f.Data)
	}
	l.Set(usage.Result{}, &usage.LoadError{Msg: "HTTP 401", Auth: true}, loaded)
	if a, ok := read(t, &l, loaded); ok || a.Error != "HTTP 401" || !a.AuthError {
		t.Errorf("auth failure: %+v", a)
	}
	l.Set(usage.Result{}, errors.New("cannot read x"), loaded)
	if a, ok := read(t, &l, loaded); ok || a.Error != "cannot read x" || a.AuthError {
		t.Errorf("failure: %+v", a)
	}
	l.Set(usage.Result{Data: []byte("{")}, nil, loaded)
	if a, ok := read(t, &l, loaded); ok || a.Error != usage.ErrInvalidJSON.Error() {
		t.Errorf("invalid data: %+v", a)
	}
}

func TestHandler(t *testing.T) {
	calls := 0
	ready := true
	h := Handler(func() ([]byte, bool) { calls++; return []byte(`{"x":1}`), ready }, 4000)
	do := func(method, target, hostHeader string, header map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:4000"+target, nil)
		r.Host = hostHeader
		for k, v := range header {
			r.Header[k] = []string{v}
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, name := range []string{"127.0.0.1:4000", "localhost:4000", "LocalHost:4000"} {
		w := do("GET", "/usage", name, nil)
		if w.Code != 200 || w.Body.String() != `{"x":1}` || w.Header().Get("Content-Type") != "application/json; charset=utf-8" ||
			w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: %d %v %q", name, w.Code, w.Header(), w.Body)
		}
	}
	if do("HEAD", "/usage", "127.0.0.1:4000", nil).Code != 200 {
		t.Error("HEAD is allowed")
	}

	calls = 0
	refused := []struct {
		name, method, target, host string
		header                     map[string]string
		code                       int
	}{
		{"rebound DNS name", "GET", "/usage", "evil.example:4000", nil, 403},
		{"no port", "GET", "/usage", "127.0.0.1", nil, 403},
		{"another port", "GET", "/usage", "127.0.0.1:4001", nil, 403},
		{"empty host", "GET", "/usage", "", nil, 403},
		{"web page", "GET", "/usage", "127.0.0.1:4000", map[string]string{"Origin": "https://evil.example"}, 403},
		{"opaque origin", "GET", "/usage", "127.0.0.1:4000", map[string]string{"Origin": "null"}, 403},
		{"empty origin", "GET", "/usage", "127.0.0.1:4000", map[string]string{"Origin": ""}, 403},
		{"preflight", "OPTIONS", "/usage", "127.0.0.1:4000", map[string]string{"Origin": "https://evil.example"}, 403},
		{"other path", "GET", "/", "127.0.0.1:4000", nil, 404},
		{"post", "POST", "/usage", "127.0.0.1:4000", nil, 405},
		{"delete", "DELETE", "/usage", "127.0.0.1:4000", nil, 405},
	}
	for _, tt := range refused {
		w := do(tt.method, tt.target, tt.host, tt.header)
		if w.Code != tt.code || strings.Contains(w.Body.String(), `"x"`) {
			t.Errorf("%s: %d %q, want %d", tt.name, w.Code, w.Body, tt.code)
		}
		for k := range w.Header() {
			if strings.HasPrefix(k, "Access-Control-") {
				t.Errorf("%s: no CORS header may be sent, got %s", tt.name, k)
			}
		}
		if tt.code == 405 && w.Header().Get("Allow") != "GET, HEAD" {
			t.Errorf("%s: Allow %q", tt.name, w.Header().Get("Allow"))
		}
	}
	if calls != 0 {
		t.Errorf("a refused request must not reach the data: %d calls", calls)
	}
	ready = false
	if w := do("GET", "/usage", "127.0.0.1:4000", nil); w.Code != 503 || w.Body.String() != `{"x":1}` {
		t.Errorf("no data is 503 with the reason: %d %q", w.Code, w.Body)
	}
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestStartAndClose(t *testing.T) {
	var l Latest
	s, err := Start(0, func() ([]byte, bool) { return l.Report(time.Now(), 5, "v1") })
	if err != nil {
		t.Fatal(err)
	}
	if s.Port() == 0 || s.URL() != "http://127.0.0.1:"+strconv.Itoa(s.Port())+"/usage" {
		t.Fatalf("port %d url %s", s.Port(), s.URL())
	}
	if code, body := get(t, s.URL()); code != 503 || !strings.Contains(body, "no data yet") {
		t.Errorf("before data: %d %s", code, body)
	}
	var wg sync.WaitGroup // requests while the data changes
	for range 8 {
		wg.Add(2)
		go func() { defer wg.Done(); l.Set(usage.Result{Data: []byte(sample)}, nil, time.Now()) }()
		go func() { defer wg.Done(); get(t, s.URL()) }()
	}
	wg.Wait()
	if code, _ := get(t, s.URL()); code != 200 {
		t.Errorf("with data: %d", code)
	}

	if _, err := Start(s.Port(), nil); err == nil || !strings.Contains(err.Error(), "cannot listen on 127.0.0.1:") {
		t.Errorf("a taken port: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(s.Port()), time.Second); err == nil {
		c.Close()
		t.Error("the port must be closed after Close")
	}
	again, err := Start(s.Port(), func() ([]byte, bool) { return nil, true })
	if err != nil {
		t.Fatalf("the port must be free again: %v", err)
	}
	again.Close()
}

// The server must be reachable on the loopback address only.
func TestListensOnLoopbackOnly(t *testing.T) {
	s, err := Start(0, func() ([]byte, bool) { return nil, true })
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Skip("cannot list interfaces")
	}
	for _, a := range addrs {
		ip, ok := a.(*net.IPNet)
		if !ok || ip.IP.IsLoopback() || ip.IP.To4() == nil {
			continue
		}
		c, err := net.DialTimeout("tcp", net.JoinHostPort(ip.IP.String(), strconv.Itoa(s.Port())), 500*time.Millisecond)
		if err == nil {
			c.Close()
			t.Errorf("reachable on %s", ip.IP)
		}
	}
}
