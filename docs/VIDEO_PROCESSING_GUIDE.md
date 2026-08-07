# Video Processing & FFmpeg Engine Specifications

**Project**: AI Video Generator Platform  
**Module**: Media Processing & Compositing Engine  
**Engine**: Native C-compiled FFmpeg 6.1 binaries executed by Go worker daemons  
**Document Version**: 1.0.0  

---

## 1. Overview & Architecture

The **Video Processing Module** handles media compositing, aspect ratio transformation, watermark insertion, audio track mixing, and poster image extraction. 

Processing runs in background worker containers (`cmd/worker`), isolated from the API Gateway server to prevent CPU starvation.

---

## 2. FFmpeg Command Pipelines

### 2.1 Brand Logo Watermarking
Applies a semi-transparent PNG watermark logo on the bottom-right corner of free-tier generated videos.

```bash
ffmpeg -y -i input_raw.mp4 -i watermark.png \
  -filter_complex "[1:v]format=rgba,colorchannelmixer=aa=0.6[wm];[0:v][wm]overlay=main_w-overlay_w-20:main_h-overlay_h-20" \
  -c:v libx264 -crf 22 -preset fast -c:a copy output_watermarked.mp4
```

### 2.2 Smart Aspect Ratio Cropping (16:9 Landscape to 9:16 Portrait)
Crops horizontal 16:9 video content to fit vertical 9:16 mobile screens (Instagram Reels / TikTok) centered around the video midpoint.

```bash
ffmpeg -y -i input_16_9.mp4 \
  -vf "crop=ih*(9/16):ih:(iw-ow)/2:0" \
  -c:v libx264 -crf 20 -preset medium -c:a copy output_9_16.mp4
```

### 2.3 Fast Video Trimming (Stream Copying)
Trims clip start and end timestamps without re-encoding to save CPU processing time.

```bash
ffmpeg -y -ss 00:00:01.500 -to 00:00:06.500 -i input.mp4 \
  -c copy output_trimmed.mp4
```

### 2.4 High-Speed Seamless Video Stitching (Concat Demuxer)
Concatenates multiple generated video clips into a single continuous video.

```bash
# Generate file_list.txt containing:
# file 'clip1.mp4'
# file 'clip2.mp4'

ffmpeg -y -f concat -safe 0 -i file_list.txt \
  -c copy output_stitched.mp4
```

### 2.5 Audio Mixing & Synchronization
Merges background MP3 audio tracks with generated video, adjusting audio volume dynamically.

```bash
ffmpeg -y -i input_video.mp4 -i background_music.mp3 \
  -filter_complex "[0:a][1:a]volume=0.5[a1];[0:a][a1]amix=inputs=2:duration=first[aout]" \
  -map 0:v -map "[aout]" -c:v copy -c:a aac -b:a 192k output_mixed.mp4
```

### 2.6 High-Fidelity Poster Thumbnail Extraction
Extracts a crisp 1-second PNG image for gallery poster cards.

```bash
ffmpeg -y -ss 00:00:01 -i input_video.mp4 \
  -vframes 1 -q:v 2 poster_thumbnail.png
```

---

## 3. Go Wrapper Execution (`postProcess.go`)

```go
package worker

import (
	"os/exec"
	"fmt"
)

// ProcessVideo applies watermark and extracts poster image
func ProcessVideo(inputFile, outputFile, posterFile string, applyWatermark bool) error {
	var args []string
	if applyWatermark {
		args = []string{"-y", "-i", inputFile, "-i", "assets/watermark.png",
			"-filter_complex", "overlay=main_w-overlay_w-20:main_h-overlay_h-20",
			"-c:v", "libx264", "-crf", "22", outputFile}
	} else {
		args = []string{"-y", "-i", inputFile, "-c:v", "libx264", "-crf", "20", outputFile}
	}

	cmd := exec.Command("ffmpeg", args...)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg transcoding failed: %w", err)
	}

	// Extract thumbnail poster
	posterCmd := exec.Command("ffmpeg", "-y", "-ss", "00:00:01", "-i", outputFile, "-vframes", "1", posterFile)
	return posterCmd.Run()
}
```
