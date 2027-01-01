package llm

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestTextQueryRetrySchedule(t *testing.T) {
	now := time.Unix(1, 0)
	var waits []time.Duration
	var notices []TextRetryNotice
	calls := 0
	_, err := retryTextStream(context.Background(), func() time.Time { return now },
		func(_ context.Context, delay time.Duration) error {
			waits = append(waits, delay)
			now = now.Add(delay)
			return nil
		}, func() (*StreamResult, error, bool) {
			calls++
			return nil, &ErrStatus{Status: 500}, false
		}, func(notice TextRetryNotice) {
			notices = append(notices, notice)
			if notice.RetryAt.Sub(now) != textRetryDelays[notice.Attempt-1] {
				t.Fatalf("unexpected next retry time: %+v", notice)
			}
		})
	if calls != 11 || len(notices) != 10 || notices[9].Attempt != 10 ||
		!reflect.DeepEqual(waits, textRetryDelays[:]) || err == nil {
		t.Fatalf("calls=%d waits=%v notices=%d err=%v", calls, waits, len(notices), err)
	}
}

func TestTextQueryRetryStopsOnOutputPermanentErrorAndCancellation(t *testing.T) {
	for _, test := range []struct {
		name     string
		code     int
		output   bool
		cancel   bool
		wantWait bool
	}{
		{name: "partial output", code: 500, output: true},
		{name: "invalid request", code: 422},
		{name: "stop during wait", code: 429, cancel: true, wantWait: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			waited := false
			_, err := retryTextStream(ctx, time.Now, func(ctx context.Context, delay time.Duration) error {
				waited = true
				if delay != 35*time.Second {
					t.Errorf("Retry-After wait = %v", delay)
				}
				if test.cancel {
					cancel()
				}
				return ctx.Err()
			}, func() (*StreamResult, error, bool) {
				calls++
				return nil, &ErrStatus{Status: test.code, RetryAfter: "35"}, test.output
			}, nil)
			if calls != 1 || waited != test.wantWait || err == nil || (test.cancel && !errors.Is(err, context.Canceled)) {
				t.Fatalf("calls=%d waited=%t err=%v", calls, waited, err)
			}
		})
	}
}
