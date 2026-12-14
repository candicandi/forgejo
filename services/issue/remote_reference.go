// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package issue

import (
	"context"
	"errors"
	"fmt"
	"time"

	issues_model "forgejo.org/models/issues"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/remoteissue"
	"forgejo.org/modules/timeutil"
	"forgejo.org/modules/util"
)

// CreateRemoteIssueReference validates and caches an external dependency.
// Callers must first check the local issue's dependency write permission.
func CreateRemoteIssueReference(ctx context.Context, doer *user_model.User, issue *issues_model.Issue, rawURL, relation string) (*issues_model.RemoteIssueReference, error) {
	if relation != "blocked_by" && relation != "blocking" {
		return nil, util.NewInvalidArgumentErrorf("unknown remote issue relation")
	}
	parsed, err := remoteissue.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	exists, err := issues_model.RemoteIssueReferenceExists(ctx, issue.ID, parsed.URL, relation)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, util.NewAlreadyExistErrorf("remote issue reference already exists")
	}
	metadata, err := remoteissue.DefaultClient.Fetch(ctx, parsed.URL)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", remoteissue.ErrUnavailable, err)
	}
	now := timeutil.TimeStampNow()
	ref := &issues_model.RemoteIssueReference{
		URL: parsed.URL, Relation: relation, Title: metadata.Title,
		State: metadata.State, IsPull: metadata.IsPull, CheckedUnix: now, AttemptedUnix: now,
	}
	if err := issues_model.CreateRemoteIssueReference(ctx, doer, issue, ref); err != nil {
		return nil, err
	}
	return ref, nil
}

// UpdateRemoteIssueReferences refreshes a bounded batch of open remote references.
func UpdateRemoteIssueReferences(ctx context.Context, doer *user_model.User, limit int) error {
	if limit <= 0 {
		return util.NewInvalidArgumentErrorf("remote issue reference batch limit must be positive")
	}
	refs, err := issues_model.FindRemoteIssueReferencesToCheck(ctx, timeutil.TimeStamp(time.Now().Add(-time.Hour).Unix()), limit)
	if err != nil {
		return err
	}
	var result error
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		now := timeutil.TimeStampNow()
		metadata, err := remoteissue.DefaultClient.Fetch(ctx, ref.URL)
		// A skipped request must stay due so a busy host cannot starve later rows.
		if errors.Is(err, remoteissue.ErrRateLimited) {
			continue
		}
		if err != nil {
			if touchErr := issues_model.TouchRemoteIssueReference(ctx, ref.ID, now); touchErr != nil {
				result = errors.Join(result, touchErr)
			}
			result = errors.Join(result, fmt.Errorf("check remote reference %d: %w", ref.ID, err))
			continue
		}
		current := *ref
		current.Title, current.State, current.IsPull = metadata.Title, metadata.State, metadata.IsPull
		current.CheckedUnix, current.AttemptedUnix = timeutil.TimeStampNow(), now
		if err := issues_model.UpdateRemoteIssueReference(ctx, doer, ref, &current); err != nil {
			result = errors.Join(result, fmt.Errorf("update remote reference %d: %w", ref.ID, err))
		}
	}
	return result
}
