// Copyright 2022 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package filebuffer

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFileBackedBuffer(t *testing.T) {
	cases := []struct {
		MaxMemorySize int
		Data          string
	}{
		{5, "test"},
		{5, "testtest"},
	}

	for _, c := range cases {
		buf, err := CreateFromReader(strings.NewReader(c.Data), c.MaxMemorySize)
		require.NoError(t, err)

		assert.EqualValues(t, len(c.Data), buf.Size())

		data, err := io.ReadAll(buf)
		require.NoError(t, err)
		assert.Equal(t, c.Data, string(data))

		require.NoError(t, buf.Close())
	}
}

func TestCreateFromReaderRemovesTempFileOnError(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("TMPDIR", tmpDir)

	readErr := errors.New("read failed")
	buf, err := CreateFromReader(io.MultiReader(strings.NewReader("testtest"), iotest.ErrReader(readErr)), 5)
	require.ErrorIs(t, err, readErr)
	assert.Nil(t, buf)

	entries, err := os.ReadDir(tmpDir)
	require.NoError(t, err)
	assert.Empty(t, entries)
}
