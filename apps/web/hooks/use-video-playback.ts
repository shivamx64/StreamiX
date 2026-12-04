import { useQuery } from "@tanstack/react-query";

import { videoProcessingService } from "@/services/video-processing-service";

export function useVideoPlayback(id: string) {
  return useQuery({
    queryKey: ["videos", id, "playback"],
    queryFn: () => videoProcessingService.playback(id),
    enabled: Boolean(id),
    // Playback URLs are short-lived bearer credentials. Fetch a fresh
    // session when the player mounts, but do not rotate the token while
    // the user is watching or returning to the tab.
    staleTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
}
