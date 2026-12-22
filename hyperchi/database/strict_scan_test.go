package database

import (
	"strings"
	"testing"
)

// TestStrictScanNamesTheUnmatchedColumn: a mistyped db tag used to leave the
// field at its zero value with no error. Now the column that found no field
// is named.
func TestStrictScanNamesTheUnmatchedColumn(t *testing.T) {
	type typo struct {
		ID   int64  `db:"id"`
		Name string `db:"nmae"`
	}
	db := seedUsers(t)

	_, err := GetStruct[typo](db, "SELECT id, name FROM users WHERE id = 1")
	if err == nil || !strings.Contains(err.Error(), `column "name" has no field`) {
		t.Fatalf("GetStruct err = %v, want the unmatched column named", err)
	}
	if _, err := ListStruct[typo](db, "SELECT id, name FROM users"); err == nil {
		t.Fatal("ListStruct accepted an unmatched column")
	}

	err = db.Tx(func(tx *Tx) error {
		if _, err := GetStructTx[typo](tx, "SELECT id, name FROM users WHERE id = 1"); err == nil {
			t.Error("GetStructTx accepted an unmatched column")
		}
		if _, err := ListStructTx[typo](tx, "SELECT id, name FROM users"); err == nil {
			t.Error("ListStructTx accepted an unmatched column")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestStrictScanAllowsASubsetOfFields: a field with no column keeps its zero
// value, so one struct serves queries that select fewer columns.
func TestStrictScanAllowsASubsetOfFields(t *testing.T) {
	db := seedUsers(t)
	u, err := GetStruct[userRow](db, "SELECT name FROM users WHERE id = 2")
	if err != nil {
		t.Fatal(err)
	}
	if u.Name != "Grace" || u.ID != 0 {
		t.Fatalf("GetStruct = %+v", u)
	}
}

type baseRow struct {
	ID int64 `db:"id"`
}

// AuditRow is exported because an embedded pointer is allocated through its
// field, which reflection can set only when the field is exported.
type AuditRow struct {
	Age int `db:"age"`
}

// TestScanFillsEmbeddedStructs: an untagged embedded struct contributes its
// columns, by value or by pointer (allocated when nil), and a shallower field
// wins over a promoted one, as in Go.
func TestScanFillsEmbeddedStructs(t *testing.T) {
	type person struct {
		baseRow
		*AuditRow
		Name string `db:"name"`
	}
	type shadow struct {
		baseRow
		ID string `db:"id"`
	}
	db := seedUsers(t)

	p, err := GetStruct[person](db, "SELECT id, name, age FROM users WHERE id = 2")
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != 2 || p.Name != "Grace" || p.AuditRow == nil || p.Age != 45 {
		t.Fatalf("GetStruct = %+v (audit %+v)", p, p.AuditRow)
	}

	s, err := GetStruct[shadow](db, "SELECT id FROM users WHERE id = 3")
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "3" || s.baseRow.ID != 0 {
		t.Fatalf("shadowed scan = %+v", s)
	}
}

// TestScanRejectsTwoFieldsForOneColumn: two fields at one depth claiming a
// column is ambiguous, and the scan says so instead of picking one.
func TestScanRejectsTwoFieldsForOneColumn(t *testing.T) {
	type dup struct {
		A string `db:"name"`
		B string `db:"name"`
	}
	db := seedUsers(t)
	_, err := GetStruct[dup](db, "SELECT name FROM users WHERE id = 1")
	if err == nil || !strings.Contains(err.Error(), `two fields for column "name"`) {
		t.Fatalf("err = %v", err)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("NewModel accepted two fields for one column")
		}
	}()
	NewModel[dup](db, "users")
}

// TestModelSelectsItsOwnColumns: Model names T's columns instead of *, so a
// struct narrower than the table reads fine under strict scanning, and a
// field the table lacks fails the query instead of reading as zero.
func TestModelSelectsItsOwnColumns(t *testing.T) {
	type narrow struct {
		ID   int64  `db:"id"`
		Name string `db:"name"`
	}
	type stale struct {
		ID    int64  `db:"id"`
		Email string `db:"email"`
	}
	db := seedUsers(t)

	m := NewModel[narrow](db, "users")
	got, err := m.Get(1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Ada" {
		t.Fatalf("Get = %+v", got)
	}
	all, err := m.List()
	if err != nil || len(all) != 3 {
		t.Fatalf("List = %+v, %v", all, err)
	}
	if _, err := m.First("age > ?", 40); err != nil {
		t.Fatal(err)
	}

	_, err = NewModel[stale](db, "users").List()
	if err == nil || !strings.Contains(err.Error(), "email") {
		t.Fatalf("stale model err = %v, want SQLite's no such column", err)
	}
}

func TestNewModelRejectsNonStructs(t *testing.T) {
	db := seedUsers(t)
	defer func() {
		if recover() == nil {
			t.Fatal("NewModel[int] did not panic")
		}
	}()
	NewModel[int](db, "users")
}
