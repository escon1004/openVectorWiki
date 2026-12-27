package route

import (
	"database/sql"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"opennamu/route/tool"
	"opennamu/route/tool/markup"
)

func Api_file_upload_make_document(db *sql.DB, doc_name string, doc_data string, ip string) bool {
	if db == nil {
		return false
	}

	backlink_mutex.Lock()
	defer backlink_mutex.Unlock()

	err := tool.DB_transaction(db, func(tx *sql.Tx) error {
		if _, err := tx.Exec(tool.DB_change("insert into data (title, data) values (?, ?)"), doc_name, doc_data); err != nil {
			return err
		}
		tool.Do_add_history(tx, doc_name, doc_data, tool.Get_time(), ip, "", "0", "upload", "")
		return nil
	})
	if err != nil {
		return false
	}
	tool.Search_index_sync(db, doc_name)
	markup.Get_render(db, doc_name, doc_data, "backlink")
	return true
}

func File_upload_document_data(db *sql.DB, doc_name string, license string, license_text string) string {
	if license == "" {
		license = "direct_input"
	}
	license_is_registered := license != "direct_input" && tool.Get_html_filter_value(db, license, "image_license")[0] != ""
	license = strings.ReplaceAll(license, "]", "_")
	doc_data := license + "\n"
	if tool.Get_document_markup(db, doc_name, "document") == "namumark" {
		if license_is_registered {
			doc_data += "[include(틀:" + license + ")]\n"
		}
		doc_data += "[[category:" + license + "]]\n"
	}
	doc_data += license_text

	return doc_data
}

func File_upload_store_db(config tool.Config, db *sql.DB, doc_name string, file_reader io.Reader, file_max_bytes int64, old_doc_exists bool, replace bool, license string, license_text string) (Api_file_upload_result, *tool.Api_error) {
	var return_value Api_file_upload_result

	blob_exists := tool.File_blob_exists(db, doc_name)
	if blob_exists && !replace {
		return return_value, tool.Api_error_general("already exist")
	} else if blob_exists && !old_doc_exists && !tool.Check_permission(db, "file_delete", config.IP) {

		return return_value, tool.Api_error_require_auth("")
	}

	doc_data := ""
	if !old_doc_exists {
		doc_data = File_upload_document_data(db, doc_name, license, license_text)
	}

	use_r2 := tool.Get_file_storage_type(db) == "r2"
	r2_config := tool.R2_config{}
	r2_object := tool.R2_object{}
	old_r2_key := ""
	var store_err error
	if use_r2 {
		if r2_config, store_err = tool.R2_config_load(db); store_err == nil {
			_, extension, _ := File_rename_parts(doc_name)
			r2_object, store_err = r2_config.Upload(extension, file_reader, file_max_bytes)
		}
	} else {
		var temp_file *os.File
		if temp_file, store_err = os.CreateTemp("", "opennamu-upload-*"); store_err == nil {
			defer os.Remove(temp_file.Name())
			defer temp_file.Close()

			if _, store_err = io.Copy(temp_file, io.LimitReader(file_reader, file_max_bytes+1)); store_err == nil {
				_, store_err = temp_file.Seek(0, io.SeekStart)
			}
			file_reader = temp_file
		}
	}
	if store_err == nil {
		store_err = func() error {

			backlink_mutex.Lock()
			defer backlink_mutex.Unlock()

			return tool.DB_transaction(db, func(tx *sql.Tx) error {
				if blob_exists {
					old_r2_key = tool.File_blob_r2_key(tx, doc_name)
					if err := tool.File_blob_delete(tx, doc_name); err != nil {
						return err
					}
				}
				if use_r2 {
					tool.File_blob_put_r2(tx, doc_name, r2_object)
				} else if _, err := tool.File_blob_put(tx, doc_name, file_reader, file_max_bytes); err != nil {
					return err
				}

				if old_doc_exists {

					old_doc_data := ""
					tool.Query_row_DB(tx, "select data from data where title = ?", []any{&old_doc_data}, doc_name)
					tool.Do_add_history(tx, doc_name, old_doc_data, tool.Get_time(), config.IP, "", "0", "upload", "")
					return nil
				}

				if _, err := tx.Exec(tool.DB_change("insert into data (title, data) values (?, ?)"), doc_name, doc_data); err != nil {
					return err
				}
				tool.Do_add_history(tx, doc_name, doc_data, tool.Get_time(), config.IP, "", "0", "upload", "")
				return nil
			})
		}()
		unused_r2_key := old_r2_key
		if store_err != nil {
			unused_r2_key = r2_object.Key
		}
		if err := tool.R2_delete_file(db, unused_r2_key); err != nil {
			log.Printf("[R2] %s cleanup failed: %v", unused_r2_key, err)
		}
	}
	if store_err != nil {
		if errors.Is(store_err, tool.File_blob_err_too_large) {
			return return_value, tool.Api_error_general("file too large")
		} else if errors.Is(store_err, tool.File_blob_err_empty) {
			return return_value, tool.Api_error_general("invalid data")
		}

		log.Printf("[FILE] %s store failed: %v", doc_name, store_err)
		return return_value, tool.Api_error_general("file write fail")
	}

	if !old_doc_exists {
		tool.Search_index_sync(db, doc_name)
		markup.Get_render(db, doc_name, doc_data, "backlink")
	}

	return_value.Response = tool.Api_status_ok
	return_value.Doc_name = doc_name
	return return_value, nil
}

type Api_file_upload_result struct {
	Response tool.Api_status `json:"response"`
	Doc_name string          `json:"data"`
}

func Api_file_upload_post_reader(config tool.Config, file_name string, file_reader io.Reader, file_ext string, license string, license_text string, captcha string, check_captcha bool, many_upload bool, replace bool) (Api_file_upload_result, *tool.Api_error) {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	file_name = strings.TrimSpace(file_name)
	file_ext = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(file_ext)), ".")

	allowed_ext := tool.Get_ext_allow_list(db)
	var return_value Api_file_upload_result

	if file_reader == nil || file_name == "" || file_ext == "" {
		return return_value, tool.Api_error_general("invalid data")
	} else if strings.ContainsAny(file_name, `/\`) || strings.Contains(file_name, ".") || strings.ContainsAny(file_name, "[]{}|\r\n") {
		return return_value, tool.Api_error_general("unallowed file name")
	} else if _, ok := allowed_ext[file_ext]; !ok {
		return return_value, tool.Api_error_general("unallowed ext")
	} else if tool.Get_file_name_unallow_check(db, file_name+"."+file_ext) {
		return return_value, tool.Api_error_general("unallowed file name")
	} else if !tool.Check_permission(db, "upload", config.IP) || (many_upload && !tool.Check_permission(db, "multiple_upload", config.IP)) {
		return return_value, tool.Api_error_require_auth("")
	} else if check_captcha && !tool.Captcha_check(db, config.Session, config.IP, captcha) {
		return return_value, tool.Api_error_general("recaptcha")
	}

	file_max_size := tool.Get_file_max_size_by_extension(db, file_ext)
	if file_max_size <= 0 {
		file_max_size = tool.Get_file_max_size(db)
	}
	if file_max_size <= 0 {
		file_max_size = 2
	}
	file_max_bytes := int64(file_max_size) * 1000 * 1000

	doc_name := "file:" + file_name + "." + file_ext
	var old_doc_name string
	old_doc_exists := tool.Query_row_DB(db, "select title from data where title = ?", []any{&old_doc_name}, doc_name)
	if old_doc_exists && !replace {
		return return_value, tool.Api_error_general("already exist")
	} else if old_doc_exists && !tool.Check_acl(db, doc_name, "", "document_edit", config.IP) {

		return return_value, tool.Api_error_require_auth("")
	}

	if tool.File_blob_available(db) {
		return File_upload_store_db(config, db, doc_name, file_reader, file_max_bytes, old_doc_exists, replace, license, license_text)
	}

	main_dir := tool.Get_file_main_dir(db)
	if err := os.MkdirAll(main_dir, 0o755); err != nil {
		return return_value, tool.Api_error_general("directory create fail")
	}

	file_full_dir := tool.File_name_to_dir(file_name, file_ext)
	dst_path := filepath.Join(main_dir, file_full_dir)
	if _, err := os.Stat(dst_path); err == nil {
		if !replace {
			return return_value, tool.Api_error_general("already exist")
		} else if !old_doc_exists && !tool.Check_permission(db, "file_delete", config.IP) {

			return return_value, tool.Api_error_require_auth("")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return return_value, tool.Api_error_general("exist check fail")
	}

	temp_file, err := os.CreateTemp(main_dir, ".opennamu-upload-*")
	if err != nil {
		return return_value, tool.Api_error_general("file create fail")
	}
	temp_path := temp_file.Name()
	temp_closed := false
	temp_removed := true
	defer func() {
		if !temp_closed {
			_ = temp_file.Close()
		}
		if temp_removed {
			_ = os.Remove(temp_path)
		}
	}()

	written, err := io.Copy(temp_file, io.LimitReader(file_reader, file_max_bytes+1))
	if err != nil {
		return return_value, tool.Api_error_general("file write fail")
	}
	if written == 0 {
		return return_value, tool.Api_error_general("invalid data")
	}
	if written > file_max_bytes {
		return return_value, tool.Api_error_general("file too large")
	}
	if err := temp_file.Chmod(0o644); err != nil {
		return return_value, tool.Api_error_general("file write fail")
	}
	if err := temp_file.Close(); err != nil {
		temp_closed = true
		return return_value, tool.Api_error_general("file write fail")
	}
	temp_closed = true

	rename_err := os.Rename(temp_path, dst_path)
	if rename_err != nil && replace && errors.Is(rename_err, os.ErrExist) {
		if err := os.Remove(dst_path); err == nil {
			rename_err = os.Rename(temp_path, dst_path)
		}
	}
	if rename_err != nil {
		return return_value, tool.Api_error_general("file write fail")
	}
	temp_removed = false

	if old_doc_exists {

		old_doc_data := ""
		tool.Query_row_DB(db, "select data from data where title = ?", []any{&old_doc_data}, doc_name)
		tool.Do_add_history(db, doc_name, old_doc_data, tool.Get_time(), config.IP, "", "0", "upload", "")

		return_value.Response = tool.Api_status_ok
		return_value.Doc_name = doc_name
		return return_value, nil
	}

	doc_data := File_upload_document_data(db, doc_name, license, license_text)

	if !Api_file_upload_make_document(db, doc_name, doc_data, config.IP) {
		_ = os.Remove(dst_path)
		return return_value, tool.Api_error_general("document create fail")
	}

	return_value.Response = tool.Api_status_ok
	return_value.Doc_name = doc_name
	return return_value, nil
}

func Api_file_upload_post(config tool.Config, file_name string, file_data string, file_ext string) (Api_file_upload_result, *tool.Api_error) {
	decoded, err := tool.Get_base64_decode(strings.TrimSpace(file_data))
	if err != nil || len(decoded) == 0 {
		return Api_file_upload_result{}, tool.Api_error_general("invalid data")
	}

	return Api_file_upload_post_reader(config, file_name, strings.NewReader(decoded), file_ext, "direct_input", "", "", false, false, false)
}

func Api_file_upload_post_secure(config tool.Config, file_name string, file_data string, file_ext string, license string, license_text string, captcha string) (Api_file_upload_result, *tool.Api_error) {
	decoded, err := tool.Get_base64_decode(strings.TrimSpace(file_data))
	if err != nil || len(decoded) == 0 {
		return Api_file_upload_result{}, tool.Api_error_general("invalid data")
	}

	return Api_file_upload_post_reader(config, file_name, strings.NewReader(decoded), file_ext, license, license_text, captcha, true, false, false)
}
