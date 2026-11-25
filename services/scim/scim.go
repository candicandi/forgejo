// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package scim

import (
	"context"

	scim_model "forgejo.org/models/scim"
)

func NewSCIMClient(name string) *scim_model.SCIMClient {
	// TODO Validation here
	return &scim_model.SCIMClient{Name: name}
}

func CreateSCIMClient(ctx context.Context, sc *scim_model.SCIMClient) error {
	return scim_model.CreateSCIMClient(ctx, sc)
}

func GetSCIMClientByID(ctx context.Context, id int64) (*scim_model.SCIMClient, error) {
	return scim_model.GetSCIMClientByID(ctx, id)
}

func ListSCIMClientsByOptions(ctx context.Context, opts *scim_model.FindSCIMClientsOptions) ([]*scim_model.SCIMClient, int64, error) {
	return scim_model.ListSCIMClientsByOptions(ctx, opts)
}

func UpdateSCIMClient(ctx context.Context, sc *scim_model.SCIMClient) error {
	return scim_model.UpdateSCIMClient(ctx, sc)
}

func DeleteSCIMClientByID(ctx context.Context, id int64) error {
	return scim_model.DeleteSCIMClientByID(ctx, id)
}
