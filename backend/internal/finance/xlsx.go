package finance

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"strings"
)

func readXLSX(data []byte) ([][]string, error) {
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil {
		return nil, invalid
	}
	files := map[string][]byte{}
	for _, f := range z.File {
		if f.Name != "xl/worksheets/sheet1.xml" && f.Name != "xl/sharedStrings.xml" {
			continue
		}
		if _, ok := files[f.Name]; ok || f.UncompressedSize64 > 16<<20 {
			return nil, errors.New("Excel工作表超出大小限制")
		}
		if !strings.HasPrefix(f.Name, "xl/") || strings.Contains(f.Name, "..") {
			continue
		}
		r, e := f.Open()
		if e != nil {
			return nil, e
		}
		b, e := io.ReadAll(io.LimitReader(r, 16<<20+1))
		r.Close()
		if e != nil || len(b) > 16<<20 {
			return nil, invalid
		}
		files[f.Name] = b
	}
	shared := []string{}
	if raw := files["xl/sharedStrings.xml"]; len(raw) > 0 {
		type item struct {
			Text []string `xml:"t"`
		}
		var root struct {
			Items []item `xml:"si"`
		}
		if e = xml.Unmarshal(raw, &root); e != nil {
			return nil, e
		}
		for _, x := range root.Items {
			shared = append(shared, strings.Join(x.Text, ""))
		}
	}
	raw := files["xl/worksheets/sheet1.xml"]
	if len(raw) == 0 {
		return nil, errors.New("Excel缺少第一个工作表")
	}
	var sheet struct {
		Rows []struct {
			Cells []struct {
				Ref     string  `xml:"r,attr"`
				Type    string  `xml:"t,attr"`
				Value   string  `xml:"v"`
				Formula *string `xml:"f"`
				Inline  struct {
					Text []string `xml:"t"`
				} `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if e = xml.Unmarshal(raw, &sheet); e != nil {
		return nil, e
	}
	out := [][]string{}
	if len(sheet.Rows) > 10001 {
		return nil, invalid
	}
	for _, row := range sheet.Rows {
		cells := []string{}
		for _, c := range row.Cells {
			index := 0
			for _, r := range c.Ref {
				if r < 'A' || r > 'Z' {
					break
				}
				index = index*26 + int(r-'A'+1)
				if index > 100 {
					return nil, invalid
				}
			}
			if index <= len(cells) || c.Formula != nil {
				return nil, invalid
			}
			for len(cells) < index {
				cells = append(cells, "")
			}
			v := c.Value
			if c.Type == "s" {
				i, x := strconv.Atoi(v)
				if x != nil || i < 0 || i >= len(shared) {
					return nil, invalid
				}
				v = shared[i]
			} else if c.Type == "inlineStr" {
				v = strings.Join(c.Inline.Text, "")
			} else if c.Type == "b" {
				if v == "1" {
					v = "true"
				} else {
					v = "false"
				}
			}
			cells[index-1] = v
		}
		out = append(out, cells)
	}
	return out, nil
}
