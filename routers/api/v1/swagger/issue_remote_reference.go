// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package swagger

import api "forgejo.org/modules/structs"

// RemoteIssueReference
// swagger:response RemoteIssueReference
type swaggerResponseRemoteIssueReference struct {
	// in:body
	Body api.RemoteIssueReference `json:"body"`
}

// RemoteIssueReferenceList
// swagger:response RemoteIssueReferenceList
type swaggerResponseRemoteIssueReferenceList struct {
	// in:body
	Body []api.RemoteIssueReference `json:"body"`
}
