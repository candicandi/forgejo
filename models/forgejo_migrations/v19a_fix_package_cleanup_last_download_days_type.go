// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package forgejo_migrations

import (
	"code.forgejo.org/xorm/xorm"
)

func init() {
	registerMigration(&Migration{
		Description: "Fix [Keep|Remove]LastDownloadDays type in PackageCleanupRule",
		Upgrade:     fixKeepRemoveLastDownloadDaysInPackageCleanupRule,
	})
}

func fixKeepRemoveLastDownloadDaysInPackageCleanupRule(x *xorm.Engine) error {
	_, err := x.Exec("ALTER TABLE package_cleanup_rule RENAME COLUMN keep_last_download_days TO keep_last_download_days_tmp")
	if err != nil {
		return err
	}
	_, err = x.Exec("ALTER TABLE package_cleanup_rule ADD COLUMN keep_last_download_days integer")
	if err != nil {
		return err
	}
	_, err = x.Exec("UPDATE package_cleanup_rule SET keep_last_download_days = CAST(keep_last_download_days_tmp as integer)")
	if err != nil {
		return err
	}
	_, err = x.Exec("ALTER TABLE package_cleanup_rule DROP COLUMN keep_last_download_days_tmp")
	if err != nil {
		return err
	}

	_, err = x.Exec("ALTER TABLE package_cleanup_rule RENAME COLUMN remove_last_download_days TO remove_last_download_days_tmp")
	if err != nil {
		return err
	}
	_, err = x.Exec("ALTER TABLE package_cleanup_rule ADD COLUMN remove_last_download_days integer")
	if err != nil {
		return err
	}
	_, err = x.Exec("UPDATE package_cleanup_rule SET remove_last_download_days = CAST(remove_last_download_days_tmp as integer)")
	if err != nil {
		return err
	}
	_, err = x.Exec("ALTER TABLE package_cleanup_rule DROP COLUMN remove_last_download_days_tmp")
	return err
}
