package gui

import (
	"io"
	"sync"

	"github.com/carlok/pacenotch/internal/serve"
)

// PortSwitch turns the local JSON port on and off as the settings say. It remembers why the
// last attempt failed, so Settings can show it. It is safe for concurrent use.
type PortSwitch struct {
	// Start opens the port; serve.Start in the app.
	Start func(port int) (io.Closer, error)

	mu     sync.Mutex
	server io.Closer
	port   int
	err    error
}

// Apply makes the port match the settings and returns why it could not be opened.
func (p *PortSwitch) Apply(on bool, port int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.server != nil && (!on || port != p.port) {
		p.server.Close()
		p.server = nil
	}
	p.err = nil
	if on && p.server == nil {
		server, err := p.Start(port)
		if err != nil {
			p.err = err
			return err
		}
		p.server, p.port = server, port
	}
	return nil
}

// Problem is why the port could not be opened, or "" when there is nothing wrong.
func (p *PortSwitch) Problem() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err == nil {
		return ""
	}
	return "not serving: " + p.err.Error()
}

// Status is the line under the setting.
func (p *PortSwitch) Status() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.err != nil:
		return "not serving: " + p.err.Error()
	case p.server != nil:
		return "serving " + serve.URL(p.port)
	}
	return PortHint
}

// PortHint explains the setting while the port is off.
const PortHint = "programs on this computer can read your usage; no key"
