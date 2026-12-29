package ai

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Spoken commands: push-to-talk records the mic (through the engine,
// see graph.Runtime.SetTalk), and OpenAI's transcription endpoint turns
// it into text, which the UI puts into the copilot's box. The copilot
// itself stays a text conversation, so it works with either provider.
//
// The audio leaves the Mac only while you hold the talk key, and only to
// OpenAI, with the same OPENAI_API_KEY the copilot uses.

// TalkSource is where the recording comes from (the graph runtime).
type TalkSource interface {
	SetTalk(on bool)
	ReadTalk(dst []float32) int
	SampleRate() float64
}

const (
	speechMaxSecs = 60 // a held key longer than this stops recording by itself
	speechMinSecs = 0.3
	speechRate    = 16000 // what we send: plenty for speech, a third of the upload
)

// Speech records and transcribes.
type Speech struct {
	src     TalkSource
	Key     Secret // (exported: fmt prints private fields without asking their type)
	baseURL string
	model   string // the model to use; "" = find one (see candidates)
	fixed   bool   // model was set by DEEPTRONICS_TRANSCRIBE_MODEL: never replaced

	mu   sync.Mutex
	rec  []float32
	stop chan struct{} // closed to end the current recording
	done chan struct{} // closed when the collector has finished
}

// SpeechFromEnv makes a Speech from OPENAI_API_KEY (nil without one).
// DEEPTRONICS_TRANSCRIBE_MODEL picks a model; DEEPTRONICS_OPENAI_BASE_URL
// another server (as for the copilot).
func SpeechFromEnv(getenv func(string) string, src TalkSource) *Speech {
	k := getenv("OPENAI_API_KEY")
	if k == "" {
		return nil
	}
	m := getenv("DEEPTRONICS_TRANSCRIBE_MODEL")
	return &Speech{src: src, Key: Secret(k), baseURL: getenv("DEEPTRONICS_OPENAI_BASE_URL"), model: m, fixed: m != ""}
}

func (s *Speech) url(path string) string {
	b := s.baseURL
	if b == "" {
		b = "https://api.openai.com"
	}
	return strings.TrimRight(b, "/") + path
}

// Start begins recording (a second Start while recording does nothing).
func (s *Speech) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop != nil {
		return
	}
	s.rec = s.rec[:0]
	s.stop, s.done = make(chan struct{}), make(chan struct{})
	for s.src.ReadTalk(make([]float32, 4096)) > 0 { // old leftovers
	}
	s.src.SetTalk(true)
	go s.collect(s.stop, s.done)
}

// collect drains the engine's ring until stopped (or the time is up).
func (s *Speech) collect(stop, done chan struct{}) {
	defer close(done)
	buf := make([]float32, 8192)
	limit := int(speechMaxSecs * s.src.SampleRate())
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	drain := func() {
		for {
			n := s.src.ReadTalk(buf)
			if n == 0 {
				return
			}
			s.mu.Lock()
			if len(s.rec) < limit {
				s.rec = append(s.rec, buf[:min(n, limit-len(s.rec))]...)
			}
			s.mu.Unlock()
		}
	}
	for {
		select {
		case <-stop:
			s.src.SetTalk(false)
			time.Sleep(10 * time.Millisecond) // the last block or two
			drain()
			return
		case <-t.C:
			drain()
			s.mu.Lock()
			full := len(s.rec) >= limit
			s.mu.Unlock()
			if full {
				s.src.SetTalk(false) // give the mic back to the patch
			}
		}
	}
}

// finish ends the recording and returns it.
func (s *Speech) finish() ([]float32, bool) {
	s.mu.Lock()
	stop, done := s.stop, s.done
	s.stop = nil
	s.mu.Unlock()
	if stop == nil {
		return nil, false
	}
	close(stop)
	<-done
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.rec), true
}

// Cancel ends a recording without transcribing it (e.g. the page closed).
func (s *Speech) Cancel() { s.finish() }

// Stop ends the recording and transcribes it. prompt is a vocabulary
// hint: names the model should expect (node types, labels).
func (s *Speech) Stop(ctx context.Context, prompt string) (string, error) {
	rec, ok := s.finish()
	if !ok {
		return "", errors.New("not listening")
	}
	sr := s.src.SampleRate()
	if float64(len(rec)) < speechMinSecs*sr {
		return "", errors.New("too short: hold the talk key while you speak")
	}
	models, err := s.candidates(ctx)
	if err != nil {
		return "", err
	}
	wav := wav16(rec, sr)
	// Try the models in order until one works, and remember it: a key's
	// model list also holds transcription models made for other endpoints
	// (streaming, speaker labels), which this one refuses.
	var errs []string
	for _, m := range models {
		text, status, err := s.transcribe(ctx, m, wav, prompt)
		if err == nil {
			s.mu.Lock()
			s.model = m
			s.mu.Unlock()
			return text, nil
		}
		errs = append(errs, err.Error())
		if status == 401 || status == 429 || status/100 == 5 || status == 0 {
			break // the key, the quota or the network: another model won't help
		}
	}
	s.mu.Lock()
	if !s.fixed {
		s.model = "" // a remembered model that stopped working: look again next time
	}
	s.mu.Unlock()
	return "", errors.New(strings.Join(errs, "; "))
}

// speechModels are OpenAI's models for /v1/audio/transcriptions, best
// first (from its API reference).
var speechModels = []string{"gpt-transcribe", "gpt-4o-transcribe", "gpt-4o-mini-transcribe"}

// candidates lists the models to try: the configured (or last working)
// one alone; else the known ones the key has, then other transcription
// models it lists (newest first, not the ones for streaming or speaker
// labels), then whisper-1.
func (s *Speech) candidates(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	m := s.model
	s.mu.Unlock()
	if m != "" {
		return []string{m}, nil
	}
	type model struct {
		ID      string `json:"id"`
		Created int64  `json:"created"`
	}
	var r struct {
		Data []model `json:"data"`
	}
	if err := postJSON(ctx, "GET", s.url("/v1/models"), map[string]string{"Authorization": "Bearer " + string(s.Key)}, nil, &r); err != nil {
		return nil, fmt.Errorf("model list: %w", err)
	}
	has := map[string]bool{}
	for _, x := range r.Data {
		has[x.ID] = true
	}
	var out []string
	for _, id := range speechModels {
		if has[id] {
			out = append(out, id)
		}
	}
	slices.SortFunc(r.Data, func(a, b model) int { return int(b.Created - a.Created) })
	for _, x := range r.Data {
		id := x.ID
		if strings.Contains(id, "transcribe") && !slices.Contains(out, id) &&
			!strings.Contains(id, "diarize") && !strings.Contains(id, "realtime") {
			out = append(out, id)
		}
	}
	return append(out, "whisper-1"), nil
}

// transcribe posts the WAV to /v1/audio/transcriptions. status is the
// HTTP status (0 if there was no answer).
func (s *Speech) transcribe(ctx context.Context, model string, wav []byte, prompt string) (text string, status int, err error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("model", model)
	mw.WriteField("response_format", "json")
	if prompt != "" {
		mw.WriteField("prompt", prompt)
	}
	fw, err := mw.CreateFormFile("file", "speech.wav")
	if err != nil {
		return "", 0, err
	}
	fw.Write(wav)
	mw.Close()

	req, err := http.NewRequestWithContext(ctx, "POST", s.url("/v1/audio/transcriptions"), &body)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+string(s.Key))
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", resp.StatusCode, err
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil && e.Error.Message != "" {
			return "", resp.StatusCode, fmt.Errorf("transcription with %s: %s (HTTP %d)", model, hideKeys(e.Error.Message, s.Key), resp.StatusCode)
		}
		return "", resp.StatusCode, fmt.Errorf("transcription with %s: HTTP %d: %.200s", model, resp.StatusCode, hideKeys(string(data), s.Key))
	}
	var r struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return "", resp.StatusCode, fmt.Errorf("transcription with %s: %w", model, err)
	}
	return strings.TrimSpace(r.Text), resp.StatusCode, nil
}

// wav16 turns the recording into a 16 kHz, 16-bit mono WAV file. The
// rate drops by averaging groups of samples (a gentle low-pass, enough
// for speech), so 48 kHz becomes 16 kHz.
func wav16(x []float32, sr float64) []byte {
	f := max(1, int(sr/speechRate+0.5))
	rate := int(sr) / f
	n := len(x) / f
	var b bytes.Buffer
	b.Grow(44 + 2*n)
	w := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	w(uint32(36 + 2*n))
	b.WriteString("WAVEfmt ")
	w(uint32(16))
	w(uint16(1)) // PCM
	w(uint16(1)) // mono
	w(uint32(rate))
	w(uint32(rate * 2))
	w(uint16(2))
	w(uint16(16))
	b.WriteString("data")
	w(uint32(2 * n))
	for i := range n {
		var sum float32
		for _, v := range x[i*f : i*f+f] {
			sum += v
		}
		v := max(-1, min(1, sum/float32(f)))
		w(int16(v * 32767))
	}
	return b.Bytes()
}
