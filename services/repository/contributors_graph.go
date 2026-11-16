// Copyright 2023 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package repository

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"forgejo.org/models/avatars"
	repo_model "forgejo.org/models/repo"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/git"
	"forgejo.org/modules/gitrepo"
	"forgejo.org/modules/graceful"
	"forgejo.org/modules/json"
	"forgejo.org/modules/log"
	"forgejo.org/modules/process"
	"forgejo.org/modules/setting"
	api "forgejo.org/modules/structs"
	"forgejo.org/modules/sync"

	"code.forgejo.org/go-chi/cache"
)

const contributorStatsCacheKey = "GetContributorStats/%s/%s"

var (
	ErrAwaitGeneration  = errors.New("generation is taken place, retry later")
	contributorDataPool = sync.MutexMap{}
)

type WeekData struct {
	Week      int64 `json:"week"`      // Starting day of the week as Unix timestamp
	Additions int   `json:"additions"` // Number of additions in that week
	Deletions int   `json:"deletions"` // Number of deletions in that week
	Commits   int   `json:"commits"`   // Number of commits in that week
}

// ContributorData represents statistical git commit count data
type ContributorData struct {
	Name         string              `json:"name"`  // Display name of the contributor
	Login        string              `json:"login"` // Login name of the contributor in case it exists
	AvatarLink   string              `json:"avatar_link"`
	HomeLink     string              `json:"home_link"`
	TotalCommits int64               `json:"total_commits"`
	Weeks        map[int64]*WeekData `json:"weeks"`
}

// ExtendedCommitStats contains information for commit stats with author data
type ExtendedCommitStats struct {
	Author *api.CommitUser  `json:"author"`
	Stats  *api.CommitStats `json:"stats"`
}

const (
	layout = time.DateOnly

	// These control characters are very unlikely to occur in commit author
	// names or email addresses, so they can be used to delimit `git log` output.
	commitStatsRecordSeparator = "\x1e"
	commitStatsFieldSeparator  = "\x1f"
)

func parseCommitStatsHeader(header string) (authorName, authorEmail, date string, ok bool) {
	fields := strings.Split(header, commitStatsFieldSeparator)
	if len(fields) != 3 {
		return "", "", "", false
	}

	authorName = strings.TrimSpace(fields[0])
	authorEmail = strings.TrimSpace(fields[1])
	date = strings.TrimSpace(fields[2])
	if authorName == "" || authorEmail == "" || date == "" {
		return "", "", "", false
	}
	return authorName, authorEmail, date, true
}

func findLastSundayBeforeDate(dateStr string) (string, error) {
	date, err := time.Parse(layout, dateStr)
	if err != nil {
		return "", err
	}

	weekday := date.Weekday()
	daysToSubtract := int(weekday) - int(time.Sunday)
	if daysToSubtract < 0 {
		daysToSubtract += 7
	}

	lastSunday := date.AddDate(0, 0, -daysToSubtract)
	return lastSunday.Format(layout), nil
}

// GetContributorStats returns contributors stats for git commits for given revision or default branch
func GetContributorStats(ctx context.Context, cache cache.Cache, repo *repo_model.Repository, revision string) (map[string]*ContributorData, error) {
	// as GetContributorStats is resource intensive we cache the result
	cacheKey := fmt.Sprintf(contributorStatsCacheKey, repo.FullName(), revision)

	// If there's no data in the cache for this repository and revision, then
	// check if you can lock the key in the contributor data pool. If not, then
	// there's already a goroutine working on generating the data. If you can lock
	// it then start the goroutine and give it the release function as 'finish'
	// function. In all cases return to the client that generation started or is
	// still being done and they should check in later to get the result.
	if !cache.IsExist(cacheKey) {
		locked, release := contributorDataPool.TryLock(cacheKey)
		if !locked {
			release()
			return nil, ErrAwaitGeneration
		}

		go generateContributorStats(release, cache, cacheKey, repo, revision)
		return nil, ErrAwaitGeneration
	}

	switch v := cache.Get(cacheKey).(type) {
	case error:
		return nil, v
	case string:
		var cachedStats map[string]*ContributorData
		return cachedStats, json.Unmarshal([]byte(v), &cachedStats)
	default:
		return nil, errors.New("unexpected type in cache detected")
	}
}

// getExtendedCommitStats return the list of *ExtendedCommitStats for the given revision
func getExtendedCommitStats(repo *git.Repository, revision string /*, limit int */) ([]*ExtendedCommitStats, error) {
	baseCommit, err := repo.GetCommit(revision)
	if err != nil {
		return nil, err
	}
	stdoutReader, stdoutWriter, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = stdoutReader.Close()
		_ = stdoutWriter.Close()
	}()

	gitCmd := git.NewCommand(repo.Ctx, "log", "--numstat", "--no-merges", "--pretty=format:"+commitStatsRecordSeparator+"%aN"+commitStatsFieldSeparator+"%aE"+commitStatsFieldSeparator+"%as", "--reverse")
	// AddOptionFormat("--max-count=%d", limit)
	gitCmd.AddDynamicArguments(baseCommit.ID.String())

	var extendedCommitStats []*ExtendedCommitStats
	stderr := new(strings.Builder)
	err = gitCmd.Run(&git.RunOpts{
		Dir:    repo.Path,
		Stdout: stdoutWriter,
		Stderr: stderr,
		PipelineFunc: func(ctx context.Context, cancel context.CancelFunc) error {
			_ = stdoutWriter.Close()
			scanner := bufio.NewScanner(stdoutReader)

			var current *ExtendedCommitStats
			flush := func() {
				if current == nil {
					return
				}
				current.Stats.Total = current.Stats.Additions + current.Stats.Deletions
				extendedCommitStats = append(extendedCommitStats, current)
				current = nil
			}

			for scanner.Scan() {
				line := scanner.Text()
				if strings.HasPrefix(line, commitStatsRecordSeparator) {
					flush()

					authorName, authorEmail, date, ok := parseCommitStatsHeader(strings.TrimPrefix(line, commitStatsRecordSeparator))
					if !ok {
						log.Warn("Something is wrong with git log output, skipping...")
						continue
					}

					current = &ExtendedCommitStats{
						Author: &api.CommitUser{
							Identity: api.Identity{
								Name:  authorName,
								Email: authorEmail,
							},
							Date: date,
						},
						Stats: &api.CommitStats{},
					}
					continue
				}

				if current == nil {
					continue
				}

				// <additions>\t<deletions>\t<path>; binary files use "-" for both counts
				fields := strings.Split(line, "\t")
				if len(fields) != 3 {
					continue
				}
				additions, _ := strconv.Atoi(fields[0])
				deletions, _ := strconv.Atoi(fields[1])
				current.Stats.Additions += additions
				current.Stats.Deletions += deletions
			}
			flush()

			if err := scanner.Err(); err != nil {
				return fmt.Errorf("scan git log output: %w", err)
			}
			_ = stdoutReader.Close()
			return nil
		},
	})
	if err != nil {
		return nil, fmt.Errorf("Failed to get ContributorsCommitStats for repository.\nError: %w\nStderr: %s", err, stderr)
	}

	return extendedCommitStats, nil
}

func generateContributorStats(done func(), cache cache.Cache, cacheKey string, repo *repo_model.Repository, revision string) {
	desc := fmt.Sprintf("Generated contributor stats [%s]", cacheKey)
	ctx, _, finished := process.GetManager().AddTypedContext(graceful.GetManager().HammerContext(), desc, process.NormalProcessType, true)
	defer done()
	defer finished()

	gitRepo, err := gitrepo.OpenRepository(ctx, repo)
	if err != nil {
		log.Error("OpenRepository[repo=%q]: %v", repo.FullName(), err)
		return
	}
	defer gitRepo.Close()

	extendedCommitStats, err := getExtendedCommitStats(gitRepo, revision)
	if err != nil {
		log.Error("getExtendedCommitStats[repo=%q revision=%q]: %v", repo.FullName(), revision, err)
		return
	}
	if len(extendedCommitStats) == 0 {
		log.Error("No commit stats were returned [repo=%q revision=%q]", repo.FullName(), revision)
		return
	}

	layout := time.DateOnly

	unknownUserAvatarLink := user_model.NewGhostUser().AvatarLinkWithSize(ctx, 0)
	contributorsCommitStats := make(map[string]*ContributorData)
	contributorsCommitStats["total"] = &ContributorData{
		Name:  "Total",
		Weeks: make(map[int64]*WeekData),
	}
	total := contributorsCommitStats["total"]

	for _, v := range extendedCommitStats {
		userEmail := v.Author.Email
		if len(userEmail) == 0 {
			continue
		}
		u, _ := user_model.GetUserByEmail(ctx, userEmail)
		if u != nil {
			// update userEmail with user's primary email address so
			// that different mail addresses will linked to same account
			userEmail = u.GetEmail()
		}
		// duplicated logic
		if _, ok := contributorsCommitStats[userEmail]; !ok {
			if u == nil {
				avatarLink := avatars.GenerateEmailAvatarFastLink(ctx, userEmail, 0)
				if avatarLink == "" {
					avatarLink = unknownUserAvatarLink
				}
				contributorsCommitStats[userEmail] = &ContributorData{
					Name:       v.Author.Name,
					AvatarLink: avatarLink,
					Weeks:      make(map[int64]*WeekData),
				}
			} else {
				contributorsCommitStats[userEmail] = &ContributorData{
					Name:       u.DisplayName(),
					Login:      u.LowerName,
					AvatarLink: u.AvatarLinkWithSize(ctx, 0),
					HomeLink:   u.HomeLink(),
					Weeks:      make(map[int64]*WeekData),
				}
			}
		}
		// Update user statistics
		user := contributorsCommitStats[userEmail]
		startingOfWeek, _ := findLastSundayBeforeDate(v.Author.Date)

		val, _ := time.Parse(layout, startingOfWeek)
		week := val.UnixMilli()

		if user.Weeks[week] == nil {
			user.Weeks[week] = &WeekData{
				Additions: 0,
				Deletions: 0,
				Commits:   0,
				Week:      week,
			}
		}
		if total.Weeks[week] == nil {
			total.Weeks[week] = &WeekData{
				Additions: 0,
				Deletions: 0,
				Commits:   0,
				Week:      week,
			}
		}
		user.Weeks[week].Additions += v.Stats.Additions
		user.Weeks[week].Deletions += v.Stats.Deletions
		user.Weeks[week].Commits++
		user.TotalCommits++

		// Update overall statistics
		total.Weeks[week].Additions += v.Stats.Additions
		total.Weeks[week].Deletions += v.Stats.Deletions
		total.Weeks[week].Commits++
		total.TotalCommits++
	}

	data, err := json.Marshal(contributorsCommitStats)
	if err != nil {
		log.Error("json.Marshal[repo=%q revision=%q]: %v", repo.FullName(), revision, err)
		return
	}

	// Store the data as an string, to make it uniform what data type is returned
	// from caches.
	if err := cache.Put(cacheKey, string(data), setting.CacheService.TTLSeconds()); err != nil {
		log.Error("cache.Put[repo=%q revision=%q]: %v", repo.FullName(), revision, err)
		return
	}
}
