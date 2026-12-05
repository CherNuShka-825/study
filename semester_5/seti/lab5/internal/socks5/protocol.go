// Package socks5: const and replys for client
package socks5

const (
	Version = 0x05

	MethodNoAuth      = 0x00
	MethodUnsupported = 0xFF

	CmdConnect      = 0x01
	CmdBind         = 0x02
	CmdUDPAssociate = 0x03

	AtypIPv4   = 0x01
	AtypDomain = 0x03
	AtypIPv6   = 0x04

	ReplySuccess            = 0x00
	ReplyFailure            = 0x01
	ReplyNetworkUnreachable = 0x03
	ReplyHostUnreachable    = 0x04
	ReplyConnectionRefused  = 0x05
	ReplyTTLExpired         = 0x06
	ReplyCmdUnsupported     = 0x07
	ReplyAtypUnsupported    = 0x08
)

func MakeMethodReply(method byte) []byte {
	return []byte{Version, method}
}

func MakeConnectReply(code byte, ip [4]byte, port uint16) []byte {
	return []byte{
		Version,
		code,
		0x00,
		AtypIPv4,
		ip[0],
		ip[1],
		ip[2],
		ip[3],
		byte(port >> 8),
		byte(port),
	}
}
