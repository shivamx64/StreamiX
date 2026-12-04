package videos

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/shivamx64/streamix/internal/storage"
	"github.com/shivamx64/streamix/internal/transcoder"
)

// TestPlaybackDeliversGeneratedHLSChain exercises the complete delivery
// path with real FFmpeg output: playback session -> master playlist ->
// variant playlist -> segment, plus the thumbnail.
func TestPlaybackDeliversGeneratedHLSChain(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping FFmpeg integration test in short mode")
	}

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}

	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not available")
	}

	ctx := context.Background()

	source := filepath.Join(t.TempDir(), "input.mp4")
	generateTestVideo(t, ctx, source)

	tx, err := transcoder.New("", "")
	if err != nil {
		t.Fatalf("transcoder.New() error = %v", err)
	}

	probe, err := tx.Probe(ctx, source)
	if err != nil {
		t.Fatalf("Probe() error = %v", err)
	}

	output, err := tx.Transcode(
		ctx,
		source,
		filepath.Join(t.TempDir(), "output"),
		probe,
	)
	if err != nil {
		t.Fatalf("Transcode() error = %v", err)
	}

	userID := uuid.MustParse(playbackTestUserID)
	videoID := uuid.New()

	store := storage.NewLocalStorage(t.TempDir())
	hlsBase := path.Join(userID.String(), videoID.String(), "hls")

	if err := uploadHLSDirectory(ctx, store, output, hlsBase); err != nil {
		t.Fatalf("upload HLS outputs: %v", err)
	}

	thumbnailKey := path.Join(userID.String(), videoID.String(), "thumbnail.jpg")

	if err := saveLocalFile(ctx, store, output.Thumbnail, thumbnailKey); err != nil {
		t.Fatalf("upload thumbnail: %v", err)
	}

	video := &Video{
		ID:               videoID,
		UserID:           userID,
		OriginalFilename: "clip.mp4",
		MimeType:         "video/mp4",
		Status:           StatusCompleted,
		HLSMasterKey:     path.Join(hlsBase, "master.m3u8"),
		ThumbnailKey:     thumbnailKey,
	}

	service := NewService(
		&mockRepository{findResult: video},
		store,
		nil,
	)

	tokens := newPlaybackTestManager(t, time.Hour)
	server := httptest.NewServer(newPlaybackRouter(service, tokens))
	t.Cleanup(server.Close)

	client := server.Client()

	// 1. Create a playback session exactly as the frontend does.
	sessionURL := fmt.Sprintf(
		"%s/videos/%s/playback",
		server.URL,
		videoID,
	)
	session := fetchPlaybackSession(t, client, sessionURL)

	masterURL := server.URL + session.HLSURL
	masterBody := fetchBody(t, client, masterURL, http.StatusOK)

	if got := fetchContentType(t, client, masterURL); got != "application/vnd.apple.mpegurl" {
		t.Fatalf("master Content-Type = %q, want HLS playlist", got)
	}

	if !strings.HasPrefix(masterBody, "#EXTM3U") {
		t.Fatalf("master playlist = %q, want #EXTM3U header", masterBody)
	}

	variants := playlistReferences(masterBody)
	if len(variants) == 0 {
		t.Fatalf("master playlist has no variant references: %q", masterBody)
	}

	segmentCount := 0

	for _, variant := range variants {
		variantURL := resolveReference(t, masterURL, variant)
		variantBody := fetchBody(t, client, variantURL, http.StatusOK)

		if got := fetchContentType(t, client, variantURL); got != "application/vnd.apple.mpegurl" {
			t.Fatalf("variant %q Content-Type = %q, want HLS playlist", variant, got)
		}

		if !strings.Contains(variantBody, "#EXTINF") {
			t.Fatalf("variant playlist %q has no segments: %q", variant, variantBody)
		}

		segments := playlistReferences(variantBody)
		if len(segments) == 0 {
			t.Fatalf("variant playlist %q has no segment references", variant)
		}

		for _, segment := range segments {
			segmentURL := resolveReference(t, variantURL, segment)
			segmentBody := fetchBody(t, client, segmentURL, http.StatusOK)

			if got := fetchContentType(t, client, segmentURL); got != "video/mp2t" {
				t.Fatalf("segment %q Content-Type = %q, want video/mp2t", segment, got)
			}

			if len(segmentBody) == 0 {
				t.Fatalf("segment %q is empty", segment)
			}

			if segmentBody[0] != 0x47 {
				t.Fatalf("segment %q does not start with an MPEG-TS sync byte", segment)
			}

			// Local storage is seekable, so the handler must support ranges.
			rangeResponse := fetch(t, client, segmentURL, map[string]string{
				"Range": "bytes=0-187",
			})
			defer rangeResponse.Body.Close()

			if rangeResponse.StatusCode != http.StatusPartialContent {
				t.Fatalf("range status = %d, want %d", rangeResponse.StatusCode, http.StatusPartialContent)
			}

			if got := rangeResponse.Header.Get("Content-Range"); got == "" {
				t.Error("range response is missing Content-Range")
			}

			segmentCount++
		}
	}

	if segmentCount == 0 {
		t.Fatal("no HLS segments were delivered")
	}

	// 2. The poster is delivered through the same signed token.
	thumbnailURL := server.URL + session.ThumbnailURL
	thumbnailResponse := fetch(t, client, thumbnailURL, nil)
	defer thumbnailResponse.Body.Close()

	if thumbnailResponse.StatusCode != http.StatusOK {
		t.Fatalf("thumbnail status = %d, want %d", thumbnailResponse.StatusCode, http.StatusOK)
	}

	if got := thumbnailResponse.Header.Get("Content-Type"); got != "image/jpeg" {
		t.Errorf("thumbnail Content-Type = %q, want image/jpeg", got)
	}

	thumbnailBody, err := io.ReadAll(thumbnailResponse.Body)
	if err != nil {
		t.Fatalf("read thumbnail: %v", err)
	}

	if len(thumbnailBody) < 2 || thumbnailBody[0] != 0xFF || thumbnailBody[1] != 0xD8 {
		t.Error("thumbnail is not a JPEG image")
	}
}

func generateTestVideo(t *testing.T, ctx context.Context, destination string) {
	t.Helper()

	cmd := exec.CommandContext(
		ctx,
		"ffmpeg",
		"-y",
		"-f", "lavfi",
		"-i", "testsrc=duration=2:size=320x240:rate=24",
		"-f", "lavfi",
		"-i", "sine=frequency=440:duration=2",
		"-c:v", "libx264",
		"-pix_fmt", "yuv420p",
		"-c:a", "aac",
		"-shortest",
		destination,
	)

	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate source video: %v: %s", err, output)
	}
}

func uploadHLSDirectory(
	ctx context.Context,
	store storage.Storage,
	output *transcoder.Output,
	hlsBase string,
) error {

	return filepath.WalkDir(
		output.Root,
		func(localPath string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}

			if entry.IsDir() {
				return nil
			}

			if filepath.Clean(localPath) == filepath.Clean(output.Thumbnail) {
				return nil
			}

			relative, err := filepath.Rel(output.Root, localPath)
			if err != nil {
				return err
			}

			key := path.Join(hlsBase, filepath.ToSlash(relative))

			return saveLocalFile(ctx, store, localPath, key)
		},
	)
}

func saveLocalFile(
	ctx context.Context,
	store storage.Storage,
	localPath string,
	key string,
) error {

	file, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer file.Close()

	_, err = store.Save(ctx, key, file)

	return err
}

func fetchPlaybackSession(
	t *testing.T,
	client *http.Client,
	sessionURL string,
) PlaybackSessionResponse {

	t.Helper()

	response := fetch(t, client, sessionURL, nil)
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("playback session status = %d, want 200: %s", response.StatusCode, body)
	}

	var envelope struct {
		Data PlaybackSessionResponse `json:"data"`
	}

	if err := json.NewDecoder(response.Body).Decode(&envelope); err != nil {
		t.Fatalf("decode playback session: %v", err)
	}

	if envelope.Data.HLSURL == "" || envelope.Data.ThumbnailURL == "" {
		t.Fatalf("playback session is missing media URLs: %#v", envelope.Data)
	}

	return envelope.Data
}

func fetchBody(
	t *testing.T,
	client *http.Client,
	requestURL string,
	wantStatus int,
) string {

	t.Helper()

	response := fetch(t, client, requestURL, nil)
	defer response.Body.Close()

	if response.StatusCode != wantStatus {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("%s status = %d, want %d: %s", requestURL, response.StatusCode, wantStatus, body)
	}

	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read %s: %v", requestURL, err)
	}

	return string(body)
}

func fetchContentType(
	t *testing.T,
	client *http.Client,
	requestURL string,
) string {

	t.Helper()

	response := fetch(t, client, requestURL, nil)
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		t.Fatalf("%s status = %d, want 200", requestURL, response.StatusCode)
	}

	return response.Header.Get("Content-Type")
}

func fetch(
	t *testing.T,
	client *http.Client,
	requestURL string,
	headers map[string]string,
) *http.Response {

	t.Helper()

	request, err := http.NewRequest(http.MethodGet, requestURL, nil)
	if err != nil {
		t.Fatalf("create request for %s: %v", requestURL, err)
	}

	for key, value := range headers {
		request.Header.Set(key, value)
	}

	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("GET %s: %v", requestURL, err)
	}

	return response
}

// playlistReferences returns the non-comment lines of an HLS playlist.
func playlistReferences(playlist string) []string {
	references := make([]string, 0)

	for _, line := range strings.Split(playlist, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		references = append(references, line)
	}

	return references
}

func resolveReference(t *testing.T, base string, reference string) string {
	t.Helper()

	baseURL, err := url.Parse(base)
	if err != nil {
		t.Fatalf("parse base URL %q: %v", base, err)
	}

	referenceURL, err := url.Parse(reference)
	if err != nil {
		t.Fatalf("parse playlist reference %q: %v", reference, err)
	}

	return baseURL.ResolveReference(referenceURL).String()
}
