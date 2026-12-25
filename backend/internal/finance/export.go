package finance

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

var fieldLabels = map[string]string{"date": "日期", "time": "时间", "type": "类型", "amount": "金额", "account": "账户", "toAccount": "转入账户", "category": "分类", "title": "事项", "merchant": "商户", "note": "备注", "tags": "标签", "fee": "手续费", "interest": "利息", "party": "借贷对象", "dueDate": "到期日期", "stats": "计入统计", "budget": "计入预算"}
var exportKeys = []string{"date", "time", "type", "amount", "category", "account", "toAccount", "title", "merchant", "note", "tags", "fee", "interest", "party", "dueDate", "stats", "budget"}

func exportFile(db *sql.DB, q url.Values, w http.ResponseWriter) error {
	format := q.Get("format")
	if !oneOf(format, "csv xlsx") {
		return invalid
	}
	s, e := GetState(db)
	if e != nil {
		return e
	}
	p, e := list(db, q, true)
	if e != nil {
		return e
	}
	header := []string{}
	for _, k := range exportKeys {
		header = append(header, fieldLabels[k])
	}
	header = append(header, "流水编号", "关联流水", "余额变动", "来源")
	rows := [][]string{header}
	for _, t := range p.Items {
		deltas := []string{}
		for _, v := range t.Entries {
			deltas = append(deltas, accountName(s.Accounts, v.AccountID)+" "+v.Delta)
		}
		refID := ""
		if id := max(t.OriginalTransactionID, t.LoanID); id != 0 {
			refID = strconv.FormatInt(id, 10)
		}
		rows = append(rows, []string{t.Date, t.Time, t.Type, t.Amount, categoryName(s.Categories, t.CategoryID), accountName(s.Accounts, t.AccountID), accountName(s.Accounts, t.ToAccountID), t.Title, t.Merchant, t.Note, strings.Join(t.Tags, ","), t.Fee, t.Interest, t.Party, t.DueDate, strconv.FormatBool(t.IncludeInStats), strconv.FormatBool(t.IncludeInBudget), strconv.FormatInt(t.ID, 10), refID, strings.Join(deltas, " / "), t.Source})
	}
	var b bytes.Buffer
	if format == "xlsx" {
		if e = writeXLSX(&b, rows); e != nil {
			return e
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	} else {
		b.Write([]byte{0xef, 0xbb, 0xbf})
		for _, row := range rows {
			for i, v := range row {
				if trimmed := strings.TrimSpace(v); trimmed != "" && strings.ContainsAny(trimmed[:1], "=+-@") {
					row[i] = "'" + v
				}
			}
		}
		if e = csv.NewWriter(&b).WriteAll(rows); e != nil {
			return e
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	}
	w.Header().Set("Content-Disposition", `attachment; filename="daybook-finance.`+format+`"`)
	_, e = w.Write(b.Bytes())
	return e
}

// 单工作表，文本使用 inlineStr，避免将用户备注解释成公式。
func writeXLSX(b *bytes.Buffer, rows [][]string) error {
	z := zip.NewWriter(b)
	const ns = "http://schemas.openxmlformats.org/"
	for path, data := range map[string]string{
		"[Content_Types].xml":        `<Types xmlns="` + ns + `package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`,
		"_rels/.rels":                `<Relationships xmlns="` + ns + `package/2006/relationships"><Relationship Id="rId1" Type="` + ns + `officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml":            `<workbook xmlns="` + ns + `spreadsheetml/2006/main" xmlns:r="` + ns + `officeDocument/2006/relationships"><sheets><sheet name="日序账单" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="` + ns + `package/2006/relationships"><Relationship Id="rId1" Type="` + ns + `officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
	} {
		w, e := z.Create(path)
		if e != nil {
			return e
		}
		if _, e = w.Write([]byte(data)); e != nil {
			return e
		}
	}
	w, e := z.Create("xl/worksheets/sheet1.xml")
	if e != nil {
		return e
	}
	fmt.Fprint(w, `<worksheet xmlns="`+ns+`spreadsheetml/2006/main"><sheetData>`)
	for i, row := range rows {
		fmt.Fprintf(w, `<row r="%d">`, i+1)
		for j, v := range row {
			if i > 0 && (j == 3 || j == 11 || j == 12) {
				fmt.Fprintf(w, `<c r="%c%d"><v>%s</v></c>`, 'A'+j, i+1, v)
				continue
			}
			fmt.Fprintf(w, `<c r="%c%d" t="inlineStr"><is><t xml:space="preserve">`, 'A'+j, i+1)
			if e = xml.EscapeText(w, []byte(v)); e != nil {
				return e
			}
			fmt.Fprint(w, "</t></is></c>")
		}
		fmt.Fprint(w, "</row>")
	}
	fmt.Fprint(w, "</sheetData></worksheet>")
	return z.Close()
}
