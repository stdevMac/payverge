package blockchain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// flakyRPC answers 503 until up is set, then reports chainID.
func flakyRPC(t *testing.T, chainID int64) (url string, up *atomic.Bool) {
	t.Helper()
	up = &atomic.Bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() {
			http.Error(w, "no route", http.StatusServiceUnavailable)
			return
		}
		var req struct {
			ID json.RawMessage `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":"0x%x"}`, req.ID, chainID)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, up
}

// TestRPCDownAtStartupRecovers: an RPC that is unreachable when the backend
// boots must not leave USDC off until someone restarts it.
func TestRPCDownAtStartupRecovers(t *testing.T) {
	url, up := flakyRPC(t, 8453)
	svc, err := NewBlockchainService(url)
	if err == nil || svc == nil {
		t.Fatalf("svc=%v err=%v, want a usable service and the reason it is not ready", svc, err)
	}
	if svc.ChainID() != 0 {
		t.Fatalf("ChainID = %d before the RPC answered", svc.ChainID())
	}
	recipient := "0x1111111111111111111111111111111111111111"
	if err := svc.VerifyUSDCTransfer(context.Background(), testTxHash, recipient, 1); !errors.Is(err, ErrVerificationUnavailable) {
		t.Fatalf("verify while unresolved = %v, want the retryable ErrVerificationUnavailable", err)
	}
	if _, _, _, err := svc.CanonicalBlock(context.Background(), testTxHash); err == nil {
		t.Fatal("CanonicalBlock while unresolved must be an error, never \"not found\" (a reorg)")
	}
	svc.Close()

	done := make(chan error, 1)
	go func() {
		done <- svc.resolveChainID(context.Background(), func(int64) error { return nil }, time.Millisecond, 5*time.Millisecond)
	}()
	time.Sleep(20 * time.Millisecond)
	up.Store(true)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the chain ID was never resolved")
	}
	if svc.ChainID() != 8453 {
		t.Fatalf("ChainID = %d, want 8453", svc.ChainID())
	}
}

func TestResolveChainIDKeepsVerificationOffOnRefusedChain(t *testing.T) {
	url, up := flakyRPC(t, 84532)
	svc, _ := NewBlockchainService(url)
	up.Store(true)
	refused := errors.New("wrong chain")
	err := svc.resolveChainID(context.Background(), func(id int64) error {
		if id != 84532 {
			t.Errorf("accept(%d), want 84532", id)
		}
		return refused
	}, time.Millisecond, time.Millisecond)
	if !errors.Is(err, refused) || svc.ChainID() != 0 {
		t.Fatalf("err=%v chain=%d, want the refusal and chain 0", err, svc.ChainID())
	}
}

func TestResolveChainIDStopsOnShutdown(t *testing.T) {
	url, _ := flakyRPC(t, 8453)
	svc, _ := NewBlockchainService(url)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := svc.ResolveChainID(ctx, func(int64) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// Hosted RPC endpoints carry the API key in the URL path; the startup error is
// logged and must not repeat it.
func TestRPCErrorOmitsAPIKey(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL + "/v3/SECRET-RPC-KEY"
	srv.Close()
	_, err := NewBlockchainService(url)
	if err == nil || strings.Contains(err.Error(), "SECRET-RPC-KEY") {
		t.Fatalf("err = %v, want a failure without the key", err)
	}
}
