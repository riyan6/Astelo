// Package approval implements the opt-in, local-only approval service.
// The web process can request signatures for TCP targets, but cannot read the key.
package approval

import (
	"astral/internal/protocol"
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const Socket = "/run/astelo-signer/approval.sock"

type Client struct {
	Path      string
	PublicKey ed25519.PublicKey
}

func (c *Client) Enabled() bool {
	if c == nil || len(c.PublicKey) != ed25519.PublicKeySize {
		return false
	}
	info, err := os.Stat(c.Path)
	return err == nil && info.Mode()&os.ModeSocket != 0
}

var excluded = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
}

// 不在管理机代拨或解析 DNS。Agent 在每次实际连接前核验全部解析结果。
func PublicHost(host string) bool {
	if host == "" || protocol.Host(host) != host {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || host == "168.63.129.16" {
			return false
		}
		for _, p := range excluded {
			if p.Contains(ip) {
				return false
			}
		}
		return true
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".home.arpa", ".onion", ".invalid"} {
		if strings.HasSuffix("."+host, suffix) {
			return false
		}
	}
	return strings.Contains(host, ".")
}

// 只接收一条规范化的目标记录。没有通用签名、密钥导出或网络监听接口。
func signOne(conn net.Conn, key ed25519.PrivateKey) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(time.Second))
	data, err := io.ReadAll(io.LimitReader(conn, 2049))
	var target protocol.Target
	if err != nil || len(data) > 2048 || protocol.Strict(data, &target) != nil ||
		!protocol.ID.MatchString(target.ID) || !protocol.ID.MatchString(target.UID) ||
		target.Rev < 1 || target.Port < 1 || target.Port > 65535 ||
		target.Signature != "" || !PublicHost(target.Host) {
		return
	}
	conn.Write(ed25519.Sign(key, target.Message()))
}

func (c *Client) Sign(target protocol.Target) (string, error) {
	conn, err := net.DialTimeout("unix", c.Path, time.Second)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(time.Second))
	if err = json.NewEncoder(conn).Encode(target); err != nil {
		return "", err
	}
	if err = conn.(*net.UnixConn).CloseWrite(); err != nil {
		return "", err
	}
	sig, err := io.ReadAll(io.LimitReader(conn, ed25519.SignatureSize+1))
	if err != nil || !ed25519.Verify(c.PublicKey, target.Message(), sig) {
		return "", errors.New("invalid signer response")
	}
	return base64.RawStdEncoding.EncodeToString(sig), nil
}

func Run(ctx context.Context, path string) error {
	dir := os.Getenv("CREDENTIALS_DIRECTORY")
	if !filepath.IsAbs(dir) {
		return errors.New("systemd credential required")
	}
	key, err := os.ReadFile(filepath.Join(dir, "approval.key"))
	if err != nil || len(key) != ed25519.PrivateKeySize || !bytes.Equal(ed25519.NewKeyFromSeed(key[:32]), key) {
		return errors.New("invalid approval credential")
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer listener.Close()
	if err = os.Chmod(path, 0660); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		signOne(conn, key)
	}
}
