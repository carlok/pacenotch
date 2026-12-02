# Contributing

Thanks for helping. A change is welcome when it keeps the three promises of the project:
the numbers match the reference script, the token never leaks, and the gates stay green.

## Build and check

You need Go (the version in `go.mod`). The GUI also needs cgo and the platform's GUI
libraries; the CLI is pure Go.

```bash
make test         # race-enabled unit tests
make test-gui     # race-enabled tests of the Fyne glue (needs cgo)
make cover        # unit + end-to-end coverage, merged and gated
make fuzz         # short fuzz runs of every fuzz target
go vet -tags gui ./...
```

On Windows without `make` or bash, use `scripts/build-windows.ps1` to build; run the tests
with `go test`.

## Rules that CI enforces

- **Coverage gates** are in `scripts/coverage-thresholds.txt`. They are never lowered to
  make a change pass; add the test instead. A new package gets its own line.
- **Parity.** `pacenotch`'s terminal output must match `reference/claude-pace.sh`
  byte for byte on every fixture (`testdata/fixtures`). `internal/pace` is a port of its
  jq program, so keep the math and its rounding exactly as they are.
- **Golden files.** After a change in the output or the JSON, run `make golden` and review
  the diff. `testdata/golden` holds the text output, `testdata/golden/json` the JSON.
- **Fixtures** use neutral, made-up values: no real amounts, names or tokens.
- **The token** must never appear in output, errors, logs or files. Don't print or return
  credential data, and extend the canary tests in `internal/usage/security_test.go` and
  `internal/tui/security_test.go` when you add a new output path.
- **The JSON** (`--json` and the local port) has a `schema` number. While it is `1`,
  fields may be added but never renamed, removed or given another type. Unknown values
  are `null`.
- **Side effects** (files, network, the clock, the OS) sit behind small interfaces or
  fields, so tests don't touch the real system.
- **Screenshots.** If a window changes, run `make screenshots`, look at the images in
  `docs/`, and commit them.
- `govulncheck` runs in CI; a reachable vulnerability fails the build.

## Pull requests

Keep a PR to one change. Describe what it does and how you checked it, and say what you
couldn't check (for example a platform you don't have). CI runs on macOS, Windows and Linux.
For a PR from a fork, a maintainer has to approve the workflow run first.

Questions and ideas are welcome as issues.
