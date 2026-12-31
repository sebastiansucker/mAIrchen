package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sebastiansucker/mAIrchen/backend/pkg/config"
	"github.com/sebastiansucker/mAIrchen/backend/pkg/story"
)

// Uses the real generator output, so a changed ENDE footer breaks this test
// instead of silently lowering every score.
func TestRunTest_RewardsENDEMarker(t *testing.T) {
	body := "TITEL: Der Hase\n" + strings.Repeat("Der Hase lief in den Wald. \"Hallo\", sagte er.\n\n", 30) +
		"Und wenn sie nicht gestorben sind, leben sie noch heute."

	rate := func(answer string) TestResult {
		server := fakeLLM(t, answer)
		cfg := &config.Config{AIProvider: "openai", DefaultModel: "m", OpenAIBaseURL: server.URL}
		return runTest(story.NewGenerator(cfg), testCases[0], ModelConfig{Model: "m"}, nil)
	}
	with, without := rate(body+"\n\nENDE\n"), rate(body)

	if !with.Quality.HasEndeMarker || without.Quality.HasEndeMarker {
		t.Errorf("ENDE marker detected: with=%v without=%v", with.Quality.HasEndeMarker, without.Quality.HasEndeMarker)
	}
	if with.Quality.QualityScore != 100 {
		t.Errorf("expected 100 points for a complete story, got %.0f: %v", with.Quality.QualityScore, with.Quality.IssuesFound)
	}
	if without.Quality.QualityScore >= with.Quality.QualityScore {
		t.Errorf("missing ENDE must cost points: with=%.0f without=%.0f", with.Quality.QualityScore, without.Quality.QualityScore)
	}
	if with.WordCount != without.WordCount {
		t.Errorf("the footer must not count as words: with=%d without=%d", with.WordCount, without.WordCount)
	}
}

// fakeLLM streams answer like an OpenAI-compatible API.
func fakeLLM(t *testing.T, answer string) *httptest.Server {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk, _ := json.Marshal(map[string]any{"choices": []map[string]any{{"delta": map[string]string{"content": answer}}}})
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
	}))
	t.Cleanup(server.Close)
	return server
}

// OLLAMA_API_KEY may be an Open WebUI key; it must never reach ollama.com.
func TestLoadModelConfigs_LocalKeyStaysLocal(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "local-key")
	t.Setenv("OLLAMA_BASE_URL", "http://local/v1")
	t.Setenv("OLLAMA_CLOUD_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")

	configs := loadModelConfigs()
	if len(configs) != 1 || configs[0].BaseURL != "http://local/v1" || configs[0].APIKey != "local-key" {
		t.Errorf("expected only the local server with its key, got %+v", configs)
	}
}

func TestCountDialogues_GermanQuotes(t *testing.T) {
	if got := countDialogues("„Hallo“, sagte er. \"Ja\", sagte sie. “Yes”"); got != 3 {
		t.Errorf("expected 3 dialogues, got %d", got)
	}
}
