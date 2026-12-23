package wiki

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// failingCall is a call that has to fail: what the wiki answers, what is
// called, and the start or a part of the error the caller gets.
type failingCall struct {
	name   string
	answer string
	call   func(context.Context, *Client) error
	want   string
}

// calling makes a failingCall's call out of a client method and its argument.
func calling[A, R any](method func(*Client, context.Context, A) (R, error), args A) func(context.Context, *Client) error {
	return func(ctx context.Context, c *Client) error {
		_, err := method(c, ctx, args)
		return err
	}
}

// loggedInClient returns a client with a session on a wiki that gives every
// request the same answer.
func loggedInClient(t *testing.T, answer string) *Client {
	t.Helper()
	return loggedInClientOn(t, func(url.Values) string { return answer })
}

// loggedInClientOn is loggedInClient for a wiki whose answer depends on the
// parameters of the request.
func loggedInClientOn(t *testing.T, answer func(url.Values) string) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, answer(r.Form))
	}))
	t.Cleanup(server.Close)
	client := NewClient(&Config{
		BaseURL:   server.URL,
		Username:  "TestUser@bot",
		Password:  passwordFixture,
		Timeout:   5 * time.Second,
		UserAgent: "test",
	}, slog.New(slog.DiscardHandler))
	t.Cleanup(client.Close)
	client.loggedIn = true
	client.tokenExpiry = time.Now().Add(time.Hour)
	return client
}

// assertFailsWith checks the code and the text: many failures share a code, and
// the text tells which of them this was.
func assertFailsWith(t *testing.T, err error, code ErrorCode, text string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want %q", text)
	}
	if got := CodeOf(err); got != code {
		t.Errorf("code %s, want %s (%v)", got, code, err)
	}
	if !strings.Contains(err.Error(), text) {
		t.Errorf("error %q, want it to say %q", err, text)
	}
}

func assertAllFailWith(t *testing.T, code ErrorCode, calls []failingCall) {
	t.Helper()
	for _, tt := range calls {
		t.Run(tt.name, func(t *testing.T) {
			assertFailsWith(t, tt.call(t.Context(), loggedInClient(t, tt.answer)), code, tt.want)
		})
	}
}

const (
	nothing      = `{}`
	emptyQuery   = `{"query":{}}`
	noPages      = `{"query":{"pages":{}}}`
	missingPage  = `{"query":{"pages":{"-1":{"missing":""}}}}`
	titleFixture = "Some page"
)

// onePage is the answer to a query for one page that exists.
func onePage(fields string) string {
	return `{"query":{"pages":{"1":{` + fields + `}}}}`
}

var (
	readPage     = calling((*Client).GetPage, GetPageArgs{Title: titleFixture})
	readHTML     = calling((*Client).GetPage, GetPageArgs{Title: titleFixture, Format: "html"})
	readBatch    = calling((*Client).GetPagesBatch, GetPagesBatchArgs{Titles: []string{titleFixture}})
	readInfo     = calling((*Client).GetPageInfo, PageInfoArgs{Title: titleFixture})
	readHistory  = calling((*Client).GetRevisions, GetRevisionsArgs{Title: titleFixture})
	readChanges  = calling((*Client).GetRecentChanges, RecentChangesArgs{})
	readLinks    = calling((*Client).GetExternalLinks, GetExternalLinksArgs{Title: titleFixture})
	readOrphans  = calling((*Client).FindOrphanedPages, FindOrphanedPagesArgs{})
	readUsers    = calling((*Client).ListUsers, ListUsersArgs{})
	readFile     = calling((*Client).SearchInFile, SearchInFileArgs{Filename: "a.txt", Query: "x"})
	parseText    = calling((*Client).Parse, ParseArgs{Wikitext: "x"})
	freshLogin   = func(ctx context.Context, c *Client) error { return c.loginFresh(ctx) }
	getEditToken = func(ctx context.Context, c *Client) error { _, err := c.getCSRFToken(ctx); return err }
)

// A proxy, an extension or an old MediaWiki can answer 200 with JSON that lacks
// what the API promises. That has to end in an error that says so, not in an
// empty result an agent would take for "nothing found".
func TestIncompleteReadAnswers(t *testing.T) {
	assertAllFailWith(t, APICodeBadResponse, []failingCall{
		{"page without pages", emptyQuery, readPage, "missing 'pages' object"},
		{"page with a malformed revision", onePage(`"revisions":[1]`), readPage, "invalid revision data"},
		{"page without a main slot", onePage(`"revisions":[{"slots":{}}]`), readPage, "invalid main slot data"},
		{"HTML without parse", nothing, readHTML, "missing 'parse' object. Page"},
		{"HTML without text", `{"parse":{}}`, readHTML, "missing 'text' object for page"},
		{"batch without query", nothing, readBatch, "missing query"},
		{"batch without pages", emptyQuery, readBatch, "missing pages"},
		{"page info without query", nothing, readInfo, "missing 'query' object"},
		{"page info without pages", emptyQuery, readInfo, "missing 'pages' object"},
		{"parsed wikitext without parse", nothing, parseText, "missing 'parse' object"},
		{"parsed wikitext without text", `{"parse":{}}`, parseText, "missing 'text' object"},
		{"sections", nothing, calling((*Client).GetSections, GetSectionsArgs{Title: titleFixture}), "missing 'parse' object"},
		{"file without query", nothing, readFile, "unexpected response format"},
		{"file without pages", emptyQuery, readFile, "no pages in response"},
		{"file with malformed info", onePage(`"imageinfo":[1]`), readFile, "invalid imageinfo format"},
	})
}

func TestIncompleteListAnswers(t *testing.T) {
	assertAllFailWith(t, APICodeBadResponse, []failingCall{
		{"pages", nothing, calling((*Client).ListPages, ListPagesArgs{}), "missing query"},
		{"categories", nothing, calling((*Client).ListCategories, ListCategoriesArgs{}), "missing query"},
		{"category members", nothing, calling((*Client).GetCategoryMembers, CategoryMembersArgs{Category: "C"}), "missing query"},
		{"recent changes without query", nothing, readChanges, "missing 'query' object"},
		{"recent changes without list", emptyQuery, readChanges, "missing 'recentchanges' list"},
		{"revisions without query", nothing, readHistory, "unexpected response format"},
		{"revisions without pages", emptyQuery, readHistory, "pages not found in response"},
		{"compare", nothing, calling((*Client).CompareRevisions, CompareRevisionsArgs{FromRev: 1, ToRev: 2}), "compare not found"},
		{"contributions", nothing, calling((*Client).GetUserContributions, GetUserContributionsArgs{User: "U"}), "unexpected response format"},
		{"external links without query", nothing, readLinks, "unexpected response format"},
		{"external links without pages", emptyQuery, readLinks, "no pages in response"},
		{"backlinks", nothing, calling((*Client).GetBacklinks, GetBacklinksArgs{Title: titleFixture}), "unexpected response format"},
		{"orphans without query", nothing, readOrphans, "unexpected response format"},
		{"orphans without querypage", emptyQuery, readOrphans, "querypage not found"},
		{"orphans without results", `{"query":{"querypage":{}}}`, readOrphans, "results not found"},
		{"users without query", nothing, readUsers, "missing query"},
		{"users without list", emptyQuery, readUsers, "missing allusers"},
	})
}

func TestIncompleteLoginAndEditAnswers(t *testing.T) {
	const loginToken = `"query":{"tokens":{"logintoken":"t"}}`
	assertAllFailWith(t, APICodeBadResponse, []failingCall{
		{"login token without query", nothing, freshLogin, "unexpected response format"},
		{"login token without tokens", emptyQuery, freshLogin, "no tokens in response"},
		{"login token missing", `{"query":{"tokens":{}}}`, freshLogin, "no login token"},
		{"login without an outcome", `{` + loginToken + `}`, freshLogin, "unexpected login response"},
		{"login without a result", `{` + loginToken + `,"login":{}}`, freshLogin, "login result not a string"},
		{"edit token without query", nothing, getEditToken, "missing query"},
		{"edit token without tokens", emptyQuery, getEditToken, "missing tokens"},
		{"edit token missing", `{"query":{"tokens":{}}}`, getEditToken, "missing csrftoken"},
		{"edit without an outcome", `{"query":{"tokens":{"csrftoken":"t"}}}`,
			calling((*Client).performEdit, EditPageArgs{Title: titleFixture, Content: "x"}), "missing 'edit' object"},
	})
}

func TestAnswersWithoutThePage(t *testing.T) {
	assertAllFailWith(t, NotFoundCodePage, []failingCall{
		{"page not in the answer", noPages, readPage, "not found in API response"},
		{"page without revisions", onePage(`"title":"Some page"`), readPage, "no revisions found"},
		{"page without text", onePage(`"revisions":[{"slots":{"main":{}}}]`), readPage, "has no content"},
		{"page without HTML", `{"parse":{"text":{}}}`, readHTML, "has no HTML content"},
		{"page info", noPages, readInfo, "page 'Some page' not found"},
		{"external links", missingPage, readLinks, "page 'Some page' does not exist"},
		{"revisions", missingPage, readHistory, "page 'Some page' not found"},
	})
}

func TestAnswersWithoutTheFile(t *testing.T) {
	assertAllFailWith(t, NotFoundCodeFile, []failingCall{
		{"file not in the answer", noPages, readFile, "file 'File:a.txt' not found"},
		{"file without an address", onePage(`"imageinfo":[{}]`), readFile, "no download URL"},
	})
}

func TestMissingArguments(t *testing.T) {
	assertAllFailWith(t, ValidationCodeInvalid, []failingCall{
		{"summary without title", nothing, calling((*Client).GetPageSummary, GetPageSummaryArgs{}), "title is required"},
		{"related pages without title", nothing, calling((*Client).GetRelated, GetRelatedArgs{}), "title is required"},
		{"sections without title", nothing, calling((*Client).GetSections, GetSectionsArgs{}), "title is required"},
		{"external links without title", nothing, calling((*Client).GetExternalLinks, GetExternalLinksArgs{}), "title is required"},
		{"external links of no pages", nothing, calling((*Client).GetExternalLinksBatch, GetExternalLinksBatchArgs{}), "at least one title is required"},
		{"backlinks without title", nothing, calling((*Client).GetBacklinks, GetBacklinksArgs{}), "title is required"},
		{"link check without links", nothing, calling((*Client).CheckLinks, CheckLinksArgs{}), "at least one URL is required"},
		{"broken links without pages or category", nothing, calling((*Client).FindBrokenInternalLinks, FindBrokenInternalLinksArgs{}), "pages"},
		{"search and read without query", nothing, calling((*Client).SearchAndRead, SearchAndReadArgs{}), "query is required"},
		{"search in page without title", nothing, calling((*Client).SearchInPage, SearchInPageArgs{Query: "x"}), "title is required"},
		{"search in page without query", nothing, calling((*Client).SearchInPage, SearchInPageArgs{Title: titleFixture}), "query is required"},
		{"search in page with a broken regex", nothing,
			calling((*Client).SearchInPage, SearchInPageArgs{Title: titleFixture, Query: "(", UseRegex: true}), "invalid regex"},
	})
}

// A call that needs a login says that the login failed, not that it found nothing.
func TestCallWhoseLoginFails(t *testing.T) {
	client := loggedInClient(t, "<html>Down for maintenance</html>")
	client.loggedIn = false
	_, err := client.FindBrokenInternalLinks(t.Context(), FindBrokenInternalLinksArgs{Pages: []string{titleFixture}})
	assertFailsWith(t, err, APICodeBadResponse, "failed to get login token")
}

func TestCallWithoutAWikiAddress(t *testing.T) {
	client := NewClient(&Config{}, slog.New(slog.DiscardHandler))
	t.Cleanup(client.Close)
	_, err := client.GetPage(t.Context(), GetPageArgs{Title: titleFixture})
	assertFailsWith(t, err, ConfigCodeMissing, "MEDIAWIKI_URL is not configured")
}

// endless is a body that never ends. Reading it to the end would take all
// memory, so these tests only return if the limits work.
type endless struct{}

func (endless) Read(p []byte) (int, error) { return len(p), nil }

func TestBodiesAreReadUpToALimit(t *testing.T) {
	_, err := readBoundedBody(&http.Response{Body: io.NopCloser(endless{})})
	assertFailsWith(t, err, APICodeBadResponse, "response exceeds maximum size")

	_, err = readLimitedBody(endless{})
	assertFailsWith(t, err, ValidationCodeTooLarge, "file exceeds maximum size of 50MB")
}
