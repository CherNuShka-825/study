// Package socks5: greeting and connect-request parseres
package socks5

import (
	"errors"
	"slices"
)

var ErrUnsupportedAddressType = errors.New("unsupported address type")

type Request struct {
	Command     byte
	AddressType byte
	IP          [4]byte
	Domain      string
	Port        uint16
}

func ParseGreeting(data []byte) (int, bool, error) {
	if len(data) < 2 { //ver+nmethods
		return 0, false, nil
	}

	if data[0] != Version {
		return 0, false, errors.New("invalid SOCKS version")
	}

	count := int(data[1])

	if len(data) < 2+count { // ver+nmethods+(nmethods*byte)
		return 0, false, nil
	}

	if slices.Contains(data[2:2+count], MethodNoAuth) {
		return 2 + count, true, nil
	}

	return 2 + count, false, nil
}

func ParseRequest(data []byte) (Request, int, error) {
	var req Request

	if len(data) < 4 { // ver+com+res+typ
		return req, 0, nil
	}

	if data[0] != Version {
		return req, 0, errors.New("invalid SOCKS version")
	}

	if data[2] != 0 {
		return req, 0, errors.New("invalid reserved byte")
	}

	req.Command = data[1]
	req.AddressType = data[3]

	switch req.AddressType {
	case AtypIPv4:
		if len(data) < 10 { // ver+com+res+typ+ipv4+port
			return req, 0, nil
		}

		copy(req.IP[:], data[4:8])
		req.Port = uint16(data[8])<<8 | uint16(data[9])

		return req, 10, nil

	case AtypDomain:
		if len(data) < 5 { // ver+com+res+typ+lndomen
			return req, 0, nil
		}

		length := int(data[4])

		if length == 0 {
			return req, 0, errors.New("empty domain")
		}

		if len(data) < 7+length { // ver+com+res+typ+lndomen+(lndomen*byte)+port
			return req, 0, nil
		}

		req.Domain = string(data[5 : 5+length])
		req.Port = uint16(data[5+length])<<8 | uint16(data[6+length])

		return req, 7 + length, nil

	default:
		return req, 0, ErrUnsupportedAddressType
	}
}
