package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

func (s *server) handleToken(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var cookies []*network.CookieParam
	for _, cookie := range r.Cookies() {
		cookies = append(cookies, &network.CookieParam{
			Name:  cookie.Name,
			Value: cookie.Value,
			URL:   spotifyURL,
		})
	}

	body, err := s.getAccessTokenPayload(ctx, cookies)
	if err != nil {
		if !errors.Is(err, context.DeadlineExceeded) {
			slog.ErrorContext(ctx, "Failed to get access token payload", slog.Any("err", err))
		}
		http.Error(w, "Failed to get access token payload", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if _, err = w.Write(body); err != nil {
		slog.ErrorContext(ctx, "Failed to write response", slog.Any("err", err))
	}
}

func (s *server) getAccessTokenPayload(rCtx context.Context, cookies []*network.CookieParam) ([]byte, error) {
	slog.DebugContext(rCtx, "Getting access token payload", slog.Int("cookieCount", len(cookies)))
	ctx, cancel := chromedp.NewContext(s.ctx)
	defer cancel()

	go func() {
		select {
		case <-rCtx.Done():
			cancel()
		case <-ctx.Done():
		}
	}()

	token := newTokenResponse()
	chromedp.ListenTarget(ctx, token.handle)

	if err := chromedp.Run(ctx,
		chromedp.ActionFunc(func(ctx context.Context) error {
			if len(cookies) == 0 {
				return nil
			}

			if err := network.SetCookies(cookies).Do(ctx); err != nil {
				return fmt.Errorf("failed to set cookies: %w", err)
			}

			return nil
		}),
		chromedp.Navigate(spotifyURL),
	); err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case err := <-token.done:
		if err != nil {
			return nil, err
		}
	}

	var body []byte
	if err := chromedp.Run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		var err error
		body, err = network.GetResponseBody(token.id).Do(ctx)
		return err
	})); err != nil {
		return nil, err
	}

	return body, nil
}

// tokenResponse follows the token response through the page's network events. Its body can only be
// read once it has fully loaded: reading it as soon as the headers arrive fails now and then with
// "No data found for resource with given identifier".
type tokenResponse struct {
	id   network.RequestID
	done chan error
}

func newTokenResponse() *tokenResponse {
	return &tokenResponse{done: make(chan error, 1)}
}

// handle gets every event of the page, in order and from one goroutine, so it needs no locking.
// It must never block: that would stall chromedp's event loop.
func (t *tokenResponse) handle(ev any) {
	switch ev := ev.(type) {
	case *network.EventResponseReceived:
		// Only the response that carries the token: not a preflight, a redirect or an error.
		if t.id != "" || ev.Type == network.ResourceTypePreflight || ev.Response.Status != http.StatusOK ||
			!strings.HasPrefix(ev.Response.URL, spotifyTokenURL) {
			return
		}
		t.id = ev.RequestID
	case *network.EventLoadingFinished:
		if t.id != "" && ev.RequestID == t.id {
			t.finish(nil)
		}
	case *network.EventLoadingFailed:
		if t.id != "" && ev.RequestID == t.id {
			t.finish(fmt.Errorf("loading the token response failed: %s", ev.ErrorText))
		}
	}
}

// finish reports the outcome once; anything after that is dropped.
func (t *tokenResponse) finish(err error) {
	select {
	case t.done <- err:
	default:
	}
}
