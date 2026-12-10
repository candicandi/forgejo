// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package altstore

import (
	"bufio"
	"bytes"
	"debug/macho"
	"encoding/binary"
	"io"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type countingReaderAt struct {
	r io.ReaderAt
	n int
}

func (c *countingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.r.ReadAt(p, off)
	c.n += n
	return n, err
}

func TestReadEntitlements(t *testing.T) {
	entitlements := createXMLPlist(t, map[string]any{"keychain-access-groups": []string{"TEAM.*"}})
	signature := createCodeSignature(entitlements)
	header := func(ncmds, sizeofcmds uint32) []byte {
		return encodeUint32s(binary.LittleEndian, macho.Magic64, uint32(macho.CpuArm64), 0, uint32(macho.TypeExec), ncmds, sizeofcmds, 0, 0)
	}
	codeSignatureCommand := func(offset, size uint32) []byte {
		return encodeUint32s(binary.LittleEndian, uint32(loadCmdCodeSignature), 16, offset, size)
	}

	t.Run("Valid", func(t *testing.T) {
		cases := []struct {
			name     string
			data     []byte
			expected []byte
		}{
			{name: "Thin", data: createThinMachO(signature), expected: entitlements},
			{name: "ThinWithoutCodeSignature", data: createThinMachO(nil)},
			{name: "ThinWithEmptyEntitlements", data: createThinMachO(createCodeSignature(nil))},
			{name: "ThinWithoutEntitlementsSlot", data: createThinMachO(encodeUint32s(binary.BigEndian, csMagicEmbeddedSignature, 12, 0))},
			{name: "ShortCodeSignatureCommand", data: append(header(1, 8), encodeUint32s(binary.LittleEndian, uint32(loadCmdCodeSignature), 8)...)},
			{name: "Thin32BitBigEndian", data: append(encodeUint32s(binary.BigEndian,
				macho.Magic32, uint32(macho.CpuPpc), 0, uint32(macho.TypeExec), 1, 16, 0,
				uint32(loadCmdCodeSignature), 16, 44, uint32(len(signature)),
			), signature...), expected: entitlements},
			{name: "Fat", data: createFatMachO(createThinMachO(nil), createThinMachO(createCodeSignature(nil)), createThinMachO(signature)), expected: entitlements},
			{name: "FatWithoutEntitlements", data: createFatMachO(createThinMachO(nil), createThinMachO(createCodeSignature(nil)))},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				data, err := readEntitlements(&forwardReaderAt{r: bufio.NewReader(bytes.NewReader(c.data))}, int64(len(c.data)))
				require.NoError(t, err)
				assert.Equal(t, c.expected, data)
			})
		}
	})

	t.Run("LargeCodeSignature", func(t *testing.T) {
		data := createThinMachO(slices.Concat(signature, make([]byte, 1<<20)))
		r := &countingReaderAt{r: bytes.NewReader(data)}

		entitlementsData, err := readEntitlements(r, int64(len(data)))
		require.NoError(t, err)
		assert.Equal(t, entitlements, entitlementsData)
		assert.Less(t, r.n, 1<<10)
	})

	t.Run("Invalid", func(t *testing.T) {
		cases := []struct {
			name     string
			data     []byte
			expected string
		}{
			{name: "Empty", data: []byte{}, expected: "EOF"},
			{name: "UnknownMagicNumber", data: []byte("\x7fELF\x02\x01\x01\x00"), expected: "unknown magic number"},
			{name: "TooManyArchitectures", data: encodeUint32s(binary.BigEndian, macho.MagicFat, maxFatArches+1), expected: "too many architectures"},
			{name: "TruncatedFatHeader", data: encodeUint32s(binary.BigEndian, macho.MagicFat, 1, uint32(macho.CpuArm64)), expected: "unexpected EOF"},
			{name: "ArchitectureOutOfBounds", data: encodeUint32s(binary.BigEndian, macho.MagicFat, 1, uint32(macho.CpuArm64), 0, 1000, 32, 0), expected: "EOF"},
			{name: "ArchitecturesOutOfOrder", data: slices.Concat(encodeUint32s(binary.BigEndian, macho.MagicFat, 2,
				uint32(macho.CpuArm64), 0, 80, 32, 0,
				uint32(macho.CpuArm64), 0, 48, 32, 0,
			), header(0, 0), header(0, 0)), expected: "parts are not in file order"},
			{name: "TruncatedHeader", data: header(0, 0)[:20], expected: "unexpected EOF"},
			{name: "LoadCommandsTooLarge", data: header(1, maxLoadCommandsSize+1), expected: "load commands are too large"},
			{name: "LoadCommandsOutOfBounds", data: header(1, 16), expected: "EOF"},
			{name: "TruncatedLoadCommands", data: append(header(2, 16), codeSignatureCommand(48, 0)...), expected: "load commands are truncated"},
			{name: "InvalidLoadCommandSize", data: append(header(1, 16), encodeUint32s(binary.LittleEndian, uint32(macho.LoadCmdSegment64), 4, 0, 0)...), expected: "load command 0x19 has an invalid size"},
			{name: "LoadCommandSizeBeyondCommands", data: append(header(1, 16), encodeUint32s(binary.LittleEndian, uint32(loadCmdCodeSignature), 0x100, 48, 0)...), expected: "load command 0x1d has an invalid size"},
			{name: "CodeSignatureOutOfBounds", data: slices.Concat(header(1, 16), codeSignatureCommand(48, uint32(len(signature))+1), signature), expected: errInvalidCodeSignature.Error()},
			{name: "CodeSignatureOutsideSlice", data: createFatMachO(createThinMachO(signature)[:60], createThinMachO(signature)), expected: errInvalidCodeSignature.Error()},
			{name: "InvalidCodeSignatureMagic", data: createThinMachO(encodeUint32s(binary.BigEndian, csMagicEmbeddedEntitlements, 12, 0)), expected: errInvalidCodeSignature.Error()},
			{name: "TooManyCodeSignatureSlots", data: createThinMachO(encodeUint32s(binary.BigEndian, csMagicEmbeddedSignature, 12, maxCodeSignatureSlots+1)), expected: "too many code signature slots"},
			{name: "TruncatedSuperBlobIndex", data: createThinMachO(encodeUint32s(binary.BigEndian, csMagicEmbeddedSignature, 20, 2, 0, 20)), expected: errInvalidCodeSignature.Error()},
			{name: "EntitlementsOutOfBounds", data: createThinMachO(encodeUint32s(binary.BigEndian, csMagicEmbeddedSignature, 20, 1, csSlotEntitlements, 1000)), expected: errInvalidCodeSignature.Error()},
			{name: "InvalidEntitlementsMagic", data: createThinMachO(encodeUint32s(binary.BigEndian, csMagicEmbeddedSignature, 28, 1, csSlotEntitlements, 20, csMagicEmbeddedSignature, 8)), expected: errInvalidCodeSignature.Error()},
			{name: "InvalidEntitlementsLength", data: createThinMachO(encodeUint32s(binary.BigEndian, csMagicEmbeddedSignature, 28, 1, csSlotEntitlements, 20, csMagicEmbeddedEntitlements, 4)), expected: errInvalidCodeSignature.Error()},
			{name: "EntitlementsTooLong", data: createThinMachO(encodeUint32s(binary.BigEndian, csMagicEmbeddedSignature, 28, 1, csSlotEntitlements, 20, csMagicEmbeddedEntitlements, 0xffffffff)), expected: errInvalidCodeSignature.Error()},
			{name: "EntitlementsTooLarge", data: createThinMachO(createCodeSignature(make([]byte, maxPlistSize+1))), expected: "entitlements are too large"},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				data, err := readEntitlements(&forwardReaderAt{r: bufio.NewReader(bytes.NewReader(c.data))}, int64(len(c.data)))
				assert.Nil(t, data)
				require.ErrorContains(t, err, c.expected)
			})
		}
	})
}
