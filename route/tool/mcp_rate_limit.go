package tool

import (
	"database/sql"
	"strconv"
	"strings"
	"sync"
	"time"
)

const Mcp_default_rpm = 60
const Mcp_default_write_rpm = 10
const Mcp_max_rpm = 10000
const mcp_rate_window = time.Minute

var mcp_rate_lock sync.Mutex
var mcp_rate_map = map[string][]time.Time{}

func Mcp_rpm_parse(value string, default_value int) (int, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return default_value, true
	}
	limit, err := strconv.Atoi(value)
	if err != nil || limit < 1 || limit > Mcp_max_rpm {
		return default_value, false
	}
	return limit, true
}

func Mcp_rpm(db *sql.DB, name string, default_value int) int {
	limit, _ := Mcp_rpm_parse(Get_setting_value_exact(db, name, "", ""), default_value)
	return limit
}

func Mcp_rate_take(key string, limit int, now time.Time) (bool, int) {
	mcp_rate_lock.Lock()
	defer mcp_rate_lock.Unlock()

	time_list := mcp_rate_map[key]
	start := 0
	for start < len(time_list) && now.Sub(time_list[start]) >= mcp_rate_window {
		start++
	}
	time_list = append([]time.Time{}, time_list[start:]...)
	if len(time_list) >= limit {
		mcp_rate_map[key] = time_list
		wait := mcp_rate_window - now.Sub(time_list[len(time_list)-limit])
		return false, max(1, int((wait+time.Second-1)/time.Second))
	}
	mcp_rate_map[key] = append(time_list, now)
	return true, 0
}
