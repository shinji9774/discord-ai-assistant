package main

import (
	"bytes"
	"time"

	"discord-ai-assistant/internal/voicerecording"
)

const (
	verdictPass = "PASS"
	verdictFail = "FAIL"

	// opusFrameDuration は、Opus の 1 フレームが表す時間。
	opusFrameDuration = 20 * time.Millisecond
	// minSpeechDuration は、合格とみなす 1 人あたりの音声の長さ。
	minSpeechDuration = time.Second
	// minSpeechFrames は、合格とみなす 1 人あたりの音声フレーム数。
	minSpeechFrames = int(minSpeechDuration / opusFrameDuration)
)

// silenceOpusFrame は、Discord が無音のときに送る Opus フレーム。
var silenceOpusFrame = []byte{0xF8, 0xFF, 0xFE}

var _ voicerecording.FrameSink = (*frameCounter)(nil)

// frameCounter は、無音ではないフレームを話者ごとに数えて、包んだ書き込み先へ渡す。
// 排他はしない。WriteFrame は 1 つの goroutine から呼ばれ、Frames は退出の後に読む（Tracks と同じ前提）。
type frameCounter struct {
	next   voicerecording.FrameSink
	frames map[string]int
}

func newFrameCounter(sink voicerecording.FrameSink) *frameCounter {
	return &frameCounter{next: sink, frames: map[string]int{}}
}

func (c *frameCounter) WriteFrame(userID string, opus []byte, receivedAt time.Time) {
	if !bytes.Equal(opus, silenceOpusFrame) {
		c.frames[userID]++
	}
	c.next.WriteFrame(userID, opus, receivedAt)
}

// Frames は、話者ごとの無音ではないフレーム数を返す。
func (c *frameCounter) Frames() map[string]int {
	return c.frames
}

// verdict は、1 人でも minSpeechFrames 以上の音声を受け取れていれば PASS を返す。話者の間で合算はしない。
func verdict(frames map[string]int) string {
	for _, count := range frames {
		if count >= minSpeechFrames {
			return verdictPass
		}
	}
	return verdictFail
}
