// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package api_test

import (
	"errors"
	"net/http"
	"testing"

	miniflux "miniflux.app/v2/client"
	"miniflux.app/v2/internal/http/server/servertest"
)

// TestRevokedAPIKeyStopsPagination verifies that after an API key is revoked,
// subsequent paginated requests with that key are rejected with 401, and the
// response identity (/me) also reflects the loss of authorization.
func TestRevokedAPIKeyStopsPagination(t *testing.T) {
	t.Parallel()

	fixture := servertest.NewFeedFixture(t)

	clientA, userA := newRegularUser(t)
	fixture.Subscribe(t, clientA)

	entries, err := clientA.Entries(&miniflux.Filter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if entries.Total == 0 {
		t.Fatal("Expected at least one entry for pagination test")
	}

	apiKey, err := clientA.CreateAPIKey("pagination test key")
	if err != nil {
		t.Fatal(err)
	}

	apiKeyClient := miniflux.NewClient(servertest.Require(t).URL, apiKey.Token)

	me, err := apiKeyClient.Me()
	if err != nil {
		t.Fatal(err)
	}
	if me.ID != userA.ID {
		t.Fatalf("API key client resolved to user %d, want %d", me.ID, userA.ID)
	}

	page1, err := apiKeyClient.Entries(&miniflux.Filter{Limit: 1, Offset: 0})
	if err != nil {
		t.Fatal(err)
	}
	if len(page1.Entries) == 0 {
		t.Fatal("Expected at least one entry on page 1")
	}

	if err := clientA.DeleteAPIKey(apiKey.ID); err != nil {
		t.Fatal(err)
	}

	keys, err := clientA.APIKeys()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 0 {
		t.Fatalf("Expected 0 API keys after deletion, got %d", len(keys))
	}

	_, err = apiKeyClient.Me()
	if !errors.Is(err, miniflux.ErrNotAuthorized) {
		t.Fatalf("Expected ErrNotAuthorized for /me after key revocation, got %v", err)
	}

	_, err = apiKeyClient.Entries(&miniflux.Filter{Limit: 1, Offset: 1})
	if !errors.Is(err, miniflux.ErrNotAuthorized) {
		t.Fatalf("Expected ErrNotAuthorized for paginated entries after key revocation, got %v", err)
	}

	_, err = apiKeyClient.EntryIDs(nil)
	if !errors.Is(err, miniflux.ErrNotAuthorized) {
		t.Fatalf("Expected ErrNotAuthorized for entry IDs after key revocation, got %v", err)
	}
}

// TestRevokedAPIKeyBetweenTwoAccounts verifies that a revoked key from user A
// cannot access user B's data, and that a fresh key from user B works correctly.
func TestRevokedAPIKeyBetweenTwoAccounts(t *testing.T) {
	t.Parallel()

	fixture := servertest.NewFeedFixture(t)

	clientA, userA := newRegularUser(t)
	clientB, userB := newRegularUser(t)

	fixture.Subscribe(t, clientA)
	fixture.Subscribe(t, clientB)

	apiKeyA, err := clientA.CreateAPIKey("user A key")
	if err != nil {
		t.Fatal(err)
	}

	apiKeyClientA := miniflux.NewClient(servertest.Require(t).URL, apiKeyA.Token)

	me, err := apiKeyClientA.Me()
	if err != nil {
		t.Fatal(err)
	}
	if me.ID != userA.ID {
		t.Fatalf("API key resolved to user %d, want user A (%d)", me.ID, userA.ID)
	}

	page, err := apiKeyClientA.Entries(&miniflux.Filter{Limit: 10, Offset: 0})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total == 0 {
		t.Fatal("Expected entries for user A")
	}

	if err := clientA.DeleteAPIKey(apiKeyA.ID); err != nil {
		t.Fatal(err)
	}

	_, err = apiKeyClientA.Entries(&miniflux.Filter{Limit: 10, Offset: 0})
	if !errors.Is(err, miniflux.ErrNotAuthorized) {
		t.Fatalf("Revoked key must not read entries: got %v, want ErrNotAuthorized", err)
	}

	apiKeyB, err := clientB.CreateAPIKey("user B key")
	if err != nil {
		t.Fatal(err)
	}

	apiKeyClientB := miniflux.NewClient(servertest.Require(t).URL, apiKeyB.Token)

	meB, err := apiKeyClientB.Me()
	if err != nil {
		t.Fatal(err)
	}
	if meB.ID != userB.ID {
		t.Fatalf("API key resolved to user %d, want user B (%d)", meB.ID, userB.ID)
	}

	entriesB, err := apiKeyClientB.Entries(&miniflux.Filter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if entriesB.Total == 0 {
		t.Fatal("Expected entries for user B")
	}

	if err := clientB.DeleteAPIKey(apiKeyB.ID); err != nil {
		t.Fatal(err)
	}
}

// TestRevokedAPIKeyWithDirectHTTPRequest verifies that direct HTTP requests
// using a revoked API key in the X-Auth-Token header are rejected with 401.
func TestRevokedAPIKeyWithDirectHTTPRequest(t *testing.T) {
	t.Parallel()

	_, userA := newRegularUser(t)
	clientA := miniflux.NewClient(servertest.Require(t).URL, userA.Username, regularUserPassword)

	apiKey, err := clientA.CreateAPIKey("direct http test key")
	if err != nil {
		t.Fatal(err)
	}

	req, err := http.NewRequest(http.MethodGet, servertest.Require(t).URL+"/v1/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Auth-Token", apiKey.Token)

	status, body := servertest.Send(t, req)
	if status != http.StatusOK {
		t.Fatalf("Expected 200 OK with valid key, got %d: %s", status, body)
	}

	if err := clientA.DeleteAPIKey(apiKey.ID); err != nil {
		t.Fatal(err)
	}

	req, _ = http.NewRequest(http.MethodGet, servertest.Require(t).URL+"/v1/me", nil)
	req.Header.Set("X-Auth-Token", apiKey.Token)

	status, body = servertest.Send(t, req)
	if status != http.StatusUnauthorized {
		t.Fatalf("Expected 401 after key revocation, got %d: %s", status, body)
	}

	req, _ = http.NewRequest(http.MethodGet, servertest.Require(t).URL+"/v1/entries?limit=10&offset=0", nil)
	req.Header.Set("X-Auth-Token", apiKey.Token)

	status, body = servertest.Send(t, req)
	if status != http.StatusUnauthorized {
		t.Fatalf("Expected 401 for entries after key revocation, got %d: %s", status, body)
	}
}

// TestAPIKeyAuthDoesNotFallThroughToBasicAuth verifies that when an invalid
// or revoked API key is provided, the request is rejected even if valid
// Basic Auth credentials are also present.
func TestAPIKeyAuthDoesNotFallThroughToBasicAuth(t *testing.T) {
	t.Parallel()

	_, userA := newRegularUser(t)
	clientA := miniflux.NewClient(servertest.Require(t).URL, userA.Username, regularUserPassword)

	apiKey, err := clientA.CreateAPIKey("fallthrough test key")
	if err != nil {
		t.Fatal(err)
	}
	if err := clientA.DeleteAPIKey(apiKey.ID); err != nil {
		t.Fatal(err)
	}

	req, _ := http.NewRequest(http.MethodGet, servertest.Require(t).URL+"/v1/me", nil)
	req.Header.Set("X-Auth-Token", apiKey.Token)
	req.SetBasicAuth(userA.Username, regularUserPassword)

	status, body := servertest.Send(t, req)
	if status != http.StatusUnauthorized {
		t.Fatalf("Expected 401 when revoked API key + valid Basic Auth, got %d: %s", status, body)
	}
}

// TestRevokedAPIKeyCannotAccessFeedEndpoints verifies that after key
// revocation, feed-scoped and category-scoped pagination endpoints
// also reject requests.
func TestRevokedAPIKeyCannotAccessFeedEndpoints(t *testing.T) {
	t.Parallel()

	fixture := servertest.NewFeedFixture(t)

	clientA, _ := newRegularUser(t)
	feedID := fixture.Subscribe(t, clientA)

	categories, err := clientA.Categories()
	if err != nil {
		t.Fatal(err)
	}
	if len(categories) == 0 {
		t.Fatal("Expected at least one category")
	}
	categoryID := categories[0].ID

	apiKey, err := clientA.CreateAPIKey("feed endpoint test key")
	if err != nil {
		t.Fatal(err)
	}

	apiKeyClient := miniflux.NewClient(servertest.Require(t).URL, apiKey.Token)

	_, err = apiKeyClient.FeedEntries(feedID, &miniflux.Filter{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}

	_, err = apiKeyClient.CategoryEntries(categoryID, &miniflux.Filter{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}

	if err := clientA.DeleteAPIKey(apiKey.ID); err != nil {
		t.Fatal(err)
	}

	_, err = apiKeyClient.FeedEntries(feedID, &miniflux.Filter{Limit: 10})
	if !errors.Is(err, miniflux.ErrNotAuthorized) {
		t.Fatalf("Expected ErrNotAuthorized for feed entries after revocation, got %v", err)
	}

	_, err = apiKeyClient.CategoryEntries(categoryID, &miniflux.Filter{Limit: 10})
	if !errors.Is(err, miniflux.ErrNotAuthorized) {
		t.Fatalf("Expected ErrNotAuthorized for category entries after revocation, got %v", err)
	}

	_, err = apiKeyClient.Feeds()
	if !errors.Is(err, miniflux.ErrNotAuthorized) {
		t.Fatalf("Expected ErrNotAuthorized for feeds after revocation, got %v", err)
	}

	_, err = apiKeyClient.Categories()
	if !errors.Is(err, miniflux.ErrNotAuthorized) {
		t.Fatalf("Expected ErrNotAuthorized for categories after revocation, got %v", err)
	}
}
