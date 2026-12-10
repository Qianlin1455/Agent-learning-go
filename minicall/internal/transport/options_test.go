package transport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 1. 测试 Retry-After 两种格式
func TestRetryAfter(t *testing.T) {
	tests := []struct {
		name  string
		value string
		min   time.Duration
		max   time.Duration
	}{
		{"seconds", "5", 5 * time.Second, 5 * time.Second},
		{"zero", "0", 0, 0},
		{"negative", "-1", 0, 0},
		{"invalid", "abc", 0, 0},
		{"empty", "", 0, 0},
		{
			"future_date",
			time.Now().Add(time.Minute).UTC().Format(http.TimeFormat),
			55 * time.Second,
			60 * time.Second,
		},
		{
			"past_date",
			time.Now().Add(-time.Minute).UTC().Format(http.TimeFormat),
			0,
			0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := &http.Response{
				Header: make(http.Header),
			}

			resp.Header.Set("Retry-After", tt.value)

			got := retryAfter(resp)

			if got < tt.min || got > tt.max {
				t.Fatalf(
					"got %v, want [%v, %v]",
					got, tt.min, tt.max,
				)
			}
		})
	}
}

// 2. 测试实际重试是否遵循 Retry-After
func TestRetryAfterIntegration(t *testing.T) {
	var count atomic.Int32
	timestamps := make(chan time.Time, 4)

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			n := count.Add(1)
			timestamps <- time.Now()

			if n == 1 {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}

			w.WriteHeader(http.StatusOK)
		},
	))
	defer server.Close()

	client := NewClient(
		WithHTTPClient(server.Client()),
		WithLimiter(nil),
		WithRetryConfig(RetryConfig{
			MaxRetries: 1,
			BaseDelay:  time.Millisecond,
			MaxDelay:   10 * time.Millisecond,
		}),
	)

	ctx, cancel := context.WithTimeout(
		context.Background(), 5*time.Second,
	)
	defer cancel()

	req, err := http.NewRequestWithContext(
		ctx, http.MethodGet, server.URL, nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	if count.Load() != 2 {
		t.Fatalf("expected 2 requests, got %d", count.Load())
	}

	first := <-timestamps
	second := <-timestamps

	if second.Sub(first) < time.Second {
		t.Fatal("Retry-After was not respected")
	}
}

// 模拟限流器，记录 Wait 的调用次数
type mockLimiter struct {
	count atomic.Int32
}

func (m *mockLimiter) Wait(ctx context.Context) error {
	m.count.Add(1)
	return ctx.Err()
}

// 3. 测试每一次重试都经过限流器
func TestLimiterOnEveryAttempt(t *testing.T) {
	var count atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if count.Add(1) <= 2 {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}

			w.WriteHeader(http.StatusOK)
		},
	))
	defer server.Close()

	limiter := &mockLimiter{}

	client := NewClient(
		WithHTTPClient(server.Client()),
		WithLimiter(limiter),
		WithRetryConfig(RetryConfig{
			MaxRetries: 3,
			BaseDelay:  time.Millisecond,
			MaxDelay:   10 * time.Millisecond,
		}),
	)

	req, err := http.NewRequest(
		http.MethodPost,
		server.URL,
		strings.NewReader("hello"),
	)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	if count.Load() != 3 {
		t.Fatalf("expected 3 requests, got %d", count.Load())
	}

	if limiter.count.Load() != 3 {
		t.Fatalf(
			"expected 3 limiter calls, got %d",
			limiter.count.Load(),
		)
	}
}

// 4. 测试 Functional Options
func TestClientOptions(t *testing.T) {
	cfg := RetryConfig{
		MaxRetries: 5,
		BaseDelay:  time.Second,
		MaxDelay:   20 * time.Second,
	}

	httpClient := &http.Client{}

	client := NewClient(
		WithRetryConfig(cfg),
		WithLimiter(nil),
		WithHTTPClient(httpClient),
	)

	if client.retry != cfg {
		t.Fatal("retry config was not applied")
	}

	if client.limiter != nil {
		t.Fatal("limiter was not disabled")
	}

	if client.http != httpClient {
		t.Fatal("HTTP client was not applied")
	}
}
