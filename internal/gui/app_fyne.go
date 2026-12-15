//go:build gui

package gui

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"

	"github.com/carlok/pacenotch/internal/autostart"
	"github.com/carlok/pacenotch/internal/claudecli"
	"github.com/carlok/pacenotch/internal/history"
	"github.com/carlok/pacenotch/internal/instance"
	"github.com/carlok/pacenotch/internal/serve"
	"github.com/carlok/pacenotch/internal/tui"
	"github.com/carlok/pacenotch/internal/update"
	"github.com/carlok/pacenotch/internal/usage"
)

// Main runs `pacenotch gui` (and pacenotch-gui.exe) and returns the exit code.
func Main(ctx context.Context, args []string, version string, stdout, stderr io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintf(stderr, "pacenotch: %v\n", err)
		return 1
	}
	opts, overrides, err := ParseArgs(args)
	if err != nil {
		return fail(err)
	}
	if opts.Help {
		io.WriteString(stdout, Help)
		return 0
	}
	now, err := tui.NowFunc(os.Getenv)
	if err != nil {
		return fail(err)
	}
	loader, err := usage.NewLoader(opts.From, os.Stdin, time.Duration(opts.TTL)*time.Second, now)
	if err != nil {
		return fail(err)
	}
	loader.Backoff = true

	// one GUI at a time: a second launch shows the running window and exits
	var showWindow atomic.Pointer[func()]
	if cache, err := os.UserCacheDir(); err == nil && opts.From == "" {
		lock, first, err := instance.Acquire(instance.SocketPath(cache, os.TempDir()), func() {
			if f := showWindow.Load(); f != nil {
				(*f)()
			}
		})
		switch {
		case err != nil:
			fmt.Fprintf(stderr, "pacenotch: %v; starting anyway\n", err)
		case !first:
			fmt.Fprintln(stdout, "pacenotch is already running: showing its window")
			return 0
		default:
			defer lock.Close()
		}
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	a := app.NewWithID(AppID)
	a.SetIcon(fyne.NewStaticResource("pacenotch.png", EncodePNG(AppIcon(256))))
	ui := NewUI(a, version)
	ui.ApplyOverrides(overrides)
	login := autostart.Default()
	ui.Autostart = login
	if on, _ := login.Enabled(); on {
		login.Repair() // the app may have moved since the login item was written
	}
	settings := ui.Settings.Effective()
	loader.SetTTL(time.Duration(settings.TTL) * time.Second)

	setRefresh := func(bool) {}
	if loader.Source != nil {
		// stop calling the endpoint while an expired token is unchanged, and (setting on)
		// let Claude Code refresh it
		recovering := usage.NewRecoveringSource(loader.Source, nil, now)
		loader.Source = recovering
		refresher := claudecli.NewRefresher()
		setRefresh = func(on bool) {
			if on {
				recovering.SetRefresh(refresher.Refresh)
			} else {
				recovering.SetRefresh(nil)
			}
		}
	}
	setRefresh(settings.RefreshToken)
	latest := &serve.Latest{}
	hist := openHistory(opts.From == "", now)
	ctrl := &Controller{
		Load: loader.Load, Now: now, Band: settings.Band, Publish: ui.Publish, Charts: hist,
		Record: func(res usage.Result, err error, at time.Time) {
			latest.Set(res, err, at)
			if err == nil {
				hist.Observe(res, at) // always, so the charts have data the day they are turned on
			}
		},
	}
	// the local JSON port answers from the last load, so a request never causes a fetch
	ports := &PortSwitch{Start: func(port int) (io.Closer, error) {
		server, err := serve.Start(port, func() ([]byte, bool) { return latest.Report(now(), ctrl.CurrentBand(), version) })
		if err != nil {
			return nil, err
		}
		return server, nil
	}}
	applyPort := func(s Settings) {
		if err := ports.Apply(s.Serve, s.ServePort); err != nil {
			fmt.Fprintf(stderr, "pacenotch: %v\n", err)
		}
	}
	ui.PortStatus = ports.Status
	ui.PortWarning = ports.Problem
	applyPort(settings)
	defer ports.Apply(false, 0)
	var checkUpdates atomic.Bool
	checkUpdates.Store(settings.CheckUpdates)
	updater := &Updater{
		Check: update.NewChecker().Latest, Store: a.Preferences(), Now: time.Now, Version: version,
		Enabled: checkUpdates.Load,
		OnFound: func(rel update.Release) { fyne.Do(func() { ui.SetUpdate(rel) }) },
	}
	ui.OnSettings = func(before, after Settings) {
		if after.CheckUpdates != before.CheckUpdates {
			checkUpdates.Store(after.CheckUpdates)
			if after.CheckUpdates {
				go updater.Tick(ctx)
			} else {
				ui.SetUpdate(update.Release{})
			}
		}
		if after.TTL != before.TTL {
			loader.SetTTL(time.Duration(after.TTL) * time.Second)
		}
		if after.RefreshToken != before.RefreshToken {
			setRefresh(after.RefreshToken)
		}
		if after.Band != before.Band {
			go ctrl.SetBand(after.Band)
		}
		if after.Serve != before.Serve || after.ServePort != before.ServePort {
			applyPort(after)
		}
	}
	ui.OnRefresh = func() { go ctrl.Refresh(ctx, true) }
	show := func() { fyne.Do(ui.ShowWindow) }
	showWindow.Store(&show)
	setReopenHandler(show) // opened again while running
	a.Lifecycle().SetOnStarted(func() {
		startMacApp(ui.DockOn())
		go ctrl.Run(ctx, time.Minute, time.After)  // redraw every 60 s, fetch per TTL
		go updater.Run(ctx, time.Hour, time.After) // at most one GitHub request a day, when enabled
	})
	go func() {
		<-ctx.Done() // Ctrl-C in the launching terminal
		fyne.Do(a.Quit)
	}()
	ui.Start()
	a.Run()
	return 0
}

// openHistory loads the recorded history, or starts an empty one that is not saved: for a
// session reading --from, or when there is no cache folder.
func openHistory(onDisk bool, now func() time.Time) *history.Recorder {
	if onDisk {
		if path, err := history.DefaultPath(); err == nil {
			return history.Open(history.OnDisk(path), now().Unix())
		}
	}
	return history.Open(history.Files{}, now().Unix())
}
