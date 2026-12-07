package main

import (
	"context"
	"time"

	"github.com/mannykings2/propvest-backend/internal/config"
	"github.com/mannykings2/propvest-backend/internal/logger"
	"github.com/mannykings2/propvest-backend/internal/services"
)

// startCryptoWatcher runs ConfirmPending then ScanOnce on an interval. It is the
// safety net for missed indexer webhooks — the same role the reconciliation
// sweep plays for deposits and withdrawals.
func startCryptoWatcher(
	ctx context.Context,
	cfg *config.Config,
	svc services.CryptoService,
) func() {
	interval := time.Duration(cfg.CryptoScanIntervalSeconds) * time.Second
	if interval < 5*time.Second {
		interval = 30 * time.Second
	}
	done := make(chan struct{})
	ticker := time.NewTicker(interval)

	run := func() {
		if n, err := svc.ConfirmPending(ctx); err != nil {
			logger.Warn("crypto watcher: confirm failed", "error", err)
		} else if n > 0 {
			logger.Info("crypto watcher: credited deposits", "count", n)
		}
		if n, err := svc.ScanOnce(ctx); err != nil {
			logger.Warn("crypto watcher: scan failed", "error", err)
		} else if n > 0 {
			logger.Info("crypto watcher: new deposits", "count", n)
		}
	}

	go func() {
		// Run immediately on boot so a restart catches up quickly.
		run()
		for {
			select {
			case <-ticker.C:
				run()
			case <-done:
				ticker.Stop()
				return
			}
		}
	}()

	return func() { close(done) }
}
