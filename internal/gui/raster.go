package gui

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"github.com/carlok/pacenotch/internal/history"
	"github.com/carlok/pacenotch/internal/pace"
)

// NotchWidth is the notch width for a bar h pixels tall; never less than 1 px.
func NotchWidth(h int) int { return max(1, h/8) }

// NotchX is the notch's left column, relative to the bar's left edge, in a bar w×h pixels.
// The notch is centered on the pace position and kept inside the bar.
func NotchX(w, h, expBP int) int {
	nw := NotchWidth(h)
	return min(max(w*expBP/10000-nw/2, 0), max(w-nw, 0))
}

// DrawBar is the one bar rasterizer, used by the window bars and the tray icon. Bars are
// always horizontal: the track fills r minus a small vertical inset, the fill grows from
// the left to the used percentage, and the pace notch crosses the whole height of r
// vertically, so it stays taller than the bar. Where the notch does not contrast with its
// neighbour, a 1 px gap separates them. Idle rows are hollow and have no notch.
func DrawBar(img draw.Image, r image.Rectangle, row pace.Row, th BarTheme) {
	if r.Empty() {
		return
	}
	w, h := r.Dx(), r.Dy()
	inset := h / 6
	track := image.Rect(r.Min.X, r.Min.Y+inset, r.Max.X, r.Max.Y-inset)
	fillW := min(max((w*row.UsedBP+5000)/10000, 0), w)
	fill := th.Fill[row.Class]
	filled := image.Rect(track.Min.X, track.Min.Y, track.Min.X+fillW, track.Max.Y)

	if row.Class == pace.Idle {
		outline(img, track, th.IdleEdge)
		paint(img, filled, fill)
		return
	}
	paint(img, track, th.Track)
	paint(img, filled, fill)
	if row.ExpBP < 0 {
		return
	}

	nw, nx := NotchWidth(h), NotchX(w, h, row.ExpBP)
	neighbour := func(x int) color.NRGBA {
		if x < fillW {
			return fill
		}
		return th.Track
	}
	for _, x := range []int{nx - 1, nx + nw} {
		if x >= 0 && x < w && Contrast(th.Notch, neighbour(x)) < MinContrast {
			paint(img, image.Rect(r.Min.X+x, track.Min.Y, r.Min.X+x+1, track.Max.Y), th.Gap)
		}
	}
	paint(img, image.Rect(r.Min.X+nx, r.Min.Y, r.Min.X+nx+nw, r.Max.Y), th.Notch)
}

func paint(img draw.Image, r image.Rectangle, c color.NRGBA) {
	draw.Draw(img, r, image.NewUniform(c), image.Point{}, draw.Src)
}

func outline(img draw.Image, r image.Rectangle, c color.NRGBA) {
	paint(img, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+1), c)
	paint(img, image.Rect(r.Min.X, r.Max.Y-1, r.Max.X, r.Max.Y), c)
	paint(img, image.Rect(r.Min.X, r.Min.Y, r.Min.X+1, r.Max.Y), c)
	paint(img, image.Rect(r.Max.X-1, r.Min.Y, r.Max.X, r.Max.Y), c)
}

// chartScales are the delta ranges (±points) a chart picks from, so the vertical scale
// changes in steps instead of with every sample.
var chartScales = []float64{5, 10, 15, 20, 30, 50, 75, 100}

// ChartScale is the largest delta, in points, the chart's vertical axis shows: at least
// twice the on-pace band, and enough for the highest and lowest point. Anything beyond
// 100 points is clipped at the edge.
func ChartScale(s history.Series, band float64) float64 {
	m := math.Max(2*band, math.Max(math.Abs(s.Peak), math.Abs(s.Low)))
	for _, c := range chartScales {
		if m <= c {
			return c
		}
	}
	return chartScales[len(chartScales)-1]
}

// DrawChart draws the delta chart of one window into r, as wide as the bar above it. The
// horizontal axis is time from the start of the window to its reset, so the "now" line sits
// under the bar's notch. The vertical axis is used minus pace: the zero line is on pace,
// the faint stripe is the on-pace band, and each pixel column rises or falls from the zero
// line to the delta then, in the color the bar has for that status (ahead, on pace, under).
// With no points it draws the zero line and the band only.
func DrawChart(img draw.Image, r image.Rectangle, s history.Series, row pace.Row, band float64, th BarTheme) {
	if r.Empty() {
		return
	}
	w, h := r.Dx(), r.Dy()
	mid := r.Min.Y + h/2
	half := max(h/2-1, 1)
	scale := ChartScale(s, band)
	rows := func(d float64) int { return int(math.Round(math.Max(math.Min(d/scale, 1), -1) * float64(half))) }

	bandRows := min(rows(band), half)
	paint(img, image.Rect(r.Min.X, mid-bandRows, r.Max.X, mid+bandRows+1), th.Track)

	span := float64(s.End - s.Start)
	if len(s.Points) > 0 && span > 0 {
		pts := s.Points
		for x := 0; x < w; x++ {
			t := float64(s.Start) + (float64(x)+0.5)/float64(w)*span
			if t < float64(pts[0].T) {
				continue // before the first sample: no data
			}
			if t > float64(pts[len(pts)-1].T) {
				break // after now
			}
			d := interpolate(pts, t)
			c := th.Fill[pace.On]
			switch {
			case d > band:
				c = th.Fill[pace.Ahead]
			case d < -band:
				c = th.Fill[pace.Under]
			}
			y := mid - rows(d)
			paint(img, image.Rect(r.Min.X+x, min(mid, y), r.Min.X+x+1, max(mid, y)+1), c)
		}
	}
	paint(img, image.Rect(r.Min.X, mid, r.Max.X, mid+1), th.Dim)

	// the "now" line: under the notch of the bar, whose center is at the elapsed fraction
	if row.ExpBP >= 0 {
		x := min(max(w*row.ExpBP/10000, 0), w-1)
		paint(img, image.Rect(r.Min.X+x, r.Min.Y, r.Min.X+x+1, r.Max.Y), th.Notch)
	}
}

// interpolate is the delta at time t, drawn as straight lines between samples; t is
// between the first and the last point.
func interpolate(pts []history.Point, t float64) float64 {
	for i := 1; i < len(pts); i++ {
		if t <= float64(pts[i].T) {
			a, b := pts[i-1], pts[i]
			if b.T == a.T {
				return b.Delta
			}
			f := (t - float64(a.T)) / float64(b.T-a.T)
			return a.Delta + f*(b.Delta-a.Delta)
		}
	}
	return pts[len(pts)-1].Delta
}
