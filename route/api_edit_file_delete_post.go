package route

import (
	"database/sql"
	"log"
	"net/url"
	"os"

	"opennamu/route/tool"
)

type Api_file_delete_result struct {
	Response tool.Api_status `json:"response"`
}

func Api_edit_file_delete_post(config tool.Config, doc_name string, values url.Values) (Api_file_delete_result, *tool.Api_error) {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	var return_data Api_file_delete_result
	if !tool.Check_permission(db, "file_delete", config.IP) {
		return return_data, tool.Api_error_require_auth("")
	}
	storage_db := tool.File_blob_available(db)
	file_path := ""
	if storage_db {
		if _, _, valid := File_rename_parts(doc_name); !valid {
			return return_data, tool.Api_error_general("invalid file")
		}
	} else {
		var valid bool
		file_path, valid = File_storage_path(tool.Get_file_main_dir(db), doc_name)
		if !valid {
			return return_data, tool.Api_error_general("invalid file")
		}
	}

	if values.Get("with_doc") != "" {
		if api_err := Api_edit_delete_post(config, doc_name, values.Get("send"), values.Get("copyright_agreement")); api_err != nil {
			return return_data, tool.Api_error_general("delete error")
		}
	}
	if storage_db {
		r2_key := tool.File_blob_r2_key(db, doc_name)
		if err := tool.R2_delete_file(db, r2_key); err != nil {
			log.Printf("[R2] %s delete failed: %v", doc_name, err)
			return return_data, tool.Api_error_general("file delete error")
		}
		moved_r2_key := ""
		if err := tool.DB_transaction(db, func(tx *sql.Tx) (err error) {
			moved_r2_key, err = tool.File_blob_take(tx, doc_name)
			return err
		}); err != nil {
			return return_data, tool.Api_error_general("file delete error")
		}
		if moved_r2_key != r2_key {
			if err := tool.R2_delete_file(db, moved_r2_key); err != nil {
				log.Printf("[R2] %s cleanup failed: %v", moved_r2_key, err)
			}
		}
	} else if err := os.Remove(file_path); err != nil && !os.IsNotExist(err) {
		return return_data, tool.Api_error_general("file delete error")
	}
	tool.Do_insert_auth_history(db, config.IP, "file_delete ("+doc_name+")")

	return_data.Response = tool.Api_status_ok
	return return_data, nil
}
