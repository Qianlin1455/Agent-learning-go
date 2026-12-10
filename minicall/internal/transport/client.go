package transport

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"golang.org/x/time/rate"
)

type Option func(*Client)

func WithRetryConfig(cfg RetryConfig) Option {
	return func(c *Client) {
		c.retry = cfg
	}
}

func WithLimiter(limiter Limiter) Option {
	return func(c *Client) {
		c.limiter = limiter
	}
}

func WithHTTPClient(client *http.Client) Option {
	return func(c *Client) {
		c.http = client
	}
}

type Client struct {
	http    *http.Client
	retry   RetryConfig
	limiter Limiter
}

type Limiter interface {
	Wait(ctx context.Context) error
}

func NewClient(opts ...Option) *Client {
	c := &Client{
		http:    NewHTTPClient(),
		retry:   DefaultRetryConfig(),
		limiter: rate.NewLimiter(2, 1),
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func NewHTTPClient() *http.Client {
	tr := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 20,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 5 * time.Second,
		ForceAttemptHTTP2:   true,
	}
	return &http.Client{
		Transport: tr,
	}
}

func (c *Client) Do(req *http.Request) (*http.Response, error) {
	ctx := req.Context()

	for attempt := 0; attempt <= c.retry.MaxRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		if c.limiter != nil {
			if err := c.limiter.Wait(ctx); err != nil {
				return nil, err
			}
		}

		current := req
		if attempt > 0 {
			current = req.Clone(ctx)
			if req.Body != nil && req.Body != http.NoBody {
				if req.GetBody == nil {
					return nil, fmt.Errorf("请求体无法重建")
				}
				body, err := req.GetBody()
				if err != nil {
					return nil, err
				}
				current.Body = body
			}
		}

		resp, err := c.http.Do(current)

		if err != nil {
			return nil, err
		}
		if !shouldRetry(resp.StatusCode) || attempt == c.retry.MaxRetries {
			return resp, nil
		}

		if req.Body != nil && req.Body != http.NoBody && req.GetBody == nil {
			return resp, nil
		}

		_, _ = io.Copy(io.Discard,
			io.LimitReader(resp.Body, 4096))
		resp.Body.Close()

		delay := backoff(c.retry, attempt)
		if serverDelay := retryAfter(resp); serverDelay > delay {
			delay = serverDelay
		}

		if err := sleep(ctx, delay); err != nil {
			return nil, err
		}

	}
	return nil, fmt.Errorf("重试次数耗尽")
}
