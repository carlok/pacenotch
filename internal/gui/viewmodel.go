package gui

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/carlok/pacenotch/internal/history"
	"github.com/carlok/pacenotch/internal/pace"
	"github.com/carlok/pacenotch/internal/tui"
	"github.com/carlok/pacenotch/internal/usage"
)

// Tone is how a line of text is emphasized.
type Tone int

const (
	ToneNormal Tone = iota
	ToneDim
	ToneWarn  // yellow
	ToneAlert // red
)

// RowView is one window as the GUI shows it.
type RowView struct {
	Row        pace.Row
	Title      string // "7d all models"
	Short      string // "7d"
	Compact    string // compact window line after the bar: "72%/63% +9 ▲"
	Status     string // "72% used  pace 63%  (+9)  ▲ slow down"
	Resets     string // "resets in 2d 13h"
	Budget     string // "budget 10.9%/day for 2d 13h (flat pace 14.3%/day)"
	Projection string // "at this rate: limit in 1d 17h, 20h 4m before reset"
	ProjTone   Tone
	Menu       string // tray menu line: "7d  72% / pace 63%  ▲ slow down  · resets 2d 13h"
	ChartNote  string // under the chart: "Δ vs pace: now +9, peak +14, low -17"
}

// View is everything the window and the tray show for one moment.
type View struct {
	Header      string // "data 42s old", "STALE 5m old: reason", "from FILE", or the error
	HeaderTone  Tone
	Updated     string // "Fri 11 Sep 11:30"
	Error       string // set when there is nothing to show
	Stale       bool
	AuthError   bool
	NoWindows   bool
	NoSession   bool // windows exist but no 5-hour one: Ultra accounts have none
	Rows        []RowView
	Charts      map[string]history.Series // the delta chart of each active window, by key
	Extra       string
	Warn        string
	WeeklyAhead bool
}

// IconState is the tray badge for this view.
func (v View) IconState() IconState {
	return IconState{Stale: v.Stale || v.Error != "", AuthError: v.AuthError}
}

// PaceRows returns the rows for the tray icon.
func (v View) PaceRows() []pace.Row {
	rows := make([]pace.Row, len(v.Rows))
	for i, r := range v.Rows {
		rows[i] = r.Row
	}
	return rows
}

// Texts for the windows the data does not have.
const (
	// NoSessionText explains a missing 5-hour window: Ultra accounts have none. It says
	// "reported" so a gap in the data for another plan is not stated as a fact about the plan.
	NoSessionText    = "5h  no 5-hour limit reported (Ultra plans have none)"
	NoSessionCompact = "none"
	NoWindowsText    = "no usage windows in response (not a Pro, Max or Ultra plan, or no activity yet)"
)

// Loading is the view before the first load finishes.
var Loading = View{Header: "loading…", HeaderTone: ToneDim}

// BuildView turns a load result into a view at time now.
func BuildView(res usage.Result, loadErr error, now time.Time, band float64) View {
	v := View{Updated: now.Format("Mon 02 Jan 15:04"), Warn: res.Warn}
	if loadErr != nil {
		var le *usage.LoadError
		v.AuthError = errors.As(loadErr, &le) && le.Auth
		v.Error, v.Header, v.HeaderTone = loadErr.Error(), "no data: "+loadErr.Error(), ToneWarn
		return v
	}
	v.Stale, v.AuthError = res.Stale, res.Stale && res.Auth
	switch {
	case res.Age < 0:
		v.Header, v.HeaderTone = "from "+res.From, ToneDim
	case res.Stale:
		v.Header, v.HeaderTone = "STALE "+pace.Duration(res.Age)+" old: "+res.Err, ToneWarn
	default:
		v.Header, v.HeaderTone = "data "+age(res.Age)+" old", ToneDim
	}
	snap, err := usage.Parse(res.Data)
	if err != nil {
		v.Error, v.HeaderTone = err.Error(), ToneWarn
		return v
	}
	rows := pace.Rows(snap.Windows, now.Unix(), band)
	v.NoWindows, v.WeeklyAhead, v.Extra = len(rows) == 0, pace.WeeklyAhead(rows), pace.ExtraFooter(snap.Extra)
	v.NoSession = len(rows) > 0 && !hasKey(rows, "five_hour")
	for _, r := range rows {
		v.Rows = append(v.Rows, rowView(r))
	}
	return v
}

// Charter yields the delta series of a window; *history.Recorder is one.
type Charter interface {
	Series(key string, window, now int64, live float64) history.Series
}

// AttachCharts adds the delta chart of every active window. An idle window has no pace to
// compare with, so it gets none.
func (v *View) AttachCharts(c Charter, now time.Time) {
	v.Charts = map[string]history.Series{}
	for i, r := range v.Rows {
		if r.Row.Class == pace.Idle {
			continue
		}
		s := c.Series(r.Row.Key, r.Row.Window, now.Unix(), float64(r.Row.UsedBP)/100)
		v.Charts[r.Row.Key] = s
		v.Rows[i].ChartNote = history.Describe(s, r.Row.Delta)
	}
}

func hasKey(rows []pace.Row, key string) bool {
	return slices.ContainsFunc(rows, func(r pace.Row) bool { return r.Key == key })
}

func age(s int64) string {
	if s < 60 {
		return strconv.FormatInt(s, 10) + "s"
	}
	return pace.Duration(s)
}

func rowView(r pace.Row) RowView {
	glyph, word := pace.Status(r.Class)
	rv := RowView{Row: r, Title: r.Label, Short: r.Short, ProjTone: ToneDim}
	if r.Class == pace.Idle {
		rv.Compact = fmt.Sprintf("%d%% idle %s", r.Used, glyph)
		rv.Status = fmt.Sprintf("%d%% used  %s %s", r.Used, glyph, word)
		rv.Resets = "starts with your next message"
		rv.Budget = "full budget available, no active window"
		rv.Menu = fmt.Sprintf("%s  %d%%  %s %s", r.Short, r.Used, glyph, word)
		return rv
	}
	sd := strconv.Itoa(r.Delta)
	if r.Delta > 0 {
		sd = "+" + sd
	}
	left := pace.Duration(r.Left)
	rv.Compact = fmt.Sprintf("%d%%/%d%% %s %s", r.Used, r.Exp, sd, glyph)
	rv.Status = fmt.Sprintf("%d%% used  pace %d%%  (%s)  %s %s", r.Used, r.Exp, sd, glyph, word)
	rv.Resets = "resets in " + left
	rv.Budget = fmt.Sprintf("budget %s%%/%s for %s (flat pace %s%%/%s)", r.Budget, r.Unit, left, r.Flat, r.Unit)
	switch {
	case r.Hit >= 0 && r.Hit < r.Left:
		rv.Projection = fmt.Sprintf("at this rate: limit in %s, %s before reset", pace.Duration(r.Hit), pace.Duration(r.Left-r.Hit))
		rv.ProjTone = ToneWarn
		if r.Class == pace.Ahead {
			rv.ProjTone = ToneAlert
		}
	case r.Proj >= 0:
		rv.Projection = fmt.Sprintf("at this rate: ~%d%% at reset", r.Proj)
	default:
		rv.Projection = "too early in the window to project"
	}
	rv.Menu = fmt.Sprintf("%s  %d%% / pace %d%%  %s %s  · resets %s", r.Short, r.Used, r.Exp, glyph, word, left)
	return rv
}

// NotifyText is the notification sent when "7d all models" goes ahead of pace.
const NotifyText = "7d all models is ahead of pace: slow down"

// AheadNotifier reports each change of "7d all models" into the ahead state, once.
// Views without data leave the state alone, so an outage does not re-trigger it.
type AheadNotifier struct {
	mu  sync.Mutex
	was bool
}

// Update returns true when v is ahead and the previous view with data was not.
func (n *AheadNotifier) Update(v View) bool {
	if v.Error != "" {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	fire := v.WeeklyAhead && !n.was
	n.was = v.WeeklyAhead
	return fire
}

// ParseArgs accepts the GUI flags -b, -c, --ttl, --from and --no-tray. -b, --ttl, -c and
// --no-tray override the saved settings for this session only.
func ParseArgs(args []string) (tui.Options, Overrides, error) {
	var ov Overrides
	var rest []string
	for _, a := range args {
		if a == "--no-tray" {
			ov.NoTray = true
		} else {
			rest = append(rest, a)
		}
	}
	args = rest
	o, err := tui.ParseArgs(args, DefaultSettings().TTL)
	if err != nil {
		return o, ov, err
	}
	def, _ := tui.ParseArgs(nil, DefaultSettings().TTL)
	if o.Help {
		return o, ov, nil
	}
	if o.Watch != def.Watch || o.Interval != def.Interval || o.Width != def.Width ||
		o.Raw != def.Raw || o.JSON != def.JSON || o.RefreshToken != def.RefreshToken ||
		o.Color != def.Color || o.ASCII != def.ASCII || o.Version != def.Version {
		return o, ov, errors.New("the GUI accepts only -b, -c, --ttl, --from and --no-tray")
	}
	if flagGiven(args, "-b", "--band") {
		band := o.Band
		ov.Band = &band
	}
	if flagGiven(args, "--ttl") {
		ttl := o.TTL
		ov.TTL = &ttl
	}
	ov.Compact = o.Compact
	if err := DefaultSettings().With(ov).Validate(); err != nil {
		return o, Overrides{}, err
	}
	return o, ov, nil
}

func flagGiven(args []string, names ...string) bool {
	for _, a := range args {
		name, _, _ := strings.Cut(a, "=")
		if slices.Contains(names, name) {
			return true
		}
	}
	return false
}

// Help is the `pacenotch gui -h` text.
const Help = `pacenotch gui: tray icon and window with the vertical pace notch

  -b N         "on pace" band in points, for this session (default: Settings, 5)
  -c           compact window, for this session (default: Settings)
  --ttl SECS   cache time before fetching again, for this session (default: Settings, 180)
  --from FILE  read JSON from FILE instead of the API
  --no-tray    no icon in the menu bar or tray this session; closing the window then quits

Everything else, and the saved defaults, is in the Settings window.
`
