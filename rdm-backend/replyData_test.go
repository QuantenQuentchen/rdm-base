package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestGenerateUserReplyCachesPerDiscordID(t *testing.T) {
	var requests atomic.Int32
	discordClient := &DiscordClient{HTTP: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests.Add(1)
		body := `{"nick":null,"user":{"username":"discord-user","avatar":"avatar-hash"},"roles":[]}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    request,
		}, nil
	})}}
	auth := &AuthStruct{discordClient: discordClient}

	firstReply, err := auth.generateUserReply(context.Background(), "123456789")
	if err != nil {
		t.Fatal(err)
	}
	if firstReply.DisplayName != "discord-user" {
		t.Fatalf("nil nickname should fall back to username, got %q", firstReply.DisplayName)
	}
	if requests.Load() != 1 {
		t.Fatalf("first request count = %d, want 1", requests.Load())
	}
	*firstReply.UserName = "mutated"

	cachedReply, err := auth.generateUserReply(context.Background(), "123456789")
	if err != nil {
		t.Fatal(err)
	}
	if *cachedReply.UserName != "discord-user" {
		t.Fatalf("cached reply was affected by caller mutation: username = %q", *cachedReply.UserName)
	}
	if requests.Load() != 1 {
		t.Fatalf("cached request count = %d, want 1", requests.Load())
	}

	if _, err := auth.generateUserReply(context.Background(), "987654321"); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 2 {
		t.Fatalf("different user request count = %d, want 2", requests.Load())
	}

	auth.replyCache.mu.Lock()
	cached := auth.replyCache.entries["123456789"]
	cached.expiresAt = time.Now().Add(-time.Second)
	auth.replyCache.entries["123456789"] = cached
	auth.replyCache.mu.Unlock()
	if _, err := auth.generateUserReply(context.Background(), "123456789"); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 3 {
		t.Fatalf("expired entry request count = %d, want 3", requests.Load())
	}
}
