// Copyright 2026 The Forgejo Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package integration

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/git"
	"forgejo.org/tests"
	"forgejo.org/tests/forgery"

	"github.com/PuerkitoBio/goquery"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPullCompareSets(t *testing.T) {
	onApplicationRun(t, func(t *testing.T, u *url.URL) {
		owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
		session := loginUser(t, owner.LoginName)

		t.Run("List All Force Push Events", func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			repo := forgery.CreateRepository(t, owner, &forgery.CreateRepositoryOptions{
				Files: forgery.FilesInit{},
			})

			repoURL := fmt.Sprintf("%s%s.git", u.String(), repo.FullName())
			clonePath := forcePushRefClone(t, repoURL, owner.Name)
			heads := []string{forcePushRefRevParse(t, clonePath, "main")}

			require.NoError(t, git.NewCommand(t.Context(), "switch", "-c").AddDynamicArguments("branch", "main").Run(&git.RunOpts{Dir: clonePath}))

			require.NoError(t, os.WriteFile(filepath.Join(clonePath, "README.md"), []byte("init\n"), 0o600))
			require.NoError(t, git.NewCommand(t.Context(), "add", "README.md").Run(&git.RunOpts{Dir: clonePath}))
			require.NoError(t, git.NewCommand(t.Context(), "commit", "-m").
				AddDynamicArguments("init").
				Run(&git.RunOpts{Dir: clonePath}))
			head := forcePushRefRevParse(t, clonePath, "branch")
			heads = append(heads, head)
			require.NoError(t, git.NewCommand(t.Context(), "push", "origin").
				AddDynamicArguments(fmt.Sprintf("%s:refs/for/main/1", head)).
				Run(&git.RunOpts{Dir: clonePath}))

			for i := range 5 {
				require.NoError(t, os.WriteFile(filepath.Join(clonePath, "README.md"), []byte(fmt.Sprintf("edit %d\n", i)), 0o600))
				require.NoError(t, git.NewCommand(t.Context(), "add", "README.md").Run(&git.RunOpts{Dir: clonePath}))
				require.NoError(t, git.NewCommand(t.Context(), "commit", "--amend", "-m").
					AddDynamicArguments(fmt.Sprintf("edit %d", i)).
					Run(&git.RunOpts{Dir: clonePath}))
				head := forcePushRefRevParse(t, clonePath, "branch")
				heads = append(heads, head)
				require.NoError(t, git.NewCommand(t.Context(), "push", "-f", "origin").
					AddDynamicArguments(fmt.Sprintf("%s:refs/pull/1/head", head)).
					Run(&git.RunOpts{Dir: clonePath}))
			}

			// Select an event other than the first one, so that both dropdowns will need to be filtered
			req := NewRequestf(t, "GET", "/%s/%s/pulls/1/range-diff/%s..%s/%s..%s", owner.Name, repo.Name, heads[0], heads[3], heads[0], heads[4])
			resp := session.MakeRequest(t, req, http.StatusOK)
			doc := NewHTMLParser(t, resp.Body)

			doc.AssertDropdownHasSelectedOption(t, "from", fmt.Sprintf("%s..%s", heads[0], heads[3]))
			doc.AssertDropdownHasSelectedOption(t, "to", fmt.Sprintf("%s..%s", heads[0], heads[4]))

			fromValues := doc.AssertDropdown(t, "from").Find(".menu [data-value]").Map(func(i int, s *goquery.Selection) string {
				value, _ := s.Attr("data-value")
				return value
			})
			toValues := doc.AssertDropdown(t, "to").Find(".menu [data-value]").Map(func(i int, s *goquery.Selection) string {
				value, _ := s.Attr("data-value")
				return value
			})

			// A dropdown should not contain the other's values
			assert.Equal(t, []string{
				fmt.Sprintf("%s..%s", heads[0], heads[1]),
				fmt.Sprintf("%s..%s", heads[0], heads[2]),
				fmt.Sprintf("%s..%s", heads[0], heads[3]),
			}, fromValues)
			assert.Equal(t, []string{
				fmt.Sprintf("%s..%s", heads[0], heads[4]),
				fmt.Sprintf("%s..%s", heads[0], heads[5]),
				fmt.Sprintf("%s..%s", heads[0], heads[6]),
			}, toValues)
		})
	})
}
