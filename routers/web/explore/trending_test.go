// Copyright 2025 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package explore

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTrendingScores(t *testing.T) {
	scores := trendingScores(
		map[int64]int64{1: 10, 2: 1},
		map[int64]int64{2: 5, 3: 3},
	)

	assert.Equal(t, int64(TrendingStarWeight*10), scores[1])
	assert.Equal(t, int64(TrendingStarWeight+5), scores[2])
	assert.Equal(t, int64(3), scores[3])
	assert.Equal(t, int64(0), scores[4])
}
