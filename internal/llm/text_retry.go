package llm

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"
)

var textRetryDelays = [...]time.Duration{
	10 * time.Second, 30 * time.Second, 40 * time.Second, 50 * time.Second, 60 * time.Second,
	70 * time.Second, 80 * time.Second, 90 * time.Second, 100 * time.Second, 110 * time.Second,
}

type TextRetryNotice struct {
	Attempt int
	Max     int
	RetryAt time.Time
	Cause   error
}

func retryAfter(header string, now time.Time) time.Duration {
	if seconds, err := strconv.ParseInt(header, 10, 32); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(header); err == nil && at.After(now) {
		return at.Sub(now)
	}
	return 0
}

func isTextRetryable(err error) bool {
	var status *ErrStatus
	if errors.As(err, &status) {
		switch status.Status {
		case 429, 500, 502, 503, 504:
			return true
		}
		return false
	}
	var dns *net.DNSError
	if errors.As(err, &dns) && dns.IsNotFound {
		return false
	}
	var netErr net.Error
	var op *net.OpError
	return errors.Is(err, io.ErrUnexpectedEOF) || errors.As(err, &op) ||
		(errors.As(err, &netErr) && netErr.Timeout())
}

// StreamTextWithRetry is only for tool-free requests. Once any output has
// reached the user, keep the partial response and surface the failure.
func (c *Client) StreamTextWithRetry(ctx context.Context, req Request, onEvent func(StreamEvent) error, notify func(TextRetryNotice)) (*StreamResult, error) {
	req.Stream = true
	req.Tools = nil
	return retryTextStream(ctx, time.Now, waitRetry, func() (*StreamResult, error, bool) {
		output := false
		result, err := c.streamOnce(ctx, req, func(event StreamEvent) error {
			if event.Content != "" && (event.Type == "delta" || event.Type == "reasoning") {
				output = true
			}
			return onEvent(event)
		})
		return result, err, output
	}, notify)
}

func waitRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func retryTextStream(ctx context.Context, now func() time.Time, wait func(context.Context, time.Duration) error, request func() (*StreamResult, error, bool), notify func(TextRetryNotice)) (*StreamResult, error) {
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result, err, output := request()
		if err == nil || output || ctx.Err() != nil || attempt == len(textRetryDelays) || !isTextRetryable(err) {
			return result, err
		}
		delay := textRetryDelays[attempt]
		var status *ErrStatus
		if errors.As(err, &status) {
			delay = max(delay, retryAfter(status.RetryAfter, now()))
		}
		next := now().Add(delay)
		if deadline, ok := ctx.Deadline(); ok && !next.Before(deadline) {
			return result, err
		}
		if notify != nil {
			notify(TextRetryNotice{Attempt: attempt + 1, Max: len(textRetryDelays), RetryAt: next, Cause: err})
		}
		if err := wait(ctx, delay); err != nil {
			return result, err
		}
	}
}
