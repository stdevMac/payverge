//go:build whatsapp

package services

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go.mau.fi/whatsmeow/proto/waAdv"
	"go.mau.fi/whatsmeow/types"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

// A manager without its session tables shows a QR code that can never pair, so
// startup must report the failure. SQLite cannot run the Postgres table setup.
func TestNewWhatsAppManagerFailsWithoutSessionTables(t *testing.T) {
	t.Setenv("WHATSAPP_STORE_NAME", "")
	g, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	require.NoError(t, err)
	previous := database.GetDB()
	database.SetTestDB(g)
	t.Cleanup(func() { database.SetTestDB(previous) })

	manager, err := NewWhatsAppManager(database.GetDBWrapper(), nil)
	require.ErrorContains(t, err, "create whatsapp session tables")
	require.Nil(t, manager)
}

// Pairing ends with an INSERT into whatsmeow_device.
func TestWhatsAppStoreSavesPairedDevice_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping Postgres container test in -short")
	}
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	sqlDB, err := pg.DB.DB()
	require.NoError(t, err)

	before, err := database.SchemaFingerprintSHA(pg.DB)
	require.NoError(t, err)

	container, err := openWhatsAppStore(sqlDB, "payverge_whatsapp_store")
	require.NoError(t, err)

	jid := types.NewADJID("5491100000000", 0, 1)
	device := container.NewDevice()
	device.ID = &jid
	device.Account = &waAdv.ADVSignedDeviceIdentity{
		Details:             []byte("details"),
		AccountSignature:    make([]byte, 64),
		AccountSignatureKey: make([]byte, 32),
		DeviceSignature:     make([]byte, 64),
	}
	require.NoError(t, container.PutDevice(ctx, device))

	// A restart runs the upgrade again and must keep the paired device.
	container, err = openWhatsAppStore(sqlDB, "")
	require.NoError(t, err)
	saved, err := container.GetDevice(ctx, jid)
	require.NoError(t, err)
	require.NotNil(t, saved)

	// The startup drift check must not see the library's tables.
	after, err := database.SchemaFingerprintSHA(pg.DB)
	require.NoError(t, err)
	require.Equal(t, before, after)
}
