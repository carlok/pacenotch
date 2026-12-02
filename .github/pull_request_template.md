## What and why

<!-- What does this change, and why? -->

## How it was checked

<!-- Commands you ran, platforms you tried. Say what you could not check. -->

## Checklist

- [ ] `make test`, `make test-gui` (if the GUI changed), `make cover` and `go vet -tags gui ./...` pass
- [ ] Coverage thresholds are not lowered; new code has tests
- [ ] Output or JSON changed: `make golden` was run and the diff reviewed
- [ ] The token cannot reach any output, error, log or file
- [ ] Window changed: `make screenshots` was run and the images look right
- [ ] README updated if behaviour or options changed
