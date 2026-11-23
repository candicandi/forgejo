// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package scim

import (
	"forgejo.org/models/db"
	"forgejo.org/modules/timeutil"
)

// TODO DB Model
// TODO index key?
// TODO Migration to add SCIMClient
// TODO Migration to add SCIMClient int64 to User

type SCIMClient struct {
	ID      int64              `xorm:"pk autoincr"`
	Name    string             `xorm:"varchar(255) unique"` // key should be lowercase
	Token   []byte             `xorm:"BLOB"`
	Created timeutil.TimeStamp `xorm:"created"`
	Updated timeutil.TimeStamp `xorm:"updated"`
}

func (s *SCIMClient) TableName() string {
	return "scim_client"
}

func init() {
	db.RegisterModel(new(SCIMClient))
}

// Create

// Read - Get

// Read - List

// Update

// Delete
