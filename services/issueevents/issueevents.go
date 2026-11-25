// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package issueevents pushes "issue-updated" events through the user event
// stream (modules/eventsource) so that open issue and pull request pages can
// refresh themselves when the issue changes.
package issueevents

import (
	"context"

	"forgejo.org/models/db"
	issues_model "forgejo.org/models/issues"
	access_model "forgejo.org/models/perm/access"
	repo_model "forgejo.org/models/repo"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/container"
	"forgejo.org/modules/eventsource"
	"forgejo.org/modules/graceful"
	"forgejo.org/modules/log"
	"forgejo.org/modules/queue"
	notify_service "forgejo.org/services/notify"
)

// EventName is the name of the event sent to the user event stream
const EventName = "issue-updated"

// IssueUpdatedEvent is the payload of an "issue-updated" event. It only carries
// the ID of the issue: the page fetches the changes itself through the normal,
// permission checked routes.
type IssueUpdatedEvent struct {
	IssueID int64 `json:"issue_id"`
}

type issueEventsNotifier struct {
	notify_service.NullNotifier
	queue *queue.WorkerPoolQueue[int64]
}

var _ notify_service.Notifier = &issueEventsNotifier{}

// Init registers the notifier
func Init() error {
	n := &issueEventsNotifier{}
	n.queue = queue.CreateSimpleQueue(graceful.GetManager().ShutdownContext(), "issue-events", handler)
	if n.queue == nil {
		log.Fatal("Unable to create issue-events queue")
	}
	notify_service.RegisterNotifier(n)
	return nil
}

func handler(issueIDs ...int64) []int64 {
	ctx := db.DefaultContext
	// One user action usually triggers several notifier calls for the same issue
	for issueID := range container.SetOf(issueIDs...) {
		if err := SendIssueUpdated(ctx, issueID); err != nil {
			log.Error("Unable to send issue-updated event for issue %d: %v", issueID, err)
		}
	}
	return nil
}

// SendIssueUpdated sends an "issue-updated" event to every user that is
// currently connected to the event stream and is allowed to read the issue
func SendIssueUpdated(ctx context.Context, issueID int64) error {
	uids := eventsource.GetManager().ConnectedUIDs()
	if len(uids) == 0 {
		return nil
	}

	issue, err := issues_model.GetIssueByID(ctx, issueID)
	if err != nil {
		if issues_model.IsErrIssueNotExist(err) {
			return nil
		}
		return err
	}
	if err := issue.LoadRepo(ctx); err != nil {
		if repo_model.IsErrRepoNotExist(err) {
			return nil
		}
		return err
	}

	users, err := user_model.GetUsersByIDs(ctx, uids)
	if err != nil {
		return err
	}

	event := &eventsource.Event{
		Name: EventName,
		Data: IssueUpdatedEvent{IssueID: issue.ID},
	}
	for _, user := range users {
		perm, err := access_model.GetUserRepoPermission(ctx, issue.Repo, user)
		if err != nil {
			log.Error("GetUserRepoPermission(%d, %d): %v", issue.RepoID, user.ID, err)
			continue
		}
		if !perm.CanReadIssuesOrPulls(issue.IsPull) {
			continue
		}
		eventsource.GetManager().SendMessage(user.ID, event)
	}
	return nil
}

func (n *issueEventsNotifier) push(issueID int64) {
	if issueID <= 0 {
		return
	}
	if err := n.queue.Push(issueID); err != nil {
		log.Error("Unable to push issue %d to the issue-events queue: %v", issueID, err)
	}
}

func (n *issueEventsNotifier) Run() {
	go graceful.GetManager().RunWithCancel(n.queue)
}

func (n *issueEventsNotifier) CreateIssueComment(ctx context.Context, doer *user_model.User, repo *repo_model.Repository, issue *issues_model.Issue, comment *issues_model.Comment, mentions []*user_model.User) {
	n.push(issue.ID)
}

func (n *issueEventsNotifier) UpdateComment(ctx context.Context, doer *user_model.User, c *issues_model.Comment, oldContent string) {
	n.push(c.IssueID)
}

func (n *issueEventsNotifier) DeleteComment(ctx context.Context, doer *user_model.User, c *issues_model.Comment) {
	n.push(c.IssueID)
}

func (n *issueEventsNotifier) IssueChangeStatus(ctx context.Context, doer *user_model.User, prInfo *issues_model.PRNotificationInfo, issue *issues_model.Issue, actionComment *issues_model.Comment, closeOrReopen bool) {
	n.push(issue.ID)
}

func (n *issueEventsNotifier) IssueChangeMilestone(ctx context.Context, doer *user_model.User, issue *issues_model.Issue, oldMilestoneID int64) {
	n.push(issue.ID)
}

func (n *issueEventsNotifier) IssueChangeAssignee(ctx context.Context, doer *user_model.User, issue *issues_model.Issue, assignee *user_model.User, removed bool, comment *issues_model.Comment) {
	n.push(issue.ID)
}

func (n *issueEventsNotifier) PullRequestReviewRequest(ctx context.Context, doer *user_model.User, issue *issues_model.Issue, reviewer *user_model.User, isRequest bool, comment *issues_model.Comment) {
	n.push(issue.ID)
}

func (n *issueEventsNotifier) IssueChangeContent(ctx context.Context, doer *user_model.User, issue *issues_model.Issue, oldContent string) {
	n.push(issue.ID)
}

func (n *issueEventsNotifier) IssueClearLabels(ctx context.Context, doer *user_model.User, issue *issues_model.Issue) {
	n.push(issue.ID)
}

func (n *issueEventsNotifier) IssueChangeTitle(ctx context.Context, doer *user_model.User, issue *issues_model.Issue, oldTitle string) {
	n.push(issue.ID)
}

func (n *issueEventsNotifier) IssueChangeRef(ctx context.Context, doer *user_model.User, issue *issues_model.Issue, oldRef string) {
	n.push(issue.ID)
}

func (n *issueEventsNotifier) IssueChangeLabels(ctx context.Context, doer *user_model.User, issue *issues_model.Issue, addedLabels, removedLabels []*issues_model.Label) {
	n.push(issue.ID)
}

func (n *issueEventsNotifier) NewReaction(ctx context.Context, reaction *issues_model.Reaction) {
	n.push(reaction.IssueID)
}

func (n *issueEventsNotifier) DeleteReaction(ctx context.Context, reaction *issues_model.Reaction) {
	n.push(reaction.IssueID)
}

func (n *issueEventsNotifier) MergePullRequest(ctx context.Context, doer *user_model.User, pr *issues_model.PullRequest) {
	n.push(pr.IssueID)
}

func (n *issueEventsNotifier) AutoMergePullRequest(ctx context.Context, doer *user_model.User, pr *issues_model.PullRequest) {
	n.push(pr.IssueID)
}

func (n *issueEventsNotifier) PullRequestSynchronized(ctx context.Context, doer *user_model.User, pr *issues_model.PullRequest) {
	n.push(pr.IssueID)
}

func (n *issueEventsNotifier) PullRequestReview(ctx context.Context, pr *issues_model.PullRequest, review *issues_model.Review, comment *issues_model.Comment, mentions []*user_model.User) {
	n.push(pr.IssueID)
}

func (n *issueEventsNotifier) PullRequestCodeComment(ctx context.Context, pr *issues_model.PullRequest, comment *issues_model.Comment, mentions []*user_model.User) {
	n.push(pr.IssueID)
}

func (n *issueEventsNotifier) PullRequestChangeTargetBranch(ctx context.Context, doer *user_model.User, pr *issues_model.PullRequest, oldBranch string) {
	n.push(pr.IssueID)
}

func (n *issueEventsNotifier) PullRequestPushCommits(ctx context.Context, doer *user_model.User, pr *issues_model.PullRequest, comment *issues_model.Comment) {
	n.push(pr.IssueID)
}

func (n *issueEventsNotifier) PullReviewDismiss(ctx context.Context, doer *user_model.User, review *issues_model.Review, comment *issues_model.Comment) {
	n.push(review.IssueID)
}
