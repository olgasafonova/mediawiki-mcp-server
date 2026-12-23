package wiki

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// lonelyPagesWiki has three pages nothing links to, and describes whichever
// pages it is asked about.
func lonelyPagesWiki(request url.Values) string {
	if request.Get("list") == "querypage" {
		return `{"query":{"querypage":{"results":[{"ns":0,"title":"API Orphan"},{"ns":0,"title":"Other Page"},{"ns":2,"title":"User:Someone"}]}}}`
	}
	var pages []string
	for i, title := range strings.Split(request.Get("titles"), "|") {
		pages = append(pages, fmt.Sprintf(`"%d":{"title":%q,"length":500}`, i+1, title))
	}
	return `{"query":{"pages":{` + strings.Join(pages, ",") + `}}}`
}

func TestFindOrphanedPages(t *testing.T) {
	for _, tt := range []struct {
		name string
		args FindOrphanedPagesArgs
		want []string
	}{
		{"main namespace", FindOrphanedPagesArgs{Limit: 50}, []string{"API Orphan", "Other Page"}},
		{"prefix", FindOrphanedPagesArgs{Prefix: "API"}, []string{"API Orphan"}},
		{"every namespace", FindOrphanedPagesArgs{Namespace: -1}, []string{"API Orphan", "Other Page", "User:Someone"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := loggedInClientOn(t, lonelyPagesWiki).FindOrphanedPages(t.Context(), tt.args)
			if err != nil {
				t.Fatal(err)
			}
			var titles []string
			for _, page := range got.OrphanedPages {
				titles = append(titles, page.Title)
			}
			slices.Sort(titles)
			if !slices.Equal(titles, tt.want) {
				t.Errorf("got %q, want %q", titles, tt.want)
			}
			if got.OrphanedCount != len(tt.want) || got.TotalChecked != 3 {
				t.Errorf("counted %d out of %d, want %d out of 3", got.OrphanedCount, got.TotalChecked, len(tt.want))
			}
		})
	}
}

func TestFindBrokenInternalLinks(t *testing.T) {
	for _, tt := range []struct {
		name   string
		answer string // to the question which of the linked pages exist
		want   []BrokenLink
	}{
		{"one page is missing",
			`{"query":{"pages":{"2":{"title":"Existing Page"},"-1":{"title":"Missing Page","missing":""}}}}`,
			[]BrokenLink{{Target: "Missing Page", Line: 2}}},
		{"pages the wiki says nothing about count as missing", emptyQuery,
			[]BrokenLink{{Target: "Existing Page", Line: 2}, {Target: "Missing Page", Line: 2}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := loggedInClientOn(t, func(request url.Values) string {
				if request.Get("prop") == "revisions" {
					return onePage(`"title":"Test Page","revisions":[{"slots":{"main":{"*":"Intro\n[[Existing Page]], [[Missing Page]], [[Category:X]]"}}}]`)
				}
				return tt.answer
			})
			got, err := client.FindBrokenInternalLinks(t.Context(), FindBrokenInternalLinksArgs{Pages: []string{"Test Page"}})
			if err != nil {
				t.Fatal(err)
			}
			var broken []BrokenLink
			for _, link := range got.Pages[0].BrokenLinks {
				broken = append(broken, BrokenLink{Target: link.Target, Line: link.Line})
			}
			if got.BrokenCount != len(tt.want) || !slices.Equal(broken, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
