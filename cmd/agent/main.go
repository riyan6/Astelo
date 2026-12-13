package main

import (
	"astral/internal/agent"
	"astral/internal/protocol"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	config := flag.String("config", "/etc/astelo-agent/config.json", "config")
	version := flag.Bool("version", false, "version")
	flag.Parse()
	if *version {
		fmt.Println(protocol.BuildVersion)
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
