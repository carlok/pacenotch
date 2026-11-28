package tui

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/carlok/pacenotch/internal/serve"
	"github.com/carlok/pacenotch/internal/usage"
)

// ServeCommand is the first argument of `pacenotch serve`.
const ServeCommand = "serve"

// serveTTL is how long `serve` reuses data before fetching again, as in the GUI.
const serveTTL = 180

// serveTick is how often `serve` asks the loader for data; the TTL decides when it fetches.
const serveTick = time.Minute

// parseServeArgs reads the flags of `serve`: --port, plus the ones that choose the data.
func parseServeArgs(args []string) (Options, int, error) {
	port := serve.DefaultPort
	var rest []string
	for i := 0; i < len(args); i++ {
		name, value, inline := strings.Cut(args[i], "=")
		if name != "--port" {
			rest = append(rest, args[i])
			continue
		}
		if !inline && i+1 < len(args) {
			i++
			value = args[i]
		}
		n, err := strconv.Atoi(value)
		if err != nil || !digitsRe.MatchString(value) || n > 65535 {
			return Options{}, 0, errors.New("--port needs a number from 0 to 65535")
		}
		port = n
	}
	o, err := ParseArgs(rest, serveTTL)
	if err != nil || o.Help {
		return o, port, err
	}
	if o.Compact || o.Watch || o.Raw || o.JSON || o.ASCII || o.Width >= 0 || o.Color != "auto" {
		return o, port, errors.New("serve takes only --port, -b, --ttl, --from and --refresh-token")
	}
	if o.From == "-" {
		return o, port, errors.New("serve cannot read standard input: give --from a file")
	}
	return o, port, nil
}

// serveMain is `pacenotch serve`: the local port without the GUI. It keeps the data fresh
// like watch mode does and runs until interrupted.
func serveMain(d Deps, args []string) int {
	fail := func(err error) int {
		fmt.Fprintf(d.Stderr, "%s: %v\n", Program, err)
		return 1
	}
	opts, port, err := parseServeArgs(args)
	if err != nil {
		return fail(err)
	}
	if opts.Help {
		io.WriteString(d.Stdout, Help)
		return 0
	}
	if opts.Version {
		fmt.Fprintf(d.Stdout, "%s %s\n", Program, d.Version)
		return 0
	}
	now, err := NowFunc(d.Getenv)
	if err != nil {
		return fail(err)
	}
	loader, err := d.NewLoader(opts.From, d.Stdin, time.Duration(opts.TTL)*time.Second, now)
	if err != nil {
		return fail(err)
	}
	loader.Backoff = true
	if loader.Source != nil {
		var refresh = d.Refresh
		if !opts.RefreshToken && d.Getenv(RefreshEnv) != "1" {
			refresh = nil
		}
		loader.Source = usage.NewRecoveringSource(loader.Source, refresh, now)
	}

	var latest serve.Latest
	srv, err := serve.Start(port, func() ([]byte, bool) { return latest.Report(now(), opts.Band, d.Version) })
	if err != nil {
		return fail(err)
	}
	defer srv.Close()
	fmt.Fprintf(d.Stderr, "%s: serving %s (this computer only, no key; Ctrl-C to stop)\n", Program, srv.URL())

	problem := "" // the last load problem printed, so each one is said once
	for {
		res, err := loader.Load(d.Ctx, false)
		if d.Ctx.Err() != nil {
			return 0
		}
		latest.Set(res, err, now())
		said := res.Err
		if err != nil {
			said = err.Error()
		}
		if said != "" && said != problem {
			fmt.Fprintf(d.Stderr, "%s: %s\n", Program, said)
		}
		problem = said
		select {
		case <-d.Ctx.Done():
			return 0
		case <-d.After(serveTick):
		}
	}
}
