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
	Name           string `xorm:"index varchar(255) unique"`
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

func CreateSCIMClientWithToken(ctx context.Context, sc *ClientServiceConsumer, token *auth_model.AccessToken) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		tokenUser := &user.User{
			Name:          sc.TokenUserName,
			Email:         sc.TokenUserName + "@" + sc.Name + ".com",
			Type:          user.UserTypeBot,
			ProhibitLogin: false,
			IsRestricted:  true,
			Visibility:    structs.VisibleTypePrivate,
		}
		if err := user.AdminCreateUser(ctx, tokenUser); err != nil {
			return err
		}

		token.UID = tokenUser.ID
		if err := auth_model.NewAccessToken(ctx, token); err != nil {
			return err
		}

		sc.TokenLastEight = token.TokenLastEight
		sc.TokenUserID = tokenUser.ID
		sc.TokenID = token.ID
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

// GetSCIMClientByID gets a single SCIMClient by its ID
func GetSCIMClientByName(ctx context.Context, name string) (sc *ClientServiceConsumer, err error) {
	// adding Type: UserTypeIndividual is a noop because it is zero and discarded
	sc = &ClientServiceConsumer{Name: name}
	has, err := db.GetEngine(ctx).Get(sc)
	if err != nil {
		return nil, err
	} else if !has {
		return nil, db.ErrNotExist{Resource: "SCIMClient", ID: 0}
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

// UpdateSCIMClient updates the following properties: Name and IsActive
func UpdateSCIMClient(ctx context.Context, sc *ClientServiceConsumer) error {
	_, err := db.GetEngine(ctx).ID(sc.ID).Cols(
		"name",
		"is_active",
	).Update(sc)
	return err
}

// UpdateSCIMClient updates the following properties: Name, IsActive and Token
func UpdateSCIMClientAndToken(ctx context.Context, sc *ClientServiceConsumer, token *auth_model.AccessToken) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		t, err := auth_model.RegenerateAccessTokenByID(ctx, token.ID, token.UID)
		if err != nil {
			return err
		}
		sc.TokenLastEight = t.TokenLastEight
		sc.TokenID = t.ID
		token.Token = t.Token
		token.UID = t.UID
		token.ID = t.ID
		token.TokenLastEight = t.TokenLastEight
		_, err = db.GetEngine(ctx).ID(sc.ID).Cols(
			"name",
			"is_active",
			"token_last_eight",
			"token_id",
		).Update(sc)
		return err
	})
}

// DeleteSCIMClient deletes a SCIMClient along with its user and access token
func DeleteSCIMClient(ctx context.Context, sc *ClientServiceConsumer) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		if _, err := db.GetEngine(ctx).ID(sc.ID).Delete(new(ClientServiceConsumer)); err != nil {
			return err
		}
		if sc.TokenID != 0 {
			if _, err := db.GetEngine(ctx).ID(sc.TokenUserID).Delete(new(user.User)); err != nil {
				return err
			}
			c, err := db.GetEngine(ctx).ID(sc.TokenID).Delete(&auth_model.AccessToken{
				UID: sc.TokenUserID,
			})
			if err != nil {
				return err
			} else if c != 1 {
				return auth_model.ErrAccessTokenNotExist{}
			}
		}
		return nil
	})
}
