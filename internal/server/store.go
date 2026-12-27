package server

import (
	"astral/internal/protocol"
	"astral/migrations"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/crypto/argon2"
	"log"
	_ "modernc.org/sqlite"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

type M = map[string]any
type Server struct {
	DB             *sql.DB
	signingKey     ed25519.PrivateKey
	Origin, Static string
	Measure        bool
	login          chan struct{}
	failures       map[string][]time.Time
}
type tx struct {
	*sql.Tx
	actor, request string
	signingKey     ed25519.PrivateKey
	origin         string
	udpCapable     bool
}
type problem struct {
	status        int
	code, message string
}

func (p problem) Error() string         { return p.code + " " + p.message }
func fail(status int, code, msg string) { panic(problem{status, code, msg}) }
func require(ok bool, msg string) {
	if !ok {
		fail(422, "VALIDATION_FAILED", msg)
	}
}
func check(err error) {
	if err != nil {
		panic(err)
	}
}
func now() int64 { return time.Now().UnixMilli() }

var enc = base64.RawStdEncoding

func random(n int) string {
	b := make([]byte, n)
	_, err := rand.Read(b)
	check(err)
	return base64.RawURLEncoding.EncodeToString(b)
}
func newUUID() string {
	var b [16]byte
	_, err := rand.Read(b[:])
	check(err)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
func encode(v any) []byte { b, e := json.Marshal(v); check(e); return b }
func decode(b []byte, v any) {
	if strings.TrimSpace(string(b)) == "null" || protocol.Strict(b, v) != nil {
		fail(400, "INVALID_JSON", "请求字段或格式有误")
	}
}
func Open(file string) (*Server, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: abs}
	db, e := sql.Open("sqlite", u.String()+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_txlock=immediate")
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	s := &Server{DB: db, Measure: true, login: make(chan struct{}, 1), failures: map[string][]time.Time{}}
	e = s.transact(func(t tx) {
		var v int
		t.scan("pragma user_version", nil, &v)
		switch v {
		case 0:
			t.exec(migrations.SQL)
			fallthrough
		case 1:
			t.exec("select compat_group,signature from exits limit 0")
			t.exec(migrations.FixedEntry)
			fallthrough
		case 2:
			t.exec(migrations.Enrollment)
			fallthrough
		case 3:
			t.exec(migrations.LocalServices)
			fallthrough
		case 4:
			t.exec(migrations.MultiEntry)
			fallthrough
		case 5:
			t.exec(migrations.Profiles)
			fallthrough
		case 6:
			t.exec(migrations.Clash)
			fallthrough
		case 7:
			t.exec(migrations.ForwardNamesLatency)
			fallthrough
		case 8:
			t.exec(migrations.DirectNodes)
			fallthrough
		case 9:
			t.exec(migrations.UDPForward)
			fallthrough
		case 10:
			t.exec(migrations.GridOrder)
			fallthrough
		case 11:
			t.exec(migrations.SubscriptionDomain)
			fallthrough
		case migrations.Version:
			for _, table := range []string{"lines", "exits", "rules", "direct_nodes"} {
				t.exec("select grid_position from " + table + " limit 0")
			}
			t.exec("select udp from rules limit 0")
			t.exec("select udp_capable from agents limit 0")
			t.exec("select id,revision,payload from direct_nodes limit 0")
			t.exec("select name from rules limit 0")
			t.exec("select profile_id,endpoint_rev from profile_latest limit 0")
			t.exec("select profile_id,minute from profile_samples limit 0")
			t.exec("select revision,payload,acceleration_domain from clash_config limit 0")
			t.exec("select subscription_id,token_hash from clash_links limit 0")
			t.exec("select rule_id,id from clash_routes limit 0")
			t.exec("select profile_id from rule_profiles limit 0")
			t.exec("select entry_host,entry_port,listen_port,type from line_mappings limit 0")
			t.exec("select panel_enrolled from agents limit 0")
			t.exec("select local_line_uid from exits limit 0")
			t.exec("select local_services from agents limit 0")
			t.exec("select entry_host,entry_port,listen_port from lines limit 0")
			t.exec("select line_uid,code_hash,plan_hash from enrollments limit 0")
		default:
			panic(fmt.Errorf("unsupported database version %d", v))
		}
	})
	if e != nil {
		db.Close()
		return nil, e
	}
	return s, nil
}

// 所有事务共用一个错误边界。任意 SQL 失败或业务拒绝均回滚，提交后才返回响应。
func (s *Server) transact(f func(tx)) (err error) {
	defer func() {
		if v := recover(); v != nil {
			if e, ok := v.(error); ok {
				err = e
			} else {
				panic(v)
			}
		}
	}()
	a, e := s.DB.Begin()
	if e != nil {
		return e
	}
	defer a.Rollback()
	f(tx{Tx: a, actor: "system", request: random(12), signingKey: s.signingKey, origin: s.Origin})
	return a.Commit()
}
func (t tx) exec(q string, args ...any) int64 {
	r, e := t.Exec(q, args...)
	check(e)
	n, e := r.RowsAffected()
	check(e)
	return n
}
func (t tx) scan(q string, args []any, out ...any) bool {
	e := t.QueryRow(q, args...).Scan(out...)
	if errors.Is(e, sql.ErrNoRows) {
		return false
	}
	check(e)
	return true
}
func (t tx) each(q string, args []any, read func(*sql.Rows)) {
	r, e := t.Query(q, args...)
	check(e)
	defer r.Close()
	for r.Next() {
		read(r)
	}
	check(r.Err())
}
func (t tx) audit(action, detail, op string) {
	t.exec("insert into audit(time,actor,action,detail,request_id,operation_id) values(?,?,?,?,?,nullif(?,''))", now(), t.actor, action, detail, t.request, op)
}
func password(pass string, salt string) string {
	return salt + "." + enc.EncodeToString(argon2.IDKey([]byte(pass), []byte(salt), 3, 65536, 1, 32))
}
func (s *Server) Admin(email, pass string, reset bool) error {
	if !strings.Contains(email, "@") || len(pass) < 12 || len(pass) > 512 {
		return errors.New("邮箱无效或密码长度不在 12–512 字节之间")
	}
	hash := password(pass, random(16))
	return s.transact(func(t tx) {
		if reset {
			require(t.exec("update admins set password_hash=? where email=?", hash, email) == 1, "管理员不存在")
			t.exec("delete from sessions")
			t.exec("delete from enrollments")
		} else {
			require(!t.scan("select id from admins", nil, new(string)), "管理员已存在")
			t.exec("insert into admins values('admin',?,?,?)", email, hash, now())
		}
		t.audit("管理员凭据更新", email, "")
	})
}
func (s *Server) Cleanup() {
	if e := s.transact(func(t tx) {
		t.exec("delete from sessions where expires_at<=?", now())
		t.exec("delete from enrollments where expires_at<=?", now())
		t.exec("delete from idempotency where expires_at<=?", now())
		t.exec("delete from refresh_jobs where expires_at<?", now()-86400000)
		t.exec("delete from samples where (line_uid,exit_uid,endpoint_rev,minute) in (select line_uid,exit_uid,endpoint_rev,minute from samples where minute<? limit 2000)", now()/60000-10080)
		t.exec("delete from profile_samples where (line_uid,profile_id,endpoint_rev,minute) in (select line_uid,profile_id,endpoint_rev,minute from profile_samples where minute<? limit 2000)", now()/60000-10080)
	}); e != nil {
		log.Print("cleanup: ", e)
	}
}
