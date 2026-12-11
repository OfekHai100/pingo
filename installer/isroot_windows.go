//go:build windows

package main

// isRoot: the concept doesn't apply on Windows the same way (minikube's
// root-check is Linux/euid-specific).
func isRoot() bool { return false }
