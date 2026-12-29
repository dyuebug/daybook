// 保留一键启动和手机 HTTPS 访问，使用与独立模式相同的 API。
package main

import (
	"embed"
	"encoding/json"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"

	"daybook/backend"
	"daybook/internal/buildinfo"
	"daybook/internal/site"
)

//go:embed frontend
var assets embed.FS

func main() {
	var config backend.Config
	config.Flags(8765)
	dev := flag.Bool("dev", false, "从 frontend 读取前端资源")
	version := flag.Bool("version", false, "输出构建信息后退出")
	flag.Parse()
	if *version {
		_ = json.NewEncoder(os.Stdout).Encode(buildinfo.Current())
		return
	}
	files, err := fs.Sub(assets, "frontend")
	if err != nil {
		log.Fatal(err)
	}
	if *dev {
		files = os.DirFS("frontend")
		config.DevResources, err = buildinfo.ResourceVersion(files)
		if err != nil {
			config.DevResources = "unknown"
			log.Println("无法校验开发模式前端资源，请检查静态资源目录")
		}
	}
	log.Fatal(config.Serve(func(api http.Handler, local bool) http.Handler {
		return site.Handler(files, api, local)
	}))
}
