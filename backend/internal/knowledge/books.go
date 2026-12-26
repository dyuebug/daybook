package knowledge

import (
	"crypto/rand"
	"database/sql"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const bookColumns = `id,name,description,icon,color,sort_order,revision,tree_revision,created_at,updated_at,deleted_at,
 EXISTS(SELECT 1 FROM kb_book_archives WHERE book_id=kb_books.id)`

func scanBook(row scanner) (Book, error) {
	var b Book
	err := row.Scan(&b.ID, &b.Name, &b.Description, &b.Icon, &b.Color, &b.SortOrder, &b.Revision, &b.TreeRevision, &b.CreatedAt, &b.UpdatedAt, &b.DeletedAt, &b.Archived)
	return b, err
}

func books(tx *sql.Tx, deleted bool) ([]Book, error) {
	filter := "deleted_at IS NULL"
	if deleted {
		filter = "deleted_at IS NOT NULL"
	}
	rows, err := tx.Query("SELECT " + bookColumns + " FROM kb_books WHERE " + filter + " ORDER BY sort_order,id")
	if err != nil {
		return nil, err
	}
	return collect(rows, scanBook)
}

func book(tx *sql.Tx, id string, deleted bool) (Book, error) {
	if id == "" {
		return Book{}, errInput
	}
	return scanBook(tx.QueryRow("SELECT "+bookColumns+" FROM kb_books WHERE id=? AND (deleted_at IS NOT NULL)=?", id, deleted))
}

type bookInput struct {
	change
	Name        string
	Description *string
	Icon        *string
	Color       *string
}

var (
	iconPattern  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)
	colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

func saveBook(tx *sql.Tx, p bookInput) (Book, error) {
	b := Book{Icon: "book-open", Color: "#12654e"}
	if p.ID != "" {
		current, err := book(tx, p.ID, false)
		if err != nil {
			return Book{}, err
		}
		if err = p.check(current.Revision); err != nil {
			return Book{}, err
		}
		b = current
	} else if p.Revision != 0 {
		return Book{}, errInput
	}
	b.Name = strings.TrimSpace(p.Name)
	if p.Description != nil {
		b.Description = strings.TrimSpace(*p.Description)
	}
	if p.Icon != nil {
		b.Icon = *p.Icon
	}
	if p.Color != nil {
		b.Color = *p.Color
	}
	if !validTitle(b.Name) || utf8.RuneCountInString(b.Description) > 2000 || strings.ContainsRune(b.Description, 0) || !iconPattern.MatchString(b.Icon) || !colorPattern.MatchString(b.Color) {
		return Book{}, errInput
	}
	now := time.Now().UnixMilli()
	var err error
	if p.ID == "" {
		b.ID = rand.Text()
		_, err = tx.Exec(`INSERT INTO kb_books(id,name,description,icon,color,sort_order,revision,tree_revision,created_at,updated_at)
    SELECT ?,?,?,?,?,COALESCE(MAX(sort_order),0)+?,1,1,?,? FROM kb_books`, b.ID, b.Name, b.Description, b.Icon, b.Color, orderStep, now, now)
	} else {
		err = changed(tx.Exec(`UPDATE kb_books SET name=?,description=?,icon=?,color=?,revision=revision+1,updated_at=?
    WHERE id=? AND revision=? AND deleted_at IS NULL`, b.Name, b.Description, b.Icon, b.Color, now, b.ID, p.Revision))
	}
	if err != nil {
		return Book{}, err
	}
	return book(tx, b.ID, false)
}

type archiveInput struct {
	change
	Archived *bool
}

func archiveBook(tx *sql.Tx, p archiveInput) (Book, error) {
	if p.Archived == nil {
		return Book{}, errInput
	}
	b, err := book(tx, p.ID, false)
	if err != nil {
		return Book{}, err
	}
	if err = p.check(b.Revision); err != nil || b.Archived == *p.Archived {
		return b, err
	}
	now := time.Now().UnixMilli()
	err = changed(tx.Exec("UPDATE kb_books SET revision=revision+1,updated_at=? WHERE id=? AND revision=? AND deleted_at IS NULL", now, p.ID, p.Revision))
	if err != nil {
		return Book{}, err
	}
	if *p.Archived {
		_, err = tx.Exec("INSERT INTO kb_book_archives(book_id,archived_at) VALUES(?,?)", p.ID, now)
	} else {
		_, err = tx.Exec("DELETE FROM kb_book_archives WHERE book_id=?", p.ID)
	}
	if err != nil {
		return Book{}, err
	}
	return book(tx, p.ID, false)
}

// 整库删除只改变知识库可见性，不改动库内已有的单独删除批次。
func bookVisibility(restore bool) func(*sql.Tx, change) (Book, error) {
	return func(tx *sql.Tx, p change) (Book, error) {
		b, err := book(tx, p.ID, restore)
		if err != nil {
			return Book{}, err
		}
		if err = p.check(b.Revision); err != nil {
			return Book{}, err
		}
		now := time.Now().UnixMilli()
		var deleted *int64
		if !restore {
			deleted = &now
		} else {
			b.Name, err = recycleName(tx, b.Name, "", "")
			if err != nil {
				return Book{}, err
			}
		}
		err = changed(tx.Exec(`UPDATE kb_books SET name=?,deleted_at=?,updated_at=?,revision=revision+1,tree_revision=tree_revision+1 WHERE id=? AND revision=?`, b.Name, deleted, now, p.ID, p.Revision))
		if err != nil {
			return Book{}, err
		}
		return book(tx, p.ID, !restore)
	}
}
