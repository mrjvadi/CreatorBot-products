package tokens

import (
	"slices"
	"time"

	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"

	"github.com/mrjvadi/platformbots/internal/store"
)

// fresh is how long a service's report says it is running.
const fresh = time.Minute

// ownService is the front end of a bot: the one that polls it.
func ownService(bot string) string { return pbotv1.TokenServices(bot)[0] }

// envBot is the bot seen running on the environment's token: the front end's
// report first, any other service's if it never said.
func envBot(bot string, running []store.Running) Who {
	var out Who
	for _, r := range running {
		if r.Bot != bot || r.Saved || r.BotID == 0 {
			continue
		}
		if out.ID == 0 || r.Service == ownService(bot) {
			out = Who{r.BotID, r.Username}
		}
	}
	return out
}

// noEnv reports that the bot's front end said it has no token of its own.
func noEnv(bot string, running []store.Running) bool {
	return slices.ContainsFunc(running, func(r store.Running) bool {
		return r.Bot == bot && r.Service == ownService(bot) && r.NoEnv
	})
}

// current is the bot the services are meant to run.
func current(row store.Token, running []store.Running) Who {
	if row.Sealed != nil {
		return Who{row.BotID, row.Username}
	}
	return envBot(row.Bot, running)
}

// takenBy reports that id is another platform bot's, saved or running.
func takenBy(id int64, bot string, others []store.Token, running []store.Running) bool {
	saved := slices.ContainsFunc(others, func(o store.Token) bool { return o.Bot != bot && o.Sealed != nil && o.BotID == id })
	if saved {
		return true
	}
	return slices.ContainsFunc(running, func(r store.Running) bool {
		if r.Bot == bot || r.BotID != id {
			return false
		}
		// A saved token replaced what that bot was seen running.
		return !slices.ContainsFunc(others, func(o store.Token) bool { return o.Bot == r.Bot && o.Sealed != nil })
	})
}
