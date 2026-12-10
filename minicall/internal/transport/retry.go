package transport

import (
	"context"
	"math"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type RetryConfig struct {
	MaxRetries int
	BaseDelay  time.Duration
	MaxDelay   time.Duration
}

func DefaultRetryConfig() RetryConfig {
	return RetryConfig{
		MaxRetries: 3,
		BaseDelay:  500 * time.Millisecond,
		MaxDelay:   10 * time.Second,
	}
}

// 指数退避与jitter
func backoff(cfg RetryConfig, attempt int) time.Duration {
	delay := cfg.BaseDelay << attempt

	if delay > cfg.MaxDelay {
		delay = cfg.MaxDelay
	}

	half := delay / 2
	jitter := time.Duration(rand.Int63n(int64(delay-half)) + 1)
	return half + jitter
}

// 实现可取消的等待
func sleep(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func shouldRetry(statusCode int) bool {
	return statusCode == 429 ||
		statusCode >= 500 && statusCode <= 599
}

func retryAfter(resp *http.Response) time.Duration {
	value := strings.TrimSpace(
		resp.Header.Get("Retry-After"),
	)
	if value == "" {
		return 0
	}

	//格式1：等待多少秒
	seconds, err := strconv.ParseInt(value, 10, 64)
	if err == nil {
		if seconds < 0 {
			return 0
		}

		//防止溢出
		if seconds > math.MaxInt64/int64(time.Second) {
			return time.Duration(math.MaxInt64)
		}

		return time.Duration(seconds) * time.Second
	}

	//格式2：指定下一次重试时间
	t, err := http.ParseTime(value)
	if err != nil {
		return 0
	}

	delay := time.Until(t)
	if delay <= 0 {
		return 0
	}
	return delay
}
