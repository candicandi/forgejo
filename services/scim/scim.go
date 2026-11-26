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

func NewSCIMClient(opts *ClientOpts) *scim_model.Client {
	// TODO Validation here: is name url save?
	return &scim_model.Client{Name: opts.Name, IsActive: opts.IsActive}
}

func CreateSCIMClient(ctx context.Context, sc *scim_model.Client) error {
	return scim_model.CreateSCIMClient(ctx, sc)
}

func GetSCIMClientByID(ctx context.Context, id int64) (*scim_model.Client, error) {
	return scim_model.GetSCIMClientByID(ctx, id)
}

func ListSCIMClientsByOptions(ctx context.Context, opts *scim_model.FindSCIMClientsOptions) ([]*scim_model.Client, int64, error) {
	return scim_model.ListSCIMClientsByOptions(ctx, opts)
}

func UpdateSCIMClient(ctx context.Context, sc *scim_model.Client) error {
	return scim_model.UpdateSCIMClient(ctx, sc)
}

func DeleteSCIMClientByID(ctx context.Context, id int64) error {
	return scim_model.DeleteSCIMClientByID(ctx, id)
}
