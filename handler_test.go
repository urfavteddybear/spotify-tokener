package main

import (
	"testing"

	"github.com/chromedp/cdproto/network"
)

func received(id string, status int64, url string, typ network.ResourceType) *network.EventResponseReceived {
	return &network.EventResponseReceived{RequestID: network.RequestID(id), Type: typ, Response: &network.Response{URL: url, Status: status}}
}

func finished(id string) *network.EventLoadingFinished {
	return &network.EventLoadingFinished{RequestID: network.RequestID(id)}
}

// outcome is what the token response reported so far, or "pending".
func outcome(t *tokenResponse) string {
	select {
	case err := <-t.done:
		if err != nil {
			return err.Error()
		}
		return "ready"
	default:
		return "pending"
	}
}

func TestTokenResponseIsReadyOnlyOnceItsBodyLoaded(t *testing.T) {
	token := newTokenResponse()
	token.handle(received("1", 200, spotifyTokenURL+"?reason=init", network.ResourceTypeFetch))
	if got := outcome(token); got != "pending" {
		t.Fatalf("after the headers: %s, want pending", got)
	}
	token.handle(finished("1"))
	if got := outcome(token); got != "ready" || token.id != "1" {
		t.Fatalf("after loading: %s (id %q), want ready (id 1)", got, token.id)
	}
}

func TestTokenResponseSkipsResponsesWithoutTheToken(t *testing.T) {
	token := newTokenResponse()
	token.handle(received("1", 200, spotifyURL+"/", network.ResourceTypeDocument))
	token.handle(received("2", 204, spotifyTokenURL, network.ResourceTypePreflight))
	token.handle(received("3", 302, spotifyTokenURL, network.ResourceTypeFetch))
	token.handle(finished("1"))
	token.handle(finished("2"))
	token.handle(finished("3"))
	if got := outcome(token); got != "pending" {
		t.Fatalf("got %s, want pending", got)
	}
	token.handle(received("4", 200, spotifyTokenURL, network.ResourceTypeFetch))
	token.handle(finished("4"))
	if got := outcome(token); got != "ready" || token.id != "4" {
		t.Fatalf("got %s (id %q), want ready (id 4)", got, token.id)
	}
}

func TestTokenResponseReportsAFailedLoad(t *testing.T) {
	token := newTokenResponse()
	token.handle(received("1", 200, spotifyTokenURL, network.ResourceTypeFetch))
	token.handle(&network.EventLoadingFailed{RequestID: "1", ErrorText: "net::ERR_CONNECTION_RESET"})
	if got := outcome(token); got != "loading the token response failed: net::ERR_CONNECTION_RESET" {
		t.Fatalf("got %s", got)
	}
}

func TestTokenResponseNeverBlocksOnLaterEvents(t *testing.T) {
	token := newTokenResponse()
	token.handle(received("1", 200, spotifyTokenURL, network.ResourceTypeFetch))
	token.handle(received("2", 200, spotifyTokenURL, network.ResourceTypeFetch)) // a second token request
	token.handle(finished("1"))
	token.handle(finished("1"))
	token.handle(finished("2"))
	if got := outcome(token); got != "ready" || token.id != "1" {
		t.Fatalf("got %s (id %q), want ready (id 1)", got, token.id)
	}
}
