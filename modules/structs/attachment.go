// Copyright 2017 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package structs

import (
	"time"
)

// Attachment a generic attachment
// swagger:model
type Attachment struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Size          int64  `json:"size"`
	DownloadCount int64  `json:"download_count"`
	// swagger:strfmt date-time
	Created     time.Time `json:"created_at"`
	UUID        string    `json:"uuid"`
	DownloadURL string    `json:"browser_download_url"`
	// enum: ["attachment", "external"]
	Type string `json:"type"`

	// GitHub-compatible fields: absent from the native Forgejo schema but
	// expected by clients that speak the GitHub REST API. Notably, mise's
	// `github:` backend fails to decode a release asset without `url`.
	// They are additive and ignored by Forgejo's own clients.
	URL         string `json:"url"` // API URL of the asset, e.g. .../repos/{owner}/{repo}/releases/{id}/assets/{attachment_id}
	NodeID      string `json:"node_id,omitempty"`
	ContentType string `json:"content_type,omitempty"`
	State       string `json:"state,omitempty"`
}

// WebAttachment the generic attachment with mime type
type WebAttachment struct {
	*Attachment
	MimeType string `json:"mime_type"`
}

// EditAttachmentOptions options for editing attachments
// swagger:model
type EditAttachmentOptions struct {
	Name string `json:"name"`
	// (Can only be set if existing attachment is of external type)
	DownloadURL string `json:"browser_download_url"`
}
