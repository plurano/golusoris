// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package gpio

import (
	"errors"
	"math"
	"testing"

	"periph.io/x/conn/v3/driver"
	"periph.io/x/conn/v3/driver/driverreg"
	periphgpio "periph.io/x/conn/v3/gpio"
	"periph.io/x/conn/v3/gpio/gpioreg"
	"periph.io/x/conn/v3/gpio/gpiotest"
	"periph.io/x/conn/v3/i2c"
	"periph.io/x/conn/v3/i2c/i2creg"
	"periph.io/x/conn/v3/physic"
	"periph.io/x/conn/v3/spi"
	"periph.io/x/conn/v3/spi/spireg"
)

const typedNilPinName = "GOLUSORIS_TYPED_NIL_PIN"

type typedNilPin struct{ periphgpio.PinIO }

func (*typedNilPin) Name() string { return typedNilPinName }

type typedNilI2CBus struct{ i2c.BusCloser }

type typedNilSPIPort struct{ spi.PortCloser }

// recordingBus keeps every address forwarded to the driver.
type recordingBus struct {
	i2c.BusCloser
	addresses []uint16
	closes    int
}

// Tx accepts every address so rejection must happen in the wrapper.
func (b *recordingBus) Tx(addr uint16, _, _ []byte) error {
	b.addresses = append(b.addresses, addr)
	return nil
}

// Close exposes duplicate cleanup and lost close errors.
func (b *recordingBus) Close() error {
	b.closes++
	return errClose
}

// recordingPort records driver calls even when the returned connection is nil.
type recordingPort struct {
	spi.PortCloser
	conn   spi.Conn
	speeds []physic.Frequency
	closes int
}

// Connect accepts every frequency so a wrapped value remains observable.
func (p *recordingPort) Connect(speed physic.Frequency, _ spi.Mode, _ int) (spi.Conn, error) {
	p.speeds = append(p.speeds, speed)
	return p.conn, nil
}

// Close exposes duplicate cleanup and lost close errors.
func (p *recordingPort) Close() error {
	p.closes++
	return errClose
}

var errClose = errors.New("close failed")

// namedDriver supplies the identity used in initialization diagnostics.
type namedDriver struct {
	driver.Impl
	name string
}

// String identifies the driver responsible for each error.
func (d namedDriver) String() string { return d.name }

// TestInitReportsFailedDriversOnly distinguishes failed drivers from skipped ones.
//
//nolint:paralleltest // driverreg caches the same state across Init calls.
func TestInitReportsFailedDriversOnly(t *testing.T) {
	state, err := driverreg.Init()
	if err != nil {
		t.Fatal(err)
	}
	saved := *state
	t.Cleanup(func() { *state = saved })
	skipped := errors.New("unsupported host")
	state.Skipped = []driverreg.DriverFailure{{D: namedDriver{name: "unused"}, Err: skipped}}
	if err = Init(); err != nil {
		t.Fatalf("skipped driver: %v", err)
	}
	first, second := errors.New("unavailable"), errors.New("busy")
	state.Failed = []driverreg.DriverFailure{
		{D: namedDriver{name: "one"}, Err: first},
		{D: namedDriver{name: "two"}, Err: second},
	}
	err = Init()
	if !errors.Is(err, first) || !errors.Is(err, second) || errors.Is(err, skipped) {
		t.Fatalf("Init() = %v, want both failures and no skipped driver", err)
	}
	wantErrContains(t, err, "one: unavailable")
	wantErrContains(t, err, "two: busy")
}

// registerAlias removes the process-global alias even after a failed assertion.
func registerAlias(t *testing.T, alias, target string) {
	t.Helper()
	if err := gpioreg.RegisterAlias(alias, target); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := gpioreg.Unregister(alias); err != nil {
			t.Error(err)
		}
	})
}

// TestOpenPinChecksAliasTarget exercises valid and typed-nil alias targets.
//
//nolint:paralleltest // mutates periph's process-global pin registry.
func TestOpenPinChecksAliasTarget(t *testing.T) {
	registerPin(t, &gpiotest.Pin{N: fakePinName, Num: -1})
	registerAlias(t, "good-alias", fakePinName)
	pin := openFakePin(t, "good-alias")
	if err := pin.High(); err != nil || pin.Read() != periphgpio.High {
		t.Fatalf("alias High failed: %v", err)
	}
	if err := pin.Low(); err != nil || pin.Read() != periphgpio.Low {
		t.Fatalf("alias Low failed: %v", err)
	}
	registerPin(t, (*typedNilPin)(nil))
	registerAlias(t, "bad-alias", typedNilPinName)
	if got, err := OpenPin("bad-alias"); got != nil || err == nil {
		t.Fatalf("OpenPin returned %v, %v for a typed-nil target", got, err)
	}
}

//nolint:paralleltest // mutates periph's process-global pin registry.
func TestOpenPinRejectsTypedNilRegistryEntry(t *testing.T) {
	var pin *typedNilPin
	if err := gpioreg.Register(pin); err != nil {
		t.Fatalf("register typed-nil pin: %v", err)
	}
	t.Cleanup(func() {
		if err := gpioreg.Unregister(typedNilPinName); err != nil {
			t.Errorf("unregister typed-nil pin: %v", err)
		}
	})

	if _, err := OpenPin(typedNilPinName); err == nil {
		t.Fatal("OpenPin accepted a typed-nil registry entry")
	}
}

//nolint:paralleltest // mutates periph's process-global I2C registry.
func TestOpenI2CRejectsTypedNilRegistryEntry(t *testing.T) {
	const (
		busNumber = 32001
		busName   = "/dev/i2c-32001"
	)
	if err := i2creg.Register(busName, nil, -1, func() (i2c.BusCloser, error) {
		var bus *typedNilI2CBus
		return bus, nil
	}); err != nil {
		t.Fatalf("register typed-nil I2C bus: %v", err)
	}
	t.Cleanup(func() {
		if err := i2creg.Unregister(busName); err != nil {
			t.Errorf("unregister typed-nil I2C bus: %v", err)
		}
	})

	if _, err := OpenI2C(busNumber); err == nil {
		t.Fatal("OpenI2C accepted a typed-nil registry entry")
	}
}

//nolint:paralleltest // mutates periph's process-global SPI registry.
func TestOpenSPIRejectsTypedNilRegistryEntry(t *testing.T) {
	const portName = "/dev/spidev-golusoris-typed-nil"
	if err := spireg.Register(portName, nil, -1, func() (spi.PortCloser, error) {
		var port *typedNilSPIPort
		return port, nil
	}); err != nil {
		t.Fatalf("register typed-nil SPI port: %v", err)
	}
	t.Cleanup(func() {
		if err := spireg.Unregister(portName); err != nil {
			t.Errorf("unregister typed-nil SPI port: %v", err)
		}
	})

	if _, err := OpenSPI(portName); err == nil {
		t.Fatal("OpenSPI accepted a typed-nil registry entry")
	}
}

// TestI2CTxAddressLimit checks the ten-bit boundary before any bus access.
func TestI2CTxAddressLimit(t *testing.T) {
	t.Parallel()
	raw := &recordingBus{}
	bus := &I2CBus{bus: raw}
	if err := bus.Tx(0x3ff, []byte{1}, nil); err != nil {
		t.Fatal(err)
	}
	err := bus.Tx(0x400, []byte{1}, nil)
	if err == nil || len(raw.addresses) != 1 || raw.addresses[0] != 0x3ff {
		t.Fatalf("Tx(0x400) = %v, addresses = %#x", err, raw.addresses)
	}
	wantErrContains(t, err, "gpio: i2c tx 0x400:")
}

// TestSPIConnectSpeedLimits checks conversion and rejects invalid speeds before Connect.
func TestSPIConnectSpeedLimits(t *testing.T) {
	t.Parallel()
	const maxHz = math.MaxInt64 / int64(physic.Hertz)
	for _, speed := range [...]int64{-1, maxHz + 1} {
		raw := &recordingPort{conn: &testConn{}}
		conn, err := (&SPIPort{port: raw}).Connect(speed, spi.Mode0, fakeSPIBits)
		if conn != nil || err == nil || len(raw.speeds) != 0 {
			t.Errorf("Connect(%d) = %T, %v, driver speeds = %v", speed, conn, err, raw.speeds)
		}
	}
	for _, speed := range [...]int64{0, maxHz} {
		raw := &recordingPort{conn: &testConn{}}
		conn, err := (&SPIPort{port: raw}).Connect(speed, spi.Mode0, fakeSPIBits)
		if err != nil || conn != raw.conn || len(raw.speeds) != 1 || raw.speeds[0] != physic.Frequency(speed)*physic.Hertz {
			t.Errorf("Connect(%d) = %T, %v, driver speeds = %v", speed, conn, err, raw.speeds)
		}
	}
}

// testConn allows a typed-nil connection without accessing hardware.
type testConn struct{ spi.Conn }

// TestSPIConnectRejectsNil checks both forms of nil returned without a driver error.
func TestSPIConnectRejectsNil(t *testing.T) {
	t.Parallel()
	for _, result := range [...]spi.Conn{nil, (*testConn)(nil)} {
		raw := &recordingPort{conn: result}
		conn, err := (&SPIPort{port: raw}).Connect(fakeSPISpeedHz, spi.Mode0, fakeSPIBits)
		if conn != nil || err == nil || len(raw.speeds) != 1 {
			t.Errorf("driver result %T: Connect = %T, %v, calls = %d", result, conn, err, len(raw.speeds))
		}
	}
}

// TestOpenI2CClosesPartialBus verifies cleanup preserves both causes.
//
//nolint:paralleltest // mutates periph's process-global I2C registry.
func TestOpenI2CClosesPartialBus(t *testing.T) {
	raw := &recordingBus{}
	openErr := errors.New("bus setup failed")
	registerI2C(t, fakeBusName, raw, openErr)
	bus, err := OpenI2C(fakeBusNumber)
	if bus != nil || raw.closes != 1 || !errors.Is(err, openErr) || !errors.Is(err, errClose) {
		t.Fatalf("OpenI2C = %v, %v, closes = %d", bus, err, raw.closes)
	}
	wantErrContains(t, err, "gpio: i2c close:")
}

// TestOpenSPIClosesPartialPort verifies cleanup preserves both causes.
//
//nolint:paralleltest // mutates periph's process-global SPI registry.
func TestOpenSPIClosesPartialPort(t *testing.T) {
	raw := &recordingPort{}
	openErr := errors.New("port setup failed")
	registerSPI(t, fakeSPIName, raw, openErr)
	port, err := OpenSPI(fakeSPIName)
	if port != nil || raw.closes != 1 || !errors.Is(err, openErr) || !errors.Is(err, errClose) {
		t.Fatalf("OpenSPI = %v, %v, closes = %d", port, err, raw.closes)
	}
	wantErrContains(t, err, "gpio: spi close:")
}
