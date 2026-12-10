package transport

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 创建测试专用 Client，缩短退避时间
func newTestClient(server *httptest.Server) *Client {
	return &Client{
		http: server.Client(),
		retry: RetryConfig{
			MaxRetries: 3,
			BaseDelay:  time.Millisecond,
			MaxDelay:   10 * time.Millisecond,
		},
	}
}

// 1. 测试正常重试及请求体重建
// 429 -> 503 -> 200
func TestClientRetry(t *testing.T) {
	var count atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			n := count.Add(1)

			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read body: %v", err)
			}

			if string(body) != "hello" {
				t.Errorf("unexpected body: %q", body)
			}

			switch n {
			case 1:
				w.WriteHeader(http.StatusTooManyRequests)
			case 2:
				w.WriteHeader(http.StatusServiceUnavailable)
			default:
				w.WriteHeader(http.StatusOK)
			}
		},
	))
	defer server.Close()

	client := newTestClient(server)

	ctx, cancel := context.WithTimeout(
		context.Background(), 5*time.Second,
	)
	defer cancel()

	req, err := http.NewRequestWithContext(
		ctx,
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
}

// 2. 测试 400 错误不触发重试
func TestNoRetryOnBadRequest(t *testing.T) {
	var count atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			count.Add(1)
			w.WriteHeader(http.StatusBadRequest)
		},
	))
	defer server.Close()

	client := newTestClient(server)

	req, err := http.NewRequest(
		http.MethodGet, server.URL, nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", resp.StatusCode)
	}

	if count.Load() != 1 {
		t.Fatalf("expected 1 request, got %d", count.Load())
	}
}

// 3. 测试最大重试次数
func TestMaxRetries(t *testing.T) {
	var count atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			count.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
		},
	))
	defer server.Close()

	client := newTestClient(server)

	req, err := http.NewRequest(
		http.MethodGet, server.URL, nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", resp.StatusCode)
	}

	expected := int32(client.retry.MaxRetries + 1)

	if count.Load() != expected {
		t.Fatalf(
			"expected %d requests, got %d",
			expected,
			count.Load(),
		)
	}
}

// 4. 测试 Context 已取消时不发送请求
func TestContextCanceled(t *testing.T) {
	var count atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			count.Add(1)
			w.WriteHeader(http.StatusOK)
		},
	))
	defer server.Close()

	client := newTestClient(server)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		server.URL,
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := client.Do(req)
	if resp != nil {
		resp.Body.Close()
	}

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	if count.Load() != 0 {
		t.Fatalf("expected 0 requests, got %d", count.Load())
	}
}

// 5. 测试退避等待可以被 Context 中断
func TestSleepCanceled(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		20*time.Millisecond,
	)
	defer cancel()

	// 原本需要等待 5 秒
	err := sleep(ctx, 5*time.Second)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf(
			"expected context.DeadlineExceeded, got %v",
			err,
		)
	}
}

// 6. 测试不可重放的请求体
func TestNonReplayableBody(t *testing.T) {
	var count atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			count.Add(1)

			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read body: %v", err)
			}

			if string(body) != "hello" {
				t.Errorf("unexpected body: %q", body)
			}

			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("rate limited"))
		},
	))
	defer server.Close()

	client := newTestClient(server)

	// 使用 NopCloser 包装 Reader，
	// 标准库不会自动设置 GetBody
	body := io.NopCloser(strings.NewReader("hello"))

	req, err := http.NewRequest(
		http.MethodPost,
		server.URL,
		body,
	)
	if err != nil {
		t.Fatal(err)
	}

	if req.GetBody != nil {
		t.Fatal("expected GetBody to be nil")
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", resp.StatusCode)
	}

	if count.Load() != 1 {
		t.Fatalf("expected 1 request, got %d", count.Load())
	}

	// 验证放弃重试时，原始响应体仍然可读
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	if string(raw) != "rate limited" {
		t.Fatalf("unexpected response body: %q", raw)
	}
}

// 7. 测试指数退避与 Equal Jitter
func TestBackoff(t *testing.T) {
	cfg := RetryConfig{
		MaxRetries: 3,
		BaseDelay:  500 * time.Millisecond,
		MaxDelay:   10 * time.Second,
	}

	tests := []struct {
		name    string
		attempt int
		min     time.Duration
		max     time.Duration
	}{
		{
			name:    "attempt_0",
			attempt: 0,
			min:     250 * time.Millisecond,
			max:     500 * time.Millisecond,
		},
		{
			name:    "attempt_1",
			attempt: 1,
			min:     500 * time.Millisecond,
			max:     time.Second,
		},
		{
			name:    "attempt_2",
			attempt: 2,
			min:     time.Second,
			max:     2 * time.Second,
		},
		{
			name:    "attempt_3",
			attempt: 3,
			min:     2 * time.Second,
			max:     4 * time.Second,
		},
		{
			name:    "max_delay",
			attempt: 6,
			min:     5 * time.Second,
			max:     10 * time.Second,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// 每组执行 100 次，验证随机值的范围
			for i := 0; i < 100; i++ {
				delay := backoff(cfg, tt.attempt)

				if delay < tt.min || delay > tt.max {
					t.Fatalf(
						"delay %v not in range [%v, %v]",
						delay,
						tt.min,
						tt.max,
					)
				}
			}
		})
	}
}

// 8. 测试 HTTP 状态码重试判断
func TestShouldRetry(t *testing.T) {
	tests := []struct {
		status int
		want   bool
	}{
		{200, false},
		{201, false},
		{400, false},
		{401, false},
		{403, false},
		{404, false},
		{429, true},
		{500, true},
		{502, true},
		{503, true},
		{504, true},
		{599, true},
		{600, false},
	}

	for _, tt := range tests {
		got := shouldRetry(tt.status)

		if got != tt.want {
			t.Errorf(
				"shouldRetry(%d) = %v, want %v",
				tt.status,
				got,
				tt.want,
			)
		}
	}
}
