package cloudflare

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ocelhq/ocel/pkg/dns"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/resource"
	"github.com/ocelhq/ocel/pkg/tracing"
)

const (
	TokenVariable = "CLOUDFLARE_API_TOKEN"
	api           = "https://api.cloudflare.com/client/v4"
	recordType    = "cloudflare:dns:Record"
	automaticTTL  = 1
	callTimeout   = 30 * time.Second
)

type DNS struct {
	Token   string
	Zone    string
	API     string
	Timeout time.Duration

	zoneID string
}

type record struct {
	ID      string `json:"id,omitempty"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Comment string `json:"comment"`
	Proxied *bool  `json:"proxied,omitempty"`
	TTL     int    `json:"ttl,omitempty"`
}

var _ dns.Host = (*DNS)(nil)

func (c *DNS) Name() string { return "Cloudflare" }

func (c *DNS) Set(ctx context.Context, owner string, records []dns.Record) error {
	for _, wanted := range records {
		existing, err := c.recordsAt(ctx, wanted.Name)
		if err != nil {
			return err
		}
		ours, err := claim(wanted, owner, existing)
		switch {
		case err != nil:
			return err
		case ours != nil && ours.Comment != comment(owner, ours.Content):
			return &dns.TakenError{Name: wanted.Name, Holder: article(ours.Type) + " " + ours.Type + " record for " + ours.Content}
		case ours != nil && ours.Content == wanted.Value:
			continue
		case ours != nil:
			if err := c.call(ctx, "PATCH", "/zones/"+c.zoneID+"/dns_records/"+ours.ID, record{Type: wanted.Type, Name: wanted.Name, Content: wanted.Value, Comment: comment(owner, wanted.Value)}, nil); err != nil {
				return err
			}
			continue
		case alreadyThere(wanted, existing):
			continue
		}
		off := false
		err = c.call(ctx, "POST", "/zones/"+c.zoneID+"/dns_records", record{Type: wanted.Type, Name: wanted.Name, Content: wanted.Value, Comment: comment(owner, wanted.Value), Proxied: &off, TTL: automaticTTL}, nil)
		if err != nil {
			return err
		}
		progress.ReportCreated(ctx, recordType, wanted.Name)
	}
	return nil
}

func claim(wanted dns.Record, owner string, existing []record) (*record, error) {
	for i, found := range existing {
		if ownedBy(found.Comment, owner) && found.Type == wanted.Type {
			return &existing[i], nil
		}
	}
	for _, found := range existing {
		holds := found.Type == "A" || found.Type == "AAAA" || found.Type == "CNAME"
		if holds && (found.Type != wanted.Type || found.Content != wanted.Value) {
			return nil, &dns.TakenError{Name: wanted.Name, Holder: article(found.Type) + " " + found.Type + " record for " + found.Content}
		}
	}
	return nil, nil
}

func alreadyThere(wanted dns.Record, existing []record) bool {
	for _, found := range existing {
		if found.Type == wanted.Type && found.Content == wanted.Value {
			return true
		}
	}
	return false
}

func (c *DNS) Delete(ctx context.Context, owner string, records []dns.Record) error {
	for _, unwanted := range records {
		existing, err := c.recordsAt(ctx, unwanted.Name)
		if err != nil {
			return err
		}
		for _, found := range existing {
			if !ownedBy(found.Comment, owner) || found.Type != unwanted.Type {
				continue
			}
			if found.Comment != comment(owner, found.Content) {
				progress.Warn(ctx, "left the %s record for %s at %s, since it changed after Ocel added it", found.Type, found.Content, found.Name)
				continue
			}
			if err := c.call(ctx, "DELETE", "/zones/"+c.zoneID+"/dns_records/"+found.ID, nil, nil); err != nil {
				return err
			}
			progress.ReportDeleted(ctx, recordType, found.Name)
		}
	}
	return nil
}

func (c *DNS) Check(ctx context.Context) error {
	if err := c.findZone(ctx); err != nil {
		return err
	}
	return c.call(ctx, "GET", "/zones/"+c.zoneID+"/dns_records?per_page=1", nil, &[]record{})
}

func (c *DNS) ListResources(ctx context.Context, owner string, records []dns.Record) ([]resource.Resource, error) {
	var resources []resource.Resource
	for _, wanted := range records {
		existing, err := c.recordsAt(ctx, wanted.Name)
		if err != nil {
			return nil, err
		}
		for _, found := range existing {
			if found.Type == wanted.Type && found.Comment == comment(owner, found.Content) {
				resources = append(resources, resource.New(recordType, found.Name))
			}
		}
	}
	return resources, nil
}

func (c *DNS) recordsAt(ctx context.Context, name string) ([]record, error) {
	if err := c.findZone(ctx); err != nil {
		return nil, err
	}
	var found []record
	err := c.call(ctx, "GET", "/zones/"+c.zoneID+"/dns_records?"+url.Values{"name.exact": {name}, "per_page": {"100"}}.Encode(), nil, &found)
	return found, err
}

func (c *DNS) findZone(ctx context.Context) error {
	if c.zoneID != "" {
		return nil
	}
	var zones []struct {
		ID string `json:"id"`
	}
	if err := c.call(ctx, "GET", "/zones?"+url.Values{"name": {c.Zone}}.Encode(), nil, &zones); err != nil {
		return err
	}
	if len(zones) == 0 {
		return failure.New(failure.PermissionMissing, "the Cloudflare token can't see the zone %s", c.Zone).
			WithHint("make %s a token from the Edit zone DNS template that includes %s", TokenVariable, c.Zone)
	}
	c.zoneID = zones[0].ID
	return nil
}

func (c *DNS) call(ctx context.Context, method, path string, body, result any) error {
	var sent io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		sent = bytes.NewReader(raw)
	}
	base := c.API
	if base == "" {
		base = api
	}
	timeout := c.Timeout
	if timeout == 0 {
		timeout = callTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, base+path, sent)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+c.Token)
	request.Header.Set("Content-Type", "application/json")
	response, err := tracing.RoundTrip(request)
	if err != nil {
		return fmt.Errorf("reach Cloudflare: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return failure.New(failure.PermissionMissing, "Cloudflare refused %s for the zone %s", TokenVariable, c.Zone).
			WithHint("make it a token from the Edit zone DNS template that includes %s", c.Zone)
	}
	var answer struct {
		Success bool            `json:"success"`
		Result  json.RawMessage `json:"result"`
		Errors  []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(response.Body).Decode(&answer); err != nil {
		return fmt.Errorf("read Cloudflare's %s answer to %s %s: %w", response.Status, method, path, err)
	}
	if !answer.Success || response.StatusCode >= 300 {
		var messages []string
		for _, e := range answer.Errors {
			messages = append(messages, e.Message)
		}
		return fmt.Errorf("the Cloudflare API refused %s %s: %s", method, path, strings.Join(messages, "; "))
	}
	if result == nil {
		return nil
	}
	return json.Unmarshal(answer.Result, result)
}

func comment(owner, value string) string {
	sum := sha256.Sum256([]byte(value))
	return owner + " #" + hex.EncodeToString(sum[:4])
}

func ownedBy(comment, owner string) bool { return strings.HasPrefix(comment, owner+" #") }

func article(word string) string {
	if strings.ContainsAny(word[:1], "AEIOU") {
		return "an"
	}
	return "a"
}

func Serves(zone dns.Zone) bool {
	for _, nameserver := range zone.Nameservers {
		if strings.HasSuffix(nameserver, ".ns.cloudflare.com") {
			return true
		}
	}
	return false
}
