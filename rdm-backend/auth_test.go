package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type authRoundTripFunc func(*http.Request) (*http.Response, error)

func (f authRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestLoginOverrideConfig(t *testing.T) {
	t.Run("empty ID disables override", func(t *testing.T) {
		discordID, displayName, err := loginOverrideConfig("", "")
		if err != nil {
			t.Fatal(err)
		}
		if discordID != "" || displayName != "" {
			t.Fatalf("disabled config = (%q, %q), want empty values", discordID, displayName)
		}
	})

	t.Run("enabled override requires display name", func(t *testing.T) {
		if _, _, err := loginOverrideConfig("123456789", " \t "); err == nil {
			t.Fatal("expected missing display name error")
		}
	})

	t.Run("loads configured values", func(t *testing.T) {
		discordID, displayName, err := loginOverrideConfig(" 123456789 ", " Special User ")
		if err != nil {
			t.Fatal(err)
		}
		if discordID != "123456789" || displayName != "Special User" {
			t.Fatalf("config = (%q, %q), want (%q, %q)", discordID, displayName, "123456789", "Special User")
		}
	})
}

func TestCheckLoginEligibilityOverride(t *testing.T) {
	tests := []struct {
		name         string
		overrideID   string
		discordID    string
		statusCode   int
		body         string
		wantEligible bool
		wantRequests int
		wantError    bool
	}{
		{
			name:         "unset override uses normal role eligibility",
			discordID:    "ordinary-user",
			statusCode:   http.StatusOK,
			body:         `{"roles":["` + rdmParticipationRoleID + `"]}`,
			wantEligible: true,
			wantRequests: 1,
		},
		{
			name:         "exact configured ID bypasses guild lookup",
			overrideID:   "override-user",
			discordID:    "override-user",
			wantEligible: true,
			wantRequests: 0,
		},
		{
			name:         "nonmatching ID retains role gate",
			overrideID:   "override-user",
			discordID:    "ordinary-user",
			statusCode:   http.StatusOK,
			body:         `{"roles":[]}`,
			wantEligible: false,
			wantRequests: 1,
		},
		{
			name:         "nonmatching nonmember retains guild lookup",
			overrideID:   "override-user",
			discordID:    "ordinary-user",
			statusCode:   http.StatusNotFound,
			wantRequests: 1,
			wantError:    true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			requests := 0
			discordClient := &DiscordClient{HTTP: &http.Client{Transport: authRoundTripFunc(func(request *http.Request) (*http.Response, error) {
				requests++
				return &http.Response{
					StatusCode: test.statusCode,
					Status:     http.StatusText(test.statusCode),
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(test.body)),
					Request:    request,
				}, nil
			})}}
			auth := &AuthStruct{
				discordClient:          discordClient,
				loginOverrideDiscordID: test.overrideID,
			}

			eligible, err := auth.checkLoginEligibility(context.Background(), test.discordID)
			if (err != nil) != test.wantError {
				t.Fatalf("error = %v, wantError %v", err, test.wantError)
			}
			if eligible != test.wantEligible {
				t.Fatalf("eligible = %v, want %v", eligible, test.wantEligible)
			}
			if requests != test.wantRequests {
				t.Fatalf("guild lookup count = %d, want %d", requests, test.wantRequests)
			}
		})
	}
}

func TestLoginOverrideDoesNotGrantAdminRole(t *testing.T) {
	discordClient := &DiscordClient{HTTP: &http.Client{Transport: authRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"roles":[]}`)),
			Request:    request,
		}, nil
	})}}
	auth := &AuthStruct{
		discordClient:          discordClient,
		loginOverrideDiscordID: "override-user",
	}

	if auth.discordClient.hasAdminRole(context.Background(), auth.loginOverrideDiscordID) {
		t.Fatal("login override should not grant admin status without an admin role")
	}
}
