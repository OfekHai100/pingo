package main

// RPM lead/header parsing and "newc" cpio parsing, shared with
// buildtools/rpmextract. Duplicated rather than factored into a shared module
// because these are two independent, single-purpose build tools (same
// pattern as backend/ and installer/ each carrying their own go.mod).

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/klauspost/compress/zstd"
)

const rpmLeadSize = 96

var rpmHeaderMagic = []byte{0x8e, 0xad, 0xe8}

type cpioEntry struct {
	Name string
	Mode uint32
	Data []byte
}

// extractRPM decompresses an RPM's payload and returns its cpio entries.
func extractRPM(data []byte) ([]cpioEntry, error) {
	payloadOffset, err := findPayloadOffset(data)
	if err != nil {
		return nil, err
	}
	cpioData, err := decompressZstd(data[payloadOffset:])
	if err != nil {
		return nil, fmt.Errorf("decompress payload: %w", err)
	}
	return parseNewcCpio(cpioData)
}

func findPayloadOffset(data []byte) (int, error) {
	if len(data) < rpmLeadSize+4 || data[0] != 0xed || data[1] != 0xab || data[2] != 0xee || data[3] != 0xdb {
		return 0, errors.New("not an RPM file (bad lead magic)")
	}
	pos := rpmLeadSize
	sigEnd, err := headerEnd(data, pos)
	if err != nil {
		return 0, fmt.Errorf("signature header: %w", err)
	}
	pad := (8 - (sigEnd % 8)) % 8
	headerPos := sigEnd + pad
	payloadStart, err := headerEnd(data, headerPos)
	if err != nil {
		return 0, fmt.Errorf("header: %w", err)
	}
	return payloadStart, nil
}

func headerEnd(data []byte, pos int) (int, error) {
	if pos+16 > len(data) || string(data[pos:pos+3]) != string(rpmHeaderMagic) {
		return 0, errors.New("bad header magic")
	}
	nindex := int(be32(data[pos+8 : pos+12]))
	hsize := int(be32(data[pos+12 : pos+16]))
	storeStart := pos + 16 + nindex*16
	return storeStart + hsize, nil
}

func be32(b []byte) uint32 {
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

func decompressZstd(payload []byte) ([]byte, error) {
	if len(payload) < 4 || payload[0] != 0x28 || payload[1] != 0xb5 || payload[2] != 0x2f || payload[3] != 0xfd {
		return nil, fmt.Errorf("expected zstd-compressed RPM payload (magic %x)", payload[:min(4, len(payload))])
	}
	dec, err := zstd.NewReader(nil)
	if err != nil {
		return nil, err
	}
	defer dec.Close()
	return dec.DecodeAll(payload, nil)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func parseNewcCpio(data []byte) ([]cpioEntry, error) {
	var entries []cpioEntry
	pos := 0
	for {
		if pos+110 > len(data) {
			return nil, errors.New("truncated cpio header")
		}
		if string(data[pos:pos+6]) != "070701" {
			return nil, fmt.Errorf("bad cpio magic at offset %d", pos)
		}
		fields := make([]int64, 13)
		for i := range 13 {
			start := pos + 6 + i*8
			v, err := strconv.ParseInt(string(data[start:start+8]), 16, 64)
			if err != nil {
				return nil, fmt.Errorf("bad cpio field %d: %w", i, err)
			}
			fields[i] = v
		}
		mode := uint32(fields[1])
		filesize := int(fields[6])
		namesize := int(fields[11])

		nameStart := pos + 110
		if nameStart+namesize > len(data) {
			return nil, errors.New("truncated cpio filename")
		}
		name := string(data[nameStart : nameStart+namesize-1])
		name = strings.TrimPrefix(name, "./")

		entryEnd := nameStart + namesize
		pad := (4 - (entryEnd % 4)) % 4
		dataStart := entryEnd + pad

		if name == "TRAILER!!!" {
			break
		}
		if dataStart+filesize > len(data) {
			return nil, errors.New("truncated cpio file data")
		}
		entries = append(entries, cpioEntry{
			Name: name,
			Mode: mode,
			Data: data[dataStart : dataStart+filesize],
		})

		dataEnd := dataStart + filesize
		pos = dataEnd + (4-(dataEnd%4))%4
	}
	return entries, nil
}

const (
	sIFMT  = 0170000
	sIFLNK = 0120000
	sIFDIR = 0040000
)
