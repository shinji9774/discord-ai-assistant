package main

import (
	"reflect"
	"testing"
	"time"

	"discord-ai-assistant/internal/voicerecording"
)

const (
	speakerA = "1500000000000000001"
	speakerB = "1500000000000000002"
)

var (
	speechFrame  = []byte{0x01, 0x02, 0x03}
	silenceFrame = []byte{0xF8, 0xFF, 0xFE}
	receivedAt   = time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC)
)

type writtenFrame struct {
	userID     string
	opus       []byte
	receivedAt time.Time
}

// recordingSink は、渡されたフレームを順に覚える FrameSink。
type recordingSink struct{ frames []writtenFrame }

var _ voicerecording.FrameSink = (*recordingSink)(nil)

func (s *recordingSink) WriteFrame(userID string, opus []byte, receivedAt time.Time) {
	s.frames = append(s.frames, writtenFrame{userID, opus, receivedAt})
}

// counted は、数えた結果と、包んだ書き込み先へ渡ったフレームをまとめて比べるための組。
type counted struct {
	frames    map[string]int
	forwarded []writtenFrame
}

func writeAll(counter *frameCounter, frames []writtenFrame) {
	for _, f := range frames {
		counter.WriteFrame(f.userID, f.opus, f.receivedAt)
	}
}

// 条件: 話者 A の音声 2 つと無音 1 つ、話者 B の音声 1 つを渡す
// 内容: 無音以外を話者ごとに数え、すべてのフレームを包んだ書き込み先へそのまま渡す
func TestFrameCounterWriteFrame_SpeechAndSilenceFrames_CountsSpeechAndForwardsAll(t *testing.T) {
	sink := &recordingSink{}
	counter := newFrameCounter(sink)
	frames := []writtenFrame{
		{speakerA, speechFrame, receivedAt},
		{speakerA, silenceFrame, receivedAt},
		{speakerA, speechFrame, receivedAt},
		{speakerB, speechFrame, receivedAt},
	}

	writeAll(counter, frames)

	got := counted{frames: counter.Frames(), forwarded: sink.frames}
	want := counted{frames: map[string]int{speakerA: 2, speakerB: 1}, forwarded: frames}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("counted = %+v, want %+v", got, want)
	}
}

// 条件: 無音フレームだけを渡す
// 内容: どの話者も数えない
func TestFrameCounterWriteFrame_OnlySilenceFrames_CountsNoSpeaker(t *testing.T) {
	counter := newFrameCounter(&recordingSink{})
	frames := []writtenFrame{{speakerA, silenceFrame, receivedAt}, {speakerA, silenceFrame, receivedAt}}

	writeAll(counter, frames)

	if got := counter.Frames(); !reflect.DeepEqual(got, map[string]int{}) {
		t.Errorf("Frames = %+v, want empty", got)
	}
}

// 条件: 話者ごとの音声フレーム数（1 秒 ÷ 20ms = 50 フレームが合格の境界）
// 内容: 1 人でも 50 フレーム以上なら PASS、それ以外は FAIL。話者の間で合算しない
func TestVerdict_SpeechFramesPerSpeaker_PassesOnlyWhenOneSpeakerReachesOneSecond(t *testing.T) {
	cases := []struct {
		name   string
		frames map[string]int
		want   string
	}{
		{"誰も話していない", map[string]int{}, verdictFail},
		{"1 人が 1 フレーム足りない", map[string]int{speakerA: 49}, verdictFail},
		{"1 人がちょうど 1 秒分", map[string]int{speakerA: 50}, verdictPass},
		{"2 人とも足りない（合算しない）", map[string]int{speakerA: 49, speakerB: 49}, verdictFail},
		{"足りない話者と足りる話者がいる", map[string]int{speakerA: 3, speakerB: 120}, verdictPass},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := verdict(tc.frames)

			if got != tc.want {
				t.Errorf("verdict(%+v) = %s, want %s", tc.frames, got, tc.want)
			}
		})
	}
}
