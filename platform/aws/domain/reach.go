package domain

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/platform/aws/compute"
)

const (
	reachedTimeout  = 30 * time.Minute
	reachedInterval = 10 * time.Second
)

func (d *Domains) awaitReached(ctx context.Context, edge Edge, list []string) (err error) {
	client := d.resolver.Client()
	unreached := func() []string {
		return slices.DeleteFunc(slices.Clone(list), func(domain string) bool { return reachedEdge(ctx, client, domain) == edge.Name })
	}
	waiting := unreached()
	if len(waiting) == 0 {
		return nil
	}
	ctx, end := progress.Start(ctx, "waiting for %s to reach the app", strings.Join(waiting, ", "))
	defer end(&err)
	for deadline := time.Now().Add(reachedTimeout); ; {
		if err := compute.Sleep(ctx, reachedInterval); err != nil {
			return err
		}
		if waiting = unreached(); len(waiting) == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return failure.New(failure.DomainUnverified, "%s doesn't reach the app yet", strings.Join(waiting, ", ")).
				WithHint("add the records above at the domain's DNS host, then deploy again; the domains the app serves now keep working until then")
		}
	}
}

func reachedEdge(ctx context.Context, client *http.Client, domain string) string {
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://"+domain+"/", nil)
	if err != nil {
		return ""
	}
	request.Header.Set(compute.ReleaseHeader, "?")
	response, err := client.Do(request)
	if err != nil {
		return ""
	}
	response.Body.Close()
	return response.Header.Get(compute.EdgeHeader)
}
