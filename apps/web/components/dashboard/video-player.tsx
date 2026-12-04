"use client";

import { useEffect, useRef, useState } from "react";
import type Hls from "hls.js";
import { AlertCircle, Loader2, RefreshCw } from "lucide-react";

import { Button } from "@/components/ui/button";
import { useVideoPlayback } from "@/hooks/use-video-playback";
import { environment } from "@/lib/environment";
import type { Video } from "@/types/video-types";

type VideoPlayerProps = {
  video: Video;
};

const HLS_MIME_TYPE = "application/vnd.apple.mpegurl";

export function VideoPlayer({ video }: VideoPlayerProps) {
  const videoRef = useRef<HTMLVideoElement>(null);
  const playbackQuery = useVideoPlayback(video.id);
  const refetchPlayback = playbackQuery.refetch;
  const [isReady, setIsReady] = useState(false);
  const [isBuffering, setIsBuffering] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const retriedPlayback = useRef(false);
  const resumeTime = useRef(0);

  const playback = playbackQuery.data;
  const sourceUrl = playback
    ? `${environment.apiBaseUrl}${playback.hls_url}`
    : null;
  const posterUrl = playback
    ? `${environment.apiBaseUrl}${playback.thumbnail_url}`
    : undefined;

  useEffect(() => {
    const element = videoRef.current;
    if (!element || !sourceUrl) return;

    let disposed = false;
    let hls: Hls | null = null;
    let nativeSource = false;

    const fail = (message: string) => {
      if (disposed) return;

      setIsReady(false);
      setIsBuffering(false);
      setError(message);
    };

    const refreshSession = () => {
      if (disposed) return;

      if (retriedPlayback.current) {
        fail("This playback link expired. Refresh the page to continue.");
        return;
      }

      retriedPlayback.current = true;
      resumeTime.current = element.currentTime;
      setIsReady(false);
      setIsBuffering(true);

      void refetchPlayback().then((result) => {
        if (disposed) return;

        if (result.error || !result.data) {
          fail("This playback link expired. Refresh the page to continue.");
        }
      });
    };

    const handleWaiting = () => {
      if (!disposed) setIsBuffering(true);
    };

    const handlePlaying = () => {
      if (disposed) return;

      retriedPlayback.current = false;
      setError(null);
      setIsReady(true);
      setIsBuffering(false);
    };

    const handleCanPlay = () => {
      if (disposed) return;

      setIsReady(true);
      setIsBuffering(false);
    };

    const handleLoadedMetadata = () => {
      if (disposed) return;

      if (resumeTime.current > 0) {
        element.currentTime = resumeTime.current;
        resumeTime.current = 0;
      }
    };

    const handleNativeError = () => {
      if (disposed || !nativeSource) return;

      // Native HLS does not expose the HTTP status, so refresh the
      // short-lived session once before reporting a playback failure.
      refreshSession();
    };

    element.addEventListener("waiting", handleWaiting);
    element.addEventListener("playing", handlePlaying);
    element.addEventListener("canplay", handleCanPlay);
    element.addEventListener("loadedmetadata", handleLoadedMetadata);
    element.addEventListener("error", handleNativeError);

    setIsReady(false);
    setIsBuffering(true);
    setError(null);

    const startNativePlayback = () => {
      if (disposed) return;

      if (!element.canPlayType(HLS_MIME_TYPE)) {
        fail("This browser does not support HLS playback.");
        return;
      }

      nativeSource = true;
      element.src = sourceUrl;
      element.load();
    };

    void import("hls.js")
      .then(({ default: HlsPlayer }) => {
        if (disposed) return;

        if (!HlsPlayer.isSupported()) {
          startNativePlayback();
          return;
        }

        hls = new HlsPlayer({
          enableWorker: true,
          backBufferLength: 30,
        });

        hls.on(HlsPlayer.Events.MANIFEST_PARSED, () => {
          if (disposed) return;

          if (resumeTime.current > 0) {
            element.currentTime = resumeTime.current;
            resumeTime.current = 0;
          }

          retriedPlayback.current = false;
          setError(null);
          setIsReady(true);
          setIsBuffering(false);
        });

        hls.on(HlsPlayer.Events.ERROR, (_event, data) => {
          if (!data.fatal) return;

          if (data.response?.code === 401 || data.response?.code === 403) {
            refreshSession();
            return;
          }

          if (data.type === HlsPlayer.ErrorTypes.MEDIA_ERROR) {
            hls?.recoverMediaError();
            return;
          }

          fail("This video could not be played. Please try again.");
        });

        hls.loadSource(sourceUrl);
        hls.attachMedia(element);
      })
      .catch(() => {
        startNativePlayback();
      });

    return () => {
      disposed = true;

      element.removeEventListener("waiting", handleWaiting);
      element.removeEventListener("playing", handlePlaying);
      element.removeEventListener("canplay", handleCanPlay);
      element.removeEventListener("loadedmetadata", handleLoadedMetadata);
      element.removeEventListener("error", handleNativeError);

      hls?.destroy();

      if (nativeSource) {
        element.removeAttribute("src");
        element.load();
      }
    };
  }, [refetchPlayback, sourceUrl]);

  const displayError =
    error ??
    (playbackQuery.isError
      ? playbackErrorMessage(playbackQuery.error)
      : null);

  const showLoading = !displayError && !isReady;

  const retry = () => {
    setError(null);
    setIsReady(false);
    setIsBuffering(true);
    retriedPlayback.current = false;
    void playbackQuery.refetch();
  };

  return (
    <div className="relative aspect-video overflow-hidden bg-black">
      <video
        ref={videoRef}
        className="h-full w-full"
        controls
        playsInline
        preload="metadata"
        poster={posterUrl}
        aria-label={`${video.original_filename} video player`}
      >
        <track kind="captions" />
      </video>

      {showLoading && (
        <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center gap-3 bg-gradient-to-br from-muted via-accent/60 to-muted text-muted-foreground">
          <Loader2 className="h-6 w-6 animate-spin" aria-hidden="true" />
          <p className="text-xs font-medium" aria-live="polite">
            Preparing stream...
          </p>
        </div>
      )}

      {isReady && isBuffering && !displayError && (
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/20">
          <span className="flex items-center gap-2 rounded-full bg-black/70 px-3 py-1.5 text-xs font-medium text-white">
            <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
            Buffering...
          </span>
        </div>
      )}

      {displayError && (
        <div
          role="alert"
          className="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-black/85 px-6 text-center text-white"
        >
          <AlertCircle className="h-6 w-6 text-danger" aria-hidden="true" />
          <p className="text-sm font-medium">{displayError}</p>
          <p className="max-w-sm text-xs text-white/70">
            Playback links are time-limited and require a supported HLS
            browser.
          </p>
          <Button variant="secondary" size="sm" onClick={retry}>
            <RefreshCw className="mr-2 h-3.5 w-3.5" aria-hidden="true" />
            Try again
          </Button>
        </div>
      )}
    </div>
  );
}

function playbackErrorMessage(error: unknown): string {
  if (isAxiosError(error)) {
    switch (error.response?.status) {
      case 401:
        return "Your session expired. Please sign in again.";
      case 403:
        return "You do not have access to this video.";
      case 404:
        return "This video or its playback assets are unavailable.";
      case 409:
        return "This video is still being processed. Try again when processing completes.";
    }
  }

  return "Could not create a playback session. Please try again.";
}

function isAxiosError(
  error: unknown,
): error is { response?: { status?: number } } {
  return (
    typeof error === "object" &&
    error !== null &&
    "isAxiosError" in error &&
    (error as { isAxiosError?: boolean }).isAxiosError === true
  );
}
