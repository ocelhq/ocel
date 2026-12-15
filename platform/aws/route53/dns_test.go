package route53

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"

	"github.com/ocelhq/ocel/pkg/dns"
	"github.com/ocelhq/ocel/pkg/resource"
)

type fakeZone struct {
	sets         []types.ResourceRecordSet
	beforeChange func(*fakeZone)
	changes      int
}

func (f *fakeZone) ListResourceRecordSets(_ context.Context, in *route53.ListResourceRecordSetsInput, _ ...func(*route53.Options)) (*route53.ListResourceRecordSetsOutput, error) {
	sorted := slices.Clone(f.sets)
	slices.SortFunc(sorted, func(a, b types.ResourceRecordSet) int {
		return strings.Compare(aws.ToString(a.Name)+string(a.Type), aws.ToString(b.Name)+string(b.Type))
	})
	var found []types.ResourceRecordSet
	for _, set := range sorted {
		if aws.ToString(set.Name) >= aws.ToString(in.StartRecordName) {
			found = append(found, set)
		}
	}
	return &route53.ListResourceRecordSetsOutput{ResourceRecordSets: found}, nil
}

func (f *fakeZone) ChangeResourceRecordSets(_ context.Context, in *route53.ChangeResourceRecordSetsInput, _ ...func(*route53.Options)) (*route53.ChangeResourceRecordSetsOutput, error) {
	f.changes++
	if f.beforeChange != nil {
		f.beforeChange(f)
	}
	before := slices.Clone(f.sets)
	for _, change := range in.ChangeBatch.Changes {
		set := *change.ResourceRecordSet
		same := func(other types.ResourceRecordSet) bool {
			return aws.ToString(other.Name) == aws.ToString(set.Name) && other.Type == set.Type && aws.ToString(other.SetIdentifier) == aws.ToString(set.SetIdentifier)
		}
		switch change.Action {
		case types.ChangeActionCreate:
			if slices.ContainsFunc(f.sets, same) {
				f.sets = before
				return nil, errors.New("the record set already exists")
			}
			f.sets = append(f.sets, set)
		case types.ChangeActionDelete:
			if !slices.ContainsFunc(f.sets, func(other types.ResourceRecordSet) bool { return reflect.DeepEqual(other, set) }) {
				f.sets = before
				return nil, errors.New("no such record set")
			}
			f.sets = slices.DeleteFunc(f.sets, same)
		case types.ChangeActionUpsert:
			f.sets = append(slices.DeleteFunc(f.sets, same), set)
		}
	}
	return &route53.ChangeResourceRecordSetsOutput{}, nil
}

func (f *fakeZone) at(name string) map[types.RRType]string {
	found := map[types.RRType]string{}
	for _, set := range f.sets {
		if aws.ToString(set.Name) != name+"." {
			continue
		}
		switch {
		case set.AliasTarget != nil:
			found[set.Type] = "alias " + strings.TrimSuffix(aws.ToString(set.AliasTarget.DNSName), ".")
		default:
			found[set.Type] = aws.ToString(set.ResourceRecords[0].Value)
		}
	}
	return found
}

func plain(name string, typ types.RRType, value string) types.ResourceRecordSet {
	return types.ResourceRecordSet{Name: aws.String(name + "."), Type: typ, TTL: aws.Int64(300), ResourceRecords: []types.ResourceRecord{{Value: aws.String(value)}}}
}

const owner = "ocel-shop-production-shop in 123456789012"

var (
	apex       = dns.Record{Name: "example.com", Type: "CNAME", Value: "d1.cloudfront.net"}
	www        = dns.Record{Name: "www.example.com", Type: "CNAME", Value: "d1.cloudfront.net"}
	validation = dns.Record{Name: "_a1.example.com", Type: "CNAME", Value: "_b2.acm-validations.aws"}
)

func newDNS(zone *fakeZone) *DNS { return &DNS{client: zone, zoneID: "Z1", Zone: "example.com"} }

func TestDNS(t *testing.T) {
	t.Run("points a domain at CloudFront with an alias", func(t *testing.T) {
		zone := &fakeZone{sets: []types.ResourceRecordSet{plain("example.com", types.RRTypeMx, "10 mail.example.com")}}
		if err := newDNS(zone).Set(t.Context(), owner, []dns.Record{apex, validation}); err != nil {
			t.Fatal(err)
		}
		got := zone.at("example.com")
		want := map[types.RRType]string{types.RRTypeA: "alias d1.cloudfront.net", types.RRTypeAaaa: "alias d1.cloudfront.net", types.RRTypeMx: "10 mail.example.com"}
		if !mapsEqual(got, want) {
			t.Errorf("example.com: got %v, want %v", got, want)
		}
		if got := zone.at("_ocel.example.com"); got[types.RRTypeTxt] != `"`+owner+`" "d1.cloudfront.net"` {
			t.Errorf("the mark: got %v", got)
		}
		if got := zone.at(validation.Name); got[types.RRTypeCname] != validation.Value {
			t.Errorf("the validation record: got %v", got)
		}
	})
	t.Run("records Ocel added are changed and deleted", func(t *testing.T) {
		zone := &fakeZone{}
		host := newDNS(zone)
		if err := host.Set(t.Context(), owner, []dns.Record{www}); err != nil {
			t.Fatal(err)
		}
		moved := www
		moved.Value = "d2.cloudfront.net"
		if err := host.Set(t.Context(), owner, []dns.Record{moved}); err != nil {
			t.Fatal(err)
		}
		if got := zone.at(www.Name); got[types.RRTypeA] != "alias d2.cloudfront.net" {
			t.Errorf("after moving: got %v", got)
		}
		if err := host.Delete(t.Context(), owner, []dns.Record{moved}); err != nil {
			t.Fatal(err)
		}
		if len(zone.sets) != 0 {
			t.Errorf("after deleting: got %v", zone.sets)
		}
	})
	t.Run("records someone else added are left alone", func(t *testing.T) {
		theirs := plain("www.example.com", types.RRTypeA, "192.0.2.1")
		zone := &fakeZone{sets: []types.ResourceRecordSet{theirs}}
		host := newDNS(zone)
		err := host.Set(t.Context(), owner, []dns.Record{www})
		var taken *dns.TakenError
		if !errors.As(err, &taken) || taken.Name != "www.example.com" || taken.Holder != "an A record for 192.0.2.1" {
			t.Errorf("got %v", err)
		}
		if err := host.Delete(t.Context(), owner, []dns.Record{www}); err != nil {
			t.Fatal(err)
		}
		if len(zone.sets) != 1 {
			t.Errorf("got %v", zone.sets)
		}
	})
	t.Run("keeps a validation record that is already there", func(t *testing.T) {
		zone := &fakeZone{sets: []types.ResourceRecordSet{plain(validation.Name, types.RRTypeCname, validation.Value)}}
		host := newDNS(zone)
		if err := host.Set(t.Context(), owner, []dns.Record{validation, www}); err != nil {
			t.Fatal(err)
		}
		if err := host.Delete(t.Context(), owner, []dns.Record{validation}); err != nil {
			t.Fatal(err)
		}
		if got := zone.at(validation.Name); got[types.RRTypeCname] != validation.Value {
			t.Errorf("got %v", got)
		}
		if got := zone.at(www.Name); got[types.RRTypeA] == "" {
			t.Errorf("the record after it: got %v", got)
		}
	})
	t.Run("cleanup goes on past a record it doesn't hold", func(t *testing.T) {
		zone := &fakeZone{sets: []types.ResourceRecordSet{plain(www.Name, types.RRTypeA, "192.0.2.1")}}
		host := newDNS(zone)
		if err := host.Set(t.Context(), owner, []dns.Record{validation}); err != nil {
			t.Fatal(err)
		}
		if err := host.Delete(t.Context(), owner, []dns.Record{www, validation}); err != nil {
			t.Fatal(err)
		}
		if got := zone.at(validation.Name); len(got) != 0 {
			t.Errorf("the validation record after the one it doesn't hold: got %v", got)
		}
		if got := zone.at(www.Name); got[types.RRTypeA] != "192.0.2.1" {
			t.Errorf("the record it doesn't hold: got %v", got)
		}
	})
	t.Run("a name that also sends visitors elsewhere is taken", func(t *testing.T) {
		weighted := func(set types.ResourceRecordSet, id string) types.ResourceRecordSet {
			set.SetIdentifier, set.Weight = aws.String(id), aws.Int64(50)
			return set
		}
		var sets []types.ResourceRecordSet
		for _, set := range setsFor(www) {
			sets = append(sets, weighted(set, "cloudfront"))
		}
		sets = append(sets, weighted(plain(www.Name, types.RRTypeA, "192.0.2.1"), "server"))
		zone := &fakeZone{sets: sets}
		err := newDNS(zone).Set(t.Context(), owner, []dns.Record{www})
		var taken *dns.TakenError
		if !errors.As(err, &taken) {
			t.Errorf("got %v, want the name taken", err)
		}
	})
	t.Run("never overwrites another app's mark", func(t *testing.T) {
		theirs := mark(www.Name, "ocel-other-production-web in 210987654321", www.Value)
		zone := &fakeZone{sets: []types.ResourceRecordSet{theirs}}
		err := newDNS(zone).Set(t.Context(), owner, []dns.Record{www})
		var taken *dns.TakenError
		if !errors.As(err, &taken) || !strings.Contains(taken.Holder, "ocel-other-production-web") {
			t.Errorf("got %v, want the name taken by the other app", err)
		}
		if got := zone.at("_ocel." + www.Name); got[types.RRTypeTxt] != aws.ToString(theirs.ResourceRecords[0].Value) {
			t.Errorf("the other app's mark: got %v", got)
		}
	})
	t.Run("leaves a record changed since Ocel added it", func(t *testing.T) {
		zone := &fakeZone{}
		host := newDNS(zone)
		if err := host.Set(t.Context(), owner, []dns.Record{www}); err != nil {
			t.Fatal(err)
		}
		zone.sets = slices.DeleteFunc(zone.sets, func(set types.ResourceRecordSet) bool {
			return aws.ToString(set.Name) == www.Name+"." && set.Type != types.RRTypeTxt
		})
		zone.sets = append(zone.sets, plain(www.Name, types.RRTypeA, "192.0.2.1"))
		moved := www
		moved.Value = "d2.cloudfront.net"
		var taken *dns.TakenError
		if err := host.Set(t.Context(), owner, []dns.Record{moved}); !errors.As(err, &taken) {
			t.Errorf("setting it again: got %v, want the name taken", err)
		}
		if err := host.Delete(t.Context(), owner, []dns.Record{{Name: www.Name, Type: "CNAME"}}); err != nil {
			t.Fatal(err)
		}
		if got := zone.at(www.Name); got[types.RRTypeA] != "192.0.2.1" {
			t.Errorf("the record someone changed: got %v", got)
		}
		if got := zone.at("_ocel." + www.Name); len(got) != 0 {
			t.Errorf("the mark: got %v", got)
		}
	})
	t.Run("never overwrites a record added while it was claiming the name", func(t *testing.T) {
		theirs := plain(www.Name, types.RRTypeA, "192.0.2.1")
		zone := &fakeZone{beforeChange: func(zone *fakeZone) {
			zone.sets, zone.beforeChange = append(zone.sets, theirs), nil
		}}
		if err := newDNS(zone).Set(t.Context(), owner, []dns.Record{www}); err == nil {
			t.Error("got no error")
		}
		if got := zone.at(www.Name); got[types.RRTypeA] != "192.0.2.1" {
			t.Errorf("the record someone added: got %v", got)
		}
	})
	t.Run("lists only the records Ocel holds", func(t *testing.T) {
		zone := &fakeZone{sets: []types.ResourceRecordSet{plain("shop.example.com", types.RRTypeA, "192.0.2.1")}}
		host := newDNS(zone)
		if err := host.Set(t.Context(), owner, []dns.Record{www}); err != nil {
			t.Fatal(err)
		}
		got, err := host.ListResources(t.Context(), owner, []dns.Record{www, {Name: "shop.example.com", Type: "CNAME"}})
		if err != nil || !slices.Equal(got, []resource.Resource{resource.New(recordType, www.Name)}) {
			t.Errorf("got %v, %v", got, err)
		}
	})
	t.Run("leaves records that already match alone", func(t *testing.T) {
		zone := &fakeZone{}
		host := newDNS(zone)
		for range 2 {
			if err := host.Set(t.Context(), owner, []dns.Record{www}); err != nil {
				t.Fatal(err)
			}
		}
		if zone.changes != 1 {
			t.Errorf("got %d changes, want 1", zone.changes)
		}
	})
	t.Run("never overwrites a record changed while it was updating it", func(t *testing.T) {
		zone := &fakeZone{}
		host := newDNS(zone)
		if err := host.Set(t.Context(), owner, []dns.Record{www}); err != nil {
			t.Fatal(err)
		}
		zone.beforeChange = func(zone *fakeZone) {
			zone.beforeChange = nil
			for i, set := range zone.sets {
				if aws.ToString(set.Name) == www.Name+"." && set.Type == types.RRTypeA {
					zone.sets[i] = plain(www.Name, types.RRTypeA, "192.0.2.1")
				}
			}
		}
		moved := www
		moved.Value = "d2.cloudfront.net"
		if err := host.Set(t.Context(), owner, []dns.Record{moved}); err == nil {
			t.Error("got no error")
		}
		if got := zone.at(www.Name); got[types.RRTypeA] != "192.0.2.1" {
			t.Errorf("the record someone changed: got %v", got)
		}
	})
	t.Run("deletes only records shaped as Ocel wrote them", func(t *testing.T) {
		zone := &fakeZone{}
		host := newDNS(zone)
		if err := host.Set(t.Context(), owner, []dns.Record{www}); err != nil {
			t.Fatal(err)
		}
		zone.sets = slices.DeleteFunc(zone.sets, func(set types.ResourceRecordSet) bool {
			return aws.ToString(set.Name) == www.Name+"." && set.Type != types.RRTypeTxt
		})
		weighted := setsFor(www)[0]
		weighted.SetIdentifier, weighted.Weight = aws.String("blue"), aws.Int64(10)
		zone.sets = append(zone.sets, plain(www.Name, types.RRTypeCname, www.Value), weighted)
		if err := host.Delete(t.Context(), owner, []dns.Record{www}); err != nil {
			t.Fatal(err)
		}
		want := map[types.RRType]string{types.RRTypeCname: www.Value, types.RRTypeA: "alias " + www.Value}
		if got := zone.at(www.Name); !mapsEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
	t.Run("keeps a record replaced with another shape", func(t *testing.T) {
		zone := &fakeZone{}
		host := newDNS(zone)
		if err := host.Set(t.Context(), owner, []dns.Record{www}); err != nil {
			t.Fatal(err)
		}
		zone.sets = slices.DeleteFunc(zone.sets, func(set types.ResourceRecordSet) bool {
			return aws.ToString(set.Name) == www.Name+"." && set.Type != types.RRTypeTxt
		})
		zone.sets = append(zone.sets, plain(www.Name, types.RRTypeCname, www.Value))
		var taken *dns.TakenError
		if err := host.Set(t.Context(), owner, []dns.Record{www}); !errors.As(err, &taken) {
			t.Errorf("got %v, want the name taken", err)
		}
		if got := zone.at(www.Name); got[types.RRTypeCname] != www.Value {
			t.Errorf("the replaced record: got %v", got)
		}
	})
}

func TestServes(t *testing.T) {
	t.Run("serves only a zone with its nameservers", func(t *testing.T) {
		for nameservers, want := range map[string]bool{"ns-1.awsdns-01.org": true, "lakas.ns.cloudflare.com": false, "ns1.registrar.example": false} {
			if got := Serves(dns.Zone{Apex: "example.com", Nameservers: []string{nameservers}}); got != want {
				t.Errorf("%s: got %v", nameservers, got)
			}
		}
	})
}

func mapsEqual(a, b map[types.RRType]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}
