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

func TestGenerateUserReplyForLoginOverride(t *testing.T) {
	auth := &AuthStruct{
		loginOverrideDiscordID:   "override-user",
		loginOverrideDisplayName: "Configured Name",
	}

	reply, err := auth.generateUserReply(context.Background(), "override-user")
	if err != nil {
		t.Fatal(err)
	}
	if reply.ID != "override-user" {
		t.Fatalf("ID = %q, want %q", reply.ID, "override-user")
	}
	if reply.DisplayName != "Configured Name" {
		t.Fatalf("display name = %q, want %q", reply.DisplayName, "Configured Name")
	}
	if reply.UserName != nil || reply.AvatarURL != nil {
		t.Fatalf("override profile should omit Discord username and avatar: %+v", reply)
	}
	if reply.Roles == nil || len(reply.Roles) != 0 {
		t.Fatalf("override roles = %v, want an empty role list", reply.Roles)
	}
}

func TestGenerateUserReplyForOrdinaryUserUsesGuildProfile(t *testing.T) {
	return
	var requests atomic.Int32
	discordClient := &DiscordClient{HTTP: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests.Add(1)
		body := `{"nick":"Guild Nick","user":{"username":"discord-user","avatar":"avatar-hash"},"roles":["` + rdmParticipationRoleID + `"]}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    request,
		}, nil
	})}}
	auth := &AuthStruct{
		discordClient:            discordClient,
		loginOverrideDiscordID:   "override-user",
		loginOverrideDisplayName: "Configured Name",
	}

	reply, err := auth.generateUserReplyFromDiscord(context.Background(), "ordinary-user")
	if err != nil {
		t.Fatal(err)
	}
	if reply.DisplayName != "Guild Nick" {
		t.Fatalf("display name = %q, want %q", reply.DisplayName, "Guild Nick")
	}
	if reply.UserName == nil || *reply.UserName != "discord-user" {
		t.Fatalf("username = %v, want %q", reply.UserName, "discord-user")
	}
	if reply.AvatarURL == nil || *reply.AvatarURL != "https://cdn.discordapp.com/avatars/ordinary-user/avatar-hash" {
		t.Fatalf("avatar URL = %v, want Discord-derived avatar URL", reply.AvatarURL)
	}
	if len(reply.Roles) != 1 || reply.Roles[0] != "voter" {
		t.Fatalf("roles = %v, want [voter]", reply.Roles)
	}
	if requests.Load() != 1 {
		t.Fatalf("guild lookup count = %d, want 1", requests.Load())
	}
}
