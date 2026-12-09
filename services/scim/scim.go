// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package scim

import (
	"context"

	auth_model "forgejo.org/models/auth"
	scim_model "forgejo.org/models/scim"
	"forgejo.org/models/user"
	"forgejo.org/modules/util"
)

type ClientOpts struct {
	Name     string
	IsActive bool
}

// NewSCIMClient returns a valid client for insertion into the DB
func NewSCIMClient(opts *ClientOpts) (*scim_model.ClientServiceConsumer, error) {
	// TODO Validate name to not be empty
	name, err := user.NormalizeUserName(opts.Name)
	if err != nil {
		return nil, err
	}
	sc := &scim_model.ClientServiceConsumer{Name: name, IsActive: opts.IsActive}
	return sc, nil
}

// CreateSCIMClient takes care of creating TokenUser and Token
func CreateSCIMClient(ctx context.Context, sc *scim_model.ClientServiceConsumer, token *auth_model.AccessToken) error {
	if token != nil {
		rand := util.CryptoRandomString(8)
		tokenUserName, err := user.NormalizeUserName(sc.Name + rand)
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

func GetSCIMClientByID(ctx context.Context, id int64) (*scim_model.ClientServiceConsumer, error) {
	return scim_model.GetSCIMClientByID(ctx, id)
}

func GetSCIMClientByName(ctx context.Context, name string) (*scim_model.ClientServiceConsumer, error) {
	// TODO validate name not empty
	// TODO validate name is safe
	return scim_model.GetSCIMClientByName(ctx, name)
}

func ListSCIMClientsByOptions(ctx context.Context, opts *scim_model.FindSCIMClientsOptions) ([]*scim_model.ClientServiceConsumer, int64, error) {
	return scim_model.ListSCIMClientsByOptions(ctx, opts)
}

func UpdateSCIMClient(ctx context.Context, sc *scim_model.ClientServiceConsumer, token *auth_model.AccessToken) error {
	var err error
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

func DeleteSCIMClient(ctx context.Context, sc *scim_model.ClientServiceConsumer) error {
	return scim_model.DeleteSCIMClient(ctx, sc)
}
