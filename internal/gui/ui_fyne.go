//go:build gui

package gui

import (
	"image"
	"image/color"
	"net/url"
	"runtime"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/carlok/pacenotch/internal/history"
	"github.com/carlok/pacenotch/internal/pace"
	"github.com/carlok/pacenotch/internal/update"
)

// QuitShortcut is Cmd-Q on macOS and Ctrl-Q elsewhere.
var QuitShortcut = &desktop.CustomShortcut{KeyName: fyne.KeyQ, Modifier: fyne.KeyModifierShortcutDefault}

// windowSize is the window size for the full and the compact view, taller when the delta
// charts show under the bars (the window scrolls if there are more rows than that).
func windowSize(compact, charts bool) fyne.Size {
	switch {
	case compact && charts:
		return fyne.NewSize(compactWidth, 280)
	case compact:
		return fyne.NewSize(compactWidth, 200)
	case charts:
		return fyne.NewSize(fullWidth, 640)
	}
	return fyne.NewSize(fullWidth, 460)
}

// Smallest heights of the delta charts, in points; they grow when the window is taller.
const (
	chartHeight        = 84 // under a bar in the full view, with a caption below
	compactChartHeight = 40
)

// Window widths. The height follows the content (see fit); windowSize is the first guess
// before there is any.
const (
	fullWidth    = 640
	compactWidth = 480
	maxFitHeight = 880 // taller than this and the window scrolls
)

// UI is the Fyne glue: it only turns Views and Settings into widgets, the tray menu and the
// tray icon.
type UI struct {
	App       fyne.App
	Window    fyne.Window
	Version   string
	Settings  *SettingsModel
	Autostart Autostart // start at login; nil hides the setting
	OnRefresh func()    // "Refresh now"
	Quit      func()    // the window's Quit button and Cmd/Ctrl-Q; App.Quit by default

	// OnSettings is called after the settings changed, with the effective values before and
	// after, so the app can apply the band, the TTL, token refresh and so on.
	OnSettings func(before, after Settings)
	// PortStatus describes the local JSON port for Settings; nil shows the plain hint.
	PortStatus func() string
	// PortWarning is why the local port could not open, "" when all is well; the main window
	// shows it, because stderr is invisible in an app bundle.
	PortWarning func() string

	view        View
	notifier    AheadNotifier
	about       fyne.Window
	settingsWin fyne.Window
	loginErr    error          // the last failed change of the login item
	update      update.Release // a newer release, when one is known
	trayOn      bool           // the tray was created this session; fixed at startup
	chromeH     float32        // height of the header and the footer, with their padding
	bodyH       float32        // height the rows need
	fitSize     fyne.Size      // the size the window was last fitted to; zero before that
	fitMode     [2]bool        // compact and charts when it was fitted
	fitRows     int            // rows and charts when it was fitted
	fitCharts   int
	goos        string // runtime.GOOS; a field so tests can try another system
}

// SetUpdate shows (or, with an empty release, hides) the "update available" notice.
func (u *UI) SetUpdate(rel update.Release) {
	u.update = rel
	u.render()
}

func (u *UI) openUpdate() {
	u.openReleaseLink(u.updateDownloadURL())
}

func (u *UI) openReleaseNotes() {
	u.openReleaseLink(u.update.URL)
}

func (u *UI) updateDownloadURL() string {
	if update.ValidDownloadURL(u.update.DownloadURL) {
		return u.update.DownloadURL
	}
	if strings.HasPrefix(u.update.URL, update.ReleasesPrefix) {
		return u.update.URL
	}
	return ""
}

func (u *UI) openReleaseLink(raw string) {
	if link, err := url.Parse(raw); err == nil && link.Scheme != "" {
		u.App.OpenURL(link)
	}
}

// NewUI creates the main window (hidden) and applies the saved settings.
func NewUI(a fyne.App, version string) *UI {
	u := &UI{App: a, Version: version, view: Loading, Quit: a.Quit, Settings: NewSettingsModel(a.Preferences(), Overrides{}), goos: runtime.GOOS}
	u.trayOn = u.Settings.Effective().ShowTray
	u.applyTheme()
	u.Window = a.NewWindow("pacenotch")
	u.Window.SetCloseIntercept(u.closeWindow)
	u.Window.Resize(u.size())
	// Cmd-Q on macOS, Ctrl-Q elsewhere: quits even when the menu bar icon is hidden
	u.Window.Canvas().AddShortcut(QuitShortcut, func(fyne.Shortcut) { u.Quit() })
	if runtime.GOOS == "darwin" {
		// "Settings…" moves into the app menu (pacenotch → Settings…, Cmd-,)
		u.Window.SetMainMenu(fyne.NewMainMenu(fyne.NewMenu("View",
			fyne.NewMenuItem("Refresh now", u.refresh),
			fyne.NewMenuItem("Settings…", u.ShowSettings))))
	}
	a.Settings().AddListener(func(fyne.Settings) { u.render() }) // follow OS light/dark changes
	return u
}

// closeWindow is what the window's close button does: hide it and leave the tray running,
// or, with no tray, quit, since nothing else would be left to bring the window back.
func (u *UI) closeWindow() {
	if u.trayOn {
		u.Window.Hide()
	} else {
		u.Quit()
	}
}

// ApplyOverrides sets this session's command-line overrides.
func (u *UI) ApplyOverrides(o Overrides) {
	u.Settings = NewSettingsModel(u.App.Preferences(), o)
	u.trayOn = u.Settings.Effective().ShowTray
	u.applyTheme()
	u.Window.Resize(u.size())
}

// Start builds the tray and shows the window.
func (u *UI) Start() {
	u.render()
	u.Window.Show()
}

// Publish shows a new view; safe from any goroutine.
func (u *UI) Publish(v View) { fyne.Do(func() { u.Show(v) }) }

// Show shows a new view; call on the Fyne goroutine.
func (u *UI) Show(v View) {
	u.view = v
	if u.notifier.Update(v) && u.Settings.Effective().Notify {
		u.App.SendNotification(fyne.NewNotification("pacenotch", NotifyText))
	}
	u.render()
}

func (u *UI) render() {
	u.Window.SetContent(u.content())
	u.fitIfNeeded()
	if desk, ok := u.App.(desktop.App); ok && u.trayOn {
		desk.SetSystemTrayMenu(u.Menu())
		desk.SetSystemTrayIcon(u.TrayResource())
	}
}

// Update changes the settings, applies what the UI owns (theme, window size, Dock mode),
// tells the app through OnSettings and redraws.
func (u *UI) Update(change func(*Settings)) error {
	before, after, err := u.Settings.Update(change)
	if err != nil || before == after {
		return err
	}
	if after.Theme != before.Theme {
		u.applyTheme()
	}
	if after.ShowInDock != before.ShowInDock {
		setDockVisible(u.DockOn())
	}
	if u.OnSettings != nil {
		u.OnSettings(before, after)
	}
	u.render()
	if u.settingsWin != nil {
		u.settingsWin.SetContent(u.settingsContent())
	}
	return nil
}

// ThemeChoice is "dark" (the default) or "system".
func (u *UI) ThemeChoice() string { return u.Settings.Effective().Theme }

// SetThemeChoice saves and applies "dark" or "system".
func (u *UI) SetThemeChoice(choice string) { u.Update(func(s *Settings) { s.Theme = choice }) }

// Compact reports whether the window shows one line per window.
func (u *UI) Compact() bool { return u.Settings.Effective().Compact }

// SetCompact saves the compact choice, resizes the window to fit and redraws.
func (u *UI) SetCompact(on bool) { u.Update(func(s *Settings) { s.Compact = on }) }

// fitHeight is the window height that shows every row without scrolling: the rows, the
// header and the footer, plus four paddings (the window's own on both edges, and the gaps
// the border layout leaves above and below the rows).
func (u *UI) fitHeight() float32 {
	return min(u.chromeH+u.bodyH+4*theme.Padding(), maxFitHeight)
}

// fit sizes the window to its content: the width of the current view, and just the height
// the rows need.
func (u *UI) fit() {
	w := float32(fullWidth)
	if u.Compact() {
		w = compactWidth
	}
	u.fitSize = fyne.NewSize(w, u.fitHeight())
	u.Window.Resize(u.fitSize)
}

// fitIfNeeded fits the window when the view changed in a way that changes its content: always
// when compact or the charts were switched, and when the number of rows or charts changed
// unless the user has resized the window by hand since the last fit.
func (u *UI) fitIfNeeded() {
	if len(u.view.Rows) == 0 && u.view.Error == "" && !u.view.NoWindows {
		return // still loading: keep the first guess instead of a jump when data arrives
	}
	rows, charts := len(u.view.Rows), 0
	if u.ChartsOn() {
		for _, r := range u.view.Rows {
			if r.Row.Class != pace.Idle {
				charts++
			}
		}
	}
	mode := [2]bool{u.Compact(), u.ChartsOn()}
	untouched := u.fitSize == (fyne.Size{}) || u.Window.Canvas().Size() == u.fitSize
	if mode != u.fitMode || ((rows != u.fitRows || charts != u.fitCharts) && untouched) {
		u.fit()
	}
	u.fitMode, u.fitRows, u.fitCharts = mode, rows, charts
}

// size is the window size for the current view and chart setting.
func (u *UI) size() fyne.Size { return windowSize(u.Compact(), u.ChartsOn()) }

// ChartsOn reports whether the delta charts show under the bars.
func (u *UI) ChartsOn() bool { return u.Settings.Effective().ShowCharts }

// SetCharts shows or hides the delta charts and remembers the choice.
func (u *UI) SetCharts(on bool) { u.Update(func(s *Settings) { s.ShowCharts = on }) }

// ShowInDock reports whether pacenotch shows in the Dock and Cmd-Tab (macOS).
func (u *UI) ShowInDock() bool { return u.Settings.Effective().ShowInDock }

// TrayOn reports whether the icon in the menu bar or tray exists this session. Fyne cannot
// remove it while the app runs, so this is decided when pacenotch starts.
func (u *UI) TrayOn() bool { return u.trayOn }

// DockOn is whether the Dock icon shows (macOS): the setting, or always when there is no
// menu bar icon, because nothing else would reach the app.
func (u *UI) DockOn() bool { return u.ShowInDock() || !u.trayOn }

// SetShowInDock saves the Dock mode and applies it right away.
func (u *UI) SetShowInDock(on bool) { u.Update(func(s *Settings) { s.ShowInDock = on }) }

// RefreshToken reports whether an expired token is refreshed through Claude Code.
func (u *UI) RefreshToken() bool { return u.Settings.Effective().RefreshToken }

// SetRefreshToken saves the setting; OnSettings tells the loader.
func (u *UI) SetRefreshToken(on bool) { u.Update(func(s *Settings) { s.RefreshToken = on }) }

func (u *UI) applyTheme() {
	if u.ThemeChoice() == ThemeDark {
		u.App.Settings().SetTheme(forcedVariant{theme.DefaultTheme(), theme.VariantDark})
	} else {
		u.App.Settings().SetTheme(theme.DefaultTheme())
	}
}

// Dark reports whether the window renders dark. It looks at the background color the
// theme actually draws, so the bar palette always matches it.
func (u *UI) Dark() bool {
	s := u.App.Settings()
	bg := color.NRGBAModel.Convert(s.Theme().Color(theme.ColorNameBackground, s.ThemeVariant())).(color.NRGBA)
	return luminance(bg) < 0.5
}

type forcedVariant struct {
	fyne.Theme
	variant fyne.ThemeVariant
}

func (f forcedVariant) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	return f.Theme.Color(n, f.variant)
}

// TrayResource renders the tray icon: 2:1 in the macOS menu bar, square elsewhere. It uses
// the OS variant, because the menu bar and taskbar follow the OS, not the app.
func (u *UI) TrayResource() fyne.Resource {
	wide := runtime.GOOS == "darwin"
	dark := u.App.Settings().ThemeVariant() == theme.VariantDark
	img := TrayIcon(u.view.PaceRows(), u.view.IconState(), 32, wide, TrayBars(dark))
	return fyne.NewStaticResource("pacenotch-tray.png", EncodePNG(img))
}

// Menu is the tray menu: one line per window, then the actions.
func (u *UI) Menu() *fyne.Menu {
	var items []*fyne.MenuItem
	if u.view.Error != "" {
		items = append(items, fyne.NewMenuItem("⚠ "+u.view.Error, u.ShowWindow))
	} else if u.view.Stale {
		items = append(items, fyne.NewMenuItem("⚠ "+u.view.Header, u.ShowWindow))
	}
	for _, r := range u.view.Rows {
		items = append(items, fyne.NewMenuItem(r.Menu, u.ShowWindow))
	}
	if text := UpdateText(u.update); text != "" {
		items = append(items, fyne.NewMenuItemSeparator(),
			fyne.NewMenuItem(text, u.openUpdate),
			fyne.NewMenuItem("Release notes", u.openReleaseNotes))
	}
	compact := fyne.NewMenuItem("Compact window", func() { u.SetCompact(!u.Compact()) })
	compact.Checked = u.Compact()
	charts := fyne.NewMenuItem("Show charts", func() { u.SetCharts(!u.ChartsOn()) })
	charts.Checked = u.ChartsOn()
	quit := fyne.NewMenuItem("Quit", u.App.Quit)
	quit.IsQuit = true
	items = append(items, fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("Open window", u.ShowWindow),
		fyne.NewMenuItem("Refresh now", u.refresh),
		compact, charts,
		fyne.NewMenuItem("Settings…", u.ShowSettings),
		fyne.NewMenuItem("About pacenotch", u.ShowAbout),
		fyne.NewMenuItemSeparator(), quit)
	return fyne.NewMenu("pacenotch", items...)
}

// ShowWindow brings the main window up.
func (u *UI) ShowWindow() {
	u.Window.Show()
	u.Window.RequestFocus()
	bringToFront()
}

func (u *UI) refresh() {
	if u.OnRefresh != nil {
		u.OnRefresh()
	}
}

func (u *UI) content() fyne.CanvasObject {
	th := Bars(u.Dark())
	v := u.view
	header := container.NewBorder(nil, nil, styled("pacenotch", th.Text, true), styled(v.Header, tone(v.HeaderTone, th), false))

	stack := newStretchLayout() // a vertical box whose spare height goes to the charts
	body := container.New(stack)
	rowGap := func() fyne.CanvasObject {
		g := canvas.NewRectangle(color.Transparent)
		g.SetMinSize(fyne.NewSize(1, 10))
		return g
	}
	if v.Error != "" {
		body.Add(styled(v.Error, tone(ToneWarn, th), false))
	}
	if v.NoWindows {
		body.Add(styled(NoWindowsText, th.Dim, false))
	}
	if v.NoSession {
		if u.Compact() {
			label := container.NewGridWrap(fyne.NewSize(44, 22), styled("5h", th.Text, true))
			body.Add(container.NewBorder(nil, nil, label, nil, styled(NoSessionCompact, th.Dim, false)))
		} else {
			body.Add(styled(NoSessionText, th.Dim, false))
			body.Add(rowGap())
			body.Add(layout.NewSpacer())
		}
	}
	for _, r := range v.Rows {
		if u.Compact() {
			// fixed-width columns on both sides, so every bar has the same length
			label := container.NewGridWrap(fyne.NewSize(44, 22), styled(r.Short, th.Text, true))
			tail := styled(r.Compact, th.Fill[r.Row.Class], false)
			tail.Alignment = fyne.TextAlignTrailing
			body.Add(container.NewBorder(nil, nil, label, container.NewGridWrap(fyne.NewSize(124, 22), tail), Bar(r.Row, th)))
			if s, ok := u.chart(r); ok {
				// the same fixed columns, so the chart is exactly as wide as the bar above it
				gap := func(w float32) fyne.CanvasObject {
					return container.NewGridWrap(fyne.NewSize(w, 1), canvas.NewRectangle(color.Transparent))
				}
				body.Add(stack.stretch(container.NewBorder(nil, nil, gap(44), gap(124), Chart(s, r.Row, u.Settings.Effective().Band, th, compactChartHeight))))
			}
			continue
		}
		title := container.NewHBox(styled(r.Title, th.Text, true), styled(r.Status, th.Fill[r.Row.Class], false))
		body.Add(container.NewBorder(nil, nil, title, styled(r.Resets, th.Dim, false)))
		body.Add(Bar(r.Row, th))
		if s, ok := u.chart(r); ok {
			body.Add(stack.stretch(Chart(s, r.Row, u.Settings.Effective().Band, th, chartHeight)))
			body.Add(styled(r.ChartNote, th.Dim, false))
		}
		body.Add(styled(r.Budget, th.Dim, false))
		if r.Projection != "" {
			body.Add(styled(r.Projection, tone(r.ProjTone, th), false))
		}
		body.Add(rowGap())
		body.Add(layout.NewSpacer())
	}
	if v.Extra != "" {
		body.Add(styled(v.Extra, th.Dim, false))
	}
	if v.Warn != "" {
		body.Add(styled(v.Warn, tone(ToneWarn, th), false))
	}
	if u.PortWarning != nil {
		if w := u.PortWarning(); w != "" {
			body.Add(styled("Local JSON port: "+w, tone(ToneWarn, th), false))
		}
	}
	if text := UpdateText(u.update); text != "" {
		// also here, not only in the tray menu: the icon may be hidden, or under the camera notch
		line := container.NewHBox()
		if dl, err := url.Parse(u.updateDownloadURL()); err == nil {
			line.Add(widget.NewHyperlink(text, dl))
		}
		if notes, err := url.Parse(u.update.URL); err == nil {
			line.Add(widget.NewHyperlink("Release notes", notes))
		}
		body.Add(line)
	}

	compact := widget.NewCheck("Compact", nil)
	compact.SetChecked(u.Compact())
	compact.OnChanged = u.SetCompact
	quit := func() { u.Quit() }
	// the Charts button shows an eye to show them, a crossed-out eye to hide them
	chartsIcon, chartsText := theme.VisibilityIcon(), "Charts"
	if u.ChartsOn() {
		chartsIcon = theme.VisibilityOffIcon()
	}
	toggleCharts := func() { u.SetCharts(!u.ChartsOn()) }
	footer := container.NewHBox(
		widget.NewButtonWithIcon("Refresh now", theme.ViewRefreshIcon(), u.refresh),
		layout.NewSpacer(), compact,
		widget.NewButtonWithIcon(chartsText, chartsIcon, toggleCharts),
		widget.NewButtonWithIcon("Settings", theme.SettingsIcon(), u.ShowSettings),
		widget.NewButtonWithIcon("About", theme.InfoIcon(), u.ShowAbout),
		widget.NewButtonWithIcon("Quit", theme.CancelIcon(), quit))
	if u.Compact() { // icon-only buttons, so the footer fits the narrow window
		footer = container.NewHBox(
			widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), u.refresh),
			layout.NewSpacer(), compact,
			widget.NewButtonWithIcon("", chartsIcon, toggleCharts),
			widget.NewButtonWithIcon("", theme.SettingsIcon(), u.ShowSettings),
			widget.NewButtonWithIcon("", theme.InfoIcon(), u.ShowAbout),
			widget.NewButtonWithIcon("", theme.CancelIcon(), quit))
	}
	top, bottom, rows := container.NewPadded(header), container.NewPadded(footer), container.NewPadded(body)
	// what the window needs to show everything without scrolling (see fitHeight)
	u.chromeH = top.MinSize().Height + bottom.MinSize().Height
	u.bodyH = rows.MinSize().Height
	return container.NewBorder(top, bottom, nil, nil, container.NewVScroll(rows))
}

// chart is the delta series of a row when the charts are on and the window is active.
func (u *UI) chart(r RowView) (history.Series, bool) {
	if !u.ChartsOn() || r.Row.Class == pace.Idle {
		return history.Series{}, false
	}
	return u.view.Charts[r.Row.Key], true
}

// Chart is the delta chart of a window, as wide as the bar above it.
func Chart(s history.Series, row pace.Row, band float64, th BarTheme, height float32) *canvas.Raster {
	r := canvas.NewRaster(func(w, h int) image.Image {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		DrawChart(img, img.Bounds(), s, row, band, th)
		return img
	})
	r.SetMinSize(fyne.NewSize(160, height))
	return r
}

// Bar is a horizontal bar with its vertical pace notch that stretches with its container.
func Bar(row pace.Row, th BarTheme) *canvas.Raster {
	r := canvas.NewRaster(func(w, h int) image.Image {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		DrawBar(img, img.Bounds(), row, th)
		return img
	})
	r.SetMinSize(fyne.NewSize(160, 22))
	return r
}

func styled(text string, c color.Color, bold bool) *canvas.Text {
	t := canvas.NewText(text, c)
	t.TextStyle.Bold = bold
	return t
}

// paragraph is word-wrapped text as tight lines (wrapping labels leave gaps in a VBox).
func paragraph(text string, c color.Color) fyne.CanvasObject {
	box := container.New(layout.NewCustomPaddedVBoxLayout(2))
	for _, line := range Wrap(text, 56) {
		box.Add(styled(line, c, false))
	}
	return box
}

func tone(t Tone, th BarTheme) color.Color {
	switch t {
	case ToneDim:
		return th.Dim
	case ToneWarn:
		return th.Fill[pace.On]
	case ToneAlert:
		return th.Fill[pace.Ahead]
	}
	return th.Text
}

// ShowAbout opens the About / credits window.
func (u *UI) ShowAbout() {
	if u.about == nil {
		u.about = u.App.NewWindow("About pacenotch")
		u.about.SetCloseIntercept(u.about.Hide)
		u.about.Resize(fyne.NewSize(480, 450))
	}
	th := Bars(u.Dark())
	lines := AboutLines(u.Version)
	repo, _ := url.Parse(RepoURL)
	issues, _ := url.Parse(IssuesURL)
	sample := pace.Row{Class: pace.Ahead, UsedBP: 7200, ExpBP: 6339}
	box := container.NewVBox(
		styled(lines[0], th.Text, true),
		styled(lines[1], th.Dim, false),
		Bar(sample, th),
		paragraph(lines[2], th.Text),
		paragraph(lines[3], tone(ToneWarn, th)),
		container.NewHBox(widget.NewHyperlink("github.com/carlok/pacenotch", repo), widget.NewHyperlink("Report an issue", issues)),
		paragraph(lines[4], th.Dim),
		styled(lines[5], th.Dim, false),
	)
	if text := UpdateText(u.update); text != "" {
		if dl, err := url.Parse(u.updateDownloadURL()); err == nil {
			box.Add(widget.NewHyperlink(text, dl))
		}
		if notes, err := url.Parse(u.update.URL); err == nil {
			box.Add(widget.NewHyperlink("Release notes", notes))
		}
	}
	u.about.SetContent(container.NewPadded(box))
	u.about.Show()
	u.about.RequestFocus()
	bringToFront()
}
