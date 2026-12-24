package protocol

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"regexp"
	"strings"
	"unicode/utf8"
)

// BuildVersion is set from the release tag at build time.
var BuildVersion = "dev"

// AgentSetupSHA256 pins the entire release bootstrap and its bundled scripts.
var AgentSetupSHA256 string

type Target struct {
	UID       string `json:"exitUid"`
	ID        string `json:"exitId"`
	Rev       int64  `json:"endpointRev"`
	Host      string `json:"host"`
	Port      int    `json:"targetPort"`
	Signature string `json:"signature"`
	LocalLine string `json:"localLineUid,omitempty"`
}

func (t Target) Message() []byte {
	t.Signature = ""
	b, _ := json.Marshal(t)
	if t.LocalLine != "" {
		return append([]byte("astral-local-target-v1\n"), b...)
	}
	return append([]byte("astral-target-v1\n"), b...)
}
func (t Target) Approved(key ed25519.PublicKey) bool {
	sig, e := base64.RawStdEncoding.DecodeString(t.Signature)
	return e == nil && len(key) == 32 && ed25519.Verify(key, t.Message(), sig)
}

// Only advertise this capability in the HTTP header: older controllers strictly decode Report.
const CapabilityHeader = "Astelo-Capabilities"
const UDPForward = "udp-forward-v1"

type Route struct {
	UDP    bool   `json:"udp,omitempty"`
	Rule   string `json:"ruleId"`
	Listen int    `json:"port"`
	Epoch  int64  `json:"epoch"`
	Target
}
type Snapshot struct {
	Schema int     `json:"schema"`
	Line   string  `json:"lineUid"`
	Rev    int64   `json:"revision"`
	Routes []Route `json:"listeners"`
}
type Version struct {
	Rev  int64  `json:"revision"`
	Hash string `json:"sha256"`
	Code string `json:"code,omitempty"`
}
type Report struct {
	LocalServices []LocalService `json:"localServices,omitempty"`
	Binding       string         `json:"bindingId"`
	Seq           int64          `json:"seq"`
	Version       string         `json:"version"`
	Runtime       string         `json:"runtime"`
	Issues        []int          `json:"issues"`
	Applied       *Version       `json:"applied"`
	Rejected      *Version       `json:"rejected"`
	Applying      *Version       `json:"applying"`
}
type Reply struct {
	FixedProof string          `json:"fixedProof,omitempty"`
	Time       int64           `json:"serverTime"`
	Line       string          `json:"lineUid"`
	Binding    string          `json:"bindingId"`
	Desired    int64           `json:"desiredRev"`
	Hash       string          `json:"sha256"`
	Snapshot   json.RawMessage `json:"snapshot"`
	Catalog    int64           `json:"catalogRev"`
	Job        string          `json:"refreshJobId"`
	Measure    bool            `json:"measurementEnabled"`
}
type Catalog struct {
	Rev     int64    `json:"catalogRev"`
	Targets []Target `json:"targets"`
}
type Sample struct {
	UID    string `json:"exitUid"`
	Rev    int64  `json:"endpointRev"`
	At     int64  `json:"measuredAt"`
	Status string `json:"status"`
	Delay  *int64 `json:"delayUs"`
}
type Batch struct {
	Binding string   `json:"bindingId"`
	Catalog int64    `json:"catalogRev"`
	Minute  int64    `json:"minute"`
	Job     string   `json:"jobId"`
	Items   []Sample `json:"items"`
}

func Hash(b []byte) string           { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func Address(h string, p int) string { return net.JoinHostPort(h, fmt.Sprint(p)) }

var ID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")
var label = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func Host(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if a, e := netip.ParseAddr(h); e == nil && a.Zone() == "" {
		return a.Unmap().String()
	}
	if len(h) > 253 || strings.Trim(h, "0123456789.") == "" {
		return ""
	}
	for _, l := range strings.Split(h, ".") {
		if !label.MatchString(l) {
			return ""
		}
	}
	return h
}

// encoding/json 默认接受重复字段，额外检查嵌套对象和大小写别名。
func Strict(b []byte, v any) error {
	if !utf8.Valid(b) {
		return errors.New("invalid UTF8")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	var walk func(int) error
	walk = func(depth int) error {
		if depth > 32 {
			return errors.New("too deep")
		}
		t, e := d.Token()
		if e != nil {
			return e
		}
		if t != json.Delim('{') && t != json.Delim('[') {
			return nil
		}
		seen := map[string]bool{}
		for d.More() {
			if t == json.Delim('{') {
				k, e := d.Token()
				if e != nil {
					return e
				}
				s := strings.ToLower(k.(string))
				if seen[s] {
					return errors.New("duplicate key")
				}
				seen[s] = true
			}
			if e := walk(depth + 1); e != nil {
				return e
			}
		}
		_, e = d.Token()
		return e
	}
	if e := walk(0); e != nil {
		return e
	}
	if _, e := d.Token(); e != io.EOF {
		return errors.New("extra value")
	}
	d = json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode(v)
}

// FixedMessage 只覆盖本线路、本次绑定、该版快照里的精确监听。不能移植到其他快照或签名用途。
func FixedMessage(line, binding, hash string) []byte {
	return []byte("astral-fixed-listeners-v1\n" + line + "\n" + binding + "\n" + hash)
}
