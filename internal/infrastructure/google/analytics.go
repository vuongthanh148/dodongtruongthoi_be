package google

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

type obj = map[string]any

type gaReport struct {
	Rows []struct {
		Dimensions []gaValue `json:"dimensionValues"`
		Metrics    []gaValue `json:"metricValues"`
	} `json:"rows"`
}

type gaValue struct {
	Value string `json:"value"`
}

func named(names ...string) []obj {
	out := make([]obj, len(names))
	for i, n := range names {
		out[i] = obj{"name": n}
	}
	return out
}

func dateRange(from, to string) obj { return obj{"startDate": from, "endDate": to} }

// batch runs up to five reports in one call, Google's limit for a batch.
func (c *Client) batch(ctx context.Context, requests []obj) ([]gaReport, error) {
	var out struct {
		Reports []gaReport `json:"reports"`
	}
	if err := c.call(ctx, c.ep.analytics+"/properties/"+c.cfg.PropertyID+":batchRunReports", obj{"requests": requests}, &out); err != nil {
		return nil, err
	}
	if len(out.Reports) != len(requests) {
		return nil, fmt.Errorf("ga4: %d reports for %d requests", len(out.Reports), len(requests))
	}
	return out.Reports, nil
}

func (r gaReport) metric(row, col int) int64 {
	if col >= len(r.Rows[row].Metrics) {
		return 0
	}
	n, _ := strconv.ParseInt(r.Rows[row].Metrics[col].Value, 10, 64)
	return n
}

func (r gaReport) dimension(row int) string {
	if len(r.Rows[row].Dimensions) == 0 {
		return ""
	}
	return r.Rows[row].Dimensions[0].Value
}

var visitMetrics = named("activeUsers", "sessions", "screenPageViews")

func (r gaReport) visits(row int) domain.SEOMetrics {
	return domain.SEOMetrics{Users: r.metric(row, 0), Sessions: r.metric(row, 1), Views: r.metric(row, 2)}
}

// Visits reads the daily history and one report set per period, in two calls for two periods.
// Pages under /admin are staff, not customers, and are left out of the page list.
func (c *Client) Visits(ctx context.Context, historyFrom string, periods []domain.SEOPeriod) ([]domain.SEODay, []domain.SEORange, error) {
	first := []obj{{"dateRanges": []obj{dateRange(historyFrom, periods[0].To)}, "dimensions": named("date"), "metrics": visitMetrics, "limit": 1000}}
	var second []obj
	for _, p := range periods {
		current, previous := dateRange(p.From, p.To), dateRange(p.PrevFrom, p.PrevTo)
		current["name"], previous["name"] = "current", "previous"
		first = append(first,
			obj{"dateRanges": []obj{current, previous}, "metrics": visitMetrics},
			obj{"dateRanges": []obj{dateRange(p.From, p.To)}, "dimensions": named("sessionDefaultChannelGroup"), "metrics": visitMetrics, "limit": 20,
				"orderBys": []obj{{"desc": true, "metric": obj{"metricName": "sessions"}}}})
		second = append(second, obj{"dateRanges": []obj{dateRange(p.From, p.To)}, "dimensions": named("pagePath"), "metrics": visitMetrics, "limit": 25,
			"orderBys": []obj{{"desc": true, "metric": obj{"metricName": "screenPageViews"}}},
			"dimensionFilter": obj{"notExpression": obj{"filter": obj{"fieldName": "pagePath",
				"stringFilter": obj{"matchType": "BEGINS_WITH", "value": "/admin"}}}}})
	}
	main, err := c.batch(ctx, first)
	if err != nil {
		return nil, nil, err
	}
	pages, err := c.batch(ctx, second)
	if err != nil {
		return nil, nil, err
	}

	days := make([]domain.SEODay, 0, len(main[0].Rows))
	for i := range main[0].Rows {
		day, err := time.Parse("20060102", main[0].dimension(i))
		if err != nil {
			return nil, nil, fmt.Errorf("ga4 date %q", main[0].dimension(i))
		}
		days = append(days, domain.SEODay{Day: day, SEOMetrics: main[0].visits(i)})
	}
	list := func(r gaReport) []domain.SEORow {
		out := make([]domain.SEORow, 0, len(r.Rows))
		for i := range r.Rows {
			out = append(out, domain.SEORow{Name: r.dimension(i), SEOMetrics: r.visits(i)})
		}
		return out
	}
	ranges := make([]domain.SEORange, len(periods))
	for i, p := range periods {
		totals := main[1+2*i]
		rng := domain.SEORange{From: p.From, To: p.To, Total: &domain.SEOMetrics{}, Previous: &domain.SEOMetrics{},
			Channels: list(main[2+2*i]), Pages: list(pages[i])}
		for row := range totals.Rows {
			m := totals.visits(row)
			if totals.dimension(row) == "previous" {
				rng.Previous = &m
			} else {
				rng.Total = &m
			}
		}
		ranges[i] = rng
	}
	return days, ranges, nil
}
