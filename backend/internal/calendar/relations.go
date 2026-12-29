package calendar

import (
	"context"
	"database/sql"
)

// 已删除的备忘录不参与重排。知识库回收站及换库失效项仍随实例保留，支持安全解除。
const activeRelation = `(l.target_kind!='note' OR (l.target_instance=(SELECT value FROM prefs WHERE key='tasks.instance')
 AND EXISTS(SELECT 1 FROM records r JOIN note_meta m ON m.record_id=r.id WHERE r.kind='note' AND r.id=l.target_id)))`

type changeRelation struct {
	command
	OccurrenceID   string `json:"occurrenceId"`
	Kind           string `json:"kind"`
	TargetID       string `json:"targetId"`
	TargetInstance string `json:"targetInstance"`
	TargetVersion  int64  `json:"targetVersion"`
	RelationRef    string `json:"relationRef,omitempty"`
	ctx            context.Context
}

func (r *changeRelation) apply(tx *sql.Tx, op string, now int64) (string, error) {
	if r.OccurrenceID == "" || r.TargetInstance == "" || r.Kind != "note" && r.Kind != "knowledge" {
		return "", ErrInvalid
	}
	event, _, err := target(r.ctx, tx, r.command, "one", r.OccurrenceID)
	if err != nil {
		return "", err
	}
	instance, id := r.TargetInstance, r.TargetID
	if r.Kind == "knowledge" {
		instance, id, err = r.knowledgeTarget(tx, event, op)
	} else {
		err = r.checkNote(tx)
	}
	if err != nil {
		return "", err
	}
	query := `DELETE FROM calendar_event_relations WHERE event_id=? AND original_key=? AND target_kind=? AND target_instance=? AND target_id=?`
	if op == "relations/link" {
		query = `INSERT INTO calendar_event_relations(event_id,original_key,target_kind,target_instance,target_id)
 VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`
	}
	if err := updated(tx.ExecContext(r.ctx, query, r.ID, r.OccurrenceID, r.Kind, instance, id)); err != nil {
		return "", err
	}
	return r.ID, updated(tx.ExecContext(r.ctx, `UPDATE calendar_events SET updated_at=?,version=version+1
 WHERE id=? AND version=? AND deleted_at IS NULL`, now, r.ID, r.Version))
}

func (r *changeRelation) checkNote(tx *sql.Tx) error {
	if r.TargetVersion < 1 || !ValidID(r.TargetID) || r.RelationRef != "" {
		return ErrInvalid
	}
	if r.TargetInstance != r.Instance {
		return ErrInstance
	}
	return r.checkVersion(tx.QueryRowContext(r.ctx, `SELECT m.version FROM records r JOIN note_meta m ON m.record_id=r.id
 WHERE r.kind='note' AND r.id=?`, r.TargetID))
}

func (r *changeRelation) checkVersion(row *sql.Row) error {
	var version int64
	if err := row.Scan(&version); err == sql.ErrNoRows {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if version != r.TargetVersion {
		return ErrVersion
	}
	return nil
}
