// mkcidata builds a cloud-init NoCloud "seed" ISO9660 disc: volume label
// "cidata", containing user-data and meta-data at the root plus arbitrary
// extra files (the offline Docker Engine .deb packages, the Linux k8s
// add-on tar, the pinger-setup binary) that user-data's own runcmd script
// reads back once mounted inside the guest.
//
// One disc carries both the cloud-init seed AND the full offline payload
// deliberately -- the alternative (a separate data VHD) would need
// formatting a filesystem on it from the Windows build side, which is more
// moving parts for no real benefit: ISO9660's per-file ceiling here is
// effectively 4 GB (32-bit unsigned size field), comfortably above this
// bundle's largest single file (the ~2.4 GB k8s add-on tar).
//
// Uses github.com/kdomanski/iso9660 (vendored via go.sum, fetched once on
// the connected build machine) rather than hand-rolling the ISO9660 binary
// layout -- getting path tables/sector alignment exactly right by hand is
// finicky, and this is a well-maintained, purpose-built library for
// exactly this.
//
// Usage:
//
//	mkcidata -userdata cloud-config.yaml -metadata meta-data.yaml \
//	         -extra <dir-to-add-recursively-under-payload/> -out seed.iso
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/kdomanski/iso9660"
)

func main() {
	userData := flag.String("userdata", "", "path to the user-data cloud-config file (required)")
	metaData := flag.String("metadata", "", "path to the meta-data file (required)")
	extraDir := flag.String("extra", "", "directory whose contents are added recursively under payload/ (required)")
	out := flag.String("out", "", "output .iso path (required)")
	flag.Parse()

	if *userData == "" || *metaData == "" || *extraDir == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "usage: mkcidata -userdata <file> -metadata <file> -extra <dir> -out <seed.iso>")
		os.Exit(2)
	}

	if err := run(*userData, *metaData, *extraDir, *out); err != nil {
		fmt.Fprintln(os.Stderr, "mkcidata:", err)
		os.Exit(1)
	}
}

func run(userData, metaData, extraDir, out string) error {
	writer, err := iso9660.NewWriter()
	if err != nil {
		return fmt.Errorf("create writer: %w", err)
	}
	defer writer.Cleanup()

	// user-data and meta-data MUST sit at the disc root with exactly these
	// names -- that's the NoCloud datasource's own hardcoded lookup, not a
	// convention this tool invented.
	if err := addFile(writer, userData, "user-data"); err != nil {
		return err
	}
	if err := addFile(writer, metaData, "meta-data"); err != nil {
		return err
	}

	var fileCount int
	err = filepath.WalkDir(extraDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(extraDir, path)
		if err != nil {
			return err
		}
		isoPath := "payload/" + filepath.ToSlash(rel)
		if err := addFile(writer, path, isoPath); err != nil {
			return err
		}
		fileCount++
		return nil
	})
	if err != nil {
		return fmt.Errorf("walk %s: %w", extraDir, err)
	}

	outputFile, err := os.OpenFile(out, os.O_WRONLY|os.O_TRUNC|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer outputFile.Close()

	// Volume label "cidata" (lowercase) -- the conventional label every
	// real-world NoCloud seed tool (cloud-localds, Packer's cd_label, etc.)
	// uses; cloud-init's own datasource matches it case-insensitively, but
	// matching the convention avoids being the one outlier.
	if err := writer.WriteTo(outputFile, "cidata"); err != nil {
		return fmt.Errorf("write ISO: %w", err)
	}
	if err := outputFile.Close(); err != nil {
		return err
	}

	info, err := os.Stat(out)
	if err != nil {
		return err
	}
	fmt.Printf("mkcidata: wrote user-data, meta-data, and %d payload file(s) (%s) to %s\n", fileCount, humanBytes(info.Size()), out)
	return nil
}

func addFile(writer *iso9660.ImageWriter, path, isoPath string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()
	if err := writer.AddFile(f, isoPath); err != nil {
		return fmt.Errorf("add %s: %w", isoPath, err)
	}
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
