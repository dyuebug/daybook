package reminders

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"net/http"

	"daybook/backend/internal/webapi"
)

const revisionPrefix = "reminders.revision."

var errSettingsChanged = errors.New("设置已变更，请保留输入并刷新核对后再保存")

// 新页面提交原先读到的版本。兼容旧客户端无版本写入，但此类写入也会推进版本。
func revisions(db *sql.DB) (map[string]string, error) {
	versions := map[string]string{"pair": "", "feed": "", "channel.qq": "", "channel.feishu": "", "channel.dingtalk": "", "channel.email": "", "channel.wecom": ""}
	rows, err := db.Query("SELECT key,value FROM prefs WHERE key GLOB ?", revisionPrefix+"*")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		key = key[len(revisionPrefix):]
		if key != "pair" && key != "feed" {
			key = "channel." + key
		}
		if _, ok := versions[key]; ok {
			versions[key] = value
		}
	}
	return versions, rows.Err()
}

func checkInstance(w http.ResponseWriter, db *sql.DB, instance *string) bool {
	if instance == nil {
		return true
	}
	var current string
	if db.QueryRow("SELECT value FROM prefs WHERE key='tasks.instance'").Scan(&current) != nil || current == "" || current != *instance {
		conflict(w, "INSTANCE_CONFLICT", "数据实例已变更，请保留输入并重新加载")
		return false
	}
	return true
}

func conflict(w http.ResponseWriter, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusConflict)
	webapi.Reply(w, map[string]string{"code": code, "error": message})
}

func checkRevision(tx *sql.Tx, key string, want *string) error {
	if want == nil {
		return nil
	}
	var actual string
	err := tx.QueryRow("SELECT COALESCE((SELECT value FROM prefs WHERE key=?),'')", revisionPrefix+key).Scan(&actual)
	if err != nil {
		return err
	}
	if *want != actual {
		return errSettingsChanged
	}
	return nil
}

func nextRevision(tx *sql.Tx, key string, want *string) error {
	if err := checkRevision(tx, key, want); err != nil {
		return err
	}
	return requireOne(tx.Exec("INSERT OR REPLACE INTO prefs(key,value) VALUES(?,?)", revisionPrefix+key, rand.Text()))
}

func requireOne(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("配置未更新，请重新加载并检查本机数据")
	}
	return nil
}

func (a *Service) rotate(key string, revision *string) error {
	tx, err := a.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = nextRevision(tx, key, revision); err != nil {
		return err
	}
	if err = requireOne(tx.Exec("UPDATE prefs SET value=? WHERE key=?", rand.Text()+rand.Text(), key)); err != nil {
		return err
	}
	return tx.Commit()
}
