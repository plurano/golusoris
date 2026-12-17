// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package gpio

import (
	"errors"
	"strings"
	"testing"

	periphgpio "periph.io/x/conn/v3/gpio"
	"periph.io/x/conn/v3/gpio/gpioreg"
	"periph.io/x/conn/v3/gpio/gpiotest"
	"periph.io/x/conn/v3/i2c"
	"periph.io/x/conn/v3/i2c/i2creg"
	"periph.io/x/conn/v3/i2c/i2ctest"
	"periph.io/x/conn/v3/spi"
	"periph.io/x/conn/v3/spi/spireg"
	"periph.io/x/conn/v3/spi/spitest"
)

const (
	fakePinName    = "GOLUSORIS_FAKE_PIN"
	failingPinName = "GOLUSORIS_FAILING_PIN"
	fakeBusNumber  = 32002
	fakeBusName    = "/dev/i2c-32002"
	fakeSPIName    = "/dev/spidev-golusoris-fake"
	fakeI2CAddr    = 0x48
	fakeI2CReg     = 0x01
	fakeI2CValue   = 0x2a
	fakeSPISpeedHz = 1_000_000
	fakeSPIBits    = 8
)

var errOutFailed = errors.New("out failed")

// failingPin is a registered fake pin whose output always fails.
type failingPin struct{ *gpiotest.Pin }

func (*failingPin) Out(periphgpio.Level) error { return errOutFailed }

func registerPin(t *testing.T, pin periphgpio.PinIO) {
	t.Helper()
	if err := gpioreg.Register(pin); err != nil {
		t.Fatalf("register pin %s: %v", pin.Name(), err)
	}
	t.Cleanup(func() {
		if err := gpioreg.Unregister(pin.Name()); err != nil {
			t.Errorf("unregister pin %s: %v", pin.Name(), err)
		}
	})
}

// registerI2C allows an opener to return a partially initialized bus on failure.
func registerI2C(t *testing.T, name string, bus i2c.BusCloser, openErr error) {
	t.Helper()
	if err := i2creg.Register(name, nil, -1, func() (i2c.BusCloser, error) { return bus, openErr }); err != nil {
		t.Fatalf("register I2C bus %s: %v", name, err)
	}
	t.Cleanup(func() {
		if err := i2creg.Unregister(name); err != nil {
			t.Errorf("unregister I2C bus %s: %v", name, err)
		}
	})
}

// registerSPI allows an opener to return a partially initialized port on failure.
func registerSPI(t *testing.T, name string, port spi.PortCloser, openErr error) {
	t.Helper()
	if err := spireg.Register(name, nil, -1, func() (spi.PortCloser, error) { return port, openErr }); err != nil {
		t.Fatalf("register SPI port %s: %v", name, err)
	}
	t.Cleanup(func() {
		if err := spireg.Unregister(name); err != nil {
			t.Errorf("unregister SPI port %s: %v", name, err)
		}
	})
}

// playbackBus expects one write of fakeI2CReg to fakeI2CAddr and answers fakeI2CValue.
func playbackBus() *i2ctest.Playback {
	return &i2ctest.Playback{
		Ops:       []i2ctest.IO{{Addr: fakeI2CAddr, W: []byte{fakeI2CReg}, R: []byte{fakeI2CValue}}},
		DontPanic: true,
	}
}

func wantErrContains(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want one containing %q", err, want)
	}
}

func openFakePin(t *testing.T, name string) *Pin {
	t.Helper()
	pin, err := OpenPin(name)
	if err != nil {
		t.Fatalf("OpenPin(%q) = %v", name, err)
	}
	return pin
}

func openFakeI2C(t *testing.T, number int) *I2CBus {
	t.Helper()
	bus, err := OpenI2C(number)
	if err != nil {
		t.Fatalf("OpenI2C(%d) = %v", number, err)
	}
	return bus
}

func TestInitWithoutDriversSucceeds(t *testing.T) {
	t.Parallel()
	if err := Init(); err != nil {
		t.Fatalf("Init() with no registered driver = %v, want nil", err)
	}
}

//nolint:paralleltest // mutates periph's process-global pin registry.
func TestOpenPinHighLowRead(t *testing.T) {
	registerPin(t, &gpiotest.Pin{N: fakePinName, Num: -1})
	pin := openFakePin(t, fakePinName)
	if err := pin.High(); err != nil {
		t.Fatalf("High() = %v", err)
	}
	if got := pin.Read(); got != periphgpio.High {
		t.Fatalf("Read() after High() = %v, want High", got)
	}
	if err := pin.Low(); err != nil {
		t.Fatalf("Low() = %v", err)
	}
	if got := pin.Read(); got != periphgpio.Low {
		t.Fatalf("Read() after Low() = %v, want Low", got)
	}
}

func TestOpenPinUnknownName(t *testing.T) {
	t.Parallel()
	_, err := OpenPin("GOLUSORIS_NO_SUCH_PIN")
	wantErrContains(t, err, `gpio: pin "GOLUSORIS_NO_SUCH_PIN" not found`)
}

//nolint:paralleltest // mutates periph's process-global pin registry.
func TestPinOutErrorIsWrapped(t *testing.T) {
	registerPin(t, &failingPin{Pin: &gpiotest.Pin{N: failingPinName, Num: -1}})
	pin := openFakePin(t, failingPinName)
	drives := []struct {
		prefix string
		drive  func() error
	}{{"gpio: high:", pin.High}, {"gpio: low:", pin.Low}}
	for _, tc := range drives {
		got := tc.drive()
		if !errors.Is(got, errOutFailed) {
			t.Fatalf("%s error = %v, want it to wrap %v", tc.prefix, got, errOutFailed)
		}
		wantErrContains(t, got, tc.prefix)
	}
}

// TestI2CTxReadsPlayback checks that Tx reads the recorded register value and the bus closes cleanly.
//
//nolint:paralleltest // mutates periph's process-global I2C registry.
func TestI2CTxReadsPlayback(t *testing.T) {
	registerI2C(t, fakeBusName, playbackBus(), nil)
	bus := openFakeI2C(t, fakeBusNumber)
	read := make([]byte, 1)
	if err := bus.Tx(fakeI2CAddr, []byte{fakeI2CReg}, read); err != nil {
		t.Fatalf("Tx() = %v", err)
	}
	if read[0] != fakeI2CValue {
		t.Fatalf("Tx() read %#x, want %#x", read[0], fakeI2CValue)
	}
	if err := bus.Close(); err != nil {
		t.Fatalf("Close() after the expected Tx = %v", err)
	}
}

//nolint:paralleltest // mutates periph's process-global I2C registry.
func TestI2CTxWrongAddressIsWrapped(t *testing.T) {
	registerI2C(t, fakeBusName, playbackBus(), nil)
	bus := openFakeI2C(t, fakeBusNumber)
	wantErrContains(t, bus.Tx(fakeI2CAddr+1, []byte{fakeI2CReg}, make([]byte, 1)), "gpio: i2c tx 0x49:")
	wantErrContains(t, bus.Close(), "gpio: i2c close:")
}

// TestOpenI2CBusZero checks that bus number 0 opens /dev/i2c-0.
//
//nolint:paralleltest // mutates periph's process-global I2C registry.
func TestOpenI2CBusZero(t *testing.T) {
	registerI2C(t, "/dev/i2c-0", &i2ctest.Playback{DontPanic: true}, nil)
	bus := openFakeI2C(t, 0)
	if err := bus.Close(); err != nil {
		t.Fatalf("Close() = %v", err)
	}
}

func TestOpenI2CUnregisteredBus(t *testing.T) {
	t.Parallel()
	for _, number := range []int{32003, -1} {
		_, err := OpenI2C(number)
		wantErrContains(t, err, "gpio: open i2c ")
	}
}

// TestSPIConnectOnceThenFails checks that a second Connect on one port returns a wrapped error.
//
//nolint:paralleltest // mutates periph's process-global SPI registry.
func TestSPIConnectOnceThenFails(t *testing.T) {
	registerSPI(t, fakeSPIName, &spitest.Playback{DontPanic: true}, nil)
	port, err := OpenSPI(fakeSPIName)
	if err != nil {
		t.Fatalf("OpenSPI(%q) = %v", fakeSPIName, err)
	}
	conn, err := port.Connect(fakeSPISpeedHz, spi.Mode0, fakeSPIBits)
	if err != nil || conn == nil {
		t.Fatalf("Connect() = %v, %v; want a connection", conn, err)
	}
	_, err = port.Connect(fakeSPISpeedHz, spi.Mode0, fakeSPIBits)
	wantErrContains(t, err, "gpio: spi connect:")
	err = port.Close()
	if err != nil {
		t.Fatalf("Close() = %v", err)
	}
}

func TestOpenSPIUnregisteredPort(t *testing.T) {
	t.Parallel()
	_, err := OpenSPI("/dev/spidev-golusoris-missing")
	wantErrContains(t, err, "gpio: open spi /dev/spidev-golusoris-missing:")
}
