package route

import (
	"database/sql"

	"opennamu/route/tool"
)

func Api_user_password_post(config tool.Config, current_password string, password string, password_repeat string) *tool.Api_error {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	if tool.IP_or_user(config.IP) {
		return tool.Api_error_require_auth("")
	}
	if password == "" {
		return tool.Api_error_general("password empty")
	}
	if password != password_repeat {
		return tool.Api_error_general("password different")
	}
	minimum := User_other(db, "password_min_length")
	if minimum != "" && tool.Get_len(password) < tool.Str_to_int(minimum) {
		return tool.Api_error_general("password too short")
	}
	if !tool.Password_check(db, config.IP, current_password) {
		return tool.Api_error_general("password error")
	}
	password_hash := tool.Password_encode(db, password, tool.Password_encode_default)
	if err := tool.DB_transaction(db, func(tx *sql.Tx) error {
		User_password_save(tx, config.IP, password_hash)
		return nil
	}); err != nil {
		panic(err)
	}
	return nil
}
