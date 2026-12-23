package wiki

import (
	"net/url"
	"reflect"
	"testing"
)

// Old wikis name the address of a link "*", newer ones "url".
func TestGetExternalLinks(t *testing.T) {
	client := loggedInClient(t, onePage(`"title":"Test Page","extlinks":[{"*":"https://example.com"},{"url":"http://test.org/page"},{}]`))
	got, err := client.GetExternalLinks(t.Context(), GetExternalLinksArgs{Title: "Test Page"})
	if err != nil {
		t.Fatal(err)
	}
	want := ExternalLinksResult{Title: "Test Page", Count: 2, Links: []ExternalLink{
		{URL: "https://example.com", Protocol: "https"},
		{URL: "http://test.org/page", Protocol: "http"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// Pages are read at the same time. The result keeps the order they were asked
// for in, and a page that cannot be read does not hide the others.
func TestGetExternalLinksBatch(t *testing.T) {
	client := loggedInClientOn(t, func(request url.Values) string {
		if request.Get("titles") == "Gone" {
			return missingPage
		}
		return onePage(`"title":"` + request.Get("titles") + `","extlinks":[{"*":"https://example.com"}]`)
	})
	got, err := client.GetExternalLinksBatch(t.Context(), GetExternalLinksBatchArgs{Titles: []string{"Page1", "Gone", "Page2"}})
	if err != nil {
		t.Fatal(err)
	}
	links := []ExternalLink{{URL: "https://example.com", Protocol: "https"}}
	want := ExternalLinksBatchResult{TotalLinks: 2, Pages: []PageExternalLinks{
		{Title: "Page1", Links: links, Count: 1},
		{Title: "Gone", Links: []ExternalLink{}, Error: "page 'Gone' does not exist"},
		{Title: "Page2", Links: links, Count: 1},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestGetBacklinks(t *testing.T) {
	one := BacklinkInfo{PageID: 101, Title: "Page One"}
	for _, tt := range []struct {
		name    string
		args    GetBacklinksArgs
		answer  string
		want    []BacklinkInfo
		hasMore bool
	}{
		{"two pages", GetBacklinksArgs{Limit: 10},
			`{"query":{"backlinks":[{"pageid":101,"title":"Page One","ns":0},{"pageid":102,"title":"Page Two","ns":2}]}}`,
			[]BacklinkInfo{one, {PageID: 102, Title: "Page Two", Namespace: 2}}, false},
		{"more to come", GetBacklinksArgs{},
			`{"query":{"backlinks":[{"pageid":101,"title":"Page One"}]},"continue":{"blcontinue":"0|token"}}`,
			[]BacklinkInfo{one}, true},
		{"redirect", GetBacklinksArgs{Redirect: true},
			`{"query":{"backlinks":[{"pageid":101,"title":"Page One","redirect":""}]}}`,
			[]BacklinkInfo{{PageID: 101, Title: "Page One", IsRedirect: true}}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.args.Title = "Target"
			got, err := loggedInClient(t, tt.answer).GetBacklinks(t.Context(), tt.args)
			if err != nil {
				t.Fatal(err)
			}
			want := GetBacklinksResult{Title: "Target", Backlinks: tt.want, Count: len(tt.want), HasMore: tt.hasMore}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

// Namespace 0 is the main one, so it has to be asked for and not left out.
func TestGetBacklinksAsksForTheMainNamespace(t *testing.T) {
	asked := make(chan url.Values, 1)
	client := loggedInClientOn(t, func(request url.Values) string {
		asked <- request
		return `{"query":{"backlinks":[]}}`
	})
	if _, err := client.GetBacklinks(t.Context(), GetBacklinksArgs{Title: "Target"}); err != nil {
		t.Fatal(err)
	}
	if got := (<-asked).Get("blnamespace"); got != "0" {
		t.Errorf("asked for namespace %q, want 0", got)
	}
}
