package httpapi

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestMediaPosterResizeAndETag304(t *testing.T) {
	root := t.TempDir()
	showDir := filepath.Join(root, "电视剧", "国漫", "测试剧 (2026)")
	seasonDir := filepath.Join(showDir, "Season 01")
	if err := os.MkdirAll(seasonDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(seasonDir, "ep01.strm"), []byte("http://example/direct/abc"), 0o644); err != nil {
		t.Fatalf("write strm: %v", err)
	}

	// Create a synthetic 1000x1500 JPEG poster
	img := image.NewRGBA(image.Rect(0, 0, 1000, 1500))
	for y := 0; y < 1500; y++ {
		for x := 0; x < 1000; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 180, A: 255})
		}
	}
	var rawBuf bytes.Buffer
	if err := jpeg.Encode(&rawBuf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	if err := os.WriteFile(filepath.Join(showDir, "poster.jpg"), rawBuf.Bytes(), 0o644); err != nil {
		t.Fatalf("write poster: %v", err)
	}

	srv := &Server{STRMRoot: root}
	rel := filepath.Join("电视剧", "国漫", "测试剧 (2026)", "Season 01", "ep01.strm")
	target := "/api/v1/media/poster?output_path=" + url.QueryEscape(rel) + "&w=360"

	// 1st request: should resize to 360x540 and return ETag
	rec := httptest.NewRecorder()
	srv.mediaPoster(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("expected non-empty ETag header")
	}
	decoded, _, err := image.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("decode resized jpeg: %v", err)
	}
	if decoded.Bounds().Dx() != 360 || decoded.Bounds().Dy() != 540 {
		t.Fatalf("expected 360x540 thumbnail, got %dx%d", decoded.Bounds().Dx(), decoded.Bounds().Dy())
	}

	// 2nd request with If-None-Match: should return 304 Not Modified
	req2 := httptest.NewRequest(http.MethodGet, target, nil)
	req2.Header.Set("If-None-Match", etag)
	rec2 := httptest.NewRecorder()
	srv.mediaPoster(rec2, req2)
	if rec2.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", rec2.Code)
	}
	if rec2.Body.Len() != 0 {
		t.Fatalf("expected empty body on 304, got %d bytes", rec2.Body.Len())
	}
}
