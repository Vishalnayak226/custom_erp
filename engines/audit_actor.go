package engines

import (
	"database/sql"
	"wholeops_erp/db"
)

// Item 406.3: every change to a record writes an audit row (the documents
// triggers in migrations_stage406_2_audit_every_record_change.sql). A
// statement that writes updated_by names that person. One that does not is
// named by the transaction's erp.actor setting, and with neither it is logged
// as "system".
//
// Approval paths name the person here and not in updated_by: updated_by is
// the maker the maker-checker rule reads (madeApprovalRound), so writing the
// approver there would stop them deciding the next round.

// SetAuditActorTx names who the transaction's record changes are made by. It
// lasts until the transaction ends. An empty actor leaves it unset.
func SetAuditActorTx(tx *sql.Tx, actor string) error {
	if actor == "" {
		return nil
	}
	_, err := tx.Exec(`SELECT set_config('erp.actor', $1, true)`, actor)
	return err
}

// execAsActor runs one statement in its own transaction with the actor named
// for its audit row. An empty actor runs it as a plain statement.
func execAsActor(actor, query string, args ...interface{}) (sql.Result, error) {
	if actor == "" {
		return db.DB.Exec(query, args...)
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := SetAuditActorTx(tx, actor); err != nil {
		return nil, err
	}
	res, err := tx.Exec(query, args...)
	if err != nil {
		return nil, err
	}
	return res, tx.Commit()
}
