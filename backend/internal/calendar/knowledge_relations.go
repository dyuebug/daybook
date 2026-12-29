package calendar

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
)

// 进程重启后失效引用须重新读取。已成功写入的重试仍由 calendar_requests 先确认。
var relationSecret = []byte(rand.Text())

type KnowledgeRelation struct {
	Kind           string `json:"kind"`
	TargetInstance string `json:"targetInstance"`
	TargetID       string `json:"targetId,omitempty"`
	BookID         string `json:"bookId,omitempty"`
	Title          string `json:"title,omitempty"`
	Version        int64  `json:"version,omitempty"`
	Unavailable    bool   `json:"unavailable,omitempty"`
	RelationRef    string `json:"relationRef,omitempty"`
}

func knowledgeInstance(ctx context.Context, tx *sql.Tx) (string, error) {
	var instance string
	err := tx.QueryRowContext(ctx, "SELECT instance_id FROM kb_scope WHERE id=1").Scan(&instance)
	if err == nil && instance == "" {
		return "", ErrInstance
	}
	return instance, err
}

func KnowledgeRelations(ctx context.Context, tx *sql.Tx, event Event, key string) ([]KnowledgeRelation, error) {
	instance, err := knowledgeInstance(ctx, tx)
	if err != nil {
		return nil, err
	}
	list := []KnowledgeRelation{}
	err = visitKnowledge(ctx, tx, event, key, instance, func(item KnowledgeRelation, _, _ string) {
		list = append(list, item)
	})
	return list, err
}

// 只连接同一知识库实例下可见的文档元数据。旧实例和隐藏文档的标识仅供事务内解除关系使用。
func visitKnowledge(ctx context.Context, tx *sql.Tx, event Event, key, instance string, visit func(KnowledgeRelation, string, string)) error {
	rows, err := tx.QueryContext(ctx, `SELECT l.target_instance,l.target_id,
 coalesce(n.book_id,''),coalesce(n.title,''),coalesce(n.revision,0)
 FROM calendar_event_relations l
 LEFT JOIN kb_nodes n ON l.target_instance=? AND n.id=l.target_id AND n.kind='document'
 AND EXISTS(SELECT 1 FROM kb_visible_edits v WHERE v.id=l.target_id)
 WHERE l.event_id=? AND l.original_key=? AND l.target_kind='knowledge'
 ORDER BY l.target_instance,l.target_id`, instance, event.ID, key)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		item := KnowledgeRelation{Kind: "knowledge", TargetInstance: instance}
		var stored, id string
		if err = rows.Scan(&stored, &id, &item.BookID, &item.Title, &item.Version); err != nil {
			return err
		}
		if item.Version > 0 {
			item.TargetID = id
		} else {
			// 绑定日程、原实例键、日程版本和当前库，不能将旧页面的引用移用到另一条关联。
			mac := hmac.New(sha256.New, relationSecret)
			if err = json.NewEncoder(mac).Encode([]any{event.UID, event.ID, key, event.Version, instance, stored, id}); err != nil {
				return err
			}
			item.Unavailable = true
			item.RelationRef = hex.EncodeToString(mac.Sum(nil))
		}
		visit(item, stored, id)
	}
	return rows.Err()
}

func (r *changeRelation) knowledgeTarget(tx *sql.Tx, event Event, op string) (string, string, error) {
	instance, err := knowledgeInstance(r.ctx, tx)
	if err != nil {
		return "", "", err
	}
	if instance != r.TargetInstance {
		return "", "", ErrInstance
	}
	if r.RelationRef == "" {
		if r.TargetVersion < 1 || r.TargetID == "" || !textOK(r.TargetID, 512) {
			return "", "", ErrInvalid
		}
		err = r.checkVersion(tx.QueryRowContext(r.ctx, `SELECT n.revision FROM kb_visible_edits v
 JOIN kb_nodes n ON n.id=v.id WHERE v.id=? AND v.kind='document'`, r.TargetID))
		return instance, r.TargetID, err
	}
	if op != "relations/unlink" || r.TargetID != "" || r.TargetVersion != 0 || len(r.RelationRef) != sha256.Size*2 {
		return "", "", ErrInvalid
	}
	var foundInstance, foundID string
	err = visitKnowledge(r.ctx, tx, event, r.OccurrenceID, instance, func(item KnowledgeRelation, stored, id string) {
		if item.Unavailable && hmac.Equal([]byte(item.RelationRef), []byte(r.RelationRef)) {
			foundInstance, foundID = stored, id
		}
	})
	if err == nil && foundID == "" {
		err = ErrVersion
	}
	return foundInstance, foundID, err
}
