// Package issues exports Assurance issues: exact open counts per priority
// from assuranceIssues/count and a breakdown by category, severity, status
// and site from the (capped) issue list.
package issues

import (
	"context"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/api"
	"github.com/Dominik-esb/dnac2otel/internal/client"
	"github.com/Dominik-esb/dnac2otel/internal/collector"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
)

// Collector is the issues collector.
type Collector struct{}

// Name implements collector.Collector.
func (Collector) Name() string { return "issues" }

// Metric names.
const (
	MOpen      = "dnac_issues_open"
	MTotal     = "dnac_issues_reported"
	MIssues    = "dnac_issues"
	MTruncated = "dnac_issues_list_truncated"
)

// Collect implements collector.Collector.
func (Collector) Collect(ctx context.Context, env *collector.Env, s *snapshot.Snapshot) error {
	var total client.CountResponse
	if err := env.Client.Get(ctx, api.PathIssuesCount, nil, &total); err != nil {
		return err
	}
	s.Set(MTotal, "Issues reported by assuranceIssues/count without filters.", "{issue}", float64(total.Response.Count))
	for _, p := range []string{"P1", "P2", "P3", "P4"} {
		var cr client.CountResponse
		q := map[string][]string{"priority": {p}, "issueStatus": {"ACTIVE"}}
		if err := env.Client.Get(ctx, api.PathIssuesCount, q, &cr); err != nil {
			env.Soft(api.PathIssuesCount, err)
			continue
		}
		s.Set(MOpen, "Active issues by priority (assuranceIssues/count).", "{issue}", float64(cr.Response.Count), attribute.String("priority", collector.Label(p)))
	}
	res, err := client.GetAllPages[api.Issue](ctx, env.Client, api.PathIssues, nil, client.PageOptions{
		PageSize: api.MaxPageIssues, Concurrency: env.Concurrency, MaxPages: env.Config.IssuesMaxPages,
	})
	if err != nil {
		env.Soft(api.PathIssues, err)
		return nil
	}
	tr := 0.0
	if res.Truncated {
		tr = 1
	}
	s.Set(MTruncated, "1 if the issue list was cut by --collector.issues.max-pages.", "", tr)
	for _, is := range res.Items {
		site := "global"
		if h := collector.Deref(is.SiteHierarchy); h != "" {
			site = collector.SiteAtDepth(h, env.Config.IssuesSiteDepth)
		}
		s.Add(MIssues, "Issues from the issue list by priority, category, severity, status and site.", "{issue}", 1,
			attribute.String("priority", collector.Label(is.Priority)),
			attribute.String("category", collector.Label(is.Category)),
			attribute.String("severity", collector.Label(is.Severity)),
			attribute.String("status", collector.Label(is.Status)),
			attribute.String("site", site))
	}
	return nil
}
