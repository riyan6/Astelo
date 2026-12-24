package main

import (
	"net"
	"strconv"
	"testing"
)

func TestInstallerUDPPreflight(t *testing.T) {
	const ip = "127.0.0.1"
	u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(ip)})
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(u.LocalAddr().(*net.UDPAddr).Port)
	defer u.Close()
	if err := checkUDPListen(ip, port); err == nil {
		t.Fatal("accepted busy UDP")
	}
	u.Close()
	if err := checkUDPListen(ip, port); err != nil {
		t.Fatal(err)
	}
	if checkUDPListen("0.0.0.0", port) == nil || checkUDPListen(ip, "0") == nil {
		t.Fatal("accepted unspecified bind address or port")
	}
}
