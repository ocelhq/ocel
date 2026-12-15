package dns

import (
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

type zone struct {
	apex        string
	nameservers []string
	cnames      map[string]string
	addresses   map[string]string
	truncated   bool
}

func serveZone(t *testing.T, z zone) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			var asked dnsmessage.Message
			if asked.Unpack(buf[:n]) != nil || len(asked.Questions) != 1 {
				continue
			}
			answer := z.answer(asked)
			if z.truncated {
				answer.Truncated, answer.Answers = true, nil
			}
			reply, _ := answer.Pack()
			conn.WriteTo(reply, from)
		}
	}()
	stream, err := net.Listen("tcp", conn.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stream.Close() })
	go func() {
		for {
			c, err := stream.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				var size [2]byte
				if _, err := io.ReadFull(c, size[:]); err != nil {
					return
				}
				buf := make([]byte, binary.BigEndian.Uint16(size[:]))
				if _, err := io.ReadFull(c, buf); err != nil {
					return
				}
				var asked dnsmessage.Message
				if asked.Unpack(buf) != nil || len(asked.Questions) != 1 {
					return
				}
				answer := z.answer(asked)
				reply, _ := answer.Pack()
				c.Write(binary.BigEndian.AppendUint16(nil, uint16(len(reply))))
				c.Write(reply)
			}()
		}
	}()
	return conn.LocalAddr().String()
}

func silentServer(t *testing.T) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			if _, _, err := conn.ReadFrom(buf); err != nil {
				return
			}
		}
	}()
	return conn.LocalAddr().String()
}

func (z zone) answer(asked dnsmessage.Message) dnsmessage.Message {
	question := asked.Questions[0]
	name := strings.TrimSuffix(question.Name.String(), ".")
	reply := dnsmessage.Message{Header: dnsmessage.Header{ID: asked.ID, Response: true, Authoritative: true}, Questions: asked.Questions}
	header := func(typ dnsmessage.Type, owner string) dnsmessage.ResourceHeader {
		return dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(owner + "."), Type: typ, Class: dnsmessage.ClassINET, TTL: 60}
	}
	soa := dnsmessage.Resource{Header: header(dnsmessage.TypeSOA, z.apex), Body: &dnsmessage.SOAResource{
		NS: dnsmessage.MustNewName(z.nameservers[0] + "."), MBox: dnsmessage.MustNewName("hostmaster." + z.apex + "."),
	}}
	switch {
	case name != z.apex && !strings.HasSuffix(name, "."+z.apex):
		reply.RCode = dnsmessage.RCodeNameError
	case question.Type == dnsmessage.TypeSOA && name == z.apex:
		reply.Answers = append(reply.Answers, soa)
	case question.Type == dnsmessage.TypeNS && name == z.apex:
		for _, ns := range z.nameservers {
			reply.Answers = append(reply.Answers, dnsmessage.Resource{Header: header(dnsmessage.TypeNS, name), Body: &dnsmessage.NSResource{NS: dnsmessage.MustNewName(ns + ".")}})
		}
	case question.Type == dnsmessage.TypeA && z.addresses[name] != "":
		reply.Answers = append(reply.Answers, dnsmessage.Resource{Header: header(dnsmessage.TypeA, name), Body: &dnsmessage.AResource{A: [4]byte(net.ParseIP(z.addresses[name]).To4())}})
	case z.cnames[name] != "":
		reply.Answers = append(reply.Answers, dnsmessage.Resource{Header: header(dnsmessage.TypeCNAME, name), Body: &dnsmessage.CNAMEResource{CNAME: dnsmessage.MustNewName(z.cnames[name] + ".")}})
	default:
		reply.Authorities = append(reply.Authorities, soa)
	}
	return reply
}

func TestADomainsZoneAndNameserversAreFound(t *testing.T) {
	address := serveZone(t, zone{apex: "example.com", nameservers: []string{"ns1.host.net", "ns2.host.net"}, cnames: map[string]string{"www.example.com": "d1.cloudfront.net"}})
	resolver := Resolver{Servers: []string{address}}
	for _, domain := range []string{"example.com", "www.example.com", "a.b.example.com"} {
		found, err := resolver.Zone(t.Context(), domain)
		if err != nil {
			t.Fatalf("%s: %v", domain, err)
		}
		if found.Apex != "example.com" || !slices.Equal(found.Nameservers, []string{"ns1.host.net", "ns2.host.net"}) {
			t.Errorf("%s: got %+v", domain, found)
		}
	}
}

func TestADomainNobodyAnswersForHasNoZone(t *testing.T) {
	address := serveZone(t, zone{apex: "example.com", nameservers: []string{"ns1.host.net"}})
	if found, err := (Resolver{Servers: []string{address}}).Zone(t.Context(), "example.org"); err == nil {
		t.Errorf("got %+v, want an error", found)
	}
}

func TestTheNextResolverAnswersWhenOneIsDown(t *testing.T) {
	down, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	downAddress := down.LocalAddr().String()
	down.Close()
	address := serveZone(t, zone{apex: "example.com", nameservers: []string{"ns1.host.net"}})
	found, err := (Resolver{Servers: []string{downAddress, address}}).Zone(t.Context(), "example.com")
	if err != nil || found.Apex != "example.com" {
		t.Errorf("got %+v, %v", found, err)
	}
}

func TestARecordIsFoundWhereItPoints(t *testing.T) {
	address := serveZone(t, zone{apex: "example.com", nameservers: []string{"ns1.host.net"}, cnames: map[string]string{"www.example.com": "D1.cloudfront.net"}})
	resolver := Resolver{Servers: []string{address}}
	if target, err := resolver.CNAME(t.Context(), "www.example.com"); err != nil || target != "d1.cloudfront.net" {
		t.Errorf("www: got %q, %v", target, err)
	}
	if target, err := resolver.CNAME(t.Context(), "shop.example.com"); err != nil || target != "" {
		t.Errorf("shop: got %q, %v", target, err)
	}
}

func TestTheClientFindsAServerThroughTheResolver(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Ocel-Release", r.Host)
	}))
	defer server.Close()
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	address := serveZone(t, zone{apex: "example.com", nameservers: []string{"ns1.host.net"}, addresses: map[string]string{"shop.example.com": "127.0.0.1"}})
	response, err := Resolver{Servers: []string{address}}.Client().Get("http://shop.example.com:" + port + "/")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if got := response.Header.Get("Ocel-Release"); got != "shop.example.com:"+port {
		t.Errorf("got %q", got)
	}
}

func TestAClientAtADomainAsksItsServerForAnotherName(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Ocel-Release", r.Host)
	}))
	defer server.Close()
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	address := serveZone(t, zone{apex: "example.com", nameservers: []string{"ns1.host.net"}, addresses: map[string]string{"example.com": "127.0.0.1"}})
	response, err := Resolver{Servers: []string{address}}.ClientAt("example.com").Get("http://d1.cloudfront.test:" + port + "/")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if got := response.Header.Get("Ocel-Release"); got != "d1.cloudfront.test:"+port {
		t.Errorf("got %q", got)
	}
}

func TestATruncatedAnswerIsAskedAgainOverTCP(t *testing.T) {
	address := serveZone(t, zone{apex: "example.com", nameservers: []string{"ns1.host.net", "ns2.host.net"}, truncated: true})
	found, err := (Resolver{Servers: []string{address}}).Zone(t.Context(), "example.com")
	if err != nil || !slices.Equal(found.Nameservers, []string{"ns1.host.net", "ns2.host.net"}) {
		t.Errorf("got %+v, %v", found, err)
	}
}

func TestTheClientAsksTheNextServerWhenOneDoesntAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	address := serveZone(t, zone{apex: "example.com", nameservers: []string{"ns1.host.net"}, addresses: map[string]string{"shop.example.com": "127.0.0.1"}})
	response, err := Resolver{Servers: []string{silentServer(t), address}}.Client().Get("http://shop.example.com:" + port + "/")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
}
