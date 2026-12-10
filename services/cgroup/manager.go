// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package cgroup

import (
	"os"
	"path"

	"forgejo.org/modules/optional"
	"forgejo.org/modules/setting"

	"github.com/containerd/cgroups/v3/cgroup2"
)

var (
	GitProcManager *cgroup2.Manager
	GitProcPath    optional.Option[string]
)

func Init() error {
	if !setting.Cgroup.Enabled {
		return nil
	}

	currentCgroup, err := cgroup2.NestedGroupPath("")
	if err != nil {
		return err
	}

	initOpts := cgroup2.WithMountpoint(setting.Cgroup.FsMountpoint)
	rootManager, err := cgroup2.Load(currentCgroup, initOpts)
	if err != nil {
		return err
	}

	mainProcManager, err := rootManager.NewChild("forgejo", nil)
	if err != nil {
		return err
	}

	pid := os.Getpid()
	err = mainProcManager.AddProc(uint64(pid))
	if err != nil {
		return err
	}

	gitResources := &cgroup2.Resources{
		Pids: &cgroup2.Pids{Max: setting.Cgroup.PidLimit},
	}

	gitProcManager, err := rootManager.NewChild("git", gitResources)
	if err != nil {
		return err
	}

	GitProcManager = gitProcManager
	GitProcPath = optional.Some(path.Join(setting.Cgroup.FsMountpoint, currentCgroup, "git"))

	return err
}
