// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package eventsource

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestManagerConnectedUIDs(t *testing.T) {
	m := &Manager{
		messengers: make(map[int64]*Messenger),
		connection: make(chan struct{}, 1),
	}
	assert.Empty(t, m.ConnectedUIDs())

	ch1 := m.Register(1)
	ch2a := m.Register(2)
	ch2b := m.Register(2)
	assert.ElementsMatch(t, []int64{1, 2}, m.ConnectedUIDs())

	m.Unregister(2, ch2a)
	assert.ElementsMatch(t, []int64{1, 2}, m.ConnectedUIDs())

	m.Unregister(2, ch2b)
	m.Unregister(1, ch1)
	assert.Empty(t, m.ConnectedUIDs())
}
