package report

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/carlok/pacenotch/internal/pace"
	"github.com/carlok/pacenotch/internal/usage"
)

var at = time.Unix(1789126200, 0) // Fri 11 Sep 2026 11:30:00 UTC

func fixture(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func build(t testing.TB, res usage.Result) Report {
	t.Helper()
	r, err := Build(res, at, 5, "v9.9.9")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// asMap decodes the encoded report the way a client sees it.
func asMap(t testing.TB, v any) map[string]any {
	t.Helper()
	out, err := Encode(v)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(out), "}\n") {
		t.Fatalf("not newline terminated: %q", out)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	return m
}

func TestBuild(t *testing.T) {
	r := build(t, usage.Result{Data: fixture(t, "api-sample"), Age: 12})
	if r.Schema != 1 || !r.OK || r.Version != "v9.9.9" || r.GeneratedAt != "2026-09-11T11:30:00Z" || r.BandPoints != 5 || !r.WeeklyAhead || len(r.Windows) != 3 {
		t.Fatalf("report %+v", r)
	}
	w := r.Windows["seven_day"]
	if w.Label != "7d all models" || w.Short != "7d" || w.WindowSeconds != 604800 || w.Status != "ahead" || w.StatusText != "slow down" ||
		w.UsedPercent != 72 || w.LeftPercent != 28 || *w.DeltaPoints != 9 || w.BudgetPer != "day" ||
		*w.BudgetPercent != 10.9 || w.FlatBudgetPercent != 14.3 || !w.LimitBeforeReset || *w.LimitInSeconds >= *w.ResetsInSeconds {
		t.Errorf("seven_day %+v", w)
	}
	reset, err := time.Parse(time.RFC3339, *w.ResetsAt)
	if err != nil || reset.Unix() != at.Unix()+*w.ResetsInSeconds {
		t.Errorf("resets_at %v (%v)", *w.ResetsAt, err)
	}
	five := r.Windows["five_hour"]
	if five.BudgetPer != "hour" || five.FlatBudgetPercent != 20 || five.LimitInSeconds != nil || five.LimitBeforeReset || *five.ProjectedPercentAtReset != 66 {
		t.Errorf("five_hour %+v", five)
	}
}

func TestIdleWindowHasNulls(t *testing.T) {
	m := asMap(t, build(t, usage.Result{Data: fixture(t, "api-sample"), Age: 12}))
	idle := m["windows"].(map[string]any)["seven_day_sonnet"].(map[string]any)
	for _, k := range []string{"pace_percent", "delta_points", "resets_at", "resets_in_seconds", "budget_percent", "projected_percent_at_reset", "limit_in_seconds"} {
		if v, present := idle[k]; !present || v != nil {
			t.Errorf("idle %s = %v (present %v), want null", k, v, present)
		}
	}
	if idle["status"] != "idle" || idle["limit_before_reset"] != false || idle["flat_budget_percent"] != 14.3 {
		t.Errorf("idle %v", idle)
	}
}

func TestMissingWindowIsAbsent(t *testing.T) {
	for _, name := range []string{"ultra-seven-day-only", "ultra-five-hour-null"} {
		r := build(t, usage.Result{Data: fixture(t, name), Age: 1})
		if _, found := r.Windows["five_hour"]; found || len(r.Windows) != 2 {
			t.Errorf("%s: %v", name, r.Windows)
		}
	}
	if m := asMap(t, build(t, usage.Result{Data: []byte("{}"), Age: 1})); len(m["windows"].(map[string]any)) != 0 || m["ok"] != true {
		t.Errorf("no windows is an empty object: %v", m["windows"])
	}
}

func TestDataBlock(t *testing.T) {
	sample := fixture(t, "api-sample")
	tests := []struct {
		name string
		res  usage.Result
		want string
	}{
		{"fresh", usage.Result{Data: sample}, `{"source":"api","age_seconds":0,"stale":false,"error":null,"auth_error":false,"warning":null}`},
		{"cache", usage.Result{Data: sample, Age: 30, Cached: true, Warn: "old token"}, `{"source":"cache","age_seconds":30,"stale":false,"error":null,"auth_error":false,"warning":"old token"}`},
		{"stale", usage.Result{Data: sample, Age: 300, Cached: true, Stale: true, Err: "HTTP 401", Auth: true}, `{"source":"cache","age_seconds":300,"stale":true,"error":"HTTP 401","auth_error":true,"warning":null}`},
		{"file", usage.Result{Data: sample, Age: -1, From: "x.json"}, `{"source":"file","age_seconds":null,"stale":false,"error":null,"auth_error":false,"warning":null}`},
	}
	for _, tt := range tests {
		got, err := json.Marshal(build(t, tt.res).Data)
		if err != nil || string(got) != tt.want {
			t.Errorf("%s: %s (%v), want %s", tt.name, got, err, tt.want)
		}
	}
}

// Every number in the report equals the one the text view and the GUI are built from.
func TestMatchesPaceRows(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("..", "..", "testdata", "fixtures", "*.json"))
	if len(files) == 0 {
		t.Fatal("no fixtures")
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		data := fixture(t, name)
		snap, err := usage.Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		rows := pace.Rows(snap.Windows, at.Unix(), 5)
		r := build(t, usage.Result{Data: data, Age: -1})
		if len(r.Windows) != len(rows) || r.WeeklyAhead != pace.WeeklyAhead(rows) || r.ExtraUsage.Enabled != snap.Extra.Enabled ||
			(r.ExtraUsage.UtilizationPercent != nil) != snap.Extra.HasUtilization {
			t.Fatalf("%s: %+v", name, r)
		}
		for _, row := range rows {
			w := r.Windows[row.Key]
			if math.Round(w.UsedPercent*100) != float64(row.UsedBP) || math.Round(w.LeftPercent*100) != float64(10000-row.UsedBP) ||
				w.Status != string(row.Class) || w.Label != row.Label || strconv.FormatFloat(w.FlatBudgetPercent, 'f', 1, 64) != row.Flat {
				t.Errorf("%s %s: %+v vs %+v", name, row.Key, w, row)
			}
			if row.Class == pace.Idle {
				continue
			}
			if math.Round(*w.PacePercent*100) != float64(row.ExpBP) || *w.DeltaPoints != row.Delta || *w.ResetsInSeconds != row.Left ||
				strconv.FormatFloat(*w.BudgetPercent, 'f', 1, 64) != row.Budget {
				t.Errorf("%s %s: %+v vs %+v", name, row.Key, w, row)
			}
			if (w.ProjectedPercentAtReset == nil) != (row.Proj < 0) || (w.LimitInSeconds == nil) != (row.Hit < 0) {
				t.Errorf("%s %s projection: %+v vs %+v", name, row.Key, w, row)
			}
		}
	}
}

func TestRawKeepsUnknownFields(t *testing.T) {
	in := []byte("  {\"seven_day\":{\"utilization\":1,\"resets_at\":null},\"new_field\":{\"note\":\"<a&b>\"}}\n")
	out, err := Encode(build(t, usage.Result{Data: in}))
	if err != nil || !strings.Contains(string(out), `"note": "<a&b>"`) {
		t.Errorf("raw must keep unknown fields unescaped: %v\n%s", err, out)
	}
}

func TestInvalidInputAndHugeBand(t *testing.T) {
	if _, err := Build(usage.Result{Data: []byte("{")}, at, 5, "v"); err != usage.ErrInvalidJSON {
		t.Errorf("err = %v", err)
	}
	r, err := Build(usage.Result{Data: fixture(t, "api-sample")}, at, math.Inf(1), "v")
	if err != nil {
		t.Fatal(err)
	}
	asMap(t, r) // JSON has no infinity
	if _, err := Encode(func() {}); err == nil {
		t.Error("an unencodable value is an error")
	}
}

func TestFail(t *testing.T) {
	m := asMap(t, Fail("HTTP 401", true, at, "v1"))
	want := map[string]any{"schema": 1.0, "ok": false, "version": "v1", "generated_at": "2026-09-11T11:30:00Z", "error": "HTTP 401", "auth_error": true}
	if len(m) != len(want) {
		t.Fatalf("%v", m)
	}
	for k, v := range want {
		if m[k] != v {
			t.Errorf("%s = %v, want %v", k, m[k], v)
		}
	}
}

// FuzzReport: any input gives a clean error or valid JSON, never a panic.
func FuzzReport(f *testing.F) {
	for _, s := range []string{`{}`, `[]`, `{"seven_day":{"utilization":1e308,"resets_at":99999999999999}}`,
		`{"seven_day_x":{"utilization":-5}}`, `{"extra_usage":{"is_enabled":true,"utilization":1e308}}`, `{"rate_limits":{}}`} {
		f.Add([]byte(s), int64(1789126200), 5.0)
	}
	f.Fuzz(func(t *testing.T, data []byte, now int64, band float64) {
		if band < 0 || math.IsNaN(band) { // the command line only accepts digits
			return
		}
		r, err := Build(usage.Result{Data: data}, time.Unix(now%1e11, 0), band, "v")
		if err != nil {
			return
		}
		out, err := Encode(r)
		if err != nil || !json.Valid(out) {
			t.Fatalf("encode %q: %v", data, err)
		}
	})
}
