// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package opml // import "miniflux.app/v2/internal/reader/opml"

import (
	"fmt"
	"io"
	"log/slog"

	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/storage"
	"miniflux.app/v2/internal/validator"
)

// ConflictStrategy defines how to resolve a feed that already exists under a
// different category.
type ConflictStrategy string

const (
	ConflictKeepExisting  ConflictStrategy = "keep_existing"
	ConflictUpdateCategory ConflictStrategy = "update_category"
	ConflictSkip           ConflictStrategy = "skip"
)

// ImportAction describes the action taken for a single subscription during import.
type ImportAction string

const (
	ActionCreated          ImportAction = "created"
	ActionSkippedSameCat   ImportAction = "skipped_same_category"
	ActionSkippedOtherCat  ImportAction = "skipped_other_category"
	ActionUpdatedCategory  ImportAction = "updated_category"
	ActionDryRunCreate     ImportAction = "dry_run_create"
	ActionDryRunConflict   ImportAction = "dry_run_conflict"
	ActionDryRunUnchanged  ImportAction = "dry_run_unchanged"
)

// ImportItem records the outcome for a single feed URL in the OPML.
type ImportItem struct {
	FeedURL          string       `json:"feed_url"`
	Title            string       `json:"title"`
	OPMLCategory     string       `json:"opml_category"`
	ExistingCategory string       `json:"existing_category,omitempty"`
	Action           ImportAction `json:"action"`
	Error            string       `json:"error,omitempty"`
}

// ImportResult summarizes an OPML import (or dry-run).
type ImportResult struct {
	TotalFound int          `json:"total_found"`
	Created    int          `json:"created"`
	Skipped    int          `json:"skipped"`
	Conflicts  int          `json:"conflicts"`
	Errors     int          `json:"errors"`
	Items      []ImportItem `json:"items"`
}

// Handler handles the logic for OPML import/export.
type Handler struct {
	store *storage.Storage
}

// Export exports user feeds to OPML.
func (h *Handler) Export(userID int64) (string, error) {
	feeds, err := h.store.Feeds(userID)
	if err != nil {
		return "", err
	}

	subscriptions := make([]subcription, 0, len(feeds))
	for _, feed := range feeds {
		subscriptions = append(subscriptions, subcription{
			Title:        feed.Title,
			FeedURL:      feed.FeedURL,
			SiteURL:      feed.SiteURL,
			Description:  feed.Description,
			CategoryName: feed.Category.Title,

			ScraperRules:                feed.ScraperRules,
			RewriteRules:                feed.RewriteRules,
			UrlRewriteRules:             feed.UrlRewriteRules,
			BlocklistRules:              feed.BlocklistRules,
			KeeplistRules:               feed.KeeplistRules,
			BlockFilterEntryRules:       feed.BlockFilterEntryRules,
			KeepFilterEntryRules:        feed.KeepFilterEntryRules,
			UserAgent:                   feed.UserAgent,
			Crawler:                     feed.Crawler,
			IgnoreHTTPCache:             feed.IgnoreHTTPCache,
			FetchViaProxy:               feed.FetchViaProxy,
			Disabled:                    feed.Disabled,
			NoMediaPlayer:               feed.NoMediaPlayer,
			HideGlobally:                feed.HideGlobally,
			AllowSelfSignedCertificates: feed.AllowSelfSignedCertificates,
			DisableHTTP2:                feed.DisableHTTP2,
			IgnoreEntryUpdates:          feed.IgnoreEntryUpdates,
		})
	}

	return serialize(subscriptions), nil
}

// Import parses and create feeds from an OPML import.
func (h *Handler) Import(userID int64, data io.Reader) error {
	_, err := h.ImportWithResult(userID, data, ConflictKeepExisting, false)
	return err
}

// ImportWithResult parses OPML and creates feeds, returning a detailed result.
// When dryRun is true no feeds are created; the result reflects what would happen.
// strategy controls how feeds that already exist under a different category are handled.
func (h *Handler) ImportWithResult(userID int64, data io.Reader, strategy ConflictStrategy, dryRun bool) (*ImportResult, error) {
	subscriptions, err := parse(data)
	if err != nil {
		return nil, err
	}

	result := &ImportResult{TotalFound: len(subscriptions)}

	for _, subscription := range subscriptions {
		item := ImportItem{
			FeedURL:      subscription.FeedURL,
			Title:        subscription.Title,
			OPMLCategory: subscription.CategoryName,
		}

		existingFeed, lookupErr := h.store.FeedByURL(userID, subscription.FeedURL)
		if lookupErr != nil {
			item.Error = lookupErr.Error()
			result.Errors++
			result.Items = append(result.Items, item)
			continue
		}

		if existingFeed != nil {
			item.ExistingCategory = existingFeed.Category.Title

			if existingFeed.Category.Title == subscription.CategoryName {
				if dryRun {
					item.Action = ActionDryRunUnchanged
				} else {
					item.Action = ActionSkippedSameCat
				}
				result.Skipped++
				result.Items = append(result.Items, item)
				continue
			}

			switch strategy {
			case ConflictUpdateCategory:
				if dryRun {
					item.Action = ActionDryRunConflict
					result.Conflicts++
				} else {
					slog.Info("OPML import: updating feed category",
						slog.String("feed_url", subscription.FeedURL),
						slog.String("from", existingFeed.Category.Title),
						slog.String("to", subscription.CategoryName),
					)
					category, resolveErr := h.resolveCategory(userID, subscription.CategoryName)
					if resolveErr != nil {
						item.Error = resolveErr.Error()
						result.Errors++
						result.Items = append(result.Items, item)
						continue
					}
					existingFeed.Category = category
					if updateErr := h.store.UpdateFeed(existingFeed); updateErr != nil {
						item.Error = updateErr.Error()
						result.Errors++
						result.Items = append(result.Items, item)
						continue
					}
					item.Action = ActionUpdatedCategory
				}
			default:
				if dryRun {
					item.Action = ActionDryRunConflict
					result.Conflicts++
				} else {
					slog.Info("OPML import: skipping feed with conflicting category",
						slog.String("feed_url", subscription.FeedURL),
						slog.String("opml_category", subscription.CategoryName),
						slog.String("existing_category", existingFeed.Category.Title),
					)
					item.Action = ActionSkippedOtherCat
					result.Conflicts++
				}
			}
			result.Items = append(result.Items, item)
			continue
		}

		if dryRun {
			item.Action = ActionDryRunCreate
			result.Created++
			result.Items = append(result.Items, item)
			continue
		}

		category, err := h.resolveCategory(userID, subscription.CategoryName)
		if err != nil {
			item.Error = err.Error()
			result.Errors++
			result.Items = append(result.Items, item)
			continue
		}

		if validationErr := validateSubscription(userID, category.ID, h.store, subscription); validationErr != nil {
			item.Error = fmt.Sprintf("invalid feed settings: %v", validationErr)
			result.Errors++
			result.Items = append(result.Items, item)
			continue
		}

		feed := &model.Feed{
			UserID:      userID,
			Title:       subscription.Title,
			FeedURL:     subscription.FeedURL,
			SiteURL:     subscription.SiteURL,
			Description: subscription.Description,
			Category:    category,
		}
		applySubscriptionSettings(feed, subscription)
		if createErr := h.store.CreateFeed(feed); createErr != nil {
			item.Error = createErr.Error()
			result.Errors++
			result.Items = append(result.Items, item)
			continue
		}

		item.Action = ActionCreated
		result.Created++
		result.Items = append(result.Items, item)
	}

	return result, nil
}

// DryRun parses an OPML file and returns what Import would do without writing.
func (h *Handler) DryRun(userID int64, data io.Reader, strategy ConflictStrategy) (*ImportResult, error) {
	return h.ImportWithResult(userID, data, strategy, true)
}

// Replay imports and then re-parses to verify idempotency. It returns both
// results so the caller can compare them.
func (h *Handler) Replay(userID int64, data io.Reader, strategy ConflictStrategy) (*ImportResult, *ImportResult, error) {
	first, err := h.ImportWithResult(userID, data, strategy, false)
	if err != nil {
		return nil, nil, err
	}

	second, err := h.DryRun(userID, data, strategy)
	if err != nil {
		return nil, nil, err
	}

	return first, second, nil
}

func (h *Handler) resolveCategory(userID int64, categoryName string) (*model.Category, error) {
	if categoryName == "" {
		category, err := h.store.FirstCategory(userID)
		if err != nil {
			return nil, fmt.Errorf("opml: unable to find first category: %w", err)
		}
		if category == nil {
			return nil, storage.ErrNoCategory
		}
		return category, nil
	}

	category, err := h.store.CategoryByTitle(userID, categoryName)
	if err != nil {
		return nil, fmt.Errorf("opml: unable to search category by title: %w", err)
	}

	if category == nil {
		category, err = h.store.CreateCategory(userID, &model.CategoryCreationRequest{Title: categoryName})
		if err != nil {
			return nil, fmt.Errorf(`opml: unable to create this category: %q`, categoryName)
		}
	}

	return category, nil
}

func applySubscriptionSettings(feed *model.Feed, s subcription) {
	feed.ScraperRules = s.ScraperRules
	feed.RewriteRules = s.RewriteRules
	feed.UrlRewriteRules = s.UrlRewriteRules
	feed.BlocklistRules = s.BlocklistRules
	feed.KeeplistRules = s.KeeplistRules
	feed.BlockFilterEntryRules = s.BlockFilterEntryRules
	feed.KeepFilterEntryRules = s.KeepFilterEntryRules
	feed.UserAgent = s.UserAgent
	feed.Crawler = s.Crawler
	feed.IgnoreHTTPCache = s.IgnoreHTTPCache
	feed.FetchViaProxy = s.FetchViaProxy
	feed.Disabled = s.Disabled
	feed.NoMediaPlayer = s.NoMediaPlayer
	feed.HideGlobally = s.HideGlobally
	feed.AllowSelfSignedCertificates = s.AllowSelfSignedCertificates
	feed.DisableHTTP2 = s.DisableHTTP2
	feed.IgnoreEntryUpdates = s.IgnoreEntryUpdates
}

func validateSubscription(userID, categoryID int64, store *storage.Storage, s subcription) error {
	feedCreationRequest := &model.FeedCreationRequest{
		FeedURL:                     s.FeedURL,
		CategoryID:                  categoryID,
		UserAgent:                   s.UserAgent,
		Crawler:                     s.Crawler,
		IgnoreEntryUpdates:          s.IgnoreEntryUpdates,
		Disabled:                    s.Disabled,
		NoMediaPlayer:               s.NoMediaPlayer,
		IgnoreHTTPCache:             s.IgnoreHTTPCache,
		AllowSelfSignedCertificates: s.AllowSelfSignedCertificates,
		FetchViaProxy:               s.FetchViaProxy,
		HideGlobally:                s.HideGlobally,
		DisableHTTP2:                s.DisableHTTP2,
		ScraperRules:                s.ScraperRules,
		RewriteRules:                s.RewriteRules,
		BlocklistRules:              s.BlocklistRules,
		KeeplistRules:               s.KeeplistRules,
		BlockFilterEntryRules:       s.BlockFilterEntryRules,
		KeepFilterEntryRules:        s.KeepFilterEntryRules,
		UrlRewriteRules:             s.UrlRewriteRules,
	}

	if validationErr := validator.ValidateFeedCreation(store, userID, feedCreationRequest); validationErr != nil {
		return validationErr.Error()
	}

	return nil
}

// NewHandler creates a new handler for OPML files.
func NewHandler(store *storage.Storage) *Handler {
	return &Handler{store: store}
}
