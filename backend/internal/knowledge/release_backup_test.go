package knowledge

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

// 模拟从下载的本地 ZIP 预览、确认恢复。目标实例不能通过源实例的备份 ID 访问文件。
func uploadReleaseBackup(t *testing.T, h http.Handler, archive []byte, action, token string, result any) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "迁移.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write(archive); err != nil {
		t.Fatal(err)
	}
	if token != "" {
		if err = form.WriteField("token", token); err != nil {
			t.Fatal(err)
		}
		if err = form.WriteField("confirm", "恢复知识库"); err != nil {
			t.Fatal(err)
		}
	}
	if err = form.Close(); err != nil {
		t.Fatal(err)
	}
	res := testutil.Request(t, h, "/api/knowledge/backups/"+action, body.String(), 200, "Content-Type", form.FormDataContentType())
	if err := json.Unmarshal(res.Body.Bytes(), result); err != nil {
		t.Fatal(err)
	}
}

func TestReleaseBackupAcrossInstances(t *testing.T) {
	src, dst := testutil.Open(t), testutil.Open(t)
	srcDir, dstDir := filepath.Join(t.TempDir(), "assets"), filepath.Join(t.TempDir(), "assets")
	for _, dir := range []string{srcDir, dstDir} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	from, to := portableHandler(src, srcDir), portableHandler(dst, dstDir)
	var original bytes.Buffer
	if err := png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 5, 3))); err != nil {
		t.Fatal(err)
	}
	picture := portableUpload(t, from, "原图.png", original.String())
	file := portableUpload(t, from, "清单.txt", "安装与验收")
	book := mustRun(t, src, saveBook, bookInput{Name: "项目资料"})
	root := mustRun(t, src, createFolder, createInput{book.ID, "", "实施"})
	child := mustRun(t, src, createFolder, createInput{book.ID, root.ID, "部署"})
	guide := linkDoc(t, src, book.ID, root.ID, "手册", "## 安装\n![图]("+picture.Path+")")
	note := linkDoc(t, src, book.ID, child.ID, "笔记", "[[id:"+guide.ID+"#安装|查看安装]]\n[清单]("+file.Path+")")
	editDocument(t, src, guide, guide.Body+"\n[[笔记]]", false)
	editDocument(t, src, note, note.Body+"\n![共享]("+picture.Path+")", false)
	tag := mustRun(t, src, saveTag, tagInput{Name: "交付", Color: "#12654e"})
	enabled := true
	for _, id := range []string{guide.ID, note.ID} {
		mustRun(t, src, setTag, tagLink{id, tag.ID, &enabled})
	}
	old := makeDocument(t, dst)
	integrityExec(t, dst, "INSERT INTO prefs VALUES('release-check','其他模块')")
	const base = "/api/knowledge/backups/"
	res := testutil.Request(t, from, base+"create", `{"note":"跨实例迁移"}`, 200)
	var made backupInfo
	if err := json.Unmarshal(res.Body.Bytes(), &made); err != nil {
		t.Fatal(err)
	}
	if c := made.Counts; c.Books != 1 || c.Folders != 2 || c.Documents != 2 || c.Files != 2 || c.Versions < 2 {
		t.Fatalf("备份数据不足 %+v", c)
	}
	archive := testutil.Request(t, from, base+"download?id="+made.ID, "", 200).Body.Bytes()
	var preview struct {
		Backup  backupInfo
		Current backupCounts
		Token   string
	}
	uploadReleaseBackup(t, to, archive, "preview", "", &preview)
	if preview.Token == "" || preview.Backup.Counts != made.Counts || preview.Current.Documents != 1 || mustRun(t, dst, document, old.ID) != old {
		t.Fatal("预览不符或提前修改目标库")
	}
	var applied struct {
		Restored bool
		Safety   backupInfo
	}
	uploadReleaseBackup(t, to, archive, "restore", preview.Token, &applied)
	if !applied.Restored || applied.Safety.Type != "safety" || applied.Safety.Counts != preview.Current {
		t.Fatal("恢复或安全备份失败")
	}
	testutil.Request(t, to, base+"download?id="+applied.Safety.ID, "", 200)
	if got, err := backupStats(dst); err != nil || got != made.Counts {
		t.Fatalf("恢复后数据量不符 %+v %v", got, err)
	}
	// 当前 revision 与实例标识必须前移。直接比对持久化业务字段，独立于备份序列化逻辑。
	read := func(db *sql.DB, query string) []string {
		t.Helper()
		rows, err := db.Query(query + " ORDER BY 1")
		if err != nil {
			t.Fatal(err)
		}
		values, err := collect(rows, func(r scanner) (string, error) {
			var value string
			err := r.Scan(&value)
			return value, err
		})
		if err != nil {
			t.Fatal(err)
		}
		return values
	}
	for _, query := range []string{
		"SELECT json_array(id,name,description,sort_order) FROM kb_books",
		"SELECT json_array(id,book_id,parent_id,kind,title,sort_order) FROM kb_nodes",
		"SELECT json_array(node_id,body) FROM kb_documents",
		"SELECT json_array(node_id,revision,title,body) FROM kb_versions",
		"SELECT json_array(id,name,color) FROM kb_tags",
		"SELECT json_array(node_id,tag_id) FROM kb_document_tags",
		"SELECT json_array(source_id,byte_offset,target_id,label,section,line,context) FROM kb_document_links",
		"SELECT json_array(id,name,path,mime,size,sha256,width,height) FROM kb_attachments",
		"SELECT json_array(node_id,attachment_id,lines) FROM kb_document_attachments",
		"SELECT json_array(node_id,revision,attachment_id,lines) FROM kb_version_attachments",
	} {
		if want := read(src, query); len(want) == 0 || !slices.Equal(want, read(dst, query)) {
			t.Fatalf("源数据为空或恢复结果不同 %s", query)
		}
	}
	for id, data := range map[string]string{picture.ID: original.String(), file.ID: "安装与验收"} {
		if testutil.Request(t, to, "/api/knowledge/attachments/file?id="+id, "", 200).Body.String() != data {
			t.Fatal("附件字节不同")
		}
	}
	var value string
	if err := dst.QueryRow("SELECT value FROM prefs WHERE key='release-check'").Scan(&value); err != nil || value != "其他模块" {
		t.Fatal("其他模块数据异常", err)
	}
	if p := integrityRequest(t, dst, dstDir); p.Errors != 0 || p.Warnings != 0 || p.Files != 2 || !p.Checksum {
		t.Fatalf("恢复后一致性检查异常 %+v", p)
	}
}

// 覆盖解包后的临时库升级，版本 5、6 尚无链接表，启动时应根据旧正文补建链接。
func TestReleaseBackupStageUpgrade(t *testing.T) {
	for version := 5; version < storage.KnowledgeSchemaVersion(); version++ {
		t.Run(strconv.Itoa(version), func(t *testing.T) {
			db, err := storage.OpenKnowledgeStage(filepath.Join(t.TempDir(), "stage.db"), version)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			integrityExec(t, db, `INSERT INTO kb_books VALUES('b','旧知识库','','','',1,1,1,1,1,NULL);
 INSERT INTO kb_nodes VALUES('d','b',NULL,'document','手册',1,1,1,1,NULL,NULL),
  ('e','b',NULL,'document','安装',2,1,1,1,NULL,NULL);
 INSERT INTO kb_documents VALUES('d','迁移前正文 [[安装]]'),('e','安装说明');
 INSERT INTO kb_tags VALUES('t','标签','标签','#123456',1,1);
 INSERT INTO kb_document_tags VALUES('d','t',1)`)
			if version >= 7 {
				if err := InitializeLinks(db); err != nil {
					t.Fatal(err)
				}
			}
			if err := storage.UpgradeKnowledgeStage(db); err != nil {
				t.Fatal(err)
			}
			if err := InitializeLinks(db); err != nil {
				t.Fatal(err)
			}
			if err := validateSnapshot(db); err != nil {
				t.Fatal(err)
			}
			var ok bool
			err = db.QueryRow(`SELECT (SELECT count(*) FROM kb_migrations)=?
 AND EXISTS(SELECT 1 FROM kb_document_fts JOIN kb_search_rows r ON r.seq=kb_document_fts.rowid
 JOIN kb_documents d USING(node_id) JOIN kb_document_tags t USING(node_id)
 JOIN kb_document_links l ON l.source_id=d.node_id
 WHERE kb_document_fts MATCH '迁移前' AND d.node_id='d' AND d.body='迁移前正文 [[安装]]'
 AND t.tag_id='t' AND l.target_id='e')`, storage.KnowledgeSchemaVersion()).Scan(&ok)
			if err != nil || !ok {
				t.Fatalf("旧库升级后正文、链接、标签或索引不符 %v", err)
			}
		})
	}
}
