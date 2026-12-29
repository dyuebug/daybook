// daybook-backup 在停服后封存和恢复整套数据目录，不启动业务服务或迁移。
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"daybook/internal/buildinfo"
)

const usage = "请先停服。create -data 源目录 -backup 新备份目录 | verify -backup 备份目录 | restore -backup 备份目录 -data 新恢复目录"
const maxManifest = 64 << 20

type manifest struct {
	Format   int
	Created  time.Time
	Files    []entry
	Database inspection
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "-version" {
		_ = json.NewEncoder(os.Stdout).Encode(buildinfo.Current())
		return
	}
	log.SetFlags(0)
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	flags := flag.NewFlagSet("daybook-backup", flag.ContinueOnError)
	data := flags.String("data", "", "数据目录（恢复时必须为新目录）")
	backup := flags.String("backup", "", "备份目录（创建时必须为新目录）")
	flags.Usage = func() { fmt.Fprintln(flags.Output(), usage) }
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	action := args[0]
	if flags.NArg() != 0 || *backup == "" || (action == "verify") != (*data == "") {
		return errors.New(usage)
	}
	var m manifest
	var err error
	switch action {
	case "create":
		err = publish(*data, *backup, func(dir string) error {
			var e error
			m, e = create(*data, dir)
			return e
		})
	case "verify", "restore":
		m, err = load(*backup)
		if err != nil {
			return err
		}
		src := filepath.Join(*backup, "data")
		if action == "verify" {
			err = verify(src, m)
		} else {
			err = publish(*backup, *data, func(dir string) error {
				if err := compare(src, dir, m.Files); err != nil {
					return err
				}
				return verify(dir, m)
			})
		}
	default:
		return errors.New(usage)
	}
	if err != nil {
		return err
	}
	fmt.Printf("%s 成功，任务数据库 v%d，%d 个文件和目录，完整性、外键与业务摘要核对通过\n", action, m.Database.Version, len(m.Files))
	return nil
}

func create(src, dir string) (manifest, error) {
	m := manifest{Format: 1, Created: time.Now().UTC()}
	st, err := os.Lstat(filepath.Join(src, "daybook.db"))
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return m, errors.New("源目录没有有效的 daybook.db")
	}
	data := filepath.Join(dir, "data")
	if err := os.Mkdir(data, 0700); err != nil {
		return m, err
	}
	files, err := tree(src, data)
	if err != nil {
		return m, err
	}
	m.Files = files
	// 不假定复制成功就能恢复。在新副本复核内容与 SQLite，再检测停服期间的源目录变化。
	if err = compare(data, "", files); err != nil {
		return m, err
	}
	if m.Database, err = inspect(data); err != nil {
		return m, err
	}
	if err = compare(src, "", files); err != nil {
		return m, fmt.Errorf("源目录发生变化，请先停服再备份: %w", err)
	}
	buf, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return m, err
	}
	if len(buf) > maxManifest {
		return m, errors.New("备份清单超过 64 MiB，未创建备份")
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), buf, 0600); err != nil {
		return m, err
	}
	check, err := load(dir)
	if err != nil || check.Database != m.Database || !slices.Equal(check.Files, m.Files) {
		return m, errors.New("备份清单写入后校验失败")
	}
	return m, nil
}

func load(dir string) (manifest, error) {
	var m manifest
	if err := requireDir(dir); err != nil {
		return m, err
	}
	if err := requireDir(filepath.Join(dir, "data")); err != nil {
		return m, err
	}
	path := filepath.Join(dir, "manifest.json")
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxManifest {
		return m, errors.New("备份清单缺失或异常")
	}
	buf, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	if json.Unmarshal(buf, &m) != nil || m.Format != 1 || m.Created.IsZero() || len(m.Files) == 0 {
		return m, errors.New("无法识别备份清单")
	}
	return m, nil
}

func compare(src, dst string, want []entry) error {
	got, err := tree(src, dst)
	if err != nil {
		return err
	}
	if !slices.Equal(got, want) {
		return errors.New("目录、文件大小或 SHA-256 校验不一致")
	}
	return nil
}

func verify(dir string, m manifest) error {
	if err := compare(dir, "", m.Files); err != nil {
		return err
	}
	db, err := inspect(dir)
	if err != nil {
		return err
	}
	if db != m.Database {
		return errors.New("数据库版本或业务摘要不一致")
	}
	return nil
}
