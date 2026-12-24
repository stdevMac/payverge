package middleware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// IdempotencyKey is the row model for the idempotency_keys table.
// Lives in this package because it's only consumed by the middleware.
type IdempotencyKey struct {
	ID             uint   `gorm:"primaryKey"`
	Key            string `gorm:"not null"`
	Endpoint       string `gorm:"not null"`
	BusinessID     *uint  `gorm:"index"`
	RequestHash    string `gorm:"not null"`
	ResponseStatus int    `gorm:"not null;default:0"`
	ResponseBody   []byte
	CreatedAt      time.Time
	TTLAt          time.Time `gorm:"column:ttl_at"`
}

func (IdempotencyKey) TableName() string { return "idempotency_keys" }

// IdempotencyHeaderName is the request header clients use to deduplicate
// retries. Stripe / GitHub / Square all use the same name; matching is
// case-insensitive at the HTTP layer.
const IdempotencyHeaderName = "Idempotency-Key"

const (
	maxIdempotencyKeyLen = 128
	maxBodySize          = 1 << 20 // 1 MiB — guards against an iPad uploading a giant payload

	// idempotencyAbandonedAfter is when a request that never finished no longer
	// blocks its retries: the server was killed while it ran. It is longer than
	// any handler behind this middleware takes, provider refunds included. The
	// first attempt may have been saved before the crash, so handlers that move
	// money must refuse a repeat themselves: payments are deduplicated by this
	// same key, and a close, void or refund by the state of its row. (A new shift
	// is not; the second one shows on the schedule.)
	idempotencyAbandonedAfter = 2 * time.Minute
	idempotencyTTL            = 24 * time.Hour
)

// Idempotency returns a middleware that caches the first response for a
// given (Idempotency-Key, endpoint) tuple. Subsequent requests with the
// same key replay the cached response; mismatched payloads under the
// same key return 409. The endpoint label scopes the dedup key so the
// same UUID can be reused across different operations.
//
// Behaviour:
//   - Missing header → falls through to the handler unchanged.
//   - Header present + cached row + body hash matches → replay the cached
//     status + body, abort the handler.
//   - Header present + cached row + body hash differs → 409 Conflict.
//   - Header present + no cached row → claim the row, run handler, store
//     the response, then return it.
//   - Header present + a row that expired, or whose request never finished →
//     take the row over and run the handler.
//
// Production-grade enough for the bill close / alt-payment flows; if we
// outgrow the SQL backend we can swap in Redis without changing the call
// sites.
func Idempotency(db *gorm.DB, endpoint string) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := strings.TrimSpace(c.GetHeader(IdempotencyHeaderName))
		if key == "" {
			c.Next()
			return
		}
		if len(key) > maxIdempotencyKeyLen {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Idempotency-Key too long"})
			c.Abort()
			return
		}

		// Buffer the body so the downstream handler can still read it.
		body, err := readAndRestoreBody(c)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Failed to read request body"})
			c.Abort()
			return
		}

		hash := sha256Hex(body)

		// Look up an existing row. SELECT first to keep the common-case path
		// (cache hit) cheap; the INSERT happens later only on a miss.
		var existing IdempotencyKey
		err = db.Where("key = ? AND endpoint = ?", key, endpoint).
			First(&existing).Error

		now := time.Now()
		if err == nil && existing.TTLAt.After(now) {
			if existing.RequestHash != hash {
				c.JSON(http.StatusConflict, gin.H{
					"error": "Idempotency-Key already used with a different request body",
				})
				c.Abort()
				return
			}
			// Replay the cached response. ResponseStatus==0 means the
			// original handler is still in flight — return 425 Too Early so
			// the client retries; we deliberately don't block here.
			if existing.ResponseStatus != 0 {
				c.Data(existing.ResponseStatus, "application/json", existing.ResponseBody)
				c.Abort()
				return
			}
			if existing.CreatedAt.After(now.Add(-idempotencyAbandonedAfter)) {
				c.JSON(http.StatusTooEarly, gin.H{
					"error": "Original request still in flight — retry shortly",
				})
				c.Abort()
				return
			}
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			// DB error — let the handler run unmemoized rather than blocking
			// a real operator action. We log via the gin error chain so the
			// observability layer picks it up.
			_ = c.Error(err)
			c.Next()
			return
		}

		// Claim the row with a pending (status=0) marker. Two concurrent
		// retries race to claim it, and the loser is told to retry.
		row := IdempotencyKey{
			ID:             existing.ID,
			Key:            key,
			Endpoint:       endpoint,
			BusinessID:     extractBusinessID(c),
			RequestHash:    hash,
			ResponseStatus: 0,
			CreatedAt:      now,
			TTLAt:          now.Add(idempotencyTTL),
		}
		claimed, err := claimIdempotencyRow(db, &row, now)
		if err != nil {
			_ = c.Error(err)
			c.Next()
			return
		}
		if !claimed {
			c.JSON(http.StatusTooEarly, gin.H{
				"error": "Concurrent request with same Idempotency-Key — retry shortly",
			})
			c.Abort()
			return
		}

		// A handler that panics must not leave the row pending. The panic goes on
		// to gin.Recovery.
		returned := false
		defer func() {
			if !returned {
				_ = db.Delete(&IdempotencyKey{}, "id = ?", row.ID).Error
			}
		}()

		// Capture the handler's response so we can persist it for replay.
		writer := &capturingResponseWriter{ResponseWriter: c.Writer}
		c.Writer = writer

		c.Next()
		returned = true

		// Don't store partial responses if the handler aborted with no
		// status — let the row TTL out and the client retry.
		status := writer.Status()
		if status == 0 {
			status = http.StatusInternalServerError
		}

		// Auth-gate rejections (401/403) must not consume the key: the
		// credential lives in headers (X-Manager-Pin, bearer token), which
		// are not part of the request hash, so the same key + body can
		// legitimately succeed on retry once credentials are supplied.
		// Caching the rejection would replay it and permanently block the
		// retry (the manager-PIN probe→retry flow hits exactly this).
		// Delete the claimed row — leaving it pending (status=0) would send
		// the retry down the 425 still-in-flight path instead.
		// Only persist a terminal, deterministic, safe-to-replay outcome (2xx and
		// 4xx that the same request always gets). Anything else releases the key so the operator's
		// automatic retry re-runs the handler instead of replaying a stale failure:
		//   - 401/403: credential lives in headers (not the request hash), so the
		//     same key+body can legitimately succeed once creds are supplied.
		//   - 409: depends on state that changes, such as a closed cash register or a
		//     share another guest holds. Staff fix it and press the button again. A
		//     handler answers 409 instead of acting, so running it again is safe.
		//   - >=500: a transient infra error (DB hiccup) must not become a 24h hard
		//     fail on bill close/void/refund — the whole reason the key exists is to
		//     let the retry succeed once the condition clears.
		//   - 408/425/429: in-flight / too-early / rate-limited are retry-now signals,
		//     not final answers; caching them would replay the stall.
		if status == http.StatusUnauthorized ||
			status == http.StatusForbidden ||
			status == http.StatusRequestTimeout ||
			status == http.StatusConflict ||
			status == http.StatusTooEarly ||
			status == http.StatusTooManyRequests ||
			status >= http.StatusInternalServerError {
			if delErr := db.Delete(&IdempotencyKey{}, "id = ?", row.ID).Error; delErr != nil {
				_ = c.Error(delErr)
			}
			return
		}

		// Persist the captured response. Errors here aren't fatal — the
		// client already got their response — but we surface them via the
		// gin error chain so the observability layer can alert.
		if updateErr := db.Model(&IdempotencyKey{}).
			Where("id = ?", row.ID).
			Updates(map[string]interface{}{
				"response_status": status,
				"response_body":   writer.body.Bytes(),
			}).Error; updateErr != nil {
			_ = c.Error(updateErr)
		}
	}
}

// claimIdempotencyRow marks row as in flight and reports whether this request
// got it. A row with an ID already exists, expired or abandoned as of now, and
// is taken over; of several requests that try, one succeeds.
func claimIdempotencyRow(db *gorm.DB, row *IdempotencyKey, now time.Time) (bool, error) {
	if row.ID != 0 {
		result := db.Model(&IdempotencyKey{}).
			Where("id = ?", row.ID).
			Where("ttl_at <= ? OR (response_status = 0 AND created_at <= ?)", now, now.Add(-idempotencyAbandonedAfter)).
			Updates(map[string]interface{}{
				"business_id":     row.BusinessID,
				"request_hash":    row.RequestHash,
				"response_status": 0,
				"response_body":   nil,
				"created_at":      row.CreatedAt,
				"ttl_at":          row.TTLAt,
			})
		return result.RowsAffected == 1, result.Error
	}
	err := db.Create(row).Error
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "duplicate") {
		return false, nil
	}
	return err == nil, err
}

// PurgeExpiredIdempotencyKeys deletes the rows no retry can use any more, in
// batches so that a large backlog does not hold locks for long.
func PurgeExpiredIdempotencyKeys(db *gorm.DB) error {
	const batch = 1000
	now := time.Now()
	for {
		result := db.Where("id IN (?)",
			db.Model(&IdempotencyKey{}).Select("id").Where("ttl_at <= ?", now).Order("ttl_at").Limit(batch),
		).Delete(&IdempotencyKey{})
		if result.Error != nil || result.RowsAffected < batch {
			return result.Error
		}
	}
}

// extractBusinessID pulls the business id from the gin context if a
// previous middleware stored it. Bill routes set "business_id" via
// RequireBillBusinessAccess; we don't require it (the dedup key is the
// authoritative scope) but storing it makes audit queries cheaper.
func extractBusinessID(c *gin.Context) *uint {
	if v, ok := c.Get("business_id"); ok {
		switch id := v.(type) {
		case uint:
			return &id
		case uint64:
			u := uint(id)
			return &u
		case int:
			if id >= 0 {
				u := uint(id)
				return &u
			}
		case int64:
			if id >= 0 {
				u := uint(id)
				return &u
			}
		}
	}
	return nil
}

// readAndRestoreBody reads c.Request.Body into memory and replaces it
// with a fresh ReadCloser so the downstream handler still sees the body.
func readAndRestoreBody(c *gin.Context) ([]byte, error) {
	if c.Request.Body == nil {
		return nil, nil
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxBodySize+1))
	if err != nil {
		return nil, err
	}
	_ = c.Request.Body.Close()
	if len(body) > maxBodySize {
		return nil, errors.New("request body too large for idempotency middleware")
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	return body, nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// capturingResponseWriter intercepts the response body so the middleware
// can persist it for replay. It still forwards everything to the actual
// gin writer so the client sees the original response without delay.
type capturingResponseWriter struct {
	gin.ResponseWriter
	body bytes.Buffer
}

func (w *capturingResponseWriter) Write(b []byte) (int, error) {
	w.body.Write(b)
	return w.ResponseWriter.Write(b)
}

func (w *capturingResponseWriter) WriteString(s string) (int, error) {
	w.body.WriteString(s)
	return w.ResponseWriter.WriteString(s)
}
