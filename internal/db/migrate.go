package db

import (
	"database/sql"
	_ "embed"
	"fmt"
)

//go:embed schema.sql
var schemaV1 string

//go:embed schema_v2.sql
var schemaV2 string

//go:embed schema_v3.sql
var schemaV3 string

//go:embed schema_v4.sql
var schemaV4 string

//go:embed schema_v5.sql
var schemaV5 string

//go:embed schema_v6.sql
var schemaV6 string

//go:embed schema_v7.sql
var schemaV7 string

//go:embed schema_v8.sql
var schemaV8 string

//go:embed schema_v9.sql
var schemaV9 string

//go:embed schema_v10.sql
var schemaV10 string

//go:embed schema_v11.sql
var schemaV11 string

//go:embed schema_v12.sql
var schemaV12 string

//go:embed schema_v13.sql
var schemaV13 string

//go:embed schema_v14.sql
var schemaV14 string

//go:embed schema_v15.sql
var schemaV15 string

//go:embed schema_v16.sql
var schemaV16 string

//go:embed schema_v17.sql
var schemaV17 string

//go:embed schema_v18.sql
var schemaV18 string

//go:embed schema_v19.sql
var schemaV19 string

//go:embed schema_v20.sql
var schemaV20 string

//go:embed schema_v21.sql
var schemaV21 string

//go:embed schema_v22.sql
var schemaV22 string

//go:embed schema_v23.sql
var schemaV23 string

//go:embed schema_v24.sql
var schemaV24 string

//go:embed schema_v25.sql
var schemaV25 string

//go:embed schema_v26.sql
var schemaV26 string

//go:embed schema_v27.sql
var schemaV27 string

//go:embed schema_v28.sql
var schemaV28 string

// steps[i] upgrades user_version i -> i+1; schema.sql is step 0, schema_v2.sql
// is step 1, and so on.
var steps = []string{schemaV1, schemaV2, schemaV3, schemaV4, schemaV5, schemaV6, schemaV7, schemaV8, schemaV9, schemaV10,
	schemaV11, schemaV12, schemaV13, schemaV14, schemaV15, schemaV16, schemaV17, schemaV18, schemaV19, schemaV20, schemaV21, schemaV22, schemaV23, schemaV24, schemaV25, schemaV26, schemaV27, schemaV28}

const schemaVersion = 28

// migrate applies each pending step in its own transaction, bumping
// user_version inside that transaction so a failure leaves the DB at the
// last good version.
func migrate(d *sql.DB) error {
	var v int
	if err := d.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v > len(steps) {
		return fmt.Errorf("database is newer than this build (schema v%d, this build knows up to v%d)", v, len(steps))
	}
	for i := v; i < len(steps); i++ {
		if err := applyStep(d, i); err != nil {
			return fmt.Errorf("migrate to v%d: %w", i+1, err)
		}
	}
	return nil
}

func applyStep(d *sql.DB, i int) error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(steps[i]); err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
		return err
	}
	return tx.Commit()
}
