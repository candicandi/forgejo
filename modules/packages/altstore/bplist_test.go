// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package altstore

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExpandedBinaryPlistSize(t *testing.T) {
	arrayChain := func(length, width int) []byte {
		objects := make([][]byte, 0, length+1)
		for i := range length {
			refs := make([]byte, width)
			for j := range refs {
				refs[j] = byte(i + 1)
			}
			objects = append(objects, binaryPlistObject(binaryPlistArray, width, refs))
		}
		objects = append(objects, binaryPlistObject(binaryPlistASCIIString, 1, []byte("a")))
		return createBinaryPlist(0, objects...)
	}

	t.Run("Valid", func(t *testing.T) {
		size, err := expandedBinaryPlistSize(encodeBinaryPlist(map[string]any{"a": []any{"bc", "bc"}, "d": true, "é": "ü"}))
		require.NoError(t, err)
		assert.EqualValues(t, 1+(1+1)+(1+1)+(1+2)+(1+(1+2)*2)+1+(1+2), size)
	})

	t.Run("ExpansionTooLarge", func(t *testing.T) {
		data := arrayChain(127, 3)
		assert.Less(t, len(data), 1<<10)

		size, err := expandedBinaryPlistSize(data)
		require.NoError(t, err)
		assert.Greater(t, size, uint64(maxPlistSize))
	})

	t.Run("Invalid", func(t *testing.T) {
		withTrailerByte := func(index int, value byte) []byte {
			data := encodeBinaryPlist(map[string]any{"a": "b"})
			data[len(data)-binaryPlistTrailerSize+index] = value
			return data
		}

		numObjectsBeyondOffsetTable := createBinaryPlist(199, binaryPlistObject(binaryPlistASCIIString, 1, []byte("a")))
		numObjectsBeyondOffsetTable[len(numObjectsBeyondOffsetTable)-binaryPlistTrailerSize+15] = 200
		objectOffsetOutOfRange := createBinaryPlist(0, binaryPlistObject(binaryPlistASCIIString, 1, []byte("a")))
		objectOffsetOutOfRange[10], objectOffsetOutOfRange[11] = 0xff, 0xff

		cases := map[string][]byte{
			"Truncated":                   []byte(binaryPlistMagic),
			"InvalidOffsetSize":           withTrailerByte(6, 0),
			"InvalidRefSize":              withTrailerByte(7, 9),
			"NumObjectsBeyondOffsetTable": numObjectsBeyondOffsetTable,
			"TableOffsetOutOfRange":       withTrailerByte(31, 0xff),
			"RootOutOfRange":              createBinaryPlist(1, binaryPlistObject(binaryPlistASCIIString, 1, []byte("a"))),
			"ObjectOffsetOutOfRange":      objectOffsetOutOfRange,
			"RefOutOfRange":               createBinaryPlist(0, binaryPlistObject(binaryPlistArray, 1, []byte{1})),
			"RefsOutOfBounds":             createBinaryPlist(0, binaryPlistObject(binaryPlistArray, 5, []byte{0})),
			"TruncatedCount":              createBinaryPlist(0, []byte{binaryPlistArray<<4 | 0xf}),
			"InvalidCountSize":            createBinaryPlist(0, []byte{binaryPlistArray<<4 | 0xf, 0x14}, make([]byte, 16)),
			"Cycle":                       createBinaryPlist(0, binaryPlistObject(binaryPlistArray, 1, []byte{0})),
			"TooDeep":                     arrayChain(maxBinaryPlistDepth, 1),
		}
		for name, data := range cases {
			t.Run(name, func(t *testing.T) {
				_, err := expandedBinaryPlistSize(data)
				require.ErrorIs(t, err, errInvalidBinaryPlist)
			})
		}
	})
}
