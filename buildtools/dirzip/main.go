// dirzip builds a standard zip archive from a directory tree using Go's
// archive/zip directly -- no shelling out to tar.exe or PowerShell's
// Compress-Archive.
//
// Built specifically because both of those failed on the
// pingo-server-bootstrap payload (~2.4 GB single largest entry,
// ~2.8 GB total): Compress-Archive (Windows PowerShell 5.1's
// System.IO.Compression.ZipArchive) throws "Stream was too long" outright
// on an entry this large, a real .NET Framework bug; and while
// `tar.exe -a -cf out.zip --options=zip:compression=store` (bsdtar) DOES
// produce a byte-valid zip that .NET's own ZipArchive and Python's zipfile
// both read back correctly, it produces something Windows Explorer's own
// shell zip-folder view (the exact `Shell.Application` COM NameSpace API
// Explorer uses internally) shows as completely empty -- confirmed by
// reproduction. Go's archive/zip is a from-scratch, independent
// implementation with no known equivalent bug in either direction, and its
// Reader was used here to double check the *previous* bsdtar-written zip
// too (see verifyzip/ in this same buildtools tree) before concluding it
// really was an Explorer-specific compatibility problem and not a Go-side
// misreading.
//
// Usage: dirzip -src <directory> -out <output.zip>
package main

import (
	"archive/zip"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func main() {
	src := flag.String("src", "", "source directory to zip (its contents become the zip root)")
	out := flag.String("out", "", "output .zip path")
	flag.Parse()
	if *src == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "usage: dirzip -src <directory> -out <output.zip>")
		os.Exit(2)
	}

	if err := run(*src, *out); err != nil {
		fmt.Fprintln(os.Stderr, "dirzip:", err)
		os.Exit(1)
	}
}

func run(src, out string) error {
	src = filepath.Clean(src)
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", src)
	}

	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	defer zw.Close()

	var fileCount int
	var totalBytes int64
	err = filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == src {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)

		if d.IsDir() {
			// No explicit directory entries -- every real archive tool
			// (and Explorer's own zip view) reconstructs the tree from
			// file paths alone, and omitting them sidesteps any question
			// of whether a directory entry's own header could itself be
			// part of whatever tripped up the previous archive.
			return nil
		}

		fi, err := d.Info()
		if err != nil {
			return err
		}

		hdr, err := zip.FileInfoHeader(fi)
		if err != nil {
			return err
		}
		hdr.Name = rel
		// Store, not Deflate: this payload (docker-saved image layers
		// inside the k8s add-on tar, .deb packages, an xz-compressed
		// rootfs) is already almost entirely compressed data -- deflating
		// it again buys negligible size for real CPU/time cost, same
		// reasoning as every other archive step in this build pipeline.
		hdr.Method = zip.Store

		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		n, err := io.Copy(w, in)
		if err != nil {
			return fmt.Errorf("copy %s: %w", rel, err)
		}
		fileCount++
		totalBytes += n
		return nil
	})
	if err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}

	fmt.Printf("dirzip: wrote %d files (%s) to %s\n", fileCount, humanBytes(totalBytes), out)
	return nil
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for n2 := n / unit; n2 >= unit; n2 /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
