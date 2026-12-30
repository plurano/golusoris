//go:build linux && cgo

// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package udev

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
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

// A stalled consumer must not prevent go-udev from reporting its terminal error.
func TestForwardEventsFailureWithFullBuffer(t *testing.T) {
	t.Parallel()
	dev := sysDevice(t, "/sys/devices/virtual/net/lo")
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		devices := make(chan *udevlib.Device, 2)
		devices <- dev
		devices <- dev
		errs := make(chan error)
		events := make(chan Event, 1)
		mon := &Monitor{ch: events}
		go forwardEvents(ctx, devices, errs, events)
		synctest.Wait()

		select {
		case errs <- errEpoll:
		default:
			t.Error("go-udev cannot send the terminal error with a full event buffer")
		}
		close(errs)
		close(devices)
		synctest.Wait()
		if ev, ok := <-mon.Events(); !ok || ev.Subsystem != "net" {
			t.Fatalf("first buffered event = %+v, open = %t, want net", ev, ok)
		}
		if _, ok := <-mon.Events(); ok {
			t.Fatal("Events() still open after terminal error")
		}
	})
}

// A burst can outlast the old receive limit before go-udev checks cancellation.
func TestForwardEventsDrainsBurstAfterCancel(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dev := sysDevice(t, "/sys/devices/virtual/net/lo")
	devices := make(chan *udevlib.Device, 1025)
	for range cap(devices) {
		devices <- dev
	}
	close(devices)
	events := make(chan Event, 1)
	forwardEvents(ctx, devices, nil, events)
	if pending := len(devices); pending != 0 {
		t.Fatalf("%d devices left undrained after cancellation", pending)
	}
	if _, ok := <-events; ok {
		t.Fatal("canceled monitor published an event")
	}
}

// go-udev can keep sending long after cancellation while a burst is in progress.
func TestDrainDevicesOutlastsSlowBurst(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const burstSize = 1025
		ctx, cancel := context.WithCancel(t.Context())
		devices := make(chan *udevlib.Device)
		done := make(chan struct{})
		sent := 0
		go func() {
			defer close(done)
			defer close(devices)
			var dev udevlib.Device
			for range burstSize {
				time.Sleep(time.Second)
				select {
				case devices <- &dev:
					sent++
				case <-ctx.Done():
					return
				}
			}
		}()

		drainDevices(devices, nil)
		cancel()
		<-done
		if sent != burstSize {
			t.Fatalf("drainDevices returned after %d of %d sends", sent, burstSize)
		}
	})
}

// An error proves that go-udev is still running, so it restarts the idle limit like a device.
func TestDrainDevicesErrorRestartsIdleLimit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const gap = drainTimeout * 3 / 4
		ctx, cancel := context.WithCancel(t.Context())
		devices := make(chan *udevlib.Device)
		errs := make(chan error)
		done := make(chan struct{})
		received := false
		go func() {
			defer close(done)
			defer close(devices)
			time.Sleep(gap)
			select {
			case errs <- errEpoll:
			case <-ctx.Done():
				return
			}
			time.Sleep(gap)
			var dev udevlib.Device
			select {
			case devices <- &dev:
				received = true
			case <-ctx.Done():
			}
		}()

		drainDevices(devices, errs)
		cancel()
		<-done
		if !received {
			t.Fatal("drainDevices returned before the device that followed an error")
		}
	})
}

// Counting receives alone cannot bound a wait on silent channels.
func TestDrainDevicesStopsWhenProducerStalls(t *testing.T) {
	t.Parallel()
	for name, send := range map[string]func(chan<- *udevlib.Device, chan<- error){
		"silent":       func(chan<- *udevlib.Device, chan<- error) {},
		"after device": func(devices chan<- *udevlib.Device, _ chan<- error) { devices <- nil },
		"after error":  func(_ chan<- *udevlib.Device, errs chan<- error) { errs <- errEpoll },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				devices := make(chan *udevlib.Device)
				defer close(devices)
				errs := make(chan error)
				done := make(chan struct{})
				go func() {
					drainDevices(devices, errs)
					close(done)
				}()
				send(devices, errs)
				synctest.Sleep(closeWait)
				select {
				case <-done:
				default:
					t.Fatal("drainDevices still waiting for a stalled producer")
				}
			})
		})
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

// Reject invalid input before a background goroutine dereferences the context.
func TestNewMonitorRejectsNilContext(t *testing.T) {
	t.Parallel()
	mon, err := NewMonitor(nil) //nolint:staticcheck // Exercise the nil guard.
	if mon != nil || err == nil {
		t.Fatalf("NewMonitor(nil) = (%v, %v), want nil monitor and error", mon, err)
	}
}

// TestNewMonitorWithCanceledContext checks that a canceled context yields a stopped monitor with a closed stream.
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
	select {
	case _, ok := <-mon.Events():
		if ok {
			t.Fatal("already canceled monitor delivered an event")
		}
	default:
		t.Fatal("already canceled monitor returned an open channel")
	}
}
