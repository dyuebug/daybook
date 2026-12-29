// 独立后端仅提供 API 和 ICS 订阅。
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"daybook/backend"
	"daybook/internal/buildinfo"
)

func main() {
	var config backend.Config
	config.Flags(8766)
	version := flag.Bool("version", false, "输出构建信息后退出")
	flag.Parse()
	if *version {
		_ = json.NewEncoder(os.Stdout).Encode(buildinfo.Current())
		return
	}
	log.Fatal(config.Serve(nil))
}
