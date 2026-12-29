// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package audio_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/plurano/golusoris/media/audio"
)

// fixtures live in testdata/, generated from a 1 kHz tone (see AGENTS.md).
const (
	fixWAV         = "sine.wav"
	fixMP3         = "sine.mp3"
	fixOGG         = "sine.ogg"
	fixFLAC        = "sine.flac"
	fixAIFF        = "sine.aiff"
	fixSineSilence = "sine_silence.wav" // 1.5 s tone + 1.5 s silence
)

func discardLogger() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}

func newAnalyzer(t *testing.T, opts audio.Options) audio.Analyzer {
	t.Helper()
	a, err := audio.NewAnalyzer(opts, discardLogger())
	if err != nil {
		t.Fatalf("NewAnalyzer: %v", err)
	}
	return a
}

func openFixture(t *testing.T, name string) *os.File {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("open fixture %s: %v", name, err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return b
}

type trackingReadSeeker struct {
	*bytes.Reader
	reads     int
	bytesRead int
}

func (r *trackingReadSeeker) Read(p []byte) (int, error) {
	r.reads++
	n, err := r.Reader.Read(p)
	r.bytesRead += n
	return n, err
}

type trackingReader struct {
	data  []byte
	reads int
}

func (r *trackingReader) Read(p []byte) (int, error) {
	r.reads++
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

func TestNewAnalyzer(t *testing.T) {
	t.Parallel()
	if _, err := audio.NewAnalyzer(audio.Options{}, nil); err == nil {
		t.Fatal("expected error for nil logger")
	}
	// A non-positive cap is lenient: it falls back to the package default.
	if _, err := audio.NewAnalyzer(audio.Options{MaxDecodedBytes: -1}, discardLogger()); err != nil {
		t.Fatalf("negative MaxDecodedBytes should fall back to default: %v", err)
	}
	if _, err := audio.NewAnalyzer(audio.Options{}, discardLogger()); err != nil {
		t.Fatalf("zero options should be valid: %v", err)
	}
	if _, err := audio.NewAnalyzer(audio.Options{
		DefaultPeakBuckets: 5,
		MaxPeakBuckets:     4,
	}, discardLogger()); err == nil {
		t.Fatal("default buckets above maximum should fail")
	}
}

func TestNewAnalyzerRejectsUnsupportedBackend(t *testing.T) {
	t.Parallel()
	for _, backend := range []string{"ffmpeg", "purego", " pureGo "} {
		_, err := audio.NewAnalyzer(audio.Options{Backend: backend}, discardLogger())
		if err == nil {
			t.Errorf("NewAnalyzer(Backend=%q) error = nil, want unsupported-backend error", backend)
		}
	}
	for _, backend := range []string{"", "pureGo"} {
		if _, err := audio.NewAnalyzer(audio.Options{Backend: backend}, discardLogger()); err != nil {
			t.Errorf("NewAnalyzer(Backend=%q) error = %v, want nil", backend, err)
		}
	}
}

type probeTestCase struct {
	name   string
	file   string
	format audio.Format
}

var probeTests = []probeTestCase{
	{"wav", fixWAV, audio.FormatWAV},
	{"mp3", fixMP3, audio.FormatMP3},
	{"ogg", fixOGG, audio.FormatOGG},
	{"flac", fixFLAC, audio.FormatFLAC},
	{"aiff", fixAIFF, audio.FormatAIFF},
}

// runProbeTestCase verifies probe analysis for a single audio fixture.
func runProbeTestCase(t *testing.T, a audio.Analyzer, tt probeTestCase) {
	t.Helper()
	info, err := a.Probe(context.Background(), openFixture(t, tt.file), "")
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if info.Format != tt.format {
		t.Errorf("Format = %q, want %q", info.Format, tt.format)
	}
	if info.SampleRate != 44100 {
		t.Errorf("SampleRate = %d, want 44100", info.SampleRate)
	}
	if info.Channels != 2 {
		t.Errorf("Channels = %d, want 2", info.Channels)
	}
	// Fixtures are ~3 s; compressed formats add small encoder padding.
	if info.Duration < 2900*time.Millisecond || info.Duration > 3200*time.Millisecond {
		t.Errorf("Duration = %s, want ~3s", info.Duration)
	}
}

func TestProbe(t *testing.T) {
	t.Parallel()
	a := newAnalyzer(t, audio.Options{})
	for _, tt := range probeTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			runProbeTestCase(t, a, tt)
		})
	}
}

func TestProbeHintWins_OverSniffOnlyWhenInconclusive(t *testing.T) {
	t.Parallel()
	// Magic-byte sniff must override a lying hint: MP3 bytes, hint says WAV.
	a := newAnalyzer(t, audio.Options{})
	info, err := a.Probe(context.Background(), openFixture(t, fixMP3), audio.FormatWAV)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if info.Format != audio.FormatMP3 {
		t.Errorf("sniff should win: Format = %q, want mp3", info.Format)
	}
}

func TestProbeMaxDuration(t *testing.T) {
	t.Parallel()
	a := newAnalyzer(t, audio.Options{MaxDuration: time.Second})
	_, err := a.Probe(context.Background(), openFixture(t, fixWAV), audio.FormatWAV)
	if !errors.Is(err, audio.ErrTooLong) {
		t.Fatalf("expected ErrTooLong, got %v", err)
	}
}

func TestProbeSeekableReadsHeadersOnly(t *testing.T) {
	t.Parallel()
	for _, name := range []string{fixWAV, fixAIFF} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			data := readFixture(t, name)
			source := &trackingReadSeeker{Reader: bytes.NewReader(data)}
			a := newAnalyzer(t, audio.Options{})

			if _, err := a.Probe(context.Background(), source, ""); err != nil {
				t.Fatalf("Probe() error = %v", err)
			}
			if source.bytesRead > 4096 {
				t.Fatalf("Probe() read %d bytes from seekable input; want header-only <= 4096", source.bytesRead)
			}
		})
	}
}

func TestEncodedInputBoundaryAllFormats(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		file string
	}{
		{name: "wav", file: fixWAV},
		{name: "mp3", file: fixMP3},
		{name: "ogg", file: fixOGG},
		{name: "flac", file: fixFLAC},
		{name: "aiff", file: fixAIFF},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			data := readFixture(t, tt.file)
			maxInputBytes := int64(len(data))
			a := newAnalyzer(t, audio.Options{MaxInputBytes: maxInputBytes})

			info, err := a.Probe(context.Background(), bytes.NewReader(data), "")
			if err != nil {
				t.Fatalf("Probe(exact input limit): %v", err)
			}
			if info.Duration <= 0 {
				t.Fatal("Probe(exact input limit) lost seekable duration")
			}

			over := append(append([]byte(nil), data...), 0)
			source := &trackingReadSeeker{Reader: bytes.NewReader(over)}
			_, err = a.Probe(context.Background(), source, "")
			if !errors.Is(err, audio.ErrInputTooLarge) {
				t.Fatalf("Probe(input limit + 1) error = %v; want ErrInputTooLarge", err)
			}
			if source.reads != 0 {
				t.Fatalf("Probe(input limit + 1) reads = %d; want 0 before decoder construction", source.reads)
			}
		})
	}
}

func TestDecodeMethodsHonorCancellationBeforeInputRead(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a := newAnalyzer(t, audio.Options{})
	for _, tt := range []struct {
		name string
		call func(io.Reader) error
	}{
		{
			name: "waveform",
			call: func(r io.Reader) error {
				_, err := a.Waveform(ctx, r, audio.FormatOGG, 32)
				return err
			},
		},
		{
			name: "loudness",
			call: func(r io.Reader) error {
				_, err := a.Loudness(ctx, r, audio.FormatFLAC)
				return err
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			source := &trackingReader{data: []byte("must not be read")}
			err := tt.call(source)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("call error = %v; want context.Canceled", err)
			}
			if source.reads != 0 {
				t.Fatalf("reads = %d; want 0", source.reads)
			}
		})
	}
}

func TestProbeRejectsForgedWAVChannelCount(t *testing.T) {
	t.Parallel()
	for _, channels := range []uint16{audio.DefaultMaxChannels + 1, 65535} {
		data := readFixture(t, fixWAV)
		fmtOffset := bytes.Index(data, []byte("fmt "))
		if fmtOffset < 0 || fmtOffset+12 > len(data) {
			t.Fatal("WAV fixture has no complete fmt chunk")
		}
		binary.LittleEndian.PutUint16(data[fmtOffset+10:fmtOffset+12], channels)

		a := newAnalyzer(t, audio.Options{})
		_, err := a.Probe(context.Background(), bytes.NewReader(data), audio.FormatWAV)
		if !errors.Is(err, audio.ErrCorrupt) {
			t.Fatalf("Probe(channels=%d) error = %v, want ErrCorrupt", channels, err)
		}
	}
}

type waveformTestCase struct {
	name string
	file string
}

var waveformTests = []waveformTestCase{
	{"wav", fixWAV},
	{"mp3", fixMP3},
	{"ogg", fixOGG},
	{"flac", fixFLAC},
	{"aiff", fixAIFF},
}

// assertWaveformBuckets verifies bucket counts and bounds in waveform peak data.
func assertWaveformBuckets(t *testing.T, ps audio.PeakSet, buckets int) {
	t.Helper()
	if ps.Buckets != buckets || len(ps.Min) != buckets || len(ps.Max) != buckets {
		t.Fatalf("buckets = %d, len(min) = %d, len(max) = %d, want %d",
			ps.Buckets, len(ps.Min), len(ps.Max), buckets)
	}
	var sawSignal bool
	for i := range buckets {
		if ps.Min[i] < -1 || ps.Max[i] > 1 {
			t.Fatalf("bucket %d out of [-1,1]: min=%f max=%f", i, ps.Min[i], ps.Max[i])
		}
		if ps.Min[i] > ps.Max[i] {
			t.Fatalf("bucket %d: min %f > max %f", i, ps.Min[i], ps.Max[i])
		}
		if ps.Max[i] > 0 {
			sawSignal = true
		}
	}
	if !sawSignal {
		t.Error("expected non-zero peaks for a tone fixture")
	}
}

// runWaveformTestCase runs waveform generation and validation for a single fixture.
func runWaveformTestCase(t *testing.T, a audio.Analyzer, tt waveformTestCase, buckets int) {
	t.Helper()
	ps, err := a.Waveform(context.Background(), openFixture(t, tt.file), "", buckets)
	if err != nil {
		t.Fatalf("Waveform: %v", err)
	}
	assertWaveformBuckets(t, ps, buckets)
}

func TestWaveform(t *testing.T) {
	t.Parallel()
	a := newAnalyzer(t, audio.Options{})
	const buckets = 128
	for _, tt := range waveformTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			runWaveformTestCase(t, a, tt, buckets)
		})
	}
}

func TestWaveformDefaultBuckets(t *testing.T) {
	t.Parallel()
	a := newAnalyzer(t, audio.Options{DefaultPeakBuckets: 256})
	ps, err := a.Waveform(context.Background(), openFixture(t, fixWAV), audio.FormatWAV, 0)
	if err != nil {
		t.Fatalf("Waveform: %v", err)
	}
	if ps.Buckets != 256 {
		t.Errorf("Buckets = %d, want 256 (default)", ps.Buckets)
	}
}

func TestWaveformRejectsBucketsAboveLimitBeforeInputRead(t *testing.T) {
	t.Parallel()
	a := newAnalyzer(t, audio.Options{DefaultPeakBuckets: 4, MaxPeakBuckets: 4})
	_, err := a.Waveform(context.Background(), bytes.NewReader(nil), "", 5)
	if !errors.Is(err, audio.ErrInputTooLarge) {
		t.Fatalf("Waveform error = %v; want ErrInputTooLarge", err)
	}
}

func TestWaveformRejectsNegativeBucketsBeforeInputRead(t *testing.T) {
	t.Parallel()
	a := newAnalyzer(t, audio.Options{})
	r := &trackingReader{data: []byte("not audio")}
	_, err := a.Waveform(context.Background(), r, "", -1)
	if !errors.Is(err, audio.ErrInputTooLarge) {
		t.Fatalf("Waveform error = %v; want ErrInputTooLarge", err)
	}
	if r.reads != 0 {
		t.Fatalf("input reads = %d, want 0", r.reads)
	}
}

func TestWaveformSilentRegion(t *testing.T) {
	t.Parallel()
	// First half is tone, second half is digital silence.
	a := newAnalyzer(t, audio.Options{})
	const buckets = 64
	ps, err := a.Waveform(context.Background(), openFixture(t, fixSineSilence), audio.FormatWAV, buckets)
	if err != nil {
		t.Fatalf("Waveform: %v", err)
	}
	if ps.Max[10] == 0 {
		t.Error("tone region should have non-zero peaks")
	}
	if ps.Max[buckets-5] != 0 || ps.Min[buckets-5] != 0 {
		t.Errorf("silent region should be ~0, got min=%f max=%f",
			ps.Min[buckets-5], ps.Max[buckets-5])
	}
}

func TestLoudness(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		file string
	}{
		{"wav", fixWAV},
		{"mp3", fixMP3},
		{"ogg", fixOGG},
		{"flac", fixFLAC},
		{"aiff", fixAIFF},
	}
	a := newAnalyzer(t, audio.Options{})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			l, err := a.Loudness(context.Background(), openFixture(t, tt.file), "")
			if err != nil {
				t.Fatalf("Loudness: %v", err)
			}
			// The fixture tone measures ~-24 LUFS across every codec; allow a
			// wide band so encoder differences don't make this flaky.
			if l.IntegratedLUFS < -30 || l.IntegratedLUFS > -18 {
				t.Errorf("IntegratedLUFS = %.2f, want ~-24", l.IntegratedLUFS)
			}
			if l.TruePeakDBTP > 0 {
				t.Errorf("TruePeakDBTP = %.2f, want < 0 dBTP", l.TruePeakDBTP)
			}
		})
	}
}

func TestLoudnessCrossCodecConsistency(t *testing.T) {
	t.Parallel()
	// The same tone in WAV (44.1k, resampled) and OGG must measure within 1 LU.
	a := newAnalyzer(t, audio.Options{})
	wav, err := a.Loudness(context.Background(), openFixture(t, fixWAV), audio.FormatWAV)
	if err != nil {
		t.Fatalf("wav: %v", err)
	}
	ogg, err := a.Loudness(context.Background(), openFixture(t, fixOGG), audio.FormatOGG)
	if err != nil {
		t.Fatalf("ogg: %v", err)
	}
	if diff := wav.IntegratedLUFS - ogg.IntegratedLUFS; diff > 1 || diff < -1 {
		t.Errorf("LUFS mismatch wav=%.2f ogg=%.2f (resampler/decoder drift)",
			wav.IntegratedLUFS, ogg.IntegratedLUFS)
	}
}

func TestRobustness(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		data []byte
		hint audio.Format
		want error
	}{
		{"zero-byte", nil, "", audio.ErrUnknownFormat},
		{"garbage", []byte("this is definitely not audio data"), "", audio.ErrUnknownFormat},
		// Hint is a trusted fallback (see TestSniff/hint-fallback): garbage routed
		// to the hinted decoder surfaces as a corrupt-input error, not unknown.
		{"garbage-with-hint", []byte("xx"), audio.FormatMP3, audio.ErrCorrupt},
		{"truncated-flac", readFixture(t, fixFLAC)[:40], audio.FormatFLAC, audio.ErrCorrupt},
		{"truncated-mp3", readFixture(t, fixMP3)[:40], audio.FormatMP3, audio.ErrCorrupt},
		{"truncated-ogg", readFixture(t, fixOGG)[:40], audio.FormatOGG, audio.ErrCorrupt},
	}
	a := newAnalyzer(t, audio.Options{})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := a.Probe(context.Background(), bytes.NewReader(tt.data), tt.hint)
			if !errors.Is(err, tt.want) {
				t.Fatalf("Probe: got %v, want %v", err, tt.want)
			}
		})
	}
}

func TestInputTooLarge(t *testing.T) {
	t.Parallel()
	// A 1 KiB decode cap is far below the fixture's PCM size.
	a := newAnalyzer(t, audio.Options{MaxDecodedBytes: 1024})
	_, err := a.Waveform(context.Background(), openFixture(t, fixFLAC), audio.FormatFLAC, 32)
	if !errors.Is(err, audio.ErrInputTooLarge) {
		t.Fatalf("Waveform: got %v, want ErrInputTooLarge", err)
	}
}

func TestContextCancel(t *testing.T) {
	t.Parallel()
	a := newAnalyzer(t, audio.Options{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := a.Probe(ctx, openFixture(t, fixWAV), audio.FormatWAV)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Probe with cancelled ctx: got %v, want context.Canceled", err)
	}
}

func TestNeverPanics(t *testing.T) {
	t.Parallel()
	// Decoders must never panic on adversarial input; only return errors.
	a := newAnalyzer(t, audio.Options{})
	seeds := [][]byte{
		nil,
		{0x00},
		[]byte("RIFF\x00\x00\x00\x00WAVE"),
		[]byte("fLaC\x00\x00\x00"),
		[]byte("OggS\x00\x00"),
		[]byte("ID3\x04\x00"),
		{0xFF, 0xFB, 0x00, 0x00},
		bytes.Repeat([]byte{0xFF}, 64),
	}
	for i, seed := range seeds {
		_, _ = a.Probe(context.Background(), bytes.NewReader(seed), "")
		_, _ = a.Waveform(context.Background(), bytes.NewReader(seed), "", 8)
		_, _ = a.Loudness(context.Background(), bytes.NewReader(seed), "")
		_ = i
	}
}
