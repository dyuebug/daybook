// Package knowledge 管理日序知识库。节点承载目录和文档共用的元数据，正文只在单篇读写时加载。
package knowledge

import (
	"database/sql"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxDepth  = 64
	maxBody   = 2 << 20
	orderStep = 1024
)

type Book struct {
	Archived     bool   `json:"archived"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	Icon         string `json:"icon"`
	Color        string `json:"color"`
	SortOrder    int64  `json:"sortOrder"`
	Revision     int64  `json:"revision"`
	TreeRevision int64  `json:"treeRevision"`
	CreatedAt    int64  `json:"createdAt"`
	UpdatedAt    int64  `json:"updatedAt"`
	DeletedAt    *int64 `json:"deletedAt,omitempty"`
}

type Node struct {
	ID          string `json:"id"`
	BookID      string `json:"bookId"`
	ParentID    string `json:"parentId"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	SortOrder   int64  `json:"sortOrder"`
	Revision    int64  `json:"revision"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
	DeletedAt   *int64 `json:"deletedAt,omitempty"`
	HasChildren bool   `json:"hasChildren"`
}

type Document struct {
	Node
	scope
	Body string `json:"body"`
}

type Tree struct {
	TreeRevision int64  `json:"treeRevision"`
	Nodes        []Node `json:"nodes"`
}

type change struct {
	ID       string
	Revision int64
}

var (
	errInput    = errors.New("请检查知识库、节点及提交参数")
	errConflict = errors.New("内容已变更，请重新读取后再操作")
	errScope    = errors.New("服务实例或用户已变更，请重新打开文档")
	errTree     = errors.New("目录已变更，请刷新目录后重试")
	errParent   = errors.New("目标必须是同一知识库内有效的目录")
	errCycle    = errors.New("不能移动到自身或下级目录")
	errDepth    = errors.New("目录和文档层级不能超过 64 层")
	errRestore  = errors.New("请先恢复上级目录或删除时选择的根节点")
	errSize     = errors.New("文档正文不能超过 2 MiB")
)

func validTitle(s string) bool {
	return s != "" && utf8.RuneCountInString(s) <= 200 && strings.IndexFunc(s, unicode.IsControl) < 0
}

func (c change) check(current int64) error {
	if c.Revision < 1 {
		return errInput
	}
	if c.Revision != current {
		return errConflict
	}
	return nil
}

func changed(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return errConflict
	}
	return err
}

type scanner interface{ Scan(...any) error }

// 所有游标在事务内关闭，避免占用日序唯一的数据库连接。
func collect[T any](rows *sql.Rows, scan func(scanner) (T, error)) ([]T, error) {
	defer rows.Close()
	items := []T{}
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
