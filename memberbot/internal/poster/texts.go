package poster

import (
	"context"
	_ "embed"
	"encoding/json"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

//go:embed texts/fa.json
var faJSON []byte

var phrases = func() map[string]string {
	m := map[string]string{}
	if err := json.Unmarshal(faJSON, &m); err != nil {
		panic("poster: texts/fa.json: " + err.Error()) // a build mistake, caught by any test
	}
	return m
}()

func phrase(key string) string { return phrases[key] }

func (s *Service) say(ctx context.Context, b Bot, user int64, key string) {
	if _, err := b.TG.SendMessageOpts(ctx, user, phrase(key), tg.SendOpts{}); err != nil {
		s.Log.Info("answering a person", "err", err)
	}
}
