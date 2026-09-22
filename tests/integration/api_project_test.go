// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package integration

import (
	"cmp"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	auth_model "forgejo.org/models/auth"
	issues_model "forgejo.org/models/issues"
	"forgejo.org/models/organization"
	"forgejo.org/models/perm"
	project_model "forgejo.org/models/project"
	repo_model "forgejo.org/models/repo"
	"forgejo.org/models/unit"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	project_module "forgejo.org/modules/project"
	api "forgejo.org/modules/structs"
	"forgejo.org/services/convert"
	"forgejo.org/tests"
	"forgejo.org/tests/forgery"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type runOpts struct {
	token         string
	owner         *user_model.User
	repo          *repo_model.Repository
	projectID     int64
	shouldSucceed bool
	ownerType     project_module.APIOwnerType
}

func getProjectAPIBaseString(opts *runOpts) string {
	var projectAPIBaseString string
	switch opts.ownerType {
	case project_module.APIOwnerTypeIndividual:
		projectAPIBaseString = "/api/v1/users/" + opts.owner.LowerName
	case project_module.APIOwnerTypeOrganization:
		projectAPIBaseString = "/api/v1/orgs/" + opts.owner.LowerName
	case project_module.APIOwnerTypeRepository:
		projectAPIBaseString = "/api/v1/repos/" + opts.owner.LowerName + "/" + opts.repo.LowerName
	}
	return projectAPIBaseString
}

// createProject creates a project.
func createProject(t *testing.T, runOpts *runOpts, projectName string) api.Project {
	var project api.Project
	endpoint := getProjectAPIBaseString(runOpts) + "/projects"
	resp := jsonRequestWithAuth(t, runOpts.token, "POST", endpoint, http.StatusCreated,
		&api.CreateOrUpdateProjectOptions{
			Title:        projectName,
			Description:  projectName,
			TemplateType: project_module.APITemplateTypeNone.String(),
			CardType:     project_module.APICardTypeTextOnly.String(),
		},
	)
	DecodeJSON(t, resp, &project)
	return project
}

func getProject(t *testing.T, token, projectAPIBaseString string, pID int64, status int) *httptest.ResponseRecorder {
	return projectsIDEndpoint(t, token, "GET", projectAPIBaseString, pID, status)
}

func deleteProject(t *testing.T, token, projectAPIBaseString string, pID int64, status int) *httptest.ResponseRecorder {
	return projectsIDEndpoint(t, token, "DELETE", projectAPIBaseString, pID, status)
}

func projectsIDEndpoint(t *testing.T, token, method, projectAPIBaseString string, pID int64, status int) *httptest.ResponseRecorder {
	projectAPIString := fmt.Sprintf("%v/projects/%v", projectAPIBaseString, pID)
	return requestWithAuth(t, token, method, projectAPIString, status)
}

// createProjectColumn creates a column.
func createProjectColumn(t *testing.T, runOpts *runOpts, columnName string) api.ProjectColumn {
	var projectColumn api.ProjectColumn
	endpoint := getProjectAPIBaseString(runOpts) + fmt.Sprintf("/projects/%d/columns", runOpts.projectID)
	resp := jsonRequestWithAuth(t, runOpts.token, "POST",
		endpoint,
		http.StatusCreated,
		api.CreateOrUpdateProjectColumnOptions{
			Title: columnName,
		},
	)
	DecodeJSON(t, resp, &projectColumn)
	return projectColumn
}

// createProjectIssue creates an issue.
func createProjectIssue(t *testing.T, runOpts *runOpts, columnID int64, issueName string, isPull bool) api.ProjectIssue {
	// create issue
	var issue *issues_model.Issue
	if isPull {
		issue = forgery.CreatePullRequest(t, runOpts.owner, runOpts.repo, issueName, issueName)
	} else {
		issue = forgery.CreateIssue(t, runOpts.owner, runOpts.repo, issueName, issueName)
	}

	// create project issue
	var projectIssue api.ProjectIssue
	endpoint := getProjectAPIBaseString(runOpts) + fmt.Sprintf("/projects/%d/columns/%d/issues", runOpts.projectID, columnID)
	if columnID == 0 {
		endpoint = getProjectAPIBaseString(runOpts) + fmt.Sprintf("/projects/%d/issues", runOpts.projectID)
	}
	resp := jsonRequestWithAuth(t, runOpts.token, "POST", endpoint,
		http.StatusCreated,
		&api.CreateProjectIssueOptions{
			IssueID: issue.ID,
		},
	)
	DecodeJSON(t, resp, &projectIssue)
	return projectIssue
}

func requestWithAuth(
	t *testing.T,
	token, method, endpoint string,
	status int,
) *httptest.ResponseRecorder {
	req := NewRequest(t, method, endpoint).AddTokenAuth(token)
	return MakeRequest(t, req, status)
}

func jsonRequestWithAuth(t *testing.T, token, method, endpoint string, statusCode int, opts any) *httptest.ResponseRecorder {
	req := NewRequestWithJSON(
		t, method,
		endpoint,
		&opts,
	).AddTokenAuth(token)
	resp := MakeRequest(t, req, statusCode)
	return resp
}

// TestProjectAPIListProjectsPagination tests ListProjects in the Project API
// with pagination.
func TestProjectAPIListProjectsPagination(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// user and token, repo
	user := forgery.CreateUser(t, nil)
	session := loginUser(t, user.Name)
	token := getTokenForLoggedInUser(t, session, auth_model.AccessTokenScopeWriteProject)
	repo := forgery.CreateRepository(t, user, nil)

	// create projects
	numProjects := 100
	projects := []*api.Project{}
	for range numProjects {
		projects = append(projects, convert.ToAPIProject(forgery.CreateProject(t, repo, nil)))
	}

	// list projects
	limit := 10   // maximum number of entries in api call response
	numCalls := 0 // number of performed api calls
	gotProjects := []*api.Project{}
	for i := range numProjects {
		var projResp []*api.Project
		resp := requestWithAuth(
			t, token, "GET",
			fmt.Sprintf(
				"/api/v1/repos/%v/%v/projects?page=%d&limit=%d",
				user.Name,
				repo.Name,
				i+1,
				limit,
			),
			http.StatusOK,
		)
		DecodeJSON(t, resp, &projResp)
		numCalls++

		assert.Equal(t, strconv.Itoa(numProjects), resp.Result().Header.Get("X-Total-Count"))
		assert.NotEmpty(t, resp.Result().Header.Get("Link"))
		gotProjects = append(gotProjects, projResp...)

		if len(gotProjects) == numProjects {
			break
		}
	}
	assert.Len(t, gotProjects, numProjects)
	projSort := func(a, b *api.Project) int {
		return cmp.Compare(a.ID, b.ID)
	}
	slices.SortFunc(projects, projSort)
	slices.SortFunc(gotProjects, projSort)
	assert.Equal(t, projects, gotProjects)
	assert.Equal(t, numProjects/limit, numCalls)
}

// TestProjectAPIListProjectColumnsPagination tests ListProjectColumns in the
// Project API with pagination.
func TestProjectAPIListProjectColumnsPagination(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// user and token, repo
	user := forgery.CreateUser(t, nil)
	session := loginUser(t, user.Name)
	token := getTokenForLoggedInUser(t, session, auth_model.AccessTokenScopeWriteProject)
	repo := forgery.CreateRepository(t, user, nil)

	// create project
	project := forgery.CreateProject(t, repo, nil)

	// create columns
	numColumns := 20
	columns := []api.ProjectColumn{}
	for i := range numColumns {
		n := fmt.Sprintf("column-%d", i)
		columns = append(columns,
			createProjectColumn(t, &runOpts{
				token:     token,
				owner:     user,
				repo:      repo,
				ownerType: project_module.APIOwnerTypeRepository,
				projectID: project.ID,
			}, n))
	}

	// list columns
	limit := 2    // maximum number of entries in api call response
	numCalls := 0 // number of performed api calls
	gotColumns := []api.ProjectColumn{}
	for i := range numColumns {
		var colResp []api.ProjectColumn
		resp := requestWithAuth(
			t, token, "GET",
			fmt.Sprintf(
				"/api/v1/repos/%v/%v/projects/%d/columns?page=%d&limit=%d",
				user.Name,
				repo.Name,
				project.ID,
				i+1,
				limit,
			),
			http.StatusOK,
		)
		DecodeJSON(t, resp, &colResp)
		numCalls++

		assert.Equal(t, strconv.Itoa(numColumns), resp.Result().Header.Get("X-Total-Count"))
		assert.NotEmpty(t, resp.Result().Header.Get("Link"))
		gotColumns = append(gotColumns, colResp...)

		if len(gotColumns) == numColumns {
			break
		}
	}
	assert.Len(t, gotColumns, numColumns)
	assert.Equal(t, columns, gotColumns)
	assert.Equal(t, numColumns/limit, numCalls)
}

// TestProjectAPIListProjectIssuesPagination tests ListProjectColumnIssues and
// ListProjectIssues in the Project API with pagination.
func TestProjectAPIListProjectIssuesPagination(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// user and token, repo
	user := forgery.CreateUser(t, nil)
	session := loginUser(t, user.Name)
	token := getTokenForLoggedInUser(t, session,
		auth_model.AccessTokenScopeWriteProject,
		auth_model.AccessTokenScopeWriteIssue,
	)
	repo := forgery.CreateRepository(t, user, nil)

	// create project
	project := forgery.CreateProject(t, repo, nil)

	// create column
	column := createProjectColumn(t, &runOpts{
		token:     token,
		owner:     user,
		repo:      repo,
		ownerType: project_module.APIOwnerTypeRepository,
		projectID: project.ID,
	}, "test-column")

	// create issues
	numIssues := 100
	issues := []api.ProjectIssue{}
	for i := range numIssues {
		n := fmt.Sprintf("issue-%d", i)
		issues = append(issues,
			createProjectIssue(t,
				&runOpts{
					token:     token,
					owner:     user,
					repo:      repo,
					projectID: project.ID,
					ownerType: project_module.APIOwnerTypeRepository,
				}, column.ID, n, false))
	}

	// list issues
	listIssues := func(t *testing.T, url string) {
		limit := 10   // maximum number of entries in api call response
		numCalls := 0 // number of performed api calls
		gotIssues := []api.ProjectIssue{}
		for i := range numIssues {
			var issueResp []api.ProjectIssue
			resp := requestWithAuth(
				t, token, "GET",
				fmt.Sprintf(
					"%s?page=%d&limit=%d",
					url,
					i+1,
					limit,
				),
				http.StatusOK,
			)
			DecodeJSON(t, resp, &issueResp)
			numCalls++

			assert.Equal(t, strconv.Itoa(numIssues), resp.Result().Header.Get("X-Total-Count"))
			assert.NotEmpty(t, resp.Result().Header.Get("Link"))
			gotIssues = append(gotIssues, issueResp...)

			if len(gotIssues) == numIssues {
				break
			}
		}
		assert.Len(t, gotIssues, numIssues)
		assert.Equal(t, issues, gotIssues)
		assert.Equal(t, numIssues/limit, numCalls)
	}
	t.Run("ListProjectColumnIssues", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		url := fmt.Sprintf(
			"/api/v1/repos/%v/%v/projects/%d/columns/%d/issues",
			user.Name,
			repo.Name,
			project.ID,
			column.ID,
		)
		listIssues(t, url)
	})
	t.Run("ListProjectIssues", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		url := fmt.Sprintf(
			"/api/v1/repos/%s/%s/projects/%d/issues",
			user.Name,
			repo.Name,
			project.ID,
		)
		listIssues(t, url)
	})
}

type projectTestData struct {
	user           *user_model.User
	userWriteToken string
	userReadToken  string
	userRepo       *repo_model.Repository
	userRepo2      *repo_model.Repository
	userOrg        *organization.Organization
	userOrgRepo    *repo_model.Repository

	other           *user_model.User
	otherWriteToken string
	otherReadToken  string
	otherRepo       *repo_model.Repository
	otherOrg        *organization.Organization
	otherOrgRepo    *repo_model.Repository

	userProject api.Project
	orgProject  api.Project
	repoProject api.Project

	userColumn api.ProjectColumn
	orgColumn  api.ProjectColumn
	repoColumn api.ProjectColumn

	userIssue api.ProjectIssue
	orgIssue  api.ProjectIssue
	repoIssue api.ProjectIssue
}

func getProjectTestData(t *testing.T) *projectTestData {
	// user
	user := forgery.CreateUser(t, nil)
	userSession := loginUser(t, user.Name)
	userWriteToken := getTokenForLoggedInUser(t, userSession,
		auth_model.AccessTokenScopeWriteProject,
	)
	userReadToken := getTokenForLoggedInUser(t, userSession,
		auth_model.AccessTokenScopeReadProject,
	)
	userRepo := forgery.CreateRepository(t, user, nil)
	userRepo2 := forgery.CreateRepository(t, user, nil)
	userOrg := forgery.CreateOrganisation(t, user, nil)
	userOrgRepo := forgery.CreateRepository(t, userOrg.AsUser(), nil)

	// other user
	other := forgery.CreateUser(t, nil)
	otherSession := loginUser(t, other.Name)
	otherWriteToken := getTokenForLoggedInUser(t, otherSession,
		auth_model.AccessTokenScopeWriteProject,
	)
	otherReadToken := getTokenForLoggedInUser(t, otherSession,
		auth_model.AccessTokenScopeReadProject,
	)
	otherRepo := forgery.CreateRepository(t, other, nil)
	otherOrg := forgery.CreateOrganisation(t, other, nil)
	otherOrgRepo := forgery.CreateRepository(t, otherOrg.AsUser(), nil)

	// projects for user
	userProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
	}, "User Project")
	orgProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		ownerType: project_module.APIOwnerTypeOrganization,
	}, "Org Project")
	repoProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		ownerType: project_module.APIOwnerTypeRepository,
	}, "Repo Project")

	// columns for user projects
	userColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
		projectID: userProject.ID,
	}, "User Project Column")
	orgColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		ownerType: project_module.APIOwnerTypeOrganization,
		projectID: orgProject.ID,
	}, "Org Project Column")
	repoColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		ownerType: project_module.APIOwnerTypeRepository,
		projectID: repoProject.ID,
	}, "Repo Project Column")

	// project issues for user projects
	userIssue := createProjectIssue(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		projectID: userProject.ID,
		ownerType: project_module.APIOwnerTypeIndividual,
	}, userColumn.ID, "User Project Issue", false)
	orgIssue := createProjectIssue(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		repo:      userOrgRepo,
		projectID: orgProject.ID,
		ownerType: project_module.APIOwnerTypeOrganization,
	}, orgColumn.ID, "Org Project Issue", false)
	repoIssue := createProjectIssue(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		projectID: repoProject.ID,
		ownerType: project_module.APIOwnerTypeRepository,
	}, repoColumn.ID, "Repo Project Issue", false)

	return &projectTestData{
		user:           user,
		userWriteToken: userWriteToken,
		userReadToken:  userReadToken,
		userRepo:       userRepo,
		userRepo2:      userRepo2,
		userOrg:        userOrg,
		userOrgRepo:    userOrgRepo,

		other:           other,
		otherWriteToken: otherWriteToken,
		otherReadToken:  otherReadToken,
		otherRepo:       otherRepo,
		otherOrg:        otherOrg,
		otherOrgRepo:    otherOrgRepo,

		userProject: userProject,
		orgProject:  orgProject,
		repoProject: repoProject,

		userColumn: userColumn,
		orgColumn:  orgColumn,
		repoColumn: repoColumn,

		userIssue: userIssue,
		orgIssue:  orgIssue,
		repoIssue: repoIssue,
	}
}

func TestProjectAPICreateProject(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// test creates
	data := getProjectTestData(t)
	for _, tt := range []struct {
		name   string
		url    string
		token  string
		status int
	}{
		// user project
		{
			"user project, create by user, read token",
			fmt.Sprintf("/api/v1/users/%s/projects", data.user.Name),
			data.userReadToken,
			http.StatusForbidden,
		},
		{
			"user project, create by other",
			fmt.Sprintf("/api/v1/users/%s/projects", data.user.Name),
			data.otherWriteToken,
			http.StatusForbidden,
		},
		{
			"user project, create by user, write token",
			fmt.Sprintf("/api/v1/users/%s/projects", data.user.Name),
			data.userWriteToken,
			http.StatusCreated,
		},

		// org project
		{
			"org project, create by user, read token",
			fmt.Sprintf("/api/v1/orgs/%s/projects", data.userOrg.Name),
			data.userReadToken,
			http.StatusForbidden,
		},
		{
			"org project, create by other",
			fmt.Sprintf("/api/v1/orgs/%s/projects", data.userOrg.Name),
			data.otherWriteToken,
			http.StatusForbidden,
		},
		{
			"org project, create by user, write token",
			fmt.Sprintf("/api/v1/orgs/%s/projects", data.userOrg.Name),
			data.userWriteToken,
			http.StatusCreated,
		},

		// repo project, user
		{
			"repo project, create by user, read token",
			fmt.Sprintf("/api/v1/repos/%s/%s/projects", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			http.StatusForbidden,
		},
		{
			"repo project, create by other",
			fmt.Sprintf("/api/v1/repos/%s/%s/projects", data.user.Name, data.userRepo.Name),
			data.otherWriteToken,
			http.StatusForbidden,
		},
		{
			"repo project, create by user, write token",
			fmt.Sprintf("/api/v1/repos/%s/%s/projects", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			http.StatusCreated,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// create project
			resp := jsonRequestWithAuth(t, tt.token, "POST", tt.url, tt.status,
				&api.CreateOrUpdateProjectOptions{
					Title:        "Test Project",
					Description:  "Test Description",
					TemplateType: "none",
					CardType:     "text_only",
				},
			)

			// check response
			if tt.status == http.StatusCreated {
				var proj api.Project
				DecodeJSON(t, resp, &proj)
				assert.Equal(t, "Test Project", proj.Title)
				assert.Equal(t, "Test Description", proj.Description)
				assert.Equal(t, "none", proj.TemplateType)
				assert.Equal(t, "text_only", proj.CardType)
			}
		})
	}
}

func TestProjectAPIListProjects(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// test lists
	data := getProjectTestData(t)
	for _, tt := range []struct {
		name    string
		url     string
		token   string
		project api.Project
		status  int
		expect  []api.Project
	}{
		// user project, user
		{
			"user project, list by user",
			fmt.Sprintf("/api/v1/users/%s/projects", data.user.Name),
			data.userReadToken,
			data.userProject,
			http.StatusOK,
			[]api.Project{data.userProject},
		},
		{
			"user project, list by user, write token",
			fmt.Sprintf("/api/v1/users/%s/projects", data.user.Name),
			data.userWriteToken,
			data.userProject,
			http.StatusOK,
			[]api.Project{data.userProject},
		},
		{
			"user project, list by other",
			fmt.Sprintf("/api/v1/users/%s/projects", data.user.Name),
			data.otherReadToken,
			data.userProject,
			http.StatusOK,
			[]api.Project(nil),
		},

		// org project
		{
			"org project, list by user",
			fmt.Sprintf("/api/v1/orgs/%s/projects", data.userOrg.Name),
			data.userReadToken,
			data.orgProject,
			http.StatusOK,
			[]api.Project{data.orgProject},
		},
		{
			"org project, list by other",
			fmt.Sprintf("/api/v1/orgs/%s/projects", data.userOrg.Name),
			data.otherReadToken,
			data.orgProject,
			http.StatusOK,
			[]api.Project{data.orgProject},
		},

		// repo project
		{
			"repo project, list by user",
			fmt.Sprintf("/api/v1/repos/%s/%s/projects", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusOK,
			[]api.Project{data.repoProject},
		},
		{
			"repo project, list by other",
			fmt.Sprintf("/api/v1/repos/%s/%s/projects", data.user.Name, data.userRepo.Name),
			data.otherReadToken,
			data.repoProject,
			http.StatusOK,
			[]api.Project{data.repoProject},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// list projects
			resp := requestWithAuth(t, tt.token, "GET", tt.url, tt.status)

			// check response
			if tt.status == http.StatusOK {
				var projs []api.Project
				DecodeJSON(t, resp, &projs)
				assert.Equal(t, tt.expect, projs)
			}
		})
	}
}

func TestProjectAPIGetProject(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// test gets
	data := getProjectTestData(t)
	for _, tt := range []struct {
		name    string
		baseURL string
		token   string
		project api.Project
		status  int
	}{
		// user project, user
		{
			"user project, get by user",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userReadToken,
			data.userProject,
			http.StatusOK,
		},
		{
			"user project, get by user, write token",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userWriteToken,
			data.userProject,
			http.StatusOK,
		},
		{
			"user project, get by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userReadToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, get by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.userProject,
			http.StatusNotFound,
		},

		// user project, other
		{
			"user project, get by other",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.otherReadToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, get by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherReadToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, get by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherReadToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, get by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherReadToken,
			data.userProject,
			http.StatusNotFound,
		},

		// org project, user
		{
			"org project, get by user",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userReadToken,
			data.orgProject,
			http.StatusOK,
		},
		{
			"org project, get by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userReadToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, get by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.orgProject,
			http.StatusNotFound,
		},

		// org project, other
		{
			"org project, get by other",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.otherReadToken,
			data.orgProject,
			http.StatusOK,
		},
		{
			"org project, get by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherReadToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, get by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherReadToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, get by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherReadToken,
			data.orgProject,
			http.StatusNotFound,
		},

		// repo project, user
		{
			"repo project, get by user",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusOK,
		},
		{
			"repo project, get by user, via wrong repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo2.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, get by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, get by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, get by user, via org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.userOrg.Name, data.userOrgRepo.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusNotFound,
		},

		// repo project, other
		{
			"repo project, get by other",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.otherReadToken,
			data.repoProject,
			http.StatusOK,
		},
		{
			"repo project, get by other, via other's repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.other.Name, data.otherRepo.Name),
			data.otherReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, get by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, get by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, get by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// get project
			endpoint := fmt.Sprintf("%s/projects/%d",
				tt.baseURL, tt.project.ID)
			resp := requestWithAuth(t, tt.token, "GET", endpoint, tt.status)
			if tt.status == http.StatusOK {
				var proj api.Project
				DecodeJSON(t, resp, &proj)
				assert.Equal(t, tt.project, proj)
			}
		})
	}
}

func TestProjectAPIUpdateProject(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// test updates
	data := getProjectTestData(t)
	for _, tt := range []struct {
		name    string
		baseURL string
		token   string
		project api.Project
		status  int
	}{
		// user project, user
		{
			"user project, update by user, read token",
			fmt.Sprintf("/api/v1/users/%s/projects", data.user.Name),
			data.userReadToken,
			data.userProject,
			http.StatusForbidden,
		},
		{
			"user project, update by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s/projects", data.userOrg.Name),
			data.userWriteToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, update by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s/projects", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			data.userProject,
			http.StatusNotFound,
		},

		// user project, other
		{
			"user project, update by other",
			fmt.Sprintf("/api/v1/users/%s/projects", data.user.Name),
			data.otherWriteToken,
			data.userProject,
			http.StatusForbidden,
		},
		{
			"user project, update by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s/projects", data.other.Name),
			data.otherWriteToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, update by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s/projects", data.otherOrg.Name),
			data.otherWriteToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, update by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s/projects", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherWriteToken,
			data.userProject,
			http.StatusNotFound,
		},

		// org project, user
		{
			"org project, update by user, read token",
			fmt.Sprintf("/api/v1/orgs/%s/projects", data.userOrg.Name),
			data.userReadToken,
			data.orgProject,
			http.StatusForbidden,
		},
		{
			"org project, update by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s/projects", data.user.Name),
			data.userWriteToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, update by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s/projects", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			data.orgProject,
			http.StatusNotFound,
		},

		// org project, other
		{
			"org project, update by other",
			fmt.Sprintf("/api/v1/orgs/%s/projects", data.userOrg.Name),
			data.otherWriteToken,
			data.orgProject,
			http.StatusForbidden,
		},
		{
			"org project, update by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s/projects", data.other.Name),
			data.otherWriteToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, update by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s/projects", data.otherOrg.Name),
			data.otherWriteToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, update by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s/projects", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherWriteToken,
			data.orgProject,
			http.StatusNotFound,
		},

		// repo project, user
		{
			"repo project, update by user, read token",
			fmt.Sprintf("/api/v1/repos/%s/%s/projects", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusForbidden,
		},
		{
			"repo project, update by user, via wrong repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s/projects", data.user.Name, data.userRepo2.Name),
			data.userWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, update by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s/projects", data.user.Name),
			data.userWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, update by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s/projects", data.userOrg.Name),
			data.userWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, update by user, via org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s/projects", data.userOrg.Name, data.userOrgRepo.Name),
			data.userWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},

		// repo project, other
		{
			"repo project, update by other",
			fmt.Sprintf("/api/v1/repos/%s/%s/projects", data.user.Name, data.userRepo.Name),
			data.otherWriteToken,
			data.repoProject,
			http.StatusForbidden,
		},
		{
			"repo project, update by other, via other's repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s/projects", data.other.Name, data.otherRepo.Name),
			data.otherWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, update by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s/projects", data.other.Name),
			data.otherWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, update by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s/projects", data.otherOrg.Name),
			data.otherWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, update by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s/projects", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},

		// successful updates
		{
			"user project, update by user, write token",
			fmt.Sprintf("/api/v1/users/%s/projects", data.user.Name),
			data.userWriteToken,
			data.userProject,
			http.StatusNoContent,
		},
		{
			"org project, update by user, write token",
			fmt.Sprintf("/api/v1/orgs/%s/projects", data.userOrg.Name),
			data.userWriteToken,
			data.orgProject,
			http.StatusNoContent,
		},
		{
			"repo project, update by user, write token",
			fmt.Sprintf("/api/v1/repos/%s/%s/projects", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			data.repoProject,
			http.StatusNoContent,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// update project
			endpoint := fmt.Sprintf("%s/%d", tt.baseURL, tt.project.ID)
			jsonRequestWithAuth(t, tt.token, "PATCH", endpoint, tt.status,
				&api.CreateOrUpdateProjectOptions{
					Title: "Updated Title",
				},
			)
		})
	}
}

func TestProjectAPIDeleteProject(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// test failing deletes
	data := getProjectTestData(t)
	for _, tt := range []struct {
		name    string
		baseURL string
		token   string
		project api.Project
		status  int
	}{
		// user project, right user
		{
			"user project, delete by user, read token",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userReadToken,
			data.userProject,
			http.StatusForbidden,
		},
		{
			"user project, delete by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userWriteToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, delete by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			data.userProject,
			http.StatusNotFound,
		},

		// user project, wrong user
		{
			"user project, delete by other",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.otherWriteToken,
			data.userProject,
			http.StatusForbidden,
		},
		{
			"user project, delete by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherWriteToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, delete by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherWriteToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, delete by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherWriteToken,
			data.userProject,
			http.StatusNotFound,
		},

		// org project, right user
		{
			"org project, delete by user, read token",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userReadToken,
			data.orgProject,
			http.StatusForbidden,
		},
		{
			"org project, delete by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userWriteToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, delete by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			data.orgProject,
			http.StatusNotFound,
		},

		// org project, wrong user
		{
			"org project, delete by other",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.otherWriteToken,
			data.orgProject,
			http.StatusForbidden,
		},
		{
			"org project, delete by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherWriteToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, delete by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherWriteToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, delete by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherWriteToken,
			data.orgProject,
			http.StatusNotFound,
		},

		// repo project, right user
		{
			"repo project, delete by user, read token",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusForbidden,
		},
		{
			"repo project, delete by user, via wrong repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo2.Name),
			data.userWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, delete by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, delete by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, delete by user, via org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.userOrg.Name, data.userOrgRepo.Name),
			data.userWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},

		// repo project, wrong user
		{
			"repo project, delete by other",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.otherWriteToken,
			data.repoProject,
			http.StatusForbidden,
		},
		{
			"repo project, delete by other, via other's repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.other.Name, data.otherRepo.Name),
			data.otherWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, delete by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, delete by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, delete by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// delete project
			endpoint := fmt.Sprintf("%s/projects/%d", tt.baseURL, tt.project.ID)
			requestWithAuth(t, tt.token, "DELETE", endpoint, tt.status)
			unittest.AssertExistsIf(t, true, &project_model.Project{
				ID: tt.project.ID,
			})
		})
	}

	// test successful deletes
	for _, tt := range []struct {
		name    string
		baseURL string
		token   string
		project api.Project
	}{
		{
			"user project",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userWriteToken,
			data.userProject,
		},
		{
			"org project",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userWriteToken,
			data.orgProject,
		},
		{
			"repo project",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			data.repoProject,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// delete project
			endpoint := fmt.Sprintf("%s/projects/%d", tt.baseURL, tt.project.ID)
			requestWithAuth(t, tt.token, "DELETE", endpoint, http.StatusNoContent)
			unittest.AssertExistsIf(t, false, &project_model.Project{
				ID: tt.project.ID,
			})
		})
	}
}

func TestProjectAPIListProjectIssues(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// test lists
	data := getProjectTestData(t)
	for _, tt := range []struct {
		name    string
		baseURL string
		token   string
		project api.Project
		status  int
	}{
		// user project, user
		{
			"user project, list by user, read token",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userReadToken,
			data.userProject,
			http.StatusOK,
		},
		{
			"user project, list by user, write token",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userWriteToken,
			data.userProject,
			http.StatusOK,
		},
		{
			"user project, list by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userReadToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, list by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.userProject,
			http.StatusNotFound,
		},

		// user project, other
		{
			"user project, list by other",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.otherReadToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, list by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherReadToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, list by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherReadToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, list by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherReadToken,
			data.userProject,
			http.StatusNotFound,
		},

		// org project, user
		{
			"org project, list by user, read token",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userReadToken,
			data.orgProject,
			http.StatusOK,
		},
		{
			"org project, list by user, write token",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userWriteToken,
			data.orgProject,
			http.StatusOK,
		},
		{
			"org project, list by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userReadToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, list by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.orgProject,
			http.StatusNotFound,
		},

		// org project, other
		{
			"org project, list by other",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.otherReadToken,
			data.orgProject,
			http.StatusOK,
		},
		{
			"org project, list by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherReadToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, list by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherReadToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, list by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherReadToken,
			data.orgProject,
			http.StatusNotFound,
		},

		// repo project, user
		{
			"repo project, list by user, read token",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusOK,
		},
		{
			"repo project, list by user, write token",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			data.repoProject,
			http.StatusOK,
		},
		{
			"repo project, list by user, via wrong repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo2.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, list by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, list by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, list by user, via org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.userOrg.Name, data.userOrgRepo.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusNotFound,
		},

		// repo project, other
		{
			"repo project, list by other",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.otherReadToken,
			data.repoProject,
			http.StatusOK,
		},
		{
			"repo project, list by other, via other's repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.other.Name, data.otherRepo.Name),
			data.otherReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, list by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, list by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, list by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// list project issues
			endpoint := fmt.Sprintf("%s/projects/%d/issues", tt.baseURL, tt.project.ID)
			requestWithAuth(t, tt.token, "GET", endpoint, tt.status)
		})
	}
}

func TestProjectAPICreateProjectIssue(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// issues for user
	data := getProjectTestData(t)
	// TODO: add issues to test data?
	repoIssue := forgery.CreateIssue(t, data.user, data.userRepo, "repo issue", "repo issue")
	orgRepoIssue := forgery.CreateIssue(t, data.userOrg.AsUser(), data.userOrgRepo, "org repo issue", "org repo issue")

	// test creates
	for _, tt := range []struct {
		name    string
		baseURL string
		token   string
		project api.Project
		issue   *issues_model.Issue
		status  int
	}{
		// user project, user
		{
			"user project, create by user, read token",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userReadToken,
			data.userProject,
			repoIssue,
			http.StatusForbidden,
		},
		{
			"user project, create by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userWriteToken,
			data.userProject,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"user project, create by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			data.userProject,
			repoIssue,
			http.StatusNotFound,
		},

		// user project, other
		{
			"user project, create by other",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.otherWriteToken,
			data.userProject,
			repoIssue,
			http.StatusForbidden,
		},
		{
			"user project, create by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherWriteToken,
			data.userProject,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"user project, create by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherWriteToken,
			data.userProject,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"user project, create by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherWriteToken,
			data.userProject,
			repoIssue,
			http.StatusNotFound,
		},

		// org project, user
		{
			"org project, create by user, read token",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userReadToken,
			data.orgProject,
			orgRepoIssue,
			http.StatusForbidden,
		},
		{
			"org project, create by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userWriteToken,
			data.orgProject,
			orgRepoIssue,
			http.StatusNotFound,
		},
		{
			"org project, create by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			data.orgProject,
			orgRepoIssue,
			http.StatusNotFound,
		},

		// org project, other
		{
			"org project, create by other",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.otherWriteToken,
			data.orgProject,
			orgRepoIssue,
			http.StatusForbidden,
		},
		{
			"org project, create by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherWriteToken,
			data.orgProject,
			orgRepoIssue,
			http.StatusNotFound,
		},
		{
			"org project, create by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherWriteToken,
			data.orgProject,
			orgRepoIssue,
			http.StatusNotFound,
		},
		{
			"org project, create by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherWriteToken,
			data.orgProject,
			orgRepoIssue,
			http.StatusNotFound,
		},

		// repo project, user
		{
			"repo project, create by user, read token",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.repoProject,
			repoIssue,
			http.StatusForbidden,
		},
		{
			"repo project, create by user, via wrong repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo2.Name),
			data.userWriteToken,
			data.repoProject,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, create by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userWriteToken,
			data.repoProject,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, create by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userWriteToken,
			data.repoProject,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, create by user, via org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.userOrg.Name, data.userOrgRepo.Name),
			data.userWriteToken,
			data.repoProject,
			repoIssue,
			http.StatusNotFound,
		},

		// repo project, other
		{
			"repo project, create by other",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.otherWriteToken,
			data.repoProject,
			repoIssue,
			http.StatusForbidden,
		},
		{
			"repo project, create by other, via other's repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.other.Name, data.otherRepo.Name),
			data.otherWriteToken,
			data.repoProject,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, create by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherWriteToken,
			data.repoProject,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, create by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherWriteToken,
			data.repoProject,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, create by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherWriteToken,
			data.repoProject,
			repoIssue,
			http.StatusNotFound,
		},

		// successful creates
		{
			"user project, create by user, write token",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userWriteToken,
			data.userProject,
			repoIssue,
			http.StatusCreated,
		},
		{
			"org project, create by user, write token",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userWriteToken,
			data.orgProject,
			orgRepoIssue,
			http.StatusCreated,
		},
		{
			"repo project, create by user, write token",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			data.repoProject,
			repoIssue,
			http.StatusCreated,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// create project issue
			endpoint := fmt.Sprintf("%s/projects/%d/issues", tt.baseURL, tt.project.ID)
			jsonRequestWithAuth(t, tt.token, "POST", endpoint, tt.status,
				&api.CreateProjectIssueOptions{
					IssueID: tt.issue.ID,
				},
			)
		})
	}
}

func TestProjectAPIListProjectColumns(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// test lists
	data := getProjectTestData(t)
	for _, tt := range []struct {
		name    string
		baseURL string
		token   string
		project api.Project
		status  int
	}{
		// user project, user
		{
			"user project, list by user",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userReadToken,
			data.userProject,
			http.StatusOK,
		},
		{
			"user project, list by user, write token",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userWriteToken,
			data.userProject,
			http.StatusOK,
		},
		{
			"user project, list by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userReadToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, list by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.userProject,
			http.StatusNotFound,
		},

		// user project, other
		{
			"user project, list by other",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.otherReadToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, list by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherReadToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, list by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherReadToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, list by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherReadToken,
			data.userProject,
			http.StatusNotFound,
		},

		// org project, user
		{
			"org project, list by user",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userReadToken,
			data.orgProject,
			http.StatusOK,
		},
		{
			"org project, list by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userReadToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, list by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.orgProject,
			http.StatusNotFound,
		},

		// org project, other
		{
			"org project, list by other",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.otherReadToken,
			data.orgProject,
			http.StatusOK,
		},
		{
			"org project, list by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherReadToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, list by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherReadToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, list by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherReadToken,
			data.orgProject,
			http.StatusNotFound,
		},

		// repo project, user
		{
			"repo project, list by user",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusOK,
		},
		{
			"repo project, list by user, via wrong repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo2.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, list by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, list by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, list by user, via org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.userOrg.Name, data.userOrgRepo.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusNotFound,
		},

		// repo project, other
		{
			"repo project, list by other",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.otherReadToken,
			data.repoProject,
			http.StatusOK,
		},
		{
			"repo project, list by other, via other's repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.other.Name, data.otherRepo.Name),
			data.otherReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, list by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, list by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, list by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherReadToken,
			data.repoProject,
			http.StatusNotFound,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// list project columns
			endpoint := fmt.Sprintf("%s/projects/%d/columns", tt.baseURL, tt.project.ID)
			requestWithAuth(t, tt.token, "GET", endpoint, tt.status)
		})
	}
}

func TestProjectAPICreateProjectColumn(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// test creates
	data := getProjectTestData(t)
	for _, tt := range []struct {
		name    string
		baseURL string
		token   string
		project api.Project
		status  int
	}{
		// user project, user
		{
			"user project, create by user, read token",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userReadToken,
			data.userProject,
			http.StatusForbidden,
		},
		{
			"user project, create by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userWriteToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, create by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			data.userProject,
			http.StatusNotFound,
		},

		// user project, other
		{
			"user project, create by other",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.otherWriteToken,
			data.userProject,
			http.StatusForbidden,
		},
		{
			"user project, create by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherWriteToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, create by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherWriteToken,
			data.userProject,
			http.StatusNotFound,
		},
		{
			"user project, create by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherWriteToken,
			data.userProject,
			http.StatusNotFound,
		},

		// org project, user
		{
			"org project, create by user, read token",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userReadToken,
			data.orgProject,
			http.StatusForbidden,
		},
		{
			"org project, create by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userWriteToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, create by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			data.orgProject,
			http.StatusNotFound,
		},

		// org project, other
		{
			"org project, create by other",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.otherWriteToken,
			data.orgProject,
			http.StatusForbidden,
		},
		{
			"org project, create by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherWriteToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, create by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherWriteToken,
			data.orgProject,
			http.StatusNotFound,
		},
		{
			"org project, create by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherWriteToken,
			data.orgProject,
			http.StatusNotFound,
		},

		// repo project, user
		{
			"repo project, create by user, read token",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.repoProject,
			http.StatusForbidden,
		},
		{
			"repo project, create by user, via wrong repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo2.Name),
			data.userWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, create by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, create by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, create by user, via org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.userOrg.Name, data.userOrgRepo.Name),
			data.userWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},

		// repo project, other
		{
			"repo project, create by other",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.otherWriteToken,
			data.repoProject,
			http.StatusForbidden,
		},
		{
			"repo project, create by other, via other's repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.other.Name, data.otherRepo.Name),
			data.otherWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, create by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, create by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},
		{
			"repo project, create by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherWriteToken,
			data.repoProject,
			http.StatusNotFound,
		},

		// successful creates
		{
			"user project, create by user, write token",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userWriteToken,
			data.userProject,
			http.StatusCreated,
		},
		{
			"org project, create by user, write token",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userWriteToken,
			data.orgProject,
			http.StatusCreated,
		},
		{
			"repo project, create by user, write token",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			data.repoProject,
			http.StatusCreated,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// create project column
			endpoint := fmt.Sprintf("%s/projects/%d/columns", tt.baseURL, tt.project.ID)
			jsonRequestWithAuth(t, tt.token, "POST", endpoint, tt.status,
				&api.CreateOrUpdateProjectColumnOptions{},
			)
		})
	}
}

func TestProjectAPIGetProjectColumn(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// test gets
	data := getProjectTestData(t)
	for _, tt := range []struct {
		name    string
		baseURL string
		token   string
		project api.Project
		column  api.ProjectColumn
		status  int
	}{
		// user project, user
		{
			"user project, get by user",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userReadToken,
			data.userProject,
			data.userColumn,
			http.StatusOK,
		},
		{
			"user project, get by user, write token",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userWriteToken,
			data.userProject,
			data.userColumn,
			http.StatusOK,
		},
		{
			"user project, get by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userReadToken,
			data.userProject,
			data.userColumn,
			http.StatusNotFound,
		},
		{
			"user project, get by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.userProject,
			data.userColumn,
			http.StatusNotFound,
		},

		// user project, other
		{
			"user project, get by other",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.otherReadToken,
			data.userProject,
			data.userColumn,
			http.StatusNotFound,
		},
		{
			"user project, get by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherReadToken,
			data.userProject,
			data.userColumn,
			http.StatusNotFound,
		},
		{
			"user project, get by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherReadToken,
			data.userProject,
			data.userColumn,
			http.StatusNotFound,
		},
		{
			"user project, get by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherReadToken,
			data.userProject,
			data.userColumn,
			http.StatusNotFound,
		},

		// org project, user
		{
			"org project, get by user",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userReadToken,
			data.orgProject,
			data.orgColumn,
			http.StatusOK,
		},
		{
			"org project, get by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userReadToken,
			data.orgProject,
			data.orgColumn,
			http.StatusNotFound,
		},
		{
			"org project, get by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.orgProject,
			data.orgColumn,
			http.StatusNotFound,
		},

		// org project, other
		{
			"org project, get by other",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.otherReadToken,
			data.orgProject,
			data.orgColumn,
			http.StatusOK,
		},
		{
			"org project, get by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherReadToken,
			data.orgProject,
			data.orgColumn,
			http.StatusNotFound,
		},
		{
			"org project, get by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherReadToken,
			data.orgProject,
			data.orgColumn,
			http.StatusNotFound,
		},
		{
			"org project, get by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherReadToken,
			data.orgProject,
			data.orgColumn,
			http.StatusNotFound,
		},

		// repo project, user
		{
			"repo project, get by user",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.repoProject,
			data.repoColumn,
			http.StatusOK,
		},
		{
			"repo project, get by user, via wrong repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo2.Name),
			data.userReadToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, get by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userReadToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, get by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userReadToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, get by user, via org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.userOrg.Name, data.userOrgRepo.Name),
			data.userReadToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNotFound,
		},

		// repo project, other
		{
			"repo project, get by other",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.otherReadToken,
			data.repoProject,
			data.repoColumn,
			http.StatusOK,
		},
		{
			"repo project, get by other, via other's repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.other.Name, data.otherRepo.Name),
			data.otherReadToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, get by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherReadToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, get by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherReadToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, get by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherReadToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNotFound,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// get project column
			endpoint := fmt.Sprintf("%s/projects/%d/columns/%d",
				tt.baseURL, tt.project.ID, tt.column.ID)
			requestWithAuth(t, tt.token, "GET", endpoint, tt.status)
		})
	}
}

func TestProjectAPIUpdateProjectColumn(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// test updates
	data := getProjectTestData(t)
	for _, tt := range []struct {
		name    string
		baseURL string
		token   string
		project api.Project
		column  api.ProjectColumn
		status  int
	}{
		// user project, user
		{
			"user project, update by user, read token",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userReadToken,
			data.userProject,
			data.userColumn,
			http.StatusForbidden,
		},
		{
			"user project, update by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userWriteToken,
			data.userProject,
			data.userColumn,
			http.StatusNotFound,
		},
		{
			"user project, update by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			data.userProject,
			data.userColumn,
			http.StatusNotFound,
		},

		// user project, other
		{
			"user project, update by other",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.otherWriteToken,
			data.userProject,
			data.userColumn,
			http.StatusForbidden,
		},
		{
			"user project, update by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherWriteToken,
			data.userProject,
			data.userColumn,
			http.StatusNotFound,
		},
		{
			"user project, update by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherWriteToken,
			data.userProject,
			data.userColumn,
			http.StatusNotFound,
		},
		{
			"user project, update by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherWriteToken,
			data.userProject,
			data.userColumn,
			http.StatusNotFound,
		},

		// org project, user
		{
			"org project, update by user, read token",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userReadToken,
			data.orgProject,
			data.orgColumn,
			http.StatusForbidden,
		},
		{
			"org project, update by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userWriteToken,
			data.orgProject,
			data.orgColumn,
			http.StatusNotFound,
		},
		{
			"org project, update by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			data.orgProject,
			data.orgColumn,
			http.StatusNotFound,
		},

		// org project, other
		{
			"org project, update by other",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.otherWriteToken,
			data.orgProject,
			data.orgColumn,
			http.StatusForbidden,
		},
		{
			"org project, update by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherWriteToken,
			data.orgProject,
			data.orgColumn,
			http.StatusNotFound,
		},
		{
			"org project, update by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherWriteToken,
			data.orgProject,
			data.orgColumn,
			http.StatusNotFound,
		},
		{
			"org project, update by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherWriteToken,
			data.orgProject,
			data.orgColumn,
			http.StatusNotFound,
		},

		// repo project, user
		{
			"repo project, update by user, read token",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userReadToken,
			data.repoProject,
			data.repoColumn,
			http.StatusForbidden,
		},
		{
			"repo project, update by user, via wrong repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo2.Name),
			data.userWriteToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, update by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userWriteToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, update by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userWriteToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, update by user, via org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.userOrg.Name, data.userOrgRepo.Name),
			data.userWriteToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNotFound,
		},

		// repo project, other
		{
			"repo project, update by other",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.otherWriteToken,
			data.repoProject,
			data.repoColumn,
			http.StatusForbidden,
		},
		{
			"repo project, update by other, via other's repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.other.Name, data.otherRepo.Name),
			data.otherWriteToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, update by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", data.other.Name),
			data.otherWriteToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, update by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", data.otherOrg.Name),
			data.otherWriteToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, update by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.otherOrg.Name, data.otherOrgRepo.Name),
			data.otherWriteToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNotFound,
		},

		// successful updates
		{
			"user project, update by user, write token",
			fmt.Sprintf("/api/v1/users/%s", data.user.Name),
			data.userWriteToken,
			data.userProject,
			data.userColumn,
			http.StatusNoContent,
		},
		{
			"org project, update by user, write token",
			fmt.Sprintf("/api/v1/orgs/%s", data.userOrg.Name),
			data.userWriteToken,
			data.orgProject,
			data.orgColumn,
			http.StatusNoContent,
		},
		{
			"repo project, update by user, write token",
			fmt.Sprintf("/api/v1/repos/%s/%s", data.user.Name, data.userRepo.Name),
			data.userWriteToken,
			data.repoProject,
			data.repoColumn,
			http.StatusNoContent,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// update project column
			endpoint := fmt.Sprintf("%s/projects/%d/columns/%d",
				tt.baseURL, tt.project.ID, tt.column.ID)
			jsonRequestWithAuth(t, tt.token, "PATCH", endpoint, tt.status,
				&api.CreateOrUpdateProjectColumnOptions{
					Title: "Updated Title",
				},
			)
		})
	}
}

func TestProjectAPIDeleteProjectColumn(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// user
	user := forgery.CreateUser(t, nil)
	userSession := loginUser(t, user.Name)
	userWriteToken := getTokenForLoggedInUser(t, userSession,
		auth_model.AccessTokenScopeWriteProject,
	)
	userReadToken := getTokenForLoggedInUser(t, userSession,
		auth_model.AccessTokenScopeReadProject,
	)
	userRepo := forgery.CreateRepository(t, user, nil)
	userRepo2 := forgery.CreateRepository(t, user, nil)
	userOrg := forgery.CreateOrganisation(t, user, nil)
	userOrgRepo := forgery.CreateRepository(t, userOrg.AsUser(), nil)

	// other user
	other := forgery.CreateUser(t, nil)
	otherSession := loginUser(t, other.Name)
	otherWriteToken := getTokenForLoggedInUser(t, otherSession,
		auth_model.AccessTokenScopeWriteProject,
	)
	otherRepo := forgery.CreateRepository(t, other, nil)
	otherOrg := forgery.CreateOrganisation(t, other, nil)
	otherOrgRepo := forgery.CreateRepository(t, otherOrg.AsUser(), nil)

	// projects for user
	userProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
	}, "User Project")
	orgProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		ownerType: project_module.APIOwnerTypeOrganization,
	}, "Org Project")
	repoProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		ownerType: project_module.APIOwnerTypeRepository,
	}, "Repo Project")

	// columns for user projects
	_ = createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
		projectID: userProject.ID,
	}, "User Project Default Column")
	userColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
		projectID: userProject.ID,
	}, "User Project Column")
	_ = createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		ownerType: project_module.APIOwnerTypeOrganization,
		projectID: orgProject.ID,
	}, "Org Project Default Column")
	orgColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		ownerType: project_module.APIOwnerTypeOrganization,
		projectID: orgProject.ID,
	}, "Org Project Column")
	_ = createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		ownerType: project_module.APIOwnerTypeRepository,
		projectID: repoProject.ID,
	}, "Repo Project Default Column")
	repoColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		ownerType: project_module.APIOwnerTypeRepository,
		projectID: repoProject.ID,
	}, "Repo Project Column")

	// test deletes
	for _, tt := range []struct {
		name    string
		baseURL string
		token   string
		project api.Project
		column  api.ProjectColumn
		status  int
	}{
		// user project, user
		{
			"user project, delete by user, read token",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userReadToken,
			userProject,
			userColumn,
			http.StatusForbidden,
		},
		{
			"user project, delete by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userWriteToken,
			userProject,
			userColumn,
			http.StatusNotFound,
		},
		{
			"user project, delete by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userWriteToken,
			userProject,
			userColumn,
			http.StatusNotFound,
		},

		// user project, other
		{
			"user project, delete by other",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			otherWriteToken,
			userProject,
			userColumn,
			http.StatusForbidden,
		},
		{
			"user project, delete by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherWriteToken,
			userProject,
			userColumn,
			http.StatusNotFound,
		},
		{
			"user project, delete by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherWriteToken,
			userProject,
			userColumn,
			http.StatusNotFound,
		},
		{
			"user project, delete by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherWriteToken,
			userProject,
			userColumn,
			http.StatusNotFound,
		},

		// org project, user
		{
			"org project, delete by user, read token",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userReadToken,
			orgProject,
			orgColumn,
			http.StatusForbidden,
		},
		{
			"org project, delete by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userWriteToken,
			orgProject,
			orgColumn,
			http.StatusNotFound,
		},
		{
			"org project, delete by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userWriteToken,
			orgProject,
			orgColumn,
			http.StatusNotFound,
		},

		// org project, other
		{
			"org project, delete by other",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			otherWriteToken,
			orgProject,
			orgColumn,
			http.StatusForbidden,
		},
		{
			"org project, delete by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherWriteToken,
			orgProject,
			orgColumn,
			http.StatusNotFound,
		},
		{
			"org project, delete by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherWriteToken,
			orgProject,
			orgColumn,
			http.StatusNotFound,
		},
		{
			"org project, delete by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherWriteToken,
			orgProject,
			orgColumn,
			http.StatusNotFound,
		},

		// repo project, user
		{
			"repo project, delete by user, read token",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userReadToken,
			repoProject,
			repoColumn,
			http.StatusForbidden,
		},
		{
			"repo project, delete by user, via wrong repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo2.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, delete by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, delete by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, delete by user, via org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", userOrg.Name, userOrgRepo.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			http.StatusNotFound,
		},

		// repo project, other
		{
			"repo project, delete by other",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			http.StatusForbidden,
		},
		{
			"repo project, delete by other, via other's repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", other.Name, otherRepo.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, delete by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, delete by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, delete by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			http.StatusNotFound,
		},

		// successful deletes
		{
			"user project, delete by user, write token",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userWriteToken,
			userProject,
			userColumn,
			http.StatusNoContent,
		},
		{
			"org project, delete by user, write token",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userWriteToken,
			orgProject,
			orgColumn,
			http.StatusNoContent,
		},
		{
			"repo project, delete by user, write token",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			http.StatusNoContent,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// delete project column
			endpoint := fmt.Sprintf("%s/projects/%d/columns/%d",
				tt.baseURL, tt.project.ID, tt.column.ID)
			requestWithAuth(t, tt.token, "DELETE", endpoint, tt.status)
		})
	}
}

func TestProjectAPIListProjectColumnIssues(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// user
	user := forgery.CreateUser(t, nil)
	userSession := loginUser(t, user.Name)
	userWriteToken := getTokenForLoggedInUser(t, userSession,
		auth_model.AccessTokenScopeWriteProject,
	)
	userReadToken := getTokenForLoggedInUser(t, userSession,
		auth_model.AccessTokenScopeReadProject,
	)
	userRepo := forgery.CreateRepository(t, user, nil)
	userRepo2 := forgery.CreateRepository(t, user, nil)
	userOrg := forgery.CreateOrganisation(t, user, nil)
	userOrgRepo := forgery.CreateRepository(t, userOrg.AsUser(), nil)

	// other user
	other := forgery.CreateUser(t, nil)
	otherSession := loginUser(t, other.Name)
	otherReadToken := getTokenForLoggedInUser(t, otherSession,
		auth_model.AccessTokenScopeWriteProject,
	)
	otherRepo := forgery.CreateRepository(t, other, nil)
	otherOrg := forgery.CreateOrganisation(t, other, nil)
	otherOrgRepo := forgery.CreateRepository(t, otherOrg.AsUser(), nil)

	// projects for user
	userProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
	}, "User Project")
	orgProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		ownerType: project_module.APIOwnerTypeOrganization,
	}, "Org Project")
	repoProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		ownerType: project_module.APIOwnerTypeRepository,
	}, "Repo Project")

	// columns for user projects
	userColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
		projectID: userProject.ID,
	}, "User Project Column")
	orgColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		ownerType: project_module.APIOwnerTypeOrganization,
		projectID: orgProject.ID,
	}, "Org Project Column")
	repoColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		ownerType: project_module.APIOwnerTypeRepository,
		projectID: repoProject.ID,
	}, "Repo Project Column")

	// test lists
	for _, tt := range []struct {
		name    string
		baseURL string
		token   string
		project api.Project
		column  api.ProjectColumn
		status  int
	}{
		// user project, user
		{
			"user project, list by user",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userReadToken,
			userProject,
			userColumn,
			http.StatusOK,
		},
		{
			"user project, list by user, write token",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userWriteToken,
			userProject,
			userColumn,
			http.StatusOK,
		},
		{
			"user project, list by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userReadToken,
			userProject,
			userColumn,
			http.StatusNotFound,
		},
		{
			"user project, list by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userReadToken,
			userProject,
			userColumn,
			http.StatusNotFound,
		},

		// user project, other
		{
			"user project, list by other",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			otherReadToken,
			userProject,
			userColumn,
			http.StatusNotFound,
		},
		{
			"user project, list by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherReadToken,
			userProject,
			userColumn,
			http.StatusNotFound,
		},
		{
			"user project, list by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherReadToken,
			userProject,
			userColumn,
			http.StatusNotFound,
		},
		{
			"user project, list by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherReadToken,
			userProject,
			userColumn,
			http.StatusNotFound,
		},

		// org project, user
		{
			"org project, list by user",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userReadToken,
			orgProject,
			orgColumn,
			http.StatusOK,
		},
		{
			"org project, list by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userReadToken,
			orgProject,
			orgColumn,
			http.StatusNotFound,
		},
		{
			"org project, list by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userReadToken,
			orgProject,
			orgColumn,
			http.StatusNotFound,
		},

		// org project, other
		{
			"org project, list by other",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			otherReadToken,
			orgProject,
			orgColumn,
			http.StatusOK,
		},
		{
			"org project, list by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherReadToken,
			orgProject,
			orgColumn,
			http.StatusNotFound,
		},
		{
			"org project, list by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherReadToken,
			orgProject,
			orgColumn,
			http.StatusNotFound,
		},
		{
			"org project, list by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherReadToken,
			orgProject,
			orgColumn,
			http.StatusNotFound,
		},

		// repo project, user
		{
			"repo project, list by user",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userReadToken,
			repoProject,
			repoColumn,
			http.StatusOK,
		},
		{
			"repo project, list by user, via wrong repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo2.Name),
			userReadToken,
			repoProject,
			repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, list by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userReadToken,
			repoProject,
			repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, list by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userReadToken,
			repoProject,
			repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, list by user, via org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", userOrg.Name, userOrgRepo.Name),
			userReadToken,
			repoProject,
			repoColumn,
			http.StatusNotFound,
		},

		// repo project, other
		{
			"repo project, list by other",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			otherReadToken,
			repoProject,
			repoColumn,
			http.StatusOK,
		},
		{
			"repo project, list by other, via other's repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", other.Name, otherRepo.Name),
			otherReadToken,
			repoProject,
			repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, list by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherReadToken,
			repoProject,
			repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, list by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherReadToken,
			repoProject,
			repoColumn,
			http.StatusNotFound,
		},
		{
			"repo project, list by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherReadToken,
			repoProject,
			repoColumn,
			http.StatusNotFound,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// list project column issues
			endpoint := fmt.Sprintf("%s/projects/%d/columns/%d/issues",
				tt.baseURL, tt.project.ID, tt.column.ID)
			requestWithAuth(t, tt.token, "GET", endpoint, tt.status)
		})
	}
}

func TestProjectAPICreateProjectColumnIssue(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// user
	user := forgery.CreateUser(t, nil)
	userSession := loginUser(t, user.Name)
	userWriteToken := getTokenForLoggedInUser(t, userSession,
		auth_model.AccessTokenScopeWriteProject,
	)
	userReadToken := getTokenForLoggedInUser(t, userSession,
		auth_model.AccessTokenScopeReadProject,
	)
	userRepo := forgery.CreateRepository(t, user, nil)
	userRepo2 := forgery.CreateRepository(t, user, nil)
	userOrg := forgery.CreateOrganisation(t, user, nil)
	userOrgRepo := forgery.CreateRepository(t, userOrg.AsUser(), nil)

	// other user
	other := forgery.CreateUser(t, nil)
	otherSession := loginUser(t, other.Name)
	otherWriteToken := getTokenForLoggedInUser(t, otherSession,
		auth_model.AccessTokenScopeWriteProject,
	)
	otherRepo := forgery.CreateRepository(t, other, nil)
	otherOrg := forgery.CreateOrganisation(t, other, nil)
	otherOrgRepo := forgery.CreateRepository(t, otherOrg.AsUser(), nil)

	// projects for user
	userProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
	}, "User Project")
	orgProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		ownerType: project_module.APIOwnerTypeOrganization,
	}, "Org Project")
	repoProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		ownerType: project_module.APIOwnerTypeRepository,
	}, "Repo Project")

	// columns for user projects
	userColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
		projectID: userProject.ID,
	}, "User Project Column")
	orgColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		ownerType: project_module.APIOwnerTypeOrganization,
		projectID: orgProject.ID,
	}, "Org Project Column")
	repoColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		ownerType: project_module.APIOwnerTypeRepository,
		projectID: repoProject.ID,
	}, "Repo Project Column")

	// issues for user
	repoIssue := forgery.CreateIssue(t, user, userRepo, "repo issue", "repo issue")
	orgRepoIssue := forgery.CreateIssue(t, userOrg.AsUser(), userOrgRepo, "org repo issue", "org repo issue")

	// test creates
	for _, tt := range []struct {
		name    string
		baseURL string
		token   string
		project api.Project
		column  api.ProjectColumn
		issue   *issues_model.Issue
		status  int
	}{
		// user project, user
		{
			"user project, create by user, read token",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userReadToken,
			userProject,
			userColumn,
			repoIssue,
			http.StatusForbidden,
		},
		{
			"user project, create by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userWriteToken,
			userProject,
			userColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"user project, create by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userWriteToken,
			userProject,
			userColumn,
			repoIssue,
			http.StatusNotFound,
		},

		// user project, other
		{
			"user project, create by other",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			otherWriteToken,
			userProject,
			userColumn,
			repoIssue,
			http.StatusForbidden,
		},
		{
			"user project, create by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherWriteToken,
			userProject,
			userColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"user project, create by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherWriteToken,
			userProject,
			userColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"user project, create by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherWriteToken,
			userProject,
			userColumn,
			repoIssue,
			http.StatusNotFound,
		},

		// org project, user
		{
			"org project, create by user, read token",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userReadToken,
			orgProject,
			orgColumn,
			orgRepoIssue,
			http.StatusForbidden,
		},
		{
			"org project, create by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userWriteToken,
			orgProject,
			orgColumn,
			orgRepoIssue,
			http.StatusNotFound,
		},
		{
			"org project, create by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userWriteToken,
			orgProject,
			orgColumn,
			orgRepoIssue,
			http.StatusNotFound,
		},

		// org project, other
		{
			"org project, create by other",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			otherWriteToken,
			orgProject,
			orgColumn,
			orgRepoIssue,
			http.StatusForbidden,
		},
		{
			"org project, create by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherWriteToken,
			orgProject,
			orgColumn,
			orgRepoIssue,
			http.StatusNotFound,
		},
		{
			"org project, create by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherWriteToken,
			orgProject,
			orgColumn,
			orgRepoIssue,
			http.StatusNotFound,
		},
		{
			"org project, create by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherWriteToken,
			orgProject,
			orgColumn,
			orgRepoIssue,
			http.StatusNotFound,
		},

		// repo project, user
		{
			"repo project, create by user, read token",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userReadToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusForbidden,
		},
		{
			"repo project, create by user, via wrong repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo2.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, create by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, create by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, create by user, via org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", userOrg.Name, userOrgRepo.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},

		// repo project, other
		{
			"repo project, create by other",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusForbidden,
		},
		{
			"repo project, create by other, via other's repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", other.Name, otherRepo.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, create by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, create by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, create by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},

		// successful creates
		{
			"user project, create by user, write token",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userWriteToken,
			userProject,
			userColumn,
			repoIssue,
			http.StatusCreated,
		},
		{
			"org project, create by user, write token",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userWriteToken,
			orgProject,
			orgColumn,
			orgRepoIssue,
			http.StatusCreated,
		},
		{
			"repo project, create by user, write token",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusCreated,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// create project column issue
			endpoint := fmt.Sprintf("%s/projects/%d/columns/%d/issues",
				tt.baseURL, tt.project.ID, tt.column.ID)
			jsonRequestWithAuth(t, tt.token, "POST", endpoint, tt.status,
				&api.CreateProjectIssueOptions{
					IssueID: tt.issue.ID,
				},
			)
		})
	}
}

func TestProjectAPIGetProjectColumnIssue(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// user
	user := forgery.CreateUser(t, nil)
	userSession := loginUser(t, user.Name)
	userWriteToken := getTokenForLoggedInUser(t, userSession,
		auth_model.AccessTokenScopeWriteProject,
	)
	userReadToken := getTokenForLoggedInUser(t, userSession,
		auth_model.AccessTokenScopeReadProject,
	)
	userRepo := forgery.CreateRepository(t, user, nil)
	userRepo2 := forgery.CreateRepository(t, user, nil)
	userOrg := forgery.CreateOrganisation(t, user, nil)
	userOrgRepo := forgery.CreateRepository(t, userOrg.AsUser(), nil)

	// other user
	other := forgery.CreateUser(t, nil)
	otherSession := loginUser(t, other.Name)
	otherReadToken := getTokenForLoggedInUser(t, otherSession,
		auth_model.AccessTokenScopeWriteProject,
	)
	otherRepo := forgery.CreateRepository(t, other, nil)
	otherOrg := forgery.CreateOrganisation(t, other, nil)
	otherOrgRepo := forgery.CreateRepository(t, otherOrg.AsUser(), nil)

	// projects for user
	userProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
	}, "User Project")
	orgProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		ownerType: project_module.APIOwnerTypeOrganization,
	}, "Org Project")
	repoProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		ownerType: project_module.APIOwnerTypeRepository,
	}, "Repo Project")

	// columns for user projects
	userColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
		projectID: userProject.ID,
	}, "User Project Column")
	orgColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		ownerType: project_module.APIOwnerTypeOrganization,
		projectID: orgProject.ID,
	}, "Org Project Column")
	repoColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		ownerType: project_module.APIOwnerTypeRepository,
		projectID: repoProject.ID,
	}, "Repo Project Column")

	// project issues for user projects
	userIssue := createProjectIssue(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		projectID: userProject.ID,
		ownerType: project_module.APIOwnerTypeIndividual,
	}, userColumn.ID, "User Project Issue", false)
	orgIssue := createProjectIssue(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		repo:      userOrgRepo,
		projectID: orgProject.ID,
		ownerType: project_module.APIOwnerTypeOrganization,
	}, orgColumn.ID, "Org Project Issue", false)
	repoIssue := createProjectIssue(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		projectID: repoProject.ID,
		ownerType: project_module.APIOwnerTypeRepository,
	}, repoColumn.ID, "Repo Project Issue", false)

	// test gets
	for _, tt := range []struct {
		name      string
		baseURL   string
		token     string
		project   api.Project
		column    api.ProjectColumn
		projIssue api.ProjectIssue
		status    int
	}{
		// user project, user
		{
			"user project, get by user",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userReadToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusOK,
		},
		{
			"user project, get by user, write token",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userWriteToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusOK,
		},
		{
			"user project, get by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userReadToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNotFound,
		},
		{
			"user project, get by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userReadToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNotFound,
		},

		// user project, other
		{
			"user project, get by other",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			otherReadToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNotFound,
		},
		{
			"user project, get by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherReadToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNotFound,
		},
		{
			"user project, get by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherReadToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNotFound,
		},
		{
			"user project, get by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherReadToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNotFound,
		},

		// org project, user
		{
			"org project, get by user",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userReadToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusOK,
		},
		{
			"org project, get by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userReadToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNotFound,
		},
		{
			"org project, get by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userReadToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNotFound,
		},

		// org project, other
		{
			"org project, get by other",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			otherReadToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusOK,
		},
		{
			"org project, get by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherReadToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNotFound,
		},
		{
			"org project, get by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherReadToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNotFound,
		},
		{
			"org project, get by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherReadToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNotFound,
		},

		// repo project, user
		{
			"repo project, get by user",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userReadToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusOK,
		},
		{
			"repo project, get by user, via wrong repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo2.Name),
			userReadToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, get by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userReadToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, get by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userReadToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, get by user, via org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", userOrg.Name, userOrgRepo.Name),
			userReadToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},

		// repo project, other
		{
			"repo project, get by other",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			otherReadToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusOK,
		},
		{
			"repo project, get by other, via other's repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", other.Name, otherRepo.Name),
			otherReadToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, get by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherReadToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, get by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherReadToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, get by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherReadToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// get project column issue
			endpoint := fmt.Sprintf("%s/projects/%d/columns/%d/issues/%d",
				tt.baseURL, tt.project.ID, tt.column.ID, tt.projIssue.ID)
			requestWithAuth(t, tt.token, "GET", endpoint, tt.status)
		})
	}
}

func TestProjectAPIUpdateProjectColumnIssue(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// user
	user := forgery.CreateUser(t, nil)
	userSession := loginUser(t, user.Name)
	userWriteToken := getTokenForLoggedInUser(t, userSession,
		auth_model.AccessTokenScopeWriteProject,
	)
	userReadToken := getTokenForLoggedInUser(t, userSession,
		auth_model.AccessTokenScopeReadProject,
	)
	userRepo := forgery.CreateRepository(t, user, nil)
	userRepo2 := forgery.CreateRepository(t, user, nil)
	userOrg := forgery.CreateOrganisation(t, user, nil)
	userOrgRepo := forgery.CreateRepository(t, userOrg.AsUser(), nil)

	// other user
	other := forgery.CreateUser(t, nil)
	otherSession := loginUser(t, other.Name)
	otherWriteToken := getTokenForLoggedInUser(t, otherSession,
		auth_model.AccessTokenScopeWriteProject,
	)
	otherRepo := forgery.CreateRepository(t, other, nil)
	otherOrg := forgery.CreateOrganisation(t, other, nil)
	otherOrgRepo := forgery.CreateRepository(t, otherOrg.AsUser(), nil)

	// projects for user
	userProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
	}, "User Project")
	orgProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		ownerType: project_module.APIOwnerTypeOrganization,
	}, "Org Project")
	repoProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		ownerType: project_module.APIOwnerTypeRepository,
	}, "Repo Project")

	// columns for user projects
	userColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
		projectID: userProject.ID,
	}, "User Project Column")
	orgColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		ownerType: project_module.APIOwnerTypeOrganization,
		projectID: orgProject.ID,
	}, "Org Project Column")
	repoColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		ownerType: project_module.APIOwnerTypeRepository,
		projectID: repoProject.ID,
	}, "Repo Project Column")

	// project issues for user projects
	userIssue := createProjectIssue(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		projectID: userProject.ID,
		ownerType: project_module.APIOwnerTypeIndividual,
	}, userColumn.ID, "User Project Issue", false)
	orgIssue := createProjectIssue(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		repo:      userOrgRepo,
		projectID: orgProject.ID,
		ownerType: project_module.APIOwnerTypeOrganization,
	}, orgColumn.ID, "Org Project Issue", false)
	repoIssue := createProjectIssue(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		projectID: repoProject.ID,
		ownerType: project_module.APIOwnerTypeRepository,
	}, repoColumn.ID, "Repo Project Issue", false)

	// test updates
	for _, tt := range []struct {
		name      string
		baseURL   string
		token     string
		project   api.Project
		column    api.ProjectColumn
		projIssue api.ProjectIssue
		status    int
	}{
		// user project, user
		{
			"user project, update by user, read token",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userReadToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusForbidden,
		},
		{
			"user project, update by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userWriteToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNotFound,
		},
		{
			"user project, update by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userWriteToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNotFound,
		},

		// user project, other
		{
			"user project, update by other",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			otherWriteToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusForbidden,
		},
		{
			"user project, update by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherWriteToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNotFound,
		},
		{
			"user project, update by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherWriteToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNotFound,
		},
		{
			"user project, update by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherWriteToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNotFound,
		},

		// org project, user
		{
			"org project, update by user, read token",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userReadToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusForbidden,
		},
		{
			"org project, update by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userWriteToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNotFound,
		},
		{
			"org project, update by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userWriteToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNotFound,
		},

		// org project, other
		{
			"org project, update by other",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			otherWriteToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusForbidden,
		},
		{
			"org project, update by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherWriteToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNotFound,
		},
		{
			"org project, update by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherWriteToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNotFound,
		},
		{
			"org project, update by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherWriteToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNotFound,
		},

		// repo project, user
		{
			"repo project, update by user, read token",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userReadToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusForbidden,
		},
		{
			"repo project, update by user, via wrong repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo2.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, update by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, update by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, update by user, via org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", userOrg.Name, userOrgRepo.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},

		// repo project, other
		{
			"repo project, update by other",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusForbidden,
		},
		{
			"repo project, update by other, via other's repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", other.Name, otherRepo.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, update by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, update by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, update by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},

		// successful updates
		{
			"user project, update by user, write token",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userWriteToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNoContent,
		},
		{
			"org project, update by user, write token",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userWriteToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNoContent,
		},
		{
			"repo project, update by user, write token",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNoContent,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// update project column issue
			endpoint := fmt.Sprintf("%s/projects/%d/columns/%d/issues/%d",
				tt.baseURL, tt.project.ID, tt.column.ID, tt.projIssue.ID)
			jsonRequestWithAuth(t, tt.token, "PATCH", endpoint, tt.status,
				&api.UpdateProjectIssueOptions{
					ProjectColumnID: tt.column.ID,
					Sorting:         1,
				},
			)
		})
	}
}

func TestProjectAPIDeleteProjectColumnIssue(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// user
	user := forgery.CreateUser(t, nil)
	userSession := loginUser(t, user.Name)
	userWriteToken := getTokenForLoggedInUser(t, userSession,
		auth_model.AccessTokenScopeWriteProject,
	)
	userReadToken := getTokenForLoggedInUser(t, userSession,
		auth_model.AccessTokenScopeReadProject,
	)
	userRepo := forgery.CreateRepository(t, user, nil)
	userRepo2 := forgery.CreateRepository(t, user, nil)
	userOrg := forgery.CreateOrganisation(t, user, nil)
	userOrgRepo := forgery.CreateRepository(t, userOrg.AsUser(), nil)

	// other user
	other := forgery.CreateUser(t, nil)
	otherSession := loginUser(t, other.Name)
	otherWriteToken := getTokenForLoggedInUser(t, otherSession,
		auth_model.AccessTokenScopeWriteProject,
	)
	otherRepo := forgery.CreateRepository(t, other, nil)
	otherOrg := forgery.CreateOrganisation(t, other, nil)
	otherOrgRepo := forgery.CreateRepository(t, otherOrg.AsUser(), nil)

	// projects for user
	userProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
	}, "User Project")
	orgProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		ownerType: project_module.APIOwnerTypeOrganization,
	}, "Org Project")
	repoProject := createProject(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		ownerType: project_module.APIOwnerTypeRepository,
	}, "Repo Project")

	// columns for user projects
	_ = createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
		projectID: userProject.ID,
	}, "User Project Default Column")
	userColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
		projectID: userProject.ID,
	}, "User Project Column")
	_ = createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		ownerType: project_module.APIOwnerTypeOrganization,
		projectID: orgProject.ID,
	}, "Org Project Default Column")
	orgColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		ownerType: project_module.APIOwnerTypeOrganization,
		projectID: orgProject.ID,
	}, "Org Project Column")
	_ = createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		ownerType: project_module.APIOwnerTypeRepository,
		projectID: repoProject.ID,
	}, "Repo Project Default Column")
	repoColumn := createProjectColumn(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		ownerType: project_module.APIOwnerTypeRepository,
		projectID: repoProject.ID,
	}, "Repo Project Column")

	// project issues for user projects
	userIssue := createProjectIssue(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		projectID: userProject.ID,
		ownerType: project_module.APIOwnerTypeIndividual,
	}, userColumn.ID, "User Project Issue", false)
	orgIssue := createProjectIssue(t, &runOpts{
		token:     userWriteToken,
		owner:     userOrg.AsUser(),
		repo:      userOrgRepo,
		projectID: orgProject.ID,
		ownerType: project_module.APIOwnerTypeOrganization,
	}, orgColumn.ID, "Org Project Issue", false)
	repoIssue := createProjectIssue(t, &runOpts{
		token:     userWriteToken,
		owner:     user,
		repo:      userRepo,
		projectID: repoProject.ID,
		ownerType: project_module.APIOwnerTypeRepository,
	}, repoColumn.ID, "Repo Project Issue", false)

	// test deletes
	for _, tt := range []struct {
		name      string
		baseURL   string
		token     string
		project   api.Project
		column    api.ProjectColumn
		projIssue api.ProjectIssue
		status    int
	}{
		// user project, user
		{
			"user project, delete by user, read token",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userReadToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusForbidden,
		},
		{
			"user project, delete by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userWriteToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNotFound,
		},
		{
			"user project, delete by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userWriteToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNotFound,
		},

		// user project, other
		{
			"user project, delete by other",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			otherWriteToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusForbidden,
		},
		{
			"user project, delete by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherWriteToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNotFound,
		},
		{
			"user project, delete by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherWriteToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNotFound,
		},
		{
			"user project, delete by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherWriteToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNotFound,
		},

		// org project, user
		{
			"org project, delete by user, read token",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userReadToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusForbidden,
		},
		{
			"org project, delete by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userWriteToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNotFound,
		},
		{
			"org project, delete by user, via repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userWriteToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNotFound,
		},

		// org project, other
		{
			"org project, delete by other",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			otherWriteToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusForbidden,
		},
		{
			"org project, delete by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherWriteToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNotFound,
		},
		{
			"org project, delete by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherWriteToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNotFound,
		},
		{
			"org project, delete by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherWriteToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNotFound,
		},

		// repo project, user
		{
			"repo project, delete by user, read token",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userReadToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusForbidden,
		},
		{
			"repo project, delete by user, via wrong repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo2.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, delete by user, via user endpoint",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, delete by user, via org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, delete by user, via org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", userOrg.Name, userOrgRepo.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},

		// repo project, other
		{
			"repo project, delete by other",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusForbidden,
		},
		{
			"repo project, delete by other, via other's repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", other.Name, otherRepo.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, delete by other, via other's user endpoint",
			fmt.Sprintf("/api/v1/users/%s", other.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, delete by other, via other's org endpoint",
			fmt.Sprintf("/api/v1/orgs/%s", otherOrg.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},
		{
			"repo project, delete by other, via other's org repo endpoint",
			fmt.Sprintf("/api/v1/repos/%s/%s", otherOrg.Name, otherOrgRepo.Name),
			otherWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNotFound,
		},

		// successful deletes
		{
			"user project, delete by user, write token",
			fmt.Sprintf("/api/v1/users/%s", user.Name),
			userWriteToken,
			userProject,
			userColumn,
			userIssue,
			http.StatusNoContent,
		},
		{
			"org project, delete by user, write token",
			fmt.Sprintf("/api/v1/orgs/%s", userOrg.Name),
			userWriteToken,
			orgProject,
			orgColumn,
			orgIssue,
			http.StatusNoContent,
		},
		{
			"repo project, delete by user, write token",
			fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
			userWriteToken,
			repoProject,
			repoColumn,
			repoIssue,
			http.StatusNoContent,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// delete project column issue
			endpoint := fmt.Sprintf("%s/projects/%d/columns/%d/issues/%d",
				tt.baseURL, tt.project.ID, tt.column.ID, tt.projIssue.ID)
			requestWithAuth(t, tt.token, "DELETE", endpoint, tt.status)
		})
	}
}

// TestProjectAPIGetUpdateDeleteProjectColumnErrors tests GetProjectColumn,
// UpdateProjectColumn, DeleteProjectColumn, with errors.
func TestProjectAPIGetUpdateDeleteProjectColumnErrors(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	require.NoError(t, unittest.PrepareTestDatabase())

	// create user, token, project, column
	user := forgery.CreateUser(t, nil)
	session := loginUser(t, user.Name)
	token := getTokenForLoggedInUser(t, session,
		auth_model.AccessTokenScopeWriteProject,
	)
	project := forgery.CreateProject(t, user, nil)
	_ = createProjectColumn(t, &runOpts{
		token:     token,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
		projectID: project.ID,
	}, "Default Column")
	column := createProjectColumn(t, &runOpts{
		token:     token,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
		projectID: project.ID,
	}, "Test Column")

	// run tests
	for _, tt := range []struct {
		name      string
		projectID int64
		columnID  int64
		statusGet int
		statusUD  int
		message   string
	}{
		{"Project ID 0", 0, column.ID, http.StatusUnprocessableEntity, http.StatusUnprocessableEntity, "Project ID must not be zero"},
		{"Column ID 0", project.ID, 0, http.StatusUnprocessableEntity, http.StatusUnprocessableEntity, "column ID must not be empty"},
		// TODO: update test case so we can test "did not belong to project" again?
		{"Mismatching IDs", column.ProjectID + 1, column.ID, http.StatusNotFound, http.StatusNotFound, "project does not exist"},
		{"Not existing Column", project.ID, column.ID + 1, http.StatusNotFound, http.StatusNotFound, "project column does not exist"},
		{"OK", project.ID, column.ID, http.StatusOK, http.StatusNoContent, "Test Column"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			endpoint := fmt.Sprintf("/api/v1/users/%s/projects/%d/columns/%d",
				user.Name, tt.projectID, tt.columnID)

			// get
			resp := requestWithAuth(t, token, "GET", endpoint, tt.statusGet)
			assert.Contains(t, resp.Body.String(), tt.message)

			// update
			colOpts := api.CreateOrUpdateProjectColumnOptions{
				Title: "New Column Title",
			}
			resp = jsonRequestWithAuth(t, token, "PATCH", endpoint, tt.statusUD, colOpts)
			if tt.statusUD != http.StatusNoContent {
				assert.Contains(t, resp.Body.String(), tt.message)
			}

			// delete
			resp = requestWithAuth(t, token, "DELETE", endpoint, tt.statusUD)
			if tt.statusUD != http.StatusNoContent {
				assert.Contains(t, resp.Body.String(), tt.message)
			}
		})
	}
}

// TestProjectAPIListProjectColumnIssuesErrors tests ListProjectColumnIssues with errors.
func TestProjectAPIListProjectColumnIssuesErrors(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	require.NoError(t, unittest.PrepareTestDatabase())

	// create user, token, project, column
	user := forgery.CreateUser(t, nil)
	session := loginUser(t, user.Name)
	token := getTokenForLoggedInUser(t, session,
		auth_model.AccessTokenScopeWriteProject,
	)
	project := forgery.CreateProject(t, user, nil)
	column := createProjectColumn(t, &runOpts{
		token:     token,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
		projectID: project.ID,
	}, "Test Column")

	// run tests
	for _, tt := range []struct {
		name      string
		projectID int64
		columnID  int64
		status    int
		message   string
	}{
		{"Project ID 0", 0, column.ID, http.StatusUnprocessableEntity, "Project ID must not be zero"},
		{"Column ID 0", project.ID, 0, http.StatusUnprocessableEntity, "column ID must not be empty"},
		// TODO: update test case so we can test "did not belong to project" again?
		{"Mismatching IDs", column.ProjectID + 1, column.ID, http.StatusNotFound, "project does not exist"},
		{"Not existing Column", project.ID, column.ID + 1, http.StatusNotFound, "project column does not exist"},
		{"OK", project.ID, column.ID, http.StatusOK, "null"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			endpoint := fmt.Sprintf("/api/v1/users/%s/projects/%d/columns/%d/issues",
				user.Name, tt.projectID, tt.columnID)
			resp := requestWithAuth(t, token, "GET", endpoint, tt.status)
			assert.Contains(t, resp.Body.String(), tt.message)
		})
	}
}

// TestProjectAPICreateProjectColumnIssueErrors tests CreateProjectColumnIssue with errors.
func TestProjectAPICreateProjectColumnIssueErrors(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	require.NoError(t, unittest.PrepareTestDatabase())

	// create user, token, org, project, column
	user := forgery.CreateUser(t, nil)
	session := loginUser(t, user.Name)
	token := getTokenForLoggedInUser(t, session,
		auth_model.AccessTokenScopeWriteProject,
	)
	project := forgery.CreateProject(t, user, nil)
	column := createProjectColumn(t, &runOpts{
		token:     token,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
		projectID: project.ID,
	}, "Test Column")

	// create repo, issue, pull request
	repo := forgery.CreateRepository(t, user, nil)
	issue := forgery.CreateIssue(t, user, repo, "Test Issue", "Test Content")
	pull := forgery.CreatePullRequest(t, user, repo, "Test PR", "Test Content")

	// create other user, other repo, other issue
	otherUser := forgery.CreateUser(t, nil)
	otherRepo := forgery.CreateRepository(t, otherUser, nil)
	otherIssue := forgery.CreateIssue(t, otherUser, otherRepo, "Other Issue", "Other Content")

	// run tests
	for _, tt := range []struct {
		name      string
		projectID int64
		columnID  int64
		issueID   int64
		status    int
		message   string
	}{
		{"Project ID 0", 0, column.ID, issue.ID, http.StatusUnprocessableEntity, "Project ID must not be zero"},
		{"Column ID 0", project.ID, 0, issue.ID, http.StatusUnprocessableEntity, "column ID must not be empty"},
		// TODO: update test case so we can test "did not belong to project" again?
		{"Mismatching IDs", column.ProjectID + 1, column.ID, issue.ID, http.StatusNotFound, "project does not exist"},
		{"Not existing Column", project.ID, column.ID + 1, issue.ID, http.StatusNotFound, "project column does not exist"},
		{"Pull Request", project.ID, column.ID, pull.ID, http.StatusCreated, fmt.Sprintf("%d", pull.ID)},
		{"Issue ID 0", project.ID, column.ID, 0, http.StatusUnprocessableEntity, "Issue ID must not be zero"},
		{"Not existing Issue", project.ID, column.ID, otherIssue.ID + 1, http.StatusNotFound, "issue does not exist"},
		{"Not writable Issue", project.ID, column.ID, otherIssue.ID, http.StatusNotFound, ""},
		{"OK", project.ID, column.ID, issue.ID, http.StatusCreated, fmt.Sprintf("%d", issue.ID)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			endpoint := fmt.Sprintf("/api/v1/users/%s/projects/%d/columns/%d/issues",
				user.Name, tt.projectID, tt.columnID)
			resp := jsonRequestWithAuth(t, token, "POST", endpoint, tt.status,
				&api.CreateProjectIssueOptions{
					IssueID: tt.issueID,
				},
			)
			assert.Contains(t, resp.Body.String(), tt.message)
		})
	}
}

// TestProjectAPIGetUpdateDeleteProjectColumnIssueErrors tests
// GetProjectColumnIssue, UpdateProjectColumnIssue, DeleteProjectColumnIssue
// with errors.
func TestProjectAPIGetUpdateDeleteProjectColumnIssueErrors(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	require.NoError(t, unittest.PrepareTestDatabase())

	// user
	user := forgery.CreateUser(t, nil)
	session := loginUser(t, user.Name)
	token := getTokenForLoggedInUser(t, session,
		auth_model.AccessTokenScopeWriteProject,
	)

	// project
	project := forgery.CreateProject(t, user, nil)
	column1 := createProjectColumn(t, &runOpts{
		token:     token,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
		projectID: project.ID,
	}, "Test Column 1")
	column2 := createProjectColumn(t, &runOpts{
		token:     token,
		owner:     user,
		ownerType: project_module.APIOwnerTypeIndividual,
		projectID: project.ID,
	}, "Test Column 2")

	// repo, issues
	repo := forgery.CreateRepository(t, user, nil)
	issue1 := forgery.CreateIssue(t, user, repo, "Test Issue 1", "Test Content")
	issue2 := forgery.CreateIssue(t, user, repo, "Test Issue 2", "Test Content")

	// project issues
	createPI := func(token, userName string, projectID, columnID, issueID int64) *api.ProjectIssue {
		endpoint := fmt.Sprintf("/api/v1/users/%s/projects/%d/columns/%d/issues",
			userName, projectID, columnID)
		resp := jsonRequestWithAuth(t, token, "POST", endpoint, http.StatusCreated,
			&api.CreateProjectIssueOptions{
				IssueID: issueID,
			},
		)
		var projIssue api.ProjectIssue
		DecodeJSON(t, resp, &projIssue)
		return &projIssue
	}
	projectIssue1 := createPI(token, user.Name, project.ID, column1.ID, issue1.ID)
	projectIssue2 := createPI(token, user.Name, project.ID, column2.ID, issue2.ID)

	// other user
	otherUser := forgery.CreateUser(t, nil)
	otherSession := loginUser(t, otherUser.Name)
	otherToken := getTokenForLoggedInUser(t, otherSession,
		auth_model.AccessTokenScopeWriteProject,
	)
	otherProject := forgery.CreateProject(t, otherUser, nil)
	otherColumn := createProjectColumn(t, &runOpts{
		token:     otherToken,
		owner:     otherUser,
		ownerType: project_module.APIOwnerTypeIndividual,
		projectID: otherProject.ID,
	}, "Test Column 2")
	otherRepo := forgery.CreateRepository(t, otherUser, nil)
	otherIssue := forgery.CreateIssue(t, otherUser, otherRepo, "Test Issue 1", "Test Content")
	otherProjectIssue := createPI(otherToken, otherUser.Name, otherProject.ID, otherColumn.ID, otherIssue.ID)

	// run tests
	for _, tt := range []struct {
		name           string
		projectID      int64
		columnID       int64
		projectIssueID int64
		statusGet      int
		statusUD       int
		message        string
	}{
		{"Project ID 0", 0, column1.ID, projectIssue1.ID, http.StatusUnprocessableEntity, http.StatusUnprocessableEntity, "Project ID must not be zero"},
		{"Column ID 0", project.ID, 0, projectIssue1.ID, http.StatusUnprocessableEntity, http.StatusUnprocessableEntity, "column ID must not be empty"},
		{"Project Issue ID 0", project.ID, column1.ID, 0, http.StatusUnprocessableEntity, http.StatusUnprocessableEntity, "issueID must not be empty"},
		// TODO: check/update test case so we can test "did not belong to project" again?
		{"Mismatching IDs", column1.ProjectID + 1, column1.ID, projectIssue1.ID, http.StatusNotFound, http.StatusNotFound, "did not belong to"},
		{"Project Issue ID in other Project", project.ID, column1.ID, otherProjectIssue.ID, http.StatusNotFound, http.StatusNotFound, "mismatched with"},
		{"Project Issue ID in other Column", project.ID, column1.ID, projectIssue2.ID, http.StatusNotFound, http.StatusNotFound, "mismatched with"},
		{"Not existing Column", project.ID, otherColumn.ID + 1, projectIssue1.ID, http.StatusNotFound, http.StatusNotFound, "project column does not exis"},
		{"Not existing Project Issue", project.ID, column1.ID, otherProjectIssue.ID + 1, http.StatusNotFound, http.StatusNotFound, "project issue does not exist"},
		{"OK", project.ID, column1.ID, projectIssue1.ID, http.StatusOK, http.StatusNoContent, fmt.Sprintf("%d", projectIssue1.ID)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			endpoint := fmt.Sprintf("/api/v1/users/%s/projects/%d/columns/%d/issues/%d",
				user.Name, tt.projectID, tt.columnID, tt.projectIssueID)

			// get
			resp := requestWithAuth(t, token, "GET", endpoint, tt.statusGet)
			assert.Contains(t, resp.Body.String(), tt.message)

			// update
			resp = jsonRequestWithAuth(t, token, "PATCH", endpoint, tt.statusUD,
				&api.UpdateProjectIssueOptions{
					ProjectColumnID: tt.columnID,
					Sorting:         1,
				},
			)
			if tt.statusUD != http.StatusNoContent {
				assert.Contains(t, resp.Body.String(), tt.message)
			}

			// delete
			if tt.statusUD != http.StatusNoContent {
				resp = requestWithAuth(t, token, "DELETE", endpoint, tt.statusUD)
				assert.Contains(t, resp.Body.String(), tt.message)
			}
		})
	}
}

// Test the use cases
func TestProjectAPICRUD(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// user and token, org, repos
	user := forgery.CreateUser(t, nil)
	session := loginUser(t, user.Name)
	writeToken := getTokenForLoggedInUser(t, session,
		auth_model.AccessTokenScopeWriteProject,
		auth_model.AccessTokenScopeWriteIssue,
	)
	readToken := getTokenForLoggedInUser(t, session,
		auth_model.AccessTokenScopeReadProject,
	)
	org := forgery.CreateOrganisation(t, user, nil)
	userRepo := forgery.CreateRepository(t, user, nil)
	orgRepo := forgery.CreateRepository(t, org.AsUser(), nil)

	isClosed := func(s string) bool {
		if s == "closed" {
			return true
		}
		return false
	}

	for _, tt := range []struct {
		name      string
		owner     *user_model.User
		ownerType project_module.APIOwnerType
		repo      *repo_model.Repository
		baseURL   string
	}{
		{
			name:      "User",
			owner:     user,
			ownerType: project_module.APIOwnerTypeIndividual,
			repo:      userRepo,
			baseURL:   fmt.Sprintf("/api/v1/users/%s", user.Name),
		},
		{
			name:      "Org",
			owner:     org.AsUser(),
			ownerType: project_module.APIOwnerTypeOrganization,
			repo:      orgRepo,
			baseURL:   fmt.Sprintf("/api/v1/orgs/%s", org.Name),
		},
		{
			name:      "User Repo",
			owner:     user,
			ownerType: project_module.APIOwnerTypeRepository,
			repo:      userRepo,
			baseURL:   fmt.Sprintf("/api/v1/repos/%s/%s", user.Name, userRepo.Name),
		},
		{
			name:      "Org Repo",
			owner:     org.AsUser(),
			ownerType: project_module.APIOwnerTypeRepository,
			repo:      orgRepo,
			baseURL:   fmt.Sprintf("/api/v1/repos/%s/%s", org.Name, orgRepo.Name),
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer tests.PrintCurrentTest(t)()

			// Create, Get project for an owner
			project := createProject(t, &runOpts{
				token:     writeToken,
				owner:     tt.owner,
				repo:      tt.repo,
				ownerType: tt.ownerType,
			}, "Project 1")

			assert.NotZero(t, project.ID)
			assert.Equal(t, "Project 1", project.Title)
			assert.Equal(t, "Project 1", project.Description)
			if tt.ownerType == project_module.APIOwnerTypeRepository {
				assert.Empty(t, project.OwnerName)
				assert.Equal(t, tt.repo.Name, project.RepoName)
			} else {
				assert.Equal(t, tt.owner.Name, project.OwnerName)
				assert.Empty(t, project.RepoName)
			}
			assert.Equal(t, "open", project.Status)
			assert.Equal(t, project_module.APITemplateTypeNone.String(), project.TemplateType)
			assert.Equal(t, project_module.APICardTypeTextOnly.String(), project.CardType)

			resp := getProject(t, readToken, tt.baseURL, project.ID, http.StatusOK)
			var projResp api.Project
			DecodeJSON(t, resp, &projResp)

			assert.Equal(t, project.ID, projResp.ID)
			assert.Equal(t, project.Title, projResp.Title)
			assert.Equal(t, project.Description, projResp.Description)
			assert.Equal(t, project.OwnerName, projResp.OwnerName)
			assert.Equal(t, project.RepoName, projResp.RepoName)
			assert.Equal(t, project.Status, projResp.Status)
			assert.Equal(t, project.OwnerType, projResp.OwnerType)
			assert.Equal(t, project.TemplateType, projResp.TemplateType)
			assert.Equal(t, project.CardType, projResp.CardType)

			// First column is always default column
			projectColumn1 := createProjectColumn(t, &runOpts{
				token:     writeToken,
				owner:     tt.owner,
				repo:      tt.repo,
				ownerType: tt.ownerType,
				projectID: project.ID,
			}, "Col1")

			// Color can be nil
			assert.NotZero(t, projectColumn1.ID)
			assert.Equal(t, "Col1", projectColumn1.Title)
			assert.Equal(t, project.ID, projectColumn1.ProjectID)
			assert.True(t, projectColumn1.Default)
			assert.NotNil(t, projectColumn1.Sorting) // Sorting is zero by default, but "NOT NULL" according to DB model

			projectColumn2 := createProjectColumn(t, &runOpts{
				token:     writeToken,
				owner:     tt.owner,
				repo:      tt.repo,
				ownerType: tt.ownerType,
				projectID: project.ID,
			}, "Col2")

			assert.NotZero(t, projectColumn2.ID)
			assert.NotEqual(t, projectColumn1.ID, projectColumn2.ID)
			assert.Equal(t, "Col2", projectColumn2.Title)
			assert.Equal(t, project.ID, projectColumn2.ProjectID)
			assert.False(t, projectColumn2.Default)
			assert.NotEqual(t, projectColumn1.Sorting, projectColumn2.Sorting)

			// Add issue to a project, to the default column
			projectIssue1 := createProjectIssue(t,
				&runOpts{
					token:     writeToken,
					owner:     tt.owner,
					repo:      tt.repo,
					projectID: project.ID,
					ownerType: tt.ownerType,
				}, 0, "TestIssue", false)

			assert.NotZero(t, projectIssue1.ID)
			assert.Equal(t, project.ID, projectIssue1.ProjectID)
			assert.Equal(t, projectColumn1.ID, projectIssue1.ProjectColumnID)
			assert.NotNil(t, projectIssue1.Sorting) // Sorting is zero by default, but "NOT NULL" according to DB model

			// Add issue directly to a column of a project
			projectIssue2 := createProjectIssue(t,
				&runOpts{
					token:     writeToken,
					owner:     tt.owner,
					repo:      tt.repo,
					projectID: project.ID,
					ownerType: tt.ownerType,
				}, projectColumn1.ID, "TestIssue2", true)

			assert.NotZero(t, projectIssue2.ID)
			assert.NotEqual(t, projectIssue1.ID, projectIssue2.ID)
			assert.Equal(t, project.ID, projectIssue2.ProjectID)
			assert.Equal(t, projectColumn1.ID, projectIssue2.ProjectColumnID)
			assert.NotEqual(t, projectIssue1.Sorting, projectIssue2.Sorting)

			// Update properties of a project
			t.Run("Update properties of project", func(t *testing.T) {
				defer tests.PrintCurrentTest(t)()

				projOpts := api.CreateOrUpdateProjectOptions{
					Title:       "Project 15",
					Description: "ABC",
					CardType:    project_module.APICardTypeImagesAndText.String(),
					Status:      project.Status,
				}
				endpoint := fmt.Sprintf("%s/projects/%d", tt.baseURL, project.ID)
				jsonRequestWithAuth(t, writeToken, "PATCH", endpoint, http.StatusNoContent, projOpts)
				p := unittest.AssertExistsAndLoadBean(t, &project_model.Project{ID: project.ID})

				assert.Equal(t, projOpts.Title, p.Title)
				assert.Equal(t, projOpts.Description, p.Description)
				assert.Equal(t, projOpts.CardType, p.CardType.ToAPICardType().String())
				assert.Equal(t, isClosed(projOpts.Status), p.IsClosed)
			})

			// Change status of a project (open, closed)
			t.Run("Change status of project", func(t *testing.T) {
				defer tests.PrintCurrentTest(t)()

				// close project
				projOpts := api.CreateOrUpdateProjectOptions{
					Title:       "Project 15",
					Description: "ABC",
					CardType:    project_module.APICardTypeImagesAndText.String(),
					Status:      project_module.APIStatusClosed.String(),
				}
				endpoint := fmt.Sprintf("%s/projects/%d", tt.baseURL, project.ID)
				jsonRequestWithAuth(t, writeToken, "PATCH", endpoint, http.StatusNoContent, projOpts)

				p := unittest.AssertExistsAndLoadBean(t, &project_model.Project{ID: project.ID})
				assert.Equal(t, isClosed(projOpts.Status), p.IsClosed)

				resp := getProject(t, readToken, tt.baseURL, project.ID, http.StatusOK)
				var projResp api.Project
				DecodeJSON(t, resp, &projResp)
				assert.EqualValues(t, project_module.APIStatusClosed, projResp.Status)

				// re-open project
				projOpts.Status = project_module.APIStatusOpen.String()
				jsonRequestWithAuth(t, writeToken, "PATCH", endpoint, http.StatusNoContent, projOpts)

				p = unittest.AssertExistsAndLoadBean(t, &project_model.Project{ID: project.ID})
				assert.Equal(t, isClosed(projOpts.Status), p.IsClosed)
			})

			// Update properties of a column
			t.Run("Update properties of column", func(t *testing.T) {
				defer tests.PrintCurrentTest(t)()

				colOpts := api.CreateOrUpdateProjectColumnOptions{
					Color:   "#00aabb",
					Title:   "Backlog",
					Default: projectColumn1.Default,
					Sorting: projectColumn1.Sorting,
				}
				endpoint := fmt.Sprintf("%s/projects/%d/columns/%d",
					tt.baseURL, project.ID, projectColumn1.ID)
				jsonRequestWithAuth(t, writeToken, "PATCH", endpoint, http.StatusNoContent, colOpts)

				c := unittest.AssertExistsAndLoadBean(t, &project_model.Column{
					ID: projectColumn1.ID, ProjectID: project.ID,
				})

				assert.Equal(t, colOpts.Color, c.Color)
				assert.Equal(t, colOpts.Title, c.Title)
			})

			// Set default column of a project
			t.Run("Set default column of project", func(t *testing.T) {
				defer tests.PrintCurrentTest(t)()

				// set second column as default
				colOpts := api.CreateOrUpdateProjectColumnOptions{
					Default: true,
					Sorting: projectColumn2.Sorting,
					Title:   projectColumn2.Title,
					Color:   projectColumn2.Color,
				}
				endpoint := fmt.Sprintf("%s/projects/%d/columns/%d",
					tt.baseURL, project.ID, projectColumn2.ID)
				jsonRequestWithAuth(t, writeToken, "PATCH", endpoint, http.StatusNoContent, colOpts)
				c1 := unittest.AssertExistsAndLoadBean(t, &project_model.Column{
					ID: projectColumn1.ID, ProjectID: project.ID,
				})
				c2 := unittest.AssertExistsAndLoadBean(t, &project_model.Column{
					ID: projectColumn2.ID, ProjectID: project.ID,
				})

				assert.False(t, c1.Default)
				assert.True(t, c2.Default)

				// set first column as default again
				colOpts = api.CreateOrUpdateProjectColumnOptions{
					Default: true,
					Sorting: projectColumn1.Sorting,
					Title:   projectColumn1.Title,
					Color:   projectColumn1.Color,
				}
				endpoint = fmt.Sprintf("%s/projects/%d/columns/%d",
					tt.baseURL, project.ID, projectColumn1.ID)
				jsonRequestWithAuth(t, writeToken, "PATCH", endpoint, http.StatusNoContent, colOpts)
				c1 = unittest.AssertExistsAndLoadBean(t, &project_model.Column{
					ID: projectColumn1.ID, ProjectID: project.ID,
				})
				c2 = unittest.AssertExistsAndLoadBean(t, &project_model.Column{
					ID: projectColumn2.ID, ProjectID: project.ID,
				})

				assert.True(t, c1.Default)
				assert.False(t, c2.Default)
			})

			// Reorder column in a project
			t.Run("Reorder column in project", func(t *testing.T) {
				defer tests.PrintCurrentTest(t)()

				// move second column to first column's position
				colOpts := api.CreateOrUpdateProjectColumnOptions{
					Sorting: projectColumn1.Sorting,
					Default: projectColumn2.Default,
					Title:   projectColumn2.Title,
					Color:   projectColumn2.Color,
				}
				endpoint := fmt.Sprintf("%s/projects/%d/columns/%d",
					tt.baseURL, project.ID, projectColumn2.ID)
				jsonRequestWithAuth(t, writeToken, "PATCH", endpoint, http.StatusNoContent, colOpts)

				// query new values explicitly
				c1 := unittest.AssertExistsAndLoadBean(t, &project_model.Column{
					ID: projectColumn1.ID, ProjectID: project.ID,
				})
				c2 := unittest.AssertExistsAndLoadBean(t, &project_model.Column{
					ID: projectColumn2.ID, ProjectID: project.ID,
				})

				assert.Less(t, c2.Sorting, c1.Sorting)

				// move first column back to first position
				colOpts = api.CreateOrUpdateProjectColumnOptions{
					Sorting: projectColumn1.Sorting,
					Default: projectColumn1.Default,
					Title:   projectColumn1.Title,
					Color:   projectColumn1.Color,
				}
				endpoint = fmt.Sprintf("%s/projects/%d/columns/%d",
					tt.baseURL, project.ID, projectColumn1.ID)
				jsonRequestWithAuth(t, writeToken, "PATCH", endpoint, http.StatusNoContent, colOpts)

				c1 = unittest.AssertExistsAndLoadBean(t, &project_model.Column{
					ID: projectColumn1.ID, ProjectID: project.ID,
				})
				c2 = unittest.AssertExistsAndLoadBean(t, &project_model.Column{
					ID: projectColumn2.ID, ProjectID: project.ID,
				})

				assert.Less(t, c1.Sorting, c2.Sorting)
			})

			// Reorder issue in a column of a project
			t.Run("Reorder issue in column of project", func(t *testing.T) {
				defer tests.PrintCurrentTest(t)()

				assert.Equal(t, projectIssue1.ProjectColumnID, projectIssue2.ProjectColumnID)

				// move second issue to first issue's position
				updatePIOpts := api.UpdateProjectIssueOptions{
					ProjectColumnID: projectIssue2.ProjectColumnID,
					Sorting:         projectIssue1.Sorting,
				}
				endpoint := fmt.Sprintf("%s/projects/%d/columns/%d/issues/%d",
					tt.baseURL, project.ID, projectIssue2.ProjectColumnID, projectIssue2.ID)
				jsonRequestWithAuth(t, writeToken, "PATCH", endpoint, http.StatusNoContent, updatePIOpts)

				i1 := unittest.AssertExistsAndLoadBean(t, &project_model.ProjectIssue{
					ID: projectIssue1.ID, ProjectID: project.ID,
				})
				i2 := unittest.AssertExistsAndLoadBean(t, &project_model.ProjectIssue{
					ID: projectIssue2.ID, ProjectID: project.ID,
				})

				assert.Less(t, i2.Sorting, i1.Sorting)

				// move first issue back to first position
				updatePIOpts = api.UpdateProjectIssueOptions{
					ProjectColumnID: projectColumn1.ID,
					Sorting:         projectIssue1.Sorting,
				}
				endpoint = fmt.Sprintf("%s/projects/%d/columns/%d/issues/%d",
					tt.baseURL, project.ID, projectIssue1.ProjectColumnID, projectIssue1.ID)
				jsonRequestWithAuth(t, writeToken, "PATCH", endpoint, http.StatusNoContent, updatePIOpts)

				i1 = unittest.AssertExistsAndLoadBean(t, &project_model.ProjectIssue{
					ID: projectIssue1.ID, ProjectID: project.ID,
				})
				i2 = unittest.AssertExistsAndLoadBean(t, &project_model.ProjectIssue{
					ID: projectIssue2.ID, ProjectID: project.ID,
				})

				assert.Less(t, i1.Sorting, i2.Sorting)
			})

			// Move issue from one column to a different column of the same project
			t.Run("Move issue to other column of project", func(t *testing.T) {
				defer tests.PrintCurrentTest(t)()

				// move second issue to second column
				updatePIOpts := api.UpdateProjectIssueOptions{
					ProjectColumnID: projectColumn2.ID,
				}
				endpoint := fmt.Sprintf("%s/projects/%d/columns/%d/issues/%d",
					tt.baseURL, project.ID, projectColumn1.ID, projectIssue2.ID)
				jsonRequestWithAuth(t, writeToken, "PATCH", endpoint, http.StatusNoContent, updatePIOpts)

				i2 := unittest.AssertExistsAndLoadBean(t, &project_model.ProjectIssue{
					ID: projectIssue2.ID, ProjectID: project.ID,
				})

				assert.Equal(t, updatePIOpts.ProjectColumnID, i2.ProjectColumnID)

				// move second issue back to first column
				updatePIOpts = api.UpdateProjectIssueOptions{
					ProjectColumnID: projectColumn1.ID,
				}
				endpoint = fmt.Sprintf("%s/projects/%d/columns/%d/issues/%d",
					tt.baseURL, project.ID, projectColumn2.ID, projectIssue2.ID)
				jsonRequestWithAuth(t, writeToken, "PATCH", endpoint, http.StatusNoContent, updatePIOpts)

				i2 = unittest.AssertExistsAndLoadBean(t, &project_model.ProjectIssue{
					ID: projectIssue2.ID, ProjectID: project.ID,
				})

				assert.Equal(t, updatePIOpts.ProjectColumnID, i2.ProjectColumnID)
			})

			// List projects
			t.Run("List projects", func(t *testing.T) {
				defer tests.PrintCurrentTest(t)()

				var projResp []*api.Project
				endpoint := tt.baseURL + "/projects"
				resp := requestWithAuth(t, readToken, "GET", endpoint, http.StatusOK)
				DecodeJSON(t, resp, &projResp)

				// there are already some projects in the db for user2
				if !slices.ContainsFunc(projResp, func(p *api.Project) bool {
					return p.ID == project.ID
				}) {
					t.Error("project not in project list")
				}
			})

			t.Run("Get project column", func(t *testing.T) {
				defer tests.PrintCurrentTest(t)()

				var colResp *api.ProjectColumn
				endpoint := fmt.Sprintf("%s/projects/%d/columns/%d",
					tt.baseURL, project.ID, projectColumn1.ID)
				resp := requestWithAuth(t, readToken, "GET", endpoint, http.StatusOK)
				DecodeJSON(t, resp, &colResp)
				assert.Equal(t, projectColumn1.ID, colResp.ID)
			})

			// List colums of a project
			t.Run("List columns of a project", func(t *testing.T) {
				defer tests.PrintCurrentTest(t)()

				var colResp []api.ProjectColumn
				endpoint := fmt.Sprintf("%s/projects/%d/columns",
					tt.baseURL, project.ID)
				resp := requestWithAuth(t, readToken, "GET", endpoint, http.StatusOK)
				DecodeJSON(t, resp, &colResp)

				// We make sure the order is fixed
				assert.Equal(t, projectColumn1.ID, colResp[0].ID)
				assert.Equal(t, projectColumn2.ID, colResp[1].ID)
			})

			t.Run("Get issue from project column", func(t *testing.T) {
				defer tests.PrintCurrentTest(t)()

				var issueResp *api.ProjectIssue
				endpoint := fmt.Sprintf("%s/projects/%d/columns/%d/issues/%d",
					tt.baseURL, project.ID, projectColumn1.ID, projectIssue1.ID)
				resp := requestWithAuth(t, readToken, "GET", endpoint, http.StatusOK)
				DecodeJSON(t, resp, &issueResp)
				assert.Equal(t, projectIssue1.ID, issueResp.ID)
			})

			// List issues in a column of a project
			t.Run("List issues in a column of a project", func(t *testing.T) {
				defer tests.PrintCurrentTest(t)()

				var issueResp []*api.ProjectIssue
				endpoint := fmt.Sprintf("%s/projects/%d/columns/%d/issues",
					tt.baseURL, project.ID, projectColumn1.ID)
				resp := requestWithAuth(t, readToken, "GET", endpoint, http.StatusOK)
				DecodeJSON(t, resp, &issueResp)

				if !slices.ContainsFunc(issueResp, func(p *api.ProjectIssue) bool {
					return p.ID == projectIssue1.ID
				}) {
					t.Error("project issue not in project issue list")
				}
			})

			// List issues in a project
			t.Run("List issues in a a project", func(t *testing.T) {
				defer tests.PrintCurrentTest(t)()

				var issueResp []*api.ProjectIssue
				endpoint := fmt.Sprintf("%s/projects/%d/issues",
					tt.baseURL, project.ID)
				resp := requestWithAuth(t, readToken, "GET", endpoint, http.StatusOK)
				DecodeJSON(t, resp, &issueResp)

				if !slices.ContainsFunc(issueResp, func(p *api.ProjectIssue) bool {
					return p.ID == projectIssue1.ID
				}) {
					t.Error("project issue not in project issue list")
				}
			})

			// Remove issue from (a column of) a project
			t.Run("Remove issue from a column of a project", func(t *testing.T) {
				defer tests.PrintCurrentTest(t)()

				endpoint := fmt.Sprintf("%s/projects/%d/columns/%d/issues/%d",
					tt.baseURL, project.ID, projectColumn1.ID, projectIssue1.ID)
				requestWithAuth(t, writeToken, "DELETE", endpoint, http.StatusNoContent)

				unittest.AssertNotExistsBean(t, &project_model.ProjectIssue{
					ID:        projectIssue1.ID,
					IssueID:   projectIssue1.Issue.ID,
					ProjectID: projectIssue1.ProjectID,
				})
			})

			// Remove column from a project
			t.Run("Remove column from a project", func(t *testing.T) {
				defer tests.PrintCurrentTest(t)()
				// cannot delete default column -> delete column 2
				endpoint := fmt.Sprintf("%s/projects/%d/columns/%d",
					tt.baseURL, project.ID, projectColumn2.ID)
				requestWithAuth(t, writeToken, "DELETE", endpoint, http.StatusNoContent)

				unittest.AssertNotExistsBean(t, &project_model.Column{
					ID:        projectColumn2.ID,
					ProjectID: projectColumn2.ProjectID,
				})
			})

			// Remove project
			t.Run("Remove project", func(t *testing.T) {
				defer tests.PrintCurrentTest(t)()

				endpoint := fmt.Sprintf("%s/projects/%v",
					tt.baseURL, project.ID)
				requestWithAuth(t, writeToken, "DELETE", endpoint, http.StatusNoContent)

				unittest.AssertNotExistsBean(t, &project_model.Project{
					ID: project.ID,
				})
			})
		})
	}
}

func runProjectWriteActions(t *testing.T, runOpts *runOpts, projectOpts *api.CreateOrUpdateProjectOptions) {
	projectAPIBaseString := getProjectAPIBaseString(runOpts)
	endpoint := projectAPIBaseString + "/projects"
	resp := jsonRequestWithAuth(t, runOpts.token, "POST", endpoint, NoExpectedStatus, projectOpts)
	var proj *api.Project
	if runOpts.shouldSucceed {
		require.Equal(t, http.StatusCreated, resp.Code)
		DecodeJSON(t, resp, &proj)
		assert.Equal(t, projectOpts.Title, proj.Title)
		deleteProject(t, runOpts.token, projectAPIBaseString, proj.ID, http.StatusNoContent)
	} else {
		assert.NotEqual(t, http.StatusCreated, resp.Code)
	}
}

func runProjectReadActions(t *testing.T, opts *runOpts) {
	projectAPIBaseString := getProjectAPIBaseString(opts)
	resp := getProject(t, opts.token, projectAPIBaseString, opts.projectID, NoExpectedStatus)
	if opts.shouldSucceed {
		var proj *api.Project
		assert.Equal(t, http.StatusOK, resp.Code)
		DecodeJSON(t, resp, &proj)
		assert.Equal(t, opts.projectID, proj.ID)
	} else {
		assert.NotEqual(t, http.StatusOK, resp.Code)
	}
}

func TestProjectAPIPermissionHandling(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	err := unittest.PrepareTestDatabase()
	require.NoError(t, err)

	// users and tokens
	user1 := forgery.CreateUser(t, nil)
	user2 := forgery.CreateUser(t, nil)

	user2Session := loginUser(t, user2.Name)
	user2WriteToken := getTokenForLoggedInUser(t,
		user2Session,
		auth_model.AccessTokenScopeWriteProject,
		auth_model.AccessTokenScopeWriteOrganization,
		auth_model.AccessTokenScopeWriteRepository,
		auth_model.AccessTokenScopeWriteUser,
		auth_model.AccessTokenScopeWriteIssue,
	)
	user2ReadToken := getTokenForLoggedInUser(t,
		user2Session,
		auth_model.AccessTokenScopeReadProject,
		auth_model.AccessTokenScopeReadOrganization,
		auth_model.AccessTokenScopeReadRepository,
		auth_model.AccessTokenScopeReadUser,
		auth_model.AccessTokenScopeReadIssue,
	)

	projectOpts := &api.CreateOrUpdateProjectOptions{
		Title:        "Test Project",
		Description:  "Test Project",
		TemplateType: "none",
		CardType:     "text_only",
		Status:       "open",
	}

	t.Run("Private Org where User2 is owner", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		privUser2Org := forgery.CreateOrganisation(t, user2,
			&forgery.CreateOrganisationOptions{
				Visibility: api.VisibleTypePrivate,
			})

		// Run actions
		runOpts := &runOpts{
			token:         user2WriteToken,
			owner:         privUser2Org.AsUser(),
			shouldSucceed: true,
			ownerType:     project_module.APIOwnerTypeOrganization,
		}
		runProjectWriteActions(t, runOpts, projectOpts)
	})

	t.Run("Repo where User2 is owner", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		user2Repo := forgery.CreateRepository(t, user2, nil)

		// Run actions
		runOpts := &runOpts{
			token:         user2WriteToken,
			owner:         user2,
			repo:          user2Repo,
			shouldSucceed: true,
			ownerType:     project_module.APIOwnerTypeRepository,
		}
		runProjectWriteActions(t, runOpts, projectOpts)
	})

	t.Run("Project where User2 is owner", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		// Run actions
		runOpts := &runOpts{
			token:         user2WriteToken,
			owner:         user2,
			shouldSucceed: true,
			ownerType:     project_module.APIOwnerTypeIndividual,
		}
		runProjectWriteActions(t, runOpts, projectOpts)
	})

	t.Run("Private Org where User2 team member with write access", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		// private user1 org with user2 write access
		privUser1Org := forgery.CreateOrganisation(t, user1,
			&forgery.CreateOrganisationOptions{
				Visibility: api.VisibleTypePrivate,
			})

		privOrgTeamOpts := &forgery.CreateTeamOptions{
			Name: "CanWriteProjects",
			Mode: perm.AccessModeWrite,
			Units: []*organization.TeamUnit{
				{
					OrgID:      privUser1Org.ID,
					Type:       unit.TypeProjects,
					AccessMode: perm.AccessModeWrite,
				},
			},
			Members: []*user_model.User{user2},
		}
		forgery.CreateTeam(t, privUser1Org, privOrgTeamOpts)

		// Run actions
		runOpts := &runOpts{
			token:         user2WriteToken,
			owner:         privUser1Org.AsUser(),
			shouldSucceed: true,
			ownerType:     project_module.APIOwnerTypeOrganization,
		}
		runProjectWriteActions(t, runOpts, projectOpts)
	})

	t.Run("Repo where User2 is collaborator with read/write access", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		user1Repo := forgery.CreateRepository(t, user1, &forgery.CreateRepositoryOptions{
			Collaborators: map[*user_model.User]perm.AccessMode{
				user2: perm.AccessModeWrite,
			},
		})

		// Run actions
		runOpts := &runOpts{
			token:         user2WriteToken,
			owner:         user1,
			repo:          user1Repo,
			shouldSucceed: true,
			ownerType:     project_module.APIOwnerTypeRepository,
		}
		runProjectWriteActions(t, runOpts, projectOpts)
	})

	t.Run("Repo where User2 is not owner", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		user1Repo := forgery.CreateRepository(t, user1, nil)
		runOpts := &runOpts{
			token:         user2WriteToken,
			owner:         user1,
			repo:          user1Repo,
			shouldSucceed: false,
			ownerType:     project_module.APIOwnerTypeRepository,
		}
		runProjectWriteActions(t, runOpts, projectOpts)
	})

	t.Run("Repo where User2 is collaborator with read access", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		user1Repo := forgery.CreateRepository(t, user1, &forgery.CreateRepositoryOptions{
			Collaborators: map[*user_model.User]perm.AccessMode{
				user2: perm.AccessModeRead,
			},
		})

		// Run actions
		runOpts := &runOpts{
			token:         user2WriteToken,
			owner:         user1,
			repo:          user1Repo,
			shouldSucceed: false,
			ownerType:     project_module.APIOwnerTypeRepository,
		}
		runProjectWriteActions(t, runOpts, projectOpts)

		user1Project := forgery.CreateProject(t, user1Repo, nil)
		runOpts.projectID = user1Project.ID
		runOpts.token = user2ReadToken
		runOpts.shouldSucceed = true
		runProjectReadActions(t, runOpts)
	})

	t.Run("Private Org where User2 is not member", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		privUser1Org := forgery.CreateOrganisation(t, user1,
			&forgery.CreateOrganisationOptions{
				Visibility: api.VisibleTypePrivate,
			})
		runOpts := &runOpts{
			token:         user2WriteToken,
			owner:         privUser1Org.AsUser(),
			shouldSucceed: false,
			ownerType:     project_module.APIOwnerTypeOrganization,
		}
		runProjectWriteActions(t, runOpts, projectOpts)
		user1Project := forgery.CreateProject(t, privUser1Org, nil)
		runOpts.token = user2ReadToken
		runOpts.projectID = user1Project.ID
		runProjectReadActions(t, runOpts)
	})

	t.Run("Project where User2 is not owner", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		privUser1Org := forgery.CreateOrganisation(t, user1,
			&forgery.CreateOrganisationOptions{
				Visibility: api.VisibleTypePrivate,
			})
		delProj := forgery.CreateProject(t, privUser1Org, nil)
		runOpts := &runOpts{
			token:         user2ReadToken,
			owner:         privUser1Org.AsUser(),
			shouldSucceed: false,
			ownerType:     project_module.APIOwnerTypeOrganization,
		}
		baseString := getProjectAPIBaseString(runOpts)
		deleteProject(t, user2WriteToken, baseString, delProj.ID, http.StatusForbidden)
	})
}
