package client

import (
	"context"
	"net/url"
	"strconv"

	"golang.org/x/sync/errgroup"
)

// Page is the paging block of /dna/data/api/v1 list responses. Offsets are
// 1-based and Count is the total number of records.
type Page struct {
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
	Count  int `json:"count"`
}

// DataList is the envelope of /dna/data/api/v1 list responses.
type DataList[T any] struct {
	Response []T  `json:"response"`
	Page     Page `json:"page"`
}

// CountResponse is the envelope of /dna/data/api/v1/.../count responses.
type CountResponse struct {
	Response struct {
		Count int `json:"count"`
	} `json:"response"`
}

// IntResponse is the envelope of intent API count responses ({"response": 12}).
type IntResponse struct {
	Response int `json:"response"`
}

// PageOptions controls GetAllPages.
type PageOptions struct {
	// PageSize is the limit per request (must respect the endpoint maximum).
	PageSize int
	// MaxPages caps the number of pages fetched (0 = no cap).
	MaxPages int
	// Concurrency is the number of pages fetched in parallel after the first
	// (default 1). The global rate limiter still applies.
	Concurrency int
}

// PageResult is the outcome of GetAllPages.
type PageResult[T any] struct {
	Items []T
	// Total is the record count reported by the API (page.count).
	Total int
	// Pages is the number of pages fetched.
	Pages int
	// Truncated is true when MaxPages stopped the walk before Total.
	Truncated bool
}

// GetAllPages walks a /dna/data/api/v1 list endpoint with 1-based offsets.
// The first page tells the total; the remaining pages are fetched with
// bounded concurrency.
func GetAllPages[T any](ctx context.Context, c *Client, path string, query url.Values, opt PageOptions) (PageResult[T], error) {
	if opt.PageSize <= 0 {
		opt.PageSize = 100
	}
	if opt.Concurrency <= 0 {
		opt.Concurrency = 1
	}
	fetch := func(ctx context.Context, offset int) (DataList[T], error) {
		q := url.Values{}
		for k, v := range query {
			q[k] = append([]string(nil), v...)
		}
		q.Set("limit", strconv.Itoa(opt.PageSize))
		q.Set("offset", strconv.Itoa(offset))
		var out DataList[T]
		err := c.Get(ctx, path, q, &out)
		return out, err
	}
	first, err := fetch(ctx, 1)
	if err != nil {
		return PageResult[T]{}, err
	}
	res := PageResult[T]{Items: first.Response, Total: first.Page.Count, Pages: 1}
	if res.Total == 0 && len(first.Response) > 0 {
		res.Total = len(first.Response)
		// Some endpoints omit page.count: walk sequentially until a short page.
		if len(first.Response) == opt.PageSize {
			for offset := opt.PageSize + 1; ; offset += opt.PageSize {
				if opt.MaxPages > 0 && res.Pages >= opt.MaxPages {
					res.Truncated = true
					break
				}
				p, err := fetch(ctx, offset)
				if err != nil {
					return res, err
				}
				res.Pages++
				res.Items = append(res.Items, p.Response...)
				res.Total = len(res.Items)
				if len(p.Response) < opt.PageSize {
					break
				}
			}
		}
		return res, nil
	}
	pages := (res.Total + opt.PageSize - 1) / opt.PageSize
	if opt.MaxPages > 0 && pages > opt.MaxPages {
		pages = opt.MaxPages
		res.Truncated = true
	}
	if pages <= 1 {
		return res, nil
	}
	results := make([][]T, pages)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(opt.Concurrency)
	for i := 1; i < pages; i++ {
		offset := i*opt.PageSize + 1
		g.Go(func() error {
			p, err := fetch(gctx, offset)
			if err != nil {
				return err
			}
			results[i] = p.Response
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return res, err
	}
	for _, r := range results[1:] {
		res.Items = append(res.Items, r...)
	}
	res.Pages = pages
	return res, nil
}
