package tool

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	db_pool_max_open        = 20
	db_pool_max_transaction = 10
	db_pool_max_pinned      = 3
	db_pool_max_stream      = 4
	db_pool_buffer_bytes    = 1 << 20
	db_cache_entry_bytes    = 64 << 10
	db_cache_max_bytes      = 16 << 20
	db_cache_max_age        = 5 * time.Second
)

const Data_title_query = "select title from data where title = ?"

var db_pool_word_regex = regexp.MustCompile(`[a-z_][a-z0-9_]*`)
var db_pool_source_regex = regexp.MustCompile(`\b(?:from|join)\s+([a-z_][a-z0-9_]*)`)
var db_pool_target_regex = regexp.MustCompile(`\b(?:into|update|from|table)\s+([a-z_][a-z0-9_]*)`)
var db_pool_table_list = DB_table_list()

var (
	db_pool_mutex   sync.Mutex
	db_pool_current *db_pool
	db_pool_key     string
)

type db_pool struct {
	db               *sql.DB
	transaction_slot chan struct{}
	pinned_slot      chan struct{}
	stream_slot      chan struct{}
	all_version      atomic.Uint64
	table_version    map[string]*atomic.Uint64
	cache_mutex      sync.Mutex
	cache            map[string]db_cache_entry
	cache_bytes      int
}

type db_cache_entry struct {
	columns []string
	rows    [][]driver.Value
	version uint64
	made_at time.Time
	size    int
}

type db_pool_connector struct {
	pool *db_pool
}

type db_pool_conn struct {
	connector *db_pool_connector
	pinned    *sql.Conn
	tx        *sql.Tx
	tx_write  []string
}

type db_pool_stmt struct {
	conn  *db_pool_conn
	query string
}

type db_pool_rows struct {
	columns []string
	rows    [][]driver.Value
	index   int
	stream  *sql.Rows
	release func()
}

type db_pool_runner interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func DB_pool_use(db_type string) bool {
	return db_type == "postgres" || db_type == "mysql"
}

func DB_pool_open(set map[string]string) (*sql.DB, error) {
	key := fmt.Sprint(set)

	db_pool_mutex.Lock()
	defer db_pool_mutex.Unlock()
	if db_pool_current == nil || db_pool_key != key {
		db, err := DB_open_set(set)
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(db_pool_max_open)
		db.SetMaxIdleConns(db_pool_max_open)
		db.SetConnMaxIdleTime(time.Minute)

		if db_pool_current != nil {
			_ = db_pool_current.db.Close()
		}
		db_pool_current = &db_pool{
			db:               db,
			transaction_slot: make(chan struct{}, db_pool_max_transaction),
			pinned_slot:      make(chan struct{}, db_pool_max_pinned),
			stream_slot:      make(chan struct{}, db_pool_max_stream),
			table_version:    map[string]*atomic.Uint64{},
			cache:            map[string]db_cache_entry{},
		}
		for table := range db_pool_table_list {
			db_pool_current.table_version[table] = &atomic.Uint64{}
		}
		db_pool_key = key
	}

	db := sql.OpenDB(&db_pool_connector{pool: db_pool_current})
	db.SetMaxIdleConns(-1)
	return db, nil
}

func DB_pool_slot(ctx context.Context, slot chan struct{}) error {
	select {
	case slot <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func DB_pool_write_table_list(query string) []string {
	table_list := []string{}
	for _, match := range db_pool_target_regex.FindAllStringSubmatch(strings.ToLower(query), -1) {
		if _, exists := db_pool_table_list[match[1]]; exists {
			table_list = append(table_list, match[1])
		}
	}
	if len(table_list) == 0 {
		return []string{""}
	}
	return table_list
}

func DB_pool_read_table_list(query string) []string {
	query = strings.ToLower(strings.TrimSpace(query))
	if !strings.HasPrefix(query, "select") {
		return nil
	}
	for _, word := range []string{"for update", "for share", "rand(", "random(", "now(", "current_"} {
		if strings.Contains(query, word) {
			return nil
		}
	}
	for _, match := range db_pool_source_regex.FindAllStringSubmatch(query, -1) {
		if _, exists := db_pool_table_list[match[1]]; !exists {
			return nil
		}
	}

	table_list := []string{}
	for _, word := range db_pool_word_regex.FindAllString(query, -1) {
		if _, exists := db_pool_table_list[word]; exists && !slices.Contains(table_list, word) {
			table_list = append(table_list, word)
		}
	}
	return table_list
}

func (pool *db_pool) Changed(table_list []string) {
	for _, table := range table_list {
		if version, exists := pool.table_version[table]; exists {
			version.Add(1)
		} else {
			pool.all_version.Add(1)
		}
	}
}

func (pool *db_pool) Version(table_list []string) uint64 {
	version := pool.all_version.Load()
	for _, table := range table_list {
		version += pool.table_version[table].Load()
	}
	return version
}

func (connector *db_pool_connector) Connect(context.Context) (driver.Conn, error) {
	return &db_pool_conn{connector: connector}, nil
}

func (connector *db_pool_connector) Driver() driver.Driver {
	return connector
}

func (connector *db_pool_connector) Open(string) (driver.Conn, error) {
	return connector.Connect(context.Background())
}

func (pool *db_pool) Cache_get(key string, version uint64) (db_cache_entry, bool) {
	pool.cache_mutex.Lock()
	defer pool.cache_mutex.Unlock()

	entry, exists := pool.cache[key]
	return entry, exists && entry.version == version && time.Since(entry.made_at) < db_cache_max_age
}

func (pool *db_pool) Cache_set(key string, entry db_cache_entry) {
	pool.cache_mutex.Lock()
	defer pool.cache_mutex.Unlock()

	entry.size += len(key)
	pool.cache_bytes -= pool.cache[key].size
	if pool.cache_bytes+entry.size > db_cache_max_bytes {
		pool.cache = map[string]db_cache_entry{}
		pool.cache_bytes = 0
	}
	pool.cache[key] = entry
	pool.cache_bytes += entry.size
}

func DB_link_preload(db *sql.DB, doc_name string) {
	if db == nil {
		return
	}
	connector, ok := db.Driver().(*db_pool_connector)
	if !ok {
		return
	}

	version := connector.pool.Version([]string{"data"})
	made_at := time.Now()
	rows, err := connector.pool.db.Query(DB_change("select back.link, data.title from back left join data on data.title = back.link where back.title = ?"), doc_name)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		link := ""
		title := sql.NullString{}
		if rows.Scan(&link, &title) != nil {
			return
		}
		key, _ := DB_pool_cache_key(DB_change(Data_title_query), []any{link})
		entry := db_cache_entry{columns: []string{"title"}, version: version, made_at: made_at, size: len(title.String)}
		if title.Valid {
			entry.rows = [][]driver.Value{{title.String}}
		}
		connector.pool.Cache_set(key, entry)
	}
}

func DB_view_acl_preload(db *sql.DB, title_list []string) {
	connector, ok := db.Driver().(*db_pool_connector)
	if !ok {
		return
	}

	version := connector.pool.Version([]string{"acl"})
	made_at := time.Now()
	rows := Query_DB(db, "select distinct title from acl where type = 'view' and data != '' and data != 'normal'")
	defer rows.Close()

	limited := map[string]bool{}
	for rows.Next() {
		title := ""
		if rows.Scan(&title) != nil {
			return
		}
		limited[title] = true
	}
	if rows.Err() != nil {
		return
	}
	for _, title := range title_list {
		if !limited[title] {
			key, _ := DB_pool_cache_key(DB_change(Acl_data_query), []any{title, "view"})
			connector.pool.Cache_set(key, db_cache_entry{columns: []string{"data"}, version: version, made_at: made_at})
		}
	}
}

func DB_pool_cache_key(query string, args []any) (string, bool) {
	key := strings.Builder{}
	key.WriteString(query)
	for _, arg := range args {
		switch value := arg.(type) {
		case nil:
			key.WriteString("\x00n")
		case string:
			key.WriteString("\x00s" + strconv.Itoa(len(value)) + ":" + value)
		case int, int64, bool:
			key.WriteString(fmt.Sprintf("\x00%T:%v", value, value))
		default:
			return "", false
		}
	}
	return key.String(), true
}

func DB_pool_arg_list(named_args []driver.NamedValue) []any {
	args := make([]any, len(named_args))
	postgres := Get_DB_type() == "postgres"
	for index, arg := range named_args {
		args[index] = arg.Value
		if postgres {
			switch arg.Value.(type) {
			case int, int32, int64:
				args[index] = fmt.Sprint(arg.Value)
			}
		}
	}
	return args
}

func DB_pool_session_query(query string) bool {
	query = strings.ToLower(query)
	return strings.Contains(query, "advisory") || strings.Contains(query, "get_lock(") || strings.Contains(query, "release_lock(")
}

func (conn *db_pool_conn) Runner(ctx context.Context, query string) (db_pool_runner, error) {
	if conn.tx != nil {
		return conn.tx, nil
	}
	if conn.pinned == nil && DB_pool_session_query(query) {
		pool := conn.connector.pool
		if err := DB_pool_slot(ctx, pool.pinned_slot); err != nil {
			return nil, err
		}
		pinned, err := pool.db.Conn(ctx)
		if err != nil {
			<-pool.pinned_slot
			return nil, err
		}
		conn.pinned = pinned
	}
	if conn.pinned != nil {
		return conn.pinned, nil
	}
	return conn.connector.pool.db, nil
}

func (conn *db_pool_conn) Changed(query string) {
	table_list := DB_pool_write_table_list(query)
	if conn.tx != nil {
		conn.tx_write = append(conn.tx_write, table_list...)
		return
	}
	conn.connector.pool.Changed(table_list)
}

func (conn *db_pool_conn) CheckNamedValue(*driver.NamedValue) error {
	return nil
}

func (conn *db_pool_conn) Prepare(query string) (driver.Stmt, error) {
	return &db_pool_stmt{conn: conn, query: query}, nil
}

func (conn *db_pool_conn) Close() error {
	if conn.pinned != nil {
		_ = conn.pinned.Raw(func(any) error { return driver.ErrBadConn })
		_ = conn.pinned.Close()
		conn.pinned = nil
		<-conn.connector.pool.pinned_slot
	}
	return nil
}

func (conn *db_pool_conn) Begin() (driver.Tx, error) {
	return conn.BeginTx(context.Background(), driver.TxOptions{})
}

func (conn *db_pool_conn) BeginTx(ctx context.Context, options driver.TxOptions) (driver.Tx, error) {
	pool := conn.connector.pool
	if conn.pinned == nil {
		if err := DB_pool_slot(ctx, pool.transaction_slot); err != nil {
			return nil, err
		}
	}

	sql_options := &sql.TxOptions{Isolation: sql.IsolationLevel(options.Isolation), ReadOnly: options.ReadOnly}
	var tx *sql.Tx
	var err error
	if conn.pinned != nil {
		tx, err = conn.pinned.BeginTx(ctx, sql_options)
	} else {
		tx, err = pool.db.BeginTx(ctx, sql_options)
	}
	if err != nil {
		if conn.pinned == nil {
			<-pool.transaction_slot
		}
		return nil, err
	}
	conn.tx = tx
	conn.tx_write = nil
	return conn, nil
}

func (conn *db_pool_conn) Tx_end(end func() error) error {
	err := end()
	conn.tx = nil
	conn.connector.pool.Changed(conn.tx_write)
	conn.tx_write = nil
	if conn.pinned == nil {
		<-conn.connector.pool.transaction_slot
	}
	return err
}

func (conn *db_pool_conn) Commit() error {
	return conn.Tx_end(conn.tx.Commit)
}

func (conn *db_pool_conn) Rollback() error {
	return conn.Tx_end(conn.tx.Rollback)
}

func (conn *db_pool_conn) ExecContext(ctx context.Context, query string, named_args []driver.NamedValue) (driver.Result, error) {
	runner, err := conn.Runner(ctx, query)
	if err != nil {
		return nil, err
	}
	defer conn.Changed(query)
	return runner.ExecContext(ctx, query, DB_pool_arg_list(named_args)...)
}

func (conn *db_pool_conn) QueryContext(ctx context.Context, query string, named_args []driver.NamedValue) (driver.Rows, error) {
	args := DB_pool_arg_list(named_args)
	connector := conn.connector
	runner, err := conn.Runner(ctx, query)
	if err != nil {
		return nil, err
	}

	cache_key := ""
	version := uint64(0)
	if table_list := DB_pool_read_table_list(query); len(table_list) > 0 && conn.tx == nil && conn.pinned == nil {
		if key, valid := DB_pool_cache_key(query, args); valid {
			cache_key = key
			version = connector.pool.Version(table_list)
			if entry, exists := connector.pool.Cache_get(cache_key, version); exists {
				return &db_pool_rows{columns: entry.columns, rows: entry.rows}, nil
			}
		}
	}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(query)), "select") {
		defer conn.Changed(query)
	}

	made_at := time.Now()
	rows, err := runner.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	result, size, err := connector.pool.Rows_read(rows, conn.tx == nil && conn.pinned == nil)
	if err != nil {
		return nil, err
	}
	if cache_key != "" && result.stream == nil && size <= db_cache_entry_bytes {
		connector.pool.Cache_set(cache_key, db_cache_entry{columns: result.columns, rows: result.rows, version: version, made_at: made_at, size: size})
	}
	return result, nil
}

func DB_pool_row_scan(rows *sql.Rows, count int) ([]driver.Value, int, error) {
	value_list := make([]any, count)
	target_list := make([]any, count)
	for index := range value_list {
		target_list[index] = &value_list[index]
	}
	if err := rows.Scan(target_list...); err != nil {
		return nil, 0, err
	}

	row := make([]driver.Value, count)
	size := 16 * count
	for index, value := range value_list {
		row[index] = value
		switch value := value.(type) {
		case string:
			size += len(value)
		case []byte:
			size += len(value)
		}
	}
	return row, size, nil
}

func (pool *db_pool) Rows_read(rows *sql.Rows, can_stream bool) (*db_pool_rows, int, error) {
	columns, err := rows.Columns()
	if err != nil {
		_ = rows.Close()
		return nil, 0, err
	}

	result := &db_pool_rows{columns: columns}
	size := 0
	for rows.Next() {
		row, row_size, err := DB_pool_row_scan(rows, len(columns))
		if err != nil {
			_ = rows.Close()
			return nil, 0, err
		}
		result.rows = append(result.rows, row)
		size += row_size

		if can_stream && size > db_pool_buffer_bytes {
			can_stream = false
			select {
			case pool.stream_slot <- struct{}{}:
				result.stream = rows
				result.release = func() { <-pool.stream_slot }
				return result, size, nil
			default:
			}
		}
	}
	err = rows.Err()
	if close_err := rows.Close(); err == nil {
		err = close_err
	}
	return result, size, err
}

func (rows *db_pool_rows) Columns() []string {
	return rows.columns
}

func (rows *db_pool_rows) Next(target []driver.Value) error {
	if rows.index < len(rows.rows) {
		copy(target, rows.rows[rows.index])
		rows.index++
		return nil
	}
	if rows.stream == nil {
		return io.EOF
	}
	rows.rows = nil
	if !rows.stream.Next() {
		if err := rows.stream.Err(); err != nil {
			return err
		}
		return io.EOF
	}
	row, _, err := DB_pool_row_scan(rows.stream, len(rows.columns))
	copy(target, row)
	return err
}

func (rows *db_pool_rows) Close() error {
	if rows.stream == nil {
		return nil
	}
	err := rows.stream.Close()
	rows.stream = nil
	rows.release()
	return err
}

func (stmt *db_pool_stmt) Close() error {
	return nil
}

func (stmt *db_pool_stmt) NumInput() int {
	return -1
}

func (stmt *db_pool_stmt) Exec([]driver.Value) (driver.Result, error) {
	return nil, errors.New("context is required")
}

func (stmt *db_pool_stmt) Query([]driver.Value) (driver.Rows, error) {
	return nil, errors.New("context is required")
}

func (stmt *db_pool_stmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	return stmt.conn.ExecContext(ctx, stmt.query, args)
}

func (stmt *db_pool_stmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	return stmt.conn.QueryContext(ctx, stmt.query, args)
}
