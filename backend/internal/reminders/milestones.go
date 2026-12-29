package reminders

import (
	"database/sql/driver"
	"encoding/json"

	"daybook/backend/internal/countdate"
	"daybook/backend/internal/records"
	"modernc.org/sqlite"
)

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("daybook_milestone", 4, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		anchor, _ := args[0].(string)
		day, _ := args[1].(string)
		clock, _ := args[2].(string)
		raw, _ := args[3].(string)
		var opts records.MilestoneOptions
		if json.Unmarshal([]byte(raw), &opts) != nil || !opts.Enabled || !opts.Remind || opts.Time != clock || opts.Validate() != nil {
			return "", nil
		}
		return countdate.Milestone(anchor, day, opts.Mode, opts.Days, opts.Annual), nil
	})
}

const milestoneEnabled = `coalesce((SELECT value FROM prefs WHERE key='` + records.MilestoneSwitch + `'),'1')='1'`
const milestoneLabel = `CASE WHEN r.kind='count' AND m.archived=0 AND ms.value IS NOT NULL AND ` + milestoneEnabled + `
 THEN daybook_milestone(r.date,d.date,d.time,ms.value) ELSE '' END`

// 只扫描里程碑偏好键，按最近 11 个本地时刻一次筛选，保留普通提醒的时间索引。
// 只在真正到达提醒时刻时写入 deliveries，与同一分钟的普通提醒共用一次投递。
func (a *Service) enqueueMilestones(slots map[string]string) error {
	ticks, err := json.Marshal(slots)
	if err != nil {
		return err
	}
	const query = `WITH ticks AS MATERIALIZED (SELECT key AS time,value AS date FROM json_each(?))
 INSERT OR IGNORE INTO deliveries(record,date,time,channel,state)
 SELECT r.id,d.date,d.time,c.kind,'queued' FROM prefs ms
 JOIN ticks d ON d.time=CASE WHEN json_valid(ms.value) THEN json_extract(ms.value,'$.time') END
 CROSS JOIN records r JOIN countdown_meta m ON m.record_id=r.id CROSS JOIN channels c
 WHERE ` + activeChannel + ` AND ms.key GLOB '` + records.MilestonePrefix + `[0-9]*'
 AND r.id=CAST(substr(ms.key,length('` + records.MilestonePrefix + `')+1) AS INTEGER)
 AND ms.key='` + records.MilestonePrefix + `'||r.id AND r.done=0
 AND (` + milestoneLabel + `)!=''
 AND NOT EXISTS(SELECT 1 FROM checks WHERE record=r.id AND date=d.date)`
	_, err = a.DB.Exec(query, string(ticks))
	return err
}
