// pgbundle assembles the Linux Postgres payload for the offline installer
// (docs/offline-installer-plan.md Part C) from two independent upstream
// sources that must not be cross-linked:
//
//   - zonky.io's embedded-postgres-binaries-linux-amd64 jar, which supplies
//     bin/{initdb,pg_ctl,postgres} and their own self-consistent lib/share
//     tree (used as-is, untouched, under the bundle root).
//   - PGDG's rhel9 postgresql16 + postgresql16-libs RPMs, which supply the
//     client tools zonky omits (psql, pg_dump, pg_restore, pg_isready) and
//     their own self-consistent libpq/libecpg/libpgtypes libs (placed under
//     client/bin + client/lib so they never load zonky's libs or vice versa —
//     the two packages are built on different base distros and mixing their
//     shared libraries risks a glibc/ABI mismatch).
//
// Output is a single tar.gz written directly from parsed archive entries, so
// symlinks (both zonky's and the RPMs') are preserved as proper tar symlink
// records without ever needing a real filesystem symlink on the Windows
// build machine (which requires elevated privileges Developer Mode grants,
// but which we can't assume the build machine has).
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ulikunitz/xz"
)

// repeatablePairFlag collects one or more -extra-lib rpmpath=prefix values,
// each passed as its own flag occurrence rather than joined by commas — a
// single flag value containing multiple absolute Windows-ish paths is prone
// to being mis-rewritten by MSYS/git-bash's automatic path conversion when
// invoking a native (non-MSYS) exe from a bash build script.
type repeatablePairFlag []string

func (r *repeatablePairFlag) String() string { return strings.Join(*r, " ") }
func (r *repeatablePairFlag) Set(v string) error {
	*r = append(*r, v)
	return nil
}

func main() {
	zonkyJar := flag.String("zonky-jar", "", "path to embedded-postgres-binaries-linux-amd64-<ver>.jar")
	zonkyInner := flag.String("zonky-inner", "postgres-linux-x86_64.txz", "name of the tar+xz entry inside the zonky jar")
	rpmServer := flag.String("rpm-server", "", "path to the postgresql16 RPM (client tools)")
	rpmLibs := flag.String("rpm-libs", "", "path to the postgresql16-libs RPM")
	toolPrefix := flag.String("tool-prefix", "usr/pgsql-16/bin/", "cpio path prefix for client tool binaries in -rpm-server")
	libPrefix := flag.String("lib-prefix", "usr/pgsql-16/lib/", "cpio path prefix for shared libs in -rpm-libs")
	tools := flag.String("tools", "psql,pg_dump,pg_restore,pg_isready", "comma-separated basenames to pull from -tool-prefix (and any -extra-tool-rpm)")
	var extraLibs repeatablePairFlag
	flag.Var(&extraLibs, "extra-lib", "rpmpath=prefix for one additional shared-lib RPM to fold into client/lib/ (repeatable; e.g. transitive deps ldd reports missing: libldap, libreadline)")
	var extraToolRPMs repeatablePairFlag
	flag.Var(&extraToolRPMs, "extra-tool-rpm", "rpmpath=prefix for one additional RPM to pull -tools basenames from into client/bin/ (repeatable; e.g. pg_controldata lives in postgresql16-server, not postgresql16)")
	out := flag.String("out", "", "output tar.gz path")
	flag.Parse()

	if *zonkyJar == "" || *rpmServer == "" || *rpmLibs == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "pgbundle: -zonky-jar, -rpm-server, -rpm-libs, and -out are all required")
		os.Exit(2)
	}

	outFile, err := os.Create(*out)
	must(err)
	defer outFile.Close()
	gz := gzip.NewWriter(outFile)
	defer gz.Close()
	tw := tar.NewWriter(gz)
	defer tw.Close()

	written := 0

	n, err := copyZonky(tw, *zonkyJar, *zonkyInner)
	must(err)
	written += n
	fmt.Fprintf(os.Stderr, "pgbundle: %d entries from zonky (%s)\n", n, *zonkyInner)

	wantTools := map[string]bool{}
	for t := range strings.SplitSeq(*tools, ",") {
		if t = strings.TrimSpace(t); t != "" {
			wantTools[t] = true
		}
	}
	n, err = copyRPMEntries(tw, *rpmServer, *toolPrefix, "client/bin/", func(base string) bool {
		return wantTools[base]
	})
	must(err)
	written += n
	fmt.Fprintf(os.Stderr, "pgbundle: %d client tool entries from %s\n", n, *rpmServer)

	for _, pair := range extraToolRPMs {
		parts := strings.SplitN(pair, "=", 2)
		if len(parts) != 2 {
			must(fmt.Errorf("bad -extra-tool-rpm entry %q, want rpmpath=prefix", pair))
		}
		n, err = copyRPMEntries(tw, parts[0], parts[1], "client/bin/", func(base string) bool { return wantTools[base] })
		must(err)
		written += n
		fmt.Fprintf(os.Stderr, "pgbundle: %d client tool entries from %s\n", n, parts[0])
	}

	n, err = copyRPMEntries(tw, *rpmLibs, *libPrefix, "client/lib/", func(base string) bool { return true })
	must(err)
	written += n
	fmt.Fprintf(os.Stderr, "pgbundle: %d client lib entries from %s\n", n, *rpmLibs)

	for _, pair := range extraLibs {
		parts := strings.SplitN(pair, "=", 2)
		if len(parts) != 2 {
			must(fmt.Errorf("bad -extra-lib entry %q, want rpmpath=prefix", pair))
		}
		n, err = copyRPMEntries(tw, parts[0], parts[1], "client/lib/", func(base string) bool { return true })
		must(err)
		written += n
		fmt.Fprintf(os.Stderr, "pgbundle: %d client lib entries from %s\n", n, parts[0])
	}

	if written == 0 {
		must(errors.New("no entries were written to the bundle"))
	}
	fmt.Fprintf(os.Stderr, "pgbundle: wrote %d total entries to %s\n", written, *out)
}

func must(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "pgbundle: %v\n", err)
		os.Exit(1)
	}
}

// copyZonky opens the zonky jar (a plain zip), extracts the named inner
// tar+xz member, and re-emits every entry from it into tw unchanged.
func copyZonky(tw *tar.Writer, jarPath, innerName string) (int, error) {
	zr, err := zip.OpenReader(jarPath)
	if err != nil {
		return 0, fmt.Errorf("open zonky jar: %w", err)
	}
	defer zr.Close()

	var inner *zip.File
	for _, f := range zr.File {
		if f.Name == innerName {
			inner = f
			break
		}
	}
	if inner == nil {
		return 0, fmt.Errorf("zonky jar %s has no member %q", jarPath, innerName)
	}
	rc, err := inner.Open()
	if err != nil {
		return 0, err
	}
	defer rc.Close()

	xzr, err := xz.NewReader(rc)
	if err != nil {
		return 0, fmt.Errorf("open xz stream: %w", err)
	}
	tr := tar.NewReader(xzr)

	count := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return count, fmt.Errorf("read zonky tar: %w", err)
		}
		hdr.Name = strings.TrimPrefix(hdr.Name, "./")
		if err := tw.WriteHeader(hdr); err != nil {
			return count, err
		}
		if hdr.Typeflag == tar.TypeReg {
			if _, err := io.Copy(tw, tr); err != nil {
				return count, err
			}
		}
		count++
	}
	return count, nil
}

// copyRPMEntries extracts entries under srcPrefix from an RPM whose payload
// filter keep(basename) returns true, re-rooting them under destPrefix in tw.
func copyRPMEntries(tw *tar.Writer, rpmPath, srcPrefix, destPrefix string, keep func(basename string) bool) (int, error) {
	data, err := os.ReadFile(rpmPath)
	if err != nil {
		return 0, err
	}
	entries, err := extractRPM(data)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", rpmPath, err)
	}

	count := 0
	for _, e := range entries {
		if !strings.HasPrefix(e.Name, srcPrefix) {
			continue
		}
		rel := strings.TrimPrefix(e.Name, srcPrefix)
		if rel == "" {
			continue
		}
		base := rel
		if idx := strings.LastIndex(base, "/"); idx >= 0 {
			base = base[idx+1:]
		}
		// Always keep symlinks whose target matters even if the target's own
		// basename filter wouldn't match on its own name (e.g. "libpq.so" ->
		// "libpq.so.5.16"); the filter is applied to the *source* prefix only
		// for the tool set, so pass everything through for the lib RPM.
		if !keep(base) {
			continue
		}

		hdr := &tar.Header{
			Name: destPrefix + rel,
		}
		fileType := e.Mode & sIFMT
		switch fileType {
		case sIFDIR:
			hdr.Typeflag = tar.TypeDir
			hdr.Mode = 0o755
		case sIFLNK:
			hdr.Typeflag = tar.TypeSymlink
			hdr.Linkname = string(e.Data)
			hdr.Mode = 0o777
		default:
			hdr.Typeflag = tar.TypeReg
			hdr.Mode = int64(e.Mode & 0o777)
			hdr.Size = int64(len(e.Data))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return count, err
		}
		if hdr.Typeflag == tar.TypeReg {
			if _, err := tw.Write(e.Data); err != nil {
				return count, err
			}
		}
		count++
	}
	return count, nil
}
