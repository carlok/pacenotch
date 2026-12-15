package history

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/carlok/pacenotch/internal/pace"
	"github.com/carlok/pacenotch/internal/usage"
)

const (
	day  = 86400
	base = 1789126200 // Fri 11 Sep 2026 11:30:00 UTC
)

// mem is an in-memory Files that counts its writes.
type mem struct {
	mu                         sync.Mutex
	data                       []byte
	appends, replaces          int
	readErr, appendErr, repErr error
}

func (m *mem) files() Files {
	return Files{
		Read: func() ([]byte, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			return bytes.Clone(m.data), m.readErr
		},
		Append: func(b []byte) error {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.appends++
			if m.appendErr == nil {
				m.data = append(m.data, b...)
			}
			return m.appendErr
		},
		Replace: func(b []byte) error {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.replaces++
			if m.repErr == nil {
				m.data = bytes.Clone(b)
			}
			return m.repErr
		},
	}
}

func (m *mem) lines() int { return bytes.Count(m.data, []byte("\n")) }

// resp is an endpoint response with both windows active.
func resp(five, fiveReset, seven, sevenReset int64, usedFive, usedSeven float64) usage.Result {
	return usage.Result{Data: []byte(fmt.Sprintf(
		`{"five_hour":{"utilization":%v,"resets_at":%d},"seven_day":{"utilization":%v,"resets_at":%d}}`,
		usedFive, fiveReset, usedSeven, sevenReset))}
}

func TestBuildCurrentWindow(t *testing.T) {
	reset := int64(base + 3*3600) // five hours long: started 2 hours ago
	start := reset - 18000
	samples := []Sample{
		{T: start + 600, Key: "five_hour", Used: 5, Reset: reset},
		{T: start + 3600, Key: "five_hour", Used: 30, Reset: reset + 2}, // resets_at jitter
		{T: start + 7000, Key: "five_hour", Used: 50, Reset: reset - 1},
		{T: start + 900, Key: "seven_day", Used: 80, Reset: reset + day}, // another key: ignored
	}
	s := Build(samples, "five_hour", 18000, base, 55)
	// the window's reset is the newest sample's (reset-1, after the jitter)
	if s.Start != start-1 || s.End != reset-1 || len(s.Points) != 4 {
		t.Fatalf("%+v", s)
	}
	if s.Points[0].T != start+600 || s.Points[3].T != base {
		t.Errorf("points %+v", s.Points)
	}
	// the window starts at start-1: 601 s in is 3.34 % elapsed, so 5 % used is +1.66 ahead
	if d := s.Points[0].Delta; math.Abs(d-(5-601.0/18000*100)) > 1e-9 {
		t.Errorf("first delta %v", d)
	}
	// the live point: 55 % used 7201 s in (40.006 % elapsed)
	if d := s.Points[3].Delta; math.Abs(d-(55-7201.0/18000*100)) > 1e-9 {
		t.Errorf("live delta %v", d)
	}
	if s.Peak < s.Points[3].Delta || s.Low > s.Points[0].Delta || s.Empty() {
		t.Errorf("peak %v low %v", s.Peak, s.Low)
	}
}

// The chart's number is the one beside the bar: same arithmetic as internal/pace.
func TestDeltaMatchesPace(t *testing.T) {
	for _, window := range []int64{18000, 604800} {
		key := map[int64]string{18000: "five_hour", 604800: "seven_day"}[window]
		for _, used := range []float64{0, 3.3, 49.9, 72, 100, 140} {
			for _, frac := range []float64{0.01, 0.2, 0.5, 0.77, 0.99} {
				reset := int64(base) + int64((1-frac)*float64(window))
				rows := pace.Rows([]usage.Window{{Key: key, Used: used, Reset: float64(reset), HasReset: true}}, base, 5)
				live := Build([]Sample{{T: base - 60, Key: key, Used: used, Reset: reset}}, key, window, base, used)
				last := live.Points[len(live.Points)-1]
				if got := int(math.Round(last.Delta)); got != rows[0].Delta {
					t.Errorf("%s used %v at %v: chart %d, pace %d (%v)", key, used, frac, got, rows[0].Delta, last.Delta)
				}
			}
		}
	}
}

func TestBuildRolloverAndEmpty(t *testing.T) {
	oldReset, newReset := int64(base-3600), int64(base+17000)
	samples := []Sample{
		{T: base - 20000, Key: "five_hour", Used: 90, Reset: oldReset},
		{T: base - 3700, Key: "five_hour", Used: 95, Reset: oldReset},
		{T: base - 300, Key: "five_hour", Used: 2, Reset: newReset},
	}
	s := Build(samples, "five_hour", 18000, base, 2)
	if len(s.Points) != 2 || s.Points[0].T != base-300 || s.End != newReset {
		t.Errorf("only the new window: %+v", s)
	}
	// the newest window is over and nothing replaced it
	if s := Build(samples[:2], "five_hour", 18000, base, 2); !s.Empty() {
		t.Errorf("a finished window has no chart: %+v", s)
	}
	for _, empty := range []Series{
		Build(nil, "five_hour", 18000, base, 10),
		Build(samples, "seven_day", 604800, base, 10),
		Build(samples, "five_hour", 0, base, 10),
	} {
		if !empty.Empty() || empty.Peak != 0 || empty.Low != 0 {
			t.Errorf("%+v", empty)
		}
	}
	// invalid samples are ignored
	bad := []Sample{{T: 0, Key: "five_hour", Used: 1, Reset: newReset}, {T: 5, Key: "nonsense", Used: 1, Reset: newReset},
		{T: 5, Key: "five_hour", Used: math.NaN(), Reset: newReset}}
	if s := Build(bad, "five_hour", 18000, base, -1); !s.Empty() {
		t.Errorf("%+v", s)
	}
}

func TestBuildLivePoint(t *testing.T) {
	reset := int64(base + 9000)
	one := []Sample{{T: base - 600, Key: "five_hour", Used: 40, Reset: reset}}
	if s := Build(one, "five_hour", 18000, base, -1); len(s.Points) != 1 {
		t.Errorf("no live value, no live point: %+v", s)
	}
	if s := Build(one, "five_hour", 18000, base, math.NaN()); len(s.Points) != 1 {
		t.Errorf("NaN live: %+v", s)
	}
	if s := Build(one, "five_hour", 18000, base-600, 40); len(s.Points) != 1 {
		t.Errorf("no live point at the time of the last sample: %+v", s)
	}
	if s := Build(one, "five_hour", 18000, base, 40); len(s.Points) != 2 || s.Points[1].T != base {
		t.Errorf("live point: %+v", s)
	}
	// before the window started (a clock step back): no live point
	if s := Build(one, "five_hour", 18000, reset-18000-5000, 40); len(s.Points) != 1 {
		t.Errorf("%+v", s)
	}
}

func TestObserveRecordsFetchTime(t *testing.T) {
	m := &mem{}
	r := Open(m.files(), base)
	now := time.Unix(base, 0)
	res := resp(0, 0, 0, 0, 0, 0)
	res = resp(1, int64(base)+9000, 1, int64(base)+day, 33, 72)
	res.Age = 400 // fetched 400 s ago, by anything
	r.Observe(res, now)
	if r.Len() != 2 || m.lines() != 2 || m.appends != 1 {
		t.Fatalf("len %d lines %d appends %d\n%s", r.Len(), m.lines(), m.appends, m.data)
	}
	if !strings.Contains(string(m.data), fmt.Sprintf(`"t":%d`, base-400)) {
		t.Errorf("the sample time is the fetch time:\n%s", m.data)
	}
	// the same response again (the cache re-read a minute later) records nothing
	again := res
	again.Age = 460
	r.Observe(again, now.Add(time.Minute))
	if r.Len() != 2 || m.appends != 1 {
		t.Errorf("duplicate recorded: len %d appends %d", r.Len(), m.appends)
	}
	// spacing counts from the fetch time of the last sample (base-400): a fetch 100 s after
	// it is thinned out, one MinSpacing after it is kept
	soon := resp(1, int64(base)+9000, 1, int64(base)+day, 34, 72)
	soon.Age = 300
	r.Observe(soon, now)
	if r.Len() != 2 {
		t.Errorf("too soon: %d", r.Len())
	}
	later := resp(1, int64(base)+9000, 1, int64(base)+day, 35, 73)
	later.Age = 400 - MinSpacing
	r.Observe(later, now)
	if r.Len() != 4 {
		t.Errorf("later: %d", r.Len())
	}
	// an older fetch than the newest known is dropped
	old := resp(1, int64(base)+9000, 1, int64(base)+day, 1, 1)
	old.Age = 5000
	r.Observe(old, now.Add(time.Hour))
	if r.Len() != 4 {
		t.Errorf("older: %d", r.Len())
	}
}

func TestObserveSkips(t *testing.T) {
	m := &mem{}
	r := Open(m.files(), base)
	now := time.Unix(base, 0)
	file := resp(1, int64(base)+9000, 1, int64(base)+day, 33, 72)
	file.Age = -1 // --from
	r.Observe(file, now)
	r.Observe(usage.Result{}, now)
	r.Observe(usage.Result{Data: []byte("{")}, now)
	idle := usage.Result{Data: []byte(`{"five_hour":{"utilization":0,"resets_at":null},"seven_day_sonnet":{"utilization":3},"extra_usage":{"is_enabled":true},"other":{"utilization":5,"resets_at":99999999}}`)}
	r.Observe(idle, now)
	huge := usage.Result{Data: []byte(`{"seven_day":{"utilization":5,"resets_at":1e300}}`)}
	r.Observe(huge, now)
	if r.Len() != 0 || m.appends != 0 {
		t.Errorf("recorded %d samples:\n%s", r.Len(), m.data)
	}
}

func TestNewWindowIsKeptEvenSoonAfter(t *testing.T) {
	r := Open((&mem{}).files(), base)
	now := time.Unix(base, 0)
	r.Observe(resp(1, int64(base)+10, 1, int64(base)+day, 98, 50), now)
	// the 5 h window rolled over 30 s later: its first sample must not be thinned out
	r.Observe(resp(1, int64(base)+18030, 1, int64(base)+day, 0.5, 50), now.Add(30*time.Second))
	// five_hour: both samples kept (the second starts a window); seven_day: 30 s later, same window, thinned
	if r.Len() != 3 {
		t.Errorf("samples: %d", r.Len())
	}
	s := r.Series("five_hour", 18000, base+30, 0.5)
	if len(s.Points) != 1 || s.Start != int64(base)+30 || s.Points[0].T != base+30 {
		t.Errorf("the chart is the new window only: %+v", s)
	}
}

func TestOpenCleansTheFile(t *testing.T) {
	good := func(tt int64, used float64) string {
		return fmt.Sprintf(`{"t":%d,"k":"seven_day","u":%v,"r":%d}`, tt, used, base+day)
	}
	content := strings.Join([]string{
		good(base-1000, 10),
		"not json",
		"",
		good(base-1000, 11), // same window and time: repeated
		good(base-500, 12),
		fmt.Sprintf(`{"t":%d,"k":"seven_day","u":1,"r":%d}`, base-Retention-10, base+day), // too old
		fmt.Sprintf(`{"t":%d,"k":"bogus","u":1,"r":%d}`, base-100, base+day),
		`{"t":0,"k":"seven_day","u":1,"r":5}`,
	}, "\n") + "\n"
	m := &mem{data: []byte(content)}
	r := Open(m.files(), base)
	if r.Len() != 2 || m.replaces != 1 || m.lines() != 2 {
		t.Fatalf("len %d replaces %d lines %d\n%s", r.Len(), m.replaces, m.lines(), m.data)
	}
	// a clean file is not rewritten, and reloads the same
	m2 := &mem{data: bytes.Clone(m.data)}
	r2 := Open(m2.files(), base)
	if r2.Len() != 2 || m2.replaces != 0 {
		t.Errorf("clean file: len %d replaces %d", r2.Len(), m2.replaces)
	}
	if s := r2.Series("seven_day", 604800, base, 20); len(s.Points) != 3 {
		t.Errorf("%+v", s)
	}
	// missing and unreadable files are an empty history
	if r := Open((&mem{readErr: os.ErrNotExist}).files(), base); r.Len() != 0 {
		t.Error("missing")
	}
	if r := Open(Files{}, base); r.Len() != 0 {
		t.Error("no storage")
	}
	// out of order lines are sorted
	rev := &mem{data: []byte(good(base-100, 2) + "\n" + good(base-900, 1) + "\n")}
	if s := Open(rev.files(), base).Series("seven_day", 604800, base, -1); len(s.Points) != 2 || s.Points[0].T > s.Points[1].T {
		t.Errorf("%+v", s.Points)
	}
}

func TestCapAndPrune(t *testing.T) {
	var b strings.Builder
	for i := 0; i < MaxSamples+50; i++ {
		fmt.Fprintf(&b, `{"t":%d,"k":"seven_day","u":1,"r":%d}`+"\n", base-int64(MaxSamples+50-i), base+day)
	}
	m := &mem{data: []byte(b.String())}
	if r := Open(m.files(), base); r.Len() != MaxSamples || m.lines() != MaxSamples {
		t.Errorf("cap: len %d lines %d", r.Len(), m.lines())
	}

	// a long-running recorder prunes about once a day
	m2 := &mem{}
	r := Open(m2.files(), base)
	r.Observe(resp(1, int64(base)+9000, 1, int64(base)+9*day, 10, 10), time.Unix(base, 0))
	later := time.Unix(base+Retention+day, 0)
	r.Observe(resp(1, later.Unix()+9000, 1, later.Unix()+day, 20, 20), later)
	if r.Len() != 2 || m2.replaces != 1 {
		t.Errorf("after the retention time: len %d replaces %d\n%s", r.Len(), m2.replaces, m2.data)
	}
}

func TestStorageErrorsDoNotLoseTheSession(t *testing.T) {
	m := &mem{appendErr: errors.New("disk full"), repErr: errors.New("read-only")}
	r := Open(m.files(), base)
	r.Observe(resp(1, int64(base)+9000, 1, int64(base)+day, 10, 10), time.Unix(base, 0))
	if r.Len() != 2 || len(r.Series("five_hour", 18000, base, 10).Points) == 0 {
		t.Error("the chart still works this session")
	}
}

func TestConcurrentRecorders(t *testing.T) {
	m := &mem{}
	a, b := Open(m.files(), base), Open(m.files(), base)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(3)
		res := resp(1, int64(base)+9000, 1, int64(base)+9*day, float64(i), float64(i))
		now := time.Unix(base+int64(i)*MinSpacing, 0)
		go func() { defer wg.Done(); a.Observe(res, now) }()
		go func() { defer wg.Done(); b.Observe(res, now) }()
		go func() { defer wg.Done(); a.Series("five_hour", 18000, now.Unix(), 1) }()
	}
	wg.Wait()
	// Goroutines race, so which fetches each recorder saw first varies: a fetch older than
	// the newest one it knows is dropped. What must hold is that nothing is lost between the
	// two and that reloading the shared file collapses what both wrote.
	c := Open(m.files(), base+8*MinSpacing)
	if c.Len() < max(a.Len(), b.Len()) || c.Len() > 16 || m.lines() != c.Len() {
		t.Errorf("a %d, b %d, reloaded %d, file lines %d", a.Len(), b.Len(), c.Len(), m.lines())
	}
}

func TestOnDisk(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "pacenotch")
	path := filepath.Join(dir, FileName)
	f := OnDisk(path)
	if b, err := f.Read(); !errors.Is(err, os.ErrNotExist) || len(b) != 0 {
		t.Errorf("missing file: %v", err)
	}
	if err := f.Append([]byte("a\n")); err != nil {
		t.Fatal(err)
	}
	if err := f.Append([]byte("b\n")); err != nil {
		t.Fatal(err)
	}
	if b, _ := f.Read(); string(b) != "a\nb\n" {
		t.Errorf("%q", b)
	}
	if err := f.Replace([]byte("c\n")); err != nil {
		t.Fatal(err)
	}
	if b, _ := f.Read(); string(b) != "c\n" {
		t.Errorf("%q", b)
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
			t.Errorf("file mode %v", st.Mode().Perm())
		}
		if st, _ := os.Stat(dir); st.Mode().Perm() != 0o700 {
			t.Errorf("folder mode %v", st.Mode().Perm())
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".history-*")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
	// a folder that cannot be created is an error, never a panic
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, nil, 0o600)
	bad := OnDisk(filepath.Join(blocker, "sub", FileName))
	if bad.Append([]byte("x")) == nil || bad.Replace([]byte("x")) == nil {
		t.Error("expected errors")
	}
	if p, err := DefaultPath(); err != nil || filepath.Base(p) != FileName || filepath.Base(filepath.Dir(p)) != "pacenotch" {
		t.Errorf("default path %q %v", p, err)
	}
}

func TestDescribe(t *testing.T) {
	if !strings.Contains(Describe(Series{}, 4), "starts now") || !strings.Contains(Describe(Series{Points: []Point{{1, 1}}}, 4), "starts now") {
		t.Error("empty and single-point captions")
	}
	s := Series{Points: []Point{{1, 14.4}, {2, -16.6}, {3, 0.2}}, Peak: 14.4, Low: -16.6}
	if got := Describe(s, 9); got != "Δ vs pace: now +9, peak +14, low -17" {
		t.Errorf("%q", got)
	}
	if got := Describe(s, 0); !strings.Contains(got, "now 0,") {
		t.Errorf("%q", got)
	}
	if roundInt(1e300) != 1e9 || roundInt(-1e300) != -1e9 {
		t.Error("roundInt saturates")
	}
}

// FuzzBuild: whatever the samples, the series is finite and in order, and nothing panics.
func FuzzBuild(f *testing.F) {
	f.Add("five_hour", int64(base), 50.0, int64(base+9000), int64(base-600), 40.0, int64(18000), int64(base), 33.0)
	f.Add("seven_day", int64(0), -5.0, int64(1), int64(1)<<62, 1e300, int64(604800), int64(-1), -1.0)
	f.Fuzz(func(t *testing.T, key string, ts int64, used float64, reset, ts2 int64, used2 float64, window, now int64, live float64) {
		s := Build([]Sample{{ts, key, used, reset}, {ts2, key, used2, reset}}, key, window, now, live)
		prev := int64(math.MinInt64)
		for _, p := range s.Points {
			if math.IsNaN(p.Delta) || math.IsInf(p.Delta, 0) || p.T < prev {
				t.Fatalf("bad point %+v in %+v", p, s)
			}
			prev = p.T
		}
		if math.IsNaN(s.Peak) || math.IsNaN(s.Low) || s.Low > s.Peak {
			t.Fatalf("peak %v low %v", s.Peak, s.Low)
		}
	})
}

// The history file holds window numbers only: nothing else from the response gets in,
// whatever the response carries.
func TestNothingButNumbersIsStored(t *testing.T) {
	const canary = "fake-oat01-CANARY-3b9f0a2e-must-never-appear"
	data := fmt.Sprintf(`{"five_hour":{"utilization":10,"resets_at":%d,"note":%q},"seven_day":{"utilization":20,"resets_at":%d,"owner":%q},
		"extra_usage":{"is_enabled":true,"monthly_limit":4000,"used_credits":%q},"token":%q}`,
		base+9000, canary, base+day, canary, canary, canary)
	m := &mem{}
	r := Open(m.files(), base)
	r.Observe(usage.Result{Data: []byte(data)}, time.Unix(base, 0))
	if r.Len() != 2 || strings.Contains(string(m.data), "CANARY") || strings.Contains(string(m.data), "4000") {
		t.Errorf("stored:\n%s", m.data)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(m.data)), "\n") {
		if !strings.HasPrefix(line, `{"t":`) || strings.Count(line, `":`) != 4 {
			t.Errorf("unexpected line %q", line)
		}
	}
}
