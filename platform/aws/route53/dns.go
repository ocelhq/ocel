package route53

import (
	"context"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"

	"github.com/ocelhq/ocel/pkg/dns"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/resource"
	"github.com/ocelhq/ocel/platform/aws/apierror"
)

const (
	recordType       = "aws:route53:Record"
	cloudFrontZoneID = "Z2FDTNDATAQYW2"
	markPrefix       = "_ocel."
	ttl              = 300
)

type client interface {
	ListResourceRecordSets(ctx context.Context, in *route53.ListResourceRecordSetsInput, opts ...func(*route53.Options)) (*route53.ListResourceRecordSetsOutput, error)
	ChangeResourceRecordSets(ctx context.Context, in *route53.ChangeResourceRecordSetsInput, opts ...func(*route53.Options)) (*route53.ChangeResourceRecordSetsOutput, error)
}

type DNS struct {
	Zone   string
	client client
	zoneID string
}

var _ dns.Host = (*DNS)(nil)

func Find(ctx context.Context, cfg aws.Config, zone dns.Zone) (*DNS, bool, error) {
	c := route53.NewFromConfig(cfg)
	listed, err := c.ListHostedZonesByName(ctx, &route53.ListHostedZonesByNameInput{DNSName: aws.String(zone.Apex + ".")})
	if err != nil {
		return nil, false, apierror.Wrap(err, "list the Route 53 hosted zones")
	}
	for _, hosted := range listed.HostedZones {
		if aws.ToString(hosted.Name) != zone.Apex+"." || hosted.Config != nil && hosted.Config.PrivateZone {
			continue
		}
		found, err := c.GetHostedZone(ctx, &route53.GetHostedZoneInput{Id: hosted.Id})
		if err != nil {
			return nil, false, apierror.Wrap(err, "read the Route 53 hosted zone %s", zone.Apex)
		}
		if found.DelegationSet != nil && servesZone(found.DelegationSet.NameServers, zone.Nameservers) {
			return &DNS{Zone: zone.Apex, client: c, zoneID: aws.ToString(hosted.Id)}, true, nil
		}
	}
	return nil, false, nil
}

func Serves(zone dns.Zone) bool {
	return slices.ContainsFunc(zone.Nameservers, func(nameserver string) bool { return strings.Contains(nameserver, ".awsdns-") })
}

func servesZone(hosted, public []string) bool {
	for _, a := range hosted {
		for _, b := range public {
			if strings.EqualFold(strings.TrimSuffix(a, "."), b) {
				return true
			}
		}
	}
	return false
}

func (r *DNS) Name() string { return "Route 53" }

func (r *DNS) Set(ctx context.Context, owner string, records []dns.Record) error {
	for _, wanted := range records {
		sets, ours, recorded, claimed, err := r.setsAt(ctx, wanted.Name, owner)
		if err != nil {
			return err
		}
		var marks []types.ResourceRecordSet
		if ours {
			marks = []types.ResourceRecordSet{mark(wanted.Name, owner, recorded)}
		}
		desired := setsFor(wanted)
		if ours {
			wrote := setsFor(dns.Record{Name: wanted.Name, Type: wanted.Type, Value: recorded})
			for _, set := range sets {
				if !shapedAs(set, wrote) && !shapedAs(set, desired) {
					return &dns.TakenError{Name: wanted.Name, Holder: holder([]types.ResourceRecordSet{set})}
				}
			}
		} else {
			if claimed != "" {
				return &dns.TakenError{Name: wanted.Name, Holder: "a record Ocel added for " + claimed}
			}
			if holds(sets, desired) && holds(desired, sets) {
				continue
			}
			if held := holder(sets); held != "" {
				return &dns.TakenError{Name: wanted.Name, Holder: held}
			}
		}
		var changes []types.Change
		for _, existing := range sets {
			if !holds([]types.ResourceRecordSet{existing}, desired) && !sameName(existing, desired) {
				changes = append(changes, types.Change{Action: types.ChangeActionDelete, ResourceRecordSet: &existing})
			}
		}
		for _, set := range desired {
			changes = append(changes, replace(sets, set)...)
		}
		if !ours || recorded != wanted.Value {
			changes = append(changes, replace(marks, mark(wanted.Name, owner, wanted.Value))...)
		}
		if len(changes) == 0 {
			continue
		}
		if err := r.change(ctx, changes); err != nil {
			return err
		}
		if len(sets) == 0 {
			progress.ReportCreated(ctx, recordType, wanted.Name)
		}
	}
	return nil
}

func (r *DNS) Delete(ctx context.Context, owner string, records []dns.Record) error {
	for _, unwanted := range records {
		sets, ours, recorded, _, err := r.setsAt(ctx, unwanted.Name, owner)
		if err != nil {
			return err
		}
		if !ours {
			continue
		}
		marked := mark(unwanted.Name, owner, recorded)
		changes := []types.Change{{Action: types.ChangeActionDelete, ResourceRecordSet: &marked}}
		wrote := setsFor(dns.Record{Name: unwanted.Name, Type: unwanted.Type, Value: recorded})
		for _, existing := range sets {
			if !shapedAs(existing, wrote) {
				progress.Warn(ctx, "left %s at %s, since it changed after Ocel added it", holder([]types.ResourceRecordSet{existing}), unwanted.Name)
				continue
			}
			changes = append(changes, types.Change{Action: types.ChangeActionDelete, ResourceRecordSet: &existing})
		}
		if err := r.change(ctx, changes); err != nil {
			return err
		}
		progress.ReportDeleted(ctx, recordType, unwanted.Name)
	}
	return nil
}

func (r *DNS) Check(ctx context.Context) error {
	_, err := r.list(ctx, r.Zone)
	return err
}

func replace(observed []types.ResourceRecordSet, set types.ResourceRecordSet) []types.Change {
	i := slices.IndexFunc(observed, func(other types.ResourceRecordSet) bool { return sameSet(other, set) })
	if i < 0 {
		return []types.Change{{Action: types.ChangeActionCreate, ResourceRecordSet: &set}}
	}
	old := observed[i]
	if holds([]types.ResourceRecordSet{old}, []types.ResourceRecordSet{set}) && holds([]types.ResourceRecordSet{set}, []types.ResourceRecordSet{old}) {
		return nil
	}
	return []types.Change{{Action: types.ChangeActionDelete, ResourceRecordSet: &old}, {Action: types.ChangeActionCreate, ResourceRecordSet: &set}}
}

func sameSet(a, b types.ResourceRecordSet) bool {
	return strings.EqualFold(aws.ToString(a.Name), aws.ToString(b.Name)) && a.Type == b.Type && aws.ToString(a.SetIdentifier) == aws.ToString(b.SetIdentifier)
}

func (r *DNS) ListResources(ctx context.Context, owner string, records []dns.Record) ([]resource.Resource, error) {
	var resources []resource.Resource
	for _, wanted := range records {
		_, ours, _, _, err := r.setsAt(ctx, wanted.Name, owner)
		if err != nil {
			return nil, err
		}
		if ours {
			resources = append(resources, resource.New(recordType, wanted.Name))
		}
	}
	return resources, nil
}

func (r *DNS) setsAt(ctx context.Context, name, owner string) (held []types.ResourceRecordSet, ours bool, recorded, claimed string, err error) {
	marks, err := r.list(ctx, markPrefix+name)
	if err != nil {
		return nil, false, "", "", err
	}
	for _, set := range marks {
		if set.Type != types.RRTypeTxt || len(set.ResourceRecords) != 1 {
			continue
		}
		marker, value := readMark(aws.ToString(set.ResourceRecords[0].Value))
		if marker == owner {
			ours, recorded = true, value
		} else {
			claimed = marker
		}
	}
	sets, err := r.list(ctx, name)
	for _, set := range sets {
		if set.Type == types.RRTypeA || set.Type == types.RRTypeAaaa || set.Type == types.RRTypeCname {
			held = append(held, set)
		}
	}
	return held, ours, recorded, claimed, err
}

func (r *DNS) list(ctx context.Context, name string) ([]types.ResourceRecordSet, error) {
	listed, err := r.client.ListResourceRecordSets(ctx, &route53.ListResourceRecordSetsInput{
		HostedZoneId:    &r.zoneID,
		StartRecordName: aws.String(name + "."),
		MaxItems:        aws.Int32(50),
	})
	if err != nil {
		return nil, apierror.Wrap(err, "list the Route 53 records of %s", name)
	}
	var found []types.ResourceRecordSet
	for _, set := range listed.ResourceRecordSets {
		if strings.EqualFold(aws.ToString(set.Name), name+".") {
			found = append(found, set)
		}
	}
	return found, nil
}

func (r *DNS) change(ctx context.Context, changes []types.Change) error {
	_, err := r.client.ChangeResourceRecordSets(ctx, &route53.ChangeResourceRecordSetsInput{
		HostedZoneId: &r.zoneID,
		ChangeBatch:  &types.ChangeBatch{Changes: changes},
	})
	return apierror.Wrap(err, "change the Route 53 records of %s", r.Zone)
}

func setsFor(record dns.Record) []types.ResourceRecordSet {
	name := aws.String(record.Name + ".")
	if record.Type == "CNAME" && strings.HasSuffix(record.Value, ".cloudfront.net") {
		alias := &types.AliasTarget{DNSName: aws.String(record.Value + "."), HostedZoneId: aws.String(cloudFrontZoneID), EvaluateTargetHealth: false}
		return []types.ResourceRecordSet{
			{Name: name, Type: types.RRTypeA, AliasTarget: alias},
			{Name: name, Type: types.RRTypeAaaa, AliasTarget: alias},
		}
	}
	return []types.ResourceRecordSet{{Name: name, Type: types.RRType(record.Type), TTL: aws.Int64(ttl), ResourceRecords: []types.ResourceRecord{{Value: aws.String(record.Value)}}}}
}

func mark(name, owner, value string) types.ResourceRecordSet {
	return types.ResourceRecordSet{
		Name:            aws.String(markPrefix + name + "."),
		Type:            types.RRTypeTxt,
		TTL:             aws.Int64(ttl),
		ResourceRecords: []types.ResourceRecord{{Value: aws.String(quoted(owner) + " " + quoted(value))}},
	}
}

func readMark(text string) (owner, value string) {
	parts := strings.Split(strings.Trim(text, `"`), `" "`)
	if len(parts) > 1 {
		value = parts[1]
	}
	return parts[0], value
}

func holds(sets, desired []types.ResourceRecordSet) bool {
	for _, want := range desired {
		found := false
		for _, set := range sets {
			if set.Type == want.Type && target(set) == target(want) {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return len(desired) > 0
}

func shapedAs(set types.ResourceRecordSet, desired []types.ResourceRecordSet) bool {
	if set.SetIdentifier != nil || set.HealthCheckId != nil {
		return false
	}
	return slices.ContainsFunc(desired, func(want types.ResourceRecordSet) bool {
		return set.Type == want.Type && (set.AliasTarget == nil) == (want.AliasTarget == nil) && strings.EqualFold(target(set), target(want))
	})
}

func sameName(set types.ResourceRecordSet, desired []types.ResourceRecordSet) bool {
	for _, want := range desired {
		if set.Type == want.Type {
			return true
		}
	}
	return false
}

func holder(sets []types.ResourceRecordSet) string {
	if len(sets) == 0 {
		return ""
	}
	set := sets[0]
	article := "a"
	if set.Type == types.RRTypeA || set.Type == types.RRTypeAaaa {
		article = "an"
	}
	if set.AliasTarget != nil {
		return article + " " + string(set.Type) + " record aliasing " + target(set)
	}
	return article + " " + string(set.Type) + " record for " + target(set)
}

func target(set types.ResourceRecordSet) string {
	if set.AliasTarget != nil {
		return strings.TrimSuffix(aws.ToString(set.AliasTarget.DNSName), ".")
	}
	var values []string
	for _, value := range set.ResourceRecords {
		values = append(values, strings.TrimSuffix(aws.ToString(value.Value), "."))
	}
	return strings.Join(values, ",")
}

func quoted(owner string) string { return `"` + owner + `"` }
