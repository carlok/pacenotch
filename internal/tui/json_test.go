package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/carlok/pacenotch/internal/usage"
)

// TestGoldenJSON compares `--json` for every fixture with testdata/golden/json. `make golden`
// regenerates them; review the diff: the field names are a public format.
func TestGoldenJSON(t *testing.T) {
	for _, name := range fixtureNames(t) {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, "--from", "-", "--json")
			h.deps.Stdin = strings.NewReader(string(readFixture(t, name)))
			if code := h.run(); (code != 0 && code != 2) || h.stderr.String() != "" {
				t.Fatalf("exit %d, stderr %q", code, h.stderr)
			}
			path := filepath.Join("..", "..", "testdata", "golden", "json", name+".json")
			if *update {
				os.MkdirAll(filepath.Dir(path), 0o755)
				if err := os.WriteFile(path, []byte(h.stdout.String()), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (run make golden)", err)
			}
			if got := h.stdout.String(); got != string(want) {
				t.Errorf("output differs from %s (run make golden and review the diff)\n%s", path, firstDiff(string(want), got))
			}
		})
	}
}

func decode(t *testing.T, s string) (m struct {
	OK          bool `json:"ok"`
	Error       any  `json:"error"`
	AuthError   bool `json:"auth_error"`
	WeeklyAhead bool `json:"weekly_ahead"`
	Data        struct {
		Source string `json:"source"`
		Stale  bool   `json:"stale"`
		Error  string `json:"error"`
	} `json:"data"`
}) {
	t.Helper()
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("not JSON: %v\n%q", err, s)
	}
	return m
}

func TestJSONFromTheAPI(t *testing.T) {
	h := newHarness(t, "--json", "-c", "--width", "3", "--color", "always", "--ascii") // display flags are ignored
	if code := h.run(); code != 2 || h.stderr.String() != "" {
		t.Fatalf("exit %d, stderr %q", code, h.stderr)
	}
	if m := decode(t, h.stdout.String()); !m.OK || !m.WeeklyAhead || m.Data.Source != "api" || strings.Contains(h.stdout.String(), "\x1b") {
		t.Fatalf("%+v\n%s", m, h.stdout)
	}

	again := newHarness(t, "--json", "-b", "20") // within the TTL, and a wide band
	again.dir = h.dir
	again.deps.NewLoader = loaderWith(h.dir, again.src)
	if code := again.run(); code != 0 || again.src.Calls() != 0 || decode(t, again.stdout.String()).Data.Source != "cache" {
		t.Fatalf("cached, on pace: exit %d, calls %d\n%s", code, again.src.Calls(), again.stdout)
	}

	failing := &usage.FetchError{Status: 500, Msg: "HTTP 500 from usage endpoint"}
	for _, args := range [][]string{{"--json"}, {"--raw"}} {
		s := newHarness(t, args...)
		s.src = &fakeSource{err: failing}
		s.deps.NewLoader = loaderWith(h.dir, s.src)
		s.env[NowEnv] = strconv.Itoa(testNow + 3600)
		code := s.run()
		if args[0] == "--json" {
			if m := decode(t, s.stdout.String()); code != 2 || !m.Data.Stale || m.Data.Source != "cache" || m.Data.Error != failing.Msg || s.stderr.String() != "" {
				t.Errorf("stale --json: exit %d %+v, stderr %q", code, m, s.stderr)
			}
			continue
		}
		// --raw: the same stdout and exit code as ever, plus a warning on stderr
		fresh := newHarness(t, "--raw")
		fresh.run()
		if code != 0 || s.stdout.String() != fresh.stdout.String() || fresh.stderr.String() != "" ||
			s.stderr.String() != "pacenotch: STALE 1h 0m old: HTTP 500 from usage endpoint\n" {
			t.Errorf("stale --raw: exit %d, stderr %q\n%s", code, s.stderr, s.stdout)
		}
	}
}

func TestJSONFailures(t *testing.T) {
	h := newHarness(t, "--json")
	h.src.err = &usage.FetchError{Status: 401, Msg: "HTTP 401: token rejected (start Claude Code once to refresh it)"}
	code := h.run()
	if m := decode(t, h.stdout.String()); code != 1 || m.OK || !m.AuthError || m.Error != h.src.err.Error() ||
		!strings.Contains(h.stderr.String(), h.src.err.Error()) || !strings.Contains(h.stderr.String(), "tip: --refresh-token") {
		t.Errorf("auth: exit %d %+v, stderr %q", code, m, h.stderr)
	}

	for name, args := range map[string][]string{"bad input": {"--json", "--from", "-"}, "missing file": {"--json", "--from", "/no/such/file"}} {
		h := newHarness(t, args...)
		h.deps.Stdin = strings.NewReader("{nope")
		code := h.run()
		if m := decode(t, h.stdout.String()); code != 1 || m.OK || m.AuthError || h.stderr.String() == "" {
			t.Errorf("%s: exit %d %+v", name, code, m)
		}
	}
}
