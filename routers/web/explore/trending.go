// Copyright 2025 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package explore

import (
	"cmp"
	"net/http"
	"slices"
	"time"

	"forgejo.org/models/activities"
	"forgejo.org/models/db"
	repo_model "forgejo.org/models/repo"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/base"
	"forgejo.org/modules/container"
	"forgejo.org/modules/setting"
	"forgejo.org/modules/timeutil"
	"forgejo.org/services/context"

	"xorm.io/builder"
)

const (
	// tplExploreTrending trending repositories page template
	tplExploreTrending base.TplName = "explore/trending"
	// tplExploreOverview explore landing page template
	tplExploreOverview base.TplName = "explore/overview"

	trendingCandidateLimit = 200
	overviewTrendingRepos  = 6
	overviewRecentRepos    = 6
	overviewTopics         = 12
)

// TrendingScore weights the activity signals of a repository: two points for
// every star gained in the trending window plus one point for every distinct
// user that performed an action in it.
const TrendingStarWeight = 2

func trendingScores(stars, actors map[int64]int64) map[int64]int64 {
	scores := make(map[int64]int64, len(stars)+len(actors))
	for repoID, count := range stars {
		scores[repoID] += TrendingStarWeight * count
	}
	for repoID, count := range actors {
		scores[repoID] += count
	}
	return scores
}

// findTrendingRepos returns the repositories with the best trending score that
// the given context's doer may see, best first. It renders a server error and
// returns nil on failure.
func findTrendingRepos(ctx *context.Context, limit int) repo_model.RepositoryList {
	if limit <= 0 {
		return nil
	}

	since := timeutil.TimeStampNow().AddDuration(-time.Duration(setting.Service.Explore.TrendingWindowDays) * 24 * time.Hour)
	stars, err := repo_model.CountRecentStarsPerRepo(ctx, since, trendingCandidateLimit)
	if err != nil {
		ctx.ServerError("CountRecentStarsPerRepo", err)
		return nil
	}
	actors, err := activities.CountActiveUsersPerRepo(ctx, since, trendingCandidateLimit)
	if err != nil {
		ctx.ServerError("CountActiveUsersPerRepo", err)
		return nil
	}

	scores := trendingScores(stars, actors)
	ids := make([]int64, 0, len(scores))
	for repoID := range scores {
		ids = append(ids, repoID)
	}
	slices.SortFunc(ids, func(a, b int64) int {
		return cmp.Or(cmp.Compare(scores[b], scores[a]), cmp.Compare(a, b))
	})
	ids = ids[:min(limit, len(ids))]

	opts := &repo_model.SearchRepoOptions{
		Actor:      ctx.Doer,
		Private:    ctx.Doer != nil,
		AllPublic:  true,
		AllLimited: true,
	}
	repos, _, err := repo_model.SearchRepositoryByCondition(ctx, opts,
		repo_model.SearchRepositoryCondition(opts).And(builder.In("id", ids)), true)
	if err != nil {
		ctx.ServerError("SearchRepositoryByCondition", err)
		return nil
	}

	// The search returns repositories alphabetically, restore the score order.
	byID := make(map[int64]*repo_model.Repository, len(repos))
	for _, repo := range repos {
		byID[repo.ID] = repo
	}
	result := make(repo_model.RepositoryList, 0, len(repos))
	for _, repoID := range ids {
		if repo, ok := byID[repoID]; ok {
			result = append(result, repo)
		}
	}
	return result
}

func searchRecentRepos(ctx *context.Context, limit int) repo_model.RepositoryList {
	repos, _, err := repo_model.SearchRepository(ctx, &repo_model.SearchRepoOptions{
		ListOptions: db.ListOptions{Page: 1, PageSize: limit},
		Actor:       ctx.Doer,
		Private:     ctx.Doer != nil,
		AllPublic:   true,
		AllLimited:  true,
		OrderBy:     db.SearchOrderByRecentUpdated,
	})
	if err != nil {
		ctx.ServerError("SearchRepository", err)
		return nil
	}
	return repos
}

func setExplorePageData(ctx *context.Context) {
	ctx.Data["UsersPageIsDisabled"] = setting.Service.Explore.DisableUsersPage
	ctx.Data["OrganizationsPageIsDisabled"] = setting.Service.Explore.DisableOrganizationsPage
	ctx.Data["CodePageIsDisabled"] = setting.Service.Explore.DisableCodePage
	ctx.Data["TrendingPageIsDisabled"] = setting.Service.Explore.DisableTrendingPage
	ctx.Data["PageIsExplore"] = true
	ctx.Data["IsRepoIndexerEnabled"] = setting.Indexer.RepoIndexerEnabled
}

// Trending render the trending repositories page
func Trending(ctx *context.Context) {
	if setting.Service.Explore.DisableTrendingPage {
		ctx.Redirect(setting.AppSubURL + "/explore/repos")
		return
	}

	setExplorePageData(ctx)
	ctx.Data["Title"] = ctx.Tr("explore.trending")
	ctx.Data["PageIsExploreTrending"] = true

	repos := findTrendingRepos(ctx, setting.Service.Explore.TrendingLimit)
	if ctx.Written() {
		return
	}
	if len(repos) == 0 {
		repos = searchRecentRepos(ctx, setting.Service.Explore.TrendingLimit)
		if ctx.Written() {
			return
		}
		ctx.Data["IsTrendingFallback"] = true
	}
	ctx.Data["Repos"] = repos

	ctx.HTML(http.StatusOK, tplExploreTrending)
}

// Overview renders the explore landing page
func Overview(ctx *context.Context) {
	setExplorePageData(ctx)
	ctx.Data["Title"] = ctx.Tr("explore")
	ctx.Data["PageIsExploreOverview"] = true

	if !setting.Service.Explore.DisableTrendingPage {
		trending := findTrendingRepos(ctx, overviewTrendingRepos)
		if ctx.Written() {
			return
		}
		ctx.Data["TrendingRepos"] = trending

		if !setting.Service.Explore.DisableOrganizationsPage {
			seen := container.Set[int64]{}
			orgs := make(user_model.UserList, 0, overviewTrendingRepos)
			for _, repo := range trending {
				if repo.Owner == nil {
					if err := repo.LoadOwner(ctx); err != nil {
						ctx.ServerError("LoadOwner", err)
						return
					}
				}
				if repo.Owner.IsOrganization() && !seen.Contains(repo.Owner.ID) {
					seen.Add(repo.Owner.ID)
					orgs = append(orgs, repo.Owner)
				}
			}
			ctx.Data["ActiveOrganizations"] = orgs
		}
	}

	recent := searchRecentRepos(ctx, overviewRecentRepos)
	if ctx.Written() {
		return
	}
	ctx.Data["RecentlyUpdatedRepos"] = recent

	topics, _, err := repo_model.FindTopics(ctx, &repo_model.FindTopicOptions{
		ListOptions: db.ListOptions{Page: 1, PageSize: overviewTopics},
	})
	if err != nil {
		ctx.ServerError("FindTopics", err)
		return
	}
	ctx.Data["Topics"] = topics

	ctx.HTML(http.StatusOK, tplExploreOverview)
}
