package server

import (
	"path/filepath"
	"testing"
)

func database(t *testing.T) *Server {
	t.Helper()
	s, e := Open(filepath.Join(t.TempDir(), "test.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.DB.Close() })
	return s
}
func TestStore(t *testing.T) {
	s := database(t)
	if e := s.Admin("user@example.org", "long password", false); e != nil {
		t.Fatal(e)
	}
	if s.Admin("admin@example.org", "long password", false) == nil {
		t.Fatal("second admin")
	}
	if s.transact(func(x tx) { x.exec("update config_meta set revision=5"); fail(409, "TEST", "") }) == nil {
		t.Fatal("rollback")
	}
	var v int
	if e := s.DB.QueryRow("select revision from config_meta").Scan(&v); e != nil || v != 0 {
		t.Fatal(e, v)
	}
}
