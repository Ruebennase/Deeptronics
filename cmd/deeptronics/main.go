// Command deeptronics runs the circuit simulation and the browser UI.
//
//	go run ./cmd/deeptronics
//
// then open http://localhost:8770.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Ruebennase/Deeptronics/internal/ai"
	"github.com/Ruebennase/Deeptronics/internal/audio"
	"github.com/Ruebennase/Deeptronics/internal/graph"
	_ "github.com/Ruebennase/Deeptronics/internal/parts" // registers the parts
	"github.com/Ruebennase/Deeptronics/internal/server"
	"github.com/Ruebennase/Deeptronics/web"
)

func main() {
	var (
		addr       = flag.String("addr", "localhost:8770", "address for the web UI (keep it on localhost)")
		rate       = flag.Uint("rate", 48000, "sample rate in Hz")
		period     = flag.Uint("period", 128, "buffer size in frames (128 ≈ 2.7 ms at 48 kHz)")
		patch      = flag.String("patch", "", "patch to load at start (a name in the patches folder); default: your last session")
		patchDir   = flag.String("patches", "circuits", "folder with saved patches")
		clusterDir = flag.String("parts", "parts", "folder with your library of groups")
		noAudio    = flag.Bool("noaudio", false, "run without any sound device (loudspeakers in the circuit stay silent)")
		listDevice = flag.Bool("list", false, "list audio devices and exit")
		inName     = flag.String("in", "", "input device: part of its name as -list shows it (default: the system input)")
		outName    = flag.String("out", "", "output device: part of its name as -list shows it (default: the system output)")
	)
	flag.Parse()
	if *listDevice {
		listDevices()
		return
	}

	if err := os.MkdirAll(*patchDir, 0o755); err != nil {
		log.Fatalf("patches folder: %v", err)
	}
	rt := graph.NewRuntime(float64(*rate))
	current := loadStartPatch(rt, *patchDir, *patch)

	// Sound is a guest here: without a sound card everything else works.
	var eng *audio.Engine
	stats := func() any { return map[string]any{} }
	inDev, outDev := "", ""
	if !*noAudio {
		acfg := audio.Config{SampleRate: uint32(*rate), PeriodSize: uint32(*period)}
		var err error
		if inDev, outDev, err = pickDevices(&acfg, *inName, *outName); err == nil {
			if eng, err = audio.New(acfg, rt, false); err == nil {
				err = eng.Start()
			}
		}
		if err != nil {
			log.Printf("no sound: %v", err)
			eng = nil
		} else {
			stats = func() any { return eng.Stats() }
		}
	}

	srv := server.New(rt, web.FS, *patchDir, current, stats)
	if err := os.MkdirAll(*clusterDir, 0o755); err != nil {
		log.Fatalf("clusters folder: %v", err)
	}
	srv.SetClusterDir(*clusterDir)
	if host, _, err := net.SplitHostPort(*addr); err == nil {
		srv.SetHost(host)
	}
	if eng != nil {
		srv.SetUnmute(eng.Unmute)
	}
	keys := ai.NewKeys(os.Getenv)
	providers := ai.ProvidersFromEnv(keys.Getenv)
	cop := ai.New(rt, providers, srv.AIEmit)
	cop.SetLibrary(srv)
	cop.SetShelf(srv)
	srv.SetCopilot(cop)
	newSpeech := func() *ai.Speech {
		if eng == nil {
			return nil
		}
		return ai.SpeechFromEnv(keys.Getenv, rt)
	}
	speech := newSpeech()
	srv.SetSpeech(speech)
	srv.SetKeys(keys, func() {
		cop.SetProviders(ai.ProvidersFromEnv(keys.Getenv))
		srv.SetSpeech(newSpeech())
	})

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		if eng != nil {
			eng.Close()
		}
		log.Fatalf("web UI: %v (is Deeptronics already running?)", err)
	}
	httpSrv := &http.Server{Handler: srv.Handler()}
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("web UI: %v", err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go rt.RunCircuit(ctx.Done())
	if eng != nil {
		go followInput(ctx.Done(), rt, eng)
	}
	defer stop()
	runDone := make(chan struct{})
	go func() { srv.Run(ctx); close(runDone) }()

	fmt.Printf("Deeptronics is running: open http://%s  (Ctrl-C to quit)\n", *addr)
	if eng != nil {
		fmt.Printf("Sound: %s, %d Hz, %d-frame buffer; the microphone (%s) only while you hold Talk.\n", outDev, *rate, *period, inDev)
	}
	if len(providers) == 0 {
		fmt.Println("AI tutor: off. To use it, enter an API key in its panel (Tutor, then 🔑), or set OPENAI_API_KEY and/or ANTHROPIC_API_KEY before starting.")
	} else {
		for _, p := range providers {
			fmt.Printf("AI tutor: %s ready (model %s)\n", p.Title(), p.DefaultModel())
		}
	}
	if speech != nil {
		fmt.Println("Spoken commands: hold the key left of 1 (` or §) or Talk in the AI panel, and speak; transcribed by OpenAI.")
	}
	<-ctx.Done()
	stop() // from now on Ctrl-C has its normal effect: a second one quits at once
	fmt.Println("\nStopping… (Ctrl-C again to quit at once)")
	var step atomic.Pointer[string]
	setStep := func(s string) { step.Store(&s) }
	watchdog := time.AfterFunc(5*time.Second, func() { shutdownStuck(*step.Load()) })
	setStep("closing the web server")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	setStep("saving the patch")
	<-runDone // final autosave
	setStep("closing the audio device")
	if eng != nil {
		eng.Close()
	}
	setStep("closing the parts")
	rt.Close()
	watchdog.Stop()
}

// shutdownStuck runs when quitting takes too long: it saves what every
// goroutine is waiting on to a file (to find the cause) and exits anyway.
// The patch was autosaved before the steps that can hang.
func shutdownStuck(step string) {
	path := filepath.Join(os.TempDir(), "deeptronics-shutdown-"+time.Now().Format("2006-01-02_15-04-05")+".txt")
	if f, err := os.Create(path); err == nil {
		fmt.Fprintf(f, "Deeptronics shutdown stuck while %s\n\n", step)
		_ = pprof.Lookup("goroutine").WriteTo(f, 2)
		f.Close()
		fmt.Printf("Quitting took too long (stuck while %s). Details for debugging: %s\n", step, path)
	} else {
		fmt.Printf("Quitting took too long (stuck while %s).\n", step)
	}
	os.Exit(1)
}

// loadStartPatch loads the requested patch, else the last session's
// autosave, else the default patch. It returns the patch name to show.
func loadStartPatch(rt *graph.Runtime, dir, name string) string {
	try := []string{name}
	if name == "" {
		try = []string{server.AutosaveName, "default"}
	}
	for _, n := range try {
		path := filepath.Join(dir, n+".json")
		d, err := graph.LoadDoc(path)
		if errors.Is(err, os.ErrNotExist) && name == "" {
			continue
		}
		if err == nil {
			err = rt.Load(d)
		}
		if err != nil {
			log.Printf("patch %s: %v", path, err)
			continue
		}
		if n == server.AutosaveName {
			return d.Name // the patch you were editing last time
		}
		return n
	}
	log.Printf("starting with an empty patch")
	return ""
}

// pickDevices sets the devices whose names contain in / out (case
// ignored) and returns the names that will be used.
func pickDevices(cfg *audio.Config, in, out string) (string, string, error) {
	capt, play, err := audio.ListDevices()
	if err != nil {
		return "", "", fmt.Errorf("list devices: %w", err)
	}
	pick := func(kind, want string, ds []audio.DeviceInfo) (*audio.DeviceInfo, error) {
		for i, d := range ds {
			if want == "" && d.Default || want != "" && strings.Contains(strings.ToLower(d.Name), strings.ToLower(want)) {
				return &ds[i], nil
			}
		}
		if want == "" {
			return nil, nil
		}
		return nil, fmt.Errorf("no %s device matches %q (see -list)", kind, want)
	}
	ci, err := pick("input", in, capt)
	if err != nil {
		return "", "", err
	}
	po, err := pick("output", out, play)
	if err != nil {
		return "", "", err
	}
	name := func(d *audio.DeviceInfo) string {
		if d == nil {
			return "system default"
		}
		return d.Name
	}
	if in != "" {
		cfg.CaptureID = &ci.ID
	}
	if out != "" {
		cfg.PlaybackID = &po.ID
	}
	return name(ci), name(po), nil
}

func listDevices() {
	capt, play, err := audio.ListDevices()
	if err != nil {
		log.Fatalf("list devices: %v", err)
	}
	show := func(title string, ds []audio.DeviceInfo) {
		fmt.Println(title)
		for _, d := range ds {
			mark := " "
			if d.Default {
				mark = "*"
			}
			fmt.Printf("  %s %s\n", mark, d.Name)
		}
	}
	show("Inputs:", capt)
	show("Outputs:", play)
}

// followInput opens the mic while Talk is held and closes it again 3 s after: quick Talk presses don't reopen
// the device each time.
func followInput(done <-chan struct{}, rt *graph.Runtime, eng *audio.Engine) {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	on, last := eng.Stats().Input, time.Now()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
		}
		want := rt.NeedsInput()
		if want {
			last = time.Now()
		}
		if want == on || (!want && time.Since(last) < 3*time.Second) {
			continue
		}
		if err := eng.SetInput(want); err != nil {
			log.Printf("audio: %v", err)
			continue
		}
		on = eng.Stats().Input
	}
}
