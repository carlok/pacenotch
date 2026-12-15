//go:build gui

package gui

import (
	"context"
	"errors"
	"image/color"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/carlok/pacenotch/internal/history"
	"github.com/carlok/pacenotch/internal/update"
	"github.com/carlok/pacenotch/internal/usage"
)

// texts collects every piece of text in an object tree.
func texts(o fyne.CanvasObject) []string {
	switch x := o.(type) {
	case *canvas.Text:
		return []string{x.Text}
	case *widget.Label:
		return []string{x.Text}
	case *widget.Button:
		return []string{x.Text}
	case *widget.Hyperlink:
		return []string{x.Text}
	case *widget.Check:
		return []string{x.Text}
	case *widget.Select:
		return []string{x.Selected}
	case *widget.Form:
		var out []string
		for _, it := range x.Items {
			out = append(out, it.Text, it.HintText)
			out = append(out, texts(it.Widget)...)
		}
		return out
	case *container.Scroll:
		return texts(x.Content)
	case *fyne.Container:
		var out []string
		for _, c := range x.Objects {
			out = append(out, texts(c)...)
		}
		return out
	}
	return nil
}

func findButton(o fyne.CanvasObject, label string) *widget.Button {
	switch x := o.(type) {
	case *widget.Button:
		if x.Text == label {
			return x
		}
	case *container.Scroll:
		return findButton(x.Content, label)
	case *fyne.Container:
		for _, c := range x.Objects {
			if b := findButton(c, label); b != nil {
				return b
			}
		}
	}
	return nil
}

func findIconButton(o fyne.CanvasObject, icon string) *widget.Button {
	switch x := o.(type) {
	case *widget.Button:
		if x.Text == "" && x.Icon != nil && x.Icon.Name() == icon {
			return x
		}
	case *container.Scroll:
		return findIconButton(x.Content, icon)
	case *fyne.Container:
		for _, c := range x.Objects {
			if b := findIconButton(c, icon); b != nil {
				return b
			}
		}
	}
	return nil
}

// formWidget returns the widget of the form item with the given label.
func formWidget(o fyne.CanvasObject, label string) fyne.CanvasObject {
	switch x := o.(type) {
	case *widget.Form:
		for _, it := range x.Items {
			if it.Text == label {
				return it.Widget
			}
		}
	case *container.Scroll:
		return formWidget(x.Content, label)
	case *fyne.Container:
		for _, c := range x.Objects {
			if w := formWidget(c, label); w != nil {
				return w
			}
		}
	}
	return nil
}

func sampleView(t *testing.T) View {
	return BuildView(usage.Result{Data: fixture(t, "api-sample"), Age: 12}, nil, now, 5)
}

func TestWindowBuilds(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	u.Start()
	u.Show(sampleView(t))
	all := strings.Join(texts(u.Window.Content()), "\n")
	for _, want := range []string{"pacenotch", "data 12s old", "7d all models", "72% used  pace 63%  (+9)  ▲ slow down",
		"resets in 2d 13h", "at this rate: limit in 1d 17h, 20h 4m before reset", "Refresh now", "Settings", "About", "Quit"} {
		if !strings.Contains(all, want) {
			t.Errorf("window is missing %q in\n%s", want, all)
		}
	}
	bar := Bar(sampleView(t).Rows[1].Row, DarkBars())
	if img := bar.Generator(300, 24); img.Bounds().Dx() != 300 {
		t.Error("the bar raster must stretch to the requested width")
	}

	u.Show(BuildView(usage.Result{}, &usage.LoadError{Msg: "no Claude Code credentials found (run: claude login)", Auth: true}, now, 5))
	if all = strings.Join(texts(u.Window.Content()), "\n"); !strings.Contains(all, "no data: no Claude Code credentials found") {
		t.Errorf("error view:\n%s", all)
	}

	u.Window.Close() // intercepted: hidden, the app keeps running
	u.ShowWindow()
	if runtime.GOOS == "darwin" {
		var labels []string
		for _, m := range u.Window.MainMenu().Items {
			for _, it := range m.Items {
				labels = append(labels, it.Label)
			}
		}
		if !strings.Contains(strings.Join(labels, ","), "Settings…") {
			t.Errorf("the macOS main menu needs Settings…: %v", labels)
		}
	}
}

func TestTrayMenu(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	u.Show(BuildView(usage.Result{Data: fixture(t, "api-sample"), Age: 400, Stale: true, Err: "network error"}, nil, now, 5))
	var labels []string
	for _, it := range u.Menu().Items {
		labels = append(labels, it.Label)
	}
	all := strings.Join(labels, "\n")
	for _, want := range []string{"⚠ STALE 6m old: network error", "7d  72% / pace 63%  ▲ slow down  · resets 2d 13h",
		"5h  33% / pace 50%  ▼ room to spare  · resets 2h 30m", "Open window", "Refresh now", "Compact window", "Settings…", "About pacenotch", "Quit"} {
		if !strings.Contains(all, want) {
			t.Errorf("menu is missing %q in\n%s", want, all)
		}
	}
	u.Show(BuildView(usage.Result{}, &usage.LoadError{Msg: "network error"}, now, 5))
	if first := u.Menu().Items[0].Label; first != "⚠ network error" {
		t.Errorf("error line %q", first)
	}
	if res := u.TrayResource(); len(res.Content()) == 0 {
		t.Error("empty tray icon")
	}
}

func TestRefreshCallsTheFetcher(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	var loads atomic.Int32
	ctrl := &Controller{
		Load: func(context.Context, bool) (usage.Result, error) {
			loads.Add(1)
			return usage.Result{Data: fixture(t, "api-sample")}, nil
		},
		Now: func() time.Time { return now }, Band: 5, Publish: u.Show,
	}
	u.OnRefresh = func() { ctrl.Refresh(context.Background(), true) }
	u.Start()
	test.Tap(findButton(u.Window.Content(), "Refresh now"))
	for _, it := range u.Menu().Items {
		if it.Label == "Refresh now" {
			it.Action()
		}
	}
	if loads.Load() != 2 {
		t.Errorf("loads = %d, want 2", loads.Load())
	}
}

func TestThemeChoice(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	if u.ThemeChoice() != ThemeDark || !u.Dark() {
		t.Fatal("dark is the default")
	}
	u.SetThemeChoice(ThemeSystem)
	u.SetThemeChoice(ThemeSystem) // no-op
	if a.Preferences().String(PrefTheme) != ThemeSystem || u.ThemeChoice() != ThemeSystem {
		t.Error("the choice must be saved")
	}
	u.SetThemeChoice("pink")
	if u.ThemeChoice() != ThemeSystem {
		t.Error("invalid values are refused")
	}
}

func TestWindowWithoutSession(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	u.Start()
	ultra := BuildView(usage.Result{Data: fixture(t, "ultra-seven-day-only"), Age: 12}, nil, now, 5)
	u.Show(ultra)
	if all := strings.Join(texts(u.Window.Content()), "\n"); !strings.Contains(all, NoSessionText) || !strings.Contains(all, "7d all models") {
		t.Errorf("full window:\n%s", all)
	}
	u.SetCompact(true)
	all := strings.Join(texts(u.Window.Content()), "\n")
	if !strings.Contains(all, "5h") || !strings.Contains(all, NoSessionCompact) || strings.Contains(all, NoSessionText) {
		t.Errorf("compact window:\n%s", all)
	}
	u.Show(BuildView(usage.Result{Data: []byte("{}"), Age: 3}, nil, now, 5))
	if all := strings.Join(texts(u.Window.Content()), "\n"); !strings.Contains(all, "Ultra") || strings.Contains(all, NoSessionCompact) {
		t.Errorf("no windows at all:\n%s", all)
	}
	u.SetCompact(false)
	u.Show(sampleView(t))
	if all := strings.Join(texts(u.Window.Content()), "\n"); strings.Contains(all, NoSessionText) {
		t.Errorf("a normal view has a 5h window:\n%s", all)
	}
}

func TestLocalPortSetting(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	var applied []Settings
	u.OnSettings = func(_, after Settings) { applied = append(applied, after) }
	u.Start()
	u.ShowSettings()
	check := func() *widget.Check { return formWidget(u.settingsWin.Content(), LabelServe).(*widget.Check) }
	entry := func() *widget.Entry { return formWidget(u.settingsWin.Content(), LabelPort).(*widget.Entry) }
	if check().Checked || entry().Text != "47615" || !strings.Contains(strings.Join(texts(u.settingsWin.Content()), "\n"), "no key") {
		t.Fatal("the port is off by default and the hint says it has no key")
	}

	entry().SetText("5000") // typed, no Enter yet: nothing applies
	if len(applied) != 0 {
		t.Fatalf("typing must not apply: %+v", applied)
	}
	u.PortStatus = func() string { return "serving here" }
	test.Tap(check())
	if len(applied) != 1 || !applied[0].Serve || applied[0].ServePort != 5000 {
		t.Fatalf("turning it on takes the typed port: %+v", applied)
	}
	if !strings.Contains(strings.Join(texts(u.settingsWin.Content()), "\n"), "serving here") {
		t.Error("Settings must show the port status")
	}
	entry().OnSubmitted("80") // refused
	entry().OnSubmitted("5001")
	if len(applied) != 2 || applied[1].ServePort != 5001 || entry().Text != "5001" {
		t.Fatalf("submit: %+v %q", applied, entry().Text)
	}
	if entry().Validator("80") == nil || entry().Validator("5002") != nil {
		t.Error("the entry validates the range")
	}
	entry().SetText("nonsense")
	test.Tap(check())
	if len(applied) != 3 || applied[2].Serve || applied[2].ServePort != 5001 {
		t.Fatalf("turning it off keeps the last good port: %+v", applied)
	}
}

// trayApp is a test app that counts how often the tray is set, as the desktop driver would.
type trayApp struct {
	fyne.App
	menus, icons int
}

func (a *trayApp) SetSystemTrayMenu(*fyne.Menu)    { a.menus++ }
func (a *trayApp) SetSystemTrayIcon(fyne.Resource) { a.icons++ }
func (a *trayApp) SetSystemTrayWindow(fyne.Window) {}

func TestHiddenTray(t *testing.T) {
	// the tray exists by default, and closing the window only hides it
	on := &trayApp{App: test.NewTempApp(t)}
	u := NewUI(on, "test")
	quits := 0
	u.Quit = func() { quits++ }
	u.Start()
	if !u.TrayOn() || on.menus == 0 || on.icons == 0 {
		t.Fatalf("tray on: %v menus %d icons %d", u.TrayOn(), on.menus, on.icons)
	}
	if u.DockOn() != u.ShowInDock() {
		t.Error("with a tray, the Dock icon follows its own setting")
	}
	u.closeWindow()
	if quits != 0 {
		t.Error("with a tray, closing the window must not quit")
	}

	// hidden in the settings: nothing changes until pacenotch starts again
	u.Update(func(s *Settings) { s.ShowTray = false })
	menus := on.menus
	u.Show(sampleView(t))
	if !u.TrayOn() || on.menus <= menus {
		t.Error("the tray stays for the rest of this session")
	}

	// a new session reads the saved choice: no tray at all, and closing the window quits
	off := &trayApp{App: on.App}
	u2 := NewUI(off, "test")
	quits2 := 0
	u2.Quit = func() { quits2++ }
	u2.Start()
	u2.Show(sampleView(t))
	if u2.TrayOn() || off.menus != 0 || off.icons != 0 {
		t.Fatalf("tray off: %v menus %d icons %d", u2.TrayOn(), off.menus, off.icons)
	}
	if !u2.DockOn() {
		t.Error("without the menu bar icon the Dock icon is always on")
	}
	u2.closeWindow()
	if quits2 != 1 {
		t.Errorf("closing the window without a tray must quit: %d", quits2)
	}
	if !strings.Contains(strings.Join(texts(u2.Window.Content()), "\n"), "7d all models") {
		t.Error("the window still works")
	}

	// --no-tray is the same for one session and saves nothing
	fresh := &trayApp{App: test.NewTempApp(t)}
	u3 := NewUI(fresh, "test")
	u3.ApplyOverrides(Overrides{NoTray: true})
	u3.Start()
	if u3.TrayOn() || fresh.menus != 0 || fresh.Preferences().BoolWithFallback(PrefShowTray, true) != true {
		t.Errorf("--no-tray: on %v menus %d", u3.TrayOn(), fresh.menus)
	}
}

func TestTraySettingsRow(t *testing.T) {
	hints := func(u *UI) string { return strings.Join(texts(u.settingsWin.Content()), "\n") }
	for _, goos := range []string{"darwin", "linux"} {
		a := test.NewTempApp(t)
		u := NewUI(a, "test")
		u.goos = goos
		u.Start()
		u.ShowSettings()
		all := hints(u)
		place := map[string]string{"darwin": "menu bar", "linux": "tray"}[goos]
		row := formWidget(u.settingsWin.Content(), LabelTray).(*widget.Check)
		if !row.Checked || row.Text != "Show the icon in the "+place || !strings.Contains(all, "takes effect when pacenotch restarts") {
			t.Fatalf("%s: %q %v\n%s", goos, row.Text, row.Checked, all)
		}
		if goos == "darwin" && formWidget(u.settingsWin.Content(), LabelDock).(*widget.Check).Disabled() {
			t.Error("the Dock option is free while the icon shows")
		}
		if goos == "linux" && formWidget(u.settingsWin.Content(), LabelDock) != nil {
			t.Error("only macOS has a Dock")
		}

		test.Tap(row) // hide it: saved, but this session keeps its icon
		all = hints(u)
		if a.Preferences().BoolWithFallback(PrefShowTray, true) || !u.TrayOn() || !strings.Contains(all, "stays until pacenotch restarts") {
			t.Errorf("%s hiding: tray %v\n%s", goos, u.TrayOn(), all)
		}

		// the next session starts without the icon
		u2 := NewUI(a, "test")
		u2.goos = goos
		u2.Start()
		u2.ShowSettings()
		all = hints(u2)
		if u2.TrayOn() || !strings.Contains(all, "hidden this session; closing the window quits pacenotch") {
			t.Errorf("%s hidden: tray %v\n%s", goos, u2.TrayOn(), all)
		}
		if goos == "darwin" {
			dock := formWidget(u2.settingsWin.Content(), LabelDock).(*widget.Check)
			if !dock.Checked || !dock.Disabled() || !strings.Contains(all, "always on while the menu bar icon is hidden") {
				t.Errorf("the Dock option must be forced on: %v %v\n%s", dock.Checked, dock.Disabled(), all)
			}
		}
		test.Tap(formWidget(u2.settingsWin.Content(), LabelTray).(*widget.Check)) // show it again
		if !a.Preferences().BoolWithFallback(PrefShowTray, false) || !strings.Contains(hints(u2), "hidden until pacenotch restarts") {
			t.Errorf("%s showing again:\n%s", goos, hints(u2))
		}
	}
}

func TestUpdateAndPortLinesInTheWindow(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	u.Start()
	u.Show(sampleView(t))
	all := func() string { return strings.Join(texts(u.Window.Content()), "\n") }
	if strings.Contains(all(), "Update available") || strings.Contains(all(), "Local JSON port") {
		t.Fatalf("nothing to say yet:\n%s", all())
	}

	rel := update.Release{Tag: "v9.0.0", URL: update.ReleasesPrefix + "tag/v9.0.0", DownloadURL: update.DownloadPrefix + "v9.0.0/pacenotch-gui_linux_amd64"}
	u.SetUpdate(rel)
	if !strings.Contains(all(), "Update available: v9.0.0") || !strings.Contains(all(), "Release notes") {
		t.Errorf("the update must show in the window, not only in the tray menu:\n%s", all())
	}
	u.SetCompact(true)
	if !strings.Contains(all(), "Update available: v9.0.0") {
		t.Errorf("also in the compact window:\n%s", all())
	}
	u.SetUpdate(update.Release{})
	if strings.Contains(all(), "Update available") {
		t.Error("the line goes away with the update")
	}

	problem := "not serving: address in use"
	u.PortWarning = func() string { return problem }
	u.Show(sampleView(t))
	if !strings.Contains(all(), "Local JSON port: not serving: address in use") {
		t.Errorf("a port problem must show in the window:\n%s", all())
	}
	problem = ""
	u.Show(sampleView(t))
	if strings.Contains(all(), "Local JSON port") {
		t.Error("and clear when it is fixed")
	}
}

func TestCompactWindow(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	u.Start()
	u.Show(sampleView(t))
	if u.Compact() {
		t.Fatal("compact is off by default")
	}
	u.SetCompact(true)
	u.SetCompact(true) // no-op
	all := strings.Join(texts(u.Window.Content()), "\n")
	for _, want := range []string{"data 12s old", "5h", "33%/50% -17 ▼", "7d", "72%/63% +9 ▲", "7d S", "0% idle ○"} {
		if !strings.Contains(all, want) {
			t.Errorf("compact window is missing %q in\n%s", want, all)
		}
	}
	if strings.Contains(all, "budget") || strings.Contains(all, "resets in") {
		t.Errorf("compact window must not show the detail lines:\n%s", all)
	}
	if !a.Preferences().Bool(PrefCompact) || u.Window.Canvas().Size().Width > windowSize(false, false).Width {
		t.Error("the choice is saved and the window shrinks")
	}
	for _, it := range u.Menu().Items {
		if it.Label == "Compact window" {
			if !it.Checked {
				t.Error("the menu item must be checked")
			}
			it.Action()
		}
	}
	if u.Compact() || !strings.Contains(strings.Join(texts(u.Window.Content()), "\n"), "budget") {
		t.Error("the menu item must switch back to the full view")
	}
}

func TestQuitAndDockMode(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	quits := 0
	u.Quit = func() { quits++ }
	u.Start()
	u.Show(sampleView(t))

	want := 1
	test.Tap(findButton(u.Window.Content(), "Quit"))
	if sc, ok := u.Window.Canvas().(interface{ TypedShortcut(fyne.Shortcut) }); ok {
		sc.TypedShortcut(QuitShortcut) // the test canvas has no shortcut dispatch; the real one does
		want++
	}
	u.SetCompact(true)
	quitIcon := findIconButton(u.Window.Content(), theme.CancelIcon().Name())
	if quitIcon == nil || findIconButton(u.Window.Content(), theme.SettingsIcon().Name()) == nil {
		t.Fatal("the compact footer needs icon-only Settings and Quit buttons")
	}
	test.Tap(quitIcon)
	if want++; quits != want {
		t.Errorf("quit called %d times, want %d", quits, want)
	}

	if u.ShowInDock() {
		t.Fatal("Dock mode is off by default")
	}
	u.SetShowInDock(true)
	if !u.ShowInDock() || !a.Preferences().Bool(PrefShowInDock) {
		t.Error("the Dock mode choice must be saved")
	}
}

func TestSettingsWindow(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	var changes [][2]Settings
	u.OnSettings = func(before, after Settings) { changes = append(changes, [2]Settings{before, after}) }
	u.Start()
	u.ShowSettings()
	u.ShowSettings() // reuses the window
	content := u.settingsWin.Content()
	all := strings.Join(texts(content), "\n")
	for _, want := range []string{LabelBand, "5", LabelTTL, "3 min", LabelNotify, LabelTheme, "Dark", LabelRefreshToken, "never writes the token"} {
		if !strings.Contains(all, want) {
			t.Errorf("settings are missing %q in\n%s", want, all)
		}
	}
	if (runtime.GOOS == "darwin") != strings.Contains(all, "Show in Dock and Cmd-Tab") {
		t.Error("the Dock setting is macOS only")
	}

	formWidget(content, LabelBand).(*widget.Select).SetSelected("10")
	content = u.settingsWin.Content() // rebuilt after the change
	formWidget(content, LabelTTL).(*widget.Select).SetSelected("5 min")
	content = u.settingsWin.Content()
	test.Tap(formWidget(content, LabelNotify).(*widget.Check))
	content = u.settingsWin.Content()
	formWidget(content, LabelTheme).(*widget.Select).SetSelected("System")
	content = u.settingsWin.Content()
	test.Tap(formWidget(content, LabelRefreshToken).(*widget.Check))

	s := u.Settings.Effective()
	if s.Band != 10 || s.TTL != 300 || s.Notify || s.Theme != ThemeSystem || s.RefreshToken {
		t.Errorf("settings %+v", s)
	}
	if a.Preferences().Float(PrefBand) != 10 || a.Preferences().Int(PrefTTL) != 300 || len(changes) != 5 ||
		changes[0][0].Band != 5 || changes[0][1].Band != 10 {
		t.Errorf("saved band %v ttl %v, changes %+v", a.Preferences().Float(PrefBand), a.Preferences().Int(PrefTTL), changes)
	}

	band := 3.0
	u.ApplyOverrides(Overrides{Band: &band})
	u.ShowSettings()
	if all = strings.Join(texts(u.settingsWin.Content()), "\n"); !strings.Contains(all, "set by -b for this session") || u.Settings.Effective().Band != 3 {
		t.Errorf("override hint missing:\n%s", all)
	}
}

type fakeAutostart struct {
	on    bool
	err   error
	calls int
}

func (f *fakeAutostart) Enabled() (bool, error) { return f.on, nil }

func (f *fakeAutostart) Enable() error {
	f.calls++
	if f.err != nil {
		return f.err
	}
	f.on = true
	return nil
}

func (f *fakeAutostart) Disable() error {
	f.calls++
	f.on = false
	return nil
}

func TestLoginItemSetting(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	u.ShowSettings()
	if formWidget(u.settingsWin.Content(), LabelLogin) != nil {
		t.Error("no login setting without autostart support")
	}
	fa := &fakeAutostart{}
	u.Autostart = fa
	u.ShowSettings()
	test.Tap(formWidget(u.settingsWin.Content(), LabelLogin).(*widget.Check))
	if !fa.on || fa.calls != 1 {
		t.Fatalf("enable: %+v", fa)
	}
	test.Tap(formWidget(u.settingsWin.Content(), LabelLogin).(*widget.Check))
	fa.err = errors.New("permission denied")
	test.Tap(formWidget(u.settingsWin.Content(), LabelLogin).(*widget.Check))
	all := strings.Join(texts(u.settingsWin.Content()), "\n")
	if fa.on || fa.calls != 3 || !strings.Contains(all, "could not change the login item: permission denied") {
		t.Errorf("failed enable: %+v\n%s", fa, all)
	}
}

func TestUpdateNotice(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "v0.3.0")
	u.Show(sampleView(t))
	if !u.Settings.Effective().CheckUpdates {
		t.Fatal("the update check should be on by default")
	}
	u.ShowSettings()
	test.Tap(formWidget(u.settingsWin.Content(), LabelUpdates).(*widget.Check))
	if u.Settings.Effective().CheckUpdates || a.Preferences().BoolWithFallback(PrefCheckUpdates, true) {
		t.Error("tapping the setting must save turning it off")
	}
	test.Tap(formWidget(u.settingsWin.Content(), LabelUpdates).(*widget.Check))
	if !u.Settings.Effective().CheckUpdates {
		t.Error("tapping again must turn the update check back on")
	}

	dl := update.DownloadPrefix + "v0.4.0/pacenotch-gui_linux_amd64"
	rel := update.Release{Tag: "v0.4.0", URL: update.ReleasesPrefix + "tag/v0.4.0", DownloadURL: dl}
	u.SetUpdate(rel)
	var updateItem, notesItem *fyne.MenuItem
	for _, it := range u.Menu().Items {
		switch it.Label {
		case "Update available: v0.4.0":
			updateItem = it
		case "Release notes":
			notesItem = it
		}
	}
	if updateItem == nil || notesItem == nil {
		t.Fatal("the tray menu needs the update notice and release notes")
	}
	updateItem.Action()
	notesItem.Action()
	u.ShowAbout()
	all := strings.Join(texts(u.about.Content()), "\n")
	if !strings.Contains(all, "Update available: v0.4.0") || !strings.Contains(all, "Release notes") {
		t.Errorf("About is missing the notice:\n%s", all)
	}
	u.SetUpdate(update.Release{})
	for _, it := range u.Menu().Items {
		if strings.HasPrefix(it.Label, "Update available") || it.Label == "Release notes" {
			t.Error("the notice must go away")
		}
	}
}

func TestRefreshTokenSetting(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	var got []bool
	u.OnSettings = func(before, after Settings) { got = append(got, after.RefreshToken) }
	if !u.RefreshToken() {
		t.Fatal("token refresh is on by default")
	}
	u.SetRefreshToken(true) // no-op
	u.SetRefreshToken(false)
	if u.RefreshToken() || a.Preferences().BoolWithFallback(PrefRefreshToken, true) || len(got) != 1 || got[0] {
		t.Errorf("turning it off must save and notify: %v", got)
	}
}

func TestAboutWindow(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "v9")
	u.ShowAbout()
	u.ShowAbout()                                      // reuses the window
	all := strings.Join(texts(u.about.Content()), " ") // wrapped paragraphs are one Text per line
	for _, want := range []string{"pacenotch v9", "github.com/carlok/pacenotch", "Not affiliated with, or endorsed by, Anthropic", "MIT License"} {
		if !strings.Contains(all, want) {
			t.Errorf("about is missing %q in\n%s", want, all)
		}
	}
}

func TestNotifyWhenWeeklyGoesAhead(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	test.AssertNotificationSent(t, fyne.NewNotification("pacenotch", NotifyText), func() {
		u.Show(sampleView(t))
	})

	a = test.NewTempApp(t)
	u = NewUI(a, "test")
	u.Update(func(s *Settings) { s.Notify = false })
	test.AssertNotificationSent(t, nil, func() {
		u.Show(sampleView(t))
	})
}

// charts collects the delta charts in an object tree: the rasters as tall as a chart.
func charts(o fyne.CanvasObject) []*canvas.Raster {
	switch x := o.(type) {
	case *canvas.Raster:
		if h := x.MinSize().Height; h == chartHeight || h == compactChartHeight {
			return []*canvas.Raster{x}
		}
	case *container.Scroll:
		return charts(x.Content)
	case *fyne.Container:
		var out []*canvas.Raster
		for _, c := range x.Objects {
			out = append(out, charts(c)...)
		}
		return out
	}
	return nil
}

// chartView is the sample view with a chart source attached: every window has history.
func chartView(t *testing.T, series history.Series) View {
	v := sampleView(t)
	v.AttachCharts(&fakeCharter{series: series}, now)
	return v
}

func someSeries() history.Series {
	return history.Series{Start: testNow - 9000, End: testNow + 9000, Peak: 14, Low: -6, Points: []history.Point{
		{T: testNow - 9000, Delta: 0}, {T: testNow - 4000, Delta: -6}, {T: testNow, Delta: 14},
	}}
}

func TestChartsButtonAndLayout(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	u.Start()
	u.Show(chartView(t, someSeries()))
	all := func() string { return strings.Join(texts(u.Window.Content()), "\n") }

	// hidden until asked for: the window is as it was, plus the button
	if u.ChartsOn() || len(charts(u.Window.Content())) != 0 || strings.Contains(all(), "Δ vs pace") {
		t.Fatalf("charts are off by default:\n%s", all())
	}
	plain := u.Window.Canvas().Size()
	if plain.Width != fullWidth || plain.Height != u.fitHeight() || plain.Height >= windowSize(false, false).Height {
		t.Errorf("the window fits its rows, no more: %v (first guess %v)", plain, windowSize(false, false))
	}
	btn := findButton(u.Window.Content(), "Charts")
	if btn == nil || btn.Icon.Name() != theme.VisibilityIcon().Name() {
		t.Fatalf("the footer needs a Charts button with an eye: %v", btn)
	}

	test.Tap(btn)
	if !u.ChartsOn() || !a.Preferences().Bool(PrefShowCharts) {
		t.Fatal("the choice is saved")
	}
	// one chart under each active bar (5h and 7d, not the idle Sonnet window), each with its note
	if n := len(charts(u.Window.Content())); n != 2 {
		t.Fatalf("%d charts", n)
	}
	if !strings.Contains(all(), "Δ vs pace: now -17, peak +14, low -6") {
		t.Errorf("the 5h caption:\n%s", all())
	}
	if !strings.Contains(all(), "now +9, peak +14, low -6") {
		t.Errorf("the 7d caption shows the delta beside its bar (+9):\n%s", all())
	}
	if got := u.Window.Canvas().Size(); got.Width != fullWidth || got.Height != u.fitHeight() || got.Height <= plain.Height {
		t.Errorf("the window grows to fit the charts: %v (was %v)", got, plain)
	}
	if on := findButton(u.Window.Content(), "Charts"); on == nil || on.Icon.Name() != theme.VisibilityOffIcon().Name() {
		t.Error("with the charts showing, the button hides them")
	}

	// the same in the compact view: a thin strip under each bar, no caption
	u.SetCompact(true)
	cs := charts(u.Window.Content())
	if len(cs) != 2 || cs[0].MinSize().Height != compactChartHeight || strings.Contains(all(), "Δ vs pace") {
		t.Errorf("compact: %d charts\n%s", len(cs), all())
	}
	if got := u.Window.Canvas().Size(); got.Width != compactWidth || got.Height != u.fitHeight() || got.Height >= windowSize(true, true).Height {
		t.Errorf("compact size %v (first guess %v)", got, windowSize(true, true))
	}
	hide := findIconButton(u.Window.Content(), theme.VisibilityOffIcon().Name())
	if hide == nil {
		t.Fatal("the compact footer has an icon-only Charts button")
	}
	test.Tap(hide)
	if got := u.Window.Canvas().Size(); u.ChartsOn() || len(charts(u.Window.Content())) != 0 || got.Width != compactWidth || got.Height != u.fitHeight() {
		t.Errorf("hidden again: on %v charts %d size %v", u.ChartsOn(), len(charts(u.Window.Content())), got)
	}
	if findIconButton(u.Window.Content(), theme.VisibilityIcon().Name()) == nil {
		t.Error("and the button offers to show them")
	}
}

func TestChartsWithoutHistoryAndIdleRows(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	u.Start()
	u.SetCharts(true)
	// no history yet: the chart is there (zero line and band) and says history starts now
	u.Show(chartView(t, history.Series{}))
	all := strings.Join(texts(u.Window.Content()), "\n")
	if len(charts(u.Window.Content())) != 2 || strings.Count(all, "history starts now") != 2 {
		t.Errorf("%d charts\n%s", len(charts(u.Window.Content())), all)
	}
	// a view with no chart source at all (a --from session) still lays out
	u.Show(sampleView(t))
	if len(charts(u.Window.Content())) != 2 {
		t.Errorf("%d charts", len(charts(u.Window.Content())))
	}
	// Ultra: no 5h window, so one chart
	ultra := BuildView(usage.Result{Data: fixture(t, "ultra-seven-day-only"), Age: 3}, nil, now, 5)
	ultra.AttachCharts(&fakeCharter{series: someSeries()}, now)
	u.Show(ultra)
	if n := len(charts(u.Window.Content())); n != 1 {
		t.Errorf("%d charts without a 5h window", n)
	}
}

func TestChartsTrayMenuAndSettings(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	u.Start()
	u.Show(chartView(t, someSeries()))
	item := func() *fyne.MenuItem {
		for _, it := range u.Menu().Items {
			if it.Label == "Show charts" {
				return it
			}
		}
		t.Fatal("the tray menu needs a Show charts item")
		return nil
	}
	if item().Checked {
		t.Fatal("unchecked while hidden")
	}
	item().Action()
	if !u.ChartsOn() || !item().Checked || len(charts(u.Window.Content())) != 2 {
		t.Error("the menu item shows the charts and is then checked")
	}

	u.ShowSettings()
	row := formWidget(u.settingsWin.Content(), LabelCharts).(*widget.Check)
	if !row.Checked || !strings.Contains(strings.Join(texts(u.settingsWin.Content()), "\n"), "the history builds up while pacenotch runs") {
		t.Fatalf("the Settings row: checked %v", row.Checked)
	}
	test.Tap(row)
	if u.ChartsOn() || a.Preferences().Bool(PrefShowCharts) || len(charts(u.Window.Content())) != 0 || item().Checked {
		t.Error("turning it off in Settings hides them everywhere")
	}
}

func TestOpenHistory(t *testing.T) {
	clock := func() time.Time { return now }
	// a session without a saved history (--from, or no cache folder) records nothing to disk
	r := openHistory(false, clock)
	r.Observe(usage.Result{Data: fixture(t, "api-sample"), Age: 5}, now)
	if r.Len() != 2 {
		t.Errorf("an unsaved history still serves the charts of this session: %d", r.Len())
	}
	// a read-only chart source satisfies the interface the controller uses
	var _ Charter = r
}

func TestStretchLayout(t *testing.T) {
	chart := canvas.NewRectangle(color.White)
	chart.SetMinSize(fyne.NewSize(10, 30))
	a, b := canvas.NewRectangle(color.White), canvas.NewRectangle(color.White)
	a.SetMinSize(fyne.NewSize(10, 20))
	b.SetMinSize(fyne.NewSize(40, 10))
	l := newStretchLayout()
	c := container.New(l, a, l.stretch(chart), b)
	pad := theme.Padding()

	if min := c.MinSize(); min.Width != 40 || min.Height != 60+2*pad {
		t.Errorf("min size %v", min)
	}
	c.Resize(fyne.NewSize(100, 60+2*pad+50)) // 50 spare points
	if a.Size() != fyne.NewSize(100, 20) || b.Size() != fyne.NewSize(100, 10) {
		t.Errorf("the others keep their height: %v %v", a.Size(), b.Size())
	}
	if chart.Size() != fyne.NewSize(100, 80) || chart.Position().Y != 20+pad || b.Position().Y != 20+pad+80+pad {
		t.Errorf("the chart takes the spare height: %v at %v, b at %v", chart.Size(), chart.Position(), b.Position())
	}
	c.Resize(fyne.NewSize(100, 10)) // too small: nothing shrinks below its minimum
	if chart.Size().Height != 30 || a.Size().Height != 20 {
		t.Errorf("minimums hold: %v %v", chart.Size(), a.Size())
	}

	// two charts share equally; hidden objects take no room
	chart2 := canvas.NewRectangle(color.White)
	chart2.SetMinSize(fyne.NewSize(10, 30))
	hidden := canvas.NewRectangle(color.White)
	hidden.SetMinSize(fyne.NewSize(10, 99))
	hidden.Hide()
	l2 := newStretchLayout()
	c2 := container.New(l2, l2.stretch(chart), hidden, l2.stretch(chart2))
	c2.Resize(fyne.NewSize(50, 60+pad+40))
	if chart.Size().Height != 50 || chart2.Size().Height != 50 {
		t.Errorf("shared equally: %v %v", chart.Size(), chart2.Size())
	}

	// nothing marked: the spacer takes it, as in a vertical box
	spacer := layout.NewSpacer()
	l3 := newStretchLayout()
	c3 := container.New(l3, a, spacer, b)
	c3.Resize(fyne.NewSize(60, 30+2*pad+70))
	if spacer.Size().Height != 70 || b.Position().Y != 20+pad+70+pad {
		t.Errorf("spacer %v, b at %v", spacer.Size(), b.Position())
	}
}

func TestChartsGrowWithTheWindow(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	u.Start()
	u.SetCharts(true)
	for _, compact := range []bool{false, true} {
		u.SetCompact(compact)
		u.Show(chartView(t, someSeries()))
		small := charts(u.Window.Content())
		if len(small) != 2 {
			t.Fatalf("%d charts", len(small))
		}
		before := [2]float32{small[0].Size().Height, small[1].Size().Height}
		min := small[0].MinSize().Height
		if before[0] < min || before[0] > min+0.5 {
			t.Errorf("compact=%v: at the fitted size a chart is its minimum: %v vs %v", compact, before[0], min)
		}
		if sc := scrollIn(u.Window.Content()); sc.Content.Size().Height > sc.Size().Height+0.5 {
			t.Errorf("compact=%v: at the fitted size nothing scrolls: content %v in %v", compact, sc.Content.Size().Height, sc.Size().Height)
		}
		fit := u.Window.Canvas().Size()
		u.Window.Resize(fyne.NewSize(fit.Width, fit.Height+120))
		after := charts(u.Window.Content())
		if grown := after[0].Size().Height - before[0] + after[1].Size().Height - before[1]; grown < 119.5 || grown > 120.5 {
			t.Errorf("compact=%v: a window 120 taller gives the charts %v more in all", compact, grown)
		}
		// the text and the bars did not grow
		if f := findButton(u.Window.Content(), "Refresh now"); !compact && f == nil {
			t.Error("the footer is still there")
		}
	}
}

func TestFitOnlyWhenTheUserHasNotResized(t *testing.T) {
	a := test.NewTempApp(t)
	u := NewUI(a, "test")
	u.Start()
	guess := u.Window.Canvas().Size()
	if guess != windowSize(false, false) {
		t.Fatalf("before any data the first guess stays: %v", guess)
	}
	u.Show(sampleView(t))
	fitted := u.Window.Canvas().Size()
	if fitted.Height != u.fitHeight() || fitted.Height >= guess.Height {
		t.Fatalf("the first real view fits: %v", fitted)
	}

	// a window the user made bigger is left alone when only the number of rows changes
	u.Window.Resize(fyne.NewSize(900, 700))
	u.Show(BuildView(usage.Result{Data: fixture(t, "ultra-seven-day-only"), Age: 3}, nil, now, 5))
	if got := u.Window.Canvas().Size(); got != fyne.NewSize(900, 700) {
		t.Errorf("the user's size was overridden: %v", got)
	}
	// but switching the view is a request for the view's size
	u.SetCompact(true)
	if got := u.Window.Canvas().Size(); got.Width != compactWidth || got.Height != u.fitHeight() {
		t.Errorf("switching to compact fits: %v", got)
	}
	// untouched, a change in the number of rows refits
	b := NewUI(test.NewTempApp(t), "test")
	b.Start()
	b.Show(sampleView(t))
	three := b.Window.Canvas().Size()
	b.Show(BuildView(usage.Result{Data: fixture(t, "ultra-seven-day-only"), Age: 3}, nil, now, 5))
	if got := b.Window.Canvas().Size(); got.Height >= three.Height || got.Height != b.fitHeight() {
		t.Errorf("fewer rows, shorter window: %v then %v", three, got)
	}
	// a taller window than the screen allows scrolls instead
	if u.fitHeight() > maxFitHeight {
		t.Errorf("fit height %v", u.fitHeight())
	}
}

// scrollIn is the scroll area of the window content.
func scrollIn(o fyne.CanvasObject) *container.Scroll {
	switch x := o.(type) {
	case *container.Scroll:
		return x
	case *fyne.Container:
		for _, c := range x.Objects {
			if s := scrollIn(c); s != nil {
				return s
			}
		}
	}
	return nil
}
