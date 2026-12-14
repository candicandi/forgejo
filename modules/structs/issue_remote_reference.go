// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package structs

import "time"

// CreateRemoteIssueReferenceOption options for adding a remote issue reference.
type CreateRemoteIssueReferenceOption struct {
	// required: true
	URL string `json:"url" binding:"Required;MaxSize(2048)"`
	// required: true
	// enum: blocked_by,blocking
	Relation string `json:"relation" binding:"Required"`
}

// RemoteIssueReference a cached reference to an issue on another forge.
type RemoteIssueReference struct {
	ID       int64  `json:"id"`
	URL      string `json:"url"`
	Relation string `json:"relation"`
	Title    string `json:"title"`
	// enum: open,closed,merged
	State     string    `json:"state"`
	IsPull    bool      `json:"is_pull"`
	CheckedAt time.Time `json:"checked_at"`
	CreatedAt time.Time `json:"created_at"`
}
