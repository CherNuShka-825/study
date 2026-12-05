package proxy

import "github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/socks5"

type command interface {
	Start(req socks5.Request, early []byte)
	Close()
}

func newCommand(c *session, code byte) command {
	switch code {
	case socks5.CmdConnect:
		return &connectCommand{tcpSetup: newTCPSetup(c)}

	case socks5.CmdBind:
		return &bindCommand{tcpSetup: newTCPSetup(c), listener: -1}

	case socks5.CmdUDPAssociate:
		return &udpCommand{session: c, relayFD: -1, remoteFD: -1}

	default:
		return nil
	}
}
