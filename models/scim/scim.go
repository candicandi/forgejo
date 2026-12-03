// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package scim

import (
	"context"
	"fmt"

	auth_model "forgejo.org/models/auth"
	"forgejo.org/models/db"
	"forgejo.org/models/user"
	"forgejo.org/modules/optional"
	"forgejo.org/modules/structs"
	"forgejo.org/modules/timeutil"
	"forgejo.org/modules/util"

	"xorm.io/builder"
)

type ClientServiceConsumer struct {
	ID             int64  `xorm:"pk autoincr"`
	Name           string `xorm:"varchar(255) unique"`
	TokenID        int64
	TokenUserName  string
	TokenUserID    int64
	TokenLastEight string
	IsActive       bool               `xorm:"NOT NULL DEFAULT false"`
	CreatedUnix    timeutil.TimeStamp `xorm:"created"`
	UpdatedUnix    timeutil.TimeStamp `xorm:"updated"`
}

func init() {
	db.RegisterModel(new(ClientServiceConsumer))
}

// ErrSourceAlreadyExist represents a "SourceAlreadyExist" kind of error.
type ErrSCIMClientAlreadyExist struct {
	Name string
}

// IsErrSourceAlreadyExist checks if an error is a ErrSourceAlreadyExist.
func IsErrSCIMClientAlreadyExist(err error) bool {
	_, ok := err.(ErrSCIMClientAlreadyExist)
	return ok
}

func (err ErrSCIMClientAlreadyExist) Error() string {
	return fmt.Sprintf("SCIMClient already exists [name: %s]", err.Name)
}

// Unwrap unwraps this as a ErrExist err
func (err ErrSCIMClientAlreadyExist) Unwrap() error {
	return util.ErrAlreadyExist
}

type FindSCIMClientsOptions struct {
	db.ListOptions
	IsActive optional.Option[bool]
}

func (opts FindSCIMClientsOptions) ToConds() builder.Cond {
	conds := builder.NewCond()
	if has, value := opts.IsActive.Get(); has {
		conds = conds.And(builder.Eq{"is_active": value})
	}
	return conds
}

// CreateSCIMClient creates a new SCIMClient in DB, expects a valid SCIMClient which is generated in the respective service function
func CreateSCIMClient(ctx context.Context, sc *ClientServiceConsumer) error {
	has, err := db.GetEngine(ctx).Where("name=?", sc.Name).Exist(new(ClientServiceConsumer))
	if err != nil {
		return err
	} else if has {
		return ErrSCIMClientAlreadyExist{sc.Name}
	}
	_, err = db.GetEngine(ctx).Insert(sc)
	if err != nil {
		return err
	}
	if !sc.IsActive {
		return nil
	}
	return nil
}

func CreateSCIMClientWithToken(ctx context.Context, sc *ClientServiceConsumer) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		tokenUser := &user.User{
			Name:          sc.TokenUserName,
			Email:         sc.TokenUserName + "@" + sc.Name + ".com",
			Type:          user.UserTypeBot,
			ProhibitLogin: true,
			Visibility:    structs.VisibleTypePrivate,
		}
		if err := user.AdminCreateUser(ctx, tokenUser); err != nil {
			return err
		}

		token := &auth_model.AccessToken{
			UID:              tokenUser.ID,
			Name:             sc.Name,
			Scope:            auth_model.AccessTokenScopeWriteOrganization + "," + auth_model.AccessTokenScopeWriteUser,
			ResourceAllRepos: true,
		}
		if err := auth_model.NewAccessToken(ctx, token); err != nil {
			return err
		}

		sc.TokenLastEight = token.TokenLastEight
		sc.TokenUserID = token.UID
		return CreateSCIMClient(ctx, sc)
	})
}

// GetSCIMClientByID gets a single SCIMClient by its ID
func GetSCIMClientByID(ctx context.Context, id int64) (sc *ClientServiceConsumer, err error) {
	sc, has, err := db.GetByID[ClientServiceConsumer](ctx, id)
	if err != nil {
		return nil, err
	} else if !has {
		return nil, db.ErrNotExist{Resource: "SCIMClient", ID: id}
	}
	return sc, nil
}

// ListSCIMClientsByOptions lists existing SCIMClients
func ListSCIMClientsByOptions(ctx context.Context, opts *FindSCIMClientsOptions) (scs []*ClientServiceConsumer, total int64, err error) {
	scs, total, err = db.FindAndCount[ClientServiceConsumer](ctx, opts)
	if err != nil {
		return nil, 0, err
	}
	return scs, total, nil
}

// UpdateSCIMClient updates the following properties: Name, IsActive and Token
func UpdateSCIMClient(ctx context.Context, sc *ClientServiceConsumer) error {
	_, err := db.GetEngine(ctx).ID(sc.ID).Cols(
		"name",
		"is_active",
		"token",
	).Update(sc)
	return err
}

// DeleteSCIMClientByID deletes a SCIMClient by ID.
func DeleteSCIMClientByID(ctx context.Context, id int64) error {
	if _, err := db.GetEngine(ctx).ID(id).Delete(new(ClientServiceConsumer)); err != nil {
		return err
	}
	return nil
}
