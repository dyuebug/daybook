// 独立本机界面服务。仅从磁盘读取界面，业务请求转发到本机 API。
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"time"

	"daybook/internal/httpserver"
	"daybook/internal/site"
)

func proxyTo(port int) http.Handler {
	target := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)}
	return &httputil.ReverseProxy{
		Rewrite: func(req *httputil.ProxyRequest) {
			req.SetURL(target)
			// 后端按浏览器看到的 Host 检查 Origin。
			req.Out.Host = req.In.Host
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusBadGateway)
			fmt.Fprint(w, `{"error":"无法连接日序后端，请检查服务和端口"}`)
		},
	}
}

func main() {
	port := flag.Int("port", 8765, "本机界面端口")
	apiPort := flag.Int("api-port", 8766, "本机后端端口")
	dir := flag.String("dir", "frontend", "静态资源目录")
	flag.Parse()
	if *apiPort < 1 || *apiPort > 65535 || *port == *apiPort {
		log.Fatal("后端端口应为 1 至 65535，且不能与界面端口相同")
	}
	files := os.DirFS(*dir)
	index, err := files.Open("index.html")
	if err != nil {
		log.Fatal(err)
	}
	index.Close()
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	if listener.Addr().(*net.TCPAddr).Port == *apiPort {
		log.Fatal("随机界面端口与后端端口冲突，请重试")
	}
	server := httpserver.New(listener.Addr().String(), site.Handler(files, proxyTo(*apiPort), true))
	// QQ 绑定可能等待两分钟，代理写入期限需覆盖整个响应流。
	server.WriteTimeout = 3 * time.Minute
	log.Println("日序界面已启动 http://" + server.Addr)
	log.Fatal(server.Serve(listener))
}
