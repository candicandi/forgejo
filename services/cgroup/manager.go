// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package cgroup

import (
	"os"
	"path"
	"sync/atomic"

	"forgejo.org/modules/setting"
	"github.com/containerd/cgroups/v3/cgroup2"
)

var (
	RootManager    atomic.Pointer[cgroup2.Manager]
	GitProcManager atomic.Pointer[cgroup2.Manager]
	GitProcPath    string
)

func Init() error {
	if !setting.Cgroup.Enabled {
		return nil
	}

	currentCgroup, err := cgroup2.NestedGroupPath("")
	if err != nil {
		return err
	}

	rootManager, err := cgroup2.Load(currentCgroup)
	if err != nil {
		return err
	}

	RootManager.Store(rootManager)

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
		CPU:    &cgroup2.CPU{},
		Memory: &cgroup2.Memory{},
		Pids:   &cgroup2.Pids{Max: setting.Cgroup.PidLimit},
	}

	gitProcManager, err := rootManager.NewChild("git", gitResources)
	if err != nil {
		return err
	}

	GitProcManager.Store(gitProcManager)
	GitProcPath = path.Join("/sys/fs/cgroup", currentCgroup, "git")

	return err
}
