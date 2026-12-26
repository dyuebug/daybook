package knowledge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io"
	"os"
	"strings"
)

type integrityAsset struct {
	id, digest string
	size       int64
	removing   bool
}

func (p *integrityReport) readAssets(ctx context.Context, tx *sql.Tx) (map[string]integrityAsset, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,ext,path,size,sha256,deleted_at IS NOT NULL FROM kb_attachments")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	assets := make(map[string]integrityAsset)
	for rows.Next() {
		var item attachment
		var a integrityAsset
		if err = rows.Scan(&item.ID, &item.Ext, &item.Path, &a.size, &a.digest, &a.removing); err != nil {
			return nil, err
		}
		p.Attachments++
		if !safeFile(item) {
			p.add("error", "unsafe_asset", "attachment", item.ID, "附件元数据中的文件标识无效")
			continue
		}
		a.id = item.ID
		if a.removing {
			p.add("warning", "removing", "attachment", a.id, "附件已标记清理，若仍在操作请稍后复查")
		}
		assets[item.ID+"."+item.Ext] = a
	}
	return assets, rows.Err()
}

func (p *integrityReport) checkFiles(ctx context.Context, dir string, assets map[string]integrityAsset) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		p.add("error", "asset_directory", "attachment", "", "无法读取附件目录，文件检查未完成")
		return nil
	}
	defer root.Close()
	entries, err := root.Open(".")
	if err != nil {
		return err
	}
	defer entries.Close()
	buf := make([]byte, 64<<10)
	for {
		batch, err := entries.ReadDir(128)
		if err != nil && err != io.EOF {
			return err
		}
		for _, entry := range batch {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			name := entry.Name()
			if entry.IsDir() {
				continue
			}
			p.Files++
			asset, ok := assets[name]
			if !ok {
				id, _, _ := strings.Cut(name, ".")
				if assetPattern.FindString("assets/"+name) != "assets/"+name {
					id = ""
				}
				p.add("warning", "orphan_file", "file", id, "目录存在数据库未登记的文件，上传或导入期间请稍后复查")
				continue
			}
			delete(assets, name)
			if !asset.removing {
				p.checkFile(ctx, root, name, asset, buf)
			}
		}
		if err == io.EOF {
			break
		}
	}
	for _, a := range assets {
		if !a.removing {
			p.add("error", "missing_file", "attachment", a.id, "附件文件缺失，请核对备份及近期清理操作")
		}
	}
	return ctx.Err()
}

func (p *integrityReport) checkFile(ctx context.Context, root *os.Root, name string, a integrityAsset, buf []byte) {
	st, err := root.Lstat(name)
	if err != nil || !st.Mode().IsRegular() || st.Size() != a.size {
		p.add("error", "invalid_file", "attachment", a.id, "附件无法读取、类型异常或大小不一致")
		return
	}
	if !p.Checksum {
		return
	}
	f, err := root.Open(name)
	if err != nil {
		p.add("error", "file_unreadable", "attachment", a.id, "附件打开失败")
		return
	}
	defer f.Close()
	h := sha256.New()
	for ctx.Err() == nil {
		n, err := f.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			if hex.EncodeToString(h.Sum(nil)) != a.digest {
				p.add("error", "checksum", "attachment", a.id, "附件 SHA-256 与记录不符")
			}
			return
		}
		if err != nil {
			p.add("error", "file_unreadable", "attachment", a.id, "附件读取失败")
			return
		}
	}
}
