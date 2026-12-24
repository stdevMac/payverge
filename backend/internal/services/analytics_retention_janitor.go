package services

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/logger"
)

const (
	// DefaultAnalyticsRetentionDays is how long page analytics and error logs
	// are kept. ANALYTICS_RETENTION_DAYS=0 keeps them indefinitely.
	DefaultAnalyticsRetentionDays = 90

	analyticsRetentionBatchSize         = 500
	analyticsRetentionMaxBatchesPerPass = 200
)

// analyticsRetentionTables lists what expires. Every filter starts with an
// indexed column, and each batch deletes by primary key. A session summary is
// kept while its session is still in use.
var analyticsRetentionTables = []struct{ table, query string }{
	{"page_views", "DELETE FROM page_views WHERE id IN (SELECT id FROM page_views WHERE timestamp < @cutoff ORDER BY timestamp LIMIT @limit)"},
	{"user_interactions", "DELETE FROM user_interactions WHERE id IN (SELECT id FROM user_interactions WHERE timestamp < @cutoff ORDER BY timestamp LIMIT @limit)"},
	{"session_summaries", "DELETE FROM session_summaries WHERE session_id IN (SELECT session_id FROM session_summaries WHERE first_seen < @cutoff AND last_seen < @cutoff ORDER BY first_seen LIMIT @limit)"},
	{"error_logs", "DELETE FROM error_logs WHERE id IN (SELECT id FROM error_logs WHERE timestamp < @cutoff ORDER BY timestamp LIMIT @limit)"},
}

// RunAnalyticsRetention deletes rows older than retentionDays, at most
// batchSize rows per statement and a bounded number of batches per table, so a
// first run over years of history is spread over several passes.
// retentionDays <= 0 deletes nothing.
func RunAnalyticsRetention(ctx context.Context, db *gorm.DB, retentionDays, batchSize int, now time.Time) (int64, error) {
	if retentionDays <= 0 {
		return 0, nil
	}
	if batchSize <= 0 {
		batchSize = analyticsRetentionBatchSize
	}
	cutoff := now.UTC().AddDate(0, 0, -retentionDays)
	var total int64
	for _, t := range analyticsRetentionTables {
		for i := 0; i < analyticsRetentionMaxBatchesPerPass; i++ {
			res := db.WithContext(ctx).Exec(t.query, map[string]any{"cutoff": cutoff, "limit": batchSize})
			if res.Error != nil {
				return total, fmt.Errorf("delete expired %s: %w", t.table, res.Error)
			}
			total += res.RowsAffected
			if res.RowsAffected < int64(batchSize) {
				break
			}
		}
	}
	return total, nil
}

// RunAnalyticsRetentionJanitor runs RunAnalyticsRetention now and on every
// interval until ctx is cancelled.
func RunAnalyticsRetentionJanitor(ctx context.Context, db *gorm.DB, retentionDays int, interval time.Duration) {
	if retentionDays <= 0 {
		logger.Logger.Warn("analytics retention janitor DISABLED (ANALYTICS_RETENTION_DAYS=0): page views, interactions and error logs are retained indefinitely")
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		logger.SafeTick("analytics-retention-janitor", func() {
			n, err := RunAnalyticsRetention(ctx, db, retentionDays, analyticsRetentionBatchSize, time.Now().UTC())
			if err != nil {
				if ctx.Err() == nil {
					logger.Logger.Warnf("analytics retention janitor pass failed: %v", err)
				}
				return
			}
			if n > 0 {
				logger.Logger.Infof("analytics retention janitor deleted %d rows older than %d days", n, retentionDays)
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
