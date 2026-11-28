// Package report is pacenotch's machine-readable view: every metric it has, as one JSON
// object. `pacenotch --json` prints it and the local port serves it. It computes nothing of
// its own: the numbers come from the pace package, so they match the text view and the GUI.
//
// Compatibility: within one Schema number, fields may be added, never renamed, removed or
// given another type. Unknown values are null.
package report

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"time"

	"github.com/carlok/pacenotch/internal/pace"
	"github.com/carlok/pacenotch/internal/usage"
)

// Schema is the version of the JSON format.
const Schema = 1

// Data says where the numbers come from and how fresh they are.
type Data struct {
	Source     string  `json:"source"`      // "api", "cache" or "file"
	AgeSeconds *int64  `json:"age_seconds"` // null for a file
	Stale      bool    `json:"stale"`       // the fetch failed and this is the cached copy
	Error      *string `json:"error"`       // why it is stale
	AuthError  bool    `json:"auth_error"`
	Warning    *string `json:"warning"` // e.g. an expired token
}

// Window is one usage window against its linear pace. The pointers are null for an idle
// window, and the projection ones also when there is nothing to project.
type Window struct {
	Label                   string   `json:"label"`
	Short                   string   `json:"short"`
	WindowSeconds           int64    `json:"window_seconds"`
	Status                  string   `json:"status"` // "ahead", "on", "under" or "idle"
	StatusText              string   `json:"status_text"`
	UsedPercent             float64  `json:"used_percent"`
	LeftPercent             float64  `json:"left_percent"`
	PacePercent             *float64 `json:"pace_percent"` // where the notch is
	DeltaPoints             *int     `json:"delta_points"` // used minus pace, rounded
	ResetsAt                *string  `json:"resets_at"`
	ResetsInSeconds         *int64   `json:"resets_in_seconds"`
	BudgetPercent           *float64 `json:"budget_percent"` // per BudgetPer, until the reset
	FlatBudgetPercent       float64  `json:"flat_budget_percent"`
	BudgetPer               string   `json:"budget_per"` // "hour" or "day"
	ProjectedPercentAtReset *int     `json:"projected_percent_at_reset"`
	LimitInSeconds          *int64   `json:"limit_in_seconds"` // when the limit is hit at this rate
	LimitBeforeReset        bool     `json:"limit_before_reset"`
}

// ExtraUsage is the extra-usage block.
type ExtraUsage struct {
	Enabled            bool     `json:"enabled"`
	UtilizationPercent *float64 `json:"utilization_percent"`
}

// Report is the whole answer when there are numbers to show.
type Report struct {
	Schema      int     `json:"schema"`
	OK          bool    `json:"ok"`
	Version     string  `json:"version"`
	GeneratedAt string  `json:"generated_at"`
	Data        Data    `json:"data"`
	BandPoints  float64 `json:"band_points"`
	WeeklyAhead bool    `json:"weekly_ahead"`
	// Windows is keyed by the window's name ("five_hour", "seven_day", ...). A window the
	// data does not have is absent: Ultra accounts have no "five_hour".
	Windows    map[string]Window `json:"windows"`
	ExtraUsage ExtraUsage        `json:"extra_usage"`
	// Raw is the response (or --from file) as read, with the fields pacenotch ignores.
	Raw json.RawMessage `json:"raw"`
}

// Failure is the answer when there is nothing to show.
type Failure struct {
	Schema      int    `json:"schema"`
	OK          bool   `json:"ok"` // always false
	Version     string `json:"version"`
	GeneratedAt string `json:"generated_at"`
	Error       string `json:"error"`
	AuthError   bool   `json:"auth_error"`
}

// Build reports a load result as of time at, with the given "on pace" band. The only error
// is data that is not valid JSON.
func Build(res usage.Result, at time.Time, band float64, version string) (Report, error) {
	snap, err := usage.Parse(res.Data)
	if err != nil {
		return Report{}, err
	}
	rows := pace.Rows(snap.Windows, at.Unix(), band)
	r := Report{
		Schema: Schema, OK: true, Version: version, GeneratedAt: stamp(at.Unix()),
		Data:        data(res),
		BandPoints:  math.Min(band, 1e9), // JSON has no infinity
		WeeklyAhead: pace.WeeklyAhead(rows),
		Windows:     make(map[string]Window, len(rows)),
		ExtraUsage:  ExtraUsage{Enabled: snap.Extra.Enabled},
		Raw:         json.RawMessage(bytes.TrimSpace(res.Data)),
	}
	if snap.Extra.HasUtilization {
		r.ExtraUsage.UtilizationPercent = &snap.Extra.Utilization
	}
	for _, row := range rows {
		r.Windows[row.Key] = window(row, at.Unix())
	}
	return r, nil
}

// Fail reports why there is nothing to show.
func Fail(msg string, auth bool, at time.Time, version string) Failure {
	return Failure{Schema: Schema, Version: version, GeneratedAt: stamp(at.Unix()), Error: msg, AuthError: auth}
}

// Encode renders a Report or a Failure as indented JSON ending with a newline.
func Encode(v any) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func data(res usage.Result) Data {
	d := Data{Source: "api", Stale: res.Stale, AuthError: res.Auth, Error: text(res.Err), Warning: text(res.Warn)}
	switch {
	case res.Age < 0:
		d.Source = "file"
		return d
	case res.Cached:
		d.Source = "cache"
	}
	d.AgeSeconds = &res.Age
	return d
}

func window(row pace.Row, now int64) Window {
	_, word := pace.Status(row.Class)
	w := Window{
		Label: row.Label, Short: row.Short, WindowSeconds: row.Window,
		Status: string(row.Class), StatusText: word,
		UsedPercent: float64(row.UsedBP) / 100, LeftPercent: float64(10000-row.UsedBP) / 100,
		FlatBudgetPercent: decimal(row.Flat), BudgetPer: "day",
	}
	if row.Unit == "h" {
		w.BudgetPer = "hour"
	}
	if row.Class == pace.Idle {
		return w
	}
	expected, delta, left := float64(row.ExpBP)/100, row.Delta, row.Left
	reset, budget := stamp(now+left), decimal(row.Budget)
	w.PacePercent, w.DeltaPoints, w.ResetsInSeconds, w.ResetsAt, w.BudgetPercent = &expected, &delta, &left, &reset, &budget
	if row.Proj >= 0 {
		projected := row.Proj
		w.ProjectedPercentAtReset = &projected
	}
	if row.Hit >= 0 {
		hit := row.Hit
		w.LimitInSeconds, w.LimitBeforeReset = &hit, hit < left
	}
	return w
}

// decimal reads back a number pace formatted, so the JSON shows the same digits as the
// screen. pace only formats finite numbers.
func decimal(s string) float64 {
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

func stamp(unix int64) string { return time.Unix(unix, 0).UTC().Format(time.RFC3339) }

func text(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
