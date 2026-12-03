// Copyright 2025 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package forgejo_migrations

import (
	"context"
	"fmt"

	"forgejo.org/models/db"
	"forgejo.org/modules/json"
	"forgejo.org/modules/optional"

	"code.forgejo.org/xorm/xorm"
	"xorm.io/builder"
)

type Type int

const TypePullRequests Type = 3 // 10 PRs

type RepoUnit struct {
	ID     int64                   `xorm:"pk"`
	Type   Type                    `xorm:"INDEX(s)"`
	Config optional.Option[string] `xorm:"TEXT"`
}

type (
	MergeStyle  string
	UpdateStyle string
)

type PullRequestsConfig struct {
	IgnoreWhitespaceConflicts     bool
	AllowMerge                    bool
	AllowRebase                   bool
	AllowRebaseMerge              bool
	AllowSquash                   bool
	AllowFastForwardOnly          bool
	AllowManualMerge              bool
	AutodetectManualMerge         bool
	AllowRebaseUpdate             bool
	DefaultDeleteBranchAfterMerge bool
	DefaultMergeStyle             MergeStyle
	DefaultUpdateStyle            UpdateStyle
	DefaultAllowMaintainerEdit    bool
	AllowScheduleAutoMerge        bool
}

func init() {
	registerMigration(&Migration{
		Description: "Add AllowScheduleAutoMerge=true field to the repository pull request unit ",
		Upgrade:     addAllowScheduleAutoMerge,
	})
}

func addAllowScheduleAutoMerge(x *xorm.Engine) error {
	return db.Iterate(
		db.DefaultContext,
		builder.Eq{"type": TypePullRequests},
		func(ctx context.Context, unit *RepoUnit) error {
			has, config := unit.Config.Get()
			if !has {
				config = "{}"
			}
			var prConfig PullRequestsConfig
			if err := json.Unmarshal([]byte(config), &prConfig); err != nil {
				return err
			}

			prConfig.AllowScheduleAutoMerge = true

			configBytes, err := json.Marshal(prConfig)
			if err != nil {
				return fmt.Errorf("failed to convert PullRequestsConfig config to JSON: %w", err)
			}
			r, err := db.GetEngine(ctx).
				ID(unit.ID).
				Cols("config").
				Update(&RepoUnit{Config: optional.Some(string(configBytes))})
			if err != nil {
				return err
			} else if r != 1 {
				return fmt.Errorf("UPDATE expected to affect 1 row, but was %d", r)
			}
			return nil
		},
	)
}
