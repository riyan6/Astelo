package main

import (
	"astral/internal/agent"
	"astral/internal/protocol"
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	config := flag.String("config", "/etc/astelo-agent/config.json", "config")
	version := flag.Bool("version", false, "version")
	flag.Parse()
	if *version {
		fmt.Println(protocol.BuildVersion)
		return
	}
	// Alpine 的 getent 不支持 ahosts；解析安装计划中的完整 A、AAAA 地址供本机保护策略使用。
	if flag.Arg(0) == "resolve-host" {
		host := flag.Arg(1)
		if flag.NArg() != 2 || host == "" || protocol.Host(host) != host {
			log.Fatal("invalid host")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		ips, err := (&net.Resolver{PreferGo: true, StrictErrors: true}).LookupNetIP(ctx, "ip", host)
		if err != nil || len(ips) == 0 {
			log.Fatal("could not resolve host")
		}
		for _, ip := range ips {
			fmt.Println(ip.Unmap())
		}
		return
	}
	b, e := os.ReadFile(*config)
	if e != nil {
		log.Fatal(e)
	}
	var c agent.Config
	if e = protocol.Strict(b, &c); e != nil {
		log.Fatal(e)
	}
	a, e := agent.New(c)
	if e != nil {
		log.Fatal(e)
	}
	if flag.Arg(0) == "check-config" {
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if e = a.Run(ctx); e != nil {
		log.Fatal(e)
	}
}
