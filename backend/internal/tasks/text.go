package tasks

import (
	"cmp"
	"database/sql/driver"
	"strings"
	"unicode"
	"unicode/utf8"

	"modernc.org/sqlite"
)

func init() {
	// 只在任务查询使用，避免改变其他模块的 NOCASE 或已有索引语义。
	sqlite.MustRegisterDeterministicScalarFunction("daybook_task_contains", 2, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		text, _ := args[0].(string)
		term, _ := args[1].(string) // 查询构造时已转小写
		if term != "" && strings.Contains(strings.ToLower(text), term) {
			return int64(1), nil
		}
		return int64(0), nil
	})
	sqlite.MustRegisterCollationUtf8("daybook_task_title", compareTaskTitles)
}

// 与 pages/tasks/query.js 同序。数字段剔除前导零后按位数、字面值比较，避免整数溢出。
func titleDigits(s string) (digits, rest string) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return strings.TrimLeft(s[:i], "0"), s[i:]
}

func compareTaskTitles(a, b string) int {
	for a != "" && b != "" {
		if a[0] >= '0' && a[0] <= '9' && b[0] >= '0' && b[0] <= '9' {
			var x, y string
			x, a = titleDigits(a)
			y, b = titleDigits(b)
			if len(x) != len(y) {
				return cmp.Compare(len(x), len(y))
			}
			if x != y {
				return strings.Compare(x, y)
			}
			continue
		}
		x, n := utf8.DecodeRuneInString(a)
		y, m := utf8.DecodeRuneInString(b)
		if d := cmp.Compare(unicode.ToLower(x), unicode.ToLower(y)); d != 0 {
			return d
		}
		a, b = a[n:], b[m:]
	}
	return cmp.Compare(len(a), len(b))
}
