package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"
)

// volstatResponse mirrors rollup.volstatResponse (internal/rollup/volstat_client.go)
// — kept as a separate literal type here rather than importing the rollup
// package, since this subcommand deliberately has no dependency on the rest
// of the backend (no config load, no DB connection; see runVolstat).
type volstatResponse struct {
	TotalBytes int64     `json:"total_bytes"`
	FreeBytes  int64     `json:"free_bytes"`
	Timestamp  time.Time `json:"timestamp"`
}

// runVolstat serves a statfs of the read-only-mounted Postgres data PVC over
// HTTP (mem-reduction-plan.md Step 1's k8s live free-space check). It is
// deliberately minimal and has no dependency on config.MustLoad, db.MustOpen,
// or any other backend subsystem: this binary runs as a separate,
// single-replica Deployment whose only job is answering "how much free space
// is on this volume" — a crash or misconfiguration here must never be able
// to affect PostgreSQL availability (see the placement rationale in
// mem-reduction-plan.md Step 1, and k8s/volstat.yaml's own comments).
//
// Invoked as: pinger volstat [--path=/data] [--addr=:9101]
func runVolstat(args []string) {
	path := envOr("VOLSTAT_PATH", "/data")
	addr := envOr("VOLSTAT_ADDR", ":9101")
	for _, a := range args {
		switch {
		case len(a) > 7 && a[:7] == "--path=":
			path = a[7:]
		case len(a) > 7 && a[:7] == "--addr=":
			addr = a[7:]
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		total, free, err := statfsBytes(path)
		if err != nil {
			log.Printf("volstat: statfs(%q) failed: %v", path, err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(volstatResponse{
			TotalBytes: total,
			FreeBytes:  free,
			Timestamp:  time.Now().UTC(),
		})
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("volstat: serving statfs(%q) on %s", path, addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("volstat: server error: %v", err)
	}
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
