package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Тексты релиза 115 зафиксированы здесь независимо от текущих сообщений сервера.
func migrateDiagnostics115(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `ALTER TABLE agents ADD COLUMN error_code TEXT NOT NULL DEFAULT '';
 UPDATE agents SET error_code=CASE
        WHEN error='The container in Proxmox no longer matches what brood created: its description, disk or network was changed, or it left the brood resource pool. brood changed nothing. Restore the container in Proxmox or delete the agent.' THEN 'ownership'
        WHEN error='Proxmox refused the operation because the brood API token lacks a permission. Nothing was changed. An administrator should check the roles of the token, then retry.' THEN 'permission'
        WHEN error='Proxmox started the operation and reported that it failed. Open the task log of the container in Proxmox for the reason, then retry or delete the agent.' THEN 'task_failed'
        WHEN error='Proxmox is still working on the operation. brood keeps waiting; no action is needed.' THEN 'task_pending'
        WHEN error='The container is running but does not answer over SSH yet. brood installs the agent as soon as it answers; no action is needed.' THEN 'agent_waiting'
        WHEN error='Proxmox did not confirm whether the operation started: the request failed or timed out. brood does not repeat it blindly. If the container does not exist in Proxmox, delete the agent; otherwise wait and reload.' THEN 'uncertain'
        WHEN error='brood could not reach Proxmox to check the container. It retries automatically; no action is needed unless this persists.' THEN 'provider_unavailable'
        WHEN error='The agent did not connect within two minutes after its container started. Stop and start the agent; if it repeats, check the brood-agent service in the container console in Proxmox.' THEN 'agent_not_connected'
        WHEN instr(error,'No clone was submitted. ')=1 THEN 'clone_refused'
        WHEN instr(error,'agent installation failed')=1 THEN 'agent_install'
        ELSE 'other' END WHERE error<>'';
 PRAGMA user_version=116`)
	if err != nil {
		return fmt.Errorf("migrate agent diagnostics from schema 115: %w", err)
	}
	return nil
}
