// 独立本机界面服务。仅从磁盘读取界面，业务请求转发到本机 API。
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"time"

	"daybook/internal/apierror"
	"daybook/internal/buildinfo"
	"daybook/internal/httpserver"
	"daybook/internal/site"
)

const versionPath = "/api/system/version"

// 只扩充已由后端通过本机权限校验的版本响应。其它接口（含绑定流）直接透传。
func describeVersions(res *http.Response, frontend buildinfo.Info) error {
	if res.Request.Method != http.MethodGet || res.Request.URL.Path != versionPath || res.StatusCode != http.StatusOK {
		return nil
	}
	var result struct {
		buildinfo.Info
		Frontend      buildinfo.Info `json:"frontend"`
		Compatibility string         `json:"compatibility"`
	}
	// 版本响应必须是一个完整对象，截断、空值、超限均不能包装为可用诊断。
	const limit = 16 << 10
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return err
	}
	if len(raw) > limit || json.Unmarshal(raw, &result.Info) != nil || result.Version == "" || result.BuildID == "" {
		return errors.New("后端版本信息无效")
	}
	result.Frontend = frontend
	result.Compatibility = buildinfo.Compare(result.Frontend, result.Info)
	body, err := json.Marshal(result)
	if err != nil {
		return err
	}
	res.Body.Close()
	res.Body = io.NopCloser(bytes.NewReader(body))
	res.ContentLength = int64(len(body))
	res.Header.Set("Content-Length", strconv.Itoa(len(body)))
	return nil
}

func proxyTo(port int, frontend buildinfo.Info) http.Handler {
	target := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)}
	return &httputil.ReverseProxy{
		Rewrite: func(req *httputil.ProxyRequest) {
			req.SetURL(target)
			// 后端按浏览器看到的 Host 检查 Origin。
			req.Out.Host = req.In.Host
			if req.In.URL.Path == versionPath {
				req.Out.Header.Set("Accept-Encoding", "identity")
			}
		},
		ModifyResponse: func(res *http.Response) error { return describeVersions(res, frontend) },
		FlushInterval:  -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			w.Header().Set("Cache-Control", "no-store")
			switch r.URL.Path {
			case versionPath, "/api/system/status", "/api/system/jobs", "/api/system/storage":
				apierror.Reply(w, http.StatusBadGateway, apierror.Unavailable, "无法连接日序后端，请检查服务和端口")
				return
			}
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
	version := flag.Bool("version", false, "输出构建信息后退出")
	flag.Parse()
	if *version {
		_ = json.NewEncoder(os.Stdout).Encode(buildinfo.Current())
		return
	}
	if *apiPort < 1 || *apiPort > 65535 || *port == *apiPort {
		log.Fatal("后端端口应为 1 至 65535，且不能与界面端口相同")
	}
	files := os.DirFS(*dir)
	index, err := files.Open("index.html")
	if err != nil {
		log.Fatal(err)
	}
	index.Close()
	frontend := buildinfo.Current()
	if frontend.ResourceVersion != "unknown" {
		actual, err := buildinfo.ResourceVersion(files)
		if err != nil {
			actual = "unknown"
		}
		if actual != frontend.ResourceVersion {
			log.Println("前端资源与发布清单不一致或无法校验，请检查静态资源目录")
			frontend.ResourceVersion = actual
		}
	}
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	if listener.Addr().(*net.TCPAddr).Port == *apiPort {
		log.Fatal("随机界面端口与后端端口冲突，请重试")
	}
	server := httpserver.New(listener.Addr().String(), site.Handler(files, proxyTo(*apiPort, frontend), true))
	// QQ 绑定可能等待两分钟，代理写入期限需覆盖整个响应流。
	server.WriteTimeout = 3 * time.Minute
	log.Println("日序界面已启动 http://" + server.Addr)
	log.Fatal(server.Serve(listener))
}
