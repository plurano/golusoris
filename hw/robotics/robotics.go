// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package robotics provides helpers for robotic platforms using gobot.
//
// This is a separate go.mod sub-module because gobot pulls CGO adapters for
// various hardware platforms (Arduino, Raspberry Pi, drones).
// Import directly: github.com/golusoris/golusoris/hw/robotics
//
// Usage:
//
//	master := robotics.NewMaster()
//	master.AddRobot(robotics.NewRobot("my-robot", func() {
//	    // robot work function
//	}))
//	return master.Start()
package robotics

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"sync"

	"gobot.io/x/gobot/v2"
)

// Master manages a collection of robots. Its zero value has no robots; copies share registrations.
type Master struct {
	registered *gobot.Robots
}

// registrations guards every Master's list; a package lock keeps Master comparable and its zero value usable.
var registrations sync.Mutex

// NewMaster creates an empty master.
func NewMaster() *Master {
	return &Master{registered: &gobot.Robots{}}
}

// AddRobot registers each non-nil robot pointer once. It is safe to call while Start runs.
func (m *Master) AddRobot(r *gobot.Robot) {
	if r == nil {
		return
	}
	registrations.Lock()
	defer registrations.Unlock()
	if m.registered == nil {
		m.registered = &gobot.Robots{}
	}
	if !slices.Contains(*m.registered, r) {
		*m.registered = append(*m.registered, r)
	}
}

// robots copies the registrations so Start and Stop never share a backing array with AddRobot.
func (m *Master) robots() gobot.Robots {
	registrations.Lock()
	defer registrations.Unlock()
	if m.registered == nil {
		return nil
	}
	return slices.Clone(*m.registered)
}

// Start runs the robots until os.Interrupt, then stops every robot registered by then.
// Stop alone does not unblock it. On startup failure it stops every robot whose startup was attempted.
func (m *Master) Start() error {
	// Gobot's Manager subscribes after startup and never releases its subscription.
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	defer signal.Stop(interrupt)

	robots := m.robots()
	for i, robot := range robots {
		if err := robot.Start(false); err != nil {
			if stopErr := stopRobots(robots[:i+1]); stopErr != nil {
				err = errors.Join(err, stopErr)
			}
			return fmt.Errorf("robotics: start: %w", err)
		}
	}
	<-interrupt
	// Gobot's Manager also stopped robots registered while startup ran.
	robots = m.robots()
	if err := robots.Stop(); err != nil {
		return fmt.Errorf("robotics: start: %w", err)
	}
	return nil
}

// Stop stops all registered robots.
func (m *Master) Stop() error {
	return stopRobots(m.robots())
}

// stopRobots keeps shutdown errors identifiable during startup rollback.
func stopRobots(robots gobot.Robots) error {
	if err := robots.Stop(); err != nil {
		return fmt.Errorf("robotics: stop: %w", err)
	}
	return nil
}

// Robot is a re-export of gobot.Robot.
type Robot = gobot.Robot

// NewRobot creates a gobot robot with the given name and work function.
func NewRobot(name string, work func()) *gobot.Robot {
	return gobot.NewRobot(name, []gobot.Connection{}, []gobot.Device{}, work)
}

// Connection is gobot.Connection.
type Connection = gobot.Connection

// Device is gobot.Device.
type Device = gobot.Device
