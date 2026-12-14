// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package scim

import (
	"context"

	auth_model "forgejo.org/models/auth"
	"forgejo.org/models/db"
	scim_model "forgejo.org/models/scim"
	"forgejo.org/models/user"

	gouuid "github.com/google/uuid"
)

type ClientOpts struct {
	Name     string
	IsActive bool
}

// NewSCIMClient returns a valid client for insertion into the DB
func NewSCIMClient(opts *ClientOpts) (*scim_model.Client, error) {
	if err := user.IsUsableUsername(opts.Name); err != nil {
		return nil, err
	}
	sc := &scim_model.Client{Name: opts.Name, IsActive: opts.IsActive}
	return sc, nil
}

// CreateSCIMClient takes care of creating TokenUser and Token
func CreateSCIMClient(ctx context.Context, sc *scim_model.Client, token *auth_model.AccessToken) error {
	if token != nil {
		rand := gouuid.New().String()
		tokenUserName, err := user.NormalizeUserName(sc.Name + "-" + rand[:8])
		if err != nil {
			return err
		}
		sc.TokenUserName = tokenUserName
		token.Name = sc.Name
		token.ResourceAllRepos = true
		token.Scope = auth_model.AccessTokenScopeWriteOrganization + "," + auth_model.AccessTokenScopeWriteUser
		err = scim_model.CreateSCIMClientWithToken(ctx, sc, token)
		if err != nil {
			return err
		}
		return nil
	}
	return scim_model.CreateSCIMClient(ctx, sc)
}

func GetSCIMClientByID(ctx context.Context, id int64) (*scim_model.Client, error) {
	if id == 0 {
		return nil, db.ErrNotExist{}
	}
	return scim_model.GetSCIMClientByID(ctx, id)
}

func GetSCIMClientByName(ctx context.Context, name string) (*scim_model.Client, error) {
	if name == "" {
		return nil, db.ErrNameEmpty
	}
	return scim_model.GetSCIMClientByName(ctx, name)
}

func ListSCIMClientsByOptions(ctx context.Context, opts *scim_model.FindSCIMClientsOptions) ([]*scim_model.Client, int64, error) {
	return scim_model.ListSCIMClientsByOptions(ctx, opts)
}

func UpdateSCIMClient(ctx context.Context, sc *scim_model.Client, token *auth_model.AccessToken) error {
	var err error
	if err := user.IsUsableUsername(sc.Name); err != nil {
		return err
	}
	if token != nil {
		token.UID = sc.TokenUserID
		token.TokenLastEight = sc.TokenLastEight
		token.ID = sc.TokenID
		err = scim_model.UpdateSCIMClientAndToken(ctx, sc, token)
	} else {
		err = scim_model.UpdateSCIMClient(ctx, sc)
	}
	return err
}

func DeleteSCIMClient(ctx context.Context, sc *scim_model.Client) error {
	return scim_model.DeleteSCIMClient(ctx, sc)
}
