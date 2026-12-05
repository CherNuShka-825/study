package socks5

import (
	"encoding/binary"
	"errors"
)

const (
	MaxUDPPayload     = 65507
	UDPIPv4HeaderSize = 10
)

type UDPDatagram struct {
	IP     [4]byte
	Domain string
	Port   uint16
	Data   []byte
}

func ParseUDPDatagram(data []byte) (UDPDatagram, error) {
	var d UDPDatagram

	if len(data) < 4 || data[0] != 0 || data[1] != 0 || data[2] != 0 {
		return d, errors.New("invalid or fragmented SOCKS5 UDP datagram")
	}

	offset := 4

	switch data[3] {
	case AtypIPv4:
		if len(data) < offset+4+2 {
			return d, errors.New("incomplete IPv4 address")
		}

		copy(d.IP[:], data[offset:offset+4])
		offset += 4

	case AtypDomain:
		if len(data) < offset+1 {
			return d, errors.New("missing domain length")
		}

		size := int(data[offset])
		offset++

		if size == 0 || len(data) < offset+size+2 {
			return d, errors.New("invalid domain")
		}

		d.Domain = string(data[offset : offset+size])
		offset += size

	default:
		return d, ErrUnsupportedAddressType
	}

	d.Port = binary.BigEndian.Uint16(data[offset : offset+2])

	if d.Port == 0 {
		return d, errors.New("invalid UDP destination port")
	}

	d.Data = data[offset+2:]

	return d, nil
}

func MakeUDPDatagram(ip [4]byte, port uint16, data []byte) []byte {
	if len(data) > MaxUDPPayload-UDPIPv4HeaderSize {
		return nil
	}

	packet := make([]byte, UDPIPv4HeaderSize+len(data))

	packet[3] = AtypIPv4

	copy(packet[4:8], ip[:])
	binary.BigEndian.PutUint16(packet[8:10], port)
	copy(packet[10:], data)

	return packet
}
