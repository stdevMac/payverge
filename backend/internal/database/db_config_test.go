package database

import (
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// An operator may choose any DB_PASSWORD; it must reach PostgreSQL unchanged
// and must not spill into the settings after it.
func TestDbConfigDSN_KeepsEveryPassword(t *testing.T) {
	for _, password := range []string{
		"plain", "", "two words", "it's", `back\slash`, "a=b", "'q", `trail\`, `\'`, `\\'x`,
		"p@ss/w?rd#%", "x host=evil", "ñandú",
	} {
		cfg, err := pgx.ParseConfig(NewConfig("db", "5432", "payverge", password, "payverge_db", "disable").dsn())
		require.NoError(t, err, "password %q", password)
		require.Equal(t, password, cfg.Password)
		require.Equal(t, "db", cfg.Host)
		require.Equal(t, uint16(5432), cfg.Port)
		require.Equal(t, "payverge", cfg.User)
		require.Equal(t, "payverge_db", cfg.Database)
		require.Nil(t, cfg.TLSConfig)
		require.Equal(t, "UTC", cfg.RuntimeParams["TimeZone"])
	}
}
