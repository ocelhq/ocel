package dns

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

var Public = Resolver{Servers: []string{"1.1.1.1:53", "8.8.8.8:53"}}

const queryTimeout = 3 * time.Second

type Resolver struct {
	Servers []string
}

type Zone struct {
	Apex        string
	Nameservers []string
}

func (r Resolver) Zone(ctx context.Context, domain string) (Zone, error) {
	answer, err := r.query(ctx, domain, dnsmessage.TypeSOA)
	if err != nil {
		return Zone{}, err
	}
	for _, found := range answer.Answers {
		if _, ok := found.Body.(*dnsmessage.CNAMEResource); ok && nameOf(found.Header.Name) == domain {
			if _, parent, ok := strings.Cut(domain, "."); ok && strings.Contains(parent, ".") {
				return r.Zone(ctx, parent)
			}
		}
	}
	apex := ""
	for _, found := range append(answer.Answers, answer.Authorities...) {
		if found.Header.Type == dnsmessage.TypeSOA {
			apex = nameOf(found.Header.Name)
			break
		}
	}
	if apex == "" || apex != domain && !strings.HasSuffix(domain, "."+apex) {
		return Zone{}, fmt.Errorf("no DNS zone answers for %s", domain)
	}

	listed, err := r.query(ctx, apex, dnsmessage.TypeNS)
	if err != nil {
		return Zone{}, err
	}
	zone := Zone{Apex: apex}
	for _, found := range listed.Answers {
		if ns, ok := found.Body.(*dnsmessage.NSResource); ok {
			zone.Nameservers = append(zone.Nameservers, nameOf(ns.NS))
		}
	}
	if len(zone.Nameservers) == 0 {
		return Zone{}, fmt.Errorf("the DNS zone %s lists no nameservers", apex)
	}
	return zone, nil
}

func (r Resolver) CNAME(ctx context.Context, name string) (string, error) {
	answer, err := r.query(ctx, name, dnsmessage.TypeCNAME)
	if err != nil {
		return "", err
	}
	for _, found := range answer.Answers {
		if cname, ok := found.Body.(*dnsmessage.CNAMEResource); ok && nameOf(found.Header.Name) == name {
			return nameOf(cname.CNAME), nil
		}
	}
	return "", nil
}

func (r Resolver) query(ctx context.Context, name string, typ dnsmessage.Type) (dnsmessage.Message, error) {
	question, err := dnsmessage.NewName(name + ".")
	if err != nil {
		return dnsmessage.Message{}, fmt.Errorf("%q isn't a name DNS can look up: %w", name, err)
	}
	asked := dnsmessage.Message{
		Header:    dnsmessage.Header{ID: uint16(rand.Uint32()), RecursionDesired: true},
		Questions: []dnsmessage.Question{{Name: question, Type: typ, Class: dnsmessage.ClassINET}},
	}
	packed, err := asked.Pack()
	if err != nil {
		return dnsmessage.Message{}, err
	}
	answer, _, err := r.exchange(ctx, packed)
	if err != nil {
		return dnsmessage.Message{}, fmt.Errorf("look up %s: %w", name, err)
	}
	return answer, nil
}

func (r Resolver) exchange(ctx context.Context, packed []byte) (dnsmessage.Message, []byte, error) {
	var errs []error
	for _, server := range r.Servers {
		answer, raw, err := ask(ctx, "udp", server, packed)
		if err == nil && answer.Truncated {
			answer, raw, err = ask(ctx, "tcp", server, packed)
		}
		if err == nil && answer.RCode != dnsmessage.RCodeServerFailure && answer.RCode != dnsmessage.RCodeRefused {
			return answer, raw, nil
		}
		if err == nil {
			err = fmt.Errorf("%s answered %s", server, answer.RCode)
		}
		errs = append(errs, err)
	}
	return dnsmessage.Message{}, nil, errors.Join(errs...)
}

func ask(ctx context.Context, network, server string, packed []byte) (dnsmessage.Message, []byte, error) {
	if len(packed) < 2 {
		return dnsmessage.Message{}, nil, errors.New("a DNS query needs an ID")
	}
	id := binary.BigEndian.Uint16(packed)
	conn, err := (&net.Dialer{}).DialContext(ctx, network, server)
	if err != nil {
		return dnsmessage.Message{}, nil, err
	}
	defer conn.Close()
	deadline := time.Now().Add(queryTimeout)
	if until, ok := ctx.Deadline(); ok && until.Before(deadline) {
		deadline = until
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return dnsmessage.Message{}, nil, err
	}
	if network == "tcp" {
		return askStream(conn, packed, id)
	}
	if _, err := conn.Write(packed); err != nil {
		return dnsmessage.Message{}, nil, err
	}
	buf := make([]byte, 4096)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			return dnsmessage.Message{}, nil, err
		}
		var answer dnsmessage.Message
		if err := answer.Unpack(buf[:n]); err == nil && answer.ID == id {
			return answer, buf[:n], nil
		}
	}
}

func askStream(conn net.Conn, packed []byte, id uint16) (dnsmessage.Message, []byte, error) {
	if _, err := conn.Write(binary.BigEndian.AppendUint16(nil, uint16(len(packed)))); err != nil {
		return dnsmessage.Message{}, nil, err
	}
	if _, err := conn.Write(packed); err != nil {
		return dnsmessage.Message{}, nil, err
	}
	var size [2]byte
	if _, err := io.ReadFull(conn, size[:]); err != nil {
		return dnsmessage.Message{}, nil, err
	}
	raw := make([]byte, binary.BigEndian.Uint16(size[:]))
	if _, err := io.ReadFull(conn, raw); err != nil {
		return dnsmessage.Message{}, nil, err
	}
	var answer dnsmessage.Message
	if err := answer.Unpack(raw); err != nil {
		return dnsmessage.Message{}, nil, err
	}
	if answer.ID != id {
		return dnsmessage.Message{}, nil, errors.New("the DNS answer is to another query")
	}
	return answer, raw, nil
}

func nameOf(name dnsmessage.Name) string {
	return strings.ToLower(strings.TrimSuffix(name.String(), "."))
}

func (r Resolver) Client() *http.Client {
	return r.ClientAt("")
}

func (r Resolver) ClientAt(host string) *http.Client {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return &exchanged{ctx: ctx, resolver: r}, nil
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, Resolver: &net.Resolver{PreferGo: true, Dial: dial}}
	connect := func(ctx context.Context, network, address string) (net.Conn, error) {
		if host != "" {
			_, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			address = net.JoinHostPort(host, port)
		}
		return dialer.DialContext(ctx, network, address)
	}
	return &http.Client{
		Timeout:   30 * time.Second,
		Transport: &http.Transport{DialContext: connect, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
