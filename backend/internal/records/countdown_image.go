package records

import (
	"bytes"
	"database/sql"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"strconv"
	"strings"

	"daybook/backend/internal/webapi"
	"golang.org/x/image/draw"
)

const maxCountdownImage = 5 << 20

var errImageSize = errors.New("背景图不能超过 5 MiB，最长边 4096 像素，最多 1200 万像素")

type countdownImage struct {
	photo, thumb []byte
}

func decodeCountdown(w http.ResponseWriter, r *http.Request, e *countdown) (*countdownImage, error) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		return nil, webapi.Decode(w, r, e)
	}
	// 限制整个请求，拒绝多文件和未知字段，不使用客户端文件名。
	const maxRequest = maxCountdownImage + (160 << 10)
	r.Body = http.MaxBytesReader(w, r.Body, maxRequest)
	if err := r.ParseMultipartForm(maxRequest); err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			return nil, errImageSize
		}
		return nil, errors.New("背景图上传数据无效")
	}
	form := r.MultipartForm
	defer form.RemoveAll()
	if len(form.File) != 1 || len(form.File["file"]) != 1 || len(form.Value) != 1 || len(form.Value["event"]) != 1 {
		return nil, errors.New("请提交一个事件和一张背景图片")
	}
	event := *r
	event.Body = io.NopCloser(strings.NewReader(form.Value["event"][0]))
	if err := webapi.Decode(w, &event, e); err != nil {
		return nil, err
	}
	if e.Background != "image" || e.ImageFrom != 0 {
		return nil, errors.New("背景图设置冲突")
	}
	file := form.File["file"][0]
	if file.Size > maxCountdownImage {
		return nil, errImageSize
	}
	f, err := file.Open()
	if err != nil {
		return nil, errors.New("读取背景图失败")
	}
	defer f.Close()
	return processCountdownImage(f)
}

// 只保存重新编码的 JPEG，不保留原始文件、元数据或路径。
func processCountdownImage(f io.ReadSeeker) (*countdownImage, error) {
	cfg, kind, err := image.DecodeConfig(f)
	if err != nil || kind != "jpeg" && kind != "png" {
		return nil, errors.New("请选择有效的 JPEG 或 PNG 图片")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 12000000 {
		return nil, errImageSize
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil, errors.New("读取背景图失败")
	}
	src, _, err := image.Decode(f)
	if err != nil {
		return nil, errors.New("图片无法解码")
	}
	photo, err := countdownJPEG(src, 1600)
	if err != nil {
		return nil, err
	}
	thumb, err := countdownJPEG(src, 480)
	if err != nil {
		return nil, err
	}
	return &countdownImage{photo, thumb}, nil
}

func countdownJPEG(src image.Image, limit int) ([]byte, error) {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if edge := max(w, h); edge > limit {
		w, h = max(1, w*limit/edge), max(1, h*limit/edge)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 82}); err != nil {
		return nil, errors.New("图片无法压缩")
	}
	return out.Bytes(), nil
}

func storeCountdownImage(tx *sql.Tx, id int64, e *countdown, pic *countdownImage) error {
	if e.ImageFrom != 0 && (e.ID != 0 || e.Background != "image") {
		return errors.New("仅复制事件时可指定背景图来源")
	}
	if e.Background != "image" {
		_, err := tx.Exec("DELETE FROM countdown_images WHERE record_id=?", id)
		return err
	}
	if pic != nil {
		_, err := tx.Exec(`INSERT INTO countdown_images(record_id,photo,thumb) VALUES(?,?,?)
			ON CONFLICT(record_id) DO UPDATE SET photo=excluded.photo,thumb=excluded.thumb`, id, pic.photo, pic.thumb)
		return err
	}
	if e.ImageFrom != 0 {
		var copied int64
		return tx.QueryRow(`INSERT INTO countdown_images(record_id,photo,thumb)
			SELECT ?,photo,thumb FROM countdown_images WHERE record_id=? RETURNING record_id`, id, e.ImageFrom).Scan(&copied)
	}
	var exists bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM countdown_images WHERE record_id=?)", id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return errors.New("请选择一张背景图片")
	}
	return nil
}

func serveCountdownImage(db *sql.DB, w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	id, err := strconv.ParseInt(q.Get("id"), 10, 64)
	if err != nil || id <= 0 || len(q["id"]) != 1 || len(q["thumb"]) > 1 || q.Has("thumb") && q.Get("thumb") != "1" && q.Get("thumb") != "0" {
		return errors.New("图片参数无效")
	}
	var data []byte
	if err = db.QueryRow("SELECT CASE WHEN ? THEN thumb ELSE photo END FROM countdown_images WHERE record_id=?", q.Get("thumb") == "1", id).Scan(&data); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Write(data)
	return nil
}
