package tool

import (
	"crypto/sha256"
	"crypto/sha3"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

const Password_encode_default = "bcrypt"

func Get_main_encode(db DB_runner) string {
	encode := ""
	Query_row_DB(
		db,
		`select data from other where name = "encode"`,
		[]any{&encode},
	)

	if encode == "" {
		encode = "sha3"
	}

	return encode
}

func Password_bcrypt_input(password string) []byte {
	hash_data := sha256.Sum256([]byte("opennamu-bcrypt\n" + password))
	return []byte(base64.StdEncoding.EncodeToString(hash_data[:]))
}

func Password_is_bcrypt(password_hash string) bool {
	return strings.HasPrefix(password_hash, "$2")
}

func Password_verify(db *sql.DB, password string, password_hash string, encode string) bool {
	if password_hash == "" {
		return false
	}
	if Password_is_bcrypt(password_hash) {
		return bcrypt.CompareHashAndPassword([]byte(password_hash), Password_bcrypt_input(password)) == nil
	}
	if encode == Password_encode_default {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(password_hash), []byte(Password_encode(db, password, encode))) == 1
}

func Password_encode(db *sql.DB, password string, encode string) string {
	if encode == "" {
		encode = Get_main_encode(db)
	}

	switch encode {
	case Password_encode_default:
		hash_data, err := bcrypt.GenerateFromPassword(Password_bcrypt_input(password), bcrypt.DefaultCost)
		if err != nil {
			panic(err)
		}
		return string(hash_data)
	case "sha256":
		hash_data := sha256.Sum256([]byte(password))
		return hex.EncodeToString(hash_data[:])
	case "sha3":
		hash_data := sha3.Sum256([]byte(password))
		return hex.EncodeToString(hash_data[:])
	case "sha3-512":
		hash_data := sha3.Sum512([]byte(password))
		return hex.EncodeToString(hash_data[:])
	}

	salt_key := ""
	Query_row_DB(
		db,
		`select data from other where name = "salt_key"`,
		[]any{&salt_key},
	)

	salted_password := password + salt_key

	if encode == "sha3-salt" {
		hash_data := sha3.Sum256([]byte(salted_password))
		return hex.EncodeToString(hash_data[:])
	}

	hash_data := sha3.Sum512([]byte(salted_password))
	return hex.EncodeToString(hash_data[:])
}

func Get_user_encode(db DB_runner, id string) string {
	encode := ""
	Query_row_DB(
		db,
		`select data from user_set where id = ? and name = "encode"`,
		[]any{&encode},
		id,
	)

	if encode == "" {
		encode = Get_main_encode(db)
	}

	return encode
}

func Password_check(db *sql.DB, id string, password string) bool {
	db_password := ""

	Query_row_DB(
		db,
		`select data from user_set where id = ? and name = 'pw'`,
		[]any{&db_password},
		id,
	)

	return Password_verify(db, password, db_password, Get_user_encode(db, id))
}
