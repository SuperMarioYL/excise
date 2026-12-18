package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SuperMarioYL/excise/internal/session"
)

func ollamaReplyServer(t *testing.T, reply string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":    "stub",
			"response": reply,
			"done":     true,
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func openAIReplyServer(t *testing.T, reply string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"role": "assistant", "content": reply}},
			},
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// fix-rerank-reject-unmatched-reply: a syntactically valid reply whose turn
// ids match nothing in the shortlist used to be accepted as a successful
// rerank (mergeReplies dropped every entry with nil error), silently
// suppressing the documented fallback. Both transports must return
// ErrLLMUnavailable.
func TestOllamaRerankRejectsUnmatchedReplies(t *testing.T) {
	unmatched := []string{
		`[{"foo":"bar"}]`,
		`[{"turn_id":"invented","score":9,"reason":"x"}]`,
		`[{"turn_id":"","score":1,"reason":""}]`,
	}
	for _, reply := range unmatched {
		t.Run(reply, func(t *testing.T) {
			srv := ollamaReplyServer(t, reply)
			client := NewOllamaClient(srv.URL, "stub", 2*time.Second)
			out, err := NewOllamaReranker(client).Rerank(context.Background(), &session.Session{}, shortlistFixture())
			if !errors.Is(err, ErrLLMUnavailable) {
				t.Fatalf("err = %v, want ErrLLMUnavailable", err)
			}
			if !strings.Contains(err.Error(), "no reply turn_id matched the shortlist") {
				t.Errorf("error = %v, want shortlist-mismatch message", err)
			}
			if out != nil {
				t.Errorf("out = %v, want nil on rejected reply", out)
			}
		})
	}
}

func TestRemoteRerankRejectsUnmatchedReplies(t *testing.T) {
	unmatched := []string{
		`[{"foo":"bar"}]`,
		`[{"turn_id":"invented","score":9,"reason":"x"}]`,
	}
	for _, reply := range unmatched {
		t.Run(reply, func(t *testing.T) {
			srv := openAIReplyServer(t, reply)
			client := NewRemoteClient(RemoteConfig{
				Provider: "openai",
				BaseURL:  srv.URL,
				Model:    "stub-model",
				APIKey:   "test-key",
				HTTP:     srv.Client(),
				Stderr:   io.Discard,
			})
			out, err := NewRemoteReranker(client).Rerank(context.Background(), &session.Session{}, shortlistFixture())
			if !errors.Is(err, ErrLLMUnavailable) {
				t.Fatalf("err = %v, want ErrLLMUnavailable", err)
			}
			if !strings.Contains(err.Error(), "no reply turn_id matched the shortlist") {
				t.Errorf("error = %v, want shortlist-mismatch message", err)
			}
			if out != nil {
				t.Errorf("out = %v, want nil on rejected reply", out)
			}
		})
	}
}

// A reply with at least one matching shortlist turn_id still succeeds and
// keeps the partial-merge behavior.
func TestRerankAcceptsPartialMatch(t *testing.T) {
	reply := `[{"turn_id":"t1","score":9,"reason":"matched reason"}]`

	ollamaSrv := ollamaReplyServer(t, reply)
	out, err := NewOllamaReranker(NewOllamaClient(ollamaSrv.URL, "stub", 2*time.Second)).
		Rerank(context.Background(), &session.Session{}, shortlistFixture())
	if err != nil {
		t.Fatalf("ollama partial match: %v", err)
	}
	if len(out) != 3 || out[0].TurnID != "t1" || out[0].LLMReason != "matched reason" {
		t.Errorf("ollama partial merge = %+v", out)
	}

	remoteSrv := openAIReplyServer(t, reply)
	client := NewRemoteClient(RemoteConfig{
		Provider: "openai",
		BaseURL:  remoteSrv.URL,
		Model:    "stub-model",
		APIKey:   "test-key",
		HTTP:     remoteSrv.Client(),
		Stderr:   io.Discard,
	})
	out, err = NewRemoteReranker(client).Rerank(context.Background(), &session.Session{}, shortlistFixture())
	if err != nil {
		t.Fatalf("remote partial match: %v", err)
	}
	if len(out) != 3 || out[0].TurnID != "t1" || out[0].LLMReason != "matched reason" {
		t.Errorf("remote partial merge = %+v", out)
	}
}

// Malformed JSON still takes the existing fallback path.
func TestRerankMalformedJSONStillUnavailable(t *testing.T) {
	srv := ollamaReplyServer(t, "not a json array")
	_, err := NewOllamaReranker(NewOllamaClient(srv.URL, "stub", 2*time.Second)).
		Rerank(context.Background(), &session.Session{}, shortlistFixture())
	if !errors.Is(err, ErrLLMUnavailable) {
		t.Fatalf("err = %v, want ErrLLMUnavailable", err)
	}
}
