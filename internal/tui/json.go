package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/carlok/pacenotch/internal/report"
	"github.com/carlok/pacenotch/internal/usage"
)

// jsonReport is `--json`: every metric as one JSON object, with the exit code of the normal
// one-off view. When there is nothing to show, stdout still gets JSON (ok: false) and
// stderr the usual line.
func jsonReport(d Deps, opts Options, loader *usage.Loader, now func() time.Time) int {
	res, err := loader.Load(d.Ctx, false)
	if err == nil {
		var rep report.Report
		if rep, err = report.Build(res, now(), opts.Band, d.Version); err == nil {
			var out []byte
			if out, err = report.Encode(rep); err == nil {
				d.Stdout.Write(out)
				if rep.WeeklyAhead {
					return 2
				}
				return 0
			}
			err = usage.ErrInvalidJSON
		}
	}
	var le *usage.LoadError
	auth := errors.As(err, &le) && le.Auth
	if out, eerr := report.Encode(report.Fail(err.Error(), auth, now(), d.Version)); eerr == nil {
		d.Stdout.Write(out)
	}
	fmt.Fprintf(d.Stderr, "%s: %v\n", Program, err)
	authTip(d, le, opts.RefreshToken || d.Getenv(RefreshEnv) == "1")
	return 1
}

// authTip tells how to recover from a rejected token.
func authTip(d Deps, le *usage.LoadError, refresh bool) {
	if le != nil && strings.HasPrefix(le.Msg, "HTTP 401") && !refresh {
		fmt.Fprintf(d.Stderr, "%s: tip: --refresh-token lets Claude Code refresh an expired token\n", Program)
	}
}
