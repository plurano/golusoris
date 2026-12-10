//go:build linux && cgo

// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package udev

import (
	"context"
	"errors"
	"testing"
	"time"

	udevlib "github.com/jochenvg/go-udev"
)

const (
	closeWait            = 5 * time.Second
	maxEventsBeforeClose = 1024
)

var errEpoll = errors.New("epoll wait failed")

func sysDevice(t *testing.T, syspath string) *udevlib.Device {
	t.Helper()
	u := udevlib.Udev{}
	dev := u.NewDeviceFromSyspath(syspath)
	if dev == nil {
		t.Fatalf("NewDeviceFromSyspath(%q) = nil", syspath)
	}
	return dev
}

func waitClosed(t *testing.T, events <-chan Event) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), closeWait)
	defer cancel()
	for range maxEventsBeforeClose {
		select {
		case _, ok := <-events:
			if !ok {
				return
			}
		case <-ctx.Done():
			t.Fatalf("Events() still open after %v", closeWait)
		}
	}
	t.Fatalf("Events() not closed after %d events", maxEventsBeforeClose)
}

func waitDone(t *testing.T, done <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), closeWait)
	defer cancel()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatalf("forwardEvents still running after %v", closeWait)
	}
}

func TestEventFromDeviceNetInterface(t *testing.T) {
	t.Parallel()
	dev := sysDevice(t, "/sys/devices/virtual/net/lo")
	ev := eventFromDevice(dev)
	if ev.Subsystem != "net" {
		t.Fatalf("Subsystem = %q, want %q", ev.Subsystem, "net")
	}
	if ev.DevNode != "" {
		t.Fatalf("DevNode = %q, want empty", ev.DevNode)
	}
	if ev.Action != "" {
		t.Fatalf("Action = %q, want empty", ev.Action)
	}
	if got := ev.Properties["INTERFACE"]; got != "lo" {
		t.Fatalf("Properties[INTERFACE] = %q, want %q", got, "lo")
	}
}

func TestEventFromDeviceCharDevNode(t *testing.T) {
	t.Parallel()
	dev := sysDevice(t, "/sys/devices/virtual/mem/null")
	ev := eventFromDevice(dev)
	if ev.Subsystem != "mem" {
		t.Fatalf("Subsystem = %q, want %q", ev.Subsystem, "mem")
	}
	if ev.DevNode != "/dev/null" {
		t.Fatalf("DevNode = %q, want %q", ev.DevNode, "/dev/null")
	}
}

func TestForwardEventsForwardsUntilDevicesClose(t *testing.T) {
	t.Parallel()
	devices := make(chan *udevlib.Device, 2)
	devices <- sysDevice(t, "/sys/devices/virtual/net/lo")
	devices <- sysDevice(t, "/sys/devices/virtual/mem/null")
	close(devices)

	events := make(chan Event, 2)
	forwardEvents(t.Context(), devices, nil, events)

	ev1, ok := <-events
	if !ok {
		t.Fatal("events closed before first event")
	}
	if ev1.Subsystem != "net" {
		t.Fatalf("first event Subsystem = %q, want %q", ev1.Subsystem, "net")
	}
	ev2, ok := <-events
	if !ok {
		t.Fatal("events closed before second event")
	}
	if ev2.Subsystem != "mem" {
		t.Fatalf("second event Subsystem = %q, want %q", ev2.Subsystem, "mem")
	}
	if _, ok := <-events; ok {
		t.Fatal("events still open after all forwarded")
	}
}

func TestForwardEventsKeepsListeningAfterError(t *testing.T) {
	t.Parallel()
	devices := make(chan *udevlib.Device)
	errs := make(chan error)
	events := make(chan Event, 1)

	done := make(chan struct{})
	go func() {
		forwardEvents(t.Context(), devices, errs, events)
		close(done)
	}()

	errs <- errEpoll
	devices <- sysDevice(t, "/sys/devices/virtual/net/lo")

	ev, ok := <-events
	if !ok {
		t.Fatal("events closed unexpectedly")
	}
	if ev.Subsystem != "net" {
		t.Fatalf("Subsystem = %q, want %q", ev.Subsystem, "net")
	}

	close(devices)
	waitDone(t, done)
	waitClosed(t, events)
}

func TestForwardEventsStopsWhenErrorsClose(t *testing.T) {
	t.Parallel()
	devices := make(chan *udevlib.Device)
	errs := make(chan error)
	events := make(chan Event, 1)

	done := make(chan struct{})
	go func() {
		forwardEvents(t.Context(), devices, errs, events)
		close(done)
	}()

	close(errs)
	waitClosed(t, events)
	close(devices)
	waitDone(t, done)
}

func TestForwardEventsStopsOnNilError(t *testing.T) {
	t.Parallel()
	devices := make(chan *udevlib.Device)
	errs := make(chan error)
	events := make(chan Event, 1)

	done := make(chan struct{})
	go func() {
		forwardEvents(t.Context(), devices, errs, events)
		close(done)
	}()

	errs <- nil
	waitClosed(t, events)
	close(devices)
	waitDone(t, done)
}

func TestForwardEventsStopsWhenConsumerGone(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	devices := make(chan *udevlib.Device)
	events := make(chan Event)

	done := make(chan struct{})
	go func() {
		forwardEvents(ctx, devices, nil, events)
		close(done)
	}()

	devices <- sysDevice(t, "/sys/devices/virtual/net/lo")
	cancel()
	close(devices)
	waitDone(t, done)

	if _, ok := <-events; ok {
		t.Fatal("expected closed events channel, got open")
	}
}

func TestForwardEventsDrainsDevicesAfterCancel(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	dev := sysDevice(t, "/sys/devices/virtual/net/lo")
	devices := make(chan *udevlib.Device)
	sent := make(chan struct{})
	go func() {
		devices <- dev
		close(devices)
		close(sent)
	}()

	events := make(chan Event, 1)
	forwardEvents(ctx, devices, nil, events)

	deadline, cancelDeadline := context.WithTimeout(t.Context(), closeWait)
	defer cancelDeadline()

	select {
	case <-sent:
	case <-deadline.Done():
		<-devices
		t.Fatal("go-udev sender still blocked after forwardEvents returned")
	}

	if _, ok := <-events; ok {
		t.Fatal("expected closed events channel, got open")
	}
}

func TestForwardEventsDrainsErrorAfterCancel(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	devices := make(chan *udevlib.Device)
	errs := make(chan error)
	go func() { // go-udev's exit order: its one epoll error, then close errs, then close devices.
		errs <- errEpoll
		close(errs)
		close(devices)
	}()

	events := make(chan Event, 1)
	done := make(chan struct{})
	go func() {
		forwardEvents(ctx, devices, errs, events)
		close(done)
	}()

	deadline, cancelDeadline := context.WithTimeout(t.Context(), closeWait)
	defer cancelDeadline()

	select {
	case <-done:
	case <-deadline.Done():
		<-errs
		t.Fatal("forwardEvents still draining while go-udev's error send is pending")
	}

	if _, ok := <-events; ok {
		t.Fatal("expected closed events channel, got open")
	}
}

func TestNewMonitorStopsOnCancel(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	mon, err := NewMonitor(ctx)
	if err != nil {
		t.Fatalf("NewMonitor() error = %v, want nil", err)
	}
	cancel()
	waitClosed(t, mon.Events())
}

func TestNewMonitorWithCanceledContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	mon, err := NewMonitor(ctx)
	if err != nil {
		t.Fatalf("NewMonitor() error = %v, want nil", err)
	}
	if mon == nil {
		t.Fatal("NewMonitor() = nil monitor, want non-nil")
	}
	waitClosed(t, mon.Events())
}
