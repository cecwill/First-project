package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// pingTimeout bounds how long a single readiness check waits on the
// database - short, since this runs on every readiness probe and a slow
// DB shouldn't make the probe itself time out.
const pingTimeout = 2 * time.Second

type ReadyHandler struct {
	db *pgxpool.Pool
}

func NewReadyHandler(db *pgxpool.Pool) *ReadyHandler {
	return &ReadyHandler{db: db}
}

// Ready reports 503 if the database isn't reachable. Unlike Health (a
// cheap "is this process alive" check meant for the liveness probe), this
// is meant for the readiness probe: a pod whose DB pool is dead should be
// pulled from the Service's endpoints, not left marked healthy while
// every real request it receives fails internally - both probes
// previously pointed at the same static /health, so a dead DB pool never
// affected routing at all (see deploy/k8s/deployment.yaml).
func (h *ReadyHandler) Ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), pingTimeout)
	defer cancel()

	w.Header().Set("Content-Type", "application/json")
	if err := h.db.Ping(ctx); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "not ready", "service": "payment-service"})
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ready", "service": "payment-service"})
}
