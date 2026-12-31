package wiki

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

// twoImagesOnPage answers prop=images: a page with a logo and an icon.
const twoImagesOnPage = `{"query":{"pages":{"1":{"pageid":1,"title":"Test Page",
	"images":[{"title":"File:Logo.png"},{"title":"File:Icon.svg"}]}}}}`

// twoImageInfos answers prop=imageinfo for the same two images.
const twoImageInfos = `{"query":{"pages":{
	"1":{"pageid":100,"title":"File:Logo.png","imageinfo":[{
		"url":"https://wiki.example.com/images/logo.png",
		"thumburl":"https://wiki.example.com/images/thumb/logo.png",
		"width":200,"height":100,"size":5000,"mime":"image/png"}]},
	"2":{"pageid":101,"title":"File:Icon.svg","imageinfo":[{
		"url":"https://wiki.example.com/images/icon.svg",
		"thumburl":"https://wiki.example.com/images/thumb/icon.svg",
		"width":64,"height":64,"size":1200,"mime":"image/svg+xml"}]}}}}`

func TestGetImages_Success(t *testing.T) {
	answers := map[string]string{"images": twoImagesOnPage, "imageinfo": twoImageInfos}
	server := mockMediaWikiServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		answer, ok := answers[r.FormValue("prop")]
		if !ok || r.FormValue("action") != "query" {
			answer = `{"query":{}}`
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(answer))
	})
	defer server.Close()

	client := createMockClient(t, server)
	defer client.Close()

	ctx := context.Background()
	result, err := client.GetImages(ctx, GetImagesArgs{Title: "Test Page"})

	if err != nil {
		t.Fatalf("GetImages failed: %v", err)
	}
	if result.Title != "Test Page" {
		t.Errorf("Title = %q, want %q", result.Title, "Test Page")
	}
	if result.Count != 2 {
		t.Errorf("Count = %d, want 2", result.Count)
	}
	assertImageDetails(t, result.Images)
}

// assertImageDetails fails for an image listed by title only.
func assertImageDetails(t *testing.T, images []ImageInfo) {
	t.Helper()
	for _, img := range images {
		if img.URL == "" || img.Width == 0 {
			t.Errorf("%s has no link or size: %+v", img.Title, img)
		}
	}
}

func TestGetImages_NoImages(t *testing.T) {
	server := mockMediaWikiServer(t, func(w http.ResponseWriter, r *http.Request) {
		response := map[string]interface{}{
			"query": map[string]interface{}{
				"pages": map[string]interface{}{
					"1": map[string]interface{}{
						"pageid": float64(1),
						"title":  "Test Page",
					},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	client := createMockClient(t, server)
	defer client.Close()

	ctx := context.Background()
	result, err := client.GetImages(ctx, GetImagesArgs{Title: "Test Page"})

	if err != nil {
		t.Fatalf("GetImages failed: %v", err)
	}
	if result.Count != 0 {
		t.Errorf("Count = %d, want 0", result.Count)
	}
}

// A page whose image details cannot be fetched still has images: they are
// listed by title, not reported as none.
func TestGetImages_ImageInfoFails(t *testing.T) {
	server := mockMediaWikiServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		if r.FormValue("prop") == "images" {
			_, _ = w.Write([]byte(twoImagesOnPage))
			return
		}
		_, _ = w.Write([]byte(`{"error":{"code":"readapidenied","info":"You need read permission to use this module."}}`))
	})
	defer server.Close()

	client := createMockClient(t, server)
	defer client.Close()

	result, err := client.GetImages(context.Background(), GetImagesArgs{Title: "Test Page"})
	if err != nil {
		t.Fatalf("GetImages failed: %v", err)
	}

	want := []ImageInfo{{Title: "File:Logo.png"}, {Title: "File:Icon.svg"}}
	if result.Count != len(want) || !slices.Equal(result.Images, want) {
		t.Errorf("got %d images %+v, want %+v", result.Count, result.Images, want)
	}
}

func TestGetImages_EmptyTitle(t *testing.T) {
	server := mockMediaWikiServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	})
	defer server.Close()

	client := createMockClient(t, server)
	defer client.Close()

	ctx := context.Background()
	_, err := client.GetImages(ctx, GetImagesArgs{Title: ""})

	if err == nil {
		t.Fatal("Expected error for empty title")
	}
}
