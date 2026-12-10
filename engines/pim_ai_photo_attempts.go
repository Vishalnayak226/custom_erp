package engines

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"wholeops_erp/db"
)

// 481.1c (owner, 2026-12-10, both recommended answers approved): a paid AI
// photo is never lost and never paid for twice. Each call to the portal is
// written down before it goes out (ai_photo_attempts). The photo it brings
// back is kept with it until the drive and the draft have it, so a failed
// save is finished by the next Make without a second call, and a month's
// usage counts what was paid even when nothing was saved. A call cut off
// part-way (the server stopped, the run was stopped) may have been paid: it
// is listed as Outcome unknown and is never made again by itself.

const (
	aiAttemptCalling = "Calling" // the call is out
	aiAttemptSaving  = "Saving"  // paid; the photo is being saved now
	aiAttemptPaid    = "Paid"    // paid; the photo waits to be saved
	aiAttemptSaved   = "Saved"   // a ProductMedia draft
	aiAttemptFailed  = "Failed"  // refused; nothing was paid
	aiAttemptLost    = "Lost"    // paid; the photo could not be used or downloaded
	aiAttemptUnknown = "Unknown" // cut off; it may have been paid
	aiAttemptRetried = "Retried" // an Unknown one a person made again
)

// aiAttemptStaleSQL: a call or a save still going after 15 minutes was cut
// off (the portal call, its retry and its download take about 7 at most).
const aiAttemptStaleSQL = `updated_at < CURRENT_TIMESTAMP - INTERVAL '15 minutes'`

// aiAttemptUnknownSQL picks the attempts whose outcome is unknown.
const aiAttemptUnknownSQL = `(status = 'Unknown' OR (status = 'Calling' AND ` + aiAttemptStaleSQL + `))`

// aiAttemptUnsavedSQL picks the attempts that were paid and have no draft.
const aiAttemptUnsavedSQL = `status IN ('Paid', 'Saving', 'Lost')`

func errAIPhotoOutcomeUnknown() error {
	return &ValidationError{Code: "PIM-9407", Message: "Outcome unknown - check the portal's usage before making it again"}
}

// aiPhotoAttempt is one call to the portal, written down before it goes out.
// resume is set when an earlier call's photo was paid and never saved: that
// photo is saved and nothing is called.
type aiPhotoAttempt struct {
	schema string
	id     int64
	resume *openRouterImage
	model  string // the model that made the resumed photo
	month  string // the month it was paid in
}

// beginAIPhotoAttempt claims a paid, unsaved photo for this owner, kind and
// source photo, or writes a new attempt down. Within one run (a retried job)
// a call that was cut off or a photo that was paid and lost is not made
// again: the error says so.
func beginAIPhotoAttempt(schema, jobID, userID string, owner AIPhotoRunOwner, in AIPhotoInstruction, sourceID, model string) (*aiPhotoAttempt, error) {
	a := &aiPhotoAttempt{schema: schema}
	if jobID != "" {
		var id int64
		var status, reason string
		err := db.DB.QueryRow(fmt.Sprintf(`SELECT id, status, reason FROM %s.ai_photo_attempts
			WHERE job_id = $1 AND item = $2 AND instruction = $3 ORDER BY id DESC LIMIT 1`, schema), jobID, owner.Code, in.Key).Scan(&id, &status, &reason)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return nil, err
		case status == aiAttemptCalling || status == aiAttemptUnknown:
			// The run stopped while this call was out. It may have been paid.
			a.id = id
			a.set(aiAttemptUnknown, errAIPhotoOutcomeUnknown().Error(), true)
			return nil, errAIPhotoOutcomeUnknown()
		case status == aiAttemptLost:
			return nil, &ValidationError{Code: "PIM-9407", Message: "paid, but the photo could not be used: " + reason}
		case status == aiAttemptPaid || status == aiAttemptSaving:
			// This run paid for it and stopped while saving: finish the save.
			if ok, err := a.claim(`id = $2 AND status IN ('Paid', 'Saving')`, jobID, id); err != nil || ok {
				return a, err
			}
		}
	}
	if ok, err := a.claim(`id = (SELECT id FROM `+schema+`.ai_photo_attempts
		WHERE item = $2 AND instruction = $3 AND source_media = $4 AND photo IS NOT NULL
			AND (status = 'Paid' OR (status = 'Saving' AND `+aiAttemptStaleSQL+`))
		ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED)`, jobID, owner.Code, in.Key, sourceID); err != nil || ok {
		return a, err
	}
	// A new call. One whose outcome was unknown is now made again by a
	// person (the page warned that it may pay again).
	if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.ai_photo_attempts SET status = 'Retried', updated_at = CURRENT_TIMESTAMP
		WHERE item = $1 AND instruction = $2 AND %s`, schema, aiAttemptUnknownSQL), owner.Code, in.Key); err != nil {
		return nil, err
	}
	err := db.DB.QueryRow(fmt.Sprintf(`INSERT INTO %s.ai_photo_attempts
		(job_id, item, owner_doctype, instruction, source_media, model, maker, status, month, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'Calling', $8, $9) RETURNING id`, schema),
		jobID, owner.Code, owner.Doctype, in.Key, sourceID, model, in.Maker, SaaSUsagePeriod(time.Now()), userID).Scan(&a.id)
	if err != nil {
		return nil, err
	}
	return a, nil
}

// claim takes a paid photo to save (status Saving, this run's job). where
// picks the row; its arguments follow the job id.
func (a *aiPhotoAttempt) claim(where string, jobID string, args ...interface{}) (bool, error) {
	var photo []byte
	var cost sql.NullFloat64
	img := openRouterImage{}
	err := db.DB.QueryRow(fmt.Sprintf(`UPDATE %s.ai_photo_attempts SET status = 'Saving', job_id = $1, updated_at = CURRENT_TIMESTAMP
		WHERE %s RETURNING id, photo, tokens_in, tokens_out, tokens, cost_usd, model, month`, a.schema, where), append([]interface{}{jobID}, args...)...).
		Scan(&a.id, &photo, &img.TokensIn, &img.TokensOut, &img.Tokens, &cost, &a.model, &a.month)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	img.Bytes, img.CostUSD, img.HasCost = photo, cost.Float64, cost.Valid
	a.resume = &img
	return true, nil
}

// paid keeps the portal's photo and its cost with the attempt, before any
// save is tried.
func (a *aiPhotoAttempt) paid(img openRouterImage) error {
	var cost interface{}
	if img.HasCost {
		cost = img.CostUSD
	}
	photo := img.Bytes
	if len(photo) > imageDriveMaxObject {
		photo = nil // too large for the drive: it is refused next and marked Lost
	}
	_, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.ai_photo_attempts SET status = 'Saving', photo = $2, tokens_in = $3, tokens_out = $4, tokens = $5,
		cost_usd = $6, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, a.schema), a.id, photo, img.TokensIn, img.TokensOut, img.Tokens, cost)
	return err
}

// callFailed records a call that brought no photo back: cut off (it may have
// been paid), paid but nothing usable came, or refused (nothing paid).
func (a *aiPhotoAttempt) callFailed(cutOff bool, img openRouterImage, cause error) {
	status := aiAttemptFailed
	switch {
	case cutOff:
		status = aiAttemptUnknown
	case img.HasCost || img.Tokens > 0:
		status = aiAttemptLost
	}
	var cost interface{}
	if img.HasCost {
		cost = img.CostUSD
	}
	_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.ai_photo_attempts SET status = $2, reason = $3, tokens_in = $4, tokens_out = $5, tokens = $6,
		cost_usd = $7, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, a.schema), a.id, status, attemptReason(cause), img.TokensIn, img.TokensOut, img.Tokens, cost)
}

// unsaved hands a paid photo back to wait for the next Make (the drive or
// the database failed), or marks it lost when the photo itself was refused.
func (a *aiPhotoAttempt) unsaved(lost bool, cause error) {
	if lost {
		a.set(aiAttemptLost, attemptReason(cause), true)
		return
	}
	a.set(aiAttemptPaid, attemptReason(cause), false)
}

func (a *aiPhotoAttempt) set(status, reason string, dropPhoto bool) {
	_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.ai_photo_attempts SET status = $2, reason = $3,
		photo = CASE WHEN $4 THEN NULL ELSE photo END, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, a.schema), a.id, status, reason, dropPhoto)
}

// savedTx marks the attempt saved in the transaction that writes its draft.
func (a *aiPhotoAttempt) savedTx(tx *sql.Tx, mediaID string) error {
	_, err := tx.Exec(fmt.Sprintf(`UPDATE %s.ai_photo_attempts SET status = 'Saved', photo = NULL, media_id = $2, reason = '',
		updated_at = CURRENT_TIMESTAMP WHERE id = $1`, a.schema), a.id, mediaID)
	return err
}

func attemptReason(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

// AIPhotoUnknown is a design's or item's photo whose call was cut off: it
// may have been paid. Make warns before making it again.
type AIPhotoUnknown struct {
	Code        string `json:"code"`
	Instruction string `json:"instruction"`
	At          string `json:"at"`
}

// aiPhotoUnknowns lists the photos whose outcome is unknown, newest first.
func aiPhotoUnknowns(schema string) ([]AIPhotoUnknown, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT item, instruction, MAX(updated_at) FROM %s.ai_photo_attempts
		WHERE %s GROUP BY item, instruction ORDER BY 3 DESC LIMIT 100`, schema, aiAttemptUnknownSQL))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AIPhotoUnknown
	for rows.Next() {
		var u AIPhotoUnknown
		var at time.Time
		if err := rows.Scan(&u.Code, &u.Instruction, &at); err != nil {
			return nil, err
		}
		u.At = at.UTC().Format(time.RFC3339)
		out = append(out, u)
	}
	return out, rows.Err()
}
