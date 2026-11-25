// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package issues

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"forgejo.org/models/db"
)

type issueVersionAggregate struct {
	Count int64 `xorm:"num_rows"`
	Max   int64 `xorm:"max_value"`
	Sum   int64 `xorm:"sum_value"`
}

// getIssueVersionAggregate returns the number of rows of the table belonging to
// the issue, along with the maximum of maxColumn and the sum of sumColumn
func getIssueVersionAggregate(ctx context.Context, table, maxColumn, sumColumn string, issueID int64) (*issueVersionAggregate, error) {
	agg := &issueVersionAggregate{}
	_, err := db.GetEngine(ctx).Table(table).
		Select(fmt.Sprintf("COUNT(*) AS num_rows, COALESCE(MAX(%s), 0) AS max_value, COALESCE(SUM(%s), 0) AS sum_value", maxColumn, sumColumn)).
		Where("issue_id = ?", issueID).
		Get(agg)
	return agg, err
}

// GetIssueVersion returns an opaque string that changes whenever something
// that is shown on the issue page changes: the issue itself, its comments,
// its reactions and, for pull requests, the state of the pull request.
// It is cheap to compute and is used by the issue page to detect changes.
func GetIssueVersion(ctx context.Context, issue *Issue) (string, error) {
	// re-read the issue as the passed one might be stale
	current, err := GetIssueByID(ctx, issue.ID)
	if err != nil {
		return "", err
	}

	// content_version is incremented on each edit, updated_unix only has a resolution of a second
	comments, err := getIssueVersionAggregate(ctx, "comment", "updated_unix", "content_version", issue.ID)
	if err != nil {
		return "", err
	}
	reactions, err := getIssueVersionAggregate(ctx, "reaction", "id", "id", issue.ID)
	if err != nil {
		return "", err
	}

	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%d|%d|%d|%d|%d|%d|%d|%d", current.UpdatedUnix, current.ContentVersion, current.NumComments,
		comments.Count, comments.Max, comments.Sum, reactions.Count, reactions.Max)

	if current.IsPull {
		if err := current.LoadPullRequest(ctx); err != nil {
			return "", err
		}
		pr := current.PullRequest
		_, _ = fmt.Fprintf(h, "|%d|%t|%s|%d|%d", pr.Status, pr.HasMerged, pr.MergeBase, pr.CommitsBehind, pr.CommitsAhead)
	}

	return hex.EncodeToString(h.Sum(nil))[:16], nil
}
