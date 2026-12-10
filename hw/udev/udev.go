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

	udevlib "github.com/jochenvg/go-udev"
)

// maxDrainAfterStop caps the receives that free go-udev's sender after forwarding stops.
const maxDrainAfterStop = 1024

// NewMonitor creates and starts a udev monitor. Call Events() to receive events.
// The monitor stops and closes Events when ctx is cancelled or when go-udev's
// event loop fails.
func NewMonitor(ctx context.Context) (*Monitor, error) {
	u := udevlib.Udev{}
	mon := u.NewMonitorFromNetlink("udev")
	if mon == nil {
		return nil, errors.New("udev: create monitor")
	}
	devCh, errCh, err := mon.DeviceChan(ctx)
	if err != nil {
		return nil, fmt.Errorf("udev: start monitor: %w", err)
	}
	ch := make(chan Event, 64)
	go forwardEvents(ctx, devCh, errCh, ch)
	return &Monitor{ch: ch}, nil
}

func forwardEvents(
	ctx context.Context,
	devices <-chan *udevlib.Device,
	errs <-chan error,
	events chan<- Event,
) {
	defer drainDevices(devices, errs)
	defer close(events)
	for ctx.Err() == nil {
		select {
		case dev, ok := <-devices:
			if !ok || !sendEvent(ctx, events, eventFromDevice(dev)) {
				return
			}
		case err, ok := <-errs:
			if !ok || err == nil {
				return
			}
			// go-udev sends at most one epoll error, then closes both channels; the next receive ends this loop.
		case <-ctx.Done():
			return
		}
	}
}

// drainDevices frees go-udev's sender, which ignores ctx while it sends a device or its one error; go-udev closes
// errs, then devices, at its next epoll wake.
func drainDevices(devices <-chan *udevlib.Device, errs <-chan error) {
	for range maxDrainAfterStop {
		select {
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
