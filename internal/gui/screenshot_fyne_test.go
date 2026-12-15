//go:build gui

package gui

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/carlok/pacenotch/internal/history"
	"github.com/carlok/pacenotch/internal/pace"
	"github.com/carlok/pacenotch/internal/usage"
)

// sampleCharter turns samples into the series a Charter returns.
type sampleCharter []history.Sample

func (c sampleCharter) Series(key string, window, now int64, live float64) history.Series {
	return history.Build(c, key, window, now, live)
}

// syntheticHistory is a made-up but plausible history for the screenshots: for each active
// window, used climbs along a convex curve (a slow start, a busy stretch) to the number the
// bar shows now, sampled every few minutes.
func syntheticHistory(v View, at int64) sampleCharter {
	var out sampleCharter
	for _, r := range v.Rows {
		row := r.Row
		if row.Class == pace.Idle {
			continue
		}
		reset := at + row.Left
		start := reset - row.Window
		step := row.Window / 120
		elapsed := at - start
		final := float64(row.UsedBP) / 100
		for t := start + step; t < at; t += step {
			x := float64(t-start) / float64(elapsed)
			wobble := 1 + 0.12*math.Sin(11*x)*(1-x) // a little unevenness, gone by "now"
			out = append(out, history.Sample{T: t, Key: row.Key, Used: final * math.Pow(x, 1.6) * wobble, Reset: reset})
		}
	}
	return out
}

// TestScreenshots renders the README images with Fyne's software painter:
//
//	PACENOTCH_SCREENSHOTS=docs go test -tags gui ./internal/gui -run Screenshots
func TestScreenshots(t *testing.T) {
	dir := os.Getenv("PACENOTCH_SCREENSHOTS")
	if dir == "" {
		t.Skip("set PACENOTCH_SCREENSHOTS=DIR to render the README images")
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join("..", "..", dir)
	}
	os.MkdirAll(dir, 0o755)
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "screenshot.json"))
	if err != nil {
		t.Fatal(err)
	}
	v := BuildView(usage.Result{Data: data, Age: 24}, nil, now, 5)
	ultra := BuildView(usage.Result{Data: fixture(t, "ultra-seven-day-only"), Age: 24}, nil, now, 5)
	write(t, filepath.Join(dir, "icon.png"), AppIcon(256))

	for _, name := range []string{"dark", "light"} {
		a := test.NewTempApp(t)
		u := NewUI(a, "v0.1.0")
		u.Autostart = &fakeAutostart{on: true}
		if name == "light" {
			// "System" with the OS in light mode; the test driver has no OS variant of its own
			u.SetThemeChoice(ThemeSystem)
			a.Settings().SetTheme(forcedVariant{theme.DefaultTheme(), theme.VariantLight})
		}
		u.Show(v)
		capture(t, u.Window, u.Window.Canvas().Size(), filepath.Join(dir, "window-"+name+".png"))
		u.SetCompact(true)
		capture(t, u.Window, u.Window.Canvas().Size(), filepath.Join(dir, "window-compact-"+name+".png"))
		u.SetCompact(false)

		// the delta charts, full and compact
		withCharts := v
		withCharts.AttachCharts(syntheticHistory(v, now.Unix()), now)
		u.SetCharts(true)
		u.Show(withCharts)
		capture(t, u.Window, u.Window.Canvas().Size(), filepath.Join(dir, "window-charts-"+name+".png"))
		u.SetCompact(true)
		capture(t, u.Window, u.Window.Canvas().Size(), filepath.Join(dir, "window-charts-compact-"+name+".png"))
		u.SetCompact(false)
		u.SetCharts(false)
		u.Show(v)
		if name == "dark" { // an Ultra account: a 7d window and no 5h one
			u.Show(ultra)
			u.Window.Resize(fyne.NewSize(fullWidth, u.fitHeight()))
			capture(t, u.Window, u.Window.Canvas().Size(), filepath.Join(dir, "window-ultra-"+name+".png"))
			u.Show(v)
		}
		u.ShowAbout()
		capture(t, u.about, fyne.NewSize(480, 450), filepath.Join(dir, "about-"+name+".png"))
		u.ShowSettings()
		capture(t, u.settingsWin, fyne.NewSize(520, 820), filepath.Join(dir, "settings-"+name+".png"))

		dark := name == "dark"
		menubar := rgb(0xF2F2F2)
		if dark {
			menubar = rgb(0x1E1E1E)
		}
		for suffix, img := range map[string]*image.NRGBA{
			"wide":   TrayIcon(v.PaceRows(), IconState{}, 32, true, Bars(dark)),
			"square": TrayIcon(v.PaceRows(), IconState{}, 32, false, Bars(dark)),
			"stale":  TrayIcon(v.PaceRows(), IconState{Stale: true}, 32, true, Bars(dark)),
			"ultra":  TrayIcon(ultra.PaceRows(), IconState{}, 32, true, Bars(dark)),
		} {
			write(t, filepath.Join(dir, "tray-"+name+"-"+suffix+".png"), scale(onBackground(img, menubar), 4))
		}
	}
}

func capture(t *testing.T, w fyne.Window, size fyne.Size, path string) {
	t.Helper()
	w.Resize(size)
	if sc, ok := w.Canvas().(interface{ SetScale(float32) }); ok {
		sc.SetScale(2)
	}
	write(t, path, w.Canvas().Capture())
}

func write(t *testing.T, path string, img image.Image) {
	t.Helper()
	if err := os.WriteFile(path, EncodePNG(img), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s", path)
}

func onBackground(src *image.NRGBA, bg color.NRGBA) *image.NRGBA {
	dst := image.NewNRGBA(src.Bounds())
	draw.Draw(dst, dst.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Over)
	return dst
}

// scale enlarges pixel art without smoothing, so single-pixel notches stay visible.
func scale(src *image.NRGBA, k int) *image.NRGBA {
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx()*k, b.Dy()*k))
	for y := 0; y < b.Dy()*k; y++ {
		for x := 0; x < b.Dx()*k; x++ {
			dst.SetNRGBA(x, y, src.NRGBAAt(x/k, y/k))
		}
	}
	return dst
}
