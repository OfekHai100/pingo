// rpmextract pulls named files out of an RPM package without requiring
// rpm2cpio/cpio/rpm to be installed on the build machine. It exists because
// the Linux Postgres client tools (psql, pg_dump, pg_restore, pg_isready) are
// sourced from PGDG RPMs (see docs/offline-installer-plan.md Part C) and the
// offline-installer build pipeline runs on a plain Windows dev machine.
//
// RPM layout: 96-byte lead, signature header, (padding to 8 bytes), header,
// then the payload immediately follows. PGDG's rhel9 packages compress the
// payload (a "newc" cpio archive) with zstd.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/klauspost/compress/zstd"
)

const leadSize = 96

var rpmHeaderMagic = []byte{0x8e, 0xad, 0xe8}

func main() {
	rpmPath := flag.String("rpm", "", "path to the .rpm file")
	outDir := flag.String("out", "", "directory to extract matching entries into")
	prefixesFlag := flag.String("prefixes", "", "comma-separated cpio path prefixes to extract (relative, no leading ./)")
	listOnly := flag.Bool("list", false, "list all entries instead of extracting")
	flag.Parse()

	if *rpmPath == "" {
		fmt.Fprintln(os.Stderr, "rpmextract: -rpm is required")
		os.Exit(2)
	}

	data, err := os.ReadFile(*rpmPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "rpmextract: read %s: %v\n", *rpmPath, err)
		os.Exit(1)
	}

	payloadOffset, err := findPayloadOffset(data)
	if err != nil {
		fmt.Fprintf(os.Stderr, "rpmextract: %v\n", err)
		os.Exit(1)
	}

	cpioData, err := decompressPayload(data[payloadOffset:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "rpmextract: decompress payload: %v\n", err)
		os.Exit(1)
	}

	entries, err := parseNewcCpio(cpioData)
	if err != nil {
		fmt.Fprintf(os.Stderr, "rpmextract: parse cpio: %v\n", err)
		os.Exit(1)
	}

	if *listOnly {
		for _, e := range entries {
			fmt.Printf("%s\t%o\t%d\n", e.Name, e.Mode, len(e.Data))
		}
		return
	}

	if *outDir == "" {
		fmt.Fprintln(os.Stderr, "rpmextract: -out is required unless -list is set")
		os.Exit(2)
	}

	var prefixes []string
	if *prefixesFlag != "" {
		prefixes = strings.Split(*prefixesFlag, ",")
	}

	extracted := 0
	for _, e := range entries {
		if !matchesAny(e.Name, prefixes) {
			continue
		}
		if err := extractEntry(*outDir, e); err != nil {
			fmt.Fprintf(os.Stderr, "rpmextract: extract %s: %v\n", e.Name, err)
			os.Exit(1)
		}
		extracted++
	}

	if extracted == 0 {
		fmt.Fprintln(os.Stderr, "rpmextract: no entries matched the given prefixes")
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "rpmextract: extracted %d entries to %s\n", extracted, *outDir)
}

func matchesAny(name string, prefixes []string) bool {
	if len(prefixes) == 0 {
		return true
	}
	for _, p := range prefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// findPayloadOffset walks the RPM lead, signature header, and header to
// locate the byte offset where the (compressed) payload begins.
func findPayloadOffset(data []byte) (int, error) {
	if len(data) < leadSize+4 || data[0] != 0xed || data[1] != 0xab || data[2] != 0xee || data[3] != 0xdb {
		return 0, errors.New("not an RPM file (bad lead magic)")
	}

	pos := leadSize
	sigEnd, err := headerEnd(data, pos)
	if err != nil {
		return 0, fmt.Errorf("signature header: %w", err)
	}

	// The header section that follows the signature is padded to an 8-byte boundary.
	pad := (8 - (sigEnd % 8)) % 8
	headerPos := sigEnd + pad

	payloadStart, err := headerEnd(data, headerPos)
	if err != nil {
		return 0, fmt.Errorf("header: %w", err)
	}
	return payloadStart, nil
}

// headerEnd parses one RPM header record (signature or main) starting at pos
// and returns the offset immediately after it (i.e. the start of whatever
// follows: padding, or the payload).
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

func decompressPayload(payload []byte) ([]byte, error) {
	// zstd magic: 0x28 0xB5 0x2F 0xFD
	if len(payload) >= 4 && payload[0] == 0x28 && payload[1] == 0xb5 && payload[2] == 0x2f && payload[3] == 0xfd {
		dec, err := zstd.NewReader(nil)
		if err != nil {
			return nil, err
		}
		defer dec.Close()
		return dec.DecodeAll(payload, nil)
	}
	// gzip magic: 0x1F 0x8B — older PGDG/EDB packages use this instead of zstd.
	if len(payload) >= 2 && payload[0] == 0x1f && payload[1] == 0x8b {
		return nil, errors.New("gzip-compressed payloads are not supported by this tool (only zstd); the pinned RPM used zstd at manifest time")
	}
	return nil, fmt.Errorf("unrecognized payload compression (magic %x)", payload[:min(4, len(payload))])
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// cpioEntry is one file/symlink/directory from a "newc" (070701) cpio archive.
type cpioEntry struct {
	Name string
	Mode uint32
	Data []byte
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
		name := string(data[nameStart : nameStart+namesize-1]) // drop trailing NUL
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

func extractEntry(outDir string, e cpioEntry) error {
	dest := filepath.Join(outDir, filepath.FromSlash(e.Name))
	fileType := e.Mode & sIFMT

	if fileType == sIFDIR {
		return os.MkdirAll(dest, 0o755)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	if fileType == sIFLNK {
		target := string(e.Data)
		_ = os.Remove(dest)
		return os.Symlink(target, dest)
	}
	// Regular file.
	perm := os.FileMode(e.Mode & 0o777)
	if perm == 0 {
		perm = 0o644
	}
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, bytes.NewReader(e.Data))
	return err
}
