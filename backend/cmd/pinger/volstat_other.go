//go:build !linux

package main

import "fmt"

// statfsBytes is unsupported off Linux — the volstat subcommand only ever
// runs as a Kubernetes Deployment (mem-reduction-plan.md Step 1), built for
// linux via the same `minikube image build` step that produces the backend
// image. This stub makes a non-Linux invocation fail loudly instead of
// silently misreporting, so a build-tag mistake surfaces immediately rather
// than inside the minikube image build.
func statfsBytes(path string) (total int64, free int64, err error) {
	return 0, 0, fmt.Errorf("volstat: statfs is unsupported on this platform (linux-only)")
}
