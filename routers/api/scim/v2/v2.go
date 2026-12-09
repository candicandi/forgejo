// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package v2

import (
	"context"
	"net/http"
	"strings"
	"sync"

	auth_model "forgejo.org/models/auth"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/log"
	scim_module "forgejo.org/modules/scim"
	"forgejo.org/modules/setting"
	"forgejo.org/modules/web"
	"forgejo.org/routers/api/shared"
	apiv1_permissions "forgejo.org/routers/api/v1/permissions"
	apiv1_permissions_testhelpers "forgejo.org/routers/api/v1/permissions/testhelpers"
	app_context "forgejo.org/services/context"
	scim_service "forgejo.org/services/scim"

	"github.com/elimity-com/scim"
	"github.com/elimity-com/scim/optional"
)

// upsertMarkerKey is a context key used to signal that a SCIM Create
// resolved to an existing user (upsert path) so the response writer can
// send HTTP 200 instead of the library's hardcoded 201.
type upsertMarkerKey struct{}

// scimResponseWriter intercepts WriteHeader to downgrade 201 -> 200 when the
// request context indicates an upsert of an already-existing resource.
type scimResponseWriter struct {
	http.ResponseWriter
	ctx context.Context
}

func (rw *scimResponseWriter) WriteHeader(code int) {
	if code == http.StatusCreated {
		if flag, ok := rw.ctx.Value(upsertMarkerKey{}).(*bool); ok && *flag {
			code = http.StatusOK
		}
	}
	rw.ResponseWriter.WriteHeader(code)
}

var scimServerCache sync.Map // key: int64 sourceID -> scim.Server

// Expected URL: /api/scim/{providerName}/v2/
func Handle(ctx *app_context.APIContext) {
	const mountPrefix = "/api/scim/"
	// Endpoint Name
	providerName := ctx.Params("clientName")

	// Try to get the ScimClient thats been asked for
	sc, err := scim_service.GetSCIMClientByName(ctx, providerName)
	if err != nil {
		ctx.NotFound()
		return
	}

	tokenUser, err := user_model.GetUserByID(ctx, sc.TokenUserID)
	if err != nil {
		ctx.NotFound()
		return
	}

	// Is the tokenUser which requests /api/scim/{clientName} actually the tokenUser bound to the client with {clientName}?
	if tokenUser.Name != ctx.Doer().Name {
		// TODO Log this properly
		ctx.Status(http.StatusUnauthorized)
		return
	}

	server, serverErr := cachedScimServer(sc.ID, providerName)
	if serverErr != nil {
		log.Error("SCIM: failed to create server for provider %q: %v", providerName, serverErr)
		ctx.ServerError("cachedScimServer", err)
		return
	}

	// Strip /api/scim/{providerName} so the library sees /v2/...
	cloned := ctx.Req.Clone(ctx.Req.Context())
	cloned.URL.Path = strings.TrimPrefix(ctx.Req.URL.Path, mountPrefix+providerName)
	if ctx.Req.URL.RawPath != "" {
		cloned.URL.RawPath = strings.TrimPrefix(ctx.Req.URL.RawPath, mountPrefix+providerName)
	}

	// Inject an upsert marker into the context so Create() can signal
	// that an existing resource was found; the response writer uses it
	// to return 200 instead of the library's hardcoded 201.
	upsertFlag := new(bool)
	cloned = cloned.WithContext(context.WithValue(cloned.Context(), upsertMarkerKey{}, upsertFlag))

	rw := &scimResponseWriter{ResponseWriter: ctx.Resp, ctx: cloned.Context()}
	server.ServeHTTP(rw, cloned)
}

// cachedScimServer returns a cached scim.Server for the given source, building
// one on first access. The server config is immutable per source so caching is safe.
func cachedScimServer(sourceID int64, providerEncoded string) (scim.Server, error) {
	if cached, ok := scimServerCache.Load(sourceID); ok {
		return cached.(scim.Server), nil
	}
	server, err := newScimServer(sourceID, providerEncoded)
	if err != nil {
		return scim.Server{}, err
	}
	actual, _ := scimServerCache.LoadOrStore(sourceID, server)
	return actual.(scim.Server), nil
}

func newScimServer(sourceID int64, providerEncoded string) (scim.Server, error) {
	absBase := strings.TrimRight(setting.AppURL, "/") + "/api/scim/" + providerEncoded + "/v2"

	config := scim.ServiceProviderConfig{
		DocumentationURI: optional.NewString("https://docs.forgejo.org"),
		SupportFiltering: false,
		SupportPatch:     false,
		MaxResults:       200,
		AuthenticationSchemes: []scim.AuthenticationScheme{{
			DocumentationURI: optional.NewString("https://docs.forgejo.org"),
			Type:             scim.AuthenticationTypeOauthBearerToken,
			Name:             "OAuth Bearer Token",
			Description:      "Authentication via a static Bearer token configured per authentication source",
			SpecURI:          optional.NewString("http://www.rfc-editor.org/info/rfc6750"),
			Primary:          true,
		}},
	}

	return scim.NewServer(
		&scim.ServerArgs{
			ServiceProviderConfig: &config,
			ResourceTypes: []scim.ResourceType{
				{
					ID:               optional.NewString("User"),
					Name:             "User",
					Endpoint:         "/Users",
					Description:      optional.NewString("User Account"),
					Schema:           scim_module.UserSchema,
					SchemaExtensions: []scim.SchemaExtension{},
					Handler:          userResourceHandler{sourceID: sourceID},
				},
			},
		},
		scim.WithBaseURL(absBase),
	)
}

// if a token is being used for auth, we check that it contains the required scope
// if a token is not being used, reqToken will enforce other sign in methods
func requiredScopeLevel(ctx *app_context.APIContext) auth_model.AccessTokenScopeLevel {
	// use the http method to determine the access level
	requiredScopeLevel := auth_model.Read
	if ctx.Req.Method == "POST" || ctx.Req.Method == "PUT" || ctx.Req.Method == "PATCH" || ctx.Req.Method == "DELETE" {
		requiredScopeLevel = auth_model.Write
	}
	return requiredScopeLevel
}

func tokenRequiresScopes(requiredScopeCategories ...auth_model.AccessTokenScopeCategory) func(*app_context.APIContext) {
	apiv1_permissions_testhelpers.RecordSignature(apiv1_permissions.TokenRequiresScopes, requiredScopeCategories)
	return func(ctx *app_context.APIContext) {
		apiv1_permissions.TokenRequiresScopes(ctx, requiredScopeCategories, requiredScopeLevel(ctx))
	}
}

func checkPermission(check func(ctx apiv1_permissions.Context)) func(*app_context.APIContext) {
	apiv1_permissions_testhelpers.RecordSignature(check)
	return func(ctx *app_context.APIContext) {
		check(ctx)
	}
}

// Contexter middleware already checks token for user sign in process.
func reqToken() func(ctx *app_context.APIContext) {
	return checkPermission(apiv1_permissions.ReqToken)
}

func ClientRoutes() *web.Route {
	m := web.NewRoute()
	m.Use(shared.Middlewares()...)

	m.Any("/{clientName}/v2/*", reqToken(), tokenRequiresScopes(auth_model.AccessTokenScopeCategoryOrganization, auth_model.AccessTokenScopeCategoryUser), Handle)
	return m
}
