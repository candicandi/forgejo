// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package security

import (
	"net/http"

	auth_model "forgejo.org/models/auth"
	"forgejo.org/modules/log"
	"forgejo.org/modules/setting"
	"forgejo.org/services/context"
)

// discardResponseWriter drops everything that is written to it.
type discardResponseWriter struct{ header http.Header }

func (w discardResponseWriter) Header() http.Header         { return w.header }
func (w discardResponseWriter) Write(b []byte) (int, error) { return len(b), nil }
func (w discardResponseWriter) WriteHeader(int)             {}

// isSessionActive returns whether the session with the given ID still exists and belongs to the doer.
func isSessionActive(ctx *context.Context, sessionID string) bool {
	s, err := ctx.Session.Read(sessionID)
	if err != nil {
		log.Error("Unable to read session: %v", err)
		return true
	}
	uid, _ := s.Get("uid").(int64)
	return uid == ctx.Doer.ID
}

// destroySession removes the session with the given ID from the session provider.
// The session manager destroys the session whose ID is in the cookie of the request,
// the request is therefore faked and the response discarded to leave the current session untouched.
func destroySession(ctx *context.Context, sessionID string) error {
	req := &http.Request{Header: http.Header{}}
	req.AddCookie(&http.Cookie{Name: setting.SessionConfig.CookieName, Value: sessionID})
	return ctx.Session.Destroy(discardResponseWriter{header: http.Header{}}, req)
}

// loginSession is a login session of the doer as shown on the security settings page.
type loginSession struct {
	*auth_model.LoginSession
	IsCurrent bool
}

// loadLoginSessions loads the sessions in which the doer is signed in.
func loadLoginSessions(ctx *context.Context) error {
	sessions, err := auth_model.GetUserLoginSessions(ctx, ctx.Doer.ID)
	if err != nil {
		return err
	}

	currentSessionID := ctx.Session.ID()
	loginSessions := make([]*loginSession, 0, len(sessions))
	for _, s := range sessions {
		isCurrent := s.SessionID == currentSessionID
		if !isCurrent && !isSessionActive(ctx, s.SessionID) {
			// The session has expired or was removed, so there is nothing left to show or to revoke.
			if err := auth_model.DeleteLoginSession(ctx, s.ID); err != nil {
				return err
			}
			continue
		}
		loginSessions = append(loginSessions, &loginSession{LoginSession: s, IsCurrent: isCurrent})
	}
	ctx.Data["LoginSessions"] = loginSessions
	return nil
}

// revokeLoginSessions signs the user out of the given sessions.
func revokeLoginSessions(ctx *context.Context, sessions ...*auth_model.LoginSession) error {
	for _, s := range sessions {
		if err := destroySession(ctx, s.SessionID); err != nil {
			return err
		}
		if err := auth_model.DeleteLoginSession(ctx, s.ID); err != nil {
			return err
		}
	}
	return nil
}

// RevokeSession revokes one of the sessions of the doer.
func RevokeSession(ctx *context.Context) {
	s, has, err := auth_model.GetUserLoginSession(ctx, ctx.Doer.ID, ctx.FormInt64("id"))
	if err != nil {
		ctx.ServerError("GetUserLoginSession", err)
		return
	}

	switch {
	case !has:
		ctx.Flash.Error(ctx.Tr("settings.session_not_found"))
	case s.SessionID == ctx.Session.ID():
		ctx.Flash.Error(ctx.Tr("settings.session_revoke_current"))
	default:
		if err := revokeLoginSessions(ctx, s); err != nil {
			ctx.ServerError("RevokeSession", err)
			return
		}
		ctx.Flash.Success(ctx.Tr("settings.session_revoked"))
	}

	ctx.JSONRedirect(setting.AppSubURL + "/user/settings/security")
}

// RevokeOtherSessions revokes all sessions of the doer except the current one.
func RevokeOtherSessions(ctx *context.Context) {
	sessions, err := auth_model.GetUserLoginSessions(ctx, ctx.Doer.ID)
	if err != nil {
		ctx.ServerError("GetUserLoginSessions", err)
		return
	}

	currentSessionID := ctx.Session.ID()
	others := make([]*auth_model.LoginSession, 0, len(sessions))
	for _, s := range sessions {
		if s.SessionID != currentSessionID {
			others = append(others, s)
		}
	}

	if err := revokeLoginSessions(ctx, others...); err != nil {
		ctx.ServerError("RevokeOtherSessions", err)
		return
	}

	ctx.Flash.Success(ctx.Tr("settings.sessions_revoked_others"))
	ctx.JSONRedirect(setting.AppSubURL + "/user/settings/security")
}
