package route

import (
	"database/sql"
	"log"

	"opennamu/route/tool"
)

func User_password_encode_set(tx *sql.Tx, id string) {
	twofa_hash := ""
	twofa_encode := ""
	if tool.Query_row_DB(tx, "select data from user_set where id = ? and name = '2fa_pw'", []any{&twofa_hash}, id) && !tool.Password_is_bcrypt(twofa_hash) {
		tool.Query_row_DB(tx, "select data from user_set where id = ? and name = '2fa_pw_encode'", []any{&twofa_encode}, id)
		if twofa_encode == "" {
			User_save(tx, id, "2fa_pw_encode", tool.Get_user_encode(tx, id))
		}
	}
	User_save(tx, id, "encode", tool.Password_encode_default)
}

func User_password_save(tx *sql.Tx, id string, password_hash string) {
	User_password_encode_set(tx, id)
	User_save(tx, id, "pw", password_hash)
}

func User_password_upgrade(db *sql.DB, id string, name string, password string, verified_hash string) {
	if tool.Password_is_bcrypt(verified_hash) {
		return
	}
	password_hash := tool.Password_encode(db, password, tool.Password_encode_default)
	if err := tool.DB_transaction(db, func(tx *sql.Tx) error {
		result, err := tx.Exec(tool.DB_change("update user_set set data = ? where id = ? and name = ? and data = ?"), password_hash, id, name, verified_hash)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil || count == 0 {
			return err
		}
		if name == "pw" {
			User_password_encode_set(tx, id)
		} else {
			User_save(tx, id, "2fa_pw_encode", tool.Password_encode_default)
		}
		return nil
	}); err != nil {
		log.Printf("[LOGIN] password upgrade failed: %v", err)
	}
}
