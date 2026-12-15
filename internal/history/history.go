// Package history records the usage numbers over time and turns the samples of the current
// window into a series of deltas (used minus pace) for the charts under the bars.
//
// The usage endpoint only ever returns the current numbers, so the history is whatever
// pacenotch saw while it ran: it starts the first time the app runs and builds up. A sample
// is one window's used percentage and reset time at the moment of a fetch. Only those are
// stored, one JSON object per line, in a file next to the usage cache. Nothing in it is
// secret, and the token never gets here.
package history

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/carlok/pacenotch/internal/pace"
	"github.com/carlok/pacenotch/internal/usage"
)

const (
	// Retention is how long samples are kept: a 7-day window and a day of margin.
	Retention = 8 * 24 * 3600
	// MinSpacing is the least time between two samples of one window; a faster refresh
	// interval would only make the file bigger, not the chart better.
	MinSpacing = 240
	// MaxSamples caps the file, whatever the refresh interval.
	MaxSamples = 20000

	pruneEvery = 24 * 3600
	// FileName is the history file inside pacenotch's cache folder.
	FileName = "history.jsonl"
)

// Sample is one window at one fetch.
type Sample struct {
	T     int64   `json:"t"` // Unix seconds when the data was fetched
	Key   string  `json:"k"` // "five_hour", "seven_day", ...
	Used  float64 `json:"u"` // percent
	Reset int64   `json:"r"` // Unix seconds when the window resets
}

func (s Sample) valid() bool {
	return s.T > 0 && s.Reset > 0 && s.Key != "" && pace.WindowLength(s.Key) != 0 &&
		!math.IsNaN(s.Used) && !math.IsInf(s.Used, 0)
}

// Files is the storage behind a Recorder. Each function is optional in tests.
type Files struct {
	Read    func() ([]byte, error) // the whole file; os.ErrNotExist means empty
	Append  func([]byte) error     // adds to the end
	Replace func([]byte) error     // swaps the whole content atomically
}

// DefaultPath is history.jsonl in the folder of the usage cache.
func DefaultPath() (string, error) {
	p, err := usage.DefaultCachePath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), FileName), nil
}

// OnDisk stores the history in a file only the user can read.
func OnDisk(path string) Files {
	return Files{
		Read: func() ([]byte, error) { return os.ReadFile(path) },
		Append: func(b []byte) error {
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return err
			}
			f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			_, werr := f.Write(b)
			if cerr := f.Close(); werr == nil {
				werr = cerr
			}
			return werr
		},
		Replace: func(b []byte) error {
			dir := filepath.Dir(path)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return err
			}
			tmp, err := os.CreateTemp(dir, ".history-*.jsonl")
			if err != nil {
				return err
			}
			name := tmp.Name()
			_, werr := tmp.Write(b)
			if cerr := tmp.Close(); werr == nil {
				werr = cerr
			}
			if werr == nil {
				werr = os.Chmod(name, 0o600)
			}
			if werr == nil {
				werr = os.Rename(name, path)
			}
			if werr != nil {
				os.Remove(name)
			}
			return werr
		},
	}
}

// Recorder keeps the samples in memory and in its file. It is safe for concurrent use.
type Recorder struct {
	files Files

	mu      sync.Mutex
	samples []Sample
	last    map[string]Sample // the newest sample of each window key
	pruned  int64
}

// Open loads the history, drops what is unreadable, old or repeated, and rewrites the file
// when it dropped anything.
func Open(files Files, now int64) *Recorder {
	r := &Recorder{files: files, last: map[string]Sample{}, pruned: now}
	var raw []byte
	if files.Read != nil {
		raw, _ = files.Read() // a missing or unreadable file is an empty history
	}
	lines, kept := 0, 0
	seen := map[sampleID]bool{}
	var all []Sample
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		lines++
		var s Sample
		if json.Unmarshal(line, &s) != nil || !s.valid() || s.T < now-Retention || seen[s.id()] {
			continue
		}
		seen[s.id()] = true
		all = append(all, s)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].T < all[j].T })
	if len(all) > MaxSamples {
		all = all[len(all)-MaxSamples:]
	}
	for _, s := range all {
		r.samples = append(r.samples, s)
		r.last[s.Key] = s
		kept++
	}
	if kept != lines {
		r.rewrite()
	}
	return r
}

type sampleID struct {
	key string
	t   int64
}

func (s Sample) id() sampleID { return sampleID{s.Key, s.T} }

// Observe records the windows of a load result. res.Age says when the data was fetched, so
// a response fetched by another pacenotch process and read from the shared cache is still
// recorded, once. Data read with --from, and windows without a reset (idle), are skipped.
func (r *Recorder) Observe(res usage.Result, now time.Time) {
	if res.Age < 0 || len(res.Data) == 0 {
		return
	}
	snap, err := usage.Parse(res.Data)
	if err != nil {
		return
	}
	t := now.Unix() - res.Age

	r.mu.Lock()
	defer r.mu.Unlock()
	var fresh []Sample
	for _, w := range snap.Windows {
		if !w.HasReset || pace.WindowLength(w.Key) == 0 || w.Reset > 1e15 || w.Reset < 0 {
			continue
		}
		s := Sample{T: t, Key: w.Key, Used: w.Used, Reset: int64(math.Round(w.Reset))}
		if s.valid() && r.accepts(s) {
			fresh = append(fresh, s)
			r.samples = append(r.samples, s)
			r.last[s.Key] = s
		}
	}
	if len(fresh) > 0 && r.files.Append != nil {
		var buf bytes.Buffer
		for _, s := range fresh {
			b, _ := json.Marshal(s) // plain fields: cannot fail
			buf.Write(b)
			buf.WriteByte('\n')
		}
		r.files.Append(buf.Bytes()) // the chart works this session even if the disk does not
	}
	if now.Unix()-r.pruned >= pruneEvery || len(r.samples) > MaxSamples {
		r.prune(now.Unix())
	}
}

// accepts: newer than what we have for the window, and not too soon after it unless the
// window itself changed (a new window's first sample is always worth keeping).
func (r *Recorder) accepts(s Sample) bool {
	prev, ok := r.last[s.Key]
	if !ok {
		return true
	}
	if s.T <= prev.T {
		return false
	}
	newWindow := absInt(s.Reset-prev.Reset) > Tolerance(pace.WindowLength(s.Key))
	return newWindow || s.T-prev.T >= MinSpacing
}

func (r *Recorder) prune(now int64) {
	r.pruned = now
	r.samples = slices.DeleteFunc(r.samples, func(s Sample) bool { return s.T < now-Retention })
	if len(r.samples) > MaxSamples {
		r.samples = slices.Clone(r.samples[len(r.samples)-MaxSamples:])
	}
	r.rewrite()
}

func (r *Recorder) rewrite() {
	if r.files.Replace == nil {
		return
	}
	var buf bytes.Buffer
	for _, s := range r.samples {
		b, _ := json.Marshal(s)
		buf.Write(b)
		buf.WriteByte('\n')
	}
	r.files.Replace(buf.Bytes())
}

// Len is the number of samples held.
func (r *Recorder) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.samples)
}

// Series is the delta series of key's current window as of now; live is the used percent
// now, or a negative number when unknown.
func (r *Recorder) Series(key string, window, now int64, live float64) Series {
	r.mu.Lock()
	samples := slices.Clone(r.samples)
	r.mu.Unlock()
	return Build(samples, key, window, now, live)
}

// Point is the delta (used minus pace, in points) at a time.
type Point struct {
	T     int64
	Delta float64
}

// Series is one window's deltas from its start towards its reset.
type Series struct {
	Start, End int64 // the window: start and reset, Unix seconds
	Points     []Point
	Peak, Low  float64 // the highest and lowest delta; both 0 when there are no points
}

// Empty reports whether there is nothing to draw.
func (s Series) Empty() bool { return len(s.Points) == 0 }

// Tolerance is how far two reset times may differ and still be the same window: the
// endpoint's resets_at moves by a few seconds from one fetch to the next.
func Tolerance(window int64) int64 { return max(120, window/200) }

// Build is the series for key's current window. The current window is the one of the
// newest sample; its samples are those whose reset is within Tolerance of it. When that
// window is already over, there is no series. The delta follows internal/pace: used minus
// the elapsed fraction of the window, in percent.
func Build(samples []Sample, key string, window, now int64, live float64) Series {
	var newest *Sample
	for i := range samples {
		if s := &samples[i]; s.Key == key && s.valid() && (newest == nil || s.T > newest.T) {
			newest = s
		}
	}
	if newest == nil || window <= 0 {
		return Series{}
	}
	tol := Tolerance(window)
	reset := newest.Reset
	if now > reset+tol {
		return Series{}
	}
	start := reset - window
	out := Series{Start: start, End: reset}
	for _, s := range samples {
		if s.Key == key && s.valid() && absInt(s.Reset-reset) <= tol && s.T >= start-tol {
			out.Points = append(out.Points, Point{s.T, delta(s.Used, s.T, start, window)})
		}
	}
	sort.SliceStable(out.Points, func(i, j int) bool { return out.Points[i].T < out.Points[j].T })
	if live >= 0 && !math.IsNaN(live) && !math.IsInf(live, 0) && now >= start {
		if n := len(out.Points); n == 0 || out.Points[n-1].T < now {
			out.Points = append(out.Points, Point{now, delta(live, now, start, window)})
		}
	}
	for i, p := range out.Points {
		if i == 0 || p.Delta > out.Peak {
			out.Peak = p.Delta
		}
		if i == 0 || p.Delta < out.Low {
			out.Low = p.Delta
		}
	}
	return out
}

// delta mirrors pace.row: explicit float64 conversions keep the compiler from fusing the
// arithmetic differently from there.
func delta(used float64, t, start, window int64) float64 {
	win := float64(window)
	el := math.Min(math.Max(float64(t-start), 0), win)
	exp := float64(el / win * 100)
	return float64(used - exp)
}

func absInt(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

// Describe is the chart's caption: where the delta is now, and its extremes.
func Describe(s Series, now int) string {
	if len(s.Points) < 2 {
		return "history starts now: the chart fills in as pacenotch keeps running"
	}
	return "Δ vs pace: now " + signed(now) + ", peak " + signed(roundInt(s.Peak)) + ", low " + signed(roundInt(s.Low))
}

func roundInt(x float64) int { return int(math.Round(math.Max(math.Min(x, 1e9), -1e9))) }

func signed(n int) string {
	switch {
	case n > 0:
		return "+" + strconv.Itoa(n)
	case n < 0:
		return "-" + strconv.Itoa(-n) // a plain hyphen, as in the bar's "(-3)"
	}
	return "0"
}
