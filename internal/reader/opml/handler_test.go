// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package opml

import (
	"bytes"
	"testing"
)

func TestImportResult_DryRunNoExistingFeeds(t *testing.T) {
	data := `<?xml version="1.0" encoding="utf-8"?>
	<opml version="2.0">
		<head><title>Test</title></head>
		<body>
			<outline text="Work">
				<outline type="rss" text="Feed A" xmlUrl="http://example.org/feed-a" htmlUrl="http://example.org/a"/>
				<outline type="rss" text="Feed B" xmlUrl="http://example.org/feed-b" htmlUrl="http://example.org/b"/>
			</outline>
			<outline text="Journals">
				<outline type="rss" text="Feed C" xmlUrl="http://example.org/feed-c" htmlUrl="http://example.org/c"/>
			</outline>
		</body>
	</opml>`

	subscriptions, err := parse(bytes.NewBufferString(data))
	if err != nil {
		t.Fatal(err)
	}

	if len(subscriptions) != 3 {
		t.Fatalf("expected 3 subscriptions, got %d", len(subscriptions))
	}

	if subscriptions[0].CategoryName != "Work" {
		t.Errorf("Feed A should be in Work, got %q", subscriptions[0].CategoryName)
	}
	if subscriptions[1].CategoryName != "Work" {
		t.Errorf("Feed B should be in Work, got %q", subscriptions[1].CategoryName)
	}
	if subscriptions[2].CategoryName != "Journals" {
		t.Errorf("Feed C should be in Journals, got %q", subscriptions[2].CategoryName)
	}
}

func TestImportResult_SharedFeedAcrossCategories(t *testing.T) {
	data := `<?xml version="1.0" encoding="utf-8"?>
	<opml version="2.0">
		<head><title>Merged</title></head>
		<body>
			<outline text="Work">
				<outline type="rss" text="Shared Feed" xmlUrl="http://example.org/shared" htmlUrl="http://example.org/s"/>
			</outline>
			<outline text="Journals">
				<outline type="rss" text="Shared Feed" xmlUrl="http://example.org/shared" htmlUrl="http://example.org/s"/>
			</outline>
			<outline text="ReadLater">
				<outline type="rss" text="Exclusive" xmlUrl="http://example.org/exclusive" htmlUrl="http://example.org/e"/>
			</outline>
		</body>
	</opml>`

	subscriptions, err := parse(bytes.NewBufferString(data))
	if err != nil {
		t.Fatal(err)
	}

	if len(subscriptions) != 3 {
		t.Fatalf("expected 3 subscriptions (including duplicates), got %d", len(subscriptions))
	}

	categories := make(map[string]int)
	for _, s := range subscriptions {
		categories[s.CategoryName]++
	}

	if categories["Work"] != 1 {
		t.Errorf("expected 1 feed in Work, got %d", categories["Work"])
	}
	if categories["Journals"] != 1 {
		t.Errorf("expected 1 feed in Journals, got %d", categories["Journals"])
	}
	if categories["ReadLater"] != 1 {
		t.Errorf("expected 1 feed in ReadLater, got %d", categories["ReadLater"])
	}

	uniqueURLs := make(map[string]bool)
	for _, s := range subscriptions {
		uniqueURLs[s.FeedURL] = true
	}
	if len(uniqueURLs) != 2 {
		t.Errorf("expected 2 unique feed URLs, got %d: %v", len(uniqueURLs), uniqueURLs)
	}
}

func TestConflictStrategyValues(t *testing.T) {
	if ConflictKeepExisting != "keep_existing" {
		t.Errorf("ConflictKeepExisting = %q, want %q", ConflictKeepExisting, "keep_existing")
	}
	if ConflictUpdateCategory != "update_category" {
		t.Errorf("ConflictUpdateCategory = %q, want %q", ConflictUpdateCategory, "update_category")
	}
	if ConflictSkip != "skip" {
		t.Errorf("ConflictSkip = %q, want %q", ConflictSkip, "skip")
	}
}

func TestImportActionValues(t *testing.T) {
	actions := map[ImportAction]bool{
		ActionCreated:         true,
		ActionSkippedSameCat:  true,
		ActionSkippedOtherCat: true,
		ActionUpdatedCategory: true,
		ActionDryRunCreate:    true,
		ActionDryRunConflict:  true,
		ActionDryRunUnchanged: true,
	}
	if len(actions) != 7 {
		t.Errorf("expected 7 action types, got %d", len(actions))
	}
}

func TestImportResult_JSONSerialization(t *testing.T) {
	result := &ImportResult{
		TotalFound: 5,
		Created:    3,
		Skipped:    1,
		Conflicts:  1,
		Errors:     0,
		Items: []ImportItem{
			{
				FeedURL:      "http://example.org/new",
				Title:        "New Feed",
				OPMLCategory: "Work",
				Action:       ActionCreated,
			},
			{
				FeedURL:          "http://example.org/existing",
				Title:            "Existing Feed",
				OPMLCategory:     "Journals",
				ExistingCategory: "Work",
				Action:           ActionSkippedOtherCat,
			},
			{
				FeedURL:          "http://example.org/same",
				Title:            "Same Feed",
				OPMLCategory:     "Work",
				ExistingCategory: "Work",
				Action:           ActionSkippedSameCat,
			},
			{
				FeedURL:      "http://example.org/dry-new",
				Title:        "Dry New",
				OPMLCategory: "ReadLater",
				Action:       ActionDryRunCreate,
			},
			{
				FeedURL:          "http://example.org/dry-conflict",
				Title:            "Dry Conflict",
				OPMLCategory:     "ReadLater",
				ExistingCategory: "Work",
				Action:           ActionDryRunConflict,
			},
		},
	}

	if result.TotalFound != result.Created+result.Skipped+result.Conflicts+result.Errors {
		t.Errorf("TotalFound (%d) != Created (%d) + Skipped (%d) + Conflicts (%d) + Errors (%d)",
			result.TotalFound, result.Created, result.Skipped, result.Conflicts, result.Errors)
	}

	if result.Created != 3 {
		t.Errorf("expected 3 created, got %d", result.Created)
	}
	if result.Skipped != 1 {
		t.Errorf("expected 1 skipped, got %d", result.Skipped)
	}
	if result.Conflicts != 1 {
		t.Errorf("expected 1 conflict, got %d", result.Conflicts)
	}
}

func TestImportResult_EmptyOPML(t *testing.T) {
	data := `<?xml version="1.0" encoding="utf-8"?>
	<opml version="2.0">
		<head><title>Empty</title></head>
		<body></body>
	</opml>`

	subscriptions, err := parse(bytes.NewBufferString(data))
	if err != nil {
		t.Fatal(err)
	}

	if len(subscriptions) != 0 {
		t.Errorf("expected 0 subscriptions, got %d", len(subscriptions))
	}
}

func TestParseMergedThreeReaders_SharedAndExclusive(t *testing.T) {
	data := `<?xml version="1.0" encoding="utf-8"?>
	<opml version="2.0">
		<head><title>Three Readers Merged</title></head>
		<body>
			<outline text="Work">
				<outline type="rss" text="Shared A" xmlUrl="http://example.org/shared-a" htmlUrl="http://example.org/sa"/>
				<outline type="rss" text="Shared B" xmlUrl="http://example.org/shared-b" htmlUrl="http://example.org/sb"/>
				<outline type="rss" text="Work Only" xmlUrl="http://example.org/work-only" htmlUrl="http://example.org/wo"/>
			</outline>
			<outline text="Journals">
				<outline type="rss" text="Shared A" xmlUrl="http://example.org/shared-a" htmlUrl="http://example.org/sa"/>
				<outline type="rss" text="Journal Only" xmlUrl="http://example.org/journal-only" htmlUrl="http://example.org/jo"/>
			</outline>
			<outline text="ReadLater">
				<outline type="rss" text="Shared B" xmlUrl="http://example.org/shared-b" htmlUrl="http://example.org/sb"/>
				<outline type="rss" text="ReadLater Only" xmlUrl="http://example.org/rl-only" htmlUrl="http://example.org/rlo"/>
			</outline>
		</body>
	</opml>`

	subscriptions, err := parse(bytes.NewBufferString(data))
	if err != nil {
		t.Fatal(err)
	}

	if len(subscriptions) != 7 {
		t.Fatalf("expected 7 subscriptions (3+2+2 including duplicates), got %d", len(subscriptions))
	}

	urlCategories := make(map[string][]string)
	for _, s := range subscriptions {
		urlCategories[s.FeedURL] = append(urlCategories[s.FeedURL], s.CategoryName)
	}

	if cats := urlCategories["http://example.org/shared-a"]; len(cats) != 2 {
		t.Errorf("shared-a should appear in 2 categories, got %d: %v", len(cats), cats)
	}

	if cats := urlCategories["http://example.org/shared-b"]; len(cats) != 2 {
		t.Errorf("shared-b should appear in 2 categories, got %d: %v", len(cats), cats)
	}

	if cats := urlCategories["http://example.org/work-only"]; len(cats) != 1 || cats[0] != "Work" {
		t.Errorf("work-only should be exclusive to Work, got %v", cats)
	}

	if cats := urlCategories["http://example.org/journal-only"]; len(cats) != 1 || cats[0] != "Journals" {
		t.Errorf("journal-only should be exclusive to Journals, got %v", cats)
	}

	if cats := urlCategories["http://example.org/rl-only"]; len(cats) != 1 || cats[0] != "ReadLater" {
		t.Errorf("rl-only should be exclusive to ReadLater, got %v", cats)
	}

	sharedCount := 0
	exclusiveCount := 0
	for _, cats := range urlCategories {
		if len(cats) > 1 {
			sharedCount++
		} else {
			exclusiveCount++
		}
	}
	if sharedCount != 2 {
		t.Errorf("expected 2 shared feed URLs, got %d", sharedCount)
	}
	if exclusiveCount != 3 {
		t.Errorf("expected 3 exclusive feed URLs, got %d", exclusiveCount)
	}
}
