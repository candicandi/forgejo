// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package altstore

import (
	"bufio"
	"debug/macho"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	loadCmdCodeSignature macho.LoadCmd = 0x1d

	csMagicEmbeddedSignature    = 0xfade0cc0
	csMagicEmbeddedEntitlements = 0xfade7171
	csSlotEntitlements          = 5

	maxFatArches          = 16
	maxLoadCommandsSize   = 1 << 20
	maxCodeSignatureSlots = 64
)

var errInvalidCodeSignature = errors.New("invalid code signature")

type forwardReaderAt struct {
	r      *bufio.Reader
	offset int64
}

func (f *forwardReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if off < f.offset {
		return 0, errors.New("parts are not in file order")
	}
	n, err := io.CopyN(io.Discard, f.r, off-f.offset)
	f.offset += n
	if err != nil {
		return 0, err
	}
	if len(p) <= f.r.Size() {
		data, err := f.r.Peek(len(p))
		return copy(p, data), err
	}
	read, err := io.ReadFull(f.r, p)
	f.offset += int64(read)
	return read, err
}

func readEntitlements(r io.ReaderAt, size int64) ([]byte, error) {
	var fat struct {
		Magic  uint32
		NArchs uint32
	}
	if err := binary.Read(io.NewSectionReader(r, 0, 8), binary.BigEndian, &fat); err != nil {
		return nil, err
	}
	if fat.Magic != macho.MagicFat {
		return readSliceEntitlements(io.NewSectionReader(r, 0, size))
	}
	if fat.NArchs > maxFatArches {
		return nil, fmt.Errorf("too many architectures: %d", fat.NArchs)
	}

	arches := make([]macho.FatArchHeader, fat.NArchs)
	if err := binary.Read(io.NewSectionReader(r, 8, int64(binary.Size(arches))), binary.BigEndian, arches); err != nil {
		return nil, err
	}
	for _, arch := range arches {
		data, err := readSliceEntitlements(io.NewSectionReader(r, int64(arch.Offset), int64(arch.Size)))
		if err != nil || data != nil {
			return data, err
		}
	}
	return nil, nil
}

func readSliceEntitlements(r *io.SectionReader) ([]byte, error) {
	var magic [4]byte
	if _, err := io.ReadFull(io.NewSectionReader(r, 0, int64(len(magic))), magic[:]); err != nil {
		return nil, err
	}
	var byteOrder binary.ByteOrder
	switch {
	case binary.LittleEndian.Uint32(magic[:])&^1 == macho.Magic32:
		byteOrder = binary.LittleEndian
	case binary.BigEndian.Uint32(magic[:])&^1 == macho.Magic32:
		byteOrder = binary.BigEndian
	default:
		return nil, fmt.Errorf("unknown magic number %x", magic)
	}

	var header macho.FileHeader
	headerSize := int64(binary.Size(header))
	if err := binary.Read(io.NewSectionReader(r, 0, headerSize), byteOrder, &header); err != nil {
		return nil, err
	}
	if header.Magic == macho.Magic64 {
		headerSize += 4
	}
	if header.Cmdsz > maxLoadCommandsSize {
		return nil, fmt.Errorf("load commands are too large: %d bytes", header.Cmdsz)
	}
	cmds := make([]byte, header.Cmdsz)
	if _, err := io.ReadFull(io.NewSectionReader(r, headerSize, int64(len(cmds))), cmds); err != nil {
		return nil, err
	}

	var signature *io.SectionReader
	for range header.Ncmd {
		if len(cmds) < 8 {
			return nil, errors.New("load commands are truncated")
		}
		cmd, size := macho.LoadCmd(byteOrder.Uint32(cmds)), byteOrder.Uint32(cmds[4:])
		if size < 8 || uint64(size) > uint64(len(cmds)) {
			return nil, fmt.Errorf("load command %#x has an invalid size", uint32(cmd))
		}
		if cmd == loadCmdCodeSignature && size >= 16 {
			dataOffset, dataSize := int64(byteOrder.Uint32(cmds[8:])), int64(byteOrder.Uint32(cmds[12:]))
			if dataOffset+dataSize > r.Size() {
				return nil, errInvalidCodeSignature
			}
			signature = io.NewSectionReader(r, dataOffset, dataSize)
		}
		cmds = cmds[size:]
	}
	if signature == nil {
		return nil, nil
	}
	return readCodeSignatureEntitlements(signature)
}

func readCodeSignatureEntitlements(r *io.SectionReader) ([]byte, error) {
	header := make([]byte, 12)
	if _, err := r.ReadAt(header, 0); err != nil || binary.BigEndian.Uint32(header) != csMagicEmbeddedSignature {
		return nil, errInvalidCodeSignature
	}
	count := binary.BigEndian.Uint32(header[8:])
	if count > maxCodeSignatureSlots {
		return nil, fmt.Errorf("too many code signature slots: %d", count)
	}
	index := make([]byte, 8*count)
	if _, err := io.ReadFull(io.NewSectionReader(r, int64(len(header)), int64(len(index))), index); err != nil {
		return nil, errInvalidCodeSignature
	}

	for ; len(index) > 0; index = index[8:] {
		if binary.BigEndian.Uint32(index) != csSlotEntitlements {
			continue
		}
		offset := int64(binary.BigEndian.Uint32(index[4:]))
		blob := make([]byte, 8)
		if _, err := r.ReadAt(blob, offset); err != nil || binary.BigEndian.Uint32(blob) != csMagicEmbeddedEntitlements {
			return nil, errInvalidCodeSignature
		}
		length := int64(binary.BigEndian.Uint32(blob[4:]))
		if length < 8 || offset+length > r.Size() {
			return nil, errInvalidCodeSignature
		}
		if length-8 > maxPlistSize {
			return nil, fmt.Errorf("entitlements are too large: %d bytes", length-8)
		}
		if length > 8 {
			data := make([]byte, length-8)
			if _, err := r.ReadAt(data, offset+8); err != nil {
				return nil, err
			}
			return data, nil
		}
	}
	return nil, nil
}
