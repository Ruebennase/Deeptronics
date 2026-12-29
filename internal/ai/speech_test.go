package ai

import (
	"context"
	"encoding/binary"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeMic stands in for the runtime: while talking, it "records" a tone,
// in real time like a mic (samples become available as time passes).
type fakeMic struct {
	on    atomic.Bool
	mu    sync.Mutex
	since time.Time
	made  int // samples produced since talk went on
	pos   int
}

func (m *fakeMic) SetTalk(on bool) {
	m.mu.Lock()
	if on && !m.on.Load() {
		m.since, m.made = time.Now(), 0
	}
	m.mu.Unlock()
	m.on.Store(on)
}
func (m *fakeMic) SampleRate() float64 { return 48000 }
func (m *fakeMic) ReadTalk(dst []float32) int {
	if !m.on.Load() {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	n := min(len(dst), int(time.Since(m.since).Seconds()*48000)-m.made)
	m.made += n
	for i := range n {
		dst[i] = float32(0.5 * math.Sin(2*math.Pi*200*float64(m.pos)/48000))
		m.pos++
	}
	return n
}

func TestWav16(t *testing.T) {
	x := make([]float32, 48000)
	for i := range x {
		x[i] = 0.5
	}
	b := wav16(x, 48000)
	if string(b[0:4]) != "RIFF" || string(b[8:16]) != "WAVEfmt " || string(b[36:40]) != "data" {
		t.Fatal("not a WAV header")
	}
	if rate := binary.LittleEndian.Uint32(b[24:28]); rate != 16000 {
		t.Fatalf("rate %d", rate)
	}
	if n := binary.LittleEndian.Uint32(b[40:44]); n != 32000 || len(b) != 44+32000 {
		t.Fatalf("data %d bytes, file %d", n, len(b))
	}
	if v := int16(binary.LittleEndian.Uint16(b[44:46])); v != 16383 {
		t.Fatalf("first sample %d", v)
	}
}

func TestSpeechRecordsAndTranscribes(t *testing.T) {
	var gotModel, gotPrompt, gotAuth string
	var gotBytes int
	var tried []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"gpt-x","created":9},{"id":"gpt-realtime-transcribe","created":8},{"id":"old-transcribe","created":1},{"id":"new-transcribe","created":5},{"id":"new-transcribe-diarize","created":7},{"id":"gpt-4o-transcribe","created":2}]}`)
		case "/v1/audio/transcriptions":
			gotAuth = r.Header.Get("Authorization")
			gotModel, gotPrompt = r.FormValue("model"), r.FormValue("prompt")
			tried = append(tried, gotModel)
			if gotModel != "new-transcribe" {
				// Like OpenAI for a model this endpoint doesn't serve.
				w.WriteHeader(404)
				io.WriteString(w, `{"error":{"message":"Invalid URL (POST /v1/audio/transcriptions)"}}`)
				return
			}
			f, h, err := r.FormFile("file")
			if err != nil || !strings.HasSuffix(h.Filename, ".wav") {
				t.Errorf("no wav file: %v", err)
				return
			}
			b, _ := io.ReadAll(f)
			gotBytes = len(b)
			io.WriteString(w, `{"text":" Add a NAND to the counter. "}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mic := &fakeMic{}
	s := SpeechFromEnv(func(k string) string {
		return map[string]string{"OPENAI_API_KEY": "sk-test", "DEEPTRONICS_OPENAI_BASE_URL": srv.URL}[k]
	}, mic)
	s.Start()
	if !mic.on.Load() {
		t.Fatal("Start should switch talk on")
	}
	time.Sleep(600 * time.Millisecond)
	text, err := s.Stop(context.Background(), "Deeptronics: NAND, Op-amp")
	if err != nil {
		t.Fatal(err)
	}
	if mic.on.Load() {
		t.Error("Stop should give the mic back to the patch")
	}
	if text != "Add a NAND to the counter." || gotModel != "new-transcribe" || gotPrompt != "Deeptronics: NAND, Op-amp" || gotAuth != "Bearer sk-test" {
		t.Errorf("text %q model %q prompt %q auth %q", text, gotModel, gotPrompt, gotAuth)
	}
	// The documented model first, then the key's other transcription
	// models, newest first, skipping streaming and speaker-label ones.
	if strings.Join(tried, ",") != "gpt-4o-transcribe,new-transcribe" {
		t.Errorf("tried %v", tried)
	}
	// The one that worked is remembered.
	tried = nil
	s.Start()
	time.Sleep(400 * time.Millisecond)
	if _, err := s.Stop(context.Background(), ""); err != nil || strings.Join(tried, ",") != "new-transcribe" {
		t.Errorf("second time: tried %v, err %v", tried, err)
	}
	// The second take: ~0.4 s at 16 kHz, 16 bit (a loaded machine
	// records a little less or more).
	if gotBytes < 44+2*16000*2/10 || gotBytes > 44+2*16000*8/10 {
		t.Errorf("sent %d bytes for about 0.4 s", gotBytes)
	}

	// Too short, and stopping twice.
	s.Start()
	if _, err := s.Stop(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "too short") {
		t.Errorf("a tap of the key: %v", err)
	}
	if _, err := s.Stop(context.Background(), ""); err == nil {
		t.Error("Stop without Start should fail")
	}
}

func TestSpeechReportsAPIErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":{"message":"Incorrect API key provided"}}`)
	}))
	defer srv.Close()
	mic := &fakeMic{}
	s := &Speech{src: mic, Key: "bad", baseURL: srv.URL}
	s.Start()
	time.Sleep(400 * time.Millisecond)
	if _, err := s.Stop(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "Incorrect API key") {
		t.Errorf("error %v", err)
	}
	// A refused key: one error, not one per model.
	s.model = "whisper-1"
	s.Start()
	time.Sleep(400 * time.Millisecond)
	if _, err := s.Stop(context.Background(), ""); err == nil || strings.Count(err.Error(), "Incorrect API key") != 1 {
		t.Errorf("error %v", err)
	}
}

func TestNoSpeechWithoutOpenAIKey(t *testing.T) {
	if SpeechFromEnv(func(k string) string {
		if k == "ANTHROPIC_API_KEY" {
			return "x"
		}
		return ""
	}, &fakeMic{}) != nil {
		t.Fatal("speech needs an OpenAI key")
	}
}
