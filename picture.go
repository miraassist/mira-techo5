package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// maxPicture is the most the device keeps of one picture.
const maxPicture = 256 << 10

// Retries of the picture's download: only a lost connection, a timeout, a 429 or a 5xx is tried
// again, at most pictureTries times in all, waiting 2 s and then 4 s, or what a 429 or 503 names in
// Retry-After, up to maxWait. Anything else ends at once.
const (
	pictureTries = 3
	firstWait    = 2 * time.Second
	maxWait      = 30 * time.Second
	// fetchBound bounds one try.
	fetchBound = 10 * time.Second
)

// fetchError is a failed try, and whether it may be tried again.
type fetchError struct {
	err       error
	retryable bool
	wait      time.Duration // what the server named in Retry-After; 0 for none
}

func (e *fetchError) Error() string { return e.err.Error() }
func (e *fetchError) Unwrap() error { return e.err }

// loader loads the recipe's picture: the device fetches pictures only from the LAN, and chefkoch's
// is on the internet; a Mealie's in the LAN is loaded the same way, over http.
type loader struct {
	client *http.Client
	// sleep waits between tries; it ends early with ctx.
	sleep func(ctx context.Context, d time.Duration) error
	// tried is told of every failed try that is tried again, for the log.
	tried func(url string, try int, err error, wait time.Duration)
}

func sleepReal(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d) // real time: the wait between two tries of a download
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// load downloads url with retries; the error names the address, the tries and the last error.
func (l loader) load(ctx context.Context, url string) ([]byte, error) {
	// http too: a household's Mealie mostly runs at an http address in the LAN (Mira's
	// docs/spec/mealie-cooking.md, decision 4).
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return nil, errors.New("not an http or https address")
	}
	wait := firstWait
	for try := 1; ; try++ {
		b, err := l.once(ctx, url)
		if err == nil {
			return b, nil
		}
		var fe *fetchError
		if !errors.As(err, &fe) || !fe.retryable || try == pictureTries || ctx.Err() != nil {
			return nil, fmt.Errorf("after %d tries: %w", try, err)
		}
		d := wait
		if fe.wait > 0 {
			d = min(fe.wait, maxWait)
		}
		if l.tried != nil {
			l.tried(url, try, err, d)
		}
		if err := l.sleep(ctx, d); err != nil {
			return nil, err
		}
		wait *= 2
	}
}

func (l loader) once(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchBound) // real time: a bound on one try
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, &fetchError{err: err}
	}
	resp, err := l.client.Do(req)
	if err != nil {
		// A lost connection or a timeout: worth another try.
		return nil, &fetchError{err: err, retryable: true}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return nil, &fetchError{err: fmt.Errorf("HTTP %d", resp.StatusCode), retryable: true,
			wait: retryAfter(resp.Header.Get("Retry-After"))}
	default:
		return nil, &fetchError{err: fmt.Errorf("HTTP %d", resp.StatusCode)}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPicture+1))
	if err != nil {
		return nil, &fetchError{err: err, retryable: true}
	}
	if len(b) > maxPicture {
		return nil, &fetchError{err: fmt.Errorf("larger than %d KB", maxPicture>>10)}
	}
	return b, nil
}

// retryAfter reads a Retry-After of seconds; 0 for none or a date.
func retryAfter(v string) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n <= 0 {
		return 0
	}
	return time.Duration(n) * time.Second
}
