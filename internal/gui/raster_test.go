package gui

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/carlok/pacenotch/internal/history"
	"github.com/carlok/pacenotch/internal/pace"
)

var themes = map[string]BarTheme{
	"dark": DarkBars(), "light": LightBars(), "tray-dark": TrayBars(true), "tray-light": TrayBars(false),
}

// The tray's on-pace fill must read as yellow at menu bar size, not as the amber that
// looks like the ahead red there.
func TestTrayOnPaceIsYellow(t *testing.T) {
	for _, dark := range []bool{true, false} {
		c := TrayBars(dark).Fill[pace.On]
		if 4*int(c.G) < 3*int(c.R) || c.B > 0x40 {
			t.Errorf("dark=%v: on-pace fill %02X%02X%02X is not yellow", dark, c.R, c.G, c.B)
		}
	}
	if LightBars().Fill[pace.On] == TrayBars(false).Fill[pace.On] {
		t.Error("the tray palette must not change the window palette")
	}
}

func TestPalettes(t *testing.T) {
	for name, th := range themes {
		if c := Contrast(th.Notch, th.Track); c < MinContrast {
			t.Errorf("%s: notch/track contrast %.2f", name, c)
		}
		if c := Contrast(th.Notch, th.Gap); c < MinContrast {
			t.Errorf("%s: notch/gap contrast %.2f", name, c)
		}
		for cls, fill := range th.Fill {
			// either the notch stands out from the fill, or the gap drawn between them does
			if Contrast(th.Notch, fill) < MinContrast && Contrast(th.Gap, fill) < MinContrast {
				t.Errorf("%s %s: neither the notch nor the gap contrasts with the fill", name, cls)
			}
			if fill == th.Notch || fill == th.Track {
				t.Errorf("%s %s: fill color collides", name, cls)
			}
		}
	}
	if Bars(true).Dark != true || Bars(false).Dark != false {
		t.Error("Bars(dark)")
	}
	if c := Contrast(rgb(0xFFFFFF), rgb(0x000000)); math.Abs(c-21) > 1e-9 {
		t.Errorf("white/black contrast %v", c)
	}
	if c := Contrast(rgb(0x777777), rgb(0x777777)); c != 1 {
		t.Errorf("same color contrast %v", c)
	}
}

// checkBar verifies an active bar drawn into r: the notch is vertical (full height, narrower
// than tall), at least 1 px wide, at the pace position, and every pixel beside it contrasts
// with it; the fill edge and the empty part have the right colors.
func checkBar(t *testing.T, img *image.NRGBA, r image.Rectangle, row pace.Row, th BarTheme) {
	t.Helper()
	w, h := r.Dx(), r.Dy()
	nw, nx := NotchWidth(h), NotchX(w, h, row.ExpBP)
	midY := r.Min.Y + h/2
	if nw < 1 || nw >= h {
		t.Fatalf("notch %d px wide in a %d px bar is not a vertical line", nw, h)
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := nx; x < nx+nw; x++ {
			if got := img.NRGBAAt(r.Min.X+x, y); got != th.Notch {
				t.Fatalf("h=%d %+v: pixel (%d,%d) = %v, want notch", h, row, x, y-r.Min.Y, got)
			}
		}
	}
	if center, want := float64(nx)+float64(nw)/2, float64(w*row.ExpBP)/10000; math.Abs(center-want) > float64(nw) {
		t.Fatalf("h=%d %+v: notch center %.1f, pace at %.1f", h, row, center, want)
	}
	for _, x := range []int{nx - 1, nx + nw} {
		if x < 0 || x >= w {
			continue
		}
		if c := Contrast(img.NRGBAAt(r.Min.X+x, midY), th.Notch); c < MinContrast {
			t.Fatalf("h=%d %+v: neighbour at %d contrast %.2f", h, row, x, c)
		}
	}
	fillW := (w*row.UsedBP + 5000) / 10000
	near := func(x int) bool { return x >= nx-1 && x <= nx+nw }
	if fillW >= 1 && !near(fillW-1) {
		if got := img.NRGBAAt(r.Min.X+fillW-1, midY); got != th.Fill[row.Class] {
			t.Fatalf("h=%d %+v: fill edge %v", h, row, got)
		}
	}
	if fillW < w && !near(fillW) {
		if got := img.NRGBAAt(r.Min.X+fillW, midY); got != th.Track {
			t.Fatalf("h=%d %+v: empty part %v", h, row, got)
		}
	}
}

func TestDrawBar(t *testing.T) {
	cases := []struct{ ubp, ebp int }{
		{7200, 6339}, {7200, 3000}, {3300, 5000}, {0, 0}, {10000, 10000}, {5000, 5000}, {100, 9999}, {10000, 0}, {2000, 8000},
	}
	for name, th := range themes {
		for _, h := range []int{16, 22, 32, 44} {
			for _, cls := range []pace.Class{pace.Ahead, pace.On, pace.Under} {
				for _, c := range cases {
					w := 4 * h
					img := image.NewNRGBA(image.Rect(0, 0, w+10, h+4))
					r := image.Rect(5, 2, 5+w, 2+h)
					row := pace.Row{Class: cls, UsedBP: c.ubp, ExpBP: c.ebp}
					DrawBar(img, r, row, th)
					t.Run("", func(t *testing.T) { checkBar(t, img, r, row, th) })
					if img.NRGBAAt(4, 2+h/2) != (color.NRGBA{}) || img.NRGBAAt(5+w, 2+h/2) != (color.NRGBA{}) {
						t.Fatalf("%s: drew outside the rectangle", name)
					}
				}
			}
		}
	}
}

func TestDrawBarIdleAndEdgeCases(t *testing.T) {
	th := DarkBars()
	img := image.NewNRGBA(image.Rect(0, 0, 100, 24))
	DrawBar(img, img.Bounds(), pace.Row{Class: pace.Idle, UsedBP: 2500, ExpBP: -1}, th)
	track := 24 / 6
	for x := 0; x < 100; x++ {
		for y := 0; y < 24; y++ {
			if img.NRGBAAt(x, y) == th.Notch {
				t.Fatal("idle bars have no notch")
			}
		}
	}
	if img.NRGBAAt(10, 12) != th.Fill[pace.Idle] || img.NRGBAAt(99, 12) != th.IdleEdge ||
		img.NRGBAAt(60, track) != th.IdleEdge || img.NRGBAAt(60, 12) != (color.NRGBA{}) {
		t.Error("idle bars are hollow with an idle fill")
	}

	img = image.NewNRGBA(image.Rect(0, 0, 50, 10))
	DrawBar(img, img.Bounds(), pace.Row{Class: pace.On, UsedBP: 5000, ExpBP: -1}, th)
	for x := 0; x < 50; x++ {
		if img.NRGBAAt(x, 0) == th.Notch {
			t.Fatal("no notch without a pace")
		}
	}
	DrawBar(img, image.Rectangle{}, pace.Row{Class: pace.On}, th)                                       // empty: no-op
	DrawBar(img, image.Rect(40, 5, 80, 20), pace.Row{Class: pace.Ahead, UsedBP: 9000, ExpBP: 9000}, th) // clipped
	if NotchX(3, 32, 10000) != 0 || NotchX(1, 8, 5000) != 0 {
		t.Error("the notch must stay inside tiny bars")
	}
}

func TestChartScale(t *testing.T) {
	tests := []struct {
		s    history.Series
		band float64
		want float64
	}{
		{history.Series{}, 5, 10},                       // twice the band
		{history.Series{}, 2, 5},                        // the smallest scale
		{history.Series{Peak: 12, Low: -3}, 5, 15},      // the peak decides
		{history.Series{Peak: 4, Low: -21}, 5, 30},      // so does the low
		{history.Series{Peak: 100, Low: 0}, 5, 100},     // at the top step
		{history.Series{Peak: 400, Low: -2000}, 5, 100}, // beyond: clipped at 100
		{history.Series{Peak: 0, Low: 0}, 50, 100},      // a huge band
		{history.Series{Peak: 10, Low: -10}, 5, 10},     // exactly on a step
		{history.Series{Peak: 10.01, Low: -10}, 5, 15},  // just over it
	}
	for _, tt := range tests {
		if got := ChartScale(tt.s, tt.band); got != tt.want {
			t.Errorf("%+v band %v: scale %v, want %v", tt.s, tt.band, got, tt.want)
		}
	}
}

func chartSeries() history.Series {
	return history.Series{Start: 0, End: 1000, Peak: 20, Low: -20, Points: []history.Point{
		{T: 0, Delta: 0}, {T: 250, Delta: 20}, {T: 500, Delta: -20}, {T: 750, Delta: 0},
	}}
}

func TestDrawChart(t *testing.T) {
	th := DarkBars()
	const w, h = 200, 41 // mid row 20, 19 rows each way
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	row := pace.Row{ExpBP: 7500}
	DrawChart(img, img.Bounds(), chartSeries(), row, 5, th)
	mid := h / 2
	at := func(x, y int) color.NRGBA { return img.NRGBAAt(x, y) }
	clear := color.NRGBA{}

	// scale is 20 points over 19 rows; the band (5 points) is 5 rows each way
	if at(180, mid-4) != th.Track || at(180, mid+4) != th.Track || at(180, mid-7) != clear || at(180, mid+7) != clear {
		t.Errorf("the band: %v %v %v %v", at(180, mid-4), at(180, mid+4), at(180, mid-7), at(180, mid+7))
	}
	// the zero line runs the whole width, over the columns
	for _, x := range []int{0, 60, 100, 149, 199} {
		if x != 150 && at(x, mid) != th.Dim && at(x, mid) != th.Notch {
			t.Errorf("zero line at x=%d: %v", x, at(x, mid))
		}
	}
	// ahead: +20 at t=250 (x=50), drawn up from the zero line in the "ahead" color, nothing below
	if at(50, mid-10) != th.Fill[pace.Ahead] || at(50, mid-19) != th.Fill[pace.Ahead] || at(50, mid+3) == th.Fill[pace.Ahead] {
		t.Errorf("ahead column: %v %v", at(50, mid-10), at(50, mid+3))
	}
	// under: -20 at t=500 (x=100), drawn down in the "under" color
	if at(100, mid+10) != th.Fill[pace.Under] || at(100, mid+19) != th.Fill[pace.Under] || at(100, mid-10) == th.Fill[pace.Under] {
		t.Errorf("under column: %v", at(100, mid+10))
	}
	// within the band the column has the on-pace color: x=10 is t=52.5, delta +4.2
	if at(10, mid-2) != th.Fill[pace.On] {
		t.Errorf("on-pace column: %v", at(10, mid-2))
	}
	// the "now" line is at the elapsed fraction, full height; after it there is nothing
	for y := 0; y < h; y++ {
		if at(150, y) != th.Notch {
			t.Fatalf("now line at y=%d: %v", y, at(150, y))
		}
	}
	if at(170, mid-10) != clear || at(170, mid+10) != clear {
		t.Error("nothing is drawn after now")
	}
	// the chart never paints outside its rectangle
	big := image.NewNRGBA(image.Rect(0, 0, w+20, h+20))
	r := image.Rect(10, 10, 10+w, 10+h)
	DrawChart(big, r, chartSeries(), row, 5, th)
	for _, p := range []image.Point{{9, 20}, {10 + w, 20}, {50, 9}, {50, 10 + h}} {
		if big.NRGBAAt(p.X, p.Y) != clear {
			t.Errorf("painted outside at %v", p)
		}
	}
}

func TestDrawChartWithoutData(t *testing.T) {
	th := LightBars()
	img := image.NewNRGBA(image.Rect(0, 0, 120, 25))
	DrawChart(img, img.Bounds(), history.Series{}, pace.Row{ExpBP: -1}, 5, th)
	seen := map[color.NRGBA]int{}
	for y := 0; y < 25; y++ {
		for x := 0; x < 120; x++ {
			seen[img.NRGBAAt(x, y)]++
		}
	}
	if seen[th.Fill[pace.Ahead]]+seen[th.Fill[pace.Under]]+seen[th.Fill[pace.On]]+seen[th.Notch] != 0 || seen[th.Dim] != 120 || seen[th.Track] == 0 {
		t.Errorf("only the band and the zero line: %v", seen)
	}
	// a one-point series draws at most a column, and degenerate ones draw nothing more
	for _, s := range []history.Series{
		{Start: 0, End: 100, Points: []history.Point{{T: 50, Delta: 9}}},
		{Start: 100, End: 100, Points: []history.Point{{T: 100, Delta: 9}}}, // zero length window
		{Start: 0, End: 100, Points: []history.Point{{T: 50, Delta: 9}, {T: 50, Delta: -9}, {T: 60, Delta: 1e300}}},
	} {
		DrawChart(image.NewNRGBA(image.Rect(0, 0, 60, 20)), image.Rect(0, 0, 60, 20), s, pace.Row{ExpBP: 5000}, 5, th)
	}
	// tiny and empty rectangles must not panic
	for _, r := range []image.Rectangle{image.Rect(0, 0, 1, 1), image.Rect(0, 0, 3, 2), image.Rect(0, 0, 0, 0), image.Rect(5, 5, 5, 9)} {
		DrawChart(image.NewNRGBA(image.Rect(0, 0, 10, 10)), r, chartSeries(), pace.Row{ExpBP: 9999}, 5, th)
	}
}

// The "now" line of a chart must be under the notch of the bar above it, at any width.
func TestChartNowLineIsUnderTheNotch(t *testing.T) {
	th := DarkBars()
	for _, w := range []int{80, 160, 333, 600} {
		for _, exp := range []int{0, 1, 2500, 5000, 6339, 9999, 10000} {
			bar := image.NewNRGBA(image.Rect(0, 0, w, 22))
			DrawBar(bar, bar.Bounds(), pace.Row{Class: pace.On, UsedBP: 3000, ExpBP: exp}, th)
			chart := image.NewNRGBA(image.Rect(0, 0, w, 40))
			DrawChart(chart, chart.Bounds(), chartSeries(), pace.Row{ExpBP: exp}, 5, th)
			notch := -1
			for x := 0; x < w; x++ {
				if bar.NRGBAAt(x, 1) == th.Notch {
					notch = x
					break
				}
			}
			line := -1
			for x := 0; x < w; x++ {
				if chart.NRGBAAt(x, 1) == th.Notch {
					line = x
					break
				}
			}
			if line < notch || line > notch+NotchWidth(22) {
				t.Errorf("w=%d exp=%d: notch at %d (width %d), chart line at %d", w, exp, notch, NotchWidth(22), line)
			}
		}
	}
}
