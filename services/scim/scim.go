// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package scim

import (
	"context"

	scim_model "forgejo.org/models/scim"
)

type ClientOpts struct {
	Name     string
	IsActive bool
}

// TODO Token Creation
// 1. Check if user with name SCIMClientAccessTokenCreator exists
// 2. if not, create it so that
// 	- the user type is ... bot?: UserTypeBot
// 	- login is not possible: ProhibitLogin true
//	- the user is hidden: Visibility: structs.VisibleTypePrivate
//	- the user is restricted? Maybe not
// 3. with existing user, create a token, so
//  - scope is limited to write:user, write:org

func NewSCIMClient(opts *ClientOpts) *scim_model.Client {
	// TODO Validation here: is name url save?
	return &scim_model.Client{Name: opts.Name, IsActive: opts.IsActive}
}

func CreateSCIMClient(ctx context.Context, sc *scim_model.Client) error {
	return scim_model.CreateSCIMClient(ctx, sc)
}

func GetSCIMClientByID(ctx context.Context, id int64) (*scim_model.ClientServiceConsumer, error) {
	return scim_model.GetSCIMClientByID(ctx, id)
}

func ListSCIMClientsByOptions(ctx context.Context, opts *scim_model.FindSCIMClientsOptions) ([]*scim_model.ClientServiceConsumer, int64, error) {
	return scim_model.ListSCIMClientsByOptions(ctx, opts)
}

func UpdateSCIMClient(ctx context.Context, sc *scim_model.ClientServiceConsumer) error {
	return scim_model.UpdateSCIMClient(ctx, sc)
}

func DeleteSCIMClientByID(ctx context.Context, id int64) error {
	// TODO delete user and token as well
	return scim_model.DeleteSCIMClientByID(ctx, id)
}
