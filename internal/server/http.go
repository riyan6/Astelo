package server

import (
	"astral/internal/protocol"
	"astral/migrations"
	"crypto/subtle"
	"database/sql"
	"errors"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const cookieName = "__Host-astral"

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/clash/", s.subscription)
	mux.HandleFunc("/api/", s.api)
	mux.HandleFunc("/agent/", s.api)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		var v int
		if s.DB.QueryRow("pragma user_version").Scan(&v) != nil || v != migrations.Version {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(200)
	})
	files := http.FileServer(http.Dir(s.Static))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if s.Static == "" || r.Method != "GET" && r.Method != "HEAD" {
			http.NotFound(w, r)
			return
		}
		f, e := os.Stat(filepath.Join(s.Static, filepath.Clean(r.URL.Path)))
		if e != nil || f.IsDir() {
			http.ServeFile(w, r, filepath.Join(s.Static, "index.html"))
			return
		}
		files.ServeHTTP(w, r)
	})
	return mux
}
func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	req := random(12)
	var body any
	var cookie *http.Cookie
	status := 200
	path, admin := strings.CutPrefix(r.URL.Path, "/api/v1/")
	limit := int64(65536)
	if !admin {
		limit = 1 << 20
	} else if path == "lines" || strings.HasPrefix(path, "lines/") && r.Method == "PUT" {
		limit = 128 << 10
	} else if path == "restore" || path == "restore/validate" || path == "exits/import" {
		limit = 5 << 20
	} else if path == "clash" {
		limit = 1 << 20
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		err = problem{413, "BODY_TOO_LARGE", "请求过大"}
	} else if r.Method != "GET" && r.Method != "DELETE" && !isJSON(r) {
		err = problem{415, "CONTENT_TYPE", "请使用 JSON"}
	} else if admin && r.Method != "GET" && r.Header.Get("Origin") != s.Origin {
		err = problem{403, "FORBIDDEN", "来源无效"}
	} else if admin && path == "auth/login" && r.Method == "POST" {
		body, cookie, err = s.authenticate(r, b, req)
	} else {
		err = s.transact(func(t tx) {
			t.request = req
			if !admin {
				t.udpCapable = slices.Contains(strings.Fields(r.Header.Get(protocol.CapabilityHeader)), protocol.UDPForward)
				body = t.agent(r.Header.Get("Authorization"), r.URL.Path, r.Method, b, s.Measure)
				return
			}
			c, e := r.Cookie(cookieName)
			var csrf, email string
			var expires int64
			if e != nil || !t.scan("select email,csrf_token,expires_at from sessions join admins on admin_id=id where token_hash=? and expires_at>?", []any{protocol.Hash([]byte(c.Value)), now()}, &email, &csrf, &expires) {
				fail(401, "UNAUTHENTICATED", "请重新登录")
			}
			t.actor = email
			if r.Method != "GET" && subtle.ConstantTimeCompare([]byte(csrf), []byte(r.Header.Get("X-CSRF-Token"))) != 1 {
				fail(403, "CSRF_INVALID", "请求凭据无效")
			}
			switch r.Method + " " + path {
			case "GET auth/me":
				body = M{"email": email, "csrfToken": csrf, "expiresAt": expires}
			case "POST auth/logout":
				t.exec("delete from sessions where token_hash=?", protocol.Hash([]byte(c.Value)))
				cookie = session("", -1)
				status = 204
			case "GET proxy-nodes":
				body = t.directNodeView()
			case "POST proxy-nodes":
				body = t.changeDirectNode(r.Method, "", "", b)
			case "GET network":
				body = t.network()
			case "GET clash/domain":
				body = M{"domain": t.accelerationDomain()}
			case "PUT clash/domain":
				body = t.saveAccelerationDomain(b)
			case "GET clash":
				body = t.clashView()
			case "PUT clash":
				body = t.saveClash(b)
			case "GET logs":
				body = t.logs(r)
			case "GET backup":
				if t.scan("select 1 from direct_nodes limit 1", nil, new(int)) {
					fail(409, "DATABASE_BACKUP_REQUIRED", "含独立节点，请备份数据库与原签名密钥")
				}
				if t.scan("select 1 from exit_profiles limit 1", nil, new(int)) {
					fail(409, "DATABASE_BACKUP_REQUIRED", "含落地协议，请改用数据库备份并保留原签名密钥；JSON 不包含协议凭据")
				}
				if t.scan("select 1 from clash_config where payload is not null", nil, new(int)) {
					fail(409, "DATABASE_BACKUP_REQUIRED", "含 Clash 订阅配置，请备份数据库与原签名密钥")
				}
				body = t.backup()
				if len(encode(body)) > 5<<20 {
					fail(413, "BODY_TOO_LARGE", "请使用数据库备份")
				}
			case "POST restore/validate":
				body = t.restore(b, true)
			default:
				switch {
				case r.Method == "PUT" && strings.HasPrefix(path, "resource-order/"):
					body = t.saveGridOrder(strings.TrimPrefix(path, "resource-order/"), b)
				case (r.Method == "PUT" || r.Method == "DELETE") && strings.HasPrefix(path, "proxy-nodes/"):
					body = t.changeDirectNode(r.Method, strings.TrimPrefix(path, "proxy-nodes/"), r.Header.Get("If-Match"), b)
				case strings.HasPrefix(path, "clash/links/"):
					status, body = t.clashLink(strings.TrimPrefix(path, "clash/links/"), r.Method)
				case r.Method == "POST" && strings.HasPrefix(path, "profiles/") && strings.HasSuffix(path, "/export"):
					id := strings.TrimSuffix(strings.TrimPrefix(path, "profiles/"), "/export")
					body = t.exportProfile(id)
				case r.Method == "POST" && strings.HasPrefix(path, "lines/") && strings.HasSuffix(path, "/enrollment"):
					line := strings.TrimSuffix(strings.TrimPrefix(path, "lines/"), "/enrollment")
					body = t.enrollment(line, r.Header.Get("If-Match"), b)
				case strings.HasPrefix(path, "latency/"):
					status, body = t.latency(r, path, b, s.Measure)
				case r.Method == "GET" && strings.HasPrefix(path, "operations/"):
					body = t.operation(strings.TrimPrefix(path, "operations/"))
				case r.Method == "GET":
					fail(404, "NOT_FOUND", "接口不存在")
				default:
					status, body = t.write(r.Method, path, r.Header.Get("If-Match"), r.Header.Get("Idempotency-Key"), b)
				}
			}
		})
	}
	if err != nil {
		var p problem
		if !errors.As(err, &p) {
			switch {
			case strings.Contains(err.Error(), "UNIQUE constraint failed: rules.line"):
				p = problem{409, "LISTENER_CONFLICT", "监听已被占用"}
			case strings.Contains(err.Error(), "UNIQUE constraint"):
				p = problem{409, "DUPLICATE_ID", "编号重复"}
			case strings.Contains(err.Error(), "FOREIGN KEY") || strings.Contains(err.Error(), "DRAIN_REQUIRED"):
				p = problem{409, "IN_USE", "资源仍在使用或待退役"}
			case strings.Contains(err.Error(), "SQLITE_BUSY"):
				p = problem{503, "STORE_BUSY", "请稍后重试"}
			default:
				log.Printf("request=%s failed: %T", req, err)
				p = problem{500, "INTERNAL", "服务异常"}
			}
		}
		status = p.status
		body = M{"requestId": req, "code": p.code, "message": p.message}
		if status == 429 || status == 503 {
			w.Header().Set("Retry-After", "30")
		}
	} else if cookie != nil {
		http.SetCookie(w, cookie)
	}
	w.WriteHeader(status)
	if status != 204 {
		if _, e := w.Write(encode(body)); e != nil {
			log.Printf("response %s: %v", req, e)
		}
	}
}
func isJSON(r *http.Request) bool {
	v, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return e == nil && v == "application/json"
}
func session(value string, age int) *http.Cookie {
	return &http.Cookie{Name: cookieName, Value: value, Secure: true, HttpOnly: true, Path: "/", SameSite: http.SameSiteStrictMode, MaxAge: age}
}
func (s *Server) authenticate(r *http.Request, b []byte, req string) (any, *http.Cookie, error) {
	select {
	case s.login <- struct{}{}:
		defer func() { <-s.login }()
	default:
		return nil, nil, problem{429, "RATE_LIMITED", "稍后重试"}
	}
	var a struct{ Email, Password string }
	if protocol.Strict(b, &a) != nil || len(a.Email) > 254 || len(a.Password) > 512 {
		return nil, nil, problem{400, "INVALID_JSON", "登录格式错误"}
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	keys := []string{"ip" + host, "email" + strings.ToLower(a.Email)}
	cutoff := time.Now().Add(-time.Minute)
	for k, times := range s.failures {
		for len(times) > 0 && times[0].Before(cutoff) {
			times = times[1:]
		}
		if len(times) == 0 {
			delete(s.failures, k)
		} else {
			s.failures[k] = times
		}
	}
	for _, k := range keys {
		if len(s.failures[k]) >= 5 {
			return nil, nil, problem{429, "RATE_LIMITED", "请稍后重试"}
		}
	}
	var stored string
	e := s.DB.QueryRow("select password_hash from admins where email=?", a.Email).Scan(&stored)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return nil, nil, e
	}
	salt, _, _ := strings.Cut(stored, ".")
	match := subtle.ConstantTimeCompare([]byte(password(a.Password, salt)), []byte(stored)) == 1
	token, csrf := random(32), random(32)
	exp := now() + 43200000
	e = s.transact(func(t tx) {
		t.request = req
		if !match {
			t.audit("登录失败", "", "")
			return
		}
		require(t.scan("select 1 from admins where email=? and password_hash=?", []any{a.Email, stored}, new(int)), "密码已变更")
		t.actor = a.Email
		t.exec("insert into sessions values(?,'admin',?,?)", protocol.Hash([]byte(token)), csrf, exp)
		t.audit("登录", "", "")
	})
	if e != nil {
		return nil, nil, e
	}
	if !match {
		for _, k := range keys {
			s.failures[k] = append(s.failures[k], time.Now())
		}
		return nil, nil, problem{401, "UNAUTHENTICATED", "账号或密码不正确"}
	}
	return M{"email": a.Email, "csrfToken": csrf, "expiresAt": exp}, session(token, 43200), nil
}
func (t tx) logs(r *http.Request) M {
	q := r.URL.Query()
	n, _ := strconv.Atoi(q.Get("limit"))
	if n <= 0 || n > 200 {
		n = 200
	}
	before, _ := strconv.ParseInt(q.Get("beforeId"), 10, 64)
	if before <= 0 {
		before = 1<<63 - 1
	}
	items := []M{}
	var next any
	t.each(`select id,time,actor,action,detail,request_id,operation_id from audit where id<? and (?='' or action=?) and instr(lower(action||detail),lower(?))>0 order by id desc limit ?`, []any{before, q.Get("action"), q.Get("action"), q.Get("q"), n + 1}, func(row *sql.Rows) {
		var id, at int64
		var actor, action, detail, req string
		var op *string
		check(row.Scan(&id, &at, &actor, &action, &detail, &req, &op))
		if len(items) == n {
			next = items[n-1]["id"]
			return
		}
		items = append(items, M{"id": id, "time": at, "actor": actor, "action": action, "detail": detail, "requestId": req, "operationId": op})
	})
	return M{"items": items, "nextBeforeId": next}
}
