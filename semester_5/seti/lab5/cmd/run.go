package main

import (
	"fmt"
	"os"
	"runtime"

	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/proxy"
)

func run() error {
	if len(os.Args) < 2 || len(os.Args) > 3 {
		return fmt.Errorf("usage: %s <port> [dns-ip:port]", os.Args[0])
	}

	port, err := proxy.ParsePort(os.Args[1])
	if err != nil {
		return err
	}

	dnsAddress := ""

	if len(os.Args) == 3 {
		dnsAddress = os.Args[2]
	}

	runtime.GOMAXPROCS(1)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	return proxy.Run(port, dnsAddress)
}
