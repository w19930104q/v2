// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package api // import "miniflux.app/v2/internal/api"

import (
	"errors"
	"net/http"
	"strconv"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/locale"
	"miniflux.app/v2/internal/reader/opml"
	"miniflux.app/v2/internal/storage"
)

func (h *handler) exportFeedsHandler(w http.ResponseWriter, r *http.Request) {
	opmlHandler := opml.NewHandler(h.store)
	opmlExport, err := opmlHandler.Export(request.UserID(r))
	if err != nil {
		response.JSONServerError(w, r, err)
		return
	}

	response.XML(w, r, opmlExport)
}

func (h *handler) importFeedsHandler(w http.ResponseWriter, r *http.Request) {
	opmlHandler := opml.NewHandler(h.store)

	strategy := opml.ConflictKeepExisting
	if s := r.URL.Query().Get("strategy"); s != "" {
		switch opml.ConflictStrategy(s) {
		case opml.ConflictKeepExisting, opml.ConflictUpdateCategory, opml.ConflictSkip:
			strategy = opml.ConflictStrategy(s)
		}
	}

	dryRun := false
	if v, err := strconv.ParseBool(r.URL.Query().Get("dry_run")); err == nil {
		dryRun = v
	}

	result, importErr := opmlHandler.ImportWithResult(request.UserID(r), r.Body, strategy, dryRun)
	defer r.Body.Close()
	if importErr != nil {
		if errors.Is(importErr, storage.ErrNoCategory) {
			response.JSONBadRequest(w, r, locale.NewLocalizedError("error.feed_category_not_found").Error())
			return
		}
		response.JSONServerError(w, r, importErr)
		return
	}

	response.JSONCreated(w, r, result)
}
