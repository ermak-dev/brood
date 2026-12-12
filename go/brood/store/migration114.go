package store

import (
	"context"
	"database/sql"
	"fmt"
)

// В 114 только точный префикс своей стадии с разделителем «: » или
// метка без текста означали, что запрос ещё не уходил в Proxmox.
func migrateSubmission114(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `ALTER TABLE agents ADD COLUMN unsent INTEGER NOT NULL DEFAULT 0 CHECK (unsent = 0 OR (unsent = 1 AND stage IN ('stop','delete') AND upid = ''));
 UPDATE agents SET unsent=1, error=substr(error,length(stage || ' not requested: ')+1)
 WHERE upid='' AND stage IN ('stop','delete') AND
 (error=stage || ' not requested' OR instr(error,stage || ' not requested: ')=1);
 PRAGMA user_version=115`)
	if err != nil {
		return fmt.Errorf("migrate agent submission state from schema 114: %w", err)
	}
	return nil
}
