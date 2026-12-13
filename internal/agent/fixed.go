package agent

import (
	"astral/internal/protocol"
	"crypto/ed25519"
	"encoding/base64"
	"net/url"
	"strconv"
)

func (a *Agent) staticPort(port int) bool {
	for _, p := range a.Ports {
		if port >= p[0] && port <= p[1] {
			return true
		}
	}
	return false
}

// 同一安装的高端口变更不必重装。非标准配置默认沿用本机静态范围；低端口不接受远程扩展。
func (a *Agent) acceptsFixed(v *protocol.Version, proof string) bool {
	managed := a.TokenFile == "/etc/astelo-agent/agent.token" && a.StateDir == "/var/lib/astelo-agent"
	if a.ManagedMappings != nil {
		managed = *a.ManagedMappings
	}
	if !managed || proof == "" || len(a.key) != ed25519.PublicKeySize {
		return false
	}
	signature, err := base64.RawStdEncoding.DecodeString(proof)
	return err == nil && ed25519.Verify(a.key, protocol.FixedMessage(a.Line, a.Binding, v.Hash), signature)
}

func (a *Agent) extensiblePort(port int) bool {
	if port < 1024 || port > 65535 || port == 8080 {
		return false
	}
	origin, err := url.Parse(a.ServerURL)
	if err != nil {
		return false
	}
	control, _ := strconv.Atoi(origin.Port())
	if control == port {
		return false
	}
	for _, svc := range a.LocalServices {
		if svc.Port == port {
			return false
		}
	}
	return true
}
