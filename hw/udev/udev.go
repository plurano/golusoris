//go:build linux && cgo

// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package udev

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"time"

	udevlib "github.com/jochenvg/go-udev"
)

const (
	// Match the width of libudev's event sequence number on every architecture.
	maxMonitorEvents uint64 = math.MaxUint64
	// Allow go-udev's one-second epoll wait plus a second for pending sends.
	drainTimeout = 2 * time.Second
)

var errNilContext = errors.New("context is nil")

// NewMonitor creates and starts a udev monitor. Call Events() to receive events.
// The monitor stops and closes Events when ctx is cancelled or when go-udev's
// event loop fails. An already canceled context returns a stopped monitor.
func NewMonitor(ctx context.Context) (*Monitor, error) {
	if ctx == nil {
		return nil, fmt.Errorf("udev: create monitor: %w", errNilContext)
	}
	ch := make(chan Event, 64)
	select {
	case <-ctx.Done():
		close(ch)
		return &Monitor{ch: ch}, nil
	default:
	}
	u := udevlib.Udev{}
	mon := u.NewMonitorFromNetlink("udev")
	if mon == nil {
		return nil, errors.New("udev: create monitor")
	}
	monitorCtx, cancel := context.WithCancel(ctx)
	devCh, errCh, err := mon.DeviceChan(monitorCtx)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("udev: start monitor: %w", err)
	}
	go func() {
		defer cancel()
		forwardEvents(monitorCtx, devCh, errCh, ch)
	}()
	return &Monitor{ch: ch}, nil
}

// Close the public stream before waiting for go-udev to stop.
func forwardEvents(
	ctx context.Context,
	devices <-chan *udevlib.Device,
	errs <-chan error,
	events chan<- Event,
) {
	defer drainDevices(devices, errs)
	defer close(events)
	for i := uint64(0); i < maxMonitorEvents && ctx.Err() == nil; i++ {
		select {
		case dev, ok := <-devices:
			if !ok || !sendEvent(ctx, events, eventFromDevice(dev), errs) {
				return
			}
		case err := <-errs:
			if err == nil {
				return
			}
			// go-udev sends at most one epoll error, then closes both channels; the next receive ends this loop.
		case <-ctx.Done():
			return
		}
	}
}

// go-udev ignores cancellation during sends, so cleanup needs its own deadline.
func drainDevices(devices <-chan *udevlib.Device, errs <-chan error) {
	ctx, cancel := context.WithTimeout(context.Background(), drainTimeout)
	defer cancel()
	for i := uint64(0); i < maxMonitorEvents && ctx.Err() == nil; i++ {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-devices:
			if !ok {
				return
			}
		case _, ok := <-errs:
			if !ok {
				errs = nil // a closed channel would win every select; devices still closes after it
			}
		}
	}
}

func eventFromDevice(dev *udevlib.Device) Event {
	props := make(map[string]string)
	maps.Copy(props, dev.Properties())
	return Event{
		Action:     dev.Action(),
		Subsystem:  dev.Subsystem(),
		DevNode:    dev.Devnode(),
		Properties: props,
	}
}
