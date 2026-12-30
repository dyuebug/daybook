package backend

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"daybook/backend/internal/finance"
	"daybook/backend/internal/knowledge"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
	"daybook/internal/httpserver"
)

// Config 供独立后端和单程序入口复用。
type Config struct {
	Port                   int
	Data, Share, Cert, Key string
	DevResources           string // 单程序 -dev 启动时的磁盘资源摘要
}

func (c *Config) Flags(defaultPort int) {
	flag.IntVar(&c.Port, "port", defaultPort, "本机端口")
	flag.StringVar(&c.Data, "data", "data", "数据库目录")
	flag.StringVar(&c.Share, "share", "", "可选 HTTPS 地址，例如 :8443")
	flag.StringVar(&c.Cert, "cert", "", "HTTPS 证书")
	flag.StringVar(&c.Key, "key", "", "HTTPS 私钥文件")
}

// Serve 只启动一个数据库和提醒调度器。wrap 可为两个监听地址分别组合额外路由。
func (c Config) Serve(wrap func(api http.Handler, local bool) http.Handler) error {
	if c.Share != "" && (c.Key == "" || c.Cert == "") {
		return fmt.Errorf("手机访问需要 -cert 和 -key")
	}
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", c.Port))
	if err != nil {
		return err
	}
	defer listener.Close()
	// 两个入口全部就绪后再打开数据库并启动调度器。
	var shared net.Listener
	var certificate tls.Certificate
	if c.Share != "" {
		certificate, err = tls.LoadX509KeyPair(c.Cert, c.Key)
		if err != nil {
			return fmt.Errorf("加载共享 HTTPS 证书: %w", err)
		}
		shared, err = net.Listen("tcp", c.Share)
		if err != nil {
			return fmt.Errorf("监听共享地址: %w", err)
		}
		defer shared.Close()
	}
	if err := os.MkdirAll(c.Data, 0700); err != nil {
		return err
	}
	db, err := storage.Open(filepath.Join(c.Data, "daybook.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	if err := tasks.InitHabitAwards(db); err != nil {
		return fmt.Errorf("初始化习惯成就: %w", err)
	}
	if err := knowledge.InitializeLinks(db); err != nil {
		return fmt.Errorf("初始化知识库内部链接: %w", err)
	}
	assets := filepath.Join(c.Data, "assets")
	if err := os.MkdirAll(assets, 0700); err != nil {
		return err
	}
	server := func(addr string, app *App) *http.Server {
		app.assets = assets
		handler := app.routes()
		if wrap != nil {
			handler = wrap(handler, app.local)
		}
		return httpserver.New(addr, handler)
	}
	a := newApp(db, true)
	a.devResources = c.DevResources
	if shared != nil {
		a.sharing = shareStatus{Enabled: true, Port: shared.Addr().(*net.TCPAddr).Port, Web: wrap != nil}
	}
	local := server(listener.Addr().String(), a)
	var remote *http.Server
	if shared != nil {
		remote = server(c.Share, newApp(db, false))
		remote.TLSConfig = &tls.Config{Certificates: []tls.Certificate{certificate}}
	}
	a.assistant.RestoreWechat()
	defer a.assistant.StopWechat()
	a.assistant.RestoreQQ()
	defer a.assistant.StopQQ()
	ctx, cancel := context.WithCancel(context.Background())
	var workers sync.WaitGroup
	defer func() { cancel(); workers.Wait() }()
	workers.Add(4)
	go func() { defer workers.Done(); a.runAutomation(ctx) }()
	go func() { defer workers.Done(); a.reminders.Run(ctx, a.assistant.SendReminder, a.jobs) }()
	go func() { defer workers.Done(); finance.Scheduler(ctx, db, a.jobs.Finance) }()
	go func() { defer workers.Done(); knowledge.BackupScheduler(ctx, db, assets, a.jobs.Backup) }()
	log.Println("日序已启动 http://" + local.Addr)
	if remote == nil {
		return local.Serve(listener)
	}
	stopped := make(chan error, 2)
	go func() { stopped <- remote.ServeTLS(shared, "", "") }()
	go func() { stopped <- local.Serve(listener) }()
	err = <-stopped
	local.Close()
	remote.Close()
	<-stopped
	return err
}
