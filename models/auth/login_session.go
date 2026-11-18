// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package auth

import (
	"context"

	"forgejo.org/models/db"
	"forgejo.org/modules/timeutil"
	"forgejo.org/modules/util"

	"xorm.io/builder"
)

// LoginSession is the metadata of a web session in which a user is signed in.
// The session itself lives in the configured session provider, this table only
// allows to list the sessions of a user and to revoke them.
type LoginSession struct {
	ID          int64              `xorm:"pk autoincr"`
	UserID      int64              `xorm:"INDEX NOT NULL"`
	SessionID   string             `xorm:"VARCHAR(64) UNIQUE NOT NULL"`
	IPAddress   string             `xorm:"VARCHAR(64)"`
	UserAgent   string             `xorm:"VARCHAR(255)"`
	CreatedUnix timeutil.TimeStamp `xorm:"created"`
}

func init() {
	db.RegisterModel(new(LoginSession))
}

// CreateLoginSession records that the user is signed in with the given session.
func CreateLoginSession(ctx context.Context, userID int64, sessionID, ipAddress, userAgent string) error {
	return db.Insert(ctx, &LoginSession{
		UserID:    userID,
		SessionID: sessionID,
		IPAddress: util.TruncateRunes(ipAddress, 64),
		UserAgent: util.TruncateRunes(userAgent, 255),
	})
}

// GetUserLoginSessions returns the login sessions of the user, most recent first.
func GetUserLoginSessions(ctx context.Context, userID int64) ([]*LoginSession, error) {
	sessions := make([]*LoginSession, 0, 5)
	return sessions, db.GetEngine(ctx).Where("user_id = ?", userID).Desc("id").Find(&sessions)
}

// GetUserLoginSession returns the login session with the given ID if it belongs to the user.
func GetUserLoginSession(ctx context.Context, userID, id int64) (*LoginSession, bool, error) {
	return db.Get[LoginSession](ctx, builder.Eq{"id": id, "user_id": userID})
}

// DeleteLoginSession deletes the login session with the given ID.
func DeleteLoginSession(ctx context.Context, id int64) error {
	_, err := db.GetEngine(ctx).Where(builder.Eq{"id": id}).Delete(&LoginSession{})
	return err
}

// DeleteLoginSessionBySessionID deletes the login session that belongs to the given session ID.
func DeleteLoginSessionBySessionID(ctx context.Context, sessionID string) error {
	_, err := db.GetEngine(ctx).Where(builder.Eq{"session_id": sessionID}).Delete(&LoginSession{})
	return err
}
