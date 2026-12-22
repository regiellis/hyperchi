package database

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"
)

// GetStruct runs query and scans the first row into a T, which must be a
// struct. Columns map to fields by db tag, else by field name, and an untagged
// embedded struct contributes its fields. A column with no field is an error
// unless DBConfig.LenientScan is set; a field with no column keeps its zero
// value, so a query may select a subset of the struct. It returns ErrNoRows
// when there is no row.
func GetStruct[T any](db *DB, query string, args ...any) (T, error) {
	return GetStructContext[T](context.Background(), db, query, args...)
}

// GetStructContext is GetStruct bound to ctx, usually the request's.
func GetStructContext[T any](ctx context.Context, db *DB, query string, args ...any) (result T, err error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return result, err
	}
	defer closeRows(rows, &err)

	if !rows.Next() {
		return result, noRowErr(rows)
	}
	if err := scanIntoStruct(rows, &result, db.strictScan()); err != nil {
		return result, err
	}
	return result, nil
}

// ListStruct runs query and scans every row into a T, as GetStruct does. No
// rows gives a nil slice.
func ListStruct[T any](db *DB, query string, args ...any) ([]T, error) {
	return ListStructContext[T](context.Background(), db, query, args...)
}

// ListStructContext is ListStruct bound to ctx, usually the request's.
func ListStructContext[T any](ctx context.Context, db *DB, query string, args ...any) (results []T, err error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer closeRows(rows, &err)

	for rows.Next() {
		var item T
		if err := scanIntoStruct(rows, &item, db.strictScan()); err != nil {
			return nil, err
		}
		results = append(results, item)
	}
	return results, rows.Err()
}

// closeRows closes rows and reports a close failure through err when the
// query itself succeeded.
func closeRows(rows *sql.Rows, err *error) {
	if cerr := rows.Close(); cerr != nil && *err == nil {
		*err = cerr
	}
}

// GetStructTx is GetStruct inside tx.
func GetStructTx[T any](tx *Tx, query string, args ...any) (result T, err error) {
	rows, err := tx.Query(query, args...)
	if err != nil {
		return result, err
	}
	defer closeRows(rows, &err)

	if !rows.Next() {
		return result, noRowErr(rows)
	}

	if err := scanIntoStruct(rows, &result, tx.db.strictScan()); err != nil {
		return result, err
	}

	return result, nil
}

// ListStructTx is ListStruct inside tx.
func ListStructTx[T any](tx *Tx, query string, args ...any) (results []T, err error) {
	rows, err := tx.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer closeRows(rows, &err)

	for rows.Next() {
		var item T
		if err := scanIntoStruct(rows, &item, tx.db.strictScan()); err != nil {
			return nil, err
		}
		results = append(results, item)
	}

	return results, rows.Err()
}

// fieldMaps caches structFields per struct type, so ListStruct reflects over a
// type once rather than once per row.
var fieldMaps sync.Map // reflect.Type -> fieldMap

// fieldMap maps each column name to the index path of the field that receives
// it, and keeps the columns in field order for Model's SELECT list.
type fieldMap struct {
	index   map[string][]int
	columns []string
	err     error
}

var (
	scannerType = reflect.TypeFor[sql.Scanner]()
	timeType    = reflect.TypeFor[time.Time]()
)

// structFields maps column names to the exported fields that receive them:
// the field's db tag, else its name. Fields tagged "-" and unexported fields
// get no entry. An untagged embedded struct contributes its own fields, as
// promoted fields do in Go: a shallower field wins over a deeper one, and two
// fields claiming one column at the same depth is an error.
func structFields(t reflect.Type) fieldMap {
	if cached, ok := fieldMaps.Load(t); ok {
		if fields, ok := cached.(fieldMap); ok {
			return fields
		}
	}
	fields := fieldMap{index: make(map[string][]int)}
	depth := make(map[string]int)
	for _, field := range reflect.VisibleFields(t) {
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("db")
		if tag == "-" {
			continue
		}
		if tag == "" && field.Anonymous && flattens(field.Type) {
			continue // its fields are visited on their own
		}
		if hasUnexportedPointerStep(t, field.Index) {
			continue // cannot be allocated through reflection
		}
		if tag == "" {
			tag = field.Name
		}
		d := len(field.Index)
		if prev, ok := depth[tag]; ok {
			if prev == d && fields.err == nil {
				fields.err = fmt.Errorf("database: %s has two fields for column %q", t, tag)
			}
			if prev <= d {
				continue
			}
		} else {
			fields.columns = append(fields.columns, tag)
		}
		depth[tag] = d
		fields.index[tag] = field.Index
	}
	// The map is never written after this point, so callers that lose the
	// race to store it can read either copy.
	fieldMaps.Store(t, fields)
	return fields
}

// flattens reports whether an embedded field of type t is a group of columns
// rather than one column: a struct, or a pointer to one, that is not a
// sql.Scanner or a time.Time.
func flattens(t reflect.Type) bool {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || t == timeType {
		return false
	}
	return !reflect.PointerTo(t).Implements(scannerType) && !t.Implements(scannerType)
}

// hasUnexportedPointerStep reports whether reaching index passes through an
// unexported embedded pointer, which reflection cannot allocate when nil.
func hasUnexportedPointerStep(t reflect.Type, index []int) bool {
	for _, i := range index[:len(index)-1] {
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		f := t.Field(i)
		if f.Type.Kind() == reflect.Pointer && !f.IsExported() {
			return true
		}
		t = f.Type
	}
	return false
}

// fieldByIndexAlloc is FieldByIndex that allocates nil embedded pointers on
// the way, so a promoted field of an embedded *Base can receive a column.
func fieldByIndexAlloc(v reflect.Value, index []int) reflect.Value {
	for i, x := range index {
		if i > 0 && v.Kind() == reflect.Pointer {
			if v.IsNil() {
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		v = v.Field(x)
	}
	return v
}

// scanIntoStruct scans the current row into the struct dest points to. When
// strict, a column with no field is an error naming it: a mistyped db tag or
// a renamed column would otherwise leave the field silently at its zero
// value. Lenient scanning reads and discards such columns.
func scanIntoStruct(rows *sql.Rows, dest any, strict bool) error {
	columns, err := rows.Columns()
	if err != nil {
		return err
	}

	v := reflect.ValueOf(dest)
	if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("destination must be a pointer to a struct")
	}
	structValue := v.Elem()
	fields := structFields(structValue.Type())
	if fields.err != nil {
		return fields.err
	}

	scanDests := make([]any, len(columns))
	for i, col := range columns {
		if index, ok := fields.index[col]; ok {
			scanDests[i] = fieldByIndexAlloc(structValue, index).Addr().Interface()
			continue
		}
		if strict {
			return fmt.Errorf("database: column %q has no field in %s; add a field tagged db:%q, "+
				"leave the column out of the query, or set DBConfig.LenientScan", col, structValue.Type(), col)
		}
		var discard any
		scanDests[i] = &discard
	}

	return rows.Scan(scanDests...)
}

// Model reads rows of one table into T with the struct scanning of GetStruct.
// Its queries select T's own columns rather than *, so a field whose column
// the table lacks fails the query with SQLite's "no such column", and a table
// column T does not declare is never read.
type Model[T any] struct {
	db      *DB
	table   string
	columns string
}

// NewModel returns a Model for table. The table name is interpolated into
// queries (identifiers cannot be bound as parameters), so it must be a plain
// identifier; anything else panics. T must be a struct with at least one
// column field, and two fields claiming one column panic too: both are
// mistakes in the program, not in its data.
func NewModel[T any](db *DB, table string) *Model[T] {
	mustValidateIdentifier("table", table)
	t := reflect.TypeFor[T]()
	if t.Kind() != reflect.Struct {
		panic(fmt.Sprintf("database: NewModel needs a struct type, got %s", t))
	}
	fields := structFields(t)
	if fields.err != nil {
		panic(fields.err)
	}
	if len(fields.columns) == 0 {
		panic(fmt.Sprintf("database: %s has no column fields", t))
	}
	quoted := make([]string, len(fields.columns))
	for i, col := range fields.columns {
		quoted[i] = `"` + strings.ReplaceAll(col, `"`, `""`) + `"`
	}
	return &Model[T]{
		db:      db,
		table:   table,
		columns: strings.Join(quoted, ", "),
	}
}

// Get returns the row whose id column equals id, or ErrNoRows.
func (m *Model[T]) Get(id any) (T, error) {
	query := fmt.Sprintf("SELECT %s FROM %s WHERE id = ?", m.columns, m.table)
	return GetStruct[T](m.db, query, id)
}

// List returns every row of the table.
func (m *Model[T]) List() ([]T, error) {
	query := fmt.Sprintf("SELECT %s FROM %s", m.columns, m.table)
	return ListStruct[T](m.db, query)
}

// Where returns the rows matching condition.
//
// SECURITY: condition is concatenated verbatim into the SQL and is NOT
// validated. It MUST be a developer-controlled, static SQL fragment with "?"
// placeholders for user-supplied values, which go in args and are bound as
// parameters. Never interpolate user input into condition.
func (m *Model[T]) Where(condition string, args ...any) ([]T, error) {
	query := fmt.Sprintf("SELECT %s FROM %s WHERE %s", m.columns, m.table, condition)
	return ListStruct[T](m.db, query, args...)
}

// First returns the first row matching condition, or ErrNoRows. condition
// follows the Where contract.
func (m *Model[T]) First(condition string, args ...any) (T, error) {
	query := fmt.Sprintf("SELECT %s FROM %s WHERE %s LIMIT 1", m.columns, m.table, condition)
	return GetStruct[T](m.db, query, args...)
}

// Count returns the number of rows in the table.
func (m *Model[T]) Count() (int, error) {
	return m.db.Count(m.table, "")
}

// CountWhere returns the number of rows matching condition, which follows
// the Where contract.
func (m *Model[T]) CountWhere(condition string, args ...any) (int, error) {
	return m.db.Count(m.table, condition, args...)
}

// Exists reports whether the table has any row.
func (m *Model[T]) Exists() (bool, error) {
	return m.db.Exists(m.table, "")
}

// ExistsWhere reports whether any row matches condition, which follows the
// Where contract.
func (m *Model[T]) ExistsWhere(condition string, args ...any) (bool, error) {
	return m.db.Exists(m.table, condition, args...)
}
