package cloudflare

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ocelhq/ocel/pkg/dns"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/resource"
)

type fakeRecord struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Comment string `json:"comment"`
	Proxied bool   `json:"proxied"`
}

type fakeCloudflare struct {
	mu      sync.Mutex
	token   string
	zones   map[string]string
	records []fakeRecord
	nextID  int
	bare    bool
	stall   bool
}

func newFakeCloudflare(t *testing.T, records ...fakeRecord) (*fakeCloudflare, *DNS) {
	t.Helper()
	fake := &fakeCloudflare{token: "secret", zones: map[string]string{"example.com": "zone1"}, records: records}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return fake, &DNS{Token: "secret", Zone: "example.com", API: server.URL}
}

func (f *fakeCloudflare) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f.stall {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"success": true, "result": [`)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(status int, result any) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"success": status < 300, "result": result, "errors": []map[string]any{}})
	}
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		w.WriteHeader(http.StatusForbidden)
		if f.bare {
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"code": 9109, "message": "Invalid access token"}}})
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.Method == "GET" && len(parts) == 1 && parts[0] == "zones":
		var found []map[string]string
		if id, ok := f.zones[r.URL.Query().Get("name")]; ok {
			found = append(found, map[string]string{"id": id})
		}
		reply(200, found)
	case r.Method == "GET" && len(parts) == 3 && parts[2] == "dns_records":
		found := []fakeRecord{}
		for _, record := range f.records {
			if record.Name == r.URL.Query().Get("name.exact") {
				found = append(found, record)
			}
		}
		reply(200, found)
	case r.Method == "POST" && len(parts) == 3:
		var record fakeRecord
		json.NewDecoder(r.Body).Decode(&record)
		f.nextID++
		record.ID = fmt.Sprint("new", f.nextID)
		f.records = append(f.records, record)
		reply(200, record)
	case r.Method == "PATCH" && len(parts) == 4:
		var change fakeRecord
		json.NewDecoder(r.Body).Decode(&change)
		for i := range f.records {
			if f.records[i].ID == parts[3] {
				f.records[i].Content, f.records[i].Comment = change.Content, change.Comment
				reply(200, f.records[i])
				return
			}
		}
		reply(404, nil)
	case r.Method == "DELETE" && len(parts) == 4:
		f.records = slices.DeleteFunc(f.records, func(record fakeRecord) bool { return record.ID == parts[3] })
		reply(200, map[string]string{"id": parts[3]})
	default:
		reply(404, nil)
	}
}

func (f *fakeCloudflare) at(name string) []fakeRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	var found []fakeRecord
	for _, record := range f.records {
		if record.Name == name {
			found = append(found, record)
		}
	}
	return found
}

const owner = "ocel-shop-production-shop in 123456789012"

var www = dns.Record{Name: "www.example.com", Type: "CNAME", Value: "d1.cloudfront.net"}

func TestDNS(t *testing.T) {
	t.Run("sets the records with the proxy off", func(t *testing.T) {
		fake, host := newFakeCloudflare(t)
		if err := host.Set(t.Context(), owner, []dns.Record{www}); err != nil {
			t.Fatal(err)
		}
		got := fake.at("www.example.com")
		if len(got) != 1 || got[0].Type != "CNAME" || got[0].Content != "d1.cloudfront.net" || got[0].Proxied || got[0].Comment != comment(owner, "d1.cloudfront.net") {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("records Ocel added are changed and deleted", func(t *testing.T) {
		fake, host := newFakeCloudflare(t, fakeRecord{ID: "r1", Type: "CNAME", Name: "www.example.com", Content: "d0.cloudfront.net", Comment: comment(owner, "d0.cloudfront.net"), Proxied: true})
		if err := host.Set(t.Context(), owner, []dns.Record{www}); err != nil {
			t.Fatal(err)
		}
		if got := fake.at("www.example.com"); len(got) != 1 || got[0].Content != "d1.cloudfront.net" || !got[0].Proxied {
			t.Errorf("after setting: got %+v", got)
		}
		if err := host.Delete(t.Context(), owner, []dns.Record{www}); err != nil {
			t.Fatal(err)
		}
		if got := fake.at("www.example.com"); len(got) != 0 {
			t.Errorf("after deleting: got %+v", got)
		}
	})
	t.Run("records someone else added are left alone", func(t *testing.T) {
		theirs := fakeRecord{ID: "r1", Type: "A", Name: "www.example.com", Content: "192.0.2.1"}
		fake, host := newFakeCloudflare(t, theirs)
		err := host.Set(t.Context(), owner, []dns.Record{www})
		var taken *dns.TakenError
		if !errors.As(err, &taken) || taken.Name != "www.example.com" || taken.Holder != "an A record for 192.0.2.1" {
			t.Errorf("got %v", err)
		}
		if err := host.Delete(t.Context(), owner, []dns.Record{www}); err != nil {
			t.Fatal(err)
		}
		if got := fake.at("www.example.com"); len(got) != 1 || got[0] != theirs {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("keeps a validation record that is already there", func(t *testing.T) {
		validation := dns.Record{Name: "_a1.example.com", Type: "CNAME", Value: "_b2.acm-validations.aws"}
		theirs := fakeRecord{ID: "r1", Type: "CNAME", Name: validation.Name, Content: validation.Value}
		fake, host := newFakeCloudflare(t, theirs)
		if err := host.Set(t.Context(), owner, []dns.Record{validation, www}); err != nil {
			t.Fatal(err)
		}
		if got := fake.at(www.Name); len(got) != 1 {
			t.Errorf("the record after it: got %+v", got)
		}
		if err := host.Delete(t.Context(), owner, []dns.Record{validation}); err != nil {
			t.Fatal(err)
		}
		if got := fake.at(validation.Name); len(got) != 1 || got[0] != theirs {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("a refused token says what the token needs", func(t *testing.T) {
		_, host := newFakeCloudflare(t)
		host.Token = "wrong"
		err := host.Set(t.Context(), owner, []dns.Record{www})
		var refused *failure.Error
		if !errors.As(err, &refused) || refused.Code != failure.PermissionMissing || !strings.Contains(refused.Hint, "Edit zone DNS") {
			t.Errorf("got %v", err)
		}
	})
	t.Run("says when the token can't see the zone", func(t *testing.T) {
		_, host := newFakeCloudflare(t)
		host.Zone = "example.org"
		err := host.Set(t.Context(), owner, []dns.Record{{Name: "www.example.org", Type: "CNAME", Value: "d1.cloudfront.net"}})
		var refused *failure.Error
		if !errors.As(err, &refused) || refused.Code != failure.PermissionMissing || refused.Message != "the Cloudflare token can't see the zone example.org" {
			t.Errorf("got %v", err)
		}
	})
	t.Run("a refused token without a body says what the token needs", func(t *testing.T) {
		fake, host := newFakeCloudflare(t)
		fake.bare, host.Token = true, "wrong"
		err := host.Set(t.Context(), owner, []dns.Record{www})
		var refused *failure.Error
		if !errors.As(err, &refused) || refused.Code != failure.PermissionMissing {
			t.Errorf("got %v", err)
		}
	})
	t.Run("stops waiting for an answer that never ends", func(t *testing.T) {
		fake, host := newFakeCloudflare(t)
		fake.stall, host.Timeout = true, 100*time.Millisecond
		done := make(chan error, 1)
		go func() { done <- host.Set(t.Context(), owner, []dns.Record{www}) }()
		select {
		case err := <-done:
			if err == nil {
				t.Error("got nil, want an error")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("still waiting after 5s")
		}
	})
	t.Run("leaves a record changed since Ocel added it", func(t *testing.T) {
		fake, host := newFakeCloudflare(t)
		if err := host.Set(t.Context(), owner, []dns.Record{www}); err != nil {
			t.Fatal(err)
		}
		fake.records[0].Type, fake.records[0].Content = "A", "192.0.2.1"
		moved := www
		moved.Value = "d2.cloudfront.net"
		var taken *dns.TakenError
		if err := host.Set(t.Context(), owner, []dns.Record{moved}); !errors.As(err, &taken) {
			t.Errorf("setting it again: got %v, want the name taken", err)
		}
		fake.records[0].Type = "CNAME"
		if err := host.Delete(t.Context(), owner, []dns.Record{{Name: www.Name, Type: "CNAME"}}); err != nil {
			t.Fatal(err)
		}
		if len(fake.records) != 1 {
			t.Errorf("the record someone changed: got %v", fake.records)
		}
	})
	t.Run("lists only the records Ocel holds", func(t *testing.T) {
		theirs := fakeRecord{ID: "r1", Type: "CNAME", Name: "shop.example.com", Content: "elsewhere.example.net"}
		_, host := newFakeCloudflare(t, theirs)
		if err := host.Set(t.Context(), owner, []dns.Record{www}); err != nil {
			t.Fatal(err)
		}
		got, err := host.ListResources(t.Context(), owner, []dns.Record{www, {Name: "shop.example.com", Type: "CNAME"}})
		if err != nil || !slices.Equal(got, []resource.Resource{resource.New(recordType, www.Name)}) {
			t.Errorf("got %v, %v", got, err)
		}
	})
	t.Run("check says when the token can't see the zone", func(t *testing.T) {
		fake, host := newFakeCloudflare(t)
		if err := host.Check(t.Context()); err != nil {
			t.Errorf("a zone the token sees: got %v", err)
		}
		host = &DNS{Token: "secret", Zone: "example.org", API: host.API}
		var refused *failure.Error
		if err := host.Check(t.Context()); !errors.As(err, &refused) || refused.Code != failure.PermissionMissing {
			t.Errorf("a zone it can't see: got %v", err)
		}
		if len(fake.records) != 0 {
			t.Errorf("checking changed records: %v", fake.records)
		}
	})
}
