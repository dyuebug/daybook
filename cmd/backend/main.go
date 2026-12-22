// 独立后端仅提供 API 和 ICS 订阅。
package main

import (
	"flag"
	"log"

	"daybook/backend"
)

func main() {
	var config backend.Config
	config.Flags(8766)
	flag.Parse()
	log.Fatal(config.Serve(nil))
}
