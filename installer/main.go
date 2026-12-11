// pinger-setup is the offline installer / lifecycle tool for Pingo
// (docs/offline-installer-plan.md Part B). This pass implements native-mode
// install/start/stop/restart/status/uninstall/diagnose/upgrade/rollback/
// validate-data plus the k8s add-on (k8s deploy/repair), flag-driven
// (non-interactive) only — the bubbletea/huh interactive wizard and
// admin-mode native services are not implemented yet.
package main

import (
	"fmt"
	"os"
	"time"
)

// version is stamped at build time via -ldflags "-X main.version=<ver>",
// matching the pattern used by backend/cmd/pinger.
var version = "dev"

func main() {
	if maybeRunSelfDeleteHelper() {
		return
	}

	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "version", "--version":
		fmt.Println("pinger-setup " + version)
		return
	case "install":
		err = runInstall(args)
	case "start":
		err = runStart(args)
	case "stop":
		err = runStop(args)
	case "restart":
		err = runRestart(args)
	case "status":
		err = runStatus(args)
	case "uninstall":
		err = runUninstall(args)
	case "diagnose":
		err = runDiagnose(args)
	case "upgrade":
		err = runUpgrade(args)
	case "rollback":
		err = runRollback(args)
	case "validate-data":
		err = runValidateData(args)
	case "k8s":
		if len(args) < 1 {
			fmt.Fprintln(os.Stderr, "usage: pinger-setup k8s <deploy|repair|uninstall> [flags]")
			os.Exit(2)
		}
		sub, subArgs := args[0], args[1:]
		switch sub {
		case "deploy":
			err = runK8sDeploy(subArgs)
		case "repair":
			err = runK8sRepair(subArgs)
		case "uninstall":
			err = runK8sUninstall(subArgs)
		default:
			fmt.Fprintf(os.Stderr, "pinger-setup k8s %s: unknown subcommand\n", sub)
			os.Exit(2)
		}
		cmd = "k8s " + sub
	default:
		usage()
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "pinger-setup %s: %v\n", cmd, err)
		// "start" is the console Task Scheduler launches fresh at every
		// Windows logon (see closeCountdown in cmd_lifecycle.go) -- with no
		// pause here, an error flashes and the window is gone before anyone
		// can read it. Other commands (install, k8s deploy, upgrade, ...)
		// are driven by scripts/automation that expect a prompt exit code,
		// so they deliberately don't get this pause.
		if cmd == "start" {
			useColor := setupConsole()
			c := colorizer(useColor)
			fmt.Println()
			closeCountdown(c, 20*time.Second)
		}
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "pinger-setup "+version)
	fmt.Fprintln(os.Stderr, "usage: pinger-setup <command> [flags]")
	fmt.Fprintln(os.Stderr, "commands: install, start, stop, restart, status, uninstall, diagnose, upgrade, rollback, validate-data, k8s deploy, k8s repair, k8s uninstall, version")
}
