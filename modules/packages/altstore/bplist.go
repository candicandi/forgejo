// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package altstore

import (
	"encoding/binary"
	"errors"
)

const (
	binaryPlistMagic       = "bplist00"
	binaryPlistTrailerSize = 32
	maxBinaryPlistDepth    = 128

	binaryPlistData        = 0x4
	binaryPlistASCIIString = 0x5
	binaryPlistUTF16String = 0x6
	binaryPlistArray       = 0xa
	binaryPlistDict        = 0xd
)

var errInvalidBinaryPlist = errors.New("invalid binary property list")

type binaryPlist struct {
	data        []byte
	offsetSize  uint64
	refSize     uint64
	numObjects  uint64
	tableOffset uint64
	sizes       map[uint64]uint64
}

func expandedBinaryPlistSize(data []byte) (uint64, error) {
	if len(data) < len(binaryPlistMagic)+binaryPlistTrailerSize {
		return 0, errInvalidBinaryPlist
	}
	trailer := data[len(data)-binaryPlistTrailerSize:]
	p := &binaryPlist{
		data:        data,
		offsetSize:  uint64(trailer[6]),
		refSize:     uint64(trailer[7]),
		numObjects:  binary.BigEndian.Uint64(trailer[8:]),
		tableOffset: binary.BigEndian.Uint64(trailer[24:]),
		sizes:       make(map[uint64]uint64),
	}
	tableEnd := uint64(len(data) - binaryPlistTrailerSize)
	if p.offsetSize < 1 || p.offsetSize > 8 || p.refSize < 1 || p.refSize > 8 ||
		p.tableOffset < uint64(len(binaryPlistMagic)) || p.tableOffset > tableEnd ||
		p.numObjects > (tableEnd-p.tableOffset)/p.offsetSize {
		return 0, errInvalidBinaryPlist
	}
	return p.objectSize(binary.BigEndian.Uint64(trailer[16:]), 0)
}

func (p *binaryPlist) uint(offset, size uint64) uint64 {
	var buf [8]byte
	copy(buf[8-size:], p.data[offset:offset+size])
	return binary.BigEndian.Uint64(buf[:])
}

func (p *binaryPlist) objectSize(ref uint64, depth int) (uint64, error) {
	if size, ok := p.sizes[ref]; ok {
		return size, nil
	}
	if ref >= p.numObjects || depth >= maxBinaryPlistDepth {
		return 0, errInvalidBinaryPlist
	}
	offset := p.uint(p.tableOffset+ref*p.offsetSize, p.offsetSize)
	if offset < uint64(len(binaryPlistMagic)) || offset >= p.tableOffset {
		return 0, errInvalidBinaryPlist
	}

	var bytesPerItem, refsPerItem uint64
	switch p.data[offset] >> 4 {
	case binaryPlistData, binaryPlistASCIIString:
		bytesPerItem = 1
	case binaryPlistUTF16String:
		bytesPerItem = 2
	case binaryPlistArray:
		refsPerItem = 1
	case binaryPlistDict:
		refsPerItem = 2
	default:
		return 1, nil
	}

	count, start, err := p.count(offset)
	if err != nil {
		return 0, err
	}
	if count > maxPlistSize {
		return maxPlistSize + 1, nil
	}
	refs := count * refsPerItem
	if refs > (p.tableOffset-start)/p.refSize {
		return 0, errInvalidBinaryPlist
	}

	size := 1 + count*bytesPerItem
	for i := range refs {
		child, err := p.objectSize(p.uint(start+i*p.refSize, p.refSize), depth+1)
		if err != nil {
			return 0, err
		}
		if size += child; size > maxPlistSize {
			return size, nil
		}
	}
	p.sizes[ref] = size
	return size, nil
}

func (p *binaryPlist) count(offset uint64) (count, start uint64, err error) {
	if marker := p.data[offset]; marker&0xf != 0xf {
		return uint64(marker & 0xf), offset + 1, nil
	}
	size := uint64(1) << (p.data[offset+1] & 0xf)
	start = offset + 2 + size
	if size > 8 || start > p.tableOffset {
		return 0, 0, errInvalidBinaryPlist
	}
	return p.uint(offset+2, size), start, nil
}
