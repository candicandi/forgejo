// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package forgejo_migrations

import (
	"fmt"

	"code.forgejo.org/xorm/xorm"
)

func init() {
	registerMigration(&Migration{
		Description: "Add external_links to repository.",
		Upgrade:     addRepositoryExternalLinks,
	})
}

func addRepositoryExternalLinks(x *xorm.Engine) error {
	type Repository struct {
		ExternalLinks string `xorm:"TEXT JSON"`
	}

	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(Repository))
	if err != nil {
		return fmt.Errorf("SyncWithOptions: %w", err)
	}
	return nil
}
