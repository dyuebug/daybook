package records

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

// MilestonePrefix 和 MilestoneSwitch 同时用于事件读写和提醒调度。
const (
	MilestonePrefix = "countdown.milestones."
	MilestoneSwitch = MilestonePrefix + "enabled"
)

// MilestoneOptions 只保存计算规则，原始日期始终从 records 读取。
type MilestoneOptions struct {
	Enabled bool   `json:"enabled"`
	Days    []int  `json:"days"`
	Annual  bool   `json:"annual"`
	Mode    string `json:"mode"`
	Remind  bool   `json:"remind"`
	Time    string `json:"time"`
}

// Validate 校验保存或读取的里程碑规则，补全未指定的计数方式和空列表。
func (m *MilestoneOptions) Validate() error {
	if m == nil {
		return errors.New("请提供里程碑设置")
	}
	if m.Mode == "" {
		m.Mode = "elapsed"
	}
	if m.Mode != "elapsed" && m.Mode != "ordinal" {
		return errors.New("里程碑计数方式无效")
	}
	if len(m.Days) > 128 {
		return errors.New("最多设置 128 个里程碑天数")
	}
	if m.Enabled && !m.Annual && len(m.Days) == 0 {
		return errors.New("请至少选择一个里程碑或开启整周年")
	}
	seen := make(map[int]bool, len(m.Days))
	for _, day := range m.Days {
		if day < 1 || day > 3000000 || seen[day] {
			return errors.New("里程碑天数须为 1–3000000 之间不重复的整数")
		}
		seen[day] = true
	}
	if m.Days == nil {
		m.Days = []int{}
	}
	if m.Remind || m.Time != "" {
		t, err := time.Parse("15:04", m.Time)
		if err != nil || t.Format("15:04") != m.Time {
			return errors.New("请填写有效的里程碑提醒时间")
		}
	}
	return nil
}

func setMilestoneSwitch(db *sql.DB, enabled *bool) error {
	if enabled == nil {
		return errors.New("请指定是否启用特殊里程碑")
	}
	value := "0"
	if *enabled {
		value = "1"
	}
	_, err := db.Exec("INSERT OR REPLACE INTO prefs(key,value) VALUES(?,?)", MilestoneSwitch, value)
	return err
}

// 单独编辑时仅写偏好。检查事件与写入在同一语句中，删除事件后无法再写入孤立设置。
func saveMilestones(db interface {
	Exec(string, ...any) (sql.Result, error)
}, id int64, m *MilestoneOptions) error {
	if id <= 0 {
		return errors.New("倒数日编号无效")
	}
	if err := m.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	result, err := db.Exec(`INSERT OR REPLACE INTO prefs(key,value)
		SELECT ?,? FROM records WHERE id=? AND kind='count'`, MilestonePrefix+strconv.FormatInt(id, 10), string(raw), id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return errCountdownMissing
	}
	return err
}
