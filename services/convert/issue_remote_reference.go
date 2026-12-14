// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package convert

import (
	issues_model "forgejo.org/models/issues"
	api "forgejo.org/modules/structs"
)

// ToRemoteIssueReference converts cached remote metadata to its API representation.
func ToRemoteIssueReference(ref *issues_model.RemoteIssueReference) *api.RemoteIssueReference {
	return &api.RemoteIssueReference{
		ID: ref.ID, URL: ref.URL, Relation: ref.Relation, Title: ref.Title,
		State: ref.State, IsPull: ref.IsPull,
		CheckedAt: ref.CheckedUnix.AsTime(), CreatedAt: ref.CreatedUnix.AsTime(),
	}
}
