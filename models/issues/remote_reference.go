// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package issues

import (
	"context"
	"crypto/sha256"
	"fmt"

	"forgejo.org/models/db"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/json"
	"forgejo.org/modules/timeutil"
	"forgejo.org/modules/util"
)

// RemoteIssueReference is a cached reference to an issue on another forge.
type RemoteIssueReference struct {
	ID            int64  `xorm:"pk autoincr"`
	IssueID       int64  `xorm:"UNIQUE(remote_reference) INDEX NOT NULL"`
	UserID        int64  `xorm:"NOT NULL"`
	Relation      string `xorm:"VARCHAR(20) UNIQUE(remote_reference) NOT NULL"`
	URLHash       string `xorm:"VARCHAR(64) UNIQUE(remote_reference) NOT NULL"`
	URL           string `xorm:"TEXT NOT NULL"`
	Title         string `xorm:"TEXT NOT NULL"`
	State         string `xorm:"VARCHAR(10) INDEX(remote_poll) NOT NULL"`
	IsPull        bool
	CheckedUnix   timeutil.TimeStamp
	AttemptedUnix timeutil.TimeStamp `xorm:"INDEX(remote_poll)"`
	CreatedUnix   timeutil.TimeStamp `xorm:"created"`
	UpdatedUnix   timeutil.TimeStamp `xorm:"updated"`
}

func init() {
	db.RegisterModel(new(RemoteIssueReference))
}

// GetRemoteIssueReferences returns an issue's references in creation order.
func GetRemoteIssueReferences(ctx context.Context, issueID int64, opts db.ListOptions) ([]*RemoteIssueReference, error) {
	refs := make([]*RemoteIssueReference, 0)
	sess := db.GetEngine(ctx).Where("issue_id = ?", issueID).Asc("id")
	if !opts.IsListAll() {
		sess = db.SetSessionPagination(sess, &opts)
	}
	err := sess.Find(&refs)
	return refs, err
}

// GetRemoteIssueReference loads a reference belonging to the given issue.
func GetRemoteIssueReference(ctx context.Context, issueID, id int64) (*RemoteIssueReference, error) {
	ref := &RemoteIssueReference{}
	has, err := db.GetEngine(ctx).Where("id = ? AND issue_id = ?", id, issueID).Get(ref)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, db.ErrNotExist{Resource: "remote issue reference", ID: id}
	}
	return ref, nil
}

// RemoteIssueReferenceExists checks for a duplicate canonical URL and relation.
func RemoteIssueReferenceExists(ctx context.Context, issueID int64, rawURL, relation string) (bool, error) {
	return db.GetEngine(ctx).Where("issue_id = ? AND url_hash = ? AND relation = ?", issueID, remoteReferenceHash(rawURL), relation).Exist(new(RemoteIssueReference))
}

func remoteReferenceHash(rawURL string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(rawURL)))
}

// CreateRemoteIssueReference adds a reference and its timeline event atomically.
func CreateRemoteIssueReference(ctx context.Context, doer *user_model.User, issue *Issue, ref *RemoteIssueReference) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		exists, err := RemoteIssueReferenceExists(ctx, issue.ID, ref.URL, ref.Relation)
		if err != nil {
			return err
		}
		if exists {
			return util.NewAlreadyExistErrorf("remote issue reference already exists")
		}
		ref.IssueID, ref.UserID, ref.URLHash = issue.ID, doer.ID, remoteReferenceHash(ref.URL)
		if err := db.Insert(ctx, ref); err != nil {
			return err
		}
		return createRemoteReferenceComment(ctx, doer, issue, ref, CommentTypeAddRemoteReference)
	})
}

// DeleteRemoteIssueReference removes a reference scoped to the local issue.
func DeleteRemoteIssueReference(ctx context.Context, doer *user_model.User, issue *Issue, id int64) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		ref, err := GetRemoteIssueReference(ctx, issue.ID, id)
		if err != nil {
			return err
		}
		affected, err := db.GetEngine(ctx).Where("id = ? AND issue_id = ?", id, issue.ID).Delete(new(RemoteIssueReference))
		if err != nil {
			return err
		}
		if affected == 0 {
			return db.ErrNotExist{Resource: "remote issue reference", ID: id}
		}
		return createRemoteReferenceComment(ctx, doer, issue, ref, CommentTypeRemoveRemoteReference)
	})
}

// FindRemoteIssueReferencesToCheck returns the oldest open references first.
func FindRemoteIssueReferencesToCheck(ctx context.Context, before timeutil.TimeStamp, limit int) ([]*RemoteIssueReference, error) {
	refs := make([]*RemoteIssueReference, 0)
	err := db.GetEngine(ctx).Where("state = ? AND attempted_unix <= ?", "open", before).
		Asc("attempted_unix", "id").Limit(limit).Find(&refs)
	return refs, err
}

// TouchRemoteIssueReference records an attempt without changing cached metadata.
func TouchRemoteIssueReference(ctx context.Context, id int64, attempted timeutil.TimeStamp) error {
	_, err := db.GetEngine(ctx).ID(id).Cols("attempted_unix").Update(&RemoteIssueReference{AttemptedUnix: attempted})
	return err
}

// UpdateRemoteIssueReference updates an open reference and emits at most one terminal event.
func UpdateRemoteIssueReference(ctx context.Context, doer *user_model.User, previous, current *RemoteIssueReference) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		affected, err := db.GetEngine(ctx).Where("id = ? AND state = ? AND checked_unix = ?", previous.ID, "open", previous.CheckedUnix).
			Cols("title", "state", "is_pull", "checked_unix", "attempted_unix").Update(current)
		if err != nil || affected == 0 {
			return err
		}
		if current.State == "open" {
			return nil
		}
		issue, err := GetIssueByID(ctx, previous.IssueID)
		if err != nil {
			return err
		}
		return createRemoteReferenceComment(ctx, doer, issue, current, CommentTypeRemoteReferenceClosed)
	})
}

func createRemoteReferenceComment(ctx context.Context, doer *user_model.User, issue *Issue, ref *RemoteIssueReference, commentType CommentType) error {
	if err := issue.LoadRepo(ctx); err != nil {
		return err
	}
	content, err := json.Marshal(ref)
	if err != nil {
		return err
	}
	_, err = CreateComment(ctx, &CreateCommentOptions{
		Type: commentType, Doer: doer, Repo: issue.Repo, Issue: issue, Content: string(content),
	})
	return err
}

// RemoteIssueReference returns the historical snapshot stored by a remote event.
func (c *Comment) RemoteIssueReference() (*RemoteIssueReference, error) {
	ref := new(RemoteIssueReference)
	if err := json.Unmarshal([]byte(c.Content), ref); err != nil {
		return nil, err
	}
	return ref, nil
}
