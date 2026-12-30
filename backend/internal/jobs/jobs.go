// Package jobs 汇总本机进程的作业状态。每个作业只有一个调度者，查询不访问数据库。
package jobs

import (
	"sync"
	"time"

	"daybook/internal/apierror"
)

type Status struct {
	Name                string        `json:"name"`
	State               string        `json:"state"`
	LastRun             *time.Time    `json:"lastRun"`
	LastSuccess         *time.Time    `json:"lastSuccess"`
	LastFailure         *time.Time    `json:"lastFailure"`
	ConsecutiveFailures int           `json:"consecutiveFailures"`
	ErrorCode           apierror.Code `json:"errorCode"`
	Stopped             bool          `json:"stopped"`
}

type Job struct {
	mu     sync.Mutex
	status Status
}

func New(name string) *Job { return &Job{status: Status{Name: name, State: "idle"}} }

func (j *Job) Snapshot() Status {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.status
}

// Resume 表示已重新开始监听，未收到新消息前不能记为处理成功。
func (j *Job) Resume() {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.status.State = "idle"
	j.status.Stopped = false
}

func (j *Job) Start(now time.Time) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.status.LastRun = &now
	j.status.State = "running"
	j.status.Stopped = false
}

func (j *Job) Finish(now time.Time, err error) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	s := &j.status
	s.ErrorCode = apierror.Classify(err)
	if err != nil {
		s.State = "failed"
		s.ConsecutiveFailures++
		s.LastFailure = &now
		return
	}
	s.State = "ok"
	s.ConsecutiveFailures = 0
	s.LastSuccess = &now
}

func (j *Job) Stop() {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.status.State = "stopped"
	j.status.Stopped = true
}

type Registry struct {
	Records, Calendar, Finance, Backup, Wechat, Messages, Automation *Job
}

func NewRegistry() *Registry {
	return &Registry{
		Records: New("reminders"), Calendar: New("calendar"), Finance: New("finance"),
		Backup: New("knowledgeBackup"), Wechat: New("wechatConnection"), Messages: New("wechatMessages"),
		Automation: New("automation"),
	}
}

func (r *Registry) Snapshot() []Status {
	return []Status{r.Records.Snapshot(), r.Calendar.Snapshot(), r.Finance.Snapshot(),
		r.Backup.Snapshot(), r.Wechat.Snapshot(), r.Messages.Snapshot(), r.Automation.Snapshot()}
}
