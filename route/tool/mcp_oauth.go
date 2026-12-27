package tool

import (
	"crypto/subtle"
	"database/sql"
	"strings"
	"time"
)

const Mcp_oauth_path = "/oauth/"
const Mcp_oauth_access_time = time.Hour
const mcp_oauth_refresh_time = 90 * 24 * time.Hour
const mcp_oauth_access_type = "ona"
const mcp_oauth_refresh_type = "onr"

func Mcp_oauth_public_path(path string) bool {
	return strings.HasPrefix(path, "/.well-known/oauth-") || path == Mcp_oauth_path+"register" || path == Mcp_oauth_path+"token"
}

func Mcp_oauth_token_make(record *Bot_key_record, now time.Time) (string, string) {
	access := Get_random_key(bot_key_secret_size)
	refresh := Get_random_key(bot_key_secret_size)
	record.Old_refresh_hash = record.Refresh_hash
	record.Access_hash = Bot_key_hash(access)
	record.Access_expire = now.Add(Mcp_oauth_access_time).Unix()
	record.Refresh_hash = Bot_key_hash(refresh)
	record.Refresh_expire = now.Add(mcp_oauth_refresh_time).Unix()
	return access, refresh
}

func Mcp_oauth_token_parse(token string, token_type string) (string, string, bool) {
	parts := strings.Split(token, "_")
	if len(parts) != 3 || parts[0] != token_type || len(parts[1]) != bot_key_prefix_size || len(parts[2]) != bot_key_secret_size {
		return "", "", false
	}
	return parts[1], Bot_key_hash(parts[2]), true
}

func Mcp_oauth_record(db *sql.DB, prefix string) (Bot_key_record, string, bool) {
	record := Bot_key_record{}
	data := ""
	if !Query_row_DB(db, "select data from user_set where id = ? and name = ? limit 1", []any{&data}, prefix, bot_key_user_set_name) {
		return record, "", false
	}
	if json.Unmarshal([]byte(data), &record) != nil || record.Owner == "" || record.Refresh_hash == "" {
		return record, "", false
	}
	return record, data, Get_user_set_exists(db, record.Owner, "pw")
}

func Mcp_oauth_make(db *sql.DB, user_id string, client_id string, client_name string, now time.Time) (string, string, bool) {
	if !Get_user_set_exists(db, user_id, "pw") {
		return "", "", false
	}

	connection_list := []Bot_key_record{}
	for _, record := range Get_bot_key_list(db, user_id) {
		if record.Refresh_hash == "" {
			continue
		}
		if record.Refresh_expire <= now.Unix() {
			Bot_key_revoke(db, user_id, record.Hash)
			continue
		}
		connection_list = append(connection_list, record)
	}
	if len(connection_list) >= bot_key_max_count {
		oldest := connection_list[0]
		for _, record := range connection_list {
			if max(record.Created, record.Last_used) < max(oldest.Created, oldest.Last_used) {
				oldest = record
			}
		}
		Bot_key_revoke(db, user_id, oldest.Hash)
	}

	record := Bot_key_record{
		Owner:       user_id,
		Label:       client_name,
		Created:     now.Format("2006-01-02 15:04:05"),
		Client_hash: Bot_key_hash(client_id),
	}
	access, refresh := Mcp_oauth_token_make(&record, now)
	prefix := Bot_key_prefix(record.Refresh_hash)
	data, err := json.Marshal(record)
	if err != nil {
		return "", "", false
	}
	if _, err := db.Exec(DB_change("insert into user_set (id, name, data) values (?, ?, ?)"), prefix, bot_key_user_set_name, string(data)); err != nil {
		return "", "", false
	}
	return mcp_oauth_access_type + "_" + prefix + "_" + access, mcp_oauth_refresh_type + "_" + prefix + "_" + refresh, true
}

func Mcp_oauth_verify(db *sql.DB, token string, now time.Time) (string, bool, bool) {
	prefix, hash, valid := Mcp_oauth_token_parse(token, mcp_oauth_access_type)
	if !valid {
		return "", false, false
	}
	record, data, exists := Mcp_oauth_record(db, prefix)
	if !exists || subtle.ConstantTimeCompare([]byte(record.Access_hash), []byte(hash)) != 1 || record.Access_expire <= now.Unix() {
		return "", false, false
	}
	Bot_key_touch(db, prefix, data)
	return record.Owner, record.Read_only, true
}

func Mcp_oauth_refresh(db *sql.DB, token string, client_id string, now time.Time) (string, string, bool) {
	prefix, hash, valid := Mcp_oauth_token_parse(token, mcp_oauth_refresh_type)
	if !valid {
		return "", "", false
	}
	for attempt := 0; attempt < 3; attempt++ {
		record, old_data, exists := Mcp_oauth_record(db, prefix)
		if !exists || record.Client_hash != Bot_key_hash(client_id) {
			return "", "", false
		}
		if subtle.ConstantTimeCompare([]byte(record.Old_refresh_hash), []byte(hash)) == 1 {
			Bot_key_revoke(db, record.Owner, prefix)
			return "", "", false
		}
		if subtle.ConstantTimeCompare([]byte(record.Refresh_hash), []byte(hash)) != 1 || record.Refresh_expire <= now.Unix() {
			return "", "", false
		}

		access, refresh := Mcp_oauth_token_make(&record, now)
		data, err := json.Marshal(record)
		if err != nil {
			return "", "", false
		}
		result, err := db.Exec(
			DB_change("update user_set set data = ? where id = ? and name = ? and data = ?"),
			string(data), prefix, bot_key_user_set_name, old_data,
		)
		if err != nil {
			return "", "", false
		}
		if count, err := result.RowsAffected(); err == nil && count == 1 {
			return mcp_oauth_access_type + "_" + prefix + "_" + access, mcp_oauth_refresh_type + "_" + prefix + "_" + refresh, true
		}
	}
	return "", "", false
}
