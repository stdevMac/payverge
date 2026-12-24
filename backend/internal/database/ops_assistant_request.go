package database

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrOpsAssistantRequestInFlight is returned when another worker holds the claim.
var ErrOpsAssistantRequestInFlight = errors.New("ops assistant request already in flight")

// opsAssistantClaimStaleAfter is how long an unfinished claim blocks retries of
// the same request. It is well above the longest ask (classifier plus the agent
// loop's wall clock), so only a claim whose worker died is taken over.
const opsAssistantClaimStaleAfter = 5 * time.Minute

// ClaimOpsAssistantRequest inserts or claims a durable client request ledger row.
// Completed requests return the existing row so retries replay without re-spend;
// failed and abandoned requests are claimed again so a retry can run.
func ClaimOpsAssistantRequest(businessID uint, clientRequestID string) (*OpsAssistantRequest, bool, error) {
	clientRequestID = strings.TrimSpace(clientRequestID)
	if businessID == 0 || clientRequestID == "" {
		return nil, false, fmt.Errorf("business_id and client_request_id required")
	}
	now := time.Now().UTC()
	var existing OpsAssistantRequest
	err := GetDB().Where("business_id = ? AND client_request_id = ?", businessID, clientRequestID).
		First(&existing).Error
	if err == nil {
		return resumeOpsAssistantRequest(&existing, now)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, err
	}

	// Status values must match the chk_ops_assistant_requests_status CHECK:
	// pending | processing | completed | failed.
	row := &OpsAssistantRequest{
		BusinessID:      businessID,
		ClientRequestID: clientRequestID,
		Status:          "processing",
		ClaimToken:      newOpsAssistantClaimToken(now),
		ClaimedAt:       &now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := GetDB().Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "business_id"}, {Name: "client_request_id"}},
		DoNothing: true,
	}).Create(row).Error; err != nil {
		return nil, false, err
	}
	// Re-read in case of race.
	if row.ID == 0 {
		if err := GetDB().Where("business_id = ? AND client_request_id = ?", businessID, clientRequestID).
			First(&existing).Error; err != nil {
			return nil, false, err
		}
		return resumeOpsAssistantRequest(&existing, now)
	}
	return row, false, nil
}

func newOpsAssistantClaimToken(now time.Time) string {
	return fmt.Sprintf("claim_%d", now.UnixNano())
}

// resumeOpsAssistantRequest replays a completed row, or takes over a failed or
// abandoned one. The conditional UPDATE lets exactly one concurrent retry win.
func resumeOpsAssistantRequest(existing *OpsAssistantRequest, now time.Time) (*OpsAssistantRequest, bool, error) {
	if existing.Status == "completed" {
		return existing, true, nil
	}
	token := newOpsAssistantClaimToken(now)
	res := GetDB().Model(&OpsAssistantRequest{}).
		Where("id = ? AND (status = ? OR (status IN ? AND COALESCE(claimed_at, created_at) < ?))",
			existing.ID, "failed", []string{"pending", "processing"}, now.Add(-opsAssistantClaimStaleAfter)).
		Updates(map[string]any{
			"status":      "processing",
			"claim_token": token,
			"claimed_at":  now,
			"error_code":  "",
			"updated_at":  now,
		})
	if res.Error != nil {
		return nil, false, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, false, ErrOpsAssistantRequestInFlight
	}
	existing.Status = "processing"
	existing.ClaimToken = token
	existing.ClaimedAt = &now
	existing.ErrorCode = ""
	existing.UpdatedAt = now
	return existing, false, nil
}

// FailOpsAssistantRequest releases a claim whose run returned no answer, so the
// same client request ID can be retried. threadID and userMsgID (0 when not
// created yet) let the retry continue in the same thread. It is a no-op once
// another worker has taken the claim over.
func FailOpsAssistantRequest(claim *OpsAssistantRequest, threadID, userMsgID uint, errCode string) error {
	updates := map[string]any{
		"status":     "failed",
		"error_code": errCode,
		"updated_at": time.Now().UTC(),
	}
	if threadID != 0 {
		updates["thread_id"] = threadID
	}
	if userMsgID != 0 {
		updates["user_message_id"] = userMsgID
	}
	return GetDB().Model(&OpsAssistantRequest{}).
		Where("id = ? AND claim_token = ? AND status = ?", claim.ID, claim.ClaimToken, "processing").
		Updates(updates).Error
}

// CompleteOpsAssistantRequest marks a claim completed and links message IDs.
func CompleteOpsAssistantRequest(id uint, threadID, userMsgID, assistantMsgID uint, errCode string) error {
	updates := map[string]any{
		"status":               "completed",
		"thread_id":            threadID,
		"user_message_id":      userMsgID,
		"assistant_message_id": assistantMsgID,
		"error_code":           errCode,
		"updated_at":           time.Now().UTC(),
	}
	return GetDB().Model(&OpsAssistantRequest{}).Where("id = ?", id).Updates(updates).Error
}
