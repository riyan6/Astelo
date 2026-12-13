package main

import (
	"astral/internal/protocol"
	"astral/internal/server"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"golang.org/x/term"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

func main() {
	syscall.Umask(0077)
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
func run() error {
	file := flag.String("config", "/etc/astelo/server.json", "config")
	version := flag.Bool("version", false, "version")
	flag.Parse()
	if *version {
		fmt.Println(protocol.BuildVersion)
		return nil
	}
	args := flag.Args()
	if flag.Arg(0) == "keygen" && len(args) == 2 {
		pub, priv, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			return e
		}
		f, e := os.OpenFile(args[1], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		if _, e = f.Write(priv); e != nil {
			f.Close()
			return e
		}
		if e = f.Close(); e != nil {
			return e
		}
		fmt.Println(base64.RawStdEncoding.EncodeToString(pub))
		return nil
	}
	var c struct {
		Listen, Database, PublicOrigin, StaticDir, PublicKey string
		MeasurementEnabled                                   *bool
	}
	b, e := os.ReadFile(*file)
	if e != nil {
		return e
	}
	if e = protocol.Strict(b, &c); e != nil {
		return e
	}
	pub, errKey := base64.RawStdEncoding.DecodeString(c.PublicKey)
	if errKey != nil || len(pub) != 32 {
		return errors.New("set publicKey from keygen")
	}
	u, e := url.Parse(c.PublicOrigin)
	ip, _, err := net.SplitHostPort(c.Listen)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.Path != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || err != nil || !net.ParseIP(ip).IsLoopback() || c.Database == "" {
		return errors.New("check HTTPS publicOrigin, loopback listen and database")
	}
	if flag.Arg(0) == "check-config" {
		return nil
	}
	s, e := server.Open(c.Database)
	if e != nil {
		return e
	}
	defer s.DB.Close()
	s.Static = c.StaticDir
	s.Origin = c.PublicOrigin
	s.Measure = c.MeasurementEnabled == nil || *c.MeasurementEnabled
	switch flag.Arg(0) {
	case "migrate":
		return nil
	case "admin":
		if len(args) == 4 && args[1] == "init" && args[3] == "--password-stdin" {
			data, err := io.ReadAll(io.LimitReader(os.Stdin, 515))
			if err != nil {
				return err
			}
			pass := bytes.TrimSuffix(bytes.TrimSuffix(data, []byte("\n")), []byte("\r"))
			if bytes.ContainsAny(pass, "\r\n") {
				return errors.New("expected a single password line")
			}
			return s.Admin(args[2], string(pass), false)
		}
		if len(args) != 3 || args[1] != "init" && args[1] != "reset" {
			return errors.New("admin init EMAIL [--password-stdin] or admin reset EMAIL")
		}
		fmt.Fprint(os.Stderr, "Password: ")
		pass, e := term.ReadPassword(int(os.Stdin.Fd()))
		if e != nil {
			return e
		}
		return s.Admin(args[2], string(pass), args[1] == "reset")
	case "agent":
		if len(args) != 3 {
			return errors.New("agent issue|bundle|revoke|confirm-retired LINE")
		}
		action := args[1]
		if action == "bundle" {
			action = "issue"
		}
		m, e := s.Binding(action, args[2])
		if e != nil {
			return e
		}
		if args[1] == "bundle" {
			m["serverUrl"] = c.PublicOrigin
			m["publicKey"] = c.PublicKey
		}
		return json.NewEncoder(os.Stdout).Encode(m)
	case "serve", "":
		// 只有启动 HTTP 服务需要凭据，迁移、签发入口和管理账号命令不读取私钥。
		dir := os.Getenv("CREDENTIALS_DIRECTORY")
		if !filepath.IsAbs(dir) {
			return errors.New("missing systemd signing credential: check astelo-server.service LoadCredential")
		}
		key, err := os.ReadFile(filepath.Join(dir, "approval.key"))
		if err != nil {
			return errors.New("cannot read systemd signing credential approval.key")
		}
		err = s.SetSigningKey(pub, key)
		clear(key)
		if err != nil {
			return err
		}
	default:
		return errors.New("unknown command")
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	srv := http.Server{Addr: c.Listen, Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 90 * time.Second}
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	tick := time.NewTicker(10 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case e := <-done:
			return e
		case <-tick.C:
			s.Cleanup()
		case <-ctx.Done():
			timeout, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			return srv.Shutdown(timeout)
		}
	}
}
