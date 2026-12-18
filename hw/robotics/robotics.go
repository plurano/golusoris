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
// An interrupt during startup ends Start once startup returns; a second one terminates the process.
func (m *Master) Start() error {
	// Gobot's Manager subscribes after startup and never releases its subscription.
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	defer signal.Stop(interrupt)

	started := make(chan struct{})
	early := make(chan bool, 1)
	go watchStartup(interrupt, started, early)
	startErr := startAndSignal(started, m.robots())
	interrupted := <-early
	if startErr != nil {
		return fmt.Errorf("robotics: start: %w", startErr)
	}
	if !interrupted {
		<-interrupt
	}
	// Gobot's Manager also stopped robots registered while startup ran.
	if stopErr := stopRobots(m.robots()); stopErr != nil {
		return fmt.Errorf("robotics: start: %w", stopErr)
	}
	return nil
}

// watchStartup takes an interrupt that arrives while robots connect and gives SIGINT back its default
// action, so a repeated interrupt still ends a process whose Connect blocks.
func watchStartup(interrupt chan os.Signal, started <-chan struct{}, early chan<- bool) {
	select {
	case <-interrupt:
		signal.Stop(interrupt)
		early <- true
	case <-started:
		early <- false
	}
}

// startAndSignal closes started on every path, a panic included, so watchStartup always returns.
func startAndSignal(started chan<- struct{}, robots gobot.Robots) error {
	defer close(started)
	return startRobots(robots)
}

// startRobots starts robots in order; on failure it stops every robot whose startup was attempted.
func startRobots(robots gobot.Robots) error {
	for i, robot := range robots {
		if err := robot.Start(false); err != nil {
			return errors.Join(err, stopRobots(robots[:i+1]))
		}
	}
	return nil
}

// Stop stops all registered robots.
func (m *Master) Stop() error {
	return stopRobots(m.robots())
}

// stopRobots stops each robot on its own, so one panicking cleanup cannot skip the others.
func stopRobots(robots gobot.Robots) error {
	errs := make([]error, 0, len(robots))
	for _, robot := range robots {
		errs = append(errs, stopRobot(robot))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("robotics: stop: %w", err)
	}
	return nil
}

// errCleanupPanic marks a robot whose connection or device cleanup panicked.
var errCleanupPanic = errors.New("cleanup panicked")

// stopRobot stops one robot. A robot that never started reduces to Halt plus Finalize, run part by part
// so one panicking adaptor (gobot v2.6.0 mavlink Finalize after a failed Connect) skips no other part.
func stopRobot(robot *gobot.Robot) error {
	if robot.Running() {
		// Only Robot.Stop can end a running robot's work loop; its done channel is unexported.
		return guarded(robot.Name, robot.Stop)
	}
	devices, connections := *robot.Devices(), *robot.Connections()
	errs := make([]error, 0, len(devices)+len(connections))
	for _, device := range devices {
		errs = append(errs, guarded(robot.Name+": "+device.Name(), device.Halt))
	}
	for _, connection := range connections {
		errs = append(errs, guarded(robot.Name+": "+connection.Name(), connection.Finalize))
	}
	return errors.Join(errs...)
}

// guarded runs one cleanup step and turns its panic into an error naming the step.
func guarded(label string, step func() error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%s: %w: %v", label, errCleanupPanic, p)
		}
	}()
	if stepErr := step(); stepErr != nil {
		return fmt.Errorf("%s: %w", label, stepErr)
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
