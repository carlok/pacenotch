package gui

import (
	"errors"
	"io"
	"slices"
	"strconv"
	"testing"
)

type fakePort struct {
	log  *[]string
	port int
}

func (f fakePort) Close() error {
	*f.log = append(*f.log, "close "+strconv.Itoa(f.port))
	return nil
}

func TestPortSwitch(t *testing.T) {
	var log []string
	var fail error
	p := &PortSwitch{Start: func(port int) (io.Closer, error) {
		log = append(log, "start "+strconv.Itoa(port))
		if fail != nil {
			return nil, fail
		}
		return fakePort{&log, port}, nil
	}}
	step := func(on bool, port int, status string, want ...string) {
		t.Helper()
		log = nil
		err := p.Apply(on, port)
		if !slices.Equal(log, want) || p.Status() != status || (err != nil) != (fail != nil && on) {
			t.Errorf("Apply(%v, %d): %q status %q err %v", on, port, log, p.Status(), err)
		}
	}
	step(false, 5000, PortHint)
	step(true, 5000, "serving http://127.0.0.1:5000/usage", "start 5000")
	step(true, 5000, "serving http://127.0.0.1:5000/usage") // unchanged: left running
	step(true, 5001, "serving http://127.0.0.1:5001/usage", "close 5000", "start 5001")
	step(false, 5001, PortHint, "close 5001")
	fail = errors.New("address in use")
	step(true, 5002, "not serving: address in use", "start 5002")
	step(false, 5002, PortHint)
	fail = nil
	step(true, 5002, "serving http://127.0.0.1:5002/usage", "start 5002")

	if p.Problem() != "" {
		t.Errorf("no problem while serving: %q", p.Problem())
	}
	fail = errors.New("address in use")
	step(true, 5003, "not serving: address in use", "close 5002", "start 5003")
	if p.Problem() != "not serving: address in use" {
		t.Errorf("problem %q", p.Problem())
	}
	fail = nil
	p.Apply(false, 0)
	if p.Problem() != "" {
		t.Errorf("turning it off clears the problem: %q", p.Problem())
	}
}
