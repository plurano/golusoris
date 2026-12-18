// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package robotics

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"gobot.io/x/gobot/v2"
)

// interruptSelf sends one interrupt while the last robot is still connecting.
func interruptSelf(t *testing.T) {
	t.Helper()
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatalf("find own process: %v", err)
	}
	defer func() {
		if err := self.Release(); err != nil {
			t.Errorf("release own process: %v", err)
		}
	}()
	if err := self.Signal(os.Interrupt); err != nil {
		t.Fatalf("send interrupt: %v", err)
	}
}

// TestMasterRunsRobotWorkUntilInterrupt checks a single interrupt during startup.
//
//nolint:paralleltest // os.Interrupt reaches every test in the process.
func TestMasterRunsRobotWorkUntilInterrupt(t *testing.T) {
	if err := interruptDuringStartup(t, nil); err != nil {
		t.Fatalf("Start() = %v", err)
	}
}

// TestMasterInterruptWrapsStopError checks that cleanup errors still identify Start.
//
//nolint:paralleltest // os.Interrupt reaches every test in the process.
func TestMasterInterruptWrapsStopError(t *testing.T) {
	err := interruptDuringStartup(t, errFinalize)
	if !errors.Is(err, errFinalize) || !strings.HasPrefix(err.Error(), "robotics: start:") {
		t.Fatalf("Start() = %v, want wrapped finalization error", err)
	}
}

// interruptDuringStartup holds a connection open until the interrupt is delivered.
func interruptDuringStartup(t *testing.T, finalizeErr error) error {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("windows: a process cannot send os.Interrupt to itself")
	}
	// Protect the test process even if Start fails to subscribe.
	guard := make(chan os.Signal, 1)
	signal.Notify(guard, os.Interrupt)
	t.Cleanup(func() { signal.Stop(guard) })

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	m := NewMaster()
	worked := make(chan struct{})
	fromWork := &recordingConn{}
	worker := NewRobot("worker-bot", func() {
		m.AddRobot(gobot.NewRobot("from-work", []Connection{fromWork}))
		close(worked)
	})
	m.AddRobot(worker)
	late := &recordingConn{}
	last := &recordingConn{finalizeErr: finalizeErr, connect: func() error {
		m.AddRobot(gobot.NewRobot("late", []Connection{late}))
		select {
		case <-guard:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	m.AddRobot(gobot.NewRobot("last", []Connection{last}))
	done := make(chan error, 1)
	go func() { done <- m.Start() }()

	select {
	case <-worked:
		interruptSelf(t)
	case <-ctx.Done():
		t.Fatal("robot work did not run after Start")
	}
	select {
	case err := <-done:
		if worker.Running() {
			t.Fatal("worker still running after interrupt")
		}
		last.checkCalls(t, 1, 1)
		late.checkCalls(t, 0, 1)
		fromWork.checkCalls(t, 0, 1)
		return err
	case <-ctx.Done():
		interruptSelf(t)
		t.Fatal("Start missed the interrupt delivered during startup")
		return nil
	}
}

// TestMasterStopWithoutStart covers empty and zero-value masters.
func TestMasterStopWithoutStart(t *testing.T) {
	t.Parallel()
	if err := NewMaster().Stop(); err != nil {
		t.Fatalf("Stop() on an unstarted master error = %v", err)
	}
	var zero Master
	if err := zero.Stop(); err != nil {
		t.Fatalf("zero Master.Stop() = %v", err)
	}
}

var (
	errConnect  = errors.New("connect refused")
	errFinalize = errors.New("finalize failed")
)

// recordingConn counts hardware calls even when a lifecycle operation fails.
type recordingConn struct {
	connect     func() error
	finalizeErr error
	connects    int
	finalizes   int
}

// Name supplies the label Gobot includes in errors.
func (*recordingConn) Name() string { return "test" }

// SetName keeps the test label fixed.
func (*recordingConn) SetName(string) {}

// Connect records each attempt before invoking the configured behavior.
func (c *recordingConn) Connect() error {
	c.connects++
	if c.connect != nil {
		return c.connect()
	}
	return nil
}

// Finalize records repeated cleanup even when returning an error.
func (c *recordingConn) Finalize() error {
	c.finalizes++
	return c.finalizeErr
}

// checkCalls distinguishes a missed operation from a repeated one.
func (c *recordingConn) checkCalls(t *testing.T, connects, finalizes int) {
	t.Helper()
	if c.connects != connects || c.finalizes != finalizes {
		t.Errorf("connects, finalizes = (%d, %d), want (%d, %d)", c.connects, c.finalizes, connects, finalizes)
	}
}

// TestMasterStartWrapsRobotError covers a failure on the first robot.
func TestMasterStartWrapsRobotError(t *testing.T) {
	t.Parallel()
	m := NewMaster()
	broken := &recordingConn{connect: func() error { return errConnect }}
	m.AddRobot(gobot.NewRobot("broken-bot", []Connection{broken}))

	err := m.Start()
	if !errors.Is(err, errConnect) || !strings.HasPrefix(err.Error(), "robotics: start") {
		t.Fatalf("Start() error = %v, want robotics: start wrapping %v", err, errConnect)
	}
	broken.checkCalls(t, 1, 1)
}

// TestMasterStartRollsBack checks both causes and the exact boundary of cleanup.
func TestMasterStartRollsBack(t *testing.T) {
	t.Parallel()
	m := NewMaster()
	first := NewRobot("", nil)
	ready := &recordingConn{finalizeErr: errFinalize}
	if first.AddConnection(ready) != ready {
		t.Fatal("failed to attach the first connection")
	}
	broken := &recordingConn{connect: func() error { return errConnect }}
	untouched := &recordingConn{}
	m.AddRobot(first)
	m.AddRobot(gobot.NewRobot("broken", []Connection{broken}))
	m.AddRobot(gobot.NewRobot("unused", []Connection{untouched}))

	err := m.Start()
	if !errors.Is(err, errConnect) || !errors.Is(err, errFinalize) || !strings.Contains(err.Error(), "robotics: stop:") {
		t.Errorf("Start() = %v, want both connect and stop failures", err)
	}
	if first.Running() {
		t.Error("first robot still running after rollback")
	}
	ready.checkCalls(t, 1, 1)
	broken.checkCalls(t, 1, 1)
	untouched.checkCalls(t, 0, 0)
}

// TestMasterStopRegistrations distinguishes repeated pointers from equal names.
func TestMasterStopRegistrations(t *testing.T) {
	t.Parallel()
	m := NewMaster()
	first := &recordingConn{finalizeErr: errFinalize}
	second := &recordingConn{}
	robot := gobot.NewRobot("same", []Connection{first})
	m.AddRobot(robot)
	m.AddRobot(robot)
	m.AddRobot(gobot.NewRobot("same", []Connection{second}))
	if err := m.Stop(); !errors.Is(err, errFinalize) || !strings.HasPrefix(err.Error(), "robotics: stop:") {
		t.Fatalf("Stop() = %v, want wrapped finalization error", err)
	}
	first.checkCalls(t, 0, 1)
	second.checkCalls(t, 0, 1)
}

// TestMasterNilRobot verifies that an absent registration cannot break shutdown.
func TestMasterNilRobot(t *testing.T) {
	t.Parallel()
	m := NewMaster()
	m.AddRobot(nil)
	if err := m.Stop(); err != nil {
		t.Fatalf("Stop() after nil registration = %v", err)
	}
}

// TestMasterComparableCopiesShare keeps Master comparable and its copies on one registration list, as with gobot.Manager.
func TestMasterComparableCopiesShare(t *testing.T) {
	t.Parallel()
	m := NewMaster()
	c := *m
	if c != *m {
		t.Fatal("a Master copy does not compare equal to its source")
	}
	r := NewRobot("shared", nil)
	c.AddRobot(r)
	if got := m.robots(); len(got) != 1 || got[0] != r {
		t.Fatalf("source robots = %v, want the robot added through its copy", got)
	}
}

// panicConn mimics gobot v2.6.0 mavlink.Adaptor: Connect fails before the port is set, Finalize dereferences it.
type panicConn struct {
	recordingConn
	port io.ReadWriteCloser
}

// Finalize panics with a nil pointer dereference when Connect never assigned the port.
func (c *panicConn) Finalize() error {
	c.finalizes++
	return c.port.Close()
}

// TestMasterStartRollbackSurvivesCleanupPanic checks that a panicking cleanup becomes an error and skips no robot.
func TestMasterStartRollbackSurvivesCleanupPanic(t *testing.T) {
	t.Parallel()
	m := NewMaster()
	first := &recordingConn{}
	broken := &panicConn{connect: func() error { return errConnect }}
	later := &recordingConn{}
	untouched := &recordingConn{}
	m.AddRobot(gobot.NewRobot("first", []Connection{first}))
	m.AddRobot(gobot.NewRobot("mavlink", []Connection{broken, later}))
	m.AddRobot(gobot.NewRobot("unused", []Connection{untouched}))

	err := m.Start()
	if !errors.Is(err, errConnect) || !errors.Is(err, errCleanupPanic) || !strings.Contains(err.Error(), "mavlink:") {
		t.Fatalf("Start() = %v, want the connect error and the named cleanup panic", err)
	}
	first.checkCalls(t, 1, 1)
	broken.checkCalls(t, 1, 1)
	later.checkCalls(t, 1, 1)
	untouched.checkCalls(t, 0, 0)
}

// panicDevice halts by panicking, like an adaptor cleanup that dereferences unset state.
type panicDevice struct{ recordingConn }

// Start is never reached in these tests.
func (*panicDevice) Start() error { return nil }

// Halt panics after counting the call.
func (d *panicDevice) Halt() error {
	d.finalizes++
	panic("halt on unset state")
}

// Connection is unused by gobot for a device without one.
func (*panicDevice) Connection() Connection { return nil }

// TestMasterStopRecoversEachPart checks that one panicking device or connection skips no later part of the same robot.
func TestMasterStopRecoversEachPart(t *testing.T) {
	t.Parallel()
	m := NewMaster()
	device := &panicDevice{}
	broken := &panicConn{}
	after := &recordingConn{}
	m.AddRobot(gobot.NewRobot("mavlink", []Connection{broken, after}, []Device{device}))
	err := m.Stop()
	if !errors.Is(err, errCleanupPanic) || !strings.Contains(err.Error(), "halt on unset state") {
		t.Fatalf("Stop() = %v, want both cleanup panics", err)
	}
	device.checkCalls(t, 0, 1)
	broken.checkCalls(t, 0, 1)
	after.checkCalls(t, 0, 1)
}

// TestStartAndSignalClosesOnPanic checks that a panicking robot start still releases watchStartup.
func TestStartAndSignalClosesOnPanic(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	robot := gobot.NewRobot("panics", []Connection{&recordingConn{connect: func() error { panic("connect panicked") }}})
	func() {
		defer func() {
			if recover() == nil {
				t.Error("startAndSignal() did not propagate the start panic")
			}
		}()
		if err := startAndSignal(started, gobot.Robots{robot}); err != nil {
			t.Errorf("startAndSignal() = %v, want a panic", err)
		}
	}()
	select {
	case <-started:
	default:
		t.Fatal("started stayed open after a start panic")
	}
}

// TestMasterStopSurvivesCleanupPanic checks that Stop reaches every robot after one cleanup panics.
func TestMasterStopSurvivesCleanupPanic(t *testing.T) {
	t.Parallel()
	m := NewMaster()
	broken := &panicConn{}
	after := &recordingConn{}
	m.AddRobot(gobot.NewRobot("mavlink", []Connection{broken}))
	m.AddRobot(gobot.NewRobot("after", []Connection{after}))
	if err := m.Stop(); !errors.Is(err, errCleanupPanic) || !strings.HasPrefix(err.Error(), "robotics: stop:") {
		t.Fatalf("Stop() = %v, want wrapped cleanup panic", err)
	}
	broken.checkCalls(t, 0, 1)
	after.checkCalls(t, 0, 1)
}

// blockedStartupEnv selects the child role of TestMasterRepeatedInterruptEndsBlockedStartup.
const blockedStartupEnv = "GOLUSORIS_ROBOTICS_BLOCKED_STARTUP"

// TestMasterRepeatedInterruptEndsBlockedStartup checks that interrupts still end a process whose Connect never returns.
//
//nolint:paralleltest // the child process receives os.Interrupt.
func TestMasterRepeatedInterruptEndsBlockedStartup(t *testing.T) {
	if os.Getenv(blockedStartupEnv) == "1" {
		blockedStartupChild()
		return
	}
	if runtime.GOOS == "windows" {
		t.Skip("windows: os.Interrupt cannot be sent to another process")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd, waited := startBlockedChild(ctx, t)
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for range 200 {
		if err := cmd.Process.Signal(os.Interrupt); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Fatalf("interrupt child: %v", err)
		}
		select {
		case err := <-waited:
			checkInterruptExit(t, err)
			return
		case <-tick.C:
		}
	}
	t.Fatal("interrupts did not end a startup blocked in Connect")
}

// startBlockedChild reruns this test binary as a child and returns once its Connect blocks.
func startBlockedChild(ctx context.Context, t *testing.T) (*exec.Cmd, <-chan error) {
	t.Helper()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMasterRepeatedInterruptEndsBlockedStartup$")
	cmd.Env = append(os.Environ(), blockedStartupEnv+"=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("child stdout: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "connecting\n" {
		t.Fatalf("child readiness line = %q, %v", line, err)
	}
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	return cmd, waited
}

// checkInterruptExit accepts only termination by SIGINT, not a clean or failing test exit.
func checkInterruptExit(t *testing.T, err error) {
	t.Helper()
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("child exit = %v, want termination by interrupt", err)
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGINT {
		t.Fatalf("child exit = %v, want termination by SIGINT", err)
	}
}

// blockedStartupChild starts a robot whose Connect never returns.
func blockedStartupChild() {
	m := NewMaster()
	never := make(chan struct{})
	m.AddRobot(gobot.NewRobot("blocked", []Connection{&recordingConn{connect: func() error {
		if _, err := os.Stdout.WriteString("connecting\n"); err != nil {
			panic(err)
		}
		<-never
		return nil
	}}}))
	err := m.Start()
	panic(fmt.Sprintf("Start() = %v; want termination by SIGINT", err))
}
