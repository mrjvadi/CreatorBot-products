package voice

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/mrjvadi/products/music-bot/internal/wiring"
)

var ErrSTTNotConnected = errors.New("stt: central TinyASR not connected (fail-closed)")

// STTBus is the NATS request/reply boundary to the central stt service.
type STTBus interface {
	Request(ctx context.Context, subject string, payload []byte) ([]byte, error)
}

type sttRequest struct {
	InstanceID  string `json:"instance_id"`
	DurationSec int    `json:"duration_sec"`
	LangHint    string `json:"lang_hint"`
	AudioB64    string `json:"audio_b64,omitempty"` // sample/local contract only
}
type sttResponse struct {
	Text string `json:"text"`
	Lang string `json:"lang"`
}

// CentralSTT is the contract to the central TinyASR fa service.
// Connected=false (default) refuses: sale is blocked until baseprog
// per-instance auth/quota P0s close. The model never runs in the
// customer container (GPL-3.0 Python binding stays central).
type CentralSTT struct {
	Bus        STTBus
	Credential wiring.Credential
	Key        []byte
	Connected  bool
	Now        func() time.Time
}

func (c CentralSTT) Transcribe(clip Clip) (string, string, error) {
	if clip.DurationSec > MaxVoiceSeconds {
		return "", "", ErrTooLong
	}
	if !c.Connected || c.Bus == nil {
		return "", "", ErrSTTNotConnected
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	env, err := wiring.NewEnvelope(c.Credential, c.Key, "stt.transcribe",
		"stt:"+c.Credential.InstanceID, sttRequest{
			InstanceID: c.Credential.InstanceID, DurationSec: clip.DurationSec, LangHint: clip.LangHint,
		}, now())
	if err != nil {
		return "", "", ErrSTTNotConnected
	}
	raw, _ := json.Marshal(env)
	resp, err := c.Bus.Request(context.Background(), env.Subject, raw)
	if err != nil {
		return "", "", ErrNotUnderstood
	}
	var out sttResponse
	if err := json.Unmarshal(resp, &out); err != nil || out.Text == "" {
		return "", "", ErrNotUnderstood
	}
	if out.Lang == "" {
		out.Lang = "fa"
	}
	return out.Text, out.Lang, nil
}
