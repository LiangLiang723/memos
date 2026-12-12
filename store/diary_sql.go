package store

import (
	"strconv"
	"strings"
)

// All callers pass SQL literals. Parameters are bound by database/sql.
func (s *Store) bindDiarySQL(sql string) string {
	if s.profile.Driver != "postgres" {
		return sql
	}
	var n int
	var b strings.Builder
	for _, r := range sql {
		if r == '?' {
			n++
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(n))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (s *Store) diaryUsers() string {
	if s.profile.Driver == "postgres" {
		return `"user"`
	}
	return "`user`"
}

func (s *Store) readTime(field string) string {
	if s.profile.Driver == "mysql" {
		return "UNIX_TIMESTAMP(" + field + ")"
	}
	return field
}

func (s *Store) timeArgument() string {
	if s.profile.Driver == "mysql" {
		return "FROM_UNIXTIME(?)"
	}
	return "?"
}
