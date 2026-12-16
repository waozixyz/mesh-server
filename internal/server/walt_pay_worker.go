package server

import (
	"context"
	"log/slog"
	"time"
)

func startupRunWalt(server *Server, ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if err := waltReconcile(server.Store.Database, ctx, &server.Cfg, server.Node.ID); err != nil && ctx.Err() == nil {
			slog.Warn("Walt reconciliation pending")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
