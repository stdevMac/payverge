package database

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupAIHistoryDeleteDB(t *testing.T) *gorm.DB {
	t.Helper()
	gormDB, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := gormDB.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, gormDB.AutoMigrate(
		&OpsAssistantThread{},
		&OpsAssistantMessage{},
		&OpsAssistantToolCall{},
		&OpsAssistantRequest{},
		&DirectorConsoleThread{},
		&DirectorConsoleMessage{},
		&DirectorToolCall{},
		&DirectorProposedAction{},
		&DirectorActionAudit{},
	))
	SetTestDB(gormDB)
	return gormDB
}

func TestPermanentlyDeleteDirectorConsoleThread(t *testing.T) {
	setupAIHistoryDeleteDB(t)
	thread, err := CreateDirectorConsoleThread(5, "strategy", "en")
	require.NoError(t, err)
	require.NoError(t, SaveDirectorConsoleMessage(&DirectorConsoleMessage{
		ThreadID: thread.ID, BusinessID: 5, Role: DirectorMessageRoleUser, Content: "how are sales?",
	}))

	require.ErrorIs(t, PermanentlyDeleteDirectorConsoleThread(9, thread.ID), ErrAIHistoryNotFound)
	require.NoError(t, PermanentlyDeleteDirectorConsoleThread(5, thread.ID))

	var count int64
	require.NoError(t, db.Model(&DirectorConsoleThread{}).Count(&count).Error)
	require.Equal(t, int64(0), count)
}

// model_name is varchar(64) and self-hosted model names can be longer; on
// PostgreSQL the insert failed and the finished answer was lost.
func TestAssistantMessagesFitLongModelNames(t *testing.T) {
	gormDB := setupAIHistoryDeleteDB(t)
	model := "hf.co/" + strings.Repeat("m", 80)
	want := model[:63] + "…"

	thread, err := CreateDirectorConsoleThread(5, "strategy", "en")
	require.NoError(t, err)
	saved := &DirectorConsoleMessage{ThreadID: thread.ID, BusinessID: 5, Role: DirectorMessageRoleAssistant, Content: "a", ModelName: model}
	require.NoError(t, SaveDirectorConsoleMessage(saved))
	replacement := &DirectorConsoleMessage{ThreadID: thread.ID, BusinessID: 5, Role: DirectorMessageRoleAssistant, Content: "b", ModelName: model}
	require.NoError(t, ReplaceDirectorConsoleTrailingAssistant([]uint{saved.ID}, replacement))
	var director DirectorConsoleMessage
	require.NoError(t, gormDB.First(&director, replacement.ID).Error)
	require.Equal(t, want, saved.ModelName)
	require.Equal(t, want, director.ModelName)

	msg := &OpsAssistantMessage{ThreadID: 1, BusinessID: 5, Role: OpsAssistantRoleAssistant, Content: "a", ModelName: model}
	require.NoError(t, SaveOpsAssistantMessage(msg))
	var ops OpsAssistantMessage
	require.NoError(t, gormDB.First(&ops, msg.ID).Error)
	require.Equal(t, want, ops.ModelName)
}
