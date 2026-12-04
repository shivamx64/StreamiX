package middleware

import "testing"

func TestRedactPlaybackToken(t *testing.T) {
	tests := []struct {
		name string
		path string
		want string
	}{
		{
			name: "master playlist",
			path: "/api/v1/playback/signed-token/hls/master.m3u8",
			want: "/api/v1/playback/[redacted]/hls/master.m3u8",
		},
		{
			name: "segment",
			path: "/api/v1/playback/signed-token/hls/720p/segment_001.ts",
			want: "/api/v1/playback/[redacted]/hls/720p/segment_001.ts",
		},
		{
			name: "thumbnail",
			path: "/api/v1/playback/signed-token/thumbnail",
			want: "/api/v1/playback/[redacted]/thumbnail",
		},
		{
			name: "token only",
			path: "/api/v1/playback/signed-token",
			want: "/api/v1/playback/[redacted]",
		},
		{
			name: "unrelated path",
			path: "/api/v1/videos/video-id/hls/master.m3u8",
			want: "/api/v1/videos/video-id/hls/master.m3u8",
		},
		{
			name: "similar prefix is not redacted",
			path: "/api/v1/playback-other/signed-token",
			want: "/api/v1/playback-other/signed-token",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := redactPlaybackToken(test.path); got != test.want {
				t.Errorf("redactPlaybackToken(%q) = %q, want %q", test.path, got, test.want)
			}
		})
	}
}
