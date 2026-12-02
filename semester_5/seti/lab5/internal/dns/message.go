// Package dns: buld query and parse response
package dns

import (
	"errors"
	"strings"

	"golang.org/x/net/dns/dnsmessage"
)

var ErrUnmatchedResponse = errors.New("unmatched DNS response")

func canonicalName(domain string) string {
	return strings.ToLower(strings.TrimSuffix(domain, ".")) + "."
}

func BuildQuery(id uint16, domain string) ([]byte, error) {
	domain = canonicalName(domain)

	if len(domain) < 2 || len(domain) > 254 {
		return nil, errors.New("invalid domain length")
	}

	for label := range strings.SplitSeq(strings.TrimSuffix(domain, "."), ".") {
		if len(label) == 0 || len(label) > 63 {
			return nil, errors.New("invalid DNS label length")
		}
	}

	name, err := dnsmessage.NewName(domain)
	if err != nil {
		return nil, err
	}

	message := dnsmessage.Message{
		ID:               id,
		RecursionDesired: true,
		Questions: []dnsmessage.Question{
			{
				Name:  name,
				Type:  dnsmessage.TypeA,
				Class: dnsmessage.ClassINET,
			},
		},
	}

	return message.Pack()
}

func ParseResponse(data []byte, id uint16, domain string) ([4]byte, error) {
	var ip [4]byte
	var parser dnsmessage.Parser

	header, err := parser.Start(data)

	if err != nil || header.ID != id || !header.Response || header.OpCode != 0 {
		return ip, ErrUnmatchedResponse
	}

	question, err := parser.Question()

	if err != nil ||
		question.Type != dnsmessage.TypeA ||
		question.Class != dnsmessage.ClassINET ||
		canonicalName(question.Name.String()) != canonicalName(domain) {
		return ip, ErrUnmatchedResponse
	}

	if _, err := parser.Question(); err != dnsmessage.ErrSectionDone {
		return ip, ErrUnmatchedResponse
	}

	if header.RCode != dnsmessage.RCodeSuccess {
		return ip, errors.New("DNS server returned an error")
	}

	addresses := make(map[string][4]byte)
	aliases := make(map[string]string)

	for {
		answer, err := parser.AnswerHeader()

		if err == dnsmessage.ErrSectionDone {
			break
		}

		if err != nil {
			if header.Truncated {
				break
			}
			return ip, ErrUnmatchedResponse
		}

		owner := canonicalName(answer.Name.String())

		switch {
		case answer.Class == dnsmessage.ClassINET &&
			answer.Type == dnsmessage.TypeA:

			var record dnsmessage.AResource

			if answer.Length != 4 {
				err = errors.New("invalid A record length")
			} else {
				record, err = parser.AResource()
			}

			if err == nil {
				if _, exists := addresses[owner]; !exists {
					addresses[owner] = record.A
				}
			}

		case answer.Class == dnsmessage.ClassINET &&
			answer.Type == dnsmessage.TypeCNAME:

			var record dnsmessage.CNAMEResource

			record, err = parser.CNAMEResource()

			if err == nil {
				target := canonicalName(record.CNAME.String())

				if previous, exists := aliases[owner]; exists && previous != target {
					return ip, errors.New("conflicting CNAME records")
				}

				aliases[owner] = target
			}

		default:
			err = parser.SkipAnswer()
		}

		if err != nil {
			if header.Truncated {
				break
			}
			return ip, ErrUnmatchedResponse
		}
	}

	for owner := range aliases { // 8 правка
		if _, exists := addresses[owner]; exists {
			return ip, errors.New("conflicting CNAME and A records")
		}
	}

	name := canonicalName(domain)

	for range len(aliases) + 1 {
		if target, exists := aliases[name]; exists {
			name = target
			continue
		}

		if address, exists := addresses[name]; exists {
			return address, nil
		}

		return ip, errors.New("no IPv4 address for requested name")
	}

	return ip, errors.New("CNAME loop")
}
