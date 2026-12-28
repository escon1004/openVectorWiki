package tool

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"path"
	"strconv"
	"strings"
)

const file_blob_in_db = "chunk_no = '00000000' and substr(data, 1, 3) <> 'r2:'"
const file_move_failure_max = 5

func File_blob_move_all_r2(db *sql.DB) (int, int, int, error) {
	moved, failed := 0, 0
	remaining := func() int {
		count := 0
		Query_row_DB(db, "select count(*) from file_blob where "+file_blob_in_db, []any{&count})
		return count
	}
	if Get_file_storage_type(db) != "r2" {
		return moved, failed, remaining(), errors.New("file storage is not r2")
	}
	config, err := R2_config_load(db)
	if err != nil {
		return moved, failed, remaining(), err
	}

	doc_name_list := []string{}
	rows := Query_DB(db, "select doc_name from file_blob where "+file_blob_in_db+" order by doc_name")
	defer rows.Close()
	for rows.Next() {
		doc_name := ""
		if err := rows.Scan(&doc_name); err != nil {
			return moved, failed, remaining(), err
		}
		doc_name_list = append(doc_name_list, doc_name)
	}
	if err := rows.Err(); err != nil {
		return moved, failed, remaining(), err
	}

	failed_in_row := 0
	for index, doc_name := range doc_name_list {
		done, err := File_blob_move_r2(db, config, doc_name)
		if err != nil {
			log.Printf("[R2] %s move failed: %v", doc_name, err)
			failed++
			failed_in_row++
			if failed_in_row == file_move_failure_max {
				return moved, failed, remaining(), errors.New("stopped after repeated failures")
			}
			continue
		}
		failed_in_row = 0
		if done {
			moved++
		}
		if (index+1)%100 == 0 {
			log.Printf("[R2] %d / %d", index+1, len(doc_name_list))
		}
	}

	left := remaining()
	if failed > 0 || left > 0 {
		return moved, failed, left, errors.New("some files were not moved")
	}
	return moved, failed, left, nil
}

func File_blob_move_r2(db *sql.DB, config R2_config, doc_name string) (moved bool, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("%v", recovered)
		}
	}()

	reader, err := File_blob_open(db, doc_name)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer reader.Close()
	if reader.r2_key != "" {
		return false, nil
	}

	object, err := config.Upload(strings.TrimPrefix(path.Ext(doc_name), "."), reader, reader.Size())
	keep_object := object.Key == ""
	defer func() {
		if !keep_object {
			if err := config.Delete(object.Key); err != nil {
				log.Printf("[R2] %s cleanup failed: %v", object.Key, err)
			}
		}
	}()
	if err != nil {
		return false, err
	}
	if object.Size != reader.Size() || object.Etag != reader.Etag() {
		return false, errors.New("database file does not match its size and hash")
	}
	if err := config.Verify(object); err != nil {
		return false, err
	}

	keep_object = true
	moved, err = File_blob_swap_r2(db, doc_name, object)
	if err != nil {
		return false, fmt.Errorf("%s: %w", object.Key, err)
	}
	keep_object = moved
	return moved, nil
}

func (config R2_config) Verify(object R2_object) error {
	body, err := config.Open(object.Key, 0)
	if err != nil {
		return err
	}
	defer body.Close()

	hasher := sha256.New()
	size, err := io.Copy(hasher, body)
	if err != nil {
		return err
	}
	if size != object.Size || hex.EncodeToString(hasher.Sum(nil)) != object.Etag {
		return errors.New("r2 file does not match the database file")
	}
	return nil
}

func File_blob_swap_r2(db *sql.DB, doc_name string, object R2_object) (bool, error) {
	changed_error := errors.New("file changed")
	size := strconv.FormatInt(object.Size, 10)
	err := DB_transaction_retry(db, func(tx *sql.Tx) error {
		result, err := tx.Exec(
			DB_change("update file_blob set data = ? where doc_name = ? and "+file_blob_in_db),
			r2_blob_prefix+object.Key,
			doc_name,
		)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed != 1 {
			return changed_error
		}

		current_size, current_etag := "", ""
		if err := tx.QueryRow(
			DB_change("select blob_size, blob_etag from file_blob where doc_name = ? order by chunk_no desc limit 1"),
			doc_name,
		).Scan(&current_size, &current_etag); err != nil {
			return err
		}
		if current_size != size || current_etag != object.Etag {
			return changed_error
		}

		if _, err := tx.Exec(DB_change("delete from file_blob where doc_name = ? and chunk_no <> '00000000'"), doc_name); err != nil {
			return err
		}
		_, err = tx.Exec(
			DB_change("update file_blob set blob_size = ?, blob_etag = ? where doc_name = ? and chunk_no = '00000000'"),
			size,
			object.Etag,
			doc_name,
		)
		return err
	})
	if errors.Is(err, changed_error) {
		return false, nil
	}
	return err == nil, err
}
