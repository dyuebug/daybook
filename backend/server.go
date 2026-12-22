package backend

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"

	"daybook/backend/internal/notify"
	"daybook/internal/httpserver"
)

// Config 供独立后端和单程序入口复用。
type Config struct {
	Port                   int
	Data, Share, Cert, Key string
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
	if err := os.MkdirAll(c.Data, 0700); err != nil {
		return err
	}
	db, err := openDB(filepath.Join(c.Data, "daybook.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	server := func(addr string, app *App) *http.Server {
		handler := app.routes()
		if wrap != nil {
			handler = wrap(handler, app.local)
		}
		return httpserver.New(addr, handler)
	}
	a := &App{db: db, local: true, testSender: notify.Send, bindQQ: notify.QQBinding}
	local := server(listener.Addr().String(), a)
	if c.Share != "" {
		remote := server(c.Share, &App{db: db})
		go func() { log.Fatal(remote.ListenAndServeTLS(c.Cert, c.Key)) }()
	}
	go a.scheduler()
	log.Println("日序已启动 http://" + local.Addr)
	return local.Serve(listener)
}
