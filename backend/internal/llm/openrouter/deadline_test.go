package openrouter

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/circuitbreaker"
	"github.com/stdevmac/payverge/backend/internal/llm"
)

type deadlineRecorder struct{ left time.Duration }

func (r *deadlineRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	if d, ok := req.Context().Deadline(); ok {
		r.left = time.Until(d)
	}
	return nil, errors.New("stop here")
}

func testRequest(feature string) llm.GenerateRequest {
	return llm.GenerateRequest{Feature: feature, Model: "m", BusinessID: 1, Messages: []llm.Message{{Role: llm.RoleUser, Text: "x"}}}
}

// A 60 s client timeout used to cut every call, so the menu import's 5-minute
// job limit could never be used.
func TestDefaultClientHasNoFixedTimeout(t *testing.T) {
	p, err := New(Config{APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	if p.http.Timeout != 0 {
		t.Fatalf("client timeout = %v, want the per-call deadline only", p.http.Timeout)
	}
}

func TestDeadlineComesFromCallerOrFeature(t *testing.T) {
	cases := []struct {
		feature string
		caller  time.Duration
		want    time.Duration
	}{
		{"director", 0, time.Minute}, // not shortened to the 35 s hint
		{"wizard", 0, 3 * time.Minute},
		{"extraction", 0, 5 * time.Minute},
		{"extraction", 4 * time.Minute, 4 * time.Minute},
		{"guardrail", 2 * time.Second, 2 * time.Second},
	}
	for _, tc := range cases {
		rec := &deadlineRecorder{}
		p, err := New(Config{APIKey: "k", HTTPClient: &http.Client{Transport: rec}})
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		if tc.caller > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, tc.caller)
			defer cancel()
		}
		_, _ = p.doGenerate(ctx, testRequest(tc.feature))
		if rec.left <= tc.want-5*time.Second || rec.left > tc.want {
			t.Errorf("%s (caller %v): deadline in %v, want %v", tc.feature, tc.caller, rec.left, tc.want)
		}
	}
}

// hangingServer never answers; it returns the number of requests it got.
func hangingServer(t *testing.T) (*httptest.Server, *int32) {
	t.Helper()
	var calls int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/healthy/") {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
			return
		}
		atomic.AddInt32(&calls, 1)
		<-release
	}))
	t.Cleanup(func() { close(release); srv.Close() })
	return srv, &calls
}

func TestTimedOutCallIsNotSentAgain(t *testing.T) {
	srv, calls := hangingServer(t)
	p, err := New(Config{APIKey: "k", BaseURL: srv.URL + "/gateway-SECRET", HTTPClient: &http.Client{Timeout: 50 * time.Millisecond}})
	if err != nil {
		t.Fatal(err)
	}
	installFakeRetry(p)
	_, err = p.Generate(context.Background(), testRequest("test"))
	if !errors.Is(err, llm.ErrUpstream) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want an upstream timeout", err)
	}
	if n := atomic.LoadInt32(calls); n != 1 {
		t.Fatalf("requests = %d, want 1", n)
	}
	if strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("error repeats the endpoint path: %v", err)
	}
}

// Five guest safety checks that run past their own 2 s limit must not switch
// off AI for every feature and venue.
func TestCallerDeadlineDoesNotOpenBreaker(t *testing.T) {
	srv, _ := hangingServer(t)
	p, err := New(Config{APIKey: "k", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		_, err := p.Generate(ctx, testRequest("test"))
		cancel()
		if err == nil || errors.Is(err, circuitbreaker.ErrOpen) {
			t.Fatalf("call %d: err = %v, want its own timeout", i, err)
		}
	}
	p.baseURL = srv.URL + "/healthy"
	if _, err := p.Generate(context.Background(), testRequest("test")); err != nil {
		t.Fatalf("a healthy call after slow ones: %v", err)
	}
}

// Real connection failures still open it.
func TestConnectionFailuresOpenBreaker(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	p, err := New(Config{APIKey: "k", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	installFakeRetry(p)
	for i := 0; i < 2; i++ {
		_, _ = p.Generate(context.Background(), testRequest("test"))
	}
	if _, err := p.Generate(context.Background(), testRequest("test")); !errors.Is(err, circuitbreaker.ErrOpen) {
		t.Fatalf("err = %v, want an open breaker", err)
	}
}
