// Package serve answers GET /usage on 127.0.0.1 with pacenotch's JSON report, so other
// programs and agents on this computer can read the numbers.
//
// It has no key: anything local can read it. It listens on the loopback address only, and
// it keeps web pages out: a request must name this server in its Host header (so a DNS
// name rebound to 127.0.0.1 is refused) and must not carry an Origin header; no CORS header
// is ever sent. A request never causes a fetch: the answer is built from the last result
// the app loaded, with pace, age and reset times computed at the time of the request.
package serve

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/carlok/pacenotch/internal/report"
	"github.com/carlok/pacenotch/internal/usage"
)

const (
	// DefaultPort is the port used unless another one is chosen.
	DefaultPort = 47615
	// Path is the only page served.
	Path = "/usage"
	host = "127.0.0.1"
)

// Provider returns the JSON to answer with, and whether it holds numbers (200) or says why
// there are none (503).
type Provider func() (body []byte, ok bool)

// Latest keeps the last load result and reports it as of any later moment. The zero value
// is ready to use and safe for concurrent use.
type Latest struct {
	mu   sync.Mutex
	res  usage.Result
	err  error
	at   time.Time
	have bool
}

// Set records the outcome of a load made at time at.
func (l *Latest) Set(res usage.Result, err error, at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.res, l.err, l.at, l.have = res, err, at, true
}

// Report encodes the last result as of now. The data's age includes the time since it was
// loaded.
func (l *Latest) Report(now time.Time, band float64, version string) ([]byte, bool) {
	l.mu.Lock()
	res, err, at, have := l.res, l.err, l.at, l.have
	l.mu.Unlock()

	fail := func(msg string, auth bool) ([]byte, bool) {
		out, _ := report.Encode(report.Fail(msg, auth, now, version)) // strings and bools only
		return out, false
	}
	switch {
	case !have:
		return fail("no data yet", false)
	case err != nil:
		le, isLoad := err.(*usage.LoadError)
		return fail(err.Error(), isLoad && le.Auth)
	}
	if res.Age >= 0 {
		res.Age += max(0, now.Unix()-at.Unix())
	}
	rep, err := report.Build(res, now, band, version)
	if err != nil {
		return fail(err.Error(), false)
	}
	out, err := report.Encode(rep)
	if err != nil {
		return fail(usage.ErrInvalidJSON.Error(), false)
	}
	return out, true
}

// Handler serves p for a server listening on the given port.
func Handler(p Provider, port int) http.Handler {
	suffix := ":" + strconv.Itoa(port)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		_, hasOrigin := r.Header["Origin"]
		switch {
		case r.Host != host+suffix && !strings.EqualFold(r.Host, "localhost"+suffix):
			http.Error(w, "unknown host", http.StatusForbidden)
		case hasOrigin:
			http.Error(w, "web pages may not read this", http.StatusForbidden)
		case r.URL.Path != Path:
			http.Error(w, "not found: try "+Path, http.StatusNotFound)
		case r.Method != http.MethodGet && r.Method != http.MethodHead:
			h.Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		default:
			body, ok := p()
			h.Set("Content-Type", "application/json; charset=utf-8")
			if !ok {
				w.WriteHeader(http.StatusServiceUnavailable)
			}
			w.Write(body)
		}
	})
}

// Server is a running local port.
type Server struct {
	srv  *http.Server
	port int
	done chan struct{}
}

// Start listens on 127.0.0.1 and serves p until Close. Port 0 picks a free port.
func Start(port int, p Provider) (*Server, error) {
	ln, err := net.Listen("tcp4", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("cannot listen on %s:%d: %w", host, port, err)
	}
	s := &Server{port: ln.Addr().(*net.TCPAddr).Port, done: make(chan struct{})}
	s.srv = &http.Server{
		Handler:           Handler(p, s.port),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8 << 10,
		ErrorLog:          log.New(io.Discard, "", 0), // never log what a client sent
	}
	go func() {
		defer close(s.done)
		s.srv.Serve(ln) // returns when Close closes the listener
	}()
	return s, nil
}

// Port is the port being listened on.
func (s *Server) Port() int { return s.port }

// URL is where the report is served.
func (s *Server) URL() string { return URL(s.port) }

// Close stops the server and frees the port.
func (s *Server) Close() error {
	err := s.srv.Close()
	<-s.done
	return err
}

// URL is the address of the report on a port.
func URL(port int) string { return "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + Path }
