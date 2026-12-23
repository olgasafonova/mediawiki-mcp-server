package wiki

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// checkLinksOnFakeWeb runs CheckLinks without a network. It returns the result
// and the hosts that were contacted.
func checkLinksOnFakeWeb(t *testing.T, args CheckLinksArgs) (CheckLinksResult, []string) {
	t.Helper()
	web := &redirectingWeb{}
	network := linkCheckClient.Transport
	t.Cleanup(func() { linkCheckClient.Transport = network })
	linkCheckClient.Transport = web
	result, err := loggedInClient(t, nothing).CheckLinks(t.Context(), args)
	if err != nil {
		t.Fatalf("CheckLinks failed: %v", err)
	}
	return result, web.visited
}

func TestCheckLinks_URLLimit(t *testing.T) {
	// More than the 20 allowed, with addresses so that there is no name to look up.
	urls := make([]string, 25)
	for i := range urls {
		urls[i] = fmt.Sprintf("http://8.8.8.%d/page", i)
	}
	result, visited := checkLinksOnFakeWeb(t, CheckLinksArgs{URLs: urls})
	if result.TotalLinks != 20 || result.ValidCount != 20 {
		t.Errorf("Reported %d links, %d of them valid, want 20 and 20", result.TotalLinks, result.ValidCount)
	}
	if len(visited) != 20 {
		t.Errorf("Contacted %d links, want 20", len(visited))
	}
}

func TestCheckLinks_RefusedLinksAreNotContacted(t *testing.T) {
	want := map[string]string{
		"not-a-valid-url":            "invalid_url",
		"ftp://unsupported.protocol": "invalid_url",
		"http://127.0.0.1/test":      "blocked",
		"http://192.168.1.1/page":    "blocked",
		"http://10.0.0.1/api":        "blocked",
	}
	var urls []string
	for u := range want {
		urls = append(urls, u)
	}
	result, visited := checkLinksOnFakeWeb(t, CheckLinksArgs{URLs: urls})
	if result.BrokenCount != len(want) || len(visited) != 0 {
		t.Errorf("Got %d broken links and contacted %q, want %d and none", result.BrokenCount, visited, len(want))
	}
	for _, r := range result.Results {
		if r.Status != want[r.URL] {
			t.Errorf("%s has status %q, want %q", r.URL, r.Status, want[r.URL])
		}
	}
}

// The limit covers the whole check of a link, from the lookup of its name on.
// The default is 10 seconds, so this also shows that the caller's limit counts.
func TestCheckLinks_CustomTimeout(t *testing.T) {
	silenceDNS(t)
	start := time.Now()
	result, _ := checkLinksOnFakeWeb(t, CheckLinksArgs{URLs: []string{"https://silent.example/page"}, Timeout: 1})
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("took %s, want about 1s", took)
	}
	if result.BrokenCount != 1 || !strings.Contains(result.Results[0].Error, string(SSRFCodeDNSError)) {
		t.Errorf("got %+v, want a broken link whose name does not resolve", result)
	}
}
