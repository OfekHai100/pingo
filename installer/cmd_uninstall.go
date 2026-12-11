package main

import (
	"flag"
	"fmt"
	"os"

	"pinger/installer/internal/autostart"
)

func runUninstall(args []string) error {
	fs := flag.NewFlagSet("uninstall", flag.ExitOnError)
	installDir := fs.String("install-dir", "", "install root (default: OS user-mode default)")
	purgeData := fs.Bool("purge-data", false, "also remove the data directory (irreversible: pgdata, report-artifacts, everything)")
	yes := fs.Bool("yes", false, "confirm (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*yes {
		return fmt.Errorf("pass --yes to confirm uninstall")
	}

	paths, m, err := loadInstall(*installDir)
	if err != nil {
		return err
	}

	fmt.Println("Stopping services...")
	if err := runStop([]string{"--install-dir", paths.InstallRoot}); err != nil {
		// Not fatal: proceed with removal even if something was already
		// stopped or a stop step failed -- uninstall should still make
		// forward progress rather than leave a half-removed install.
		fmt.Fprintf(os.Stderr, "  warning: stop reported an error, continuing anyway: %v\n", err)
	}

	fmt.Println("Removing autostart...")
	if err := autostart.Uninstall(); err != nil {
		fmt.Fprintf(os.Stderr, "  warning: %v\n", err)
	}

	if *purgeData {
		fmt.Println("Purging data directory (--purge-data): " + m.DataRoot)
		if err := os.RemoveAll(m.DataRoot); err != nil {
			return fmt.Errorf("remove data dir: %w", err)
		}
	} else {
		fmt.Println("Data preserved at: " + m.DataRoot + " (pass --purge-data to remove it)")
	}

	fmt.Println("Removing install directory: " + m.InstallRoot)
	if err := removeInstallRoot(m.InstallRoot); err != nil {
		return fmt.Errorf("remove install root: %w", err)
	}

	fmt.Println("Uninstall complete.")
	return nil
}
