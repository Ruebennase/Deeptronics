// Package audio owns the sound card: it opens the output device, and the
// mic with it only while something needs it (SetInput), and calls a
// Processor from the real-time audio thread.
//
// Why not always both: opening a Bluetooth headset's mic switches the
// whole headset into call mode (16 kHz, mono, both ways), and two devices
// on different clocks in one stream are fragile. Output alone is what
// most patches need.
package audio

import (
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/gen2brain/malgo"
)

// Processor is called on the audio thread once per buffer.
//
// in holds mono microphone samples; outL and outR must be filled with
// the left and right output. All slices have the same length, at most
// MaxFrames.
//
// REAL-TIME RULES: Process must not allocate, lock, log, do I/O or block.
// Exchange data with the rest of the program through atomics or
// lock-free ring buffers only.
type Processor interface {
	Process(in, outL, outR []float32)
}

// MaxFrames is the largest chunk handed to a Processor. The OS may ask
// for bigger buffers now and then; the engine splits those up so all
// scratch memory can be allocated once, up front.
const MaxFrames = 1024

// Config selects the audio format.
type Config struct {
	SampleRate uint32 // e.g. 48000
	PeriodSize uint32 // frames per callback, e.g. 128 (~2.7 ms at 48 kHz)
	CaptureID  *malgo.DeviceID
	PlaybackID *malgo.DeviceID
}

// Engine is a running audio stream: output, and the mic while needed.
type Engine struct {
	ctx        *malgo.AllocatedContext
	cfg        Config
	devMu      sync.Mutex // guards dev and input (SetInput, Describe, Close)
	dev        *malgo.Device
	input      bool        // the mic is open
	inputA     atomic.Bool // the same, for the audio thread
	proc       Processor
	outCh      int
	outL, outR []float32 // preallocated scratch, interleaved into the device buffer
	silence    []float32 // fed as input if the mic delivers nothing
	SampleRate uint32

	// Health counters, written by the audio thread, read by anyone.
	callbacks    atomic.Uint64
	minFrames    atomic.Uint32
	maxFrames    atomic.Uint32
	missingInput atomic.Uint64 // callbacks that came without mic data
	late         atomic.Uint64 // dropouts (see dropouts): the audio thread's drops counter, copied
	drops        dropouts      // the audio thread's own; reset only while the device is stopped
	maxGapUs     atomic.Uint64 // longest time between two callbacks
	lastNs       atomic.Int64
	lastFrames   atomic.Uint32
	// Work time: how long each callback takes. Core Audio calls us on its
	// own clock, so a slow callback doesn't show up as "late"; it shows up
	// here, and as a glitch in what you hear.
	maxWorkUs atomic.Uint64
	overruns  atomic.Uint64 // callbacks that used more than their whole time budget

	// Device changes. When the system switches our input or output (a
	// headset unplugged: the built-in mic and speakers take over, and
	// would howl), the output goes silent until Unmute. seenReroutes is
	// the audio thread's own; muted and devices are read by anyone.
	seenReroutes uint32
	muted        atomic.Bool
	devices      atomic.Pointer[string] // "mic → speakers" after a change
	stop         chan struct{}
}

// Stats is a snapshot of the engine's health counters. Late callbacks
// and missing input are the usual causes of crackle and dropouts.
type Stats struct {
	Callbacks    uint64
	Input        bool   // the mic is open
	InputRate    uint32 // the mic's own rate (16000: a Bluetooth headset in call mode)
	MinFrames    uint32
	MaxFrames    uint32
	MissingInput uint64
	Late         uint64 // dropouts: moments the sound really had a gap
	MaxGap       time.Duration
	MaxWork      time.Duration // longest callback processing time
	Overruns     uint64        // callbacks that took longer than the audio they produced
	// Muted: the audio devices changed underneath us, so the output is
	// silent until Unmute. Devices says what we play through now.
	Muted   bool
	Devices string
}

// Stats returns the current counters.
func (e *Engine) Stats() Stats {
	e.devMu.Lock()
	in, rate := e.input, uint32(0)
	if in && e.dev != nil {
		rate = e.dev.CaptureInternalSampleRate()
	}
	e.devMu.Unlock()
	return Stats{
		Callbacks:    e.callbacks.Load(),
		Input:        in,
		InputRate:    rate,
		MinFrames:    e.minFrames.Load(),
		MaxFrames:    e.maxFrames.Load(),
		MissingInput: e.missingInput.Load(),
		Late:         e.late.Load(),
		MaxGap:       time.Duration(e.maxGapUs.Load()) * time.Microsecond,
		MaxWork:      time.Duration(e.maxWorkUs.Load()) * time.Microsecond,
		Overruns:     e.overruns.Load(),
		Muted:        e.muted.Load(),
		Devices:      e.deviceNames(),
	}
}

func (e *Engine) deviceNames() string {
	if p := e.devices.Load(); p != nil {
		return *p
	}
	return ""
}

// Unmute lets sound out again after a device change.
func (e *Engine) Unmute() { e.muted.Store(false) }

// New opens the default (or chosen) output device, and the mic too if
// input. Call Start to begin streaming and Close when done.
func New(cfg Config, proc Processor, input bool) (*Engine, error) {
	ctx, err := malgo.InitContext(nil, malgo.ContextConfig{}, nil)
	if err != nil {
		return nil, fmt.Errorf("init audio context: %w", err)
	}
	e := &Engine{
		ctx:        ctx,
		cfg:        cfg,
		proc:       proc,
		outCh:      2,
		outL:       make([]float32, MaxFrames),
		outR:       make([]float32, MaxFrames),
		silence:    make([]float32, MaxFrames),
		SampleRate: cfg.SampleRate,
		drops:      newDropouts(cfg.SampleRate),
		// Reroutes before this engine (an earlier one in tests) don't count.
		seenReroutes: rerouteCount(),
		stop:         make(chan struct{}),
	}
	dev, err := e.open(input)
	if err != nil {
		ctx.Uninit()
		ctx.Free()
		return nil, err
	}
	e.dev, e.input = dev, input
	e.inputA.Store(input)
	return e, nil
}

// open makes a device: output only, or duplex with the mic.
func (e *Engine) open(input bool) (*malgo.Device, error) {
	cfg := e.cfg
	kind := malgo.Playback
	if input {
		kind = malgo.Duplex
	}
	dc := malgo.DefaultDeviceConfig(kind)
	dc.SampleRate = cfg.SampleRate
	dc.PeriodSizeInFrames = cfg.PeriodSize
	dc.PerformanceProfile = malgo.LowLatency
	dc.Capture.Format = malgo.FormatF32
	dc.Capture.Channels = 1 // the voice is mono
	dc.Playback.Format = malgo.FormatF32
	dc.Playback.Channels = 2
	if cfg.CaptureID != nil {
		dc.Capture.DeviceID = cfg.CaptureID.Pointer()
	}
	if cfg.PlaybackID != nil {
		dc.Playback.DeviceID = cfg.PlaybackID.Pointer()
	}
	dc.NotificationCallback = notificationProc()
	dev, err := malgo.InitDevice(e.ctx.Context, dc, malgo.DeviceCallbacks{Data: e.callback})
	if err != nil {
		return nil, fmt.Errorf("init audio device: %w", err)
	}
	return dev, nil
}

// SetInput opens or closes the mic (off the audio thread). The stream
// stops for a moment while the device is made again; the patch keeps its
// state. Opening a Bluetooth headset's mic takes it into call mode, which
// can take a second.
func (e *Engine) SetInput(on bool) error {
	e.devMu.Lock()
	defer e.devMu.Unlock()
	if e.dev == nil || on == e.input {
		return nil
	}
	_ = e.dev.Stop() // returns once no callback runs
	e.dev.Uninit()
	e.dev = nil
	dev, err := e.open(on)
	if err != nil && on {
		// No mic to be had: carry on without it.
		dev, err = e.open(false)
		on = false
	}
	if err != nil {
		return err
	}
	// (No callback runs now: the audio thread's own state may be set.)
	e.drops.reset()
	e.lastNs.Store(0)
	e.seenReroutes = rerouteCount()
	e.dev, e.input = dev, on
	e.inputA.Store(on)
	if err := dev.Start(); err != nil {
		return err
	}
	if on {
		log.Printf("audio: mic on (%s)", e.describeLocked())
	} else {
		log.Printf("audio: mic off")
	}
	return nil
}

// callback runs on the real-time audio thread. It reinterprets malgo's
// byte buffers as float32 in place (no copies, no allocations), then
// hands the processor chunks of at most MaxFrames.
func (e *Engine) callback(outBytes, inBytes []byte, frames uint32) {
	n := int(frames)
	if n == 0 || len(outBytes) == 0 {
		return
	}
	start := e.track(frames, !e.inputA.Load() || len(inBytes) >= n*4)
	defer e.trackWork(start, frames)
	out := bytesToF32(outBytes)
	if c := rerouteCount(); c != e.seenReroutes {
		// The system switched devices: go quiet before a howl builds up.
		e.seenReroutes = c
		e.muted.Store(true)
	}
	var in []float32
	if len(inBytes) > 0 {
		in = bytesToF32(inBytes)
	}

	for start := 0; start < n; start += MaxFrames {
		end := min(start+MaxFrames, n)
		chunk := end - start
		l, r := e.outL[:chunk], e.outR[:chunk]

		if in != nil && len(in) >= end {
			e.proc.Process(in[start:end], l, r)
		} else {
			// No mic (output only), or it delivered nothing: silence.
			e.proc.Process(e.silence[:chunk], l, r)
		}

		// Interleave into the device buffer: L R L R ... (The graph keeps
		// running while muted, so recorders and loops carry on.)
		o := out[start*e.outCh : end*e.outCh]
		if e.muted.Load() {
			clear(o)
			continue
		}
		for i := range chunk {
			o[i*e.outCh] = l[i]
			if e.outCh > 1 {
				o[i*e.outCh+1] = r[i]
			}
		}
	}
}

// track updates the health counters. Only atomics and a clock read
// (time.Now is a cheap, allocation-free vDSO call), so it is safe here.
func (e *Engine) track(frames uint32, haveInput bool) int64 {
	now := time.Now().UnixNano()
	c := e.callbacks.Add(1)
	if c == 1 || frames < e.minFrames.Load() {
		e.minFrames.Store(frames)
	}
	if frames > e.maxFrames.Load() {
		e.maxFrames.Store(frames)
	}
	if !haveInput {
		e.missingInput.Add(1)
	}
	if prev := e.lastNs.Swap(now); prev != 0 && c > 50 { // skip startup
		gap := now - prev
		if e.drops.tick(now, frames) {
			e.late.Add(1)
		}
		if us := uint64(gap / 1000); us > e.maxGapUs.Load() {
			e.maxGapUs.Store(us)
		}
	}
	e.lastFrames.Store(frames)
	return now
}

func (e *Engine) trackWork(start int64, frames uint32) {
	if e.callbacks.Load() <= 50 { // skip startup
		return
	}
	work := time.Now().UnixNano() - start
	if us := uint64(work / 1000); us > e.maxWorkUs.Load() {
		e.maxWorkUs.Store(us)
	}
	if work > int64(frames)*1e9/int64(e.SampleRate) {
		e.overruns.Add(1)
	}
}

func bytesToF32(b []byte) []float32 {
	return unsafe.Slice((*float32)(unsafe.Pointer(&b[0])), len(b)/4)
}

// Describe tells what the sound card really runs at, behind miniaudio's
// conversions: if this differs from what we asked for (48000 Hz f32),
// every sample is converted on the way, which can colour bright sounds.
func (e *Engine) Describe() string {
	e.devMu.Lock()
	defer e.devMu.Unlock()
	return e.describeLocked()
}

func (e *Engine) describeLocked() string {
	d := e.dev
	if d == nil {
		return "device closed"
	}
	in := "in: mic off"
	if e.input {
		in = fmt.Sprintf("in %d Hz %s %dch", d.CaptureInternalSampleRate(), fmtName(d.CaptureInternalFormat()), d.CaptureInternalChannels())
	}
	return fmt.Sprintf("device runs: %s, out %d Hz %s %dch (we use %d Hz f32)",
		in, d.PlaybackInternalSampleRate(), fmtName(d.PlaybackInternalFormat()), d.PlaybackInternalChannels(), e.SampleRate)
}

func fmtName(f malgo.FormatType) string {
	switch f {
	case malgo.FormatU8:
		return "u8"
	case malgo.FormatS16:
		return "s16"
	case malgo.FormatS24:
		return "s24"
	case malgo.FormatS32:
		return "s32"
	case malgo.FormatF32:
		return "f32"
	}
	return "?"
}

// Start begins streaming.
func (e *Engine) Start() error {
	e.devMu.Lock()
	err := e.dev.Start()
	e.devMu.Unlock()
	if err != nil {
		return err
	}
	go e.watchDevices()
	return nil
}

// watchDevices notices device changes off the audio thread: it finds out
// which devices the system uses now and logs the change. (The muting
// itself already happened in the callback.)
func (e *Engine) watchDevices() {
	seen := rerouteCount()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-e.stop:
			return
		case <-tick.C:
		}
		if c := rerouteCount(); c != seen {
			// Unplugging switches input and output one after the other:
			// wait for both before asking what we have now.
			time.Sleep(300 * time.Millisecond)
			seen = rerouteCount()
			names := "?"
			if cap, pb, err := ListDevices(); err == nil {
				names = defaultName(cap) + " → " + defaultName(pb)
			}
			e.devices.Store(&names)
			log.Printf("audio devices changed (now %s): output muted until you unmute in the browser", names)
		}
	}
}

func defaultName(list []DeviceInfo) string {
	for _, d := range list {
		if d.Default {
			return d.Name
		}
	}
	return "?"
}

// Close stops the stream and releases the device.
func (e *Engine) Close() {
	if e.stop != nil {
		select {
		case <-e.stop:
		default:
			close(e.stop)
		}
	}
	e.devMu.Lock()
	if e.dev != nil {
		e.dev.Uninit()
		e.dev = nil
	}
	e.devMu.Unlock()
	if e.ctx != nil {
		_ = e.ctx.Uninit()
		e.ctx.Free()
	}
}

// DeviceInfo is a short description of an audio device.
type DeviceInfo struct {
	Name    string
	ID      malgo.DeviceID
	Default bool
}

// ListDevices returns the capture and playback devices the OS reports.
func ListDevices() (capture, playback []DeviceInfo, err error) {
	ctx, err := malgo.InitContext(nil, malgo.ContextConfig{}, nil)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = ctx.Uninit(); ctx.Free() }()

	conv := func(list []malgo.DeviceInfo) []DeviceInfo {
		r := make([]DeviceInfo, len(list))
		for i, d := range list {
			r[i] = DeviceInfo{Name: d.Name(), ID: d.ID, Default: d.IsDefault != 0}
		}
		return r
	}
	cap, err := ctx.Devices(malgo.Capture)
	if err != nil {
		return nil, nil, err
	}
	pb, err := ctx.Devices(malgo.Playback)
	if err != nil {
		return nil, nil, err
	}
	return conv(cap), conv(pb), nil
}
